// Command demo-fixture writes the public demo data. It builds the fictional
// Northwind Pay cluster as model inputs and runs the real grouping, plan and
// verifier code on it. No secret values exist anywhere in the scenario.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/riseagain-digital/rotaseer/internal/analyzer"
	"github.com/riseagain-digital/rotaseer/internal/api"
	"github.com/riseagain-digital/rotaseer/internal/model"
	"github.com/riseagain-digital/rotaseer/internal/verify"
)

func main() {
	out := flag.String("out", "frontend/src/demo/fixture.json", "path of the JSON file to write")
	flag.Parse()
	encoded, err := json.MarshalIndent(Build(), "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "could not encode the fixture:", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "could not create the output folder:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, append(encoded, '\n'), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "could not write the fixture:", err)
		os.Exit(1)
	}
	fmt.Println("wrote", *out)
}

type Fixture struct {
	Credentials []api.CredentialSummary     `json:"credentials"`
	Details     map[string]model.Credential `json:"details"`
	Settings    map[string]interface{}      `json:"settings"`
	Story       []StoryStep                 `json:"story"`
}

type StoryStep struct {
	ID           string          `json:"id"`
	Title        string          `json:"title"`
	Summary      string          `json:"summary"`
	At           time.Time       `json:"at"`
	CredentialID string          `json:"credentialId"`
	Rotation     *model.Rotation `json:"rotation"`
}

// All times are fixed. The frontend shifts them relative to the current time.
var (
	t0          = time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	collectedAt = t0.Add(-5 * time.Minute)
	lastWeek    = time.Date(2026, 10, 28, 8, 12, 0, 0, time.UTC)
)

const (
	newVersion = "7f3c9a2e-1b4d-4c8a-9e21-5d6f0a8b3c71"
	oldVersion = "2c81e5f0-9a3b-4d27-8c64-1e0f7b9d2a55"
	soak       = 24 * time.Hour
)

func at(t time.Time) *time.Time { return &t }

var (
	checkoutES = model.ObjectRef{Kind: "ExternalSecret", Namespace: "checkout", Name: "orders-db"}
	billingES  = model.ObjectRef{Kind: "ExternalSecret", Namespace: "billing", Name: "orders-db"}
	checkout   = model.ObjectRef{Kind: "Deployment", Namespace: "checkout", Name: "checkout-api"}
	invoice    = model.ObjectRef{Kind: "Deployment", Namespace: "billing", Name: "invoice-worker"}
)

// Inventory is the Northwind Pay cluster as the collector would see it.
func Inventory() analyzer.Inventory {
	awsProd := model.StoreReference{Kind: "ClusterSecretStore", Name: "aws-prod"}
	healthy := []model.Condition{{Type: "Ready", Status: "True", Reason: "SecretSynced"}}
	es := func(namespace, name, target, policy, interval, state string, refs ...model.RemoteRef) model.ExternalSecret {
		return model.ExternalSecret{
			Namespace: namespace, Name: name, TargetSecret: target, StoreReference: awsProd,
			RefreshPolicy: policy, RefreshInterval: interval, SyncState: state, Conditions: healthy,
			RefreshTime: at(collectedAt.Add(-20 * time.Minute)), RemoteRefs: refs,
		}
	}
	ordersRef := model.RemoteRef{Source: "data", SecretKey: "password", Key: "prod/orders-db", Property: "password"}
	failing := es("ledger", "ledger-signing-key", "ledger-signing-key", "Periodic", "1h", "failed",
		model.RemoteRef{Source: "data", SecretKey: "key", Key: "prod/ledger-signing-key"})
	failing.Conditions = []model.Condition{{Type: "Ready", Status: "False", Reason: "SecretSyncedError"}}

	return analyzer.Inventory{
		Stores: []model.Store{{Kind: "ClusterSecretStore", Name: "aws-prod", SyncState: "healthy", Provider: "aws-secretsmanager", Region: "eu-west-1", Conditions: healthy}},
		ClusterExternalSecrets: []model.ClusterExternalSecret{
			{Name: "orders-db", ExternalSecretName: "orders-db", ProvisionedNamespaces: []string{"billing", "checkout"}},
		},
		ExternalSecrets: []model.ExternalSecret{
			es("billing", "orders-db", "orders-db", "Periodic", "1h", "healthy", ordersRef),
			es("checkout", "orders-db", "orders-db", "Periodic", "1h", "healthy", ordersRef),
			failing,
			es("reporting", "reports-readonly-db", "reports-readonly-db", "Periodic", "1h", "healthy",
				model.RemoteRef{Source: "data", SecretKey: "password", Key: "prod/reports-readonly-db", Property: "password"}),
			es("fraud", "fraud-model-keys", "fraud-model-keys", "Periodic", "30m", "healthy",
				model.RemoteRef{Source: "find", Key: "find:path=prod/fraud/"}),
		},
		Workloads: []model.Workload{
			{
				Kind: "Deployment", Namespace: "checkout", Name: "checkout-api",
				SecretReferences: []model.SecretReference{{SecretName: "orders-db", Mechanism: "environment", ContainerName: "api"}},
				ReloaderAuto:     true, VerifyURL: "http://checkout-api.checkout.svc:8080/healthz/db",
				LastObservedPodStart: at(lastWeek), OldestReadyPodStart: at(lastWeek), RolloutComplete: true,
			},
			{
				Kind: "Deployment", Namespace: "billing", Name: "invoice-worker",
				SecretReferences:     []model.SecretReference{{SecretName: "orders-db", Mechanism: "secret-volume", VolumeName: "db-password", SubPath: true}},
				LastObservedPodStart: at(lastWeek), OldestReadyPodStart: at(lastWeek), RolloutComplete: true,
			},
			{
				Kind: "Deployment", Namespace: "ledger", Name: "ledger-api",
				SecretReferences:     []model.SecretReference{{SecretName: "ledger-signing-key", Mechanism: "secret-volume", VolumeName: "signing-key"}},
				LastObservedPodStart: at(lastWeek), OldestReadyPodStart: at(lastWeek), RolloutComplete: true,
			},
			{
				Kind: "CronJob", Namespace: "reporting", Name: "nightly-export",
				SecretReferences: []model.SecretReference{{SecretName: "reports-readonly-db", Mechanism: "environment", ContainerName: "export"}},
			},
			{
				Kind: "Deployment", Namespace: "fraud", Name: "scoring-api",
				SecretReferences:     []model.SecretReference{{SecretName: "fraud-model-keys", Mechanism: "environment-from", ContainerName: "scoring"}},
				LastObservedPodStart: at(lastWeek), OldestReadyPodStart: at(lastWeek), RolloutComplete: true,
			},
		},
	}
}

func snapshot(credentials []model.Credential) model.Snapshot {
	namespaces := []string{"billing", "checkout", "fraud", "ledger", "reporting"}
	return model.Snapshot{
		CollectedAt: collectedAt,
		Collection:  model.CollectionStatus{State: "healthy", LastAttemptAt: collectedAt, LastSuccessAt: at(collectedAt), NamespaceCount: len(namespaces), Namespaces: namespaces},
		ESO: model.ESOCapability{
			State: "supported", GroupVersion: "external-secrets.io/v1", ExternalSecrets: true, SecretStores: true,
			ClusterSecretStores: true, ClusterExternalSecrets: true, PushSecrets: true,
		},
		Events:      model.EventsStatus{State: "watching", Tracked: 3},
		Credentials: credentials,
	}
}

// Build runs the real code on the scenario and returns the fixture.
func Build() Fixture {
	credentials := analyzer.Credentials(Inventory())
	fixture := Fixture{
		Credentials: api.SortedSummaries(credentials, nil),
		Details:     map[string]model.Credential{},
		Settings:    api.Settings(snapshot(credentials)),
	}
	var orders model.Credential
	for _, credential := range credentials {
		fixture.Details[credential.ID] = credential
		if credential.DisplayName == "prod/orders-db" {
			orders = credential
		}
	}

	evaluate := func(now time.Time, updated map[model.ObjectRef]time.Time, consumers map[model.ObjectRef]verify.Observation) *model.Rotation {
		rotation := verify.Evaluate(verify.Input{
			Credential: orders, T0: t0, NewVersion: newVersion, OldVersion: oldVersion,
			Updated: updated, Consumers: consumers,
			OldVersionLastAccessed: at(time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)),
			Soak:                   soak, Now: now,
		})
		return &rotation
	}
	before := verify.Observation{OldestReadyPodStart: at(lastWeek), NewestPodStart: at(lastWeek), RolloutComplete: true}
	checkoutDone := verify.Observation{
		OldestReadyPodStart: at(t0.Add(2*time.Minute + 10*time.Second)), RolloutComplete: true,
		LastReloadedAt: at(t0.Add(time.Minute + 20*time.Second)),
		VerifyStatus:   200, VerifyCheckedAt: at(t0.Add(3*time.Minute + 30*time.Second)),
		ObservedAt: t0.Add(4 * time.Minute),
	}
	invoiceStale := before
	invoiceStale.ObservedAt = t0.Add(5 * time.Minute)
	invoiceDone := verify.Observation{
		OldestReadyPodStart: at(t0.Add(8*time.Minute + 20*time.Second)), RolloutComplete: true,
		ObservedAt: t0.Add(9 * time.Minute),
	}
	synced := map[model.ObjectRef]time.Time{checkoutES: t0.Add(time.Minute), billingES: t0.Add(2 * time.Minute)}

	fixture.Story = []StoryStep{
		{
			ID: "plan", Title: "Can I rotate now?", At: collectedAt, CredentialID: orders.ID,
			Summary: "The plan says it needs steps. Force-sync the ClusterExternalSecret that owns both ExternalSecrets, restart invoice-worker, check that Reloader restarts checkout-api or restart it yourself, then verify. " + orders.Plan.MaxStaleWindow + ".",
		},
		{
			ID: "execute", Title: "A human rotates the value", At: t0, CredentialID: orders.ID,
			Summary:  "An operator runs put-secret-value. Rotaseer sees a new current version and starts tracking.",
			Rotation: evaluate(t0.Add(30*time.Second), map[model.ObjectRef]time.Time{}, map[model.ObjectRef]verify.Observation{checkout: before, invoice: before}),
		},
		{
			ID: "verify", Title: "Rotaseer checks every consumer", At: t0.Add(5 * time.Minute), CredentialID: orders.ID,
			Summary:  "checkout-api restarted through Reloader and its verify URL returned 200, so it gets grade A. invoice-worker still runs pods from before the update.",
			Rotation: evaluate(t0.Add(5*time.Minute), synced, map[model.ObjectRef]verify.Observation{checkout: checkoutDone, invoice: invoiceStale}),
		},
		{
			ID: "restart", Title: "The operator restarts invoice-worker", At: t0.Add(10 * time.Minute), CredentialID: orders.ID,
			Summary:  "The rollout finished and every new pod started after the update, so invoice-worker gets grade B.",
			Rotation: evaluate(t0.Add(10*time.Minute), synced, map[model.ObjectRef]verify.Observation{checkout: checkoutDone, invoice: invoiceDone}),
		},
		{
			ID: "retire", Title: "Retire the old version", At: t0.Add(24*time.Hour + 15*time.Minute), CredentialID: orders.ID,
			Summary:  "The soak time has passed and the old version shows no access after the adoption day, so Rotaseer recommends retiring it.",
			Rotation: evaluate(t0.Add(24*time.Hour+15*time.Minute), synced, map[model.ObjectRef]verify.Observation{checkout: checkoutDone, invoice: invoiceDone}),
		},
	}
	return fixture
}
