package gitops

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/KazzyAPI/control-8/internal/slug"
)

// App is one apps/<product>/<app>/app.yaml. Product, Slug and Path come from its folder. Err says why the app cannot be used.
type App struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Owner       string `json:"owner"`
	Image       string `json:"image"`
	// AccessLevel is how far this app may go: non-prod, the default, or prod (D-168).
	AccessLevel  string         `json:"accessLevel"`
	Bindings     []Binding      `json:"bindings"`
	Pipelines    []Pipeline     `json:"pipelines"`
	Environments map[string]Env `json:"environments"`

	Product string `json:"-"`
	Slug    string `json:"-"`
	Path    string `json:"-"`
	Err     error  `json:"-"`
}

// Binding gives an IdP group a role on the app's product.
type Binding struct {
	Group string `json:"group"`
	Role  string `json:"role"`
}

// Env is one place the app runs. The environment itself, with its cluster, namespace and tier, is set up in Control 8.
type Env struct {
	Profile   string   `json:"safety_profile"`
	Files     []string `json:"manifests"`
	Timeout   *int     `json:"rollout_timeout_seconds"`
	Databases []string `json:"database_services"`
	// Adopt takes over what already runs, at the first deployment (D-171).
	Adopt bool `json:"adopt,omitempty"`
	// Manifests is the text of Files.
	Manifests string `json:"-"`
}

// Pipeline lets a GitHub Actions workflow release versions of this app (D-170). Ref is refs/heads/main by default, and a * at its end
// matches the rest.
type Pipeline struct {
	Repository   string   `json:"repository"`
	Ref          string   `json:"ref"`
	Environments []string `json:"environments"`
}

// Allows says whether a workflow run of repository on ref may release to env. Pull requests never may: pull_request_target runs with the
// base branch as its ref, but with code from the outside.
func Allows(ps []Pipeline, repository, ref, event, env string) bool {
	if strings.HasPrefix(event, "pull_request") {
		return false
	}
	return slices.ContainsFunc(ps, func(p Pipeline) bool {
		prefix, wild := strings.CutSuffix(p.Ref, "*")
		return p.Repository == repository && (ref == p.Ref || wild && strings.HasPrefix(ref, prefix)) && slices.Contains(p.Environments, env)
	})
}

var (
	repositoryRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)
	refRe        = regexp.MustCompile(`^refs/(heads|tags)/[^*\s]*\*?$`)
)

// Parse finds every apps/<product>/<app>/app.yaml, in path order. A broken app carries its Err and does not affect the others.
func Parse(files Files) []App {
	var out []App
	for name, text := range files {
		p := strings.Split(name, "/")
		if len(p) != 4 || p[3] != "app.yaml" {
			continue
		}
		var a App
		err := yaml.UnmarshalStrict([]byte(text), &a)
		a.Product, a.Slug, a.Path = p[1], p[2], path.Dir(name)
		if err == nil {
			err = a.load(files)
		}
		a.Err = err
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b App) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// load checks the file, fills in the defaults and reads the manifests. Bindings stop at operator: the roles admin and owner are given in
// Control 8, so that a merge cannot create an approver.
func (a *App) load(files Files) error {
	if a.AccessLevel == "" {
		a.AccessLevel = "non-prod"
	}
	switch {
	case !slug.Valid(a.Product) || !slug.Valid(a.Slug):
		return errors.New("the product and app folders must be named with lowercase letters, digits and dashes")
	case strings.TrimSpace(a.Name) == "":
		return errors.New("name is required")
	case a.AccessLevel != "non-prod" && a.AccessLevel != "prod":
		return errors.New("accessLevel must be non-prod or prod")
	}
	for _, b := range a.Bindings {
		if strings.TrimSpace(b.Group) == "" || b.Role != "viewer" && b.Role != "operator" {
			return errors.New("a binding needs a group and the role viewer or operator")
		}
	}
	for i := range a.Pipelines {
		if err := a.Pipelines[i].load(a.Environments); err != nil {
			return err
		}
	}
	for name, e := range a.Environments {
		if err := e.load(a.Path, files); err != nil {
			return fmt.Errorf("environment %s%w", name, err)
		}
		a.Environments[name] = e
	}
	return nil
}

func (p *Pipeline) load(envs map[string]Env) error {
	if p.Ref == "" {
		p.Ref = "refs/heads/main"
	}
	if !repositoryRe.MatchString(p.Repository) || !refRe.MatchString(p.Ref) || strings.HasSuffix(p.Ref, "/") || len(p.Environments) == 0 {
		return errors.New("a pipeline needs repository (owner/name), environments, and a ref such as refs/heads/main or refs/tags/v*")
	}
	for _, e := range p.Environments {
		if _, ok := envs[e]; !ok {
			return fmt.Errorf("a pipeline names environment %s, which this app does not have", e)
		}
	}
	return nil
}

// load reads the files of one environment, which have to be in the app's own folder.
func (e *Env) load(folder string, files Files) error {
	if e.Profile == "" {
		e.Profile = "managed_rollout"
	}
	if len(e.Files) == 0 {
		return errors.New(" lists no manifests")
	}
	docs := make([]string, 0, len(e.Files))
	for _, f := range e.Files {
		full := path.Join(folder, f)
		text, ok := files[full]
		if !ok || !strings.HasPrefix(full, folder+"/") {
			return fmt.Errorf(": no file %s in this app's folder", f)
		}
		docs = append(docs, strings.TrimSuffix(text, "\n")+"\n")
	}
	e.Manifests = strings.Join(docs, "---\n")
	return nil
}
