package dependency

import (
	"testing"

	"github.com/riseagain-digital/credential-rotation-readiness-poc/internal/model"
)

func TestBuildMatchesWithinNamespaceAndReportsOrphans(t *testing.T) {
	externalSecrets := []model.ExternalSecret{{Namespace: "payments", Name: "db", TargetSecret: "db-auth"}}
	workloads := []model.Workload{
		{Kind: "Deployment", Namespace: "payments", Name: "checkout", SecretReferences: []model.SecretReference{{SecretName: "db-auth", Mechanism: "environment"}}},
		{Kind: "Deployment", Namespace: "other", Name: "checkout", SecretReferences: []model.SecretReference{{SecretName: "db-auth", Mechanism: "environment"}}},
	}
	dependencies := Build(externalSecrets, workloads)
	if len(dependencies) != 2 {
		t.Fatalf("expected dependency plus namespace-local orphan, got %#v", dependencies)
	}
	var linked, orphan model.Dependency
	for _, dependency := range dependencies {
		if dependency.Namespace == "payments" {
			linked = dependency
		}
		if dependency.Namespace == "other" {
			orphan = dependency
		}
	}
	if linked.MissingExternalSecret || linked.ExternalSecretName != "db" || len(linked.Workloads) != 1 || linked.Workloads[0].Name != "checkout" {
		t.Fatalf("unexpected linked graph edge: %#v", linked)
	}
	if !orphan.MissingExternalSecret || len(orphan.Workloads) != 1 {
		t.Fatalf("unexpected orphan graph edge: %#v", orphan)
	}
}
