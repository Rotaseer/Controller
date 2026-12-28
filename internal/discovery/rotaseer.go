package discovery

import (
	"sort"
	"strings"
	"time"

	"github.com/Rotaseer/Controller/internal/gitops"
	"github.com/Rotaseer/Controller/internal/model"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

const rotaseerGroupVersion = "rotaseer.io/v1alpha1"

var (
	secretSourcesGVR        = schema.GroupVersionResource{Group: "rotaseer.io", Version: "v1alpha1", Resource: "secretsources"}
	clusterSecretSourcesGVR = schema.GroupVersionResource{Group: "rotaseer.io", Version: "v1alpha1", Resource: "clustersecretsources"}
	syncedSecretsGVR        = schema.GroupVersionResource{Group: "rotaseer.io", Version: "v1alpha1", Resource: "syncedsecrets"}
)

// sourceFrom reads the provider type, where it points and the auth method
// name. Auth references and fake data are never read.
func sourceFrom(kind, namespace string, object map[string]interface{}) model.Source {
	name, _, _ := unstructured.NestedString(object, "metadata", "name")
	conditions := conditionsFrom(object)
	source := model.Source{Kind: kind, Namespace: namespace, Name: name, SyncState: syncState(conditions), Conditions: conditions}
	providers, _, _ := unstructured.NestedMap(object, "spec", "provider")
	field := func(provider string, path ...string) string {
		value, _, _ := unstructured.NestedString(object, append([]string{"spec", "provider", provider}, path...)...)
		return value
	}
	for _, provider := range []string{"aws", "azure", "vault", "gcp", "fake"} {
		if _, ok := providers[provider]; !ok {
			continue
		}
		source.Provider = provider
		switch provider {
		case "aws":
			source.Location = safeReason(field("aws", "region"))
		case "azure":
			source.Location = safeURL(field("azure", "vaultURL"))
		case "vault":
			source.Location = safeURL(field("vault", "server"))
			source.Mount = safeReason(field("vault", "mount"))
			if source.Mount == "" {
				source.Mount = "secret"
			}
		case "gcp":
			source.Location = safeReason(field("gcp", "projectID"))
		}
		if provider != "fake" {
			auth, _, _ := unstructured.NestedMap(object, "spec", "provider", provider, "auth")
			methods := make([]string, 0, len(auth))
			for method := range auth {
				methods = append(methods, safeReason(method))
			}
			sort.Strings(methods)
			source.AuthMethod = strings.Join(methods, ",")
		}
		break
	}
	return source
}

// syncedSecretFrom reads keys, refs and status. It never holds a value.
func syncedSecretFrom(object map[string]interface{}) model.SyncedSecret {
	name, _, _ := unstructured.NestedString(object, "metadata", "name")
	namespace, _, _ := unstructured.NestedString(object, "metadata", "namespace")
	generation, _, _ := unstructured.NestedInt64(object, "metadata", "generation")
	target, _, _ := unstructured.NestedString(object, "spec", "target", "name")
	if target == "" {
		target = name
	}
	sourceKind, _, _ := unstructured.NestedString(object, "spec", "sourceRef", "kind")
	sourceName, _, _ := unstructured.NestedString(object, "spec", "sourceRef", "name")
	sourceRef := model.StoreReference{Kind: sourceKind, Name: sourceName}
	if sourceKind != "ClusterSecretSource" {
		sourceRef.Namespace = namespace
	}
	interval, _, _ := unstructured.NestedString(object, "spec", "refreshInterval")
	rollout, _, _ := unstructured.NestedString(object, "spec", "rollout", "strategy")
	if rollout != "Auto" {
		rollout = "Manual"
	}
	lastSync, _, _ := unstructured.NestedString(object, "status", "lastSyncTime")
	lastChange, _, _ := unstructured.NestedString(object, "status", "lastChangeTime")
	observed, _, _ := unstructured.NestedInt64(object, "status", "observedGeneration")
	conditions := conditionsFrom(object)
	return model.SyncedSecret{
		Namespace: namespace, Name: name, TargetSecret: target, SourceRef: sourceRef,
		RefreshInterval: shortInterval(interval), Rollout: rollout,
		RemoteRefs: syncedRefsFrom(object), SyncState: syncState(conditions), Conditions: conditions,
		SyncedVersions: syncedVersionsFrom(object),
		LastSyncTime:   parseTime(lastSync), LastChangeTime: parseTime(lastChange),
		Generation: generation, ObservedGeneration: observed,
		ManagedBy: managedByOf(object),
	}
}

func syncedRefsFrom(object map[string]interface{}) []model.RemoteRef {
	refs := []model.RemoteRef{}
	data, _, _ := unstructured.NestedSlice(object, "spec", "data")
	for _, item := range data {
		entry, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		key, _, _ := unstructured.NestedString(entry, "remoteRef", "key")
		if key == "" {
			continue
		}
		secretKey, _, _ := unstructured.NestedString(entry, "secretKey")
		property, _, _ := unstructured.NestedString(entry, "remoteRef", "property")
		version, _, _ := unstructured.NestedString(entry, "remoteRef", "version")
		refs = append(refs, model.RemoteRef{Source: "data", SecretKey: secretKey, Key: key, Property: property, Version: version})
	}
	dataFrom, _, _ := unstructured.NestedSlice(object, "spec", "dataFrom")
	for _, item := range dataFrom {
		entry, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		if key, _, _ := unstructured.NestedString(entry, "key"); key != "" {
			refs = append(refs, model.RemoteRef{Source: "extract", Key: key})
		}
	}
	return refs
}

func syncedVersionsFrom(object map[string]interface{}) []model.SyncedVersion {
	versions := []model.SyncedVersion{}
	items, _, _ := unstructured.NestedSlice(object, "status", "syncedVersions")
	for _, item := range items {
		entry, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		key, _, _ := unstructured.NestedString(entry, "key")
		version, _, _ := unstructured.NestedString(entry, "version")
		syncedAt, _, _ := unstructured.NestedString(entry, "syncedAt")
		if key == "" {
			continue
		}
		versions = append(versions, model.SyncedVersion{Key: key, Version: safeVersion(version), SyncedAt: parseTime(syncedAt)})
	}
	return versions
}

// shortInterval prints 1h instead of 1h0m0s, the form metav1.Duration writes.
func shortInterval(value string) string {
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return value
	}
	text := parsed.String()
	if strings.HasSuffix(text, "m0s") {
		text = strings.TrimSuffix(text, "0s")
	}
	if strings.HasSuffix(text, "h0m") {
		text = strings.TrimSuffix(text, "0m")
	}
	return text
}

// safeURL keeps a URL short and printable, without user info or query.
func safeURL(value string) string {
	value = strings.TrimSpace(value)
	if at := strings.LastIndex(value, "@"); at >= 0 {
		scheme, _, found := strings.Cut(value, "://")
		if found {
			value = scheme + "://" + value[at+1:]
		} else {
			value = value[at+1:]
		}
	}
	value, _, _ = strings.Cut(value, "?")
	value = strings.TrimRight(value, "/")
	if len(value) > 200 {
		value = value[:200]
	}
	for _, r := range value {
		if r < 0x21 || r > 0x7e {
			return ""
		}
	}
	return value
}

// safeVersion keeps provider version ids, which are printable and short.
func safeVersion(value string) string {
	if len(value) > 128 {
		return ""
	}
	for _, r := range value {
		if r < 0x21 || r > 0x7e {
			return ""
		}
	}
	return value
}

// managedByOf names the GitOps tool that owns an object, from its own labels and annotations only.
func managedByOf(object map[string]interface{}) string {
	labels, _, _ := unstructured.NestedStringMap(object, "metadata", "labels")
	annotations, _, _ := unstructured.NestedStringMap(object, "metadata", "annotations")
	return gitops.ManagedBy(labels, annotations)
}
