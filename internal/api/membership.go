package api

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/events"
	"github.com/KazzyAPI/control-8/internal/store"
)

const requestTTL = 30 * 24 * time.Hour // MEM-009: open requests older than this auto-cancel

func (s *server) membershipRoutes(reg func(string, http.HandlerFunc)) {
	const pr = "/api/v1/products/{product}"
	reg("GET "+pr+"/members", s.api(s.listMembers))
	reg("PUT "+pr+"/members/{user}", s.api(s.setMember))
	reg("DELETE "+pr+"/members/{user}", s.api(s.removeMember))
	reg("GET "+pr+"/owners", s.api(s.listOwners))
	reg("POST "+pr+"/owners", s.api(s.addOwner))
	reg("DELETE "+pr+"/owners/{user}", s.api(s.removeOwner))
	reg("GET "+pr+"/access-requests", s.api(s.listProductRequests))
	reg("POST "+pr+"/access-requests", s.api(s.requestAccess))
	reg("GET /api/v1/access-requests/mine", s.api(s.myRequests))
	reg("POST /api/v1/access-requests/{id}/approve", s.api(s.approveRequest))
	reg("POST /api/v1/access-requests/{id}/deny", s.api(s.denyRequest))
	reg("POST /api/v1/access-requests/{id}/cancel", s.api(s.cancelRequest))
	reg("GET /api/v1/users", s.api(s.searchUsers))
}

// --- people and approver sets ---

// userRef is the User shape; unknown ids still resolve to {id}.
func (s *server) userRef(id string) map[string]any {
	var name string
	var email *string
	s.db.QueryRow(`SELECT display_name,email FROM "user" WHERE id=?`, id).Scan(&name, &email)
	if name == "" {
		name = id
	}
	return map[string]any{"id": id, "display_name": name, "email": email}
}

func (s *server) userExists(id string) bool {
	var n int
	s.db.QueryRow(`SELECT count(*) FROM "user" WHERE id=? AND is_break_glass=0`, id).Scan(&n)
	return n == 1
}

func (s *server) ids(q string, args ...any) []string {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		rows.Scan(&id)
		out = append(out, id)
	}
	return out
}

func (s *server) ownerIDs(prodID string) []string {
	return s.ids(`SELECT o.user_id FROM product_owner o JOIN "user" u ON u.id=o.user_id WHERE o.product_id=? AND u.is_break_glass=0 ORDER BY o.user_id`, prodID)
}

func (s *server) groupMemberIDs(group string) []string {
	if group == "" {
		return nil
	}
	return s.ids(`SELECT id FROM "user" WHERE is_break_glass=0 AND EXISTS (SELECT 1 FROM json_each(groups) WHERE value=?) ORDER BY id`, group)
}

func (s *server) isOwner(uid, prodID string) bool {
	var n int
	s.db.QueryRow(`SELECT count(*) FROM product_owner WHERE product_id=? AND user_id=?`, prodID, uid).Scan(&n)
	return n > 0
}

// approverParts are the two approver sources (MEM-007): a product's owners and approver_group members; for the
// built-in `unassigned` product only the namespace group (group passed in by the caller).
func (s *server) approverParts(prodID string, builtin bool, group string) (owners, members []string) {
	if !builtin {
		owners = s.ownerIDs(prodID)
	}
	return owners, s.groupMemberIDs(group)
}

// decideCheck is the shared approver gate (MEM-007/008): "" = may decide, else the 403 code. fallback is true when
// the approver set minus the requester is empty and a global_admin decides.
func (s *server) decideCheck(p *auth.Principal, owners, members []string, requester string) (code string, fallback bool) {
	switch {
	case p.IsToken():
		return "token_not_allowed", false
	case p.BreakGlass:
		return "break_glass_not_allowed", false
	case slices.Contains(owners, p.UserID) || slices.Contains(members, p.UserID):
		if p.UserID == requester {
			return "self_approval", false
		}
		return "", false
	case len(authz.ApproverSet(owners, members, requester)) == 0 && p.UserID != requester && authz.Effective(s.db, p, "") == 4:
		return "", true
	}
	return "forbidden", false
}

// inApprovers: the caller is an owner or approver-group member (requester included; used for visibility and queues).
func (s *server) inApprovers(p *auth.Principal, owners, members []string) bool {
	return !p.IsToken() && !p.BreakGlass && (slices.Contains(owners, p.UserID) || slices.Contains(members, p.UserID))
}

func (s *server) isGA(p *auth.Principal) bool { return authz.Effective(s.db, p, "") == 4 }

func noToken(w http.ResponseWriter, p *auth.Principal) bool {
	if p.IsToken() {
		problem(w, 403, "token_not_allowed", "tokens cannot manage membership")
		return true
	}
	return false
}

func (s *server) publishMembership(prod prodRec, user, role string) {
	var r any
	if role != "" {
		r = role
	}
	s.publish(events.Event{Type: "product_membership.updated", At: s.now(), Product: prod.ID, Requester: user,
		Data: map[string]any{"product": prod.Slug, "user": user, "role": r}})
}

// --- members ---

func (s *server) listMembers(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	x, ok := s.loadProduct(w, r, p, "viewer", "product_member.list")
	if !ok {
		return
	}
	if s.prodRole(p, x.ID) == 0 { // a namespace viewer of an unassigned product is no member
		problem(w, 404, "not_found", "not found")
		return
	}
	items := []map[string]any{}
	for _, id := range s.ownerIDs(x.ID) {
		items = append(items, map[string]any{"user": s.userRef(id), "role": "admin", "via": "owner", "group": nil})
	}
	rows, _ := s.db.Query(`SELECT user_id,idp_group,role FROM role_binding WHERE product_id=? ORDER BY role,user_id,idp_group`, x.ID)
	type b struct {
		u, g *string
		role string
	}
	var bs []b
	for rows != nil && rows.Next() {
		var v b
		rows.Scan(&v.u, &v.g, &v.role)
		bs = append(bs, v)
	}
	if rows != nil {
		rows.Close()
	}
	for _, v := range bs {
		switch {
		case v.u != nil:
			items = append(items, map[string]any{"user": s.userRef(*v.u), "role": v.role, "via": "user", "group": nil})
		case v.g != nil:
			for _, id := range s.groupMemberIDs(*v.g) {
				items = append(items, map[string]any{"user": s.userRef(id), "role": v.role, "via": "group", "group": *v.g})
			}
		}
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

// manager checks MEM-004 for member changes: owners and global_admin up to admin, product admins up to operator.
func (s *server) manageMember(w http.ResponseWriter, r *http.Request, p *auth.Principal, action string) (x prodRec, uid string, full, ok bool) {
	if noToken(w, p) {
		return
	}
	x, ok = s.loadProduct(w, r, p, "admin", action)
	if !ok {
		return
	}
	if x.Builtin {
		problem(w, 400, "invalid_body", "the built-in product has no members")
		return x, "", false, false
	}
	uid = r.PathValue("user")
	full = s.isGA(p) || s.isOwner(p.UserID, x.ID)
	return x, uid, full, true
}

func (s *server) directRole(uid, prodID string) (id, role string) {
	s.db.QueryRow(`SELECT id,role FROM role_binding WHERE user_id=? AND product_id=?`, uid, prodID).Scan(&id, &role)
	return
}

// grantMembership upserts the direct binding, never lowering an existing role unless lower is set.
func (s *server) grantMembership(prodID, uid, role, by string, lower bool) {
	id, cur := s.directRole(uid, prodID)
	switch {
	case id == "":
		s.db.Exec(`INSERT INTO role_binding(id,user_id,product_id,role,added_by) VALUES(?,?,?,?,?)`, auth.NewID("rb"), uid, prodID, role, by)
	case lower || authz.Rank(role) > authz.Rank(cur):
		s.db.Exec(`UPDATE role_binding SET role=?,added_by=? WHERE id=?`, role, by, id)
	}
}

func (s *server) setMember(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	x, uid, full, ok := s.manageMember(w, r, p, "product_member.set")
	if !ok {
		return
	}
	var in struct{ Role string }
	if !decode(w, r, &in) {
		return
	}
	if !slices.Contains([]string{"viewer", "operator", "admin"}, in.Role) || !s.userExists(uid) {
		problem(w, 400, "invalid_body", "role must be viewer, operator or admin and the user must exist")
		return
	}
	_, cur := s.directRole(uid, x.ID)
	if !full && (in.Role == "admin" || authz.Rank(cur) >= 3 || s.isOwner(uid, x.ID)) { // MEM-004
		s.audit(r, p, "product_member.set", "product", x.ID, "denied", map[string]any{"product": x.Slug, "user": uid})
		problem(w, 403, "forbidden", "product admins manage members up to operator; owners manage admins")
		return
	}
	s.grantMembership(x.ID, uid, in.Role, p.UserID, true)
	s.audit(r, p, "product_member.set", "product", x.ID, "success", map[string]any{"product": x.Slug, "user": uid, "role": in.Role})
	s.publishMembership(x, uid, in.Role)
	writeJSON(w, 200, map[string]any{"user": s.userRef(uid), "role": in.Role, "via": "user", "group": nil})
}

func (s *server) removeMember(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	x, uid, full, ok := s.manageMember(w, r, p, "product_member.remove")
	if !ok {
		return
	}
	id, cur := s.directRole(uid, x.ID)
	if id == "" {
		problem(w, 404, "not_found", "not a direct member")
		return
	}
	if !full && authz.Rank(cur) >= 3 {
		s.audit(r, p, "product_member.remove", "product", x.ID, "denied", map[string]any{"product": x.Slug, "user": uid})
		problem(w, 403, "forbidden", "only owners remove admins")
		return
	}
	s.db.Exec(`DELETE FROM role_binding WHERE id=?`, id)
	s.audit(r, p, "product_member.remove", "product", x.ID, "success", map[string]any{"product": x.Slug, "user": uid})
	s.revokeMemberGrants(r, p, x, uid) // MEM-013
	s.publishMembership(x, uid, "")
	w.WriteHeader(204)
}

// revokeMemberGrants revokes the user's open EA grants on the product (MEM-013).
func (s *server) revokeMemberGrants(r *http.Request, p *auth.Principal, x prodRec, uid string) {
	now := store.Ts(s.now())
	for _, id := range s.ids(`SELECT id FROM access_grant WHERE requester_id=? AND product_id=? AND status IN ('requested','approved','active')`, uid, x.ID) {
		if res, _ := s.db.Exec(`UPDATE access_grant SET status='revoked',revoked_by=?,revoked_at=?,revoke_reason='membership_removed',updated_at=? WHERE id=? AND status IN ('requested','approved','active')`,
			p.ID, now, now, id); res != nil {
			if n, _ := res.RowsAffected(); n == 1 {
				s.audit(r, p, "access_grant.revoke", "access_grant", id, "success", map[string]any{"reason": "membership_removed", "product": x.Slug})
				s.publishGrant(id, "revoked")
			}
		}
	}
}

// --- owners ---

func (s *server) listOwners(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	x, ok := s.loadProduct(w, r, p, "viewer", "product_owner.list")
	if !ok {
		return
	}
	if s.prodRole(p, x.ID) == 0 {
		problem(w, 404, "not_found", "not found")
		return
	}
	items := []map[string]any{}
	for _, id := range s.ownerIDs(x.ID) {
		items = append(items, s.userRef(id))
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

// ownerAdmin: owners and global_admin only (MEM-004/005).
func (s *server) ownerAdmin(w http.ResponseWriter, r *http.Request, p *auth.Principal, action string) (prodRec, bool) {
	if noToken(w, p) {
		return prodRec{}, false
	}
	x, ok := s.loadProduct(w, r, p, "admin", action)
	if !ok {
		return x, false
	}
	if x.Builtin || !s.isGA(p) && !s.isOwner(p.UserID, x.ID) {
		s.audit(r, p, action, "product", x.ID, "denied", map[string]any{"product": x.Slug})
		problem(w, 403, "forbidden", "only owners or global_admin manage owners")
		return x, false
	}
	return x, true
}

func (s *server) addOwner(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	x, ok := s.ownerAdmin(w, r, p, "product.owner_add")
	if !ok {
		return
	}
	var in struct{ User string }
	if !decode(w, r, &in) {
		return
	}
	if !s.userExists(in.User) {
		problem(w, 400, "invalid_body", "no such user")
		return
	}
	s.db.Exec(`INSERT OR IGNORE INTO product_owner(product_id,user_id,added_by,added_at) VALUES(?,?,?,?)`, x.ID, in.User, p.UserID, store.Ts(s.now()))
	s.audit(r, p, "product.owner_add", "product", x.ID, "success", map[string]any{"product": x.Slug, "user": in.User})
	s.publishProduct(x)
	s.publishMembership(x, in.User, "admin")
	writeJSON(w, 201, s.userRef(in.User))
}

func (s *server) removeOwner(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	x, ok := s.ownerAdmin(w, r, p, "product.owner_remove")
	if !ok {
		return
	}
	uid := r.PathValue("user")
	if !s.isOwner(uid, x.ID) {
		problem(w, 404, "not_found", "not an owner")
		return
	}
	if len(s.ids(`SELECT user_id FROM product_owner WHERE product_id=?`, x.ID)) == 1 { // MEM-006
		s.audit(r, p, "product.owner_remove", "product", x.ID, "failed", map[string]any{"product": x.Slug, "reason": "last_owner"})
		problem(w, 409, "last_owner", "the last owner cannot be removed; add another owner first")
		return
	}
	s.db.Exec(`DELETE FROM product_owner WHERE product_id=? AND user_id=?`, x.ID, uid)
	s.audit(r, p, "product.owner_remove", "product", x.ID, "success", map[string]any{"product": x.Slug, "user": uid})
	s.publishProduct(x)
	s.publishMembership(x, uid, "")
	w.WriteHeader(204)
}

// --- access requests ---

type reqRec struct {
	ID, ProdID, Product, Requester, Reason, Role, Status, Created, Updated string
	DecidedBy, Note, Granted                                                *string
	Group                                                                   *string
	Builtin                                                                 bool
}

const reqSel = `SELECT q.id,q.product_id,pr.slug,q.requester_id,q.reason,q.requested_role,q.status,q.created_at,q.updated_at,q.decided_by,q.decision_note,q.granted_role,pr.approver_group,pr.builtin
	FROM product_access_request q JOIN product pr ON pr.id=q.product_id `

func scanReq(row interface{ Scan(...any) error }) (q reqRec, err error) {
	err = row.Scan(&q.ID, &q.ProdID, &q.Product, &q.Requester, &q.Reason, &q.Role, &q.Status, &q.Created, &q.Updated, &q.DecidedBy, &q.Note, &q.Granted, &q.Group, &q.Builtin)
	return
}

func (s *server) reqs(where string, args ...any) []reqRec {
	rows, err := s.db.Query(reqSel+where, args...)
	if err != nil {
		return nil
	}
	var out []reqRec
	for rows.Next() {
		q, _ := scanReq(rows)
		out = append(out, q)
	}
	rows.Close()
	return out
}

func (s *server) loadReq(id string) (reqRec, bool) {
	q, err := scanReq(s.db.QueryRow(reqSel+`WHERE q.id=?`, id))
	return q, err == nil
}

func (s *server) reqJSON(q reqRec) map[string]any {
	var decidedAt any
	if q.Status != "requested" {
		decidedAt = q.Updated
	}
	owners, members := s.approverParts(q.ProdID, q.Builtin, ptrStr(q.Group))
	return map[string]any{"id": q.ID, "product": q.Product, "requester": s.userRef(q.Requester), "reason": q.Reason, "requested_role": q.Role,
		"status": q.Status, "fallback_required": q.Status == "requested" && len(authz.ApproverSet(owners, members, q.Requester)) == 0,
		"decided_by": q.DecidedBy, "decided_at": decidedAt, "decision_note": q.Note, "granted_role": q.Granted, "created_at": q.Created}
}

func (s *server) publishReq(q reqRec) {
	s.publish(events.Event{Type: "product_access_request.updated", At: s.now(), Product: q.ProdID, Requester: q.Requester, Data: s.reqJSON(q)})
}

// hookReq is the MEM-012 webhook: product, owners' emails, approver group.
func (s *server) hookReq(event string, q reqRec) {
	var emails []string
	for _, id := range s.ownerIDs(q.ProdID) {
		if e, _ := s.userRef(id)["email"].(*string); e != nil {
			emails = append(emails, *e)
		}
	}
	j := s.reqJSON(q)
	j["owner_emails"], j["approver_group"] = emails, q.Group
	s.hook(event, "access_request", j)
}

func (s *server) requestAccess(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	if noToken(w, p) {
		return
	}
	x, err := s.productBySlug(r.PathValue("product"))
	if err != nil {
		problem(w, 404, "not_found", "not found")
		return
	}
	var in struct {
		Reason string `json:"reason"`
		Role   string `json:"requested_role"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Role == "" {
		in.Role = "operator"
	}
	switch {
	case x.Builtin || utf8Len(in.Reason) < 10 || utf8Len(in.Reason) > 500 || in.Role != "viewer" && in.Role != "operator":
		problem(w, 400, "invalid_body", "reason must be 10..500 characters; requested_role viewer or operator; the built-in product has no membership")
		return
	case s.prodRole(p, x.ID) >= authz.Rank(in.Role):
		problem(w, 409, "already_member", "you already have this role on the product")
		return
	}
	id, now := auth.NewID("par"), store.Ts(s.now())
	if _, err := s.db.Exec(`INSERT INTO product_access_request(id,product_id,requester_id,reason,requested_role,status,created_at,updated_at) VALUES(?,?,?,?,?,'requested',?,?)`,
		id, x.ID, p.UserID, in.Reason, in.Role, now, now); err != nil {
		s.audit(r, p, "product_access.request", "product", x.ID, "failed", map[string]any{"product": x.Slug, "reason": "request_exists"})
		problem(w, 409, "request_exists", "you already have an open request for this product")
		return
	}
	s.audit(r, p, "product_access.request", "product_access_request", id, "success", map[string]any{"product": x.Slug, "requested_role": in.Role})
	q, _ := s.loadReq(id)
	s.publishReq(q)
	s.hookReq("product_access.requested", q)
	w.Header().Set("Location", "/api/v1/access-requests/mine")
	writeJSON(w, 201, s.reqJSON(q))
}

func (s *server) listProductRequests(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	x, ok := s.loadProduct(w, r, p, "viewer", "product_access.list")
	if !ok {
		return
	}
	owners, members := s.approverParts(x.ID, x.Builtin, ptrStr(x.Group))
	if s.prodRole(p, x.ID) == 0 || !s.isGA(p) && !s.inApprovers(p, owners, members) {
		s.audit(r, p, "product_access.list", "product", x.ID, "denied", map[string]any{"product": x.Slug})
		problem(w, 403, "forbidden", "only approvers see access requests")
		return
	}
	st := r.URL.Query().Get("status")
	items := []map[string]any{}
	for _, q := range s.reqs(`WHERE q.product_id=? AND (?='' OR q.status=?) ORDER BY q.rowid DESC`, x.ID, st, st) {
		items = append(items, s.reqJSON(q))
	}
	writeJSON(w, 200, map[string]any{"items": items, "next_cursor": nil})
}

func (s *server) myRequests(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	items := []map[string]any{}
	for _, q := range s.reqs(`WHERE q.requester_id=? ORDER BY q.rowid DESC`, p.UserID) {
		items = append(items, s.reqJSON(q))
	}
	writeJSON(w, 200, map[string]any{"items": items, "next_cursor": nil})
}

// decideReq is the shared front of approve and deny (MEM-007/008/009).
func (s *server) decideReq(w http.ResponseWriter, r *http.Request, p *auth.Principal, action string) (q reqRec, fallback, ok bool) {
	q, found := s.loadReq(r.PathValue("id"))
	if !found {
		problem(w, 404, "not_found", "not found")
		return
	}
	owners, members := s.approverParts(q.ProdID, q.Builtin, ptrStr(q.Group))
	code, fb := s.decideCheck(p, owners, members, q.Requester)
	if code != "" {
		s.audit(r, p, action, "product_access_request", q.ID, "denied", map[string]any{"reason": code, "product": q.Product})
		if code == "forbidden" && p.UserID != q.Requester && !s.inApprovers(p, owners, members) && s.prodRole(p, q.ProdID) == 0 {
			problem(w, 403, code, "only the product's approvers can decide access requests")
		} else {
			problem(w, 403, code, "not allowed to decide this request")
		}
		return
	}
	if q.Status != "requested" {
		problem(w, 409, "invalid_state", "request is not awaiting a decision")
		return
	}
	return q, fb, true
}

func (s *server) finishReq(w http.ResponseWriter, q reqRec, to string, p *auth.Principal, role, note string) bool {
	res, _ := s.db.Exec(`UPDATE product_access_request SET status=?,decided_by=?,decision_note=?,granted_role=?,updated_at=? WHERE id=? AND status='requested'`,
		to, p.UserID, emptyNil(note), emptyNil(role), store.Ts(s.now()), q.ID)
	if n, _ := res.RowsAffected(); n == 0 {
		problem(w, 409, "invalid_state", "request is not awaiting a decision")
		return false
	}
	return true
}

func (s *server) approveRequest(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	q, fb, ok := s.decideReq(w, r, p, "product_access.approve")
	if !ok {
		return
	}
	var in struct {
		Role string `json:"granted_role"`
		Note string `json:"note"`
	}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	if in.Role == "" {
		in.Role = q.Role
	}
	if (in.Role != "viewer" && in.Role != "operator") || authz.Rank(in.Role) > authz.Rank(q.Role) || utf8Len(in.Note) > 500 {
		problem(w, 400, "invalid_body", "granted_role may lower the request (viewer or operator), never raise it; note is at most 500 characters")
		return
	}
	if !s.finishReq(w, q, "approved", p, in.Role, in.Note) {
		return
	}
	s.grantMembership(q.ProdID, q.Requester, in.Role, p.UserID, false)
	d := map[string]any{"product": q.Product, "requester": q.Requester, "granted_role": in.Role}
	if fb {
		d["approved_as_fallback"] = true
	}
	s.audit(r, p, "product_access.approve", "product_access_request", q.ID, "success", d)
	q, _ = s.loadReq(q.ID)
	s.publishReq(q)
	s.publishMembership(prodRec{ID: q.ProdID, Slug: q.Product}, q.Requester, in.Role)
	s.hookReq("product_access.approved", q)
	writeJSON(w, 200, s.reqJSON(q))
}

func (s *server) denyRequest(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	q, fb, ok := s.decideReq(w, r, p, "product_access.deny")
	if !ok {
		return
	}
	var in struct{ Note string }
	if !decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Note) == "" || utf8Len(in.Note) > 500 {
		problem(w, 400, "invalid_body", "note is required (at most 500 characters)")
		return
	}
	if !s.finishReq(w, q, "denied", p, "", in.Note) {
		return
	}
	d := map[string]any{"product": q.Product, "requester": q.Requester}
	if fb {
		d["approved_as_fallback"] = true
	}
	s.audit(r, p, "product_access.deny", "product_access_request", q.ID, "success", d)
	q, _ = s.loadReq(q.ID)
	s.publishReq(q)
	s.hookReq("product_access.denied", q)
	writeJSON(w, 200, s.reqJSON(q))
}

func (s *server) cancelRequest(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	q, found := s.loadReq(r.PathValue("id"))
	if !found {
		problem(w, 404, "not_found", "not found")
		return
	}
	if p.UserID != q.Requester {
		s.audit(r, p, "product_access.cancel", "product_access_request", q.ID, "denied", map[string]any{"product": q.Product})
		problem(w, 403, "forbidden", "only the requester cancels a request")
		return
	}
	if !s.finishReq(w, q, "cancelled", p, "", "") {
		return
	}
	s.audit(r, p, "product_access.cancel", "product_access_request", q.ID, "success", map[string]any{"product": q.Product})
	q, _ = s.loadReq(q.ID)
	s.publishReq(q)
	writeJSON(w, 200, s.reqJSON(q))
}

// sweepRequests cancels requests open longer than requestTTL (MEM-009); called by the grant sweeper.
func (s *server) sweepRequests() {
	cut := store.Ts(s.now().Add(-requestTTL))
	for _, q := range s.reqs(`WHERE q.status='requested' AND q.created_at<=?`, cut) {
		res, _ := s.db.Exec(`UPDATE product_access_request SET status='cancelled',updated_at=? WHERE id=? AND status='requested'`, store.Ts(s.now()), q.ID)
		if n, _ := res.RowsAffected(); n == 1 {
			s.auditSystem("", "product_access.cancel", "product_access_request", q.ID, "success", map[string]any{"product": q.Product, "reason": "expired"})
			q, _ = s.loadReq(q.ID)
			s.publishReq(q)
		}
	}
}

// --- users, /me ---

// managesAProduct: global_admin, an owner, or a product admin somewhere (who may search users, 03 API table).
func (s *server) managesAProduct(p *auth.Principal) bool {
	if s.isGA(p) {
		return true
	}
	for _, id := range s.ids(`SELECT id FROM product WHERE builtin=0`) {
		if authz.EffectiveIn(s.db, p, "", id) >= 3 {
			return true
		}
	}
	return false
}

func (s *server) searchUsers(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	limit, _, ok := page(w, r)
	if !ok {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(q)) < 2 {
		problem(w, 400, "invalid_query", "q must be at least 2 characters")
		return
	}
	if p.IsToken() || !s.managesAProduct(p) {
		s.audit(r, p, "user.search", "user", "", "denied", nil)
		problem(w, 403, "forbidden", "only owners, product admins and global_admin search users")
		return
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.ToLower(q)) + "%"
	items := []map[string]any{}
	for _, id := range s.ids(`SELECT id FROM "user" WHERE is_break_glass=0 AND (lower(display_name) LIKE ?1 ESCAPE '\' OR lower(COALESCE(email,'')) LIKE ?1 ESCAPE '\' OR lower(subject) LIKE ?1 ESCAPE '\') ORDER BY display_name,id LIMIT ?2`, like, limit) {
		items = append(items, s.userRef(id))
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

// memberships are the caller's product roles with their source (MEM-011).
func (s *server) memberships(p *auth.Principal) (out []map[string]any, ownerOf []string) {
	out, ownerOf = []map[string]any{}, []string{}
	type pr struct{ id, slug string }
	var prods []pr
	rows, err := s.db.Query(`SELECT id,slug FROM product WHERE builtin=0 ORDER BY slug`)
	if err != nil {
		return
	}
	for rows.Next() {
		var v pr
		rows.Scan(&v.id, &v.slug)
		prods = append(prods, v)
	}
	rows.Close()
	for _, v := range prods {
		role := authz.EffectiveIn(s.db, p, "", v.id)
		if role == 0 {
			continue
		}
		via := "group"
		if id, _ := s.directRole(p.UserID, v.id); id != "" {
			via = "user"
		}
		if s.isOwner(p.UserID, v.id) {
			via = "owner"
			ownerOf = append(ownerOf, v.slug)
		}
		out = append(out, map[string]any{"product": v.slug, "role": auth.Roles[role-1], "via": via})
	}
	return
}

// pending is /me pending_requests: the caller's own open requests and EA grants (MEM-011).
func (s *server) pending(p *auth.Principal) map[string]any {
	acc, gr := []map[string]any{}, []map[string]any{}
	for _, q := range s.reqs(`WHERE q.requester_id=? AND q.status='requested' ORDER BY q.rowid`, p.UserID) {
		acc = append(acc, s.reqJSON(q))
	}
	now := s.now()
	for _, g := range s.grants(`WHERE g.requester_id=? AND g.status IN ('requested','approved','active') ORDER BY g.rowid`, s.grantUser(p)) {
		if e := g.eff(now); e == "requested" || e == "approved" {
			gr = append(gr, s.grantJSON(g))
		}
	}
	return map[string]any{"access": acc, "grants": gr}
}

// approvalQueue counts open access requests and EA grants the caller can decide (MEM-011).
func (s *server) approvalQueue(p *auth.Principal) int {
	n := 0
	for _, q := range s.reqs(`WHERE q.status='requested'`) {
		owners, members := s.approverParts(q.ProdID, q.Builtin, ptrStr(q.Group))
		if c, _ := s.decideCheck(p, owners, members, q.Requester); c == "" {
			n++
		}
	}
	now := s.now()
	for _, g := range s.grants(`WHERE g.status='requested'`) {
		if g.eff(now) == "requested" {
			if c, _ := s.grantDecideCheck(p, g); c == "" {
				n++
			}
		}
	}
	return n
}
