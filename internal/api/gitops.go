package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/gitops"
	"github.com/KazzyAPI/control-8/internal/image"
	"github.com/KazzyAPI/control-8/internal/redact"
	"github.com/KazzyAPI/control-8/internal/store"
)

// gitActor files what the sync does. It is never a person, so anybody with the role may approve what it files.
const gitActor = "git"

// Where a stack from Git stands: it runs what Git says, waits for something, was refused, may not go to prod, failed to deploy, or runs
// what somebody deployed by hand.
const (
	gitSynced  = "synced"
	gitWaiting = "waiting"
	gitBlocked = "blocked"
	gitLocked  = "locked"
	gitFailed  = "failed"
	gitHeld    = "held"
)

const noVersion = "No version yet. Release one from the app page or a pipeline."

// gitSync is the last look at the application repository. The database holds what is applied; this is for display, and for releases
// between two reads.
type gitSync struct {
	// fetch downloads the repository; nil means that none is configured.
	fetch func(context.Context) (commit string, files gitops.Files, err error)
	// run is held while something from Git is applied.
	run sync.Mutex

	// mu guards the fields below.
	mu               sync.Mutex
	commit, at, fail string
	apps             []gitLook
}

// gitLook is one app of the last read. app.Err is the file's own error, problem is what people read about the app: a version that was
// refused must not block the next one.
type gitLook struct {
	commit, problem string
	app             gitops.App
}

// look finds an app by its folder.
func (g *gitSync) look(path string) (gitLook, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	i := slices.IndexFunc(g.apps, func(l gitLook) bool { return l.app.Path == path })
	if i < 0 {
		return gitLook{}, false
	}
	return g.apps[i], true
}

// WithGit makes the repository the source of truth for every app that has a folder in it (D-160).
func WithGit(src gitops.Source) Option {
	return func(s *server) { s.git.fetch = src.Fetch }
}

// gitManaged refuses an edit to something Git owns and says where to make it.
func (s *server) gitManaged(path string, e audit.Event) error {
	no := conflict("git_managed", "Git manages this app. Change it in "+path+" and merge.")
	no.Path = path
	if s.cfg.GitWebURL != "" {
		no.URL = s.cfg.GitWebURL + "/" + path
	}
	e.TargetType, e.TargetID = "asset", path
	return denied(no, e)
}

// said is what people read about an error of the sync. Only the server log gets an unexpected one.
func (s *server) said(err error) string {
	if err == nil {
		return ""
	}
	no := asRefusal(err)
	if no.Status == http.StatusInternalServerError {
		s.log.Error("git sync", "err", redact.Text(err.Error()))
	}
	return redact.Text(no.Detail)
}

// syncGit makes Control 8 match the repository. When the repository cannot be read, or has no app in it, everything stays as it is: an
// emptied or mistyped repository must not release every app. The download comes before the lock, so that a release does not wait for a
// slow Git host.
func (s *server) syncGit(ctx context.Context) {
	reading, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	commit, files, err := s.git.fetch(reading)
	s.git.run.Lock()
	defer s.git.run.Unlock()
	apps := gitops.Parse(files)
	if err == nil && len(apps) == 0 {
		err = errors.New("the repository has no apps/<product>/<app>/app.yaml")
	}
	if err != nil {
		s.gitUnread(commit, redact.Text(err.Error()))
		return
	}
	looks, paths := make([]gitLook, len(apps)), make([]string, len(apps))
	for i, a := range apps {
		if err = s.syncApp(ctx, commit, a); a.Err != nil {
			err = invalid(a.Err.Error())
		}
		looks[i], paths[i] = gitLook{commit: commit, problem: s.said(err), app: a}, a.Path
	}
	if err := s.releaseFromGit(paths); err != nil {
		s.log.Error("git sync: apps not released", "err", err)
	}
	s.git.mu.Lock()
	defer s.git.mu.Unlock()
	s.git.commit, s.git.at, s.git.fail, s.git.apps = commit, store.Ts(s.now()), "", looks
}

// gitUnread keeps why the repository could not be used, and records it once. A commit means that it was read but has no app in it yet:
// the setup guide needs to know that the connection works.
func (s *server) gitUnread(commit, why string) {
	s.git.mu.Lock()
	known := s.git.fail == why
	s.git.fail = why
	if commit != "" {
		s.git.commit, s.git.at = commit, store.Ts(s.now())
	}
	s.git.mu.Unlock()
	if known {
		return
	}
	s.log.Warn("git sync", "err", why)
	s.system(audit.Event{Action: "git.sync", TargetType: "repository", Outcome: audit.Failed, Details: audit.Details{Error: why}})
}

// offGit is the SQL that hands a stack back to the UI.
const offGit = `UPDATE stack SET git_hash=NULL,git_revision=NULL,git_status=NULL,git_message=NULL,git_version=NULL,git_version_by=NULL,git_adopt=0 WHERE `

// releaseFromGit hands apps whose folder is gone back to the UI. Nothing is torn down: deleting a folder must not delete production.
func (s *server) releaseFromGit(paths []string) error {
	gone, err := assets.All(s.db, `WHERE a.git_path IS NOT NULL AND a.git_path NOT IN (SELECT value FROM json_each(?))`, store.JSON(paths))
	if err != nil {
		return err
	}
	for _, a := range gone {
		if err := store.Tx(s.db, func(tx *sql.Tx) error {
			for _, query := range []string{`UPDATE asset SET git_path=NULL WHERE id=?`, offGit + `asset_id=?`, `DELETE FROM role_binding WHERE git_asset=?`} {
				if _, err := tx.Exec(query, a.ID); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
		s.system(audit.Event{Action: "git.app_released", TargetType: "asset", TargetID: a.ID, Details: audit.Details{Product: a.Product, App: a.Slug, Path: *a.GitPath}})
		a.GitPath = nil
		s.publishApp(a)
		s.publishStacks(`WHERE st.asset_id=? AND st.state!='removed'`, a.ID)
	}
	return nil
}

// syncApp applies one folder. A problem with one environment does not stop the others.
func (s *server) syncApp(ctx context.Context, commit string, in gitops.App) error {
	if in.Err != nil {
		return nil
	}
	x, err := products.One(s.db, `WHERE slug=? AND builtin=0`, in.Product)
	if err != nil {
		return missing(err, invalid("product "+in.Product+" does not exist in Control 8; create it there first"))
	}
	a, err := s.syncAsset(x, commit, in)
	if err != nil {
		return err
	}
	if err := s.syncBindings(x, a, commit, in.Bindings); err != nil {
		return err
	}
	var problems []string
	names := slices.Sorted(maps.Keys(in.Environments))
	for _, name := range names {
		if err := s.syncEnv(ctx, commit, a, name, in.Environments[name], nil); err != nil {
			problems = append(problems, name+": "+s.said(err))
		}
	}
	if err := s.leaveGit(a, commit, names); err != nil {
		return err
	}
	if problems != nil {
		return unfit("release_refused", strings.Join(problems, "; "))
	}
	return nil
}

// syncAsset stores what the file says about the app itself. The name of its image never changes (D-154).
func (s *server) syncAsset(x ProductBase, commit string, in gitops.App) (Asset, error) {
	repo, err := imageName(in.Image)
	if err != nil {
		return Asset{}, invalid("image is the image name, with no tag")
	}
	now := store.Ts(s.now())
	a, err := assets.One(s.db, `WHERE a.product_id=? AND a.slug=?`, x.ID, in.Slug)
	if errors.Is(err, sql.ErrNoRows) {
		a = Asset{ID: auth.NewID("ast"), Slug: in.Slug, Name: in.Name, ManagedBy: control8, Product: x.Slug, ProductID: x.ID}
		_, err = s.db.Exec(`INSERT INTO asset(id,product_id,slug,name,managed_by,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`, a.ID, x.ID, a.Slug, a.Name, a.ManagedBy, now, now)
	}
	if err != nil {
		return a, err
	}
	was := image.Parse(store.Text(a.ImageRepo)).Name
	switch {
	case a.ManagedBy != control8:
		return a, conflict("tool_managed", "this app is registered as managed by "+a.ManagedBy)
	case was != "" && was != store.Text(repo):
		return a, conflict("image_repo_immutable", "the image name is "+was+" and cannot change")
	}
	next := a
	next.GitPath, next.Name, next.Description, next.Owner, next.ImageRepo, next.ProdPromoted = &in.Path, in.Name, store.Null(in.Description), store.Null(in.Owner), repo, in.AccessLevel == prod
	if encode(next) == encode(a) {
		return a, nil
	}
	if _, err := s.db.Exec(`UPDATE asset SET git_path=?,name=?,description=?,owner=?,image_repo=?,prod_promoted=?,updated_at=? WHERE id=?`,
		next.GitPath, next.Name, next.Description, next.Owner, next.ImageRepo, next.ProdPromoted, now, a.ID); err != nil {
		return a, err
	}
	s.system(audit.Event{Action: "git.app_sync", TargetType: "asset", TargetID: a.ID,
		Details: audit.Details{Product: x.Slug, App: a.Slug, Path: in.Path, AccessLevel: in.AccessLevel, Commit: commit}})
	s.publishApp(next)
	return next, nil
}

// syncBindings replaces the roles that this app's file gives on its product. Roles given in Control 8 are not touched.
func (s *server) syncBindings(x ProductBase, a Asset, commit string, want []gitops.Binding) error {
	next := make([]string, len(want))
	for i, b := range want {
		next[i] = b.Role + ":" + b.Group
	}
	slices.Sort(next)
	next = slices.Compact(next)
	have, err := store.Strings(s.db, `SELECT role||':'||idp_group FROM role_binding WHERE git_asset=? ORDER BY 1`, a.ID)
	if err != nil || slices.Equal(next, have) {
		return err
	}
	if err := store.Tx(s.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM role_binding WHERE git_asset=?`, a.ID); err != nil {
			return err
		}
		for _, b := range next {
			role, group, _ := strings.Cut(b, ":")
			if _, err := tx.Exec(`INSERT INTO role_binding(id,idp_group,product_id,role,git_asset) VALUES(?,?,?,?,?)`, auth.NewID("rb"), group, x.ID, role, a.ID); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	s.system(audit.Event{Action: "git.bindings_sync", TargetType: "product", TargetID: x.ID, Details: audit.Details{Product: x.Slug, App: a.Slug, Bindings: next, Commit: commit}})
	return nil
}

// leaveGit hands the environments that left the file back to the UI. Their workloads keep running.
func (s *server) leaveGit(a Asset, commit string, listed []string) error {
	gone, err := s.stacks(`WHERE st.asset_id=? AND st.git_hash IS NOT NULL AND st.state!='removed' AND COALESCE(e.name,'') NOT IN (SELECT value FROM json_each(?))`, a.ID, store.JSON(listed))
	if err != nil {
		return err
	}
	for _, x := range gone {
		if _, err := s.db.Exec(offGit+`id=?`, x.ID); err != nil {
			return err
		}
		s.system(x.entry("git.stack_released", audit.Details{Commit: commit}))
		s.republish(x.ID)
	}
	return nil
}

// gitStack finds the stack of an app in an environment, and places the app there when it is new.
func (s *server) gitStack(a Asset, env, commit string) (Stack, error) {
	at, err := environments.One(s.db, `WHERE e.product_id=? AND e.name=?`, a.ProductID, env)
	if err != nil {
		return Stack{}, missing(err, invalid("the product has no such environment in Control 8; add it on the app's page"))
	}
	x, err := s.placed(a, env)
	if !errors.Is(err, sql.ErrNoRows) {
		return x, err
	}
	if x, err = s.newStack(a, "", at, a.Slug); err != nil {
		return x, err
	}
	s.system(x.entry("stack.create", audit.Details{Slug: x.Slug, Asset: a.Slug, Commit: commit}))
	return x, nil
}

// syncEnv places the app if needed, stores a revision when its files or its version changed, and releases it. by is set when somebody
// released a version (D-169).
func (s *server) syncEnv(ctx context.Context, commit string, a Asset, env string, in gitops.Env, by *versionedBy) error {
	x, err := s.gitStack(a, env, commit)
	if err != nil {
		return err
	}
	if x.Adopt != in.Adopt {
		if _, err := s.db.Exec(`UPDATE stack SET git_adopt=? WHERE id=?`, in.Adopt, x.ID); err != nil {
			return err
		}
		x.Adopt = in.Adopt
	}
	next, err := s.nextRelease(x, store.Text(a.ImageRepo), in, by)
	if err != nil {
		return err
	}
	if next.missing {
		s.setGit(x, gitWaiting, noVersion)
		return nil
	}
	if next.again || store.Text(x.GitHash) != next.hash {
		if x, err = s.storeRelease(ctx, x, commit, in, next); err != nil {
			return err
		}
	}
	status, why, err := s.releaseGit(ctx, x)
	if err != nil {
		status, why = gitWaiting, s.said(err)
	}
	s.setGit(x, status, why)
	return nil
}

// nextRelease is what a stack should run: the files with the version in them, their fingerprint, and who is behind it.
type nextRelease struct {
	manifests, hash, actor string
	// again releases the same thing once more, after it failed or was rolled back.
	again bool
	// missing means that the YAML leaves the version open and there is none yet.
	missing bool
}

// nextRelease finds the version that a stack should run, unless the YAML sets it, and remembers it. That is the one somebody releases
// now, the one released last, or the one that ran before the YAML left it open. Adopt is no part of the fingerprint: it is no reason for
// a new revision.
func (s *server) nextRelease(x Stack, repo string, in gitops.Env, by *versionedBy) (next nextRelease, err error) {
	in.Adopt = false
	print := encode(in) + in.Manifests
	next.manifests, next.actor = in.Manifests, gitActor
	_, open, err := withVersion(in.Manifests, repo, "")
	if err != nil {
		return next, err
	}
	version, releasedBy := x.GitRow.Version, (*string)(nil)
	switch {
	case !open:
		version = nil
	case by != nil:
		if next.again, err = s.unlucky(x, by.version); err != nil {
			return next, err
		}
		version, releasedBy = &by.version, &by.actor
	case version == nil:
		running, err := s.runningVersion(x, repo)
		if err != nil {
			return next, err
		}
		version = &running
	default:
		if releasedBy, err = store.Value[*string](s.db, `SELECT git_version_by FROM stack WHERE id=?`, x.ID); err != nil {
			return next, err
		}
	}
	if releasedBy != nil {
		next.actor = *releasedBy
	}
	next.missing = version != nil && *version == ""
	if _, err := s.db.Exec(`UPDATE stack SET git_version=?1,git_version_by=?2,git_hash=CASE WHEN ?3 THEN '' ELSE git_hash END WHERE id=?4`, version, releasedBy, next.missing, x.ID); err != nil {
		return next, err
	}
	if version != nil && !next.missing {
		if next.manifests, _, err = withVersion(in.Manifests, repo, *version); err != nil {
			return next, err
		}
		print += "\x00" + *version
	}
	sum := sha256.Sum256([]byte(print))
	next.hash = hex.EncodeToString(sum[:])
	return next, nil
}

// unlucky reports whether this version is the last one and did not make it, so that releasing it again is a new try.
func (s *server) unlucky(x Stack, version string) (bool, error) {
	if x.GitRow.Revision == nil || store.Text(x.GitRow.Version) != version {
		return false, nil
	}
	v, err := s.revision(x.ID, *x.GitRow.Revision)
	if err != nil {
		return false, err
	}
	at, err := s.standing(v, x)
	return at.status == gitFailed || at.status == gitHeld, err
}

// storeRelease makes a revision of what Git wants and returns the stack that points to it. What waits for approval from before it is
// cancelled.
func (s *server) storeRelease(ctx context.Context, x Stack, commit string, in gitops.Env, next nextRelease) (Stack, error) {
	v, err := s.newRevision(ctx, x, draftRevision{Profile: in.Profile, Manifests: next.manifests, Timeout: in.Timeout, Databases: in.Databases, by: next.actor, commit: commit})
	if err != nil {
		s.setGit(x, gitBlocked, s.said(err))
		return x, err
	}
	if _, err := s.db.Exec(`UPDATE stack SET git_hash=?,git_revision=?,git_version_by=NULL WHERE id=?`, next.hash, v.Number, x.ID); err != nil {
		return x, err
	}
	e := x.entry("revision.create", audit.Details{Number: v.Number, Commit: commit, CreatedBy: next.actor})
	e.TargetType, e.TargetID = "revision", v.ID
	s.system(e)
	s.publishRevision(x, v)
	if err := s.dropStale(x, v); err != nil {
		return x, err
	}
	return s.stackByID(x.ID)
}

// dropStale cancels what was filed for an older commit or version and nobody has approved yet.
func (s *server) dropStale(x Stack, v Revision) error {
	ids, err := store.Strings(s.db, `UPDATE deployment SET status='cancelled',error='replaced by a newer release',finished_at=?1,updated_at=?1 WHERE stack_id=?2 AND status='pending_approval' AND revision_id!=?3
		AND EXISTS (SELECT 1 FROM revision r WHERE r.id=revision_id AND r.git_commit IS NOT NULL AND r.created_by=requested_by) RETURNING id`, store.Ts(s.now()), x.ID, v.ID)
	for _, id := range ids {
		e := x.entry("deployment.cancel", audit.Details{Reason: "newer_commit"})
		e.TargetType, e.TargetID = "deployment", id
		s.system(e)
		s.publishDeployment(id)
	}
	return err
}

// setGit stores where a stack from Git stands, and tells everybody when that changed.
func (s *server) setGit(x Stack, status, why string) {
	if store.Text(x.GitRow.Status) == status && store.Text(x.GitRow.Message) == why {
		return
	}
	s.write("git status", `UPDATE stack SET git_status=?,git_message=? WHERE id=?`, status, why, x.ID)
	if status == gitBlocked {
		e := x.entry("git.release", audit.Details{Error: why})
		e.Outcome = audit.Failed
		s.system(e)
	}
	s.republish(x.ID)
}

// awaited says what a deployment that has not ended is waiting for.
func awaited(id, status string) string {
	if status == pendingApproval {
		return "Deployment " + id + " needs someone's approval."
	}
	return "Deployment " + id + " is " + status + "."
}

// releaseGit deploys the stack's Git revision once and says where it stands. A failed deployment is not repeated until the files change; a
// blocked or waiting one is tried again on the next sync.
func (s *server) releaseGit(ctx context.Context, x Stack) (status, why string, err error) {
	v, err := s.revision(x.ID, *x.GitRow.Revision)
	if err != nil {
		return "", "", err
	}
	at, err := s.standing(v, x)
	if err != nil || at.status != "" {
		return at.status, at.message, err
	}
	busy, err := store.Value[bool](s.db, `SELECT EXISTS (SELECT 1 FROM deployment WHERE stack_id=? AND status IN ('queued','running','pending_approval'))`, x.ID)
	if err != nil {
		return "", "", err
	}
	res, err := s.evaluate(x, v)
	if err != nil {
		return "", "", err
	}
	const another = "Another deployment of this stack is open."
	switch {
	case busy:
		return gitWaiting, another, nil
	case x.Frozen:
		return gitBlocked, "The rollout is frozen after a failed rollback; an admin must deploy.", nil
	case !s.reachable(x.Target):
		return gitWaiting, "The cluster is not reachable.", nil
	case !res.Allowed:
		return gitBlocked, "Policy: " + strings.Join(res.Rules(), ", ") + ".", nil
	case x.levelCheck() != nil:
		return gitLocked, s.said(x.levelCheck()), nil
	case x.Tier == prod && !x.automatic(v.Profile):
		return gitWaiting, fmt.Sprintf("Revision %d is ready. This environment needs a person with prod access to deploy it.", v.Number), nil
	}
	var through pass
	if _, err := s.examine(ctx, x, v, "", &through); err != nil {
		return gitBlocked, s.said(err), nil
	}
	id, status, err := s.file(x, order{action: "apply", trigger: "manual", revision: &v, by: v.CreatedBy, approval: res.RequiresApproval, pass: through}, s.system)
	switch no := (*refusal)(nil); {
	case errors.As(err, &no):
		return gitWaiting, another, nil
	case err != nil:
		return "", "", err
	}
	return gitWaiting, awaited(id, status), nil
}

// standing is where a revision from Git is. The status is "" while it is neither live nor in a deployment.
type standing struct {
	status, message string
	deployment      *Deployment
}

// standing looks at the last deployment of a revision first and at the stack afterwards, because the end of a deployment changes both at
// once.
func (s *server) standing(v Revision, x Stack) (at standing, err error) {
	d, err := deploymentHeads.One(s.db, `WHERE d.revision_id=? ORDER BY d.rowid DESC LIMIT 1`, v.ID)
	if err == nil {
		at.deployment = &d
	} else if !errors.Is(err, sql.ErrNoRows) {
		return at, err
	}
	live, err := store.Value[*int](s.db, `SELECT desired_revision FROM stack WHERE id=?`, x.ID)
	switch {
	case err != nil:
		return at, err
	case live != nil && *live == v.Number:
		at.status = gitSynced
	case at.deployment == nil:
	case d.Status == pendingApproval || d.Status == queued || d.Status == "running":
		at.status, at.message = gitWaiting, awaited(d.ID, d.Status)
	case d.Status == succeeded:
		at.status, at.message = gitHeld, "Someone deployed another revision by hand. The next release takes over again."
	default:
		at.status, at.message = gitFailed, "Deployment "+d.ID+" "+d.Status+". Merge a fix, or deploy it by hand."
	}
	return at, nil
}

// getGit reports the last sync, limited to the products the caller can see. An app of a product that does not exist is shown to global
// admins, who can create it.
func (s *server) getGit(w http.ResponseWriter, _ *http.Request, p caller) error {
	s.git.mu.Lock()
	apps := s.git.apps
	out := GitStatus{Enabled: s.git.fetch != nil, WebURL: store.Null(s.cfg.GitWebURL), Commit: store.Null(s.git.commit), SyncedAt: store.Null(s.git.at), Error: store.Null(s.git.fail), Items: []GitApp{}}
	s.git.mu.Unlock()
	all, err := products.All(s.db, ``)
	if err != nil {
		return err
	}
	ids := map[string]string{}
	for _, x := range all {
		ids[x.Slug] = x.ID
	}
	stacks, err := s.stacks(`WHERE st.git_hash IS NOT NULL AND st.state!='removed' ORDER BY e.position,e.name`)
	if err != nil {
		return err
	}
	places := map[string][]GitEnv{}
	for _, x := range stacks {
		path := store.Text(x.GitRow.Path)
		places[path] = append(places[path], GitEnv{Environment: store.Text(x.Environment), Tier: x.Tier, Namespace: x.Namespace, Stack: x.Slug, Revision: x.GitRow.Revision, Status: x.GitRow.Status, Message: x.GitRow.Message})
	}
	for _, g := range apps {
		id := ids[g.app.Product]
		sees, err := s.seesProduct(p, id)
		if err != nil {
			return err
		}
		if !sees && !(id == "" && p.Global()) {
			continue
		}
		app := GitApp{Product: g.app.Product, Application: g.app.Slug, Path: g.app.Path, Error: store.Null(g.problem), Environments: places[g.app.Path]}
		if app.Environments == nil {
			app.Environments = []GitEnv{}
		}
		out.Items = append(out.Items, app)
	}
	return writeJSON(w, http.StatusOK, out)
}
