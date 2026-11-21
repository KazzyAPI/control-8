// Package authz resolves effective roles from role bindings (AUTH-020) and enforces them (AUTH-022).
package authz

import (
	"database/sql"
	"errors"
	"slices"

	"github.com/KazzyAPI/control-8/internal/auth"
)

var (
	ErrNotFound  = errors.New("not found") // caller cannot view the namespace (API-005)
	ErrForbidden = errors.New("forbidden") // can view, lacks the role
)

// Rank orders roles: viewer 1 < operator 2 < admin 3 < global_admin 4.
func Rank(role string) int { return slices.Index(auth.Roles, role) + 1 }

// Effective returns the principal's rank in namespace ns ("" = global scope, only global_admin counts).
// Tokens get min(token role, owner's role) and only within their namespace (AUTH-032).
func Effective(db *sql.DB, p *auth.Principal, ns string) int { return EffectiveIn(db, p, ns, "") }

// EffectiveIn is Effective with product bindings (AUTH-024, PRD-011, MEM-001..004): highest of global, the namespace's
// (ns != "") and the product's (product != "", a product id) bindings. A product binding is a group binding, a direct
// user binding, or ownership (implicit admin). On a stack (ns and product) of a non-built-in product the namespace
// binding counts at most viewer (MEM-003, AUTH-028). No deny bindings: highest wins.
func EffectiveIn(db *sql.DB, p *auth.Principal, ns, product string) int {
	r := 0
	if p.BreakGlass {
		r = 4
	} else {
		capNS := false
		if ns != "" && product != "" {
			var builtin bool
			db.QueryRow(`SELECT builtin FROM product WHERE id=?`, product).Scan(&builtin)
			capNS = !builtin
		}
		type bind struct {
			g, u, n, prod sql.NullString
			role          string
		}
		var all []bind
		rows, err := db.Query(`SELECT idp_group, user_id, namespace_id, product_id, role FROM role_binding`)
		if err != nil {
			return 0
		}
		for rows.Next() { // drained first: the pool has one connection
			var b bind
			rows.Scan(&b.g, &b.u, &b.n, &b.prod, &b.role)
			all = append(all, b)
		}
		rows.Close()
		for _, b := range all {
			k := Rank(b.role)
			switch {
			case b.g.Valid && !slices.Contains(p.Groups, b.g.String),
				b.u.Valid && b.u.String != p.UserID,
				k == 4 && (b.n.Valid || b.prod.Valid), // global_admin is only global
				b.n.Valid && b.n.String != ns,
				b.prod.Valid && b.prod.String != product:
				continue
			}
			if b.n.Valid && capNS {
				k = min(k, 1)
			}
			r = max(r, k)
		}
		var owner int
		if product != "" && p.UserID != "" {
			db.QueryRow(`SELECT count(*) FROM product_owner WHERE product_id=? AND user_id=?`, product, p.UserID).Scan(&owner)
			if owner > 0 {
				r = max(r, 3)
			}
		}
	}
	if ns == "" && product == "" && r < 4 {
		return 0
	}
	if p.IsToken() {
		if p.TokenNS != "" && p.TokenNS != ns {
			return 0
		}
		r = min(r, Rank(p.TokenRole))
	}
	return r
}

// ApproverSet is the pure approver resolution (MEM-007/008): owners plus approver-group members, either source
// suffices, minus the requester, deduplicated. An empty result means fallback_required.
func ApproverSet(owners, groupMembers []string, requester string) []string {
	var out []string
	for _, id := range append(slices.Clone(owners), groupMembers...) {
		if id != requester && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// Require checks the principal has at least min in ns ("" = global scope).
func Require(db *sql.DB, p *auth.Principal, ns, min string) error {
	return RequireIn(db, p, ns, "", min)
}

// RequireIn is Require over EffectiveIn; 404 when the caller has no role at all on the resource (API-005).
func RequireIn(db *sql.DB, p *auth.Principal, ns, product, min string) error {
	r := EffectiveIn(db, p, ns, product)
	switch {
	case r >= Rank(min):
		return nil
	case r == 0 && (ns != "" || product != ""):
		return ErrNotFound
	}
	return ErrForbidden
}
