// Package auth signs people in with OIDC and keeps who they are in a sealed
// session cookie. The server uses that identity to impersonate them on the
// Kubernetes API, so the cluster RBAC decides what each person may do.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	sessionCookie = "rotaseer_session"
	loginCookie   = "rotaseer_login"
	// CSRFHeader must carry the session CSRF token on every request that changes something.
	CSRFHeader = "X-Rotaseer-Csrf"

	loginTTL = 10 * time.Minute
)

// Config is the OIDC client and session setup.
type Config struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	RedirectURL  string
	// UsernameClaim names the ID token claim used as the Kubernetes user. Defaults to email.
	UsernameClaim string
	// GroupsClaim names the ID token claim that lists groups. Empty means no groups.
	GroupsClaim string
	// Prefix is put in front of the user and every group, like the API server --oidc-username-prefix.
	Prefix string
	// AllowedGroups, after the prefix, are the only groups kept. The server can
	// impersonate only these, so any other group would make every request fail.
	AllowedGroups []string
	// SessionKey is 32 random bytes. Changing it signs everyone out.
	SessionKey []byte
	SessionTTL time.Duration
}

// Identity is the person behind a request.
type Identity struct {
	User   string   `json:"user"`
	Groups []string `json:"groups"`
}

type session struct {
	Identity
	CSRF    string `json:"csrf"`
	Expires int64  `json:"exp"`
}

type pendingLogin struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Expires  int64  `json:"exp"`
}

// Authenticator runs the login flow and reads sessions.
type Authenticator struct {
	cfg      Config
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	sealer   sealer
	secure   bool
	now      func() time.Time
}

// New discovers the issuer and returns an Authenticator.
func New(ctx context.Context, cfg Config) (*Authenticator, error) {
	if cfg.Issuer == "" || cfg.ClientID == "" || cfg.RedirectURL == "" {
		return nil, errors.New("the OIDC issuer, client id and redirect URL are required")
	}
	redirect, err := url.Parse(cfg.RedirectURL)
	if err != nil || (redirect.Scheme != "https" && redirect.Scheme != "http") || redirect.Host == "" {
		return nil, errors.New("the OIDC redirect URL must be an absolute http or https URL")
	}
	if redirect.Path == "" || redirect.Path == "/" || strings.HasPrefix(redirect.Path, "/api/") {
		return nil, errors.New("the OIDC redirect URL needs its own path, such as /auth/callback")
	}
	if cfg.UsernameClaim == "" {
		cfg.UsernameClaim = "email"
	}
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = 8 * time.Hour
	}
	s, err := newSealer(cfg.SessionKey)
	if err != nil {
		return nil, err
	}
	provider, err := oidc.NewProvider(ctx, cfg.Issuer)
	if err != nil {
		return nil, fmt.Errorf("OIDC discovery failed for the issuer: %w", err)
	}
	scopes := []string{oidc.ScopeOpenID, "email", "profile"}
	if cfg.GroupsClaim == "groups" {
		scopes = append(scopes, "groups")
	}
	return &Authenticator{
		cfg: cfg,
		oauth: oauth2.Config{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
			RedirectURL:  cfg.RedirectURL,
			Endpoint:     provider.Endpoint(),
			Scopes:       scopes,
		},
		verifier: provider.Verifier(&oidc.Config{ClientID: cfg.ClientID}),
		sealer:   s,
		// Plain http is only for a local issuer and port-forward.
		secure: redirect.Scheme == "https",
		now:    time.Now,
	}, nil
}

// CallbackPath is the path part of the redirect URL, where Callback must be mounted.
func (a *Authenticator) CallbackPath() string {
	u, _ := url.Parse(a.cfg.RedirectURL)
	return u.Path
}

// Login sends the browser to the issuer.
func (a *Authenticator) Login(w http.ResponseWriter, r *http.Request) {
	pending := pendingLogin{
		State:    randomString(),
		Nonce:    randomString(),
		Verifier: oauth2.GenerateVerifier(),
		Expires:  a.now().Add(loginTTL).Unix(),
	}
	value, err := a.sealer.seal(pending)
	if err != nil {
		http.Error(w, "login unavailable", http.StatusInternalServerError)
		return
	}
	// Lax, because the issuer sends the browser back with a cross-site redirect.
	a.setCookie(w, loginCookie, value, loginTTL, http.SameSiteLaxMode)
	target := a.oauth.AuthCodeURL(pending.State, oidc.Nonce(pending.Nonce), oauth2.S256ChallengeOption(pending.Verifier))
	http.Redirect(w, r, target, http.StatusFound)
}

// Callback finishes the login and sets the session cookie.
func (a *Authenticator) Callback(w http.ResponseWriter, r *http.Request) {
	fail := func(reason string) {
		a.clearCookie(w, loginCookie)
		http.Redirect(w, r, "/?login_error="+url.QueryEscape(reason), http.StatusFound)
	}
	cookie, err := r.Cookie(loginCookie)
	if err != nil {
		fail("expired")
		return
	}
	var pending pendingLogin
	if err := a.sealer.open(cookie.Value, &pending); err != nil || a.now().Unix() > pending.Expires {
		fail("expired")
		return
	}
	if r.URL.Query().Get("error") != "" {
		fail("denied")
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("state")), []byte(pending.State)) != 1 {
		fail("state")
		return
	}
	token, err := a.oauth.Exchange(r.Context(), r.URL.Query().Get("code"), oauth2.VerifierOption(pending.Verifier))
	if err != nil {
		fail("exchange")
		return
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok {
		fail("token")
		return
	}
	idToken, err := a.verifier.Verify(r.Context(), raw)
	if err != nil || subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(pending.Nonce)) != 1 {
		fail("token")
		return
	}
	var claims map[string]interface{}
	if err := idToken.Claims(&claims); err != nil {
		fail("token")
		return
	}
	identity, err := a.identityFrom(claims)
	if err != nil {
		fail("identity")
		return
	}
	s := session{Identity: identity, CSRF: randomString(), Expires: a.now().Add(a.cfg.SessionTTL).Unix()}
	value, err := a.sealer.seal(s)
	if err != nil {
		fail("session")
		return
	}
	a.clearCookie(w, loginCookie)
	a.setCookie(w, sessionCookie, value, a.cfg.SessionTTL, http.SameSiteStrictMode)
	http.Redirect(w, r, "/", http.StatusFound)
}

// Logout clears the session. It needs the CSRF header like any other change.
func (a *Authenticator) Logout(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.Verify(r); !ok {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	a.clearCookie(w, sessionCookie)
	w.WriteHeader(http.StatusNoContent)
}

// Session returns the identity and CSRF token of a signed in request.
func (a *Authenticator) Session(r *http.Request) (Identity, string, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return Identity{}, "", false
	}
	var s session
	if err := a.sealer.open(cookie.Value, &s); err != nil || a.now().Unix() > s.Expires {
		return Identity{}, "", false
	}
	return s.Identity, s.CSRF, true
}

// Verify returns the identity of a signed in request that also carries the
// right CSRF header. Use it for every request that changes something.
func (a *Authenticator) Verify(r *http.Request) (Identity, bool) {
	identity, csrf, ok := a.Session(r)
	if !ok {
		return Identity{}, false
	}
	header := r.Header.Get(CSRFHeader)
	if header == "" || subtle.ConstantTimeCompare([]byte(header), []byte(csrf)) != 1 {
		return Identity{}, false
	}
	return identity, true
}

// identityFrom maps ID token claims to a Kubernetes user and groups. Names in
// the system: space are refused, so nobody can sign in as system:masters.
func (a *Authenticator) identityFrom(claims map[string]interface{}) (Identity, error) {
	user, _ := claims[a.cfg.UsernameClaim].(string)
	user = strings.TrimSpace(user)
	if user == "" {
		return Identity{}, errors.New("the username claim is empty")
	}
	if a.cfg.UsernameClaim == "email" {
		// Some issuers send the claim as a string. A missing claim is not verified.
		verified := claims["email_verified"]
		if verified != true && verified != "true" {
			return Identity{}, errors.New("the email is not verified")
		}
	}
	if reserved(user) {
		return Identity{}, errors.New("the username is reserved")
	}
	identity := Identity{User: a.cfg.Prefix + user}
	if a.cfg.GroupsClaim != "" {
		if list, ok := claims[a.cfg.GroupsClaim].([]interface{}); ok {
			for _, item := range list {
				group, _ := item.(string)
				group = strings.TrimSpace(group)
				if group == "" || reserved(group) || !a.allowedGroup(a.cfg.Prefix+group) {
					continue
				}
				identity.Groups = append(identity.Groups, a.cfg.Prefix+group)
			}
		}
	}
	return identity, nil
}

func (a *Authenticator) allowedGroup(group string) bool {
	for _, allowed := range a.cfg.AllowedGroups {
		if group == allowed {
			return true
		}
	}
	return false
}

func reserved(name string) bool {
	return strings.HasPrefix(strings.ToLower(name), "system:")
}

func (a *Authenticator) setCookie(w http.ResponseWriter, name, value string, ttl time.Duration, site http.SameSite) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: int(ttl.Seconds()),
		HttpOnly: true, Secure: a.secure, SameSite: site,
	})
}

func (a *Authenticator) clearCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.secure})
}

func randomString() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
