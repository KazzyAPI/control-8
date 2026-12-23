package api

import (
	"database/sql"
	"net/http"
	"slices"
	"strings"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/slug"
	"github.com/KazzyAPI/control-8/internal/store"
)

// The environment tiers (GRT-001).
const (
	prod    = "prod"
	nonProd = "non-prod"
)

func validTier(tier string) bool { return tier == prod || tier == nonProd }

var namespaces = store.Table[Namespace]{
	Select: `SELECT id,slug,display_name,environment_tier,approver_group,description,created_at FROM namespace`,
	Scan: func(r store.Row) (n Namespace, err error) {
		return n, r.Scan(&n.ID, &n.Slug, &n.Name, &n.Tier, &n.Approvers, &n.Description, &n.CreatedAt)
	},
}

// namespace finds the namespace of a route for a caller with at least the role min in it.
func (s *server) namespace(r *http.Request, p caller, min int, action string) (Namespace, error) {
	name := r.PathValue("ns")
	if err := p.Need(min, name, ""); err != nil {
		return Namespace{}, denied(err, audit.Event{Namespace: name, Action: action})
	}
	n, err := namespaces.One(s.db, `WHERE slug=?`, name)
	return n, missing(err, notFound())
}

// placedProduct says that a product has a stack in a namespace.
type placedProduct struct{ namespace, product string }

// listNamespaces shows the namespaces with a role of the caller, and those where a product role lets them see a stack (PRD-014).
func (s *server) listNamespaces(w http.ResponseWriter, r *http.Request, p caller) error {
	win, err := page(r)
	if err != nil {
		return err
	}
	placed, err := store.List(s.db, func(r store.Row) (x placedProduct, err error) {
		return x, r.Scan(&x.namespace, &x.product)
	}, `SELECT DISTINCT st.namespace_id,a.product_id FROM stack st JOIN asset a ON a.id=st.asset_id WHERE st.state!='removed'`)
	if err != nil {
		return err
	}
	all, err := namespaces.All(s.db, `WHERE slug>? ORDER BY slug`, win.after)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, pageOf(all, win, func(n Namespace) string { return n.Slug }, func(n Namespace) (Namespace, bool) {
		return n, p.In(n.Slug, "") > authz.None || slices.ContainsFunc(placed, func(x placedProduct) bool {
			return x.namespace == n.ID && p.In("", x.product) > authz.None
		})
	}))
}

const needsApprovers = "prod namespaces require approver_group"

func (s *server) createNamespace(w http.ResponseWriter, r *http.Request, p caller) error {
	if err := p.Need(authz.GlobalAdmin, "", ""); err != nil {
		return denied(err, audit.Event{Action: "namespace.create"})
	}
	var in struct {
		Slug        string `json:"slug"`
		Name        string `json:"display_name"`
		Tier        string `json:"environment_tier"`
		Approvers   string `json:"approver_group"`
		Description string `json:"description"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	switch {
	case !slug.Valid(in.Slug) || strings.TrimSpace(in.Name) == "":
		return invalid("slug and display_name are required")
	case !validTier(in.Tier):
		return invalid("environment_tier must be prod or non-prod")
	case in.Tier == prod && in.Approvers == "":
		return bad("approver_group_missing", needsApprovers)
	}
	now := store.Ts(s.now())
	n := Namespace{ID: auth.NewID("ns"), Slug: in.Slug, Name: in.Name, Tier: in.Tier, Approvers: store.Null(in.Approvers), Description: store.Null(in.Description), CreatedAt: now}
	e := audit.Event{Namespace: n.Slug, Action: "namespace.create", TargetType: "namespace", TargetID: n.ID,
		Details: audit.Details{EnvironmentTier: n.Tier, ApproverGroup: in.Approvers}}
	if _, err := s.db.Exec(`INSERT INTO namespace(id,slug,display_name,environment_tier,approver_group,description,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`,
		n.ID, n.Slug, n.Name, n.Tier, n.Approvers, n.Description, now, now); err != nil {
		e.TargetID = n.Slug
		return failed(taken(err, conflict("namespace_exists", "namespace already exists")), e)
	}
	s.audit(r, p, e)
	return writeJSON(w, http.StatusCreated, n)
}

func (s *server) getNamespace(w http.ResponseWriter, r *http.Request, p caller) error {
	n, err := s.namespace(r, p, authz.Viewer, "namespace.get")
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, n)
}

// set replaces a value when the request has one.
func set[T any](v *T, in *T) {
	if in != nil {
		*v = *in
	}
}

func (s *server) updateNamespace(w http.ResponseWriter, r *http.Request, p caller) error {
	n, err := s.namespace(r, p, authz.Admin, "namespace.update")
	if err != nil {
		return err
	}
	var in struct {
		Name        *string `json:"display_name"`
		Description *string `json:"description"`
		Tier        *string `json:"environment_tier"`
		Approvers   *string `json:"approver_group"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	e := audit.Event{Namespace: n.Slug, Action: "namespace.update", TargetType: "namespace", TargetID: n.ID}
	if (in.Tier != nil || in.Approvers != nil) && !p.Global() {
		e.Details.Reason = "tier_or_approver_group"
		return denied(forbid("forbidden", "only global_admin changes environment_tier or approver_group"), e)
	}
	before, approvers := n.Tier, store.Text(n.Approvers)
	set(&n.Name, in.Name)
	set(&n.Tier, in.Tier)
	set(&approvers, in.Approvers)
	if in.Description != nil {
		n.Description = in.Description
	}
	n.Approvers = store.Null(approvers)
	switch {
	case !validTier(n.Tier):
		return invalid("environment_tier must be prod or non-prod")
	case strings.TrimSpace(n.Name) == "":
		return invalid("display_name must not be empty")
	case n.Tier == prod && approvers == "":
		return bad("approver_group_missing", needsApprovers)
	}
	if _, err := s.db.Exec(`UPDATE namespace SET display_name=?,description=?,environment_tier=?,approver_group=?,updated_at=? WHERE id=?`,
		n.Name, n.Description, n.Tier, n.Approvers, store.Ts(s.now()), n.ID); err != nil {
		return err
	}
	e.Details = audit.Details{FromTier: before, ToTier: n.Tier, ApproverGroup: approvers}
	if n.Tier != before {
		change := e
		change.Action = "namespace.tier_change"
		s.audit(r, p, change)
	}
	s.audit(r, p, e)
	return writeJSON(w, http.StatusOK, n)
}

// deleteNamespace forgets an empty namespace (DOM-011). The Kubernetes namespace stays.
func (s *server) deleteNamespace(w http.ResponseWriter, r *http.Request, p caller) error {
	name := r.PathValue("ns")
	e := audit.Event{Namespace: name, Action: "namespace.delete", TargetType: "namespace", TargetID: name}
	if err := p.Need(authz.GlobalAdmin, "", ""); err != nil {
		return denied(err, e)
	}
	n, err := namespaces.One(s.db, `WHERE slug=?`, name)
	if err != nil {
		return failed(missing(err, notFound()), e)
	}
	e.TargetID = n.ID
	err = store.Tx(s.db, func(tx *sql.Tx) error {
		used, err := store.Value[int](tx, `SELECT (SELECT count(*) FROM asset WHERE home_namespace_id=?1)+(SELECT count(*) FROM stack WHERE namespace_id=?1)
			+(SELECT count(*) FROM environment WHERE namespace_id=?1)`, n.ID)
		if err != nil {
			return err
		}
		if used > 0 {
			return conflict("namespace_not_empty", "namespace still has assets")
		}
		if _, err := tx.Exec(`DELETE FROM policy WHERE namespace_id=?`, n.ID); err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM namespace WHERE id=?`, n.ID)
		return err
	})
	if err != nil {
		return failed(err, e)
	}
	s.audit(r, p, e)
	return noContent(w)
}
