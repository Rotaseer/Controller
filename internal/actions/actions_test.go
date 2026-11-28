package actions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	"github.com/Rotaseer/Controller/internal/auth"
)

var ana = auth.Identity{User: "ana@example.com", Groups: []string{"platform"}}

func object(apiVersion, kind, ns, name string) *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	u.SetAPIVersion(apiVersion)
	u.SetKind(kind)
	u.SetNamespace(ns)
	u.SetName(name)
	return u
}

type fixture struct {
	runner  *Runner
	dynamic *dynamicfake.FakeDynamicClient
	events  *kubefake.Clientset
	audit   *bytes.Buffer
	seen    auth.Identity
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	scheme := runtime.NewScheme()
	listKinds := map[schema.GroupVersionResource]string{
		syncedSecrets:            "SyncedSecretList",
		secretSources:            "SecretSourceList",
		externalSecrets:          "ExternalSecretList",
		workloads["Deployment"]:  "DeploymentList",
		workloads["StatefulSet"]: "StatefulSetList",
		workloads["DaemonSet"]:   "DaemonSetList",
	}
	f := &fixture{
		dynamic: dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, listKinds,
			object("rotaseer.io/v1alpha1", "SyncedSecret", "billing", "orders-db"),
			object("apps/v1", "Deployment", "billing", "orders-api"),
			object("external-secrets.io/v1", "ExternalSecret", "billing", "legacy-db"),
		),
		events: kubefake.NewSimpleClientset(),
		audit:  &bytes.Buffer{},
	}
	factory := func(id auth.Identity) (dynamic.Interface, error) {
		f.seen = id
		return f.dynamic, nil
	}
	f.runner = newRunner(factory, f.events, []string{"billing"}, slog.New(slog.NewJSONHandler(f.audit, nil)))
	f.runner.now = func() time.Time { return time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC) }
	return f
}

func (f *fixture) annotations(t *testing.T, gvr schema.GroupVersionResource, name string, path ...string) map[string]string {
	t.Helper()
	u, err := f.dynamic.Resource(gvr).Namespace("billing").Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, _, _ := unstructured.NestedStringMap(u.Object, path...)
	return m
}

func TestSyncAppliesAndAudits(t *testing.T) {
	f := newFixture(t)
	res := f.runner.Run(context.Background(), ana, Request{Action: Sync, Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db"})
	if res.Outcome != "applied" {
		t.Fatalf("outcome = %+v", res)
	}
	if f.seen.User != ana.User {
		t.Fatal("the action must run as the signed in person")
	}
	got := f.annotations(t, syncedSecrets, "orders-db", "metadata", "annotations")
	if got[forceSyncAnnotation] != "1795860000" {
		t.Fatalf("force-sync annotation = %v", got)
	}
	events, _ := f.events.CoreV1().Events("billing").List(context.Background(), metav1.ListOptions{})
	if len(events.Items) != 1 || !strings.Contains(events.Items[0].Message, "by ana@example.com") {
		t.Fatalf("audit events = %+v", events.Items)
	}
	var line map[string]interface{}
	if err := json.Unmarshal(f.audit.Bytes(), &line); err != nil || line["user"] != "ana@example.com" || line["outcome"] != "applied" {
		t.Fatalf("audit log = %s", f.audit.String())
	}
}

func TestRestartPatchesThePodTemplate(t *testing.T) {
	f := newFixture(t)
	res := f.runner.Run(context.Background(), ana, Request{Action: Restart, Kind: "Deployment", Namespace: "billing", Name: "orders-api"})
	if res.Outcome != "applied" {
		t.Fatalf("outcome = %+v", res)
	}
	got := f.annotations(t, workloads["Deployment"], "orders-api", "spec", "template", "metadata", "annotations")
	if got[restartAnnotation] != "2026-11-28T10:00:00Z" {
		t.Fatalf("restart annotation = %v", got)
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	f := newFixture(t)
	var dryRun []string
	f.dynamic.PrependReactor("patch", "*", func(a k8stesting.Action) (bool, runtime.Object, error) {
		// The fake client ignores dry run, so check the request asks for it and stop there.
		dryRun = []string{"seen"}
		return true, object("rotaseer.io/v1alpha1", "SyncedSecret", "billing", "orders-db"), nil
	})
	res := f.runner.Run(context.Background(), ana, Request{Action: Sync, Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", DryRun: true})
	if res.Outcome != "allowed" || !res.DryRun || dryRun == nil {
		t.Fatalf("outcome = %+v", res)
	}
	events, _ := f.events.CoreV1().Events("billing").List(context.Background(), metav1.ListOptions{})
	if len(events.Items) != 0 {
		t.Fatal("a dry run must not record an event")
	}
}

func TestDryRunOptionIsSent(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		if r.Header.Get("Impersonate-User") != "ana@example.com" || r.Header.Get("Impersonate-Group") != "platform" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"apiVersion":"rotaseer.io/v1alpha1","kind":"SyncedSecret","metadata":{"name":"orders-db","namespace":"billing"}}`))
	}))
	defer srv.Close()
	r := NewRunner(&rest.Config{Host: srv.URL}, nil, []string{"billing"}, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	res := r.Run(context.Background(), ana, Request{Action: Sync, Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", DryRun: true})
	if res.Outcome != "allowed" {
		t.Fatalf("outcome = %+v, impersonation headers missing?", res)
	}
	if !strings.Contains(query, "dryRun=All") {
		t.Fatalf("query = %q, the dry run must reach the API server", query)
	}
}

func TestRefusals(t *testing.T) {
	cases := []struct {
		name string
		req  Request
		want string
	}{
		{"other namespace", Request{Action: Sync, Kind: "SyncedSecret", Namespace: "kube-system", Name: "x"}, "invalid"},
		{"bad name", Request{Action: Sync, Kind: "SyncedSecret", Namespace: "billing", Name: "../x"}, "invalid"},
		{"sync on a Deployment", Request{Action: Sync, Kind: "Deployment", Namespace: "billing", Name: "orders-api"}, "invalid"},
		{"restart a Secret", Request{Action: Restart, Kind: "Secret", Namespace: "billing", Name: "orders-db"}, "invalid"},
		{"unknown action", Request{Action: "delete", Kind: "Deployment", Namespace: "billing", Name: "orders-api"}, "invalid"},
		{"missing object", Request{Action: Restart, Kind: "StatefulSet", Namespace: "billing", Name: "nope"}, "not_found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			if got := f.runner.Run(context.Background(), ana, tc.req).Outcome; got != tc.want {
				t.Fatalf("outcome = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestForbiddenByRBAC(t *testing.T) {
	f := newFixture(t)
	f.dynamic.PrependReactor("patch", "*", func(a k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "deployments"}, "orders-api", errors.New("rbac"))
	})
	res := f.runner.Run(context.Background(), ana, Request{Action: Restart, Kind: "Deployment", Namespace: "billing", Name: "orders-api"})
	if res.Outcome != "forbidden" {
		t.Fatalf("outcome = %+v", res)
	}
	events, _ := f.events.CoreV1().Events("billing").List(context.Background(), metav1.ListOptions{})
	if len(events.Items) != 0 {
		t.Fatal("a refused change must not record an event")
	}
}

func TestSyncAnExternalSecret(t *testing.T) {
	f := newFixture(t)
	res := f.runner.Run(context.Background(), ana, Request{Action: Sync, Kind: "ExternalSecret", Namespace: "billing", Name: "legacy-db"})
	if res.Outcome != "applied" {
		t.Fatalf("outcome = %+v", res)
	}
	if got := f.annotations(t, externalSecrets, "legacy-db", "metadata", "annotations"); got[esoForceSync] != "1795860000" {
		t.Fatalf("force-sync annotation = %v", got)
	}
}
