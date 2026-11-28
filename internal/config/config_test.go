package config

import (
	"bytes"
	"errors"
	"strings"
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

func TestParseContext(t *testing.T) {
	cfg, err := Parse([]string{"--kubeconfig=/tmp/kubeconfig", "--context=k3d-trial"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Kubeconfig != "/tmp/kubeconfig" || cfg.Context != "k3d-trial" {
		t.Fatalf("unexpected kubeconfig or context: %#v", cfg)
	}
}

func TestHelpIsNotAnError(t *testing.T) {
	for _, flag := range []string{"--help", "-h"} {
		if _, err := Parse([]string{flag}); !errors.Is(err, ErrHelp) {
			t.Errorf("Parse(%s) = %v, want ErrHelp", flag, err)
		}
	}
	var out bytes.Buffer
	Usage(&out)
	for _, want := range []string{"Usage: rotaseer server", "-context", "-kubeconfig", "-namespaces"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("usage does not mention %q:\n%s", want, out.String())
		}
	}
}

func TestActionsNeedOIDC(t *testing.T) {
	if cfg, err := Parse(nil); err != nil || cfg.Actions {
		t.Fatalf("actions must be off by default: %v %v", cfg.Actions, err)
	}
	if _, err := Parse([]string{"--actions"}); err == nil || !strings.Contains(err.Error(), "--oidc-issuer") {
		t.Fatalf("--actions without OIDC must fail, got %v", err)
	}
	cfg, err := Parse([]string{"--actions", "--oidc-issuer=https://dex.example.com", "--oidc-client-id=rotaseer",
		"--oidc-redirect-url=https://rotaseer.example.com/auth/callback", "--session-key-file=/etc/rotaseer/session-key"})
	if err != nil || !cfg.Actions || cfg.OIDC.UsernameClaim != "email" || cfg.OIDC.GroupsClaim != "groups" {
		t.Fatalf("cfg = %+v, err = %v", cfg.OIDC, err)
	}
}
