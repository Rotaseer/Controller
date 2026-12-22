package crypt

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const dotenvMetaPrefix = "# rotaseer:"

var (
	dotenvKey  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
	dotenvSafe = regexp.MustCompile(`^[A-Za-z0-9_./:@%+,=\[\]-]*$`)
)

type dotenvLine struct {
	// raw is kept for blank lines and comments.
	raw     string
	entry   bool
	export  bool
	key     string
	value   string
	comment string
}

type dotenvDoc struct {
	lines []*dotenvLine
	meta  []string
}

func parseDotenv(data []byte) (*dotenvDoc, error) {
	d := &dotenvDoc{}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return d, nil
	}
	seen := map[string]bool{}
	for i, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, dotenvMetaPrefix) {
			d.meta = append(d.meta, strings.TrimPrefix(trimmed, dotenvMetaPrefix))
			continue
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			d.lines = append(d.lines, &dotenvLine{raw: line})
			continue
		}
		l, err := parseDotenvEntry(trimmed)
		if err != nil {
			return nil, fmt.Errorf("dotenv: line %d: %w", i+1, err)
		}
		if seen[l.key] {
			return nil, fmt.Errorf("dotenv: line %d: duplicate key %s", i+1, l.key)
		}
		seen[l.key] = true
		d.lines = append(d.lines, l)
	}
	return d, nil
}

func parseDotenvEntry(s string) (*dotenvLine, error) {
	l := &dotenvLine{entry: true}
	if rest, ok := strings.CutPrefix(s, "export "); ok {
		l.export = true
		s = strings.TrimSpace(rest)
	}
	key, rest, ok := strings.Cut(s, "=")
	if !ok {
		return nil, errors.New("expected KEY=VALUE")
	}
	key = strings.TrimSpace(key)
	if !dotenvKey.MatchString(key) {
		return nil, errors.New("invalid key name")
	}
	l.key = key
	rest = strings.TrimLeft(rest, " \t")
	var after string
	switch {
	case strings.HasPrefix(rest, `"`):
		v, n, err := unquoteDouble(rest)
		if err != nil {
			return nil, err
		}
		l.value, after = v, rest[n:]
	case strings.HasPrefix(rest, "'"):
		end := strings.IndexByte(rest[1:], '\'')
		if end < 0 {
			return nil, errors.New("unterminated single quote")
		}
		l.value, after = rest[1:end+1], rest[end+2:]
	default:
		v := rest
		if i := strings.Index(v, " #"); i >= 0 {
			v, after = v[:i], v[i:]
		}
		l.value = strings.TrimSpace(v)
	}
	after = strings.TrimSpace(after)
	if after != "" {
		if !strings.HasPrefix(after, "#") {
			return nil, errors.New("unexpected text after the value")
		}
		l.comment = after
	}
	return l, nil
}

// unquoteDouble reads a double-quoted value and returns it and the number
// of bytes used, including both quotes.
func unquoteDouble(s string) (string, int, error) {
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"':
			return b.String(), i + 1, nil
		case '\\':
			if i+1 >= len(s) {
				return "", 0, errors.New("unterminated double quote")
			}
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case '\\', '"':
				b.WriteByte(s[i])
			default:
				// Like other dotenv parsers, keep the backslash of an unknown escape.
				b.WriteByte('\\')
				b.WriteByte(s[i])
			}
		default:
			b.WriteByte(c)
		}
	}
	return "", 0, errors.New("unterminated double quote")
}

func quoteDotenv(v string) string {
	if dotenvSafe.MatchString(v) {
		return v
	}
	if !strings.ContainsAny(v, "'\n\r") {
		return "'" + v + "'"
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
	return `"` + r.Replace(v) + `"`
}

func (d *dotenvDoc) metadata() (*Metadata, bool, error) {
	if len(d.meta) == 0 {
		return nil, false, nil
	}
	m := &Metadata{}
	var haveVersion bool
	for _, line := range d.meta {
		name, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil, false, errors.New("dotenv: invalid metadata line")
		}
		switch name {
		case "version":
			v, err := strconv.Atoi(value)
			if err != nil {
				return nil, false, errors.New("dotenv: invalid metadata version")
			}
			m.Version, haveVersion = v, true
		case "last_modified":
			m.LastModified = value
		case "encrypted_regex":
			m.EncryptedRegex = value
		case "mac":
			m.MAC = value
		case "recipient":
			r, enc, ok := strings.Cut(value, ",")
			if !ok {
				return nil, false, errors.New("dotenv: invalid recipient line")
			}
			m.Recipients = append(m.Recipients, Recipient{Recipient: r, Enc: enc})
		default:
			return nil, false, fmt.Errorf("dotenv: unknown metadata field %q", name)
		}
	}
	if !haveVersion {
		return nil, false, errors.New("dotenv: metadata has no version")
	}
	return m, true, nil
}

func (d *dotenvDoc) setMetadata(m *Metadata) error {
	if strings.ContainsAny(m.EncryptedRegex, "\n\r") {
		return errors.New("dotenv: encrypted regex must be one line")
	}
	d.meta = []string{
		"version=" + strconv.Itoa(m.Version),
		"last_modified=" + m.LastModified,
	}
	if m.EncryptedRegex != "" {
		d.meta = append(d.meta, "encrypted_regex="+m.EncryptedRegex)
	}
	d.meta = append(d.meta, "mac="+m.MAC)
	for _, r := range m.Recipients {
		d.meta = append(d.meta, "recipient="+r.Recipient+","+r.Enc)
	}
	return nil
}

func (d *dotenvDoc) removeMetadata() { d.meta = nil }

func (d *dotenvDoc) leaves() ([]leaf, error) {
	var out []leaf
	for _, l := range d.lines {
		if !l.entry {
			continue
		}
		line := l
		out = append(out, leaf{path: keyPath{{key: l.key}}, value: l.value, typ: "str", set: func(value, typ string) error {
			if typ != "str" {
				return errors.New("dotenv values are strings")
			}
			line.value = value
			return nil
		}})
	}
	return out, nil
}

func (d *dotenvDoc) marshal() ([]byte, error) {
	var b strings.Builder
	for _, l := range d.lines {
		if !l.entry {
			b.WriteString(l.raw + "\n")
			continue
		}
		if l.export {
			b.WriteString("export ")
		}
		b.WriteString(l.key + "=" + quoteDotenv(l.value))
		if l.comment != "" {
			b.WriteString(" " + l.comment)
		}
		b.WriteByte('\n')
	}
	for _, m := range d.meta {
		b.WriteString(dotenvMetaPrefix + m + "\n")
	}
	return []byte(b.String()), nil
}
