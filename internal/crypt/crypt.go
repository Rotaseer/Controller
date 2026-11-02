// Package crypt encrypts the values of YAML, JSON and dotenv files while
// keeping keys and structure readable.
//
// Each value is sealed with AES-256-GCM under a random per-file data key. The
// key path and value type are bound as additional data, so a value cannot be
// moved to another key. The data key is wrapped with age for one or more
// recipients. A keyed MAC over every value and over the shape of every map,
// list and null detects removed, added or edited entries.
package crypt

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"filippo.io/age"
)

// MetadataKey is the top-level key that holds the metadata block.
const MetadataKey = "rotaseer"

// FormatVersion is the version written to new files.
const FormatVersion = 1

const (
	dataKeySize = 32
	nonceSize   = 12
	tagSize     = 16
)

var (
	// ErrNotEncrypted means the input has no metadata block.
	ErrNotEncrypted = errors.New("file is not encrypted by rotaseer")
	// ErrAlreadyEncrypted means the input already has a metadata block.
	ErrAlreadyEncrypted = errors.New("file is already encrypted")
	// ErrNoIdentity means none of the identities can unwrap the data key.
	ErrNoIdentity = errors.New("no identity matches any recipient of this file")
	// ErrMACMismatch means the values do not match the stored MAC.
	ErrMACMismatch = errors.New("MAC mismatch: the file was changed outside rotaseer")
)

// Format is a supported file format.
type Format int

const (
	// FormatUnknown is the zero value.
	FormatUnknown Format = iota
	// FormatYAML is a single YAML document with a mapping at the top.
	FormatYAML
	// FormatJSON is a JSON object.
	FormatJSON
	// FormatDotenv is KEY=VALUE lines.
	FormatDotenv
)

func (f Format) String() string {
	switch f {
	case FormatYAML:
		return "yaml"
	case FormatJSON:
		return "json"
	case FormatDotenv:
		return "dotenv"
	}
	return "unknown"
}

// ParseFormat reads a format name such as yaml, json or dotenv.
func ParseFormat(name string) (Format, error) {
	switch strings.ToLower(name) {
	case "yaml", "yml":
		return FormatYAML, nil
	case "json":
		return FormatJSON, nil
	case "dotenv", "env":
		return FormatDotenv, nil
	}
	return FormatUnknown, fmt.Errorf("unknown format %q, use yaml, json or dotenv", name)
}

// FormatFromPath picks the format from the file name.
func FormatFromPath(path string) (Format, error) {
	base := strings.ToLower(filepath.Base(path))
	switch ext := filepath.Ext(base); ext {
	case ".yaml", ".yml":
		return FormatYAML, nil
	case ".json":
		return FormatJSON, nil
	case ".env":
		return FormatDotenv, nil
	}
	if base == ".env" || strings.HasPrefix(base, ".env.") || strings.HasSuffix(base, ".env") {
		return FormatDotenv, nil
	}
	return FormatUnknown, fmt.Errorf("cannot tell the format of %s from its name, set --input-type", path)
}

// Recipient is one age recipient and its wrapped copy of the data key.
type Recipient struct {
	Recipient string `yaml:"recipient" json:"recipient"`
	Enc       string `yaml:"enc" json:"enc"`
}

// Metadata is the block stored next to the encrypted values.
type Metadata struct {
	Version        int         `yaml:"version" json:"version"`
	LastModified   string      `yaml:"lastModified" json:"lastModified"`
	EncryptedRegex string      `yaml:"encryptedRegex,omitempty" json:"encryptedRegex,omitempty"`
	MAC            string      `yaml:"mac" json:"mac"`
	Recipients     []Recipient `yaml:"recipients" json:"recipients"`
}

// RecipientNames returns the recipient strings in stored order.
func (m *Metadata) RecipientNames() []string {
	out := make([]string, 0, len(m.Recipients))
	for _, r := range m.Recipients {
		out = append(out, r.Recipient)
	}
	return out
}

// EncryptOptions controls Encrypt.
type EncryptOptions struct {
	// Recipients are age public keys, such as age1... strings.
	Recipients []string
	// EncryptedRegex limits encryption to values under a key that matches.
	// Empty means every value is encrypted.
	EncryptedRegex string
	// Now is used for lastModified. Defaults to time.Now.
	Now func() time.Time
	// Rand is the randomness source. Defaults to crypto/rand.
	Rand io.Reader
}

// ParseRecipient parses one age recipient string.
func ParseRecipient(s string) (age.Recipient, error) {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, "\n\r") {
		return nil, errors.New("empty or multi-line recipient")
	}
	rs, err := age.ParseRecipients(strings.NewReader(s))
	if err != nil {
		return nil, fmt.Errorf("invalid recipient: %w", err)
	}
	return rs[0], nil
}

// ParseIdentities reads an age identity file.
func ParseIdentities(r io.Reader) ([]age.Identity, error) {
	ids, err := age.ParseIdentities(r)
	if err != nil {
		return nil, fmt.Errorf("invalid identity file: %w", err)
	}
	return ids, nil
}

// Encrypt encrypts every selected value in plain and adds the metadata block.
func Encrypt(plain []byte, format Format, opts EncryptOptions) ([]byte, error) {
	if len(opts.Recipients) == 0 {
		return nil, errors.New("at least one recipient is required")
	}
	matcher, err := compileRegex(opts.EncryptedRegex)
	if err != nil {
		return nil, err
	}
	doc, err := parse(plain, format)
	if err != nil {
		return nil, err
	}
	if _, ok, err := doc.metadata(); err != nil {
		return nil, err
	} else if ok {
		return nil, ErrAlreadyEncrypted
	}
	random := opts.Rand
	if random == nil {
		random = rand.Reader
	}
	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}

	dataKey := make([]byte, dataKeySize)
	if _, err := io.ReadFull(random, dataKey); err != nil {
		return nil, fmt.Errorf("generate data key: %w", err)
	}
	defer wipe(dataKey)
	keys, err := deriveKeys(dataKey)
	if err != nil {
		return nil, err
	}
	defer keys.wipe()

	meta := &Metadata{
		Version:        FormatVersion,
		LastModified:   now().UTC().Format(time.RFC3339),
		EncryptedRegex: opts.EncryptedRegex,
	}
	seen := map[string]bool{}
	for _, raw := range opts.Recipients {
		name := strings.TrimSpace(raw)
		if seen[name] {
			continue
		}
		seen[name] = true
		rcpt, err := ParseRecipient(name)
		if err != nil {
			return nil, err
		}
		enc, err := wrapKey(dataKey, rcpt)
		if err != nil {
			return nil, err
		}
		meta.Recipients = append(meta.Recipients, Recipient{Recipient: name, Enc: enc})
	}

	leaves, err := doc.leaves()
	if err != nil {
		return nil, err
	}
	mac := newMAC(keys.mac, meta)
	for _, l := range leaves {
		encrypt := !l.shape && matcher.selects(l.path)
		mac.add(l, encrypt, l.value)
		if !encrypt {
			continue
		}
		sealed, err := keys.seal(random, l.path, l.typ, []byte(l.value))
		if err != nil {
			return nil, err
		}
		if err := l.set(sealed, "str"); err != nil {
			return nil, fmt.Errorf("value at %s: %w", l.path, err)
		}
	}
	meta.MAC = mac.sum()
	if err := doc.setMetadata(meta); err != nil {
		return nil, err
	}
	return doc.marshal()
}

// Decrypt checks and decrypts an encrypted file. It returns the plaintext
// file and the metadata that was stored in it.
func Decrypt(data []byte, format Format, identities []age.Identity) ([]byte, *Metadata, error) {
	doc, err := parse(data, format)
	if err != nil {
		return nil, nil, err
	}
	meta, ok, err := doc.metadata()
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, ErrNotEncrypted
	}
	if meta.Version != FormatVersion {
		return nil, nil, fmt.Errorf("unsupported format version %d", meta.Version)
	}
	matcher, err := compileRegex(meta.EncryptedRegex)
	if err != nil {
		return nil, nil, err
	}
	dataKey, err := unwrapKey(meta, identities)
	if err != nil {
		return nil, nil, err
	}
	defer wipe(dataKey)
	keys, err := deriveKeys(dataKey)
	if err != nil {
		return nil, nil, err
	}
	defer keys.wipe()

	doc.removeMetadata()
	leaves, err := doc.leaves()
	if err != nil {
		return nil, nil, err
	}
	mac := newMAC(keys.mac, meta)
	for _, l := range leaves {
		encrypted := !l.shape && matcher.selects(l.path)
		if !encrypted {
			mac.add(l, false, l.value)
			continue
		}
		if l.typ != "str" {
			return nil, nil, fmt.Errorf("value at %s is not encrypted", l.path)
		}
		ev, err := parseEncValue(l.value)
		if err != nil {
			return nil, nil, fmt.Errorf("value at %s: %w", l.path, err)
		}
		plain, err := keys.open(l.path, ev)
		if err != nil {
			return nil, nil, fmt.Errorf("value at %s failed authentication", l.path)
		}
		restored := leaf{path: l.path, typ: ev.typ}
		mac.add(restored, true, string(plain))
		if err := l.set(string(plain), ev.typ); err != nil {
			return nil, nil, fmt.Errorf("value at %s: %w", l.path, err)
		}
	}
	got, err := base64.StdEncoding.DecodeString(meta.MAC)
	if err != nil || !hmac.Equal(got, mac.raw()) {
		return nil, nil, ErrMACMismatch
	}
	out, err := doc.marshal()
	if err != nil {
		return nil, nil, err
	}
	return out, meta, nil
}

// ReadMetadata returns the metadata block without decrypting anything.
func ReadMetadata(data []byte, format Format) (*Metadata, error) {
	doc, err := parse(data, format)
	if err != nil {
		return nil, err
	}
	meta, ok, err := doc.metadata()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotEncrypted
	}
	return meta, nil
}

// IsEncrypted reports whether data has a rotaseer metadata block.
func IsEncrypted(data []byte, format Format) bool {
	_, err := ReadMetadata(data, format)
	return err == nil
}

func wrapKey(dataKey []byte, r age.Recipient) (string, error) {
	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, r)
	if err != nil {
		return "", fmt.Errorf("wrap data key: %w", err)
	}
	if _, err := w.Write(dataKey); err != nil {
		return "", fmt.Errorf("wrap data key: %w", err)
	}
	if err := w.Close(); err != nil {
		return "", fmt.Errorf("wrap data key: %w", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func unwrapKey(meta *Metadata, identities []age.Identity) ([]byte, error) {
	if len(identities) == 0 {
		return nil, errors.New("no identity given")
	}
	for _, r := range meta.Recipients {
		raw, err := base64.StdEncoding.DecodeString(r.Enc)
		if err != nil {
			continue
		}
		rd, err := age.Decrypt(bytes.NewReader(raw), identities...)
		if err != nil {
			continue
		}
		key, err := io.ReadAll(io.LimitReader(rd, dataKeySize+1))
		if err != nil || len(key) != dataKeySize {
			wipe(key)
			continue
		}
		return key, nil
	}
	return nil, ErrNoIdentity
}

type fileKeys struct {
	aead cipher.AEAD
	enc  []byte
	mac  []byte
}

func deriveKeys(dataKey []byte) (*fileKeys, error) {
	enc, err := hkdf.Key(sha256.New, dataKey, nil, "rotaseer v1 value encryption", 32)
	if err != nil {
		return nil, err
	}
	mac, err := hkdf.Key(sha256.New, dataKey, nil, "rotaseer v1 mac", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(enc)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &fileKeys{aead: aead, enc: enc, mac: mac}, nil
}

func (k *fileKeys) wipe() {
	wipe(k.enc)
	wipe(k.mac)
}

func (k *fileKeys) seal(random io.Reader, path keyPath, typ string, plain []byte) (string, error) {
	nonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(random, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	out := k.aead.Seal(nil, nonce, plain, additionalData(path, typ))
	ct, tag := out[:len(out)-tagSize], out[len(out)-tagSize:]
	return encValue{data: ct, iv: nonce, tag: tag, typ: typ}.String(), nil
}

func (k *fileKeys) open(path keyPath, ev encValue) ([]byte, error) {
	sealed := append(append([]byte{}, ev.data...), ev.tag...)
	return k.aead.Open(nil, ev.iv, sealed, additionalData(path, ev.typ))
}

func additionalData(path keyPath, typ string) []byte {
	var b []byte
	b = append(b, "rotaseer v1 value\x00"...)
	b = path.appendEncoded(b)
	b = appendField(b, []byte(typ))
	return b
}

// encValue is one sealed value as written in the file.
type encValue struct {
	data, iv, tag []byte
	typ           string
}

var encPattern = regexp.MustCompile(`^ENC\[AES256_GCM,data:([A-Za-z0-9+/=]*),iv:([A-Za-z0-9+/=]+),tag:([A-Za-z0-9+/=]+),type:(str|int|float|bool|time)\]$`)

func (e encValue) String() string {
	enc := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("ENC[AES256_GCM,data:%s,iv:%s,tag:%s,type:%s]", enc(e.data), enc(e.iv), enc(e.tag), e.typ)
}

func parseEncValue(s string) (encValue, error) {
	m := encPattern.FindStringSubmatch(s)
	if m == nil {
		return encValue{}, errors.New("not an encrypted value")
	}
	dec := base64.StdEncoding.DecodeString
	data, err1 := dec(m[1])
	iv, err2 := dec(m[2])
	tag, err3 := dec(m[3])
	if err := errors.Join(err1, err2, err3); err != nil {
		return encValue{}, errors.New("malformed encrypted value")
	}
	if len(iv) != nonceSize || len(tag) != tagSize {
		return encValue{}, errors.New("malformed encrypted value")
	}
	return encValue{data: data, iv: iv, tag: tag, typ: m[4]}, nil
}

// LooksEncrypted reports whether s has the encrypted value shape.
func LooksEncrypted(s string) bool {
	return encPattern.MatchString(s)
}

type fileMAC struct {
	h hash.Hash
}

func newMAC(key []byte, meta *Metadata) *fileMAC {
	m := &fileMAC{h: hmac.New(sha256.New, key)}
	var b []byte
	b = append(b, "rotaseer v1 mac\x00"...)
	b = appendField(b, []byte(fmt.Sprint(meta.Version)))
	b = appendField(b, []byte(meta.LastModified))
	b = appendField(b, []byte(meta.EncryptedRegex))
	b = binary.AppendUvarint(b, uint64(len(meta.Recipients)))
	for _, r := range meta.Recipients {
		b = appendField(b, []byte(r.Recipient))
	}
	m.h.Write(b)
	return m
}

func (m *fileMAC) add(l leaf, encrypted bool, plain string) {
	var b []byte
	b = l.path.appendEncoded(b)
	b = appendField(b, []byte(l.typ))
	if encrypted {
		b = append(b, 1)
	} else {
		b = append(b, 0)
	}
	b = appendField(b, []byte(plain))
	m.h.Write(b)
}

func (m *fileMAC) raw() []byte { return m.h.Sum(nil) }

func (m *fileMAC) sum() string { return base64.StdEncoding.EncodeToString(m.raw()) }

func appendField(b, field []byte) []byte {
	b = binary.AppendUvarint(b, uint64(len(field)))
	return append(b, field...)
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

type regexMatcher struct {
	re *regexp.Regexp
}

func compileRegex(expr string) (regexMatcher, error) {
	if expr == "" {
		return regexMatcher{}, nil
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return regexMatcher{}, fmt.Errorf("invalid encrypted regex: %w", err)
	}
	return regexMatcher{re: re}, nil
}

// selects reports whether a value at path must be encrypted. With a regex,
// a value is encrypted when any key on its path matches.
func (m regexMatcher) selects(path keyPath) bool {
	if m.re == nil {
		return true
	}
	for _, s := range path {
		if !s.index && m.re.MatchString(s.key) {
			return true
		}
	}
	return false
}
