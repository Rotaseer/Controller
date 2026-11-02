package crypt

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"go.yaml.in/yaml/v3"
)

type yamlDoc struct {
	root *yaml.Node
}

func parseYAML(data []byte) (*yamlDoc, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("yaml: file is empty")
		}
		return nil, fmt.Errorf("yaml: %w", err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("yaml: only one document per file is supported")
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("yaml: the top level must be a mapping")
	}
	return &yamlDoc{root: &doc}, nil
}

func (d *yamlDoc) top() *yaml.Node { return d.root.Content[0] }

func (d *yamlDoc) metaIndex() int {
	top := d.top()
	for i := 0; i+1 < len(top.Content); i += 2 {
		if top.Content[i].Value == MetadataKey {
			return i
		}
	}
	return -1
}

func (d *yamlDoc) metadata() (*Metadata, bool, error) {
	i := d.metaIndex()
	if i < 0 {
		return nil, false, nil
	}
	var m Metadata
	if err := d.top().Content[i+1].Decode(&m); err != nil {
		return nil, false, fmt.Errorf("yaml: invalid %s block: %w", MetadataKey, err)
	}
	return &m, true, nil
}

func (d *yamlDoc) setMetadata(m *Metadata) error {
	var v yaml.Node
	if err := v.Encode(m); err != nil {
		return err
	}
	d.removeMetadata()
	k := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: MetadataKey}
	top := d.top()
	top.Content = append(top.Content, k, &v)
	return nil
}

func (d *yamlDoc) removeMetadata() {
	if i := d.metaIndex(); i >= 0 {
		top := d.top()
		top.Content = append(top.Content[:i], top.Content[i+2:]...)
	}
}

func (d *yamlDoc) leaves() ([]leaf, error) {
	var out []leaf
	err := yamlWalk(d.top(), nil, true, &out)
	return out, err
}

func yamlWalk(n *yaml.Node, path keyPath, top bool, out *[]leaf) error {
	switch n.Kind {
	case yaml.AliasNode:
		return fmt.Errorf("yaml: aliases are not supported (at %s)", path)
	case yaml.MappingNode:
		*out = append(*out, shapeLeaf(path, "map", len(n.Content)/2))
		seen := map[string]bool{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if k.Kind != yaml.ScalarNode {
				return fmt.Errorf("yaml: complex keys are not supported (at %s)", path)
			}
			if top && k.Value == MetadataKey {
				return fmt.Errorf("yaml: the top-level key %q is reserved", MetadataKey)
			}
			if seen[k.Value] {
				return fmt.Errorf("yaml: duplicate key %s", path.child(k.Value))
			}
			seen[k.Value] = true
			if err := yamlWalk(v, path.child(k.Value), false, out); err != nil {
				return err
			}
		}
	case yaml.SequenceNode:
		*out = append(*out, shapeLeaf(path, "list", len(n.Content)))
		for i, item := range n.Content {
			if err := yamlWalk(item, path.item(i), false, out); err != nil {
				return err
			}
		}
	case yaml.ScalarNode:
		typ, ok := yamlType(n.ShortTag())
		if !ok {
			if n.ShortTag() == "!!null" {
				*out = append(*out, shapeLeaf(path, "null", 0))
				return nil
			}
			return fmt.Errorf("yaml: tag %s is not supported (at %s)", n.ShortTag(), path)
		}
		node := n
		*out = append(*out, leaf{path: path, value: n.Value, typ: typ, set: func(value, typ string) error {
			tag, ok := yamlTagFor(typ)
			if !ok {
				return fmt.Errorf("unknown value type %s", typ)
			}
			node.Tag = tag
			node.Value = value
			node.Style = 0
			if typ == "str" && strings.Contains(value, "\n") {
				node.Style = yaml.LiteralStyle
			}
			return nil
		}})
	}
	return nil
}

func yamlType(tag string) (string, bool) {
	switch tag {
	case "!!str":
		return "str", true
	case "!!int":
		return "int", true
	case "!!float":
		return "float", true
	case "!!bool":
		return "bool", true
	case "!!timestamp":
		return "time", true
	}
	return "", false
}

func yamlTagFor(typ string) (string, bool) {
	switch typ {
	case "str":
		return "!!str", true
	case "int":
		return "!!int", true
	case "float":
		return "!!float", true
	case "bool":
		return "!!bool", true
	case "time":
		return "!!timestamp", true
	}
	return "", false
}

func (d *yamlDoc) marshal() ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(d.root); err != nil {
		return nil, fmt.Errorf("yaml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("yaml: %w", err)
	}
	return buf.Bytes(), nil
}
