package providers

import (
	"context"
	"reflect"
	"testing"

	"github.com/Rotaseer/Controller/api/v1alpha1"
	"github.com/Rotaseer/Controller/pkg/provider"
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

func TestLocalAWSCredentials(t *testing.T) {
	// Keep the default chain away from the shared config of the machine.
	t.Setenv("AWS_CONFIG_FILE", t.TempDir()+"/config")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", t.TempDir()+"/credentials")
	t.Setenv("AWS_PROFILE", "")
	spec := v1alpha1.ProviderSpec{AWS: &v1alpha1.AWSProvider{Region: "eu-west-1", Auth: v1alpha1.AWSAuth{SecretRef: &v1alpha1.AWSSecretRef{Name: "aws-creds", AccessKeyIDKey: "id", SecretAccessKeyKey: "secret"}}}}
	if _, err := Default().Build(context.Background(), provider.Source{Spec: spec}, provider.StaticCredentials{}); provider.CategoryOf(err) != provider.NotFound {
		t.Errorf("default reads the auth Secret: %v", err)
	}
	if _, err := New(Options{LocalAWSCredentials: true}).Build(context.Background(), provider.Source{Spec: spec}, provider.StaticCredentials{}); err != nil {
		t.Errorf("local credentials: %v", err)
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
