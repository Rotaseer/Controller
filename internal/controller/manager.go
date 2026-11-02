package controller

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/go-logr/logr"
	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	"github.com/riseagain-digital/rotaseer/internal/discovery"
	"github.com/riseagain-digital/rotaseer/internal/provider"
	"github.com/riseagain-digital/rotaseer/internal/provider/providers"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	ctrllog "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

// sourceIndex indexes SyncedSecrets by the source they read.
const sourceIndex = "rotaseer.io/source"

// SourceIndexValue is the index value for a sourceRef.
func SourceIndexValue(kind, namespace, name string) string {
	if kind == v1alpha1.ClusterSecretSourceKind {
		return kind + "/" + name
	}
	return kind + "/" + namespace + "/" + name
}

func indexBySource(object client.Object) []string {
	synced, ok := object.(*v1alpha1.SyncedSecret)
	if !ok {
		return nil
	}
	return []string{SourceIndexValue(synced.Spec.SourceRef.Kind, synced.Namespace, synced.Spec.SourceRef.Name)}
}

// NewScheme returns a scheme with the core types and the Rotaseer types.
func NewScheme() (*runtime.Scheme, error) {
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		return nil, err
	}
	if err := v1alpha1.AddToScheme(scheme); err != nil {
		return nil, err
	}
	return scheme, nil
}

// uncached lists the types read without an informer. Secrets are only read
// with get, so the controller never needs list or watch on them.
func uncached() []client.Object {
	return []client.Object{&corev1.Secret{}, &corev1.ServiceAccount{}, &appsv1.Deployment{}, &appsv1.StatefulSet{}, &appsv1.DaemonSet{}}
}

// syncTriggers starts a sync on a spec change or a new force-sync value.
// Status writes change neither, so they do not loop.
var syncTriggers = predicate.Or(
	predicate.GenerationChangedPredicate{},
	predicate.Funcs{UpdateFunc: func(e event.UpdateEvent) bool {
		return e.ObjectOld.GetAnnotations()[v1alpha1.ForceSyncAnnotation] != e.ObjectNew.GetAnnotations()[v1alpha1.ForceSyncAnnotation]
	}},
)

// Setup registers the reconcilers with a manager.
func Setup(ctx context.Context, mgr manager.Manager, opts Options, registry *provider.Registry) error {
	if err := mgr.GetFieldIndexer().IndexField(ctx, &v1alpha1.SyncedSecret{}, sourceIndex, indexBySource); err != nil {
		return fmt.Errorf("index SyncedSecrets: %w", err)
	}
	kube := mgr.GetClient()
	synced := &SyncedSecretReconciler{
		Client:        kube,
		Reader:        mgr.GetAPIReader(),
		Tokens:        kube,
		Registry:      registry,
		Recorder:      mgr.GetEventRecorder("rotaseer-controller"),
		AuthNamespace: opts.AuthNamespace,
		AllowRollout:  opts.AllowRollout,
		SyncTimeout:   opts.SyncTimeout,
	}
	dependents := func(kind string) handler.EventHandler {
		return handler.EnqueueRequestsFromMapFunc(func(ctx context.Context, object client.Object) []reconcile.Request {
			var list v1alpha1.SyncedSecretList
			value := SourceIndexValue(kind, object.GetNamespace(), object.GetName())
			if err := kube.List(ctx, &list, client.MatchingFields{sourceIndex: value}); err != nil {
				return nil
			}
			requests := make([]reconcile.Request, 0, len(list.Items))
			for _, item := range list.Items {
				requests = append(requests, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&item)})
			}
			return requests
		})
	}
	err := builder.ControllerManagedBy(mgr).
		Named("syncedsecret").
		For(&v1alpha1.SyncedSecret{}, builder.WithPredicates(syncTriggers)).
		Watches(&v1alpha1.SecretSource{}, dependents(v1alpha1.SecretSourceKind), builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(&v1alpha1.ClusterSecretSource{}, dependents(v1alpha1.ClusterSecretSourceKind), builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Complete(synced)
	if err != nil {
		return fmt.Errorf("set up the SyncedSecret controller: %w", err)
	}
	for _, cluster := range []bool{false, true} {
		var object client.Object = &v1alpha1.SecretSource{}
		name := "secretsource"
		if cluster {
			object, name = &v1alpha1.ClusterSecretSource{}, "clustersecretsource"
		}
		err := builder.ControllerManagedBy(mgr).
			Named(name).
			For(object, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
			Complete(&SourceReconciler{
				Client: kube, Reader: mgr.GetAPIReader(), Tokens: kube, Registry: registry,
				Cluster: cluster, AuthNamespace: opts.AuthNamespace,
				Interval: opts.SourceCheckInterval, Timeout: opts.SyncTimeout,
			})
		if err != nil {
			return fmt.Errorf("set up the %s controller: %w", name, err)
		}
	}
	return nil
}

// Run starts the controller and blocks until ctx is done.
func Run(ctx context.Context, opts Options, logger *slog.Logger) error {
	log := logr.FromSlogHandler(logger.Handler())
	ctrllog.SetLogger(log)
	klog.SetLogger(log)

	restConfig, err := discovery.RestConfig(opts.Kubeconfig, opts.Context)
	if err != nil {
		return fmt.Errorf("client configuration unavailable: %w", err)
	}
	restConfig.UserAgent = "rotaseer-controller"
	scheme, err := NewScheme()
	if err != nil {
		return err
	}
	namespaces := make(map[string]cache.Config, len(opts.Namespaces))
	for _, namespace := range opts.Namespaces {
		namespaces[namespace] = cache.Config{}
	}
	mgr, err := manager.New(restConfig, manager.Options{
		Scheme:                        scheme,
		Logger:                        log,
		Cache:                         cache.Options{DefaultNamespaces: namespaces},
		Client:                        client.Options{Cache: &client.CacheOptions{DisableFor: uncached()}},
		Metrics:                       metricsserver.Options{BindAddress: opts.MetricsAddress},
		HealthProbeBindAddress:        opts.HealthAddress,
		LeaderElection:                opts.LeaderElection,
		LeaderElectionID:              "rotaseer-controller",
		LeaderElectionNamespace:       opts.LeaderElectionNS,
		LeaderElectionReleaseOnCancel: true,
	})
	if err != nil {
		return fmt.Errorf("create the manager: %w", err)
	}
	if opts.HealthAddress != "0" {
		if err := mgr.AddHealthzCheck("ping", healthz.Ping); err != nil {
			return err
		}
		if err := mgr.AddReadyzCheck("ping", healthz.Ping); err != nil {
			return err
		}
	}
	if err := Setup(ctx, mgr, opts, providers.New(providers.Options{AllowHTTPVault: opts.AllowHTTPVault, VaultAudience: opts.VaultAudience})); err != nil {
		return err
	}
	logger.Info("controller starting", "namespace_count", len(opts.Namespaces), "allow_rollout", opts.AllowRollout)
	return mgr.Start(ctx)
}
