package analyzer

import (
	"testing"

	"github.com/Rotaseer/Controller/internal/model"
)

func TestBindingsCarryManagedBy(t *testing.T) {
	managed := testSynced("checkout", "orders-db", "Auto", clusterAWS, "prod/orders-db")
	managed.ManagedBy = "Argo CD"
	plain := testSynced("billing", "orders-db", "Manual", clusterAWS, "prod/orders-db")
	credential := onlyCredential(t, Inventory{
		Sources:       []model.Source{awsSource("ClusterSecretSource", "", "aws-prod")},
		SyncedSecrets: []model.SyncedSecret{managed, plain},
	})
	got := map[string]string{}
	for _, binding := range credential.Bindings {
		got[binding.ExternalSecret.Namespace] = binding.ManagedBy
	}
	if got["checkout"] != "Argo CD" || got["billing"] != "" {
		t.Fatalf("unexpected managedBy per binding: %v", got)
	}

	external := testES("legacy", "partner-webhook", testRef("prod/partner"))
	external.ManagedBy = "Flux"
	esoCredential := onlyCredential(t, Inventory{ExternalSecrets: []model.ExternalSecret{external}, Stores: []model.Store{testStore()}})
	if esoCredential.Bindings[0].ManagedBy != "Flux" {
		t.Fatalf("ExternalSecret binding lost managedBy: %#v", esoCredential.Bindings[0])
	}
}
