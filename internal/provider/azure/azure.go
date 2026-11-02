// Package azure reads and writes secrets in Azure Key Vault.
package azure

import (
	"context"
	"errors"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/security/keyvault/azsecrets"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	"github.com/riseagain-digital/rotaseer/internal/provider"
)

// Name is the provider name in the registry.
const Name = "azure"

// Workload identity annotations read from the named ServiceAccount.
const (
	ClientIDAnnotation = "azure.workload.identity/client-id"
	TenantIDAnnotation = "azure.workload.identity/tenant-id"
)

// tokenAudience is the audience Entra ID expects for federated tokens.
const tokenAudience = "api://AzureADTokenExchange"

var (
	secretName = regexp.MustCompile(`^[0-9A-Za-z-]{1,127}$`)
	errorCode  = regexp.MustCompile(`^[A-Za-z]{1,64}$`)
)

type (
	workloadIdentity = v1alpha1.WorkloadIdentity
	clientSecretRef  = v1alpha1.AzureClientSecretRef
)

// Options change how the client is built. Tests use them.
type Options struct {
	// Transport replaces the HTTP transport for Key Vault and Entra ID calls.
	Transport policy.Transporter
	// Credential replaces the credential built from the auth spec.
	Credential azcore.TokenCredential
	// NoRetry turns off retries.
	NoRetry bool
}

// Provider talks to one key vault.
type Provider struct {
	client *azsecrets.Client
	cred   azcore.TokenCredential
	scope  string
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
//   - clientSecretRef: an app registration read from the referenced Secret.
//   - workloadIdentity: a token for the named ServiceAccount is exchanged with
//     Entra ID. The client id comes from the azure.workload.identity/client-id
//     annotation, the tenant id from azure.workload.identity/tenant-id or the
//     AZURE_TENANT_ID variable of the controller.
func NewWithOptions(ctx context.Context, source provider.Source, creds provider.Credentials, opts Options) (*Provider, error) {
	spec := source.Spec.Azure
	if spec == nil {
		return nil, invalid("spec.provider.azure is not set")
	}
	vault, err := url.Parse(spec.VaultURL)
	if err != nil || vault.Scheme != "https" || vault.Host == "" {
		return nil, invalid("vaultURL must be an https URL")
	}
	clientOptions := azcore.ClientOptions{}
	if opts.Transport != nil {
		clientOptions.Transport = opts.Transport
	}
	if opts.NoRetry {
		clientOptions.Retry = policy.RetryOptions{MaxRetries: -1}
	}
	cred := opts.Credential
	if cred == nil {
		if cred, err = buildCredential(ctx, spec.Auth.WorkloadIdentity, spec.Auth.ClientSecretRef, creds, clientOptions); err != nil {
			return nil, err
		}
	}
	client, err := azsecrets.NewClient(spec.VaultURL, cred, &azsecrets.ClientOptions{ClientOptions: clientOptions})
	if err != nil {
		return nil, invalid("vaultURL is not valid")
	}
	return &Provider{client: client, cred: cred, scope: scopeFor(vault.Host)}, nil
}

func buildCredential(ctx context.Context, wi *workloadIdentity, ref *clientSecretRef, creds provider.Credentials, clientOptions azcore.ClientOptions) (azcore.TokenCredential, error) {
	switch {
	case ref != nil:
		tenant, err := creds.SecretKey(ctx, ref.Name, ref.TenantIDKey)
		if err != nil {
			return nil, err
		}
		client, err := creds.SecretKey(ctx, ref.Name, ref.ClientIDKey)
		if err != nil {
			return nil, err
		}
		secret, err := creds.SecretKey(ctx, ref.Name, ref.ClientSecretKey)
		if err != nil {
			return nil, err
		}
		cred, err := azidentity.NewClientSecretCredential(trim(tenant), trim(client), trim(secret),
			&azidentity.ClientSecretCredentialOptions{ClientOptions: clientOptions})
		if err != nil {
			return nil, invalid("client secret credentials are not valid")
		}
		return cred, nil
	case wi != nil:
		account := wi.ServiceAccount
		if account == "" {
			return nil, invalid("workloadIdentity needs serviceAccount")
		}
		annotations, err := creds.ServiceAccountAnnotations(ctx, account)
		if err != nil {
			return nil, err
		}
		clientID := annotations[ClientIDAnnotation]
		if clientID == "" {
			return nil, invalid("service account " + account + " has no " + ClientIDAnnotation + " annotation")
		}
		tenantID := annotations[TenantIDAnnotation]
		if tenantID == "" {
			tenantID = os.Getenv("AZURE_TENANT_ID")
		}
		if tenantID == "" {
			return nil, invalid("service account " + account + " has no " + TenantIDAnnotation + " annotation")
		}
		assertion := func(ctx context.Context) (string, error) {
			return creds.ServiceAccountToken(ctx, account, []string{tokenAudience})
		}
		cred, err := azidentity.NewClientAssertionCredential(tenantID, clientID, assertion,
			&azidentity.ClientAssertionCredentialOptions{ClientOptions: clientOptions})
		if err != nil {
			return nil, invalid("workload identity settings are not valid")
		}
		return cred, nil
	default:
		return nil, invalid("auth needs workloadIdentity or clientSecretRef")
	}
}

// Get implements provider.Provider.
func (p *Provider) Get(ctx context.Context, ref provider.Ref) (provider.Value, error) {
	if err := checkName(ref.Key); err != nil {
		return provider.Value{}, provider.NewError(provider.Invalid, Name, "get", ref.Key, nil).WithDetail(err.Error())
	}
	resp, err := p.client.GetSecret(ctx, ref.Key, ref.Version, nil)
	if err != nil {
		return provider.Value{}, mapError("get", ref.Key, err)
	}
	if resp.Value == nil {
		return provider.Value{}, provider.NewError(provider.NotFound, Name, "get", ref.Key, nil).WithDetail("secret has no value")
	}
	value := provider.Value{Data: []byte(*resp.Value)}
	if resp.ID != nil {
		value.Version = resp.ID.Version()
	}
	return value, nil
}

// Describe implements provider.Provider. It lists version properties only.
// The current version is the newest one, which is what Get returns without a version.
func (p *Provider) Describe(ctx context.Context, key string) (provider.Metadata, error) {
	if err := checkName(key); err != nil {
		return provider.Metadata{}, provider.NewError(provider.Invalid, Name, "describe", key, nil).WithDetail(err.Error())
	}
	meta := provider.Metadata{Key: key}
	pager := p.client.NewListSecretPropertiesVersionsPager(key, nil)
	for pager.More() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return provider.Metadata{}, mapError("describe", key, err)
		}
		for _, item := range page.Value {
			if item == nil || item.ID == nil {
				continue
			}
			info := provider.VersionInfo{ID: item.ID.Version()}
			if a := item.Attributes; a != nil {
				info.CreatedAt = utc(a.Created)
				if a.Enabled != nil && !*a.Enabled {
					info.Stages = []string{"disabled"}
				}
				if a.Created != nil && (meta.CreatedAt == nil || a.Created.Before(*meta.CreatedAt)) {
					meta.CreatedAt = utc(a.Created)
				}
				if a.Updated != nil && (meta.UpdatedAt == nil || a.Updated.After(*meta.UpdatedAt)) {
					meta.UpdatedAt = utc(a.Updated)
				}
			}
			meta.Versions = append(meta.Versions, info)
		}
	}
	if len(meta.Versions) == 0 {
		return provider.Metadata{}, provider.NewError(provider.NotFound, Name, "describe", key, nil)
	}
	sort.SliceStable(meta.Versions, func(i, j int) bool {
		a, b := meta.Versions[i].CreatedAt, meta.Versions[j].CreatedAt
		if a != nil && b != nil && !a.Equal(*b) {
			return a.Before(*b)
		}
		return meta.Versions[i].ID < meta.Versions[j].ID
	})
	last := &meta.Versions[len(meta.Versions)-1]
	last.Current = true
	meta.CurrentVersion = last.ID
	return meta, nil
}

// Put implements provider.Provider. Key Vault stores text, so data must be UTF-8.
func (p *Provider) Put(ctx context.Context, key string, data []byte) (string, error) {
	if err := checkName(key); err != nil {
		return "", provider.NewError(provider.Invalid, Name, "put", key, nil).WithDetail(err.Error())
	}
	if !utf8.Valid(data) {
		return "", provider.NewError(provider.Invalid, Name, "put", key, nil).WithDetail("Key Vault values must be UTF-8 text")
	}
	value := string(data)
	resp, err := p.client.SetSecret(ctx, key, azsecrets.SetSecretParameters{Value: &value}, nil)
	if err != nil {
		return "", mapError("put", key, err)
	}
	if resp.ID == nil {
		return "", nil
	}
	return resp.ID.Version(), nil
}

// Check implements provider.Checker. It gets a token for Key Vault, which
// proves the credentials without reading any secret.
func (p *Provider) Check(ctx context.Context) error {
	if _, err := p.cred.GetToken(ctx, policy.TokenRequestOptions{Scopes: []string{p.scope}}); err != nil {
		return mapError("check", "", err)
	}
	return nil
}

func mapError(op, key string, err error) error {
	var providerErr *provider.Error
	if errors.As(err, &providerErr) {
		return err
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return provider.NewError(provider.Unavailable, Name, op, key, err).WithDetail("request timed out")
	}
	var authErr *azidentity.AuthenticationFailedError
	if errors.As(err, &authErr) {
		return provider.NewError(provider.Unauthorized, Name, op, key, err).WithDetail("Entra ID rejected the credentials")
	}
	var respErr *azcore.ResponseError
	if errors.As(err, &respErr) {
		category := provider.CategoryForStatus(respErr.StatusCode)
		// A disabled secret answers 403 with this code. It is not an auth problem.
		if respErr.ErrorCode == "Forbidden" && respErr.StatusCode == 403 && strings.Contains(strings.ToLower(respErr.Error()), "disabled") {
			return provider.NewError(provider.NotFound, Name, op, key, err).WithDetail("version is disabled")
		}
		if respErr.ErrorCode != "" {
			return provider.NewError(category, Name, op, key, err).WithDetail(safeCode(respErr.ErrorCode))
		}
		return provider.NewError(category, Name, op, key, err)
	}
	return provider.NewError(provider.Unavailable, Name, op, key, err)
}

// safeCode keeps an error code only when it looks like an identifier.
func safeCode(code string) string {
	if !errorCode.MatchString(code) {
		return ""
	}
	return code
}

func checkName(name string) error {
	if !secretName.MatchString(name) {
		return errors.New("key must be 1 to 127 letters, digits or dashes")
	}
	return nil
}

// scopeFor turns a vault host such as orders.vault.azure.net into the token scope.
func scopeFor(host string) string {
	host = strings.Split(host, ":")[0]
	if i := strings.Index(host, "."); i > 0 {
		host = host[i+1:]
	}
	return "https://" + host + "/.default"
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func trim(b []byte) string { return strings.TrimSpace(string(b)) }

func invalid(detail string) error {
	return provider.NewError(provider.Invalid, Name, "build", "", nil).WithDetail(detail)
}
