package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/philipota/minicloud/internal/auth"
)

type authFailure struct {
	status  int
	code    string
	message string
}

func (f *authFailure) Error() string { return f.message }

func unauthenticatedFailure() *authFailure {
	return &authFailure{status: http.StatusUnauthorized, code: "unauthenticated", message: "authentification requise"}
}

func csrfFailure() *authFailure {
	return &authFailure{status: http.StatusForbidden, code: "csrf_failed", message: "jeton CSRF invalide"}
}

// authenticateRequest is the single authentication path shared by legacy
// net/http routes and Huma middleware.
func (s *Server) authenticateRequest(r *http.Request) (auth.Principal, *authFailure) {
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Authorization")), "bearer ") {
		if s.deps.Auth != nil {
			if p, err := s.deps.Auth.Authenticate(r.Context(), r); err == nil {
				return p, nil
			}
		}
		if raw := auth.BearerToken(r); raw != "" {
			if p, ok := s.principalFromMSIToken(r.Context(), raw); ok {
				return p, nil
			}
		}
	}
	if cookie, err := r.Cookie("minicloud_session"); err == nil {
		if sess, ok := s.webSessions.Get(cookie.Value); ok {
			principal, perr := s.deps.Store.GetPrincipal(r.Context(), sess.Principal.UID)
			if perr != nil || principal.Disabled || sess.SecurityStamp != principal.SecurityStamp {
				s.webSessions.Delete(cookie.Value)
				return auth.Principal{}, unauthenticatedFailure()
			}
			sess.Principal = auth.Principal{UID: principal.UID, TenantUID: principal.TenantUID, Kind: principal.Kind, Subject: principal.Subject, Email: principal.Email, Name: principal.Name, Groups: principal.Groups, SecurityStamp: principal.SecurityStamp}
			if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
				if sess.CSRFToken == "" || subtle.ConstantTimeCompare([]byte(sess.CSRFToken), []byte(r.Header.Get("X-CSRF-Token"))) != 1 {
					return auth.Principal{}, csrfFailure()
				}
			}
			return sess.Principal, nil
		}
	}
	return auth.Principal{}, unauthenticatedFailure()
}

func (s *Server) humaAuthMiddleware(ctx huma.Context, next func(huma.Context)) {
	req, _ := humago.Unwrap(ctx)
	if req == nil {
		s.writeHumaError(ctx, http.StatusUnauthorized, "unauthenticated", "authentification requise")
		return
	}
	p, fail := s.authenticateRequest(req)
	if fail != nil {
		s.writeHumaError(ctx, fail.status, fail.code, fail.message)
		return
	}
	next(huma.WithValue(ctx, principalKey, p))
}

func (s *Server) principalFromContext(ctx context.Context) (auth.Principal, bool) {
	p, ok := ctx.Value(principalKey).(auth.Principal)
	return p, ok
}

func humaAuthenticatedMiddleware(s *Server) huma.Middlewares {
	return huma.Middlewares{s.humaAuthMiddleware}
}

var errHumaUnauthenticated = errors.New("authentification requise")
