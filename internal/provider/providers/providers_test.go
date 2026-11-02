package providers

import (
	"context"
	"reflect"
	"testing"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	"github.com/riseagain-digital/rotaseer/internal/provider"
)

func TestDefault(t *testing.T) {
	registry := Default()
	if got, want := registry.Names(), []string{"aws", "azure", "fake", "gcp", "vault"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("names: %v", got)
	}
	built, err := registry.Build(context.Background(), provider.Source{Spec: v1alpha1.ProviderSpec{Fake: &v1alpha1.FakeProvider{}}}, nil)
	if err != nil || built == nil {
		t.Fatalf("fake: %v", err)
	}
	_, err = registry.Build(context.Background(), provider.Source{Spec: v1alpha1.ProviderSpec{AWS: &v1alpha1.AWSProvider{}}}, nil)
	if provider.CategoryOf(err) != provider.Invalid {
		t.Errorf("aws without region: %v", err)
	}
}

func TestVaultHTTP(t *testing.T) {
	spec := v1alpha1.ProviderSpec{Vault: &v1alpha1.VaultProvider{Server: "http://vault:8200", Auth: v1alpha1.VaultAuth{TokenSecretRef: &v1alpha1.SecretKeyRef{Name: "a", Key: "b"}}}}
	if _, err := Default().Build(context.Background(), provider.Source{Spec: spec}, nil); provider.CategoryOf(err) != provider.Invalid {
		t.Errorf("http vault accepted by default: %v", err)
	}
	if _, err := New(Options{AllowHTTPVault: true}).Build(context.Background(), provider.Source{Spec: spec}, nil); err != nil {
		t.Errorf("http vault with AllowHTTPVault: %v", err)
	}
}
