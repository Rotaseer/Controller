package vault

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	"github.com/riseagain-digital/rotaseer/internal/provider"
)

type kvVersion struct {
	data      map[string]any
	created   string
	deleted   bool
	destroyed bool
}

// fakeVault serves the KV v2, Kubernetes login and token lookup endpoints.
type fakeVault struct {
	mu     sync.Mutex
	mount  string
	kv     map[string][]*kvVersion
	logins []string
	paths  []string
}

const goodToken = "hvs.good"

func newFakeVault(mount string) *fakeVault {
	return &fakeVault{mount: mount, kv: map[string][]*kvVersion{
		"orders/db": {
			{data: map[string]any{"username": "orders", "password": "old-pass"}, created: "2026-01-01T10:00:00.123456Z"},
			{data: map[string]any{"username": "orders", "password": "new-pass", "port": 5432}, created: "2026-02-01T10:00:00Z"},
		},
		"orders/gone": {{data: map[string]any{"a": "b"}, created: "2026-01-01T10:00:00Z", deleted: true}},
	}}
}

func (f *fakeVault) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paths = append(f.paths, r.URL.EscapedPath())
	path := strings.TrimPrefix(r.URL.Path, "/v1/")
	if strings.HasPrefix(path, "auth/") && strings.HasSuffix(path, "/login") {
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.logins = append(f.logins, path+"|"+in["role"]+"|"+in["jwt"])
		if in["jwt"] != "sa-jwt" || in["role"] != "orders" {
			vaultError(w, 403, "permission denied")
			return
		}
		writeJSON(w, map[string]any{"auth": map[string]any{"client_token": goodToken, "lease_duration": 600}})
		return
	}
	if r.Header.Get("X-Vault-Token") != goodToken {
		vaultError(w, 403, "permission denied")
		return
	}
	if path == "auth/token/lookup-self" {
		writeJSON(w, map[string]any{"data": map[string]any{"ttl": 100}})
		return
	}
	if !strings.HasPrefix(path, f.mount+"/") {
		vaultError(w, 404, "no handler for route")
		return
	}
	rest := strings.TrimPrefix(path, f.mount+"/")
	switch {
	case strings.HasPrefix(rest, "data/") && r.Method == http.MethodGet:
		key := strings.TrimPrefix(rest, "data/")
		versions := f.kv[key]
		if len(versions) == 0 {
			vaultError(w, 404, "")
			return
		}
		n := len(versions)
		if v := r.URL.Query().Get("version"); v != "" {
			n, _ = strconv.Atoi(v)
		}
		if n < 1 || n > len(versions) {
			vaultError(w, 404, "")
			return
		}
		v := versions[n-1]
		meta := map[string]any{"version": n, "created_time": v.created, "destroyed": v.destroyed, "deletion_time": ""}
		if v.deleted {
			meta["deletion_time"] = "2026-03-01T00:00:00Z"
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"data": nil, "metadata": meta}})
			return
		}
		writeJSON(w, map[string]any{"data": map[string]any{"data": v.data, "metadata": meta}})
	case strings.HasPrefix(rest, "data/") && (r.Method == http.MethodPost || r.Method == http.MethodPut):
		key := strings.TrimPrefix(rest, "data/")
		var in struct {
			Data map[string]any `json:"data"`
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &in); err != nil || in.Data == nil {
			vaultError(w, 400, "no data provided")
			return
		}
		f.kv[key] = append(f.kv[key], &kvVersion{data: in.Data, created: "2026-04-01T00:00:00Z"})
		writeJSON(w, map[string]any{"data": map[string]any{"version": len(f.kv[key]), "created_time": "2026-04-01T00:00:00Z"}})
	case strings.HasPrefix(rest, "metadata/"):
		key := strings.TrimPrefix(rest, "metadata/")
		versions := f.kv[key]
		if len(versions) == 0 {
			vaultError(w, 404, "")
			return
		}
		list := map[string]any{}
		for i, v := range versions {
			deletion := ""
			if v.deleted {
				deletion = "2026-03-01T00:00:00Z"
			}
			list[strconv.Itoa(i+1)] = map[string]any{"created_time": v.created, "deletion_time": deletion, "destroyed": v.destroyed}
		}
		writeJSON(w, map[string]any{"data": map[string]any{
			"current_version": len(versions), "created_time": versions[0].created,
			"updated_time": versions[len(versions)-1].created, "versions": list,
		}})
	default:
		vaultError(w, 404, "")
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func vaultError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	errs := []string{}
	if message != "" {
		errs = append(errs, message+" s3cr3t")
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"errors": errs})
}

func tokenSource(server, mount string) provider.Source {
	return provider.Source{Kind: v1alpha1.SecretSourceKind, Name: "vault", Namespace: "demo", Spec: v1alpha1.ProviderSpec{Vault: &v1alpha1.VaultProvider{
		Server: server, Mount: mount, Auth: v1alpha1.VaultAuth{TokenSecretRef: &v1alpha1.SecretKeyRef{Name: "vault-token", Key: "token"}},
	}}}
}

func tokenCreds(token string) provider.StaticCredentials {
	return provider.StaticCredentials{Secrets: map[string]map[string][]byte{"vault-token": {"token": []byte(token + "\n")}}}
}

func setup(t *testing.T, mount string) (*fakeVault, *httptest.Server) {
	t.Helper()
	f := newFakeVault(mount)
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

func build(t *testing.T, source provider.Source, creds provider.Credentials) *Provider {
	t.Helper()
	p, err := NewWithOptions(context.Background(), source, creds, Options{AllowHTTP: true})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return p
}

func TestGet(t *testing.T) {
	_, srv := setup(t, "secret")
	p := build(t, tokenSource(srv.URL, ""), tokenCreds(goodToken))
	ctx := context.Background()

	got, err := p.Get(ctx, provider.Ref{Key: "orders/db"})
	if err != nil || got.Version != "2" {
		t.Fatalf("current: %+v %v", got, err)
	}
	var object map[string]any
	if err := json.Unmarshal(got.Data, &object); err != nil || object["password"] != "new-pass" {
		t.Fatalf("value: %s %v", got.Data, err)
	}
	got, err = p.Get(ctx, provider.Ref{Key: "/orders/db", Version: "1"})
	if err != nil || got.Version != "1" || !strings.Contains(string(got.Data), "old-pass") {
		t.Fatalf("by version: %+v %v", got, err)
	}
	got, err = provider.Fetch(ctx, p, provider.Ref{Key: "orders/db", Property: "password"})
	if err != nil || string(got.Data) != "new-pass" {
		t.Fatalf("property: %+v %v", got, err)
	}
	got, err = provider.Fetch(ctx, p, provider.Ref{Key: "orders/db", Property: "port"})
	if err != nil || string(got.Data) != "5432" {
		t.Fatalf("number property: %+v %v", got, err)
	}
	fields, err := provider.SplitJSON(mustGet(t, p, "orders/db").Data)
	if err != nil || string(fields["username"]) != "orders" || len(fields) != 3 {
		t.Fatalf("dataFrom: %v %v", fields, err)
	}
}

func mustGet(t *testing.T, p *Provider, key string) provider.Value {
	t.Helper()
	v, err := p.Get(context.Background(), provider.Ref{Key: key})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestErrors(t *testing.T) {
	_, srv := setup(t, "kv")
	p := build(t, tokenSource(srv.URL, "kv"), tokenCreds(goodToken))
	ctx := context.Background()
	cases := []struct {
		ref  provider.Ref
		want provider.Category
	}{
		{provider.Ref{Key: "orders/missing"}, provider.NotFound},
		{provider.Ref{Key: "orders/db", Version: "9"}, provider.NotFound},
		{provider.Ref{Key: "orders/gone"}, provider.NotFound},
		{provider.Ref{Key: "orders/db", Version: "latest"}, provider.Invalid},
		{provider.Ref{Key: "orders/../sys"}, provider.Invalid},
		{provider.Ref{Key: ""}, provider.Invalid},
	}
	for _, c := range cases {
		_, err := p.Get(ctx, c.ref)
		if provider.CategoryOf(err) != c.want {
			t.Errorf("%+v: got %v, want %s", c.ref, err, c.want)
		}
	}

	denied := build(t, tokenSource(srv.URL, "kv"), tokenCreds("hvs.bad"))
	_, err := denied.Get(ctx, provider.Ref{Key: "orders/db"})
	if provider.CategoryOf(err) != provider.Unauthorized || strings.Contains(provider.SafeMessage(err), "s3cr3t") {
		t.Fatalf("denied: %v", err)
	}
	if err := denied.Check(ctx); provider.CategoryOf(err) != provider.Unauthorized {
		t.Fatalf("check denied: %v", err)
	}
	if err := p.Check(ctx); err != nil {
		t.Fatalf("check: %v", err)
	}

	missing := build(t, tokenSource(srv.URL, "kv"), provider.StaticCredentials{})
	if _, err := missing.Get(ctx, provider.Ref{Key: "orders/db"}); provider.CategoryOf(err) != provider.NotFound {
		t.Fatalf("missing token secret: %v", err)
	}

	srv.Close()
	if _, err := p.Get(ctx, provider.Ref{Key: "orders/db"}); provider.CategoryOf(err) != provider.Unavailable {
		t.Fatalf("server down: %v", err)
	}
}

func TestKubernetesAuth(t *testing.T) {
	f, srv := setup(t, "secret")
	source := provider.Source{Kind: v1alpha1.SecretSourceKind, Name: "vault", Namespace: "demo", Spec: v1alpha1.ProviderSpec{Vault: &v1alpha1.VaultProvider{
		Server: srv.URL + "/", Auth: v1alpha1.VaultAuth{Kubernetes: &v1alpha1.VaultKubernetesAuth{Role: "orders", ServiceAccount: "orders-sa", MountPath: "auth/k8s-demo"}},
	}}}
	creds := provider.StaticCredentials{Tokens: map[string]string{"orders-sa": "sa-jwt"}}
	p := build(t, source, creds)
	ctx := context.Background()
	if _, err := p.Get(ctx, provider.Ref{Key: "orders/db"}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Describe(ctx, "orders/db"); err != nil {
		t.Fatal(err)
	}
	if len(f.logins) != 1 || f.logins[0] != "auth/k8s-demo/login|orders|sa-jwt" {
		t.Fatalf("logins: %v", f.logins)
	}

	source.Spec.Vault.Auth.Kubernetes = &v1alpha1.VaultKubernetesAuth{Role: "other", ServiceAccount: "orders-sa"}
	wrongRole := build(t, source, creds)
	if _, err := wrongRole.Get(ctx, provider.Ref{Key: "orders/db"}); provider.CategoryOf(err) != provider.Unauthorized {
		t.Fatalf("wrong role: %v", err)
	}
	if last := f.logins[len(f.logins)-1]; !strings.HasPrefix(last, "auth/kubernetes/login|") {
		t.Fatalf("default mount not used: %s", last)
	}
	noToken := build(t, source, provider.StaticCredentials{})
	if _, err := noToken.Get(ctx, provider.Ref{Key: "orders/db"}); provider.CategoryOf(err) != provider.NotFound {
		t.Fatalf("no service account token: %v", err)
	}
}

func TestDescribe(t *testing.T) {
	f, srv := setup(t, "secret")
	p := build(t, tokenSource(srv.URL, ""), tokenCreds(goodToken))
	ctx := context.Background()
	meta, err := p.Describe(ctx, "orders/db")
	if err != nil {
		t.Fatal(err)
	}
	if meta.CurrentVersion != "2" || len(meta.Versions) != 2 || meta.Versions[0].ID != "1" || !meta.Versions[1].Current || meta.CreatedAt == nil || meta.UpdatedAt == nil {
		t.Fatalf("meta: %+v", meta)
	}
	gone, err := p.Describe(ctx, "orders/gone")
	if err != nil || len(gone.Versions) != 1 || len(gone.Versions[0].Stages) != 1 || gone.Versions[0].Stages[0] != "deleted" {
		t.Fatalf("deleted version: %+v %v", gone, err)
	}
	for _, path := range f.paths {
		if strings.Contains(path, "/data/") {
			t.Fatalf("describe read a value: %s", path)
		}
	}
	if _, err := p.Describe(ctx, "orders/missing"); provider.CategoryOf(err) != provider.NotFound {
		t.Fatalf("missing: %v", err)
	}
}

func TestPut(t *testing.T) {
	_, srv := setup(t, "secret")
	p := build(t, tokenSource(srv.URL, ""), tokenCreds(goodToken))
	ctx := context.Background()
	version, err := p.Put(ctx, "orders/db", []byte(` {"password":"newest"} `))
	if err != nil || version != "3" {
		t.Fatalf("put: %q %v", version, err)
	}
	got, err := provider.Fetch(ctx, p, provider.Ref{Key: "orders/db", Property: "password"})
	if err != nil || string(got.Data) != "newest" || got.Version != "3" {
		t.Fatalf("after put: %+v %v", got, err)
	}
	version, err = p.Put(ctx, "new/key", []byte(`{"a":"b"}`))
	if err != nil || version != "1" {
		t.Fatalf("new key: %q %v", version, err)
	}
	if _, err := p.Put(ctx, "orders/db", []byte("plain text")); provider.CategoryOf(err) != provider.Invalid {
		t.Fatalf("plain text: %v", err)
	}
	if _, err := p.Put(ctx, "", []byte(`{}`)); provider.CategoryOf(err) != provider.Invalid {
		t.Fatalf("empty key: %v", err)
	}
}

func TestEscapesKeys(t *testing.T) {
	f, srv := setup(t, "secret")
	p := build(t, tokenSource(srv.URL, ""), tokenCreds(goodToken))
	_, _ = p.Get(context.Background(), provider.Ref{Key: "team a/db?x=1"})
	if last := f.paths[len(f.paths)-1]; last != "/v1/secret/data/team%20a/db%3Fx=1" {
		t.Fatalf("path: %s", last)
	}
}

func TestNewValidation(t *testing.T) {
	ctx := context.Background()
	cases := []v1alpha1.ProviderSpec{
		{},
		{Vault: &v1alpha1.VaultProvider{Server: "ftp://vault", Auth: v1alpha1.VaultAuth{TokenSecretRef: &v1alpha1.SecretKeyRef{Name: "a", Key: "b"}}}},
		{Vault: &v1alpha1.VaultProvider{Server: "https://vault"}},
		{Vault: &v1alpha1.VaultProvider{Server: "http://vault", Auth: v1alpha1.VaultAuth{TokenSecretRef: &v1alpha1.SecretKeyRef{Name: "a", Key: "b"}}}},
		{Vault: &v1alpha1.VaultProvider{Server: "https://vault", Mount: "a/../b", Auth: v1alpha1.VaultAuth{TokenSecretRef: &v1alpha1.SecretKeyRef{Name: "a", Key: "b"}}}},
		{Vault: &v1alpha1.VaultProvider{Server: "https://vault", Auth: v1alpha1.VaultAuth{Kubernetes: &v1alpha1.VaultKubernetesAuth{Role: "r"}}}},
		{Vault: &v1alpha1.VaultProvider{Server: "https://vault", Auth: v1alpha1.VaultAuth{Kubernetes: &v1alpha1.VaultKubernetesAuth{Role: "r", ServiceAccount: "s", MountPath: "a//b"}}}},
	}
	for i, spec := range cases {
		if _, err := New(ctx, provider.Source{Spec: spec}, provider.StaticCredentials{}); provider.CategoryOf(err) != provider.Invalid {
			t.Errorf("case %d: %v", i, err)
		}
	}
}

// audienceCreds records the audiences each token was asked for.
type audienceCreds struct {
	provider.StaticCredentials
	mu        sync.Mutex
	audiences [][]string
}

func (a *audienceCreds) ServiceAccountToken(ctx context.Context, sa string, audiences []string) (string, error) {
	a.mu.Lock()
	a.audiences = append(a.audiences, audiences)
	a.mu.Unlock()
	return a.StaticCredentials.ServiceAccountToken(ctx, sa, audiences)
}

func kubernetesSource(server string) provider.Source {
	return provider.Source{Kind: v1alpha1.SecretSourceKind, Name: "vault", Namespace: "demo", Spec: v1alpha1.ProviderSpec{Vault: &v1alpha1.VaultProvider{
		Server: server, Auth: v1alpha1.VaultAuth{Kubernetes: &v1alpha1.VaultKubernetesAuth{Role: "orders", ServiceAccount: "orders-sa"}},
	}}}
}

func TestKubernetesAuthAudience(t *testing.T) {
	_, srv := setup(t, "secret")
	ctx := context.Background()
	for _, c := range []struct {
		set  string
		want string
	}{{"", "vault"}, {"vault-prod", "vault-prod"}} {
		creds := &audienceCreds{StaticCredentials: provider.StaticCredentials{Tokens: map[string]string{"orders-sa": "sa-jwt"}}}
		p, err := NewWithOptions(ctx, kubernetesSource(srv.URL), creds, Options{AllowHTTP: true, Audience: c.set})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Get(ctx, provider.Ref{Key: "orders/db"}); err != nil {
			t.Fatal(err)
		}
		if len(creds.audiences) != 1 || len(creds.audiences[0]) != 1 || creds.audiences[0][0] != c.want {
			t.Fatalf("audiences: %v, want %s", creds.audiences, c.want)
		}
	}
}

func TestFactoryReusesLogin(t *testing.T) {
	f, srv := setup(t, "secret")
	ctx := context.Background()
	cache := NewTokenCache()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cache.now = func() time.Time { return now }
	factory := NewFactory(Options{AllowHTTP: true, Tokens: cache})
	creds := provider.StaticCredentials{Tokens: map[string]string{"orders-sa": "sa-jwt"}}
	reconcile := func() {
		t.Helper()
		p, err := factory(ctx, kubernetesSource(srv.URL), creds)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Get(ctx, provider.Ref{Key: "orders/db"}); err != nil {
			t.Fatal(err)
		}
		if err := p.(*Provider).Check(ctx); err != nil {
			t.Fatal(err)
		}
	}
	reconcile()
	reconcile()
	if len(f.logins) != 1 {
		t.Fatalf("two reconciles logged in %d times", len(f.logins))
	}
	other := kubernetesSource(srv.URL)
	other.Namespace = "other"
	if p, err := factory(ctx, other, creds); err != nil {
		t.Fatal(err)
	} else if _, err := p.Get(ctx, provider.Ref{Key: "orders/db"}); err != nil {
		t.Fatal(err)
	}
	if len(f.logins) != 2 {
		t.Fatalf("another source must log in on its own: %d", len(f.logins))
	}
	now = now.Add(7 * time.Minute)
	reconcile()
	if len(f.logins) != 3 {
		t.Fatalf("an old token was not renewed: %d", len(f.logins))
	}
}

func TestRefusedTokenIsDropped(t *testing.T) {
	f, srv := setup(t, "secret")
	ctx := context.Background()
	cache := NewTokenCache()
	cache.put(strings.Join([]string{v1alpha1.SecretSourceKind, "demo", "vault", srv.URL, "kubernetes", "orders", "orders-sa", "vault"}, "\x00"), "hvs.revoked", time.Hour)
	factory := NewFactory(Options{AllowHTTP: true, Tokens: cache})
	creds := provider.StaticCredentials{Tokens: map[string]string{"orders-sa": "sa-jwt"}}
	p, _ := factory(ctx, kubernetesSource(srv.URL), creds)
	if _, err := p.Get(ctx, provider.Ref{Key: "orders/db"}); provider.CategoryOf(err) != provider.Unauthorized {
		t.Fatalf("revoked token: %v", err)
	}
	if len(f.logins) != 0 {
		t.Fatalf("cached token was not used")
	}
	if _, err := p.Get(ctx, provider.Ref{Key: "orders/db"}); err != nil {
		t.Fatalf("after a refused token: %v", err)
	}
	if len(f.logins) != 1 {
		t.Fatalf("logins: %d", len(f.logins))
	}
}

func TestDoesNotFollowRedirects(t *testing.T) {
	var leaked bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vault-Token") != "" {
			leaked = true
		}
		writeJSON(w, map[string]any{})
	}))
	t.Cleanup(other.Close)
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirect.Close)
	p := build(t, tokenSource(redirect.URL, ""), tokenCreds(goodToken))
	if _, err := p.Get(context.Background(), provider.Ref{Key: "orders/db"}); err == nil {
		t.Fatal("a redirect was followed")
	}
	if leaked {
		t.Fatal("the token went to another host")
	}
}
