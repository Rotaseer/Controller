package api

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/Rotaseer/Controller/internal/actions"
	"github.com/Rotaseer/Controller/internal/auth"
)

// Sessions is the sign in flow. *auth.Authenticator implements it.
type Sessions interface {
	Login(http.ResponseWriter, *http.Request)
	Callback(http.ResponseWriter, *http.Request)
	Logout(http.ResponseWriter, *http.Request)
	Session(*http.Request) (auth.Identity, string, bool)
	Verify(*http.Request) (auth.Identity, bool)
	CallbackPath() string
}

// ActionRunner runs one dashboard action as a person. *actions.Runner implements it.
type ActionRunner interface {
	Run(context.Context, auth.Identity, actions.Request) actions.Result
	Get(ctx context.Context, id auth.Identity, kind, namespace, name string) actions.Manifest
}

// WithActions turns on sign in and dashboard actions.
func (s *Server) WithActions(sessions Sessions, runner ActionRunner) *Server {
	s.sessions = sessions
	s.runner = runner
	return s
}

func (s *Server) registerActions(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/me", s.me)
	if s.sessions == nil {
		return
	}
	mux.HandleFunc("POST /api/v1/actions", s.action)
	mux.HandleFunc("GET /api/v1/manifest", s.manifest)
	mux.HandleFunc("GET /auth/login", s.sessions.Login)
	mux.HandleFunc("GET "+s.sessions.CallbackPath(), s.sessions.Callback)
	mux.HandleFunc("POST /auth/logout", s.sessions.Logout)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	body := map[string]interface{}{"actions": s.sessions != nil, "signedIn": false}
	if s.sessions != nil {
		if identity, csrf, ok := s.sessions.Session(r); ok {
			body["signedIn"] = true
			body["user"] = identity.User
			body["groups"] = identity.Groups
			body["csrf"] = csrf
		}
	}
	writeJSON(w, http.StatusOK, body)
}

var outcomeStatus = map[string]int{
	"allowed":   http.StatusOK,
	"applied":   http.StatusOK,
	"unchanged": http.StatusOK,
	"conflict":  http.StatusConflict,
	"forbidden": http.StatusForbidden,
	"not_found": http.StatusNotFound,
	"invalid":   http.StatusBadRequest,
	"failed":    http.StatusBadGateway,
}

func (s *Server) action(w http.ResponseWriter, r *http.Request) {
	identity, ok := s.sessions.Verify(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in again to change something.")
		return
	}
	var req actions.Request
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, actions.MaxManifest+4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "The request body is not a valid action.")
		return
	}
	result := s.runner.Run(r.Context(), identity, req)
	status, known := outcomeStatus[result.Outcome]
	if !known {
		status = http.StatusBadGateway
	}
	writeJSON(w, status, result)
}

// manifest returns an editable object, read with the person's own access.
func (s *Server) manifest(w http.ResponseWriter, r *http.Request) {
	identity, _, ok := s.sessions.Session(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to edit.")
		return
	}
	q := r.URL.Query()
	result := s.runner.Get(r.Context(), identity, q.Get("kind"), q.Get("namespace"), q.Get("name"))
	status, known := outcomeStatus[result.Outcome]
	if !known {
		status = http.StatusBadGateway
	}
	writeJSON(w, status, result)
}
