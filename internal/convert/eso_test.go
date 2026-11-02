package convert

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/riseagain-digital/rotaseer/api/v1alpha1"
)

var update = flag.Bool("update", false, "rewrite golden files")

func render(res *Result) []byte {
	var b bytes.Buffer
	b.Write(res.YAML)
	b.WriteString("# issues\n")
	for _, i := range res.Issues {
		b.WriteString("# " + i.String() + "\n")
	}
	return b.Bytes()
}

func TestGolden(t *testing.T) {
	inputs, err := filepath.Glob("testdata/*.in.yaml")
	if err != nil || len(inputs) == 0 {
		t.Fatalf("no inputs: %v", err)
	}
	for _, in := range inputs {
		name := strings.TrimSuffix(filepath.Base(in), ".in.yaml")
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(in)
			if err != nil {
				t.Fatal(err)
			}
			res, err := ESO(data)
			if err != nil {
				t.Fatal(err)
			}
			got := render(res)
			golden := filepath.Join("testdata", name+".golden.yaml")
			if *update {
				if err := os.WriteFile(golden, got, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v (run go test -update)", err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("output differs from %s\n got:\n%s", golden, got)
			}
			// Every converted object must be valid for the controller.
			for _, doc := range strings.Split(string(res.YAML), "\n---\n") {
				if !strings.Contains(doc, "kind: SyncedSecret") {
					continue
				}
				var s v1alpha1.SyncedSecret
				if err := yaml.Unmarshal([]byte(doc), &s); err != nil {
					t.Fatal(err)
				}
				if err := s.Spec.Validate(); err != nil {
					t.Fatalf("invalid SyncedSecret %s: %v", s.Name, err)
				}
			}
		})
	}
}

func TestDeterministic(t *testing.T) {
	data, err := os.ReadFile("testdata/datafrom.in.yaml")
	if err != nil {
		t.Fatal(err)
	}
	first, _ := ESO(data)
	for range 20 {
		again, _ := ESO(data)
		if !bytes.Equal(render(first), render(again)) {
			t.Fatal("output changes between runs")
		}
	}
}

func TestKindList(t *testing.T) {
	in := `apiVersion: v1
kind: List
items:
  - apiVersion: external-secrets.io/v1
    kind: ExternalSecret
    metadata: {name: a, namespace: n}
    spec:
      secretStoreRef: {name: s}
      dataFrom:
        - extract: {key: k}
`
	res, err := ESO([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if res.Converted != 1 || !strings.Contains(string(res.YAML), "kind: SyncedSecret") {
		t.Fatalf("unexpected result %+v\n%s", res, res.YAML)
	}
}

func TestBadInput(t *testing.T) {
	if _, err := ESO([]byte("a: [")); err == nil {
		t.Fatal("want parse error")
	}
	res, err := ESO([]byte(""))
	if err != nil || len(res.YAML) != 0 {
		t.Fatalf("empty input: %v %q", err, res.YAML)
	}
}
