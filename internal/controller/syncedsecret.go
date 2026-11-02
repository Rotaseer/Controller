package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	"github.com/riseagain-digital/rotaseer/internal/provider"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	ctrl "sigs.k8s.io/controller-runtime/pkg/reconcile"
)

// Condition reasons. They are safe to show.
const (
	ReasonSynced         = "Synced"
	ReasonInvalidSpec    = "InvalidSpec"
	ReasonSourceNotFound = "SourceNotFound"
	ReasonTargetNotOwned = "TargetNotOwned"
	ReasonWriteFailed    = "WriteFailed"
	ReasonReachable      = "Reachable"
	ReasonConfigured     = "Configured"

	EventSynced          = "Synced"
	EventSyncFailed      = "SyncFailed"
	EventRolloutDisabled = "RolloutDisabled"
	EventRolloutFailed   = "RolloutFailed"
)

// errorRetry caps the wait before a failed sync is tried again.
const errorRetry = 30 * time.Second

// Recorder emits Kubernetes events. events.EventRecorder satisfies it.
type Recorder interface {
	Eventf(regarding runtime.Object, related runtime.Object, eventtype, reason, action, note string, args ...interface{})
}

// SyncedSecretReconciler keeps managed Secrets in sync with remote values.
type SyncedSecretReconciler struct {
	// Client must not cache Secrets or workloads, so the controller needs only
	// get on Secrets and list on workloads.
	Client client.Client
	// Reader is an uncached reader for auth Secrets and ServiceAccounts.
	Reader client.Reader
	// Tokens creates ServiceAccount tokens for workload identity auth.
	Tokens   client.SubResourceClientConstructor
	Registry *provider.Registry
	Recorder Recorder
	// AuthNamespace holds the auth Secrets of ClusterSecretSources.
	AuthNamespace string
	AllowRollout  bool
	SyncTimeout   time.Duration
	Now           func() time.Time

	mu sync.Mutex
	// memory holds what the last successful sync saw. It never holds values.
	memory map[types.NamespacedName]syncMemory
}

type syncMemory struct {
	secretResourceVersion string
	sourceUID             types.UID
	sourceGeneration      int64
}

func (r *SyncedSecretReconciler) now() time.Time {
	if r.Now != nil {
		return r.Now().UTC()
	}
	return time.Now().UTC()
}

func (r *SyncedSecretReconciler) remembered(key types.NamespacedName) (syncMemory, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	value, ok := r.memory[key]
	return value, ok
}

func (r *SyncedSecretReconciler) remember(key types.NamespacedName, value *syncMemory) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.memory == nil {
		r.memory = map[types.NamespacedName]syncMemory{}
	}
	if value == nil {
		delete(r.memory, key)
		return
	}
	r.memory[key] = *value
}

// resolvedSource is a source object and what a factory needs to build it.
type resolvedSource struct {
	object     client.Object
	source     provider.Source
	generation int64
}

func (r *SyncedSecretReconciler) resolveSource(ctx context.Context, synced *v1alpha1.SyncedSecret) (*resolvedSource, error) {
	ref := synced.Spec.SourceRef
	switch ref.Kind {
	case v1alpha1.SecretSourceKind:
		var src v1alpha1.SecretSource
		if err := r.Client.Get(ctx, client.ObjectKey{Namespace: synced.Namespace, Name: ref.Name}, &src); err != nil {
			return nil, err
		}
		return &resolvedSource{object: &src, generation: src.Generation, source: provider.Source{
			Kind: ref.Kind, Name: src.Name, Namespace: src.Namespace, Spec: *src.Spec.Provider.DeepCopy(),
		}}, nil
	case v1alpha1.ClusterSecretSourceKind:
		var src v1alpha1.ClusterSecretSource
		if err := r.Client.Get(ctx, client.ObjectKey{Name: ref.Name}, &src); err != nil {
			return nil, err
		}
		return &resolvedSource{object: &src, generation: src.Generation, source: provider.Source{
			Kind: ref.Kind, Name: src.Name, Namespace: r.AuthNamespace, Spec: *src.Spec.Provider.DeepCopy(),
		}}, nil
	}
	return nil, fmt.Errorf("unknown source kind")
}

// Reconcile runs one sync when it is due and schedules the next one.
func (r *SyncedSecretReconciler) Reconcile(ctx context.Context, request ctrl.Request) (ctrl.Result, error) {
	var synced v1alpha1.SyncedSecret
	if err := r.Client.Get(ctx, request.NamespacedName, &synced); err != nil {
		if apierrors.IsNotFound(err) {
			r.remember(request.NamespacedName, nil)
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}
	if !synced.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}
	now := r.now()
	interval := synced.Spec.RefreshIntervalOrDefault()
	force := synced.Annotations[v1alpha1.ForceSyncAnnotation]

	if err := synced.Spec.Validate(); err != nil {
		// The message comes from Validate, which only names fields.
		return r.fail(ctx, &synced, now, force, ReasonInvalidSpec, err.Error(), 0)
	}

	resolved, err := r.resolveSource(ctx, &synced)
	if err != nil {
		if apierrors.IsNotFound(err) {
			msg := fmt.Sprintf("%s %s not found", synced.Spec.SourceRef.Kind, synced.Spec.SourceRef.Name)
			return r.fail(ctx, &synced, now, force, ReasonSourceNotFound, msg, interval)
		}
		return ctrl.Result{}, err
	}

	targetName := synced.TargetName()
	var existing corev1.Secret
	found := true
	if err := r.Client.Get(ctx, client.ObjectKey{Namespace: synced.Namespace, Name: targetName}, &existing); err != nil {
		if !apierrors.IsNotFound(err) {
			return ctrl.Result{}, fmt.Errorf("read secret %s: %s", targetName, apierrors.ReasonForError(err))
		}
		found = false
	}
	if found && !ownedBy(&existing, &synced) {
		msg := fmt.Sprintf("Secret %s exists and is not managed by this SyncedSecret", targetName)
		return r.fail(ctx, &synced, now, force, ReasonTargetNotOwned, msg, interval)
	}

	if wait, due := r.due(&synced, resolved, found, &existing, force, now, interval); !due {
		return ctrl.Result{RequeueAfter: wait}, nil
	}

	creds := provider.NewClusterCredentials(r.Reader, r.Tokens, resolved.source.Namespace)
	syncCtx := ctx
	if r.SyncTimeout > 0 {
		var cancel context.CancelFunc
		syncCtx, cancel = context.WithTimeout(ctx, r.SyncTimeout)
		defer cancel()
	}
	p, err := r.Registry.Build(syncCtx, resolved.source, creds)
	if err != nil {
		return r.fail(ctx, &synced, now, force, reasonFor(err), provider.SafeMessage(err), interval)
	}
	data, versions, err := fetchAll(syncCtx, p, &synced)
	if err != nil {
		return r.fail(ctx, &synced, now, force, reasonFor(err), provider.SafeMessage(err), interval)
	}

	versionsJSON := encodeVersions(versions)
	changed := !found || !sameData(existing.Data, data)
	var written *corev1.Secret
	if !found {
		written = &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name:      targetName,
				Namespace: synced.Namespace,
				Labels:    map[string]string{v1alpha1.ManagedByLabel: v1alpha1.ManagedByValue},
				Annotations: map[string]string{
					v1alpha1.SyncedVersionsAnnotation: versionsJSON,
					v1alpha1.PendingChangeAnnotation:  v1alpha1.PendingCreated,
				},
				OwnerReferences: []metav1.OwnerReference{{
					APIVersion: v1alpha1.GroupVersion.String(),
					Kind:       v1alpha1.SyncedSecretKind,
					Name:       synced.Name,
					UID:        synced.UID,
					Controller: ptr.To(true),
				}},
			},
			Type: corev1.SecretTypeOpaque,
			Data: data,
		}
		if err := r.Client.Create(ctx, written); err != nil {
			return r.fail(ctx, &synced, now, force, ReasonWriteFailed, "create Secret "+targetName+": "+string(apierrors.ReasonForError(err)), interval)
		}
	} else {
		written = existing.DeepCopy()
		if written.Labels == nil {
			written.Labels = map[string]string{}
		}
		if written.Annotations == nil {
			written.Annotations = map[string]string{}
		}
		metaChanged := written.Labels[v1alpha1.ManagedByLabel] != v1alpha1.ManagedByValue ||
			written.Annotations[v1alpha1.SyncedVersionsAnnotation] != versionsJSON
		if changed || metaChanged {
			written.Labels[v1alpha1.ManagedByLabel] = v1alpha1.ManagedByValue
			written.Annotations[v1alpha1.SyncedVersionsAnnotation] = versionsJSON
			// A retry without new data keeps the time, so it sets the same
			// restarted-at and restarts nothing twice.
			if changed {
				written.Annotations[v1alpha1.PendingChangeAnnotation] = now.Format(time.RFC3339)
			}
			written.Data = data
			written.StringData = nil
			if err := r.Client.Update(ctx, written); err != nil {
				return r.fail(ctx, &synced, now, force, ReasonWriteFailed, "update Secret "+targetName+": "+string(apierrors.ReasonForError(err)), interval)
			}
		}
	}
	// pending is a change that this pass or an earlier one wrote and did not
	// finish. It survives a failed status write or rollout because it lives on
	// the Secret.
	pending := written.Annotations[v1alpha1.PendingChangeAnnotation]

	previous := append([]v1alpha1.SyncedVersion(nil), synced.Status.SyncedVersions...)
	synced.Status.SyncedVersions = mergeVersions(previous, versions, changed || pending != "", now)
	synced.Status.LastSyncTime = &metav1.Time{Time: now}
	synced.Status.ObservedGeneration = synced.Generation
	synced.Status.LastForceSync = force
	if changed || pending != "" {
		synced.Status.LastChangeTime = &metav1.Time{Time: now}
	}
	meta.SetStatusCondition(&synced.Status.Conditions, metav1.Condition{
		Type:               v1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             ReasonSynced,
		Message:            fmt.Sprintf("Secret %s has %d keys from %s %s", targetName, len(data), synced.Spec.SourceRef.Kind, synced.Spec.SourceRef.Name),
		ObservedGeneration: synced.Generation,
	})
	if err := r.Client.Status().Update(ctx, &synced); err != nil {
		r.remember(request.NamespacedName, nil)
		return ctrl.Result{}, err
	}

	if pending != "" {
		note := "Secret " + targetName + " updated, versions " + describeVersions(versions)
		done := true
		if pending == v1alpha1.PendingCreated {
			// A new Secret needs no restart: pods waiting for it start on their own.
			note = "Secret " + targetName + " created, versions " + describeVersions(versions)
		} else if synced.Spec.StrategyOrDefault() == v1alpha1.RolloutAuto {
			at, err := time.Parse(time.RFC3339, pending)
			if err != nil {
				at = now
			}
			var restarted []string
			restarted, done = r.rollout(ctx, &synced, targetName, at)
			if len(restarted) > 0 {
				note += ", restarted " + strings.Join(restarted, ", ")
			}
		}
		if !done {
			// Keep the marker and try the rollout again soon.
			r.remember(request.NamespacedName, nil)
			return ctrl.Result{RequeueAfter: errorRetry}, nil
		}
		r.event(&synced, corev1.EventTypeNormal, EventSynced, "Sync", note)
		cleared := written.DeepCopy()
		delete(cleared.Annotations, v1alpha1.PendingChangeAnnotation)
		if err := r.Client.Update(ctx, cleared); err != nil {
			r.remember(request.NamespacedName, nil)
			return ctrl.Result{}, fmt.Errorf("clear pending change on secret %s: %s", targetName, apierrors.ReasonForError(err))
		}
		written = cleared
	}
	r.remember(request.NamespacedName, &syncMemory{
		secretResourceVersion: written.ResourceVersion,
		sourceUID:             resolved.object.GetUID(),
		sourceGeneration:      resolved.generation,
	})
	return ctrl.Result{RequeueAfter: interval}, nil
}

// due says if a sync must run now, and how long to wait when it need not.
func (r *SyncedSecretReconciler) due(synced *v1alpha1.SyncedSecret, resolved *resolvedSource, found bool, existing *corev1.Secret, force string, now time.Time, interval time.Duration) (time.Duration, bool) {
	status := synced.Status
	if !found || status.LastSyncTime == nil || status.ObservedGeneration != synced.Generation {
		return 0, true
	}
	if existing.Annotations[v1alpha1.PendingChangeAnnotation] != "" {
		return 0, true
	}
	if force != "" && force != status.LastForceSync {
		return 0, true
	}
	if !meta.IsStatusConditionTrue(status.Conditions, v1alpha1.ConditionReady) {
		return 0, true
	}
	memory, ok := r.remembered(types.NamespacedName{Namespace: synced.Namespace, Name: synced.Name})
	if !ok || memory.secretResourceVersion != existing.ResourceVersion ||
		memory.sourceUID != resolved.object.GetUID() || memory.sourceGeneration != resolved.generation {
		return 0, true
	}
	next := status.LastSyncTime.Add(interval)
	if !now.Before(next) {
		return 0, true
	}
	return next.Sub(now), false
}

// fail records a failed sync without any value in the message.
func (r *SyncedSecretReconciler) fail(ctx context.Context, synced *v1alpha1.SyncedSecret, now time.Time, force, reason, message string, retry time.Duration) (ctrl.Result, error) {
	r.remember(types.NamespacedName{Namespace: synced.Namespace, Name: synced.Name}, nil)
	before := meta.FindStatusCondition(synced.Status.Conditions, v1alpha1.ConditionReady)
	repeated := before != nil && before.Status == metav1.ConditionFalse && before.Reason == reason && before.Message == message
	synced.Status.ObservedGeneration = synced.Generation
	synced.Status.LastForceSync = force
	meta.SetStatusCondition(&synced.Status.Conditions, metav1.Condition{
		Type:               v1alpha1.ConditionReady,
		Status:             metav1.ConditionFalse,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: synced.Generation,
	})
	if err := r.Client.Status().Update(ctx, synced); err != nil {
		return ctrl.Result{}, err
	}
	if !repeated {
		r.event(synced, corev1.EventTypeWarning, EventSyncFailed, "Sync", message)
	}
	if retry <= 0 {
		return ctrl.Result{}, nil
	}
	if retry > errorRetry {
		retry = errorRetry
	}
	return ctrl.Result{RequeueAfter: retry}, nil
}

func (r *SyncedSecretReconciler) event(object runtime.Object, eventType, reason, action, note string) {
	if r.Recorder != nil {
		r.Recorder.Eventf(object, nil, eventType, reason, action, "%s", note)
	}
}

func reasonFor(err error) string {
	switch provider.CategoryOf(err) {
	case provider.NotFound:
		return "RemoteNotFound"
	case provider.Unauthorized:
		return "Unauthorized"
	case provider.Invalid:
		return "InvalidConfig"
	default:
		return "ProviderUnavailable"
	}
}

// remoteVersion is the provider version of one remote key.
type remoteVersion struct {
	Key     string
	Version string
}

// fetchAll reads every ref once. dataFrom is applied first, so data entries win.
func fetchAll(ctx context.Context, p provider.Provider, synced *v1alpha1.SyncedSecret) (map[string][]byte, []remoteVersion, error) {
	type cacheKey struct{ key, version string }
	cache := map[cacheKey]provider.Value{}
	seen := map[remoteVersion]bool{}
	var versions []remoteVersion
	get := func(key, version string) (provider.Value, error) {
		ck := cacheKey{key, version}
		if value, ok := cache[ck]; ok {
			return value, nil
		}
		value, err := p.Get(ctx, provider.Ref{Key: key, Version: version})
		if err != nil {
			return provider.Value{}, err
		}
		cache[ck] = value
		rv := remoteVersion{Key: key, Version: value.Version}
		if !seen[rv] {
			seen[rv] = true
			versions = append(versions, rv)
		}
		return value, nil
	}

	data := map[string][]byte{}
	for _, entry := range synced.Spec.DataFrom {
		value, err := get(entry.Key, "")
		if err != nil {
			return nil, nil, err
		}
		fields, err := provider.SplitJSON(value.Data)
		if err != nil {
			return nil, nil, provider.NewError(provider.Invalid, "", "dataFrom", entry.Key, err).WithDetail("value is not a JSON object")
		}
		for name, field := range fields {
			if !validSecretKey(name) {
				return nil, nil, provider.NewError(provider.Invalid, "", "dataFrom", entry.Key, nil).WithDetail("a field name is not a valid Secret key")
			}
			data[name] = field
		}
	}
	for _, entry := range synced.Spec.Data {
		value, err := get(entry.RemoteRef.Key, entry.RemoteRef.Version)
		if err != nil {
			return nil, nil, err
		}
		if entry.RemoteRef.Property == "" {
			data[entry.SecretKey] = append([]byte(nil), value.Data...)
			continue
		}
		field, err := provider.ExtractProperty(value.Data, entry.RemoteRef.Property)
		if err != nil {
			return nil, nil, provider.NewError(provider.Invalid, "", "property", entry.RemoteRef.Key, err).WithDetail("property " + entry.RemoteRef.Property + " not found")
		}
		data[entry.SecretKey] = field
	}
	sort.Slice(versions, func(i, j int) bool {
		if versions[i].Key != versions[j].Key {
			return versions[i].Key < versions[j].Key
		}
		return versions[i].Version < versions[j].Version
	})
	return data, versions, nil
}

func validSecretKey(name string) bool {
	if name == "" || len(name) > 253 {
		return false
	}
	for _, c := range name {
		if !(c == '-' || c == '_' || c == '.' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
			return false
		}
	}
	return true
}

func sameData(left, right map[string][]byte) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		other, ok := right[key]
		if !ok || !bytes.Equal(value, other) {
			return false
		}
	}
	return true
}

// encodeVersions writes key to version id as JSON. Pinned versions of the same
// key are joined with commas.
func encodeVersions(versions []remoteVersion) string {
	out := map[string]string{}
	for _, v := range versions {
		if current, ok := out[v.Key]; ok && current != v.Version {
			out[v.Key] = current + "," + v.Version
			continue
		}
		out[v.Key] = v.Version
	}
	raw, _ := json.Marshal(out)
	return string(raw)
}

func describeVersions(versions []remoteVersion) string {
	parts := make([]string, 0, len(versions))
	for _, v := range versions {
		version := v.Version
		if version == "" {
			version = "unversioned"
		}
		parts = append(parts, v.Key+"="+version)
	}
	return strings.Join(parts, ", ")
}

// mergeVersions keeps the old syncedAt for a version that did not change.
func mergeVersions(previous []v1alpha1.SyncedVersion, versions []remoteVersion, changed bool, now time.Time) []v1alpha1.SyncedVersion {
	out := make([]v1alpha1.SyncedVersion, 0, len(versions))
	for _, v := range versions {
		entry := v1alpha1.SyncedVersion{Key: v.Key, Version: v.Version, SyncedAt: metav1.Time{Time: now}}
		for _, old := range previous {
			if old.Key == v.Key && old.Version == v.Version && (v.Version != "" || !changed) {
				entry.SyncedAt = old.SyncedAt
			}
		}
		out = append(out, entry)
	}
	return out
}

func ownedBy(secret *corev1.Secret, synced *v1alpha1.SyncedSecret) bool {
	if secret.Labels[v1alpha1.ManagedByLabel] != v1alpha1.ManagedByValue {
		return false
	}
	for _, owner := range secret.OwnerReferences {
		if owner.Kind == v1alpha1.SyncedSecretKind && owner.UID == synced.UID {
			return true
		}
	}
	return false
}
