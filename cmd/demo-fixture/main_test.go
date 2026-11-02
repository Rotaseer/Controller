package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestStoryFollowsTheDemoScript(t *testing.T) {
	fixture := Build()
	if len(fixture.Story) != 5 || fixture.Story[0].Rotation != nil {
		t.Fatalf("expected 5 steps with no rotation in the first: %#v", fixture.Story)
	}
	verdicts := map[string]bool{}
	for _, item := range fixture.Credentials {
		verdicts[item.Verdict] = true
		if _, ok := fixture.Details[item.ID]; !ok {
			t.Fatalf("list item %s has no detail", item.ID)
		}
	}
	for _, verdict := range []string{"BLOCKED", "UNKNOWN", "NEEDS_STEPS"} {
		if !verdicts[verdict] {
			t.Errorf("the list should show a %s credential", verdict)
		}
	}
	orders := fixture.Details[fixture.Story[0].CredentialID]
	if orders.DisplayName != "prod/orders-db" || orders.Plan.Verdict != "NEEDS_STEPS" || len(orders.Bindings) != 2 {
		t.Fatalf("unexpected demo credential: %#v", orders)
	}
	var syncs []string
	for _, step := range orders.Plan.Steps {
		if step.Kind == "force_sync" {
			syncs = append(syncs, step.Target.Kind+"/"+step.Target.Name)
		}
	}
	if len(syncs) != 1 || syncs[0] != "ClusterExternalSecret/orders-db" {
		t.Fatalf("the demo must force-sync through the parent once: %v", syncs)
	}
	if fixture.Settings["eventsWatch"].(map[string]interface{})["enabled"] != true {
		t.Fatal("the demo settings should show the event watcher on")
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
	}
	if !fixture.Story[4].Rotation.Retire.Recommended || fixture.Story[3].Rotation.Retire.Recommended {
		t.Fatal("retire must be recommended only after the soak")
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
	for _, key := range []string{"credentials", "details", "settings", "story"} {
		if _, ok := decoded[key]; !ok {
			t.Errorf("fixture is missing %s", key)
		}
	}
}
