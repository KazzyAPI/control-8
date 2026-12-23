// Package api is the HTTP API (03) with the sign-in, and the background work behind it: deployments, releases from Git, grants that run
// out and webhooks.
//
// The exported types are the schemas of docs/specs/openapi.yaml, and TestAPI002_TypesMatchTheContract compares the two. A value that may
// be null is a pointer. Fields without a JSON name come from the same database row, for use inside this package, and never leave it.
package api

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/KazzyAPI/control-8/internal/background"
	"github.com/KazzyAPI/control-8/internal/config"
	"github.com/KazzyAPI/control-8/internal/digest"
	"github.com/KazzyAPI/control-8/internal/events"
	"github.com/KazzyAPI/control-8/internal/inventory"
	rt "github.com/KazzyAPI/control-8/internal/runtime"
	"github.com/KazzyAPI/control-8/internal/scan"
	"github.com/KazzyAPI/control-8/internal/sso"
	"github.com/KazzyAPI/control-8/internal/targets"
	"github.com/KazzyAPI/control-8/internal/web"
	webfs "github.com/KazzyAPI/control-8/web"
)

// DriverFunc returns the runtime driver of a configured target.
type DriverFunc func(target string) (rt.Driver, error)

// server is what the handlers share. The collaborators that main may leave out are nil then.
type server struct {
	db   *sql.DB
	log  *slog.Logger
	cfg  *config.Config
	now  func() time.Time
	tick background.Clock
	bus  *events.Bus
	// progress limits the events of a running rollout to one a second (EVT-005).
	progress *events.Coalescer
	open     streams

	// guesses counts break-glass attempts, strangers the audit entries of people who are not signed in.
	guesses, strangers *limiter
	// glass is held while a break-glass password is checked.
	glass sync.Mutex
	// company signs people in; it is nil when no provider is configured. actions identifies pipelines.
	company *sso.Provider
	actions sso.Issuer

	targets *targets.Checker
	drivers DriverFunc
	inv     *inventory.Engine
	scanner *scan.Client
	// resolve reads the digest of an image from its registry.
	resolve digest.Resolver
	git     gitSync

	// locks has one mutex per stack, held by its deployment (DOM-001).
	locks sync.Map
	// wg counts the deployments and webhooks that run; tests wait for it.
	wg          sync.WaitGroup
	hookBackoff []time.Duration
}

// Option adds a collaborator.
type Option func(*server)

// WithInventory publishes stack.updated whenever the engine changes the observed state of a stack (K8S-061).
func WithInventory(e *inventory.Engine) Option {
	return func(s *server) {
		s.inv = e
		e.Changed = s.republish
	}
}

func newServer(db *sql.DB, log *slog.Logger, cfg *config.Config) *server {
	return &server{db: db, log: log, cfg: cfg, now: time.Now, tick: background.Ticker, bus: events.New(cfg.EventsReplay, time.Now()),
		progress: events.NewCoalescer(time.Second), company: newCompany(cfg), guesses: newLimiter(guessWindow), strangers: newLimiter(strangersWindow),
		hookBackoff: webhookBackoff}
}

// New starts the background work, which ends with ctx, and returns the root handler. tc and drivers may be nil: then there are no
// targets, and every deployment fails with target_unreachable.
func New(ctx context.Context, db *sql.DB, log *slog.Logger, cfg *config.Config, tc *targets.Checker, drivers DriverFunc, opts ...Option) http.Handler {
	s := newServer(db, log, cfg)
	s.targets, s.drivers = tc, drivers
	if tc != nil {
		tc.Publish = s.publishTarget
	}
	for _, o := range opts {
		o(s)
	}
	s.recoverDeployments()
	go background.Every(ctx, time.Minute, s.tick, "grant sweep", s.sweep)
	if s.git.fetch != nil {
		go background.Every(ctx, cfg.GitPoll, s.tick, "git sync", func() { s.syncGit(ctx) })
	}
	return s.handler()
}

// handler serves the API, the health checks and the UI (API-007, UI-005).
func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	s.routes(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintln(w, "ok") })
	mux.HandleFunc("GET /readyz", s.ready)
	mux.Handle("/", web.Handler(webfs.Dist()))
	return requestID(secHeaders(s.cfg.SecureCookies(), accessLog(s.log, mux)))
}

// ready needs the database only. Targets are reported and never make Control 8 unready (ARC-013).
func (s *server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.PingContext(ctx); err != nil {
		http.Error(w, "db unavailable", http.StatusServiceUnavailable)
		return
	}
	fmt.Fprintln(w, "ok")
	if s.targets == nil {
		return
	}
	for _, t := range s.targets.List() {
		fmt.Fprintf(w, "target %s reachable=%t\n", t.Name, t.Reachable)
	}
}

// write runs a statement of background work, where nobody waits for an error: the log gets it. It returns the number of changed rows.
func (s *server) write(what, query string, args ...any) int64 {
	res, err := s.db.Exec(query, args...)
	if err == nil {
		var n int64
		if n, err = res.RowsAffected(); err == nil {
			return n
		}
	}
	s.log.Error("background write failed", "work", what, "err", err)
	return 0
}
