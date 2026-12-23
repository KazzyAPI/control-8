package inventory

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/KazzyAPI/control-8/internal/background"
	rt "github.com/KazzyAPI/control-8/internal/runtime"
	"github.com/KazzyAPI/control-8/internal/targets"
)

// Manager keeps the informers of every target running while it is reachable. When a target goes away its stacks become unknown, and
// when it comes back the informers start again (K8S-060, K8S-064, K8S-065).
type Manager struct {
	E       *Engine
	Targets *targets.Checker
	Drivers func(target string) (rt.Driver, error)
	Resync  time.Duration
	// Every is how often reachability is looked at, and the interval of the list-polling fallback.
	Every time.Duration
}

// Run watches every target until ctx ends, and returns after the engine stopped.
func (m *Manager) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, t := range m.Targets.List() {
		wg.Go(func() {
			for ctx.Err() == nil {
				if m.reachable(t.Name) {
					background.Guard("informers of "+t.Name, func() { m.session(ctx, t.Name) })
				}
				background.Sleep(ctx, m.Every)
			}
		})
	}
	wg.Wait()
	m.E.Stop()
}

func (m *Manager) reachable(target string) bool {
	t, _ := m.Targets.Get(target)
	return t.Reachable
}

// session watches one target until it is out of reach or ctx ends.
func (m *Manager) session(ctx context.Context, target string) {
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	d, err := m.Drivers(target)
	if err != nil {
		slog.Warn("no driver for target", "target", target, "err", err)
		return
	}
	c, err := d.Watch(sctx, rt.WatchOptions{Resync: m.Resync, Poll: m.Every, Enqueue: m.E.Enqueue})
	if err != nil {
		slog.Warn("informer start failed", "target", target, "err", err)
		return
	}
	m.E.SetCache(target, c)
	m.Targets.SetSync(target, c.Sync())
	m.E.EnqueueTarget(target)
	for background.Sleep(sctx, m.Every) && m.reachable(target) {
	}
	m.E.SetCache(target, nil)
	if ctx.Err() == nil {
		m.E.MarkUnknown(target)
	}
}
