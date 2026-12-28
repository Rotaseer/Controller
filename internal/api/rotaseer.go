package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/Rotaseer/Controller/internal/model"
)

// SourceSummary is one row of the source list. It never holds auth material.
type SourceSummary struct {
	Kind              string `json:"kind"`
	Namespace         string `json:"namespace,omitempty"`
	Name              string `json:"name"`
	Provider          string `json:"provider"`
	Location          string `json:"location,omitempty"`
	Mount             string `json:"mount,omitempty"`
	AuthMethod        string `json:"authMethod,omitempty"`
	Ready             string `json:"ready"` // True | False | Unknown
	Reason            string `json:"reason,omitempty"`
	SyncedSecretCount int    `json:"syncedSecretCount"`
}

// SecretSummary is one row of the SyncedSecret list. It holds version ids, never values.
type SecretSummary struct {
	Namespace       string                `json:"namespace"`
	Name            string                `json:"name"`
	Source          model.StoreReference  `json:"source"`
	SourceProvider  string                `json:"sourceProvider"` // empty when the source is missing
	Target          string                `json:"target"`
	KeyCount        int                   `json:"keyCount"`      // data entries
	DataFromCount   int                   `json:"dataFromCount"` // dataFrom entries
	RemoteKeys      []string              `json:"remoteKeys"`
	RefreshInterval string                `json:"refreshInterval"`
	Rollout         string                `json:"rollout"` // Auto | Manual
	Ready           string                `json:"ready"`   // True | False | Unknown
	Reason          string                `json:"reason,omitempty"`
	LastSyncTime    *time.Time            `json:"lastSyncTime,omitempty"`
	LastChangeTime  *time.Time            `json:"lastChangeTime,omitempty"`
	SyncedVersions  []model.SyncedVersion `json:"syncedVersions"`
	ManagedBy       string                `json:"managedBy,omitempty"` // Argo CD | Flux | Helm
}

func sourceKey(kind, namespace, name string) string { return kind + "/" + namespace + "/" + name }

// SourceSummaries lists every source with the number of SyncedSecrets that use it.
func SourceSummaries(snapshot model.Snapshot) []SourceSummary {
	counts := map[string]int{}
	for _, synced := range snapshot.SyncedSecrets {
		counts[sourceKey(synced.SourceRef.Kind, synced.SourceRef.Namespace, synced.SourceRef.Name)]++
	}
	items := make([]SourceSummary, 0, len(snapshot.Sources))
	for _, source := range snapshot.Sources {
		ready, reason := readyCondition(source.Conditions)
		items = append(items, SourceSummary{
			Kind: source.Kind, Namespace: source.Namespace, Name: source.Name,
			Provider: source.Provider, Location: source.Location, Mount: source.Mount, AuthMethod: source.AuthMethod,
			Ready: ready, Reason: reason,
			SyncedSecretCount: counts[sourceKey(source.Kind, source.Namespace, source.Name)],
		})
	}
	return items
}

// SecretSummaries lists every SyncedSecret across the scanned namespaces.
func SecretSummaries(snapshot model.Snapshot) []SecretSummary {
	providers := map[string]string{}
	for _, source := range snapshot.Sources {
		providers[sourceKey(source.Kind, source.Namespace, source.Name)] = source.Provider
	}
	items := make([]SecretSummary, 0, len(snapshot.SyncedSecrets))
	for _, synced := range snapshot.SyncedSecrets {
		ready, reason := readyCondition(synced.Conditions)
		item := SecretSummary{
			Namespace: synced.Namespace, Name: synced.Name, Source: synced.SourceRef,
			SourceProvider: providers[sourceKey(synced.SourceRef.Kind, synced.SourceRef.Namespace, synced.SourceRef.Name)],
			Target:         synced.TargetSecret, RemoteKeys: []string{},
			RefreshInterval: synced.RefreshInterval, Rollout: synced.Rollout,
			Ready: ready, Reason: reason,
			LastSyncTime: synced.LastSyncTime, LastChangeTime: synced.LastChangeTime,
			SyncedVersions: synced.SyncedVersions,
			ManagedBy:      synced.ManagedBy,
		}
		if item.SyncedVersions == nil {
			item.SyncedVersions = []model.SyncedVersion{}
		}
		for _, ref := range synced.RemoteRefs {
			if ref.Source == "data" {
				item.KeyCount++
			} else {
				item.DataFromCount++
			}
			if !oneOf(ref.Key, item.RemoteKeys...) {
				item.RemoteKeys = append(item.RemoteKeys, ref.Key)
			}
		}
		items = append(items, item)
	}
	return items
}

func readyCondition(conditions []model.Condition) (string, string) {
	for _, condition := range conditions {
		if condition.Type == "Ready" {
			status := condition.Status
			if status != "True" && status != "False" {
				status = "Unknown"
			}
			return status, condition.Reason
		}
	}
	return "Unknown", ""
}

func (s *Server) sources(w http.ResponseWriter, r *http.Request) {
	if !validateListFilters(w, r) {
		return
	}
	snapshot := s.reader.Snapshot()
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	namespace := r.URL.Query().Get("namespace")
	items := []SourceSummary{}
	for _, item := range SourceSummaries(snapshot) {
		if namespace != "" && item.Namespace != namespace {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(strings.Join([]string{item.Kind, item.Namespace, item.Name, item.Provider, item.Location}, " ")), query) {
			continue
		}
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, listResponse(items, snapshot.CollectedAt, r))
}

func (s *Server) secrets(w http.ResponseWriter, r *http.Request) {
	if !validateListFilters(w, r) {
		return
	}
	snapshot := s.reader.Snapshot()
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	namespace := r.URL.Query().Get("namespace")
	items := []SecretSummary{}
	for _, item := range SecretSummaries(snapshot) {
		if namespace != "" && item.Namespace != namespace {
			continue
		}
		text := strings.Join(append([]string{item.Namespace, item.Name, item.Target, item.Source.Name, item.SourceProvider}, item.RemoteKeys...), " ")
		if query != "" && !strings.Contains(strings.ToLower(text), query) {
			continue
		}
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, listResponse(items, snapshot.CollectedAt, r))
}
