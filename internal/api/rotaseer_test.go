package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Rotaseer/Controller/internal/analyzer"
	"github.com/Rotaseer/Controller/internal/model"
)

func rotaseerSnapshot() model.Snapshot {
	now := time.Date(2026, 11, 2, 10, 5, 0, 0, time.UTC)
	syncedAt := now.Add(-4 * time.Minute)
	ready := []model.Condition{{Type: "Ready", Status: "True", Reason: "Synced"}}
	snapshot := model.Snapshot{
		CollectedAt: now,
		Rotaseer:    model.RotaseerCapability{State: "supported", SecretSources: true, ClusterSecretSources: true, SyncedSecrets: true},
		Sources: []model.Source{
			{Kind: "ClusterSecretSource", Name: "aws-prod", Provider: "aws", Location: "eu-west-1", AuthMethod: "serviceAccount", SyncState: "healthy", Conditions: []model.Condition{{Type: "Ready", Status: "True", Reason: "Reachable"}}},
			{Kind: "SecretSource", Namespace: "ledger", Name: "kv", Provider: "azure", Location: "https://kv.vault.azure.net", SyncState: "failed", Conditions: []model.Condition{{Type: "Ready", Status: "False", Reason: "Unauthorized"}}},
		},
		SyncedSecrets: []model.SyncedSecret{
			{
				Namespace: "checkout", Name: "orders-db", TargetSecret: "orders-db", SourceRef: model.StoreReference{Kind: "ClusterSecretSource", Name: "aws-prod"},
				RefreshInterval: "1h", Rollout: "Auto", SyncState: "healthy", Conditions: ready, LastSyncTime: &syncedAt,
				RemoteRefs: []model.RemoteRef{
					{Source: "data", SecretKey: "password", Key: "prod/orders-db", Property: "password"},
					{Source: "data", SecretKey: "user", Key: "prod/orders-db", Property: "user"},
					{Source: "extract", Key: "prod/orders-extra"},
				},
				SyncedVersions: []model.SyncedVersion{{Key: "prod/orders-db", Version: "v2", SyncedAt: &syncedAt}},
				ManagedBy:      "Helm",
			},
			{
				Namespace: "ledger", Name: "signing", TargetSecret: "signing-key", SourceRef: model.StoreReference{Kind: "SecretSource", Namespace: "ledger", Name: "kv"},
				RefreshInterval: "1h", Rollout: "Manual", SyncState: "failed", Conditions: []model.Condition{{Type: "Ready", Status: "False", Reason: "Unauthorized"}},
				RemoteRefs: []model.RemoteRef{{Source: "data", SecretKey: "key", Key: "signing"}},
			},
		},
	}
	snapshot.Credentials = analyzer.Credentials(analyzer.Inventory{Sources: snapshot.Sources, SyncedSecrets: snapshot.SyncedSecrets})
	return snapshot
}

func getJSON(t *testing.T, handler http.Handler, path string) (int, map[string]interface{}) {
	t.Helper()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
	var body map[string]interface{}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON from %s: %v", path, err)
	}
	return response.Code, body
}

func TestSourcesRoute(t *testing.T) {
	handler := NewServer(staticReader{snapshot: rotaseerSnapshot()}).Handler()
	code, body := getJSON(t, handler, "/api/v1/sources")
	items, _ := body["items"].([]interface{})
	if code != http.StatusOK || len(items) != 2 {
		t.Fatalf("unexpected sources: %d %v", code, body)
	}
	aws := items[0].(map[string]interface{})
	if aws["provider"] != "aws" || aws["location"] != "eu-west-1" || aws["ready"] != "True" || aws["reason"] != "Reachable" || aws["syncedSecretCount"].(float64) != 1 {
		t.Fatalf("unexpected source row: %v", aws)
	}
	azure := items[1].(map[string]interface{})
	if azure["ready"] != "False" || azure["namespace"] != "ledger" || azure["syncedSecretCount"].(float64) != 1 {
		t.Fatalf("unexpected source row: %v", azure)
	}
	for path, want := range map[string]int{
		"/api/v1/sources?namespace=ledger": 1,
		"/api/v1/sources?search=azure":     1,
		"/api/v1/sources?search=nothing":   0,
	} {
		if _, body := getJSON(t, handler, path); int(body["count"].(float64)) != want {
			t.Errorf("%s: got %v, want %d", path, body["count"], want)
		}
	}
	if code, _ := getJSON(t, handler, "/api/v1/sources?namespace=Bad_Name"); code != http.StatusBadRequest {
		t.Fatalf("bad namespace must be rejected, got %d", code)
	}
}

func TestSecretsRoute(t *testing.T) {
	handler := NewServer(staticReader{snapshot: rotaseerSnapshot()}).Handler()
	code, body := getJSON(t, handler, "/api/v1/secrets")
	items, _ := body["items"].([]interface{})
	if code != http.StatusOK || len(items) != 2 {
		t.Fatalf("unexpected secrets: %d %v", code, body)
	}
	orders := items[0].(map[string]interface{})
	versions := orders["syncedVersions"].([]interface{})
	if orders["target"] != "orders-db" || orders["keyCount"].(float64) != 2 || orders["dataFromCount"].(float64) != 1 ||
		orders["rollout"] != "Auto" || orders["ready"] != "True" || orders["sourceProvider"] != "aws" ||
		len(orders["remoteKeys"].([]interface{})) != 2 || len(versions) != 1 || versions[0].(map[string]interface{})["version"] != "v2" || orders["lastSyncTime"] == nil {
		t.Fatalf("unexpected secret row: %v", orders)
	}
	if orders["managedBy"] != "Helm" {
		t.Fatalf("the secret row must say who manages it: %v", orders)
	}
	ledger := items[1].(map[string]interface{})
	if ledger["ready"] != "False" || ledger["reason"] != "Unauthorized" || len(ledger["syncedVersions"].([]interface{})) != 0 {
		t.Fatalf("unexpected secret row: %v", ledger)
	}
	if _, found := ledger["managedBy"]; found {
		t.Fatalf("an object no tool owns must not send managedBy: %v", ledger)
	}
	if _, body := getJSON(t, handler, "/api/v1/secrets?search=orders-extra"); int(body["count"].(float64)) != 1 {
		t.Fatalf("search must match remote keys: %v", body)
	}
}

func TestCredentialListHasOriginAndSettingsShowRotaseer(t *testing.T) {
	snapshot := rotaseerSnapshot()
	handler := NewServer(staticReader{snapshot: snapshot}).Handler()
	_, body := getJSON(t, handler, "/api/v1/credentials?search=rotaseer")
	items := body["items"].([]interface{})
	if len(items) != len(snapshot.Credentials) {
		t.Fatalf("search must match the origin: %v", body)
	}
	for _, item := range items {
		if item.(map[string]interface{})["origin"] != model.OriginRotaseer {
			t.Fatalf("missing origin: %v", item)
		}
	}
	_, settings := getJSON(t, handler, "/api/v1/settings")
	verification := settings["verification"].(map[string]interface{})
	capabilities := settings["capabilities"].(map[string]interface{})
	if verification["enabled"] != true || !strings.Contains(verification["message"].(string), "exact provider versions") || capabilities["syncedSecrets"] != true {
		t.Fatalf("unexpected settings: %v", settings)
	}
}
