// Package actions runs the changes people start from the dashboard. Every
// change runs as the signed in person through Kubernetes impersonation, so the
// cluster RBAC decides, and every change is checked with a server-side dry run
// before it is applied.
package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/Rotaseer/Controller/internal/auth"
)

const (
	// Sync asks the controller to sync a SyncedSecret now.
	Sync = "sync"
	// Restart rolls the pods of a Deployment, StatefulSet or DaemonSet, like kubectl rollout restart.
	Restart = "restart"
	// Apply creates or edits a SyncedSecret or a SecretSource from a manifest, with server-side apply.
	Apply = "apply"

	forceSyncAnnotation = "rotaseer.io/force-sync"
	restartAnnotation   = "kubectl.kubernetes.io/restartedAt"
	esoForceSync        = "force-sync"
)

var (
	syncedSecrets   = schema.GroupVersionResource{Group: "rotaseer.io", Version: "v1alpha1", Resource: "syncedsecrets"}
	secretSources   = schema.GroupVersionResource{Group: "rotaseer.io", Version: "v1alpha1", Resource: "secretsources"}
	externalSecrets = schema.GroupVersionResource{Group: "external-secrets.io", Version: "v1", Resource: "externalsecrets"}
	workloads       = map[string]schema.GroupVersionResource{
		"Deployment":  {Group: "apps", Version: "v1", Resource: "deployments"},
		"StatefulSet": {Group: "apps", Version: "v1", Resource: "statefulsets"},
		"DaemonSet":   {Group: "apps", Version: "v1", Resource: "daemonsets"},
	}
)

// Request is one action on one object.
type Request struct {
	Action    string `json:"action"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	// DryRun only checks the change. The dashboard always sends a dry run first.
	DryRun bool `json:"dryRun"`
	// Manifest is the YAML or JSON object for apply.
	Manifest string `json:"manifest,omitempty"`
	// ResourceVersion is what the dry run of an apply returned. The apply fails
	// with a conflict when the object changed since, so nobody overwrites a
	// change they did not see. "new" means the object did not exist.
	ResourceVersion string `json:"resourceVersion,omitempty"`
	// TakeOver forces the apply to take fields another field manager owns,
	// such as an earlier kubectl apply. Refused on objects a GitOps tool manages.
	TakeOver bool `json:"takeOver,omitempty"`
}

// Result says what happened. Outcome is applied, allowed (a dry run that would
// pass), unchanged (an apply that changes nothing), conflict, forbidden,
// not_found, invalid or failed.
type Result struct {
	Outcome string `json:"outcome"`
	DryRun  bool   `json:"dryRun"`
	// Change describes the change in words, for the confirm dialog.
	Change string `json:"change"`
	// Diff, Version and Managed are set for apply only.
	Diff            string `json:"diff,omitempty"`
	ResourceVersion string `json:"resourceVersion,omitempty"`
	// Managed names the GitOps tool that owns the object and would revert an edit.
	Managed string `json:"managed,omitempty"`
}

// ClientFactory returns a dynamic client that acts as the given person.
type ClientFactory func(auth.Identity) (dynamic.Interface, error)

// Runner runs actions inside the namespaces the server watches.
type Runner struct {
	clients    ClientFactory
	events     kubernetes.Interface
	namespaces map[string]bool
	audit      *slog.Logger
	now        func() time.Time
}

// NewRunner builds a Runner. base is the server's own config. events, which
// uses the server's own identity, writes one audit Event per applied change.
func NewRunner(base *rest.Config, events kubernetes.Interface, namespaces []string, audit *slog.Logger) *Runner {
	return newRunner(Impersonating(base), events, namespaces, audit)
}

func newRunner(clients ClientFactory, events kubernetes.Interface, namespaces []string, audit *slog.Logger) *Runner {
	allowed := map[string]bool{}
	for _, ns := range namespaces {
		allowed[ns] = true
	}
	return &Runner{clients: clients, events: events, namespaces: allowed, audit: audit, now: time.Now}
}

// Impersonating returns a factory whose clients act as the person, never as the server.
func Impersonating(base *rest.Config) ClientFactory {
	return func(id auth.Identity) (dynamic.Interface, error) {
		if id.User == "" {
			return nil, errors.New("no user to impersonate")
		}
		cfg := rest.CopyConfig(base)
		cfg.Impersonate = rest.ImpersonationConfig{UserName: id.User, Groups: id.Groups}
		return dynamic.NewForConfig(cfg)
	}
}

// Run checks and, unless it is a dry run, applies the request.
func (r *Runner) Run(ctx context.Context, id auth.Identity, req Request) Result {
	if req.Action == Apply {
		return r.apply(ctx, id, req)
	}
	target, patch, change, err := r.plan(req)
	if err != nil {
		r.log(id, req, "invalid")
		return Result{Outcome: "invalid", DryRun: req.DryRun, Change: err.Error()}
	}
	client, err := r.clients(id)
	if err != nil {
		r.log(id, req, "failed")
		return Result{Outcome: "failed", DryRun: req.DryRun, Change: change}
	}
	opts := metav1.PatchOptions{FieldManager: "rotaseer-dashboard"}
	if req.DryRun {
		opts.DryRun = []string{metav1.DryRunAll}
	}
	_, err = client.Resource(target).Namespace(req.Namespace).Patch(ctx, req.Name, types.MergePatchType, patch, opts)
	outcome := outcomeOf(err, req.DryRun)
	r.log(id, req, outcome)
	if outcome == "applied" {
		r.event(ctx, id, req, change)
	}
	return Result{Outcome: outcome, DryRun: req.DryRun, Change: change}
}

func (r *Runner) plan(req Request) (schema.GroupVersionResource, []byte, string, error) {
	if !r.namespaces[req.Namespace] {
		return schema.GroupVersionResource{}, nil, "", errors.New("the namespace is not one the server watches")
	}
	if len(validation.IsDNS1123Subdomain(req.Name)) > 0 {
		return schema.GroupVersionResource{}, nil, "", errors.New("the name is not a valid Kubernetes name")
	}
	stamp := r.now().UTC()
	switch req.Action {
	case Sync:
		gvr, annotation := syncedSecrets, forceSyncAnnotation
		switch req.Kind {
		case "SyncedSecret":
		case "ExternalSecret":
			gvr, annotation = externalSecrets, esoForceSync
		default:
			return schema.GroupVersionResource{}, nil, "", errors.New("sync works on a SyncedSecret or an ExternalSecret")
		}
		patch, _ := json.Marshal(map[string]interface{}{"metadata": map[string]interface{}{
			"annotations": map[string]string{annotation: strconv.FormatInt(stamp.Unix(), 10)},
		}})
		return gvr, patch, fmt.Sprintf("Sync %s %s/%s from its source now", req.Kind, req.Namespace, req.Name), nil
	case Restart:
		gvr, ok := workloads[req.Kind]
		if !ok {
			return schema.GroupVersionResource{}, nil, "", errors.New("restart works on a Deployment, StatefulSet or DaemonSet")
		}
		patch, _ := json.Marshal(map[string]interface{}{"spec": map[string]interface{}{"template": map[string]interface{}{
			"metadata": map[string]interface{}{"annotations": map[string]string{restartAnnotation: stamp.Format(time.RFC3339)}},
		}}})
		return gvr, patch, fmt.Sprintf("Restart the pods of %s %s/%s with a rolling update", req.Kind, req.Namespace, req.Name), nil
	}
	return schema.GroupVersionResource{}, nil, "", errors.New("unknown action")
}

func outcomeOf(err error, dryRun bool) string {
	switch {
	case err == nil && dryRun:
		return "allowed"
	case err == nil:
		return "applied"
	case apierrors.IsForbidden(err):
		return "forbidden"
	case apierrors.IsConflict(err), apierrors.IsAlreadyExists(err):
		return "conflict"
	case apierrors.IsNotFound(err):
		return "not_found"
	case apierrors.IsInvalid(err), apierrors.IsBadRequest(err):
		return "invalid"
	}
	return "failed"
}

func (r *Runner) log(id auth.Identity, req Request, outcome string) {
	r.audit.Info("dashboard action",
		"audit", true, "user", id.User, "groups", id.Groups,
		"action", req.Action, "kind", req.Kind, "namespace", req.Namespace, "name", req.Name,
		"dry_run", req.DryRun, "take_over", req.TakeOver, "outcome", outcome)
}

// event records the change on the object, so kubectl describe shows who did it.
func (r *Runner) event(ctx context.Context, id auth.Identity, req Request, change string) {
	if r.events == nil {
		return
	}
	apiVersion := map[string]string{
		"SyncedSecret": "rotaseer.io/v1alpha1", "SecretSource": "rotaseer.io/v1alpha1", "ExternalSecret": "external-secrets.io/v1",
	}[req.Kind]
	if apiVersion == "" {
		apiVersion = "apps/v1"
	}
	now := metav1.NewTime(r.now())
	_, err := r.events.CoreV1().Events(req.Namespace).Create(ctx, &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{GenerateName: req.Name + ".dashboard-", Namespace: req.Namespace},
		InvolvedObject: corev1.ObjectReference{Kind: req.Kind, APIVersion: apiVersion, Namespace: req.Namespace, Name: req.Name},
		Reason:         "DashboardAction",
		Message:        change + ", by " + id.User,
		Type:           corev1.EventTypeNormal,
		Source:         corev1.EventSource{Component: "rotaseer-server"},
		FirstTimestamp: now, LastTimestamp: now, Count: 1,
	}, metav1.CreateOptions{})
	if err != nil {
		r.audit.Warn("could not record the dashboard action event", "namespace", req.Namespace, "name", req.Name)
	}
}
