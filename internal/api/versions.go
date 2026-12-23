package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/gitops"
	"github.com/KazzyAPI/control-8/internal/image"
	k8s "github.com/KazzyAPI/control-8/internal/runtime/kubernetes"
	"github.com/KazzyAPI/control-8/internal/store"
)

// releaseTime is how long a release may take once it has its turn, checks included.
const releaseTime = 2 * time.Minute

var tags = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

// versionedBy is one release of a version: which one, and who asked for it.
type versionedBy struct{ version, actor string }

// withVersion puts a version on every container that runs the app's image without a tag (D-169). open is false when there is none: then
// the YAML decides. Manifests that cannot be read are left for newRevision to refuse.
func withVersion(manifests, repo, version string) (out string, open bool, err error) {
	objs, err := k8s.Parse(manifests)
	if err != nil || repo == "" {
		return manifests, false, nil
	}
	for _, o := range objs {
		for _, c := range k8s.Containers(o) {
			if k8s.Str(c, "image") == repo {
				c["image"], open = repo+":"+version, true
			}
		}
	}
	if !open {
		return manifests, false, nil
	}
	out, err = k8s.YAML(objs)
	return out, true, err
}

// runningVersion is the tag that runs now, so that an app that stops writing its tag in the YAML keeps the version it has.
func (s *server) runningVersion(x Stack, repo string) (string, error) {
	v, err := s.desired(x)
	if err != nil || v == nil {
		return "", err
	}
	for _, text := range imagesOf(v.Rendered) {
		if ref := image.Parse(text); ref.Name == repo && ref.Tag != "" && !ref.Latest() {
			return ref.Tag, nil
		}
	}
	return "", nil
}

// releaseHandler answers a request about the release of an application. run has the facts of the pipeline run that asks, if one does.
type releaseHandler func(w http.ResponseWriter, r *http.Request, p caller, a Asset, run audit.Details) error

// releaseRoute lets a pipeline in with its own short-lived identity (D-170), which is a JWT and so has two dots. Everybody else signs in
// as usual and needs the role min.
func (s *server) releaseRoute(min int, action string, h releaseHandler) http.HandlerFunc {
	people := s.api(func(w http.ResponseWriter, r *http.Request, p caller) error {
		a, err := s.application(r, p, min, action)
		if err != nil {
			return err
		}
		return h(w, r, p, a, audit.Details{})
	})
	return func(w http.ResponseWriter, r *http.Request) {
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || strings.Count(raw, ".") != 2 {
			people(w, r)
			return
		}
		p, a, run, err := s.pipeline(r, raw)
		if err == nil {
			err = h(w, r, p, a, run)
		}
		if err != nil {
			s.fail(w, r, p, err)
		}
	}
}

// lastRead is an application as the repository described it at the last read.
func (s *server) lastRead(a Asset) (gitLook, error) {
	if a.GitPath == nil {
		return gitLook{}, conflict("not_in_git", "This app is not in the repository. Deploy a version from its page.")
	}
	g, ok := s.git.look(*a.GitPath)
	switch {
	case !ok:
		return g, unavailable("git_not_read", "The repository has not been read yet. Try again in a minute.")
	case g.app.Err != nil:
		return g, conflict("app_yaml_invalid", *a.GitPath+"/app.yaml has a problem: "+g.app.Err.Error())
	}
	return g, nil
}

// listed finds an environment in the app's file.
func (s *server) listed(a Asset, env string) (gitops.Env, string, error) {
	g, err := s.lastRead(a)
	if err != nil {
		return gitops.Env{}, "", err
	}
	in, ok := g.app.Environments[env]
	if !ok {
		return in, "", bad("unknown_environment", env+" is not listed under environments in "+*a.GitPath+"/app.yaml")
	}
	return in, g.commit, nil
}

// placed finds the stack of an application in one of its environments.
func (s *server) placed(a Asset, env string) (Stack, error) {
	return s.stack(`WHERE st.asset_id=? AND e.name=? AND st.state!='removed'`, a.ID, env)
}

// getRelease says where the newest version stands.
func (s *server) getRelease(w http.ResponseWriter, r *http.Request, _ caller, a Asset, _ audit.Details) error {
	env := r.PathValue("env")
	if _, _, err := s.listed(a, env); err != nil {
		return err
	}
	x, err := s.placed(a, env)
	if err != nil {
		return missing(err, refuse(http.StatusNotFound, "not_found", "nothing was released there yet"))
	}
	return s.answerRelease(w, http.StatusOK, x)
}

// putRelease releases a version (D-169). It takes its turn with the Git sync, and it goes on when the client hangs up, so that it is
// never half done.
func (s *server) putRelease(w http.ResponseWriter, r *http.Request, p caller, a Asset, run audit.Details) error {
	var in struct {
		Version string `json:"version"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	env := r.PathValue("env")
	run.Product, run.Application, run.Environment = a.Product, a.Slug, env
	e := audit.Event{Action: "release.request", TargetType: "asset", TargetID: a.ID, Details: run}
	if !tags.MatchString(in.Version) || strings.EqualFold(in.Version, "latest") {
		return failed(bad("invalid_version", "version is an image tag, and latest is not a version"), e)
	}
	s.git.run.Lock()
	defer s.git.run.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), releaseTime)
	defer cancel()
	x, err := s.releaseVersion(ctx, a, env, versionedBy{in.Version, p.ID})
	if err != nil {
		return failed(err, e)
	}
	e.Namespace, e.TargetType, e.TargetID, e.Details.Stack, e.Details.Version = x.Namespace, "stack", x.ID, x.Slug, in.Version
	s.audit(r, p, e)
	return s.answerRelease(w, http.StatusAccepted, x)
}

// releaseVersion sends a version the same way as a merge: revision, policy, scan, and in prod the person or the checks. The YAML owns
// everything but the tag it leaves out.
func (s *server) releaseVersion(ctx context.Context, a Asset, env string, by versionedBy) (Stack, error) {
	in, commit, err := s.listed(a, env)
	if err != nil {
		return Stack{}, err
	}
	repo := store.Text(a.ImageRepo)
	_, open, err := withVersion(in.Manifests, repo, by.version)
	switch {
	case err != nil:
		return Stack{}, err
	case !open:
		return Stack{}, conflict("version_in_git", "The YAML sets the version. Change the tag there, or write the image as "+repo+" without a tag to release versions from here.")
	}
	x, err := s.placed(a, env)
	if err != nil {
		return x, missing(err, conflict("not_placed", "The app is not in this environment yet. Look at the message on its page."))
	}
	if err := x.levelCheck(); err != nil {
		return x, err
	}
	if err := s.syncEnv(ctx, commit, a, env, in, &by); err != nil {
		if no := asRefusal(err); no.Status != http.StatusInternalServerError {
			err = unfit("release_refused", no.Detail)
		}
		return x, err
	}
	return s.stackByID(x.ID)
}

func (s *server) answerRelease(w http.ResponseWriter, status int, x Stack) error {
	out := Release{Environment: store.Text(x.Environment), Version: x.GitRow.Version, Revision: x.GitRow.Revision, Status: x.GitRow.Status, Message: x.GitRow.Message}
	if x.GitRow.Revision != nil {
		v, err := s.revision(x.ID, *x.GitRow.Revision)
		if err != nil {
			return err
		}
		at, err := s.standing(v, x)
		if err != nil {
			return err
		}
		if at.status != "" {
			out.Status, out.Message = &at.status, &at.message
		}
		if at.deployment != nil {
			out.DeploymentID, out.DeploymentStatus = &at.deployment.ID, &at.deployment.Status
		}
	}
	out.Status, out.Message = store.Null(store.Text(out.Status)), store.Null(store.Text(out.Message))
	return writeJSON(w, status, out)
}

// workflowRun is what the identity token of a GitHub Actions run says about it.
type workflowRun struct {
	Repository string `json:"repository"`
	Ref        string `json:"ref"`
	Event      string `json:"event_name"`
	Actor      string `json:"actor"`
	SHA        string `json:"sha"`
	RunID      string `json:"run_id"`
}

// pipeline accepts a GitHub Actions identity token (D-170): signed by the issuer, meant for this Control 8, and for a repository, branch
// and environment that the app's own reviewed app.yaml lists. Nothing is stored and there is no secret. The answer is the same for every
// reason, so it says nothing about which apps exist. The app is looked up before the token, so that strangers cannot make Control 8 call
// the issuer.
func (s *server) pipeline(r *http.Request, raw string) (p caller, a Asset, run audit.Details, err error) {
	refused := func(why error) (caller, Asset, audit.Details, error) {
		s.log.Warn("pipeline refused", "request_id", r.Header.Get(requestIDHeader), "err", why)
		return caller{}, Asset{}, audit.Details{}, refuse(http.StatusUnauthorized, "unauthenticated", "this pipeline may not release this app; check pipelines in its app.yaml, the audience and the branch")
	}
	a, err = assets.One(s.db, `WHERE p.slug=? AND a.slug=?`, r.PathValue("product"), r.PathValue("app"))
	if errors.Is(err, sql.ErrNoRows) {
		return refused(errors.New("no such app"))
	}
	if err != nil {
		return p, a, run, err
	}
	g, err := s.lastRead(a)
	if err != nil || len(g.app.Pipelines) == 0 || s.cfg.PipelineIssuer == "" {
		return refused(errors.New("the app lists no pipelines"))
	}
	provider, err := s.actions.Lookup(s.cfg.PipelineIssuer)
	if err != nil {
		s.log.Warn("pipeline issuer", "err", err)
		return p, a, run, unavailable("issuer_unavailable", "the pipeline's identity could not be checked")
	}
	token, err := provider.Verifier(&oidc.Config{ClientID: s.cfg.PublicURL}).Verify(r.Context(), raw)
	if err != nil {
		return refused(err)
	}
	var c workflowRun
	if err := token.Claims(&c); err != nil {
		return refused(err)
	}
	p = s.as(&auth.Principal{ID: "github:" + c.Repository, Display: "GitHub Actions " + c.Repository, AuthMethod: "pipeline"})
	run = audit.Details{Ref: c.Ref, Event: c.Event, GitHubActor: c.Actor, SHA: c.SHA, RunID: c.RunID}
	if env := r.PathValue("env"); !gitops.Allows(g.app.Pipelines, c.Repository, c.Ref, c.Event, env) {
		run.Product, run.Application, run.Environment, run.Reason = a.Product, a.Slug, env, "not_listed"
		s.stranger(r, p, audit.Event{Action: "release.request", TargetType: "asset", TargetID: a.ID, Outcome: audit.Denied, Details: run})
		return refused(errors.New("not listed: " + c.Repository + " " + c.Ref + " " + c.Event))
	}
	return p, a, run, nil
}
