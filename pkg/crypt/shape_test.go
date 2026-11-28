package crypt

import (
	"errors"
	"testing"

	"filippo.io/age"
	"go.yaml.in/yaml/v3"
)

const policyYAML = `kind: NetworkPolicy
spec:
  podSelector:
    matchLabels:
      app: api
  ingress:
    - from:
        - podSelector:
            matchLabels:
              app: web
stringData:
  password: hunter2
`

const policyJSON = `{"kind": "NetworkPolicy", "spec": {"ingress": [{"from": [{"podSelector": {"matchLabels": {"app": "web"}}}]}]}, "stringData": {"password": "hunter2"}}`

func yamlChild(n *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func yamlKey(n *yaml.Node, key string, value *yaml.Node) {
	n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
}

func jsonChild(n *jsonNode, key string) *jsonNode {
	for i, k := range n.keys {
		if k == key {
			return n.values[i]
		}
	}
	return nil
}

func jsonKey(n *jsonNode, key string, value *jsonNode) {
	n.keys = append(n.keys, key)
	n.values = append(n.values, value)
}

func TestMACCoversShapes(t *testing.T) {
	id := newIdentity(t)
	ids := []age.Identity{id}
	opts := EncryptOptions{Recipients: []string{id.Recipient().String()}, EncryptedRegex: "^(data|stringData)$", Now: fixedNow}

	yamlCases := map[string]func(top *yaml.Node){
		"added null": func(top *yaml.Node) {
			yamlKey(top, "extra", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"})
		},
		"added empty map": func(top *yaml.Node) {
			yamlKey(yamlChild(top, "spec"), "egress", &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"})
		},
		"added empty list": func(top *yaml.Node) {
			yamlKey(yamlChild(top, "spec"), "egress", &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"})
		},
		"appended empty item": func(top *yaml.Node) {
			ingress := yamlChild(yamlChild(top, "spec"), "ingress")
			ingress.Content = append(ingress.Content, &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"})
		},
		"emptied map": func(top *yaml.Node) { yamlChild(yamlChild(top, "spec"), "podSelector").Content = nil },
	}
	enc, err := Encrypt([]byte(policyYAML), FormatYAML, opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Decrypt(enc, FormatYAML, ids); err != nil {
		t.Fatalf("clean yaml: %v", err)
	}
	for name, mutate := range yamlCases {
		t.Run("yaml "+name, func(t *testing.T) {
			doc, err := parseYAML(enc)
			if err != nil {
				t.Fatal(err)
			}
			mutate(doc.top())
			bad, err := doc.marshal()
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := Decrypt(bad, FormatYAML, ids); !errors.Is(err, ErrMACMismatch) {
				t.Fatalf("want ErrMACMismatch, got %v\n%s", err, bad)
			}
		})
	}

	jsonCases := map[string]func(root *jsonNode){
		"added null":       func(root *jsonNode) { jsonKey(root, "extra", &jsonNode{kind: jsonNull}) },
		"added empty map":  func(root *jsonNode) { jsonKey(jsonChild(root, "spec"), "egress", &jsonNode{kind: jsonObject}) },
		"added empty list": func(root *jsonNode) { jsonKey(jsonChild(root, "spec"), "egress", &jsonNode{kind: jsonArray}) },
		"appended empty item": func(root *jsonNode) {
			ingress := jsonChild(jsonChild(root, "spec"), "ingress")
			ingress.values = append(ingress.values, &jsonNode{kind: jsonObject})
		},
	}
	encJSON, err := Encrypt([]byte(policyJSON), FormatJSON, opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Decrypt(encJSON, FormatJSON, ids); err != nil {
		t.Fatalf("clean json: %v", err)
	}
	for name, mutate := range jsonCases {
		t.Run("json "+name, func(t *testing.T) {
			doc, err := parseJSON(encJSON)
			if err != nil {
				t.Fatal(err)
			}
			mutate(doc.root)
			bad, err := doc.marshal()
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := Decrypt(bad, FormatJSON, ids); !errors.Is(err, ErrMACMismatch) {
				t.Fatalf("want ErrMACMismatch, got %v\n%s", err, bad)
			}
		})
	}
}
