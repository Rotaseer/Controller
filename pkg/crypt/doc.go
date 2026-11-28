package crypt

import (
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
)

// segment is one step in a key path: a mapping key or a list index.
type segment struct {
	key   string
	index bool
	n     int
}

type keyPath []segment

func (p keyPath) child(key string) keyPath {
	out := make(keyPath, len(p), len(p)+1)
	copy(out, p)
	return append(out, segment{key: key})
}

func (p keyPath) item(n int) keyPath {
	out := make(keyPath, len(p), len(p)+1)
	copy(out, p)
	return append(out, segment{index: true, n: n})
}

// String renders the path for error messages, such as db.hosts[0].
func (p keyPath) String() string {
	var b strings.Builder
	for i, s := range p {
		if s.index {
			b.WriteString("[" + strconv.Itoa(s.n) + "]")
			continue
		}
		if i > 0 {
			b.WriteByte('.')
		}
		b.WriteString(s.key)
	}
	if b.Len() == 0 {
		return "(root)"
	}
	return b.String()
}

// appendEncoded writes an unambiguous encoding of the path.
func (p keyPath) appendEncoded(b []byte) []byte {
	b = binary.AppendUvarint(b, uint64(len(p)))
	for _, s := range p {
		if s.index {
			b = append(b, 'i')
			b = binary.AppendUvarint(b, uint64(s.n))
			continue
		}
		b = append(b, 'k')
		b = appendField(b, []byte(s.key))
	}
	return b
}

// leaf is one scalar value in a document.
type leaf struct {
	path  keyPath
	value string
	// typ is str, int, float, bool or time. For a shape leaf it is map, list
	// or null.
	typ string
	set func(value, typ string) error
	// shape marks a map, a list or a null. It goes into the MAC so added
	// empty entries are caught, but it is never encrypted.
	shape bool
}

// shapeLeaf records a map or list with its length, or a null.
func shapeLeaf(path keyPath, typ string, length int) leaf {
	value := ""
	if typ != "null" {
		value = strconv.Itoa(length)
	}
	return leaf{path: path, typ: typ, value: value, shape: true}
}

type document interface {
	metadata() (*Metadata, bool, error)
	setMetadata(*Metadata) error
	removeMetadata()
	leaves() ([]leaf, error)
	marshal() ([]byte, error)
}

func parse(data []byte, format Format) (document, error) {
	switch format {
	case FormatYAML:
		return parseYAML(data)
	case FormatJSON:
		return parseJSON(data)
	case FormatDotenv:
		return parseDotenv(data)
	}
	return nil, fmt.Errorf("unsupported format %s", format)
}
