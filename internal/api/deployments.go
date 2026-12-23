package api

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/events"
	"github.com/KazzyAPI/control-8/internal/redact"
	"github.com/KazzyAPI/control-8/internal/store"
)

// The states of a deployment.
const (
	pendingApproval = "pending_approval"
	queued          = "queued"
	succeeded       = "succeeded"
	cancelled       = "cancelled"
	rejected        = "rejected"
)

// deployments reads whole deployments, deploymentHeads leaves out the output (AUTH-043). What Git and pipelines ask for is stored with
// the trigger manual, because the CHECK of that column is older than both.
var (
	deployments     = deploymentTable("d.output")
	deploymentHeads = deploymentTable("NULL")
)

func deploymentTable(output string) store.Table[Deployment] {
	person := func(column string) string {
		return `COALESCE((SELECT NULLIF(display_name,'') FROM "user" WHERE id=` + column + `),(SELECT name FROM token WHERE id=` + column + `))`
	}
	return store.Table[Deployment]{
		Select: `SELECT d.id,n.slug,st.slug,p.slug,a.slug,e.name,d.action,CASE WHEN d.requested_by='git' THEN 'git' WHEN d.requested_by LIKE 'github:%' THEN 'pipeline' ELSE d.trigger END,
			r.number,st.runtime,COALESCE(r.safety_profile,st.safety_profile),` + store.Tier + `,d.status,d.requested_by,` + person("d.requested_by") + `,d.approved_by,` + person("d.approved_by") + `,
			d.grant_id,d.grant_bypass,d.reason,d.rollout,d.started_at,d.finished_at,d.error,d.release_mode,d.checks,d.scan_exception,` + output + `,d.stack_id,a.product_id,d.rowid
			FROM deployment d JOIN stack st ON st.id=d.stack_id JOIN namespace n ON n.id=st.namespace_id
			JOIN asset a ON a.id=st.asset_id JOIN product p ON p.id=a.product_id LEFT JOIN environment e ON e.id=st.environment_id
			LEFT JOIN target t ON t.id=st.target_id LEFT JOIN revision r ON r.id=d.revision_id`,
		Scan: func(row store.Row) (d Deployment, err error) {
			err = row.Scan(&d.ID, &d.Namespace, &d.Stack, &d.Product, &d.Application, &d.Environment, &d.Action, &d.Trigger,
				&d.Revision, &d.Runtime, &d.Profile, &d.Tier, &d.Status, &d.RequestedBy, &d.RequestedName, &d.ApprovedBy, &d.ApprovedName,
				&d.GrantID, &d.GrantBypass, &d.Reason, store.JSON(&d.Rollout), &d.StartedAt, &d.FinishedAt, &d.Error, &d.ReleaseMode, store.JSON(&d.Checks), &d.ScanException, &d.Output,
				&d.StackID, &d.ProductID, &d.Row)
			masked(d.Error)
			masked(d.Output)
			if d.Rollout != nil {
				for i := range d.Rollout.Workloads {
					masked(&d.Rollout.Workloads[i].Reason)
				}
			}
			return d, err
		},
	}
}

// masked removes credentials from free text that came out of a cluster (RED-020).
func masked(text *string) {
	if text != nil {
		*text = redact.Text(*text)
	}
}

// entry is an audit entry about the deployment, with what it ran on (GRT-014, PRD-024).
func (d Deployment) entry(action string, more audit.Details) audit.Event {
	more.Stack, more.Product, more.Action = d.Stack, d.Product, d.Action
	more.GrantID, more.GrantBypass, more.ReleaseMode, more.ScanException = store.Text(d.GrantID), store.Text(d.GrantBypass), store.Text(d.ReleaseMode), store.Text(d.ScanException)
	return audit.Event{Namespace: d.Namespace, Action: action, TargetType: "deployment", TargetID: d.ID, Details: more}
}

// publishDeployment announces a deployment as it is now, without its output (AUTH-043).
func (s *server) publishDeployment(id string) {
	d, err := deploymentHeads.One(s.db, `WHERE d.id=?`, id)
	if err != nil {
		s.log.Error("deployment not published", "deployment", id, "err", err)
		return
	}
	s.publish(events.Event{Type: "deployment.updated", Namespace: d.Namespace, Product: d.ProductID, Data: d})
}

// deployment finds the deployment of a route for a caller with at least the role min on its stack.
func (s *server) deployment(r *http.Request, p caller, min int, action string) (Deployment, error) {
	d, err := deployments.One(s.db, `WHERE d.id=?`, r.PathValue("id"))
	if err != nil {
		return d, missing(err, notFound())
	}
	if err := p.Need(min, d.Namespace, d.ProductID); err != nil {
		return d, denied(err, d.entry(action, audit.Details{}))
	}
	return d, nil
}

func (s *server) getDeployment(w http.ResponseWriter, r *http.Request, p caller) error {
	d, err := s.deployment(r, p, authz.Viewer, "deployment.get")
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, d)
}

func (s *server) listDeployments(w http.ResponseWriter, r *http.Request, p caller) error {
	x, err := s.stackFor(r, p, authz.Viewer, "deployment.list")
	if err != nil {
		return err
	}
	win, err := page(r)
	if err != nil {
		return err
	}
	before, err := win.number(newestFirst)
	if err != nil {
		return err
	}
	all, err := deploymentHeads.All(s.db, `WHERE d.stack_id=? AND d.rowid<? ORDER BY d.rowid DESC LIMIT ?`, x.ID, before, win.limit+1)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, pageOf(all, win, func(d Deployment) string { return strconv.FormatInt(d.Row, 10) }, every))
}

// currentDeployments lists the newest deployment of every stack the caller can see, and older ones that still wait for approval, newest
// first. A page about many stacks needs one request for it, not one per stack (API-010).
func (s *server) currentDeployments(w http.ResponseWriter, r *http.Request, p caller) error {
	win, err := page(r)
	if err != nil {
		return err
	}
	before, err := win.number(newestFirst)
	if err != nil {
		return err
	}
	all, err := deploymentHeads.All(s.db, `WHERE d.rowid<? AND st.state!='removed' AND d.rowid IN (SELECT max(rowid) FROM deployment GROUP BY stack_id
		UNION SELECT rowid FROM deployment WHERE status='pending_approval') ORDER BY d.rowid DESC`, before)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, pageOf(all, win, func(d Deployment) string { return strconv.FormatInt(d.Row, 10) }, func(d Deployment) (Deployment, bool) {
		return d, p.In(d.Namespace, d.ProductID) > authz.None
	}))
}

// gate is what a request to change a stack passes first: the stack can be deployed to, the caller confirmed its tier, may enter prod
// unless the environment releases on checks alone (D-158), and the cluster answers.
func (s *server) gate(p caller, x Stack, tier string, auto bool, e audit.Event) (through pass, err error) {
	switch {
	case x.State == removed:
		return through, stackRemoved()
	case x.ManagedBy == "argo":
		return through, failed(conflict("argo_managed", "asset is managed by Argo CD"), e)
	case tier != x.Tier:
		return through, bad("environment_tier_mismatch", "confirm_environment_tier must be "+x.Tier)
	}
	if !auto {
		if through, err = s.enter(p, x, e); err != nil {
			return through, err
		}
	}
	if !s.reachable(x.Target) {
		return through, unavailable("target_unreachable", "target is not reachable")
	}
	return through, nil
}

// order is a deployment to be filed. A teardown has no revision. approval means that somebody else has to agree first.
type order struct {
	action, trigger string
	revision        *Revision
	reason, by      string
	approval        bool
	pass            pass
}

func inProgress() *refusal {
	return conflict("deployment_in_progress", "the stack already has a queued or running deployment")
}

// file stores a deployment, records and publishes it, and starts it unless it waits for approval. The database allows one open
// deployment per stack (DOM-001).
func (s *server) file(x Stack, o order, record func(audit.Event)) (id, status string, err error) {
	id, status = auth.NewID("dep"), queued
	if o.approval {
		status = pendingApproval
	}
	var revision, checks *string
	if o.revision != nil {
		revision = &o.revision.ID
	}
	if o.pass.checks != nil {
		text := encode(o.pass.checks)
		checks = &text
	}
	now := store.Ts(s.now())
	if _, err := s.db.Exec(`INSERT INTO deployment(id,stack_id,revision_id,action,trigger,status,requested_by,reason,grant_id,grant_bypass,release_mode,checks,scan_exception,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, id, x.ID, revision, o.action, o.trigger, status, o.by, store.Null(o.reason), store.Null(o.pass.grant), store.Null(o.pass.bypass),
		store.Null(o.pass.mode), checks, store.Null(o.pass.exception), now, now); err != nil {
		return "", "", taken(err, inProgress())
	}
	e := o.pass.entry("deployment.request", x, audit.Details{Action: o.action, Status: status, RequestedBy: o.by})
	e.TargetType, e.TargetID = "deployment", id
	record(e)
	s.publishDeployment(id)
	if status == queued {
		s.dispatch(id)
	}
	return id, status, nil
}

// answerDeployment files a deployment for the person who asked for it.
func (s *server) answerDeployment(w http.ResponseWriter, r *http.Request, p caller, x Stack, o order) error {
	id, _, err := s.file(x, o, func(e audit.Event) { s.audit(r, p, e) })
	if err != nil {
		return failed(err, o.pass.entry("deployment.request", x, audit.Details{}))
	}
	d, err := deployments.One(s.db, `WHERE d.id=?`, id)
	if err != nil {
		return err
	}
	w.Header().Set("Location", "/api/v1/deployments/"+id)
	return writeJSON(w, http.StatusAccepted, d)
}

// requestDeployment applies a revision. After a failed rollback only an admin's deployment ends the freeze (K8S-055).
func (s *server) requestDeployment(w http.ResponseWriter, r *http.Request, p caller) error {
	const action = "deployment.request"
	x, err := s.stackFor(r, p, authz.Operator, action)
	if err != nil {
		return err
	}
	if x.Frozen && p.In(x.Namespace, x.ProductID) < authz.Admin {
		return frozen()
	}
	var in struct {
		Revision  int    `json:"revision"`
		Profile   string `json:"confirm_safety_profile"`
		Tier      string `json:"confirm_environment_tier"`
		Reason    string `json:"reason"`
		Repull    *bool  `json:"repull"`
		Exception string `json:"scan_exception"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	v, err := s.revision(x.ID, in.Revision)
	if err != nil {
		return missing(err, noSuch("revision"))
	}
	e, auto := x.entry(action, audit.Details{}), x.automatic(v.Profile)
	through, err := s.gate(p, x, in.Tier, auto, e)
	if err != nil {
		return err
	}
	if in.Profile != v.Profile {
		return bad("safety_profile_mismatch", "confirm_safety_profile must be "+v.Profile)
	}
	res, err := s.evaluate(x, v)
	if err != nil {
		return err
	}
	if !res.Allowed {
		e.Details.Violations = res.Rules()
		return failed(violates(res), e)
	}
	second, err := s.examine(r.Context(), x, v, in.Exception, &through)
	if err != nil {
		return failed(err, e)
	}
	return s.answerDeployment(w, r, p, x, order{action: "apply", trigger: "manual", revision: &v, reason: in.Reason, by: p.ID,
		approval: res.RequiresApproval || second || x.Tier == prod && !auto, pass: through})
}

// teardown removes what a stack runs. It takes a reason, and somebody's approval when there is a database (POL-R10). Confirming the tier
// is optional here, but a wrong one is refused.
func (s *server) teardown(w http.ResponseWriter, r *http.Request, p caller, x Stack) error {
	in := struct {
		Reason string `json:"reason"`
		Tier   string `json:"confirm_environment_tier"`
	}{Tier: x.Tier}
	if x.State == removed {
		return stackRemoved()
	}
	if err := decodeOptional(w, r, &in); err != nil {
		return err
	}
	if strings.TrimSpace(in.Reason) == "" {
		return invalid("reason is required for teardown")
	}
	through, err := s.gate(p, x, in.Tier, false, x.entry("deployment.request", audit.Details{}))
	if err != nil {
		return err
	}
	rules, err := s.rules(x.NamespaceID)
	if err != nil {
		return err
	}
	was, err := s.desired(x)
	if err != nil {
		return err
	}
	return s.answerDeployment(w, r, p, x, order{action: "teardown", trigger: "manual", reason: in.Reason, by: p.ID,
		approval: rules.ProtectedDBApproval && was != nil && len(was.Databases) > 0, pass: through})
}

// samePerson reports whether actor, a user or a token, is the caller. A person and their tokens are one (DOM-004).
func (s *server) samePerson(p caller, actor string) (bool, error) {
	if p.ID == actor {
		return true, nil
	}
	if p.UserID == "" {
		return false, nil
	}
	return store.Value[bool](s.db, `SELECT ?1=?2 OR EXISTS (SELECT 1 FROM token t JOIN "user" u ON u.subject=t.owner_sub WHERE t.id=?1 AND u.id=?2)`, actor, p.UserID)
}

// approveDeployment starts a waiting deployment. The approver is somebody else than the requester (DOM-004) and enters prod on a grant of
// their own (GRT-010), except where the environment releases automatically: there the second person is only for a database change or a
// scan exception (D-158).
func (s *server) approveDeployment(w http.ResponseWriter, r *http.Request, p caller) error {
	const action = "deployment.approve"
	d, err := s.deployment(r, p, authz.Admin, action)
	if err != nil {
		return err
	}
	if d.Status != pendingApproval {
		return conflict("invalid_state", "deployment is not pending approval")
	}
	own, err := s.samePerson(p, d.RequestedBy)
	if err != nil {
		return err
	}
	if own {
		return denied(forbid("self_approval", "the approver must differ from the requester"), d.entry(action, audit.Details{}))
	}
	e := d.entry(action, audit.Details{})
	if store.Text(d.ReleaseMode) != automatic {
		x, err := s.stackByID(d.StackID)
		if err != nil {
			return err
		}
		through, err := s.enter(p, x, e)
		if err != nil {
			return err
		}
		e.Details.GrantID, e.Details.GrantBypass = through.grant, through.bypass
	}
	n, err := store.Exec(s.db, `UPDATE deployment SET status='queued',approved_by=?,updated_at=? WHERE id=? AND status='pending_approval'`, p.ID, store.Ts(s.now()), d.ID)
	if err != nil {
		return failed(taken(err, inProgress()), e)
	}
	if n == 0 {
		return conflict("invalid_state", "deployment is not pending approval")
	}
	s.audit(r, p, e)
	s.publishDeployment(d.ID)
	s.dispatch(d.ID)
	return s.showDeployment(w, d.ID)
}

func (s *server) showDeployment(w http.ResponseWriter, id string) error {
	d, err := deployments.One(s.db, `WHERE d.id=?`, id)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, d)
}

func (s *server) rejectDeployment(w http.ResponseWriter, r *http.Request, p caller) error {
	d, err := s.deployment(r, p, authz.Admin, "deployment.reject")
	if err != nil {
		return err
	}
	reason, err := required(w, r)
	if err != nil {
		return err
	}
	return s.end(w, r, p, d, rejected, "rejected: "+reason, pendingApproval)
}

// cancelDeployment is for the requester and for admins.
func (s *server) cancelDeployment(w http.ResponseWriter, r *http.Request, p caller) error {
	d, err := s.deployment(r, p, authz.Operator, "deployment.cancel")
	if err != nil {
		return err
	}
	own, err := s.samePerson(p, d.RequestedBy)
	if err != nil {
		return err
	}
	if !own && p.In(d.Namespace, d.ProductID) < authz.Admin {
		return denied(authz.ErrForbidden, d.entry("deployment.cancel", audit.Details{}))
	}
	return s.end(w, r, p, d, cancelled, "", pendingApproval, queued)
}

// end closes a deployment that has not started. The worker may start it at the same moment; then it is too late.
func (s *server) end(w http.ResponseWriter, r *http.Request, p caller, d Deployment, status, why string, from ...string) error {
	e := d.entry("deployment.reject", audit.Details{Status: d.Status})
	if status == cancelled {
		e.Action = "deployment.cancel"
	}
	late := failed(conflict("invalid_state", "deployment cannot be "+status+" in its current state"), e)
	if !slices.Contains(from, d.Status) {
		return late
	}
	now := store.Ts(s.now())
	n, err := store.Exec(s.db, `UPDATE deployment SET status=?1,finished_at=?2,error=?3,updated_at=?2 WHERE id=?4 AND status=?5`, status, now, store.Null(why), d.ID, d.Status)
	if err != nil {
		return err
	}
	if n == 0 {
		return late
	}
	e.Details.Status = status
	s.audit(r, p, e)
	s.publishDeployment(d.ID)
	return s.showDeployment(w, d.ID)
}
