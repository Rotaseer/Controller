package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
	"github.com/riseagain-digital/rotaseer/internal/discovery"
	"github.com/riseagain-digital/rotaseer/internal/provider"
	"github.com/riseagain-digital/rotaseer/internal/provider/providers"
)

// Hooks that tests replace.
var (
	newRegistry   = providers.New
	newKubeClient = defaultKubeClient
)

func defaultKubeClient(kubeconfig, kubeContext string) (client.Client, error) {
	cfg, err := discovery.RestConfig(kubeconfig, kubeContext)
	if err != nil {
		return nil, fmt.Errorf("kubernetes client: %w", err)
	}
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		return nil, err
	}
	if err := v1alpha1.AddToScheme(scheme); err != nil {
		return nil, err
	}
	return client.New(cfg, client.Options{Scheme: scheme})
}

// sourceFlags are shared by get-versions and put.
type sourceFlags struct {
	source              *string
	namespace           *string
	controllerNamespace *string
	kubeconfig          *string
	kubeContext         *string
	timeout             *time.Duration
	allowHTTPVault      *bool
	vaultAudience       *string
}

func addSourceFlags(fs *flagSet) *sourceFlags {
	return &sourceFlags{
		source:              fs.String("source", "", "SecretSource YAML `file`, or the name of a source in the cluster as name, SecretSource/name or ClusterSecretSource/name"),
		namespace:           fs.String("namespace", "", "namespace of a SecretSource looked up by name (default: the file namespace, then default)"),
		controllerNamespace: fs.String("controller-namespace", "rotaseer", "namespace that holds the auth Secrets of a ClusterSecretSource"),
		kubeconfig:          fs.String("kubeconfig", "", "kubeconfig `path`, used for sources by name and for auth Secrets"),
		kubeContext:         fs.String("context", "", "kubeconfig context"),
		timeout:             fs.Duration("timeout", 30*time.Second, "time limit for the whole command"),
		allowHTTPVault:      fs.Bool("allow-http-vault", false, "accept a Vault server on plain http, for a local dev Vault only"),
		vaultAudience:       fs.String("vault-audience", "vault", "audience of the ServiceAccount token sent to Vault"),
	}
}

// cluster builds the Kubernetes client only when something needs it.
type cluster struct {
	flags *sourceFlags
	once  sync.Once
	c     client.Client
	err   error
}

func (k *cluster) client() (client.Client, error) {
	k.once.Do(func() { k.c, k.err = newKubeClient(*k.flags.kubeconfig, *k.flags.kubeContext) })
	return k.c, k.err
}

// lazyCredentials reads auth material from the cluster on first use, so a
// source without cluster auth, such as fake, works offline.
type lazyCredentials struct {
	k         *cluster
	namespace string
}

func (l *lazyCredentials) creds() (provider.Credentials, error) {
	c, err := l.k.client()
	if err != nil {
		return nil, provider.NewError(provider.Invalid, "kubernetes", "read auth", "", err).WithDetail("this source needs cluster access, check --kubeconfig and --context")
	}
	return provider.NewClusterCredentials(c, c, l.namespace), nil
}

func (l *lazyCredentials) SecretKey(ctx context.Context, name, key string) ([]byte, error) {
	c, err := l.creds()
	if err != nil {
		return nil, err
	}
	return c.SecretKey(ctx, name, key)
}

func (l *lazyCredentials) ServiceAccountToken(ctx context.Context, sa string, audiences []string) (string, error) {
	c, err := l.creds()
	if err != nil {
		return "", err
	}
	return c.ServiceAccountToken(ctx, sa, audiences)
}

func (l *lazyCredentials) ServiceAccountAnnotations(ctx context.Context, sa string) (map[string]string, error) {
	c, err := l.creds()
	if err != nil {
		return nil, err
	}
	return c.ServiceAccountAnnotations(ctx, sa)
}

// sourceObject is the part of a SecretSource or ClusterSecretSource file the
// CLI needs.
type sourceObject struct {
	Kind     string `json:"kind"`
	Metadata struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	} `json:"metadata"`
	Spec v1alpha1.SecretSourceSpec `json:"spec"`
}

func parseSourceFile(data []byte) (sourceObject, error) {
	var found []sourceObject
	for _, doc := range splitYAML(data) {
		var obj sourceObject
		if err := yaml.Unmarshal(doc, &obj); err != nil {
			return sourceObject{}, fmt.Errorf("parse source: %w", err)
		}
		if obj.Kind == v1alpha1.SecretSourceKind || obj.Kind == v1alpha1.ClusterSecretSourceKind {
			found = append(found, obj)
		}
	}
	switch len(found) {
	case 0:
		return sourceObject{}, errors.New("the file has no SecretSource or ClusterSecretSource")
	case 1:
		return found[0], nil
	}
	return sourceObject{}, errors.New("the file has more than one source, keep one per file")
}

func splitYAML(data []byte) [][]byte {
	var docs [][]byte
	for _, part := range bytes.Split(append([]byte("\n"), data...), []byte("\n---")) {
		if len(bytes.TrimSpace(part)) > 0 {
			docs = append(docs, part)
		}
	}
	return docs
}

// resolvedSource is a built provider and where its source came from.
type resolvedSource struct {
	provider provider.Provider
	name     string
	obj      sourceObject
	fromFile bool
	k        *cluster
}

// resolveSource builds the provider for --source.
func resolveSource(ctx context.Context, f *sourceFlags) (resolvedSource, error) {
	ref := *f.source
	if ref == "" {
		return resolvedSource{}, errors.New("--source is required")
	}
	k := &cluster{flags: f}
	var obj sourceObject
	fromFile := false
	if data, err := os.ReadFile(ref); err == nil {
		if obj, err = parseSourceFile(data); err != nil {
			return resolvedSource{}, fmt.Errorf("%s: %w", ref, err)
		}
		fromFile = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return resolvedSource{}, err
	} else {
		if obj, err = lookupSource(ctx, k, ref, *f.namespace); err != nil {
			return resolvedSource{}, err
		}
	}
	namespace := obj.Metadata.Namespace
	if *f.namespace != "" {
		namespace = *f.namespace
	}
	if namespace == "" {
		namespace = "default"
	}
	if obj.Kind == v1alpha1.ClusterSecretSourceKind {
		namespace = *f.controllerNamespace
	}
	source := provider.Source{Kind: obj.Kind, Name: obj.Metadata.Name, Namespace: namespace, Spec: obj.Spec.Provider}
	p, err := newRegistry(providers.Options{AllowHTTPVault: *f.allowHTTPVault, VaultAudience: *f.vaultAudience}).Build(ctx, source, &lazyCredentials{k: k, namespace: namespace})
	if err != nil {
		return resolvedSource{}, err
	}
	return resolvedSource{provider: p, name: obj.Kind + " " + obj.Metadata.Name, obj: obj, fromFile: fromFile, k: k}, nil
}

func lookupSource(ctx context.Context, k *cluster, ref, namespace string) (sourceObject, error) {
	kind, name := v1alpha1.SecretSourceKind, ref
	if before, after, ok := strings.Cut(ref, "/"); ok {
		kind, name = before, after
	}
	if strings.ContainsAny(name, "/\\") || name == "" {
		return sourceObject{}, fmt.Errorf("--source %q is not a file and not a valid name", ref)
	}
	c, err := k.client()
	if err != nil {
		return sourceObject{}, fmt.Errorf("--source %q is not a file, and the cluster is not reachable: %w", ref, err)
	}
	var obj sourceObject
	obj.Kind, obj.Metadata.Name = kind, name
	switch kind {
	case v1alpha1.SecretSourceKind:
		if namespace == "" {
			namespace = "default"
		}
		var s v1alpha1.SecretSource
		if err := c.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, &s); err != nil {
			return sourceObject{}, fmt.Errorf("get SecretSource %s/%s: %w", namespace, name, err)
		}
		obj.Metadata.Namespace, obj.Spec = namespace, s.Spec
	case v1alpha1.ClusterSecretSourceKind:
		var s v1alpha1.ClusterSecretSource
		if err := c.Get(ctx, client.ObjectKey{Name: name}, &s); err != nil {
			return sourceObject{}, fmt.Errorf("get ClusterSecretSource %s: %w", name, err)
		}
		obj.Spec = s.Spec
	default:
		return sourceObject{}, fmt.Errorf("unknown source kind %q, use SecretSource or ClusterSecretSource", kind)
	}
	return obj, nil
}

const getVersionsHelp = `Usage: rotaseer get-versions --source <file or name> [-o text|json] <key>

Lists the versions of a remote key and their dates. It never reads or prints
the value. Auth Secrets named by the source are read from the cluster with
your kubeconfig.
`

func runGetVersions(ctx context.Context, e *env, args []string) int {
	fs := newFlagSet(e, "get-versions", getVersionsHelp)
	sf := addSourceFlags(fs)
	output := fs.String("o", "text", "output format: text or json")
	pos, code, ok := fs.parse(args)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		return fs.usageError("expected one key")
	}
	if *output != "text" && *output != "json" {
		return fs.usageError("-o must be text or json")
	}
	ctx, cancel := context.WithTimeout(ctx, *sf.timeout)
	defer cancel()
	src, err := resolveSource(ctx, sf)
	if err != nil {
		return e.errorf("get-versions: %v", err)
	}
	meta, err := src.provider.Describe(ctx, pos[0])
	if err != nil {
		return e.errorf("get-versions: %v", err)
	}
	if *output == "json" {
		enc := json.NewEncoder(e.stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(meta); err != nil {
			return e.errorf("get-versions: %v", err)
		}
		return exitOK
	}
	printVersions(e.stdout, meta)
	return exitOK
}

func printVersions(w io.Writer, meta provider.Metadata) {
	fmt.Fprintf(w, "Key: %s\n", meta.Key)
	if meta.CurrentVersion != "" {
		fmt.Fprintf(w, "Current version: %s\n", meta.CurrentVersion)
	}
	if meta.UpdatedAt != nil {
		fmt.Fprintf(w, "Updated: %s\n", meta.UpdatedAt.UTC().Format(time.RFC3339))
	}
	if len(meta.Versions) == 0 {
		fmt.Fprintln(w, "This provider reports no versions.")
		return
	}
	fmt.Fprintln(w)
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "Version\tCurrent\tCreated\tStages")
	for _, v := range meta.Versions {
		current, created, stages := "no", "-", "-"
		if v.Current {
			current = "yes"
		}
		if v.CreatedAt != nil {
			created = v.CreatedAt.UTC().Format(time.RFC3339)
		}
		if len(v.Stages) > 0 {
			stages = strings.Join(v.Stages, ",")
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", v.ID, current, created, stages)
	}
	_ = tw.Flush()
}

const putHelp = `Usage: rotaseer put --source <file or name> [-f file] <key>

Writes a new version of a remote key. The value comes from -f, or from stdin
when -f is missing or -. The bytes are written as they are, including a
trailing newline. The value is never printed.

A fake source keeps its data in the source object, so put adds the new
version to that object in the cluster. This needs update rights on it.
`

func runPut(ctx context.Context, e *env, args []string) int {
	fs := newFlagSet(e, "put", putHelp)
	sf := addSourceFlags(fs)
	from := fs.String("f", "-", "read the value from this `file`, - for stdin")
	pos, code, ok := fs.parse(args)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		return fs.usageError("expected one key")
	}
	data, err := readInput(*from)
	if err != nil {
		return e.errorf("put: %v", err)
	}
	defer wipeBytes(data)
	if len(data) == 0 {
		return e.errorf("put: the value is empty, nothing was written")
	}
	ctx, cancel := context.WithTimeout(ctx, *sf.timeout)
	defer cancel()
	src, err := resolveSource(ctx, sf)
	if err != nil {
		return e.errorf("put: %v", err)
	}
	isFake := src.obj.Spec.Provider.Fake != nil
	if isFake && src.fromFile {
		return e.errorf("put: a fake source keeps its data in the source object, so a put through a file would be lost; use the source in the cluster, or add the version to the file")
	}
	version, err := src.provider.Put(ctx, pos[0], data)
	if err != nil {
		return e.errorf("put: %v", err)
	}
	if isFake {
		// The fake provider lives in memory, so the new version only exists
		// once it is written back to the source object.
		if err := saveFakeVersion(ctx, src, pos[0], version, data); err != nil {
			return e.errorf("put: %v", err)
		}
	}
	if version == "" {
		fmt.Fprintf(e.stdout, "Wrote a new version of %s through %s.\n", pos[0], src.name)
	} else {
		fmt.Fprintf(e.stdout, "Wrote version %s of %s through %s.\n", version, pos[0], src.name)
	}
	return exitOK
}

// saveFakeVersion appends the new version to the fake source in the cluster.
func saveFakeVersion(ctx context.Context, src resolvedSource, key, version string, data []byte) error {
	c, err := src.k.client()
	if err != nil {
		return err
	}
	entry := v1alpha1.FakeEntry{Key: key, Value: string(data), Version: version}
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		var obj client.Object
		var spec *v1alpha1.SecretSourceSpec
		switch src.obj.Kind {
		case v1alpha1.ClusterSecretSourceKind:
			s := &v1alpha1.ClusterSecretSource{}
			if err := c.Get(ctx, client.ObjectKey{Name: src.obj.Metadata.Name}, s); err != nil {
				return fmt.Errorf("get %s: %w", src.name, err)
			}
			obj, spec = s, &s.Spec
		default:
			s := &v1alpha1.SecretSource{}
			if err := c.Get(ctx, client.ObjectKey{Namespace: src.obj.Metadata.Namespace, Name: src.obj.Metadata.Name}, s); err != nil {
				return fmt.Errorf("get %s: %w", src.name, err)
			}
			obj, spec = s, &s.Spec
		}
		if spec.Provider.Fake == nil {
			return fmt.Errorf("%s is no longer a fake source", src.name)
		}
		for _, existing := range spec.Provider.Fake.Data {
			if existing.Key == key && existing.Version == version {
				return fmt.Errorf("%s already has version %s of %s, run put again", src.name, version, key)
			}
		}
		spec.Provider.Fake.Data = append(spec.Provider.Fake.Data, entry)
		if err := c.Update(ctx, obj); err != nil {
			if apierrors.IsConflict(err) {
				return err
			}
			return fmt.Errorf("update %s: %w", src.name, err)
		}
		return nil
	})
}
