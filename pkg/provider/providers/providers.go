// Package providers wires every provider into one registry.
package providers

import (
	"context"

	"github.com/Rotaseer/Controller/pkg/provider"
	"github.com/Rotaseer/Controller/pkg/provider/aws"
	"github.com/Rotaseer/Controller/pkg/provider/azure"
	"github.com/Rotaseer/Controller/pkg/provider/fake"
	"github.com/Rotaseer/Controller/pkg/provider/gcp"
	"github.com/Rotaseer/Controller/pkg/provider/vault"
)

// Options change how some providers are built.
type Options struct {
	// AllowHTTPVault accepts Vault servers on plain http. Use it only for dev.
	AllowHTTPVault bool
	// VaultAudience is the ServiceAccount token audience for Vault Kubernetes
	// auth. Empty means vault.
	VaultAudience string
	// LocalAWSCredentials makes aws sources ignore their auth and use the
	// default credential chain of this process. For the CLI only.
	LocalAWSCredentials bool
}

// Default returns a registry with aws, azure, vault, gcp and fake and the
// default options.
func Default() *provider.Registry {
	return New(Options{})
}

// New returns a registry with every provider. Vault logins are shared by
// everything built from this registry.
func New(opts Options) *provider.Registry {
	registry := provider.NewRegistry()
	awsFactory := aws.New
	if opts.LocalAWSCredentials {
		awsFactory = func(ctx context.Context, source provider.Source, creds provider.Credentials) (provider.Provider, error) {
			return aws.NewWithOptions(ctx, source, creds, aws.Options{LocalCredentials: true})
		}
	}
	registry.Register(aws.Name, awsFactory)
	registry.Register(azure.Name, azure.New)
	registry.Register(vault.Name, vault.NewFactory(vault.Options{AllowHTTP: opts.AllowHTTPVault, Audience: opts.VaultAudience}))
	registry.Register(gcp.Name, gcp.New)
	registry.Register(fake.Name, fake.Factory)
	return registry
}
