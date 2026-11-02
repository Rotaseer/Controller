package fake

import (
	"context"
	"testing"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	"github.com/riseagain-digital/rotaseer/internal/provider"
)

func TestGetVersions(t *testing.T) {
	ctx := context.Background()
	p := New([]v1alpha1.FakeEntry{
		{Key: "prod/db", Value: "old"},
		{Key: "prod/db", Value: "new"},
		{Key: "prod/api", Value: `{"token":"t1"}`, Version: "v7"},
	})
	value, err := p.Get(ctx, provider.Ref{Key: "prod/db"})
	if err != nil || string(value.Data) != "new" || value.Version != "2" {
		t.Fatalf("current: %q %q %v", value.Data, value.Version, err)
	}
	value, err = p.Get(ctx, provider.Ref{Key: "prod/db", Version: "1"})
	if err != nil || string(value.Data) != "old" {
		t.Fatalf("pinned: %q %v", value.Data, err)
	}
	if _, err := p.Get(ctx, provider.Ref{Key: "prod/db", Version: "9"}); provider.CategoryOf(err) != provider.NotFound {
		t.Errorf("missing version: %v", err)
	}
	if _, err := p.Get(ctx, provider.Ref{Key: "nope"}); !provider.IsNotFound(err) {
		t.Errorf("missing key: %v", err)
	}
	value, err = provider.Fetch(ctx, p, provider.Ref{Key: "prod/api", Property: "token"})
	if err != nil || string(value.Data) != "t1" || value.Version != "v7" {
		t.Errorf("property: %q %q %v", value.Data, value.Version, err)
	}

	value.Data[0] = 'X'
	again, _ := provider.Fetch(ctx, p, provider.Ref{Key: "prod/api", Property: "token"})
	if string(again.Data) != "t1" {
		t.Error("Get must return a copy")
	}
}

func TestPutAndDescribe(t *testing.T) {
	ctx := context.Background()
	p := New([]v1alpha1.FakeEntry{{Key: "k", Value: "a"}})
	id, err := p.Put(ctx, "k", []byte("b"))
	if err != nil || id != "2" {
		t.Fatalf("put: %q %v", id, err)
	}
	id, err = p.Put(ctx, "new", []byte("c"))
	if err != nil || id != "1" {
		t.Fatalf("put new key: %q %v", id, err)
	}
	if _, err := p.Put(ctx, "", nil); provider.CategoryOf(err) != provider.Invalid {
		t.Errorf("empty key: %v", err)
	}
	meta, err := p.Describe(ctx, "k")
	if err != nil {
		t.Fatal(err)
	}
	if meta.CurrentVersion != "2" || len(meta.Versions) != 2 || !meta.Versions[1].Current || meta.Versions[0].Current || meta.UpdatedAt == nil {
		t.Errorf("describe: %+v", meta)
	}
	if _, err := p.Describe(ctx, "nope"); !provider.IsNotFound(err) {
		t.Errorf("describe missing: %v", err)
	}
	value, _ := p.Get(ctx, provider.Ref{Key: "k"})
	if string(value.Data) != "b" {
		t.Errorf("put value not current: %q", value.Data)
	}
}

func TestPutSkipsUsedIDs(t *testing.T) {
	p := New([]v1alpha1.FakeEntry{{Key: "k", Value: "a", Version: "2"}})
	id, _ := p.Put(context.Background(), "k", []byte("b"))
	if id != "3" {
		t.Errorf("id should skip the used one, got %q", id)
	}
}

func TestFactory(t *testing.T) {
	built, err := Factory(context.Background(), provider.Source{Spec: v1alpha1.ProviderSpec{Fake: &v1alpha1.FakeProvider{Data: []v1alpha1.FakeEntry{{Key: "a", Value: "b"}}}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if checker, ok := built.(provider.Checker); !ok || checker.Check(context.Background()) != nil {
		t.Error("fake should pass its check")
	}
	if _, err := Factory(context.Background(), provider.Source{}, nil); provider.CategoryOf(err) != provider.Invalid {
		t.Errorf("missing spec: %v", err)
	}
}
