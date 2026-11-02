// Package provider defines how Rotaseer reads and writes remote secrets.
//
// Only the controller and the CLI build providers. The server never does.
// Nothing in this package logs, and errors never carry secret values.
package provider

import (
	"context"
	"time"
)

// Ref points to one remote value.
type Ref struct {
	// Key is the remote name, for example an AWS secret name or a Vault path.
	Key string
	// Property selects a top level field of a JSON value. Providers ignore it.
	// Fetch applies it after Get.
	Property string
	// Version pins a provider version id. Empty means the current version.
	Version string
}

// Value is a remote value and the provider version it came from.
type Value struct {
	Data []byte
	// Version is the provider version id. It is empty when the provider has no versions.
	Version string
}

// VersionInfo describes one version. It never holds a value.
type VersionInfo struct {
	ID        string     `json:"id"`
	CreatedAt *time.Time `json:"createdAt,omitempty"`
	Current   bool       `json:"current"`
	// Stages holds provider labels such as AWSCURRENT, when the provider has them.
	Stages []string `json:"stages,omitempty"`
}

// Metadata describes a remote key without its value.
type Metadata struct {
	Key            string        `json:"key"`
	CurrentVersion string        `json:"currentVersion,omitempty"`
	CreatedAt      *time.Time    `json:"createdAt,omitempty"`
	UpdatedAt      *time.Time    `json:"updatedAt,omitempty"`
	Versions       []VersionInfo `json:"versions,omitempty"`
}

// Provider reads and writes one secret store.
type Provider interface {
	// Get returns the value of ref.Key at ref.Version, or the current version.
	Get(ctx context.Context, ref Ref) (Value, error)
	// Describe returns versions and dates only, never values.
	Describe(ctx context.Context, key string) (Metadata, error)
	// Put writes a new version and returns its id. Only the CLI uses it.
	Put(ctx context.Context, key string, data []byte) (version string, err error)
}

// Checker is an optional cheap reachability check, used to set Ready on a source.
type Checker interface {
	Check(ctx context.Context) error
}

// Fetch calls Get and then applies ref.Property.
func Fetch(ctx context.Context, p Provider, ref Ref) (Value, error) {
	value, err := p.Get(ctx, Ref{Key: ref.Key, Version: ref.Version})
	if err != nil {
		return Value{}, err
	}
	if ref.Property == "" {
		return value, nil
	}
	data, err := ExtractProperty(value.Data, ref.Property)
	if err != nil {
		return Value{}, NewError(Invalid, "", "get", ref.Key, err)
	}
	return Value{Data: data, Version: value.Version}, nil
}
