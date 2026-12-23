package api

import (
	"net/http"

	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/store"
)

// me describes the caller: roles, what they wait for and what waits for them (MEM-011, PRD-023).
func (s *server) me(w http.ResponseWriter, _ *http.Request, p caller) error {
	m := Me{ID: p.ID, Name: p.Display, AuthMethod: p.AuthMethod, GlobalAdmin: p.Global(), Namespaces: []NamespaceRole{}}
	if !p.IsToken() {
		m.CSRF = &p.CSRF
	}
	var err error
	if m.Subject, err = store.Value[*string](s.db, `SELECT (SELECT subject FROM "user" WHERE id=? AND is_break_glass=0)`, p.ID); err != nil {
		return err
	}
	namespaces, err := s.myNamespaces(p)
	if err != nil {
		return err
	}
	for _, slug := range namespaces {
		m.Namespaces = append(m.Namespaces, NamespaceRole{slug, auth.Roles[p.In(slug, "")-1]})
	}
	groups := store.JSON(p.Groups)
	m.ApproverFor, err = store.Strings(s.db, `SELECT slug FROM namespace WHERE approver_group IN (SELECT value FROM json_each(?)) ORDER BY slug`, groups)
	if err != nil {
		return err
	}
	m.ApproverForProducts, err = store.Strings(s.db, `SELECT slug FROM product WHERE approver_group IN (SELECT value FROM json_each(?))
		OR id IN (SELECT product_id FROM product_owner WHERE user_id=?) ORDER BY slug`, groups, p.UserID)
	if err != nil {
		return err
	}
	if m.Memberships, m.OwnerOf, err = s.memberships(p); err != nil {
		return err
	}
	if m.Pending.Access, err = s.accessRequests(`WHERE q.requester_id=? AND q.status='requested' ORDER BY q.rowid`, p.UserID); err != nil {
		return err
	}
	mine, err := s.grants(`WHERE g.requester_id=? AND g.status IN ('requested','approved','active') ORDER BY g.rowid`, p.UserID)
	if err != nil {
		return err
	}
	m.ActiveGrants, m.Pending.Grants = []Grant{}, []Grant{}
	for _, g := range mine {
		switch g.Status {
		case "active":
			m.ActiveGrants = append(m.ActiveGrants, g)
		case requested, "approved":
			m.Pending.Grants = append(m.Pending.Grants, g)
		}
	}
	if m.ApprovalQueue, err = s.approvalQueue(p); err != nil {
		return err
	}
	if p.Global() {
		m.BreakGlassUntil, err = store.Value[*string](s.db, `SELECT max(expires_at) FROM session WHERE auth_method=? AND expires_at>?`, methodGlass, store.Ts(s.now()))
		if err != nil {
			return err
		}
	}
	return writeJSON(w, http.StatusOK, m)
}

// myNamespaces are the namespaces the caller has a role in.
func (s *server) myNamespaces(p caller) ([]string, error) {
	all, err := store.Strings(s.db, `SELECT slug FROM namespace ORDER BY slug`)
	if err != nil {
		return nil, err
	}
	mine := []string{}
	for _, slug := range all {
		if p.In(slug, "") > authz.None {
			mine = append(mine, slug)
		}
	}
	return mine, nil
}

// productRef is a product by id and slug.
type productRef struct{ id, slug string }

// memberships are the caller's roles on products with where they come from, and the products they own (MEM-011).
func (s *server) memberships(p caller) ([]Membership, []string, error) {
	products, err := store.List(s.db, func(r store.Row) (x productRef, err error) {
		return x, r.Scan(&x.id, &x.slug)
	}, `SELECT id,slug FROM product WHERE builtin=0 ORDER BY slug`)
	if err != nil {
		return nil, nil, err
	}
	all, owned := []Membership{}, []string{}
	for _, x := range products {
		role := p.In("", x.id)
		if role == authz.None {
			continue
		}
		all = append(all, Membership{Product: x.slug, Role: auth.Roles[role-1], Via: p.Via(x.id)})
		if p.Owns(x.id) {
			owned = append(owned, x.slug)
		}
	}
	return all, owned, nil
}

// approvalQueue counts the open access requests and grants the caller can decide (MEM-011).
func (s *server) approvalQueue(p caller) (int, error) {
	requests, err := s.accessRequests(`WHERE q.status='requested'`)
	if err != nil {
		return 0, err
	}
	grants, err := s.grants(`WHERE g.status='requested'`)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, q := range requests {
		if p.decide(q.approvers, q.Requester.ID) == nil {
			n++
		}
	}
	for _, g := range grants {
		if g.Status == requested && p.decide(g.approvers, g.Requester) == nil {
			n++
		}
	}
	return n, nil
}
