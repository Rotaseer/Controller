package discovery

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestExternalSecretProjectionExcludesRawTemplateAndConditionMessage(t *testing.T) {
	const sensitiveMarker = "must-not-be-serialized-inline-secret"
	object := map[string]interface{}{
		"apiVersion": "external-secrets.io/v1",
		"kind":       "ExternalSecret",
		"metadata":   map[string]interface{}{"name": "backend", "namespace": "payments"},
		"spec": map[string]interface{}{
			"secretStoreRef":  map[string]interface{}{"name": "remote"},
			"refreshPolicy":   "Periodic",
			"refreshInterval": "1h",
			"target":          map[string]interface{}{"template": map[string]interface{}{"data": map[string]interface{}{"token": sensitiveMarker}}},
		},
		"status": map[string]interface{}{
			"conditions": []interface{}{map[string]interface{}{"type": "Ready", "status": "False", "reason": "ProviderError", "message": sensitiveMarker}},
		},
	}
	projected := externalSecretFrom(object)
	encoded, err := json.Marshal(projected)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), sensitiveMarker) {
		t.Fatal("raw ExternalSecret fields were copied into the normalized DTO")
	}
	if projected.SyncState != "failed" || projected.TargetSecret != "backend" || projected.StoreReference.Kind != "SecretStore" {
		t.Fatalf("unexpected normalized object: %#v", projected)
	}
}
