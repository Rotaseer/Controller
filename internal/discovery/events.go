package discovery

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/riseagain-digital/rotaseer/internal/model"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
)

const (
	// The API server applies the selector. The tracker checks kind and reason again.
	updatedEventSelector = "involvedObject.kind=ExternalSecret,reason=Updated"
	maxTrackedUpdates    = 10000
	watchTimeoutSeconds  = int64(600)
)

// EventTracker keeps the latest ESO Updated event time per ExternalSecret in memory.
// It outlives the event TTL of the API server while the process runs.
// It lists and watches events, and falls back to a list on every collection pass
// in namespaces where the watch does not work.
type EventTracker struct {
	client     kubernetes.Interface
	namespaces []string
	retry      time.Duration
	selector   string
	handle     func(*corev1.Event)
	count      func() int

	mu       sync.Mutex
	updated  map[model.ObjectRef]time.Time
	watching map[string]bool
	listed   map[string]bool
}

func NewEventTracker(client kubernetes.Interface, namespaces []string) *EventTracker {
	t := newWatcher(client, namespaces, updatedEventSelector)
	t.handle = t.record
	t.count = func() int {
		t.mu.Lock()
		defer t.mu.Unlock()
		return len(t.updated)
	}
	return t
}

func newWatcher(client kubernetes.Interface, namespaces []string, selector string) *EventTracker {
	return &EventTracker{
		client:     client,
		namespaces: append([]string(nil), namespaces...),
		retry:      30 * time.Second,
		selector:   selector,
		updated:    map[model.ObjectRef]time.Time{},
		watching:   map[string]bool{},
		listed:     map[string]bool{},
	}
}

// Run watches every namespace until ctx ends.
func (t *EventTracker) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, namespace := range t.namespaces {
		wg.Add(1)
		go func(namespace string) {
			defer wg.Done()
			t.watchNamespace(ctx, namespace)
		}(namespace)
	}
	wg.Wait()
}

func (t *EventTracker) watchNamespace(ctx context.Context, namespace string) {
	for ctx.Err() == nil {
		started := time.Now()
		resourceVersion, err := t.list(ctx, namespace)
		if err == nil {
			err = t.watch(ctx, namespace, resourceVersion)
		}
		// A stream that closes right away is not a working watch.
		if err != nil || time.Since(started) < time.Second {
			t.setWatching(namespace, false)
			select {
			case <-ctx.Done():
				return
			case <-time.After(t.retry):
			}
		}
	}
}

// watch reads events until the server closes the stream. A normal close returns nil and the caller lists again.
func (t *EventTracker) watch(ctx context.Context, namespace, resourceVersion string) error {
	timeout := watchTimeoutSeconds
	watcher, err := t.client.CoreV1().Events(namespace).Watch(ctx, metav1.ListOptions{
		FieldSelector: t.selector, ResourceVersion: resourceVersion, TimeoutSeconds: &timeout,
	})
	if err != nil {
		return err
	}
	defer watcher.Stop()
	t.setWatching(namespace, true)
	for {
		select {
		case <-ctx.Done():
			return nil
		case item, ok := <-watcher.ResultChan():
			if !ok {
				return nil
			}
			switch item.Type {
			case watch.Added, watch.Modified:
				if event, ok := item.Object.(*corev1.Event); ok {
					t.handle(event)
				}
			case watch.Error:
				// Usually an expired resource version. Listing again recovers.
				return nil
			}
		}
	}
}

func (t *EventTracker) list(ctx context.Context, namespace string) (string, error) {
	listCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	events, err := t.client.CoreV1().Events(namespace).List(listCtx, metav1.ListOptions{FieldSelector: t.selector})
	t.mu.Lock()
	t.listed[namespace] = err == nil
	t.mu.Unlock()
	if err != nil {
		return "", err
	}
	for i := range events.Items {
		t.handle(&events.Items[i])
	}
	return events.ResourceVersion, nil
}

// Poll lists events in the namespaces whose watch is not running. A failure is kept in the state, not returned.
func (t *EventTracker) Poll(ctx context.Context) {
	for _, namespace := range t.namespaces {
		t.mu.Lock()
		watching := t.watching[namespace]
		t.mu.Unlock()
		if !watching {
			_, _ = t.list(ctx, namespace)
		}
	}
}

func (t *EventTracker) setWatching(namespace string, value bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.watching[namespace] = value
}

func (t *EventTracker) record(event *corev1.Event) {
	if event.InvolvedObject.Kind != "ExternalSecret" || event.Reason != "Updated" || event.InvolvedObject.Name == "" {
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
	ref := model.ObjectRef{Kind: "ExternalSecret", Namespace: namespace, Name: event.InvolvedObject.Name}
	t.mu.Lock()
	defer t.mu.Unlock()
	if previous, ok := t.updated[ref]; ok && !at.After(previous) {
		return
	}
	t.updated[ref] = at
	if len(t.updated) > maxTrackedUpdates {
		t.evictOldest()
	}
}

// evictOldest keeps memory bounded. The caller holds the lock.
func (t *EventTracker) evictOldest() {
	var oldestRef model.ObjectRef
	var oldest time.Time
	for ref, at := range t.updated {
		if oldest.IsZero() || at.Before(oldest) {
			oldestRef, oldest = ref, at
		}
	}
	delete(t.updated, oldestRef)
}

// eventTime is the last time the event was seen. Repeated events update it.
func eventTime(event *corev1.Event) time.Time {
	candidates := []time.Time{event.LastTimestamp.Time, event.EventTime.Time, event.FirstTimestamp.Time, event.CreationTimestamp.Time}
	if event.Series != nil {
		candidates = append([]time.Time{event.Series.LastObservedTime.Time}, candidates...)
	}
	for _, candidate := range candidates {
		if !candidate.IsZero() {
			return candidate.UTC()
		}
	}
	return time.Time{}
}

// Updated returns a copy of the latest Updated time per ExternalSecret.
func (t *EventTracker) Updated() map[model.ObjectRef]time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	result := make(map[model.ObjectRef]time.Time, len(t.updated))
	for ref, at := range t.updated {
		result[ref] = at
	}
	return result
}

// Status is watching when every namespace has a watch, polling when the
// namespaces without one can still be listed, and unavailable otherwise.
func (t *EventTracker) Status() model.EventsStatus {
	tracked := t.count()
	t.mu.Lock()
	defer t.mu.Unlock()
	state := "watching"
	namespaces := append([]string(nil), t.namespaces...)
	sort.Strings(namespaces)
	for _, namespace := range namespaces {
		if t.watching[namespace] {
			continue
		}
		if !t.listed[namespace] {
			state = "unavailable"
			break
		}
		state = "polling"
	}
	return model.EventsStatus{State: state, Tracked: tracked}
}
