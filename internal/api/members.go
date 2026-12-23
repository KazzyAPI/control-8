package api

import (
	"database/sql"
	"net/http"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/events"
	"github.com/KazzyAPI/control-8/internal/store"
)

// members lists everybody with a role on a product (?1): owners first, then by role.
var members = store.Table[Member]{
	Select: `SELECT u.id,COALESCE(NULLIF(u.display_name,''),u.id),u.email,m.role,m.via,m.idp_group FROM (
		SELECT user_id,'admin' role,'owner' via,NULL idp_group FROM product_owner WHERE product_id=?1
		UNION ALL SELECT user_id,role,'user',NULL FROM role_binding WHERE product_id=?1 AND user_id IS NOT NULL
		UNION ALL SELECT g.id,b.role,'group',b.idp_group FROM role_binding b JOIN "user" g ON b.idp_group IN (SELECT value FROM json_each(g.groups)) WHERE b.product_id=?1
		) m JOIN "user" u ON u.id=m.user_id AND u.is_break_glass=0`,
	Scan: func(r store.Row) (m Member, err error) {
		return m, r.Scan(&m.User.ID, &m.User.Name, &m.User.Email, &m.Role, &m.Via, &m.Group)
	},
}

func (s *server) owners(product string) ([]User, error) {
	return users.All(s.db, `JOIN product_owner o ON o.user_id=u.id WHERE o.product_id=? AND u.is_break_glass=0 ORDER BY u.display_name,u.id`, product)
}

func addOwnerRow(db store.Queryer, product, user, by, at string) error {
	_, err := db.Exec(`INSERT OR IGNORE INTO product_owner(product_id,user_id,added_by,added_at) VALUES(?,?,?,?)`, product, user, by, at)
	return err
}

// publishMembership tells a person and the product's admins about a role; a nil role means it was taken away.
func (s *server) publishMembership(product ProductBase, user string, role *string) {
	s.publish(events.Event{Type: "product_membership.updated", Product: product.ID, Requester: user, Data: MembershipChange{product.Slug, user, role}})
}

// team finds the product of a member route. Its people are only for members to see: a namespace role on the built-in product is not
// enough.
func (s *server) team(r *http.Request, p caller, action string) (ProductBase, error) {
	x, err := s.product(r, p, authz.Viewer, action)
	if err == nil && p.In("", x.ID) == authz.None {
		return x, notFound()
	}
	return x, err
}

func (s *server) listMembers(w http.ResponseWriter, r *http.Request, p caller) error {
	x, err := s.team(r, p, "product_member.list")
	if err != nil {
		return err
	}
	all, err := members.All(s.db, `ORDER BY m.via!='owner',m.role,u.display_name,u.id`, x.ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, Items[Member]{all})
}

func (s *server) listOwners(w http.ResponseWriter, r *http.Request, p caller) error {
	x, err := s.team(r, p, "product_owner.list")
	if err != nil {
		return err
	}
	all, err := s.owners(x.ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, Items[User]{all})
}

// memberChange is a change to one person's place on a product: the entry for the audit log, the role they have themselves, and whether
// the caller may give and take the role admin, which is for owners and global admins (MEM-004).
type memberChange struct {
	product ProductBase
	entry   audit.Event
	role    string
	full    bool
}

// managing checks that the caller is an admin of the product, in person. The built-in product has no members.
func (s *server) managing(r *http.Request, p caller, action string) (c memberChange, err error) {
	if err := personal(p, "manage membership"); err != nil {
		return c, err
	}
	if c.product, err = s.product(r, p, authz.Admin, action); err != nil {
		return c, err
	}
	if c.product.Builtin {
		return c, invalid("the built-in product has no members")
	}
	user := r.PathValue("user")
	c.entry = audit.Event{Action: action, TargetType: "product", TargetID: c.product.ID, Details: audit.Details{Product: c.product.Slug, User: user}}
	c.full = p.Global() || p.Owns(c.product.ID)
	c.role, err = store.Value[string](s.db, `SELECT COALESCE((SELECT role FROM role_binding WHERE user_id=? AND product_id=?),'')`, user, c.product.ID)
	return c, err
}

// joinProduct gives a person a role on a product in place of the one they have themselves.
const joinProduct = `INSERT INTO role_binding(id,user_id,product_id,role,added_by) VALUES(?,?,?,?,?)
	ON CONFLICT(user_id,product_id) WHERE user_id IS NOT NULL DO UPDATE SET role=excluded.role,added_by=excluded.added_by`

func (s *server) setMember(w http.ResponseWriter, r *http.Request, p caller) error {
	c, err := s.managing(r, p, "product_member.set")
	if err != nil {
		return err
	}
	var in struct {
		Role string `json:"role"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	wrong := invalid("role must be viewer, operator or admin and the user must exist")
	if rank := authz.Rank(in.Role); rank < authz.Viewer || rank > authz.Admin {
		return wrong
	}
	u, err := s.user(r.PathValue("user"))
	if err != nil {
		return missing(err, wrong)
	}
	owner, err := store.Value[bool](s.db, `SELECT EXISTS (SELECT 1 FROM product_owner WHERE product_id=? AND user_id=?)`, c.product.ID, u.ID)
	if err != nil {
		return err
	}
	if !c.full && (in.Role == "admin" || c.role == "admin" || owner) {
		return denied(forbid("forbidden", "product admins manage members up to operator; owners manage admins"), c.entry)
	}
	if _, err := s.db.Exec(joinProduct, auth.NewID("rb"), u.ID, c.product.ID, in.Role, p.UserID); err != nil {
		return err
	}
	c.entry.Details.Role = in.Role
	s.audit(r, p, c.entry)
	s.publishMembership(c.product, u.ID, &in.Role)
	return writeJSON(w, http.StatusOK, Member{User: u, Role: in.Role, Via: "user"})
}

// removeMember takes away the role a person has themselves, and with it their open grants on the product (MEM-013).
func (s *server) removeMember(w http.ResponseWriter, r *http.Request, p caller) error {
	c, err := s.managing(r, p, "product_member.remove")
	if err != nil {
		return err
	}
	user := c.entry.Details.User
	switch {
	case c.role == "":
		return refuse(http.StatusNotFound, "not_found", "not a direct member")
	case !c.full && c.role == "admin":
		return denied(forbid("forbidden", "only owners remove admins"), c.entry)
	}
	const why = "membership_removed"
	var grants []string
	err = store.Tx(s.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM role_binding WHERE user_id=? AND product_id=?`, user, c.product.ID); err != nil {
			return err
		}
		var err error
		grants, err = store.Strings(tx, `UPDATE access_grant SET status='revoked',revoked_by=?1,revoked_at=?2,revoke_reason=?3,updated_at=?2
			WHERE requester_id=?4 AND product_id=?5 AND status IN ('requested','approved','active') RETURNING id`, p.ID, store.Ts(s.now()), why, user, c.product.ID)
		return err
	})
	if err != nil {
		return err
	}
	s.audit(r, p, c.entry)
	for _, id := range grants {
		s.audit(r, p, audit.Event{Action: "access_grant.revoke", TargetType: "access_grant", TargetID: id, Details: audit.Details{Reason: why, Product: c.product.Slug}})
		s.grantChanged(id, "revoked")
	}
	s.publishMembership(c.product, user, nil)
	return noContent(w)
}

// ownership is managing for the owners themselves, which only owners and global admins change (MEM-004, MEM-005).
func (s *server) ownership(r *http.Request, p caller, action string) (memberChange, error) {
	c, err := s.managing(r, p, action)
	if err == nil && !c.full {
		return c, denied(forbid("forbidden", "only owners or global_admin manage owners"), c.entry)
	}
	return c, err
}

func (s *server) addOwner(w http.ResponseWriter, r *http.Request, p caller) error {
	c, err := s.ownership(r, p, "product.owner_add")
	if err != nil {
		return err
	}
	var in struct {
		User string `json:"user"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	u, err := s.user(in.User)
	if err != nil {
		return missing(err, invalid("no such user"))
	}
	if err := addOwnerRow(s.db, c.product.ID, u.ID, p.UserID, store.Ts(s.now())); err != nil {
		return err
	}
	c.entry.Details.User = u.ID
	s.audit(r, p, c.entry)
	s.publishProduct(c.product)
	role := "admin"
	s.publishMembership(c.product, u.ID, &role)
	return writeJSON(w, http.StatusCreated, u)
}

// removeOwner never removes the last owner (MEM-006).
func (s *server) removeOwner(w http.ResponseWriter, r *http.Request, p caller) error {
	c, err := s.ownership(r, p, "product.owner_remove")
	if err != nil {
		return err
	}
	user := c.entry.Details.User
	n, err := store.Exec(s.db, `DELETE FROM product_owner WHERE product_id=?1 AND user_id=?2 AND (SELECT count(*) FROM product_owner WHERE product_id=?1)>1`, c.product.ID, user)
	if err != nil {
		return err
	}
	if n == 0 {
		last, err := store.Value[bool](s.db, `SELECT EXISTS (SELECT 1 FROM product_owner WHERE product_id=? AND user_id=?)`, c.product.ID, user)
		if err != nil {
			return err
		}
		if !last {
			return refuse(http.StatusNotFound, "not_found", "not an owner")
		}
		return failed(conflict("last_owner", "the last owner cannot be removed; add another owner first"), c.entry)
	}
	s.audit(r, p, c.entry)
	s.publishProduct(c.product)
	s.publishMembership(c.product, user, nil)
	return noContent(w)
}
