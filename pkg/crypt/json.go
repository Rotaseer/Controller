package crypt

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

type jsonKind int

const (
	jsonObject jsonKind = iota
	jsonArray
	jsonString
	jsonNumber
	jsonBool
	jsonNull
)

// jsonNode keeps object key order, which encoding/json maps do not.
type jsonNode struct {
	kind   jsonKind
	keys   []string
	values []*jsonNode
	text   string
}

type jsonDoc struct {
	root *jsonNode
}

func parseJSON(data []byte) (*jsonDoc, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	root, err := jsonRead(dec)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("json: file is empty")
		}
		return nil, fmt.Errorf("json: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("json: unexpected data after the top-level value")
	}
	if root.kind != jsonObject {
		return nil, errors.New("json: the top level must be an object")
	}
	return &jsonDoc{root: root}, nil
}

func jsonRead(dec *json.Decoder) (*jsonNode, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	return jsonFromToken(dec, tok)
}

func jsonFromToken(dec *json.Decoder, tok json.Token) (*jsonNode, error) {
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			n := &jsonNode{kind: jsonObject}
			seen := map[string]bool{}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, ok := kt.(string)
				if !ok {
					return nil, errors.New("object key is not a string")
				}
				if seen[key] {
					return nil, fmt.Errorf("duplicate key %q", key)
				}
				seen[key] = true
				v, err := jsonRead(dec)
				if err != nil {
					return nil, err
				}
				n.keys = append(n.keys, key)
				n.values = append(n.values, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return n, nil
		case '[':
			n := &jsonNode{kind: jsonArray}
			for dec.More() {
				v, err := jsonRead(dec)
				if err != nil {
					return nil, err
				}
				n.values = append(n.values, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return n, nil
		}
		return nil, fmt.Errorf("unexpected %v", t)
	case string:
		return &jsonNode{kind: jsonString, text: t}, nil
	case json.Number:
		return &jsonNode{kind: jsonNumber, text: t.String()}, nil
	case bool:
		if t {
			return &jsonNode{kind: jsonBool, text: "true"}, nil
		}
		return &jsonNode{kind: jsonBool, text: "false"}, nil
	case nil:
		return &jsonNode{kind: jsonNull}, nil
	}
	return nil, fmt.Errorf("unexpected token %v", tok)
}

func (d *jsonDoc) metaIndex() int {
	for i, k := range d.root.keys {
		if k == MetadataKey {
			return i
		}
	}
	return -1
}

func (d *jsonDoc) metadata() (*Metadata, bool, error) {
	i := d.metaIndex()
	if i < 0 {
		return nil, false, nil
	}
	var buf bytes.Buffer
	jsonWrite(&buf, d.root.values[i], "")
	var m Metadata
	if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
		return nil, false, fmt.Errorf("json: invalid %s block: %w", MetadataKey, err)
	}
	return &m, true, nil
}

func (d *jsonDoc) setMetadata(m *Metadata) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	n, err := jsonRead(dec)
	if err != nil {
		return err
	}
	d.removeMetadata()
	d.root.keys = append(d.root.keys, MetadataKey)
	d.root.values = append(d.root.values, n)
	return nil
}

func (d *jsonDoc) removeMetadata() {
	if i := d.metaIndex(); i >= 0 {
		d.root.keys = append(d.root.keys[:i], d.root.keys[i+1:]...)
		d.root.values = append(d.root.values[:i], d.root.values[i+1:]...)
	}
}

func (d *jsonDoc) leaves() ([]leaf, error) {
	out := []leaf{shapeLeaf(nil, "map", len(d.root.keys))}
	for i, k := range d.root.keys {
		if k == MetadataKey {
			return nil, fmt.Errorf("json: the top-level key %q is reserved", MetadataKey)
		}
		jsonWalk(d.root.values[i], keyPath{{key: k}}, &out)
	}
	return out, nil
}

func jsonWalk(n *jsonNode, path keyPath, out *[]leaf) {
	switch n.kind {
	case jsonObject:
		*out = append(*out, shapeLeaf(path, "map", len(n.keys)))
		for i, k := range n.keys {
			jsonWalk(n.values[i], path.child(k), out)
		}
	case jsonArray:
		*out = append(*out, shapeLeaf(path, "list", len(n.values)))
		for i, v := range n.values {
			jsonWalk(v, path.item(i), out)
		}
	case jsonNull:
		*out = append(*out, shapeLeaf(path, "null", 0))
	default:
		node := n
		*out = append(*out, leaf{path: path, value: n.text, typ: jsonType(n), set: func(value, typ string) error {
			switch typ {
			case "str", "time":
				node.kind = jsonString
			case "int", "float":
				if !json.Valid([]byte(value)) || strings.ContainsAny(value[:1], "\"[{tfn") {
					return errors.New("not a JSON number")
				}
				node.kind = jsonNumber
			case "bool":
				if value != "true" && value != "false" {
					return errors.New("not a JSON boolean")
				}
				node.kind = jsonBool
			default:
				return fmt.Errorf("unknown value type %s", typ)
			}
			node.text = value
			return nil
		}})
	}
}

func jsonType(n *jsonNode) string {
	switch n.kind {
	case jsonNumber:
		if strings.ContainsAny(n.text, ".eE") {
			return "float"
		}
		return "int"
	case jsonBool:
		return "bool"
	}
	return "str"
}

func (d *jsonDoc) marshal() ([]byte, error) {
	var buf bytes.Buffer
	jsonWrite(&buf, d.root, "")
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

func jsonWrite(buf *bytes.Buffer, n *jsonNode, indent string) {
	inner := indent + "  "
	switch n.kind {
	case jsonObject:
		if len(n.keys) == 0 {
			buf.WriteString("{}")
			return
		}
		buf.WriteString("{\n")
		for i, k := range n.keys {
			buf.WriteString(inner)
			writeJSONString(buf, k)
			buf.WriteString(": ")
			jsonWrite(buf, n.values[i], inner)
			if i < len(n.keys)-1 {
				buf.WriteByte(',')
			}
			buf.WriteByte('\n')
		}
		buf.WriteString(indent + "}")
	case jsonArray:
		if len(n.values) == 0 {
			buf.WriteString("[]")
			return
		}
		buf.WriteString("[\n")
		for i, v := range n.values {
			buf.WriteString(inner)
			jsonWrite(buf, v, inner)
			if i < len(n.values)-1 {
				buf.WriteByte(',')
			}
			buf.WriteByte('\n')
		}
		buf.WriteString(indent + "]")
	case jsonString:
		writeJSONString(buf, n.text)
	case jsonNull:
		buf.WriteString("null")
	default:
		buf.WriteString(n.text)
	}
}

func writeJSONString(buf *bytes.Buffer, s string) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	buf.Write(bytes.TrimRight(b.Bytes(), "\n"))
}
