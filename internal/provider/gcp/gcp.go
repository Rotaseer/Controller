// Package gcp reads and writes secrets in Google Secret Manager.
package gcp

import (
	"context"
	"encoding/base64"
	"errors"
	"hash/crc32"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
	secretmanager "google.golang.org/api/secretmanager/v1"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	"github.com/riseagain-digital/rotaseer/internal/provider"
)

// Name is the provider name in the registry.
const Name = "gcp"

const scope = "https://www.googleapis.com/auth/cloud-platform"

// Token endpoints a service account key may name. Any other is refused, so a
// key cannot make the controller send requests to an arbitrary host.
var allowedTokenURLs = map[string]bool{
	"":                                    true,
	"https://oauth2.googleapis.com/token": true,
	"https://accounts.google.com/o/oauth2/token": true,
}

var (
	secretID   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,255}$`)
	versionID  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,63}$`)
	projectID  = regexp.MustCompile(`^[A-Za-z0-9.:-]{1,100}$`)
	castagnoli = crc32.MakeTable(crc32.Castagnoli)
)

// Options change how the client is built. Tests use them.
type Options struct {
	// Endpoint overrides the Secret Manager endpoint.
	Endpoint string
	// HTTPClient is the base client for token and API calls.
	HTTPClient *http.Client
	// TokenURL is one more token endpoint a key may name.
	TokenURL string
	// DefaultTokenSource replaces the application default credentials.
	DefaultTokenSource func(ctx context.Context) (oauth2.TokenSource, error)
}

// Provider talks to Secret Manager in one project.
type Provider struct {
	service *secretmanager.Service
	project string
	tokens  oauth2.TokenSource
}

var (
	_ provider.Provider = (*Provider)(nil)
	_ provider.Checker  = (*Provider)(nil)
)

// New builds the provider from a source spec with default options.
func New(ctx context.Context, source provider.Source, creds provider.Credentials) (provider.Provider, error) {
	return NewWithOptions(ctx, source, creds, Options{})
}

// NewWithOptions builds the provider from a source spec.
//
// Auth works like this:
//   - serviceAccountKeyRef: a service account key read from the referenced
//     Secret. Only keys of type service_account are accepted.
//   - workloadIdentity, on a ClusterSecretSource only: the application default
//     credentials of the controller, which is GKE workload identity when the
//     controller ServiceAccount is bound to a Google service account. A
//     namespaced SecretSource cannot borrow the controller identity.
func NewWithOptions(ctx context.Context, source provider.Source, creds provider.Credentials, opts Options) (*Provider, error) {
	spec := source.Spec.GCP
	if spec == nil {
		return nil, invalid("spec.provider.gcp is not set")
	}
	if !projectID.MatchString(spec.ProjectID) {
		return nil, invalid("projectID is required")
	}
	base := opts.HTTPClient
	if base == nil {
		base = &http.Client{Timeout: 30 * time.Second}
	}
	// The token source keeps this context for its HTTP calls, so it must outlive cancellation.
	tokenCtx := context.WithValue(context.WithoutCancel(ctx), oauth2.HTTPClient, base)
	tokens, err := tokenSource(ctx, tokenCtx, source, spec.Auth, creds, opts)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: base.Timeout, Transport: &oauth2.Transport{Source: tokens, Base: base.Transport}}
	serviceOpts := []option.ClientOption{option.WithHTTPClient(client)}
	if opts.Endpoint != "" {
		serviceOpts = append(serviceOpts, option.WithEndpoint(opts.Endpoint))
	}
	service, err := secretmanager.NewService(ctx, serviceOpts...)
	if err != nil {
		return nil, provider.NewError(provider.Invalid, Name, "build", "", err).WithDetail("client could not be built")
	}
	return &Provider{service: service, project: spec.ProjectID, tokens: tokens}, nil
}

func tokenSource(ctx, tokenCtx context.Context, source provider.Source, auth v1alpha1.GCPAuth, creds provider.Credentials, opts Options) (oauth2.TokenSource, error) {
	switch {
	case auth.ServiceAccountKeyRef != nil:
		ref := auth.ServiceAccountKeyRef
		key, err := creds.SecretKey(ctx, ref.Name, ref.Key)
		if err != nil {
			return nil, err
		}
		conf, err := google.JWTConfigFromJSON(key, scope)
		if err != nil {
			return nil, invalid("the key is not a service account key")
		}
		if !allowedTokenURLs[conf.TokenURL] && (opts.TokenURL == "" || conf.TokenURL != opts.TokenURL) {
			return nil, invalid("the key names a token endpoint that is not Google")
		}
		if conf.TokenURL == "" {
			conf.TokenURL = google.JWTTokenURL
		}
		return oauth2.ReuseTokenSource(nil, conf.TokenSource(tokenCtx)), nil
	case auth.WorkloadIdentity != nil:
		if source.Kind != v1alpha1.ClusterSecretSourceKind {
			return nil, invalid("workloadIdentity uses the controller identity and is only allowed on a ClusterSecretSource")
		}
		find := opts.DefaultTokenSource
		if find == nil {
			find = func(ctx context.Context) (oauth2.TokenSource, error) {
				found, err := google.FindDefaultCredentials(ctx, scope)
				if err != nil {
					return nil, err
				}
				return found.TokenSource, nil
			}
		}
		tokens, err := find(tokenCtx)
		if err != nil {
			return nil, provider.NewError(provider.Unauthorized, Name, "build", "", err).WithDetail("default credentials could not be loaded")
		}
		return tokens, nil
	default:
		return nil, invalid("auth needs workloadIdentity or serviceAccountKeyRef")
	}
}

// Get implements provider.Provider. A version is a number, an alias or "latest".
func (p *Provider) Get(ctx context.Context, ref provider.Ref) (provider.Value, error) {
	if !secretID.MatchString(ref.Key) {
		return provider.Value{}, provider.NewError(provider.Invalid, Name, "get", ref.Key, nil).WithDetail("key must be a secret id")
	}
	version := ref.Version
	if version == "" {
		version = "latest"
	}
	if !versionID.MatchString(version) {
		return provider.Value{}, provider.NewError(provider.Invalid, Name, "get", ref.Key, nil).WithDetail("version is not valid")
	}
	resp, err := p.service.Projects.Secrets.Versions.Access(p.secretName(ref.Key) + "/versions/" + version).Context(ctx).Do()
	if err != nil {
		return provider.Value{}, mapError("get", ref.Key, err)
	}
	if resp.Payload == nil {
		return provider.Value{}, provider.NewError(provider.Unavailable, Name, "get", ref.Key, nil).WithDetail("response has no payload")
	}
	data, err := base64.StdEncoding.DecodeString(resp.Payload.Data)
	if err != nil {
		return provider.Value{}, provider.NewError(provider.Unavailable, Name, "get", ref.Key, nil).WithDetail("payload is not valid base64")
	}
	if resp.Payload.DataCrc32c != 0 && int64(crc32.Checksum(data, castagnoli)) != resp.Payload.DataCrc32c {
		return provider.Value{}, provider.NewError(provider.Unavailable, Name, "get", ref.Key, nil).WithDetail("payload checksum does not match")
	}
	return provider.Value{Data: data, Version: lastSegment(resp.Name)}, nil
}

// Describe implements provider.Provider. It reads secret and version metadata only.
// The current version is the newest enabled one, which is what "latest" returns.
func (p *Provider) Describe(ctx context.Context, key string) (provider.Metadata, error) {
	if !secretID.MatchString(key) {
		return provider.Metadata{}, provider.NewError(provider.Invalid, Name, "describe", key, nil).WithDetail("key must be a secret id")
	}
	secret, err := p.service.Projects.Secrets.Get(p.secretName(key)).Context(ctx).Do()
	if err != nil {
		return provider.Metadata{}, mapError("describe", key, err)
	}
	aliases := map[string][]string{}
	for alias, number := range secret.VersionAliases {
		aliases[number] = append(aliases[number], alias)
	}
	meta := provider.Metadata{Key: key, CreatedAt: parseTime(secret.CreateTime)}
	enabled := map[string]bool{}
	err = p.service.Projects.Secrets.Versions.List(p.secretName(key)).Context(ctx).Pages(ctx, func(page *secretmanager.ListSecretVersionsResponse) error {
		for _, v := range page.Versions {
			id := lastSegment(v.Name)
			info := provider.VersionInfo{ID: id, CreatedAt: parseTime(v.CreateTime)}
			info.Stages = append([]string(nil), aliases[id]...)
			sort.Strings(info.Stages)
			if v.State == "ENABLED" {
				enabled[id] = true
			} else if v.State != "" {
				info.Stages = append(info.Stages, strings.ToLower(v.State))
			}
			meta.Versions = append(meta.Versions, info)
		}
		return nil
	})
	if err != nil {
		return provider.Metadata{}, mapError("describe", key, err)
	}
	sort.Slice(meta.Versions, func(i, j int) bool {
		a, _ := strconv.Atoi(meta.Versions[i].ID)
		b, _ := strconv.Atoi(meta.Versions[j].ID)
		return a < b
	})
	for i := len(meta.Versions) - 1; i >= 0; i-- {
		if enabled[meta.Versions[i].ID] {
			meta.Versions[i].Current = true
			meta.CurrentVersion = meta.Versions[i].ID
			break
		}
	}
	if n := len(meta.Versions); n > 0 {
		meta.UpdatedAt = meta.Versions[n-1].CreatedAt
	}
	return meta, nil
}

// Put implements provider.Provider. It adds a version, and creates the secret
// with automatic replication when it does not exist yet.
func (p *Provider) Put(ctx context.Context, key string, data []byte) (string, error) {
	if !secretID.MatchString(key) {
		return "", provider.NewError(provider.Invalid, Name, "put", key, nil).WithDetail("key must be a secret id")
	}
	add := func() (*secretmanager.SecretVersion, error) {
		request := &secretmanager.AddSecretVersionRequest{Payload: &secretmanager.SecretPayload{
			Data:       base64.StdEncoding.EncodeToString(data),
			DataCrc32c: int64(crc32.Checksum(data, castagnoli)),
		}}
		return p.service.Projects.Secrets.AddVersion(p.secretName(key), request).Context(ctx).Do()
	}
	version, err := add()
	if err != nil && provider.IsNotFound(mapError("put", key, err)) {
		secret := &secretmanager.Secret{Replication: &secretmanager.Replication{Automatic: &secretmanager.Automatic{}}}
		if _, err = p.service.Projects.Secrets.Create("projects/"+p.project, secret).SecretId(key).Context(ctx).Do(); err == nil {
			version, err = add()
		}
	}
	if err != nil {
		return "", mapError("put", key, err)
	}
	return lastSegment(version.Name), nil
}

// Check implements provider.Checker. It gets an access token, which proves the
// credentials without reading any secret.
func (p *Provider) Check(context.Context) error {
	if _, err := p.tokens.Token(); err != nil {
		return mapError("check", "", err)
	}
	return nil
}

func (p *Provider) secretName(key string) string {
	return "projects/" + p.project + "/secrets/" + key
}

func mapError(op, key string, err error) error {
	var providerErr *provider.Error
	if errors.As(err, &providerErr) {
		return err
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return provider.NewError(provider.Unavailable, Name, op, key, err).WithDetail("request timed out")
	}
	var retrieve *oauth2.RetrieveError
	if errors.As(err, &retrieve) {
		category := provider.Unauthorized
		if retrieve.Response != nil && provider.CategoryForStatus(retrieve.Response.StatusCode) == provider.Unavailable {
			category = provider.Unavailable
		}
		return provider.NewError(category, Name, op, key, err).WithDetail("token request failed")
	}
	var apiErr *googleapi.Error
	if errors.As(err, &apiErr) {
		return provider.NewError(provider.CategoryForStatus(apiErr.Code), Name, op, key, err).WithDetail("status " + strconv.Itoa(apiErr.Code))
	}
	return provider.NewError(provider.Unavailable, Name, op, key, err)
}

func lastSegment(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return name[i+1:]
	}
	return name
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
