package api

import (
	"database/sql"
	"net/http"
	"slices"
	"strings"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/events"
	"github.com/KazzyAPI/control-8/internal/slug"
	"github.com/KazzyAPI/control-8/internal/store"
)

// The built-in product holds the applications from before products (PRD-003).
const (
	unassigned   = "unassigned"
	unassignedID = "prd_unassigned"
)

var products = store.Table[ProductBase]{
	Select: `SELECT id,slug,name,description,owner,approver_group,links,tags,builtin FROM product`,
	Scan: func(r store.Row) (x ProductBase, err error) {
		return x, r.Scan(&x.ID, &x.Slug, &x.Name, &x.Description, &x.Owner, &x.Approvers, store.JSON(&x.Links), store.JSON(&x.Tags), &x.Builtin)
	},
}

func (s *server) publishProduct(x ProductBase) {
	s.publish(events.Event{Type: "product.updated", Product: x.ID, Data: x})
}

// seesProduct needs a global or a product role (D-166). The built-in product also opens to a role on a namespace where it has something
// (PRD-014). REST, events and the Git status all ask here.
func (s *server) seesProduct(p caller, id string) (bool, error) {
	if id == "" || p.In("", id) > authz.None {
		return id != "", nil
	}
	if id != unassignedID {
		return false, nil
	}
	return s.hasRoleIn(p, `SELECT n.slug FROM stack st JOIN asset a ON a.id=st.asset_id JOIN namespace n ON n.id=st.namespace_id WHERE a.product_id=?1 AND st.state!='removed'
		UNION SELECT n.slug FROM asset a JOIN namespace n ON n.id=a.home_namespace_id WHERE a.product_id=?1`, id)
}

// product finds the product of a route for a caller with at least the role min on it. For somebody who is not a member it does not exist
// (D-166).
func (s *server) product(r *http.Request, p caller, min int, action string) (ProductBase, error) {
	x, err := products.One(s.db, `WHERE slug=?`, r.PathValue("product"))
	if err != nil {
		return x, denied(missing(err, notFound()), audit.Event{Action: action})
	}
	e := audit.Event{Action: action, TargetType: "product", TargetID: x.ID, Details: audit.Details{Product: x.Slug}}
	sees, err := s.seesProduct(p, x.ID)
	switch {
	case err != nil:
		return x, err
	case !sees:
		e.Details.Reason = "not_a_member"
		return x, denied(notFound(), e)
	case min > authz.Viewer && p.In("", x.ID) < min:
		return x, denied(authz.ErrForbidden, e)
	}
	return x, nil
}

// contents are the applications and the stacks of a product that the caller can see (PRD-030).
func (s *server) contents(p caller, product string) ([]Asset, []Stack, error) {
	apps, err := s.seenApps(p, `WHERE a.product_id=? ORDER BY a.slug`, product)
	if err != nil {
		return nil, nil, err
	}
	all, err := s.stacks(`WHERE a.product_id=? AND st.state!='removed' ORDER BY a.slug,n.slug,st.slug`, product)
	return apps, slices.DeleteFunc(all, func(x Stack) bool { return p.In(x.Namespace, x.ProductID) == authz.None }), err
}

// unhealthy are the states of a stack that need somebody.
var unhealthy = []string{"degraded", "drifted", "frozen"}

// show is a product as the caller sees it, for the contents they can see.
func (s *server) show(p caller, x ProductBase, apps []Asset, stacks []Stack) (Product, error) {
	out := Product{ProductBase: x, Counts: Counts{Applications: len(apps), Tally: Tally{Stacks: len(stacks)}}}
	if role := p.In("", x.ID); role > authz.None {
		out.Member, out.MyRole = true, &auth.Roles[role-1]
	}
	for _, st := range stacks {
		if st.Tier == prod {
			out.Counts.Prod++
		} else {
			out.Counts.NonProd++
		}
		if slices.Contains(unhealthy, st.Health) {
			out.Counts.Unhealthy++
		}
	}
	var err error
	if out.Owners, err = s.owners(x.ID); err != nil {
		return out, err
	}
	out.Counts.ActiveGrants, err = store.Value[int](s.db, `SELECT count(*) FROM access_grant WHERE product_id=?1 AND status IN ('approved','active') AND starts_at<=?2 AND expires_at>?2`,
		x.ID, store.Ts(s.now()))
	return out, err
}

func (s *server) describe(p caller, x ProductBase) (Product, error) {
	apps, stacks, err := s.contents(p, x.ID)
	if err != nil {
		return Product{}, err
	}
	return s.show(p, x, apps, stacks)
}

func (s *server) listProducts(w http.ResponseWriter, r *http.Request, p caller) error {
	win, err := page(r)
	if err != nil {
		return err
	}
	all, err := products.All(s.db, `WHERE slug>?1 AND (?2='' OR EXISTS (SELECT 1 FROM json_each(tags) WHERE value=?2)) ORDER BY slug`, win.after, r.URL.Query().Get("tag"))
	if err != nil {
		return err
	}
	seen := []ProductBase{}
	for _, x := range all {
		ok, err := s.seesProduct(p, x.ID)
		if err != nil {
			return err
		}
		if ok {
			seen = append(seen, x)
		}
	}
	some := pageOf(seen, win, func(x ProductBase) string { return x.Slug }, every)
	out := List[Product]{Items: []Product{}, Next: some.Next}
	for _, x := range some.Items {
		full, err := s.describe(p, x)
		if err != nil {
			return err
		}
		out.Items = append(out.Items, full)
	}
	return writeJSON(w, http.StatusOK, out)
}

// checkProduct says what is wrong with the tags and links of a product, or "".
func checkProduct(tags []string, links []Link) string {
	badTag := func(t string) bool { return !slug.Valid(t) }
	badLink := func(l Link) bool { return strings.TrimSpace(l.Label) == "" || !webAddress(l.URL) }
	if len(tags) > 20 || slices.ContainsFunc(tags, badTag) || slices.ContainsFunc(links, badLink) {
		return "tags are at most 20 slugs; links need label and http(s) url"
	}
	return ""
}

// createProduct is for global admins and the product creator group. The creator is the first owner (MEM-004, MEM-005).
func (s *server) createProduct(w http.ResponseWriter, r *http.Request, p caller) error {
	e := audit.Event{Action: "product.create", TargetType: "product"}
	if !p.Global() && (s.cfg.ProductCreatorGroup == "" || !p.inGroup(s.cfg.ProductCreatorGroup)) {
		return denied(forbid("forbidden", "only global_admin or the product creator group can create products"), e)
	}
	var in struct {
		Slug        string   `json:"slug"`
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Owner       string   `json:"owner"`
		Approvers   string   `json:"approver_group"`
		Links       []Link   `json:"links"`
		Tags        []string `json:"tags"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if !slug.Valid(in.Slug) || strings.TrimSpace(in.Name) == "" {
		return invalid("slug and name are required")
	}
	if wrong := checkProduct(in.Tags, in.Links); wrong != "" {
		return invalid(wrong)
	}
	x := ProductBase{ID: auth.NewID("prd"), Slug: in.Slug, Name: in.Name, Description: store.Null(in.Description), Owner: store.Null(in.Owner),
		Approvers: store.Null(in.Approvers), Links: append([]Link{}, in.Links...), Tags: append([]string{}, in.Tags...)}
	err := store.Tx(s.db, func(tx *sql.Tx) error {
		now := store.Ts(s.now())
		if _, err := tx.Exec(`INSERT INTO product(id,slug,name,description,owner,links,approver_group,tags,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			x.ID, x.Slug, x.Name, x.Description, x.Owner, store.JSON(x.Links), x.Approvers, store.JSON(x.Tags), now, now); err != nil {
			return taken(err, conflict("product_exists", "product already exists"))
		}
		if p.BreakGlass || p.UserID == "" {
			return nil
		}
		return addOwnerRow(tx, x.ID, p.UserID, p.UserID, now)
	})
	if err != nil {
		e.TargetID = in.Slug
		return failed(err, e)
	}
	e.TargetID, e.Details = x.ID, audit.Details{Slug: x.Slug, ApproverGroup: in.Approvers}
	s.audit(r, p, e)
	s.publishProduct(x)
	full, err := s.describe(s.as(p.Principal), x)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, full)
}

func (s *server) getProduct(w http.ResponseWriter, r *http.Request, p caller) error {
	x, err := s.product(r, p, authz.Viewer, "product.get")
	if err != nil {
		return err
	}
	full, err := s.describe(p, x)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, full)
}

func (s *server) updateProduct(w http.ResponseWriter, r *http.Request, p caller) error {
	x, err := s.product(r, p, authz.Admin, "product.update")
	if err != nil {
		return err
	}
	var in struct {
		Name        *string   `json:"name"`
		Description *string   `json:"description"`
		Owner       *string   `json:"owner"`
		Links       *[]Link   `json:"links"`
		Tags        *[]string `json:"tags"`
		Approvers   *string   `json:"approver_group"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	e := audit.Event{Action: "product.update", TargetType: "product", TargetID: x.ID, Details: audit.Details{Product: x.Slug}}
	if in.Approvers != nil && !p.Global() && !p.Owns(x.ID) {
		e.Details.Reason = "approver_group"
		return denied(forbid("forbidden", "only owners or global_admin change approver_group"), e)
	}
	before := store.Text(x.Approvers)
	after := before
	set(&after, in.Approvers)
	after = strings.TrimSpace(after)
	if in.Name != nil && (strings.TrimSpace(*in.Name) == "" || x.Builtin) {
		return invalid("name must not be empty and the built-in product cannot be renamed")
	}
	if x.Builtin && after != "" {
		return invalid("the built-in unassigned product has no approver_group (PRD-001)")
	}
	set(&x.Name, in.Name)
	set(&x.Links, in.Links)
	set(&x.Tags, in.Tags)
	if wrong := checkProduct(x.Tags, x.Links); wrong != "" {
		return invalid(wrong)
	}
	if in.Description != nil {
		x.Description = in.Description
	}
	if in.Owner != nil {
		x.Owner = in.Owner
	}
	x.Approvers = store.Null(after)
	if _, err := s.db.Exec(`UPDATE product SET name=?,description=?,owner=?,approver_group=?,links=?,tags=?,updated_at=? WHERE id=?`,
		x.Name, x.Description, x.Owner, x.Approvers, store.JSON(append([]Link{}, x.Links...)), store.JSON(append([]string{}, x.Tags...)), store.Ts(s.now()), x.ID); err != nil {
		return err
	}
	if after != before {
		change := e
		change.Action, change.Details.From, change.Details.To = "product.approver_group_change", before, after
		s.audit(r, p, change)
	}
	s.audit(r, p, e)
	if x, err = products.One(s.db, `WHERE id=?`, x.ID); err != nil {
		return err
	}
	s.publishProduct(x)
	full, err := s.describe(p, x)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, full)
}

// deleteProduct removes a product without applications (PRD-006). Grants are never deleted (GRT-026), so a product that ever had one
// stays.
func (s *server) deleteProduct(w http.ResponseWriter, r *http.Request, p caller) error {
	name := r.PathValue("product")
	e := audit.Event{Action: "product.delete", TargetType: "product", TargetID: name}
	if err := p.Need(authz.GlobalAdmin, "", ""); err != nil {
		return denied(err, e)
	}
	x, err := products.One(s.db, `WHERE slug=?`, name)
	if err != nil {
		return failed(missing(err, notFound()), e)
	}
	e.TargetID, e.Details.Product = x.ID, x.Slug
	err = store.Tx(s.db, func(tx *sql.Tx) error {
		used, err := store.Value[int](tx, `SELECT (SELECT count(*) FROM asset WHERE product_id=?1)+(SELECT count(*) FROM access_grant WHERE product_id=?1)`, x.ID)
		if err != nil {
			return err
		}
		if x.Builtin || used > 0 {
			return conflict("product_not_empty", "the product is built-in, has applications, or has grant history")
		}
		for _, query := range []string{`DELETE FROM environment WHERE product_id=?`, `DELETE FROM role_binding WHERE product_id=?`, `DELETE FROM product_owner WHERE product_id=?`,
			`DELETE FROM product_access_request WHERE product_id=?`, `DELETE FROM product WHERE id=?`} {
			if _, err := tx.Exec(query, x.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return failed(err, e)
	}
	s.audit(r, p, e)
	s.publish(events.Event{Type: "product.removed", Product: x.ID, Data: ProductRef{Slug: x.Slug}})
	return noContent(w)
}
