package discovery

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	discoveryfake "k8s.io/client-go/discovery/fake"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"

	"github.com/riseagain-digital/rotaseer/internal/model"
)

func syncedEvent(namespace, name, note string, at time.Time) *corev1.Event {
	event := esEvent(namespace, name, "SyncedSecret", "Synced", at)
	event.Message = note
	return event
}

func rotaseerDiscovery() *discoveryfake.FakeDiscovery {
	client := &discoveryfake.FakeDiscovery{Fake: &ktesting.Fake{}}
	client.Resources = []*metav1.APIResourceList{{
		GroupVersion: rotaseerGroupVersion,
		APIResources: []metav1.APIResource{{Name: "secretsources"}, {Name: "clustersecretsources"}, {Name: "syncedsecrets"}},
	}}
	return client
}

func rotaseerDynamic(objects ...runtime.Object) *dynamicfake.FakeDynamicClient {
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{
		secretSourcesGVR: "SecretSourceList", clusterSecretSourcesGVR: "ClusterSecretSourceList", syncedSecretsGVR: "SyncedSecretList",
	}, objects...)
}

func syncedSecretObject(namespace, name, rollout, version string, syncedAt time.Time) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "rotaseer.io/v1alpha1", "kind": "SyncedSecret",
		"metadata": map[string]interface{}{"name": name, "namespace": namespace, "generation": int64(2)},
		"spec": map[string]interface{}{
			"sourceRef":       map[string]interface{}{"kind": "ClusterSecretSource", "name": "aws-prod"},
			"refreshInterval": "1h0m0s",
			"rollout":         map[string]interface{}{"strategy": rollout},
			"data":            []interface{}{map[string]interface{}{"secretKey": "password", "remoteRef": map[string]interface{}{"key": "prod/orders-db", "property": "password"}}},
		},
		"status": map[string]interface{}{
			"conditions":         []interface{}{map[string]interface{}{"type": "Ready", "status": "True", "reason": "Synced", "message": "Secret orders-db has 1 keys"}},
			"syncedVersions":     []interface{}{map[string]interface{}{"key": "prod/orders-db", "version": version, "syncedAt": syncedAt.Format(time.RFC3339)}},
			"lastSyncTime":       syncedAt.Format(time.RFC3339),
			"lastChangeTime":     syncedAt.Format(time.RFC3339),
			"observedGeneration": int64(2),
		},
	}}
}

func TestCollectReadsRotaseerResourcesWithoutValues(t *testing.T) {
	const fakeValue = "fake-value-must-not-leak"
	const authSecret = "aws-keys-secret-name"
	t0 := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	replicas := int32(1)
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "checkout-api", Namespace: "checkout", UID: types.UID("dep"), Generation: 2},
		Spec: appsv1.DeploymentSpec{Replicas: &replicas, Template: corev1.PodTemplateSpec{
			ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{"rotaseer.io/restarted-at": t0.Add(41 * time.Second).Format(time.RFC3339)}},
			Spec: corev1.PodSpec{Containers: []corev1.Container{{
				Name: "api",
				Env:  []corev1.EnvVar{{Name: "DB_PASSWORD", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "orders-db"}, Key: "password"}}}},
			}}},
		}},
		Status: appsv1.DeploymentStatus{ObservedGeneration: 2, Replicas: 1, UpdatedReplicas: 1, AvailableReplicas: 1},
	}
	replicaSet := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "checkout-api-2", Namespace: "checkout", UID: types.UID("rs"),
		OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: deployment.Name, UID: deployment.UID}}}}
	started := metav1.NewTime(t0.Add(90 * time.Second))
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "checkout-api-2-a", Namespace: "checkout", UID: types.UID("pod"), OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: replicaSet.Name, UID: replicaSet.UID}}},
		Status:     corev1.PodStatus{StartTime: &started, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}},
	}
	clusterSource := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "rotaseer.io/v1alpha1", "kind": "ClusterSecretSource",
		"metadata": map[string]interface{}{"name": "aws-prod"},
		"spec": map[string]interface{}{"provider": map[string]interface{}{"aws": map[string]interface{}{
			"region": "eu-west-1",
			"auth":   map[string]interface{}{"secretRef": map[string]interface{}{"name": authSecret, "accessKeyIDKey": "id", "secretAccessKeyKey": "key"}},
		}}},
		"status": map[string]interface{}{"conditions": []interface{}{map[string]interface{}{"type": "Ready", "status": "True", "reason": "Reachable"}}},
	}}
	fakeSource := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "rotaseer.io/v1alpha1", "kind": "SecretSource",
		"metadata": map[string]interface{}{"name": "demo", "namespace": "checkout"},
		"spec": map[string]interface{}{"provider": map[string]interface{}{"fake": map[string]interface{}{
			"data": []interface{}{map[string]interface{}{"key": "demo", "value": fakeValue, "version": "v1"}},
		}}},
	}}
	syncedSecret := syncedSecretObject("checkout", "orders-db", "Auto", "v2", t0.Add(40*time.Second))

	kubeClient := k8sfake.NewSimpleClientset(deployment, replicaSet, pod,
		syncedEvent("checkout", "orders-db", "Secret orders-db created, versions prod/orders-db=v1", t0.Add(-24*time.Hour)),
		syncedEvent("checkout", "orders-db", "Secret orders-db updated, versions prod/orders-db=v2, restarted deployment/checkout-api", t0.Add(40*time.Second)),
	)
	dynamicClient := rotaseerDynamic(clusterSource, fakeSource, syncedSecret)
	collector := NewCollector(Clients{Kubernetes: kubeClient, Dynamic: dynamicClient, Discovery: rotaseerDiscovery()}, []string{"checkout"}).
		WithSyncEvents(NewSyncTracker(kubeClient, []string{"checkout"}))
	collector.now = func() time.Time { return t0.Add(5 * time.Minute) }

	snapshot, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Collection.State != "healthy" || snapshot.Rotaseer.State != "supported" || snapshot.ESO.State != "unsupported" {
		t.Fatalf("a cluster without ESO is healthy: %#v %#v %#v", snapshot.Collection, snapshot.Rotaseer, snapshot.ESO)
	}
	if len(snapshot.Sources) != 2 || len(snapshot.SyncedSecrets) != 1 || snapshot.SyncEvents.State != "polling" {
		t.Fatalf("unexpected rotaseer objects: %#v %#v %#v", snapshot.Sources, snapshot.SyncedSecrets, snapshot.SyncEvents)
	}
	aws := snapshot.Sources[0]
	if aws.Kind != "ClusterSecretSource" || aws.Provider != "aws" || aws.Location != "eu-west-1" || aws.AuthMethod != "secretRef" || aws.SyncState != "healthy" {
		t.Fatalf("unexpected source: %#v", aws)
	}
	synced := snapshot.SyncedSecrets[0]
	if synced.RefreshInterval != "1h" || synced.Rollout != "Auto" || synced.SourceRef.Namespace != "" || len(synced.SyncedVersions) != 1 || synced.SyncedVersions[0].Version != "v2" {
		t.Fatalf("unexpected SyncedSecret: %#v", synced)
	}
	encoded, _ := json.Marshal(snapshot)
	for _, marker := range []string{fakeValue, authSecret, "has 1 keys"} {
		if strings.Contains(string(encoded), marker) {
			t.Fatalf("%q leaked into the snapshot", marker)
		}
	}

	var orders model.Credential
	for _, credential := range snapshot.Credentials {
		if credential.DisplayName == "prod/orders-db" {
			orders = credential
		}
	}
	if orders.Origin != model.OriginRotaseer || orders.Key.Provider != "aws" || len(orders.Bindings) != 1 {
		t.Fatalf("unexpected credential: %#v", orders)
	}
	binding := orders.Bindings[0]
	if binding.PreviousVersion != "v1" || binding.LastUpdatedEvent == nil || !binding.LastUpdatedEvent.Equal(t0.Add(40*time.Second)) {
		t.Fatalf("the Synced events should name the old version: %#v", binding)
	}
	rotation, ok := snapshot.Rotations[orders.ID]
	if !ok || rotation.NewVersion != "v2" || rotation.OldVersion != "v1" || !rotation.T0.Equal(t0.Add(40*time.Second)) || rotation.State != "VERIFIED" {
		t.Fatalf("unexpected rotation: %#v", rotation)
	}
	if proof := rotation.Consumers[0]; proof.Grade != "B" || !strings.Contains(strings.Join(proof.Evidence, " "), "Rotaseer restarted it") {
		t.Fatalf("unexpected consumer proof: %#v", proof)
	}
	for _, action := range append(kubeClient.Actions(), dynamicClient.Actions()...) {
		if action.GetResource().Resource == "secrets" || action.GetVerb() != "list" {
			t.Fatalf("unexpected API call: %s %s", action.GetVerb(), action.GetResource().Resource)
		}
	}
}

func TestCollectWithoutRotaseerIsDegraded(t *testing.T) {
	discoveryClient := &discoveryfake.FakeDiscovery{Fake: &ktesting.Fake{}}
	collector := NewCollector(Clients{Kubernetes: k8sfake.NewSimpleClientset(), Dynamic: rotaseerDynamic(), Discovery: discoveryClient}, []string{"checkout"})
	snapshot, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Rotaseer.State != "unsupported" || snapshot.Collection.State != "degraded" {
		t.Fatalf("missing rotaseer CRDs must degrade collection: %#v %#v", snapshot.Rotaseer, snapshot.Collection)
	}

	discoveryClient.Resources = []*metav1.APIResourceList{{GroupVersion: rotaseerGroupVersion, APIResources: []metav1.APIResource{{Name: "syncedsecrets"}}}}
	snapshot, err = collector.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Rotaseer.State != "partial" || snapshot.Collection.State != "degraded" {
		t.Fatalf("a partial API must degrade collection: %#v", snapshot.Rotaseer)
	}
}

func TestParseSyncedNote(t *testing.T) {
	event, ok := parseSyncedNote("Secret orders-db updated, versions a=v2, b=unversioned, restarted deployment/api, statefulset/db, cronjob/x", "checkout")
	if !ok || event.Created || event.Versions["a"] != "v2" || event.Versions["b"] != "" || len(event.Versions) != 2 {
		t.Fatalf("unexpected event: %#v", event)
	}
	want := []model.ObjectRef{{Kind: "Deployment", Namespace: "checkout", Name: "api"}, {Kind: "StatefulSet", Namespace: "checkout", Name: "db"}}
	if len(event.Restarted) != 2 || event.Restarted[0] != want[0] || event.Restarted[1] != want[1] {
		t.Fatalf("unexpected restarts: %#v", event.Restarted)
	}
	if created, ok := parseSyncedNote("Secret orders-db created, versions a=v1", "checkout"); !ok || !created.Created {
		t.Fatalf("unexpected created event: %#v", created)
	}
	if _, ok := parseSyncedNote("could not restart deployment/api", "checkout"); ok {
		t.Fatal("other notes are not Synced notes")
	}
}

func TestSyncTrackerRemembersVersionsAcrossPasses(t *testing.T) {
	tracker := NewSyncTracker(k8sfake.NewSimpleClientset(), []string{"checkout"})
	ref := model.ObjectRef{Kind: "SyncedSecret", Namespace: "checkout", Name: "orders-db"}
	pass := func(version string) []model.SyncedSecret {
		return []model.SyncedSecret{{Namespace: "checkout", Name: "orders-db", SyncedVersions: []model.SyncedVersion{{Key: "k", Version: version}}}}
	}
	tracker.Observe(pass("v1"))
	if got := tracker.PreviousVersion(ref, "k", "v1"); got != "" {
		t.Fatalf("no previous version yet, got %q", got)
	}
	tracker.Observe(pass("v2"))
	tracker.Observe(pass("v2"))
	if got := tracker.PreviousVersion(ref, "k", "v2"); got != "v1" {
		t.Fatalf("previous version %q", got)
	}
	tracker.Observe(nil)
	if got := tracker.PreviousVersion(ref, "k", "v2"); got != "" {
		t.Fatalf("a deleted SyncedSecret is forgotten, got %q", got)
	}

	at := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	for i := 0; i < maxSyncHistory+2; i++ {
		tracker.record(syncedEvent("checkout", "orders-db", "Secret orders-db updated, versions k=v"+string(rune('1'+i)), at.Add(time.Duration(i)*time.Minute)))
	}
	tracker.record(syncedEvent("checkout", "orders-db", "Secret orders-db updated, versions k=v6", at.Add(5*time.Minute)))
	if got := tracker.PreviousVersion(ref, "k", "v6"); got != "v5" {
		t.Fatalf("previous version from events %q", got)
	}
	if status := tracker.Status(); status.Tracked != 1 {
		t.Fatalf("unexpected status: %#v", status)
	}
	tracker.mu.Lock()
	kept := len(tracker.history[ref])
	tracker.mu.Unlock()
	if kept != maxSyncHistory {
		t.Fatalf("history is bounded, kept %d", kept)
	}
}
