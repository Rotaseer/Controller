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
}

func NewClients(kubeconfigPath string) (Clients, error) {
	var cfg *rest.Config
	var err error
	switch {
	case kubeconfigPath != "":
		cfg, err = clientcmd.BuildConfigFromFlags("", kubeconfigPath)
	case os.Getenv("KUBERNETES_SERVICE_HOST") != "":
		cfg, err = rest.InClusterConfig()
	default:
		cfg, err = clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
			&clientcmd.ClientConfigLoadingRules{},
			&clientcmd.ConfigOverrides{},
		).ClientConfig()
	}
	if err != nil {
		return Clients{}, fmt.Errorf("client configuration unavailable: %w", err)
	}
	if cfg == nil {
		return Clients{}, errors.New("client configuration unavailable")
	}
	cfg.Timeout = 10 * time.Second
	cfg.QPS = 20
	cfg.Burst = 40
	cfg.UserAgent = "credential-rotation-readiness-poc"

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
	return Clients{Kubernetes: kubeClient, Dynamic: dynamicClient, Discovery: discoveryClient}, nil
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
