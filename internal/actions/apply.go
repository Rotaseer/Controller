package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/yaml"

	"github.com/Rotaseer/Controller/internal/auth"
)

const (
	fieldManager = "rotaseer-dashboard"
	newObject    = "new"
	// MaxManifest is the largest manifest the dashboard accepts.
	MaxManifest = 32 << 10
)

// editable are the kinds the dashboard can create and edit. Workloads and
// cluster scoped sources stay with Git and kubectl.
var editable = map[string]schema.GroupVersionResource{
	"SyncedSecret": syncedSecrets,
	"SecretSource": secretSources,
}

// Manifest is an object as the dashboard shows it for editing.
type Manifest struct {
	Outcome         string `json:"outcome"`
	Manifest        string `json:"manifest,omitempty"`
	ResourceVersion string `json:"resourceVersion,omitempty"`
	Managed         string `json:"managed,omitempty"`
}

// Get reads an editable object as the person, without status and server fields.
func (r *Runner) Get(ctx context.Context, id auth.Identity, kind, namespace, name string) Manifest {
	gvr, err := r.target(kind, namespace, name)
	if err != nil {
		return Manifest{Outcome: "invalid"}
	}
	client, err := r.clients(id)
	if err != nil {
		return Manifest{Outcome: "failed"}
	}
	current, err := client.Resource(gvr).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return Manifest{Outcome: outcomeOf(err, false)}
	}
	return Manifest{Outcome: "allowed", Manifest: view(current), ResourceVersion: current.GetResourceVersion(), Managed: managedBy(current)}
}

func (r *Runner) target(kind, namespace, name string) (schema.GroupVersionResource, error) {
	gvr, ok := editable[kind]
	if !ok {
		return gvr, errors.New("only a SyncedSecret or a SecretSource can be edited here")
	}
	if !r.namespaces[namespace] {
		return gvr, errors.New("the namespace is not one the server watches")
	}
	if len(validation.IsDNS1123Subdomain(name)) > 0 {
		return gvr, errors.New("the name is not a valid Kubernetes name")
	}
	return gvr, nil
}

func (r *Runner) apply(ctx context.Context, id auth.Identity, req Request) Result {
	result := Result{DryRun: req.DryRun}
	fail := func(outcome, change string) Result {
		r.log(id, req, outcome)
		result.Outcome, result.Change = outcome, change
		return result
	}
	gvr, err := r.target(req.Kind, req.Namespace, req.Name)
	if err != nil {
		return fail("invalid", err.Error())
	}
	obj, err := parseManifest(req)
	if err != nil {
		return fail("invalid", err.Error())
	}
	if !req.DryRun && req.ResourceVersion == "" {
		return fail("invalid", "Check the change with a dry run first.")
	}
	client, err := r.clients(id)
	if err != nil {
		return fail("failed", "")
	}
	resource := client.Resource(gvr).Namespace(req.Namespace)

	current, err := resource.Get(ctx, req.Name, metav1.GetOptions{})
	switch {
	case apierrors.IsNotFound(err):
		current = nil
	case err != nil:
		return fail(outcomeOf(err, false), "")
	}
	verb, before := "Create", ""
	result.ResourceVersion = newObject
	if current != nil {
		verb, before = "Edit", view(current)
		result.ResourceVersion = current.GetResourceVersion()
		result.Managed = managedBy(current)
	}
	// A GitOps tool would put the object back on its next sync, so only a
	// dry run is allowed, to show the diff.
	if result.Managed != "" && (req.TakeOver || !req.DryRun) {
		return fail("invalid", result.Managed+" manages this object. Change it in Git.")
	}
	result.Change = fmt.Sprintf("%s %s %s/%s", verb, req.Kind, req.Namespace, req.Name)
	if req.TakeOver {
		result.Change += ", taking over fields other managers own"
	}

	if !req.DryRun {
		// Apply exactly what the person saw in the dry run, or nothing.
		switch {
		case req.ResourceVersion == newObject && current != nil:
			return fail("conflict", "Someone created this object after your check. Check again.")
		case req.ResourceVersion != newObject && current == nil:
			return fail("conflict", "This object was deleted after your check. Check again.")
		case current != nil:
			obj.SetResourceVersion(req.ResourceVersion)
		}
	}
	var after *unstructured.Unstructured
	var dryRun []string
	if req.DryRun {
		dryRun = []string{metav1.DryRunAll}
	}
	if current == nil {
		// Create, not apply, so an object someone made after the check is a
		// conflict instead of a merge.
		after, err = resource.Create(ctx, obj, metav1.CreateOptions{FieldManager: fieldManager, DryRun: dryRun})
	} else {
		body, encodeErr := json.Marshal(obj.Object)
		if encodeErr != nil {
			return fail("invalid", "The manifest cannot be encoded.")
		}
		force := req.TakeOver
		after, err = resource.Patch(ctx, req.Name, types.ApplyPatchType, body, metav1.PatchOptions{FieldManager: fieldManager, Force: &force, DryRun: dryRun})
	}
	if err != nil {
		outcome := outcomeOf(err, req.DryRun)
		if outcome == "conflict" || outcome == "invalid" {
			// The API server message names the conflicting field managers or the bad field.
			result.Diff = apiMessage(err)
		}
		r.log(id, req, outcome)
		result.Outcome = outcome
		return result
	}
	result.Diff = lineDiff(before, view(after))
	if result.Diff == "" {
		result.Outcome = "unchanged"
	} else {
		result.Outcome = outcomeOf(nil, req.DryRun)
	}
	r.log(id, req, result.Outcome)
	if result.Outcome == "applied" {
		r.event(ctx, id, req, result.Change)
	}
	return result
}

// parseManifest reads the manifest and keeps only what a person may set.
func parseManifest(req Request) (*unstructured.Unstructured, error) {
	if strings.TrimSpace(req.Manifest) == "" {
		return nil, errors.New("The manifest is empty.")
	}
	if len(req.Manifest) > MaxManifest {
		return nil, errors.New("The manifest is too large.")
	}
	raw, err := yaml.YAMLToJSON([]byte(req.Manifest))
	if err != nil {
		return nil, errors.New("The manifest is not valid YAML.")
	}
	var in map[string]interface{}
	if err := json.Unmarshal(raw, &in); err != nil || in == nil {
		return nil, errors.New("The manifest must be one object.")
	}
	if in["apiVersion"] != "rotaseer.io/v1alpha1" || in["kind"] != req.Kind {
		return nil, fmt.Errorf("The manifest must be apiVersion rotaseer.io/v1alpha1, kind %s.", req.Kind)
	}
	meta, _ := in["metadata"].(map[string]interface{})
	if meta == nil || meta["name"] != req.Name {
		return nil, fmt.Errorf("The manifest must have metadata.name %s.", req.Name)
	}
	if ns, ok := meta["namespace"]; ok && ns != req.Namespace {
		return nil, fmt.Errorf("The manifest must have metadata.namespace %s.", req.Namespace)
	}
	spec, ok := in["spec"].(map[string]interface{})
	if !ok {
		return nil, errors.New("The manifest needs a spec.")
	}
	clean := map[string]interface{}{"name": req.Name, "namespace": req.Namespace}
	for _, key := range []string{"labels", "annotations"} {
		if v, ok := meta[key]; ok {
			clean[key] = v
		}
	}
	obj := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "rotaseer.io/v1alpha1", "kind": req.Kind, "metadata": clean, "spec": spec,
	}}
	// Catch labels or annotations that are not string maps before the API server does.
	if _, _, err := unstructured.NestedStringMap(obj.Object, "metadata", "labels"); err != nil {
		return nil, errors.New("metadata.labels must map strings to strings.")
	}
	if _, _, err := unstructured.NestedStringMap(obj.Object, "metadata", "annotations"); err != nil {
		return nil, errors.New("metadata.annotations must map strings to strings.")
	}
	return obj, nil
}

// view is the part of an object a person edits, as YAML.
func view(u *unstructured.Unstructured) string {
	if u == nil {
		return ""
	}
	meta := map[string]interface{}{"name": u.GetName(), "namespace": u.GetNamespace()}
	if labels := u.GetLabels(); len(labels) > 0 {
		meta["labels"] = labels
	}
	annotations := u.GetAnnotations()
	delete(annotations, "kubectl.kubernetes.io/last-applied-configuration")
	if len(annotations) > 0 {
		meta["annotations"] = annotations
	}
	out := map[string]interface{}{"apiVersion": u.GetAPIVersion(), "kind": u.GetKind(), "metadata": meta}
	if spec, ok := u.Object["spec"]; ok {
		out["spec"] = spec
	}
	b, err := yaml.Marshal(out)
	if err != nil {
		return ""
	}
	return string(b)
}

// managedBy names the GitOps tool that owns an object, from the labels and
// annotations each tool sets.
func managedBy(u *unstructured.Unstructured) string {
	annotations, labels := u.GetAnnotations(), u.GetLabels()
	switch {
	case annotations["argocd.argoproj.io/tracking-id"] != "" || labels["argocd.argoproj.io/instance"] != "":
		return "Argo CD"
	case labels["kustomize.toolkit.fluxcd.io/name"] != "" || labels["helm.toolkit.fluxcd.io/name"] != "":
		return "Flux"
	case labels["app.kubernetes.io/managed-by"] == "Helm" || annotations["meta.helm.sh/release-name"] != "":
		// Helm always sets the release annotations, charts can override the label.
		return "Helm"
	case labels["app.kubernetes.io/instance"] != "":
		// Argo CD label tracking sets only this label.
		return "Argo CD"
	}
	return ""
}

func apiMessage(err error) string {
	var status apierrors.APIStatus
	if errors.As(err, &status) {
		return status.Status().Message
	}
	return ""
}
