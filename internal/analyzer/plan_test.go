package analyzer

import (
	"strings"
	"testing"

	"github.com/Rotaseer/Controller/internal/model"
)

func testStore() model.Store {
	return model.Store{Kind: "ClusterSecretStore", Name: "aws-prod", SyncState: "healthy", Provider: "aws-secretsmanager", Region: "eu-west-1"}
}

func testES(namespace, target string, refs ...model.RemoteRef) model.ExternalSecret {
	return model.ExternalSecret{
		Namespace: namespace, Name: target, TargetSecret: target,
		StoreReference: model.StoreReference{Kind: "ClusterSecretStore", Name: "aws-prod"},
		RefreshPolicy:  "Periodic", RefreshInterval: "1h", SyncState: "healthy", RemoteRefs: refs,
	}
}

func testRef(key string) model.RemoteRef { return model.RemoteRef{Source: "data", Key: key} }

func testWorkload(kind, namespace, name string, refs ...model.SecretReference) model.Workload {
	return model.Workload{Kind: kind, Namespace: namespace, Name: name, SecretReferences: refs, RolloutComplete: true}
}

func env(secret string) model.SecretReference {
	return model.SecretReference{SecretName: secret, Mechanism: "environment", ContainerName: "app"}
}

func volume(secret string, subPath bool) model.SecretReference {
	return model.SecretReference{SecretName: secret, Mechanism: "secret-volume", VolumeName: "creds", SubPath: subPath}
}

func onlyCredential(t *testing.T, inventory Inventory) model.Credential {
	t.Helper()
	credentials := Credentials(inventory)
	if len(credentials) != 1 {
		t.Fatalf("expected one credential, got %d: %#v", len(credentials), credentials)
	}
	return credentials[0]
}

func stepKinds(plan model.RotationPlan) string {
	kinds := make([]string, 0, len(plan.Steps))
	for _, step := range plan.Steps {
		kinds = append(kinds, step.Kind)
	}
	return strings.Join(kinds, ",")
}

func TestPlanRules(t *testing.T) {
	type mutate func(*Inventory)
	base := func(mutations ...mutate) Inventory {
		inventory := Inventory{
			Stores:          []model.Store{testStore()},
			ExternalSecrets: []model.ExternalSecret{testES("app", "db", testRef("prod/db"))},
		}
		for _, m := range mutations {
			m(&inventory)
		}
		return inventory
	}
	withWorkload := func(w model.Workload) mutate {
		return func(i *Inventory) { i.Workloads = append(i.Workloads, w) }
	}
	tests := []struct {
		name      string
		inventory Inventory
		verdict   string
		steps     string
		reason    string
		note      string
	}{
		{
			name:      "R6 periodic with no consumers needs a force-sync",
			inventory: base(),
			verdict:   VerdictNeedsSteps, steps: "rotate_remote,force_sync,retire", reason: "Periodic",
		},
		{
			name: "R1 failing sync blocks",
			inventory: base(func(i *Inventory) {
				i.ExternalSecrets[0].SyncState = "failed"
			}),
			verdict: VerdictBlocked, steps: "fix,rotate_remote,force_sync,retire", reason: "Fix sync first",
		},
		{
			name: "R1 store not ready blocks",
			inventory: base(func(i *Inventory) {
				i.Stores[0].SyncState = "failed"
			}),
			verdict: VerdictBlocked, reason: "is not Ready",
		},
		{
			name: "R2 created once blocks",
			inventory: base(func(i *Inventory) {
				i.ExternalSecrets[0].RefreshPolicy = "CreatedOnce"
			}),
			verdict: VerdictBlocked, steps: "fix,rotate_remote,retire", reason: "never syncs again",
		},
		{
			name: "R3 version pin blocks",
			inventory: base(func(i *Inventory) {
				i.ExternalSecrets[0].RemoteRefs[0].Version = "uuid/1234"
			}),
			verdict: VerdictBlocked, reason: "pinned to version uuid/1234",
		},
		{
			name: "R3 AWSCURRENT is not a pin",
			inventory: base(func(i *Inventory) {
				i.ExternalSecrets[0].RemoteRefs[0].Version = "AWSCURRENT"
			}),
			verdict: VerdictNeedsSteps,
		},
		{
			name: "R4 PushSecret producer blocks",
			inventory: base(func(i *Inventory) {
				i.PushSecrets = []model.PushSecret{{Namespace: "app", Name: "push-db", SourceSecret: "db-source",
					Stores: []model.StoreReference{{Kind: "ClusterSecretStore", Name: "aws-prod"}}, RemoteKeys: []string{"prod/db"}}}
			}),
			verdict: VerdictBlocked, reason: "PushSecret writes this key",
		},
		{
			name: "R5 find selector is unknown",
			inventory: base(func(i *Inventory) {
				i.ExternalSecrets[0].RemoteRefs[0] = model.RemoteRef{Source: "find", Key: "find:path=prod/"}
			}),
			verdict: VerdictUnknown, reason: "dataFrom.find",
		},
		{
			name: "R5 missing store is unknown",
			inventory: base(func(i *Inventory) {
				i.Stores = nil
			}),
			verdict: VerdictUnknown, steps: "fix,rotate_remote,force_sync,retire", reason: "store was not found",
		},
		{
			name: "R7 on change needs a force-sync",
			inventory: base(func(i *Inventory) {
				i.ExternalSecrets[0].RefreshPolicy = "OnChange"
			}),
			verdict: VerdictNeedsSteps, steps: "rotate_remote,force_sync,retire", reason: "OnChange",
		},
		{
			name:      "R8 env consumer needs a restart",
			inventory: base(withWorkload(testWorkload("Deployment", "app", "api", env("db")))),
			verdict:   VerdictNeedsSteps, steps: "rotate_remote,force_sync,restart,verify,retire", reason: "Environment variables",
		},
		{
			name:      "R9 subPath consumer needs a restart",
			inventory: base(withWorkload(testWorkload("Deployment", "app", "worker", volume("db", true)))),
			verdict:   VerdictNeedsSteps, steps: "rotate_remote,force_sync,restart,verify,retire", reason: "subPath",
		},
		{
			name: "R10 hot volume waits for propagation",
			inventory: base(withWorkload(func() model.Workload {
				w := testWorkload("Deployment", "app", "hot", volume("db", false))
				w.ReloadHint = "hot"
				return w
			}())),
			verdict: VerdictNeedsSteps, steps: "rotate_remote,force_sync,wait_propagation,verify,retire", reason: "kubelet sync period",
		},
		{
			name:      "R11 volume without hint restarts",
			inventory: base(withWorkload(testWorkload("StatefulSet", "app", "store", volume("db", false)))),
			verdict:   VerdictNeedsSteps, steps: "rotate_remote,force_sync,restart,verify,retire", reason: "not marked to reload",
		},
		{
			name: "R12 running bare pod with env blocks",
			inventory: base(withWorkload(func() model.Workload {
				w := testWorkload("Pod", "app", "debug", env("db"))
				w.Running = true
				return w
			}())),
			verdict: VerdictBlocked, steps: "fix,rotate_remote,force_sync,retire", reason: "no controller to restart",
		},
		{
			name:      "R13 CronJob only adds a note",
			inventory: base(withWorkload(testWorkload("CronJob", "app", "nightly", env("db")))),
			verdict:   VerdictNeedsSteps, steps: "rotate_remote,force_sync,retire", note: "next run picks up",
		},
		{
			name: "R15 several namespaces are noted",
			inventory: base(func(i *Inventory) {
				i.ExternalSecrets = append(i.ExternalSecrets, testES("other", "db", testRef("prod/db")))
			}),
			verdict: VerdictNeedsSteps, steps: "rotate_remote,force_sync,force_sync,retire", note: "span 2 namespaces",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			credential := onlyCredential(t, test.inventory)
			plan := credential.Plan
			if plan.Verdict != test.verdict {
				t.Fatalf("verdict = %s, want %s (reasons %v)", plan.Verdict, test.verdict, plan.Reasons)
			}
			if test.steps != "" && stepKinds(plan) != test.steps {
				t.Fatalf("steps = %s, want %s", stepKinds(plan), test.steps)
			}
			if test.reason != "" && !strings.Contains(strings.ToLower(strings.Join(plan.Reasons, " ")), strings.ToLower(test.reason)) {
				t.Fatalf("reasons %v do not mention %q", plan.Reasons, test.reason)
			}
			if test.note != "" && !strings.Contains(strings.Join(plan.Notes, " "), test.note) {
				t.Fatalf("notes %v do not mention %q", plan.Notes, test.note)
			}
			for i, step := range plan.Steps {
				if step.Order != i+1 || step.Reason == "" {
					t.Fatalf("step %d is not ordered or has no reason: %#v", i, step)
				}
			}
		})
	}
}

func TestHotVolumeVerifyHasNoRolloutStatus(t *testing.T) {
	w := testWorkload("Deployment", "app", "hot", volume("db", false))
	w.ReloadHint = "hot"
	credential := onlyCredential(t, Inventory{
		Stores:          []model.Store{testStore()},
		ExternalSecrets: []model.ExternalSecret{testES("app", "db", testRef("prod/db"))},
		Workloads:       []model.Workload{w},
	})
	for _, step := range credential.Plan.Steps {
		if step.Kind == "verify" && (step.Command != "" || !strings.Contains(step.Reason, "rotaseer.io/verify")) {
			t.Fatalf("hot volume verify step must not claim rollout status proves anything: %#v", step)
		}
	}
}

func TestPlanWorstVerdictWinsAndStepsAreOrdered(t *testing.T) {
	reloaded := testWorkload("Deployment", "checkout", "checkout-api", env("db"))
	reloaded.ReloaderAuto = true
	reloaded.VerifyURL = "http://checkout-api.checkout.svc/healthz"
	credential := onlyCredential(t, Inventory{
		Stores: []model.Store{testStore()},
		ExternalSecrets: []model.ExternalSecret{
			testES("checkout", "db", testRef("prod/db")),
			func() model.ExternalSecret {
				es := testES("billing", "db", testRef("prod/db"))
				es.SyncState = "unknown"
				return es
			}(),
		},
		Workloads: []model.Workload{reloaded, testWorkload("Deployment", "billing", "invoice-worker", volume("db", true))},
	})
	if credential.Plan.Verdict != VerdictUnknown {
		t.Fatalf("UNKNOWN must beat NEEDS_STEPS, got %s", credential.Plan.Verdict)
	}
	want := "rotate_remote,force_sync,force_sync,restart,restart,verify,verify,retire"
	if got := stepKinds(credential.Plan); got != want {
		t.Fatalf("steps = %s, want %s", got, want)
	}
	restart := credential.Plan.Steps[4]
	if restart.Target.Name != "checkout-api" || !restart.Automatic ||
		restart.Reason != "If Reloader runs in this cluster it restarts this workload after the Secret changes. Verification confirms it." {
		t.Fatalf("Reloader restart must be marked automatic: %#v", restart)
	}
	if credential.Plan.Steps[3].Command != "kubectl rollout restart deployment/invoice-worker -n billing" {
		t.Fatalf("unexpected restart command: %s", credential.Plan.Steps[3].Command)
	}
	if credential.Plan.Steps[1].Command != "kubectl annotate externalsecret db force-sync=$(date +%s) --overwrite -n billing" {
		t.Fatalf("unexpected force-sync command: %s", credential.Plan.Steps[1].Command)
	}
	if !strings.HasPrefix(credential.Plan.Steps[0].Command, "aws secretsmanager put-secret-value --secret-id prod/db") {
		t.Fatalf("unexpected rotate command: %s", credential.Plan.Steps[0].Command)
	}
	if credential.Plan.MaxStaleWindow != "Up to 1h without force-sync, plus restart time" {
		t.Fatalf("unexpected stale window: %s", credential.Plan.MaxStaleWindow)
	}
}

func TestPlanWithoutBindingsIsSafe(t *testing.T) {
	plan := Plan(model.Credential{Key: model.CredentialKey{Provider: "aws-secretsmanager", Region: "eu-west-1", Key: "prod/unused"}, Resolution: "resolved"})
	if plan.Verdict != VerdictSafe || stepKinds(plan) != "rotate_remote,retire" {
		t.Fatalf("R16 expected SAFE with rotate and retire only, got %s %s", plan.Verdict, stepKinds(plan))
	}
}

func TestCredentialsGroupAcrossNamespacesByStoreAndKey(t *testing.T) {
	namespaced := model.Store{Kind: "SecretStore", Namespace: "team", Name: "local", SyncState: "healthy", Provider: "aws-secretsmanager", Region: "eu-west-1"}
	override := testES("team", "mixed", testRef("prod/db"), model.RemoteRef{Source: "data", Key: "prod/db", Property: "user",
		Store: &model.StoreReference{Kind: "SecretStore", Namespace: "team", Name: "local"}})
	override.StoreReference = model.StoreReference{Kind: "ClusterSecretStore", Name: "aws-prod"}
	cronRun := testWorkload("Job", "a", "nightly-123", env("db"))
	apiWithPods := testWorkload("Deployment", "a", "api", env("db"))
	apiWithPods.Pods = []model.Pod{{Name: "api-1", Phase: "Running", Ready: true}}
	cronRun.ParentKind = "CronJob"
	credentials := Credentials(Inventory{
		Stores:                 []model.Store{testStore(), namespaced},
		ExternalSecrets:        []model.ExternalSecret{testES("a", "db", testRef("prod/db")), testES("b", "db", testRef("prod/db")), override},
		Workloads:              []model.Workload{apiWithPods, cronRun},
		ClusterExternalSecrets: []model.ClusterExternalSecret{{Name: "shared-db", ExternalSecretName: "db", ProvisionedNamespaces: []string{"a", "b"}}},
	})
	if len(credentials) != 2 {
		t.Fatalf("expected the cluster store and the namespaced store to give 2 credentials, got %d", len(credentials))
	}
	var shared, local model.Credential
	for _, credential := range credentials {
		if credential.Key.StoreRef == "ClusterSecretStore/aws-prod" {
			shared = credential
		} else {
			local = credential
		}
	}
	if len(shared.Bindings) != 3 || local.Key.StoreRef != "SecretStore/team/local" || len(local.Bindings) != 1 {
		t.Fatalf("unexpected grouping: shared=%d local=%#v", len(shared.Bindings), local)
	}
	if local.Properties[0] != "user" || local.DisplayName != "prod/db" {
		t.Fatalf("unexpected properties or name: %#v", local)
	}
	if len(shared.ID) != 16 || shared.ID != CredentialID("aws-secretsmanager|eu-west-1|ClusterSecretStore/aws-prod|prod/db") {
		t.Fatalf("unexpected id %q", shared.ID)
	}
	first := shared.Bindings[0]
	if first.ExternalSecret.Namespace != "a" || first.Parent == nil || first.Parent.Name != "shared-db" {
		t.Fatalf("ClusterExternalSecret parent not set: %#v", first)
	}
	if len(first.Consumers) != 1 || first.Consumers[0].Workload.Name != "api" || first.Consumers[0].Mode != "env" {
		t.Fatalf("Jobs owned by a CronJob must not be separate consumers: %#v", first.Consumers)
	}
	if len(first.Consumers[0].Pods) != 1 || first.Consumers[0].Pods[0].Name != "api-1" {
		t.Fatalf("consumer should carry the workload pods: %#v", first.Consumers[0])
	}
}

func TestClusterExternalSecretChildrenShareOneForceSync(t *testing.T) {
	credential := onlyCredential(t, Inventory{
		Stores: []model.Store{testStore()},
		ExternalSecrets: []model.ExternalSecret{
			testES("billing", "orders-db", testRef("prod/orders-db")),
			testES("checkout", "orders-db", testRef("prod/orders-db")),
			testES("legacy", "orders-db-copy", testRef("prod/orders-db")),
		},
		ClusterExternalSecrets: []model.ClusterExternalSecret{{Name: "orders-db", ExternalSecretName: "orders-db", ProvisionedNamespaces: []string{"billing", "checkout"}}},
	})
	var syncs []model.PlanStep
	for _, step := range credential.Plan.Steps {
		if step.Kind == "force_sync" {
			syncs = append(syncs, step)
		}
	}
	if len(syncs) != 2 {
		t.Fatalf("want one parent step and one child step, got %#v", syncs)
	}
	parent, child := syncs[0], syncs[1]
	if parent.Target != (model.ObjectRef{Kind: "ClusterExternalSecret", Name: "orders-db"}) {
		t.Fatalf("parent step targets %#v", parent.Target)
	}
	want := `kubectl patch clusterexternalsecret orders-db --type merge \
  -p '{"spec":{"externalSecretMetadata":{"annotations":{"force-sync":"'$(date +%s)'"}}}}'`
	if parent.Command != want {
		t.Fatalf("parent command = %s", parent.Command)
	}
	if !strings.Contains(parent.Reason, "owns billing/orders-db and checkout/orders-db.") || !strings.Contains(parent.Reason, "removes an annotation set on a child") {
		t.Fatalf("parent reason does not explain the race: %s", parent.Reason)
	}
	if child.Target.Namespace != "legacy" || child.Command != "kubectl annotate externalsecret orders-db-copy force-sync=$(date +%s) --overwrite -n legacy" {
		t.Fatalf("an ExternalSecret without a parent keeps its own annotate step: %#v", child)
	}
}

func TestCreatedOnceChildIsFixedOnTheParent(t *testing.T) {
	billing := testES("billing", "orders-db", testRef("prod/orders-db"))
	billing.RefreshPolicy = "CreatedOnce"
	checkout := testES("checkout", "orders-db", testRef("prod/orders-db"))
	checkout.RefreshPolicy = "CreatedOnce"
	credential := onlyCredential(t, Inventory{
		Stores:                 []model.Store{testStore()},
		ExternalSecrets:        []model.ExternalSecret{billing, checkout},
		ClusterExternalSecrets: []model.ClusterExternalSecret{{Name: "orders-db", ExternalSecretName: "orders-db", ProvisionedNamespaces: []string{"billing", "checkout"}}},
	})
	if credential.Plan.Verdict != VerdictBlocked {
		t.Fatalf("verdict = %s", credential.Plan.Verdict)
	}
	var fixes []model.PlanStep
	for _, step := range credential.Plan.Steps {
		if step.Kind == "fix" {
			fixes = append(fixes, step)
		}
	}
	if len(fixes) != 1 {
		t.Fatalf("want one fix on the parent, got %#v", fixes)
	}
	want := `kubectl patch clusterexternalsecret orders-db --type merge \
  -p '{"spec":{"externalSecretSpec":{"refreshPolicy":"Periodic","refreshInterval":"1h"}}}'`
	if fixes[0].Target != (model.ObjectRef{Kind: "ClusterExternalSecret", Name: "orders-db"}) || fixes[0].Command != want {
		t.Fatalf("unexpected fix: %#v", fixes[0])
	}
	if !strings.Contains(fixes[0].Reason, "owns billing/orders-db and checkout/orders-db") || !strings.Contains(fixes[0].Reason, "in Git") {
		t.Fatalf("reason must name the children and Git: %s", fixes[0].Reason)
	}
}
