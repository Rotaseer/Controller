package main

import (
	"context"
	"time"

	"github.com/Rotaseer/Controller/internal/actions"
	"github.com/Rotaseer/Controller/internal/api"
	"github.com/Rotaseer/Controller/internal/auth"
)

// After a change from the dashboard the server refreshes often for a while,
// so the person sees the sync and the rollout as they happen.
const (
	fastRefresh = 3 * time.Second
	fastWindow  = 2 * time.Minute
)

func runRefreshLoop(ctx context.Context, interval, fast, window time.Duration, refresh func(), kick <-chan struct{}) {
	slow := time.NewTicker(interval)
	defer slow.Stop()
	quick := time.NewTicker(fast)
	defer quick.Stop()
	var fastUntil time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-kick:
			fastUntil = time.Now().Add(window)
			refresh()
		case <-slow.C:
			refresh()
		case <-quick.C:
			if time.Now().Before(fastUntil) {
				refresh()
			}
		}
	}
}

// kickingRunner asks for fast refreshes after every applied change.
type kickingRunner struct {
	api.ActionRunner
	kick chan<- struct{}
}

func (k kickingRunner) Run(ctx context.Context, id auth.Identity, req actions.Request) actions.Result {
	result := k.ActionRunner.Run(ctx, id, req)
	if !req.DryRun && result.Outcome == "applied" {
		select {
		case k.kick <- struct{}{}:
		default:
		}
	}
	return result
}
