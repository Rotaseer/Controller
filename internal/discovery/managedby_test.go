package discovery

import "testing"

func TestProjectionsReadManagedByFromTheirOwnMetadata(t *testing.T) {
	synced := func(metadata map[string]interface{}) map[string]interface{} {
		metadata["name"], metadata["namespace"] = "orders-db", "checkout"
		return map[string]interface{}{"apiVersion": "rotaseer.io/v1alpha1", "kind": "SyncedSecret", "metadata": metadata,
			"spec": map[string]interface{}{"sourceRef": map[string]interface{}{"kind": "ClusterSecretSource", "name": "aws"}}}
	}
	cases := []struct {
		name     string
		metadata map[string]interface{}
		want     string
	}{
		{"helm label", map[string]interface{}{"labels": map[string]interface{}{"app.kubernetes.io/managed-by": "Helm"}}, "Helm"},
		{"argo annotation", map[string]interface{}{"annotations": map[string]interface{}{"argocd.argoproj.io/tracking-id": "shop:rotaseer.io/SyncedSecret:checkout/orders-db"}}, "Argo CD"},
		{"flux label", map[string]interface{}{"labels": map[string]interface{}{"kustomize.toolkit.fluxcd.io/name": "apps"}}, "Flux"},
		{"unrelated labels", map[string]interface{}{"labels": map[string]interface{}{"app.kubernetes.io/managed-by": "kubectl", "team": "shop"}}, ""},
		{"no metadata maps", map[string]interface{}{}, ""},
	}
	for _, tc := range cases {
		if got := syncedSecretFrom(synced(tc.metadata)).ManagedBy; got != tc.want {
			t.Errorf("SyncedSecret %s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	external := map[string]interface{}{"apiVersion": "external-secrets.io/v1", "kind": "ExternalSecret",
		"metadata": map[string]interface{}{"name": "backend", "namespace": "payments", "annotations": map[string]interface{}{"meta.helm.sh/release-name": "payments"}},
		"spec":     map[string]interface{}{"secretStoreRef": map[string]interface{}{"name": "remote"}}}
	if got := externalSecretFrom(external).ManagedBy; got != "Helm" {
		t.Fatalf("ExternalSecret managedBy %q, want Helm", got)
	}
}
