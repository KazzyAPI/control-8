package api

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/events"
	"github.com/KazzyAPI/control-8/internal/slug"
	"github.com/KazzyAPI/control-8/internal/store"
)

const (
	grantMinMinutes = 15
	grantMaxAhead   = 7 * 24 * time.Hour
	// grantUndecided is how long a grant request waits for a decision.
	grantUndecided = 24 * time.Hour

	active = "active"
)

// grantGroup is the approver group of a grant: the product's, and for the built-in product the namespace's (PRD-021).
const grantGroup = `CASE WHEN pr.builtin THEN n.approver_group ELSE pr.approver_group END`

// grantTable reads grants with their status as it is at the given time (GRT-023); the sweeper stores that status later.
func grantTable(now time.Time) store.Table[Grant] {
	return store.Table[Grant]{
		Select: `SELECT g.id,g.requester_id,(SELECT NULLIF(display_name,'') FROM "user" WHERE id=g.requester_id),t.name,n.slug,pr.slug,e.name,` + store.Tier + `,
			g.reason,g.ticket_ref,g.duration_minutes,g.status,g.starts_at,g.expires_at,g.approver_group,g.approver_id,(SELECT NULLIF(display_name,'') FROM "user" WHERE id=g.approver_id),
			g.decided_at,g.decision_note,g.revoked_by,g.revoked_at,g.revoke_reason,g.created_at,g.req_starts_at,g.rowid,pr.id,COALESCE(` + grantGroup + `,''),
			g.status='requested' AND ` + nobodyElse("g.requester_id", grantGroup) + `
			FROM access_grant g JOIN namespace n ON n.id=g.namespace_id JOIN target t ON t.id=g.target_id JOIN product pr ON pr.id=g.product_id
			LEFT JOIN environment e ON e.product_id=g.product_id AND e.target_id=g.target_id AND e.namespace_id=g.namespace_id`,
		Scan: func(r store.Row) (g Grant, err error) {
			err = r.Scan(&g.ID, &g.Requester, &g.RequesterName, &g.Target, &g.Namespace, &g.Product, &g.Environment, &g.Tier,
				&g.Reason, &g.Ticket, &g.Minutes, &g.stored, &g.StartsAt, &g.ExpiresAt, &g.ApproverGroup, &g.Approver, &g.ApproverName,
				&g.DecidedAt, &g.Note, &g.RevokedBy, &g.RevokedAt, &g.RevokeReason, &g.CreatedAt, &g.WantedStart, &g.Row, &g.approvers.product, &g.approvers.group,
				&g.approvers.alone)
			g.Status = g.at(now)
			g.Fallback = g.approvers.alone && g.Status == requested
			return g, err
		},
	}
}

// at is the status of the grant at a moment.
func (g Grant) at(now time.Time) string {
	switch g.stored {
	case requested:
		if !now.Before(store.Time(g.CreatedAt).Add(grantUndecided)) {
			return "expired"
		}
	case "approved", active:
		switch {
		case !now.Before(store.Time(store.Text(g.ExpiresAt))):
			return "expired"
		case !now.Before(store.Time(store.Text(g.StartsAt))):
			return active
		}
		return "approved"
	}
	return g.stored
}

// grants reads the grants that match, as they stand now.
func (s *server) grants(where string, args ...any) ([]Grant, error) {
	return grantTable(s.now()).All(s.db, where, args...)
}

func (s *server) grant(id string) (Grant, error) {
	return grantTable(s.now()).One(s.db, `WHERE g.id=?`, id)
}

// publishGrant publishes a grant as it is now, sends its notice when event is set (GRT-040), and returns it.
func (s *server) publishGrant(id, event string) (Grant, error) {
	g, err := s.grant(id)
	if err != nil {
		return g, err
	}
	s.publish(events.Event{Type: "access_grant.updated", Namespace: g.Namespace, Product: g.approvers.product, Requester: g.Requester, Group: g.approvers.group, Data: g})
	if event != "" {
		s.notify(notice{Event: "access_grant." + event, Grant: &g})
	}
	return g, nil
}

// grantChanged is publishGrant where nobody waits for the grant.
func (s *server) grantChanged(id, event string) {
	if _, err := s.publishGrant(id, event); err != nil {
		s.log.Error("grant not published", "grant", id, "err", err)
	}
}

// answerGrant is publishGrant for the person who changed it.
func (s *server) answerGrant(w http.ResponseWriter, status int, id, event string) error {
	g, err := s.publishGrant(id, event)
	if err != nil {
		return err
	}
	return writeJSON(w, status, g)
}

// sweep stores what only time has changed, with an audit entry each (GRT-023, MEM-009). It can run at any moment.
func (s *server) sweep() {
	if err := s.cancelOldRequests(); err != nil {
		s.log.Error("access request sweep", "err", err)
	}
	all, err := s.grants(`WHERE g.status IN ('requested','approved','active')`)
	if err != nil {
		s.log.Error("grant sweep", "err", err)
		return
	}
	for _, g := range all {
		if g.Status == g.stored || s.write("grant sweep", `UPDATE access_grant SET status=?,updated_at=? WHERE id=? AND status=?`, g.Status, store.Ts(s.now()), g.ID, g.stored) == 0 {
			continue
		}
		action, event := "access_grant.activate", ""
		if g.Status == "expired" {
			action, event = "access_grant.expire", "expired"
		}
		s.system(g.entry(action, audit.Details{From: g.stored}))
		s.grantChanged(g.ID, event)
	}
}

// entry is an audit entry about the grant.
func (g Grant) entry(action string, d audit.Details) audit.Event {
	d.Product = g.Product
	return audit.Event{Namespace: g.Namespace, Action: action, TargetType: "access_grant", TargetID: g.ID, Details: d}
}

// newGrant is the body of POST /access-grants.
type newGrant struct {
	Target    string    `json:"target"`
	Namespace string    `json:"namespace"`
	Product   string    `json:"product"`
	Reason    string    `json:"reason"`
	Ticket    string    `json:"ticket_ref"`
	Minutes   int       `json:"duration_minutes"`
	StartsAt  time.Time `json:"starts_at"`
}

// check says what is wrong with a request, or "".
func (g newGrant) check(now time.Time, most time.Duration) string {
	limit := int(most / time.Minute)
	switch {
	case !slug.Valid(g.Target) || !slug.Valid(g.Namespace):
		return "target and namespace are required"
	case !sized(g.Reason, 10, 500), !sized(g.Ticket, 0, 100):
		return "reason must be 10..500 characters, ticket_ref at most 100"
	case g.Minutes < grantMinMinutes || g.Minutes > limit:
		return fmt.Sprintf("duration_minutes must be %d..%d", grantMinMinutes, limit)
	case g.StartsAt.After(now.Add(grantMaxAhead)):
		return "starts_at must be at most 7 days ahead"
	}
	return ""
}

// scope is where a grant would hold.
type scope struct {
	target, namespace, group, tier string
	// used means that the product has an environment or a stack there.
	used bool
}

// grantScope finds the place that a grant would open. A product only gets grants for places it uses, so the answer is the same for a
// namespace that belongs to others and for one that does not exist.
func (s *server) grantScope(x ProductBase, in newGrant) (at scope, err error) {
	err = s.db.QueryRow(`SELECT t.id,n.id,COALESCE(`+grantGroup+`,''),`+store.Tier+`,e.id IS NOT NULL OR EXISTS (
		SELECT 1 FROM stack st JOIN asset a ON a.id=st.asset_id WHERE a.product_id=pr.id AND st.target_id=t.id AND st.namespace_id=n.id AND st.state!='removed')
		FROM product pr JOIN namespace n ON n.slug=? JOIN target t ON t.name=? LEFT JOIN environment e ON e.product_id=pr.id AND e.target_id=t.id AND e.namespace_id=n.id
		WHERE pr.id=?`, in.Namespace, in.Target, x.ID).Scan(&at.target, &at.namespace, &at.group, &at.tier, &at.used)
	if err == nil && !at.used && !x.Builtin {
		err = sql.ErrNoRows
	}
	return at, missing(err, invalid("the product has nothing in this namespace on this target"))
}

// mayAsk checks who may request a grant: an operator of the product (GRT-018, MEM-010), and for the built-in product an operator of the
// namespace (GRT-022).
func (s *server) mayAsk(p caller, x ProductBase, namespace string) error {
	e := audit.Event{Namespace: namespace, Action: "access_grant.request", TargetType: "access_grant", Details: audit.Details{Product: x.Slug}}
	if x.Builtin {
		if err := p.Need(authz.Operator, namespace, x.ID); err != nil {
			return denied(err, e)
		}
		return nil
	}
	e.Namespace, e.Details.Reason = "", "not_a_member"
	switch role := p.In("", x.ID); {
	case role == authz.None:
		return denied(invalid("no such product"), e)
	case role < authz.Operator:
		return denied(forbid("not_a_member", "requesting elevated access needs a product role of at least operator"), e)
	}
	return nil
}

func (s *server) requestGrant(w http.ResponseWriter, r *http.Request, p caller) error {
	var in newGrant
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if in.Product == "" {
		in.Product = unassigned
	}
	now := s.now()
	if wrong := in.check(now, s.cfg.GrantMax); wrong != "" {
		return invalid(wrong)
	}
	x, err := products.One(s.db, `WHERE slug=?`, in.Product)
	if err != nil {
		return missing(err, invalid("no such product"))
	}
	if err := s.mayAsk(p, x, in.Namespace); err != nil {
		return err
	}
	at, err := s.grantScope(x, in)
	if err != nil {
		return err
	}
	e := Grant{Namespace: in.Namespace, Product: x.Slug}.entry("access_grant.request", audit.Details{Target: in.Target, DurationMinutes: in.Minutes})
	switch {
	case at.tier != prod:
		return invalid("scope is not prod; no grant needed")
	case at.group == "" && x.Builtin:
		return denied(conflict("approver_group_missing", "the namespace has no approver_group (unassigned product)"), e)
	case p.UserID == "":
		return forbid("forbidden", "token owner is not resolved")
	}
	s.sweep()
	id := auth.NewID("agr")
	var start *string
	if !in.StartsAt.IsZero() {
		start = store.Null(store.Ts(in.StartsAt))
	}
	if _, err := s.db.Exec(`INSERT INTO access_grant(id,requester_id,target_id,namespace_id,product_id,reason,ticket_ref,duration_minutes,req_starts_at,status,approver_group,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,'requested',?,?,?)`, id, p.UserID, at.target, at.namespace, x.ID, in.Reason, store.Null(in.Ticket), in.Minutes, start, at.group, store.Ts(now), store.Ts(now)); err != nil {
		return failed(taken(err, conflict("grant_exists", "an open grant already exists for this scope")), e)
	}
	e.TargetID = id
	s.audit(r, p, e)
	w.Header().Set("Location", "/api/v1/access-grants/"+id)
	return s.answerGrant(w, http.StatusCreated, id, "requested")
}

// seesGrant is the rule for reading a grant and for its events: the requester, the approvers, and the admins of the product (09, PRD-024).
func (p caller) seesGrant(requester string, from approverSource) bool {
	return p.UserID == requester || p.approves(from.product, from.group) || p.In("", from.product) >= authz.Admin
}

// visibleGrant finds the grant of a route for somebody who may see it (API-005).
func (s *server) visibleGrant(r *http.Request, p caller) (Grant, error) {
	g, err := s.grant(r.PathValue("id"))
	if err != nil {
		return g, missing(err, notFound())
	}
	if !p.seesGrant(g.Requester, g.approvers) {
		return g, notFound()
	}
	return g, nil
}

func (s *server) getGrant(w http.ResponseWriter, r *http.Request, p caller) error {
	g, err := s.visibleGrant(r, p)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, g)
}

func (s *server) listGrants(w http.ResponseWriter, r *http.Request, p caller) error {
	return s.grantList(w, r, func(g Grant) bool { return p.seesGrant(g.Requester, g.approvers) })
}

func (s *server) myGrants(w http.ResponseWriter, r *http.Request, p caller) error {
	return s.grantList(w, r, func(g Grant) bool { return g.Requester == p.UserID })
}

// grantList lists the grants that show accepts, newest first.
func (s *server) grantList(w http.ResponseWriter, r *http.Request, show func(Grant) bool) error {
	win, err := page(r)
	if err != nil {
		return err
	}
	before, err := win.number(newestFirst)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	all, err := s.grants(`WHERE g.rowid<?1 AND (?2='' OR n.slug=?2) AND (?3='' OR t.name=?3) AND (?4='' OR g.requester_id=?4) AND (?5='' OR pr.slug=?5) ORDER BY g.rowid DESC`,
		before, q.Get("namespace"), q.Get("target"), q.Get("requester"), q.Get("product"))
	if err != nil {
		return err
	}
	status := q.Get("status")
	return writeJSON(w, http.StatusOK, pageOf(all, win, func(g Grant) string { return strconv.FormatInt(g.Row, 10) }, func(g Grant) (Grant, bool) {
		return g, show(g) && (status == "" || g.Status == status)
	}))
}

// grantToDecide finds the grant of a route for somebody who may decide it, with the audit entry of the decision. Others get 403, not
// 404 (GRT-020).
func (s *server) grantToDecide(r *http.Request, p caller, action string) (Grant, audit.Event, error) {
	g, err := s.grant(r.PathValue("id"))
	if err != nil {
		return g, audit.Event{}, missing(err, notFound())
	}
	e := g.entry(action, audit.Details{})
	if err := p.decidable(g.approvers, g.Requester, g.Status, e); err != nil {
		return g, e, err
	}
	if !p.approves(g.approvers.product, g.approvers.group) {
		e.Details.ApprovedAsFallback = true
		s.audit(r, p, g.entry(action+"_as_fallback", audit.Details{}))
	}
	return g, e, nil
}

// closeGrant runs an update of an open grant. It refuses when somebody else has changed the grant in the meantime.
func (s *server) closeGrant(query string, args ...any) error {
	n, err := store.Exec(s.db, query, args...)
	if err == nil && n == 0 {
		return undecided()
	}
	return err
}

func (s *server) approveGrant(w http.ResponseWriter, r *http.Request, p caller) error {
	g, e, err := s.grantToDecide(r, p, "access_grant.approve")
	if err != nil {
		return err
	}
	in := struct {
		Minutes int    `json:"duration_minutes"`
		Note    string `json:"note"`
	}{Minutes: g.Minutes}
	if err := decodeOptional(w, r, &in); err != nil {
		return err
	}
	switch {
	case in.Minutes < grantMinMinutes || in.Minutes > g.Minutes:
		return invalid("duration_minutes may only shorten the request (min 15)")
	case !sized(in.Note, 0, 500):
		return invalid("note is at most 500 characters")
	}
	now := s.now()
	start, status := now, active
	if wanted := store.Time(store.Text(g.WantedStart)); wanted.After(now) {
		start, status = wanted, "approved"
	}
	end := start.Add(time.Duration(in.Minutes) * time.Minute)
	if err := s.closeGrant(`UPDATE access_grant SET status=?,starts_at=?,expires_at=?,duration_minutes=?,approver_id=?,decided_at=?,decision_note=?,updated_at=? WHERE id=? AND status='requested'`,
		status, store.Ts(start), store.Ts(end), in.Minutes, p.ID, store.Ts(now), store.Null(in.Note), store.Ts(now), g.ID); err != nil {
		return err
	}
	e.Details.DurationMinutes = in.Minutes
	s.audit(r, p, e)
	return s.answerGrant(w, http.StatusOK, g.ID, "approved")
}

func (s *server) denyGrant(w http.ResponseWriter, r *http.Request, p caller) error {
	g, e, err := s.grantToDecide(r, p, "access_grant.deny")
	if err != nil {
		return err
	}
	note, err := denial(w, r)
	if err != nil {
		return err
	}
	now := store.Ts(s.now())
	if err := s.closeGrant(`UPDATE access_grant SET status='denied',approver_id=?,decided_at=?,decision_note=?,updated_at=? WHERE id=? AND status='requested'`, p.ID, now, note, now, g.ID); err != nil {
		return err
	}
	s.audit(r, p, e)
	return s.answerGrant(w, http.StatusOK, g.ID, "denied")
}

// revokeGrant ends an open grant, also one that nobody has decided yet. That is for the requester, the approvers and global admins
// (GRT-024); an admin of the product only sees it.
func (s *server) revokeGrant(w http.ResponseWriter, r *http.Request, p caller) error {
	g, err := s.visibleGrant(r, p)
	if err != nil {
		return err
	}
	if p.UserID != g.Requester && !p.Global() && !p.approves(g.approvers.product, g.approvers.group) {
		return denied(forbid("forbidden", "only the requester, an approver or a global admin can revoke this"), g.entry("access_grant.revoke", audit.Details{}))
	}
	reason, err := required(w, r)
	if err != nil {
		return err
	}
	if g.Status != requested && g.Status != "approved" && g.Status != active {
		return conflict("invalid_state", "grant is "+g.Status)
	}
	now := store.Ts(s.now())
	if err := s.closeGrant(`UPDATE access_grant SET status='revoked',revoked_by=?,revoked_at=?,revoke_reason=?,updated_at=? WHERE id=? AND status IN ('requested','approved','active')`,
		p.ID, now, reason, now, g.ID); err != nil {
		return err
	}
	s.audit(r, p, g.entry("access_grant.revoke", audit.Details{Was: g.stored}))
	return s.answerGrant(w, http.StatusOK, g.ID, "revoked")
}

// required reads a body whose reason has to be filled in.
func required(w http.ResponseWriter, r *http.Request) (string, error) {
	var in struct {
		Reason string `json:"reason"`
	}
	if err := decode(w, r, &in); err != nil {
		return "", err
	}
	if strings.TrimSpace(in.Reason) == "" || !sized(in.Reason, 1, 500) {
		return "", invalid("reason is required (at most 500 characters)")
	}
	return in.Reason, nil
}

// pass is how a deployment got through the front door: on a grant or break-glass (GRT-014, GRT-016), or on the automatic checks (D-158),
// with the findings that somebody accepted (D-159).
type pass struct {
	grant, bypass   string
	mode, exception string
	checks          []Check
}

// entry is an audit entry about a stack for a deployment with this pass.
func (t pass) entry(action string, x Stack, d audit.Details) audit.Event {
	d.Stack, d.Product, d.GrantID, d.GrantBypass, d.ReleaseMode, d.ScanException = x.Slug, x.Product, t.grant, t.bypass, t.mode, t.exception
	return audit.Event{Namespace: x.Namespace, Action: action, TargetType: "stack", TargetID: x.ID, Details: d}
}

// holds is the SQL condition for a grant that is active at the time of its two last arguments and covers a target, a namespace and a
// product (GRT-017).
const holds = `target_id=? AND namespace_id=? AND product_id=? AND status IN ('approved','active') AND starts_at<=? AND expires_at>?`

// enter is the front door to prod (GRT-010, GRT-011, GRT-030). Off prod everybody with the role passes, and a break-glass session
// passes without a grant (GRT-016). Everybody else needs an active grant for exactly this target, namespace and product; a token uses
// its owner's (GRT-015).
func (s *server) enter(p caller, x Stack, e audit.Event) (pass, error) {
	switch {
	case x.Tier != prod:
		return pass{}, nil
	case p.BreakGlass:
		return pass{bypass: methodGlass}, nil
	}
	now := store.Ts(s.now())
	id, err := store.Value[string](s.db, `SELECT id FROM access_grant WHERE requester_id=? AND `+holds+` ORDER BY expires_at DESC LIMIT 1`,
		p.UserID, x.TargetID, x.NamespaceID, x.ProductID, now, now)
	if errors.Is(err, sql.ErrNoRows) {
		err = s.grantRequired(p, x)
	}
	if err != nil {
		return pass{}, denied(err, e)
	}
	return pass{grant: id}, nil
}

// grantRequired says what to ask for, who can approve it and what the caller has already asked for (GRT-030).
func (s *server) grantRequired(p caller, x Stack) error {
	no := forbid("grant_required", "prod-tier deployments need an active elevated-access grant")
	no.Scope = &GrantScope{Target: x.Target, Namespace: x.Namespace, Product: x.Product, Environment: x.Environment}
	no.RequestURL = "/access/request?" + url.Values{"namespace": {x.Namespace}, "target": {x.Target}}.Encode()
	var err error
	no.Approvers, err = store.Strings(s.db, `SELECT COALESCE(NULLIF(u.display_name,''),u.id) FROM product_owner o JOIN "user" u ON u.id=o.user_id WHERE o.product_id=?1 AND u.is_break_glass=0
		UNION ALL SELECT `+grantGroup+` FROM product pr, namespace n WHERE pr.id=?1 AND n.id=?2 AND `+grantGroup+`!=''`, x.ProductID, x.NamespaceID)
	if err != nil {
		return err
	}
	var pending OpenGrant
	err = s.db.QueryRow(`SELECT id,status FROM access_grant WHERE requester_id=? AND target_id=? AND namespace_id=? AND product_id=? AND status IN ('requested','approved','active')
		ORDER BY rowid DESC LIMIT 1`, p.UserID, x.TargetID, x.NamespaceID, x.ProductID).Scan(&pending.ID, &pending.Status)
	switch {
	case err == nil:
		no.PendingGrant = &pending
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	return no
}

// stillAllowed is the second look at the front door, when the worker starts (GRT-012, GRT-031). It returns the reason why a deployment
// may not run any more, or "".
func (s *server) stillAllowed(d Deployment, x Stack) (string, error) {
	if x.Tier != prod || d.GrantBypass != nil {
		return "", nil
	}
	if store.Text(d.ReleaseMode) == automatic {
		if x.Mode != automatic {
			return "release_mode_changed", nil
		}
		return "", nil
	}
	now := store.Ts(s.now())
	covers, err := store.Value[bool](s.db, `SELECT EXISTS (SELECT 1 FROM access_grant WHERE id=? AND `+holds+`)`, store.Text(d.GrantID), x.TargetID, x.NamespaceID, x.ProductID, now, now)
	if err == nil && !covers {
		return "grant_expired", nil
	}
	return "", err
}
