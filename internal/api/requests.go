package api

import (
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/events"
	"github.com/KazzyAPI/control-8/internal/store"
)

// requestTTL is how long an access request waits before it is cancelled (MEM-009).
const requestTTL = 30 * 24 * time.Hour

var requests = store.Table[AccessRequest]{
	Select: `SELECT q.id,pr.slug,q.requester_id,COALESCE(NULLIF(asker.display_name,''),q.requester_id),asker.email,q.reason,q.requested_role,q.status,q.decided_by,
		CASE WHEN q.status!='requested' THEN q.updated_at END,q.decision_note,q.granted_role,q.created_at,pr.id,COALESCE(pr.approver_group,''),
		q.status='requested' AND ` + nobodyElse("q.requester_id", "pr.approver_group") + `
		FROM product_access_request q JOIN product pr ON pr.id=q.product_id LEFT JOIN "user" asker ON asker.id=q.requester_id`,
	Scan: func(r store.Row) (q AccessRequest, err error) {
		err = r.Scan(&q.ID, &q.Product, &q.Requester.ID, &q.Requester.Name, &q.Requester.Email, &q.Reason, &q.Role, &q.Status, &q.DecidedBy,
			&q.DecidedAt, &q.Note, &q.GrantedRole, &q.CreatedAt, &q.approvers.product, &q.approvers.group, &q.approvers.alone)
		q.Fallback = q.approvers.alone
		return q, err
	},
}

func (s *server) accessRequests(where string, args ...any) ([]AccessRequest, error) {
	return requests.All(s.db, where, args...)
}

// requestChanged publishes a request as it is now, sends its notice when event is set (MEM-012), and returns it.
func (s *server) requestChanged(id, event string) (AccessRequest, error) {
	q, err := requests.One(s.db, `WHERE q.id=?`, id)
	if err != nil {
		return q, err
	}
	s.publish(events.Event{Type: "product_access_request.updated", Product: q.approvers.product, Requester: q.Requester.ID, Group: q.approvers.group, Data: q})
	if event == "" || s.cfg.WebhookURL == "" {
		return q, nil
	}
	emails, err := store.Strings(s.db, `SELECT u.email FROM product_owner o JOIN "user" u ON u.id=o.user_id WHERE o.product_id=? AND u.is_break_glass=0 AND u.email!='' ORDER BY u.id`, q.approvers.product)
	if err != nil {
		return q, err
	}
	s.notify(notice{Event: "product_access." + event, AccessRequest: &requestNotice{AccessRequest: q, OwnerEmails: emails, ApproverGroup: store.Null(q.approvers.group)}})
	return q, nil
}

// answerRequest is requestChanged for the person who changed it.
func (s *server) answerRequest(w http.ResponseWriter, status int, id, event string) error {
	q, err := s.requestChanged(id, event)
	if err != nil {
		return err
	}
	return writeJSON(w, status, q)
}

// requestAccess asks for a higher role on a product that the caller is in already (D-166, MEM-009).
func (s *server) requestAccess(w http.ResponseWriter, r *http.Request, p caller) error {
	if err := personal(p, "ask for a product role"); err != nil {
		return err
	}
	x, err := s.product(r, p, authz.Viewer, "product_access.request")
	if err != nil {
		return err
	}
	var in struct {
		Reason string `json:"reason"`
		Role   string `json:"requested_role"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if in.Role == "" {
		in.Role = "operator"
	}
	rank := authz.Rank(in.Role)
	switch {
	case x.Builtin || !sized(in.Reason, 10, 500) || rank != authz.Viewer && rank != authz.Operator:
		return invalid("reason must be 10..500 characters; requested_role viewer or operator; the built-in product has no membership")
	case p.In("", x.ID) >= rank:
		return conflict("already_member", "you already have this role on the product")
	}
	id, now := auth.NewID("par"), store.Ts(s.now())
	e := audit.Event{Action: "product_access.request", TargetType: "product", TargetID: x.ID, Details: audit.Details{Product: x.Slug, RequestedRole: in.Role}}
	if _, err := s.db.Exec(`INSERT INTO product_access_request(id,product_id,requester_id,reason,requested_role,status,created_at,updated_at) VALUES(?,?,?,?,?,'requested',?,?)`,
		id, x.ID, p.UserID, in.Reason, in.Role, now, now); err != nil {
		return failed(taken(err, conflict("request_exists", "you already have an open request for this product")), e)
	}
	e.TargetType, e.TargetID = "product_access_request", id
	s.audit(r, p, e)
	w.Header().Set("Location", "/api/v1/access-requests/mine")
	return s.answerRequest(w, http.StatusCreated, id, "requested")
}

func (s *server) listProductRequests(w http.ResponseWriter, r *http.Request, p caller) error {
	x, err := s.product(r, p, authz.Viewer, "product_access.list")
	if err != nil {
		return err
	}
	if !p.Global() && !p.approves(x.ID, store.Text(x.Approvers)) {
		return denied(forbid("forbidden", "only approvers see access requests"),
			audit.Event{Action: "product_access.list", TargetType: "product", TargetID: x.ID, Details: audit.Details{Product: x.Slug}})
	}
	all, err := s.accessRequests(`WHERE q.product_id=?1 AND (?2='' OR q.status=?2) ORDER BY q.rowid DESC`, x.ID, r.URL.Query().Get("status"))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, List[AccessRequest]{Items: all})
}

func (s *server) myRequests(w http.ResponseWriter, _ *http.Request, p caller) error {
	mine, err := s.accessRequests(`WHERE q.requester_id=? ORDER BY q.rowid DESC`, p.UserID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, List[AccessRequest]{Items: mine})
}

// requestToDecide finds the request of a route for somebody who may decide it, with the audit entry of the decision.
func (s *server) requestToDecide(r *http.Request, p caller, action string) (AccessRequest, audit.Event, error) {
	q, err := requests.One(s.db, `WHERE q.id=?`, r.PathValue("id"))
	if err != nil {
		return q, audit.Event{}, missing(err, notFound())
	}
	e := audit.Event{Action: action, TargetType: "product_access_request", TargetID: q.ID, Details: audit.Details{Product: q.Product, Requester: q.Requester.ID}}
	if err := p.decidable(q.approvers, q.Requester.ID, q.Status, e); err != nil {
		return q, e, err
	}
	e.Details.ApprovedAsFallback = !p.approves(q.approvers.product, q.approvers.group)
	return q, e, nil
}

// closeRequest ends an open request. It refuses one that somebody else has closed in the meantime.
func (s *server) closeRequest(db store.Queryer, id, status, by, role, note string) error {
	n, err := store.Exec(db, `UPDATE product_access_request SET status=?,decided_by=?,decision_note=?,granted_role=?,updated_at=? WHERE id=? AND status='requested'`,
		status, by, store.Null(note), store.Null(role), store.Ts(s.now()), id)
	if err == nil && n == 0 {
		return undecided()
	}
	return err
}

func (s *server) approveRequest(w http.ResponseWriter, r *http.Request, p caller) error {
	q, e, err := s.requestToDecide(r, p, "product_access.approve")
	if err != nil {
		return err
	}
	in := struct {
		Role string `json:"granted_role"`
		Note string `json:"note"`
	}{Role: q.Role}
	if err := decodeOptional(w, r, &in); err != nil {
		return err
	}
	if rank := authz.Rank(in.Role); rank < authz.Viewer || rank > authz.Rank(q.Role) || !sized(in.Note, 0, 500) {
		return invalid("granted_role may lower the request (viewer or operator), never raise it; note is at most 500 characters")
	}
	err = store.Tx(s.db, func(tx *sql.Tx) error {
		if err := s.closeRequest(tx, q.ID, "approved", p.UserID, in.Role, in.Note); err != nil {
			return err
		}
		_, err := tx.Exec(joinProduct+` WHERE role_binding.role='viewer'`, auth.NewID("rb"), q.Requester.ID, q.approvers.product, in.Role, p.UserID)
		return err
	})
	if err != nil {
		return err
	}
	e.Details.GrantedRole = in.Role
	s.audit(r, p, e)
	s.publishMembership(ProductBase{ID: q.approvers.product, Slug: q.Product}, q.Requester.ID, &in.Role)
	return s.answerRequest(w, http.StatusOK, q.ID, "approved")
}

func (s *server) denyRequest(w http.ResponseWriter, r *http.Request, p caller) error {
	q, e, err := s.requestToDecide(r, p, "product_access.deny")
	if err != nil {
		return err
	}
	note, err := denial(w, r)
	if err != nil {
		return err
	}
	if err := s.closeRequest(s.db, q.ID, "denied", p.UserID, "", note); err != nil {
		return err
	}
	s.audit(r, p, e)
	return s.answerRequest(w, http.StatusOK, q.ID, "denied")
}

// denial reads the note that has to come with a no.
func denial(w http.ResponseWriter, r *http.Request) (string, error) {
	var in struct {
		Note string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		return "", err
	}
	if strings.TrimSpace(in.Note) == "" || !sized(in.Note, 1, 500) {
		return "", invalid("note is required (at most 500 characters)")
	}
	return in.Note, nil
}

func (s *server) cancelRequest(w http.ResponseWriter, r *http.Request, p caller) error {
	q, err := requests.One(s.db, `WHERE q.id=?`, r.PathValue("id"))
	if err != nil {
		return missing(err, notFound())
	}
	e := audit.Event{Action: "product_access.cancel", TargetType: "product_access_request", TargetID: q.ID, Details: audit.Details{Product: q.Product}}
	if p.UserID != q.Requester.ID {
		return denied(forbid("forbidden", "only the requester cancels a request"), e)
	}
	if err := s.closeRequest(s.db, q.ID, "cancelled", p.UserID, "", ""); err != nil {
		return err
	}
	s.audit(r, p, e)
	return s.answerRequest(w, http.StatusOK, q.ID, "")
}

// cancelOldRequests cancels the requests that nobody decided in time (MEM-009).
func (s *server) cancelOldRequests() error {
	now := s.now()
	ids, err := store.Strings(s.db, `UPDATE product_access_request SET status='cancelled',updated_at=? WHERE status='requested' AND created_at<=? RETURNING id`,
		store.Ts(now), store.Ts(now.Add(-requestTTL)))
	if err != nil {
		return err
	}
	for _, id := range ids {
		q, err := s.requestChanged(id, "")
		if err != nil {
			return err
		}
		s.system(audit.Event{Action: "product_access.cancel", TargetType: "product_access_request", TargetID: id, Details: audit.Details{Product: q.Product, Reason: "expired"}})
	}
	return nil
}
