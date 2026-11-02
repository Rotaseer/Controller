package discovery

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"
	discoveryfake "k8s.io/client-go/discovery/fake"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"

	"github.com/riseagain-digital/rotaseer/internal/model"
)

func esEvent(namespace, name, kind, reason string, at time.Time) *corev1.Event {
	return &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Name: fmt.Sprintf("%s.%s.%d", name, reason, at.UnixNano()), Namespace: namespace},
		InvolvedObject: corev1.ObjectReference{Kind: kind, Namespace: namespace, Name: name},
		Reason:         reason,
		Message:        "secret updated",
		LastTimestamp:  metav1.NewTime(at),
	}
}

func waitFor(t *testing.T, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestEventTrackerKeepsTheLatestUpdatedEvent(t *testing.T) {
	at := time.Date(2026, 11, 2, 20, 30, 25, 0, time.UTC)
	client := k8sfake.NewSimpleClientset(
		esEvent("billing", "orders-db", "ExternalSecret", "Updated", at.Add(-time.Hour)),
		esEvent("billing", "orders-db", "ExternalSecret", "Updated", at),
		esEvent("billing", "orders-db", "ExternalSecret", "Created", at.Add(time.Minute)),
		esEvent("billing", "orders-db", "Deployment", "Updated", at.Add(time.Minute)),
	)
	tracker := NewEventTracker(client, []string{"billing"})
	tracker.Poll(context.Background())
	ref := model.ObjectRef{Kind: "ExternalSecret", Namespace: "billing", Name: "orders-db"}
	if got := tracker.Updated(); len(got) != 1 || !got[ref].Equal(at) {
		t.Fatalf("unexpected updates: %v", got)
	}
	// Polling without a watch is the fallback.
	if status := tracker.Status(); status.State != "polling" || status.Tracked != 1 {
		t.Fatalf("unexpected status: %#v", status)
	}
	for _, action := range client.Actions() {
		if action.GetResource().Resource != "events" || action.GetVerb() != "list" {
			t.Fatalf("unexpected API call: %s %s", action.GetVerb(), action.GetResource().Resource)
		}
	}
}

func TestEventTrackerWatchesNewEvents(t *testing.T) {
	client := k8sfake.NewSimpleClientset()
	tracker := NewEventTracker(client, []string{"checkout"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go tracker.Run(ctx)
	waitFor(t, "the watch", func() bool { return tracker.Status().State == "watching" })

	at := time.Date(2026, 11, 2, 20, 30, 25, 0, time.UTC)
	if _, err := client.CoreV1().Events("checkout").Create(ctx, esEvent("checkout", "orders-db", "ExternalSecret", "Updated", at), metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	ref := model.ObjectRef{Kind: "ExternalSecret", Namespace: "checkout", Name: "orders-db"}
	waitFor(t, "the watched event", func() bool { return tracker.Updated()[ref].Equal(at) })
	for _, action := range client.Actions() {
		if action.GetResource().Resource != "events" || (action.GetVerb() != "list" && action.GetVerb() != "watch" && action.GetVerb() != "create") {
			t.Fatalf("unexpected API call: %s %s", action.GetVerb(), action.GetResource().Resource)
		}
	}
}

func TestEventTrackerFallsBackToListingWhenWatchFails(t *testing.T) {
	client := k8sfake.NewSimpleClientset()
	client.PrependWatchReactor("events", func(ktesting.Action) (bool, watch.Interface, error) {
		return true, nil, errors.New("watch is forbidden")
	})
	tracker := NewEventTracker(client, []string{"checkout"})
	tracker.retry = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go tracker.Run(ctx)
	waitFor(t, "the list", func() bool { return tracker.Status().State == "polling" })

	at := time.Date(2026, 11, 2, 20, 30, 25, 0, time.UTC)
	if _, err := client.CoreV1().Events("checkout").Create(ctx, esEvent("checkout", "orders-db", "ExternalSecret", "Updated", at), metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	tracker.Poll(ctx)
	if got := tracker.Updated()[model.ObjectRef{Kind: "ExternalSecret", Namespace: "checkout", Name: "orders-db"}]; !got.Equal(at) {
		t.Fatalf("poll did not pick up the event: %v", got)
	}
}

func TestEventTrackerReportsUnavailableAndStaysBounded(t *testing.T) {
	client := k8sfake.NewSimpleClientset()
	client.PrependReactor("list", "events", func(ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("events are forbidden")
	})
	tracker := NewEventTracker(client, []string{"checkout"})
	tracker.Poll(context.Background())
	if state := tracker.Status().State; state != "unavailable" {
		t.Fatalf("state = %s, want unavailable", state)
	}

	start := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	for i := 0; i <= maxTrackedUpdates; i++ {
		tracker.record(esEvent("checkout", fmt.Sprintf("es-%d", i), "ExternalSecret", "Updated", start.Add(time.Duration(i)*time.Second)))
	}
	updated := tracker.Updated()
	if len(updated) != maxTrackedUpdates {
		t.Fatalf("tracked %d, want %d", len(updated), maxTrackedUpdates)
	}
	if _, ok := updated[model.ObjectRef{Kind: "ExternalSecret", Namespace: "checkout", Name: "es-0"}]; ok {
		t.Fatal("the oldest entry must be evicted first")
	}
}

func TestEventTimePrefersTheLatestObservation(t *testing.T) {
	at := time.Date(2026, 11, 2, 20, 30, 25, 0, time.UTC)
	series := &corev1.Event{Series: &corev1.EventSeries{LastObservedTime: metav1.NewMicroTime(at.Add(time.Minute))}, LastTimestamp: metav1.NewTime(at)}
	if got := eventTime(series); !got.Equal(at.Add(time.Minute)) {
		t.Fatalf("series time not used: %s", got)
	}
	created := &corev1.Event{ObjectMeta: metav1.ObjectMeta{CreationTimestamp: metav1.NewTime(at)}}
	if got := eventTime(created); !got.Equal(at) {
		t.Fatalf("creation time not used: %s", got)
	}
}

// The live trial: Reloader is not installed, so checkout-api still runs pods from before the update.
func TestCollectGradesALiveRotationFromEvents(t *testing.T) {
	podStart := time.Date(2026, 11, 2, 20, 28, 30, 0, time.UTC)
	updatedAt := time.Date(2026, 11, 2, 20, 30, 25, 0, time.UTC)
	replicas := int32(1)
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "checkout-api", Namespace: "checkout", UID: types.UID("dep"), Generation: 1,
			Annotations: map[string]string{"secret.reloader.stakater.com/reload": "orders-db"}},
		Spec: appsv1.DeploymentSpec{Replicas: &replicas, Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{
			Name: "api",
			Env:  []corev1.EnvVar{{Name: "DB_PASSWORD", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "orders-db"}, Key: "password"}}}},
		}}}}},
		Status: appsv1.DeploymentStatus{ObservedGeneration: 1, Replicas: 1, UpdatedReplicas: 1, AvailableReplicas: 1},
	}
	replicaSet := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "checkout-api-1", Namespace: "checkout", UID: types.UID("rs"),
		OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: deployment.Name, UID: deployment.UID}}}}
	started := metav1.NewTime(podStart)
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "checkout-api-1-a", Namespace: "checkout", UID: types.UID("pod"), OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: replicaSet.Name, UID: replicaSet.UID}}},
		Status:     corev1.PodStatus{StartTime: &started, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}},
	}
	externalSecret := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "external-secrets.io/v1", "kind": "ExternalSecret",
		"metadata": map[string]interface{}{"name": "orders-db", "namespace": "checkout"},
		"spec": map[string]interface{}{
			"secretStoreRef": map[string]interface{}{"name": "fake", "kind": "ClusterSecretStore"},
			"target":         map[string]interface{}{"name": "orders-db"},
			"data":           []interface{}{map[string]interface{}{"secretKey": "password", "remoteRef": map[string]interface{}{"key": "orders-db"}}},
		},
		"status": map[string]interface{}{"conditions": []interface{}{map[string]interface{}{"type": "Ready", "status": "True"}}},
	}}
	store := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "external-secrets.io/v1", "kind": "ClusterSecretStore",
		"metadata": map[string]interface{}{"name": "fake"},
		"status":   map[string]interface{}{"conditions": []interface{}{map[string]interface{}{"type": "Ready", "status": "True"}}},
	}}
	kubeClient := k8sfake.NewSimpleClientset(deployment, replicaSet, pod, esEvent("checkout", "orders-db", "ExternalSecret", "Updated", updatedAt))
	discoveryClient := &discoveryfake.FakeDiscovery{Fake: &ktesting.Fake{}}
	discoveryClient.Resources = []*metav1.APIResourceList{{GroupVersion: esoGroupVersion, APIResources: []metav1.APIResource{{Name: "externalsecrets"}, {Name: "secretstores"}, {Name: "clustersecretstores"}}}}
	dynamicClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{
		externalSecretsGVR: "ExternalSecretList", secretStoresGVR: "SecretStoreList", clusterStoresGVR: "ClusterSecretStoreList",
	}, externalSecret, store)
	clients := Clients{Kubernetes: kubeClient, Dynamic: dynamicClient, Discovery: discoveryClient}
	collector := NewCollector(clients, []string{"checkout"}).WithEvents(NewEventTracker(kubeClient, []string{"checkout"}))
	collector.now = func() time.Time { return updatedAt.Add(time.Minute) }

	snapshot, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Events.State != "polling" || len(snapshot.Credentials) != 1 {
		t.Fatalf("unexpected snapshot: events %#v, %d credentials", snapshot.Events, len(snapshot.Credentials))
	}
	credential := snapshot.Credentials[0]
	if at := credential.Bindings[0].LastUpdatedEvent; at == nil || !at.Equal(updatedAt) {
		t.Fatalf("binding has no Updated time: %#v", credential.Bindings[0])
	}
	rotation, ok := snapshot.Rotations[credential.ID]
	if !ok || !rotation.T0.Equal(updatedAt) || rotation.NewVersion != "" || rotation.State != "CONSUMERS_PENDING" {
		t.Fatalf("unexpected rotation: %#v", rotation)
	}
	if len(rotation.Consumers) != 1 || rotation.Consumers[0].Status != "pending_restart" || rotation.Consumers[0].Grade != "D" {
		t.Fatalf("checkout-api must be pending restart: %#v", rotation.Consumers)
	}
	for _, action := range append(kubeClient.Actions(), dynamicClient.Actions()...) {
		if action.GetResource().Resource == "secrets" || action.GetVerb() != "list" {
			t.Fatalf("unexpected API call: %s %s", action.GetVerb(), action.GetResource().Resource)
		}
	}
}
