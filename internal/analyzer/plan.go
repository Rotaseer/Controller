package analyzer

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/riseagain-digital/rotaseer/internal/model"
)

const (
	VerdictSafe       = "SAFE"
	VerdictNeedsSteps = "NEEDS_STEPS"
	VerdictUnknown    = "UNKNOWN"
	VerdictBlocked    = "BLOCKED"
)

// VerdictRank orders verdicts from best to worst.
func VerdictRank(verdict string) int {
	switch verdict {
	case VerdictBlocked:
		return 3
	case VerdictUnknown:
		return 2
	case VerdictNeedsSteps:
		return 1
	default:
		return 0
	}
}

type planner struct {
	credential model.Credential
	verdict    string
	reasons    []string
	notes      []string
	fixes      []model.PlanStep
	syncs      []model.PlanStep
	restarts   []model.PlanStep
	waits      []model.PlanStep
	verifies   []model.PlanStep
	seen       map[string]struct{}
	stale      time.Duration
	unbounded  string
	autoCount  int
}

// Plan answers "can I rotate this credential now?" with a verdict and ordered human steps.
func Plan(credential model.Credential) model.RotationPlan {
	p := &planner{credential: credential, verdict: VerdictSafe, seen: map[string]struct{}{}}
	p.credentialRules()
	for _, binding := range credential.Bindings {
		p.bindingRules(binding)
	}
	for _, consumer := range uniqueWorkloads(credential.Bindings) {
		p.consumerRules(consumer)
	}
	if len(credential.Bindings) == 0 {
		// R16: nothing in the cluster reads this credential.
		p.reasons = append(p.reasons, "No SyncedSecret, ExternalSecret or workload reads this credential in the scanned namespaces.")
	}
	if credential.Origin == model.OriginESO {
		p.notes = append(p.notes, migrateNote(credential))
	}
	if namespaces := bindingNamespaces(credential.Bindings); len(namespaces) > 1 {
		// R15: steps are grouped per namespace below.
		p.notes = append(p.notes, fmt.Sprintf("Consumers span %d namespaces (%s). Steps are grouped per namespace.", len(namespaces), strings.Join(namespaces, ", ")))
	}
	// R14 needs the AWS rotation configuration (RotationLambdaARN). It is skipped until AWS metadata is connected.

	steps := append([]model.PlanStep{}, p.fixes...)
	steps = append(steps, p.rotateStep())
	steps = append(steps, sortSteps(p.syncs)...)
	steps = append(steps, sortSteps(p.restarts)...)
	steps = append(steps, sortSteps(p.waits)...)
	steps = append(steps, sortSteps(p.verifies)...)
	steps = append(steps, p.retireStep())
	for i := range steps {
		steps[i].Order = i + 1
	}
	if len(p.reasons) == 0 {
		p.reasons = append(p.reasons, "Every consumer picks up the new value on its own.")
	}
	return model.RotationPlan{
		Verdict:        p.verdict,
		Reasons:        p.reasons,
		Notes:          nonNil(p.notes),
		Steps:          steps,
		MaxStaleWindow: p.staleWindow(),
	}
}

func (p *planner) raise(verdict, reason string) {
	if VerdictRank(verdict) > VerdictRank(p.verdict) {
		p.verdict = verdict
	}
	if !contains(p.reasons, reason) {
		p.reasons = append(p.reasons, reason)
	}
}

func (p *planner) once(key string) bool {
	if _, ok := p.seen[key]; ok {
		return false
	}
	p.seen[key] = struct{}{}
	return true
}

func (p *planner) credentialRules() {
	c := p.credential
	if c.Origin == model.OriginRotaseer && c.Resolution == "missing_store" {
		// R5
		p.raise(VerdictUnknown, "The referenced source was not found, so the provider and location are unknown.")
		if len(c.Bindings) > 0 {
			ss := c.Bindings[0].ExternalSecret
			p.fixes = append(p.fixes, model.PlanStep{
				Kind:    "fix",
				Target:  storeObject(c.Key.StoreRef),
				Command: storeCommand(c.Key.StoreRef),
				Reason:  "Create the source or fix sourceRef in " + ss.Namespace + "/" + ss.Name + ".",
			})
		}
		return
	}
	switch c.Resolution {
	case "unresolved_find":
		// R5
		p.raise(VerdictUnknown, "A dataFrom.find selector matches keys by pattern. Without provider access Rotaseer cannot tell which keys it reads.")
	case "missing_store":
		// R5
		p.raise(VerdictUnknown, "The referenced store was not found, so the provider and region are unknown.")
		if len(c.Bindings) > 0 {
			es := c.Bindings[0].ExternalSecret
			p.fixes = append(p.fixes, model.PlanStep{
				Kind:    "fix",
				Target:  storeObject(c.Key.StoreRef),
				Command: storeCommand(c.Key.StoreRef),
				Reason:  "Create the store or fix the store reference in " + es.Namespace + "/" + es.Name + ".",
			})
		}
	}
	for _, producer := range c.Producers {
		// R4
		p.raise(VerdictBlocked, "A PushSecret writes this key. A manual new value would be overwritten.")
		p.fixes = append(p.fixes, model.PlanStep{
			Kind:    "fix",
			Target:  producer.PushSecret,
			Command: fmt.Sprintf("kubectl get pushsecret %s -n %s -o yaml", producer.PushSecret.Name, producer.PushSecret.Namespace),
			Reason:  "Rotate at the source Secret " + producer.SourceSecret + " that this PushSecret copies. A manual PutSecretValue will be overwritten.",
		})
	}
}

func (p *planner) bindingRules(binding model.Binding) {
	if binding.ExternalSecret.Kind == "SyncedSecret" {
		p.syncedRules(binding)
		return
	}
	es := binding.ExternalSecret
	describe := fmt.Sprintf("kubectl describe externalsecret %s -n %s", es.Name, es.Namespace)
	if binding.SyncState == "failed" {
		// R1
		p.raise(VerdictBlocked, "Sync is failing for "+es.Namespace+"/"+es.Name+". Fix sync first.")
		p.fixes = append(p.fixes, model.PlanStep{Kind: "fix", Target: es, Command: describe, Reason: "ESO reports Ready=False. A new value would not reach the Secret."})
	} else if binding.StoreState == "failed" {
		// R1
		p.raise(VerdictBlocked, "The store "+p.credential.Key.StoreRef+" is not Ready. Fix sync first.")
		if p.once("fix-store") {
			p.fixes = append(p.fixes, model.PlanStep{Kind: "fix", Target: storeObject(p.credential.Key.StoreRef), Command: storeCommand(p.credential.Key.StoreRef), Reason: "The store reports Ready=False. No ExternalSecret can read the new value."})
		}
	} else if binding.SyncState != "healthy" && p.credential.Resolution == "resolved" {
		p.raise(VerdictUnknown, "Sync state of "+es.Namespace+"/"+es.Name+" is unknown.")
	}

	interval, intervalErr := time.ParseDuration(binding.RefreshInterval)
	switch {
	case strings.EqualFold(binding.RefreshPolicy, "CreatedOnce"), strings.EqualFold(binding.RefreshPolicy, "Periodic") && intervalErr == nil && interval == 0:
		// R2
		p.raise(VerdictBlocked, es.Namespace+"/"+es.Name+" never syncs again after creation.")
		p.unbounded = "Unbounded. An ExternalSecret never refreshes on its own."
		p.addRefreshFix(binding)
	case strings.EqualFold(binding.RefreshPolicy, "OnChange"):
		// R7
		p.raise(VerdictNeedsSteps, "OnChange ExternalSecrets do not refresh when the remote value changes, so a force-sync is required.")
		if p.unbounded == "" {
			p.unbounded = "Unbounded until force-sync. OnChange does not react to remote changes."
		}
		p.addSync(binding, "OnChange only syncs when the ExternalSecret changes. The annotation triggers that.")
	default:
		// R6
		p.raise(VerdictNeedsSteps, "Periodic ExternalSecrets wait up to their refresh interval. Force-sync to update the Secret now.")
		if intervalErr == nil && interval > p.stale {
			p.stale = interval
		}
		p.addSync(binding, "Without it the Secret keeps the old value for up to "+binding.RefreshInterval+".")
	}

	if pin := binding.VersionPin; pin != "" && !(strings.HasPrefix(p.credential.Key.Provider, "aws-") && pin == "AWSCURRENT") {
		// R3
		p.raise(VerdictBlocked, es.Namespace+"/"+es.Name+" is pinned to version "+pin+", so it will not follow the new value.")
		p.fixes = append(p.fixes, model.PlanStep{
			Kind:    "fix",
			Target:  es,
			Command: fmt.Sprintf("kubectl get externalsecret %s -n %s -o yaml", es.Name, es.Namespace),
			Reason:  "Remove the version pin, or bump it in Git after the new version exists.",
		})
	}
}

// workloadView merges every consumer entry of one workload across bindings.
type workloadView struct {
	ref       model.ObjectRef
	modes     map[string]bool
	hint      string
	verifyURL string
	running   bool
	// auto is true when every binding the workload reads has rollout Auto.
	auto bool
}

func uniqueWorkloads(bindings []model.Binding) []workloadView {
	byRef := map[model.ObjectRef]*workloadView{}
	var order []model.ObjectRef
	for _, binding := range bindings {
		for _, consumer := range binding.Consumers {
			view, ok := byRef[consumer.Workload]
			if !ok {
				view = &workloadView{ref: consumer.Workload, modes: map[string]bool{}, hint: consumer.ReloadHint, verifyURL: consumer.VerifyURL, running: consumer.Running, auto: true}
				byRef[consumer.Workload] = view
				order = append(order, consumer.Workload)
			}
			view.modes[consumer.Mode] = true
			view.auto = view.auto && binding.Rollout == "Auto"
		}
	}
	sort.Slice(order, func(i, j int) bool { return objectLess(order[i], order[j]) })
	views := make([]workloadView, 0, len(order))
	for _, ref := range order {
		views = append(views, *byRef[ref])
	}
	return views
}

func (p *planner) consumerRules(w workloadView) {
	name := w.ref.Namespace + "/" + w.ref.Name
	needsRestart := w.modes["env"] || w.modes["envFrom"] || w.modes["subPath"] || (w.modes["volume"] && w.hint != "hot")

	switch w.ref.Kind {
	case "CronJob":
		// R13
		p.notes = append(p.notes, "CronJob "+name+": the next run picks up the new value after sync.")
		return
	case "Pod", "Job":
		if !w.running {
			p.notes = append(p.notes, w.ref.Kind+" "+name+" has finished. It holds no running copy of the value.")
			return
		}
		if needsRestart {
			// R12
			p.raise(VerdictBlocked, w.ref.Kind+" "+name+" has no controller to restart.")
			command := fmt.Sprintf("kubectl delete pod %s -n %s", w.ref.Name, w.ref.Namespace)
			if w.ref.Kind == "Job" {
				command = fmt.Sprintf("kubectl wait --for=condition=complete job/%s -n %s --timeout=1h", w.ref.Name, w.ref.Namespace)
			}
			p.fixes = append(p.fixes, model.PlanStep{Kind: "fix", Target: w.ref, Command: command, Reason: "No controller to restart. Wait for completion or delete it manually."})
			return
		}
	}

	if w.modes["csi"] {
		p.raise(VerdictUnknown, name+" uses the Secret for a CSI driver. Rotaseer cannot tell when the driver reads it again.")
	}
	if w.modes["imagePull"] && len(w.modes) == 1 {
		p.notes = append(p.notes, name+" uses the Secret to pull images. Only new pods read it.")
		return
	}

	controlled := w.ref.Kind == "Deployment" || w.ref.Kind == "StatefulSet" || w.ref.Kind == "DaemonSet"
	if w.auto && controlled && (needsRestart || w.modes["volume"]) {
		// The controller restarts this workload after the sync, so there is no manual step.
		p.autoCount++
		p.notes = append(p.notes, "Rotaseer restarts "+strings.ToLower(w.ref.Kind)+" "+name+" after the sync, because its SyncedSecret uses rollout Auto. "+
			"If the controller runs with rollout turned off it emits a RolloutDisabled event. Restart it by hand then.")
	} else if needsRestart {
		// R8, R9, R11
		reason := restartReason(w)
		p.raise(VerdictNeedsSteps, reason)
		step := model.PlanStep{
			Kind:    "restart",
			Target:  w.ref,
			Command: fmt.Sprintf("kubectl rollout restart %s/%s -n %s", strings.ToLower(w.ref.Kind), w.ref.Name, w.ref.Namespace),
			Reason:  reason + " Restart after force-sync updates the Secret.",
		}
		if w.hint == "reloader" {
			step.Automatic = true
			step.Reason = "If Reloader runs in this cluster it restarts this workload after the Secret changes. Verification confirms it."
		}
		p.restarts = append(p.restarts, step)
	} else if w.modes["volume"] {
		// R10
		p.raise(VerdictNeedsSteps, "Mounted Secret files update after the kubelet sync period. The app reload is unproven without a verify URL.")
		p.waits = append(p.waits, model.PlanStep{
			Kind:    "wait_propagation",
			Target:  w.ref,
			Command: "sleep 120",
			Reason:  "The kubelet updates mounted Secret files after its sync period plus cache TTL, about 1 to 2 minutes.",
		})
	}

	verify := model.PlanStep{Kind: "verify", Target: w.ref}
	switch {
	case w.verifyURL != "":
		verify.Command = "curl -fsS " + w.verifyURL
		verify.Reason = "The app check proves it authenticates with the current credential."
	case !needsRestart && w.modes["volume"] && !(w.auto && controlled):
		verify.Reason = "Pods do not restart, so rollout status proves nothing here. The app reload is unproven until you add a rotaseer.io/verify URL."
	case controlled:
		verify.Command = fmt.Sprintf("kubectl rollout status %s/%s -n %s --timeout=5m", strings.ToLower(w.ref.Kind), w.ref.Name, w.ref.Namespace)
		verify.Reason = "This proves new pods are running. It does not prove the app authenticated."
	default:
		return
	}
	p.verifies = append(p.verifies, verify)
}

func restartReason(w workloadView) string {
	switch {
	case w.modes["subPath"]:
		return "A subPath mount never receives Secret updates, so the file keeps the old value until the pod restarts."
	case w.modes["env"], w.modes["envFrom"]:
		return "Environment variables are read at container start, so running pods keep the old value until they restart."
	default:
		return "The mounted file updates, but the app is not marked to reload it (rotaseer.io/reload=hot), so restart to be sure."
	}
}

// addSync adds a force-sync for one binding. ExternalSecrets created by the same
// ClusterExternalSecret share one step on the parent, because the parent removes
// annotations set on its children.
func (p *planner) addSync(binding model.Binding, reason string) {
	parent := binding.Parent
	if parent == nil || parent.Kind != "ClusterExternalSecret" {
		p.syncs = append(p.syncs, forceSync(binding.ExternalSecret, reason))
		return
	}
	if !p.once("parent-sync/" + parent.Name) {
		return
	}
	p.syncs = append(p.syncs, model.PlanStep{
		Kind:   "force_sync",
		Target: *parent,
		Command: fmt.Sprintf(`kubectl patch clusterexternalsecret %s --type merge \
  -p '{"spec":{"externalSecretMetadata":{"annotations":{"force-sync":"'$(date +%%s)'"}}}}'`, parent.Name),
		Reason: fmt.Sprintf("ClusterExternalSecret %s owns %s. It removes an annotation set on a child within seconds, so set it on the parent, which copies it to every child. ",
			parent.Name, p.children(*parent)) + reason,
	})
}

// addRefreshFix turns on periodic refresh. A ClusterExternalSecret resets the spec of
// the ExternalSecrets it owns, so the patch goes on the parent, once per parent.
func (p *planner) addRefreshFix(binding model.Binding) {
	es := binding.ExternalSecret
	parent := binding.Parent
	if parent == nil || parent.Kind != "ClusterExternalSecret" {
		p.fixes = append(p.fixes, model.PlanStep{
			Kind:   "fix",
			Target: es,
			Command: fmt.Sprintf(`kubectl patch externalsecret %s -n %s --type merge \
  -p '{"spec":{"refreshPolicy":"Periodic","refreshInterval":"1h"}}'`, es.Name, es.Namespace),
			Reason: "It never re-syncs, so the new value never arrives. Change the refresh policy in Git, or recreate the ExternalSecret.",
		})
		return
	}
	if !p.once("parent-refresh/" + parent.Name) {
		return
	}
	p.fixes = append(p.fixes, model.PlanStep{
		Kind:   "fix",
		Target: *parent,
		Command: fmt.Sprintf(`kubectl patch clusterexternalsecret %s --type merge \
  -p '{"spec":{"externalSecretSpec":{"refreshPolicy":"Periodic","refreshInterval":"1h"}}}'`, parent.Name),
		Reason: fmt.Sprintf("ClusterExternalSecret %s owns %s and resets their spec, so a patch on an ExternalSecret does not stick. Patch the parent, and make the same change in Git.",
			parent.Name, p.children(*parent)),
	})
}

// children lists the ExternalSecrets of this credential that a parent owns.
func (p *planner) children(parent model.ObjectRef) string {
	var names []string
	for _, other := range p.credential.Bindings {
		if other.Parent != nil && *other.Parent == parent {
			names = append(names, other.ExternalSecret.Namespace+"/"+other.ExternalSecret.Name)
		}
	}
	return joinAnd(names)
}

// joinAnd writes a, b and c.
func joinAnd(values []string) string {
	if len(values) < 2 {
		return strings.Join(values, "")
	}
	return strings.Join(values[:len(values)-1], ", ") + " and " + values[len(values)-1]
}

func forceSync(es model.ObjectRef, reason string) model.PlanStep {
	return model.PlanStep{
		Kind:    "force_sync",
		Target:  es,
		Command: fmt.Sprintf("kubectl annotate externalsecret %s force-sync=$(date +%%s) --overwrite -n %s", es.Name, es.Namespace),
		Reason:  reason,
	}
}

func (p *planner) rotateStep() model.PlanStep {
	if p.credential.Origin == model.OriginRotaseer {
		return p.rotaseerRotateStep()
	}
	key := p.credential.Key
	step := model.PlanStep{
		Kind:   "rotate_remote",
		Target: model.ObjectRef{Kind: "Credential", Name: key.Key},
		Reason: "Write the new value in the provider. ESO reads it on its next sync. The Rotaseer server never reads or writes values.",
	}
	switch {
	case p.credential.Resolution == "unresolved_find":
		step.Reason = "Find out which keys the selector matches, then rotate each one. The Rotaseer server never reads or writes values."
	case key.Provider == "aws-secretsmanager":
		step.Command = fmt.Sprintf("aws secretsmanager put-secret-value --secret-id %s \\\n  --secret-string file://new-secret.json \\\n  --region %s", key.Key, key.Region)
	case key.Provider == "aws-parameterstore":
		step.Command = fmt.Sprintf("aws ssm put-parameter --name %s --type SecureString \\\n  --value file://new-value.txt --overwrite \\\n  --region %s", key.Key, key.Region)
	case key.Provider == "vault":
		step.Command = fmt.Sprintf("vault kv put %s @new-secret.json", key.Key)
	default:
		step.Reason = "Write the new value with the " + key.Provider + " provider tools. The Rotaseer server never reads or writes values."
	}
	return step
}

func (p *planner) retireStep() model.PlanStep {
	if p.credential.Origin == model.OriginRotaseer {
		return p.rotaseerRetireStep()
	}
	key := p.credential.Key
	step := model.PlanStep{
		Kind:   "retire",
		Target: model.ObjectRef{Kind: "Credential", Name: key.Key},
		Reason: "Retire the old version only after every consumer shows grade B or better and the soak time has passed.",
	}
	if key.Provider == "aws-secretsmanager" && p.credential.Resolution == "resolved" {
		step.Command = fmt.Sprintf("aws secretsmanager update-secret-version-stage --secret-id %s \\\n  --version-stage AWSPREVIOUS --remove-from-version-id <old-version-id> \\\n  --region %s", key.Key, key.Region)
	}
	return step
}

func (p *planner) staleWindow() string {
	if p.unbounded != "" {
		return p.unbounded
	}
	if len(p.credential.Bindings) == 0 {
		return "None. Nothing in the cluster reads this credential."
	}
	window := "Up to " + shortDuration(p.stale) + " without force-sync"
	if len(p.restarts) > 0 || p.autoCount > 0 {
		window += ", plus restart time"
	}
	if len(p.waits) > 0 {
		window += ", plus kubelet propagation"
	}
	return window
}

// shortDuration prints 1h instead of 1h0m0s.
func shortDuration(d time.Duration) string {
	if d <= 0 {
		return "the refresh interval"
	}
	text := d.String()
	if strings.HasSuffix(text, "m0s") {
		text = strings.TrimSuffix(text, "0s")
	}
	if strings.HasSuffix(text, "h0m") {
		text = strings.TrimSuffix(text, "0m")
	}
	return text
}

func sortSteps(steps []model.PlanStep) []model.PlanStep {
	sort.SliceStable(steps, func(i, j int) bool { return objectLess(steps[i].Target, steps[j].Target) })
	return steps
}

func bindingNamespaces(bindings []model.Binding) []string {
	var namespaces []string
	for _, binding := range bindings {
		if !contains(namespaces, binding.ExternalSecret.Namespace) {
			namespaces = append(namespaces, binding.ExternalSecret.Namespace)
		}
	}
	sort.Strings(namespaces)
	return namespaces
}

func storeObject(storeRef string) model.ObjectRef {
	parts := strings.Split(storeRef, "/")
	if len(parts) == 3 {
		return model.ObjectRef{Kind: parts[0], Namespace: parts[1], Name: parts[2]}
	}
	if len(parts) == 2 {
		return model.ObjectRef{Kind: parts[0], Name: parts[1]}
	}
	return model.ObjectRef{Kind: "SecretStore", Name: storeRef}
}

func storeCommand(storeRef string) string {
	store := storeObject(storeRef)
	if store.Namespace == "" {
		return "kubectl describe " + strings.ToLower(store.Kind) + " " + store.Name
	}
	return "kubectl describe " + strings.ToLower(store.Kind) + " " + store.Name + " -n " + store.Namespace
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
