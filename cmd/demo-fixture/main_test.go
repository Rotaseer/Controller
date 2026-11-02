package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/riseagain-digital/rotaseer/internal/model"
)

func build(t *testing.T) Fixture {
	t.Helper()
	fixture, err := Build()
	if err != nil {
		t.Fatal(err)
	}
	return fixture
}

func TestStoryFollowsTheDemoScript(t *testing.T) {
	fixture := build(t)
	if len(fixture.Story) != 5 || fixture.Story[0].Rotation != nil {
		t.Fatalf("expected 5 steps with no rotation in the first: %#v", fixture.Story)
	}
	verdicts := map[string]bool{}
	origins := map[string]int{}
	for _, item := range fixture.Credentials {
		verdicts[item.Verdict] = true
		origins[item.Origin]++
		if _, ok := fixture.Details[item.ID]; !ok {
			t.Fatalf("list item %s has no detail", item.ID)
		}
	}
	for _, verdict := range []string{"BLOCKED", "UNKNOWN", "NEEDS_STEPS"} {
		if !verdicts[verdict] {
			t.Errorf("the list should show a %s credential", verdict)
		}
	}
	if origins[model.OriginESO] != 1 || origins[model.OriginRotaseer] < 6 {
		t.Fatalf("the demo shows rotaseer credentials and one import from ESO: %v", origins)
	}
	providers := map[string]bool{}
	for _, source := range fixture.Sources {
		providers[source.Provider] = true
	}
	if len(fixture.Sources) != 4 || !providers["aws"] || !providers["azure"] || !providers["vault"] || !providers["gcp"] {
		t.Fatalf("the demo has four sources, one per cloud: %#v", fixture.Sources)
	}
	if len(fixture.Secrets) != 8 {
		t.Fatalf("the demo has 8 SyncedSecrets, got %d", len(fixture.Secrets))
	}

	orders := fixture.Details[fixture.Story[0].CredentialID]
	if orders.DisplayName != "prod/orders-db" || orders.Origin != model.OriginRotaseer || orders.Plan.Verdict != "NEEDS_STEPS" || len(orders.Bindings) != 2 {
		t.Fatalf("unexpected demo credential: %#v", orders)
	}
	var syncs, restarts []string
	for _, step := range orders.Plan.Steps {
		switch step.Kind {
		case "force_sync":
			syncs = append(syncs, step.Target.Namespace+"/"+step.Target.Name)
		case "restart":
			restarts = append(restarts, step.Target.Name)
		}
	}
	if strings.Join(syncs, ",") != "billing/orders-db,checkout/orders-db" || strings.Join(restarts, ",") != "invoice-worker" {
		t.Fatalf("the plan force-syncs both and restarts only the Manual consumer: %v %v", syncs, restarts)
	}
	if !strings.HasPrefix(fixture.Story[1].Command, "rotaseer put --source ClusterSecretSource/aws-prod") {
		t.Fatalf("step 2 runs rotaseer put: %q", fixture.Story[1].Command)
	}
	if message, _ := fixture.Settings["verification"].(map[string]interface{})["message"].(string); !strings.Contains(message, "simulated") {
		t.Errorf("the demo must mark grade A as simulated: %q", message)
	}
	if fixture.Settings["syncEventsWatch"].(map[string]interface{})["enabled"] != true {
		t.Fatal("the demo settings should show the Synced event watcher on")
	}

	grades := func(step int) map[string]string {
		result := map[string]string{}
		for _, proof := range fixture.Story[step].Rotation.Consumers {
			result[proof.Workload.Name] = proof.Grade + " " + proof.Status
		}
		return result
	}
	want := []struct {
		state    string
		checkout string
		invoice  string
	}{
		{},
		{"PENDING_SYNC", "D pending_sync", "D pending_sync"},
		{"CONSUMERS_PENDING", "A adopted", "D pending_restart"},
		{"VERIFIED", "A adopted", "B adopted"},
		{"RETIRE_READY", "A adopted", "B adopted"},
	}
	for step := 1; step < 5; step++ {
		rotation := fixture.Story[step].Rotation
		got := grades(step)
		if rotation.State != want[step].state || got["checkout-api"] != want[step].checkout || got["invoice-worker"] != want[step].invoice {
			t.Errorf("step %d: state %s, grades %v", step+1, rotation.State, got)
		}
		if rotation.NewVersion != newVersion || rotation.OldVersion != oldVersion {
			t.Errorf("step %d: versions must be exact, got %s and %s", step+1, rotation.NewVersion, rotation.OldVersion)
		}
	}
	for _, row := range fixture.Story[2].Secrets {
		if row.SyncedVersions[0].Version != newVersion {
			t.Fatalf("after the sync both SyncedSecrets hold the new version: %#v", row)
		}
	}
	if !fixture.Story[4].Rotation.Retire.Recommended || fixture.Story[3].Rotation.Retire.Recommended {
		t.Fatal("retire must be recommended only after the soak")
	}
	if !strings.Contains(fixture.Story[4].Command, oldVersion) {
		t.Fatalf("the retire command names the old version: %s", fixture.Story[4].Command)
	}
}

func TestCLIDemoRoundTrips(t *testing.T) {
	cli := build(t).CLI
	if cli.Decrypted != cli.Plain || cli.Decrypted != demoFile {
		t.Fatalf("decrypt must give back the plain file:\n%s", cli.Decrypted)
	}
	for _, secret := range []string{"demo-password-not-real", "sk_demo_not_a_real_key"} {
		if strings.Contains(cli.Encrypted, secret) {
			t.Fatalf("%s is not encrypted", secret)
		}
	}
	if !strings.Contains(cli.Encrypted, "host: orders-db.internal.northwind.example") || !strings.Contains(cli.Encrypted, cli.Recipient) {
		t.Fatal("keys outside the regex stay readable and the recipient is listed")
	}
	if !strings.Contains(cli.Convert.Output, "kind: SyncedSecret") || !strings.Contains(cli.Convert.Output, "kind: ClusterSecretSource") {
		t.Fatalf("convert must produce rotaseer objects:\n%s", cli.Convert.Output)
	}
}

func TestWriteFixture(t *testing.T) {
	out := filepath.Join(t.TempDir(), "demo", "fixture.json")
	os.Args = []string{"demo-fixture", "-out", out}
	main()
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"credentials", "details", "sources", "secrets", "settings", "story", "cli"} {
		if _, ok := decoded[key]; !ok {
			t.Errorf("fixture is missing %s", key)
		}
	}
}
