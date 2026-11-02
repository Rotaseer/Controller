package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/riseagain-digital/credential-rotation-readiness-poc/internal/model"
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
	handler.Handler().ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/", nil))
	if post.Code != http.StatusMethodNotAllowed {
		t.Fatalf("dashboard should be GET/HEAD only, got %d", post.Code)
	}
}
