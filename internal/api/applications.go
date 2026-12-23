package api

import (
	"database/sql"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/events"
	"github.com/KazzyAPI/control-8/internal/image"
	"github.com/KazzyAPI/control-8/internal/slug"
	"github.com/KazzyAPI/control-8/internal/store"
)

// control8 manages the applications whose stacks are deployed here; the other tools only have theirs registered (PRD-005).
const control8 = "control8"

var managers = []string{control8, "argo", "flux", "helm", "operator", "external"}

var assets = store.Table[Asset]{
	Select: `SELECT a.id,hn.slug,a.slug,a.name,a.description,a.owner,a.image_repo,a.managed_by,a.external_url,p.slug,a.external_ref,a.prod_promoted,a.git_path,a.product_id
		FROM asset a JOIN product p ON p.id=a.product_id LEFT JOIN namespace hn ON hn.id=a.home_namespace_id`,
	Scan: func(r store.Row) (a Asset, err error) {
		return a, r.Scan(&a.ID, &a.Namespace, &a.Slug, &a.Name, &a.Description, &a.Owner, &a.ImageRepo, &a.ManagedBy, &a.ExternalURL, &a.Product,
			&a.ExternalRef, &a.ProdPromoted, &a.GitPath, &a.ProductID)
	},
}

// inNamespace is the SQL condition for the applications of a namespace: those with a stack in it and those at home there. The id of the
// namespace is the first argument.
const inNamespace = `(a.home_namespace_id=?1 OR EXISTS (SELECT 1 FROM stack st WHERE st.asset_id=a.id AND st.namespace_id=?1))`

func (s *server) publishApp(a Asset) {
	s.publish(events.Event{Type: "application.updated", Product: a.ProductID, Data: a})
}

// onApp is the caller's role on an application (PRD-011): the one on its product. The applications of the built-in product also count
// the role on their home namespace.
func (p caller) onApp(a Asset) int {
	role := p.In("", a.ProductID)
	if a.ProductID == unassignedID && a.Namespace != nil {
		role = max(role, p.In(*a.Namespace, ""))
	}
	return role
}

// seesApp needs a role on the product, on the home namespace or on a namespace with one of its stacks.
func (s *server) seesApp(p caller, a Asset) (bool, error) {
	if p.In("", a.ProductID) > authz.None || a.Namespace != nil && p.In(*a.Namespace, "") > authz.None {
		return true, nil
	}
	return s.hasRoleIn(p, `SELECT DISTINCT n.slug FROM stack st JOIN namespace n ON n.id=st.namespace_id WHERE st.asset_id=? AND st.state!='removed'`, a.ID)
}

// hasRoleIn reports whether the caller has a role in one of the namespaces that a query lists.
func (s *server) hasRoleIn(p caller, query string, args ...any) (bool, error) {
	names, err := store.Strings(s.db, query, args...)
	return slices.ContainsFunc(names, func(ns string) bool { return p.In(ns, "") > authz.None }), err
}

// seenApps lists the applications that match and that the caller can see.
func (s *server) seenApps(p caller, where string, args ...any) ([]Asset, error) {
	all, err := assets.All(s.db, where, args...)
	if err != nil {
		return nil, err
	}
	seen := []Asset{}
	for _, a := range all {
		ok, err := s.seesApp(p, a)
		if err != nil {
			return nil, err
		}
		if ok {
			seen = append(seen, a)
		}
	}
	return seen, nil
}

func (s *server) listAssets(w http.ResponseWriter, r *http.Request, p caller) error {
	n, err := s.namespace(r, p, authz.Viewer, "asset.list")
	if err != nil {
		return err
	}
	win, err := page(r)
	if err != nil {
		return err
	}
	all, err := assets.All(s.db, `WHERE `+inNamespace+` AND (?2='' OR p.slug=?2) AND a.slug||'/'||p.slug>?3 ORDER BY a.slug||'/'||p.slug LIMIT ?4`,
		n.ID, r.URL.Query().Get("product"), win.after, win.limit+1)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, pageOf(all, win, func(a Asset) string { return a.Slug + "/" + a.Product }, every))
}

func (s *server) listApplications(w http.ResponseWriter, r *http.Request, p caller) error {
	x, err := s.product(r, p, authz.Viewer, "application.list")
	if err != nil {
		return err
	}
	win, err := page(r)
	if err != nil {
		return err
	}
	all, err := s.seenApps(p, `WHERE a.product_id=? AND a.slug>? ORDER BY a.slug`, x.ID, win.after)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, pageOf(all, win, func(a Asset) string { return a.Slug }, every))
}

// asset finds an application of a namespace route for a caller who can see the namespace and has the role min on the application. When
// several products have one with this slug there, ?product= has to say which.
func (s *server) asset(r *http.Request, p caller, min int, action string) (Asset, error) {
	n, err := s.namespace(r, p, authz.Viewer, action)
	if err != nil {
		return Asset{}, err
	}
	found, err := assets.All(s.db, `WHERE `+inNamespace+` AND a.slug=?2 AND (?3='' OR p.slug=?3)`, n.ID, r.PathValue("asset"), r.URL.Query().Get("product"))
	switch {
	case err != nil:
		return Asset{}, err
	case len(found) == 0:
		return Asset{}, notFound()
	case len(found) > 1:
		return Asset{}, bad("asset_ambiguous", "several applications share this slug here; add ?product=")
	case min > authz.Viewer && p.onApp(found[0]) < min:
		return Asset{}, denied(authz.ErrForbidden, audit.Event{Namespace: n.Slug, Action: action})
	}
	return found[0], nil
}

// application finds the application of a product route for a caller who can see it and has at least the role min on it.
func (s *server) application(r *http.Request, p caller, min int, action string) (Asset, error) {
	x, err := s.product(r, p, authz.Viewer, action)
	if err != nil {
		return Asset{}, err
	}
	name := r.PathValue("app")
	e := audit.Event{Action: action, TargetType: "asset", TargetID: name, Details: audit.Details{Product: x.Slug}}
	a, err := assets.One(s.db, `WHERE a.product_id=? AND a.slug=?`, x.ID, name)
	if err != nil {
		return a, denied(missing(err, notFound()), e)
	}
	sees, err := s.seesApp(p, a)
	switch {
	case err != nil:
		return a, err
	case !sees:
		return a, denied(notFound(), e)
	case min > authz.Viewer && p.onApp(a) < min:
		e.Namespace, e.TargetID = store.Text(a.Namespace), a.ID
		return a, denied(authz.ErrForbidden, e)
	}
	return a, nil
}

func (s *server) getAsset(w http.ResponseWriter, r *http.Request, p caller) error {
	a, err := s.asset(r, p, authz.Viewer, "asset.get")
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, a)
}

func (s *server) getApplication(w http.ResponseWriter, r *http.Request, p caller) error {
	a, err := s.application(r, p, authz.Viewer, "asset.get")
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, a)
}

// assetBody is the body of a new application and of a change to one.
type assetBody struct {
	Slug        string  `json:"slug"`
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Owner       *string `json:"owner"`
	ImageRepo   *string `json:"image_repo"`
	ManagedBy   string  `json:"managed_by"`
	ExternalURL *string `json:"external_url"`
	ExternalRef *string `json:"external_ref"`
	Product     string  `json:"product"`
}

// validLinks reports whether external_url is an absolute http(s) address, and that it and external_ref are only on registered
// applications (02).
func (b assetBody) validLinks(managedBy string) bool {
	link, ref := store.Text(b.ExternalURL), store.Text(b.ExternalRef)
	if managedBy == control8 {
		return link == "" && ref == ""
	}
	return link == "" || webAddress(link)
}

// webAddress reports an absolute http or https address.
func webAddress(text string) bool {
	u, err := url.Parse(text)
	return err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https")
}

// imageName accepts the name of an image and nothing else: no tag, no digest, and not the word latest (D-154). An empty one is nil.
func imageName(text string) (*string, error) {
	ref := image.Parse(text)
	if ref.Tag != "" || strings.Contains(text, "@") || strings.EqualFold(ref.Name, "latest") {
		return nil, bad("invalid_image", "image_repo is the image name, with no tag; latest is not a version")
	}
	return store.Null(ref.Name), nil
}

// createAsset is the namespaced way to add an application. Without a product it belongs to the built-in one and has its home in the
// namespace (PRD-002).
func (s *server) createAsset(w http.ResponseWriter, r *http.Request, p caller) error {
	n, err := s.namespace(r, p, authz.Operator, "asset.create")
	if err != nil {
		return err
	}
	var in assetBody
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if in.Product == "" {
		in.Product = unassigned
	}
	x, err := products.One(s.db, `WHERE slug=?`, in.Product)
	if err != nil {
		return missing(err, invalid("no such product"))
	}
	if x.Builtin {
		return s.addApp(w, r, p, x, &n, in)
	}
	e := audit.Event{Namespace: n.Slug, Action: "asset.create", TargetType: "asset", Details: audit.Details{Product: in.Product}}
	switch role := p.In("", x.ID); {
	case role == authz.None:
		e.Details.Reason = "not_a_member"
		return denied(invalid("no such product"), e)
	case role < authz.Operator:
		return denied(authz.ErrForbidden, e)
	}
	return s.addApp(w, r, p, x, nil, in)
}

func (s *server) createApplication(w http.ResponseWriter, r *http.Request, p caller) error {
	x, err := s.product(r, p, authz.Operator, "asset.create")
	if err != nil {
		return err
	}
	var in assetBody
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if in.Product != "" && in.Product != x.Slug {
		return invalid("product in the body must match the path")
	}
	return s.addApp(w, r, p, x, nil, in)
}

func (s *server) addApp(w http.ResponseWriter, r *http.Request, p caller, x ProductBase, home *Namespace, in assetBody) error {
	if in.ManagedBy == "" {
		in.ManagedBy = control8
	}
	if !slug.Valid(in.Slug) || strings.TrimSpace(store.Text(in.Name)) == "" || !slices.Contains(managers, in.ManagedBy) || !in.validLinks(in.ManagedBy) {
		return invalid("valid slug, name, managed_by and (register-only apps) external_url/external_ref required")
	}
	repo, err := imageName(store.Text(in.ImageRepo))
	if err != nil {
		return err
	}
	e := audit.Event{Action: "asset.create", TargetType: "asset", TargetID: in.Slug, Details: audit.Details{Product: x.Slug}}
	var homeID *string
	if home != nil {
		homeID, e.Namespace = &home.ID, home.Slug
	}
	id, now := auth.NewID("ast"), store.Ts(s.now())
	if _, err := s.db.Exec(`INSERT INTO asset(id,product_id,home_namespace_id,slug,name,description,owner,image_repo,managed_by,external_ref,external_url,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, id, x.ID, homeID, in.Slug, *in.Name, in.Description, in.Owner, repo, in.ManagedBy, in.ExternalRef, in.ExternalURL, now, now); err != nil {
		return failed(taken(err, conflict("asset_exists", "asset already exists")), e)
	}
	e.TargetID, e.Details.Slug, e.Details.ManagedBy = id, in.Slug, in.ManagedBy
	s.audit(r, p, e)
	return s.answerApp(w, http.StatusCreated, id)
}

// answerApp publishes an application as it is now and answers with it.
func (s *server) answerApp(w http.ResponseWriter, status int, id string) error {
	a, err := assets.One(s.db, `WHERE a.id=?`, id)
	if err != nil {
		return err
	}
	s.publishApp(a)
	return writeJSON(w, status, a)
}

func (s *server) updateAsset(w http.ResponseWriter, r *http.Request, p caller) error {
	a, err := s.asset(r, p, authz.Operator, "asset.update")
	if err != nil {
		return err
	}
	return s.changeApp(w, r, p, a)
}

func (s *server) updateApplication(w http.ResponseWriter, r *http.Request, p caller) error {
	a, err := s.application(r, p, authz.Operator, "asset.update")
	if err != nil {
		return err
	}
	return s.changeApp(w, r, p, a)
}

// changeApp updates an application. A global admin can also move it to another product (PRD-004).
func (s *server) changeApp(w http.ResponseWriter, r *http.Request, p caller, a Asset) error {
	e := audit.Event{Namespace: store.Text(a.Namespace), Action: "asset.update", TargetType: "asset", TargetID: a.ID, Details: audit.Details{Product: a.Product}}
	var in assetBody
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if a.GitPath != nil {
		return s.gitManaged(*a.GitPath, e)
	}
	if in.Slug != "" || in.ManagedBy != "" || in.Name != nil && strings.TrimSpace(*in.Name) == "" || !in.validLinks(a.ManagedBy) {
		return invalid("slug and managed_by are immutable; name must not be empty; external_url/external_ref are for register-only apps")
	}
	if in.ImageRepo != nil {
		next, err := imageName(*in.ImageRepo)
		if err != nil {
			return err
		}
		if old := image.Parse(store.Text(a.ImageRepo)).Name; old != "" && old != store.Text(next) {
			return bad("image_repo_immutable", "the image name cannot change")
		} else if old == "" {
			a.ImageRepo = next
		}
	}
	set(&a.Name, in.Name)
	for old, next := range map[**string]*string{&a.Description: in.Description, &a.Owner: in.Owner, &a.ExternalURL: in.ExternalURL, &a.ExternalRef: in.ExternalRef} {
		if next != nil {
			*old = next
		}
	}
	move := e
	move.Action, move.Details = "application.reassign", audit.Details{From: a.Product, To: in.Product}
	moves := in.Product != "" && in.Product != a.Product
	var to ProductBase
	if moves {
		var err error
		if to, err = s.newOwner(p, a, in.Product); err != nil {
			return denied(err, move)
		}
	}
	err := store.Tx(s.db, func(tx *sql.Tx) error {
		now := store.Ts(s.now())
		if _, err := tx.Exec(`UPDATE asset SET name=?,description=?,owner=?,image_repo=?,external_url=?,external_ref=?,updated_at=? WHERE id=?`,
			a.Name, a.Description, a.Owner, a.ImageRepo, a.ExternalURL, a.ExternalRef, now, a.ID); err != nil || !moves {
			return err
		}
		if _, err := tx.Exec(`UPDATE asset SET product_id=?,home_namespace_id=NULL WHERE id=?`, to.ID, a.ID); err != nil {
			return taken(err, conflict("asset_exists", "the target product already has an application with this slug"))
		}
		_, err := tx.Exec(`UPDATE stack SET environment_id=NULL,updated_at=? WHERE asset_id=?`, now, a.ID)
		return err
	})
	if err != nil {
		return err
	}
	s.audit(r, p, e)
	if moves {
		s.audit(r, p, move)
		s.publishStacks(`WHERE st.asset_id=? AND st.state!='removed'`, a.ID)
	}
	return s.answerApp(w, http.StatusOK, a.ID)
}

// newOwner is the product an application moves to. Its stacks go along and leave their environments, which belong to the old product, so
// the policy of every namespace with one has to allow the new product (POL-R15).
func (s *server) newOwner(p caller, a Asset, name string) (ProductBase, error) {
	if !p.Global() {
		return ProductBase{}, forbid("forbidden", "only global_admin reassigns an application")
	}
	to, err := products.One(s.db, `WHERE slug=?`, name)
	if err != nil {
		return to, missing(err, invalid("no such product"))
	}
	places, err := store.Strings(s.db, `SELECT DISTINCT namespace_id FROM stack WHERE asset_id=? AND state!='removed'`, a.ID)
	if err != nil {
		return to, err
	}
	for _, id := range places {
		if err := s.admits(id, to.Slug); err != nil {
			return to, err
		}
	}
	return to, nil
}

// admits refuses a product that the policy of a namespace does not allow in it (POL-R15).
func (s *server) admits(namespace, product string) error {
	rules, err := s.rules(namespace)
	if err != nil {
		return err
	}
	if !rules.ProductAllowed(product) {
		return forbid("product_not_allowed_in_namespace", "the namespace policy does not allow this product")
	}
	return nil
}

func (s *server) deleteAsset(w http.ResponseWriter, r *http.Request, p caller) error {
	a, err := s.asset(r, p, authz.Admin, "asset.delete")
	if err != nil {
		return err
	}
	return s.removeApp(w, r, p, a)
}

func (s *server) deleteApplication(w http.ResponseWriter, r *http.Request, p caller) error {
	a, err := s.application(r, p, authz.Admin, "asset.delete")
	if err != nil {
		return err
	}
	return s.removeApp(w, r, p, a)
}

// removeApp deletes an application that never had a stack: removed stacks stay in the history and count too.
func (s *server) removeApp(w http.ResponseWriter, r *http.Request, p caller, a Asset) error {
	e := audit.Event{Namespace: store.Text(a.Namespace), Action: "asset.delete", TargetType: "asset", TargetID: a.ID, Details: audit.Details{Product: a.Product}}
	if a.GitPath != nil {
		return s.gitManaged(*a.GitPath, e)
	}
	n, err := store.Exec(s.db, `DELETE FROM asset WHERE id=?1 AND NOT EXISTS (SELECT 1 FROM stack WHERE asset_id=?1)`, a.ID)
	if err != nil {
		return err
	}
	if n == 0 {
		return failed(conflict("asset_has_stacks", "the application has stacks, or had some that stay in its history"), e)
	}
	s.audit(r, p, e)
	s.publish(events.Event{Type: "application.updated", Product: a.ProductID, Data: Removed{ID: a.ID, Slug: a.Slug, Product: a.Product, Deleted: true}})
	return noContent(w)
}

// promoteApplication records that an application may go to production (D-152). For one from Git, accessLevel in its file decides (D-168).
func (s *server) promoteApplication(w http.ResponseWriter, r *http.Request, p caller) error {
	a, err := s.application(r, p, authz.Operator, "application.promote")
	if err != nil {
		return err
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if strings.TrimSpace(in.Reason) == "" {
		return invalid("reason is required")
	}
	e := audit.Event{Namespace: store.Text(a.Namespace), Action: "application.promote", TargetType: "asset", TargetID: a.ID,
		Details: audit.Details{Slug: a.Slug, Product: a.Product, Reason: in.Reason}}
	if a.GitPath != nil {
		return s.gitManaged(*a.GitPath, e)
	}
	if a.ProdPromoted {
		return writeJSON(w, http.StatusOK, a)
	}
	if _, err := s.db.Exec(`UPDATE asset SET prod_promoted=1,updated_at=? WHERE id=?`, store.Ts(s.now()), a.ID); err != nil {
		return err
	}
	s.audit(r, p, e)
	return s.answerApp(w, http.StatusOK, a.ID)
}
