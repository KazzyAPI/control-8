// Package digest is the opt-in registry digest poll (K8S-051, D-46).
package digest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/background"
	"github.com/KazzyAPI/control-8/internal/image"
	rt "github.com/KazzyAPI/control-8/internal/runtime"
	k8s "github.com/KazzyAPI/control-8/internal/runtime/kubernetes"
	"github.com/KazzyAPI/control-8/internal/store"
)

// unreadable is what viewers see instead of the registry's answer, which can quote an internal host.
const unreadable = "the registry could not be read; the server log has the reason"

// Resolver returns the digest that a registry serves for repo:tag.
type Resolver func(ctx context.Context, ref string) (string, error)

// Poller looks for moved tags behind the stacks whose desired revision has digest_poll. The API fills in what it does with a finding.
type Poller struct {
	DB      *sql.DB
	Log     *slog.Logger
	Now     func() time.Time
	Resolve Resolver
	// Redact removes credentials from a registry's error before it is logged; it may be nil.
	Redact func(string) string

	// Request asks for an image update as actor system; it is only used off prod.
	Request func(stackID, workload, container, image string) error
	// Audit records an update that was not known before.
	Audit func(ns, stackID string, details audit.Details)
	// Changed is told that the digest status of a stack was stored.
	Changed func(stackID string)
}

// Update is one container whose tag now points to another image.
type Update struct {
	Workload  string  `json:"workload"`
	Container string  `json:"container"`
	Current   *string `json:"current"`
	Available string  `json:"available"`

	ref image.Ref
}

func (u Update) same(o Update) bool {
	return u.Workload == o.Workload && u.Container == o.Container && u.Available == o.Available
}

// Status is the digest_status of a stack.
type Status struct {
	CheckedAt string   `json:"checked_at"`
	Error     *string  `json:"error"`
	Updates   []Update `json:"updates"`
}

// followed returns the tag that a reference follows. A reference without a tag means latest, and one with only a digest follows
// nothing.
func followed(ref string) (image.Ref, bool) {
	r := image.Parse(ref)
	if r.Tag == "" && r.Digest != "" {
		return r, false
	}
	if r.Tag == "" {
		r.Tag = "latest"
	}
	return r, true
}

// Run polls now and on every tick until ctx ends.
func (p *Poller) Run(ctx context.Context, every time.Duration, clock background.Clock) {
	background.Every(ctx, every, clock, "digest poll", func() { p.Poll(ctx) })
}

// followedStack is a stack that the poll looks at, with the manifests of its desired revision and the status stored last.
type followedStack struct {
	id, ns, slug, tier, manifests string
	status                        *string
}

// Poll makes one pass over every stack that opted in, is not frozen and has no deployment open. Each tag is asked for once per pass.
func (p *Poller) Poll(ctx context.Context) {
	stacks, err := store.List(p.DB, func(r store.Row) (s followedStack, err error) {
		return s, r.Scan(&s.id, &s.ns, &s.slug, &s.tier, &s.manifests, &s.status)
	}, `SELECT st.id, n.slug, st.slug, `+store.Tier+`, r.manifests_input, st.digest_status
		FROM stack st JOIN namespace n ON n.id=st.namespace_id LEFT JOIN target t ON t.id=st.target_id LEFT JOIN environment e ON e.id=st.environment_id
		JOIN revision r ON r.stack_id=st.id AND r.number=st.desired_revision AND r.digest_poll=1
		WHERE st.runtime='kubernetes' AND st.state='active' AND st.safety_profile='managed_rollout' AND st.rollout_frozen=0
		AND NOT EXISTS(SELECT 1 FROM deployment d WHERE d.stack_id=st.id AND d.status IN ('queued','running','pending_approval'))`)
	if err != nil {
		p.Log.Error("digest poll query", "err", err)
		return
	}
	resolve := p.once(ctx)
	for _, s := range stacks {
		if ctx.Err() != nil {
			return
		}
		if err := p.look(s, resolve); err != nil {
			p.Log.Warn("digest poll", "stack", s.slug, "err", err)
		}
	}
}

// once remembers what the registry said about each reference during one pass.
func (p *Poller) once(ctx context.Context) func(ref string) (string, error) {
	type answer struct {
		digest string
		err    error
	}
	seen := map[string]answer{}
	return func(ref string) (string, error) {
		a, ok := seen[ref]
		if !ok {
			a.digest, a.err = p.Resolve(ctx, ref)
			seen[ref] = a
		}
		return a.digest, a.err
	}
}

// look checks one stack, stores what it found and, off prod, asks for the first update that did not fail before. A stack has one
// deployment at a time, so the next update waits for a later tick. A registry error never updates anything (D-46).
func (p *Poller) look(s followedStack, resolve func(string) (string, error)) error {
	st := Status{CheckedAt: store.Ts(p.Now()), Updates: []Update{}}
	updates, err := p.updates(s, resolve)
	if err != nil {
		reason := err.Error()
		if p.Redact != nil {
			reason = p.Redact(reason)
		}
		p.Log.Warn("digest poll", "stack", s.slug, "err", reason)
		st.Error = store.Null(unreadable)
	} else {
		st.Updates = append(st.Updates, updates...)
	}
	var before Status
	if s.status != nil {
		if err := json.Unmarshal([]byte(*s.status), &before); err != nil {
			return err
		}
	}
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if _, err := p.DB.Exec(`UPDATE stack SET digest_status=? WHERE id=?`, string(b), s.id); err != nil {
		return err
	}
	for _, u := range st.Updates {
		if p.Audit != nil && !slices.ContainsFunc(before.Updates, u.same) {
			p.Audit(s.ns, s.id, audit.Details{Stack: s.slug, Workload: u.Workload, Container: u.Container, From: store.Text(u.Current), To: u.Available})
		}
	}
	if p.Changed != nil {
		p.Changed(s.id)
	}
	if s.tier == "prod" {
		return nil
	}
	for _, u := range st.Updates {
		failed, err := p.failedBefore(s.id, u.Available)
		if err != nil {
			return err
		}
		if !failed {
			u.ref.Digest = u.Available
			return p.Request(s.id, u.Workload, u.Container, u.ref.String())
		}
	}
	return nil
}

// failedBefore reports whether an update to this digest already ended badly for the stack.
func (p *Poller) failedBefore(stackID, digest string) (bool, error) {
	n, err := store.Value[int](p.DB, `SELECT count(*) FROM deployment d JOIN revision r ON r.id=d.revision_id WHERE d.stack_id=? AND d.trigger='digest_poll'
		AND d.status IN ('failed','rejected','cancelled') AND instr(r.manifests_input,?)>0`, stackID, "@"+digest)
	return n > 0, err
}

// updates returns the containers whose followed tag points to something else than what is pinned or runs.
func (p *Poller) updates(s followedStack, resolve func(string) (string, error)) ([]Update, error) {
	objs, err := k8s.Parse(s.manifests)
	if err != nil {
		return nil, err
	}
	var out []Update
	for _, o := range objs {
		containers := k8s.Containers(o)
		for _, c := range containers {
			ref, ok := followed(k8s.Str(c, "image"))
			if !ok {
				continue
			}
			current, err := p.current(s.id, ref, o, len(containers))
			if err != nil {
				return nil, err
			}
			if current == "" {
				continue
			}
			available, err := resolve(ref.Tagged())
			if err != nil {
				return nil, err
			}
			if available != current {
				out = append(out, Update{Workload: k8s.Name(o), Container: k8s.Str(c, "name"), Current: &current, Available: available, ref: ref})
			}
		}
	}
	return out, nil
}

// current is the digest a container is pinned to, or else the one that runs. The cluster state has one image id per workload, so what
// runs is only known when there is a single container; "" means there is nothing to compare with.
func (p *Poller) current(stackID string, ref image.Ref, o rt.Object, containers int) (string, error) {
	if ref.Digest != "" || containers != 1 {
		return ref.Digest, nil
	}
	id, err := store.Value[*string](p.DB, `SELECT image_id FROM service WHERE stack_id=? AND name=?`, stackID, k8s.Name(o))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	return image.FindDigest(store.Text(id)), nil
}
