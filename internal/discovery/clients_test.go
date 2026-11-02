package discovery

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRestConfigUsesTheGivenContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kubeconfig")
	kubeconfig := `apiVersion: v1
kind: Config
current-context: first
clusters:
- name: first
  cluster: {server: "https://first.example:6443"}
- name: second
  cluster: {server: "https://second.example:6443"}
users:
- name: reader
  user: {token: fake}
contexts:
- name: first
  context: {cluster: first, user: reader}
- name: second
  context: {cluster: second, user: reader}
`
	if err := os.WriteFile(path, []byte(kubeconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	for context, want := range map[string]string{"": "https://first.example:6443", "second": "https://second.example:6443"} {
		cfg, err := RestConfig(path, context)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Host != want {
			t.Errorf("context %q: host %s, want %s", context, cfg.Host, want)
		}
	}
	if _, err := RestConfig(path, "missing"); err == nil {
		t.Error("an unknown context must fail")
	}
	clients, err := NewClients(path, "second")
	if err != nil || clients.Watch == nil || clients.Kubernetes == nil {
		t.Fatalf("clients not built: %v", err)
	}
}
