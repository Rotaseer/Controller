package discovery

import (
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Rotaseer/Controller/internal/model"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func externalSecretFrom(object map[string]interface{}) model.ExternalSecret {
	name, _, _ := unstructured.NestedString(object, "metadata", "name")
	namespace, _, _ := unstructured.NestedString(object, "metadata", "namespace")
	target, _, _ := unstructured.NestedString(object, "spec", "target", "name")
	if target == "" {
		target = name
	}
	storeKind, _, _ := unstructured.NestedString(object, "spec", "secretStoreRef", "kind")
	if storeKind == "" {
		storeKind = "SecretStore"
	}
	storeName, _, _ := unstructured.NestedString(object, "spec", "secretStoreRef", "name")
	storeNamespace := ""
	if storeKind == "SecretStore" {
		storeNamespace = namespace
	}
	refreshPolicy, _, _ := unstructured.NestedString(object, "spec", "refreshPolicy")
	refreshInterval, _, _ := unstructured.NestedString(object, "spec", "refreshInterval")
	refreshTime, _, _ := unstructured.NestedString(object, "status", "refreshTime")
	syncedVersion, _, _ := unstructured.NestedString(object, "status", "syncedResourceVersion")
	conditions := conditionsFrom(object)
	return model.ExternalSecret{
		RemoteRefs:            remoteRefsFrom(object, namespace),
		Parent:                parentFrom(object),
		Namespace:             namespace,
		Name:                  name,
		TargetSecret:          target,
		StoreReference:        model.StoreReference{Kind: storeKind, Name: storeName, Namespace: storeNamespace},
		RefreshPolicy:         refreshPolicy,
		RefreshInterval:       refreshInterval,
		SyncState:             syncState(conditions),
		Conditions:            conditions,
		RefreshTime:           parseTime(refreshTime),
		SyncedResourceVersion: syncedVersion,
		ManagedBy:             managedByOf(object),
	}
}

func storeFrom(kind, namespace string, object map[string]interface{}) model.Store {
	name, _, _ := unstructured.NestedString(object, "metadata", "name")
	capabilities, _, _ := unstructured.NestedString(object, "status", "capabilities")
	conditions := conditionsFrom(object)
	provider, region := providerFrom(object)
	return model.Store{
		Provider:     provider,
		Region:       region,
		Kind:         kind,
		Namespace:    namespace,
		Name:         name,
		SyncState:    syncState(conditions),
		Conditions:   conditions,
		Capabilities: safeReason(capabilities),
	}
}

// remoteRefsFrom reads key names and selectors only. Inline provider data is never read.
func remoteRefsFrom(object map[string]interface{}, namespace string) []model.RemoteRef {
	refs := []model.RemoteRef{}
	data, _, _ := unstructured.NestedSlice(object, "spec", "data")
	for _, item := range data {
		entry, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		if _, generator, _ := unstructured.NestedMap(entry, "sourceRef", "generatorRef"); generator {
			continue
		}
		key, _, _ := unstructured.NestedString(entry, "remoteRef", "key")
		if key == "" {
			continue
		}
		secretKey, _, _ := unstructured.NestedString(entry, "secretKey")
		property, _, _ := unstructured.NestedString(entry, "remoteRef", "property")
		version, _, _ := unstructured.NestedString(entry, "remoteRef", "version")
		refs = append(refs, model.RemoteRef{
			Source: "data", SecretKey: secretKey, Key: key, Property: property, Version: version,
			Store: entryStore(entry, namespace),
		})
	}
	dataFrom, _, _ := unstructured.NestedSlice(object, "spec", "dataFrom")
	for _, item := range dataFrom {
		entry, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		if _, generator, _ := unstructured.NestedMap(entry, "sourceRef", "generatorRef"); generator {
			continue
		}
		if key, _, _ := unstructured.NestedString(entry, "extract", "key"); key != "" {
			property, _, _ := unstructured.NestedString(entry, "extract", "property")
			version, _, _ := unstructured.NestedString(entry, "extract", "version")
			refs = append(refs, model.RemoteRef{Source: "extract", Key: key, Property: property, Version: version, Store: entryStore(entry, namespace)})
			continue
		}
		if find, found, _ := unstructured.NestedMap(entry, "find"); found {
			refs = append(refs, model.RemoteRef{Source: "find", Key: findExpression(find), Store: entryStore(entry, namespace)})
		}
	}
	return refs
}

func entryStore(entry map[string]interface{}, namespace string) *model.StoreReference {
	name, _, _ := unstructured.NestedString(entry, "sourceRef", "storeRef", "name")
	if name == "" {
		return nil
	}
	kind, _, _ := unstructured.NestedString(entry, "sourceRef", "storeRef", "kind")
	if kind == "" {
		kind = "SecretStore"
	}
	reference := &model.StoreReference{Kind: kind, Name: name}
	if kind == "SecretStore" {
		reference.Namespace = namespace
	}
	return reference
}

// findExpression describes a dataFrom.find selector so it can be shown as an unresolved key.
func findExpression(find map[string]interface{}) string {
	var parts []string
	if path, _, _ := unstructured.NestedString(find, "path"); path != "" {
		parts = append(parts, "path="+path)
	}
	if name, _, _ := unstructured.NestedString(find, "name", "regexp"); name != "" {
		parts = append(parts, "name="+name)
	}
	if tags, found, _ := unstructured.NestedStringMap(find, "tags"); found && len(tags) > 0 {
		keys := make([]string, 0, len(tags))
		for key := range tags {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			parts = append(parts, "tag:"+key+"="+tags[key])
		}
	}
	if len(parts) == 0 {
		return "find:all"
	}
	return "find:" + strings.Join(parts, ",")
}

func parentFrom(object map[string]interface{}) *model.ObjectRef {
	owners, _, _ := unstructured.NestedSlice(object, "metadata", "ownerReferences")
	for _, item := range owners {
		owner, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		kind, _, _ := unstructured.NestedString(owner, "kind")
		name, _, _ := unstructured.NestedString(owner, "name")
		if kind == "ClusterExternalSecret" && name != "" {
			return &model.ObjectRef{Kind: kind, Name: name}
		}
	}
	return nil
}

// providerFrom reads only the provider type and region. Provider blocks can hold inline data, so nothing else is read.
func providerFrom(object map[string]interface{}) (string, string) {
	providers, found, _ := unstructured.NestedMap(object, "spec", "provider")
	if !found || len(providers) == 0 {
		return "", ""
	}
	names := make([]string, 0, len(providers))
	for name := range providers {
		names = append(names, name)
	}
	sort.Strings(names)
	name := names[0]
	if name != "aws" {
		return safeReason(name), ""
	}
	service, _, _ := unstructured.NestedString(object, "spec", "provider", "aws", "service")
	region, _, _ := unstructured.NestedString(object, "spec", "provider", "aws", "region")
	provider := "aws-secretsmanager"
	if service == "ParameterStore" {
		provider = "aws-parameterstore"
	}
	return provider, safeReason(region)
}

func clusterExternalSecretFrom(object map[string]interface{}) model.ClusterExternalSecret {
	name, _, _ := unstructured.NestedString(object, "metadata", "name")
	externalSecretName, _, _ := unstructured.NestedString(object, "spec", "externalSecretName")
	if externalSecretName == "" {
		externalSecretName = name
	}
	namespaces, _, _ := unstructured.NestedStringSlice(object, "status", "provisionedNamespaces")
	if namespaces == nil {
		namespaces = []string{}
	}
	return model.ClusterExternalSecret{Name: name, ExternalSecretName: externalSecretName, ProvisionedNamespaces: namespaces}
}

func pushSecretFrom(object map[string]interface{}) model.PushSecret {
	name, _, _ := unstructured.NestedString(object, "metadata", "name")
	namespace, _, _ := unstructured.NestedString(object, "metadata", "namespace")
	source, _, _ := unstructured.NestedString(object, "spec", "selector", "secret", "name")
	push := model.PushSecret{Namespace: namespace, Name: name, SourceSecret: source, Stores: []model.StoreReference{}, RemoteKeys: []string{}}
	stores, _, _ := unstructured.NestedSlice(object, "spec", "secretStoreRefs")
	for _, item := range stores {
		entry, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		storeName, _, _ := unstructured.NestedString(entry, "name")
		if storeName == "" {
			// Label selectors are not resolved yet.
			continue
		}
		kind, _, _ := unstructured.NestedString(entry, "kind")
		if kind == "" {
			kind = "SecretStore"
		}
		reference := model.StoreReference{Kind: kind, Name: storeName}
		if kind == "SecretStore" {
			reference.Namespace = namespace
		}
		push.Stores = append(push.Stores, reference)
	}
	data, _, _ := unstructured.NestedSlice(object, "spec", "data")
	for _, item := range data {
		entry, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		if key, _, _ := unstructured.NestedString(entry, "match", "remoteRef", "remoteKey"); key != "" {
			push.RemoteKeys = append(push.RemoteKeys, key)
		}
	}
	return push
}

func conditionsFrom(object map[string]interface{}) []model.Condition {
	items, found, err := unstructured.NestedSlice(object, "status", "conditions")
	if err != nil || !found {
		return []model.Condition{}
	}
	conditions := make([]model.Condition, 0, len(items))
	for _, item := range items {
		condition, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		conditionType, _, _ := unstructured.NestedString(condition, "type")
		status, _, _ := unstructured.NestedString(condition, "status")
		reason, _, _ := unstructured.NestedString(condition, "reason")
		transition, _, _ := unstructured.NestedString(condition, "lastTransitionTime")
		conditions = append(conditions, model.Condition{
			Type:               safeReason(conditionType),
			Status:             safeReason(status),
			Reason:             safeReason(reason),
			LastTransitionTime: parseTime(transition),
		})
	}
	return conditions
}

func syncState(conditions []model.Condition) string {
	for _, condition := range conditions {
		if condition.Type != "Ready" {
			continue
		}
		switch strings.ToLower(condition.Status) {
		case "true":
			return "healthy"
		case "false":
			return "failed"
		default:
			return "unknown"
		}
	}
	return "unknown"
}

func parseTime(value string) *time.Time {
	if value == "" {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return nil
	}
	parsed = parsed.UTC()
	return &parsed
}

var invalidReasonCharacters = regexp.MustCompile(`[^A-Za-z0-9_. -]`)

func safeReason(value string) string {
	value = invalidReasonCharacters.ReplaceAllString(value, "")
	value = strings.TrimSpace(value)
	if len(value) > 80 {
		value = value[:80]
	}
	for _, r := range value {
		if !unicode.IsPrint(r) {
			return ""
		}
	}
	return value
}
