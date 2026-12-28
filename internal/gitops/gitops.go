// Package gitops names the tool that owns a Kubernetes object, from the
// labels and annotations that tool sets. It never reads object data.
package gitops

// ManagedBy returns "Argo CD", "Flux" or "Helm", or "" when no tool owns the object.
func ManagedBy(labels, annotations map[string]string) string {
	switch {
	case annotations["argocd.argoproj.io/tracking-id"] != "" || labels["argocd.argoproj.io/instance"] != "":
		return "Argo CD"
	case labels["kustomize.toolkit.fluxcd.io/name"] != "" || labels["helm.toolkit.fluxcd.io/name"] != "":
		return "Flux"
	case labels["app.kubernetes.io/managed-by"] == "Helm" || annotations["meta.helm.sh/release-name"] != "":
		// Helm always sets the release annotations, charts can override the label.
		return "Helm"
	case labels["app.kubernetes.io/instance"] != "":
		// Argo CD label tracking sets only this label.
		return "Argo CD"
	}
	return ""
}
