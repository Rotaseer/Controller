package verify

import (
	"time"

	"github.com/Rotaseer/Controller/internal/model"
)

// Synced grades the latest rotation of a Rotaseer credential. The SyncedSecret
// status says which provider version each binding holds and when it first
// synced it, so the new version, the old version and T0 are exact.
//
// The newest synced version is the new version. T0 is the earliest time a
// binding synced it. The old version is the one a binding held before, from
// Synced events or earlier collection passes, or the version a lagging binding
// still holds. It returns nil when no binding ever changed version.
func Synced(credential model.Credential, consumers map[model.ObjectRef]Observation, soak time.Duration, now time.Time) *model.Rotation {
	var newest, newestVersioned *model.Binding
	for i := range credential.Bindings {
		binding := &credential.Bindings[i]
		if binding.SyncedAt == nil {
			continue
		}
		if newest == nil || binding.SyncedAt.After(*newest.SyncedAt) {
			newest = binding
		}
		if binding.SyncedVersion != "" && (newestVersioned == nil || binding.SyncedAt.After(*newestVersioned.SyncedAt)) {
			newestVersioned = binding
		}
	}
	if newest == nil {
		return nil
	}
	// A binding without a version id says nothing about which version is new.
	versioned := newestVersioned != nil
	if versioned {
		newest = newestVersioned
	}
	newVersion := ""
	if versioned {
		newVersion = newest.SyncedVersion
	}
	window := rotationWindow(credential.Bindings)
	atNew := func(binding model.Binding) bool {
		if binding.SyncedAt == nil {
			return false
		}
		if versioned {
			return binding.SyncedVersion == newVersion
		}
		return !binding.SyncedAt.Before(newest.SyncedAt.Add(-window))
	}

	rotated := false
	updated := map[model.ObjectRef]time.Time{}
	versions := map[model.ObjectRef]string{}
	t0 := *newest.SyncedAt
	oldVersion := ""
	for _, binding := range credential.Bindings {
		if binding.SyncedVersion != "" {
			versions[binding.ExternalSecret] = binding.SyncedVersion
		}
		if binding.PreviousVersion != "" || binding.LastUpdatedEvent != nil {
			rotated = true
		}
		if !atNew(binding) {
			if binding.SyncedVersion != "" {
				// A binding on another version shows the rotation is under way.
				rotated = true
				if oldVersion == "" {
					oldVersion = binding.SyncedVersion
				}
			}
			continue
		}
		updated[binding.ExternalSecret] = *binding.SyncedAt
		if binding.SyncedAt.Before(t0) {
			t0 = *binding.SyncedAt
		}
	}
	for _, binding := range credential.Bindings {
		if atNew(binding) && binding.PreviousVersion != "" && binding.PreviousVersion != newVersion {
			oldVersion = binding.PreviousVersion
			break
		}
	}
	if !rotated {
		return nil
	}
	rotation := Evaluate(Input{
		Credential: credential, T0: t0, NewVersion: newVersion, OldVersion: oldVersion,
		Updated: updated, Versions: versions, Consumers: consumers, Soak: soak, Now: now,
	})
	return &rotation
}
