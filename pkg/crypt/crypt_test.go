package crypt

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
)

func newIdentity(t *testing.T) *age.X25519Identity {
	t.Helper()
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func fixedNow() time.Time { return time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC) }

const yamlPlain = `# database settings
database:
  host: db.internal
  port: 5432
  password: s3cr3t-pa55
  ratio: 0.5
  enabled: true
  empty: ""
  nothing: null
  hosts:
    - a.internal
    - b.internal
  cert: |
    line one
    line two
note: "true"
`

const jsonPlain = `{
  "database": {
    "host": "db.internal",
    "port": 5432,
    "password": "s3cr3t-pa55",
    "ratio": 0.5,
    "enabled": true,
    "nothing": null,
    "hosts": [
      "a.internal",
      "b.internal"
    ],
    "html": "<a&b>"
  },
  "empty": {},
  "list": []
}
`

const dotenvPlain = `# app settings
export DB_HOST=db.internal
DB_PASSWORD="s3cr3t pa55 # not a comment"
API_TOKEN='tok$en'
MULTI="line one\nline two"
EMPTY=
PORT=5432 # the port

`

var formats = []struct {
	name   string
	format Format
	plain  string
	secret string
}{
	{"yaml", FormatYAML, yamlPlain, "s3cr3t-pa55"},
	{"json", FormatJSON, jsonPlain, "s3cr3t-pa55"},
	{"dotenv", FormatDotenv, dotenvPlain, "s3cr3t pa55"},
}

func encrypt(t *testing.T, plain string, f Format, recipients ...string) string {
	t.Helper()
	out, err := Encrypt([]byte(plain), f, EncryptOptions{Recipients: recipients, Now: fixedNow})
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	return string(out)
}

func TestRoundTrip(t *testing.T) {
	for _, tc := range formats {
		t.Run(tc.name, func(t *testing.T) {
			id := newIdentity(t)
			enc := encrypt(t, tc.plain, tc.format, id.Recipient().String())
			if strings.Contains(enc, tc.secret) || strings.Contains(enc, "db.internal") {
				t.Fatalf("plaintext found in encrypted output:\n%s", enc)
			}
			if !strings.Contains(enc, "ENC[AES256_GCM,data:") {
				t.Fatalf("no encrypted values:\n%s", enc)
			}
			if !IsEncrypted([]byte(enc), tc.format) {
				t.Fatal("IsEncrypted is false")
			}
			got, meta, err := Decrypt([]byte(enc), tc.format, []age.Identity{id})
			if err != nil {
				t.Fatalf("decrypt: %v", err)
			}
			if meta.Version != 1 || len(meta.Recipients) != 1 || meta.LastModified != "2026-11-02T10:00:00Z" {
				t.Fatalf("unexpected metadata %+v", meta)
			}
			want := tc.plain
			if tc.format == FormatDotenv {
				// Quoting is normalized and the trailing blank line is kept.
				want = "# app settings\nexport DB_HOST=db.internal\nDB_PASSWORD='s3cr3t pa55 # not a comment'\nAPI_TOKEN='tok$en'\nMULTI=\"line one\\nline two\"\nEMPTY=\nPORT=5432 # the port\n\n"
			}
			if string(got) != want {
				t.Fatalf("round trip mismatch\n got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

func TestEachValueHasFreshNonce(t *testing.T) {
	id := newIdentity(t)
	enc := encrypt(t, "a: same\nb: same\n", FormatYAML, id.Recipient().String())
	ivs := regexp.MustCompile(`iv:([^,]+)`).FindAllStringSubmatch(enc, -1)
	if len(ivs) != 2 || ivs[0][1] == ivs[1][1] {
		t.Fatalf("expected two different nonces, got %v", ivs)
	}
}

func TestWrongKeyFails(t *testing.T) {
	for _, tc := range formats {
		t.Run(tc.name, func(t *testing.T) {
			enc := encrypt(t, tc.plain, tc.format, newIdentity(t).Recipient().String())
			_, _, err := Decrypt([]byte(enc), tc.format, []age.Identity{newIdentity(t)})
			if !errors.Is(err, ErrNoIdentity) {
				t.Fatalf("want ErrNoIdentity, got %v", err)
			}
		})
	}
}

func TestTamperedValueFails(t *testing.T) {
	id := newIdentity(t)
	enc := encrypt(t, "password: hunter2-long-value\n", FormatYAML, id.Recipient().String())
	m := regexp.MustCompile(`data:([A-Za-z0-9+/=]+)`).FindStringSubmatchIndex(enc)
	b := []byte(enc)
	// Flip one base64 character inside the ciphertext.
	i := m[2]
	if b[i] == 'A' {
		b[i] = 'B'
	} else {
		b[i] = 'A'
	}
	_, _, err := Decrypt(b, FormatYAML, []age.Identity{id})
	if err == nil || !strings.Contains(err.Error(), "failed authentication") {
		t.Fatalf("want authentication failure, got %v", err)
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Fatal("error contains the value")
	}
}

func TestMovedValueFails(t *testing.T) {
	id := newIdentity(t)
	for _, tc := range []struct {
		name   string
		format Format
		plain  string
	}{
		{"yaml", FormatYAML, "user: admin\npassword: hunter2\n"},
		{"json", FormatJSON, `{"user": "admin", "password": "hunter2"}`},
		{"dotenv", FormatDotenv, "USER=admin\nPASSWORD=hunter2\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			enc := encrypt(t, tc.plain, tc.format, id.Recipient().String())
			vals := encPatternLoose.FindAllString(enc, -1)
			if len(vals) != 2 {
				t.Fatalf("want 2 values, got %d", len(vals))
			}
			swapped := strings.Replace(enc, vals[0], "@@0@@", 1)
			swapped = strings.Replace(swapped, vals[1], vals[0], 1)
			swapped = strings.Replace(swapped, "@@0@@", vals[1], 1)
			_, _, err := Decrypt([]byte(swapped), tc.format, []age.Identity{id})
			if err == nil || !strings.Contains(err.Error(), "failed authentication") {
				t.Fatalf("want authentication failure, got %v", err)
			}
		})
	}
}

var encPatternLoose = regexp.MustCompile(`ENC\[AES256_GCM,[^\]]+\]`)

func TestMACMismatchFails(t *testing.T) {
	id := newIdentity(t)
	rcpt := id.Recipient().String()
	ids := []age.Identity{id}

	t.Run("edited mac", func(t *testing.T) {
		enc := encrypt(t, "a: one\nb: two\n", FormatYAML, rcpt)
		mac := regexp.MustCompile(`mac: (\S+)`).FindStringSubmatch(enc)[1]
		bad := strings.Replace(enc, mac, "AAAA"+mac[4:], 1)
		if _, _, err := Decrypt([]byte(bad), FormatYAML, ids); !errors.Is(err, ErrMACMismatch) {
			t.Fatalf("want ErrMACMismatch, got %v", err)
		}
	})
	t.Run("removed value", func(t *testing.T) {
		enc := encrypt(t, `{"a": "one", "b": "two"}`, FormatJSON, rcpt)
		lines := strings.Split(enc, "\n")
		var kept []string
		for _, l := range lines {
			if !strings.HasPrefix(l, `  "b":`) {
				kept = append(kept, l)
			}
		}
		if _, _, err := Decrypt([]byte(strings.Join(kept, "\n")), FormatJSON, ids); !errors.Is(err, ErrMACMismatch) {
			t.Fatalf("want ErrMACMismatch, got %v", err)
		}
	})
	t.Run("added value", func(t *testing.T) {
		enc := encrypt(t, "A=one\n", FormatDotenv, rcpt)
		bad := "B=" + encPatternLoose.FindString(enc) + "\n" + enc
		_, _, err := Decrypt([]byte(bad), FormatDotenv, ids)
		if err == nil {
			t.Fatal("decrypt accepted an added value")
		}
	})
	t.Run("edited plain value with regex", func(t *testing.T) {
		out, err := Encrypt([]byte("kind: Secret\nstringData:\n  password: hunter2\n"), FormatYAML, EncryptOptions{
			Recipients: []string{rcpt}, EncryptedRegex: "^(data|stringData)$", Now: fixedNow,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(out), "kind: Secret") {
			t.Fatalf("kind should stay readable:\n%s", out)
		}
		bad := strings.Replace(string(out), "kind: Secret", "kind: ConfigMap", 1)
		if _, _, err := Decrypt([]byte(bad), FormatYAML, ids); !errors.Is(err, ErrMACMismatch) {
			t.Fatalf("want ErrMACMismatch, got %v", err)
		}
	})
	t.Run("swapped recipient", func(t *testing.T) {
		other := newIdentity(t).Recipient().String()
		enc := encrypt(t, "a: one\n", FormatYAML, rcpt)
		bad := strings.Replace(enc, "recipient: "+rcpt, "recipient: "+other, 1)
		if _, _, err := Decrypt([]byte(bad), FormatYAML, ids); !errors.Is(err, ErrMACMismatch) {
			t.Fatalf("want ErrMACMismatch, got %v", err)
		}
	})
	t.Run("plaintext where a value must be encrypted", func(t *testing.T) {
		enc := encrypt(t, "a: one\n", FormatYAML, rcpt)
		bad := encPatternLoose.ReplaceAllString(enc, "injected")
		if _, _, err := Decrypt([]byte(bad), FormatYAML, ids); err == nil || !strings.Contains(err.Error(), "not an encrypted value") {
			t.Fatalf("want not encrypted error, got %v", err)
		}
	})
}

func TestMultipleRecipients(t *testing.T) {
	a, b, c := newIdentity(t), newIdentity(t), newIdentity(t)
	for _, tc := range formats {
		t.Run(tc.name, func(t *testing.T) {
			enc := encrypt(t, tc.plain, tc.format, a.Recipient().String(), b.Recipient().String(), a.Recipient().String())
			meta, err := ReadMetadata([]byte(enc), tc.format)
			if err != nil {
				t.Fatal(err)
			}
			if len(meta.Recipients) != 2 {
				t.Fatalf("want 2 recipients after dedup, got %d", len(meta.Recipients))
			}
			for _, id := range []*age.X25519Identity{a, b} {
				if _, _, err := Decrypt([]byte(enc), tc.format, []age.Identity{id}); err != nil {
					t.Fatalf("decrypt with one recipient: %v", err)
				}
			}
			if _, _, err := Decrypt([]byte(enc), tc.format, []age.Identity{c}); !errors.Is(err, ErrNoIdentity) {
				t.Fatalf("want ErrNoIdentity, got %v", err)
			}
		})
	}
}

func TestEncryptRejects(t *testing.T) {
	rcpt := newIdentity(t).Recipient().String()
	cases := []struct {
		name   string
		format Format
		input  string
		opts   EncryptOptions
		want   string
	}{
		{"no recipients", FormatYAML, "a: b\n", EncryptOptions{}, "recipient"},
		{"bad recipient", FormatYAML, "a: b\n", EncryptOptions{Recipients: []string{"age1nope"}}, "invalid recipient"},
		{"private key as recipient", FormatYAML, "a: b\n", EncryptOptions{Recipients: []string{"AGE-SECRET-KEY-1XYZ"}}, "invalid recipient"},
		{"yaml alias", FormatYAML, "a: &x b\nc: *x\n", EncryptOptions{Recipients: []string{rcpt}}, "aliases"},
		{"yaml list top", FormatYAML, "- a\n", EncryptOptions{Recipients: []string{rcpt}}, "mapping"},
		{"yaml two docs", FormatYAML, "a: b\n---\nc: d\n", EncryptOptions{Recipients: []string{rcpt}}, "one document"},
		{"yaml duplicate", FormatYAML, "a: b\na: c\n", EncryptOptions{Recipients: []string{rcpt}}, ""},
		{"json array top", FormatJSON, "[1]", EncryptOptions{Recipients: []string{rcpt}}, "object"},
		{"json duplicate", FormatJSON, `{"a": 1, "a": 2}`, EncryptOptions{Recipients: []string{rcpt}}, "duplicate"},
		{"dotenv bad line", FormatDotenv, "just text\n", EncryptOptions{Recipients: []string{rcpt}}, "KEY=VALUE"},
		{"dotenv duplicate", FormatDotenv, "A=1\nA=2\n", EncryptOptions{Recipients: []string{rcpt}}, "duplicate"},
		{"bad regex", FormatYAML, "a: b\n", EncryptOptions{Recipients: []string{rcpt}, EncryptedRegex: "("}, "regex"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Encrypt([]byte(tc.input), tc.format, tc.opts)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestEncryptTwiceFails(t *testing.T) {
	rcpt := newIdentity(t).Recipient().String()
	for _, tc := range formats {
		enc := encrypt(t, tc.plain, tc.format, rcpt)
		if _, err := Encrypt([]byte(enc), tc.format, EncryptOptions{Recipients: []string{rcpt}}); !errors.Is(err, ErrAlreadyEncrypted) {
			t.Fatalf("%s: want ErrAlreadyEncrypted, got %v", tc.name, err)
		}
	}
}

func TestDecryptPlainFails(t *testing.T) {
	id := newIdentity(t)
	for _, tc := range formats {
		if _, _, err := Decrypt([]byte(tc.plain), tc.format, []age.Identity{id}); !errors.Is(err, ErrNotEncrypted) {
			t.Fatalf("%s: want ErrNotEncrypted, got %v", tc.name, err)
		}
	}
}

func TestYAMLKeepsCommentsAndTypes(t *testing.T) {
	id := newIdentity(t)
	enc := encrypt(t, yamlPlain, FormatYAML, id.Recipient().String())
	for _, want := range []string{"# database settings", "type:int", "type:float", "type:bool", "nothing: null"} {
		if !strings.Contains(enc, want) {
			t.Fatalf("missing %q in:\n%s", want, enc)
		}
	}
}

func TestFormatFromPath(t *testing.T) {
	cases := map[string]Format{
		"a.yaml": FormatYAML, "dir/b.YML": FormatYAML, "c.json": FormatJSON,
		".env": FormatDotenv, ".env.prod": FormatDotenv, "prod.env": FormatDotenv,
	}
	for path, want := range cases {
		got, err := FormatFromPath(path)
		if err != nil || got != want {
			t.Errorf("%s: got %v, %v", path, got, err)
		}
	}
	if _, err := FormatFromPath("notes.txt"); err == nil {
		t.Error("want error for unknown extension")
	}
	if f, err := ParseFormat("dotenv"); err != nil || f != FormatDotenv {
		t.Error("ParseFormat dotenv")
	}
	if _, err := ParseFormat("toml"); err == nil {
		t.Error("ParseFormat toml should fail")
	}
}

func TestKeyPathEncodingIsUnambiguous(t *testing.T) {
	a := keyPath{{key: "a.b"}}.appendEncoded(nil)
	b := keyPath{{key: "a"}, {key: "b"}}.appendEncoded(nil)
	c := keyPath{{key: "0"}}.appendEncoded(nil)
	d := keyPath{{index: true, n: 0}}.appendEncoded(nil)
	if string(a) == string(b) || string(c) == string(d) {
		t.Fatal("path encodings collide")
	}
	if got := (keyPath{{key: "db"}, {key: "hosts"}, {index: true, n: 1}}).String(); got != "db.hosts[1]" {
		t.Fatalf("got %s", got)
	}
}

func TestDotenvEscapes(t *testing.T) {
	id := newIdentity(t)
	for _, tc := range []struct{ line, want string }{
		{`P="C:\Users\test"`, `C:\Users` + "\t" + `est`},
		{`P="C:\Users\data"`, `C:\Users\data`},
		{`P="a\\b \"q\" \n"`, `a\b "q" ` + "\n"},
		{`P='a\b'`, `a\b`},
		{`P=a\b`, `a\b`},
	} {
		t.Run(tc.line, func(t *testing.T) {
			enc := encrypt(t, tc.line+"\n", FormatDotenv, id.Recipient().String())
			out, _, err := Decrypt([]byte(enc), FormatDotenv, []age.Identity{id})
			if err != nil {
				t.Fatal(err)
			}
			again := encrypt(t, string(out), FormatDotenv, id.Recipient().String())
			out2, _, err := Decrypt([]byte(again), FormatDotenv, []age.Identity{id})
			if err != nil {
				t.Fatal(err)
			}
			if string(out) != string(out2) {
				t.Fatalf("second round trip changed the file: %q then %q", out, out2)
			}
			d, err := parseDotenv(out)
			if err != nil {
				t.Fatal(err)
			}
			if got := d.lines[0].value; got != tc.want {
				t.Fatalf("value %q, want %q", got, tc.want)
			}
		})
	}
}
