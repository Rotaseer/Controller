// Package providers wires every provider into one registry.
package providers

import (
	"github.com/riseagain-digital/rotaseer/internal/provider"
	"github.com/riseagain-digital/rotaseer/internal/provider/aws"
	"github.com/riseagain-digital/rotaseer/internal/provider/azure"
	"github.com/riseagain-digital/rotaseer/internal/provider/fake"
	"github.com/riseagain-digital/rotaseer/internal/provider/gcp"
	"github.com/riseagain-digital/rotaseer/internal/provider/vault"
)

// Options change how some providers are built.
type Options struct {
	// AllowHTTPVault accepts Vault servers on plain http. Use it only for dev.
	AllowHTTPVault bool
	// VaultAudience is the ServiceAccount token audience for Vault Kubernetes
	// auth. Empty means vault.
	VaultAudience string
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
	registry.Register(aws.Name, aws.New)
	registry.Register(azure.Name, azure.New)
	registry.Register(vault.Name, vault.NewFactory(vault.Options{AllowHTTP: opts.AllowHTTPVault, Audience: opts.VaultAudience}))
	registry.Register(gcp.Name, gcp.New)
	registry.Register(fake.Name, fake.Factory)
	return registry
}
