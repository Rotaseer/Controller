package controller

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	"github.com/riseagain-digital/rotaseer/internal/provider/providers"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
)

func TestParseOptions(t *testing.T) {
	t.Setenv("POD_NAMESPACE", "rotaseer-system")
	opts, err := ParseOptions([]string{"--namespaces=payments, billing,payments", "--allow-rollout"})
	if err != nil {
		t.Fatal(err)
	}
	if len(opts.Namespaces) != 2 || opts.AuthNamespace != "rotaseer-system" || opts.LeaderElectionNS != "rotaseer-system" || !opts.AllowRollout || opts.SyncTimeout != 30*time.Second {
		t.Errorf("options: %+v", opts)
	}
	if _, err := ParseOptions([]string{"--help"}); !errors.Is(err, ErrHelp) {
		t.Errorf("help: %v", err)
	}
	for _, bad := range [][]string{
		{"--namespaces="},
		{"--namespaces=Bad_Name"},
		{"--auth-namespace=Bad_Name"},
		{"--source-check-interval=1s"},
		{"--sync-timeout=10m"},
		{"--log-level=loud"},
		{"extra"},
		{"--unknown"},
	} {
		if _, err := ParseOptions(bad); err == nil {
			t.Errorf("%v should fail", bad)
		}
	}
	t.Setenv("POD_NAMESPACE", "")
	opts, _ = ParseOptions(nil)
	if opts.AuthNamespace != "default" {
		t.Errorf("auth namespace default: %q", opts.AuthNamespace)
	}
	var out bytes.Buffer
	Usage(&out)
	if !strings.Contains(out.String(), "Usage: rotaseer controller") || !strings.Contains(out.String(), "rotaseer.io/force-sync") {
		t.Errorf("usage: %s", out.String())
	}
}

func TestSyncTriggers(t *testing.T) {
	old := &v1alpha1.SyncedSecret{ObjectMeta: metav1.ObjectMeta{Generation: 1}}
	statusOnly := old.DeepCopy()
	statusOnly.Status.LastForceSync = "x"
	forced := old.DeepCopy()
	forced.Annotations = map[string]string{v1alpha1.ForceSyncAnnotation: "now"}
	edited := old.DeepCopy()
	edited.Generation = 2
	cases := map[string]struct {
		next client.Object
		want bool
	}{"status only": {statusOnly, false}, "force sync": {forced, true}, "spec edit": {edited, true}}
	for name, tc := range cases {
		if got := syncTriggers.Update(event.UpdateEvent{ObjectOld: old, ObjectNew: tc.next}); got != tc.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
	if !syncTriggers.Create(event.CreateEvent{Object: old}) {
		t.Error("create must trigger")
	}
}

func TestIndexBySource(t *testing.T) {
	s := &v1alpha1.SyncedSecret{ObjectMeta: metav1.ObjectMeta{Namespace: "a", Name: "x"}, Spec: v1alpha1.SyncedSecretSpec{SourceRef: v1alpha1.SourceRef{Kind: v1alpha1.SecretSourceKind, Name: "store"}}}
	if got := indexBySource(s); len(got) != 1 || got[0] != "SecretSource/a/store" {
		t.Errorf("namespaced: %v", got)
	}
	s.Spec.SourceRef.Kind = v1alpha1.ClusterSecretSourceKind
	if got := indexBySource(s); got[0] != "ClusterSecretSource/store" {
		t.Errorf("cluster: %v", got)
	}
	if indexBySource(&v1alpha1.SecretSource{}) != nil {
		t.Error("other types are not indexed")
	}
}

// Setup must wire every controller without talking to an API server.
func TestSetupRegistersControllers(t *testing.T) {
	scheme, err := NewScheme()
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := manager.New(&rest.Config{Host: "http://127.0.0.1:1"}, manager.Options{
		Scheme:  scheme,
		Metrics: metricsserver.Options{BindAddress: "0"},
		Client:  client.Options{Cache: &client.CacheOptions{DisableFor: uncached()}},
		MapperProvider: func(*rest.Config, *http.Client) (meta.RESTMapper, error) {
			mapper := meta.NewDefaultRESTMapper([]schema.GroupVersion{v1alpha1.GroupVersion})
			mapper.Add(v1alpha1.GroupVersion.WithKind("SyncedSecret"), meta.RESTScopeNamespace)
			mapper.Add(v1alpha1.GroupVersion.WithKind("SecretSource"), meta.RESTScopeNamespace)
			mapper.Add(v1alpha1.GroupVersion.WithKind("ClusterSecretSource"), meta.RESTScopeRoot)
			return mapper, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Namespaces: []string{"default"}, AuthNamespace: "default", SourceCheckInterval: time.Minute, SyncTimeout: time.Second}
	if err := Setup(context.Background(), mgr, opts, providers.Default()); err != nil {
		t.Fatal(err)
	}
}
