package gitops

import "testing"

func TestManagedBy(t *testing.T) {
	cases := []struct {
		name        string
		labels      map[string]string
		annotations map[string]string
		want        string
	}{
		{"argo tracking id", nil, map[string]string{"argocd.argoproj.io/tracking-id": "app:/Secret:ns/x"}, "Argo CD"},
		{"argo instance label", map[string]string{"argocd.argoproj.io/instance": "app"}, nil, "Argo CD"},
		{"argo label tracking", map[string]string{"app.kubernetes.io/instance": "app"}, nil, "Argo CD"},
		{"flux kustomize", map[string]string{"kustomize.toolkit.fluxcd.io/name": "apps"}, nil, "Flux"},
		{"flux helm release", map[string]string{"helm.toolkit.fluxcd.io/name": "apps"}, nil, "Flux"},
		{"helm label", map[string]string{"app.kubernetes.io/managed-by": "Helm"}, nil, "Helm"},
		{"helm annotation", nil, map[string]string{"meta.helm.sh/release-name": "r"}, "Helm"},
		{"other managed-by label", map[string]string{"app.kubernetes.io/managed-by": "rotaseer"}, nil, ""},
		{"empty values", map[string]string{"argocd.argoproj.io/instance": ""}, map[string]string{"meta.helm.sh/release-name": ""}, ""},
		{"nothing", nil, nil, ""},
	}
	for _, tc := range cases {
		if got := ManagedBy(tc.labels, tc.annotations); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
