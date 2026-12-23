// Command control8 is the Control 8 server. With hash-password or gen-token it prints a value for the configuration instead, and with
// trivy-adapter it is a vulnerability scanner for another Control 8. These touch neither the configuration nor the database.
package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/KazzyAPI/control-8/internal/api"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/background"
	"github.com/KazzyAPI/control-8/internal/config"
	"github.com/KazzyAPI/control-8/internal/digest"
	"github.com/KazzyAPI/control-8/internal/gitops"
	"github.com/KazzyAPI/control-8/internal/inventory"
	rt "github.com/KazzyAPI/control-8/internal/runtime"
	k8s "github.com/KazzyAPI/control-8/internal/runtime/kubernetes"
	"github.com/KazzyAPI/control-8/internal/scan"
	"github.com/KazzyAPI/control-8/internal/store"
	"github.com/KazzyAPI/control-8/internal/targets"
)

// shutdownTime is how long open requests get to finish when the process has to stop.
const shutdownTime = 10 * time.Second

// misconfigured is an error that a change of the configuration fixes.
type misconfigured struct{ error }

// main exits with 2 when the configuration is wrong, and with 1 after any other error.
func main() {
	if len(os.Args) > 1 {
		os.Exit(subcommand(os.Args[1]))
	}
	switch err := serve().(type) {
	case nil:
	case misconfigured:
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	default:
		slog.Error("control8 stopped", "err", err)
		os.Exit(1)
	}
}

// settings is the configuration with its lists parsed.
type settings struct {
	*config.Config
	tokens   []auth.TokenDef
	specs    []targets.Spec
	registry *digest.Keychain
}

// load reads and checks the whole configuration before anything else happens. No message contains a secret value.
func load() (settings, error) {
	cfg, err := config.FromOS()
	if err != nil {
		return settings{}, err
	}
	set := settings{Config: cfg}
	if set.tokens, err = auth.ParseTokens(cfg.Tokens, time.Now()); err != nil {
		return set, err
	}
	if set.specs, err = targets.Parse(cfg.Targets); err != nil {
		return set, err
	}
	if set.registry, err = digest.ParseAuth(cfg.RegistryAuth); err != nil {
		return set, &config.Error{Var: "C8_REGISTRY_AUTH", Msg: err.Error()}
	}
	return set, nil
}

// newLogger writes JSON to stdout. An unknown level is info.
func newLogger(level string) *slog.Logger {
	var l slog.Level
	if err := l.UnmarshalText([]byte(level)); err != nil {
		l = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: l}))
}

// openStore opens the database and brings it in line with the configuration. The umask keeps its files from other users of the machine.
func openStore(set settings, log *slog.Logger) (db *sql.DB, err error) {
	syscall.Umask(0o077)
	if db, err = store.Open(filepath.Join(set.DataDir, "control8.db")); err != nil {
		return nil, fmt.Errorf("open the database: %w", err)
	}
	if err = targets.Sync(db, set.specs); err == nil {
		err = auth.SyncTokens(db, set.tokens, time.Now(), log)
	}
	if err == nil {
		err = auth.Bootstrap(db, set.BootstrapAdminGrp)
	}
	switch {
	case errors.Is(err, targets.ErrInUse):
		err = misconfigured{err}
	case err != nil:
		err = fmt.Errorf("store the configuration: %w", err)
	}
	if err != nil {
		db.Close()
	}
	return db, err
}

// options are the collaborators that the configuration turns on.
func options(set settings, inv *inventory.Engine, poll *digest.Poller) []api.Option {
	out := []api.Option{api.WithInventory(inv), api.WithDigest(poll)}
	if set.ScannerURL != "" {
		out = append(out, api.WithScanner(scan.New(set.ScannerURL, set.ScannerToken), set.registry.Resolver()))
	}
	if set.GitURL != "" {
		out = append(out, api.WithGit(gitops.Source{URL: set.GitURL, Token: set.GitToken}))
	}
	return out
}

// serve runs Control 8 until it gets SIGINT or SIGTERM.
func serve() error {
	set, err := load()
	if err != nil {
		return misconfigured{err}
	}
	log := newLogger(set.LogLevel)
	slog.SetDefault(log)
	db, err := openStore(set, log)
	if err != nil {
		return err
	}
	defer db.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	clusters := targets.Source{Getenv: os.Getenv, ReadFile: os.ReadFile}
	client := clusters.Dynamic(set.specs)
	drivers := func(name string) (rt.Driver, error) {
		c, err := client(name)
		if err != nil {
			return nil, err
		}
		return k8s.NewDriver(c), nil
	}
	checker := targets.NewChecker(set.specs, clusters.Discovery)
	inv := inventory.New(db, time.Second)
	poll := &digest.Poller{DB: db, Log: log, Resolve: set.registry.Resolver(), Redact: set.registry.Redact}
	handler := api.New(ctx, db, log, set.Config, checker, drivers, options(set, inv, poll)...)

	checker.Run(ctx, set.TargetCheck)
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		(&inventory.Manager{E: inv, Targets: checker, Drivers: drivers, Resync: set.InformerResync, Every: set.TargetCheck}).Run(ctx)
	}()
	if set.DigestPoll > 0 {
		go poll.Run(ctx, set.DigestPoll, background.Ticker)
	}
	err = listen(ctx, set.Listen, handler)
	stop()
	<-watched
	return err
}

// listen answers requests until ctx ends, and then lets the open ones finish. Event streams end with ctx (EVT-015).
func listen(ctx context.Context, addr string, handler http.Handler) error {
	srv := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 2 * time.Minute,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	stopped := make(chan error, 1)
	go func() {
		<-ctx.Done()
		last, cancel := context.WithTimeout(context.Background(), shutdownTime)
		defer cancel()
		stopped <- srv.Shutdown(last)
	}()
	slog.Info("listening", "addr", addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("listen: %w", err)
	}
	if err := <-stopped; err != nil {
		slog.Warn("some requests were cut off", "err", err)
	}
	slog.Info("shutdown complete")
	return nil
}

// trivyAdapter answers questions about images with the trivy program on the PATH, as deploy/kubernetes/scanner.yaml sets it up.
func trivyAdapter() int {
	token := os.Getenv("C8_SCANNER_TOKEN")
	if token == "" {
		fmt.Fprintln(os.Stderr, "trivy-adapter: C8_SCANNER_TOKEN is not set")
		return 2
	}
	slog.SetDefault(newLogger("info"))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	scanner := scan.NewAdapter(token, scan.Program("trivy"))
	go background.Every(ctx, time.Hour, background.Ticker, "vulnerability list", func() { scanner.Refresh(ctx) })
	if err := listen(ctx, ":8080", scanner); err != nil {
		slog.Error("trivy-adapter stopped", "err", err)
		return 1
	}
	return 0
}

// subcommand runs hash-password (AUTH-015), gen-token (AUTH-030) or trivy-adapter (D-181) and returns the exit code.
func subcommand(name string) int {
	switch name {
	case "hash-password":
		pw, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if pw = strings.TrimRight(pw, "\r\n"); pw == "" {
			fmt.Fprintln(os.Stderr, "hash-password: empty password on stdin", err)
			return 2
		}
		fmt.Println(auth.HashPassword(pw))
	case "gen-token":
		plain, hash := auth.GenToken()
		fmt.Printf("token:  %s\nsha256: %s\n", plain, hash)
	case "trivy-adapter":
		return trivyAdapter()
	default:
		fmt.Fprintln(os.Stderr, "usage: control8 [hash-password|gen-token|trivy-adapter]")
		return 2
	}
	return 0
}
