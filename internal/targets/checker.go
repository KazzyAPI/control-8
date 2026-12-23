package targets

import (
	"context"
	"strings"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/version"

	"github.com/KazzyAPI/control-8/internal/redact"
	"github.com/KazzyAPI/control-8/internal/store"
)

const maxErrorText = 200

// Target is the Target of the API and the payload of target.status.
type Target struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Kind           string  `json:"kind"`
	Tier           string  `json:"environment_tier"`
	KubeAuth       *string `json:"kube_auth"`
	KubeconfigEnv  *string `json:"kubeconfig_env"`
	KubeconfigPath *string `json:"kubeconfig_path"`
	KubeContext    *string `json:"kube_context"`
	ServerVersion  *string `json:"server_version"`
	Reachable      bool    `json:"reachable"`
	Sync           string  `json:"sync"`
	LastError      *string `json:"last_error"`
	LastSeenAt     *string `json:"last_seen_at"`
}

// Versioner is the part of the discovery client that the checker needs.
type Versioner interface {
	ServerVersion() (*version.Info, error)
}

// Checker keeps the reachability of every target and reports each change (K8S-003, EVT-004).
type Checker struct {
	Build func(Spec) (Versioner, error)
	// Publish is told about every change; it may be nil.
	Publish func(Target)
	Now     func() time.Time

	mu      sync.Mutex
	specs   []Spec
	state   map[string]*Target
	clients map[string]Versioner
}

// NewChecker returns a checker that has checked nothing yet.
func NewChecker(specs []Spec, build func(Spec) (Versioner, error)) *Checker {
	c := &Checker{Build: build, Now: time.Now, specs: specs, state: map[string]*Target{}, clients: map[string]Versioner{}}
	for _, s := range specs {
		c.state[s.Name] = &Target{ID: s.ID, Name: s.Name, Kind: s.Kind, Tier: s.Tier, KubeAuth: store.Null(s.KubeAuth),
			KubeconfigEnv: store.Null(s.KubeconfigEnv), KubeconfigPath: store.Null(s.KubeconfigPath), KubeContext: store.Null(s.KubeContext), Sync: "syncing"}
	}
	return c
}

// List returns every target in configuration order.
func (c *Checker) List() []Target {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Target, 0, len(c.specs))
	for _, s := range c.specs {
		out = append(out, *c.state[s.Name])
	}
	return out
}

// Get returns one target.
func (c *Checker) Get(name string) (Target, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t := c.state[name]; t != nil {
		return *t, true
	}
	return Target{}, false
}

// client returns the target's client and builds it on first use.
func (c *Checker) client(spec Spec) (Versioner, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if cl := c.clients[spec.Name]; cl != nil {
		return cl, nil
	}
	cl, err := c.Build(spec)
	if err == nil {
		c.clients[spec.Name] = cl
	}
	return cl, err
}

// ask returns the server's version, or why there is none. A client that cannot be built always reads kubeconfig_invalid, because the
// reason could quote the credentials.
func (c *Checker) ask(spec Spec) (version, problem string) {
	cl, err := c.client(spec)
	if err != nil {
		return "", "kubeconfig_invalid"
	}
	v, err := cl.ServerVersion()
	if err != nil {
		text := redact.Text(err.Error())
		return "", strings.ToValidUTF8(text[:min(len(text), maxErrorText)], "")
	}
	return v.GitVersion, ""
}

// Check asks one target now. A target that was down starts as syncing, until its informers report (K8S-064); while it stays reachable
// their state is left alone.
func (c *Checker) Check(name string) {
	var spec Spec
	for _, s := range c.specs {
		if s.Name == name {
			spec = s
		}
	}
	ver, problem := c.ask(spec)
	c.change(name, func(t *Target) {
		t.Reachable, t.LastError, t.ServerVersion = problem == "", store.Null(problem), store.Null(ver)
		switch {
		case !t.Reachable:
			t.Sync = "down"
		case t.Sync == "down":
			t.Sync = "syncing"
		}
		if t.Reachable {
			t.LastSeenAt = store.Null(store.Ts(c.Now()))
		}
	})
}

// SetSync records the informer state of a reachable target (K8S-064).
func (c *Checker) SetSync(name, state string) {
	c.change(name, func(t *Target) {
		if t.Reachable {
			t.Sync = state
		}
	})
}

// change updates one target and publishes it when somebody could notice; being seen again is not a change.
func (c *Checker) change(name string, update func(*Target)) {
	c.mu.Lock()
	t := c.state[name]
	if t == nil {
		c.mu.Unlock()
		return
	}
	before := *t
	update(t)
	after := *t
	c.mu.Unlock()
	same := before.Reachable == after.Reachable && before.Sync == after.Sync &&
		store.Text(before.LastError) == store.Text(after.LastError) && store.Text(before.ServerVersion) == store.Text(after.ServerVersion)
	if c.Publish != nil && !same {
		c.Publish(after)
	}
}

// Run checks every target now and then every interval, until ctx ends.
func (c *Checker) Run(ctx context.Context, every time.Duration) {
	for _, s := range c.specs {
		go func() {
			t := time.NewTicker(every)
			defer t.Stop()
			for {
				c.Check(s.Name)
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}()
	}
}
