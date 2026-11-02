package state

import (
	"testing"
	"time"

	"github.com/riseagain-digital/credential-rotation-readiness-poc/internal/model"
)

func TestPublishTracksNormalizedChangesAndKeepsBoundedHistory(t *testing.T) {
	store := NewStore()
	firstAt := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	first := model.Snapshot{
		CollectedAt:     firstAt,
		ExternalSecrets: []model.ExternalSecret{{Namespace: "payments", Name: "db", TargetSecret: "db-auth", SyncState: "unknown"}},
		Stores:          []model.Store{},
		Workloads:       []model.Workload{},
	}
	store.Publish(first)
	snapshot := store.Snapshot()
	if len(snapshot.RecentChanges) != 1 || snapshot.RecentChanges[0].ChangeType != "discovered" {
		t.Fatalf("expected initial discovery event, got %#v", snapshot.RecentChanges)
	}

	unchanged := first
	unchanged.CollectedAt = firstAt.Add(time.Minute)
	store.Publish(unchanged)
	if got := len(store.Snapshot().RecentChanges); got != 1 {
		t.Fatalf("unchanged snapshot added an event; history has %d entries", got)
	}

	changed := first
	changed.CollectedAt = firstAt.Add(2 * time.Minute)
	changed.ExternalSecrets = []model.ExternalSecret{{Namespace: "payments", Name: "db", TargetSecret: "db-auth", SyncState: "failed"}}
	store.Publish(changed)
	snapshot = store.Snapshot()
	if len(snapshot.RecentChanges) != 2 || snapshot.RecentChanges[0].ChangeType != "changed" {
		t.Fatalf("expected normalized status change, got %#v", snapshot.RecentChanges)
	}

	for i := 3; i < 60; i++ {
		changed = model.Snapshot{
			CollectedAt:     firstAt.Add(time.Duration(i) * time.Minute),
			ExternalSecrets: []model.ExternalSecret{{Namespace: "payments", Name: "db", TargetSecret: "db-auth", SyncState: "healthy", RefreshInterval: time.Duration(i).String()}},
			Stores:          []model.Store{},
			Workloads:       []model.Workload{},
		}
		store.Publish(changed)
	}
	if got := len(store.Snapshot().RecentChanges); got != recentChangeLimit {
		t.Fatalf("expected event history capped at %d, got %d", recentChangeLimit, got)
	}
}
