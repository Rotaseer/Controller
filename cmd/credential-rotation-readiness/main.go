package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/riseagain-digital/rotaseer/internal/api"
	"github.com/riseagain-digital/rotaseer/internal/config"
	"github.com/riseagain-digital/rotaseer/internal/discovery"
	"github.com/riseagain-digital/rotaseer/internal/state"
)

func main() {
	cfg, code, ok := parseArgs(os.Args[1:], os.Stdout, os.Stderr)
	if !ok {
		os.Exit(code)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	clients, err := discovery.NewClients(cfg.Kubeconfig, cfg.Context)
	if err != nil {
		logger.Error("could not initialize Kubernetes client", "error_category", discovery.ErrorCategory(err))
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	events := discovery.NewEventTracker(clients.Watch, cfg.Namespaces)
	go events.Run(ctx)
	collector := discovery.NewCollector(clients, cfg.Namespaces).WithEvents(events)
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
			"externalsecrets", len(snapshot.ExternalSecrets),
			"workloads", len(snapshot.Workloads),
			"findings", len(snapshot.Findings),
			"events_state", snapshot.Events.State,
			"rotations", len(snapshot.Rotations),
			"collection_state", snapshot.Collection.State,
		)
	}
	go refresh()
	go runRefreshLoop(ctx, cfg.RefreshInterval, refresh)

	server := &http.Server{
		Addr:              cfg.ListenAddress,
		Handler:           api.NewServer(store, cfg.WebRoot).Handler(),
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
		os.Exit(1)
	}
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

// parseArgs returns the config, or the exit code when the process should stop.
// Help goes to stdout with code 0. A bad flag goes to stderr with code 2.
func parseArgs(args []string, stdout, stderr io.Writer) (config.Config, int, bool) {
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
