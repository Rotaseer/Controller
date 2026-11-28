package aws

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/Rotaseer/Controller/api/v1alpha1"
	"github.com/Rotaseer/Controller/pkg/provider"
)

type version struct {
	id     string
	value  string
	binary []byte
	stages []string
	at     float64
}

// fakeAWS speaks the Secrets Manager JSON protocol and the STS query protocol.
type fakeAWS struct {
	mu        sync.Mutex
	secrets   map[string][]*version
	denyKeys  map[string]bool
	authHdrs  []string
	tokens    []string
	targets   []string
	stsDenied bool
	next      int
}

func newFakeAWS() *fakeAWS {
	return &fakeAWS{
		secrets: map[string][]*version{
			"prod/orders-db": {
				{id: "v1-id", value: `{"username":"orders","password":"old-pass"}`, stages: []string{"AWSPREVIOUS"}, at: 1700000000},
				{id: "v2-id", value: `{"username":"orders","password":"new-pass"}`, stages: []string{"AWSCURRENT"}, at: 1700003600},
			},
			"prod/cert": {{id: "c1", binary: []byte{0xff, 0x00, 0x01}, stages: []string{"AWSCURRENT"}, at: 1700000000}},
		},
		denyKeys: map[string]bool{"prod/locked": true},
	}
}

func (f *fakeAWS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	f.authHdrs = append(f.authHdrs, r.Header.Get("Authorization"))
	target := r.Header.Get("X-Amz-Target")
	if target == "" {
		f.serveSTS(w, body)
		return
	}
	f.targets = append(f.targets, target)
	var in map[string]any
	_ = json.Unmarshal(body, &in)
	key, _ := in["SecretId"].(string)
	if key == "" {
		key, _ = in["Name"].(string)
	}
	if f.denyKeys[key] {
		jsonError(w, 400, "AccessDeniedException", "user is not authorized, value s3cr3t")
		return
	}
	versions := f.secrets[key]
	op := strings.TrimPrefix(target, "secretsmanager.")
	if len(versions) == 0 && op != "CreateSecret" {
		jsonError(w, 400, "ResourceNotFoundException", "Secrets Manager can't find the specified secret.")
		return
	}
	switch op {
	case "GetSecretValue":
		var chosen *version
		for _, v := range versions {
			if id, ok := in["VersionId"].(string); ok && v.id == id {
				chosen = v
			}
			stage, ok := in["VersionStage"].(string)
			if !ok && in["VersionId"] == nil {
				stage = "AWSCURRENT"
			}
			for _, s := range v.stages {
				if s == stage {
					chosen = v
				}
			}
		}
		if chosen == nil {
			jsonError(w, 400, "ResourceNotFoundException", "version not found")
			return
		}
		out := map[string]any{"Name": key, "VersionId": chosen.id, "VersionStages": chosen.stages, "CreatedDate": chosen.at}
		if chosen.binary != nil {
			out["SecretBinary"] = base64.StdEncoding.EncodeToString(chosen.binary)
		} else {
			out["SecretString"] = chosen.value
		}
		writeJSON(w, out)
	case "DescribeSecret":
		stages := map[string][]string{}
		for _, v := range versions {
			stages[v.id] = v.stages
		}
		writeJSON(w, map[string]any{"Name": key, "CreatedDate": versions[0].at, "LastChangedDate": versions[len(versions)-1].at, "VersionIdsToStages": stages})
	case "ListSecretVersionIds":
		// Two pages, to exercise the paginator.
		if in["NextToken"] == nil && len(versions) > 1 {
			writeJSON(w, map[string]any{"Versions": []any{entry(versions[0])}, "NextToken": "page2"})
			return
		}
		var list []any
		start := 0
		if in["NextToken"] != nil {
			start = 1
		}
		for _, v := range versions[start:] {
			list = append(list, entry(v))
		}
		writeJSON(w, map[string]any{"Versions": list})
	case "PutSecretValue":
		f.next++
		id := "put-" + string(rune('0'+f.next))
		for _, v := range versions {
			v.stages = nil
		}
		s, _ := in["SecretString"].(string)
		f.secrets[key] = append(versions, &version{id: id, value: s, stages: []string{"AWSCURRENT"}})
		writeJSON(w, map[string]any{"Name": key, "VersionId": id})
	case "CreateSecret":
		s, _ := in["SecretString"].(string)
		f.secrets[key] = []*version{{id: "created-1", value: s, stages: []string{"AWSCURRENT"}}}
		writeJSON(w, map[string]any{"Name": key, "VersionId": "created-1"})
	default:
		jsonError(w, 400, "InvalidRequestException", "unexpected")
	}
}

func (f *fakeAWS) serveSTS(w http.ResponseWriter, body []byte) {
	form, _ := url.ParseQuery(string(body))
	w.Header().Set("Content-Type", "text/xml")
	if f.stsDenied {
		w.WriteHeader(403)
		_, _ = io.WriteString(w, `<ErrorResponse><Error><Type>Sender</Type><Code>AccessDenied</Code><Message>denied</Message></Error><RequestId>1</RequestId></ErrorResponse>`)
		return
	}
	switch form.Get("Action") {
	case "AssumeRoleWithWebIdentity":
		f.tokens = append(f.tokens, form.Get("WebIdentityToken")+"|"+form.Get("RoleArn"))
		_, _ = io.WriteString(w, `<AssumeRoleWithWebIdentityResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><AssumeRoleWithWebIdentityResult><Credentials><AccessKeyId>ASIAWEBIDENTITY</AccessKeyId><SecretAccessKey>web-secret</SecretAccessKey><SessionToken>web-session</SessionToken><Expiration>2099-01-01T00:00:00Z</Expiration></Credentials></AssumeRoleWithWebIdentityResult><ResponseMetadata><RequestId>1</RequestId></ResponseMetadata></AssumeRoleWithWebIdentityResponse>`)
	case "GetCallerIdentity":
		_, _ = io.WriteString(w, `<GetCallerIdentityResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><GetCallerIdentityResult><Arn>arn:aws:iam::123456789012:user/test</Arn><UserId>AID</UserId><Account>123456789012</Account></GetCallerIdentityResult><ResponseMetadata><RequestId>1</RequestId></ResponseMetadata></GetCallerIdentityResponse>`)
	default:
		w.WriteHeader(400)
	}
}

func entry(v *version) map[string]any {
	return map[string]any{"VersionId": v.id, "VersionStages": v.stages, "CreatedDate": v.at}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	_ = json.NewEncoder(w).Encode(v)
}

func jsonError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	w.Header().Set("X-Amzn-Errortype", code)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"__type": code, "message": message})
}

func staticSource() provider.Source {
	return provider.Source{Kind: v1alpha1.SecretSourceKind, Name: "aws", Namespace: "demo", Spec: v1alpha1.ProviderSpec{AWS: &v1alpha1.AWSProvider{
		Region: "eu-west-1",
		Auth:   v1alpha1.AWSAuth{SecretRef: &v1alpha1.AWSSecretRef{Name: "aws-keys", AccessKeyIDKey: "id", SecretAccessKeyKey: "secret"}},
	}}}
}

var staticCreds = provider.StaticCredentials{Secrets: map[string]map[string][]byte{"aws-keys": {"id": []byte("AKIATEST\n"), "secret": []byte("test-secret")}}}

func newTestProvider(t *testing.T, f *fakeAWS, source provider.Source, creds provider.Credentials) *Provider {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	p, err := NewWithOptions(context.Background(), source, creds, Options{Endpoint: srv.URL, STSEndpoint: srv.URL, MaxAttempts: 1})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return p
}

func TestGet(t *testing.T) {
	f := newFakeAWS()
	p := newTestProvider(t, f, staticSource(), staticCreds)
	ctx := context.Background()

	got, err := p.Get(ctx, provider.Ref{Key: "prod/orders-db"})
	if err != nil || got.Version != "v2-id" || !strings.Contains(string(got.Data), "new-pass") {
		t.Fatalf("current: %+v %v", got, err)
	}
	got, err = p.Get(ctx, provider.Ref{Key: "prod/orders-db", Version: "v1-id"})
	if err != nil || got.Version != "v1-id" || !strings.Contains(string(got.Data), "old-pass") {
		t.Fatalf("by id: %+v %v", got, err)
	}
	got, err = p.Get(ctx, provider.Ref{Key: "prod/orders-db", Version: "AWSPREVIOUS"})
	if err != nil || got.Version != "v1-id" {
		t.Fatalf("by stage: %+v %v", got, err)
	}
	got, err = p.Get(ctx, provider.Ref{Key: "prod/orders-db", Version: "stage:AWSCURRENT"})
	if err != nil || got.Version != "v2-id" {
		t.Fatalf("by custom stage: %+v %v", got, err)
	}
	got, err = p.Get(ctx, provider.Ref{Key: "prod/cert"})
	if err != nil || string(got.Data) != string([]byte{0xff, 0x00, 0x01}) {
		t.Fatalf("binary: %+v %v", got, err)
	}
	if !strings.Contains(f.authHdrs[0], "Credential=AKIATEST/") {
		t.Errorf("request not signed with the static key: %q", f.authHdrs[0])
	}
}

func TestFetchProperty(t *testing.T) {
	p := newTestProvider(t, newFakeAWS(), staticSource(), staticCreds)
	got, err := provider.Fetch(context.Background(), p, provider.Ref{Key: "prod/orders-db", Property: "password"})
	if err != nil || string(got.Data) != "new-pass" || got.Version != "v2-id" {
		t.Fatalf("property: %+v %v", got, err)
	}
	_, err = provider.Fetch(context.Background(), p, provider.Ref{Key: "prod/orders-db", Property: "missing"})
	if provider.CategoryOf(err) != provider.Invalid {
		t.Fatalf("missing property: %v", err)
	}
}

func TestErrors(t *testing.T) {
	p := newTestProvider(t, newFakeAWS(), staticSource(), staticCreds)
	ctx := context.Background()
	cases := []struct {
		ref  provider.Ref
		want provider.Category
	}{
		{provider.Ref{Key: "prod/missing"}, provider.NotFound},
		{provider.Ref{Key: "prod/orders-db", Version: "nope"}, provider.NotFound},
		{provider.Ref{Key: "prod/locked"}, provider.Unauthorized},
		{provider.Ref{}, provider.Invalid},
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
	if _, err := p.Describe(ctx, "prod/locked"); provider.CategoryOf(err) != provider.Unauthorized {
		t.Errorf("describe denied: %v", err)
	}
}

func TestDescribe(t *testing.T) {
	f := newFakeAWS()
	p := newTestProvider(t, f, staticSource(), staticCreds)
	meta, err := p.Describe(context.Background(), "prod/orders-db")
	if err != nil {
		t.Fatal(err)
	}
	if meta.CurrentVersion != "v2-id" || len(meta.Versions) != 2 || meta.CreatedAt == nil || meta.UpdatedAt == nil {
		t.Fatalf("meta: %+v", meta)
	}
	if meta.Versions[0].ID != "v1-id" || meta.Versions[0].Current || !meta.Versions[1].Current || meta.Versions[0].CreatedAt == nil {
		t.Fatalf("versions: %+v", meta.Versions)
	}
	raw, _ := json.Marshal(meta)
	if strings.Contains(string(raw), "pass") {
		t.Fatalf("describe returned a value: %s", raw)
	}
	for _, target := range f.targets {
		if strings.HasSuffix(target, "GetSecretValue") {
			t.Fatalf("describe read a value")
		}
	}
}

func TestPut(t *testing.T) {
	f := newFakeAWS()
	p := newTestProvider(t, f, staticSource(), staticCreds)
	ctx := context.Background()
	id, err := p.Put(ctx, "prod/orders-db", []byte(`{"password":"newest"}`))
	if err != nil || id != "put-1" {
		t.Fatalf("put: %q %v", id, err)
	}
	got, _ := p.Get(ctx, provider.Ref{Key: "prod/orders-db"})
	if got.Version != "put-1" {
		t.Fatalf("after put: %+v", got)
	}
	id, err = p.Put(ctx, "prod/new", []byte("hello"))
	if err != nil || id != "created-1" {
		t.Fatalf("create: %q %v", id, err)
	}
	if _, err := p.Put(ctx, "prod/locked", []byte("x")); provider.CategoryOf(err) != provider.Unauthorized {
		t.Fatalf("put denied: %v", err)
	}
	if _, err := p.Put(ctx, "", []byte("x")); provider.CategoryOf(err) != provider.Invalid {
		t.Fatalf("put empty key: %v", err)
	}
}

func TestWebIdentity(t *testing.T) {
	f := newFakeAWS()
	source := provider.Source{Kind: v1alpha1.SecretSourceKind, Name: "aws", Namespace: "demo", Spec: v1alpha1.ProviderSpec{AWS: &v1alpha1.AWSProvider{
		Region: "eu-west-1", Auth: v1alpha1.AWSAuth{ServiceAccount: &v1alpha1.ServiceAccountRef{Name: "orders"}},
	}}}
	creds := provider.StaticCredentials{
		Tokens:      map[string]string{"orders": "sa-token"},
		Annotations: map[string]map[string]string{"orders": {RoleARNAnnotation: "arn:aws:iam::123456789012:role/orders"}},
	}
	p := newTestProvider(t, f, source, creds)
	if _, err := p.Get(context.Background(), provider.Ref{Key: "prod/orders-db"}); err != nil {
		t.Fatal(err)
	}
	if len(f.tokens) != 1 || f.tokens[0] != "sa-token|arn:aws:iam::123456789012:role/orders" {
		t.Fatalf("assume role calls: %v", f.tokens)
	}
	last := f.authHdrs[len(f.authHdrs)-1]
	if !strings.Contains(last, "Credential=ASIAWEBIDENTITY/") {
		t.Fatalf("not signed with role credentials: %q", last)
	}
	if err := p.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	f.stsDenied = true
	if err := p.Check(context.Background()); provider.CategoryOf(err) != provider.Unauthorized {
		t.Fatalf("check denied: %v", err)
	}
}

func TestServiceAccountWithoutRole(t *testing.T) {
	spec := v1alpha1.ProviderSpec{AWS: &v1alpha1.AWSProvider{Region: "eu-west-1", Auth: v1alpha1.AWSAuth{ServiceAccount: &v1alpha1.ServiceAccountRef{Name: "rotaseer"}}}}
	creds := provider.StaticCredentials{Annotations: map[string]map[string]string{"rotaseer": {}}}
	ctx := context.Background()

	// A namespaced source must not borrow the controller identity.
	_, err := New(ctx, provider.Source{Kind: v1alpha1.SecretSourceKind, Spec: spec}, creds)
	if provider.CategoryOf(err) != provider.Invalid {
		t.Fatalf("namespaced: %v", err)
	}

	called := false
	load := func(context.Context, string) (aws.Config, error) {
		called = true
		return aws.Config{Region: "eu-west-1", Credentials: aws.AnonymousCredentials{}}, nil
	}
	if _, err := NewWithOptions(ctx, provider.Source{Kind: v1alpha1.ClusterSecretSourceKind, Spec: spec}, creds, Options{LoadDefaultConfig: load}); err != nil || !called {
		t.Fatalf("cluster source: %v called=%v", err, called)
	}
	if _, err := New(ctx, provider.Source{Kind: v1alpha1.SecretSourceKind, Spec: spec}, provider.StaticCredentials{}); provider.CategoryOf(err) != provider.NotFound {
		t.Fatalf("missing service account: %v", err)
	}
}

func TestLocalCredentials(t *testing.T) {
	ctx := context.Background()
	called := 0
	load := func(_ context.Context, region string) (aws.Config, error) {
		called++
		if region != "eu-west-1" {
			t.Errorf("region: %s", region)
		}
		return aws.Config{Region: region, Credentials: aws.AnonymousCredentials{}}, nil
	}
	opts := Options{LoadDefaultConfig: load, LocalCredentials: true}

	// The auth in the source is ignored, so empty credentials are never read.
	if _, err := NewWithOptions(ctx, staticSource(), provider.StaticCredentials{}, opts); err != nil {
		t.Fatalf("secretRef source: %v", err)
	}
	spec := v1alpha1.ProviderSpec{AWS: &v1alpha1.AWSProvider{Region: "eu-west-1", Auth: v1alpha1.AWSAuth{ServiceAccount: &v1alpha1.ServiceAccountRef{Name: "rotaseer"}}}}
	if _, err := NewWithOptions(ctx, provider.Source{Kind: v1alpha1.SecretSourceKind, Spec: spec}, provider.StaticCredentials{}, opts); err != nil {
		t.Fatalf("namespaced serviceAccount source: %v", err)
	}
	if called != 2 {
		t.Fatalf("default config loaded %d times", called)
	}
	if _, err := NewWithOptions(ctx, provider.Source{Spec: v1alpha1.ProviderSpec{AWS: &v1alpha1.AWSProvider{}}}, nil, opts); provider.CategoryOf(err) != provider.Invalid {
		t.Fatalf("no region: %v", err)
	}
}

func TestNewValidation(t *testing.T) {
	ctx := context.Background()
	cases := []provider.Source{
		{},
		{Spec: v1alpha1.ProviderSpec{AWS: &v1alpha1.AWSProvider{}}},
		{Spec: v1alpha1.ProviderSpec{AWS: &v1alpha1.AWSProvider{Region: "eu-west-1"}}},
	}
	for _, c := range cases {
		if _, err := New(ctx, c, staticCreds); provider.CategoryOf(err) != provider.Invalid {
			t.Errorf("%+v: %v", c.Spec.AWS, err)
		}
	}
	missingKey := staticSource()
	if _, err := New(ctx, missingKey, provider.StaticCredentials{}); provider.CategoryOf(err) != provider.NotFound {
		t.Errorf("missing auth secret: %v", err)
	}
}
