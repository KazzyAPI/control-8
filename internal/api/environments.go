package api

import (
	"context"
	"database/sql"
	"net/http"
	"slices"
	"time"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/events"
	"github.com/KazzyAPI/control-8/internal/slug"
	"github.com/KazzyAPI/control-8/internal/store"
)

// The release modes of an environment (D-158).
const (
	approval  = "approval"
	automatic = "automatic"
)

var environments = store.Table[Environment]{
	Select: `SELECT e.id,p.slug,e.name,e.tier,COALESCE(t.name,''),n.slug,e.position,` + store.Tier + `,e.release_mode,e.product_id,e.target_id,e.namespace_id
		FROM environment e JOIN product p ON p.id=e.product_id JOIN namespace n ON n.id=e.namespace_id LEFT JOIN target t ON t.id=e.target_id`,
	Scan: func(r store.Row) (e Environment, err error) {
		return e, r.Scan(&e.ID, &e.Product, &e.Name, &e.Tier, &e.Target, &e.Namespace, &e.Order, &e.EffectiveTier, &e.ReleaseMode, &e.ProductID, &e.TargetID, &e.NamespaceID)
	},
}

func (s *server) publishEnvironment(e Environment) {
	s.publish(events.Event{Type: "environment.updated", Product: e.ProductID, Data: e})
}

// environmentsOf lists the environments of a product that the caller can see: all with a role on the product, otherwise those in a
// namespace of theirs.
func (s *server) environmentsOf(p caller, product string) ([]Environment, error) {
	all, err := environments.All(s.db, `WHERE e.product_id=? ORDER BY e.position,e.name`, product)
	return slices.DeleteFunc(all, func(e Environment) bool { return p.In(e.Namespace, product) == authz.None }), err
}

func (s *server) listEnvironments(w http.ResponseWriter, r *http.Request, p caller) error {
	x, err := s.product(r, p, authz.Viewer, "environment.list")
	if err != nil {
		return err
	}
	all, err := s.environmentsOf(p, x.ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, Items[Environment]{all})
}

// environment finds the environment of a route for a caller with at least the role min on the product.
func (s *server) environment(r *http.Request, p caller, min int, action string) (Environment, error) {
	x, err := s.product(r, p, authz.Viewer, action)
	if err != nil {
		return Environment{}, err
	}
	e, err := environments.One(s.db, `WHERE e.product_id=? AND e.name=?`, x.ID, r.PathValue("env"))
	switch {
	case err != nil:
		return e, missing(err, notFound())
	case p.In(e.Namespace, x.ID) == authz.None:
		return e, notFound()
	case min > authz.Viewer && p.In("", x.ID) < min:
		return e, denied(authz.ErrForbidden, e.entry(action))
	}
	return e, nil
}

// entry is an audit entry about the environment.
func (e Environment) entry(action string) audit.Event {
	return audit.Event{Action: action, TargetType: "environment", TargetID: e.ID, Details: audit.Details{Product: e.Product, Name: e.Name}}
}

func (s *server) getEnvironment(w http.ResponseWriter, r *http.Request, p caller) error {
	e, err := s.environment(r, p, authz.Viewer, "environment.get")
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, e)
}

// place is where an environment goes. fresh means that the namespace does not exist yet and belongs to this environment alone.
type place struct {
	target, namespace, slug string
	fresh                   bool
}

// target finds a cluster by name.
func (s *server) target(name string) (id, tier string, err error) {
	err = s.db.QueryRow(`SELECT id,environment_tier FROM target WHERE name=?`, name).Scan(&id, &tier)
	return id, tier, missing(err, bad("unknown_target", "no such target"))
}

// existingPlace resolves a cluster and a namespace. A pod can read every Secret of its namespace, so a namespace opens to a product only
// by somebody responsible for it (D-174): a global admin, an admin of the namespace, or its policy that names the product. One that the
// product uses already is open. The answer does not tell a closed namespace from one that does not exist.
func (s *server) existingPlace(p caller, x ProductBase, target, namespace string) (at place, err error) {
	at.slug = namespace
	if at.target, _, err = s.target(target); err != nil {
		return at, err
	}
	closed := bad("unknown_namespace", "no such namespace, or it is not open to this product: ask a global admin to place the environment, or to name the product in allowed_products of the namespace")
	if p.Global() {
		closed = bad("unknown_namespace", "no such namespace: create it first")
	}
	n, err := namespaces.One(s.db, `WHERE slug=?`, namespace)
	if err != nil {
		return at, missing(err, closed)
	}
	at.namespace = n.ID
	if p.Global() || p.In(namespace, "") >= authz.Admin {
		return at, nil
	}
	own, err := s.ownRules(n.ID)
	if err != nil || own != nil && slices.Contains(own.AllowedProducts, x.Slug) {
		return at, err
	}
	used, err := store.Value[bool](s.db, `SELECT EXISTS (SELECT 1 FROM environment WHERE product_id=? AND namespace_id=?)`, x.ID, n.ID)
	if err == nil && !used {
		err = closed
	}
	return at, err
}

func namespaceTaken(name string) *refusal {
	return conflict("namespace_exists", "namespace "+name+" already exists; choose another name, or ask a product admin to place the environment there")
}

// freshPlace checks that a new non-prod environment can get a namespace nobody uses yet (D-168). The name has to be free in the cluster
// too: a product "kube" with an environment "system" must not end up in kube-system.
func (s *server) freshPlace(ctx context.Context, target, tier, namespace string) (at place, err error) {
	at.slug, at.fresh = namespace, true
	switch {
	case tier != nonProd:
		return at, invalid("namespace is required for a prod environment")
	case !slug.Valid(namespace):
		return at, invalid("namespace " + namespace + " is too long; choose a shorter name")
	}
	var clusterTier string
	if at.target, clusterTier, err = s.target(target); err != nil {
		return at, err
	}
	if clusterTier == prod {
		return at, bad("target_is_prod", "this is a production cluster; ask a product admin")
	}
	unreachable := unavailable("target_unreachable", "could not ask the cluster whether namespace "+namespace+" is free")
	if s.drivers == nil {
		return at, unreachable
	}
	drv, err := s.drivers(target)
	if err != nil {
		return at, unreachable
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	used, err := drv.NamespaceExists(ctx, namespace)
	switch {
	case err != nil:
		return at, unreachable
	case used:
		return at, namespaceTaken(namespace)
	}
	return at, nil
}

// createEnvironment adds an environment. An operator adds non-prod ones, each in a new namespace of its own (D-168); choosing a namespace,
// or prod, stays with product admins.
func (s *server) createEnvironment(w http.ResponseWriter, r *http.Request, p caller) error {
	x, err := s.product(r, p, authz.Operator, "environment.create")
	if err != nil {
		return err
	}
	var in struct {
		Name        string `json:"name"`
		Tier        string `json:"tier"`
		Target      string `json:"target"`
		Namespace   string `json:"namespace"`
		ConfirmProd string `json:"confirm_prod"`
		Order       *int   `json:"order"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	switch {
	case x.Builtin:
		return invalid("the built-in unassigned product has no environments")
	case !slug.Valid(in.Name) || !validTier(in.Tier):
		return invalid("name (slug) and tier (prod|non-prod) are required")
	case in.Tier == prod && in.ConfirmProd != x.Slug:
		return bad("confirm_prod_required", "confirm_prod must equal the product slug when tier is prod")
	}
	entry := audit.Event{Action: "environment.create", TargetType: "environment", TargetID: in.Name, Details: audit.Details{Product: x.Slug, Name: in.Name, Tier: in.Tier, Target: in.Target}}
	var at place
	switch {
	case in.Namespace == "":
		at, err = s.freshPlace(r.Context(), in.Target, in.Tier, x.Slug+"-"+in.Name)
	case p.In("", x.ID) < authz.Admin:
		err = denied(forbid("forbidden", "a product operator adds non-prod environments only, without choosing a namespace"), entry)
	default:
		at, err = s.existingPlace(p, x, in.Target, in.Namespace)
	}
	if err != nil {
		return err
	}
	id := auth.NewID("env")
	err = store.Tx(s.db, func(tx *sql.Tx) error {
		now := store.Ts(s.now())
		if at.fresh {
			at.namespace = auth.NewID("ns")
			if _, err := tx.Exec(`INSERT INTO namespace(id,slug,display_name,environment_tier,created_at,updated_at) VALUES(?1,?2,?2,'non-prod',?3,?3)`, at.namespace, at.slug, now); err != nil {
				return taken(err, namespaceTaken(at.slug))
			}
		}
		position, err := makeRoom(tx, x.ID, in.Tier, in.Order)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO environment(id,product_id,name,tier,target_id,namespace_id,position,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`,
			id, x.ID, in.Name, in.Tier, at.target, at.namespace, position, now, now)
		return taken(err, conflict("environment_exists", "the product already has this environment name or placement"))
	})
	if err != nil {
		return failed(err, entry)
	}
	if at.fresh {
		s.audit(r, p, audit.Event{Namespace: at.slug, Action: "namespace.create", TargetType: "namespace", TargetID: at.namespace, Details: audit.Details{EnvironmentTier: nonProd, Product: x.Slug}})
	}
	entry.TargetID, entry.Details.Namespace = id, at.slug
	s.audit(r, p, entry)
	return s.answerEnvironment(w, http.StatusCreated, id)
}

// makeRoom is the position of a new environment: the one asked for, or the way a release travels, which is before production for non-prod
// and at the end for prod.
func makeRoom(tx *sql.Tx, product, tier string, wanted *int) (int, error) {
	if wanted != nil {
		return *wanted, nil
	}
	position, err := store.Value[int](tx, `SELECT COALESCE((SELECT MIN(position) FROM environment WHERE product_id=?1 AND tier='prod' AND ?2!='prod'),
		(SELECT MAX(position)+1 FROM environment WHERE product_id=?1),1)`, product, tier)
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec(`UPDATE environment SET position=position+1 WHERE product_id=? AND position>=?`, product, position)
	return position, err
}

// answerEnvironment publishes an environment as it is now and answers with it.
func (s *server) answerEnvironment(w http.ResponseWriter, status int, id string) error {
	e, err := environments.One(s.db, `WHERE e.id=?`, id)
	if err != nil {
		return err
	}
	s.publishEnvironment(e)
	return writeJSON(w, status, e)
}

// environmentChange is the body of PATCH /environments/{env}.
type environmentChange struct {
	Tier        *string `json:"tier"`
	Target      *string `json:"target"`
	Namespace   *string `json:"namespace"`
	ConfirmProd string  `json:"confirm_prod"`
	Order       *int    `json:"order"`
	ReleaseMode *string `json:"release_mode"`
}

// allowed checks a change from old to e. Lowering the tier and turning on automatic release take the second person away, so an admin
// cannot do that for themselves (D-122, D-158).
func (s *server) allowed(p caller, old, e Environment, confirm string) error {
	entry := e.entry("environment.update")
	switch {
	case !validTier(e.Tier):
		return invalid("tier must be prod or non-prod")
	case e.Tier == prod && old.Tier != prod && confirm != e.Product:
		return bad("confirm_prod_required", "confirm_prod must equal the product slug when raising the tier to prod")
	case e.Tier != prod && old.Tier == prod && !p.Global():
		entry.Details.Reason = "tier_lowered"
		return denied(forbid("forbidden", "only global_admin lowers an environment tier"), entry)
	case e.ReleaseMode != approval && e.ReleaseMode != automatic:
		return invalid("release_mode must be approval or automatic")
	case e.ReleaseMode == automatic && old.ReleaseMode != automatic && !p.Global():
		entry.Details.Reason = "release_mode"
		return denied(forbid("forbidden", "only global_admin turns on automatic release"), entry)
	case e.ReleaseMode == automatic && old.ReleaseMode != automatic && s.scanner == nil:
		return conflict("scanner_required", "Automatic release needs a vulnerability scanner. docs/ops/install.md shows how to connect one.")
	}
	return nil
}

func (s *server) updateEnvironment(w http.ResponseWriter, r *http.Request, p caller) error {
	old, err := s.environment(r, p, authz.Admin, "environment.update")
	if err != nil {
		return err
	}
	var in environmentChange
	if err := decode(w, r, &in); err != nil {
		return err
	}
	e := old
	set(&e.Tier, in.Tier)
	set(&e.Target, in.Target)
	set(&e.Namespace, in.Namespace)
	set(&e.Order, in.Order)
	set(&e.ReleaseMode, in.ReleaseMode)
	if err := s.allowed(p, old, e, in.ConfirmProd); err != nil {
		return err
	}
	moves := e.Target != old.Target || e.Namespace != old.Namespace
	if moves {
		at, err := s.existingPlace(p, ProductBase{ID: old.ProductID, Slug: old.Product}, e.Target, e.Namespace)
		if err != nil {
			return err
		}
		e.TargetID, e.NamespaceID = at.target, at.namespace
		if !p.Global() {
			e.ReleaseMode = approval
		}
	}
	n, err := store.Exec(s.db, `UPDATE environment SET tier=?1,target_id=?2,namespace_id=?3,position=?4,release_mode=?5,updated_at=?6
		WHERE id=?7 AND NOT (?8 AND EXISTS (SELECT 1 FROM stack WHERE environment_id=?7 AND state!='removed'))`, e.Tier, e.TargetID, e.NamespaceID, e.Order, e.ReleaseMode, store.Ts(s.now()), e.ID, moves)
	if err != nil {
		return taken(err, conflict("environment_exists", "the product already has an environment at this placement"))
	}
	if n == 0 {
		return conflict("environment_in_use", "the environment has stacks; create a new environment and deploy there")
	}
	entry := e.entry("environment.update")
	entry.Details.FromTier, entry.Details.ToTier, entry.Details.Target, entry.Details.Namespace, entry.Details.ReleaseMode = old.Tier, e.Tier, e.Target, e.Namespace, e.ReleaseMode
	s.audit(r, p, entry)
	s.publishStacks(`WHERE st.environment_id=? AND st.state!='removed'`, e.ID)
	return s.answerEnvironment(w, http.StatusOK, e.ID)
}

// deleteEnvironment removes an environment without stacks. Removed stacks keep their row, without an environment.
func (s *server) deleteEnvironment(w http.ResponseWriter, r *http.Request, p caller) error {
	e, err := s.environment(r, p, authz.Admin, "environment.delete")
	if err != nil {
		return err
	}
	err = store.Tx(s.db, func(tx *sql.Tx) error {
		used, err := store.Value[bool](tx, `SELECT EXISTS (SELECT 1 FROM stack WHERE environment_id=? AND state!='removed')`, e.ID)
		if err != nil {
			return err
		}
		if used {
			return conflict("environment_in_use", "the environment still has stacks")
		}
		if _, err := tx.Exec(`UPDATE stack SET environment_id=NULL WHERE environment_id=?`, e.ID); err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM environment WHERE id=?`, e.ID)
		return err
	})
	entry := e.entry("environment.delete")
	if err != nil {
		return failed(err, entry)
	}
	s.audit(r, p, entry)
	e.Deleted = true
	s.publishEnvironment(e)
	return noContent(w)
}
