// Command demo-fixture writes the public demo data. It builds the fictional
// Northwind Pay cluster as model inputs and runs the real grouping, plan,
// verifier, encryption and convert code on it. Every value in it is fake.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Rotaseer/Controller/internal/analyzer"
	"github.com/Rotaseer/Controller/internal/api"
	"github.com/Rotaseer/Controller/internal/model"
	"github.com/Rotaseer/Controller/internal/verify"
	"github.com/Rotaseer/Controller/pkg/convert"
	"github.com/Rotaseer/Controller/pkg/crypt"
)

func main() {
	out := flag.String("out", "../UI/src/demo/fixture.json", "path of the JSON file to write")
	flag.Parse()
	fixture, err := Build()
	if err != nil {
		fmt.Fprintln(os.Stderr, "could not build the fixture:", err)
		os.Exit(1)
	}
	encoded, err := json.MarshalIndent(fixture, "", "  ")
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
	Sources     []api.SourceSummary         `json:"sources"`
	Secrets     []api.SecretSummary         `json:"secrets"`
	Settings    map[string]interface{}      `json:"settings"`
	Story       []StoryStep                 `json:"story"`
	CLI         CLIDemo                     `json:"cli"`
}

type StoryStep struct {
	ID           string          `json:"id"`
	Title        string          `json:"title"`
	Summary      string          `json:"summary"`
	At           time.Time       `json:"at"`
	CredentialID string          `json:"credentialId"`
	Command      string          `json:"command,omitempty"` // what the human ran in this step
	Rotation     *model.Rotation `json:"rotation"`
	// Secrets are the orders-db SyncedSecrets as the list shows them at this step.
	Secrets []api.SecretSummary `json:"secrets"`
}

// CLIDemo is a real encrypt, decrypt and convert run on demo files.
type CLIDemo struct {
	Identity       string      `json:"identity"` // public demo key, never use it for real data
	Recipient      string      `json:"recipient"`
	File           string      `json:"file"`
	Plain          string      `json:"plain"`
	EncryptCommand string      `json:"encryptCommand"`
	Encrypted      string      `json:"encrypted"`
	DecryptCommand string      `json:"decryptCommand"`
	Decrypted      string      `json:"decrypted"`
	Convert        ConvertDemo `json:"convert"`
}

type ConvertDemo struct {
	Command string   `json:"command"`
	Input   string   `json:"input"`
	Output  string   `json:"output"`
	Issues  []string `json:"issues"`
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

	// The demo age key is public and protects nothing.
	demoIdentity  = "AGE-SECRET-KEY-1RLPHWFNQ763RCDPDMWX3RGHYGDHVE7HX4ED2845H6YXNNGW857XQLU5JPS"
	demoRecipient = "age1526egcxhzkz6ejdtf8yq4ws0jmydvkayv0j97lq70c0vj3ndqfmsdmxy3u"
)

func at(t time.Time) *time.Time { return &t }

var (
	checkoutSS = model.ObjectRef{Kind: "SyncedSecret", Namespace: "checkout", Name: "orders-db"}
	billingSS  = model.ObjectRef{Kind: "SyncedSecret", Namespace: "billing", Name: "orders-db"}
	checkout   = model.ObjectRef{Kind: "Deployment", Namespace: "checkout", Name: "checkout-api"}
	invoice    = model.ObjectRef{Kind: "Deployment", Namespace: "billing", Name: "invoice-worker"}
)

var namespaces = []string{"analytics", "billing", "checkout", "fraud", "ledger", "legacy", "notifications", "payments", "reporting"}

// ordersState is where the two orders-db SyncedSecrets are in the story.
type ordersState struct {
	checkoutVersion, billingVersion string
	checkoutSyncedAt, billingSynced time.Time
}

var beforeRotation = ordersState{oldVersion, oldVersion, lastWeek, lastWeek}

func condition(status, reason string) []model.Condition {
	return []model.Condition{{Type: "Ready", Status: status, Reason: reason}}
}

// Inventory is the Northwind Pay cluster as the collector would see it.
func Inventory(orders ordersState) analyzer.Inventory {
	reachable := condition("True", "Reachable")
	synced := condition("True", "Synced")
	awsProd := model.StoreReference{Kind: "ClusterSecretSource", Name: "aws-prod"}
	vault := model.StoreReference{Kind: "ClusterSecretSource", Name: "vault-platform"}
	gcp := model.StoreReference{Kind: "ClusterSecretSource", Name: "gcp-analytics"}
	ss := func(namespace, name, rollout string, source model.StoreReference, refs []model.RemoteRef, versions ...model.SyncedVersion) model.SyncedSecret {
		lastSync := collectedAt.Add(-20 * time.Minute)
		return model.SyncedSecret{
			Namespace: namespace, Name: name, TargetSecret: name, SourceRef: source, RefreshInterval: "1h", Rollout: rollout,
			RemoteRefs: refs, SyncState: "healthy", Conditions: synced, SyncedVersions: versions,
			LastSyncTime: &lastSync, LastChangeTime: at(lastWeek), Generation: 1, ObservedGeneration: 1,
		}
	}
	version := func(key, id string, syncedAt time.Time) model.SyncedVersion {
		return model.SyncedVersion{Key: key, Version: id, SyncedAt: at(syncedAt)}
	}
	data := func(secretKey, key, property string) []model.RemoteRef {
		return []model.RemoteRef{{Source: "data", SecretKey: secretKey, Key: key, Property: property}}
	}

	checkoutOrders := ss("checkout", "orders-db", "Auto", awsProd, data("password", "prod/orders-db", "password"),
		version("prod/orders-db", orders.checkoutVersion, orders.checkoutSyncedAt))
	billingOrders := ss("billing", "orders-db", "Manual", awsProd, data("password", "prod/orders-db", "password"),
		version("prod/orders-db", orders.billingVersion, orders.billingSynced))
	for _, item := range []*model.SyncedSecret{&checkoutOrders, &billingOrders} {
		if changed := item.SyncedVersions[0].SyncedAt; changed.After(*item.LastChangeTime) {
			item.LastChangeTime, item.LastSyncTime = changed, changed
		}
	}
	ledger := ss("ledger", "ledger-signing-key", "Manual", model.StoreReference{Kind: "SecretSource", Namespace: "ledger", Name: "ledger-keyvault"},
		data("key", "ledger-signing-key", ""), version("ledger-signing-key", "0b6c2f1e9d4a4e7f8a3c5d2b1e0f9a87", lastWeek))
	ledger.SyncState, ledger.Conditions = "failed", condition("False", "Unauthorized")
	stripe := ss("payments", "stripe-api-key", "Auto", awsProd,
		[]model.RemoteRef{{Source: "data", SecretKey: "api-key", Key: "prod/stripe-api-key", Version: "5d0e8b1a-3f6c-4a92-b7e4-0c1d2a3b4c5d"}},
		version("prod/stripe-api-key", "5d0e8b1a-3f6c-4a92-b7e4-0c1d2a3b4c5d", lastWeek))
	// Argo CD owns this one, so the demo shows the GitOps banner on it.
	stripe.ManagedBy = "Argo CD"
	fraud := ss("fraud", "fraud-model-keys", "Auto", vault, []model.RemoteRef{{Source: "extract", Key: "fraud/model-keys"}},
		version("fraud/model-keys", "4", lastWeek))
	smtp := ss("notifications", "smtp-relay", "Manual", vault, data("password", "notifications/smtp", "password"),
		version("notifications/smtp", "9", lastWeek))
	reports := ss("reporting", "reports-readonly-db", "Manual", gcp, data("password", "reports-readonly-db", ""),
		version("reports-readonly-db", "7", lastWeek))
	warehouse := ss("analytics", "warehouse-loader", "Manual", gcp, data("key.json", "warehouse-loader-sa", ""))
	warehouse.SyncState, warehouse.Conditions, warehouse.LastSyncTime, warehouse.LastChangeTime = "unknown", []model.Condition{}, nil, nil
	warehouse.ObservedGeneration = 0

	legacyStore := model.StoreReference{Kind: "ClusterSecretStore", Name: "aws-legacy"}
	deployment := func(namespace, name string, references ...model.SecretReference) model.Workload {
		return model.Workload{Kind: "Deployment", Namespace: namespace, Name: name, SecretReferences: references,
			LastObservedPodStart: at(lastWeek), OldestReadyPodStart: at(lastWeek), RolloutComplete: true, Pods: pods(name, 2)}
	}
	env := func(secret, container string) model.SecretReference {
		return model.SecretReference{SecretName: secret, Mechanism: "environment", ContainerName: container}
	}
	checkoutAPI := deployment("checkout", "checkout-api", env("orders-db", "api"))
	checkoutAPI.VerifyURL = "http://checkout-api.checkout.svc:8080/healthz/db"
	mailer := deployment("notifications", "mailer", model.SecretReference{SecretName: "smtp-relay", Mechanism: "secret-volume", VolumeName: "smtp"})
	mailer.ReloadHint = "hot"
	mailer.Pods = mailer.Pods[:1]
	checkoutAPI.Pods = pods("checkout-api", 3)
	ledgerAPI := deployment("ledger", "ledger-api", model.SecretReference{SecretName: "ledger-signing-key", Mechanism: "secret-volume", VolumeName: "signing-key"})
	ledgerAPI.Pods[1].Restarts = 4
	warehouseLoader := deployment("analytics", "warehouse-loader", model.SecretReference{SecretName: "warehouse-loader", Mechanism: "secret-volume", VolumeName: "sa"})
	warehouseLoader.Pods = []model.Pod{{Name: "warehouse-loader-6f4c8d9b7-q2xkp", Phase: "Pending", Reason: "ContainerCreating"}}
	warehouseLoader.OldestReadyPodStart, warehouseLoader.RolloutComplete = nil, false

	return analyzer.Inventory{
		Sources: []model.Source{
			{Kind: "ClusterSecretSource", Name: "aws-prod", Provider: "aws", Location: "eu-west-1", AuthMethod: "serviceAccount", SyncState: "healthy", Conditions: reachable},
			{Kind: "ClusterSecretSource", Name: "gcp-analytics", Provider: "gcp", Location: "northwind-analytics", AuthMethod: "workloadIdentity", SyncState: "healthy", Conditions: reachable},
			{Kind: "ClusterSecretSource", Name: "vault-platform", Provider: "vault", Location: "https://vault.northwind.internal:8200", Mount: "secret", AuthMethod: "kubernetes", SyncState: "healthy", Conditions: reachable},
			{Kind: "SecretSource", Namespace: "ledger", Name: "ledger-keyvault", Provider: "azure", Location: "https://northwind-ledger.vault.azure.net", AuthMethod: "workloadIdentity", SyncState: "failed", Conditions: condition("False", "Unauthorized")},
		},
		SyncedSecrets: []model.SyncedSecret{warehouse, billingOrders, checkoutOrders, fraud, ledger, smtp, stripe, reports},
		History: func(ref model.ObjectRef, key, current string) string {
			if key == "prod/orders-db" && current == newVersion {
				return oldVersion
			}
			return ""
		},
		Stores: []model.Store{{Kind: "ClusterSecretStore", Name: "aws-legacy", SyncState: "healthy", Provider: "aws-secretsmanager", Region: "eu-west-1", Conditions: condition("True", "Valid")}},
		ExternalSecrets: []model.ExternalSecret{{
			Namespace: "legacy", Name: "partner-webhook", TargetSecret: "partner-webhook", StoreReference: legacyStore,
			RefreshPolicy: "Periodic", RefreshInterval: "1h", SyncState: "healthy", Conditions: condition("True", "SecretSynced"),
			RefreshTime: at(collectedAt.Add(-20 * time.Minute)),
			RemoteRefs:  []model.RemoteRef{{Source: "data", SecretKey: "token", Key: "prod/partner-webhook-token"}},
		}},
		Workloads: []model.Workload{
			checkoutAPI,
			deployment("billing", "invoice-worker", model.SecretReference{SecretName: "orders-db", Mechanism: "secret-volume", VolumeName: "db-password", SubPath: true}),
			ledgerAPI,
			deployment("payments", "payments-api", env("stripe-api-key", "api")),
			deployment("fraud", "scoring-api", model.SecretReference{SecretName: "fraud-model-keys", Mechanism: "environment-from", ContainerName: "scoring"}),
			mailer,
			{Kind: "CronJob", Namespace: "reporting", Name: "nightly-export", SecretReferences: []model.SecretReference{env("reports-readonly-db", "export")}},
			warehouseLoader,
			deployment("legacy", "partner-gateway", env("partner-webhook", "gateway")),
		},
	}
}

func snapshot(inventory analyzer.Inventory, credentials []model.Credential) model.Snapshot {
	return model.Snapshot{
		CollectedAt: collectedAt,
		Collection:  model.CollectionStatus{State: "healthy", LastAttemptAt: collectedAt, LastSuccessAt: at(collectedAt), NamespaceCount: len(namespaces), Namespaces: namespaces},
		Rotaseer: model.RotaseerCapability{
			State: "supported", GroupVersion: "rotaseer.io/v1alpha1", SecretSources: true, ClusterSecretSources: true, SyncedSecrets: true,
		},
		ESO: model.ESOCapability{
			State: "supported", GroupVersion: "external-secrets.io/v1", ExternalSecrets: true, SecretStores: true,
			ClusterSecretStores: true, ClusterExternalSecrets: true, PushSecrets: true,
		},
		Events:          model.EventsStatus{State: "watching", Tracked: 1},
		SyncEvents:      model.EventsStatus{State: "watching", Tracked: 7},
		Sources:         inventory.Sources,
		SyncedSecrets:   inventory.SyncedSecrets,
		ExternalSecrets: inventory.ExternalSecrets,
		Credentials:     credentials,
	}
}

// ordersSecrets are the two orders-db rows of the SyncedSecret list.
func ordersSecrets(orders ordersState) []api.SecretSummary {
	inventory := Inventory(orders)
	var rows []api.SecretSummary
	for _, row := range api.SecretSummaries(snapshot(inventory, nil)) {
		if row.Name == "orders-db" {
			rows = append(rows, row)
		}
	}
	return rows
}

func ordersCredential(orders ordersState) model.Credential {
	for _, credential := range analyzer.Credentials(Inventory(orders)) {
		if credential.Origin == model.OriginRotaseer && credential.DisplayName == "prod/orders-db" {
			return credential
		}
	}
	panic("the demo has no prod/orders-db credential")
}

// Build runs the real code on the scenario and returns the fixture.
func Build() (Fixture, error) {
	inventory := Inventory(beforeRotation)
	credentials := analyzer.Credentials(inventory)
	current := snapshot(inventory, credentials)
	fixture := Fixture{
		Credentials: api.SortedSummaries(credentials, nil),
		Details:     map[string]model.Credential{},
		Sources:     api.SourceSummaries(current),
		Secrets:     api.SecretSummaries(current),
		Settings:    api.Settings(current),
	}
	// The demo has an A grade from a simulated app check, so say so next to
	// the live note that grades stop at B.
	if verification, ok := fixture.Settings["verification"].(map[string]interface{}); ok {
		if message, ok := verification["message"].(string); ok {
			verification["message"] = message + " In this demo the checkout-api app check is simulated, so it shows grade A."
		}
	}
	for _, credential := range credentials {
		fixture.Details[credential.ID] = credential
	}
	orders := ordersCredential(beforeRotation)

	before := verify.Observation{OldestReadyPodStart: at(lastWeek), NewestPodStart: at(lastWeek), RolloutComplete: true}
	checkoutDone := verify.Observation{
		OldestReadyPodStart: at(t0.Add(time.Minute + 35*time.Second)), RolloutComplete: true,
		RestartedAt:  at(t0.Add(41 * time.Second)),
		VerifyStatus: 200, VerifyCheckedAt: at(t0.Add(3 * time.Minute)),
		ObservedAt: t0.Add(4 * time.Minute),
	}
	invoiceStale := before
	invoiceStale.ObservedAt = t0.Add(5 * time.Minute)
	invoiceDone := verify.Observation{
		OldestReadyPodStart: at(t0.Add(8*time.Minute + 20*time.Second)), RolloutComplete: true,
		ObservedAt: t0.Add(9 * time.Minute),
	}
	afterSync := ordersState{newVersion, newVersion, t0.Add(40 * time.Second), t0.Add(70 * time.Second)}
	syncedCredential := ordersCredential(afterSync)
	live := func(now time.Time, consumers map[model.ObjectRef]verify.Observation) *model.Rotation {
		return verify.Synced(syncedCredential, consumers, soak, now)
	}
	putStep := verify.Evaluate(verify.Input{
		Credential: orders, T0: t0, NewVersion: newVersion, OldVersion: oldVersion,
		Updated:   map[model.ObjectRef]time.Time{},
		Versions:  map[model.ObjectRef]string{checkoutSS: oldVersion, billingSS: oldVersion},
		Consumers: map[model.ObjectRef]verify.Observation{checkout: before, invoice: before},
		Soak:      soak, Now: t0.Add(20 * time.Second),
	})

	var forceSyncs []string
	for _, step := range orders.Plan.Steps {
		if step.Kind == "force_sync" {
			forceSyncs = append(forceSyncs, step.Command)
		}
	}
	fixture.Story = []StoryStep{
		{
			ID: "plan", Title: "Can I rotate now?", At: collectedAt, CredentialID: orders.ID, Secrets: ordersSecrets(beforeRotation),
			Summary: "The plan needs steps. Put the new value, force a sync of both SyncedSecrets, and restart invoice-worker. " +
				"Rotaseer restarts checkout-api by itself, because the checkout SyncedSecret uses rollout Auto. " + orders.Plan.MaxStaleWindow + ".",
		},
		{
			ID: "put", Title: "A human puts the new value in AWS", At: t0, CredentialID: orders.ID, Secrets: ordersSecrets(beforeRotation),
			Command:  stepCommand(orders, "rotate_remote", nil),
			Summary:  "The operator runs rotaseer put. AWS returns version " + short(newVersion) + ". Both SyncedSecrets still hold " + short(oldVersion) + ".",
			Rotation: &putStep,
		},
		{
			ID: "sync", Title: "Rotaseer syncs both namespaces", At: t0.Add(5 * time.Minute), CredentialID: orders.ID, Secrets: ordersSecrets(afterSync),
			Command: strings.Join(forceSyncs, "\n"),
			Summary: "Both SyncedSecrets now hold version " + short(newVersion) + ". Rotaseer restarted checkout-api and its verify URL returned 200, so it gets grade A. " +
				"invoice-worker is still pending, because the billing SyncedSecret uses rollout Manual.",
			Rotation: live(t0.Add(5*time.Minute), map[model.ObjectRef]verify.Observation{checkout: checkoutDone, invoice: invoiceStale}),
		},
		{
			ID: "restart", Title: "The operator restarts invoice-worker", At: t0.Add(10 * time.Minute), CredentialID: orders.ID, Secrets: ordersSecrets(afterSync),
			Command:  stepCommand(orders, "restart", &invoice),
			Summary:  "The rollout finished and every new pod started after the sync, so invoice-worker gets grade B.",
			Rotation: live(t0.Add(10*time.Minute), map[model.ObjectRef]verify.Observation{checkout: checkoutDone, invoice: invoiceDone}),
		},
		{
			ID: "retire", Title: "Retire the old version", At: t0.Add(24*time.Hour + 15*time.Minute), CredentialID: orders.ID, Secrets: ordersSecrets(afterSync),
			// The rotation names the old version, so the placeholder can be filled.
			Command:  strings.ReplaceAll(stepCommand(orders, "retire", nil), "<old-version-id>", oldVersion),
			Summary:  "The soak time has passed and every SyncedSecret holds the new version, so Rotaseer recommends retiring version " + short(oldVersion) + ".",
			Rotation: live(t0.Add(24*time.Hour+15*time.Minute), map[model.ObjectRef]verify.Observation{checkout: checkoutDone, invoice: invoiceDone}),
		},
	}
	cli, err := cliDemo()
	if err != nil {
		return Fixture{}, err
	}
	fixture.CLI = cli
	return fixture, nil
}

// stepCommand returns the plan command of one kind, for one target when given.
func stepCommand(credential model.Credential, kind string, target *model.ObjectRef) string {
	for _, step := range credential.Plan.Steps {
		if step.Kind == kind && (target == nil || step.Target == *target) {
			return step.Command
		}
	}
	return ""
}

func short(version string) string {
	if len(version) > 8 {
		return version[:8]
	}
	return version
}

const demoFile = `# Local settings for the orders service. Demo data only.
database:
  host: orders-db.internal.northwind.example
  user: orders_app
  password: demo-password-not-real
stripe:
  apiKey: sk_demo_not_a_real_key
`

const demoESO = `apiVersion: external-secrets.io/v1
kind: ClusterSecretStore
metadata:
  name: aws-legacy
spec:
  provider:
    aws:
      service: SecretsManager
      region: eu-west-1
      auth:
        jwt:
          serviceAccountRef:
            name: legacy-reader
            namespace: external-secrets
---
apiVersion: external-secrets.io/v1
kind: ExternalSecret
metadata:
  name: partner-webhook
  namespace: legacy
spec:
  refreshInterval: 1h
  secretStoreRef:
    kind: ClusterSecretStore
    name: aws-legacy
  target:
    name: partner-webhook
  data:
    - secretKey: token
      remoteRef:
        key: prod/partner-webhook-token
`

// cliDemo runs the real encryption and convert code. The age key is public.
func cliDemo() (CLIDemo, error) {
	const regex = "^(password|apiKey)$"
	encrypted, err := crypt.Encrypt([]byte(demoFile), crypt.FormatYAML, crypt.EncryptOptions{
		Recipients: []string{demoRecipient}, EncryptedRegex: regex,
		Now: func() time.Time { return t0.Add(-time.Hour) },
	})
	if err != nil {
		return CLIDemo{}, fmt.Errorf("encrypt the demo file: %w", err)
	}
	identities, err := crypt.ParseIdentities(strings.NewReader(demoIdentity + "\n"))
	if err != nil {
		return CLIDemo{}, fmt.Errorf("read the demo key: %w", err)
	}
	decrypted, _, err := crypt.Decrypt(encrypted, crypt.FormatYAML, identities)
	if err != nil {
		return CLIDemo{}, fmt.Errorf("decrypt the demo file: %w", err)
	}
	converted, err := convert.ESO([]byte(demoESO))
	if err != nil {
		return CLIDemo{}, fmt.Errorf("convert the demo manifests: %w", err)
	}
	issues := []string{}
	for _, issue := range converted.Issues {
		issues = append(issues, issue.Object+" "+issue.Field+": "+issue.Reason)
	}
	return CLIDemo{
		Identity:       demoIdentity,
		Recipient:      demoRecipient,
		File:           "orders.yaml",
		Plain:          demoFile,
		EncryptCommand: "rotaseer encrypt -r " + demoRecipient + " --encrypted-regex '" + regex + "' --in-place orders.yaml",
		Encrypted:      string(encrypted),
		DecryptCommand: "rotaseer decrypt -i demo.agekey orders.yaml",
		Decrypted:      string(decrypted),
		Convert: ConvertDemo{
			Command: "rotaseer convert eso legacy.yaml > rotaseer.yaml",
			Input:   demoESO,
			Output:  string(converted.YAML),
			Issues:  issues,
		},
	}, nil
}

// pods makes count ready pods with names shaped like a Deployment's, started last week.
func pods(workload string, count int) []model.Pod {
	suffixes := []string{"4kq8z", "m2v7c", "x9t3p"}
	result := make([]model.Pod, 0, count)
	for i := 0; i < count; i++ {
		result = append(result, model.Pod{Name: workload + "-5d8f7b6c9-" + suffixes[i], Phase: "Running", Ready: true, StartedAt: at(lastWeek)})
	}
	return result
}
