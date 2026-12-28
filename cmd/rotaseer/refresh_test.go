package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Rotaseer/Controller/internal/actions"
	"github.com/Rotaseer/Controller/internal/auth"
)

func TestRefreshLoopRunsFastOnlyAfterAKick(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var count atomic.Int32
	kick := make(chan struct{}, 1)
	go runRefreshLoop(ctx, time.Hour, 5*time.Millisecond, 60*time.Millisecond, func() { count.Add(1) }, kick)

	time.Sleep(40 * time.Millisecond)
	if n := count.Load(); n != 0 {
		t.Fatalf("no refresh before a kick, got %d", n)
	}
	kick <- struct{}{}
	time.Sleep(100 * time.Millisecond)
	after := count.Load()
	if after < 4 {
		t.Fatalf("a kick must start fast refreshes, got %d", after)
	}
	time.Sleep(60 * time.Millisecond)
	if n := count.Load(); n != after {
		t.Fatalf("fast refreshes must stop after the window, got %d then %d", after, n)
	}
}

type stubRunner struct{ outcome string }

func (s stubRunner) Run(context.Context, auth.Identity, actions.Request) actions.Result {
	return actions.Result{Outcome: s.outcome}
}

func (s stubRunner) Get(context.Context, auth.Identity, string, string, string) actions.Manifest {
	return actions.Manifest{}
}

func TestKickingRunnerKicksOnlyOnAppliedChanges(t *testing.T) {
	cases := []struct {
		outcome string
		dryRun  bool
		kicks   bool
	}{
		{"applied", false, true},
		{"allowed", true, false},
		{"applied", true, false},
		{"forbidden", false, false},
	}
	for _, c := range cases {
		kick := make(chan struct{}, 1)
		kickingRunner{ActionRunner: stubRunner{c.outcome}, kick: kick}.Run(context.Background(), auth.Identity{}, actions.Request{DryRun: c.dryRun})
		if got := len(kick) == 1; got != c.kicks {
			t.Fatalf("outcome %s dry run %v: kick %v, want %v", c.outcome, c.dryRun, got, c.kicks)
		}
	}
	full := make(chan struct{}, 1)
	full <- struct{}{}
	kickingRunner{ActionRunner: stubRunner{"applied"}, kick: full}.Run(context.Background(), auth.Identity{}, actions.Request{})
}
