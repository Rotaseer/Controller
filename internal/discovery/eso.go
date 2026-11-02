package discovery

import (
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/riseagain-digital/credential-rotation-readiness-poc/internal/model"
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
	}
}

func storeFrom(kind, namespace string, object map[string]interface{}) model.Store {
	name, _, _ := unstructured.NestedString(object, "metadata", "name")
	capabilities, _, _ := unstructured.NestedString(object, "status", "capabilities")
	conditions := conditionsFrom(object)
	return model.Store{
		Kind:         kind,
		Namespace:    namespace,
		Name:         name,
		SyncState:    syncState(conditions),
		Conditions:   conditions,
		Capabilities: safeReason(capabilities),
	}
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
