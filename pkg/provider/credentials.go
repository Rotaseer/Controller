package provider

import (
	"context"

	authenticationv1 "k8s.io/api/authentication/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Credentials gives a factory the auth material for one source. Every lookup
// stays in the namespace the resolver was built for.
type Credentials interface {
	// SecretKey returns one key of a Secret.
	SecretKey(ctx context.Context, name, key string) ([]byte, error)
	// ServiceAccountToken returns a short lived token for a ServiceAccount.
	ServiceAccountToken(ctx context.Context, serviceAccount string, audiences []string) (string, error)
	// ServiceAccountAnnotations returns the annotations of a ServiceAccount, for
	// example the IAM role a provider should assume.
	ServiceAccountAnnotations(ctx context.Context, serviceAccount string) (map[string]string, error)
}

// tokenLifetime is the shortest lifetime the API server accepts.
const tokenLifetime int64 = 600

// ClusterCredentials reads auth material through the Kubernetes API.
type ClusterCredentials struct {
	// Reader must not be a cached client, so that Secrets are read with get only.
	Reader client.Reader
	// Tokens creates ServiceAccount tokens.
	Tokens client.SubResourceClientConstructor
	// Namespace is where every lookup happens.
	Namespace string
}

// NewClusterCredentials returns a resolver bound to one namespace.
func NewClusterCredentials(reader client.Reader, tokens client.SubResourceClientConstructor, namespace string) *ClusterCredentials {
	return &ClusterCredentials{Reader: reader, Tokens: tokens, Namespace: namespace}
}

// SecretKey implements Credentials.
func (c *ClusterCredentials) SecretKey(ctx context.Context, name, key string) ([]byte, error) {
	var secret corev1.Secret
	if err := c.Reader.Get(ctx, client.ObjectKey{Namespace: c.Namespace, Name: name}, &secret); err != nil {
		return nil, kubeError("read auth secret", c.Namespace+"/"+name, err)
	}
	value, ok := secret.Data[key]
	if !ok || len(value) == 0 {
		return nil, NewError(NotFound, "kubernetes", "read auth secret", c.Namespace+"/"+name, nil).WithDetail("key " + key + " is missing or empty")
	}
	return value, nil
}

// ServiceAccountToken implements Credentials.
func (c *ClusterCredentials) ServiceAccountToken(ctx context.Context, serviceAccount string, audiences []string) (string, error) {
	if c.Tokens == nil {
		return "", NewError(Invalid, "kubernetes", "create token", c.Namespace+"/"+serviceAccount, nil).WithDetail("token requests are not configured")
	}
	account := &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Namespace: c.Namespace, Name: serviceAccount}}
	lifetime := tokenLifetime
	request := &authenticationv1.TokenRequest{Spec: authenticationv1.TokenRequestSpec{Audiences: audiences, ExpirationSeconds: &lifetime}}
	if err := c.Tokens.SubResource("token").Create(ctx, account, request); err != nil {
		return "", kubeError("create token", c.Namespace+"/"+serviceAccount, err)
	}
	if request.Status.Token == "" {
		return "", NewError(Unavailable, "kubernetes", "create token", c.Namespace+"/"+serviceAccount, nil).WithDetail("empty token")
	}
	return request.Status.Token, nil
}

// ServiceAccountAnnotations implements Credentials.
func (c *ClusterCredentials) ServiceAccountAnnotations(ctx context.Context, serviceAccount string) (map[string]string, error) {
	var account corev1.ServiceAccount
	if err := c.Reader.Get(ctx, client.ObjectKey{Namespace: c.Namespace, Name: serviceAccount}, &account); err != nil {
		return nil, kubeError("read service account", c.Namespace+"/"+serviceAccount, err)
	}
	return account.Annotations, nil
}

func kubeError(op, key string, err error) error {
	switch {
	case apierrors.IsNotFound(err):
		return NewError(NotFound, "kubernetes", op, key, err)
	case apierrors.IsForbidden(err), apierrors.IsUnauthorized(err):
		return NewError(Unauthorized, "kubernetes", op, key, err)
	default:
		return NewError(Unavailable, "kubernetes", op, key, err)
	}
}

// StaticCredentials is a Credentials for tests and for the CLI, backed by maps.
type StaticCredentials struct {
	// Secrets maps a Secret name to its keys.
	Secrets map[string]map[string][]byte
	// Tokens maps a ServiceAccount name to a token.
	Tokens map[string]string
	// Annotations maps a ServiceAccount name to its annotations.
	Annotations map[string]map[string]string
}

// SecretKey implements Credentials.
func (s StaticCredentials) SecretKey(_ context.Context, name, key string) ([]byte, error) {
	value, ok := s.Secrets[name][key]
	if !ok {
		return nil, NewError(NotFound, "static", "read auth secret", name, nil).WithDetail("key " + key + " is missing")
	}
	return value, nil
}

// ServiceAccountToken implements Credentials.
func (s StaticCredentials) ServiceAccountToken(_ context.Context, serviceAccount string, _ []string) (string, error) {
	token, ok := s.Tokens[serviceAccount]
	if !ok {
		return "", NewError(NotFound, "static", "create token", serviceAccount, nil)
	}
	return token, nil
}

// ServiceAccountAnnotations implements Credentials.
func (s StaticCredentials) ServiceAccountAnnotations(_ context.Context, serviceAccount string) (map[string]string, error) {
	annotations, ok := s.Annotations[serviceAccount]
	if !ok {
		return nil, NewError(NotFound, "static", "read service account", serviceAccount, nil)
	}
	return annotations, nil
}
