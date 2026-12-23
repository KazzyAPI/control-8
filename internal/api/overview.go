package api

import (
	"net/http"

	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/image"
	"github.com/KazzyAPI/control-8/internal/store"
)

// placeless is where the columns start that have no environment: after every real one.
const placeless = 1000

// rolloutOf is the newest rollout of one stack, pendingAt the number of undecided grants for one place.
type rolloutOf struct {
	stack   string
	outcome RolloutOutcome
}

type pendingAt struct {
	target, namespace string
	grants            int
}

// productOverview is the matrix of a product: its applications by environment (PRD-030).
func (s *server) productOverview(w http.ResponseWriter, r *http.Request, p caller) error {
	x, err := s.product(r, p, authz.Viewer, "product.overview")
	if err != nil {
		return err
	}
	apps, stacks, err := s.contents(p, x.ID)
	if err != nil {
		return err
	}
	out := Overview{Environments: []OverviewColumn{}, Applications: []OverviewApp{}}
	if out.Product, err = s.show(p, x, apps, stacks); err != nil {
		return err
	}
	out.Totals = Totals{Apps: len(apps), Tally: out.Product.Counts.Tally}
	places, err := s.environmentsOf(p, x.ID)
	if err != nil {
		return err
	}
	for _, e := range places {
		name := e.Name
		out.Environments = append(out.Environments, OverviewColumn{&name, e.Tier, e.Target, e.Namespace, e.Order})
	}
	out.Environments = append(out.Environments, withoutEnvironment(stacks)...)
	cells, err := s.cells(x.ID, stacks)
	if err != nil {
		return err
	}
	for _, a := range apps {
		row := OverviewApp{Slug: a.Slug, Name: a.Name, ManagedBy: a.ManagedBy, Cells: cells[a.Slug]}
		if row.Cells == nil {
			row.Cells = []OverviewCell{}
		}
		out.Applications = append(out.Applications, row)
	}
	return writeJSON(w, http.StatusOK, out)
}

// withoutEnvironment makes a column for each place where stacks run without an environment, as they did before products.
func withoutEnvironment(stacks []Stack) []OverviewColumn {
	seen, out := map[string]bool{}, []OverviewColumn{}
	for _, x := range stacks {
		if at := x.Target + "/" + x.Namespace; x.Environment == nil && !seen[at] {
			seen[at] = true
			out = append(out, OverviewColumn{Tier: x.Tier, Target: x.Target, Namespace: x.Namespace, Order: placeless + len(seen)})
		}
	}
	return out
}

// cells are the stacks by the slug of their application.
func (s *server) cells(product string, stacks []Stack) (map[string][]OverviewCell, error) {
	rollouts, err := store.List(s.db, func(r store.Row) (x rolloutOf, err error) {
		return x, r.Scan(&x.stack, store.JSON(&x.outcome))
	}, `SELECT d.stack_id,d.rollout FROM deployment d WHERE d.rowid IN (SELECT max(o.rowid) FROM deployment o JOIN stack st ON st.id=o.stack_id JOIN asset a ON a.id=st.asset_id
		WHERE a.product_id=? AND o.rollout IS NOT NULL GROUP BY o.stack_id)`, product)
	if err != nil {
		return nil, err
	}
	latest := map[string]*RolloutOutcome{}
	for _, x := range rollouts {
		latest[x.stack] = &x.outcome
	}
	waiting, err := store.List(s.db, func(r store.Row) (x pendingAt, err error) {
		return x, r.Scan(&x.target, &x.namespace, &x.grants)
	}, `SELECT target_id,namespace_id,count(*) FROM access_grant WHERE product_id=? AND status='requested' GROUP BY 1,2`, product)
	if err != nil {
		return nil, err
	}
	pending := map[string]int{}
	for _, x := range waiting {
		pending[x.target+"/"+x.namespace] = x.grants
	}
	out := map[string][]OverviewCell{}
	for _, x := range stacks {
		out[x.Asset] = append(out[x.Asset], OverviewCell{Environment: x.Environment, Target: x.Target, Namespace: x.Namespace, Stack: x.Slug, State: x.State,
			Profile: x.Profile, Desired: x.Desired, Images: running(x), Health: x.Health, DriftCount: len(x.Drift), Rollout: latest[x.ID], PendingGrants: pending[x.TargetID+"/"+x.NamespaceID]})
	}
	return out, nil
}

// running lists what the containers of a stack run.
func running(x Stack) []RunningImage {
	out := []RunningImage{}
	for _, sv := range x.Services {
		digest := store.Null(image.FindDigest(store.Text(sv.ImageID)))
		for _, c := range sv.Containers {
			out = append(out, RunningImage{Container: c.Name, Image: c.Image, Digest: digest})
		}
	}
	return out
}
