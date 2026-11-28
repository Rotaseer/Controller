// Command rotaseer is the single Rotaseer binary. "controller" runs the sync
// engine, "server" runs the read-only API and dashboard, and every other
// command is a local CLI command.
package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Rotaseer/Controller/internal/actions"
	"github.com/Rotaseer/Controller/internal/api"
	"github.com/Rotaseer/Controller/internal/auth"
	"github.com/Rotaseer/Controller/internal/config"
	"github.com/Rotaseer/Controller/internal/controller"
	"github.com/Rotaseer/Controller/internal/discovery"
	"github.com/Rotaseer/Controller/internal/state"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// Swapped in tests so they never start a real controller or server.
var (
	startController = controller.Run
	startServer     = serve
)

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "controller":
			return runController(ctx, args[1:], stdout, stderr)
		case "server":
			return runServer(ctx, args[1:], stdout, stderr)
		}
	}
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stdout, usage)
		return 0
	}
	fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usage)
	return 2
}

const usage = `Usage: rotaseer <command> [flags]

Commands:
  controller  Sync SecretSources into Kubernetes Secrets
  server      Serve the API and the dashboard

The rotaseer CLI is in https://github.com/Rotaseer/CLI-v2.
`

func runController(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	opts, err := controller.ParseOptions(args)
	switch {
	case errors.Is(err, controller.ErrHelp):
		controller.Usage(stdout)
		return 0
	case err != nil:
		fmt.Fprintf(stderr, "invalid configuration: %s\nRun with --help to see the flags.\n", err)
		return 2
	}
	logger := slog.New(slog.NewJSONHandler(stdout, &slog.HandlerOptions{Level: opts.LogLevel}))
	slog.SetDefault(logger)
	if err := startController(ctx, opts, logger); err != nil {
		logger.Error("controller stopped", "error", err.Error())
		return 1
	}
	return 0
}

func runServer(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cfg, code, ok := parseServerArgs(args, stdout, stderr)
	if !ok {
		return code
	}
	logger := slog.New(slog.NewJSONHandler(stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)
	if err := startServer(ctx, cfg, logger); err != nil {
		return 1
	}
	return 0
}

// parseServerArgs returns the config, or the exit code when the process should stop.
// Help goes to stdout with code 0. A bad flag goes to stderr with code 2.
func parseServerArgs(args []string, stdout, stderr io.Writer) (config.Config, int, bool) {
	cfg, err := config.Parse(args)
	switch {
	case errors.Is(err, config.ErrHelp):
		config.Usage(stdout)
		return config.Config{}, 0, false
	case err != nil:
		fmt.Fprintf(stderr, "invalid configuration: %s\nRun with --help to see the flags.\n", err)
		return config.Config{}, 2, false
	}
	return cfg, 0, true
}

// setupActions builds the OIDC sign in and the runner that acts as each person.
func setupActions(ctx context.Context, cfg config.Config, clients discovery.Clients, logger *slog.Logger) (*auth.Authenticator, *actions.Runner, error) {
	key, err := os.ReadFile(cfg.OIDC.SessionKeyFile)
	if err != nil {
		return nil, nil, errors.New("could not read the session key file")
	}
	key = bytes.TrimSpace(key)
	if decoded, decodeErr := base64.StdEncoding.DecodeString(string(key)); decodeErr == nil && len(decoded) == 32 {
		key = decoded
	}
	var secret []byte
	if cfg.OIDC.ClientSecretFile != "" {
		if secret, err = os.ReadFile(cfg.OIDC.ClientSecretFile); err != nil {
			return nil, nil, errors.New("could not read the OIDC client secret file")
		}
	}
	sessions, err := auth.New(ctx, auth.Config{
		Issuer:        cfg.OIDC.Issuer,
		ClientID:      cfg.OIDC.ClientID,
		ClientSecret:  string(bytes.TrimSpace(secret)),
		RedirectURL:   cfg.OIDC.RedirectURL,
		UsernameClaim: cfg.OIDC.UsernameClaim,
		GroupsClaim:   cfg.OIDC.GroupsClaim,
		Prefix:        cfg.OIDC.Prefix,
		AllowedGroups: cfg.OIDC.AllowedGroups,
		SessionKey:    key,
	})
	if err != nil {
		return nil, nil, err
	}
	base, err := discovery.RestConfig(cfg.Kubeconfig, cfg.Context)
	if err != nil {
		return nil, nil, errors.New("could not load the Kubernetes config for actions")
	}
	base.Timeout = 10 * time.Second
	base.UserAgent = "rotaseer-dashboard"
	return sessions, actions.NewRunner(base, clients.Kubernetes, cfg.Namespaces, logger), nil
}

// serve runs the collector and the HTTP API. It has no access to Secrets. With
// --actions it also changes objects, always as the signed in person.
func serve(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	clients, err := discovery.NewClients(cfg.Kubeconfig, cfg.Context)
	if err != nil {
		logger.Error("could not initialize Kubernetes client", "error_category", discovery.ErrorCategory(err))
		return err
	}

	events := discovery.NewEventTracker(clients.Watch, cfg.Namespaces)
	go events.Run(ctx)
	syncEvents := discovery.NewSyncTracker(clients.Watch, cfg.Namespaces)
	go syncEvents.Run(ctx)
	collector := discovery.NewCollector(clients, cfg.Namespaces).WithEvents(events).WithSyncEvents(syncEvents)
	store := state.NewStore()

	refresh := func() {
		refreshCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		snapshot, collectErr := collector.Collect(refreshCtx)
		if collectErr != nil {
			store.MarkFailure(discovery.ErrorCategory(collectErr), time.Now().UTC())
			logger.Warn("discovery collection failed", "error_category", discovery.ErrorCategory(collectErr))
			return
		}
		store.Publish(snapshot)
		logger.Info("discovery collection completed",
			"sources", len(snapshot.Sources),
			"syncedsecrets", len(snapshot.SyncedSecrets),
			"externalsecrets", len(snapshot.ExternalSecrets),
			"workloads", len(snapshot.Workloads),
			"findings", len(snapshot.Findings),
			"events_state", snapshot.Events.State,
			"sync_events_state", snapshot.SyncEvents.State,
			"rotations", len(snapshot.Rotations),
			"collection_state", snapshot.Collection.State,
		)
	}
	go refresh()
	go runRefreshLoop(ctx, cfg.RefreshInterval, refresh)

	apiServer := api.NewServer(store, cfg.WebRoot)
	if cfg.Actions {
		sessions, runner, err := setupActions(ctx, cfg, clients, logger)
		if err != nil {
			logger.Error("could not turn on dashboard actions", "error", err.Error())
			return err
		}
		apiServer.WithActions(sessions, runner)
		logger.Info("dashboard actions are on", "issuer", cfg.OIDC.Issuer)
	}

	server := &http.Server{
		Addr:              cfg.ListenAddress,
		Handler:           apiServer.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	logger.Info("HTTP API listening", "address", cfg.ListenAddress, "namespace_count", len(cfg.Namespaces))
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("HTTP server stopped", "error_category", "server_failure")
		return err
	}
	return nil
}

func runRefreshLoop(ctx context.Context, interval time.Duration, refresh func()) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			refresh()
		}
	}
}
