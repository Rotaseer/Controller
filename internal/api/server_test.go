package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Rotaseer/Controller/internal/actions"
	"github.com/Rotaseer/Controller/internal/analyzer"
	"github.com/Rotaseer/Controller/internal/auth"
	"github.com/Rotaseer/Controller/internal/model"
)

type staticReader struct{ snapshot model.Snapshot }

func (r staticReader) Snapshot() model.Snapshot { return r.snapshot }

func TestHealthAndReadOnlyRoutes(t *testing.T) {
	now := time.Now().UTC()
	server := NewServer(staticReader{snapshot: model.Snapshot{
		CollectedAt: now,
		Collection:  model.CollectionStatus{State: "healthy", LastAttemptAt: now, LastSuccessAt: &now, NamespaceCount: 1},
		ESO:         model.ESOCapability{State: "supported", GroupVersion: "external-secrets.io/v1", ExternalSecrets: true},
	}})

	request := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"healthy"`) {
		t.Fatalf("unexpected health response: %d %s", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("API response must not be cached")
	}

	post := httptest.NewRequest(http.MethodPost, "/api/v1/health", nil)
	postResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(postResponse, post)
	if postResponse.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected GET-only API, got %d", postResponse.Code)
	}
}

func TestExternalSecretRouteValidatesPathAndUsesSnapshotDTOs(t *testing.T) {
	now := time.Now().UTC()
	server := NewServer(staticReader{snapshot: model.Snapshot{
		CollectedAt:     now,
		ExternalSecrets: []model.ExternalSecret{{Namespace: "payments", Name: "db", TargetSecret: "db-auth", SyncState: "unknown"}},
		Dependencies:    []model.Dependency{{Namespace: "payments", ExternalSecretName: "db", TargetSecretName: "db-auth", Workloads: []model.WorkloadLink{}}},
	}})
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/externalsecrets/payments/db", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"targetSecret":"db-auth"`) {
		t.Fatalf("unexpected detail response: %d %s", response.Code, response.Body.String())
	}

	bad := httptest.NewRecorder()
	server.Handler().ServeHTTP(bad, httptest.NewRequest(http.MethodGet, "/api/v1/externalsecrets/bad_namespace/db", nil))
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("expected invalid path to return 400, got %d", bad.Code)
	}
}

func TestListFiltersAreBoundedAndValidated(t *testing.T) {
	now := time.Now().UTC()
	server := NewServer(staticReader{snapshot: model.Snapshot{CollectedAt: now}})
	for _, path := range []string{
		"/api/v1/findings?severity=everything",
		"/api/v1/externalsecrets?namespace=bad_namespace",
		"/api/v1/workloads?search=" + strings.Repeat("x", 101),
		"/api/v1/findings?limit=201",
		"/api/v1/workloads?offset=-1",
		"/api/v1/credentials?verdict=MAYBE",
		"/api/v1/credentials?namespace=Bad_NS",
		"/api/v1/credentials?limit=0",
		"/api/v1/externalsecrets?verdict=SAFE",
		"/api/v1/credentials?severity=high",
		"/api/v1/credentials/NOT-AN-ID",
		"/api/v1/credentials/short/plan",
	} {
		response := httptest.NewRecorder()
		server.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusBadRequest {
			t.Errorf("expected bounded query validation for %s, got %d", path, response.Code)
		}
	}
}

func TestDashboardServesAssetsAndFallsBackForClientRoutes(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("dashboard-shell"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "assets"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "assets", "app.js"), []byte("console.log('ok')"), 0o600); err != nil {
		t.Fatal(err)
	}
	handler := NewServer(staticReader{snapshot: model.Snapshot{}}, root).Handler()

	for _, testCase := range []struct {
		path string
		want string
	}{
		{path: "/", want: "dashboard-shell"},
		{path: "/findings", want: "dashboard-shell"},
		{path: "/assets/app.js", want: "console.log('ok')"},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, testCase.path, nil))
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), testCase.want) {
			t.Errorf("unexpected dashboard response for %s: %d %s", testCase.path, response.Code, response.Body.String())
		}
		if response.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("missing content security policy for %s", testCase.path)
		}
	}

	missingAsset := httptest.NewRecorder()
	handler.ServeHTTP(missingAsset, httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil))
	if missingAsset.Code != http.StatusNotFound {
		t.Fatalf("missing asset should return 404, got %d", missingAsset.Code)
	}
	post := httptest.NewRecorder()
	handler.ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/", nil))
	if post.Code != http.StatusMethodNotAllowed {
		t.Fatalf("dashboard should be GET/HEAD only, got %d", post.Code)
	}
}

func credentialSnapshot() model.Snapshot {
	now := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	credentials := analyzer.Credentials(analyzer.Inventory{
		Stores: []model.Store{{Kind: "ClusterSecretStore", Name: "aws-prod", SyncState: "healthy", Provider: "aws-secretsmanager", Region: "eu-west-1"}},
		ExternalSecrets: []model.ExternalSecret{
			{Namespace: "checkout", Name: "orders-db", TargetSecret: "orders-db", SyncState: "healthy",
				StoreReference: model.StoreReference{Kind: "ClusterSecretStore", Name: "aws-prod"},
				RemoteRefs:     []model.RemoteRef{{Source: "data", Key: "prod/orders-db"}}},
			{Namespace: "billing", Name: "orders-db", TargetSecret: "orders-db", SyncState: "healthy", RefreshPolicy: "CreatedOnce",
				StoreReference: model.StoreReference{Kind: "ClusterSecretStore", Name: "aws-prod"},
				RemoteRefs:     []model.RemoteRef{{Source: "data", Key: "prod/billing-api"}}},
		},
		Workloads: []model.Workload{{Kind: "Deployment", Namespace: "checkout", Name: "checkout-api",
			SecretReferences: []model.SecretReference{{SecretName: "orders-db", Mechanism: "environment"}}}},
	})
	return model.Snapshot{CollectedAt: now, Credentials: credentials}
}

func TestCredentialRoutes(t *testing.T) {
	snapshot := credentialSnapshot()
	handler := NewServer(staticReader{snapshot: snapshot}).Handler()
	get := func(path string) (int, map[string]interface{}) {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		var body map[string]interface{}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatalf("invalid JSON from %s: %v", path, err)
		}
		return response.Code, body
	}

	code, list := get("/api/v1/credentials")
	items, _ := list["items"].([]interface{})
	if code != http.StatusOK || len(items) != 2 || list["total"].(float64) != 2 {
		t.Fatalf("unexpected list: %d %v", code, list)
	}
	first := items[0].(map[string]interface{})
	if first["displayName"] != "prod/billing-api" || first["verdict"] != "BLOCKED" {
		t.Fatalf("the worst verdict must come first: %v", first)
	}

	for path, want := range map[string]int{
		"/api/v1/credentials?verdict=needs_steps":         1,
		"/api/v1/credentials?namespace=checkout":          1,
		"/api/v1/credentials?search=checkout-api":         1,
		"/api/v1/credentials?search=nothing-matches-this": 0,
		"/api/v1/credentials?limit=1&offset=1":            1,
	} {
		code, body := get(path)
		if code != http.StatusOK || int(body["count"].(float64)) != want {
			t.Errorf("%s: got %d items (status %d), want %d", path, int(body["count"].(float64)), code, want)
		}
	}

	var orders model.Credential
	for _, credential := range snapshot.Credentials {
		if credential.DisplayName == "prod/orders-db" {
			orders = credential
		}
	}
	code, detail := get("/api/v1/credentials/" + orders.ID)
	credential, _ := detail["credential"].(map[string]interface{})
	if code != http.StatusOK || credential["id"] != orders.ID || len(credential["bindings"].([]interface{})) != 1 {
		t.Fatalf("unexpected detail: %d %v", code, detail)
	}
	code, plan := get("/api/v1/credentials/" + orders.ID + "/plan")
	if code != http.StatusOK || plan["credentialId"] != orders.ID || plan["plan"].(map[string]interface{})["verdict"] != "NEEDS_STEPS" {
		t.Fatalf("unexpected plan: %d %v", code, plan)
	}
	code, all := get("/api/v1/credentials/details")
	full, _ := all["items"].([]interface{})
	if code != http.StatusOK || len(full) != 2 || all["total"].(float64) != 2 {
		t.Fatalf("unexpected details: %d %v", code, all)
	}
	firstID, secondID := full[0].(map[string]interface{})["id"].(string), full[1].(map[string]interface{})["id"].(string)
	if firstID >= secondID {
		t.Fatalf("details must be sorted by id: %s, %s", firstID, secondID)
	}
	for _, item := range full {
		if item.(map[string]interface{})["id"] == orders.ID && len(item.(map[string]interface{})["bindings"].([]interface{})) != 1 {
			t.Fatalf("details must carry the bindings: %v", item)
		}
	}
	if code, page := get("/api/v1/credentials/details?limit=1&offset=1"); code != http.StatusOK || page["count"].(float64) != 1 || page["items"].([]interface{})[0].(map[string]interface{})["id"] != secondID {
		t.Fatalf("details must page like the list: %d %v", code, page)
	}
	if code, _ := get("/api/v1/credentials/aaaaaaaaaaaaaaaa"); code != http.StatusNotFound {
		t.Fatalf("unknown id must return 404, got %d", code)
	}
}

func TestSettingsReportsMissingCapabilities(t *testing.T) {
	response := httptest.NewRecorder()
	NewServer(staticReader{snapshot: model.Snapshot{}}).Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil))
	var body struct {
		AWS          struct{ Connected bool }              `json:"aws"`
		EventsWatch  struct{ Enabled bool }                `json:"eventsWatch"`
		Verification struct{ Enabled bool }                `json:"verification"`
		Persistence  struct{ Mode, Path string }           `json:"persistence"`
		Permissions  struct{ SecretObjectsRequested bool } `json:"permissions"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.AWS.Connected || body.EventsWatch.Enabled || body.Verification.Enabled || body.Persistence.Mode != "memory" || body.Permissions.SecretObjectsRequested {
		t.Fatalf("settings must report what is not built: %s", response.Body.String())
	}
}

func TestSettingsReportsActionsMode(t *testing.T) {
	permissions := func(h http.Handler) (string, bool) {
		t.Helper()
		response := httptest.NewRecorder()
		h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil))
		var body struct {
			Permissions struct {
				Mode                   string
				MutationsEnabled       bool
				SecretObjectsRequested bool
			} `json:"permissions"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Permissions.SecretObjectsRequested {
			t.Fatal("the server never requests Secret objects")
		}
		return body.Permissions.Mode, body.Permissions.MutationsEnabled
	}
	if mode, on := permissions(NewServer(staticReader{}).Handler()); mode != "read-only" || on {
		t.Fatalf("without actions settings must say read-only, got %s %v", mode, on)
	}
	runner := fakeRunner{got: new(actions.Request), who: new(auth.Identity)}
	if mode, on := permissions(NewServer(staticReader{}).WithActions(fakeSessions{}, runner).Handler()); mode != "actions" || !on {
		t.Fatalf("with actions settings must say actions, got %s %v", mode, on)
	}
}

func TestCredentialRotationRoute(t *testing.T) {
	snapshot := credentialSnapshot()
	var orders model.Credential
	for _, credential := range snapshot.Credentials {
		if credential.DisplayName == "prod/orders-db" {
			orders = credential
		}
	}
	handler := NewServer(staticReader{snapshot: snapshot}).Handler()
	get := func(path string) (int, map[string]interface{}) {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		var body map[string]interface{}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatalf("invalid JSON from %s: %v", path, err)
		}
		return response.Code, body
	}

	code, body := get("/api/v1/credentials/" + orders.ID + "/rotation")
	if rotation, present := body["rotation"]; code != http.StatusOK || !present || rotation != nil || body["observedAt"] == nil {
		t.Fatalf("no rotation must be null: %d %v", code, body)
	}
	_, list := get("/api/v1/credentials")
	for _, item := range list["items"].([]interface{}) {
		if state, present := item.(map[string]interface{})["rotationState"]; !present || state != "" {
			t.Fatalf("rotationState must be empty without a rotation: %v", item)
		}
	}

	snapshot.Rotations = map[string]model.Rotation{orders.ID: {ID: "r1", CredentialID: orders.ID, State: "CONSUMERS_PENDING",
		Consumers: []model.ConsumerProof{{Workload: model.ObjectRef{Kind: "Deployment", Namespace: "checkout", Name: "checkout-api"}, Status: "pending_restart", Grade: "D"}}}}
	handler = NewServer(staticReader{snapshot: snapshot}).Handler()
	code, body = get("/api/v1/credentials/" + orders.ID + "/rotation")
	rotation, _ := body["rotation"].(map[string]interface{})
	if code != http.StatusOK || body["credentialId"] != orders.ID || rotation["state"] != "CONSUMERS_PENDING" || rotation["newVersion"] != "" {
		t.Fatalf("unexpected rotation: %d %v", code, body)
	}
	_, list = get("/api/v1/credentials?search=checkout-api")
	if item := list["items"].([]interface{})[0].(map[string]interface{}); item["rotationState"] != "CONSUMERS_PENDING" {
		t.Fatalf("list item must carry the rotation state: %v", item)
	}
	if code, _ := get("/api/v1/credentials/BAD/rotation"); code != http.StatusBadRequest {
		t.Fatalf("invalid id must return 400, got %d", code)
	}
}

func TestSettingsReportsLiveVerification(t *testing.T) {
	for state, want := range map[string][2]bool{"watching": {true, true}, "polling": {false, true}, "unavailable": {false, false}} {
		settings := Settings(model.Snapshot{Events: model.EventsStatus{State: state}})
		events := settings["eventsWatch"].(map[string]interface{})
		verification := settings["verification"].(map[string]interface{})
		if events["enabled"] != want[0] || verification["enabled"] != want[1] {
			t.Errorf("%s: events %v, verification %v", state, events["enabled"], verification["enabled"])
		}
		if want[1] && !strings.Contains(verification["message"].(string), "not called") {
			t.Errorf("%s: the message must say app checks are not called: %v", state, verification["message"])
		}
	}
}

func TestHeadlineReasonExplainsTheVerdict(t *testing.T) {
	wait := "SyncedSecrets wait up to their refresh interval. Force a sync to update the Secret now."
	blocker := "Secret legacy/api-token exists and is not managed by Rotaseer, so legacy/api-token cannot write it."
	cases := []struct {
		name string
		plan model.RotationPlan
		want string
	}{
		{"blocked skips the wait line", model.RotationPlan{Verdict: analyzer.VerdictBlocked, Reasons: []string{wait, blocker}}, blocker},
		{"unknown skips the wait line", model.RotationPlan{Verdict: analyzer.VerdictUnknown, Reasons: []string{wait, "Sync state of a/b is unknown."}}, "Sync state of a/b is unknown."},
		{"needs steps keeps the first", model.RotationPlan{Verdict: analyzer.VerdictNeedsSteps, Reasons: []string{wait}}, wait},
		{"only wait lines fall back to the first", model.RotationPlan{Verdict: analyzer.VerdictBlocked, Reasons: []string{wait}}, wait},
		{"no reasons", model.RotationPlan{Verdict: analyzer.VerdictBlocked}, ""},
	}
	for _, c := range cases {
		if got := headlineReason(c.plan); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
