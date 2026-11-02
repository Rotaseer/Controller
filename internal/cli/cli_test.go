package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
)

type result struct {
	code           int
	stdout, stderr string
}

func run(t *testing.T, args ...string) result {
	t.Helper()
	var out, errb bytes.Buffer
	code := Run(context.Background(), args, &out, &errb)
	return result{code, out.String(), errb.String()}
}

func keygen(t *testing.T, dir string) (keyFile, recipient string) {
	t.Helper()
	keyFile = filepath.Join(dir, "key.txt")
	r := run(t, "keygen", "-o", keyFile)
	if r.code != 0 {
		t.Fatalf("keygen: %+v", r)
	}
	return keyFile, strings.TrimSpace(r.stdout)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o640); err != nil {
		t.Fatal(err)
	}
}

func TestHelp(t *testing.T) {
	r := run(t, "--help")
	if r.code != 0 || !strings.Contains(r.stdout, "Usage: rotaseer <command>") {
		t.Fatalf("top help: %+v", r)
	}
	for name := range commands {
		r := run(t, name, "--help")
		if r.code != 0 || !strings.Contains(r.stdout, "Usage: rotaseer "+name) {
			t.Errorf("%s --help: %+v", name, r)
		}
		r = run(t, "help", name)
		if r.code != 0 || !strings.Contains(r.stdout, "Usage: rotaseer "+name) {
			t.Errorf("help %s: %+v", name, r)
		}
	}
	if r := run(t, "nope"); r.code != 2 || !strings.Contains(r.stderr, `unknown command "nope"`) {
		t.Fatalf("unknown: %+v", r)
	}
	if r := run(t); r.code != 2 {
		t.Fatalf("no args: %+v", r)
	}
	if r := run(t, "encrypt", "--bogus"); r.code != 2 || !strings.Contains(r.stderr, "Usage: rotaseer encrypt") {
		t.Fatalf("bad flag: %+v", r)
	}
}

func TestKeygen(t *testing.T) {
	dir := t.TempDir()
	keyFile, recipient := keygen(t, dir)
	if !strings.HasPrefix(recipient, "age1") {
		t.Fatalf("recipient %q", recipient)
	}
	info, err := os.Stat(keyFile)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode: %v %v", info.Mode(), err)
	}
	data, _ := os.ReadFile(keyFile)
	if !strings.Contains(string(data), "# public key: "+recipient) || !strings.Contains(string(data), "AGE-SECRET-KEY-1") {
		t.Fatalf("key file:\n%s", data)
	}
	if r := run(t, "keygen", "-o", keyFile); r.code == 0 {
		t.Fatal("keygen overwrote an existing file")
	}
	r := run(t, "keygen")
	if r.code != 0 || !strings.Contains(r.stdout, "AGE-SECRET-KEY-1") || !strings.Contains(r.stderr, "Public key: age1") {
		t.Fatalf("keygen to stdout: %+v", r)
	}
}

func TestEncryptDecrypt(t *testing.T) {
	dir := t.TempDir()
	keyFile, recipient := keygen(t, dir)
	plain := "db:\n  password: hunter2\n"
	path := filepath.Join(dir, "secrets.yaml")
	writeFile(t, path, plain)

	r := run(t, "encrypt", path, "-r", recipient)
	if r.code != 0 || strings.Contains(r.stdout, "hunter2") || !strings.Contains(r.stdout, "ENC[AES256_GCM") {
		t.Fatalf("encrypt: %+v", r)
	}
	if got, _ := os.ReadFile(path); string(got) != plain {
		t.Fatal("encrypt without --in-place changed the file")
	}
	if r := run(t, "encrypt", "-r", recipient, "--in-place", path); r.code != 0 || r.stdout != "" {
		t.Fatalf("encrypt in place: %+v", r)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("mode changed to %v", info.Mode().Perm())
	}
	if r := run(t, "encrypt", "-r", recipient, path); r.code != 1 || !strings.Contains(r.stderr, "already encrypted") {
		t.Fatalf("second encrypt: %+v", r)
	}

	r = run(t, "decrypt", "-i", keyFile, path)
	if r.code != 0 || r.stdout != plain {
		t.Fatalf("decrypt: %+v", r)
	}
	t.Setenv(envKeyFile, keyFile)
	if r := run(t, "decrypt", path); r.code != 0 || r.stdout != plain {
		t.Fatalf("decrypt with env: %+v", r)
	}

	otherKey, _ := keygen(t, t.TempDir())
	r = run(t, "decrypt", "-i", otherKey, path)
	if r.code != 1 || !strings.Contains(r.stderr, "no identity matches") || strings.Contains(r.stderr, "hunter2") {
		t.Fatalf("wrong key: %+v", r)
	}
}

func TestEncryptStdinAndEnvRecipients(t *testing.T) {
	dir := t.TempDir()
	keyFile, recipient := keygen(t, dir)
	t.Setenv(envRecipients, recipient)
	Stdin = strings.NewReader("TOKEN=abc123\n")
	defer func() { Stdin = os.Stdin }()
	r := run(t, "encrypt", "--input-type", "dotenv", "-")
	if r.code != 0 || strings.Contains(r.stdout, "abc123") {
		t.Fatalf("encrypt stdin: %+v", r)
	}
	Stdin = strings.NewReader(r.stdout)
	r = run(t, "decrypt", "-i", keyFile, "--input-type", "dotenv", "-")
	if r.code != 0 || r.stdout != "TOKEN=abc123\n" {
		t.Fatalf("decrypt stdin: %+v", r)
	}
	if r := run(t, "encrypt", "-"); r.code != 1 || !strings.Contains(r.stderr, "--input-type") {
		t.Fatalf("stdin without type: %+v", r)
	}
}

func TestEncryptNeedsRecipient(t *testing.T) {
	t.Setenv(envRecipients, "")
	path := filepath.Join(t.TempDir(), "a.json")
	writeFile(t, path, `{"a": "b"}`)
	if r := run(t, "encrypt", path); r.code != 2 || !strings.Contains(r.stderr, "no recipient") {
		t.Fatalf("%+v", r)
	}
}

func TestDecryptNeedsIdentity(t *testing.T) {
	t.Setenv(envKeyFile, "")
	path := filepath.Join(t.TempDir(), "a.json")
	writeFile(t, path, `{"a": "b"}`)
	if r := run(t, "decrypt", path); r.code != 1 || !strings.Contains(r.stderr, "no identity") {
		t.Fatalf("%+v", r)
	}
}

// editorScript writes a fake editor. It records the mode and path of the
// file it gets, then runs body with the file as $1.
func editorScript(t *testing.T, dir, body string) string {
	t.Helper()
	script := filepath.Join(dir, "editor.sh")
	content := "#!/bin/sh\nls -l \"$1\" | cut -c1-10 > \"" + dir + "/mode\"\nprintf '%s' \"$1\" > \"" + dir + "/path\"\n" + body + "\n"
	if err := os.WriteFile(script, []byte(content), 0o700); err != nil {
		t.Fatal(err)
	}
	return script
}

func TestEdit(t *testing.T) {
	dir := t.TempDir()
	keyFile, recipient := keygen(t, dir)
	second := filepath.Join(dir, "second.txt")
	r := run(t, "keygen", "-o", second)
	secondRecipient := strings.TrimSpace(r.stdout)

	path := filepath.Join(dir, "app.yaml")
	writeFile(t, path, "password: old-value\nuser: app\n")
	if r := run(t, "encrypt", "-r", recipient, "-r", secondRecipient, "--in-place", path); r.code != 0 {
		t.Fatalf("encrypt: %+v", r)
	}

	t.Setenv("EDITOR", editorScript(t, dir, `printf 'password: new-value\nuser: app\n' > "$1"`))
	r = run(t, "edit", "-i", keyFile, path)
	if r.code != 0 {
		t.Fatalf("edit: %+v", r)
	}
	mode, _ := os.ReadFile(filepath.Join(dir, "mode"))
	if strings.TrimSpace(string(mode)) != "-rw-------" {
		t.Fatalf("temp file mode %q", mode)
	}
	tmpPath, _ := os.ReadFile(filepath.Join(dir, "path"))
	if _, err := os.Stat(string(tmpPath)); !os.IsNotExist(err) {
		t.Fatalf("temp file still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(string(tmpPath))); !os.IsNotExist(err) {
		t.Fatalf("temp dir still exists: %v", err)
	}
	enc, _ := os.ReadFile(path)
	if strings.Contains(string(enc), "new-value") {
		t.Fatal("plaintext written to the file")
	}
	for _, key := range []string{keyFile, second} {
		r = run(t, "decrypt", "-i", key, path)
		if r.code != 0 || r.stdout != "password: new-value\nuser: app\n" {
			t.Fatalf("decrypt after edit with %s: %+v", key, r)
		}
	}

	// No change leaves the file alone.
	t.Setenv("EDITOR", editorScript(t, dir, "true"))
	r = run(t, "edit", "-i", keyFile, path)
	after, _ := os.ReadFile(path)
	if r.code != 0 || !strings.Contains(r.stderr, "No changes") || !bytes.Equal(after, enc) {
		t.Fatalf("no-op edit: %+v", r)
	}

	// A failing editor leaves the file alone.
	t.Setenv("EDITOR", editorScript(t, dir, "exit 3"))
	r = run(t, "edit", "-i", keyFile, path)
	after, _ = os.ReadFile(path)
	if r.code != 1 || !bytes.Equal(after, enc) {
		t.Fatalf("failed editor: %+v", r)
	}

	// Broken YAML asks to edit again; with no input the edit is canceled.
	Stdin = strings.NewReader("")
	defer func() { Stdin = os.Stdin }()
	t.Setenv("EDITOR", editorScript(t, dir, `printf 'a: [\n' > "$1"`))
	r = run(t, "edit", "-i", keyFile, path)
	after, _ = os.ReadFile(path)
	if r.code != 1 || !strings.Contains(r.stderr, "Press Enter") || !bytes.Equal(after, enc) {
		t.Fatalf("broken edit: %+v", r)
	}
	tmpPath, _ = os.ReadFile(filepath.Join(dir, "path"))
	if _, err := os.Stat(string(tmpPath)); !os.IsNotExist(err) {
		t.Fatal("temp file left after a canceled edit")
	}
}

func TestEditDotenvAndJSON(t *testing.T) {
	dir := t.TempDir()
	keyFile, recipient := keygen(t, dir)
	for name, content := range map[string][2]string{
		".env":     {"A=1\n", "A=2\n"},
		"app.json": {"{\n  \"a\": 1\n}\n", "{\n  \"a\": 2\n}\n"},
	} {
		path := filepath.Join(dir, name)
		writeFile(t, path, content[0])
		if r := run(t, "encrypt", "-r", recipient, "--in-place", path); r.code != 0 {
			t.Fatalf("%s encrypt: %+v", name, r)
		}
		newContent := filepath.Join(dir, "new-"+strings.TrimPrefix(name, "."))
		writeFile(t, newContent, content[1])
		t.Setenv("EDITOR", editorScript(t, dir, `cp "`+newContent+`" "$1"`))
		if r := run(t, "edit", "-i", keyFile, path); r.code != 0 {
			t.Fatalf("%s edit: %+v", name, r)
		}
		if r := run(t, "decrypt", "-i", keyFile, path); r.stdout != content[1] {
			t.Fatalf("%s after edit: %+v", name, r)
		}
	}
}

func TestConvert(t *testing.T) {
	path := filepath.Join(t.TempDir(), "eso.yaml")
	writeFile(t, path, `apiVersion: external-secrets.io/v1
kind: ExternalSecret
metadata:
  name: app
  namespace: web
spec:
  secretStoreRef:
    name: store
  target:
    template:
      type: Opaque
  data:
    - secretKey: a
      remoteRef:
        key: web/a
`)
	r := run(t, "convert", "eso", path)
	if r.code != 0 || !strings.Contains(r.stdout, "kind: SyncedSecret") || !strings.Contains(r.stderr, "spec.target.template") {
		t.Fatalf("convert: %+v", r)
	}
	if !strings.Contains(r.stderr, "Converted 1 objects, copied 0, skipped 0, 1 issues.") {
		t.Fatalf("summary: %q", r.stderr)
	}
	if r := run(t, "convert", "eso", "--strict", path); r.code != 1 {
		t.Fatalf("strict: %+v", r)
	}
	if r := run(t, "convert", "kustomize", path); r.code != 2 {
		t.Fatalf("unknown format: %+v", r)
	}
}

const fakeSource = `apiVersion: rotaseer.io/v1alpha1
kind: SecretSource
metadata:
  name: demo
  namespace: web
spec:
  provider:
    fake:
      data:
        - key: web/db
          value: first-secret-value
          version: v1
        - key: web/db
          value: second-secret-value
          version: v2
`

func TestGetVersionsAndPut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.yaml")
	writeFile(t, path, fakeSource)
	r := run(t, "get-versions", "--source", path, "web/db")
	if r.code != 0 || !strings.Contains(r.stdout, "Current version: v2") || !strings.Contains(r.stdout, "v1") {
		t.Fatalf("get-versions: %+v", r)
	}
	if strings.Contains(r.stdout, "secret-value") {
		t.Fatal("get-versions printed a value")
	}
	r = run(t, "get-versions", "--source", path, "-o", "json", "web/db")
	if r.code != 0 || !strings.Contains(r.stdout, `"currentVersion": "v2"`) {
		t.Fatalf("get-versions json: %+v", r)
	}
	if r := run(t, "get-versions", "--source", path, "web/missing"); r.code != 1 || !strings.Contains(r.stderr, "not_found") {
		t.Fatalf("missing key: %+v", r)
	}

	// A fake source from a file cannot keep the new version, so put refuses.
	Stdin = strings.NewReader("third-secret-value")
	defer func() { Stdin = os.Stdin }()
	r = run(t, "put", "--source", path, "web/db")
	if r.code != 1 || !strings.Contains(r.stderr, "would be lost") || strings.Contains(r.stdout+r.stderr, "third-secret-value") {
		t.Fatalf("put: %+v", r)
	}
	valueFile := filepath.Join(t.TempDir(), "value")
	writeFile(t, valueFile, "from-file")
	Stdin = strings.NewReader("")
	if r := run(t, "put", "--source", path, "web/db"); r.code != 1 || !strings.Contains(r.stderr, "empty") {
		t.Fatalf("empty put: %+v", r)
	}
	if r := run(t, "put", "web/db", "-f", valueFile); r.code != 1 || !strings.Contains(r.stderr, "--source is required") {
		t.Fatalf("no source: %+v", r)
	}
}

func TestSourceFileErrors(t *testing.T) {
	dir := t.TempDir()
	none := filepath.Join(dir, "none.yaml")
	writeFile(t, none, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: x\n")
	if r := run(t, "get-versions", "--source", none, "k"); r.code != 1 || !strings.Contains(r.stderr, "no SecretSource") {
		t.Fatalf("%+v", r)
	}
	two := filepath.Join(dir, "two.yaml")
	writeFile(t, two, fakeSource+"---\n"+fakeSource)
	if r := run(t, "get-versions", "--source", two, "k"); r.code != 1 || !strings.Contains(r.stderr, "more than one") {
		t.Fatalf("%+v", r)
	}
}

func TestSourceByName(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	spec := v1alpha1.SecretSourceSpec{Provider: v1alpha1.ProviderSpec{Fake: &v1alpha1.FakeProvider{Data: []v1alpha1.FakeEntry{{Key: "k", Value: "v", Version: "7"}}}}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		&v1alpha1.SecretSource{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "web"}, Spec: spec},
		&v1alpha1.ClusterSecretSource{ObjectMeta: metav1.ObjectMeta{Name: "shared"}, Spec: spec},
	).Build()
	var gotContext string
	newKubeClient = func(_, kubeContext string) (client.Client, error) {
		gotContext = kubeContext
		return c, nil
	}
	defer func() { newKubeClient = defaultKubeClient }()

	r := run(t, "get-versions", "--context", "test", "--namespace", "web", "--source", "demo", "k")
	if r.code != 0 || !strings.Contains(r.stdout, "Current version: 7") || gotContext != "test" {
		t.Fatalf("by name: %+v", r)
	}
	if r := run(t, "get-versions", "--source", "ClusterSecretSource/shared", "k"); r.code != 0 {
		t.Fatalf("cluster source: %+v", r)
	}
	if r := run(t, "get-versions", "--source", "SecretSource/missing", "k"); r.code != 1 || !strings.Contains(r.stderr, "missing") {
		t.Fatalf("missing source: %+v", r)
	}
	if r := run(t, "get-versions", "--source", "Bogus/x", "k"); r.code != 1 || !strings.Contains(r.stderr, "unknown source kind") {
		t.Fatalf("bad kind: %+v", r)
	}
}

func TestPutSavesFakeVersionInCluster(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	spec := func() v1alpha1.SecretSourceSpec {
		return v1alpha1.SecretSourceSpec{Provider: v1alpha1.ProviderSpec{Fake: &v1alpha1.FakeProvider{Data: []v1alpha1.FakeEntry{{Key: "k", Value: "old-secret-value", Version: "1"}}}}}
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		&v1alpha1.SecretSource{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "web"}, Spec: spec()},
		&v1alpha1.ClusterSecretSource{ObjectMeta: metav1.ObjectMeta{Name: "shared"}, Spec: spec()},
	).Build()
	newKubeClient = func(string, string) (client.Client, error) { return c, nil }
	defer func() { newKubeClient = defaultKubeClient }()
	defer func() { Stdin = os.Stdin }()

	Stdin = strings.NewReader("new-secret-value")
	r := run(t, "put", "--source", "ClusterSecretSource/shared", "k")
	if r.code != 0 || !strings.Contains(r.stdout, "Wrote version 2 of k") || strings.Contains(r.stdout+r.stderr, "new-secret-value") {
		t.Fatalf("cluster put: %+v", r)
	}
	var shared v1alpha1.ClusterSecretSource
	if err := c.Get(context.Background(), client.ObjectKey{Name: "shared"}, &shared); err != nil {
		t.Fatal(err)
	}
	data := shared.Spec.Provider.Fake.Data
	if len(data) != 2 || data[1] != (v1alpha1.FakeEntry{Key: "k", Value: "new-secret-value", Version: "2"}) {
		t.Fatalf("cluster source data: %+v", data)
	}

	// A second put builds on the saved version.
	Stdin = strings.NewReader("third-secret-value")
	if r := run(t, "put", "--source", "ClusterSecretSource/shared", "k"); r.code != 0 || !strings.Contains(r.stdout, "Wrote version 3") {
		t.Fatalf("second put: %+v", r)
	}
	if r := run(t, "get-versions", "--source", "ClusterSecretSource/shared", "k"); r.code != 0 || !strings.Contains(r.stdout, "Current version: 3") {
		t.Fatalf("versions after put: %+v", r)
	}

	Stdin = strings.NewReader("ns-secret-value")
	if r := run(t, "put", "--namespace", "web", "--source", "SecretSource/demo", "other"); r.code != 0 || !strings.Contains(r.stdout, "Wrote version 1 of other") {
		t.Fatalf("namespaced put: %+v", r)
	}
	var demo v1alpha1.SecretSource
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "web", Name: "demo"}, &demo); err != nil {
		t.Fatal(err)
	}
	if got := demo.Spec.Provider.Fake.Data; len(got) != 2 || got[1].Key != "other" || got[1].Version != "1" {
		t.Fatalf("namespaced source data: %+v", got)
	}
}

func TestLazyCredentialsReportsMissingCluster(t *testing.T) {
	newKubeClient = func(string, string) (client.Client, error) { return nil, os.ErrNotExist }
	defer func() { newKubeClient = defaultKubeClient }()
	l := &lazyCredentials{k: &cluster{flags: &sourceFlags{kubeconfig: new(string), kubeContext: new(string)}}, namespace: "web"}
	if _, err := l.SecretKey(context.Background(), "s", "k"); err == nil || !strings.Contains(err.Error(), "cluster access") {
		t.Fatalf("SecretKey: %v", err)
	}
	if _, err := l.ServiceAccountToken(context.Background(), "sa", nil); err == nil {
		t.Fatal("ServiceAccountToken should fail")
	}
	if _, err := l.ServiceAccountAnnotations(context.Background(), "sa"); err == nil {
		t.Fatal("ServiceAccountAnnotations should fail")
	}
}

func TestIdentityFileErrors(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.txt")
	writeFile(t, bad, "not a key\n")
	if _, err := loadIdentities([]string{bad}); err == nil {
		t.Fatal("want parse error")
	}
	if _, err := loadIdentities([]string{filepath.Join(dir, "missing")}); err == nil {
		t.Fatal("want missing file error")
	}
	id, _ := age.GenerateX25519Identity()
	good := filepath.Join(dir, "good.txt")
	writeFile(t, good, id.String()+"\n")
	ids, err := loadIdentities([]string{good, good})
	if err != nil || len(ids) != 2 {
		t.Fatalf("%v %d", err, len(ids))
	}
}
