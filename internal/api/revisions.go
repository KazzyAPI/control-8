package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/events"
	"github.com/KazzyAPI/control-8/internal/image"
	"github.com/KazzyAPI/control-8/internal/policy"
	"github.com/KazzyAPI/control-8/internal/redact"
	rt "github.com/KazzyAPI/control-8/internal/runtime"
	k8s "github.com/KazzyAPI/control-8/internal/runtime/kubernetes"
	"github.com/KazzyAPI/control-8/internal/store"
)

// revisions reads whole revisions, revisionHeads leaves out the manifests, which can be large (AUTH-043).
var (
	revisions     = revisionTable("r.manifests_input", "r.rendered")
	revisionHeads = revisionTable("NULL", "NULL")
)

func revisionTable(input, rendered string) store.Table[Revision] {
	return store.Table[Revision]{
		Select: `SELECT r.id,r.number,st.runtime,r.safety_profile,CASE WHEN r.git_commit IS NULL THEN r.origin ELSE 'git' END,r.base_revision,` + input + `,` + rendered + `,
			r.inventory,r.rollout_timeout_seconds,r.digest_poll,r.database_services,r.policy_result,r.created_by,r.created_at,r.git_commit
			FROM revision r JOIN stack st ON st.id=r.stack_id`,
		Scan: func(row store.Row) (v Revision, err error) {
			return v, row.Scan(&v.ID, &v.Number, &v.Runtime, &v.Profile, &v.Origin, &v.Base, &v.Input, store.JSON(&v.Rendered), store.JSON(&v.Inventory),
				&v.Timeout, &v.DigestPoll, store.JSON(&v.Databases), store.JSON(&v.Policy), &v.CreatedBy, &v.CreatedAt, &v.Commit)
		},
	}
}

// revision reads a whole revision of a stack.
func (s *server) revision(stack string, number int) (Revision, error) {
	return revisions.One(s.db, `WHERE r.stack_id=? AND r.number=?`, stack, number)
}

// desired is the revision that a stack runs or should run, or nil before its first deployment.
func (s *server) desired(x Stack) (*Revision, error) {
	if x.Desired == nil {
		return nil, nil
	}
	v, err := s.revision(x.ID, *x.Desired)
	return &v, err
}

// shown hides the secret values of a revision for its way out (RED-009). It changes the rendered objects in place.
func (v Revision) shown() Revision {
	if v.Input != nil {
		text := redact.Manifests(*v.Input)
		v.Input = &text
	}
	redact.Objects(v.Rendered)
	return v
}

// publishRevision announces a new revision without its manifests (AUTH-043).
func (s *server) publishRevision(x Stack, v Revision) {
	v.Input, v.Rendered = nil, nil
	s.publish(events.Event{Type: "revision.created", Namespace: x.Namespace, Product: x.ProductID, Data: v})
}

// draftRevision is what a person, an image update or Git wants a stack to run.
type draftRevision struct {
	Profile    string
	Manifests  string
	Timeout    *int
	DigestPoll bool
	Databases  []string
	Base       *int

	// by is who asks. commit is set for Git.
	by, commit string
	// imageUpdate marks a revision that Control 8 made from the one before. It is refused, not stored, when the policy forbids it.
	imageUpdate bool
}

// timeout is how long the rollout may take, in seconds.
func (d draftRevision) timeout(standard time.Duration) int {
	if d.Timeout != nil {
		return *d.Timeout
	}
	return int(standard / time.Second)
}

func (d draftRevision) check(timeout int) error {
	switch {
	case d.Profile == "":
		return bad("safety_profile_required", "safety_profile is required")
	case !slices.Contains(profiles, d.Profile):
		return invalid("unknown safety_profile")
	case d.Profile == parachute:
		return bad("safety_profile_invalid_for_runtime", "parachute is docker-only")
	case timeout < 30 || timeout > 1800:
		return invalid("rollout_timeout_seconds must be 30..1800")
	case d.DigestPoll && d.Profile != managedRollout:
		return invalid("digest_poll needs managed_rollout")
	}
	return nil
}

// named reports whether one of the objects is called name, as Kind/name.
func named(objs []rt.Object, name string) bool {
	return slices.ContainsFunc(objs, func(o rt.Object) bool { return k8s.Name(o) == name })
}

// databases lists the workloads of a draft that hold data: what runs a known database image, what the draft declares, and what the
// running revision declared. A declaration stays until the workload is gone, so that leaving it out does not end the protection.
func databases(objs []rt.Object, declared []string, was *Revision) ([]string, error) {
	out := append([]string{}, k8s.DetectDatabases(objs)...)
	for _, d := range declared {
		if kind, _, _ := strings.Cut(d, "/"); !k8s.IsWorkload(kind) || !named(objs, d) {
			return nil, invalid("database_services entry " + d + " is not a workload of this revision")
		}
		out = append(out, d)
	}
	if was != nil {
		for _, d := range was.Databases {
			if named(objs, d) {
				out = append(out, d)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// newRevision checks, renders, judges, pins and stores a revision. A registry is only asked for a digest once the policy allows the
// image, and the digest then decides whether a database changes.
func (s *server) newRevision(ctx context.Context, x Stack, in draftRevision) (Revision, error) {
	none := Revision{}
	timeout := in.timeout(s.cfg.RolloutTimeout)
	if err := in.check(timeout); err != nil {
		return none, err
	}
	written, err := k8s.Parse(in.Manifests)
	if err != nil {
		return none, unfit("invalid_manifests", err.Error())
	}
	objs, err := k8s.Parse(in.Manifests)
	if err != nil {
		return none, unfit("invalid_manifests", err.Error())
	}
	was, err := s.desired(x)
	if err != nil {
		return none, err
	}
	dbs, err := databases(written, in.Databases, was)
	if err != nil {
		return none, err
	}
	number, err := store.Value[int](s.db, `SELECT COALESCE(MAX(number),0)+1 FROM revision WHERE stack_id=?`, x.ID)
	if err != nil {
		return none, err
	}
	v := Revision{ID: auth.NewID("rev"), Number: number, Runtime: x.Runtime, Profile: in.Profile, Origin: "user", Base: in.Base, Input: &in.Manifests, Timeout: timeout,
		DigestPoll: in.DigestPoll, Databases: dbs, CreatedBy: in.by, CreatedAt: store.Ts(s.now()), Commit: store.Null(in.commit)}
	if in.imageUpdate {
		v.Origin = "image_update"
	}
	origin := v.Origin
	if v.Commit != nil {
		v.Origin = "git"
	}
	v.Rendered, v.Inventory = k8s.Render(objs, x.ID, x.place(), number, in.Profile)
	if v.Policy, err = s.judge(x, was, v, written); err != nil {
		return none, err
	}
	if v.Policy.Allowed {
		if err := s.pin(ctx, x, v.Rendered); err != nil {
			return none, err
		}
		nameLabels(x, was, v.Rendered)
		if v.Policy, err = s.judge(x, was, v, written); err != nil {
			return none, err
		}
	}
	if in.imageUpdate && !v.Policy.Allowed {
		return none, violates(v.Policy)
	}
	_, err = s.db.Exec(`INSERT INTO revision(id,stack_id,number,safety_profile,origin,base_revision,manifests_input,rendered,inventory,rollout_timeout_seconds,digest_poll,database_services,policy_result,created_by,created_at,git_commit)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, v.ID, x.ID, v.Number, v.Profile, origin, v.Base, v.Input, store.JSON(v.Rendered), store.JSON(v.Inventory), v.Timeout, v.DigestPoll,
		store.JSON(v.Databases), store.JSON(v.Policy), v.CreatedBy, v.CreatedAt, v.Commit)
	return v, taken(err, conflict("revision_conflict", "concurrent revision; retry"))
}

func violates(res policy.Result) *refusal {
	return unfit("policy_violation", "revision violates policy: "+strings.Join(res.Rules(), ", "))
}

// judge evaluates today's rules for a revision, whose manifests are written, against the running revision was. A database changes when
// it is deployed first, when its workload differs, or when the safety profile does (POL-R9). What runs as a database now counts too, so
// a revision that forgets or drops one still needs the approval.
func (s *server) judge(x Stack, was *Revision, v Revision, written []rt.Object) (policy.Result, error) {
	rules, err := s.rules(x.NamespaceID)
	if err != nil {
		return policy.Result{}, err
	}
	dbs, changed := v.Databases, true
	if was != nil {
		dbs = append(slices.Clone(was.Databases), dbs...)
		changed = store.Text(x.Profile) != v.Profile || slices.ContainsFunc(dbs, func(d string) bool { return spec(was.Rendered, d) != spec(v.Rendered, d) })
	}
	return policy.Evaluate(rules, policy.Input{K8sNamespace: x.place(), Home: s.cfg.Home, Profile: v.Profile, Objects: written, DatabaseServices: dbs, DBChanged: changed}), nil
}

// spec is the specification of one object as text, or "" when it is not there.
func spec(objs []rt.Object, name string) string {
	for _, o := range objs {
		if k8s.Name(o) == name {
			return encode(o["spec"])
		}
	}
	return ""
}

// pin turns repo:tag into repo:tag@digest in a prod revision, so that what is scanned is what runs, and what a rollback brings back.
func (s *server) pin(ctx context.Context, x Stack, objs []rt.Object) error {
	if x.Tier != prod || s.scanner == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	pinned := map[string]string{}
	for _, o := range objs {
		for _, c := range k8s.Containers(o) {
			ref := k8s.Str(c, "image")
			if strings.Contains(ref, "@") {
				continue
			}
			if pinned[ref] == "" {
				digest, err := s.resolve(ctx, ref)
				if err != nil {
					s.log.Warn("resolve digest", "image", ref, "err", redact.Text(err.Error()))
					return unfit("image_unresolved", "could not read the digest of "+ref+" from its registry")
				}
				pinned[ref] = ref + "@" + digest
			}
			c["image"] = pinned[ref]
		}
	}
	return nil
}

// nameLabels puts product, app and environment on the pods, so that logs and metrics can be found by name (LOG-001). A workload that is
// otherwise unchanged keeps the labels it has: names alone are no reason to restart it.
func nameLabels(x Stack, was *Revision, objs []rt.Object) {
	for _, o := range objs {
		labels := k8s.Map(k8s.PodTemplate(o), "metadata", "labels")
		if labels == nil || was != nil && named(was.Rendered, k8s.Name(o)) && spec(was.Rendered, k8s.Name(o)) == encode(o["spec"]) {
			continue
		}
		labels["control-8/product"], labels["control-8/app"] = x.Product, x.Asset
		if x.Environment != nil {
			labels["control-8/environment"] = *x.Environment
		}
	}
}

// createRevision stores what somebody wrote in the UI. Values that were hidden from the browser come back from the base revision
// (RED-009).
func (s *server) createRevision(w http.ResponseWriter, r *http.Request, p caller) error {
	const action = "revision.create"
	x, err := s.stackFor(r, p, authz.Operator, action)
	if err != nil {
		return err
	}
	e := x.entry(action, audit.Details{})
	if x.GitHash != nil {
		return s.gitManaged(store.Text(x.GitRow.Path), e)
	}
	var in struct {
		Profile    string   `json:"safety_profile"`
		Manifests  *string  `json:"manifests"`
		Compose    *string  `json:"compose"`
		Timeout    *int     `json:"rollout_timeout_seconds"`
		DigestPoll bool     `json:"digest_poll"`
		Databases  []string `json:"database_services"`
		Base       *int     `json:"base_revision"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	switch {
	case x.State == removed:
		return stackRemoved()
	case in.Manifests == nil || in.Compose != nil:
		return bad("spec_runtime_mismatch", "a kubernetes stack takes manifests, not compose")
	}
	text, err := s.restore(x, *in.Manifests, in.Base)
	if err != nil {
		return failed(err, e)
	}
	v, err := s.newRevision(r.Context(), x, draftRevision{Profile: in.Profile, Manifests: text, Timeout: in.Timeout, DigestPoll: in.DigestPoll, Databases: in.Databases, Base: in.Base, by: p.ID})
	if err != nil {
		return failed(err, e)
	}
	e.TargetType, e.TargetID, e.Details.Number, e.Details.Allowed = "revision", v.ID, v.Number, &v.Policy.Allowed
	s.audit(r, p, e)
	s.publishRevision(x, v)
	return writeJSON(w, http.StatusCreated, v.shown())
}

func stackRemoved() *refusal { return conflict("stack_removed", "stack was removed") }

// restore puts hidden values back that were sent as redact.Hidden.
func (s *server) restore(x Stack, text string, base *int) (string, error) {
	if !strings.Contains(text, redact.Hidden) {
		return text, nil
	}
	unresolved := unfit("hidden_value_unresolved", "a hidden value could not be restored: send base_revision, and keep its container, variable or key name")
	if base == nil {
		return "", unresolved
	}
	v, err := s.revision(x.ID, *base)
	if err != nil {
		return "", missing(err, unresolved)
	}
	full, err := redact.Restore(text, store.Text(v.Input))
	if err != nil {
		return "", unresolved
	}
	return full, nil
}

func (s *server) listRevisions(w http.ResponseWriter, r *http.Request, p caller) error {
	x, err := s.stackFor(r, p, authz.Viewer, "revision.list")
	if err != nil {
		return err
	}
	win, err := page(r)
	if err != nil {
		return err
	}
	after, err := win.number(0)
	if err != nil {
		return err
	}
	all, err := revisionHeads.All(s.db, `WHERE r.stack_id=? AND r.number>? ORDER BY r.number LIMIT ?`, x.ID, after, win.limit+1)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, pageOf(all, win, func(v Revision) string { return strconv.Itoa(v.Number) }, every))
}

// revisionOf finds the revision of a stack that a request names by its number.
func (s *server) revisionOf(x Stack, number string) (Revision, error) {
	n, err := strconv.Atoi(number)
	if err != nil {
		return Revision{}, noSuch("revision")
	}
	v, err := s.revision(x.ID, n)
	return v, missing(err, noSuch("revision"))
}

// getRevision also names the hidden fields that differ from the revision it was based on, never their values (RED-008).
func (s *server) getRevision(w http.ResponseWriter, r *http.Request, p caller) error {
	x, err := s.stackFor(r, p, authz.Viewer, "revision.get")
	if err != nil {
		return err
	}
	v, err := s.revisionOf(x, r.PathValue("n"))
	if err != nil {
		return err
	}
	base := v.Number - 1
	if v.Base != nil {
		base = *v.Base
	}
	old, err := s.revision(x.ID, base)
	if err == nil {
		v.HiddenChanged = redact.Changed(store.Text(old.Input), store.Text(v.Input))
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return writeJSON(w, http.StatusOK, v.shown())
}

// diffRevision is the unified diff of the rendered objects of two revisions, without secret values (RED-008).
func (s *server) diffRevision(w http.ResponseWriter, r *http.Request, p caller) error {
	x, err := s.stackFor(r, p, authz.Viewer, "revision.diff")
	if err != nil {
		return err
	}
	against := r.URL.Query().Get("against")
	if _, err := strconv.Atoi(against); err != nil {
		return bad("invalid_query", "against must be a revision number")
	}
	after, err := s.revisionOf(x, r.PathValue("n"))
	if err != nil {
		return err
	}
	before, err := s.revisionOf(x, against)
	if err != nil {
		return err
	}
	hidden := redact.Changed(store.Text(before.Input), store.Text(after.Input))
	a, err := k8s.YAML(before.shown().Rendered)
	if err != nil {
		return err
	}
	b, err := k8s.YAML(after.shown().Rendered)
	if err != nil {
		return err
	}
	var out strings.Builder
	out.WriteString(unified(lines(a), lines(b), fmt.Sprint("revision ", before.Number), fmt.Sprint("revision ", after.Number)))
	for _, field := range hidden {
		out.WriteString("~ " + field + ": changed (hidden)\n")
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(redact.JSON([]byte(out.String())))
	return nil
}

// requestImageUpdate deploys the desired revision with one image replaced (K8S-050, K8S-052).
func (s *server) requestImageUpdate(w http.ResponseWriter, r *http.Request, p caller) error {
	const action = "image_update.request"
	x, err := s.stackFor(r, p, authz.Operator, action)
	if err != nil {
		return err
	}
	var in struct {
		imageChange
		Reason    string `json:"reason"`
		Tier      string `json:"confirm_environment_tier"`
		Exception string `json:"scan_exception"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	e := x.entry(action, audit.Details{})
	switch {
	case in.Workload == "" || in.Container == "" || strings.TrimSpace(in.Image) == "" || strings.TrimSpace(in.Reason) == "":
		return invalid("workload, container, image and reason are required")
	case store.Text(x.Profile) != managedRollout || x.State != "active" || x.Desired == nil:
		return failed(conflict("image_update_not_allowed", "image updates need an active kubernetes managed_rollout stack"), e)
	case x.Frozen:
		return failed(frozen(), e)
	case x.GitHash != nil:
		return s.gitManaged(store.Text(x.GitRow.Path), e)
	}
	through, err := s.gate(p, x, in.Tier, x.automatic(managedRollout), e)
	if err != nil {
		return err
	}
	v, d, err := s.imageRevision(r.Context(), x, in.imageChange, p.ID)
	if err != nil {
		return failed(err, through.entry(action, x, d))
	}
	s.publishRevision(x, v)
	second, err := s.examine(r.Context(), x, v, in.Exception, &through)
	e = through.entry(action, x, d)
	if err != nil {
		return failed(err, e)
	}
	e.TargetType, e.TargetID = "revision", v.ID
	s.audit(r, p, e)
	return s.answerDeployment(w, r, p, x, order{action: "apply", trigger: "image_update", revision: &v, reason: in.Reason, by: p.ID, approval: v.Policy.RequiresApproval || second, pass: through})
}

func frozen() *refusal {
	return conflict("rollout_frozen", "rollout is frozen after a failed rollback; an admin must deploy")
}

// imageChange names one container and the image it should run.
type imageChange struct {
	Workload  string `json:"workload"`
	Container string `json:"container"`
	Image     string `json:"image"`
}

// imageRevision stores revision N+1: the desired one with one image replaced (K8S-052), for a person or the digest poll. The image keeps
// its name, because another one is a structural change, and it needs a version, which latest is not (D-154).
func (s *server) imageRevision(ctx context.Context, x Stack, c imageChange, by string) (Revision, audit.Details, error) {
	d := audit.Details{Workload: c.Workload, Container: c.Container, To: c.Image, BaseRevision: *x.Desired}
	was, err := s.desired(x)
	if err != nil {
		return Revision{}, d, err
	}
	objs, err := k8s.Parse(store.Text(was.Input))
	if err != nil {
		return Revision{}, d, err
	}
	var found rt.Object
	for _, o := range objs {
		for _, container := range k8s.Containers(o) {
			if k8s.Name(o) == c.Workload && k8s.Str(container, "name") == c.Container {
				found = container
			}
		}
	}
	d.From = k8s.Str(found, "image")
	from, to := image.Parse(d.From), image.Parse(c.Image)
	switch {
	case found == nil:
		return Revision{}, d, refuse(http.StatusNotFound, "not_found", "no such workload or container in the desired revision")
	case from.Name != to.Name:
		return Revision{}, d, bad("image_repo_change", "image must keep the repository "+from.Name)
	case to.Latest() || to.Tag == "" && to.Digest == "":
		return Revision{}, d, bad("invalid_image", "a version is required, and latest is not a version")
	}
	busy, err := store.Value[bool](s.db, `SELECT EXISTS (SELECT 1 FROM deployment WHERE stack_id=? AND status IN ('queued','running'))`, x.ID)
	if err != nil {
		return Revision{}, d, err
	}
	if busy {
		return Revision{}, d, inProgress()
	}
	found["image"] = c.Image
	text, err := k8s.YAML(objs)
	if err != nil {
		return Revision{}, d, err
	}
	v, err := s.newRevision(ctx, x, draftRevision{Profile: was.Profile, Manifests: text, Timeout: &was.Timeout, DigestPoll: was.DigestPoll, Databases: was.Databases, Base: x.Desired, by: by, imageUpdate: true})
	d.Revision = v.Number
	return v, d, err
}
