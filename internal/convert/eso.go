// Package convert turns External Secrets Operator manifests into rotaseer
// manifests. It never guesses: fields without a clear rotaseer equivalent are
// reported as issues and left out.
package convert

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
)

const esoGroup = "external-secrets.io"

// Issue is one thing that was not converted.
type Issue struct {
	// Object is kind namespace/name of the input object.
	Object string
	// Field is the path in the input, such as spec.target.template.
	Field string
	// Reason says why it was left out.
	Reason string
}

func (i Issue) String() string {
	if i.Field == "" {
		return i.Object + ": " + i.Reason
	}
	return i.Object + ": " + i.Field + ": " + i.Reason
}

// Result is the outcome of a conversion.
type Result struct {
	// YAML holds the converted documents, separated by ---.
	YAML []byte
	// Converted counts input objects that produced output.
	Converted int
	// Passed counts objects that are not ESO objects and were copied as they are.
	Passed int
	// Skipped counts ESO objects that produced no output.
	Skipped int
	// Issues lists every field that was not converted.
	Issues []Issue
}

// ESO converts every ESO object in a multi-document YAML stream. Other
// objects pass through unchanged.
func ESO(input []byte) (*Result, error) {
	dec := yaml.NewDecoder(bytes.NewReader(input))
	res := &Result{}
	var docs []*yaml.Node
	for {
		var doc yaml.Node
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse input: %w", err)
		}
		if len(doc.Content) == 0 {
			continue
		}
		items, err := expandList(&doc)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			out, err := convertDoc(item, res)
			if err != nil {
				return nil, err
			}
			docs = append(docs, out...)
		}
	}
	var buf bytes.Buffer
	for i, d := range docs {
		if i > 0 {
			buf.WriteString("---\n")
		}
		enc := yaml.NewEncoder(&buf)
		enc.SetIndent(2)
		if err := enc.Encode(d); err != nil {
			return nil, err
		}
		if err := enc.Close(); err != nil {
			return nil, err
		}
	}
	res.YAML = buf.Bytes()
	return res, nil
}

// expandList returns the items of a kind List, or the document itself.
func expandList(doc *yaml.Node) ([]*yaml.Node, error) {
	var head struct {
		Kind  string      `yaml:"kind"`
		Items []yaml.Node `yaml:"items"`
	}
	if err := doc.Decode(&head); err != nil || head.Kind != "List" {
		return []*yaml.Node{doc}, nil
	}
	var out []*yaml.Node
	for i := range head.Items {
		out = append(out, &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{&head.Items[i]}})
	}
	return out, nil
}

func convertDoc(doc *yaml.Node, res *Result) ([]*yaml.Node, error) {
	var obj map[string]any
	if err := doc.Decode(&obj); err != nil || obj == nil {
		return []*yaml.Node{doc}, nil
	}
	apiVersion, _ := obj["apiVersion"].(string)
	kind, _ := obj["kind"].(string)
	if !strings.HasPrefix(apiVersion, esoGroup+"/") {
		res.Passed++
		return []*yaml.Node{doc}, nil
	}
	c := &converter{res: res}
	root := c.wrap(obj, "")
	meta := root.obj("metadata")
	name, namespace := meta.str("name"), meta.str("namespace")
	c.object = kind + " " + name
	if namespace != "" {
		c.object = kind + " " + namespace + "/" + name
	}
	root.skip("apiVersion", "kind", "status")

	var outs []any
	switch kind {
	case "SecretStore", "ClusterSecretStore":
		spec := c.storeSpec(root.obj("spec"))
		if spec == nil {
			break
		}
		om := c.objectMeta(meta, kind == "SecretStore")
		if kind == "SecretStore" {
			outs = append(outs, &v1alpha1.SecretSource{TypeMeta: typeMeta(v1alpha1.SecretSourceKind), ObjectMeta: om, Spec: *spec})
		} else {
			outs = append(outs, &v1alpha1.ClusterSecretSource{TypeMeta: typeMeta(v1alpha1.ClusterSecretSourceKind), ObjectMeta: om, Spec: *spec})
		}
	case "ExternalSecret":
		om := c.objectMeta(meta, true)
		spec, interval := c.externalSecretSpec(root.obj("spec"), "spec", om.Name)
		if spec != nil {
			outs = append(outs, withInterval{&v1alpha1.SyncedSecret{TypeMeta: typeMeta(v1alpha1.SyncedSecretKind), ObjectMeta: om, Spec: *spec}, interval})
		}
	case "ClusterExternalSecret":
		c.objectMeta(meta, false)
		outs = c.clusterExternalSecret(name, root.obj("spec"))
	default:
		root.skipAll()
		meta.skipAll()
		c.issue("", kind+" has no rotaseer equivalent, the object was not converted")
		res.Skipped++
		return nil, nil
	}
	root.done()
	if len(outs) == 0 {
		res.Skipped++
		return nil, nil
	}
	res.Converted++
	var nodes []*yaml.Node
	for _, o := range outs {
		n, err := toNode(o)
		if err != nil {
			return nil, err
		}
		n.HeadComment = "Converted from " + c.object
		nodes = append(nodes, &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{n}})
	}
	return nodes, nil
}

func typeMeta(kind string) metav1.TypeMeta {
	return metav1.TypeMeta{APIVersion: v1alpha1.GroupVersion.String(), Kind: kind}
}

type converter struct {
	res    *Result
	object string
}

func (c *converter) issue(field, reason string) {
	c.res.Issues = append(c.res.Issues, Issue{Object: c.object, Field: field, Reason: reason})
}

// fields tracks which keys of an input map were read, so that every key left
// over can be reported.
type fields struct {
	c    *converter
	m    map[string]any
	path string
	used map[string]bool
}

func (c *converter) wrap(m map[string]any, path string) *fields {
	return &fields{c: c, m: m, path: path, used: map[string]bool{}}
}

func (f *fields) at(key string) string {
	if f.path == "" {
		return key
	}
	return f.path + "." + key
}

func (f *fields) has(key string) bool {
	if f == nil {
		return false
	}
	_, ok := f.m[key]
	return ok
}

func (f *fields) str(key string) string {
	if f == nil {
		return ""
	}
	f.used[key] = true
	switch v := f.m[key].(type) {
	case string:
		return v
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

func (f *fields) obj(key string) *fields {
	if f == nil {
		return nil
	}
	f.used[key] = true
	m, ok := f.m[key].(map[string]any)
	if !ok {
		return nil
	}
	return f.c.wrap(m, f.at(key))
}

func (f *fields) list(key string) []*fields {
	if f == nil {
		return nil
	}
	f.used[key] = true
	items, _ := f.m[key].([]any)
	var out []*fields
	for i, item := range items {
		m, _ := item.(map[string]any)
		if m == nil {
			m = map[string]any{}
		}
		out = append(out, f.c.wrap(m, fmt.Sprintf("%s[%d]", f.at(key), i)))
	}
	return out
}

func (f *fields) strings(key string) []string {
	if f == nil {
		return nil
	}
	f.used[key] = true
	items, _ := f.m[key].([]any)
	var out []string
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func (f *fields) stringMap(key string) map[string]string {
	if f == nil {
		return nil
	}
	f.used[key] = true
	m, _ := f.m[key].(map[string]any)
	if len(m) == 0 {
		return nil
	}
	out := map[string]string{}
	for k, v := range m {
		out[k] = fmt.Sprint(v)
	}
	return out
}

// expect reads a field that rotaseer only supports with its default value.
func (f *fields) expect(key string, allowed ...string) {
	if f == nil || !f.has(key) {
		return
	}
	v := f.str(key)
	for _, a := range allowed {
		if v == a {
			return
		}
	}
	f.c.issue(f.at(key), fmt.Sprintf("value %q is not supported, only %s", v, strings.Join(quoteAll(allowed), " or ")))
}

func quoteAll(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = fmt.Sprintf("%q", s)
	}
	return out
}

func (f *fields) skip(keys ...string) {
	if f == nil {
		return
	}
	for _, k := range keys {
		f.used[k] = true
	}
}

func (f *fields) skipAll() {
	if f == nil {
		return
	}
	for k := range f.m {
		f.used[k] = true
	}
}

// done reports every key that was not read.
func (f *fields) done() {
	if f == nil {
		return
	}
	var left []string
	for k := range f.m {
		if !f.used[k] {
			left = append(left, k)
		}
	}
	sort.Strings(left)
	for _, k := range left {
		f.c.issue(f.at(k), "not supported, the field was not converted")
	}
}

var droppedMeta = []string{
	"uid", "resourceVersion", "generation", "creationTimestamp", "deletionTimestamp",
	"deletionGracePeriodSeconds", "managedFields", "selfLink", "generateName",
}

func (c *converter) objectMeta(meta *fields, namespaced bool) metav1.ObjectMeta {
	om := metav1.ObjectMeta{Name: meta.str("name"), Labels: meta.stringMap("labels")}
	if namespaced {
		om.Namespace = meta.str("namespace")
	} else {
		meta.skip("namespace")
	}
	if ann := meta.stringMap("annotations"); len(ann) > 0 {
		delete(ann, "kubectl.kubernetes.io/last-applied-configuration")
		if len(ann) > 0 {
			om.Annotations = ann
		}
	}
	meta.skip(droppedMeta...)
	if meta.has("ownerReferences") {
		meta.skip("ownerReferences")
		c.issue("metadata.ownerReferences", "owner references are not copied")
	}
	if meta.has("finalizers") {
		meta.skip("finalizers")
		c.issue("metadata.finalizers", "finalizers are not copied")
	}
	meta.done()
	return om
}

func (c *converter) storeSpec(spec *fields) *v1alpha1.SecretSourceSpec {
	if spec == nil {
		c.issue("spec", "missing, the object was not converted")
		return nil
	}
	defer spec.done()
	provider := spec.obj("provider")
	if provider == nil {
		c.issue("spec.provider", "missing, the object was not converted")
		return nil
	}
	var names []string
	for k := range provider.m {
		names = append(names, k)
	}
	sort.Strings(names)
	if len(names) != 1 {
		provider.skipAll()
		c.issue("spec.provider", "must set exactly one provider, the object was not converted")
		return nil
	}
	out := &v1alpha1.SecretSourceSpec{}
	p := provider.obj(names[0])
	provider.done()
	switch names[0] {
	case "aws":
		out.Provider.AWS = c.aws(p)
	case "vault":
		out.Provider.Vault = c.vault(p)
	case "azurekv":
		out.Provider.Azure = c.azure(p)
	case "gcpsm":
		out.Provider.GCP = c.gcp(p)
	case "fake":
		out.Provider.Fake = c.fake(p)
	default:
		p.skipAll()
		c.issue("spec.provider."+names[0], "this provider is not supported, the object was not converted")
		return nil
	}
	p.done()
	if _, err := out.Provider.ProviderName(); err != nil {
		return nil
	}
	return out
}

// namespaceNote reports a namespace on a reference in a cluster store.
func (c *converter) namespaceNote(ref *fields) {
	if ref.has("namespace") {
		ref.skip("namespace")
		c.issue(ref.at("namespace"), "not converted, a ClusterSecretSource reads auth objects from the controller namespace")
	}
}

func (c *converter) aws(p *fields) *v1alpha1.AWSProvider {
	if s := p.str("service"); s != "" && s != "SecretsManager" {
		c.issue(p.at("service"), fmt.Sprintf("service %q is not supported, only SecretsManager, the object was not converted", s))
		p.skipAll()
		return nil
	}
	out := &v1alpha1.AWSProvider{Region: p.str("region")}
	auth := p.obj("auth")
	if auth == nil {
		c.issue(p.at("auth"), "not set, ESO then uses its own credentials; set auth.serviceAccount or auth.secretRef")
		return out
	}
	defer auth.done()
	if jwt := auth.obj("jwt"); jwt != nil {
		sa := jwt.obj("serviceAccountRef")
		out.Auth.ServiceAccount = &v1alpha1.ServiceAccountRef{Name: sa.str("name")}
		c.namespaceNote(sa)
		sa.done()
		jwt.done()
	}
	if ref := auth.obj("secretRef"); ref != nil {
		id, key := ref.obj("accessKeyIDSecretRef"), ref.obj("secretAccessKeySecretRef")
		idName, keyName := id.str("name"), key.str("name")
		if idName != keyName {
			c.issue(ref.path, "the access key id and secret key are in different Secrets, rotaseer needs one Secret")
		} else {
			out.Auth.SecretRef = &v1alpha1.AWSSecretRef{Name: idName, AccessKeyIDKey: id.str("key"), SecretAccessKeyKey: key.str("key")}
		}
		for _, r := range []*fields{id, key} {
			c.namespaceNote(r)
			r.done()
		}
		ref.done()
	}
	return out
}

func (c *converter) vault(p *fields) *v1alpha1.VaultProvider {
	if v := p.str("version"); v != "" && v != "v2" {
		c.issue(p.at("version"), "only KV version 2 is supported, the object was not converted")
		p.skipAll()
		return nil
	}
	out := &v1alpha1.VaultProvider{Server: p.str("server"), Mount: p.str("path")}
	auth := p.obj("auth")
	if auth == nil {
		c.issue(p.at("auth"), "not set, the object was not converted")
		return nil
	}
	defer auth.done()
	if k := auth.obj("kubernetes"); k != nil {
		sa := k.obj("serviceAccountRef")
		out.Auth.Kubernetes = &v1alpha1.VaultKubernetesAuth{Role: k.str("role"), MountPath: k.str("mountPath"), ServiceAccount: sa.str("name")}
		if sa == nil {
			c.issue(k.at("serviceAccountRef"), "not set, ESO then uses its own ServiceAccount; set auth.kubernetes.serviceAccount")
		}
		c.namespaceNote(sa)
		sa.done()
		k.done()
	}
	if t := auth.obj("tokenSecretRef"); t != nil {
		out.Auth.TokenSecretRef = &v1alpha1.SecretKeyRef{Name: t.str("name"), Key: t.str("key")}
		c.namespaceNote(t)
		t.done()
	}
	if out.Auth.Kubernetes == nil && out.Auth.TokenSecretRef == nil {
		auth.skipAll()
		c.issue(auth.path, "only kubernetes and tokenSecretRef auth are supported, the object was not converted")
		return nil
	}
	return out
}

func (c *converter) azure(p *fields) *v1alpha1.AzureProvider {
	out := &v1alpha1.AzureProvider{VaultURL: p.str("vaultUrl")}
	p.expect("environmentType", "PublicCloud")
	authType := p.str("authType")
	switch authType {
	case "WorkloadIdentity":
		sa := p.obj("serviceAccountRef")
		out.Auth.WorkloadIdentity = &v1alpha1.WorkloadIdentity{ServiceAccount: sa.str("name")}
		c.namespaceNote(sa)
		sa.done()
		if p.has("tenantId") {
			p.skip("tenantId")
			c.issue(p.at("tenantId"), "not converted, rotaseer reads the tenant from the ServiceAccount annotations")
		}
	case "", "ServicePrincipal":
		ref := p.obj("authSecretRef")
		if ref == nil {
			c.issue(p.at("authSecretRef"), "not set, the object was not converted")
			return nil
		}
		id, secret, tenant := ref.obj("clientId"), ref.obj("clientSecret"), ref.obj("tenantId")
		names := map[string]bool{id.str("name"): true, secret.str("name"): true}
		cs := &v1alpha1.AzureClientSecretRef{Name: id.str("name"), ClientIDKey: id.str("key"), ClientSecretKey: secret.str("key")}
		if tenant != nil {
			names[tenant.str("name")] = true
			cs.TenantIDKey = tenant.str("key")
		}
		if p.has("tenantId") {
			p.skip("tenantId")
			c.issue(p.at("tenantId"), "rotaseer reads the tenant id from the auth Secret: add it to Secret "+cs.Name+" and set auth.clientSecretRef.tenantIDKey")
		}
		if len(names) != 1 {
			c.issue(ref.path, "the values are in different Secrets, rotaseer needs one Secret")
		}
		for _, r := range []*fields{id, secret, tenant} {
			c.namespaceNote(r)
			r.done()
		}
		ref.done()
		out.Auth.ClientSecretRef = cs
	default:
		p.skipAll()
		c.issue(p.at("authType"), fmt.Sprintf("%q is not supported, the object was not converted", authType))
		return nil
	}
	return out
}

func (c *converter) gcp(p *fields) *v1alpha1.GCPProvider {
	out := &v1alpha1.GCPProvider{ProjectID: p.str("projectID")}
	auth := p.obj("auth")
	if auth == nil {
		c.issue(p.at("auth"), "not set, ESO then uses its own credentials; set auth.workloadIdentity or auth.serviceAccountKeyRef")
		return out
	}
	defer auth.done()
	if wi := auth.obj("workloadIdentity"); wi != nil {
		sa := wi.obj("serviceAccountRef")
		out.Auth.WorkloadIdentity = &v1alpha1.WorkloadIdentity{ServiceAccount: sa.str("name")}
		c.namespaceNote(sa)
		sa.done()
		wi.done()
	}
	if ref := auth.obj("secretRef"); ref != nil {
		key := ref.obj("secretAccessKeySecretRef")
		out.Auth.ServiceAccountKeyRef = &v1alpha1.SecretKeyRef{Name: key.str("name"), Key: key.str("key")}
		c.namespaceNote(key)
		key.done()
		ref.done()
	}
	return out
}

func (c *converter) fake(p *fields) *v1alpha1.FakeProvider {
	out := &v1alpha1.FakeProvider{}
	for _, d := range p.list("data") {
		if d.has("valueMap") {
			d.skip("valueMap")
			c.issue(d.at("valueMap"), "not supported, use a JSON string in value")
		}
		if !d.has("value") {
			d.done()
			continue
		}
		out.Data = append(out.Data, v1alpha1.FakeEntry{Key: d.str("key"), Value: d.str("value"), Version: d.str("version")})
		d.done()
	}
	return out
}

func storeKind(kind string) (string, bool) {
	switch kind {
	case "", "SecretStore":
		return v1alpha1.SecretSourceKind, true
	case "ClusterSecretStore":
		return v1alpha1.ClusterSecretSourceKind, true
	}
	return "", false
}

// externalSecretSpec converts an ExternalSecret spec. It returns the original
// refresh interval text so the output keeps it as written.
func (c *converter) externalSecretSpec(spec *fields, path, name string) (*v1alpha1.SyncedSecretSpec, string) {
	if spec == nil {
		c.issue(path, "missing, the object was not converted")
		return nil, ""
	}
	defer spec.done()
	out := &v1alpha1.SyncedSecretSpec{}
	store := spec.obj("secretStoreRef")
	if store == nil {
		spec.skipAll()
		c.issue(path+".secretStoreRef", "missing, per-entry stores are not supported, the object was not converted")
		return nil, ""
	}
	kind, ok := storeKind(store.str("kind"))
	if !ok {
		store.skipAll()
		c.issue(store.at("kind"), "only SecretStore and ClusterSecretStore are supported, the object was not converted")
		return nil, ""
	}
	out.SourceRef = v1alpha1.SourceRef{Kind: kind, Name: store.str("name")}
	store.done()

	var interval string
	if spec.has("refreshInterval") {
		raw := spec.str("refreshInterval")
		d, err := time.ParseDuration(raw)
		switch {
		case err != nil:
			c.issue(spec.at("refreshInterval"), "not a valid duration, the default of 1h applies")
		case d == 0:
			c.issue(spec.at("refreshInterval"), "0 means sync once in ESO, rotaseer always refreshes, the default of 1h applies")
		case d < v1alpha1.MinRefreshInterval:
			c.issue(spec.at("refreshInterval"), "below the 10s minimum, the default of 1h applies")
		default:
			out.RefreshInterval = &metav1.Duration{Duration: d}
			interval = raw
		}
	}
	spec.expect("refreshPolicy", "Periodic")

	if target := spec.obj("target"); target != nil {
		if n := target.str("name"); n != "" && n != name {
			out.Target.Name = n
		}
		target.expect("creationPolicy", "Owner")
		target.expect("deletionPolicy", "Retain")
		target.done()
	}

	for _, d := range spec.list("data") {
		ref := d.obj("remoteRef")
		entry := v1alpha1.DataEntry{SecretKey: d.str("secretKey")}
		if ref != nil {
			entry.RemoteRef = v1alpha1.RemoteRef{Key: ref.str("key"), Property: ref.str("property"), Version: ref.str("version")}
		}
		dropped := c.remoteOptions(ref)
		if d.has("sourceRef") {
			d.skip("sourceRef")
			c.issue(d.at("sourceRef"), "per-entry sources are not supported, the entry was not converted")
			dropped = true
		}
		ref.done()
		d.done()
		if !dropped {
			out.Data = append(out.Data, entry)
		}
	}
	for _, d := range spec.list("dataFrom") {
		dropped := false
		for _, k := range []string{"find", "rewrite", "sourceRef"} {
			if d.has(k) {
				d.skip(k)
				c.issue(d.at(k), "not supported, the entry was not converted")
				dropped = true
			}
		}
		ex := d.obj("extract")
		if ex == nil {
			d.done()
			continue
		}
		for _, k := range []string{"property", "version"} {
			if ex.has(k) {
				ex.skip(k)
				c.issue(ex.at(k), "dataFrom reads the current whole object only, the entry was not converted")
				dropped = true
			}
		}
		if c.remoteOptions(ex) {
			dropped = true
		}
		key := ex.str("key")
		ex.done()
		d.done()
		if !dropped {
			out.DataFrom = append(out.DataFrom, v1alpha1.DataFromEntry{Key: key})
		}
	}
	if len(out.Data) == 0 && len(out.DataFrom) == 0 {
		c.issue(path, "nothing left to convert, the object was not converted")
		return nil, ""
	}
	return out, interval
}

// remoteOptions checks the ESO decoding options. It returns true when an
// option changes the result, so the entry must not be converted.
func (c *converter) remoteOptions(ref *fields) bool {
	if ref == nil {
		return false
	}
	dropped := false
	for _, opt := range [][2]string{{"conversionStrategy", "Default"}, {"decodingStrategy", "None"}, {"metadataPolicy", "None"}} {
		key, def := opt[0], opt[1]
		if ref.has(key) {
			if v := ref.str(key); v != def {
				c.issue(ref.at(key), fmt.Sprintf("value %q is not supported, the entry was not converted", v))
				dropped = true
			}
		}
	}
	return dropped
}

func (c *converter) clusterExternalSecret(name string, spec *fields) []any {
	if spec == nil {
		c.issue("spec", "missing, the object was not converted")
		return nil
	}
	defer spec.done()
	esName := spec.str("externalSecretName")
	if esName == "" {
		esName = name
	}
	md := spec.obj("externalSecretMetadata")
	labels, annotations := md.stringMap("labels"), md.stringMap("annotations")
	md.done()
	namespaces := spec.strings("namespaces")
	for _, k := range []string{"namespaceSelector", "namespaceSelectors"} {
		if spec.has(k) {
			spec.skip(k)
			c.issue(spec.at(k), "selectors cannot be resolved from a file; list the namespaces in spec.namespaces")
		}
	}
	if spec.has("refreshTime") {
		spec.skip("refreshTime")
	}
	es := spec.obj("externalSecretSpec")
	syncSpec, interval := c.externalSecretSpec(es, "spec.externalSecretSpec", esName)
	if syncSpec == nil {
		return nil
	}
	if len(namespaces) == 0 {
		c.issue("spec.namespaces", "no namespaces listed, nothing was converted")
		return nil
	}
	var out []any
	for _, ns := range namespaces {
		s := &v1alpha1.SyncedSecret{
			TypeMeta:   typeMeta(v1alpha1.SyncedSecretKind),
			ObjectMeta: metav1.ObjectMeta{Name: esName, Namespace: ns, Labels: labels, Annotations: annotations},
			Spec:       *syncSpec,
		}
		out = append(out, withInterval{s, interval})
	}
	return out
}

// withInterval carries the refresh interval text as written in the input.
type withInterval struct {
	obj      any
	interval string
}

// toNode renders an object as a YAML mapping in struct field order, without
// status and empty fields.
func toNode(o any) (*yaml.Node, error) {
	interval := ""
	if w, ok := o.(withInterval); ok {
		o, interval = w.obj, w.interval
	}
	raw, err := json.Marshal(o)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	n := doc.Content[0]
	moveFirst(n, "apiVersion")
	removeKey(n, "status")
	if meta := mapValue(n, "metadata"); meta != nil {
		removeKey(meta, "creationTimestamp")
	}
	if interval != "" {
		if v := mapValue(mapValue(n, "spec"), "refreshInterval"); v != nil {
			v.Value = interval
		}
	}
	prune(n)
	blockStyle(n)
	return n, nil
}

func mapValue(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func moveFirst(n *yaml.Node, key string) {
	for i := 2; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			pair := []*yaml.Node{n.Content[i], n.Content[i+1]}
			rest := append(append([]*yaml.Node{}, n.Content[:i]...), n.Content[i+2:]...)
			n.Content = append(pair, rest...)
			return
		}
	}
}

func removeKey(n *yaml.Node, key string) {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			n.Content = append(n.Content[:i], n.Content[i+2:]...)
			return
		}
	}
}

// prune drops empty mappings, empty lists and nulls.
func prune(n *yaml.Node) bool {
	switch n.Kind {
	case yaml.MappingNode:
		var kept []*yaml.Node
		for i := 0; i+1 < len(n.Content); i += 2 {
			if !prune(n.Content[i+1]) {
				kept = append(kept, n.Content[i], n.Content[i+1])
			}
		}
		n.Content = kept
		return len(kept) == 0
	case yaml.SequenceNode:
		for _, c := range n.Content {
			prune(c)
		}
		return len(n.Content) == 0
	case yaml.ScalarNode:
		return n.ShortTag() == "!!null"
	}
	return false
}

func blockStyle(n *yaml.Node) {
	n.Style = 0
	for _, c := range n.Content {
		blockStyle(c)
	}
}
