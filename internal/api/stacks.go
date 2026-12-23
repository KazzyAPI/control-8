package api

import (
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/events"
	"github.com/KazzyAPI/control-8/internal/inventory"
	"github.com/KazzyAPI/control-8/internal/slug"
	"github.com/KazzyAPI/control-8/internal/store"
)

// The states of a stack that decide what can be done with it.
const (
	draft   = "draft"
	removed = "removed"
)

const servicesOf = `COALESCE((SELECT json_group_array(json(j)) FROM (SELECT json_object('name',name,'kind',kind,'state',state,'health',health,
	'desired_replicas',desired_replicas,'ready_replicas',ready_replicas,'image_ref',image_ref,'image_id',image_id,
	'is_database',json(CASE WHEN is_database THEN 'true' ELSE 'false' END),'containers',json(containers)) j FROM service WHERE stack_id=st.id ORDER BY name)),'[]')`

var stackTable = store.Table[Stack]{
	Select: `SELECT st.id,n.slug,st.slug,a.slug,a.slug,p.slug,e.name,COALESCE(t.name,''),st.runtime,` + store.Tier + `,st.k8s_namespace,st.state,st.safety_profile,st.desired_revision,
		CASE WHEN st.rollout_frozen AND st.health!='unknown' THEN 'frozen' ELSE st.health END,st.rollout_frozen,st.drift,st.digest_status,` + servicesOf + `,st.observed_at,
		n.id,st.target_id,a.product_id,st.environment_id,a.managed_by,COALESCE(e.release_mode,'approval'),a.prod_promoted,
		st.git_hash,a.git_path,st.git_revision,st.git_status,st.git_message,st.git_version,st.git_adopt
		FROM stack st JOIN namespace n ON n.id=st.namespace_id JOIN asset a ON a.id=st.asset_id JOIN product p ON p.id=a.product_id
		LEFT JOIN target t ON t.id=st.target_id LEFT JOIN environment e ON e.id=st.environment_id`,
	Scan: func(r store.Row) (x Stack, err error) {
		err = r.Scan(&x.ID, &x.Namespace, &x.Slug, &x.Asset, &x.Application, &x.Product, &x.Environment, &x.Target, &x.Runtime, &x.Tier, &x.K8sNS, &x.State, &x.Profile, &x.Desired,
			&x.Health, &x.Frozen, store.JSON(&x.Drift), store.JSON(&x.Digest), store.JSON(&x.Services), &x.ObservedAt,
			&x.NamespaceID, &x.TargetID, &x.ProductID, &x.EnvironmentID, &x.ManagedBy, &x.Mode, &x.Promoted,
			&x.GitHash, &x.GitRow.Path, &x.GitRow.Revision, &x.GitRow.Status, &x.GitRow.Message, &x.GitRow.Version, &x.Adopt)
		if x.Tier == prod {
			x.ReleaseMode = &x.Mode
		}
		if x.GitHash != nil {
			x.Git = &x.GitRow
		}
		return x, err
	},
}

// stack finds one stack, stacks all that match.
func (s *server) stack(where string, args ...any) (Stack, error) {
	x, err := stackTable.One(s.db, where, args...)
	x.LogsURL = s.logsURL(x)
	return x, err
}

func (s *server) stacks(where string, args ...any) ([]Stack, error) {
	all, err := stackTable.All(s.db, where, args...)
	for i := range all {
		all[i].LogsURL = s.logsURL(all[i])
	}
	return all, err
}

func (s *server) stackByID(id string) (Stack, error) { return s.stack(`WHERE st.id=?`, id) }

// place is the Kubernetes namespace of the stack (K8S-010).
func (x Stack) place() string {
	if x.K8sNS != nil {
		return *x.K8sNS
	}
	return x.Namespace
}

// entry is an audit entry about the stack.
func (x Stack) entry(action string, d audit.Details) audit.Event {
	return pass{}.entry(action, x, d)
}

// logsURL opens the stack's logs at the log provider (LOG-002).
func (s *server) logsURL(x Stack) *string {
	if s.cfg.LogsURL == "" {
		return nil
	}
	q := url.QueryEscape
	link := strings.NewReplacer("{namespace}", q(x.place()), "{product}", q(x.Product), "{app}", q(x.Asset), "{environment}", q(store.Text(x.Environment))).Replace(s.cfg.LogsURL)
	return &link
}

func (s *server) publishStack(x Stack) {
	if x.State == removed {
		s.publish(events.Event{Type: "stack.removed", Namespace: x.Namespace, Product: x.ProductID, Data: StackRef{x.Namespace, x.Slug}})
		return
	}
	s.publish(events.Event{Type: "stack.updated", Namespace: x.Namespace, Product: x.ProductID, Data: x})
}

// publishStacks publishes every stack that matches, as it is now.
func (s *server) publishStacks(where string, args ...any) {
	all, err := s.stacks(where, args...)
	if err != nil {
		s.log.Error("stacks not published", "err", err)
	}
	for _, x := range all {
		s.publishStack(x)
	}
}

// republish publishes one stack whose observed state has changed.
func (s *server) republish(id string) { s.publishStacks(`WHERE st.id=?`, id) }

// stackFor finds the stack of a route for a caller with at least the role min on it (AUTH-024). Deploying to a product's stack takes a
// role on the product; one on the namespace only shows it (MEM-003, AUTH-028).
func (s *server) stackFor(r *http.Request, p caller, min int, action string) (Stack, error) {
	ns := r.PathValue("ns")
	x, err := s.stack(`WHERE n.slug=? AND st.slug=?`, ns, r.PathValue("stack"))
	if errors.Is(err, sql.ErrNoRows) {
		if err := p.Need(min, ns, ""); err != nil {
			return x, denied(err, audit.Event{Namespace: ns, Action: action})
		}
		return x, notFound()
	}
	if err != nil {
		return x, err
	}
	err = p.Need(min, ns, x.ProductID)
	if errors.Is(err, authz.ErrForbidden) && x.ProductID != unassignedID && p.In("", x.ProductID) == authz.None {
		err = forbid("not_a_member", "deploying needs a product role of at least operator; request product access")
	}
	if err != nil {
		return x, denied(err, x.entry(action, audit.Details{}))
	}
	return x, nil
}

// listStacks shows a namespace role every stack, and a product role that product's stacks (PRD-014).
func (s *server) listStacks(w http.ResponseWriter, r *http.Request, p caller) error {
	win, err := page(r)
	if err != nil {
		return err
	}
	ns := r.PathValue("ns")
	all, err := s.stacks(`WHERE n.slug=? AND st.slug>? AND st.state!='removed' ORDER BY st.slug`, ns, win.after)
	if err != nil {
		return err
	}
	list := pageOf(all, win, func(x Stack) string { return x.Slug }, p.seesStack)
	if len(list.Items) == 0 && p.In(ns, "") == authz.None {
		return denied(notFound(), audit.Event{Namespace: ns, Action: "stack.list"})
	}
	return writeJSON(w, http.StatusOK, list)
}

func (p caller) seesStack(x Stack) (Stack, bool) {
	return x, p.In(x.Namespace, x.ProductID) > authz.None
}

// inventory lists every stack the caller can see (03).
func (s *server) inventory(w http.ResponseWriter, r *http.Request, p caller) error {
	win, err := page(r)
	if err != nil {
		return err
	}
	all, err := s.stacks(`WHERE st.id>?1 AND st.state!='removed' AND (?2='' OR p.slug=?2) ORDER BY st.id`, win.after, r.URL.Query().Get("product"))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, pageOf(all, win, func(x Stack) string { return x.ID }, p.seesStack))
}

func (s *server) getStack(w http.ResponseWriter, r *http.Request, p caller) error {
	x, err := s.stackFor(r, p, authz.Viewer, "stack.get")
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, x)
}

func (s *server) listServices(w http.ResponseWriter, r *http.Request, p caller) error {
	x, err := s.stackFor(r, p, authz.Viewer, "stack.services")
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, Items[inventory.Service]{x.Services})
}

// createStack places an application of the built-in product in a namespace. One of a product goes through its environment (PRD-044).
func (s *server) createStack(w http.ResponseWriter, r *http.Request, p caller) error {
	n, err := s.namespace(r, p, authz.Operator, "stack.create")
	if err != nil {
		return err
	}
	var in struct {
		Slug    string `json:"slug"`
		Asset   string `json:"asset"`
		Target  string `json:"target"`
		Runtime string `json:"runtime"`
		Product string `json:"product"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if !slug.Valid(in.Slug) || !slug.Valid(in.Asset) || !slug.Valid(in.Target) {
		return invalid("slug, asset and target are required slugs")
	}
	found, err := s.seenApps(p, `WHERE a.slug=?1 AND (?2='' OR p.slug=?2)`, in.Asset, in.Product)
	switch {
	case err != nil:
		return err
	case len(found) == 0:
		return bad("unknown_asset", "no such asset")
	case len(found) > 1:
		return bad("asset_ambiguous", "several applications share this slug; pass product")
	case found[0].ProductID != unassignedID:
		return bad("environment_required", "place a product application with POST /products/{product}/applications/{app}/stacks")
	}
	target, _, err := s.target(in.Target)
	if err != nil {
		return err
	}
	return s.placeApp(w, r, p, found[0], in.Runtime, Environment{NamespaceID: n.ID, Namespace: n.Slug, TargetID: target}, in.Slug)
}

// placeApplication puts an application in one of its product's environments (PRD-044).
func (s *server) placeApplication(w http.ResponseWriter, r *http.Request, p caller) error {
	a, err := s.application(r, p, authz.Operator, "stack.create")
	if err != nil {
		return err
	}
	in := struct {
		Environment string `json:"environment"`
		Slug        string `json:"slug"`
	}{Slug: a.Slug}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if a.ProductID == unassignedID || in.Environment == "" || !slug.Valid(in.Slug) {
		return invalid("environment is required (the unassigned product has none); slug must be a slug")
	}
	e, err := environments.One(s.db, `WHERE e.product_id=? AND e.name=?`, a.ProductID, in.Environment)
	if err != nil {
		return missing(err, bad("unknown_environment", "no such environment in this product"))
	}
	return s.placeApp(w, r, p, a, "", e, in.Slug)
}

// placeApp creates the draft stack of an application at a place, for a person.
func (s *server) placeApp(w http.ResponseWriter, r *http.Request, p caller, a Asset, runtime string, at Environment, name string) error {
	e := audit.Event{Namespace: at.Namespace, Action: "stack.create", TargetType: "stack", TargetID: name, Details: audit.Details{Slug: name, Asset: a.Slug, Product: a.Product}}
	if a.GitPath != nil {
		return s.gitManaged(*a.GitPath, e)
	}
	x, err := s.newStack(a, runtime, at, name)
	if err != nil {
		return failed(err, e)
	}
	e.TargetID = x.ID
	s.audit(r, p, e)
	s.publishStack(x)
	return writeJSON(w, http.StatusCreated, x)
}

// newStack stores the draft stack of an application at a place whose policy allows the product (POL-R15). An application that was removed
// from this very place comes back to its old stack: the volumes that a teardown leaves behind carry its label.
func (s *server) newStack(a Asset, runtime string, at Environment, name string) (Stack, error) {
	if a.ManagedBy != control8 {
		code := "tool_managed"
		if a.ManagedBy == "argo" {
			code = "argo_managed"
		}
		return Stack{}, conflict(code, "asset is managed by "+a.ManagedBy+"; it has no stacks")
	}
	if err := s.admits(at.NamespaceID, a.Product); err != nil {
		return Stack{}, err
	}
	kind, err := store.Value[string](s.db, `SELECT kind FROM target WHERE id=?`, at.TargetID)
	if err != nil {
		return Stack{}, missing(err, bad("unknown_target", "no such target"))
	}
	if runtime != "" && runtime != kind {
		return Stack{}, bad("runtime_target_mismatch", "runtime must equal the target kind ("+kind+")")
	}
	exists := conflict("stack_exists", "stack already exists")
	var id string
	err = store.Tx(s.db, func(tx *sql.Tx) error {
		id, err = store.Value[string](tx, `INSERT INTO stack(id,namespace_id,asset_id,target_id,slug,runtime,k8s_namespace,environment_id,created_at,updated_at) VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?9)
			ON CONFLICT(namespace_id,slug) DO UPDATE SET state='draft',environment_id=excluded.environment_id,desired_revision=NULL,safety_profile=NULL,rollout_frozen=0,
			health='unknown',drift='[]',digest_status=NULL,observed_at=NULL,git_version_by=NULL,git_adopt=0,updated_at=excluded.updated_at
			WHERE state='removed' AND asset_id=excluded.asset_id AND target_id=excluded.target_id RETURNING id`,
			auth.NewID("stk"), at.NamespaceID, a.ID, at.TargetID, name, kind, at.Namespace, store.Null(at.ID), store.Ts(s.now()))
		if err != nil {
			return taken(missing(err, exists), exists)
		}
		_, err = tx.Exec(`DELETE FROM service WHERE stack_id=?`, id)
		return err
	})
	if err != nil {
		return Stack{}, err
	}
	return s.stackByID(id)
}

// deleteStack removes a draft. Any other stack gets a teardown deployment (08 Teardown).
func (s *server) deleteStack(w http.ResponseWriter, r *http.Request, p caller) error {
	const action = "stack.delete"
	x, err := s.stackFor(r, p, authz.Operator, action)
	if err != nil {
		return err
	}
	if x.GitHash != nil {
		return s.gitManaged(store.Text(x.GitRow.Path), x.entry(action, audit.Details{}))
	}
	if x.State != draft {
		return s.teardown(w, r, p, x)
	}
	n, err := store.Exec(s.db, `UPDATE stack SET state='removed',updated_at=? WHERE id=? AND state='draft'`, store.Ts(s.now()), x.ID)
	if err != nil {
		return err
	}
	if n == 0 {
		return conflict("invalid_state", "the stack is no longer a draft")
	}
	s.audit(r, p, x.entry(action, audit.Details{}))
	x.State = removed
	s.publishStack(x)
	return noContent(w)
}
