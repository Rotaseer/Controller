package analyzer

import (
	"crypto/sha256"
	"encoding/base32"
	"sort"
	"strings"

	"github.com/Rotaseer/Controller/internal/model"
)

// Inventory is the cluster data needed to build credentials.
type Inventory struct {
	ExternalSecrets        []model.ExternalSecret
	Stores                 []model.Store
	Workloads              []model.Workload
	ClusterExternalSecrets []model.ClusterExternalSecret
	PushSecrets            []model.PushSecret
	Sources                []model.Source
	SyncedSecrets          []model.SyncedSecret
	// History gives the version a SyncedSecret held before its current one, when known.
	History VersionHistory
}

// VersionHistory returns the provider version a SyncedSecret held for a key
// before the current version, or an empty string.
type VersionHistory func(syncedSecret model.ObjectRef, key, current string) string

// Credentials groups SyncedSecret and ExternalSecret entries by the remote value they read and plans a rotation for each.
func Credentials(inventory Inventory) []model.Credential {
	stores := make(map[string]model.Store, len(inventory.Stores))
	for _, store := range inventory.Stores {
		stores[storeIdentity(store.Kind, store.Namespace, store.Name)] = store
	}
	parents := make(map[string]string)
	for _, parent := range inventory.ClusterExternalSecrets {
		for _, namespace := range parent.ProvisionedNamespaces {
			parents[namespace+"/"+parent.ExternalSecretName] = parent.Name
		}
	}
	workloadsBySecret := make(map[string][]model.Workload)
	for _, workload := range inventory.Workloads {
		if workload.Kind == "Job" && workload.ParentKind == "CronJob" {
			// The CronJob is the consumer. Its Jobs are runs of it.
			continue
		}
		seen := make(map[string]struct{})
		for _, reference := range workload.SecretReferences {
			key := targetKey(workload.Namespace, reference.SecretName)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			workloadsBySecret[key] = append(workloadsBySecret[key], workload)
		}
	}

	byCanonical := make(map[string]*model.Credential)
	bindingIndex := make(map[string]int)
	addSyncedSecrets(inventory, byCanonical, workloadsBySecret)
	for _, externalSecret := range inventory.ExternalSecrets {
		for _, ref := range externalSecret.RemoteRefs {
			storeRef := externalSecret.StoreReference
			if ref.Store != nil {
				storeRef = *ref.Store
			}
			store, storeFound := stores[storeIdentity(storeRef.Kind, storeRef.Namespace, storeRef.Name)]
			key := model.CredentialKey{Provider: "unknown", Key: ref.Key, StoreRef: storeRefString(storeRef)}
			resolution := "resolved"
			if storeFound {
				key.Provider, key.Region = store.Provider, store.Region
				if key.Provider == "" {
					key.Provider = "unknown"
				}
			} else {
				resolution = "missing_store"
			}
			if ref.Source == "find" {
				resolution = "unresolved_find"
			}
			canonical := strings.Join([]string{key.Provider, key.Region, key.StoreRef, key.Key}, "|")
			credential, exists := byCanonical[canonical]
			if !exists {
				credential = &model.Credential{
					ID:          CredentialID(canonical),
					Key:         key,
					DisplayName: ref.Key,
					Properties:  []string{},
					Bindings:    []model.Binding{},
					Producers:   []model.ProducerRef{},
					Resolution:  resolution,
					Origin:      model.OriginESO,
				}
				byCanonical[canonical] = credential
			}
			if ref.Property != "" && !contains(credential.Properties, ref.Property) {
				credential.Properties = append(credential.Properties, ref.Property)
			}
			bindingKey := canonical + "\x00" + externalSecret.Namespace + "/" + externalSecret.Name
			if index, ok := bindingIndex[bindingKey]; ok {
				if credential.Bindings[index].VersionPin == "" {
					credential.Bindings[index].VersionPin = ref.Version
				}
				continue
			}
			binding := newBinding(externalSecret, ref, store, storeFound, parents, workloadsBySecret)
			credential.Bindings = append(credential.Bindings, binding)
			bindingIndex[bindingKey] = len(credential.Bindings) - 1
		}
	}

	credentials := make([]model.Credential, 0, len(byCanonical))
	for _, credential := range byCanonical {
		if credential.Origin == model.OriginESO {
			credential.Producers = producersFor(credential.Key, inventory.PushSecrets)
		}
		sort.Strings(credential.Properties)
		sort.Slice(credential.Bindings, func(i, j int) bool {
			return objectLess(credential.Bindings[i].ExternalSecret, credential.Bindings[j].ExternalSecret)
		})
		credential.Plan = Plan(*credential)
		credentials = append(credentials, *credential)
	}
	sort.Slice(credentials, func(i, j int) bool {
		if credentials[i].DisplayName != credentials[j].DisplayName {
			return credentials[i].DisplayName < credentials[j].DisplayName
		}
		return credentials[i].ID < credentials[j].ID
	})
	return credentials
}

// CredentialID is a short, stable id derived from the canonical credential key.
func CredentialID(canonical string) string {
	digest := sha256.Sum256([]byte(canonical))
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(digest[:10]))
}

func newBinding(externalSecret model.ExternalSecret, ref model.RemoteRef, store model.Store, storeFound bool, parents map[string]string, workloadsBySecret map[string][]model.Workload) model.Binding {
	binding := model.Binding{
		ExternalSecret:  model.ObjectRef{Kind: "ExternalSecret", Namespace: externalSecret.Namespace, Name: externalSecret.Name},
		Parent:          externalSecret.Parent,
		TargetSecret:    externalSecret.TargetSecret,
		Source:          ref.Source,
		VersionPin:      ref.Version,
		RefreshPolicy:   externalSecret.RefreshPolicy,
		RefreshInterval: externalSecret.RefreshInterval,
		SyncState:       externalSecret.SyncState,
		StoreState:      "missing",
		Consumers:       []model.Consumer{},
		ManagedBy:       externalSecret.ManagedBy,
	}
	if binding.RefreshPolicy == "" {
		binding.RefreshPolicy = "Periodic"
	}
	if binding.RefreshInterval == "" {
		binding.RefreshInterval = "1h"
	}
	if storeFound {
		binding.StoreState = store.SyncState
	}
	if binding.Parent == nil {
		if name, ok := parents[externalSecret.Namespace+"/"+externalSecret.Name]; ok {
			binding.Parent = &model.ObjectRef{Kind: "ClusterExternalSecret", Name: name}
		}
	}
	binding.Consumers = consumersOf(externalSecret.Namespace, externalSecret.TargetSecret, workloadsBySecret)
	return binding
}

// consumersOf lists the workloads that read one Secret, one entry per workload, mode and container.
func consumersOf(namespace, secretName string, workloadsBySecret map[string][]model.Workload) []model.Consumer {
	consumers := []model.Consumer{}
	seen := make(map[string]struct{})
	for _, workload := range workloadsBySecret[targetKey(namespace, secretName)] {
		for _, reference := range workload.SecretReferences {
			if reference.SecretName != secretName {
				continue
			}
			consumer := model.Consumer{
				Workload:            model.ObjectRef{Kind: workload.Kind, Namespace: workload.Namespace, Name: workload.Name},
				Mode:                consumerMode(reference),
				Container:           reference.ContainerName,
				ReloadHint:          reloadHint(workload, secretName),
				VerifyURL:           workload.VerifyURL,
				OldestReadyPodStart: workload.OldestReadyPodStart,
				RolloutComplete:     workload.RolloutComplete,
				Running:             workload.Running,
				Pods:                workload.Pods,
			}
			identity := consumer.Workload.Kind + "/" + consumer.Workload.Name + "/" + consumer.Mode + "/" + consumer.Container
			if _, ok := seen[identity]; ok {
				continue
			}
			seen[identity] = struct{}{}
			consumers = append(consumers, consumer)
		}
	}
	sort.Slice(consumers, func(i, j int) bool {
		left, right := consumers[i], consumers[j]
		if left.Workload != right.Workload {
			return objectLess(left.Workload, right.Workload)
		}
		if left.Mode != right.Mode {
			return left.Mode < right.Mode
		}
		return left.Container < right.Container
	})
	return consumers
}

func consumerMode(reference model.SecretReference) string {
	switch reference.Mechanism {
	case "environment":
		return "env"
	case "environment-from":
		return "envFrom"
	case "secret-volume", "projected-secret-volume":
		if reference.SubPath {
			return "subPath"
		}
		return "volume"
	case "image-pull":
		return "imagePull"
	default:
		return "csi"
	}
}

func reloadHint(workload model.Workload, secretName string) string {
	if workload.ReloaderAuto || contains(workload.ReloaderSecrets, secretName) {
		return "reloader"
	}
	if workload.ReloadHint != "" {
		return workload.ReloadHint
	}
	return "none"
}

func producersFor(key model.CredentialKey, pushSecrets []model.PushSecret) []model.ProducerRef {
	producers := []model.ProducerRef{}
	for _, push := range pushSecrets {
		if !contains(push.RemoteKeys, key.Key) {
			continue
		}
		for _, store := range push.Stores {
			if storeRefString(store) == key.StoreRef {
				producers = append(producers, model.ProducerRef{
					PushSecret:   model.ObjectRef{Kind: "PushSecret", Namespace: push.Namespace, Name: push.Name},
					SourceSecret: push.SourceSecret,
				})
				break
			}
		}
	}
	sort.Slice(producers, func(i, j int) bool { return objectLess(producers[i].PushSecret, producers[j].PushSecret) })
	return producers
}

func storeRefString(reference model.StoreReference) string {
	if reference.Namespace == "" {
		return reference.Kind + "/" + reference.Name
	}
	return reference.Kind + "/" + reference.Namespace + "/" + reference.Name
}

func objectLess(left, right model.ObjectRef) bool {
	if left.Namespace != right.Namespace {
		return left.Namespace < right.Namespace
	}
	if left.Kind != right.Kind {
		return left.Kind < right.Kind
	}
	return left.Name < right.Name
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
