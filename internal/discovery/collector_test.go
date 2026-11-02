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

func TestCollectBuildsReadOnlyESOWorkloadGraph(t *testing.T) {
	const sensitiveMarker = "inline-value-must-not-enter-snapshot"
	started := metav1.NewTime(time.Date(2026, 11, 2, 11, 30, 0, 0, time.UTC))
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "checkout", Namespace: "payments", UID: types.UID("deployment-uid")},
		Spec: appsv1.DeploymentSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{
			Name: "app",
			Env: []corev1.EnvVar{
				{Name: "INLINE", Value: sensitiveMarker},
				{Name: "PASSWORD", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "db-auth"}, Key: "password"}}},
			},
		}}}}},
	}
	replicaSet := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{Name: "checkout-abc", Namespace: "payments", UID: types.UID("replicaset-uid"), OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: deployment.Name, UID: deployment.UID}}},
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "checkout-abc-123", Namespace: "payments", OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: replicaSet.Name, UID: replicaSet.UID}}},
		Status:     corev1.PodStatus{StartTime: &started},
	}
	ready := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "external-secrets.io/v1", "kind": "ExternalSecret",
		"metadata": map[string]interface{}{"name": "database", "namespace": "payments"},
		"spec": map[string]interface{}{
			"secretStoreRef": map[string]interface{}{"name": "vault"},
			"target":         map[string]interface{}{"name": "db-auth"},
			"refreshPolicy":  "Periodic", "refreshInterval": "1h",
		},
		"status": map[string]interface{}{
			"refreshTime": started.Add(-time.Hour).Format(time.RFC3339),
			"conditions":  []interface{}{map[string]interface{}{"type": "Ready", "status": "True", "reason": "SecretSynced"}},
		},
	}}
	secretStore := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "external-secrets.io/v1", "kind": "SecretStore",
		"metadata": map[string]interface{}{"name": "vault", "namespace": "payments"},
		"status":   map[string]interface{}{"conditions": []interface{}{map[string]interface{}{"type": "Ready", "status": "True"}}},
	}}
	clusterStore := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "external-secrets.io/v1", "kind": "ClusterSecretStore",
		"metadata": map[string]interface{}{"name": "shared-vault"},
		"status":   map[string]interface{}{"conditions": []interface{}{map[string]interface{}{"type": "Ready", "status": "True"}}},
	}}

	kubeClient := k8sfake.NewSimpleClientset(deployment, replicaSet, pod)
	resourceLists := []*metav1.APIResourceList{{
		GroupVersion: esoGroupVersion,
		APIResources: []metav1.APIResource{{Name: "externalsecrets"}, {Name: "secretstores"}, {Name: "clustersecretstores"}},
	}}
	discoveryClient := &discoveryfake.FakeDiscovery{Fake: &ktesting.Fake{}}
	discoveryClient.Resources = resourceLists
	dynamicClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{
		externalSecretsGVR: "ExternalSecretList",
		secretStoresGVR:    "SecretStoreList",
		clusterStoresGVR:   "ClusterSecretStoreList",
	}, ready, secretStore, clusterStore)
	collector := NewCollector(Clients{Kubernetes: kubeClient, Dynamic: dynamicClient, Discovery: discoveryClient}, []string{"payments"})

	snapshot, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.ESO.State != "supported" || len(snapshot.ExternalSecrets) != 1 || len(snapshot.Workloads) != 1 {
		t.Fatalf("unexpected discovery snapshot: %#v", snapshot)
	}
	if len(snapshot.Dependencies) != 1 || len(snapshot.Dependencies[0].Workloads) != 1 || snapshot.Dependencies[0].Workloads[0].Name != "checkout" {
		t.Fatalf("dependency edge was not built: %#v", snapshot.Dependencies)
	}
	if snapshot.Workloads[0].LastObservedPodStart == nil || !snapshot.Workloads[0].LastObservedPodStart.Equal(started.Time) {
		t.Fatalf("Pod owner chain was not associated to Deployment: %#v", snapshot.Workloads[0])
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), sensitiveMarker) {
		t.Fatal("raw workload field leaked into the public snapshot")
	}
	for _, action := range kubeClient.Actions() {
		if action.GetResource().Resource == "secrets" {
			t.Fatalf("discovery made an unexpected core Secret API call: %#v", action)
		}
	}
	for _, action := range dynamicClient.Actions() {
		if action.GetResource().Resource == "secrets" {
			t.Fatalf("ESO discovery made an unexpected Secret API call: %#v", action)
		}
	}
}

func TestCollectBuildsCredentialsWithoutReadingProviderData(t *testing.T) {
	const inlineValue = "inline-provider-value-must-not-leak"
	t0 := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	replicas := int32(2)
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "checkout-api", Namespace: "checkout", UID: types.UID("dep"), Generation: 3,
			Annotations: map[string]string{"reloader.stakater.com/auto": "true", "rotaseer.io/verify": "http://checkout-api.checkout.svc/healthz"}},
		Spec: appsv1.DeploymentSpec{Replicas: &replicas, Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{
			Name: "api",
			Env:  []corev1.EnvVar{{Name: "DB_PASSWORD", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "orders-db"}, Key: "password"}}}},
		}}}}},
		Status: appsv1.DeploymentStatus{ObservedGeneration: 3, Replicas: 2, UpdatedReplicas: 2, AvailableReplicas: 2},
	}
	replicaSet := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "checkout-api-1", Namespace: "checkout", UID: types.UID("rs"),
		OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: deployment.Name, UID: deployment.UID}}}}
	pod := func(name string, start time.Time, ready corev1.ConditionStatus) *corev1.Pod {
		started := metav1.NewTime(start)
		return &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "checkout", UID: types.UID(name), OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: replicaSet.Name, UID: replicaSet.UID}}},
			Status:     corev1.PodStatus{StartTime: &started, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: ready}}},
		}
	}
	bare := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "debug", Namespace: "checkout", UID: types.UID("bare")},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "sh", EnvFrom: []corev1.EnvFromSource{{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "orders-db"}}}}}}},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning},
	}
	externalSecret := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "external-secrets.io/v1", "kind": "ExternalSecret",
		"metadata": map[string]interface{}{"name": "orders-db", "namespace": "checkout",
			"ownerReferences": []interface{}{map[string]interface{}{"kind": "ClusterExternalSecret", "name": "orders-db", "apiVersion": "external-secrets.io/v1", "uid": "ces"}}},
		"spec": map[string]interface{}{
			"secretStoreRef": map[string]interface{}{"name": "aws-prod", "kind": "ClusterSecretStore"},
			"data":           []interface{}{map[string]interface{}{"secretKey": "password", "remoteRef": map[string]interface{}{"key": "prod/orders-db", "property": "password"}}},
			"dataFrom": []interface{}{
				map[string]interface{}{"find": map[string]interface{}{"path": "prod/fraud/", "name": map[string]interface{}{"regexp": "^model-"}}},
				map[string]interface{}{"sourceRef": map[string]interface{}{"generatorRef": map[string]interface{}{"name": "token"}}},
			},
		},
		"status": map[string]interface{}{"conditions": []interface{}{map[string]interface{}{"type": "Ready", "status": "True"}}},
	}}
	clusterStore := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "external-secrets.io/v1", "kind": "ClusterSecretStore",
		"metadata": map[string]interface{}{"name": "aws-prod"},
		"spec": map[string]interface{}{"provider": map[string]interface{}{"aws": map[string]interface{}{
			"service": "SecretsManager", "region": "eu-west-1",
			"auth": map[string]interface{}{"secretRef": map[string]interface{}{"accessKeyIDSecretRef": map[string]interface{}{"name": inlineValue}}},
		}}},
		"status": map[string]interface{}{"conditions": []interface{}{map[string]interface{}{"type": "Ready", "status": "True"}}},
	}}
	fakeStore := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "external-secrets.io/v1", "kind": "SecretStore",
		"metadata": map[string]interface{}{"name": "local", "namespace": "checkout"},
		"spec": map[string]interface{}{"provider": map[string]interface{}{"fake": map[string]interface{}{
			"data": []interface{}{map[string]interface{}{"key": "/demo", "value": inlineValue}},
		}}},
	}}
	parent := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "external-secrets.io/v1", "kind": "ClusterExternalSecret",
		"metadata": map[string]interface{}{"name": "orders-db"},
		"status":   map[string]interface{}{"provisionedNamespaces": []interface{}{"checkout"}},
	}}
	push := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "external-secrets.io/v1alpha1", "kind": "PushSecret",
		"metadata": map[string]interface{}{"name": "push-orders", "namespace": "checkout"},
		"spec": map[string]interface{}{
			"secretStoreRefs": []interface{}{map[string]interface{}{"name": "aws-prod", "kind": "ClusterSecretStore"}},
			"selector":        map[string]interface{}{"secret": map[string]interface{}{"name": "orders-db-source"}},
			"data":            []interface{}{map[string]interface{}{"match": map[string]interface{}{"secretKey": "password", "remoteRef": map[string]interface{}{"remoteKey": "prod/orders-db"}}}},
		},
	}}

	kubeClient := k8sfake.NewSimpleClientset(deployment, replicaSet,
		pod("old", t0.Add(-time.Hour), corev1.ConditionTrue), pod("new", t0, corev1.ConditionTrue), pod("starting", t0.Add(-2*time.Hour), corev1.ConditionFalse), bare)
	discoveryClient := &discoveryfake.FakeDiscovery{Fake: &ktesting.Fake{}}
	discoveryClient.Resources = []*metav1.APIResourceList{
		{GroupVersion: esoGroupVersion, APIResources: []metav1.APIResource{{Name: "externalsecrets"}, {Name: "secretstores"}, {Name: "clustersecretstores"}, {Name: "clusterexternalsecrets"}}},
		{GroupVersion: pushSecretGroupVersion, APIResources: []metav1.APIResource{{Name: "pushsecrets"}}},
	}
	dynamicClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{
		externalSecretsGVR: "ExternalSecretList", secretStoresGVR: "SecretStoreList", clusterStoresGVR: "ClusterSecretStoreList",
		clusterESGVR: "ClusterExternalSecretList", pushSecretsGVR: "PushSecretList",
	}, externalSecret, clusterStore, fakeStore, parent, push)

	snapshot, err := NewCollector(Clients{Kubernetes: kubeClient, Dynamic: dynamicClient, Discovery: discoveryClient}, []string{"checkout"}).Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.ESO.ClusterExternalSecrets || !snapshot.ESO.PushSecrets || snapshot.ESO.State != "supported" {
		t.Fatalf("unexpected capability: %#v", snapshot.ESO)
	}
	var api model.Workload
	for _, workload := range snapshot.Workloads {
		if workload.Name == "checkout-api" {
			api = workload
		}
	}
	if api.OldestReadyPodStart == nil || !api.OldestReadyPodStart.Equal(t0.Add(-time.Hour)) || !api.LastObservedPodStart.Equal(t0) {
		t.Fatalf("oldest ready and newest pod start are wrong: %#v", api)
	}
	if !api.RolloutComplete || !api.ReloaderAuto || api.VerifyURL != "http://checkout-api.checkout.svc/healthz" {
		t.Fatalf("rollout or annotations not read: %#v", api)
	}
	if len(snapshot.Credentials) != 2 {
		t.Fatalf("expected the data entry and the find selector as credentials, got %#v", snapshot.Credentials)
	}
	var orders, find model.Credential
	for _, credential := range snapshot.Credentials {
		if credential.Resolution == "unresolved_find" {
			find = credential
		} else {
			orders = credential
		}
	}
	if orders.Key.Provider != "aws-secretsmanager" || orders.Key.Region != "eu-west-1" || orders.DisplayName != "prod/orders-db" {
		t.Fatalf("store provider not read: %#v", orders.Key)
	}
	if find.DisplayName != "find:path=prod/fraud/,name=^model-" || !strings.Contains(find.Plan.Reasons[0], "dataFrom.find") {
		t.Fatalf("find selector not marked unresolved: %#v", find)
	}
	binding := orders.Bindings[0]
	if binding.Parent == nil || binding.Parent.Name != "orders-db" || len(orders.Producers) != 1 || orders.Plan.Verdict != "BLOCKED" {
		t.Fatalf("parent, producer or verdict missing: %#v", orders)
	}
	kinds := map[string]bool{}
	for _, consumer := range binding.Consumers {
		kinds[consumer.Workload.Kind+"/"+consumer.Mode+"/"+consumer.ReloadHint] = true
	}
	if !kinds["Deployment/env/reloader"] || !kinds["Pod/envFrom/none"] {
		t.Fatalf("consumers not mapped: %#v", binding.Consumers)
	}
	encoded, _ := json.Marshal(snapshot)
	if strings.Contains(string(encoded), inlineValue) {
		t.Fatal("provider spec data leaked into the snapshot")
	}
	for _, action := range append(kubeClient.Actions(), dynamicClient.Actions()...) {
		if action.GetResource().Resource == "secrets" || action.GetVerb() != "list" {
			t.Fatalf("unexpected API call: %s %s", action.GetVerb(), action.GetResource().Resource)
		}
	}
}
