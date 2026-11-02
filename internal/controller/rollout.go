package controller

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	"github.com/riseagain-digital/rotaseer/internal/workloads"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// consumer is a workload that reads the target Secret.
type consumer struct {
	kind   string
	object client.Object
}

// consumers lists Deployments, StatefulSets and DaemonSets in the namespace
// that read the Secret. Image pull Secrets do not count.
func (r *SyncedSecretReconciler) consumers(ctx context.Context, namespace, secretName string) ([]consumer, error) {
	var found []consumer
	reads := func(kind string, object client.Object, spec corev1.PodSpec) {
		workload := workloads.Extract(kind, namespace, object.GetName(), string(object.GetUID()), spec)
		for _, ref := range workload.SecretReferences {
			if ref.SecretName == secretName && ref.Mechanism != "image-pull" {
				found = append(found, consumer{kind: kind, object: object})
				return
			}
		}
	}
	var deployments appsv1.DeploymentList
	if err := r.Client.List(ctx, &deployments, client.InNamespace(namespace)); err != nil {
		return nil, err
	}
	for i := range deployments.Items {
		reads("Deployment", &deployments.Items[i], deployments.Items[i].Spec.Template.Spec)
	}
	var statefulSets appsv1.StatefulSetList
	if err := r.Client.List(ctx, &statefulSets, client.InNamespace(namespace)); err != nil {
		return nil, err
	}
	for i := range statefulSets.Items {
		reads("StatefulSet", &statefulSets.Items[i], statefulSets.Items[i].Spec.Template.Spec)
	}
	var daemonSets appsv1.DaemonSetList
	if err := r.Client.List(ctx, &daemonSets, client.InNamespace(namespace)); err != nil {
		return nil, err
	}
	for i := range daemonSets.Items {
		reads("DaemonSet", &daemonSets.Items[i], daemonSets.Items[i].Spec.Template.Spec)
	}
	return found, nil
}

// rollout restarts the consumers of a changed Secret by setting a pod template
// annotation, the same way kubectl rollout restart does. It returns the
// workloads it restarted and emits a warning for any it could not. done is
// false when a workload could not be listed or patched and a retry may help.
// at is the time of the change, so a retry sets the same annotation value.
func (r *SyncedSecretReconciler) rollout(ctx context.Context, synced *v1alpha1.SyncedSecret, secretName string, at time.Time) (restarted []string, done bool) {
	if !r.AllowRollout {
		r.event(synced, corev1.EventTypeWarning, EventRolloutDisabled, "Rollout",
			"rollout Auto is turned off in the controller, restart the consumers of Secret "+secretName+" by hand")
		return nil, true
	}
	found, err := r.consumers(ctx, synced.Namespace, secretName)
	if err != nil {
		r.event(synced, corev1.EventTypeWarning, EventRolloutFailed, "Rollout",
			"could not list workloads: "+string(apierrors.ReasonForError(err)))
		return nil, false
	}
	if len(found) == 0 {
		return nil, true
	}
	patch, _ := json.Marshal(map[string]any{"spec": map[string]any{"template": map[string]any{"metadata": map[string]any{
		"annotations": map[string]string{v1alpha1.RestartedAtAnnotation: at.UTC().Format(time.RFC3339)},
	}}}})
	var failed []string
	for _, c := range found {
		name := strings.ToLower(c.kind) + "/" + c.object.GetName()
		if err := r.Client.Patch(ctx, c.object, client.RawPatch(types.MergePatchType, patch)); err != nil {
			failed = append(failed, name)
			continue
		}
		restarted = append(restarted, name)
	}
	sort.Strings(restarted)
	sort.Strings(failed)
	if len(failed) > 0 {
		r.event(synced, corev1.EventTypeWarning, EventRolloutFailed, "Rollout", "could not restart "+strings.Join(failed, ", ")+", trying again")
		return restarted, false
	}
	return restarted, true
}
