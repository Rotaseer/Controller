package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// fakeIssuer is a minimal OIDC provider. It signs whatever claims the test
// puts in next, plus the nonce from the authorize request.
type fakeIssuer struct {
	server   *httptest.Server
	key      *rsa.PrivateKey
	next     map[string]interface{}
	nonce    string
	verifier string
}

func newFakeIssuer(t *testing.T) *fakeIssuer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIssuer{key: key}
	mux := http.NewServeMux()
	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"issuer":                                f.server.URL,
			"authorization_endpoint":                f.server.URL + "/authorize",
			"token_endpoint":                        f.server.URL + "/token",
			"jwks_uri":                              f.server.URL + "/keys",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.verifier = r.PostForm.Get("code_verifier")
		signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "k1"))
		if err != nil {
			t.Fatal(err)
		}
		claims := map[string]interface{}{
			"iss": f.server.URL, "aud": "rotaseer", "sub": "u1", "nonce": f.nonce,
			"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
		}
		for k, v := range f.next {
			claims[k] = v
		}
		raw, err := jwt.Signed(signer).Claims(claims).Serialize()
		if err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"access_token": "a", "token_type": "Bearer", "id_token": raw})
	})
	return f
}

func newTestAuth(t *testing.T, f *fakeIssuer) *Authenticator {
	t.Helper()
	a, err := New(context.Background(), Config{
		Issuer: f.server.URL, ClientID: "rotaseer", ClientSecret: "s",
		RedirectURL: "http://127.0.0.1:8080/auth/callback", GroupsClaim: "groups", AllowedGroups: []string{"platform"},
		SessionKey: []byte("0123456789abcdef0123456789abcdef"),
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// login runs the whole flow and returns the callback response.
func login(t *testing.T, a *Authenticator, f *fakeIssuer, tamperState bool) *httptest.ResponseRecorder {
	t.Helper()
	start := httptest.NewRecorder()
	a.Login(start, httptest.NewRequest(http.MethodGet, "/auth/login", nil))
	target, err := url.Parse(start.Header().Get("Location"))
	if err != nil || !strings.HasPrefix(target.String(), f.server.URL+"/authorize") {
		t.Fatalf("login did not redirect to the issuer: %q", start.Header().Get("Location"))
	}
	q := target.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		t.Fatal("login must use PKCE")
	}
	f.nonce = q.Get("nonce")
	state := q.Get("state")
	if tamperState {
		state = "other"
	}
	cb := httptest.NewRequest(http.MethodGet, "/auth/callback?code=c&state="+url.QueryEscape(state), nil)
	for _, c := range start.Result().Cookies() {
		cb.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	a.Callback(rec, cb)
	return rec
}

func sessionRequest(rec *httptest.ResponseRecorder) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/actions", nil)
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie && c.MaxAge > 0 {
			r.AddCookie(c)
		}
	}
	return r
}

func TestLoginFlow(t *testing.T) {
	f := newFakeIssuer(t)
	a := newTestAuth(t, f)
	f.next = map[string]interface{}{"email": "ana@example.com", "email_verified": true, "groups": []interface{}{"platform", "system:masters", "marketing", " "}}
	rec := login(t, a, f, false)
	if rec.Header().Get("Location") != "/" {
		t.Fatalf("callback redirect = %q", rec.Header().Get("Location"))
	}
	if f.verifier == "" {
		t.Fatal("the token request did not send the PKCE verifier")
	}
	r := sessionRequest(rec)
	identity, csrf, ok := a.Session(r)
	if !ok || identity.User != "ana@example.com" {
		t.Fatalf("session = %+v %v", identity, ok)
	}
	if len(identity.Groups) != 1 || identity.Groups[0] != "platform" {
		t.Fatalf("system and unlisted groups must be dropped, got %v", identity.Groups)
	}
	if _, ok := a.Verify(r); ok {
		t.Fatal("a change without the CSRF header must be refused")
	}
	r.Header.Set(CSRFHeader, "wrong")
	if _, ok := a.Verify(r); ok {
		t.Fatal("a wrong CSRF header must be refused")
	}
	r.Header.Set(CSRFHeader, csrf)
	if _, ok := a.Verify(r); !ok {
		t.Fatal("the right CSRF header must be accepted")
	}
}

func TestLoginRefusals(t *testing.T) {
	cases := []struct {
		name   string
		claims map[string]interface{}
		tamper bool
		reason string
	}{
		{"wrong state", map[string]interface{}{"email": "ana@example.com"}, true, "state"},
		{"system user", map[string]interface{}{"email": "system:admin"}, false, "identity"},
		{"unverified email", map[string]interface{}{"email": "ana@example.com", "email_verified": false}, false, "identity"},
		{"unverified email as a string", map[string]interface{}{"email": "ana@example.com", "email_verified": "false"}, false, "identity"},
		{"no email_verified claim", map[string]interface{}{"email": "ana@example.com"}, false, "identity"},
		{"no username", map[string]interface{}{}, false, "identity"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeIssuer(t)
			a := newTestAuth(t, f)
			f.next = tc.claims
			rec := login(t, a, f, tc.tamper)
			if got := rec.Header().Get("Location"); got != "/?login_error="+tc.reason {
				t.Fatalf("redirect = %q", got)
			}
			if _, _, ok := a.Session(sessionRequest(rec)); ok {
				t.Fatal("no session must be set")
			}
		})
	}
}

func TestSessionCookieCannotBeForged(t *testing.T) {
	f := newFakeIssuer(t)
	a := newTestAuth(t, f)
	forged, err := newSealer([]byte("ffffffffffffffffffffffffffffffff"))
	if err != nil {
		t.Fatal(err)
	}
	value, _ := forged.seal(session{Identity: Identity{User: "admin"}, CSRF: "x", Expires: time.Now().Add(time.Hour).Unix()})
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: value})
	if _, _, ok := a.Session(r); ok {
		t.Fatal("a cookie sealed with another key must be refused")
	}
}

func TestSessionExpires(t *testing.T) {
	f := newFakeIssuer(t)
	a := newTestAuth(t, f)
	f.next = map[string]interface{}{"email": "ana@example.com", "email_verified": true}
	rec := login(t, a, f, false)
	if _, _, ok := a.Session(sessionRequest(rec)); !ok {
		t.Fatal("the session must work before the TTL")
	}
	a.now = func() time.Time { return time.Now().Add(9 * time.Hour) }
	if _, _, ok := a.Session(sessionRequest(rec)); ok {
		t.Fatal("the session must expire after the TTL")
	}
}

func TestRedirectURLNeedsAPath(t *testing.T) {
	f := newFakeIssuer(t)
	for _, redirect := range []string{"https://rotaseer.example.com", "https://rotaseer.example.com/", "https://rotaseer.example.com/api/v1/x"} {
		_, err := New(context.Background(), Config{Issuer: f.server.URL, ClientID: "rotaseer", RedirectURL: redirect, SessionKey: []byte("0123456789abcdef0123456789abcdef")})
		if err == nil {
			t.Errorf("redirect %q must be refused", redirect)
		}
	}
}
