package controller

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	"github.com/riseagain-digital/rotaseer/internal/provider"
	"github.com/riseagain-digital/rotaseer/internal/provider/providers"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

type noCheck struct{ provider.Provider }

type failingCheck struct{ provider.Provider }

func (failingCheck) Check(context.Context) error {
	return provider.NewError(provider.Unauthorized, "test", "check", "", errors.New("token=abc"))
}

func sourceClient(t *testing.T, objects ...client.Object) client.Client {
	t.Helper()
	scheme, err := NewScheme()
	if err != nil {
		t.Fatal(err)
	}
	return fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).
		WithStatusSubresource(&v1alpha1.SecretSource{}, &v1alpha1.ClusterSecretSource{}).Build()
}

func TestSourceReady(t *testing.T) {
	cases := []struct {
		name   string
		spec   v1alpha1.ProviderSpec
		status metav1.ConditionStatus
		reason string
	}{
		{"fake is reachable", v1alpha1.ProviderSpec{Fake: &v1alpha1.FakeProvider{}}, metav1.ConditionTrue, ReasonReachable},
		{"aws without auth", v1alpha1.ProviderSpec{AWS: &v1alpha1.AWSProvider{Region: "eu-west-1"}}, metav1.ConditionFalse, "InvalidConfig"},
		{"no provider", v1alpha1.ProviderSpec{}, metav1.ConditionFalse, "InvalidConfig"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := &v1alpha1.SecretSource{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "store", Generation: 3}, Spec: v1alpha1.SecretSourceSpec{Provider: tc.spec}}
			kube := sourceClient(t, src)
			r := &SourceReconciler{Client: kube, Reader: kube, Registry: providers.Default(), Interval: 5 * time.Minute, Timeout: time.Second}
			result, err := r.Reconcile(context.Background(), reconcile.Request{NamespacedName: types.NamespacedName{Namespace: ns, Name: "store"}})
			if err != nil {
				t.Fatal(err)
			}
			var got v1alpha1.SecretSource
			_ = kube.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: "store"}, &got)
			c := meta.FindStatusCondition(got.Status.Conditions, v1alpha1.ConditionReady)
			if c == nil || c.Status != tc.status || c.Reason != tc.reason || c.ObservedGeneration != 3 {
				t.Fatalf("condition: %+v", c)
			}
			want := 5 * time.Minute
			if tc.status != metav1.ConditionTrue {
				want = errorRetry
			}
			if result.RequeueAfter != want {
				t.Errorf("requeue: %v", result.RequeueAfter)
			}
		})
	}
}

func TestClusterSourceReadyAndCheckers(t *testing.T) {
	cluster := &v1alpha1.ClusterSecretSource{ObjectMeta: metav1.ObjectMeta{Name: "shared"}, Spec: v1alpha1.SecretSourceSpec{Provider: v1alpha1.ProviderSpec{Fake: &v1alpha1.FakeProvider{}}}}
	kube := sourceClient(t, cluster)
	var seen []string
	for _, tc := range []struct {
		wrap   func(provider.Provider) provider.Provider
		status metav1.ConditionStatus
		reason string
	}{
		{func(p provider.Provider) provider.Provider { return noCheck{p} }, metav1.ConditionTrue, ReasonConfigured},
		{func(p provider.Provider) provider.Provider { return failingCheck{p} }, metav1.ConditionFalse, "Unauthorized"},
	} {
		registry := provider.NewRegistry()
		registry.Register("fake", func(_ context.Context, source provider.Source, _ provider.Credentials) (provider.Provider, error) {
			seen = append(seen, source.Namespace)
			return tc.wrap(nil), nil
		})
		r := &SourceReconciler{Client: kube, Reader: kube, Registry: registry, Cluster: true, AuthNamespace: "rotaseer-system", Interval: time.Minute}
		if _, err := r.Reconcile(context.Background(), reconcile.Request{NamespacedName: types.NamespacedName{Name: "shared"}}); err != nil {
			t.Fatal(err)
		}
		var got v1alpha1.ClusterSecretSource
		_ = kube.Get(context.Background(), types.NamespacedName{Name: "shared"}, &got)
		c := meta.FindStatusCondition(got.Status.Conditions, v1alpha1.ConditionReady)
		if c == nil || c.Status != tc.status || c.Reason != tc.reason {
			t.Fatalf("condition: %+v", c)
		}
		if c.Message == "" || strings.Contains(c.Message, "abc") {
			t.Errorf("message: %q", c.Message)
		}
	}
	if len(seen) != 2 || seen[0] != "rotaseer-system" {
		t.Errorf("auth namespace: %v", seen)
	}
	r := &SourceReconciler{Client: kube, Registry: providers.Default(), Cluster: true}
	if _, err := r.Reconcile(context.Background(), reconcile.Request{NamespacedName: types.NamespacedName{Name: "gone"}}); err != nil {
		t.Errorf("missing source should be ignored: %v", err)
	}
}
