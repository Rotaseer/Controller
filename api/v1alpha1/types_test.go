package v1alpha1

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/yaml"
)

const crdDir = "../../deploy/helm/rotaseer/crds"

func TestSchemeRegistration(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"SecretSource", "SecretSourceList", "ClusterSecretSource", "ClusterSecretSourceList", "SyncedSecret", "SyncedSecretList"} {
		if !scheme.Recognizes(GroupVersion.WithKind(kind)) {
			t.Errorf("scheme does not know %s", kind)
		}
	}
}

func fullSyncedSecret() *SyncedSecret {
	now := metav1.NewTime(time.Unix(1700000000, 0))
	return &SyncedSecret{
		ObjectMeta: metav1.ObjectMeta{Name: "db", Namespace: "app", Labels: map[string]string{"a": "b"}},
		Spec: SyncedSecretSpec{
			SourceRef:       SourceRef{Kind: SecretSourceKind, Name: "store"},
			RefreshInterval: &metav1.Duration{Duration: time.Minute},
			Target:          TargetSpec{Name: "db-secret"},
			Data:            []DataEntry{{SecretKey: "password", RemoteRef: RemoteRef{Key: "prod/db", Property: "password"}}},
			DataFrom:        []DataFromEntry{{Key: "prod/all"}},
			Rollout:         RolloutSpec{Strategy: RolloutAuto},
		},
		Status: SyncedSecretStatus{
			Conditions:     []metav1.Condition{{Type: ConditionReady, Status: metav1.ConditionTrue, Reason: "Synced", LastTransitionTime: now}},
			SyncedVersions: []SyncedVersion{{Key: "prod/db", Version: "v1", SyncedAt: now}},
			LastSyncTime:   &now,
			LastChangeTime: &now,
		},
	}
}

func fullSource() *SecretSource {
	return &SecretSource{
		ObjectMeta: metav1.ObjectMeta{Name: "store", Namespace: "app"},
		Spec: SecretSourceSpec{Provider: ProviderSpec{
			AWS:   &AWSProvider{Region: "eu-west-1", Auth: AWSAuth{ServiceAccount: &ServiceAccountRef{Name: "sa"}, SecretRef: &AWSSecretRef{Name: "k"}}},
			Azure: &AzureProvider{VaultURL: "https://v", Auth: AzureAuth{WorkloadIdentity: &WorkloadIdentity{ServiceAccount: "sa"}, ClientSecretRef: &AzureClientSecretRef{Name: "c"}}},
			Vault: &VaultProvider{Server: "http://vault", Auth: VaultAuth{Kubernetes: &VaultKubernetesAuth{Role: "r"}, TokenSecretRef: &SecretKeyRef{Name: "t", Key: "k"}}},
			GCP:   &GCPProvider{ProjectID: "p", Auth: GCPAuth{WorkloadIdentity: &WorkloadIdentity{ServiceAccount: "sa"}, ServiceAccountKeyRef: &SecretKeyRef{Name: "g", Key: "k"}}},
			Fake:  &FakeProvider{Data: []FakeEntry{{Key: "a", Value: "b", Version: "1"}}},
		}},
		Status: SecretSourceStatus{Conditions: []metav1.Condition{{Type: ConditionReady, Status: metav1.ConditionTrue}}},
	}
}

func TestDeepCopyIsIndependent(t *testing.T) {
	original := fullSyncedSecret()
	copied := original.DeepCopy()
	if !reflect.DeepEqual(original, copied) {
		t.Fatal("copy differs from the original")
	}
	copied.Labels["a"] = "changed"
	copied.Spec.RefreshInterval.Duration = time.Hour
	copied.Spec.Data[0].SecretKey = "changed"
	copied.Spec.DataFrom[0].Key = "changed"
	copied.Status.Conditions[0].Reason = "changed"
	copied.Status.SyncedVersions[0].Version = "changed"
	copied.Status.LastSyncTime.Time = time.Unix(1, 0)
	if !reflect.DeepEqual(original, fullSyncedSecret()) {
		t.Error("changing the copy changed the original SyncedSecret")
	}

	source := fullSource()
	sourceCopy := source.DeepCopy()
	if !reflect.DeepEqual(source, sourceCopy) {
		t.Fatal("source copy differs")
	}
	sourceCopy.Spec.Provider.AWS.Auth.ServiceAccount.Name = "x"
	sourceCopy.Spec.Provider.Azure.Auth.ClientSecretRef.Name = "x"
	sourceCopy.Spec.Provider.Vault.Auth.TokenSecretRef.Key = "x"
	sourceCopy.Spec.Provider.GCP.Auth.ServiceAccountKeyRef.Key = "x"
	sourceCopy.Spec.Provider.Fake.Data[0].Value = "x"
	sourceCopy.Status.Conditions[0].Reason = "x"
	if !reflect.DeepEqual(source, fullSource()) {
		t.Error("changing the copy changed the original SecretSource")
	}

	cluster := &ClusterSecretSource{Spec: source.Spec}
	if !reflect.DeepEqual(cluster.DeepCopy(), cluster) {
		t.Error("cluster source copy differs")
	}
	lists := []runtime.Object{
		&SecretSourceList{Items: []SecretSource{*source}},
		&ClusterSecretSourceList{Items: []ClusterSecretSource{*cluster}},
		&SyncedSecretList{Items: []SyncedSecret{*original}},
	}
	for _, list := range lists {
		if !reflect.DeepEqual(list.DeepCopyObject(), list) {
			t.Errorf("%T copy differs", list)
		}
	}
	var nilSecret *SyncedSecret
	if nilSecret.DeepCopy() != nil {
		t.Error("nil copy should be nil")
	}
}

func TestProviderName(t *testing.T) {
	if _, err := (ProviderSpec{}).ProviderName(); err == nil {
		t.Error("empty provider should fail")
	}
	name, err := ProviderSpec{Fake: &FakeProvider{}}.ProviderName()
	if err != nil || name != "fake" {
		t.Errorf("got %q %v", name, err)
	}
	if _, err := fullSource().Spec.Provider.ProviderName(); err == nil {
		t.Error("several providers should fail")
	}
}

func TestDefaults(t *testing.T) {
	var spec SyncedSecretSpec
	if spec.RefreshIntervalOrDefault() != time.Hour || spec.StrategyOrDefault() != RolloutManual {
		t.Error("defaults are wrong")
	}
	spec.RefreshInterval = &metav1.Duration{Duration: time.Second}
	if spec.RefreshIntervalOrDefault() != MinRefreshInterval {
		t.Error("minimum not applied")
	}
	if (VaultProvider{}).MountOrDefault() != "secret" || (VaultProvider{Mount: "kv"}).MountOrDefault() != "kv" {
		t.Error("vault mount default is wrong")
	}
	secret := &SyncedSecret{ObjectMeta: metav1.ObjectMeta{Name: "x"}}
	if secret.TargetName() != "x" {
		t.Error("target name should default to the object name")
	}
}

func TestValidate(t *testing.T) {
	good := fullSyncedSecret().Spec
	if err := good.Validate(); err != nil {
		t.Fatalf("valid spec failed: %v", err)
	}
	cases := map[string]func(*SyncedSecretSpec){
		"bad kind":       func(s *SyncedSecretSpec) { s.SourceRef.Kind = "Other" },
		"no name":        func(s *SyncedSecretSpec) { s.SourceRef.Name = "" },
		"no data":        func(s *SyncedSecretSpec) { s.Data, s.DataFrom = nil, nil },
		"empty key":      func(s *SyncedSecretSpec) { s.Data[0].RemoteRef.Key = "" },
		"repeated key":   func(s *SyncedSecretSpec) { s.Data = append(s.Data, s.Data[0]) },
		"empty dataFrom": func(s *SyncedSecretSpec) { s.DataFrom[0].Key = "" },
		"short refresh":  func(s *SyncedSecretSpec) { s.RefreshInterval = &metav1.Duration{Duration: time.Second} },
		"bad strategy":   func(s *SyncedSecretSpec) { s.Rollout.Strategy = "Sometimes" },
	}
	for name, mutate := range cases {
		spec := fullSyncedSecret().Spec
		mutate(&spec)
		if err := spec.Validate(); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func loadCRD(t *testing.T, file string) *apiextensionsv1.CustomResourceDefinition {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(crdDir, file))
	if err != nil {
		t.Fatal(err)
	}
	var crd apiextensionsv1.CustomResourceDefinition
	if err := yaml.UnmarshalStrict(raw, &crd); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return &crd
}

// The CRD schemas are written by hand, so this test checks them against the Go types in both directions.
func TestCRDsMatchGoTypes(t *testing.T) {
	cases := []struct {
		file, kind string
		scope      apiextensionsv1.ResourceScope
		object     any
	}{
		{"rotaseer.io_secretsources.yaml", "SecretSource", apiextensionsv1.NamespaceScoped, SecretSource{}},
		{"rotaseer.io_clustersecretsources.yaml", "ClusterSecretSource", apiextensionsv1.ClusterScoped, ClusterSecretSource{}},
		{"rotaseer.io_syncedsecrets.yaml", "SyncedSecret", apiextensionsv1.NamespaceScoped, SyncedSecret{}},
	}
	for _, tc := range cases {
		crd := loadCRD(t, tc.file)
		if crd.Spec.Group != Group || crd.Spec.Names.Kind != tc.kind || crd.Spec.Scope != tc.scope {
			t.Errorf("%s: group, kind or scope is wrong", tc.file)
		}
		if crd.Name != crd.Spec.Names.Plural+"."+Group {
			t.Errorf("%s: name must be plural.group", tc.file)
		}
		if len(crd.Spec.Versions) != 1 || crd.Spec.Versions[0].Name != GroupVersion.Version || crd.Spec.Versions[0].Subresources == nil || crd.Spec.Versions[0].Subresources.Status == nil {
			t.Errorf("%s: needs one v1alpha1 version with a status subresource", tc.file)
			continue
		}
		schema := crd.Spec.Versions[0].Schema.OpenAPIV3Schema
		var problems []string
		compare(reflect.TypeOf(tc.object), schema, tc.kind, &problems)
		sort.Strings(problems)
		for _, problem := range problems {
			t.Errorf("%s: %s", tc.file, problem)
		}
	}
}

var (
	timeType     = reflect.TypeOf(metav1.Time{})
	durationType = reflect.TypeOf(metav1.Duration{})
	conditionTyp = reflect.TypeOf(metav1.Condition{})
)

func compare(goType reflect.Type, schema *apiextensionsv1.JSONSchemaProps, path string, problems *[]string) {
	for goType.Kind() == reflect.Pointer {
		goType = goType.Elem()
	}
	if schema == nil {
		*problems = append(*problems, path+" has no schema")
		return
	}
	switch {
	case goType == timeType || goType == durationType:
		if schema.Type != "string" {
			*problems = append(*problems, path+" should be a string")
		}
		return
	case goType == conditionTyp:
		if schema.Type != "object" || schema.Properties["type"].Type != "string" {
			*problems = append(*problems, path+" is not a condition")
		}
		return
	}
	switch goType.Kind() {
	case reflect.Slice:
		if schema.Type != "array" || schema.Items == nil {
			*problems = append(*problems, path+" should be an array")
			return
		}
		compare(goType.Elem(), schema.Items.Schema, path+"[]", problems)
	case reflect.Struct:
		if schema.Type != "object" {
			*problems = append(*problems, path+" should be an object")
			return
		}
		seen := map[string]bool{}
		for i := 0; i < goType.NumField(); i++ {
			field := goType.Field(i)
			name := strings.Split(field.Tag.Get("json"), ",")[0]
			if name == "" || name == "-" {
				continue
			}
			seen[name] = true
			if name == "metadata" {
				continue
			}
			child, ok := schema.Properties[name]
			if !ok {
				*problems = append(*problems, path+"."+name+" is missing from the CRD")
				continue
			}
			compare(field.Type, &child, path+"."+name, problems)
		}
		for name := range schema.Properties {
			if !seen[name] && name != "apiVersion" && name != "kind" {
				*problems = append(*problems, path+"."+name+" is in the CRD but not in Go")
			}
		}
	case reflect.String:
		if schema.Type != "string" {
			*problems = append(*problems, path+" should be a string")
		}
	case reflect.Int64, reflect.Int32, reflect.Int:
		if schema.Type != "integer" {
			*problems = append(*problems, path+" should be an integer")
		}
	}
}

func TestJSONRoundTrip(t *testing.T) {
	original := fullSyncedSecret()
	raw, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"refreshInterval":"1m0s"`) {
		t.Errorf("refreshInterval should be a duration string: %s", raw)
	}
	var decoded SyncedSecret
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Spec.RefreshIntervalOrDefault() != time.Minute || decoded.Spec.Rollout.Strategy != RolloutAuto {
		t.Errorf("round trip lost fields: %+v", decoded.Spec)
	}
}
