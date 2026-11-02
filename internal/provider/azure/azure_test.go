package azure

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	"github.com/riseagain-digital/rotaseer/internal/provider"
)

const (
	vaultURL = "https://orders.vault.azure.net"
	tenantID = "00000000-0000-0000-0000-000000000001"
	clientID = "00000000-0000-0000-0000-000000000002"
)

type kvVersion struct {
	id      string
	value   string
	created int64
	enabled bool
}

// fakeAzure is a policy.Transporter that answers like Key Vault and Entra ID.
type fakeAzure struct {
	mu          sync.Mutex
	secrets     map[string][]*kvVersion
	goodToken   string
	assertions  []string
	requests    []string
	next        int
	pageSize    int
	tokenDenied bool
}

func newFakeAzure() *fakeAzure {
	return &fakeAzure{
		goodToken: "kv-token",
		pageSize:  1,
		secrets: map[string][]*kvVersion{
			"orders-db": {
				{id: "aaaa1111", value: `{"username":"orders","password":"old-pass"}`, created: 1700000000, enabled: true},
				{id: "bbbb2222", value: `{"username":"orders","password":"new-pass"}`, created: 1700003600, enabled: true},
			},
		},
	}
}

func (f *fakeAzure) Do(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var body []byte
	if req.Body != nil {
		body, _ = io.ReadAll(req.Body)
	}
	if req.URL.Host == "login.microsoftonline.com" {
		return f.entra(req, body), nil
	}
	f.requests = append(f.requests, req.Method+" "+req.URL.Path)
	auth := req.Header.Get("Authorization")
	if auth == "" {
		resp := respond(req, 401, map[string]any{"error": map[string]string{"code": "Unauthorized", "message": "AKV10000"}})
		resp.Header.Set("WWW-Authenticate", `Bearer authorization="https://login.microsoftonline.com/`+tenantID+`", resource="https://vault.azure.net"`)
		return resp, nil
	}
	if auth != "Bearer "+f.goodToken {
		return respond(req, 403, map[string]any{"error": map[string]string{"code": "Forbidden", "message": "caller lacks get permission s3cr3t"}}), nil
	}
	parts := strings.Split(strings.Trim(req.URL.Path, "/"), "/")
	if len(parts) < 2 || parts[0] != "secrets" {
		return respond(req, 400, nil), nil
	}
	name := parts[1]
	versions := f.secrets[name]
	switch {
	case req.Method == http.MethodPut && len(parts) == 2:
		var in struct {
			Value string `json:"value"`
		}
		_ = json.Unmarshal(body, &in)
		f.next++
		v := &kvVersion{id: "put" + string(rune('0'+f.next)), value: in.Value, created: 1800000000, enabled: true}
		f.secrets[name] = append(versions, v)
		return respond(req, 200, bundle(name, v, true)), nil
	case len(versions) == 0:
		return respond(req, 404, map[string]any{"error": map[string]string{"code": "SecretNotFound", "message": "not found"}}), nil
	case len(parts) == 3 && parts[2] == "versions":
		start := 0
		if skip := req.URL.Query().Get("skip"); skip != "" {
			start = 1
		}
		end := start + f.pageSize
		if end > len(versions) {
			end = len(versions)
		}
		var items []any
		for _, v := range versions[start:end] {
			items = append(items, bundle(name, v, false))
		}
		out := map[string]any{"value": items}
		if end < len(versions) {
			out["nextLink"] = vaultURL + "/secrets/" + name + "/versions?api-version=7.6&skip=1"
		}
		return respond(req, 200, out), nil
	case req.Method == http.MethodGet:
		chosen := versions[len(versions)-1]
		if len(parts) == 3 && parts[2] != "" {
			chosen = nil
			for _, v := range versions {
				if v.id == parts[2] {
					chosen = v
				}
			}
		}
		if chosen == nil {
			return respond(req, 404, map[string]any{"error": map[string]string{"code": "SecretNotFound", "message": "not found"}}), nil
		}
		if !chosen.enabled {
			return respond(req, 403, map[string]any{"error": map[string]string{"code": "Forbidden", "message": "Operation get is not allowed on a disabled secret."}}), nil
		}
		return respond(req, 200, bundle(name, chosen, true)), nil
	}
	return respond(req, 400, nil), nil
}

func (f *fakeAzure) entra(req *http.Request, body []byte) *http.Response {
	base := "https://login.microsoftonline.com/" + tenantID
	switch {
	case strings.Contains(req.URL.Path, "discovery/instance"):
		return respond(req, 200, map[string]any{
			"tenant_discovery_endpoint": base + "/v2.0/.well-known/openid-configuration",
			"api-version":               "1.1",
			"metadata":                  []any{map[string]any{"preferred_network": "login.microsoftonline.com", "preferred_cache": "login.windows.net", "aliases": []string{"login.microsoftonline.com", "login.windows.net"}}},
		})
	case strings.HasSuffix(req.URL.Path, "openid-configuration"):
		return respond(req, 200, map[string]any{
			"token_endpoint":         base + "/oauth2/v2.0/token",
			"authorization_endpoint": base + "/oauth2/v2.0/authorize",
			"issuer":                 base + "/v2.0",
		})
	case strings.HasSuffix(req.URL.Path, "/token"):
		form, _ := url.ParseQuery(string(body))
		f.assertions = append(f.assertions, form.Get("client_id")+"|"+form.Get("client_assertion")+"|"+form.Get("client_secret"))
		if f.tokenDenied {
			return respond(req, 400, map[string]any{"error": "invalid_client", "error_description": "AADSTS700016 s3cr3t"})
		}
		return respond(req, 200, map[string]any{"access_token": f.goodToken, "token_type": "Bearer", "expires_in": 3600})
	}
	return respond(req, 404, nil)
}

func bundle(name string, v *kvVersion, withValue bool) map[string]any {
	out := map[string]any{
		"id":         vaultURL + "/secrets/" + name + "/" + v.id,
		"attributes": map[string]any{"enabled": v.enabled, "created": v.created, "updated": v.created},
	}
	if withValue {
		out["value"] = v.value
	}
	return out
}

func respond(req *http.Request, status int, v any) *http.Response {
	var body []byte
	if v != nil {
		body, _ = json.Marshal(v)
	}
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(body)),
		Request:    req,
	}
}

type fakeCredential struct{ token string }

func (c fakeCredential) GetToken(_ context.Context, opts policy.TokenRequestOptions) (azcore.AccessToken, error) {
	if c.token == "" {
		return azcore.AccessToken{}, errors.New("no token s3cr3t")
	}
	if len(opts.Scopes) != 1 || opts.Scopes[0] != "https://vault.azure.net/.default" {
		return azcore.AccessToken{}, errors.New("unexpected scope")
	}
	return azcore.AccessToken{Token: c.token, ExpiresOn: time.Now().Add(time.Hour)}, nil
}

func source(auth v1alpha1.AzureAuth) provider.Source {
	return provider.Source{Kind: v1alpha1.SecretSourceKind, Name: "azure", Namespace: "demo", Spec: v1alpha1.ProviderSpec{Azure: &v1alpha1.AzureProvider{VaultURL: vaultURL, Auth: auth}}}
}

var secretAuth = v1alpha1.AzureAuth{ClientSecretRef: &v1alpha1.AzureClientSecretRef{Name: "azure-app", TenantIDKey: "tenant", ClientIDKey: "client", ClientSecretKey: "secret"}}

func withCredential(t *testing.T, f *fakeAzure, token string) *Provider {
	t.Helper()
	p, err := NewWithOptions(context.Background(), source(secretAuth), nil, Options{Transport: f, Credential: fakeCredential{token: token}, NoRetry: true})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestGet(t *testing.T) {
	p := withCredential(t, newFakeAzure(), "kv-token")
	ctx := context.Background()
	got, err := p.Get(ctx, provider.Ref{Key: "orders-db"})
	if err != nil || got.Version != "bbbb2222" || !strings.Contains(string(got.Data), "new-pass") {
		t.Fatalf("current: %+v %v", got, err)
	}
	got, err = p.Get(ctx, provider.Ref{Key: "orders-db", Version: "aaaa1111"})
	if err != nil || got.Version != "aaaa1111" || !strings.Contains(string(got.Data), "old-pass") {
		t.Fatalf("by version: %+v %v", got, err)
	}
	got, err = provider.Fetch(ctx, p, provider.Ref{Key: "orders-db", Property: "password"})
	if err != nil || string(got.Data) != "new-pass" {
		t.Fatalf("property: %+v %v", got, err)
	}
}

func TestErrors(t *testing.T) {
	f := newFakeAzure()
	f.secrets["orders-db"][0].enabled = false
	p := withCredential(t, f, "kv-token")
	ctx := context.Background()
	cases := []struct {
		ref  provider.Ref
		want provider.Category
	}{
		{provider.Ref{Key: "missing"}, provider.NotFound},
		{provider.Ref{Key: "orders-db", Version: "cccc"}, provider.NotFound},
		{provider.Ref{Key: "orders-db", Version: "aaaa1111"}, provider.NotFound},
		{provider.Ref{Key: "orders/db"}, provider.Invalid},
	}
	for _, c := range cases {
		if _, err := p.Get(ctx, c.ref); provider.CategoryOf(err) != c.want {
			t.Errorf("%+v: got %v, want %s", c.ref, err, c.want)
		}
	}
	denied := withCredential(t, f, "wrong")
	_, err := denied.Get(ctx, provider.Ref{Key: "orders-db"})
	if provider.CategoryOf(err) != provider.Unauthorized || strings.Contains(provider.SafeMessage(err), "s3cr3t") {
		t.Fatalf("denied: %v / %s", err, provider.SafeMessage(err))
	}
	noToken := withCredential(t, f, "")
	if _, err := noToken.Get(ctx, provider.Ref{Key: "orders-db"}); err == nil || strings.Contains(provider.SafeMessage(err), "s3cr3t") {
		t.Fatalf("no token: %v", err)
	}
	if err := noToken.Check(ctx); provider.CategoryOf(err) != provider.Unavailable {
		t.Fatalf("check without token: %v", err)
	}
	if err := p.Check(ctx); err != nil {
		t.Fatalf("check: %v", err)
	}
}

func TestDescribe(t *testing.T) {
	f := newFakeAzure()
	f.secrets["orders-db"][0].enabled = false
	p := withCredential(t, f, "kv-token")
	meta, err := p.Describe(context.Background(), "orders-db")
	if err != nil {
		t.Fatal(err)
	}
	if meta.CurrentVersion != "bbbb2222" || len(meta.Versions) != 2 || !meta.Versions[1].Current || meta.Versions[0].Current {
		t.Fatalf("meta: %+v", meta)
	}
	if len(meta.Versions[0].Stages) != 1 || meta.Versions[0].Stages[0] != "disabled" || meta.CreatedAt == nil || meta.UpdatedAt == nil || !meta.CreatedAt.Before(*meta.UpdatedAt) {
		t.Fatalf("details: %+v", meta)
	}
	for _, r := range f.requests {
		if strings.HasPrefix(r, "GET") && !strings.HasSuffix(r, "/versions") {
			t.Fatalf("describe read a value: %s", r)
		}
	}
	if _, err := p.Describe(context.Background(), "missing"); provider.CategoryOf(err) != provider.NotFound {
		t.Fatalf("missing: %v", err)
	}
}

func TestPut(t *testing.T) {
	f := newFakeAzure()
	p := withCredential(t, f, "kv-token")
	ctx := context.Background()
	version, err := p.Put(ctx, "orders-db", []byte(`{"password":"newest"}`))
	if err != nil || version != "put1" {
		t.Fatalf("put: %q %v", version, err)
	}
	got, err := p.Get(ctx, provider.Ref{Key: "orders-db"})
	if err != nil || got.Version != "put1" {
		t.Fatalf("after put: %+v %v", got, err)
	}
	if _, err := p.Put(ctx, "orders-db", []byte{0xff}); provider.CategoryOf(err) != provider.Invalid {
		t.Fatalf("binary: %v", err)
	}
	if _, err := p.Put(ctx, "bad name", []byte("x")); provider.CategoryOf(err) != provider.Invalid {
		t.Fatalf("bad name: %v", err)
	}
	denied := withCredential(t, f, "wrong")
	if _, err := denied.Put(ctx, "orders-db", []byte("x")); provider.CategoryOf(err) != provider.Unauthorized {
		t.Fatalf("denied: %v", err)
	}
}

func TestWorkloadIdentity(t *testing.T) {
	t.Setenv("AZURE_AUTHORITY_HOST", "")
	t.Setenv("AZURE_TENANT_ID", "")
	f := newFakeAzure()
	creds := provider.StaticCredentials{
		Tokens:      map[string]string{"orders": "sa-token"},
		Annotations: map[string]map[string]string{"orders": {ClientIDAnnotation: clientID, TenantIDAnnotation: tenantID}},
	}
	auth := v1alpha1.AzureAuth{WorkloadIdentity: &v1alpha1.WorkloadIdentity{ServiceAccount: "orders"}}
	p, err := NewWithOptions(context.Background(), source(auth), creds, Options{Transport: f, NoRetry: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Get(context.Background(), provider.Ref{Key: "orders-db"}); err != nil {
		t.Fatal(err)
	}
	if len(f.assertions) == 0 || f.assertions[0] != clientID+"|sa-token|" {
		t.Fatalf("token exchange: %v", f.assertions)
	}

	f.tokenDenied = true
	fresh, err := NewWithOptions(context.Background(), source(auth), creds, Options{Transport: f, NoRetry: true})
	if err != nil {
		t.Fatal(err)
	}
	err = fresh.Check(context.Background())
	if provider.CategoryOf(err) != provider.Unauthorized || strings.Contains(provider.SafeMessage(err), "s3cr3t") {
		t.Fatalf("denied exchange: %v", err)
	}

	creds.Annotations["orders"] = map[string]string{ClientIDAnnotation: clientID}
	if _, err := New(context.Background(), source(auth), creds); provider.CategoryOf(err) != provider.Invalid {
		t.Fatalf("missing tenant: %v", err)
	}
	t.Setenv("AZURE_TENANT_ID", tenantID)
	if _, err := New(context.Background(), source(auth), creds); err != nil {
		t.Fatalf("tenant from env: %v", err)
	}
	creds.Annotations["orders"] = map[string]string{}
	if _, err := New(context.Background(), source(auth), creds); provider.CategoryOf(err) != provider.Invalid {
		t.Fatalf("missing client id: %v", err)
	}
}

func TestClientSecret(t *testing.T) {
	t.Setenv("AZURE_AUTHORITY_HOST", "")
	f := newFakeAzure()
	creds := provider.StaticCredentials{Secrets: map[string]map[string][]byte{"azure-app": {"tenant": []byte(tenantID), "client": []byte(clientID + "\n"), "secret": []byte("app-secret")}}}
	p, err := NewWithOptions(context.Background(), source(secretAuth), creds, Options{Transport: f, NoRetry: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.assertions) == 0 || f.assertions[0] != clientID+"||app-secret" {
		t.Fatalf("token request: %v", f.assertions)
	}
	for _, missing := range []string{"tenant", "client", "secret"} {
		partial := provider.StaticCredentials{Secrets: map[string]map[string][]byte{"azure-app": {}}}
		for k, v := range creds.Secrets["azure-app"] {
			if k != missing {
				partial.Secrets["azure-app"][k] = v
			}
		}
		if _, err := New(context.Background(), source(secretAuth), partial); provider.CategoryOf(err) != provider.NotFound {
			t.Errorf("missing %s: %v", missing, err)
		}
	}
}

func TestNewValidation(t *testing.T) {
	ctx := context.Background()
	cases := []v1alpha1.ProviderSpec{
		{},
		{Azure: &v1alpha1.AzureProvider{VaultURL: "http://orders.vault.azure.net", Auth: secretAuth}},
		{Azure: &v1alpha1.AzureProvider{VaultURL: vaultURL}},
		{Azure: &v1alpha1.AzureProvider{VaultURL: vaultURL, Auth: v1alpha1.AzureAuth{WorkloadIdentity: &v1alpha1.WorkloadIdentity{}}}},
	}
	for i, spec := range cases {
		if _, err := New(ctx, provider.Source{Spec: spec}, provider.StaticCredentials{}); provider.CategoryOf(err) != provider.Invalid {
			t.Errorf("case %d: %v", i, err)
		}
	}
	if got := scopeFor("orders.vault.azure.cn:443"); got != "https://vault.azure.cn/.default" {
		t.Errorf("scope: %s", got)
	}
}
