package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/riseagain-digital/credential-rotation-readiness-poc/internal/api"
	"github.com/riseagain-digital/credential-rotation-readiness-poc/internal/config"
	"github.com/riseagain-digital/credential-rotation-readiness-poc/internal/discovery"
	"github.com/riseagain-digital/credential-rotation-readiness-poc/internal/state"
)

func main() {
	cfg, err := config.Parse(os.Args[1:])
	if err != nil {
		slog.Error("invalid configuration", "error_category", "invalid_configuration")
		os.Exit(2)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	clients, err := discovery.NewClients(cfg.Kubeconfig)
	if err != nil {
		logger.Error("could not initialize Kubernetes client", "error_category", discovery.ErrorCategory(err))
		os.Exit(1)
	}

	collector := discovery.NewCollector(clients, cfg.Namespaces)
	store := state.NewStore()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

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
