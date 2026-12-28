package analyzer

import (
	"strings"

	"github.com/Rotaseer/Controller/internal/model"
)

// addSyncedSecrets adds one binding per SyncedSecret and remote key. A
// rotaseer credential is the provider, its location and the remote key, so
// sources in different namespaces that point to the same store group together.
func addSyncedSecrets(inventory Inventory, byCanonical map[string]*model.Credential, workloadsBySecret map[string][]model.Workload) {
	sources := make(map[string]model.Source, len(inventory.Sources))
	for _, source := range inventory.Sources {
		sources[sourceRefString(source.Kind, source.Namespace, source.Name)] = source
	}
	bindingIndex := make(map[string]int)
	for _, synced := range inventory.SyncedSecrets {
		sourceRef := sourceRefString(synced.SourceRef.Kind, synced.SourceRef.Namespace, synced.SourceRef.Name)
		source, found := sources[sourceRef]
		ref := model.ObjectRef{Kind: "SyncedSecret", Namespace: synced.Namespace, Name: synced.Name}
		for _, remote := range synced.RemoteRefs {
			key, resolution := rotaseerKey(source, found, sourceRef, remote.Key)
			canonical := strings.Join([]string{model.OriginRotaseer, key.Provider, key.Location, key.Mount, locationScope(key, sourceRef), key.Key}, "|")
			credential, exists := byCanonical[canonical]
			if !exists {
				credential = &model.Credential{
					ID:          CredentialID(canonical),
					Key:         key,
					DisplayName: remote.Key,
					Properties:  []string{},
					Bindings:    []model.Binding{},
					Producers:   []model.ProducerRef{},
					Resolution:  resolution,
					Origin:      model.OriginRotaseer,
				}
				byCanonical[canonical] = credential
			} else if sourceRef < credential.Key.StoreRef {
				// Commands name one source. The first in sort order keeps the output stable.
				credential.Key.StoreRef = sourceRef
			}
			if remote.Property != "" && !contains(credential.Properties, remote.Property) {
				credential.Properties = append(credential.Properties, remote.Property)
			}
			bindingKey := canonical + "\x00" + synced.Namespace + "/" + synced.Name
			if index, ok := bindingIndex[bindingKey]; ok {
				if credential.Bindings[index].VersionPin == "" {
					credential.Bindings[index].VersionPin = remote.Version
				}
				continue
			}
			binding := model.Binding{
				ExternalSecret:  ref,
				TargetSecret:    synced.TargetSecret,
				Source:          remote.Source,
				VersionPin:      remote.Version,
				RefreshPolicy:   "Periodic",
				RefreshInterval: synced.RefreshInterval,
				SyncState:       synced.SyncState,
				SyncReason:      readyReason(synced.Conditions),
				StoreState:      "missing",
				Rollout:         synced.Rollout,
				LastSyncTime:    synced.LastSyncTime,
				Consumers:       consumersOf(synced.Namespace, synced.TargetSecret, workloadsBySecret),
				ManagedBy:       synced.ManagedBy,
			}
			if binding.RefreshInterval == "" {
				binding.RefreshInterval = "1h"
			}
			if binding.Rollout == "" {
				binding.Rollout = "Manual"
			}
			if found {
				binding.StoreState = source.SyncState
			}
			if version, ok := syncedVersion(synced.SyncedVersions, remote.Key); ok {
				binding.SyncedVersion = version.Version
				binding.SyncedAt = version.SyncedAt
				if inventory.History != nil && version.Version != "" {
					binding.PreviousVersion = inventory.History(ref, remote.Key, version.Version)
				}
			}
			credential.Bindings = append(credential.Bindings, binding)
			bindingIndex[bindingKey] = len(credential.Bindings) - 1
		}
	}
}

// rotaseerKey builds the credential key from the source. Only the provider
// type and where it points are used, never auth material or inline data.
func rotaseerKey(source model.Source, found bool, sourceRef, remoteKey string) (model.CredentialKey, string) {
	key := model.CredentialKey{Provider: "unknown", Key: remoteKey, StoreRef: sourceRef}
	if !found {
		return key, "missing_store"
	}
	key.Provider = source.Provider
	if key.Provider == "" {
		key.Provider = "unknown"
	}
	key.Location, key.Mount = source.Location, source.Mount
	if source.Provider == "aws" {
		key.Region = source.Location
	}
	return key, "resolved"
}

// locationScope keeps credentials apart when the provider has no shared
// location. Fake data lives in the source, and a missing source is unknown.
func locationScope(key model.CredentialKey, sourceRef string) string {
	if key.Provider == "fake" || key.Provider == "unknown" || key.Location == "" {
		return sourceRef
	}
	return ""
}

// syncedVersion returns the entry for one remote key. With several pinned
// versions of the same key, the last one wins.
func syncedVersion(versions []model.SyncedVersion, key string) (model.SyncedVersion, bool) {
	var found model.SyncedVersion
	ok := false
	for _, version := range versions {
		if version.Key == key {
			found, ok = version, true
		}
	}
	return found, ok
}

func readyReason(conditions []model.Condition) string {
	for _, condition := range conditions {
		if condition.Type == "Ready" {
			return condition.Reason
		}
	}
	return ""
}

func sourceRefString(kind, namespace, name string) string {
	return storeRefString(model.StoreReference{Kind: kind, Namespace: namespace, Name: name})
}
