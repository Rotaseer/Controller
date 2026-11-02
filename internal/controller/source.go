package controller

import (
	"context"
	"time"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	"github.com/riseagain-digital/rotaseer/internal/provider"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	ctrl "sigs.k8s.io/controller-runtime/pkg/reconcile"
)

// SourceReconciler sets Ready on SecretSources or ClusterSecretSources. It
// builds the provider and runs its cheap check, and never reads a value.
type SourceReconciler struct {
	Client   client.Client
	Reader   client.Reader
	Tokens   client.SubResourceClientConstructor
	Registry *provider.Registry
	// Cluster selects ClusterSecretSources instead of SecretSources.
	Cluster       bool
	AuthNamespace string
	Interval      time.Duration
	Timeout       time.Duration
}

// Reconcile checks one source and schedules the next check.
func (r *SourceReconciler) Reconcile(ctx context.Context, request ctrl.Request) (ctrl.Result, error) {
	var (
		object     client.Object
		spec       v1alpha1.ProviderSpec
		conditions *[]metav1.Condition
		source     provider.Source
	)
	if r.Cluster {
		var src v1alpha1.ClusterSecretSource
		if err := r.Client.Get(ctx, request.NamespacedName, &src); err != nil {
			return ctrl.Result{}, client.IgnoreNotFound(err)
		}
		object, spec, conditions = &src, src.Spec.Provider, &src.Status.Conditions
		source = provider.Source{Kind: v1alpha1.ClusterSecretSourceKind, Name: src.Name, Namespace: r.AuthNamespace, Spec: spec}
	} else {
		var src v1alpha1.SecretSource
		if err := r.Client.Get(ctx, request.NamespacedName, &src); err != nil {
			return ctrl.Result{}, client.IgnoreNotFound(err)
		}
		object, spec, conditions = &src, src.Spec.Provider, &src.Status.Conditions
		source = provider.Source{Kind: v1alpha1.SecretSourceKind, Name: src.Name, Namespace: src.Namespace, Spec: spec}
	}
	if !object.GetDeletionTimestamp().IsZero() {
		return ctrl.Result{}, nil
	}

	checkCtx := ctx
	if r.Timeout > 0 {
		var cancel context.CancelFunc
		checkCtx, cancel = context.WithTimeout(ctx, r.Timeout)
		defer cancel()
	}
	condition := metav1.Condition{Type: v1alpha1.ConditionReady, ObservedGeneration: object.GetGeneration()}
	creds := provider.NewClusterCredentials(r.Reader, r.Tokens, source.Namespace)
	built, err := r.Registry.Build(checkCtx, source, creds)
	if err == nil {
		if checker, ok := built.(provider.Checker); ok {
			err = checker.Check(checkCtx)
			condition.Reason, condition.Message = ReasonReachable, "the provider answered the check"
		} else {
			condition.Reason, condition.Message = ReasonConfigured, "the provider was built, it has no reachability check"
		}
	}
	if err != nil {
		condition.Status, condition.Reason, condition.Message = metav1.ConditionFalse, reasonFor(err), provider.SafeMessage(err)
	} else {
		condition.Status = metav1.ConditionTrue
	}

	if meta.SetStatusCondition(conditions, condition) {
		if err := r.Client.Status().Update(ctx, object); err != nil {
			if apierrors.IsConflict(err) {
				return ctrl.Result{RequeueAfter: time.Second}, nil
			}
			return ctrl.Result{}, err
		}
	}
	if condition.Status != metav1.ConditionTrue && r.Interval > errorRetry {
		return ctrl.Result{RequeueAfter: errorRetry}, nil
	}
	return ctrl.Result{RequeueAfter: r.Interval}, nil
}
