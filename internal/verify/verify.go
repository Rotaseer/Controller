// Package verify grades how well each consumer adopted a rotated credential.
// It is a pure function of its inputs: no watchers, no storage, no provider calls.
package verify

import (
	"crypto/sha256"
	"encoding/base32"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/riseagain-digital/rotaseer/internal/model"
)

const (
	DefaultPropagation = 2 * time.Minute
	DefaultSoak        = 24 * time.Hour
	// RotationWindow is the smallest window that groups Updated events into one rotation.
	RotationWindow = 30 * time.Minute
	// rotationMargin covers reconcile jitter on top of the refresh interval.
	rotationMargin = 15 * time.Minute
	// defaultRefresh is the ESO default refresh interval.
	defaultRefresh = time.Hour
)

// Observation is what the cluster showed for one workload after the rotation.
type Observation struct {
	OldestReadyPodStart *time.Time
	NewestPodStart      *time.Time // used for CronJobs, whose pods are not long running
	RolloutComplete     bool
	LastReloadedAt      *time.Time // Reloader last-reloaded-from time
	RestartedAt         *time.Time // rotaseer.io/restarted-at, set by the Rotaseer controller
	VerifyStatus        int        // HTTP status from the rotaseer.io/verify URL, 0 when not checked
	VerifyCheckedAt     *time.Time
	ObservedAt          time.Time // when this state was seen
}

type Input struct {
	Credential model.Credential
	T0         time.Time
	NewVersion string
	OldVersion string
	// Updated holds the ESO Updated event time per ExternalSecret, or the time
	// a SyncedSecret first synced the new version.
	Updated map[model.ObjectRef]time.Time
	// Versions holds the provider version each SyncedSecret holds now.
	Versions map[model.ObjectRef]string
	// RefreshTimes holds status.refreshTime per ExternalSecret. It is weak proof only.
	RefreshTimes           map[model.ObjectRef]time.Time
	Consumers              map[model.ObjectRef]Observation
	OldVersionLastAccessed *time.Time
	Soak                   time.Duration
	Propagation            time.Duration
	Now                    time.Time
}

type syncProof struct {
	at   time.Time
	weak bool
}

// Evaluate returns the rotation state, a proof per consumer and a retire decision.
func Evaluate(in Input) model.Rotation {
	if in.Propagation <= 0 {
		in.Propagation = DefaultPropagation
	}
	if in.Soak <= 0 {
		in.Soak = DefaultSoak
	}
	rotation := model.Rotation{
		ID:           rotationID(in),
		CredentialID: in.Credential.ID,
		T0:           in.T0,
		NewVersion:   in.NewVersion,
		OldVersion:   in.OldVersion,
		Bindings:     []model.BindingProof{},
		Consumers:    []model.ConsumerProof{},
		EvaluatedAt:  in.Now,
	}

	synced := map[model.ObjectRef]syncProof{}
	pendingSync, updatedCount := 0, 0
	for _, binding := range in.Credential.Bindings {
		proof := model.BindingProof{ExternalSecret: binding.ExternalSecret, Status: "pending_sync", Version: in.Versions[binding.ExternalSecret]}
		if at, ok := in.Updated[binding.ExternalSecret]; ok && !at.Before(in.T0) {
			at := at
			proof.Status, proof.UpdatedAt = "updated", &at
			synced[binding.ExternalSecret] = syncProof{at: at}
			updatedCount++
		} else if at, ok := in.RefreshTimes[binding.ExternalSecret]; ok && at.After(in.T0) {
			at := at
			proof.Status, proof.UpdatedAt = "weak_sync", &at
			synced[binding.ExternalSecret] = syncProof{at: at, weak: true}
		} else {
			pendingSync++
		}
		rotation.Bindings = append(rotation.Bindings, proof)
	}

	var notes []string
	for _, consumer := range workloads(in.Credential.Bindings) {
		if consumer.skipNote != "" {
			notes = append(notes, consumer.skipNote)
			continue
		}
		rotation.Consumers = append(rotation.Consumers, grade(in, consumer, synced))
	}

	switch {
	case in.NewVersion == "" && rotaseer(in):
		notes = append(notes, "This provider gave no version id. T0 is the earliest sync that changed the Secret.")
	case in.NewVersion == "":
		notes = append(notes, "The provider version is unknown without AWS metadata. T0 is the earliest ESO Updated event of this rotation.")
	}
	rotation.Retire = retire(in, rotation, notes)
	rotation.State = state(rotation, pendingSync)
	rotation.Summary = summary(in.Credential, rotation, updatedCount)
	return rotation
}

// DetectT0 finds the latest rotation of a credential from the ESO Updated events of its bindings.
// The rotation is the group of latest Updated events that fall within the rotation window of the newest one.
// Each ExternalSecret refreshes on its own schedule, so the window is the largest refresh interval
// plus a margin, and never less than RotationWindow.
// T0 is the earliest event in that group. It returns false when no binding has an Updated event.
func DetectT0(credential model.Credential, updated map[model.ObjectRef]time.Time) (time.Time, bool) {
	var times []time.Time
	for _, binding := range credential.Bindings {
		if at, ok := updated[binding.ExternalSecret]; ok {
			times = append(times, at)
		}
	}
	if len(times) == 0 {
		return time.Time{}, false
	}
	newest := times[0]
	for _, at := range times {
		if at.After(newest) {
			newest = at
		}
	}
	window := rotationWindow(credential.Bindings)
	t0 := newest
	for _, at := range times {
		if !at.Before(newest.Add(-window)) && at.Before(t0) {
			t0 = at
		}
	}
	return t0, true
}

func rotationWindow(bindings []model.Binding) time.Duration {
	longest := time.Duration(0)
	for _, binding := range bindings {
		interval, err := time.ParseDuration(binding.RefreshInterval)
		if err != nil || interval <= 0 {
			interval = defaultRefresh
		}
		if interval > longest {
			longest = interval
		}
	}
	return max(longest+rotationMargin, RotationWindow)
}

// Live grades the latest rotation of a credential from cluster signals only.
// Without provider metadata the versions stay empty and T0 comes from DetectT0.
// It returns nil when no rotation was seen.
func Live(credential model.Credential, updated map[model.ObjectRef]time.Time, consumers map[model.ObjectRef]Observation, soak time.Duration, now time.Time) *model.Rotation {
	t0, ok := DetectT0(credential, updated)
	if !ok {
		return nil
	}
	rotation := Evaluate(Input{Credential: credential, T0: t0, Updated: updated, Consumers: consumers, Soak: soak, Now: now})
	return &rotation
}

type workload struct {
	ref       model.ObjectRef
	mode      string
	hot       bool
	verifyURL string
	bindings  []model.ObjectRef
	skipNote  string
}

// modeRank orders modes from the hardest to adopt to the easiest.
var modeRank = map[string]int{"subPath": 0, "env": 1, "envFrom": 2, "volume": 3, "csi": 4, "imagePull": 5}

func workloads(bindings []model.Binding) []workload {
	byRef := map[model.ObjectRef]*workload{}
	var order []model.ObjectRef
	for _, binding := range bindings {
		for _, consumer := range binding.Consumers {
			w, ok := byRef[consumer.Workload]
			if !ok {
				w = &workload{ref: consumer.Workload, mode: consumer.Mode, hot: consumer.ReloadHint == "hot", verifyURL: consumer.VerifyURL}
				byRef[consumer.Workload] = w
				order = append(order, consumer.Workload)
				if (consumer.Workload.Kind == "Job" || consumer.Workload.Kind == "Pod") && !consumer.Running {
					w.skipNote = consumer.Workload.Kind + " " + name(consumer.Workload) + " has finished and holds no running copy of the old value."
				}
			}
			if modeRank[consumer.Mode] < modeRank[w.mode] {
				w.mode = consumer.Mode
			}
			if !containsRef(w.bindings, binding.ExternalSecret) {
				w.bindings = append(w.bindings, binding.ExternalSecret)
			}
		}
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].Namespace != order[j].Namespace {
			return order[i].Namespace < order[j].Namespace
		}
		return order[i].Name < order[j].Name
	})
	result := make([]workload, 0, len(order))
	for _, ref := range order {
		w := byRef[ref]
		if w.skipNote == "" && w.mode == "imagePull" {
			w.skipNote = name(ref) + " uses the Secret only to pull images. Running pods do not hold it."
		}
		result = append(result, *w)
	}
	return result
}

// restartSkew covers the gap between the change time the controller stamps on
// restarted-at, in whole seconds, and the sync time it records after it.
const restartSkew = 5 * time.Second

func grade(in Input, w workload, synced map[model.ObjectRef]syncProof) model.ConsumerProof {
	obs := in.Consumers[w.ref]
	observedAt := obs.ObservedAt
	if observedAt.IsZero() {
		observedAt = in.Now
	}
	proof := model.ConsumerProof{Workload: w.ref, Mode: w.mode, Evidence: []string{}, ObservedAt: observedAt}
	result := func(status, grade string, evidence ...string) model.ConsumerProof {
		proof.Status, proof.Grade = status, grade
		proof.Evidence = append(proof.Evidence, evidence...)
		return proof
	}
	adopted := func(at time.Time, grade string, evidence ...string) model.ConsumerProof {
		proof.AdoptedAt = &at
		return result("adopted", grade, evidence...)
	}

	// The workload needs every Secret it reads from this credential to be updated.
	var syncAt time.Time
	weak := false
	for _, es := range w.bindings {
		sp, ok := synced[es]
		if !ok {
			return result("pending_sync", "D", pendingSyncEvidence(in, es))
		}
		weak = weak || sp.weak
		if sp.at.After(syncAt) {
			syncAt = sp.at
		}
	}
	if weak {
		return result("unknown", "D", "Only weak sync proof: refreshTime is after the rotation, but no Updated event was seen.")
	}
	if rotaseer(in) && in.NewVersion != "" {
		proof.Evidence = append(proof.Evidence, "Secret synced version "+in.NewVersion+" at "+stamp(syncAt)+".")
	} else {
		proof.Evidence = append(proof.Evidence, "Secret updated at "+stamp(syncAt)+".")
	}
	restartedForSync := obs.RestartedAt != nil && !obs.RestartedAt.Before(syncAt.Add(-restartSkew))
	if restartedForSync {
		proof.Evidence = append(proof.Evidence, "Rotaseer restarted it at "+stamp(*obs.RestartedAt)+".")
	}

	verifiedAfter := func(at time.Time) bool {
		return obs.VerifyCheckedAt != nil && !obs.VerifyCheckedAt.Before(at) && obs.VerifyStatus >= 200 && obs.VerifyStatus < 300
	}
	if obs.VerifyCheckedAt != nil && obs.VerifyCheckedAt.After(syncAt) && (obs.VerifyStatus < 200 || obs.VerifyStatus >= 300) {
		return result("failed_check", "D", fmt.Sprintf("Verify URL returned %d at %s.", obs.VerifyStatus, stamp(*obs.VerifyCheckedAt)))
	}

	if w.ref.Kind == "CronJob" {
		if obs.NewestPodStart != nil && obs.NewestPodStart.After(syncAt) {
			return adopted(*obs.NewestPodStart, "B", "A run started at "+stamp(*obs.NewestPodStart)+", after the update.")
		}
		return result("pending_restart", "D", "Waiting for the next scheduled run.")
	}

	var adoptedAt *time.Time
	if obs.RolloutComplete && obs.OldestReadyPodStart != nil && obs.OldestReadyPodStart.After(syncAt) {
		adoptedAt = obs.OldestReadyPodStart
		proof.Evidence = append(proof.Evidence, "Oldest ready pod started at "+stamp(*adoptedAt)+", after the update.", "Rollout complete.")
	} else if obs.RolloutComplete && restartedForSync {
		// The template carries the restart made after the Secret changed and every
		// replica runs it, so no pod predates the new value. Pod start times are in
		// whole seconds and cannot show this when the restart follows within a second.
		adoptedAt = obs.RestartedAt
		proof.Evidence = append(proof.Evidence, "Every ready pod comes from that restart.", "Rollout complete.")
	} else if obs.RolloutComplete && obs.LastReloadedAt != nil && obs.LastReloadedAt.After(syncAt) {
		adoptedAt = obs.LastReloadedAt
		proof.Evidence = append(proof.Evidence, "Reloader restarted it at "+stamp(*adoptedAt)+".", "Rollout complete.")
	}
	if adoptedAt != nil {
		if verifiedAfter(*adoptedAt) {
			return adopted(*adoptedAt, "A", fmt.Sprintf("Verify URL returned %d at %s.", obs.VerifyStatus, stamp(*obs.VerifyCheckedAt)))
		}
		return adopted(*adoptedAt, "B")
	}

	if w.mode == "volume" && w.hot {
		propagated := syncAt.Add(in.Propagation)
		if verifiedAfter(propagated) {
			return adopted(propagated, "A", "Mounted file had time to update.", fmt.Sprintf("Verify URL returned %d at %s.", obs.VerifyStatus, stamp(*obs.VerifyCheckedAt)))
		}
		if in.Now.After(propagated) {
			return result("propagated_reload_unproven", "C", "The propagation window has passed. The app reload is unproven.")
		}
		return result("pending_propagation", "D", "Waiting for the kubelet to update the mounted file.")
	}

	if !obs.RolloutComplete {
		return result("pending_restart", "D", "Rollout is not complete.")
	}
	if obs.OldestReadyPodStart != nil {
		return result("pending_restart", "D", "Oldest ready pod started at "+stamp(*obs.OldestReadyPodStart)+", before the update. It still holds the old value.")
	}
	return result("pending_restart", "D", "No ready pod was observed.")
}

func retire(in Input, rotation model.Rotation, notes []string) model.RetireDecision {
	decision := model.RetireDecision{
		Blockers:               []string{},
		OldVersionLastAccessed: in.OldVersionLastAccessed,
		Notes: append(notes,
			"LastAccessedDate has day resolution only.",
			"ESO reads the value with its own role, so provider access logs cannot show which workload still uses the old version.",
		),
	}
	if rotaseer(in) {
		decision.Notes = append(notes,
			"Rotaseer knows the exact version each SyncedSecret holds. Readers outside the scanned namespaces are not seen.",
			"The controller reads the value with its own identity, so provider access logs cannot show which workload still uses the old version.",
		)
	}
	for _, binding := range rotation.Bindings {
		if binding.Status == "pending_sync" {
			decision.Blockers = append(decision.Blockers, name(binding.ExternalSecret)+" has not synced the new version.")
		}
	}
	var lastAdoption time.Time
	for _, consumer := range rotation.Consumers {
		if consumer.Grade != "A" && consumer.Grade != "B" {
			decision.Blockers = append(decision.Blockers, fmt.Sprintf("%s is at grade %s (%s).", name(consumer.Workload), consumer.Grade, strings.ReplaceAll(consumer.Status, "_", " ")))
			continue
		}
		if consumer.AdoptedAt != nil && consumer.AdoptedAt.After(lastAdoption) {
			lastAdoption = *consumer.AdoptedAt
		}
	}
	if lastAdoption.IsZero() {
		for _, binding := range rotation.Bindings {
			if binding.UpdatedAt != nil && binding.UpdatedAt.After(lastAdoption) {
				lastAdoption = *binding.UpdatedAt
			}
		}
	}
	if len(decision.Blockers) == 0 {
		if ready := lastAdoption.Add(in.Soak); in.Now.Before(ready) {
			decision.Blockers = append(decision.Blockers, "Soak time not reached. "+humanDuration(ready.Sub(in.Now))+" left.")
		}
	}
	switch {
	case in.OldVersionLastAccessed == nil && rotaseer(in):
		decision.Notes = append(decision.Notes, "Old version access is not checked. The server never calls the provider.")
	case in.OldVersionLastAccessed == nil:
		decision.Blockers = append(decision.Blockers, "Old version access is unknown. Connect AWS metadata to check LastAccessedDate.")
	case !lastAdoption.IsZero() && day(*in.OldVersionLastAccessed).After(day(lastAdoption)):
		decision.Blockers = append(decision.Blockers, "The old version was accessed on "+in.OldVersionLastAccessed.Format("2006-01-02")+", after the last adoption day.")
	}
	decision.Recommended = len(decision.Blockers) == 0
	return decision
}

func state(rotation model.Rotation, pendingSync int) string {
	if pendingSync > 0 {
		return "PENDING_SYNC"
	}
	for _, consumer := range rotation.Consumers {
		if consumer.Status == "failed_check" {
			return "STALLED"
		}
	}
	for _, consumer := range rotation.Consumers {
		if consumer.Grade != "A" && consumer.Grade != "B" {
			return "CONSUMERS_PENDING"
		}
	}
	if rotation.Retire.Recommended {
		return "RETIRE_READY"
	}
	if len(rotation.Consumers) == 0 {
		return "SYNCED"
	}
	return "VERIFIED"
}

func summary(credential model.Credential, rotation model.Rotation, updated int) string {
	if credential.Origin == model.OriginRotaseer {
		return syncedSummary(credential, rotation, updated)
	}
	adopted, grades := gradeList(rotation)
	text := fmt.Sprintf("Rotation of %s started at %s. %d of %d ExternalSecrets updated. %d of %d workloads adopted%s.",
		credential.DisplayName, stamp(rotation.T0), updated, len(rotation.Bindings), adopted, len(rotation.Consumers), grades)
	return text + retireSentence(credential, rotation)
}

func gradeList(rotation model.Rotation) (int, string) {
	adopted, grades := 0, []string{}
	for _, consumer := range rotation.Consumers {
		if consumer.Status == "adopted" {
			adopted++
		}
		grades = append(grades, consumer.Grade)
	}
	sort.Strings(grades)
	if len(grades) == 0 {
		return adopted, ""
	}
	return adopted, " (" + strings.Join(grades, ", ") + ")"
}

func syncedSummary(credential model.Credential, rotation model.Rotation, updated int) string {
	adopted, grades := gradeList(rotation)
	version := ""
	if rotation.NewVersion != "" {
		version = " to version " + rotation.NewVersion
	}
	text := fmt.Sprintf("Rotation of %s%s started at %s. %d of %d SyncedSecrets synced it. %d of %d workloads adopted%s.",
		credential.DisplayName, version, stamp(rotation.T0), updated, len(rotation.Bindings), adopted, len(rotation.Consumers), grades)
	return text + retireSentence(credential, rotation)
}

func retireSentence(credential model.Credential, rotation model.Rotation) string {
	old := "the old version"
	switch {
	case credential.Origin == model.OriginRotaseer && rotation.OldVersion != "":
		old = "version " + rotation.OldVersion
	case credential.Key.Provider == "aws-secretsmanager", credential.Key.Provider == "aws":
		old = "the old version (AWSPREVIOUS)"
	}
	if rotation.Retire.Recommended {
		return " Retiring " + old + " is recommended."
	}
	return " Retiring " + old + " is not recommended yet."
}

func rotaseer(in Input) bool { return in.Credential.Origin == model.OriginRotaseer }

func pendingSyncEvidence(in Input, ref model.ObjectRef) string {
	if !rotaseer(in) {
		return "No Updated event for " + name(ref) + " since " + stamp(in.T0) + "."
	}
	held := in.Versions[ref]
	switch {
	case held != "" && in.NewVersion != "":
		return name(ref) + " still holds version " + held + ", not " + in.NewVersion + "."
	case held != "":
		return name(ref) + " still holds version " + held + "."
	default:
		return name(ref) + " has not synced the new value since " + stamp(in.T0) + "."
	}
}

func rotationID(in Input) string {
	digest := sha256.Sum256([]byte(in.Credential.ID + "|" + in.T0.UTC().Format(time.RFC3339Nano) + "|" + in.NewVersion))
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(digest[:10]))
}

func containsRef(values []model.ObjectRef, wanted model.ObjectRef) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func name(ref model.ObjectRef) string {
	if ref.Namespace == "" {
		return ref.Name
	}
	return ref.Namespace + "/" + ref.Name
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func day(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func humanDuration(d time.Duration) string {
	d = d.Round(time.Minute)
	hours, minutes := int(d.Hours()), int(d.Minutes())%60
	switch {
	case hours > 0 && minutes > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	case hours > 0:
		return fmt.Sprintf("%dh", hours)
	default:
		return fmt.Sprintf("%dm", minutes)
	}
}
