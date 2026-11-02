// Package fake is an in-memory provider for demos and tests.
package fake

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	"github.com/riseagain-digital/rotaseer/internal/provider"
)

// Name is the provider name in the registry.
const Name = "fake"

type version struct {
	id      string
	data    []byte
	created *time.Time
}

// Provider keeps versions per key in memory. It is safe for concurrent use.
type Provider struct {
	mu   sync.Mutex
	keys map[string][]version
	now  func() time.Time
}

var (
	_ provider.Provider = (*Provider)(nil)
	_ provider.Checker  = (*Provider)(nil)
)

// New builds a provider from spec entries. Entries with the same key are
// versions in order, and the last one is current. An empty version gets its
// position as the id, starting at 1.
func New(entries []v1alpha1.FakeEntry) *Provider {
	p := &Provider{keys: map[string][]version{}, now: time.Now}
	for _, entry := range entries {
		versions := p.keys[entry.Key]
		id := entry.Version
		if id == "" {
			id = p.nextID(versions)
		}
		p.keys[entry.Key] = append(versions, version{id: id, data: []byte(entry.Value)})
	}
	return p
}

// Factory builds a fake provider from a source spec.
func Factory(_ context.Context, source provider.Source, _ provider.Credentials) (provider.Provider, error) {
	if source.Spec.Fake == nil {
		return nil, provider.NewError(provider.Invalid, Name, "build", "", nil).WithDetail("spec.provider.fake is not set")
	}
	return New(source.Spec.Fake.Data), nil
}

// Get implements provider.Provider.
func (p *Provider) Get(_ context.Context, ref provider.Ref) (provider.Value, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	versions := p.keys[ref.Key]
	if len(versions) == 0 {
		return provider.Value{}, provider.NewError(provider.NotFound, Name, "get", ref.Key, nil)
	}
	chosen := versions[len(versions)-1]
	if ref.Version != "" {
		found := false
		for _, v := range versions {
			if v.id == ref.Version {
				chosen, found = v, true
			}
		}
		if !found {
			return provider.Value{}, provider.NewError(provider.NotFound, Name, "get", ref.Key, nil).WithDetail("version " + ref.Version + " not found")
		}
	}
	return provider.Value{Data: append([]byte(nil), chosen.data...), Version: chosen.id}, nil
}

// Describe implements provider.Provider.
func (p *Provider) Describe(_ context.Context, key string) (provider.Metadata, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	versions := p.keys[key]
	if len(versions) == 0 {
		return provider.Metadata{}, provider.NewError(provider.NotFound, Name, "describe", key, nil)
	}
	meta := provider.Metadata{Key: key, CurrentVersion: versions[len(versions)-1].id}
	for i, v := range versions {
		meta.Versions = append(meta.Versions, provider.VersionInfo{ID: v.id, CreatedAt: v.created, Current: i == len(versions)-1})
		if v.created != nil {
			if meta.CreatedAt == nil {
				meta.CreatedAt = v.created
			}
			meta.UpdatedAt = v.created
		}
	}
	return meta, nil
}

// Put implements provider.Provider. It adds a new current version.
func (p *Provider) Put(_ context.Context, key string, data []byte) (string, error) {
	if key == "" {
		return "", provider.NewError(provider.Invalid, Name, "put", "", nil).WithDetail("key is required")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	versions := p.keys[key]
	id := p.nextID(versions)
	created := p.now().UTC()
	p.keys[key] = append(versions, version{id: id, data: append([]byte(nil), data...), created: &created})
	return id, nil
}

// Check implements provider.Checker. The fake is always reachable.
func (p *Provider) Check(context.Context) error { return nil }

func (p *Provider) nextID(versions []version) string {
	used := make(map[string]bool, len(versions))
	for _, v := range versions {
		used[v.id] = true
	}
	for n := len(versions) + 1; ; n++ {
		if id := strconv.Itoa(n); !used[id] {
			return id
		}
	}
}
