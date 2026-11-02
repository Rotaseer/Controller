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
