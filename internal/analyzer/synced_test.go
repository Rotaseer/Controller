package analyzer

import (
	"strings"
	"testing"
	"time"

	"github.com/riseagain-digital/rotaseer/internal/model"
)

func awsSource(kind, namespace, name string) model.Source {
	return model.Source{Kind: kind, Namespace: namespace, Name: name, Provider: "aws", Location: "eu-west-1", SyncState: "healthy"}
}

func testSynced(namespace, name, rollout string, source model.StoreReference, keys ...string) model.SyncedSecret {
	synced := model.SyncedSecret{
		Namespace: namespace, Name: name, TargetSecret: name, SourceRef: source, RefreshInterval: "1h",
		Rollout: rollout, SyncState: "healthy", Conditions: []model.Condition{{Type: "Ready", Status: "True", Reason: "Synced"}},
	}
	for _, key := range keys {
		synced.RemoteRefs = append(synced.RemoteRefs, model.RemoteRef{Source: "data", SecretKey: "value", Key: key})
	}
	return synced
}

var clusterAWS = model.StoreReference{Kind: "ClusterSecretSource", Name: "aws-prod"}

func stepByKind(plan model.RotationPlan, kind string) []model.PlanStep {
	var steps []model.PlanStep
	for _, step := range plan.Steps {
		if step.Kind == kind {
			steps = append(steps, step)
		}
	}
	return steps
}

func TestRotaseerCredentialsGroupByProviderLocationAndKey(t *testing.T) {
	billingSource := model.StoreReference{Kind: "SecretSource", Namespace: "billing", Name: "aws"}
	checkoutSource := model.StoreReference{Kind: "SecretSource", Namespace: "checkout", Name: "aws"}
	fakeA := model.StoreReference{Kind: "SecretSource", Namespace: "billing", Name: "fake"}
	fakeB := model.StoreReference{Kind: "SecretSource", Namespace: "checkout", Name: "fake"}
	credentials := Credentials(Inventory{
		Sources: []model.Source{
			awsSource("SecretSource", "billing", "aws"), awsSource("SecretSource", "checkout", "aws"),
			{Kind: "SecretSource", Namespace: "billing", Name: "fake", Provider: "fake", SyncState: "healthy"},
			{Kind: "SecretSource", Namespace: "checkout", Name: "fake", Provider: "fake", SyncState: "healthy"},
		},
		SyncedSecrets: []model.SyncedSecret{
			testSynced("billing", "orders-db", "Manual", billingSource, "prod/orders-db"),
			testSynced("checkout", "orders-db", "Auto", checkoutSource, "prod/orders-db"),
			testSynced("billing", "demo", "Manual", fakeA, "demo-key"),
			testSynced("checkout", "demo", "Manual", fakeB, "demo-key"),
		},
		ExternalSecrets: []model.ExternalSecret{testES("legacy", "orders-db", testRef("prod/orders-db"))},
		Stores:          []model.Store{testStore()},
	})
	if len(credentials) != 4 {
		t.Fatalf("expected one AWS, two fake and one ESO credential, got %d", len(credentials))
	}
	origins := map[string]int{}
	for _, credential := range credentials {
		origins[credential.Origin]++
		if credential.Origin == model.OriginRotaseer && credential.Key.Provider == "aws" {
			if len(credential.Bindings) != 2 || credential.Key.Region != "eu-west-1" || credential.Key.Location != "eu-west-1" {
				t.Fatalf("SyncedSecrets in two namespaces should share one AWS credential: %#v", credential)
			}
			if credential.Key.StoreRef != "SecretSource/billing/aws" {
				t.Fatalf("the first source in sort order names the credential: %s", credential.Key.StoreRef)
			}
		}
		if credential.Origin == model.OriginRotaseer && credential.Key.Provider == "fake" && len(credential.Bindings) != 1 {
			t.Fatalf("fake data lives in the source, so fake credentials never merge: %#v", credential)
		}
	}
	if origins[model.OriginRotaseer] != 3 || origins[model.OriginESO] != 1 {
		t.Fatalf("unexpected origins: %v", origins)
	}
}

func TestRotaseerBindingCarriesStatusAndHistory(t *testing.T) {
	syncedAt := time.Date(2026, 11, 2, 10, 0, 40, 0, time.UTC)
	synced := testSynced("checkout", "orders-db", "Auto", clusterAWS, "prod/orders-db")
	synced.SyncedVersions = []model.SyncedVersion{{Key: "prod/orders-db", Version: "v2", SyncedAt: &syncedAt}}
	credential := onlyCredential(t, Inventory{
		Sources:       []model.Source{awsSource("ClusterSecretSource", "", "aws-prod")},
		SyncedSecrets: []model.SyncedSecret{synced},
		Workloads:     []model.Workload{testWorkload("Deployment", "checkout", "checkout-api", env("orders-db"))},
		History: func(ref model.ObjectRef, key, current string) string {
			if ref.Kind == "SyncedSecret" && ref.Name == "orders-db" && key == "prod/orders-db" && current == "v2" {
				return "v1"
			}
			return ""
		},
	})
	binding := credential.Bindings[0]
	if binding.ExternalSecret.Kind != "SyncedSecret" || binding.SyncedVersion != "v2" || binding.PreviousVersion != "v1" ||
		binding.SyncedAt == nil || !binding.SyncedAt.Equal(syncedAt) || binding.Rollout != "Auto" || len(binding.Consumers) != 1 {
		t.Fatalf("unexpected binding: %#v", binding)
	}
	if len(credential.Producers) != 0 {
		t.Fatal("PushSecrets never produce a rotaseer credential")
	}
}

func TestRotaseerPlanRules(t *testing.T) {
	sources := []model.Source{awsSource("ClusterSecretSource", "", "aws-prod"),
		{Kind: "ClusterSecretSource", Name: "gcp-prod", Provider: "gcp", Location: "northwind", SyncState: "healthy"}}
	clusterGCP := model.StoreReference{Kind: "ClusterSecretSource", Name: "gcp-prod"}
	tests := []struct {
		name    string
		synced  func() model.SyncedSecret
		verdict string
		kinds   string
		reason  string
	}{
		{
			name: "aws AWSCURRENT is not a pin",
			synced: func() model.SyncedSecret {
				synced := testSynced("checkout", "orders-db", "Auto", clusterAWS, "prod/orders-db")
				synced.RemoteRefs[0].Version = "AWSCURRENT"
				return synced
			},
			verdict: VerdictNeedsSteps, kinds: "rotate_remote,force_sync,verify,retire", reason: "Force a sync",
		},
		{
			name: "gcp latest is not a pin",
			synced: func() model.SyncedSecret {
				synced := testSynced("checkout", "orders-db", "Auto", clusterGCP, "orders-db")
				synced.RemoteRefs[0].Version = "latest"
				return synced
			},
			verdict: VerdictNeedsSteps, kinds: "rotate_remote,force_sync,verify,retire", reason: "Force a sync",
		},
		{
			name: "gcp version number is a pin",
			synced: func() model.SyncedSecret {
				synced := testSynced("checkout", "orders-db", "Auto", clusterGCP, "orders-db")
				synced.RemoteRefs[0].Version = "3"
				return synced
			},
			verdict: VerdictBlocked, kinds: "fix,rotate_remote,force_sync,verify,retire", reason: "pinned to version 3",
		},
		{
			name: "auto rollout has no manual restart",
			synced: func() model.SyncedSecret {
				return testSynced("checkout", "orders-db", "Auto", clusterAWS, "prod/orders-db")
			},
			verdict: VerdictNeedsSteps, kinds: "rotate_remote,force_sync,verify,retire", reason: "Force a sync",
		},
		{
			name: "manual rollout restarts by hand",
			synced: func() model.SyncedSecret {
				return testSynced("checkout", "orders-db", "Manual", clusterAWS, "prod/orders-db")
			},
			verdict: VerdictNeedsSteps, kinds: "rotate_remote,force_sync,restart,verify,retire", reason: "Environment variables",
		},
		{
			name: "target not owned",
			synced: func() model.SyncedSecret {
				synced := testSynced("checkout", "orders-db", "Auto", clusterAWS, "prod/orders-db")
				synced.SyncState, synced.Conditions = "failed", []model.Condition{{Type: "Ready", Status: "False", Reason: "TargetNotOwned"}}
				return synced
			},
			verdict: VerdictBlocked, kinds: "fix,rotate_remote,force_sync,verify,retire", reason: "not managed by Rotaseer",
		},
		{
			name: "version pin",
			synced: func() model.SyncedSecret {
				synced := testSynced("checkout", "orders-db", "Auto", clusterAWS, "prod/orders-db")
				synced.RemoteRefs[0].Version = "v1"
				return synced
			},
			verdict: VerdictBlocked, kinds: "fix,rotate_remote,force_sync,verify,retire", reason: "pinned to version v1",
		},
		{
			name: "not reported yet",
			synced: func() model.SyncedSecret {
				synced := testSynced("checkout", "orders-db", "Auto", clusterAWS, "prod/orders-db")
				synced.SyncState, synced.Conditions = "unknown", []model.Condition{}
				return synced
			},
			verdict: VerdictUnknown, kinds: "rotate_remote,force_sync,verify,retire", reason: "has not reported",
		},
		{
			name: "missing source",
			synced: func() model.SyncedSecret {
				return testSynced("checkout", "orders-db", "Auto", model.StoreReference{Kind: "ClusterSecretSource", Name: "gone"}, "prod/orders-db")
			},
			verdict: VerdictUnknown, kinds: "fix,rotate_remote,force_sync,verify,retire", reason: "source was not found",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			credential := onlyCredential(t, Inventory{
				Sources:       sources,
				SyncedSecrets: []model.SyncedSecret{test.synced()},
				Workloads:     []model.Workload{testWorkload("Deployment", "checkout", "checkout-api", env("orders-db"))},
			})
			plan := credential.Plan
			if plan.Verdict != test.verdict || stepKinds(plan) != test.kinds || !strings.Contains(strings.Join(plan.Reasons, " "), test.reason) {
				t.Fatalf("verdict %s, steps %s, reasons %v", plan.Verdict, stepKinds(plan), plan.Reasons)
			}
			sync := stepByKind(plan, "force_sync")[0]
			if sync.Command != "kubectl annotate syncedsecret orders-db rotaseer.io/force-sync=$(date +%s) --overwrite -n checkout" {
				t.Fatalf("unexpected force sync: %s", sync.Command)
			}
		})
	}
}

func TestRotaseerAutoRolloutNeedsEveryBindingAuto(t *testing.T) {
	workload := testWorkload("Deployment", "checkout", "checkout-api", env("orders-db"), env("orders-db-copy"))
	auto := testSynced("checkout", "orders-db", "Auto", clusterAWS, "prod/orders-db")
	manual := testSynced("checkout", "orders-db-copy", "Manual", clusterAWS, "prod/orders-db")
	credential := onlyCredential(t, Inventory{
		Sources:       []model.Source{awsSource("ClusterSecretSource", "", "aws-prod")},
		SyncedSecrets: []model.SyncedSecret{auto, manual},
		Workloads:     []model.Workload{workload},
	})
	if len(stepByKind(credential.Plan, "restart")) != 1 {
		t.Fatalf("a workload that also reads a Manual SyncedSecret needs a manual restart: %s", stepKinds(credential.Plan))
	}

	auto.Name, auto.TargetSecret = "mail", "mail"
	hot := testWorkload("Deployment", "checkout", "mailer", volume("mail", false))
	hot.ReloadHint = "hot"
	cron := testWorkload("CronJob", "checkout", "export", env("mail"))
	credential = onlyCredential(t, Inventory{
		Sources:       []model.Source{awsSource("ClusterSecretSource", "", "aws-prod")},
		SyncedSecrets: []model.SyncedSecret{auto},
		Workloads:     []model.Workload{hot, cron},
	})
	if kinds := stepKinds(credential.Plan); kinds != "rotate_remote,force_sync,verify,retire" {
		t.Fatalf("Auto restarts a hot volume consumer, so it needs no wait: %s", kinds)
	}
	notes := strings.Join(credential.Plan.Notes, " ")
	if !strings.Contains(notes, "Rotaseer restarts deployment checkout/mailer") || !strings.Contains(notes, "CronJob checkout/export") {
		t.Fatalf("unexpected notes: %v", credential.Plan.Notes)
	}
	if !strings.Contains(credential.Plan.MaxStaleWindow, "plus restart time") {
		t.Fatalf("an automatic restart still takes time: %s", credential.Plan.MaxStaleWindow)
	}
}

func TestRotaseerRotateAndRetireCommands(t *testing.T) {
	tests := []struct {
		source model.Source
		ref    model.StoreReference
		put    string
		retire string
	}{
		{
			source: awsSource("ClusterSecretSource", "", "aws-prod"), ref: clusterAWS,
			put:    "rotaseer put --source ClusterSecretSource/aws-prod \\\n  -f new-value.json orders",
			retire: "aws secretsmanager update-secret-version-stage --secret-id orders",
		},
		{
			source: model.Source{Kind: "SecretSource", Namespace: "ledger", Name: "kv", Provider: "azure", Location: "https://northwind-ledger.vault.azure.net", SyncState: "healthy"},
			ref:    model.StoreReference{Kind: "SecretSource", Namespace: "ledger", Name: "kv"},
			put:    "rotaseer put --source SecretSource/kv --namespace ledger \\\n  -f new-value.json orders",
			retire: "az keyvault secret set-attributes --vault-name northwind-ledger --name orders",
		},
		{
			source: model.Source{Kind: "ClusterSecretSource", Name: "vault", Provider: "vault", Location: "https://vault.example:8200", Mount: "kv", SyncState: "healthy"},
			ref:    model.StoreReference{Kind: "ClusterSecretSource", Name: "vault"},
			put:    "rotaseer put --source ClusterSecretSource/vault \\\n  -f new-value.json orders",
			retire: "vault kv delete -address=https://vault.example:8200 -mount=kv",
		},
		{
			source: model.Source{Kind: "ClusterSecretSource", Name: "gcp", Provider: "gcp", Location: "northwind", SyncState: "healthy"},
			ref:    model.StoreReference{Kind: "ClusterSecretSource", Name: "gcp"},
			put:    "rotaseer put --source ClusterSecretSource/gcp \\\n  -f new-value.json orders",
			retire: "gcloud secrets versions disable <old-version-id> \\\n  --secret=orders --project=northwind",
		},
	}
	for _, test := range tests {
		t.Run(test.source.Provider, func(t *testing.T) {
			namespace := test.ref.Namespace
			if namespace == "" {
				namespace = "checkout"
			}
			credential := onlyCredential(t, Inventory{
				Sources:       []model.Source{test.source},
				SyncedSecrets: []model.SyncedSecret{testSynced(namespace, "orders", "Auto", test.ref, "orders")},
			})
			put := stepByKind(credential.Plan, "rotate_remote")[0].Command
			retire := stepByKind(credential.Plan, "retire")[0].Command
			if put != test.put || !strings.HasPrefix(retire, test.retire) {
				t.Fatalf("put %q, retire %q", put, retire)
			}
		})
	}
}

func TestESOCredentialsGetAMigrateNote(t *testing.T) {
	credential := onlyCredential(t, Inventory{
		ExternalSecrets: []model.ExternalSecret{testES("legacy", "partner-webhook", testRef("prod/partner"))},
		Stores:          []model.Store{testStore()},
	})
	if credential.Origin != model.OriginESO {
		t.Fatalf("origin %q", credential.Origin)
	}
	want := "kubectl get externalsecret partner-webhook -n legacy -o yaml | rotaseer convert eso -"
	if !strings.Contains(strings.Join(credential.Plan.Notes, " "), want) {
		t.Fatalf("missing migrate note: %v", credential.Plan.Notes)
	}
	if put := stepByKind(credential.Plan, "rotate_remote")[0].Command; !strings.HasPrefix(put, "aws secretsmanager put-secret-value") {
		t.Fatalf("ESO credentials keep the provider command: %s", put)
	}
}
