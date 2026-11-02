package discovery

import (
	"errors"
	"fmt"
	"os"
	"time"

	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

type Clients struct {
	Kubernetes kubernetes.Interface
	Dynamic    dynamic.Interface
	Discovery  discovery.DiscoveryInterface
	// Watch has no request timeout, so long watch streams are not cut.
	Watch kubernetes.Interface
}

// RestConfig picks the cluster: the kubeconfig and context when given, the in-cluster
// config inside a pod, and the default kubeconfig otherwise.
func RestConfig(kubeconfigPath, kubeContext string) (*rest.Config, error) {
	if kubeconfigPath == "" && kubeContext == "" && os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
		return rest.InClusterConfig()
	}
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	if kubeconfigPath != "" {
		rules.ExplicitPath = kubeconfigPath
	}
	return clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{CurrentContext: kubeContext}).ClientConfig()
}

func NewClients(kubeconfigPath, kubeContext string) (Clients, error) {
	cfg, err := RestConfig(kubeconfigPath, kubeContext)
	if err != nil {
		return Clients{}, fmt.Errorf("client configuration unavailable: %w", err)
	}
	if cfg == nil {
		return Clients{}, errors.New("client configuration unavailable")
	}
	cfg.QPS = 20
	cfg.Burst = 40
	cfg.UserAgent = "rotaseer"
	watchClient, err := kubernetes.NewForConfig(rest.CopyConfig(cfg))
	if err != nil {
		return Clients{}, fmt.Errorf("kubernetes watch client unavailable: %w", err)
	}
	cfg.Timeout = 10 * time.Second

	kubeClient, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return Clients{}, fmt.Errorf("kubernetes client unavailable: %w", err)
	}
	dynamicClient, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return Clients{}, fmt.Errorf("custom resource client unavailable: %w", err)
	}
	discoveryClient, err := discovery.NewDiscoveryClientForConfig(cfg)
	if err != nil {
		return Clients{}, fmt.Errorf("api discovery client unavailable: %w", err)
	}
	return Clients{Kubernetes: kubeClient, Dynamic: dynamicClient, Discovery: discoveryClient, Watch: watchClient}, nil
}

type CollectionError struct {
	Resource  string
	Namespace string
	Category  string
	cause     error
}

func (e *CollectionError) Error() string {
	if e.Namespace == "" {
		return fmt.Sprintf("collection failed for %s: %s", e.Resource, e.Category)
	}
	return fmt.Sprintf("collection failed for %s: %s", e.Resource, e.Category)
}

func (e *CollectionError) Unwrap() error { return e.cause }

func ErrorCategory(err error) string {
	var collectionErr *CollectionError
	if errors.As(err, &collectionErr) {
		return collectionErr.Category
	}
	return "client_initialization_failed"
}
