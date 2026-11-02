package analyzer

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/riseagain-digital/credential-rotation-readiness-poc/internal/model"
)

const overdueGrace = 2 * time.Minute

func Analyze(externalSecrets []model.ExternalSecret, stores []model.Store, workloads []model.Workload, dependencies []model.Dependency, observedAt time.Time) []model.Finding {
	findings := make([]model.Finding, 0)
	storesByIdentity := make(map[string]struct{}, len(stores))
	for _, store := range stores {
		storesByIdentity[storeIdentity(store.Kind, store.Namespace, store.Name)] = struct{}{}
	}
	externalByTarget := make(map[string][]model.ExternalSecret)
	for _, externalSecret := range externalSecrets {
		externalByTarget[targetKey(externalSecret.Namespace, externalSecret.TargetSecret)] = append(externalByTarget[targetKey(externalSecret.Namespace, externalSecret.TargetSecret)], externalSecret)
		resource := externalSecret.Namespace + "/" + externalSecret.Name
		switch externalSecret.SyncState {
		case "failed":
			findings = append(findings, finding("externalsecret-sync-failed", "high", "ExternalSecret", externalSecret.Namespace, externalSecret.Name,
				"ExternalSecret synchronization failed", "ESO reports the Ready condition as False.",
				[]string{"ExternalSecret: " + resource, readyEvidence(externalSecret.Conditions)},
				"Review the ExternalSecret and its store configuration in the cluster, then confirm ESO reports Ready=True.", "high", observedAt))
		case "unknown":
			findings = append(findings, finding("externalsecret-sync-unknown", "medium", "ExternalSecret", externalSecret.Namespace, externalSecret.Name,
				"Synchronization state is unknown", "A Ready=True or Ready=False condition was not available in the discovered status.",
				[]string{"ExternalSecret: " + resource},
				"Check ESO status and confirm the installed CRD version exposes the expected condition fields.", "medium", observedAt))
		}

		if externalSecret.StoreReference.Name != "" {
			if _, exists := storesByIdentity[storeIdentity(externalSecret.StoreReference.Kind, externalSecret.StoreReference.Namespace, externalSecret.StoreReference.Name)]; !exists {
				findings = append(findings, finding("store-not-discovered", "medium", "ExternalSecret", externalSecret.Namespace, externalSecret.Name,
					"Referenced store was not discovered", "The ExternalSecret references a store that is absent from the configured discovery scope.",
					[]string{"Store kind: " + externalSecret.StoreReference.Kind, "Store name: " + externalSecret.StoreReference.Name},
					"Confirm that the store exists and that the configured namespace and RBAC scope include it.", "medium", observedAt))
			}
		}

		if strings.EqualFold(externalSecret.RefreshPolicy, "Periodic") {
			interval, err := time.ParseDuration(externalSecret.RefreshInterval)
			if err == nil && interval > 0 && externalSecret.RefreshTime != nil && observedAt.After(externalSecret.RefreshTime.Add(interval+overdueGrace)) {
				findings = append(findings, finding("periodic-refresh-overdue", "medium", "ExternalSecret", externalSecret.Namespace, externalSecret.Name,
					"Periodic refresh is overdue", "This is a timing heuristic based on the configured interval and ESO refreshTime, not proof of a provider failure.",
					[]string{"Refresh policy: Periodic", "Configured interval: " + externalSecret.RefreshInterval, "Last observed refresh: " + externalSecret.RefreshTime.Format(time.RFC3339)},
					"Check the ESO controller and store health. Treat this as an indication to investigate, not as a confirmed provider error.", "medium", observedAt))
			}
		}
	}

	knownTargets := make(map[string]struct{}, len(externalByTarget))
	for key := range externalByTarget {
		knownTargets[key] = struct{}{}
	}
	for _, workload := range workloads {
		resource := workload.Namespace + "/" + workload.Name
		hasDependency := false
		for _, reference := range workload.SecretReferences {
			key := targetKey(workload.Namespace, reference.SecretName)
			if _, exists := knownTargets[key]; exists {
				hasDependency = true
			} else {
				findings = append(findings, finding("external-secret-not-discovered", "medium", workload.Kind, workload.Namespace, workload.Name,
					"Workload references a Secret without a discovered ExternalSecret", "The workload reference is visible, but no ExternalSecret targeting this Secret was found in the configured namespaces.",
					[]string{"Secret reference: " + reference.SecretName, "Consumption mechanism: " + reference.Mechanism},
					"Confirm whether another controller or an out-of-scope ExternalSecret manages this Secret.", "medium", observedAt))
			}
			if reference.SubPath {
				findings = append(findings, finding("secret-volume-subpath", "high", workload.Kind, workload.Namespace, workload.Name,
					"Secret volume uses subPath", "Kubernetes does not automatically propagate Secret volume updates to a mount that uses subPath or subPathExpr.",
					[]string{"Secret reference: " + reference.SecretName, "Volume: " + reference.VolumeName, "Mount mechanism: " + reference.Mechanism},
					"Avoid subPath for a Secret that must update in place, or plan a controlled workload restart after the update.", "high", observedAt))
			} else if reference.Mechanism == "environment" || reference.Mechanism == "environment-from" {
				findings = append(findings, finding("secret-environment-reference", "medium", workload.Kind, workload.Namespace, workload.Name,
					"Secret is injected through an environment variable", "A running process does not receive changed Secret environment values without a new Pod.",
					[]string{"Secret reference: " + reference.SecretName, "Consumption mechanism: " + reference.Mechanism},
					"Plan a controlled rollout after ESO reports successful synchronization, then verify application behavior separately.", "high", observedAt))
			} else if reference.Mechanism == "secret-volume" || reference.Mechanism == "projected-secret-volume" {
				findings = append(findings, finding("secret-volume-reload-uncertain", "informational", workload.Kind, workload.Namespace, workload.Name,
					"Secret volume update does not confirm application reload", "Kubernetes may eventually update the mounted files, but the application must reread them.",
					[]string{"Secret reference: " + reference.SecretName, "Consumption mechanism: " + reference.Mechanism},
					"Confirm the application's reload behavior or add an application-specific verification check.", "medium", observedAt))
			}
			if reference.Mechanism == "image-pull" || reference.Mechanism == "csi-node-publish-secret" {
				findings = append(findings, finding("special-secret-reference", "informational", workload.Kind, workload.Namespace, workload.Name,
					"Secret is used by an infrastructure integration", "This reference is used by image pulling or a CSI integration and does not confirm application credential reload.",
					[]string{"Secret reference: " + reference.SecretName, "Consumption mechanism: " + reference.Mechanism},
					"Validate the integration-specific update behavior separately.", "medium", observedAt))
			}
		}
		if hasDependency {
			findings = append(findings, finding("application-verification-unavailable", "informational", workload.Kind, workload.Namespace, workload.Name,
				"Application reload and authentication are unverified", "ESO synchronization and Kubernetes workload state do not prove the application reloaded or authenticated with a new credential.",
				[]string{"Workload: " + resource, "No application-specific verification integration is configured."},
				"Add a narrowly scoped application health or authentication test before treating rotation success as verified.", "low", observedAt))
		}
		if hasDependency && workload.LastObservedPodStart != nil {
			for _, reference := range workload.SecretReferences {
				for _, externalSecret := range externalByTarget[targetKey(workload.Namespace, reference.SecretName)] {
					if externalSecret.RefreshTime != nil && workload.LastObservedPodStart.After(*externalSecret.RefreshTime) {
						findings = append(findings, finding("pod-start-after-refresh", "informational", workload.Kind, workload.Namespace, workload.Name,
							"A Pod start was observed after ESO refresh", "This is temporal evidence only; it does not prove ESO caused the start or that the application loaded the updated value.",
							[]string{"Pod start observed: " + workload.LastObservedPodStart.Format(time.RFC3339), "ESO refresh observed: " + externalSecret.RefreshTime.Format(time.RFC3339)},
							"Treat this as a timeline clue and verify application behavior with an explicit test.", "low", observedAt))
						break
					}
				}
			}
		}
	}

	_ = dependencies // The graph is built independently; findings use its source DTOs to keep lookup efficient.
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].Severity != findings[j].Severity {
			return severityRank(findings[i].Severity) < severityRank(findings[j].Severity)
		}
		if findings[i].ResourceNamespace != findings[j].ResourceNamespace {
			return findings[i].ResourceNamespace < findings[j].ResourceNamespace
		}
		if findings[i].ResourceName != findings[j].ResourceName {
			return findings[i].ResourceName < findings[j].ResourceName
		}
		return findings[i].ID < findings[j].ID
	})
	return findings
}

func finding(rule, severity, kind, namespace, name, title, description string, evidence []string, recommendation, confidence string, observedAt time.Time) model.Finding {
	digest := sha256.Sum256([]byte(strings.Join(evidence, "\x00")))
	id := fmt.Sprintf("%s:%s:%s:%s:%s", rule, namespace, kind, name, hex.EncodeToString(digest[:5]))
	return model.Finding{
		ID: id, Severity: severity, ResourceKind: kind, ResourceNamespace: namespace, ResourceName: name,
		Title: title, Description: description, Evidence: evidence, Recommendation: recommendation,
		Confidence: confidence, ObservedAt: observedAt,
	}
}

func readyEvidence(conditions []model.Condition) string {
	for _, condition := range conditions {
		if condition.Type == "Ready" {
			if condition.Reason != "" {
				return "Ready condition: " + condition.Status + " (" + condition.Reason + ")"
			}
			return "Ready condition: " + condition.Status
		}
	}
	return "Ready condition: unavailable"
}

func storeIdentity(kind, namespace, name string) string { return kind + "/" + namespace + "/" + name }
func targetKey(namespace, secretName string) string     { return namespace + "/" + secretName }

func severityRank(severity string) int {
	switch severity {
	case "critical":
		return 0
	case "high":
		return 1
	case "medium":
		return 2
	case "low":
		return 3
	default:
		return 4
	}
}
