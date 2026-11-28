package provider

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

// These errors never include the data they were reading.
var (
	errNotObject        = errors.New("value is not a JSON object")
	errPropertyNotFound = errors.New("property not found")
)

// ExtractProperty returns one field of a JSON object. A string field is returned
// as is, any other field as compact JSON. A dotted name is read as a path when
// no top level field has that exact name.
func ExtractProperty(data []byte, property string) ([]byte, error) {
	object, err := decodeObject(data)
	if err != nil {
		return nil, err
	}
	if raw, ok := object[property]; ok {
		return fieldBytes(raw)
	}
	parts := strings.Split(property, ".")
	if len(parts) < 2 {
		return nil, errPropertyNotFound
	}
	current := object
	for i, part := range parts {
		raw, ok := current[part]
		if !ok {
			return nil, errPropertyNotFound
		}
		if i == len(parts)-1 {
			return fieldBytes(raw)
		}
		if current, err = decodeObject(raw); err != nil {
			return nil, errPropertyNotFound
		}
	}
	return nil, errPropertyNotFound
}

// SplitJSON turns a JSON object into one entry per top level field.
func SplitJSON(data []byte) (map[string][]byte, error) {
	object, err := decodeObject(data)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]byte, len(object))
	for name, raw := range object {
		value, err := fieldBytes(raw)
		if err != nil {
			return nil, err
		}
		out[name] = value
	}
	return out, nil
}

func decodeObject(data []byte) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errNotObject
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &object); err != nil {
		return nil, errNotObject
	}
	return object, nil
}

func fieldBytes(raw json.RawMessage) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(trimmed, &text); err != nil {
			return nil, errNotObject
		}
		return []byte(text), nil
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, trimmed); err != nil {
		return nil, errNotObject
	}
	return compact.Bytes(), nil
}
