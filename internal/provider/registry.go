package provider

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
)

// Source is what a factory needs to build a provider.
type Source struct {
	// Kind is SecretSource or ClusterSecretSource. Name is the object name.
	Kind string
	Name string
	// Namespace holds the auth Secrets and ServiceAccounts. It is the source
	// namespace for a SecretSource and the controller namespace for a
	// ClusterSecretSource.
	Namespace string
	Spec      v1alpha1.ProviderSpec
}

// Factory builds a provider. It must not read remote values.
type Factory func(ctx context.Context, source Source, creds Credentials) (Provider, error)

// Registry maps provider names to factories.
type Registry struct {
	mu        sync.RWMutex
	factories map[string]Factory
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{factories: map[string]Factory{}}
}

// Register adds or replaces a factory.
func (r *Registry) Register(name string, factory Factory) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.factories[name] = factory
}

// Names returns the registered provider names, sorted.
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.factories))
	for name := range r.factories {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Build picks the one provider set in the spec and builds it.
func (r *Registry) Build(ctx context.Context, source Source, creds Credentials) (Provider, error) {
	name, err := source.Spec.ProviderName()
	if err != nil {
		return nil, NewError(Invalid, "", "build", "", err).WithDetail(err.Error())
	}
	r.mu.RLock()
	factory, ok := r.factories[name]
	r.mu.RUnlock()
	if !ok {
		return nil, NewError(Invalid, name, "build", "", nil).WithDetail(fmt.Sprintf("provider %s is not registered", name))
	}
	return factory(ctx, source, creds)
}
