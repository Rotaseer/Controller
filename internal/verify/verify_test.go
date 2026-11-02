package verify

import (
	"strings"
	"testing"
	"time"

	"github.com/riseagain-digital/rotaseer/internal/model"
)

var (
	t0      = time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	esRef   = model.ObjectRef{Kind: "ExternalSecret", Namespace: "app", Name: "db"}
	apiRef  = model.ObjectRef{Kind: "Deployment", Namespace: "app", Name: "api"}
	hotRef  = model.ObjectRef{Kind: "Deployment", Namespace: "app", Name: "hot"}
	cronRef = model.ObjectRef{Kind: "CronJob", Namespace: "app", Name: "nightly"}
)

func ptr(t time.Time) *time.Time { return &t }

func credential(consumers ...model.Consumer) model.Credential {
	return model.Credential{
		ID: "abcdefghijklmnop", DisplayName: "prod/db",
		Key:      model.CredentialKey{Provider: "aws-secretsmanager", Region: "eu-west-1", Key: "prod/db", StoreRef: "ClusterSecretStore/aws-prod"},
		Bindings: []model.Binding{{ExternalSecret: esRef, Consumers: consumers}},
	}
}

func envConsumer() model.Consumer {
	return model.Consumer{Workload: apiRef, Mode: "env", ReloadHint: "none"}
}
func hotConsumer() model.Consumer {
	return model.Consumer{Workload: hotRef, Mode: "volume", ReloadHint: "hot"}
}
func cronConsumer() model.Consumer {
	return model.Consumer{Workload: cronRef, Mode: "env", ReloadHint: "none"}
}

func TestConsumerGrades(t *testing.T) {
	synced := map[model.ObjectRef]time.Time{esRef: t0.Add(time.Minute)}
	restarted := Observation{OldestReadyPodStart: ptr(t0.Add(2 * time.Minute)), RolloutComplete: true, ObservedAt: t0.Add(3 * time.Minute)}
	tests := []struct {
		name     string
		consumer model.Consumer
		updated  map[model.ObjectRef]time.Time
		refresh  map[model.ObjectRef]time.Time
		obs      Observation
		now      time.Time
		status   string
		grade    string
		state    string
	}{
		{
			name: "no sync yet", consumer: envConsumer(), now: t0.Add(time.Minute),
			status: "pending_sync", grade: "D", state: "PENDING_SYNC",
		},
		{
			name: "updated event before T0 is ignored", consumer: envConsumer(), now: t0.Add(time.Minute),
			updated: map[model.ObjectRef]time.Time{esRef: t0.Add(-time.Minute)},
			status:  "pending_sync", grade: "D", state: "PENDING_SYNC",
		},
		{
			name: "weak sync only", consumer: envConsumer(), now: t0.Add(5 * time.Minute),
			refresh: map[model.ObjectRef]time.Time{esRef: t0.Add(time.Minute)}, obs: restarted,
			status: "unknown", grade: "D", state: "CONSUMERS_PENDING",
		},
		{
			name: "env pods older than the update", consumer: envConsumer(), updated: synced, now: t0.Add(5 * time.Minute),
			obs:    Observation{OldestReadyPodStart: ptr(t0.Add(-time.Hour)), RolloutComplete: true},
			status: "pending_restart", grade: "D", state: "CONSUMERS_PENDING",
		},
		{
			name: "rollout still in progress", consumer: envConsumer(), updated: synced, now: t0.Add(5 * time.Minute),
			obs:    Observation{OldestReadyPodStart: ptr(t0.Add(2 * time.Minute)), RolloutComplete: false},
			status: "pending_restart", grade: "D", state: "CONSUMERS_PENDING",
		},
		{
			name: "restart after the update gives B", consumer: envConsumer(), updated: synced, now: t0.Add(5 * time.Minute), obs: restarted,
			status: "adopted", grade: "B", state: "VERIFIED",
		},
		{
			name: "Reloader annotation after the update gives B", consumer: envConsumer(), updated: synced, now: t0.Add(5 * time.Minute),
			obs:    Observation{OldestReadyPodStart: ptr(t0.Add(-time.Hour)), LastReloadedAt: ptr(t0.Add(90 * time.Second)), RolloutComplete: true},
			status: "adopted", grade: "B", state: "VERIFIED",
		},
		{
			name: "verify URL after adoption gives A", consumer: envConsumer(), updated: synced, now: t0.Add(5 * time.Minute),
			obs:    Observation{OldestReadyPodStart: ptr(t0.Add(2 * time.Minute)), RolloutComplete: true, VerifyStatus: 200, VerifyCheckedAt: ptr(t0.Add(3 * time.Minute))},
			status: "adopted", grade: "A", state: "VERIFIED",
		},
		{
			name: "verify URL before adoption does not count", consumer: envConsumer(), updated: synced, now: t0.Add(5 * time.Minute),
			obs:    Observation{OldestReadyPodStart: ptr(t0.Add(4 * time.Minute)), RolloutComplete: true, VerifyStatus: 200, VerifyCheckedAt: ptr(t0.Add(3 * time.Minute))},
			status: "adopted", grade: "B", state: "VERIFIED",
		},
		{
			name: "failing verify URL stalls", consumer: envConsumer(), updated: synced, now: t0.Add(5 * time.Minute),
			obs:    Observation{OldestReadyPodStart: ptr(t0.Add(2 * time.Minute)), RolloutComplete: true, VerifyStatus: 401, VerifyCheckedAt: ptr(t0.Add(3 * time.Minute))},
			status: "failed_check", grade: "D", state: "STALLED",
		},
		{
			name: "hot volume inside the propagation window", consumer: hotConsumer(), updated: synced, now: t0.Add(2 * time.Minute),
			status: "pending_propagation", grade: "D", state: "CONSUMERS_PENDING",
		},
		{
			name: "hot volume after the window gives C", consumer: hotConsumer(), updated: synced, now: t0.Add(10 * time.Minute),
			status: "propagated_reload_unproven", grade: "C", state: "CONSUMERS_PENDING",
		},
		{
			name: "hot volume with verify after the window gives A", consumer: hotConsumer(), updated: synced, now: t0.Add(10 * time.Minute),
			obs:    Observation{VerifyStatus: 204, VerifyCheckedAt: ptr(t0.Add(4 * time.Minute))},
			status: "adopted", grade: "A", state: "VERIFIED",
		},
		{
			name: "CronJob waits for its next run", consumer: cronConsumer(), updated: synced, now: t0.Add(5 * time.Minute),
			obs:    Observation{NewestPodStart: ptr(t0.Add(-time.Hour))},
			status: "pending_restart", grade: "D", state: "CONSUMERS_PENDING",
		},
		{
			name: "CronJob run after the update gives B", consumer: cronConsumer(), updated: synced, now: t0.Add(5 * time.Minute),
			obs:    Observation{NewestPodStart: ptr(t0.Add(2 * time.Minute))},
			status: "adopted", grade: "B", state: "VERIFIED",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rotation := Evaluate(Input{
				Credential: credential(test.consumer), T0: t0, NewVersion: "new", OldVersion: "old",
				Updated: test.updated, RefreshTimes: test.refresh,
				Consumers: map[model.ObjectRef]Observation{test.consumer.Workload: test.obs},
				Soak:      24 * time.Hour, Now: test.now,
				OldVersionLastAccessed: ptr(time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)),
			})
			if len(rotation.Consumers) != 1 {
				t.Fatalf("expected one consumer proof, got %#v", rotation.Consumers)
			}
			proof := rotation.Consumers[0]
			if proof.Status != test.status || proof.Grade != test.grade {
				t.Fatalf("got %s/%s, want %s/%s (evidence %v)", proof.Status, proof.Grade, test.status, test.grade, proof.Evidence)
			}
			if rotation.State != test.state {
				t.Fatalf("state = %s, want %s", rotation.State, test.state)
			}
			if len(proof.Evidence) == 0 {
				t.Fatal("every proof needs evidence")
			}
		})
	}
}

func TestRetireDecision(t *testing.T) {
	synced := map[model.ObjectRef]time.Time{esRef: t0.Add(time.Minute)}
	adopted := Observation{OldestReadyPodStart: ptr(t0.Add(2 * time.Minute)), RolloutComplete: true, ObservedAt: t0.Add(3 * time.Minute)}
	stale := Observation{OldestReadyPodStart: ptr(t0.Add(-time.Hour)), RolloutComplete: true}
	seenLater := adopted
	seenLater.ObservedAt = t0.Add(49 * time.Hour)
	sameDay := ptr(time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC))
	nextDay := ptr(time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC))
	tests := []struct {
		name        string
		obs         Observation
		now         time.Time
		accessed    *time.Time
		recommended bool
		blocker     string
		state       string
	}{
		{name: "all adopted and soaked", obs: adopted, now: t0.Add(25 * time.Hour), accessed: sameDay, recommended: true, state: "RETIRE_READY"},
		{name: "soak not reached", obs: adopted, now: t0.Add(time.Hour), accessed: sameDay, blocker: "Soak time not reached. 23h 2m left.", state: "VERIFIED"},
		{name: "consumer below B", obs: stale, now: t0.Add(25 * time.Hour), accessed: sameDay, blocker: "app/api is at grade D (pending restart).", state: "CONSUMERS_PENDING"},
		{name: "old version accessed after adoption day", obs: adopted, now: t0.Add(49 * time.Hour), accessed: nextDay, blocker: "accessed on 2026-11-03", state: "VERIFIED"},
		{name: "soak counts from adoption, not from the last observation", obs: seenLater, now: t0.Add(49 * time.Hour), accessed: sameDay, recommended: true, state: "RETIRE_READY"},
		{name: "access day compares with adoption day, not observation day", obs: seenLater, now: t0.Add(49 * time.Hour), accessed: nextDay, blocker: "accessed on 2026-11-03", state: "VERIFIED"},
		{name: "old version access unknown", obs: adopted, now: t0.Add(25 * time.Hour), blocker: "Old version access is unknown", state: "VERIFIED"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rotation := Evaluate(Input{
				Credential: credential(envConsumer()), T0: t0, Updated: synced,
				Consumers: map[model.ObjectRef]Observation{apiRef: test.obs},
				Soak:      24 * time.Hour, Now: test.now, OldVersionLastAccessed: test.accessed,
			})
			if rotation.Retire.Recommended != test.recommended {
				t.Fatalf("recommended = %v, blockers %v", rotation.Retire.Recommended, rotation.Retire.Blockers)
			}
			if test.blocker != "" && !strings.Contains(strings.Join(rotation.Retire.Blockers, " "), test.blocker) {
				t.Fatalf("blockers %v do not contain %q", rotation.Retire.Blockers, test.blocker)
			}
			if rotation.State != test.state {
				t.Fatalf("state = %s, want %s", rotation.State, test.state)
			}
			if len(rotation.Retire.Notes) < 2 {
				t.Fatal("the retire decision must state the day resolution and ESO role limits")
			}
		})
	}
}

func TestSoakDefaultsTo24Hours(t *testing.T) {
	rotation := Evaluate(Input{
		Credential: credential(envConsumer()), T0: t0,
		Updated:   map[model.ObjectRef]time.Time{esRef: t0.Add(time.Minute)},
		Consumers: map[model.ObjectRef]Observation{apiRef: {OldestReadyPodStart: ptr(t0.Add(2 * time.Minute)), RolloutComplete: true}},
		Now:       t0.Add(time.Hour), OldVersionLastAccessed: ptr(time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)),
	})
	if rotation.Retire.Recommended || !strings.Contains(strings.Join(rotation.Retire.Blockers, " "), "Soak time not reached") {
		t.Fatalf("a zero soak must default to 24h, got %v", rotation.Retire.Blockers)
	}
}

func TestWorkloadUsesHardestModeAndSkipsFinishedJobs(t *testing.T) {
	finished := model.Consumer{Workload: model.ObjectRef{Kind: "Job", Namespace: "app", Name: "migrate"}, Mode: "env"}
	subPath := model.Consumer{Workload: apiRef, Mode: "subPath", ReloadHint: "none"}
	rotation := Evaluate(Input{
		Credential: credential(envConsumer(), subPath, finished), T0: t0,
		Updated: map[model.ObjectRef]time.Time{esRef: t0.Add(time.Minute)},
		Now:     t0.Add(5 * time.Minute),
	})
	if len(rotation.Consumers) != 1 || rotation.Consumers[0].Mode != "subPath" {
		t.Fatalf("expected one proof in subPath mode, got %#v", rotation.Consumers)
	}
	if !strings.Contains(strings.Join(rotation.Retire.Notes, " "), "app/migrate has finished") {
		t.Fatalf("finished Job must be noted: %v", rotation.Retire.Notes)
	}
	if rotation.ID == "" || rotation.Summary != "Rotation of prod/db started at 2026-11-02T10:00:00Z. 1 of 1 ExternalSecrets updated. 0 of 1 workloads adopted (D). Retiring the old version (AWSPREVIOUS) is not recommended yet." {
		t.Fatalf("unexpected id or summary: %q %q", rotation.ID, rotation.Summary)
	}
}
func TestDetectT0GroupsTheLatestUpdatedEvents(t *testing.T) {
	other := model.ObjectRef{Kind: "ExternalSecret", Namespace: "other", Name: "db"}
	stale := model.ObjectRef{Kind: "ExternalSecret", Namespace: "stale", Name: "db"}
	c := credential()
	c.Bindings = append(c.Bindings, model.Binding{ExternalSecret: other}, model.Binding{ExternalSecret: stale})

	if _, ok := DetectT0(c, map[model.ObjectRef]time.Time{}); ok {
		t.Fatal("no Updated event must mean no rotation")
	}
	updated := map[model.ObjectRef]time.Time{
		esRef: t0.Add(2 * time.Minute),
		other: t0,
		stale: t0.Add(-2 * time.Hour), // an older rotation, outside the window
		{Kind: "ExternalSecret", Namespace: "unrelated", Name: "db"}: t0.Add(-time.Minute),
	}
	got, ok := DetectT0(c, updated)
	if !ok || !got.Equal(t0) {
		t.Fatalf("T0 = %s %v, want %s", got, ok, t0)
	}
}

func TestDetectT0UsesTheRefreshInterval(t *testing.T) {
	billing := model.ObjectRef{Kind: "ExternalSecret", Namespace: "billing", Name: "db"}
	checkout := model.ObjectRef{Kind: "ExternalSecret", Namespace: "checkout", Name: "db"}
	c := credential()
	c.Bindings = []model.Binding{
		{ExternalSecret: billing, RefreshInterval: "1h"},
		{ExternalSecret: checkout, RefreshInterval: "1h"},
	}
	updated := map[model.ObjectRef]time.Time{billing: t0, checkout: t0.Add(45 * time.Minute)}
	got, ok := DetectT0(c, updated)
	if !ok || !got.Equal(t0) {
		t.Fatalf("T0 = %s %v, want %s", got, ok, t0)
	}
	rotation := Evaluate(Input{Credential: c, T0: got, Updated: updated, Now: t0.Add(time.Hour)})
	for _, binding := range rotation.Bindings {
		if binding.Status != "updated" {
			t.Fatalf("both bindings must be updated: %#v", rotation.Bindings)
		}
	}

	// A short interval keeps the 30 minute floor.
	c.Bindings[0].RefreshInterval, c.Bindings[1].RefreshInterval = "1m", "1m"
	if got, _ := DetectT0(c, updated); !got.Equal(t0.Add(45 * time.Minute)) {
		t.Fatalf("T0 = %s, want the newest event", got)
	}
}

func TestLiveRotationWithoutVersions(t *testing.T) {
	updated := map[model.ObjectRef]time.Time{esRef: t0}
	if Live(credential(envConsumer()), map[model.ObjectRef]time.Time{}, nil, 0, t0) != nil {
		t.Fatal("no Updated event must give no rotation")
	}
	rotation := Live(credential(envConsumer()), updated,
		map[model.ObjectRef]Observation{apiRef: {OldestReadyPodStart: ptr(t0.Add(-2 * time.Minute)), RolloutComplete: true, ObservedAt: t0.Add(time.Minute)}},
		0, t0.Add(time.Minute))
	if rotation == nil || !rotation.T0.Equal(t0) || rotation.NewVersion != "" || rotation.OldVersion != "" || rotation.ID == "" {
		t.Fatalf("unexpected live rotation: %#v", rotation)
	}
	if rotation.State != "CONSUMERS_PENDING" || rotation.Consumers[0].Status != "pending_restart" || rotation.Consumers[0].Grade != "D" {
		t.Fatalf("an env consumer with pods from before the update must be pending restart: %#v", rotation.Consumers)
	}
	notes := strings.Join(rotation.Retire.Notes, " ")
	if !strings.Contains(notes, "provider version is unknown") || rotation.Retire.Recommended {
		t.Fatalf("empty versions must be explained and block retire: %#v", rotation.Retire)
	}
}
