package verify

import (
	"strings"
	"testing"
	"time"

	"github.com/Rotaseer/Controller/internal/model"
)

var (
	checkoutSS = model.ObjectRef{Kind: "SyncedSecret", Namespace: "checkout", Name: "orders-db"}
	billingSS  = model.ObjectRef{Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db"}
	checkoutWL = model.ObjectRef{Kind: "Deployment", Namespace: "checkout", Name: "checkout-api"}
	invoiceWL  = model.ObjectRef{Kind: "Deployment", Namespace: "billing", Name: "invoice-worker"}
)

func syncedBinding(ref model.ObjectRef, version string, syncedAt time.Time, previous string, workload model.ObjectRef) model.Binding {
	return model.Binding{
		ExternalSecret: ref, RefreshInterval: "1h", SyncState: "healthy", Rollout: "Manual",
		SyncedVersion: version, SyncedAt: &syncedAt, PreviousVersion: previous,
		Consumers: []model.Consumer{{Workload: workload, Mode: "env", ReloadHint: "none"}},
	}
}

func rotaseerCredential(bindings ...model.Binding) model.Credential {
	return model.Credential{
		ID: "abcdefghijklmnop", DisplayName: "prod/orders-db", Origin: model.OriginRotaseer,
		Key:      model.CredentialKey{Provider: "aws", Region: "eu-west-1", Location: "eu-west-1", Key: "prod/orders-db", StoreRef: "ClusterSecretSource/aws-prod"},
		Bindings: bindings,
	}
}

func TestSyncedUsesExactVersions(t *testing.T) {
	credential := rotaseerCredential(
		syncedBinding(checkoutSS, "v2", t0.Add(40*time.Second), "v1", checkoutWL),
		syncedBinding(billingSS, "v1", t0.Add(-7*24*time.Hour), "", invoiceWL),
	)
	consumers := map[model.ObjectRef]Observation{
		checkoutWL: {OldestReadyPodStart: ptr(t0.Add(90 * time.Second)), RolloutComplete: true, RestartedAt: ptr(t0.Add(41 * time.Second))},
		invoiceWL:  {OldestReadyPodStart: ptr(t0.Add(-7 * 24 * time.Hour)), RolloutComplete: true},
	}
	rotation := Synced(credential, consumers, 0, t0.Add(5*time.Minute))
	if rotation == nil {
		t.Fatal("a binding on a new version is a rotation")
	}
	if rotation.NewVersion != "v2" || rotation.OldVersion != "v1" || !rotation.T0.Equal(t0.Add(40*time.Second)) || rotation.State != "PENDING_SYNC" {
		t.Fatalf("unexpected rotation: new %s old %s t0 %s state %s", rotation.NewVersion, rotation.OldVersion, rotation.T0, rotation.State)
	}
	proofs := map[model.ObjectRef]model.BindingProof{}
	for _, proof := range rotation.Bindings {
		proofs[proof.ExternalSecret] = proof
	}
	if proofs[checkoutSS].Status != "updated" || proofs[checkoutSS].Version != "v2" || proofs[billingSS].Status != "pending_sync" || proofs[billingSS].Version != "v1" {
		t.Fatalf("unexpected binding proofs: %#v", rotation.Bindings)
	}
	grades := map[string]model.ConsumerProof{}
	for _, proof := range rotation.Consumers {
		grades[proof.Workload.Name] = proof
	}
	checkout, invoice := grades["checkout-api"], grades["invoice-worker"]
	if checkout.Grade != "B" || !strings.Contains(strings.Join(checkout.Evidence, " "), "Secret synced version v2") ||
		!strings.Contains(strings.Join(checkout.Evidence, " "), "Rotaseer restarted it at 2026-11-02T10:00:41Z") {
		t.Fatalf("unexpected checkout proof: %#v", checkout)
	}
	if invoice.Grade != "D" || invoice.Status != "pending_sync" || invoice.Evidence[0] != "billing/orders-db still holds version v1, not v2." {
		t.Fatalf("unexpected invoice proof: %#v", invoice)
	}
	if !strings.Contains(rotation.Summary, "to version v2") || !strings.Contains(rotation.Summary, "1 of 2 SyncedSecrets synced it") ||
		!strings.Contains(rotation.Summary, "Retiring version v1 is not recommended yet") {
		t.Fatalf("unexpected summary: %s", rotation.Summary)
	}
}

// A binding that synced last but has no version id must not decide the new
// version when another binding has one.
func TestSyncedNewVersionComesFromAVersionedBinding(t *testing.T) {
	credential := rotaseerCredential(
		syncedBinding(checkoutSS, "v3", t0, "v2", checkoutWL),
		syncedBinding(billingSS, "", t0.Add(time.Minute), "", invoiceWL),
	)
	rotation := Synced(credential, map[model.ObjectRef]Observation{}, 0, t0.Add(5*time.Minute))
	if rotation == nil {
		t.Fatal("a binding on a new version is a rotation")
	}
	if rotation.NewVersion != "v3" || !rotation.T0.Equal(t0) {
		t.Fatalf("want new version v3 at t0, got %q at %s", rotation.NewVersion, rotation.T0)
	}
	for _, proof := range rotation.Bindings {
		if proof.ExternalSecret == checkoutSS && proof.Status != "updated" {
			t.Fatalf("checkout holds the new version, got %#v", proof)
		}
		if proof.ExternalSecret == billingSS && proof.Status == "updated" {
			t.Fatalf("billing has no version id, it cannot be proven updated: %#v", proof)
		}
	}
}

// The controller stamps restarted-at with the change time in whole seconds,
// a moment before it records the sync time with more precision.
func TestSyncedCountsTheControllerRestartAcrossClockPrecision(t *testing.T) {
	syncedAt := t0.Add(40*time.Second + 600*time.Millisecond)
	credential := rotaseerCredential(syncedBinding(checkoutSS, "v2", syncedAt, "v1", checkoutWL))
	consumers := map[model.ObjectRef]Observation{
		checkoutWL: {OldestReadyPodStart: ptr(t0.Add(90 * time.Second)), RolloutComplete: true, RestartedAt: ptr(t0.Add(40 * time.Second))},
	}
	rotation := Synced(credential, consumers, 0, t0.Add(5*time.Minute))
	if rotation == nil || len(rotation.Consumers) != 1 {
		t.Fatalf("expected one consumer proof, got %#v", rotation)
	}
	if evidence := strings.Join(rotation.Consumers[0].Evidence, " "); !strings.Contains(evidence, "Rotaseer restarted it at") {
		t.Fatalf("the controller restart is missing from the evidence: %s", evidence)
	}
}

// Pod start times have whole seconds, so a pod the controller restarts in the
// same second as the sync must still count, through the rollout itself.
func TestSyncedAdoptsAControllerRestartInTheSameSecond(t *testing.T) {
	syncedAt := t0.Add(40*time.Second + 400*time.Millisecond)
	same := t0.Add(40 * time.Second)
	for _, tc := range []struct {
		name     string
		complete bool
		status   string
	}{
		{"rollout complete", true, "adopted"},
		{"rollout still running", false, "pending_restart"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			credential := rotaseerCredential(syncedBinding(checkoutSS, "v2", syncedAt, "v1", checkoutWL))
			consumers := map[model.ObjectRef]Observation{
				checkoutWL: {OldestReadyPodStart: ptr(same), RolloutComplete: tc.complete, RestartedAt: ptr(same)},
			}
			rotation := Synced(credential, consumers, 0, t0.Add(5*time.Minute))
			if rotation == nil || len(rotation.Consumers) != 1 {
				t.Fatalf("expected one consumer proof, got %#v", rotation)
			}
			if got := rotation.Consumers[0]; got.Status != tc.status {
				t.Fatalf("status %s, want %s: %v", got.Status, tc.status, got.Evidence)
			}
		})
	}
}

func TestSyncedRetireNeedsNoAccessData(t *testing.T) {
	credential := rotaseerCredential(
		syncedBinding(checkoutSS, "v2", t0.Add(40*time.Second), "v1", checkoutWL),
		syncedBinding(billingSS, "v2", t0.Add(70*time.Second), "v1", invoiceWL),
	)
	done := Observation{OldestReadyPodStart: ptr(t0.Add(3 * time.Minute)), RolloutComplete: true}
	consumers := map[model.ObjectRef]Observation{checkoutWL: done, invoiceWL: done}
	early := Synced(credential, consumers, time.Hour, t0.Add(30*time.Minute))
	if early.State != "VERIFIED" || early.Retire.Recommended || !strings.Contains(early.Retire.Blockers[0], "Soak time not reached") {
		t.Fatalf("unexpected early rotation: %s %#v", early.State, early.Retire)
	}
	late := Synced(credential, consumers, time.Hour, t0.Add(2*time.Hour))
	if late.State != "RETIRE_READY" || !late.Retire.Recommended || !strings.Contains(strings.Join(late.Retire.Notes, " "), "Old version access is not checked") {
		t.Fatalf("unexpected late rotation: %s %#v", late.State, late.Retire)
	}
}

func TestSyncedSeesNoRotationWithoutAChange(t *testing.T) {
	credential := rotaseerCredential(
		syncedBinding(checkoutSS, "v1", t0, "", checkoutWL),
		syncedBinding(billingSS, "v1", t0.Add(time.Second), "", invoiceWL),
	)
	if rotation := Synced(credential, nil, 0, t0.Add(time.Hour)); rotation != nil {
		t.Fatalf("a first sync is not a rotation: %#v", rotation)
	}
	if rotation := Synced(rotaseerCredential(model.Binding{ExternalSecret: checkoutSS}), nil, 0, t0); rotation != nil {
		t.Fatal("a binding that never synced has no rotation")
	}
}

func TestSyncedWithoutProviderVersions(t *testing.T) {
	updated := t0.Add(time.Minute)
	checkout := syncedBinding(checkoutSS, "", t0.Add(time.Minute), "", checkoutWL)
	checkout.LastUpdatedEvent = &updated
	billing := syncedBinding(billingSS, "", t0.Add(-3*time.Hour), "", invoiceWL)
	rotation := Synced(rotaseerCredential(checkout, billing), nil, 0, t0.Add(5*time.Minute))
	if rotation == nil || rotation.NewVersion != "" || !rotation.T0.Equal(t0.Add(time.Minute)) {
		t.Fatalf("an Updated Synced event marks a rotation without versions: %#v", rotation)
	}
	if rotation.Bindings[0].Status != "updated" || rotation.Bindings[1].Status != "pending_sync" {
		t.Fatalf("the binding outside the window is still pending: %#v", rotation.Bindings)
	}
	if !strings.Contains(strings.Join(rotation.Retire.Notes, " "), "This provider gave no version id") {
		t.Fatalf("missing note: %v", rotation.Retire.Notes)
	}
}
