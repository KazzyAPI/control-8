package api

import (
	"net/http"
	"strings"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/slug"
	"github.com/KazzyAPI/control-8/internal/store"
)

// configuredToken is a token with the user it acts for, who is unknown until they have signed in once (AUTH-032).
type configuredToken struct {
	Token
	owner *string
}

// listTokens shows the caller's own tokens, and a global admin all of them (AUTH-033).
func (s *server) listTokens(w http.ResponseWriter, _ *http.Request, p caller) error {
	all, err := store.List(s.db, func(r store.Row) (t configuredToken, err error) {
		return t, r.Scan(&t.ID, &t.Name, &t.OwnerSub, &t.Namespace, &t.Role, &t.ExpiresAt, &t.LastUsedAt, &t.RevokedAt, &t.owner, &t.OwnerName)
	}, `SELECT t.id,t.name,t.owner_sub,t.namespace_id,t.role,t.expires_at,t.last_used_at,t.revoked_at,o.id,o.display_name FROM token t
		LEFT JOIN "user" o ON o.id=(SELECT CASE count(*) WHEN 1 THEN min(u.id) END FROM "user" u WHERE u.subject=t.owner_sub AND u.is_break_glass=0) ORDER BY t.name`)
	if err != nil {
		return err
	}
	items := []Token{}
	for _, t := range all {
		if p.Global() || t.owner != nil && *t.owner == p.UserID {
			items = append(items, t.Token)
		}
	}
	return writeJSON(w, http.StatusOK, Items[Token]{items})
}

// personal refuses tokens where only a signed-in person may act (AUTH-034).
func personal(p caller, what string) error {
	if p.IsToken() {
		return forbid("token_not_allowed", "tokens cannot "+what)
	}
	return nil
}

// roleAdmin lets only global admins in person near the role bindings (AUTH-034).
func roleAdmin(p caller) error {
	if err := personal(p, "manage role bindings"); err != nil {
		return err
	}
	return p.Need(authz.GlobalAdmin, "", "")
}

var bindings = store.Table[Binding]{
	Select: `SELECT b.id,COALESCE(b.idp_group,''),b.user_id,b.namespace_id,pr.slug,b.role FROM role_binding b LEFT JOIN product pr ON pr.id=b.product_id`,
	Scan: func(r store.Row) (b Binding, err error) {
		return b, r.Scan(&b.ID, &b.Group, &b.User, &b.Namespace, &b.Product, &b.Role)
	},
}

func (s *server) listBindings(w http.ResponseWriter, _ *http.Request, p caller) error {
	if err := roleAdmin(p); err != nil {
		return denied(err, audit.Event{Action: "role_binding.list", TargetType: "role_binding"})
	}
	all, err := bindings.All(s.db, `ORDER BY b.id`)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, Items[Binding]{all})
}

// newBinding is the body of POST /role-bindings.
type newBinding struct {
	Group     string  `json:"idp_group"`
	User      *string `json:"user"`
	Namespace *string `json:"namespace"`
	Product   *string `json:"product"`
	Role      string  `json:"role"`
}

// check says what is wrong with a binding, or "": it names a group or a user, and covers everything, one namespace or one product
// (PRD-010, MEM-001).
func (b newBinding) check() string {
	switch {
	case (strings.TrimSpace(b.Group) == "") == (b.User == nil) || !auth.ValidRole(b.Role):
		return "exactly one of idp_group and user, and a valid role, are required"
	case b.User != nil && (b.Product == nil || b.Namespace != nil || b.Role == "global_admin"):
		return "a user binding needs a product and a role up to admin"
	case b.Namespace != nil && !slug.Valid(*b.Namespace):
		return "namespace must be a slug or null"
	case b.Role == "global_admin" && (b.Namespace != nil || b.Product != nil):
		return "global_admin bindings must have a null namespace and product"
	case b.Namespace != nil && b.Product != nil:
		return "a binding has at most one of namespace and product"
	}
	return ""
}

func (s *server) createBinding(w http.ResponseWriter, r *http.Request, p caller) error {
	e := audit.Event{Action: "role_binding.create", TargetType: "role_binding"}
	if err := roleAdmin(p); err != nil {
		return denied(err, e)
	}
	var in newBinding
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if wrong := in.check(); wrong != "" {
		return invalid(wrong)
	}
	if in.User != nil {
		if _, err := s.user(*in.User); err != nil {
			return missing(err, invalid("no such user"))
		}
	}
	var product *string
	if in.Product != nil {
		id, err := store.Value[string](s.db, `SELECT id FROM product WHERE slug=?`, *in.Product)
		if err != nil {
			return missing(err, invalid("no such product"))
		}
		product = &id
	}
	b := Binding{ID: auth.NewID("rb"), Group: in.Group, User: in.User, Namespace: in.Namespace, Product: in.Product, Role: in.Role}
	if _, err := s.db.Exec(`INSERT INTO role_binding(id,idp_group,user_id,namespace_id,product_id,role) VALUES(?,?,?,?,?,?)`,
		b.ID, store.Null(b.Group), b.User, b.Namespace, product, b.Role); err != nil {
		return taken(err, conflict("already_member", "this user has a role on the product already"))
	}
	e.TargetID = b.ID
	e.Details = audit.Details{IdpGroup: b.Group, User: store.Text(b.User), Role: b.Role, Namespace: store.Text(b.Namespace), Product: store.Text(b.Product)}
	s.audit(r, p, e)
	return writeJSON(w, http.StatusCreated, b)
}

func (s *server) deleteBinding(w http.ResponseWriter, r *http.Request, p caller) error {
	id := r.PathValue("id")
	e := audit.Event{Action: "role_binding.delete", TargetType: "role_binding", TargetID: id}
	if err := roleAdmin(p); err != nil {
		return denied(err, e)
	}
	path, err := store.Value[*string](s.db, `SELECT a.git_path FROM role_binding b LEFT JOIN asset a ON a.id=b.git_asset WHERE b.id=?`, id)
	if err != nil {
		return failed(missing(err, noSuch("role binding")), e)
	}
	if path != nil {
		return s.gitManaged(*path, e)
	}
	if _, err := s.db.Exec(`DELETE FROM role_binding WHERE id=?`, id); err != nil {
		return err
	}
	s.audit(r, p, e)
	return noContent(w)
}

// user finds a person; the break-glass account is none.
func (s *server) user(id string) (User, error) {
	return users.One(s.db, `WHERE u.id=? AND u.is_break_glass=0`, id)
}

var users = store.Table[User]{
	Select: `SELECT u.id,COALESCE(NULLIF(u.display_name,''),u.id),u.email FROM "user" u`,
	Scan: func(r store.Row) (u User, err error) {
		return u, r.Scan(&u.ID, &u.Name, &u.Email)
	},
}

// searchUsers finds people for the member pickers. It needs somebody who can add one: a global admin, an owner or a product admin.
func (s *server) searchUsers(w http.ResponseWriter, r *http.Request, p caller) error {
	win, err := page(r)
	if err != nil {
		return err
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if !sized(q, 2, 200) {
		return bad("invalid_query", "q must be 2..200 characters")
	}
	manages, err := s.managesProduct(p)
	if err != nil {
		return err
	}
	if p.IsToken() || !manages {
		return denied(forbid("forbidden", "only owners, product admins and global_admin search users"), audit.Event{Action: "user.search", TargetType: "user"})
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.ToLower(q)) + "%"
	found, err := users.All(s.db, `WHERE u.is_break_glass=0 AND (lower(u.display_name) LIKE ?1 ESCAPE '\' OR lower(COALESCE(u.email,'')) LIKE ?1 ESCAPE '\'
		OR lower(u.subject) LIKE ?1 ESCAPE '\') ORDER BY u.display_name,u.id LIMIT ?2`, like, win.limit)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, Items[User]{found})
}

func (s *server) managesProduct(p caller) (bool, error) {
	if p.Global() {
		return true, nil
	}
	products, err := store.Strings(s.db, `SELECT id FROM product WHERE builtin=0`)
	for _, id := range products {
		if p.In("", id) >= authz.Admin {
			return true, nil
		}
	}
	return false, err
}
