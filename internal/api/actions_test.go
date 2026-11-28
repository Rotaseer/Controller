package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Rotaseer/Controller/internal/actions"
	"github.com/Rotaseer/Controller/internal/auth"
	"github.com/Rotaseer/Controller/internal/model"
)

type fakeSessions struct{ signedIn bool }

func (fakeSessions) Login(w http.ResponseWriter, _ *http.Request)    { w.WriteHeader(http.StatusFound) }
func (fakeSessions) Callback(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusFound) }
func (fakeSessions) Logout(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (fakeSessions) CallbackPath() string { return "/auth/callback" }
func (f fakeSessions) Session(*http.Request) (auth.Identity, string, bool) {
	return auth.Identity{User: "ana@example.com"}, "csrf-1", f.signedIn
}
func (f fakeSessions) Verify(r *http.Request) (auth.Identity, bool) {
	return auth.Identity{User: "ana@example.com"}, f.signedIn && r.Header.Get(auth.CSRFHeader) == "csrf-1"
}

type fakeRunner struct {
	got     *actions.Request
	who     *auth.Identity
	outcome string
}

func (f fakeRunner) Run(_ context.Context, id auth.Identity, req actions.Request) actions.Result {
	*f.got, *f.who = req, id
	return actions.Result{Outcome: f.outcome, DryRun: req.DryRun}
}

func (f fakeRunner) Get(_ context.Context, id auth.Identity, kind, namespace, name string) actions.Manifest {
	*f.who = id
	*f.got = actions.Request{Kind: kind, Namespace: namespace, Name: name}
	return actions.Manifest{Outcome: f.outcome, Manifest: "kind: " + kind}
}

func call(t *testing.T, h http.Handler, method, path, body string, csrf bool) (*httptest.ResponseRecorder, map[string]interface{}) {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if csrf {
		r.Header.Set(auth.CSRFHeader, "csrf-1")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	var out map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestActionsOffByDefault(t *testing.T) {
	h := NewServer(staticReader{snapshot: model.Snapshot{}}).Handler()
	if _, out := call(t, h, http.MethodGet, "/api/v1/me", "", false); out["actions"] != false {
		t.Fatalf("me = %v", out)
	}
	rec, _ := call(t, h, http.MethodPost, "/api/v1/actions", `{"action":"sync"}`, true)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST without --actions = %d", rec.Code)
	}
	if rec, _ := call(t, h, http.MethodGet, "/auth/login", "", false); rec.Code == http.StatusFound {
		t.Fatal("login must not exist without --actions")
	}
}

func TestActionNeedsSessionAndCSRF(t *testing.T) {
	var got actions.Request
	var who auth.Identity
	runner := fakeRunner{got: &got, who: &who, outcome: "applied"}

	signedOut := NewServer(staticReader{}).WithActions(fakeSessions{}, runner).Handler()
	if rec, _ := call(t, signedOut, http.MethodPost, "/api/v1/actions", `{}`, true); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed out = %d", rec.Code)
	}

	h := NewServer(staticReader{}).WithActions(fakeSessions{signedIn: true}, runner).Handler()
	if _, out := call(t, h, http.MethodGet, "/api/v1/me", "", false); out["user"] != "ana@example.com" || out["csrf"] != "csrf-1" {
		t.Fatalf("me = %v", out)
	}
	if rec, _ := call(t, h, http.MethodPost, "/api/v1/actions", `{"action":"sync"}`, false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no CSRF header = %d", rec.Code)
	}
	if rec, _ := call(t, h, http.MethodPost, "/api/v1/actions", `{"action":"sync","extra":1}`, true); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field = %d", rec.Code)
	}
	body := `{"action":"restart","kind":"Deployment","namespace":"billing","name":"orders-api","dryRun":true}`
	rec, out := call(t, h, http.MethodPost, "/api/v1/actions", body, true)
	if rec.Code != http.StatusOK || out["outcome"] != "applied" {
		t.Fatalf("action = %d %v", rec.Code, out)
	}
	if got.Name != "orders-api" || !got.DryRun || who.User != "ana@example.com" {
		t.Fatalf("runner got %+v as %+v", got, who)
	}
}

func TestActionOutcomeStatus(t *testing.T) {
	for outcome, want := range map[string]int{"forbidden": 403, "not_found": 404, "invalid": 400, "failed": 502, "conflict": 409, "unchanged": 200, "weird": 502} {
		var got actions.Request
		var who auth.Identity
		h := NewServer(staticReader{}).WithActions(fakeSessions{signedIn: true}, fakeRunner{got: &got, who: &who, outcome: outcome}).Handler()
		if rec, _ := call(t, h, http.MethodPost, "/api/v1/actions", `{"action":"sync"}`, true); rec.Code != want {
			t.Errorf("%s = %d, want %d", outcome, rec.Code, want)
		}
	}
}

func TestManifestNeedsSession(t *testing.T) {
	var got actions.Request
	var who auth.Identity
	runner := fakeRunner{got: &got, who: &who, outcome: "allowed"}
	signedOut := NewServer(staticReader{}).WithActions(fakeSessions{}, runner).Handler()
	if rec, _ := call(t, signedOut, http.MethodGet, "/api/v1/manifest?kind=SyncedSecret&namespace=billing&name=a", "", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed out = %d", rec.Code)
	}
	h := NewServer(staticReader{}).WithActions(fakeSessions{signedIn: true}, runner).Handler()
	rec, out := call(t, h, http.MethodGet, "/api/v1/manifest?kind=SyncedSecret&namespace=billing&name=a", "", false)
	if rec.Code != http.StatusOK || out["manifest"] != "kind: SyncedSecret" || got.Name != "a" || who.User != "ana@example.com" {
		t.Fatalf("manifest = %d %v %+v", rec.Code, out, got)
	}
}
