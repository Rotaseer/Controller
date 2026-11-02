// Package vault reads and writes secrets in a HashiCorp Vault KV version 2 mount.
// It uses the Vault HTTP API directly.
package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	"github.com/riseagain-digital/rotaseer/internal/provider"
)

// Name is the provider name in the registry.
const Name = "vault"

// DefaultAuthMount is where the Kubernetes auth method is mounted by default.
const DefaultAuthMount = "kubernetes"

// maxBody caps how much of a response is read.
const maxBody = 4 << 20

// Options change how the client is built.
type Options struct {
	HTTPClient *http.Client
	// AllowHTTP accepts plain http servers. Use it only for local dev Vaults.
	AllowHTTP bool
	// Audience goes into ServiceAccount tokens for Kubernetes auth. Empty
	// means vault. It is never taken from the source.
	Audience string
	// Tokens keeps Kubernetes auth logins across providers. Nil means each
	// provider logs in on its own.
	Tokens *TokenCache
}

// Provider talks to one KV v2 mount.
type Provider struct {
	server *url.URL
	mount  string
	http   *http.Client

	// login returns a token and how long it lives. It runs once, then the
	// token is reused.
	login    func(ctx context.Context) (string, time.Duration, error)
	cache    *TokenCache
	cacheKey string
	mu       sync.Mutex
	token    string
}

var (
	_ provider.Provider = (*Provider)(nil)
	_ provider.Checker  = (*Provider)(nil)
)

// New builds the provider from a source spec with default options.
func New(ctx context.Context, source provider.Source, creds provider.Credentials) (provider.Provider, error) {
	return NewWithOptions(ctx, source, creds, Options{})
}

// NewFactory returns a factory whose providers share one login cache, so
// repeated builds for the same source do not log in again.
func NewFactory(opts Options) provider.Factory {
	if opts.Tokens == nil {
		opts.Tokens = NewTokenCache()
	}
	return func(ctx context.Context, source provider.Source, creds provider.Credentials) (provider.Provider, error) {
		return NewWithOptions(ctx, source, creds, opts)
	}
}

// noRedirect keeps the token and the login body on the host they were meant for.
func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// NewWithOptions builds the provider from a source spec. It does not call Vault.
func NewWithOptions(_ context.Context, source provider.Source, creds provider.Credentials, opts Options) (*Provider, error) {
	spec := source.Spec.Vault
	if spec == nil {
		return nil, invalid("spec.provider.vault is not set")
	}
	server, err := url.Parse(strings.TrimRight(spec.Server, "/"))
	if err != nil || (server.Scheme != "http" && server.Scheme != "https") || server.Host == "" {
		return nil, invalid("server must be an http or https URL")
	}
	if server.Scheme == "http" && !opts.AllowHTTP {
		return nil, invalid("server must use https; plain http is turned off")
	}
	mount := strings.Trim(spec.MountOrDefault(), "/")
	if !validPath(mount) {
		return nil, invalid("mount is not a valid path")
	}
	httpClient := &http.Client{Timeout: 30 * time.Second}
	if opts.HTTPClient != nil {
		copied := *opts.HTTPClient
		httpClient = &copied
	}
	httpClient.CheckRedirect = noRedirect
	p := &Provider{server: server, mount: mount, http: httpClient}
	switch auth := spec.Auth; {
	case auth.TokenSecretRef != nil:
		ref := *auth.TokenSecretRef
		p.login = func(ctx context.Context) (string, time.Duration, error) {
			token, err := creds.SecretKey(ctx, ref.Name, ref.Key)
			if err != nil {
				return "", 0, err
			}
			return strings.TrimSpace(string(token)), 0, nil
		}
	case auth.Kubernetes != nil:
		k := *auth.Kubernetes
		if k.Role == "" || k.ServiceAccount == "" {
			return nil, invalid("kubernetes auth needs role and serviceAccount")
		}
		authMount := strings.Trim(k.MountPath, "/")
		authMount = strings.TrimPrefix(authMount, "auth/")
		if authMount == "" {
			authMount = DefaultAuthMount
		}
		if !validPath(authMount) {
			return nil, invalid("kubernetes mountPath is not a valid path")
		}
		audience := opts.Audience
		if audience == "" {
			audience = v1alpha1.DefaultVaultAudience
		}
		audiences := []string{audience}
		p.login = func(ctx context.Context) (string, time.Duration, error) {
			jwt, err := creds.ServiceAccountToken(ctx, k.ServiceAccount, audiences)
			if err != nil {
				return "", 0, err
			}
			return p.kubernetesLogin(ctx, authMount, k.Role, jwt)
		}
		if opts.Tokens != nil {
			p.cache = opts.Tokens
			p.cacheKey = strings.Join([]string{source.Kind, source.Namespace, source.Name, server.String(), authMount, k.Role, k.ServiceAccount, audience}, "\x00")
		}
	default:
		return nil, invalid("auth needs kubernetes or tokenSecretRef")
	}
	return p, nil
}

func (p *Provider) kubernetesLogin(ctx context.Context, mount, role, jwt string) (string, time.Duration, error) {
	body, _ := json.Marshal(map[string]string{"role": role, "jwt": jwt})
	var out struct {
		Auth *struct {
			ClientToken   string `json:"client_token"`
			LeaseDuration int64  `json:"lease_duration"`
		} `json:"auth"`
	}
	status, err := p.do(ctx, http.MethodPost, "auth/"+mount+"/login", nil, body, "", &out)
	if err != nil {
		return "", 0, mapError("login", "", status, err)
	}
	if out.Auth == nil || out.Auth.ClientToken == "" {
		return "", 0, provider.NewError(provider.Unauthorized, Name, "login", "", nil).WithDetail("login returned no token")
	}
	return out.Auth.ClientToken, time.Duration(out.Auth.LeaseDuration) * time.Second, nil
}

func (p *Provider) authToken(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token != "" {
		return p.token, nil
	}
	if p.cache != nil {
		if token, ok := p.cache.get(p.cacheKey); ok {
			p.token = token
			return token, nil
		}
	}
	token, ttl, err := p.login(ctx)
	if err != nil {
		return "", err
	}
	if token == "" {
		return "", provider.NewError(provider.Unauthorized, Name, "login", "", nil).WithDetail("empty token")
	}
	p.token = token
	if p.cache != nil {
		p.cache.put(p.cacheKey, token, ttl)
	}
	return token, nil
}

// forgetToken drops a token that Vault refused, so the next call logs in again.
func (p *Provider) forgetToken() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.token = ""
	if p.cache != nil {
		p.cache.drop(p.cacheKey)
	}
}

type kvMetadata struct {
	Version      int    `json:"version"`
	CreatedTime  string `json:"created_time"`
	DeletionTime string `json:"deletion_time"`
	Destroyed    bool   `json:"destroyed"`
}

// Get implements provider.Provider. The value is the JSON object stored at the
// key. Fetch applies a property on top of it.
func (p *Provider) Get(ctx context.Context, ref provider.Ref) (provider.Value, error) {
	segments, err := keyPath(ref.Key)
	if err != nil {
		return provider.Value{}, provider.NewError(provider.Invalid, Name, "get", ref.Key, nil).WithDetail(err.Error())
	}
	query := url.Values{}
	if ref.Version != "" {
		if n, err := strconv.Atoi(ref.Version); err != nil || n < 1 {
			return provider.Value{}, provider.NewError(provider.Invalid, Name, "get", ref.Key, nil).WithDetail("version must be a positive number")
		}
		query.Set("version", ref.Version)
	}
	var out struct {
		Data *struct {
			Data     json.RawMessage `json:"data"`
			Metadata kvMetadata      `json:"metadata"`
		} `json:"data"`
	}
	if err := p.call(ctx, http.MethodGet, p.mount+"/data/"+segments, query, nil, "get", ref.Key, &out); err != nil {
		return provider.Value{}, err
	}
	if out.Data == nil || len(out.Data.Data) == 0 || string(out.Data.Data) == "null" {
		return provider.Value{}, provider.NewError(provider.NotFound, Name, "get", ref.Key, nil).WithDetail("version is deleted or destroyed")
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, out.Data.Data); err != nil {
		return provider.Value{}, provider.NewError(provider.Unavailable, Name, "get", ref.Key, nil).WithDetail("response is not valid JSON")
	}
	return provider.Value{Data: compact.Bytes(), Version: strconv.Itoa(out.Data.Metadata.Version)}, nil
}

// Describe implements provider.Provider. It reads the metadata endpoint only.
func (p *Provider) Describe(ctx context.Context, key string) (provider.Metadata, error) {
	segments, err := keyPath(key)
	if err != nil {
		return provider.Metadata{}, provider.NewError(provider.Invalid, Name, "describe", key, nil).WithDetail(err.Error())
	}
	var out struct {
		Data *struct {
			CurrentVersion int                   `json:"current_version"`
			CreatedTime    string                `json:"created_time"`
			UpdatedTime    string                `json:"updated_time"`
			Versions       map[string]kvMetadata `json:"versions"`
		} `json:"data"`
	}
	if err := p.call(ctx, http.MethodGet, p.mount+"/metadata/"+segments, nil, nil, "describe", key, &out); err != nil {
		return provider.Metadata{}, err
	}
	if out.Data == nil {
		return provider.Metadata{}, provider.NewError(provider.NotFound, Name, "describe", key, nil)
	}
	meta := provider.Metadata{Key: key, CreatedAt: parseTime(out.Data.CreatedTime), UpdatedAt: parseTime(out.Data.UpdatedTime)}
	if out.Data.CurrentVersion > 0 {
		meta.CurrentVersion = strconv.Itoa(out.Data.CurrentVersion)
	}
	for id, v := range out.Data.Versions {
		info := provider.VersionInfo{ID: id, CreatedAt: parseTime(v.CreatedTime), Current: id == meta.CurrentVersion}
		switch {
		case v.Destroyed:
			info.Stages = []string{"destroyed"}
		case v.DeletionTime != "":
			info.Stages = []string{"deleted"}
		}
		meta.Versions = append(meta.Versions, info)
	}
	sort.Slice(meta.Versions, func(i, j int) bool {
		a, _ := strconv.Atoi(meta.Versions[i].ID)
		b, _ := strconv.Atoi(meta.Versions[j].ID)
		return a < b
	})
	return meta, nil
}

// Put implements provider.Provider. KV v2 stores JSON objects, so data must be one.
func (p *Provider) Put(ctx context.Context, key string, data []byte) (string, error) {
	segments, err := keyPath(key)
	if err != nil {
		return "", provider.NewError(provider.Invalid, Name, "put", key, nil).WithDetail(err.Error())
	}
	trimmed := bytes.TrimSpace(data)
	var object map[string]json.RawMessage
	if len(trimmed) == 0 || trimmed[0] != '{' || json.Unmarshal(trimmed, &object) != nil {
		return "", provider.NewError(provider.Invalid, Name, "put", key, nil).WithDetail("Vault KV values must be a JSON object")
	}
	body, _ := json.Marshal(map[string]json.RawMessage{"data": trimmed})
	var out struct {
		Data *struct {
			Version int `json:"version"`
		} `json:"data"`
	}
	if err := p.call(ctx, http.MethodPost, p.mount+"/data/"+segments, nil, body, "put", key, &out); err != nil {
		return "", err
	}
	if out.Data == nil || out.Data.Version == 0 {
		return "", provider.NewError(provider.Unavailable, Name, "put", key, nil).WithDetail("response has no version")
	}
	return strconv.Itoa(out.Data.Version), nil
}

// Check implements provider.Checker. It logs in and looks up its own token.
func (p *Provider) Check(ctx context.Context) error {
	return p.call(ctx, http.MethodGet, "auth/token/lookup-self", nil, nil, "check", "", nil)
}

// call runs an authenticated request and maps its errors.
func (p *Provider) call(ctx context.Context, method, path string, query url.Values, body []byte, op, key string, out any) error {
	token, err := p.authToken(ctx)
	if err != nil {
		return err
	}
	status, err := p.do(ctx, method, path, query, body, token, out)
	if err != nil {
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			p.forgetToken()
		}
		return mapError(op, key, status, err)
	}
	return nil
}

var errStatus = errors.New("unexpected status")

// do sends one request. The response body is never put in an error.
func (p *Provider) do(ctx context.Context, method, path string, query url.Values, body []byte, token string, out any) (int, error) {
	target := *p.server
	target.Path = strings.TrimRight(target.Path, "/") + "/v1/" + path
	target.RawPath = ""
	if raw, err := url.PathUnescape(target.Path); err == nil && raw != target.Path {
		target.RawPath = target.Path
		target.Path = raw
	}
	target.RawQuery = query.Encode()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), reader)
	if err != nil {
		return 0, err
	}
	if token != "" {
		req.Header.Set("X-Vault-Token", token)
	}
	req.Header.Set("X-Vault-Request", "true")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return 0, err
	}
	if resp.StatusCode == http.StatusNoContent {
		return resp.StatusCode, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, errStatus
	}
	if out == nil {
		return resp.StatusCode, nil
	}
	if err := json.Unmarshal(payload, out); err != nil {
		return resp.StatusCode, errors.New("response is not valid JSON")
	}
	return resp.StatusCode, nil
}

func mapError(op, key string, status int, err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled):
		return provider.NewError(provider.Unavailable, Name, op, key, err).WithDetail("request timed out")
	case status == 0:
		return provider.NewError(provider.Unavailable, Name, op, key, err)
	case status >= 200 && status < 300:
		return provider.NewError(provider.Unavailable, Name, op, key, err).WithDetail("response is not valid JSON")
	}
	return provider.NewError(provider.CategoryForStatus(status), Name, op, key, err).WithDetail("status " + strconv.Itoa(status))
}

// keyPath checks a key and escapes each segment.
func keyPath(key string) (string, error) {
	key = strings.Trim(key, "/")
	if key == "" {
		return "", errors.New("key is required")
	}
	if !validPath(key) {
		return "", errors.New("key is not a valid path")
	}
	parts := strings.Split(key, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/"), nil
}

func validPath(path string) bool {
	if path == "" {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func parseTime(value string) *time.Time {
	if value == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return nil
	}
	t = t.UTC()
	return &t
}

func invalid(detail string) error {
	return provider.NewError(provider.Invalid, Name, "build", "", nil).WithDetail(detail)
}
