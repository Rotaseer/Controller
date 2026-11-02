package discovery

import (
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/riseagain-digital/rotaseer/internal/model"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"
)

const (
	syncedEventSelector = "involvedObject.kind=SyncedSecret,reason=Synced"
	// maxSyncHistory is how many Synced events are kept per SyncedSecret.
	maxSyncHistory = 4
)

// SyncEvent is one Synced event of the controller. It holds key names,
// version ids and restarted workloads only.
type SyncEvent struct {
	At        time.Time
	Created   bool
	Versions  map[string]string
	Restarted []model.ObjectRef
}

type versionMemory struct {
	current, previous string
}

// SyncTracker keeps recent Synced events per SyncedSecret and the versions
// seen on earlier collection passes, in memory. With them the server can name
// the version a SyncedSecret held before its current one.
type SyncTracker struct {
	*EventTracker

	mu      sync.Mutex
	history map[model.ObjectRef][]SyncEvent
	memory  map[model.ObjectRef]map[string]versionMemory
}

func NewSyncTracker(client kubernetes.Interface, namespaces []string) *SyncTracker {
	s := &SyncTracker{
		EventTracker: newWatcher(client, namespaces, syncedEventSelector),
		history:      map[model.ObjectRef][]SyncEvent{},
		memory:       map[model.ObjectRef]map[string]versionMemory{},
	}
	s.handle = s.record
	s.count = func() int {
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.history)
	}
	return s
}

func (s *SyncTracker) record(event *corev1.Event) {
	if event.InvolvedObject.Kind != "SyncedSecret" || event.Reason != "Synced" || event.InvolvedObject.Name == "" {
		return
	}
	at := eventTime(event)
	if at.IsZero() {
		return
	}
	namespace := event.InvolvedObject.Namespace
	if namespace == "" {
		namespace = event.Namespace
	}
	parsed, ok := parseSyncedNote(event.Message, namespace)
	if !ok {
		return
	}
	parsed.At = at
	ref := model.ObjectRef{Kind: "SyncedSecret", Namespace: namespace, Name: event.InvolvedObject.Name}
	s.mu.Lock()
	defer s.mu.Unlock()
	events := s.history[ref]
	for _, existing := range events {
		if existing.At.Equal(at) {
			return
		}
	}
	events = append(events, parsed)
	sort.Slice(events, func(i, j int) bool { return events[i].At.Before(events[j].At) })
	if len(events) > maxSyncHistory {
		events = events[len(events)-maxSyncHistory:]
	}
	s.history[ref] = events
	if len(s.history) > maxTrackedUpdates {
		s.evictOldestHistory()
	}
}

// evictOldestHistory keeps memory bounded. The caller holds the lock.
func (s *SyncTracker) evictOldestHistory() {
	var oldestRef model.ObjectRef
	var oldest time.Time
	for ref, events := range s.history {
		last := events[len(events)-1].At
		if oldest.IsZero() || last.Before(oldest) {
			oldestRef, oldest = ref, last
		}
	}
	delete(s.history, oldestRef)
}

// parseSyncedNote reads the controller note, such as
// "Secret orders-db updated, versions prod/orders-db=v2, restarted deployment/api".
func parseSyncedNote(note, namespace string) (SyncEvent, bool) {
	head, rest, found := strings.Cut(note, ", versions ")
	if !found || !strings.HasPrefix(head, "Secret ") {
		return SyncEvent{}, false
	}
	event := SyncEvent{Created: strings.HasSuffix(head, " created"), Versions: map[string]string{}}
	if index := strings.LastIndex(rest, ", restarted "); index >= 0 {
		for _, item := range strings.Split(rest[index+len(", restarted "):], ", ") {
			kind, name, ok := strings.Cut(strings.TrimSpace(item), "/")
			if !ok || name == "" {
				continue
			}
			if kind = workloadKind(kind); kind != "" {
				event.Restarted = append(event.Restarted, model.ObjectRef{Kind: kind, Namespace: namespace, Name: name})
			}
		}
		rest = rest[:index]
	}
	for _, item := range strings.Split(rest, ", ") {
		index := strings.LastIndex(item, "=")
		if index <= 0 {
			continue
		}
		version := item[index+1:]
		if version == "unversioned" {
			version = ""
		}
		event.Versions[item[:index]] = safeVersion(version)
	}
	return event, true
}

func workloadKind(lower string) string {
	switch lower {
	case "deployment":
		return "Deployment"
	case "statefulset":
		return "StatefulSet"
	case "daemonset":
		return "DaemonSet"
	}
	return ""
}

// Observe remembers the versions of this collection pass, so a version
// change between passes is seen even after its event has expired.
func (s *SyncTracker) Observe(syncedSecrets []model.SyncedSecret) {
	s.mu.Lock()
	defer s.mu.Unlock()
	live := map[model.ObjectRef]bool{}
	for _, synced := range syncedSecrets {
		ref := model.ObjectRef{Kind: "SyncedSecret", Namespace: synced.Namespace, Name: synced.Name}
		live[ref] = true
		keys := s.memory[ref]
		if keys == nil {
			keys = map[string]versionMemory{}
			s.memory[ref] = keys
		}
		for _, version := range synced.SyncedVersions {
			if version.Version == "" {
				continue
			}
			memory := keys[version.Key]
			if memory.current != "" && memory.current != version.Version {
				memory.previous = memory.current
			}
			memory.current = version.Version
			keys[version.Key] = memory
		}
	}
	for ref := range s.memory {
		if !live[ref] {
			delete(s.memory, ref)
		}
	}
}

// PreviousVersion returns the version a SyncedSecret held for key before current.
func (s *SyncTracker) PreviousVersion(ref model.ObjectRef, key, current string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	events := s.history[ref]
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Versions[key] != current {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			if version, ok := events[j].Versions[key]; ok && version != "" && version != current {
				return version
			}
		}
		break
	}
	if memory, ok := s.memory[ref][key]; ok && memory.current == current {
		return memory.previous
	}
	return ""
}

// LastChange returns the time of the latest Synced event that updated, not created, the Secret.
func (s *SyncTracker) LastChange(ref model.ObjectRef) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	events := s.history[ref]
	for i := len(events) - 1; i >= 0; i-- {
		if !events[i].Created {
			return events[i].At, true
		}
	}
	return time.Time{}, false
}

// Restarts returns the latest time the controller restarted each workload.
func (s *SyncTracker) Restarts() map[model.ObjectRef]time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := map[model.ObjectRef]time.Time{}
	for _, events := range s.history {
		for _, event := range events {
			for _, workload := range event.Restarted {
				if event.At.After(result[workload]) {
					result[workload] = event.At
				}
			}
		}
	}
	return result
}
