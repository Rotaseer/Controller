package state

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/riseagain-digital/rotaseer/internal/model"
)

type Store struct {
	mu       sync.RWMutex
	snapshot model.Snapshot
}

const recentChangeLimit = 50

func NewStore() *Store {
	return &Store{snapshot: model.Snapshot{
		Collection:      model.CollectionStatus{State: "starting"},
		ESO:             model.ESOCapability{State: "unknown"},
		ExternalSecrets: []model.ExternalSecret{},
		Stores:          []model.Store{},
		Workloads:       []model.Workload{},
		Dependencies:    []model.Dependency{},
		Findings:        []model.Finding{},
		RecentChanges:   []model.RecentChange{},
		Credentials:     []model.Credential{},
	}}
}

func (s *Store) Publish(snapshot model.Snapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if snapshot.Collection.LastSuccessAt == nil {
		lastSuccess := snapshot.CollectedAt
		snapshot.Collection.LastSuccessAt = &lastSuccess
	}
	changes := diff(s.snapshot, snapshot, snapshot.CollectedAt)
	allChanges := append(changes, s.snapshot.RecentChanges...)
	sort.SliceStable(allChanges, func(i, j int) bool { return allChanges[i].ObservedAt.After(allChanges[j].ObservedAt) })
	if len(allChanges) > recentChangeLimit {
		allChanges = allChanges[:recentChangeLimit]
	}
	snapshot.RecentChanges = allChanges
	s.snapshot = snapshot
}

func (s *Store) MarkFailure(category string, attemptedAt time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshot.Collection.State = "degraded"
	s.snapshot.Collection.LastAttemptAt = attemptedAt
	s.snapshot.Collection.ErrorCategory = category
}

func (s *Store) Snapshot() model.Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshot
}

type itemFingerprint struct {
	kind, namespace, name, fingerprint string
}

func diff(previous, current model.Snapshot, observedAt time.Time) []model.RecentChange {
	oldItems := fingerprints(previous)
	newItems := fingerprints(current)
	keys := make([]string, 0, len(oldItems)+len(newItems))
	seen := make(map[string]struct{}, len(oldItems)+len(newItems))
	for key := range oldItems {
		keys = append(keys, key)
		seen[key] = struct{}{}
	}
	for key := range newItems {
		if _, ok := seen[key]; !ok {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	changes := make([]model.RecentChange, 0)
	for _, key := range keys {
		before, hadBefore := oldItems[key]
		after, hasAfter := newItems[key]
		if hadBefore && hasAfter && before.fingerprint == after.fingerprint {
			continue
		}
		item := after
		changeType, summary := "discovered", "Resource first observed in the normalized snapshot."
		if hadBefore && !hasAfter {
			item = before
			changeType, summary = "removed", "Resource is no longer present in the configured discovery scope."
		} else if hadBefore {
			changeType, summary = "changed", "Normalized status or dependency evidence changed."
			if item.kind == "ExternalSecret" {
				summary = "Normalized ExternalSecret status or configuration changed."
			} else if item.kind == "Workload" {
				summary = "Workload Secret references or observed Pod start time changed."
			}
		}
		digest := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d", key, changeType, observedAt.UnixNano())))
		changes = append(changes, model.RecentChange{
			ID: hex.EncodeToString(digest[:8]), ResourceKind: item.kind, Namespace: item.namespace, Name: item.name,
			ChangeType: changeType, Summary: summary, ObservedAt: observedAt,
		})
	}
	return changes
}

func fingerprints(snapshot model.Snapshot) map[string]itemFingerprint {
	items := make(map[string]itemFingerprint, len(snapshot.ExternalSecrets)+len(snapshot.Stores)+len(snapshot.Workloads))
	add := func(kind, namespace, name string, value interface{}) {
		encoded, _ := json.Marshal(value)
		digest := sha256.Sum256(encoded)
		key := kind + "/" + namespace + "/" + name
		items[key] = itemFingerprint{kind: kind, namespace: namespace, name: name, fingerprint: hex.EncodeToString(digest[:])}
	}
	for _, value := range snapshot.ExternalSecrets {
		add("ExternalSecret", value.Namespace, value.Name, value)
	}
	for _, value := range snapshot.Stores {
		add(value.Kind, value.Namespace, value.Name, value)
	}
	for _, value := range snapshot.Workloads {
		add("Workload", value.Namespace, value.Kind+"/"+value.Name, value)
	}
	return items
}
