package analyzer

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/riseagain-digital/rotaseer/internal/model"
)

// syncedRules are the binding rules for a SyncedSecret. A SyncedSecret always
// refreshes on a timer, so there is no CreatedOnce or OnChange case.
func (p *planner) syncedRules(binding model.Binding) {
	ss := binding.ExternalSecret
	describe := fmt.Sprintf("kubectl describe syncedsecret %s -n %s", ss.Name, ss.Namespace)
	switch {
	case binding.SyncState == "failed" && binding.SyncReason == "TargetNotOwned":
		// R1
		p.raise(VerdictBlocked, "Secret "+ss.Namespace+"/"+binding.TargetSecret+" exists and is not managed by Rotaseer, so "+ss.Namespace+"/"+ss.Name+" cannot write it.")
		p.fixes = append(p.fixes, model.PlanStep{Kind: "fix", Target: ss, Command: describe,
			Reason: "The controller never overwrites a Secret it does not own. Delete that Secret, or point spec.target.name to a new name."})
	case binding.SyncState == "failed":
		// R1
		p.raise(VerdictBlocked, "Sync is failing for "+ss.Namespace+"/"+ss.Name+". Fix sync first.")
		reason := "The controller reports Ready=False. A new value would not reach the Secret."
		if binding.SyncReason != "" {
			reason = "The controller reports Ready=False (" + binding.SyncReason + "). A new value would not reach the Secret."
		}
		p.fixes = append(p.fixes, model.PlanStep{Kind: "fix", Target: ss, Command: describe, Reason: reason})
	case binding.StoreState == "failed":
		// R1
		p.raise(VerdictBlocked, "The source "+p.credential.Key.StoreRef+" is not Ready. Fix sync first.")
		if p.once("fix-store") {
			p.fixes = append(p.fixes, model.PlanStep{Kind: "fix", Target: storeObject(p.credential.Key.StoreRef), Command: storeCommand(p.credential.Key.StoreRef),
				Reason: "The source reports Ready=False. No SyncedSecret can read the new value."})
		}
	case binding.SyncState != "healthy" && p.credential.Resolution == "resolved":
		p.raise(VerdictUnknown, "Sync state of "+ss.Namespace+"/"+ss.Name+" is unknown. The controller has not reported on it yet.")
	}

	if pin := binding.VersionPin; pin != "" && !floatingPin(p.credential.Key.Provider, pin) {
		// R3
		p.raise(VerdictBlocked, ss.Namespace+"/"+ss.Name+" is pinned to version "+pin+", so it will not follow the new value.")
		p.fixes = append(p.fixes, model.PlanStep{
			Kind:    "fix",
			Target:  ss,
			Command: fmt.Sprintf("kubectl get syncedsecret %s -n %s -o yaml", ss.Name, ss.Namespace),
			Reason:  "Remove remoteRef.version, or bump it in Git after the new version exists.",
		})
	}

	// R6
	p.raise(VerdictNeedsSteps, "SyncedSecrets wait up to their refresh interval. Force a sync to update the Secret now.")
	if interval, err := time.ParseDuration(binding.RefreshInterval); err == nil && interval > p.stale {
		p.stale = interval
	}
	p.syncs = append(p.syncs, model.PlanStep{
		Kind:    "force_sync",
		Target:  ss,
		Command: fmt.Sprintf("kubectl annotate syncedsecret %s rotaseer.io/force-sync=$(date +%%s) --overwrite -n %s", ss.Name, ss.Namespace),
		Reason:  "Without it the Secret keeps the old value for up to " + binding.RefreshInterval + ". The controller syncs within seconds of the new annotation value.",
	})
}

// floatingPin reports a version that always points at the current value, so it
// follows a rotation like no version at all.
func floatingPin(providerName, pin string) bool {
	switch providerName {
	case "aws":
		return pin == "AWSCURRENT"
	case "gcp":
		return pin == "latest"
	}
	return false
}

func (p *planner) rotaseerRotateStep() model.PlanStep {
	key := p.credential.Key
	step := model.PlanStep{
		Kind:   "rotate_remote",
		Target: model.ObjectRef{Kind: "Credential", Name: key.Key},
		Reason: "Write the new value in the provider. The CLI prints the new version id and never prints the value.",
	}
	if p.credential.Resolution != "resolved" {
		step.Reason = "Fix the source first. Then write the new value with rotaseer put."
		return step
	}
	source := storeObject(key.StoreRef)
	command := "rotaseer put --source " + source.Kind + "/" + source.Name
	if source.Namespace != "" {
		command += " --namespace " + source.Namespace
	}
	step.Command = command + " \\\n  -f new-value.json " + key.Key
	return step
}

func (p *planner) rotaseerRetireStep() model.PlanStep {
	key := p.credential.Key
	step := model.PlanStep{
		Kind:   "retire",
		Target: model.ObjectRef{Kind: "Credential", Name: key.Key},
		Reason: "Retire the old version only after every consumer shows grade B or better and the soak time has passed. Each command can be undone.",
	}
	if p.credential.Resolution != "resolved" {
		return step
	}
	switch key.Provider {
	case "aws":
		step.Command = fmt.Sprintf("aws secretsmanager update-secret-version-stage --secret-id %s \\\n  --version-stage AWSPREVIOUS --remove-from-version-id <old-version-id> \\\n  --region %s", key.Key, key.Location)
	case "azure":
		step.Command = fmt.Sprintf("az keyvault secret set-attributes --vault-name %s --name %s \\\n  --version <old-version-id> --enabled false", azureVaultName(key.Location), key.Key)
	case "vault":
		mount := key.Mount
		if mount == "" {
			mount = "secret"
		}
		step.Command = fmt.Sprintf("vault kv delete -address=%s -mount=%s \\\n  -versions=<old-version-id> %s", key.Location, mount, key.Key)
	case "gcp":
		step.Command = fmt.Sprintf("gcloud secrets versions disable <old-version-id> \\\n  --secret=%s --project=%s", key.Key, key.Location)
	}
	return step
}

// azureVaultName takes the vault name from a vault URL such as https://name.vault.azure.net.
func azureVaultName(vaultURL string) string {
	parsed, err := url.Parse(vaultURL)
	if err != nil || parsed.Hostname() == "" {
		return "<vault-name>"
	}
	name, _, _ := strings.Cut(parsed.Hostname(), ".")
	return name
}

// migrateNote tells how to move an ESO credential to Rotaseer.
func migrateNote(credential model.Credential) string {
	note := "Imported from External Secrets Operator. Migrate it with rotaseer convert"
	if len(credential.Bindings) > 0 {
		es := credential.Bindings[0].ExternalSecret
		kind, namespace := "externalsecret", " -n "+es.Namespace
		if parent := credential.Bindings[0].Parent; parent != nil && parent.Kind == "ClusterExternalSecret" {
			kind, es, namespace = "clusterexternalsecret", *parent, ""
		}
		return note + fmt.Sprintf(": kubectl get %s %s%s -o yaml | rotaseer convert eso -. Convert its store the same way.", kind, es.Name, namespace)
	}
	return note + "."
}
