package config

import (
	"testing"
	"time"
)

func TestParseNamespacesAndBounds(t *testing.T) {
	cfg, err := Parse([]string{"--namespaces=payments, platform, payments", "--refresh-interval=45s"})
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Namespaces) != 2 || cfg.Namespaces[0] != "payments" || cfg.Namespaces[1] != "platform" {
		t.Fatalf("unexpected namespaces: %#v", cfg.Namespaces)
	}
	if cfg.RefreshInterval != 45*time.Second {
		t.Fatalf("unexpected interval: %s", cfg.RefreshInterval)
	}
}

func TestParseRejectsInvalidNamespaceAndRefreshInterval(t *testing.T) {
	for _, args := range [][]string{
		{"--namespaces=bad_namespace"},
		{"--refresh-interval=1s"},
		{"--refresh-interval=not-a-duration"},
		{"--namespaces=,,"},
	} {
		if _, err := Parse(args); err == nil {
			t.Errorf("Parse(%v) unexpectedly succeeded", args)
		}
	}
}
