package gcp

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/oauth2"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	"github.com/riseagain-digital/rotaseer/internal/provider"
)

const project = "orders-prod"

type smVersion struct {
	data    []byte
	state   string
	created string
}

// fakeGCP serves the Secret Manager REST API and a token endpoint.
type fakeGCP struct {
	mu       sync.Mutex
	secrets  map[string][]*smVersion
	aliases  map[string]map[string]string
	paths    []string
	grants   []string
	badCRC   bool
	pageSize int
}

func newFakeGCP() *fakeGCP {
	return &fakeGCP{
		pageSize: 2,
		secrets: map[string][]*smVersion{
			"orders-db": {
				{data: []byte(`{"username":"orders","password":"old-pass"}`), state: "ENABLED", created: "2026-01-01T10:00:00Z"},
				{data: []byte(`{"username":"orders","password":"new-pass"}`), state: "ENABLED", created: "2026-02-01T10:00:00Z"},
				{data: []byte(`{"username":"orders","password":"bad"}`), state: "DISABLED", created: "2026-03-01T10:00:00.5Z"},
			},
		},
		aliases: map[string]map[string]string{"orders-db": {"prod": "2"}},
	}
}

func (f *fakeGCP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/token" {
		body, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(body))
		f.grants = append(f.grants, form.Get("grant_type"))
		if form.Get("assertion") == "" {
			writeJSON(w, 400, map[string]string{"error": "invalid_grant"})
			return
		}
		writeJSON(w, 200, map[string]any{"access_token": "gcp-token", "token_type": "Bearer", "expires_in": 3600})
		return
	}
	f.paths = append(f.paths, r.Method+" "+r.URL.Path)
	switch r.Header.Get("Authorization") {
	case "Bearer gcp-token":
	case "Bearer denied":
		apiError(w, 403, "PERMISSION_DENIED")
		return
	default:
		apiError(w, 401, "UNAUTHENTICATED")
		return
	}
	prefix := "/v1/projects/" + project + "/secrets"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		apiError(w, 404, "NOT_FOUND")
		return
	}
	rest := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, prefix), "/")
	if rest == "" && r.Method == http.MethodPost {
		id := r.URL.Query().Get("secretId")
		if _, ok := f.secrets[id]; ok {
			apiError(w, 409, "ALREADY_EXISTS")
			return
		}
		f.secrets[id] = []*smVersion{}
		writeJSON(w, 200, map[string]any{"name": prefix[4:] + "/" + id})
		return
	}
	name, action, _ := strings.Cut(rest, ":")
	parts := strings.Split(name, "/")
	versions, ok := f.secrets[parts[0]]
	if !ok {
		apiError(w, 404, "NOT_FOUND")
		return
	}
	full := "projects/" + project + "/secrets/" + parts[0]
	switch {
	case action == "addVersion":
		var in struct {
			Payload struct {
				Data       string `json:"data"`
				DataCrc32c string `json:"dataCrc32c"`
			} `json:"payload"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		data, _ := base64.StdEncoding.DecodeString(in.Payload.Data)
		if in.Payload.DataCrc32c != strconv.FormatInt(int64(crc32.Checksum(data, castagnoli)), 10) {
			apiError(w, 400, "INVALID_ARGUMENT")
			return
		}
		f.secrets[parts[0]] = append(versions, &smVersion{data: data, state: "ENABLED", created: "2026-04-01T00:00:00Z"})
		writeJSON(w, 200, map[string]any{"name": full + "/versions/" + strconv.Itoa(len(versions)+1), "state": "ENABLED"})
	case action == "access" && len(parts) == 3:
		n := -1
		if parts[2] == "latest" {
			for i, v := range versions {
				if v.state == "ENABLED" {
					n = i
				}
			}
		} else if alias, ok := f.aliases[parts[0]][parts[2]]; ok {
			n, _ = strconv.Atoi(alias)
			n--
		} else {
			n, _ = strconv.Atoi(parts[2])
			n--
		}
		if n < 0 || n >= len(versions) {
			apiError(w, 404, "NOT_FOUND")
			return
		}
		if versions[n].state != "ENABLED" {
			apiError(w, 400, "FAILED_PRECONDITION")
			return
		}
		crc := int64(crc32.Checksum(versions[n].data, castagnoli))
		if f.badCRC {
			crc++
		}
		writeJSON(w, 200, map[string]any{"name": full + "/versions/" + strconv.Itoa(n+1), "payload": map[string]any{
			"data": base64.StdEncoding.EncodeToString(versions[n].data), "dataCrc32c": strconv.FormatInt(crc, 10),
		}})
	case len(parts) == 2 && parts[1] == "versions":
		start := 0
		if token := r.URL.Query().Get("pageToken"); token != "" {
			start, _ = strconv.Atoi(token)
		}
		end := start + f.pageSize
		if end > len(versions) {
			end = len(versions)
		}
		var list []any
		for i := end - 1; i >= start; i-- {
			list = append(list, map[string]any{"name": full + "/versions/" + strconv.Itoa(i+1), "state": versions[i].state, "createTime": versions[i].created})
		}
		out := map[string]any{"versions": list}
		if end < len(versions) {
			out["nextPageToken"] = strconv.Itoa(end)
		}
		writeJSON(w, 200, out)
	case len(parts) == 1 && r.Method == http.MethodGet:
		writeJSON(w, 200, map[string]any{"name": full, "createTime": "2026-01-01T09:00:00Z", "versionAliases": f.aliases[parts[0]]})
	default:
		apiError(w, 400, "INVALID_ARGUMENT")
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func apiError(w http.ResponseWriter, code int, status string) {
	writeJSON(w, code, map[string]any{"error": map[string]any{"code": code, "message": "request failed s3cr3t", "status": status}})
}

func serviceAccountKey(t *testing.T, tokenURL, kind string) []byte {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	raw, _ := json.Marshal(map[string]string{
		"type": kind, "project_id": project, "private_key_id": "k1", "private_key": string(pemKey),
		"client_email": "rotaseer@" + project + ".iam.gserviceaccount.com", "token_uri": tokenURL,
	})
	return raw
}

func keySource() provider.Source {
	return provider.Source{Kind: v1alpha1.SecretSourceKind, Name: "gcp", Namespace: "demo", Spec: v1alpha1.ProviderSpec{GCP: &v1alpha1.GCPProvider{
		ProjectID: project, Auth: v1alpha1.GCPAuth{ServiceAccountKeyRef: &v1alpha1.SecretKeyRef{Name: "gcp-key", Key: "key.json"}},
	}}}
}

func setup(t *testing.T) (*fakeGCP, *httptest.Server, *Provider) {
	t.Helper()
	f := newFakeGCP()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	creds := provider.StaticCredentials{Secrets: map[string]map[string][]byte{"gcp-key": {"key.json": serviceAccountKey(t, srv.URL+"/token", "service_account")}}}
	p, err := NewWithOptions(context.Background(), keySource(), creds, Options{Endpoint: srv.URL + "/", TokenURL: srv.URL + "/token", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	return f, srv, p
}

// staticTokens builds a provider whose default credentials return a fixed token.
func staticTokens(t *testing.T, srv *httptest.Server, token string) *Provider {
	t.Helper()
	source := keySource()
	source.Kind = v1alpha1.ClusterSecretSourceKind
	source.Spec.GCP.Auth = v1alpha1.GCPAuth{WorkloadIdentity: &v1alpha1.WorkloadIdentity{ServiceAccount: "rotaseer"}}
	find := func(context.Context) (oauth2.TokenSource, error) {
		return oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token}), nil
	}
	p, err := NewWithOptions(context.Background(), source, provider.StaticCredentials{}, Options{Endpoint: srv.URL + "/", HTTPClient: srv.Client(), DefaultTokenSource: find})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestGet(t *testing.T) {
	f, _, p := setup(t)
	ctx := context.Background()
	got, err := p.Get(ctx, provider.Ref{Key: "orders-db"})
	if err != nil || got.Version != "2" || !strings.Contains(string(got.Data), "new-pass") {
		t.Fatalf("latest: %+v %v", got, err)
	}
	got, err = p.Get(ctx, provider.Ref{Key: "orders-db", Version: "1"})
	if err != nil || got.Version != "1" || !strings.Contains(string(got.Data), "old-pass") {
		t.Fatalf("by number: %+v %v", got, err)
	}
	got, err = p.Get(ctx, provider.Ref{Key: "orders-db", Version: "prod"})
	if err != nil || got.Version != "2" {
		t.Fatalf("by alias: %+v %v", got, err)
	}
	got, err = provider.Fetch(ctx, p, provider.Ref{Key: "orders-db", Property: "password"})
	if err != nil || string(got.Data) != "new-pass" {
		t.Fatalf("property: %+v %v", got, err)
	}
	if len(f.grants) != 1 || f.grants[0] != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
		t.Fatalf("token grants: %v", f.grants)
	}
	if err := p.Check(ctx); err != nil {
		t.Fatalf("check: %v", err)
	}
}

func TestErrors(t *testing.T) {
	f, srv, p := setup(t)
	ctx := context.Background()
	cases := []struct {
		ref  provider.Ref
		want provider.Category
	}{
		{provider.Ref{Key: "missing"}, provider.NotFound},
		{provider.Ref{Key: "orders-db", Version: "9"}, provider.NotFound},
		{provider.Ref{Key: "orders-db", Version: "3"}, provider.Invalid},
		{provider.Ref{Key: "orders/db"}, provider.Invalid},
		{provider.Ref{Key: "orders-db", Version: "a/b"}, provider.Invalid},
	}
	for _, c := range cases {
		_, err := p.Get(ctx, c.ref)
		if provider.CategoryOf(err) != c.want {
			t.Errorf("%+v: got %v, want %s", c.ref, err, c.want)
		}
		if err != nil && strings.Contains(provider.SafeMessage(err), "s3cr3t") {
			t.Errorf("message leaks provider text: %s", provider.SafeMessage(err))
		}
	}
	denied := staticTokens(t, srv, "denied")
	if _, err := denied.Get(ctx, provider.Ref{Key: "orders-db"}); provider.CategoryOf(err) != provider.Unauthorized {
		t.Fatalf("denied: %v", err)
	}
	unauthenticated := staticTokens(t, srv, "unknown")
	if _, err := unauthenticated.Describe(ctx, "orders-db"); provider.CategoryOf(err) != provider.Unauthorized {
		t.Fatalf("unauthenticated: %v", err)
	}
	f.badCRC = true
	if _, err := p.Get(ctx, provider.Ref{Key: "orders-db"}); provider.CategoryOf(err) != provider.Unavailable {
		t.Fatalf("bad checksum: %v", err)
	}
}

func TestTokenFailure(t *testing.T) {
	f := newFakeGCP()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			writeJSON(w, 401, map[string]string{"error": "invalid_client", "error_description": "s3cr3t"})
			return
		}
		f.ServeHTTP(w, r)
	}))
	defer srv.Close()
	creds := provider.StaticCredentials{Secrets: map[string]map[string][]byte{"gcp-key": {"key.json": serviceAccountKey(t, srv.URL+"/token", "service_account")}}}
	p, err := NewWithOptions(context.Background(), keySource(), creds, Options{Endpoint: srv.URL + "/", TokenURL: srv.URL + "/token", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	err = p.Check(context.Background())
	if provider.CategoryOf(err) != provider.Unauthorized || strings.Contains(provider.SafeMessage(err), "s3cr3t") {
		t.Fatalf("check: %v", err)
	}
	if _, err := p.Get(context.Background(), provider.Ref{Key: "orders-db"}); provider.CategoryOf(err) != provider.Unauthorized {
		t.Fatalf("get: %v", err)
	}
}

func TestDescribe(t *testing.T) {
	f, _, p := setup(t)
	meta, err := p.Describe(context.Background(), "orders-db")
	if err != nil {
		t.Fatal(err)
	}
	if meta.CurrentVersion != "2" || len(meta.Versions) != 3 || meta.Versions[0].ID != "1" || !meta.Versions[1].Current {
		t.Fatalf("meta: %+v", meta)
	}
	if got := meta.Versions[1].Stages; len(got) != 1 || got[0] != "prod" {
		t.Fatalf("alias stages: %v", got)
	}
	if got := meta.Versions[2].Stages; len(got) != 1 || got[0] != "disabled" {
		t.Fatalf("state stages: %v", got)
	}
	if meta.CreatedAt == nil || meta.UpdatedAt == nil || meta.UpdatedAt.Nanosecond() != 500000000 {
		t.Fatalf("dates: %+v", meta)
	}
	for _, path := range f.paths {
		if strings.HasSuffix(path, ":access") {
			t.Fatalf("describe read a value: %s", path)
		}
	}
	if _, err := p.Describe(context.Background(), "missing"); provider.CategoryOf(err) != provider.NotFound {
		t.Fatalf("missing: %v", err)
	}
}

func TestPut(t *testing.T) {
	_, srv, p := setup(t)
	ctx := context.Background()
	version, err := p.Put(ctx, "orders-db", []byte{0x00, 0xff, 'x'})
	if err != nil || version != "4" {
		t.Fatalf("put: %q %v", version, err)
	}
	got, err := p.Get(ctx, provider.Ref{Key: "orders-db"})
	if err != nil || got.Version != "4" || string(got.Data) != string([]byte{0x00, 0xff, 'x'}) {
		t.Fatalf("after put: %+v %v", got, err)
	}
	version, err = p.Put(ctx, "new-secret", []byte("hello"))
	if err != nil || version != "1" {
		t.Fatalf("create: %q %v", version, err)
	}
	if _, err := p.Put(ctx, "bad/name", []byte("x")); provider.CategoryOf(err) != provider.Invalid {
		t.Fatalf("bad name: %v", err)
	}
	denied := staticTokens(t, srv, "denied")
	if _, err := denied.Put(ctx, "orders-db", []byte("x")); provider.CategoryOf(err) != provider.Unauthorized {
		t.Fatalf("denied: %v", err)
	}
}

func TestKeyValidation(t *testing.T) {
	ctx := context.Background()
	evil := provider.StaticCredentials{Secrets: map[string]map[string][]byte{"gcp-key": {"key.json": serviceAccountKey(t, "https://attacker.example/token", "service_account")}}}
	if _, err := New(ctx, keySource(), evil); provider.CategoryOf(err) != provider.Invalid {
		t.Fatalf("foreign token endpoint: %v", err)
	}
	external := provider.StaticCredentials{Secrets: map[string]map[string][]byte{"gcp-key": {"key.json": serviceAccountKey(t, "", "external_account")}}}
	if _, err := New(ctx, keySource(), external); provider.CategoryOf(err) != provider.Invalid {
		t.Fatalf("external account: %v", err)
	}
	google := provider.StaticCredentials{Secrets: map[string]map[string][]byte{"gcp-key": {"key.json": serviceAccountKey(t, "https://oauth2.googleapis.com/token", "service_account")}}}
	if _, err := New(ctx, keySource(), google); err != nil {
		t.Fatalf("google token endpoint: %v", err)
	}
	if _, err := New(ctx, keySource(), provider.StaticCredentials{}); provider.CategoryOf(err) != provider.NotFound {
		t.Fatalf("missing key secret: %v", err)
	}
}

func TestWorkloadIdentity(t *testing.T) {
	ctx := context.Background()
	source := keySource()
	source.Spec.GCP.Auth = v1alpha1.GCPAuth{WorkloadIdentity: &v1alpha1.WorkloadIdentity{ServiceAccount: "rotaseer"}}
	if _, err := New(ctx, source, provider.StaticCredentials{}); provider.CategoryOf(err) != provider.Invalid {
		t.Fatalf("namespaced source must not use controller identity: %v", err)
	}
	source.Kind = v1alpha1.ClusterSecretSourceKind
	fail := func(context.Context) (oauth2.TokenSource, error) { return nil, errors.New("no metadata server") }
	if _, err := NewWithOptions(ctx, source, provider.StaticCredentials{}, Options{DefaultTokenSource: fail}); provider.CategoryOf(err) != provider.Unauthorized {
		t.Fatalf("no default credentials: %v", err)
	}
	_, srv, _ := setup(t)
	p := staticTokens(t, srv, "gcp-token")
	if _, err := p.Get(ctx, provider.Ref{Key: "orders-db"}); err != nil {
		t.Fatalf("get: %v", err)
	}
}

func TestNewValidation(t *testing.T) {
	ctx := context.Background()
	cases := []v1alpha1.ProviderSpec{
		{},
		{GCP: &v1alpha1.GCPProvider{}},
		{GCP: &v1alpha1.GCPProvider{ProjectID: "a/b"}},
		{GCP: &v1alpha1.GCPProvider{ProjectID: project}},
	}
	for i, spec := range cases {
		if _, err := New(ctx, provider.Source{Spec: spec}, provider.StaticCredentials{}); provider.CategoryOf(err) != provider.Invalid {
			t.Errorf("case %d: %v", i, err)
		}
	}
	bad := provider.StaticCredentials{Secrets: map[string]map[string][]byte{"gcp-key": {"key.json": []byte("not json")}}}
	if _, err := New(ctx, keySource(), bad); provider.CategoryOf(err) != provider.Invalid {
		t.Errorf("bad key: %v", err)
	}
}
