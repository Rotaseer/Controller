package controller

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	"github.com/riseagain-digital/rotaseer/internal/provider"
	providerfake "github.com/riseagain-digital/rotaseer/internal/provider/fake"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/events"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const (
	ns          = "payments"
	secretValue = "s3cr3t-value-one"
	newValue    = "s3cr3t-value-two"
)

// counting wraps a provider and counts Get calls.
type counting struct {
	provider.Provider
	gets *atomic.Int32
}

func (c counting) Get(ctx context.Context, ref provider.Ref) (provider.Value, error) {
	c.gets.Add(1)
	return c.Provider.Get(ctx, ref)
}

type harness struct {
	t        *testing.T
	client   client.Client
	r        *SyncedSecretReconciler
	recorder *events.FakeRecorder
	gets     *atomic.Int32
	now      time.Time
	sources  []provider.Source
}

func fakeSource(entries ...v1alpha1.FakeEntry) *v1alpha1.SecretSource {
	return &v1alpha1.SecretSource{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "store", UID: "source-uid", Generation: 1},
		Spec:       v1alpha1.SecretSourceSpec{Provider: v1alpha1.ProviderSpec{Fake: &v1alpha1.FakeProvider{Data: entries}}},
	}
}

func syncedSecret(mutate ...func(*v1alpha1.SyncedSecret)) *v1alpha1.SyncedSecret {
	s := &v1alpha1.SyncedSecret{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "orders-db", UID: "synced-uid", Generation: 1},
		Spec: v1alpha1.SyncedSecretSpec{
			SourceRef:       v1alpha1.SourceRef{Kind: v1alpha1.SecretSourceKind, Name: "store"},
			RefreshInterval: &metav1.Duration{Duration: 10 * time.Minute},
			Target:          v1alpha1.TargetSpec{Name: "orders-db"},
			Data:            []v1alpha1.DataEntry{{SecretKey: "password", RemoteRef: v1alpha1.RemoteRef{Key: "prod/orders-db"}}},
		},
	}
	for _, m := range mutate {
		m(s)
	}
	return s
}

func deployment(name string, spec corev1.PodSpec) *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		Spec:       appsv1.DeploymentSpec{Template: corev1.PodTemplateSpec{Spec: spec}},
	}
}

func envConsumer(secret string) corev1.PodSpec {
	return corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Env: []corev1.EnvVar{{
		Name: "DB_PASSWORD", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: secret}, Key: "password"}},
	}}}}}
}

func newHarness(t *testing.T, objects ...client.Object) *harness {
	t.Helper()
	return newHarnessWith(t, nil, objects...)
}

func newHarnessWith(t *testing.T, funcs *interceptor.Funcs, objects ...client.Object) *harness {
	t.Helper()
	scheme, err := NewScheme()
	if err != nil {
		t.Fatal(err)
	}
	builder := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(objects...).
		WithStatusSubresource(&v1alpha1.SyncedSecret{}, &v1alpha1.SecretSource{}, &v1alpha1.ClusterSecretSource{}).
		WithIndex(&v1alpha1.SyncedSecret{}, sourceIndex, indexBySource)
	if funcs != nil {
		builder = builder.WithInterceptorFuncs(*funcs)
	}
	kube := builder.Build()
	h := &harness{t: t, client: kube, recorder: events.NewFakeRecorder(100), gets: &atomic.Int32{}, now: time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)}
	registry := provider.NewRegistry()
	registry.Register("fake", func(ctx context.Context, source provider.Source, creds provider.Credentials) (provider.Provider, error) {
		h.sources = append(h.sources, source)
		built, err := providerfake.Factory(ctx, source, creds)
		if err != nil {
			return nil, err
		}
		return counting{Provider: built, gets: h.gets}, nil
	})
	h.r = &SyncedSecretReconciler{
		Client: kube, Reader: kube, Tokens: kube, Registry: registry, Recorder: h.recorder,
		AuthNamespace: "rotaseer-system", AllowRollout: true, SyncTimeout: 5 * time.Second,
		Now: func() time.Time { return h.now },
	}
	return h
}

func (h *harness) reconcile(name string) reconcile.Result {
	h.t.Helper()
	result, err := h.r.Reconcile(context.Background(), reconcile.Request{NamespacedName: types.NamespacedName{Namespace: ns, Name: name}})
	if err != nil {
		h.t.Fatalf("reconcile: %v", err)
	}
	return result
}

func (h *harness) synced(name string) *v1alpha1.SyncedSecret {
	h.t.Helper()
	var s v1alpha1.SyncedSecret
	if err := h.client.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: name}, &s); err != nil {
		h.t.Fatal(err)
	}
	return &s
}

func (h *harness) secret(name string) *corev1.Secret {
	h.t.Helper()
	var s corev1.Secret
	if err := h.client.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: name}, &s); err != nil {
		h.t.Fatal(err)
	}
	return &s
}

func (h *harness) events() []string {
	var out []string
	for {
		select {
		case e := <-h.recorder.Events:
			out = append(out, e)
		default:
			return out
		}
	}
}

// assertNoValues checks that no value shows up outside Secret data.
func (h *harness) assertNoValues(name string, recorded []string, values ...string) {
	h.t.Helper()
	status, _ := json.Marshal(h.synced(name).Status)
	var secrets corev1.SecretList
	_ = h.client.List(context.Background(), &secrets)
	var meta []byte
	for _, s := range secrets.Items {
		raw, _ := json.Marshal(s.ObjectMeta)
		meta = append(meta, raw...)
	}
	for _, value := range values {
		for _, where := range []string{string(status), string(meta), strings.Join(recorded, "\n")} {
			if strings.Contains(where, value) {
				h.t.Errorf("value %q leaked into %s", value, where)
			}
		}
	}
}

func ready(s *v1alpha1.SyncedSecret) *metav1.Condition {
	return meta.FindStatusCondition(s.Status.Conditions, v1alpha1.ConditionReady)
}

func TestInitialSyncCreatesManagedSecret(t *testing.T) {
	h := newHarness(t, fakeSource(v1alpha1.FakeEntry{Key: "prod/orders-db", Value: secretValue, Version: "v1"}), syncedSecret())
	result := h.reconcile("orders-db")
	if result.RequeueAfter != 10*time.Minute {
		t.Errorf("requeue: %v", result.RequeueAfter)
	}
	secret := h.secret("orders-db")
	if string(secret.Data["password"]) != secretValue {
		t.Errorf("data: %v", secret.Data)
	}
	if secret.Labels[v1alpha1.ManagedByLabel] != v1alpha1.ManagedByValue {
		t.Errorf("label: %v", secret.Labels)
	}
	if got := secret.Annotations[v1alpha1.SyncedVersionsAnnotation]; got != `{"prod/orders-db":"v1"}` {
		t.Errorf("versions annotation: %q", got)
	}
	if len(secret.OwnerReferences) != 1 || secret.OwnerReferences[0].UID != "synced-uid" || secret.OwnerReferences[0].Kind != "SyncedSecret" || !*secret.OwnerReferences[0].Controller {
		t.Errorf("owner: %+v", secret.OwnerReferences)
	}
	s := h.synced("orders-db")
	if c := ready(s); c == nil || c.Status != metav1.ConditionTrue || c.Reason != ReasonSynced {
		t.Errorf("ready: %+v", c)
	}
	if len(s.Status.SyncedVersions) != 1 || s.Status.SyncedVersions[0].Version != "v1" || s.Status.ObservedGeneration != 1 || s.Status.LastSyncTime == nil || s.Status.LastChangeTime == nil {
		t.Errorf("status: %+v", s.Status)
	}
	recorded := h.events()
	if len(recorded) != 1 || !strings.Contains(recorded[0], "Normal Synced Secret orders-db created, versions prod/orders-db=v1") {
		t.Errorf("events: %v", recorded)
	}
	h.assertNoValues("orders-db", recorded, secretValue)
}

func TestNotDueSkipsProviderAndForceSyncRuns(t *testing.T) {
	h := newHarness(t, fakeSource(v1alpha1.FakeEntry{Key: "prod/orders-db", Value: secretValue}), syncedSecret())
	h.reconcile("orders-db")
	h.events()
	if h.gets.Load() != 1 {
		t.Fatalf("first sync gets: %d", h.gets.Load())
	}
	firstChange := h.synced("orders-db").Status.LastChangeTime

	h.now = h.now.Add(4 * time.Minute)
	result := h.reconcile("orders-db")
	if h.gets.Load() != 1 || result.RequeueAfter != 6*time.Minute {
		t.Errorf("not due: gets=%d requeue=%v", h.gets.Load(), result.RequeueAfter)
	}

	s := h.synced("orders-db")
	s.Annotations = map[string]string{v1alpha1.ForceSyncAnnotation: "1730548800"}
	if err := h.client.Update(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	h.reconcile("orders-db")
	if h.gets.Load() != 2 {
		t.Errorf("force sync did not fetch: %d", h.gets.Load())
	}
	s = h.synced("orders-db")
	if s.Status.LastForceSync != "1730548800" || !s.Status.LastChangeTime.Equal(firstChange) || !s.Status.LastSyncTime.Time.Equal(h.now) {
		t.Errorf("force status: %+v", s.Status)
	}
	if recorded := h.events(); len(recorded) != 0 {
		t.Errorf("no change must not emit events: %v", recorded)
	}
	h.reconcile("orders-db")
	if h.gets.Load() != 2 {
		t.Error("a handled force-sync value must not sync again")
	}

	h.now = h.now.Add(11 * time.Minute)
	h.reconcile("orders-db")
	if h.gets.Load() != 3 {
		t.Error("refresh interval passed, expected a sync")
	}
}

func TestSourceChangeUpdatesSecretAndRollsOut(t *testing.T) {
	consumer := deployment("orders-api", envConsumer("orders-db"))
	other := deployment("billing", envConsumer("billing-db"))
	pullOnly := deployment("pull-only", corev1.PodSpec{ImagePullSecrets: []corev1.LocalObjectReference{{Name: "orders-db"}}})
	sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "orders-worker"}, Spec: appsv1.StatefulSetSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
		Volumes: []corev1.Volume{{Name: "creds", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: "orders-db"}}}},
	}}}}
	h := newHarness(t, fakeSource(v1alpha1.FakeEntry{Key: "prod/orders-db", Value: secretValue, Version: "v1"}),
		syncedSecret(func(s *v1alpha1.SyncedSecret) { s.Spec.Rollout.Strategy = v1alpha1.RolloutAuto }),
		consumer, other, pullOnly, sts)
	h.reconcile("orders-db")
	h.events()

	var source v1alpha1.SecretSource
	_ = h.client.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: "store"}, &source)
	source.Spec.Provider.Fake.Data = append(source.Spec.Provider.Fake.Data, v1alpha1.FakeEntry{Key: "prod/orders-db", Value: newValue, Version: "v2"})
	source.Generation = 2
	if err := h.client.Update(context.Background(), &source); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(time.Minute)
	h.reconcile("orders-db")

	secret := h.secret("orders-db")
	if string(secret.Data["password"]) != newValue || secret.Annotations[v1alpha1.SyncedVersionsAnnotation] != `{"prod/orders-db":"v2"}` {
		t.Errorf("secret not updated: %q %v", secret.Data["password"], secret.Annotations)
	}
	s := h.synced("orders-db")
	if !s.Status.LastChangeTime.Time.Equal(h.now) || s.Status.SyncedVersions[0].Version != "v2" || !s.Status.SyncedVersions[0].SyncedAt.Time.Equal(h.now) {
		t.Errorf("status: %+v", s.Status)
	}
	stamp := h.now.Format(time.RFC3339)
	for _, name := range []string{"orders-api", "billing", "pull-only"} {
		var d appsv1.Deployment
		_ = h.client.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: name}, &d)
		got := d.Spec.Template.Annotations[v1alpha1.RestartedAtAnnotation]
		if (name == "orders-api") != (got == stamp) {
			t.Errorf("%s restarted-at %q", name, got)
		}
	}
	var worker appsv1.StatefulSet
	_ = h.client.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: "orders-worker"}, &worker)
	if worker.Spec.Template.Annotations[v1alpha1.RestartedAtAnnotation] != stamp {
		t.Error("statefulset consumer was not restarted")
	}
	recorded := h.events()
	if len(recorded) != 1 || !strings.Contains(recorded[0], "Normal Synced Secret orders-db updated, versions prod/orders-db=v2, restarted deployment/orders-api, statefulset/orders-worker") {
		t.Errorf("events: %v", recorded)
	}
	h.assertNoValues("orders-db", recorded, secretValue, newValue)
}

func TestRolloutDisabledAndManual(t *testing.T) {
	for _, tc := range []struct {
		name     string
		strategy v1alpha1.RolloutStrategy
		allow    bool
		event    string
	}{
		{"disabled", v1alpha1.RolloutAuto, false, "Warning RolloutDisabled"},
		{"manual", v1alpha1.RolloutManual, true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, fakeSource(v1alpha1.FakeEntry{Key: "prod/orders-db", Value: secretValue}),
				syncedSecret(func(s *v1alpha1.SyncedSecret) { s.Spec.Rollout.Strategy = tc.strategy }),
				deployment("orders-api", envConsumer("orders-db")))
			h.r.AllowRollout = tc.allow
			h.reconcile("orders-db")
			// Someone edits the managed Secret. The next pass restores it, which is a change.
			secret := h.secret("orders-db")
			secret.Data["password"] = []byte("edited")
			_ = h.client.Update(context.Background(), secret)
			h.events()
			h.reconcile("orders-db")
			if string(h.secret("orders-db").Data["password"]) != secretValue {
				t.Error("drift was not repaired")
			}
			recorded := strings.Join(h.events(), "\n")
			if tc.event != "" && !strings.Contains(recorded, tc.event) {
				t.Errorf("missing %s in %s", tc.event, recorded)
			}
			var d appsv1.Deployment
			_ = h.client.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: "orders-api"}, &d)
			if d.Spec.Template.Annotations[v1alpha1.RestartedAtAnnotation] != "" {
				t.Error("workload must not restart")
			}
		})
	}
}

func TestDataFromPropertyAndPinnedVersion(t *testing.T) {
	h := newHarness(t, fakeSource(
		v1alpha1.FakeEntry{Key: "prod/app", Value: `{"user":"app","host":"db.internal","port":5432}`, Version: "a1"},
		v1alpha1.FakeEntry{Key: "prod/token", Value: "old-token", Version: "t1"},
		v1alpha1.FakeEntry{Key: "prod/token", Value: "new-token", Version: "t2"},
	), syncedSecret(func(s *v1alpha1.SyncedSecret) {
		s.Spec.DataFrom = []v1alpha1.DataFromEntry{{Key: "prod/app"}}
		s.Spec.Data = []v1alpha1.DataEntry{
			{SecretKey: "user", RemoteRef: v1alpha1.RemoteRef{Key: "prod/app", Property: "host"}},
			{SecretKey: "token", RemoteRef: v1alpha1.RemoteRef{Key: "prod/token", Version: "t1"}},
		}
	}))
	h.reconcile("orders-db")
	data := h.secret("orders-db").Data
	if string(data["user"]) != "db.internal" || string(data["host"]) != "db.internal" || string(data["port"]) != "5432" || string(data["token"]) != "old-token" {
		t.Errorf("data: %v", data)
	}
	if h.gets.Load() != 2 {
		t.Errorf("each remote key and version should be read once, got %d", h.gets.Load())
	}
	if got := h.secret("orders-db").Annotations[v1alpha1.SyncedVersionsAnnotation]; got != `{"prod/app":"a1","prod/token":"t1"}` {
		t.Errorf("versions: %s", got)
	}
}

func TestFailures(t *testing.T) {
	cases := []struct {
		name    string
		objects []client.Object
		reason  string
		requeue time.Duration
	}{
		{"missing source", []client.Object{syncedSecret()}, ReasonSourceNotFound, errorRetry},
		{"missing remote key", []client.Object{fakeSource(), syncedSecret()}, "RemoteNotFound", errorRetry},
		{"invalid spec", []client.Object{fakeSource(), syncedSecret(func(s *v1alpha1.SyncedSecret) { s.Spec.Data = nil })}, ReasonInvalidSpec, 0},
		{"bad property", []client.Object{fakeSource(v1alpha1.FakeEntry{Key: "prod/orders-db", Value: secretValue}), syncedSecret(func(s *v1alpha1.SyncedSecret) {
			s.Spec.Data[0].RemoteRef.Property = "password"
		})}, "InvalidConfig", errorRetry},
		{"dataFrom not JSON", []client.Object{fakeSource(v1alpha1.FakeEntry{Key: "prod/orders-db", Value: secretValue}), syncedSecret(func(s *v1alpha1.SyncedSecret) {
			s.Spec.DataFrom = []v1alpha1.DataFromEntry{{Key: "prod/orders-db"}}
		})}, "InvalidConfig", errorRetry},
		{"unmanaged target", []client.Object{fakeSource(v1alpha1.FakeEntry{Key: "prod/orders-db", Value: secretValue}), syncedSecret(),
			&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "orders-db"}, Data: map[string][]byte{"password": []byte("theirs")}}}, ReasonTargetNotOwned, errorRetry},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, tc.objects...)
			result := h.reconcile("orders-db")
			if result.RequeueAfter != tc.requeue {
				t.Errorf("requeue: %v", result.RequeueAfter)
			}
			c := ready(h.synced("orders-db"))
			if c == nil || c.Status != metav1.ConditionFalse || c.Reason != tc.reason {
				t.Fatalf("condition: %+v", c)
			}
			recorded := h.events()
			if len(recorded) != 1 || !strings.HasPrefix(recorded[0], "Warning SyncFailed") {
				t.Errorf("events: %v", recorded)
			}
			h.reconcile("orders-db")
			if again := h.events(); len(again) != 0 {
				t.Errorf("a repeated failure must not emit again: %v", again)
			}
			h.assertNoValues("orders-db", recorded, secretValue)
			if tc.reason == ReasonTargetNotOwned && string(h.secret("orders-db").Data["password"]) != "theirs" {
				t.Error("an unmanaged Secret was changed")
			}
		})
	}
}

func TestClusterSourceUsesAuthNamespace(t *testing.T) {
	cluster := &v1alpha1.ClusterSecretSource{
		ObjectMeta: metav1.ObjectMeta{Name: "shared", UID: "cluster-uid", Generation: 1},
		Spec:       v1alpha1.SecretSourceSpec{Provider: v1alpha1.ProviderSpec{Fake: &v1alpha1.FakeProvider{Data: []v1alpha1.FakeEntry{{Key: "prod/orders-db", Value: secretValue}}}}},
	}
	h := newHarness(t, cluster, syncedSecret(func(s *v1alpha1.SyncedSecret) {
		s.Spec.SourceRef = v1alpha1.SourceRef{Kind: v1alpha1.ClusterSecretSourceKind, Name: "shared"}
		s.Spec.Target.Name = ""
	}))
	h.reconcile("orders-db")
	if len(h.sources) != 1 || h.sources[0].Namespace != "rotaseer-system" || h.sources[0].Kind != v1alpha1.ClusterSecretSourceKind {
		t.Errorf("sources: %+v", h.sources)
	}
	if string(h.secret("orders-db").Data["password"]) != secretValue {
		t.Error("target should default to the SyncedSecret name")
	}
	if got := versionsOf(h.secret("orders-db")); got != `{"prod/orders-db":"1"}` {
		t.Errorf("versions: %s", got)
	}
}

func versionsOf(s *corev1.Secret) string { return s.Annotations[v1alpha1.SyncedVersionsAnnotation] }

func TestDeletedSyncedSecretIsForgotten(t *testing.T) {
	h := newHarness(t, fakeSource(v1alpha1.FakeEntry{Key: "prod/orders-db", Value: secretValue}), syncedSecret())
	h.reconcile("orders-db")
	if _, ok := h.r.remembered(types.NamespacedName{Namespace: ns, Name: "orders-db"}); !ok {
		t.Fatal("expected memory after sync")
	}
	_ = h.client.Delete(context.Background(), h.synced("orders-db"))
	h.reconcile("orders-db")
	if _, ok := h.r.remembered(types.NamespacedName{Namespace: ns, Name: "orders-db"}); ok {
		t.Error("memory should be cleared")
	}
}

func TestWriteFailureIsSafe(t *testing.T) {
	scheme, _ := NewScheme()
	objects := []client.Object{fakeSource(v1alpha1.FakeEntry{Key: "prod/orders-db", Value: secretValue}), syncedSecret()}
	kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).
		WithStatusSubresource(&v1alpha1.SyncedSecret{}).
		WithInterceptorFuncs(interceptor.Funcs{Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			if _, ok := obj.(*corev1.Secret); ok {
				return apierrors.NewForbidden(corev1.Resource("secrets"), obj.GetName(), nil)
			}
			return c.Create(ctx, obj, opts...)
		}}).Build()
	registry := provider.NewRegistry()
	registry.Register("fake", providerfake.Factory)
	recorder := events.NewFakeRecorder(10)
	r := &SyncedSecretReconciler{Client: kube, Reader: kube, Registry: registry, Recorder: recorder}
	if _, err := r.Reconcile(context.Background(), reconcile.Request{NamespacedName: types.NamespacedName{Namespace: ns, Name: "orders-db"}}); err != nil {
		t.Fatal(err)
	}
	var s v1alpha1.SyncedSecret
	_ = kube.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: "orders-db"}, &s)
	c := ready(&s)
	if c == nil || c.Reason != ReasonWriteFailed || c.Message != "create Secret orders-db: Forbidden" {
		t.Errorf("condition: %+v", c)
	}
}

func TestHelpers(t *testing.T) {
	if !sameData(map[string][]byte{"a": []byte("1")}, map[string][]byte{"a": []byte("1")}) || sameData(map[string][]byte{"a": []byte("1")}, map[string][]byte{"b": []byte("1")}) {
		t.Error("sameData")
	}
	if got := encodeVersions([]remoteVersion{{"k", "1"}, {"k", "2"}, {"x", ""}}); got != `{"k":"1,2","x":""}` {
		t.Errorf("encode: %s", got)
	}
	if describeVersions([]remoteVersion{{"x", ""}}) != "x=unversioned" {
		t.Error("describe")
	}
	if validSecretKey("bad/key") || !validSecretKey("good.key_1-2") || validSecretKey("") {
		t.Error("validSecretKey")
	}
	old := metav1.NewTime(time.Unix(100, 0))
	now := time.Unix(200, 0)
	merged := mergeVersions([]v1alpha1.SyncedVersion{{Key: "a", Version: "1", SyncedAt: old}, {Key: "b", SyncedAt: old}}, []remoteVersion{{"a", "1"}, {"b", ""}}, true, now)
	if !merged[0].SyncedAt.Equal(&old) || !merged[1].SyncedAt.Time.Equal(now) {
		t.Errorf("merge: %+v", merged)
	}
	for _, err := range []error{
		provider.NewError(provider.NotFound, "", "", "", nil),
		provider.NewError(provider.Unauthorized, "", "", "", nil),
		provider.NewError(provider.Invalid, "", "", "", nil),
		provider.NewError(provider.Unavailable, "", "", "", nil),
	} {
		if reasonFor(err) == "" {
			t.Error("empty reason")
		}
	}
	if reasonFor(provider.NewError(provider.Unauthorized, "", "", "", nil)) != "Unauthorized" {
		t.Error("unauthorized reason")
	}
}

// rotate adds version v2 to the fake source and moves the clock.
func (h *harness) rotate() {
	h.t.Helper()
	var source v1alpha1.SecretSource
	_ = h.client.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: "store"}, &source)
	source.Spec.Provider.Fake.Data = append(source.Spec.Provider.Fake.Data, v1alpha1.FakeEntry{Key: "prod/orders-db", Value: newValue, Version: "v2"})
	source.Generation = 2
	if err := h.client.Update(context.Background(), &source); err != nil {
		h.t.Fatal(err)
	}
	h.now = h.now.Add(time.Minute)
}

func (h *harness) restartedAt(name string) string {
	var d appsv1.Deployment
	_ = h.client.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: name}, &d)
	return d.Spec.Template.Annotations[v1alpha1.RestartedAtAnnotation]
}

func TestFailedStatusWriteKeepsTheChange(t *testing.T) {
	var failStatus atomic.Bool
	funcs := &interceptor.Funcs{SubResourceUpdate: func(ctx context.Context, c client.Client, sub string, obj client.Object, opts ...client.SubResourceUpdateOption) error {
		if failStatus.CompareAndSwap(true, false) {
			return apierrors.NewConflict(v1alpha1.GroupVersion.WithResource("syncedsecrets").GroupResource(), obj.GetName(), nil)
		}
		return c.SubResource(sub).Update(ctx, obj, opts...)
	}}
	h := newHarnessWith(t, funcs, fakeSource(v1alpha1.FakeEntry{Key: "prod/orders-db", Value: secretValue, Version: "v1"}),
		syncedSecret(func(s *v1alpha1.SyncedSecret) { s.Spec.Rollout.Strategy = v1alpha1.RolloutAuto }),
		deployment("orders-api", envConsumer("orders-db")))
	h.reconcile("orders-db")
	h.events()
	changedAt := h.now.Add(time.Minute)
	h.rotate()
	failStatus.Store(true)
	if _, err := h.r.Reconcile(context.Background(), reconcile.Request{NamespacedName: types.NamespacedName{Namespace: ns, Name: "orders-db"}}); err == nil {
		t.Fatal("want the conflict back")
	}
	if got := h.secret("orders-db").Annotations[v1alpha1.PendingChangeAnnotation]; got == "" {
		t.Fatal("the change is not marked as pending")
	}
	h.now = h.now.Add(10 * time.Second)
	h.reconcile("orders-db")

	s := h.synced("orders-db")
	if s.Status.SyncedVersions[0].Version != "v2" || s.Status.LastChangeTime == nil || !s.Status.LastChangeTime.Time.Equal(h.now) {
		t.Errorf("status: %+v", s.Status)
	}
	if got := h.restartedAt("orders-api"); got != changedAt.Format(time.RFC3339) {
		t.Errorf("restarted-at %q", got)
	}
	recorded := h.events()
	if len(recorded) != 1 || !strings.Contains(recorded[0], "Normal Synced Secret orders-db updated, versions prod/orders-db=v2, restarted deployment/orders-api") {
		t.Errorf("events: %v", recorded)
	}
	if _, ok := h.secret("orders-db").Annotations[v1alpha1.PendingChangeAnnotation]; ok {
		t.Error("pending marker was not cleared")
	}
	gets := h.gets.Load()
	h.reconcile("orders-db")
	if h.gets.Load() != gets {
		t.Error("a finished change must not sync again before the interval")
	}
}

func TestFailedRolloutIsRetried(t *testing.T) {
	var failPatch atomic.Bool
	funcs := &interceptor.Funcs{Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
		if _, ok := obj.(*appsv1.Deployment); ok && failPatch.CompareAndSwap(true, false) {
			return apierrors.NewServiceUnavailable("try later")
		}
		return c.Patch(ctx, obj, patch, opts...)
	}}
	h := newHarnessWith(t, funcs, fakeSource(v1alpha1.FakeEntry{Key: "prod/orders-db", Value: secretValue, Version: "v1"}),
		syncedSecret(func(s *v1alpha1.SyncedSecret) { s.Spec.Rollout.Strategy = v1alpha1.RolloutAuto }),
		deployment("orders-api", envConsumer("orders-db")))
	h.reconcile("orders-db")
	h.events()
	h.rotate()
	stamp := h.now.Format(time.RFC3339)
	failPatch.Store(true)
	if result := h.reconcile("orders-db"); result.RequeueAfter != errorRetry {
		t.Errorf("requeue after %v", result.RequeueAfter)
	}
	recorded := strings.Join(h.events(), "\n")
	if !strings.Contains(recorded, "RolloutFailed") || strings.Contains(recorded, "Normal Synced") {
		t.Errorf("events after a failed rollout: %s", recorded)
	}
	if h.restartedAt("orders-api") != "" {
		t.Fatal("the failed patch went through")
	}
	if h.synced("orders-db").Status.SyncedVersions[0].Version != "v2" {
		t.Error("status must show the synced version even when the rollout failed")
	}

	h.now = h.now.Add(errorRetry)
	h.reconcile("orders-db")
	if got := h.restartedAt("orders-api"); got != stamp {
		t.Errorf("retry restarted-at %q, want %q", got, stamp)
	}
	recorded = strings.Join(h.events(), "\n")
	if !strings.Contains(recorded, "Normal Synced Secret orders-db updated, versions prod/orders-db=v2, restarted deployment/orders-api") {
		t.Errorf("events after the retry: %s", recorded)
	}
	if _, ok := h.secret("orders-db").Annotations[v1alpha1.PendingChangeAnnotation]; ok {
		t.Error("pending marker was not cleared")
	}
}
