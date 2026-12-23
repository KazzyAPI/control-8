// Package authz resolves effective roles from role bindings (AUTH-020) and enforces them (AUTH-022).
package authz

import (
	"errors"
	"log/slog"
	"slices"

	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/store"
)

var (
	// ErrNotFound means the caller may not even know that the resource exists (API-005).
	ErrNotFound = errors.New("not found")
	// ErrForbidden means the caller can see the resource and lacks the role.
	ErrForbidden = errors.New("forbidden")
)

// The ranks of the roles, lowest to highest. None is no role at all.
const (
	None = iota
	Viewer
	Operator
	Admin
	GlobalAdmin
)

// Rank is the place of a role name in that order; an unknown name is None.
func Rank(role string) int { return slices.Index(auth.Roles, role) + 1 }

// binding is one role_binding row that applies to the principal; direct means it names them, not a group.
type binding struct {
	namespace, product *string
	rank               int
	direct             bool
}

// Access is what one principal may do, read from the database once. Ask the same Access about many resources.
type Access struct {
	p        *auth.Principal
	bindings []binding
	owned    []string
	builtin  []string
}

// Load reads the principal's bindings and the products they own. A failed read is logged and grants nothing.
func Load(db store.Queryer, p *auth.Principal) Access {
	a := Access{p: p}
	if p.BreakGlass {
		return a
	}
	var err error
	a.bindings, err = store.List(db, func(r store.Row) (b binding, err error) {
		var role string
		err = r.Scan(&b.namespace, &b.product, &role, &b.direct)
		b.rank = Rank(role)
		return b, err
	}, `SELECT namespace_id, product_id, role, user_id IS NOT NULL FROM role_binding WHERE user_id=? OR idp_group IN (SELECT value FROM json_each(?))`,
		store.Null(p.UserID), store.JSON(p.Groups))
	if err == nil {
		a.owned, err = store.Strings(db, `SELECT product_id FROM product_owner WHERE user_id=?`, store.Null(p.UserID))
	}
	if err == nil {
		a.builtin, err = store.Strings(db, `SELECT id FROM product WHERE builtin=1`)
	}
	if err != nil {
		slog.Error("roles could not be read; access refused", "principal", p.ID, "err", err)
		return Access{p: p}
	}
	return a
}

// In returns the rank on a resource: the highest of the global, the namespace's (ns != "") and the product's (product != "", a
// product id) bindings (AUTH-024, PRD-011, MEM-001..004). There are no deny bindings. Owning a product counts as its admin. On an app
// of a product, a namespace binding gives viewer at most, except for the built-in product (MEM-003, AUTH-028). With neither ns nor
// product only global_admin counts. A token gets the lower of its own role and its owner's, and only in its namespace (AUTH-032).
func (a Access) In(ns, product string) int {
	r := a.person(ns, product)
	if ns == "" && product == "" && r < GlobalAdmin {
		return None
	}
	if a.p.IsToken() {
		if a.p.TokenNS != "" && a.p.TokenNS != ns {
			return None
		}
		r = min(r, Rank(a.p.TokenRole))
	}
	return r
}

// person is In without the limits of a token.
func (a Access) person(ns, product string) int {
	if a.p.BreakGlass {
		return GlobalAdmin
	}
	viewerAtMost := ns != "" && product != "" && !slices.Contains(a.builtin, product)
	r := None
	for _, b := range a.bindings {
		k := b.rank
		switch {
		case b.namespace == nil && b.product == nil:
		case k == GlobalAdmin,
			b.namespace != nil && *b.namespace != ns,
			b.product != nil && *b.product != product:
			continue
		case b.namespace != nil && viewerAtMost:
			k = min(k, Viewer)
		}
		r = max(r, k)
	}
	if a.Owns(product) {
		r = max(r, Admin)
	}
	return r
}

// Global reports whether the principal is a global_admin.
func (a Access) Global() bool { return a.In("", "") == GlobalAdmin }

// Anywhere reports a role on at least one resource.
func (a Access) Anywhere() bool {
	switch {
	case a.p.BreakGlass:
		return true
	case a.p.IsToken() && a.p.TokenNS != "":
		return a.In(a.p.TokenNS, "") > None
	}
	return len(a.bindings)+len(a.owned) > 0
}

// Owns reports whether the person owns the product (MEM-004).
func (a Access) Owns(product string) bool { return slices.Contains(a.owned, product) }

// Via says where a person's role on a product comes from: owner, user for a binding of their own, or group (MEM-011).
func (a Access) Via(product string) string {
	switch {
	case a.Owns(product):
		return "owner"
	case slices.ContainsFunc(a.bindings, func(b binding) bool { return b.direct && b.product != nil && *b.product == product }):
		return "user"
	}
	return "group"
}

// Need reports why the principal has less than the role min on a resource, or nil. Without any role there it is ErrNotFound (API-005),
// except for the global scope, which is no secret.
func (a Access) Need(min int, ns, product string) error {
	r := a.In(ns, product)
	switch {
	case r >= min:
		return nil
	case r == None && (ns != "" || product != ""):
		return ErrNotFound
	}
	return ErrForbidden
}
