package actions

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	k8stesting "k8s.io/client-go/testing"
)

const editedSynced = `apiVersion: rotaseer.io/v1alpha1
kind: SyncedSecret
metadata:
  name: orders-db
  namespace: billing
  resourceVersion: "1"
  uid: should-be-dropped
spec:
  sourceRef: {kind: SecretSource, name: aws}
  data:
    - secretKey: password
      remoteRef: {key: orders/db}
status:
  lastForceSync: "1"
`

// applyReactor answers server-side apply like the API server would for a
// field manager that owns everything: the result is the applied object.
type applyReactor struct {
	calls []k8stesting.PatchActionImpl
	sent  map[string]interface{}
	err   error
}

func (a *applyReactor) install(f *fixture) {
	f.dynamic.PrependReactor("patch", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		p := action.(k8stesting.PatchActionImpl)
		a.calls = append(a.calls, p)
		if a.err != nil {
			return true, nil, a.err
		}
		_ = json.Unmarshal(p.Patch, &a.sent)
		u := &unstructured.Unstructured{Object: map[string]interface{}{}}
		_ = json.Unmarshal(p.Patch, &u.Object)
		u.SetResourceVersion("2")
		return true, u, nil
	})
}

func TestApplyDryRunShowsTheDiff(t *testing.T) {
	f := newFixture(t)
	seeded := object("rotaseer.io/v1alpha1", "SyncedSecret", "billing", "orders-db")
	seeded.SetResourceVersion("41")
	if _, err := f.dynamic.Resource(syncedSecrets).Namespace("billing").Update(context.Background(), seeded, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	r := &applyReactor{}
	r.install(f)
	res := f.runner.Run(context.Background(), ana, Request{Action: Apply, Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", Manifest: editedSynced, DryRun: true})
	if res.Outcome != "allowed" || res.Change != "Edit SyncedSecret billing/orders-db" {
		t.Fatalf("result = %+v", res)
	}
	if !strings.Contains(res.Diff, "+       key: orders/db") {
		t.Fatalf("diff = %q", res.Diff)
	}
	if res.ResourceVersion != "41" {
		t.Fatalf("resource version = %q", res.ResourceVersion)
	}
	p := r.calls[0]
	if p.PatchType != types.ApplyPatchType || p.PatchOptions.FieldManager != fieldManager || p.PatchOptions.Force == nil || *p.PatchOptions.Force {
		t.Fatalf("patch = %s %+v, must be a non forced server-side apply", p.PatchType, p.PatchOptions)
	}
	if len(p.PatchOptions.DryRun) != 1 {
		t.Fatal("the check must be a server-side dry run")
	}
	meta := r.sent["metadata"].(map[string]interface{})
	if _, ok := r.sent["status"]; ok || meta["uid"] != nil || meta["resourceVersion"] != nil {
		t.Fatalf("status and server fields must be dropped, sent %v", r.sent)
	}
}

func TestApplyUsesTheCheckedVersion(t *testing.T) {
	f := newFixture(t)
	r := &applyReactor{}
	r.install(f)
	if res := f.runner.Run(context.Background(), ana, Request{Action: Apply, Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", Manifest: editedSynced}); res.Outcome != "invalid" {
		t.Fatalf("an apply without a dry run first = %+v", res)
	}
	res := f.runner.Run(context.Background(), ana, Request{Action: Apply, Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", Manifest: editedSynced, ResourceVersion: "41"})
	if res.Outcome != "applied" {
		t.Fatalf("result = %+v", res)
	}
	if meta := r.sent["metadata"].(map[string]interface{}); meta["resourceVersion"] != "41" {
		t.Fatalf("the apply must carry the checked version as a precondition, sent %v", meta)
	}
	events, _ := f.events.CoreV1().Events("billing").List(context.Background(), metav1.ListOptions{})
	if len(events.Items) != 1 || !strings.Contains(events.Items[0].Message, "Edit SyncedSecret billing/orders-db, by ana@example.com") {
		t.Fatalf("events = %+v", events.Items)
	}
}

func TestApplyCreate(t *testing.T) {
	f := newFixture(t)
	r := &applyReactor{}
	r.install(f)
	manifest := strings.ReplaceAll(editedSynced, "orders-db", "new-db")
	res := f.runner.Run(context.Background(), ana, Request{Action: Apply, Kind: "SyncedSecret", Namespace: "billing", Name: "new-db", Manifest: manifest, DryRun: true})
	if res.Outcome != "allowed" || res.ResourceVersion != newObject || !strings.HasPrefix(res.Change, "Create") || strings.Contains(res.Diff, "\n  ") {
		t.Fatalf("result = %+v", res)
	}
	if res := f.runner.Run(context.Background(), ana, Request{Action: Apply, Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", Manifest: editedSynced, ResourceVersion: newObject}); res.Outcome != "conflict" {
		t.Fatalf("creating over an object that appeared after the check = %+v", res)
	}
}

func TestApplyConflictShowsTheOwner(t *testing.T) {
	f := newFixture(t)
	r := &applyReactor{err: apierrors.NewConflict(schema.GroupResource{Group: "rotaseer.io", Resource: "syncedsecrets"}, "orders-db",
		errors409("conflict with \"argocd-controller\": .spec.data"))}
	r.install(f)
	res := f.runner.Run(context.Background(), ana, Request{Action: Apply, Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", Manifest: editedSynced, DryRun: true})
	if res.Outcome != "conflict" || !strings.Contains(res.Diff, "argocd-controller") {
		t.Fatalf("result = %+v", res)
	}
}

func TestApplyTakeOver(t *testing.T) {
	f := newFixture(t)
	r := &applyReactor{}
	r.install(f)
	res := f.runner.Run(context.Background(), ana, Request{Action: Apply, Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", Manifest: editedSynced, DryRun: true, TakeOver: true})
	if res.Outcome != "allowed" || !strings.Contains(res.Change, "taking over") {
		t.Fatalf("result = %+v", res)
	}
	if force := r.calls[0].PatchOptions.Force; force == nil || !*force {
		t.Fatal("take over must force the apply")
	}

	managed := object("rotaseer.io/v1alpha1", "SyncedSecret", "billing", "orders-db")
	managed.SetAnnotations(map[string]string{"argocd.argoproj.io/tracking-id": "payments:rotaseer.io/SyncedSecret:billing/orders-db"})
	if _, err := f.dynamic.Resource(syncedSecrets).Namespace("billing").Update(context.Background(), managed, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	res = f.runner.Run(context.Background(), ana, Request{Action: Apply, Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", Manifest: editedSynced, DryRun: true, TakeOver: true})
	if res.Outcome != "invalid" || len(r.calls) != 1 {
		t.Fatalf("take over of a GitOps object = %+v", res)
	}
	res = f.runner.Run(context.Background(), ana, Request{Action: Apply, Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", Manifest: editedSynced, ResourceVersion: "1"})
	if res.Outcome != "invalid" || len(r.calls) != 1 {
		t.Fatalf("a real apply on a GitOps object must be refused by the server, got %+v", res)
	}
	res = f.runner.Run(context.Background(), ana, Request{Action: Apply, Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", Manifest: editedSynced, DryRun: true})
	if res.Outcome != "allowed" || res.Managed != "Argo CD" {
		t.Fatalf("a dry run on a GitOps object must still show the diff, got %+v", res)
	}
}

func TestApplyUnchanged(t *testing.T) {
	f := newFixture(t)
	f.dynamic.PrependReactor("patch", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		return true, object("rotaseer.io/v1alpha1", "SyncedSecret", "billing", "orders-db"), nil
	})
	manifest := "apiVersion: rotaseer.io/v1alpha1\nkind: SyncedSecret\nmetadata: {name: orders-db}\nspec: {}\n"
	if res := f.runner.Run(context.Background(), ana, Request{Action: Apply, Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", Manifest: manifest, DryRun: true}); res.Outcome != "unchanged" {
		t.Fatalf("result = %+v", res)
	}
}

func TestApplyRefusals(t *testing.T) {
	cases := map[string]Request{
		"workload":       {Kind: "Deployment", Namespace: "billing", Name: "orders-api", Manifest: "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: orders-api}\nspec: {}"},
		"other ns":       {Kind: "SyncedSecret", Namespace: "kube-system", Name: "orders-db", Manifest: editedSynced},
		"name mismatch":  {Kind: "SyncedSecret", Namespace: "billing", Name: "other", Manifest: editedSynced},
		"ns mismatch":    {Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", Manifest: strings.Replace(editedSynced, "namespace: billing", "namespace: payments", 1)},
		"kind mismatch":  {Kind: "SecretSource", Namespace: "billing", Name: "orders-db", Manifest: editedSynced},
		"not yaml":       {Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", Manifest: "{"},
		"no spec":        {Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", Manifest: "apiVersion: rotaseer.io/v1alpha1\nkind: SyncedSecret\nmetadata: {name: orders-db}"},
		"bad labels":     {Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", Manifest: "apiVersion: rotaseer.io/v1alpha1\nkind: SyncedSecret\nmetadata: {name: orders-db, labels: {a: {b: c}}}\nspec: {}"},
		"empty manifest": {Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db"},
		"too large":      {Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", Manifest: strings.Repeat("a", MaxManifest+1)},
	}
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			r := &applyReactor{}
			r.install(f)
			req.Action, req.DryRun = Apply, true
			if res := f.runner.Run(context.Background(), ana, req); res.Outcome != "invalid" || len(r.calls) != 0 {
				t.Fatalf("result = %+v, calls = %d", res, len(r.calls))
			}
		})
	}
}

func TestGetShowsTheEditableView(t *testing.T) {
	f := newFixture(t)
	m := f.runner.Get(context.Background(), ana, "SyncedSecret", "billing", "orders-db")
	if m.Outcome != "allowed" || !strings.Contains(m.Manifest, "name: orders-db") || strings.Contains(m.Manifest, "status") {
		t.Fatalf("manifest = %+v", m)
	}
	if m := f.runner.Get(context.Background(), ana, "Secret", "billing", "orders-db"); m.Outcome != "invalid" {
		t.Fatalf("a Secret must never be readable here, got %+v", m)
	}
	if m := f.runner.Get(context.Background(), ana, "SyncedSecret", "billing", "nope"); m.Outcome != "not_found" {
		t.Fatalf("missing = %+v", m)
	}
}

func TestManagedBy(t *testing.T) {
	u := object("rotaseer.io/v1alpha1", "SyncedSecret", "billing", "a")
	u.SetAnnotations(map[string]string{"argocd.argoproj.io/tracking-id": "app:rotaseer.io/SyncedSecret:billing/a"})
	if managedBy(u) != "Argo CD" {
		t.Fatal("Argo CD annotation tracking must be detected")
	}
	u = object("rotaseer.io/v1alpha1", "SyncedSecret", "billing", "a")
	u.SetLabels(map[string]string{"app.kubernetes.io/instance": "payments"})
	if managedBy(u) != "Argo CD" {
		t.Fatal("Argo CD label tracking must be detected")
	}
	u.SetLabels(map[string]string{"app.kubernetes.io/instance": "payments", "app.kubernetes.io/managed-by": "Helm"})
	if managedBy(u) != "Helm" {
		t.Fatal("Helm must be detected")
	}
	u = object("rotaseer.io/v1alpha1", "SyncedSecret", "billing", "a")
	u.SetLabels(map[string]string{"app.kubernetes.io/instance": "payments", "app.kubernetes.io/managed-by": "platform"})
	u.SetAnnotations(map[string]string{"meta.helm.sh/release-name": "payments", "meta.helm.sh/release-namespace": "billing"})
	if managedBy(u) != "Helm" {
		t.Fatal("Helm must be detected from the release annotations when the label is overridden")
	}
	u = object("rotaseer.io/v1alpha1", "SyncedSecret", "billing", "a")
	u.SetLabels(map[string]string{"app.kubernetes.io/instance": "payments", "kustomize.toolkit.fluxcd.io/name": "payments"})
	if managedBy(u) != "Flux" {
		t.Fatal("Flux must win over the generic instance label")
	}
	if managedBy(object("rotaseer.io/v1alpha1", "SyncedSecret", "billing", "a")) != "" {
		t.Fatal("an object without tracking is not managed")
	}
}

func TestLineDiff(t *testing.T) {
	got := lineDiff("a\nb\nc\n", "a\nx\nc\n")
	if got != "  a\n- b\n+ x\n  c\n" {
		t.Fatalf("diff = %q", got)
	}
	if lineDiff("a\n", "a\n") != "" {
		t.Fatal("no change must give an empty diff")
	}
}

type errors409 string

func (e errors409) Error() string { return string(e) }

func TestCreateRaceIsAConflict(t *testing.T) {
	f := newFixture(t)
	f.dynamic.PrependReactor("create", "syncedsecrets", func(action k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewAlreadyExists(schema.GroupResource{Group: "rotaseer.io", Resource: "syncedsecrets"}, "new-db")
	})
	manifest := strings.ReplaceAll(editedSynced, "orders-db", "new-db")
	res := f.runner.Run(context.Background(), ana, Request{Action: Apply, Kind: "SyncedSecret", Namespace: "billing", Name: "new-db", Manifest: manifest, ResourceVersion: newObject})
	if res.Outcome != "conflict" {
		t.Fatalf("an object created after the check must be a conflict, not a merge, got %+v", res)
	}
}

func TestRealApplyWithoutChangeRecordsNothing(t *testing.T) {
	f := newFixture(t)
	f.dynamic.PrependReactor("patch", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		return true, object("rotaseer.io/v1alpha1", "SyncedSecret", "billing", "orders-db"), nil
	})
	manifest := "apiVersion: rotaseer.io/v1alpha1\nkind: SyncedSecret\nmetadata: {name: orders-db}\nspec: {}\n"
	res := f.runner.Run(context.Background(), ana, Request{Action: Apply, Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db", Manifest: manifest, ResourceVersion: "1"})
	events, _ := f.events.CoreV1().Events("billing").List(context.Background(), metav1.ListOptions{})
	if res.Outcome != "unchanged" || len(events.Items) != 0 {
		t.Fatalf("result = %+v, events = %d", res, len(events.Items))
	}
}
