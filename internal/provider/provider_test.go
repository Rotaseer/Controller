package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

type memory map[string]Value

func (m memory) Get(_ context.Context, ref Ref) (Value, error) {
	if ref.Property != "" {
		return Value{}, errors.New("providers must not see the property")
	}
	value, ok := m[ref.Key]
	if !ok {
		return Value{}, NewError(NotFound, "memory", "get", ref.Key, nil)
	}
	return value, nil
}
func (m memory) Describe(context.Context, string) (Metadata, error)  { return Metadata{}, nil }
func (m memory) Put(context.Context, string, []byte) (string, error) { return "", nil }

func TestFetchAppliesProperty(t *testing.T) {
	p := memory{"db": {Data: []byte(`{"user":"app","port":5432,"nested":{"host":"h"}}`), Version: "v2"}, "plain": {Data: []byte("hunter2")}}
	ctx := context.Background()
	cases := map[string]string{"user": "app", "port": "5432", "nested.host": "h", "nested": `{"host":"h"}`}
	for property, want := range cases {
		value, err := Fetch(ctx, p, Ref{Key: "db", Property: property})
		if err != nil || string(value.Data) != want || value.Version != "v2" {
			t.Errorf("%s: %q %q %v", property, value.Data, value.Version, err)
		}
	}
	if _, err := Fetch(ctx, p, Ref{Key: "db", Property: "missing"}); CategoryOf(err) != Invalid {
		t.Errorf("missing property: %v", err)
	}
	_, err := Fetch(ctx, p, Ref{Key: "plain", Property: "x"})
	if CategoryOf(err) != Invalid || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("not an object: %v", err)
	}
	value, err := Fetch(ctx, p, Ref{Key: "plain"})
	if err != nil || string(value.Data) != "hunter2" {
		t.Errorf("plain: %q %v", value.Data, err)
	}
	if _, err := Fetch(ctx, p, Ref{Key: "none"}); !IsNotFound(err) {
		t.Errorf("not found: %v", err)
	}
}

func TestSplitJSON(t *testing.T) {
	fields, err := SplitJSON([]byte(`{"a":"1","b":true,"c":[1,2]}`))
	if err != nil || string(fields["a"]) != "1" || string(fields["b"]) != "true" || string(fields["c"]) != "[1,2]" {
		t.Errorf("split: %v %v", fields, err)
	}
	if _, err := SplitJSON([]byte("secret-text")); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("bad input: %v", err)
	}
	if _, err := SplitJSON([]byte(`{"a":`)); err == nil {
		t.Error("broken JSON should fail")
	}
}

func TestErrorMessagesAreSafe(t *testing.T) {
	cause := errors.New("response body: password=hunter2")
	err := NewError(Unauthorized, "aws", "get", "prod/db", cause)
	if got := err.Error(); got != "aws get prod/db: unauthorized" {
		t.Errorf("message: %q", got)
	}
	if !errors.Is(err, cause) {
		t.Error("cause should unwrap")
	}
	wrapped := fmt.Errorf("sync: %w", err)
	if CategoryOf(wrapped) != Unauthorized || SafeMessage(wrapped) != "aws get prod/db: unauthorized" {
		t.Errorf("wrapped: %v %q", CategoryOf(wrapped), SafeMessage(wrapped))
	}
	if msg := SafeMessage(cause); strings.Contains(msg, "hunter2") || msg != "request failed: unavailable" {
		t.Errorf("unknown error leaked: %q", msg)
	}
	if SafeMessage(context.DeadlineExceeded) != "request timed out: unavailable" || SafeMessage(nil) != "" || CategoryOf(nil) != "" {
		t.Error("special cases")
	}
	if CategoryOf(ErrNotImplemented) != Invalid || !strings.Contains(SafeMessage(ErrNotImplemented), "not implemented") {
		t.Error("not implemented should be invalid")
	}
	if got := NewError(NotFound, "", "", "", nil).WithDetail("x").Error(); got != "request: not_found, x" {
		t.Errorf("minimal: %q", got)
	}
}

func TestRegistry(t *testing.T) {
	registry := NewRegistry()
	registry.Register("fake", func(context.Context, Source, Credentials) (Provider, error) { return memory{}, nil })
	if _, err := registry.Build(context.Background(), Source{Spec: v1alpha1.ProviderSpec{Fake: &v1alpha1.FakeProvider{}}}, nil); err != nil {
		t.Errorf("build: %v", err)
	}
	if _, err := registry.Build(context.Background(), Source{Spec: v1alpha1.ProviderSpec{AWS: &v1alpha1.AWSProvider{}}}, nil); CategoryOf(err) != Invalid {
		t.Errorf("unregistered: %v", err)
	}
	if _, err := registry.Build(context.Background(), Source{}, nil); CategoryOf(err) != Invalid {
		t.Errorf("empty spec: %v", err)
	}
	if names := registry.Names(); len(names) != 1 || names[0] != "fake" {
		t.Errorf("names: %v", names)
	}
}

func TestClusterCredentials(t *testing.T) {
	ctx := context.Background()
	objects := []client.Object{
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: "team", Name: "aws-keys"}, Data: map[string][]byte{"id": []byte("AKIA"), "empty": {}}},
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: "other", Name: "aws-keys"}, Data: map[string][]byte{"id": []byte("OTHER")}},
		&corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Namespace: "team", Name: "reader", Annotations: map[string]string{"role": "arn"}}},
	}
	kube := fake.NewClientBuilder().WithObjects(objects...).Build()
	creds := NewClusterCredentials(kube, kube, "team")

	value, err := creds.SecretKey(ctx, "aws-keys", "id")
	if err != nil || string(value) != "AKIA" {
		t.Fatalf("secret key: %q %v", value, err)
	}
	if _, err := creds.SecretKey(ctx, "aws-keys", "empty"); !IsNotFound(err) {
		t.Errorf("empty key: %v", err)
	}
	if _, err := creds.SecretKey(ctx, "missing", "id"); !IsNotFound(err) {
		t.Errorf("missing secret: %v", err)
	}
	annotations, err := creds.ServiceAccountAnnotations(ctx, "reader")
	if err != nil || annotations["role"] != "arn" {
		t.Errorf("annotations: %v %v", annotations, err)
	}
	token, err := creds.ServiceAccountToken(ctx, "reader", []string{"sts.amazonaws.com"})
	if err != nil || token == "" {
		t.Errorf("token: %q %v", token, err)
	}
	if _, err := NewClusterCredentials(kube, nil, "team").ServiceAccountToken(ctx, "reader", nil); CategoryOf(err) != Invalid {
		t.Errorf("no token client: %v", err)
	}

	forbidden := fake.NewClientBuilder().WithInterceptorFuncs(interceptor.Funcs{
		Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
			return apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "aws-keys", errors.New("no"))
		},
		SubResourceCreate: func(context.Context, client.Client, string, client.Object, client.Object, ...client.SubResourceCreateOption) error {
			return apierrors.NewServiceUnavailable("down")
		},
	}).Build()
	denied := NewClusterCredentials(forbidden, forbidden, "team")
	if _, err := denied.SecretKey(ctx, "aws-keys", "id"); CategoryOf(err) != Unauthorized {
		t.Errorf("forbidden: %v", err)
	}
	if _, err := denied.ServiceAccountToken(ctx, "reader", nil); CategoryOf(err) != Unavailable {
		t.Errorf("token down: %v", err)
	}
}

func TestStaticCredentials(t *testing.T) {
	ctx := context.Background()
	creds := StaticCredentials{
		Secrets:     map[string]map[string][]byte{"s": {"k": []byte("v")}},
		Tokens:      map[string]string{"sa": "tok"},
		Annotations: map[string]map[string]string{"sa": {"a": "b"}},
	}
	if v, err := creds.SecretKey(ctx, "s", "k"); err != nil || string(v) != "v" {
		t.Error("secret key")
	}
	if _, err := creds.SecretKey(ctx, "s", "x"); !IsNotFound(err) {
		t.Error("missing key")
	}
	if tok, err := creds.ServiceAccountToken(ctx, "sa", nil); err != nil || tok != "tok" {
		t.Error("token")
	}
	if _, err := creds.ServiceAccountToken(ctx, "x", nil); !IsNotFound(err) {
		t.Error("missing token")
	}
	if a, err := creds.ServiceAccountAnnotations(ctx, "sa"); err != nil || a["a"] != "b" {
		t.Error("annotations")
	}
	if _, err := creds.ServiceAccountAnnotations(ctx, "x"); !IsNotFound(err) {
		t.Error("missing annotations")
	}
}

func TestCategoryForStatus(t *testing.T) {
	cases := map[int]Category{404: NotFound, 410: NotFound, 401: Unauthorized, 403: Unauthorized, 400: Invalid, 409: Invalid, 429: Unavailable, 500: Unavailable, 503: Unavailable, 200: Unavailable}
	for code, want := range cases {
		if got := CategoryForStatus(code); got != want {
			t.Errorf("status %d: got %s, want %s", code, got, want)
		}
	}
}
