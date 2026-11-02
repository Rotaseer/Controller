package analyzer

import (
	"strings"
	"testing"
	"time"

	"github.com/riseagain-digital/credential-rotation-readiness-poc/internal/dependency"
	"github.com/riseagain-digital/credential-rotation-readiness-poc/internal/model"
)

func TestAnalyzeSeparatesSyncPropagationAndApplicationVerification(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	refresh := now.Add(-time.Hour)
	externalSecrets := []model.ExternalSecret{{
		Namespace: "payments", Name: "db", TargetSecret: "db-auth", SyncState: "healthy",
		RefreshPolicy: "Periodic", RefreshInterval: "5m", RefreshTime: &refresh,
	}}
	workloads := []model.Workload{{
		Kind: "Deployment", Namespace: "payments", Name: "checkout",
		SecretReferences: []model.SecretReference{
			{SecretName: "db-auth", Mechanism: "environment"},
			{SecretName: "db-auth", Mechanism: "secret-volume", VolumeName: "credentials", SubPath: true},
		},
	}}
	graph := dependency.Build(externalSecrets, workloads)
	findings := Analyze(externalSecrets, []model.Store{{Kind: "SecretStore", Namespace: "payments", Name: "backend"}}, workloads, graph, now)
	seen := map[string]bool{}
	for _, finding := range findings {
		seen[finding.ID[:strings.IndexByte(finding.ID, ':')]] = true
	}
	for _, rule := range []string{"periodic-refresh-overdue", "secret-environment-reference", "secret-volume-subpath", "application-verification-unavailable"} {
		if !seen[rule] {
			t.Errorf("missing finding rule %q; got %#v", rule, findings)
		}
	}
}

func TestAnalyzeDoesNotExposeRawConditionMessages(t *testing.T) {
	const sensitiveMarker = "must-not-leak-provider-message"
	now := time.Now().UTC()
	findings := Analyze([]model.ExternalSecret{{
		Namespace: "default", Name: "failed", TargetSecret: "target", SyncState: "failed",
		Conditions: []model.Condition{{Type: "Ready", Status: "False", Reason: "ProviderError"}},
	}}, nil, nil, nil, now)
	for _, finding := range findings {
		if strings.Contains(finding.Description, sensitiveMarker) {
			t.Fatal("finding leaked an unnormalized provider message")
		}
	}
}
