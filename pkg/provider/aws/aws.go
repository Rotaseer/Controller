// Package aws reads and writes secrets in AWS Secrets Manager.
package aws

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go"

	"github.com/Rotaseer/Controller/api/v1alpha1"
	"github.com/Rotaseer/Controller/pkg/provider"
)

// Name is the provider name in the registry.
const Name = "aws"

// RoleARNAnnotation is the IRSA annotation read from the named ServiceAccount.
const RoleARNAnnotation = "eks.amazonaws.com/role-arn"

// stsAudience is the token audience AWS STS expects for web identity.
const stsAudience = "sts.amazonaws.com"

// Stages that Get treats as a stage label rather than a version id.
var wellKnownStages = map[string]bool{"AWSCURRENT": true, "AWSPREVIOUS": true, "AWSPENDING": true}

// StagePrefix marks a version as a stage label, for custom stages.
const StagePrefix = "stage:"

const currentStage = "AWSCURRENT"

// Options change how the client is built. Tests use them to point at a fake server.
type Options struct {
	// Endpoint overrides the Secrets Manager endpoint.
	Endpoint string
	// STSEndpoint overrides the STS endpoint used for web identity and Check.
	STSEndpoint string
	// HTTPClient replaces the default HTTP client.
	HTTPClient *http.Client
	// MaxAttempts sets the retry budget. Zero keeps the SDK default.
	MaxAttempts int
	// LoadDefaultConfig loads the default credential chain. Tests replace it.
	LoadDefaultConfig func(ctx context.Context, region string) (aws.Config, error)
	// LocalCredentials ignores spec.auth and uses the default credential
	// chain of this process: environment, shared config, SSO and aws login.
	// The CLI sets it so a person acts with their own AWS login.
	LocalCredentials bool
}

// Provider talks to one Secrets Manager region.
type Provider struct {
	sm  *secretsmanager.Client
	sts *sts.Client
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
//   - secretRef: static keys read from the referenced Secret.
//   - serviceAccount with an eks.amazonaws.com/role-arn annotation: a token for
//     that ServiceAccount is exchanged with STS for the role (IRSA).
//   - serviceAccount without the annotation, on a ClusterSecretSource only: the
//     controller's own default chain, which covers IRSA and EKS Pod Identity.
//     A namespaced SecretSource cannot borrow the controller identity.
func NewWithOptions(ctx context.Context, source provider.Source, creds provider.Credentials, opts Options) (*Provider, error) {
	spec := source.Spec.AWS
	if spec == nil {
		return nil, invalid("spec.provider.aws is not set")
	}
	if spec.Region == "" {
		return nil, invalid("region is required")
	}
	cfg, err := buildConfig(ctx, source, spec, creds, opts)
	if err != nil {
		return nil, err
	}
	return &Provider{
		sm: secretsmanager.NewFromConfig(cfg, func(o *secretsmanager.Options) {
			if opts.Endpoint != "" {
				o.BaseEndpoint = aws.String(opts.Endpoint)
			}
		}),
		sts: sts.NewFromConfig(cfg, func(o *sts.Options) {
			if opts.STSEndpoint != "" {
				o.BaseEndpoint = aws.String(opts.STSEndpoint)
			}
		}),
	}, nil
}

func buildConfig(ctx context.Context, source provider.Source, spec *v1alpha1.AWSProvider, creds provider.Credentials, opts Options) (aws.Config, error) {
	base := aws.Config{Region: spec.Region}
	if opts.HTTPClient != nil {
		base.HTTPClient = opts.HTTPClient
	}
	if opts.MaxAttempts > 0 {
		base.RetryMaxAttempts = opts.MaxAttempts
	}
	if opts.LocalCredentials {
		return defaultConfig(ctx, spec.Region, opts)
	}
	auth := spec.Auth
	switch {
	case auth.SecretRef != nil:
		ref := auth.SecretRef
		id, err := creds.SecretKey(ctx, ref.Name, ref.AccessKeyIDKey)
		if err != nil {
			return aws.Config{}, err
		}
		secret, err := creds.SecretKey(ctx, ref.Name, ref.SecretAccessKeyKey)
		if err != nil {
			return aws.Config{}, err
		}
		base.Credentials = credentials.NewStaticCredentialsProvider(strings.TrimSpace(string(id)), strings.TrimSpace(string(secret)), "")
		return base, nil
	case auth.ServiceAccount != nil:
		account := auth.ServiceAccount.Name
		annotations, err := creds.ServiceAccountAnnotations(ctx, account)
		if err != nil {
			return aws.Config{}, err
		}
		if role := annotations[RoleARNAnnotation]; role != "" {
			stsClient := sts.NewFromConfig(base, func(o *sts.Options) {
				if opts.STSEndpoint != "" {
					o.BaseEndpoint = aws.String(opts.STSEndpoint)
				}
			})
			retriever := &tokenRetriever{ctx: context.WithoutCancel(ctx), creds: creds, account: account}
			web := stscreds.NewWebIdentityRoleProvider(stsClient, role, retriever, func(o *stscreds.WebIdentityRoleOptions) {
				o.RoleSessionName = "rotaseer-" + source.Name
			})
			base.Credentials = aws.NewCredentialsCache(web)
			return base, nil
		}
		if source.Kind != v1alpha1.ClusterSecretSourceKind {
			return aws.Config{}, invalid("service account " + account + " has no " + RoleARNAnnotation + " annotation")
		}
		return defaultConfig(ctx, spec.Region, opts)
	default:
		return aws.Config{}, invalid("auth needs serviceAccount or secretRef")
	}
}

// defaultConfig loads the default credential chain of this process.
func defaultConfig(ctx context.Context, region string, opts Options) (aws.Config, error) {
	load := opts.LoadDefaultConfig
	if load == nil {
		load = loadDefaultConfig
	}
	cfg, err := load(ctx, region)
	if err != nil {
		return aws.Config{}, provider.NewError(provider.Unauthorized, Name, "build", "", err).WithDetail("default credentials could not be loaded")
	}
	if opts.HTTPClient != nil {
		cfg.HTTPClient = opts.HTTPClient
	}
	if opts.MaxAttempts > 0 {
		cfg.RetryMaxAttempts = opts.MaxAttempts
	}
	return cfg, nil
}

func loadDefaultConfig(ctx context.Context, region string) (aws.Config, error) {
	return config.LoadDefaultConfig(ctx, config.WithRegion(region))
}

// tokenRetriever asks the API server for a fresh ServiceAccount token on each call.
type tokenRetriever struct {
	ctx     context.Context
	creds   provider.Credentials
	account string
}

func (t *tokenRetriever) GetIdentityToken() ([]byte, error) {
	ctx, cancel := context.WithTimeout(t.ctx, 30*time.Second)
	defer cancel()
	token, err := t.creds.ServiceAccountToken(ctx, t.account, []string{stsAudience})
	if err != nil {
		return nil, err
	}
	return []byte(token), nil
}

// Get implements provider.Provider. A version is read as a stage label when it
// is AWSCURRENT, AWSPREVIOUS, AWSPENDING or starts with "stage:", and as a
// version id otherwise.
func (p *Provider) Get(ctx context.Context, ref provider.Ref) (provider.Value, error) {
	if ref.Key == "" {
		return provider.Value{}, provider.NewError(provider.Invalid, Name, "get", "", nil).WithDetail("key is required")
	}
	input := &secretsmanager.GetSecretValueInput{SecretId: aws.String(ref.Key)}
	switch {
	case ref.Version == "":
	case wellKnownStages[ref.Version]:
		input.VersionStage = aws.String(ref.Version)
	case strings.HasPrefix(ref.Version, StagePrefix):
		input.VersionStage = aws.String(strings.TrimPrefix(ref.Version, StagePrefix))
	default:
		input.VersionId = aws.String(ref.Version)
	}
	out, err := p.sm.GetSecretValue(ctx, input)
	if err != nil {
		return provider.Value{}, mapError("get", ref.Key, err)
	}
	value := provider.Value{Version: aws.ToString(out.VersionId)}
	if out.SecretString != nil {
		value.Data = []byte(*out.SecretString)
	} else {
		value.Data = out.SecretBinary
	}
	return value, nil
}

// Describe implements provider.Provider. It reads metadata and version ids only.
func (p *Provider) Describe(ctx context.Context, key string) (provider.Metadata, error) {
	out, err := p.sm.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(key)})
	if err != nil {
		return provider.Metadata{}, mapError("describe", key, err)
	}
	meta := provider.Metadata{Key: key, CreatedAt: out.CreatedDate, UpdatedAt: out.LastChangedDate}
	versions := map[string]*provider.VersionInfo{}
	for id, stages := range out.VersionIdsToStages {
		versions[id] = &provider.VersionInfo{ID: id, Stages: sortedCopy(stages)}
	}
	pager := secretsmanager.NewListSecretVersionIdsPaginator(p.sm, &secretsmanager.ListSecretVersionIdsInput{SecretId: aws.String(key)})
	for pager.HasMorePages() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return provider.Metadata{}, mapError("describe", key, err)
		}
		for _, entry := range page.Versions {
			id := aws.ToString(entry.VersionId)
			info, ok := versions[id]
			if !ok {
				info = &provider.VersionInfo{ID: id, Stages: sortedCopy(entry.VersionStages)}
				versions[id] = info
			}
			info.CreatedAt = entry.CreatedDate
		}
	}
	for _, info := range versions {
		for _, stage := range info.Stages {
			if stage == currentStage {
				info.Current = true
				meta.CurrentVersion = info.ID
			}
		}
		meta.Versions = append(meta.Versions, *info)
	}
	sortVersions(meta.Versions)
	return meta, nil
}

// Put implements provider.Provider. It adds a version, or creates the secret
// when it does not exist yet.
func (p *Provider) Put(ctx context.Context, key string, data []byte) (string, error) {
	if key == "" {
		return "", provider.NewError(provider.Invalid, Name, "put", "", nil).WithDetail("key is required")
	}
	input := &secretsmanager.PutSecretValueInput{SecretId: aws.String(key)}
	if utf8.Valid(data) {
		input.SecretString = aws.String(string(data))
	} else {
		input.SecretBinary = data
	}
	out, err := p.sm.PutSecretValue(ctx, input)
	if err == nil {
		return aws.ToString(out.VersionId), nil
	}
	if provider.CategoryOf(mapError("put", key, err)) != provider.NotFound {
		return "", mapError("put", key, err)
	}
	create := &secretsmanager.CreateSecretInput{Name: aws.String(key), SecretString: input.SecretString, SecretBinary: input.SecretBinary}
	created, err := p.sm.CreateSecret(ctx, create)
	if err != nil {
		return "", mapError("put", key, err)
	}
	return aws.ToString(created.VersionId), nil
}

// Check implements provider.Checker. It confirms the credentials with STS.
func (p *Provider) Check(ctx context.Context) error {
	if _, err := p.sts.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{}); err != nil {
		return mapError("check", "", err)
	}
	return nil
}

// mapError turns an SDK error into a categorized error without its text.
func mapError(op, key string, err error) error {
	var providerErr *provider.Error
	if errors.As(err, &providerErr) {
		return err
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return provider.NewError(provider.Unavailable, Name, op, key, err).WithDetail("request timed out")
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		code := apiErr.ErrorCode()
		switch code {
		case "ResourceNotFoundException":
			return provider.NewError(provider.NotFound, Name, op, key, err)
		case "AccessDeniedException", "AccessDenied", "UnrecognizedClientException", "InvalidSignatureException",
			"ExpiredTokenException", "ExpiredToken", "InvalidClientTokenId", "InvalidIdentityToken",
			"IDPCommunicationError", "IDPRejectedClaim", "SignatureDoesNotMatch":
			return provider.NewError(provider.Unauthorized, Name, op, key, err).WithDetail(code)
		case "DecryptionFailure":
			return provider.NewError(provider.Unauthorized, Name, op, key, err).WithDetail("the KMS key could not decrypt the value")
		case "InvalidParameterException", "InvalidRequestException", "ValidationException", "MalformedPolicyDocumentException":
			return provider.NewError(provider.Invalid, Name, op, key, err).WithDetail(code)
		case "ThrottlingException", "InternalServiceError", "ServiceUnavailable":
			return provider.NewError(provider.Unavailable, Name, op, key, err).WithDetail(code)
		}
	}
	var respErr *awshttp.ResponseError
	if errors.As(err, &respErr) {
		return provider.NewError(provider.CategoryForStatus(respErr.HTTPStatusCode()), Name, op, key, err)
	}
	return provider.NewError(provider.Unavailable, Name, op, key, err)
}

func invalid(detail string) error {
	return provider.NewError(provider.Invalid, Name, "build", "", nil).WithDetail(detail)
}

func sortedCopy(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

// sortVersions orders by creation date, oldest first, then by id.
func sortVersions(versions []provider.VersionInfo) {
	sort.SliceStable(versions, func(i, j int) bool {
		a, b := versions[i].CreatedAt, versions[j].CreatedAt
		switch {
		case a != nil && b != nil && !a.Equal(*b):
			return a.Before(*b)
		case a == nil && b != nil:
			return true
		case a != nil && b == nil:
			return false
		}
		return versions[i].ID < versions[j].ID
	})
}
