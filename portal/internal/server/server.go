package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/philipota/arp-homelab/portal/internal/agent"
	"github.com/philipota/arp-homelab/portal/internal/catalog"
	"github.com/philipota/arp-homelab/portal/internal/config"
	assets "github.com/philipota/arp-homelab/portal/web"
)

const (
	sessionCookieName = "portal_session"
	oidcStateCookie   = "portal_oidc_state"
	maxBodyBytes      = 64 << 10
)

type Server struct {
	cfg      config.Config
	store    *catalog.Store
	oidc     *oidcManager
	sessions *sessionStore
	flows    *oidcStateStore
	status   *statusProvider
	agent    *agent.Client
	logger   *slog.Logger
	mux      *http.ServeMux
}

func New(ctx context.Context, cfg config.Config) (*Server, error) {
	store := catalog.NewStore(cfg.DataFile)
	if err := store.Load(cfg.SeedFile); err != nil {
		return nil, err
	}
	oidcMgr, err := newOIDCManager(ctx, cfg.OIDCIssuer, cfg.OIDCClientID, cfg.OIDCClientSecret, cfg.PublicURL+"/auth/callback", cfg.CAFile)
	if err != nil {
		return nil, err
	}
	statusProv, err := newStatusProvider(store, cfg.CAFile, cfg.StatusTimeout, cfg.StatusCacheTTL)
	if err != nil {
		return nil, err
	}
	agentClient, err := agent.New(cfg.AgentSocket, cfg.AgentTokenFile)
	if err != nil {
		return nil, err
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	s := &Server{
		cfg:      cfg,
		store:    store,
		oidc:     oidcMgr,
		sessions: newSessionStore(cfg.SessionSecret, cfg.SessionTTL, cfg.SessionIdleTTL),
		flows:    newOIDCStateStore(),
		status:   statusProv,
		agent:    agentClient,
		logger:   logger,
		mux:      http.NewServeMux(),
	}
	s.routes()
	return s, nil
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /readyz", s.handleHealthz)

	s.mux.HandleFunc("GET /auth/login", s.handleLogin)
	s.mux.HandleFunc("GET /auth/callback", s.handleCallback)
	s.mux.HandleFunc("POST /auth/logout", s.handleLogout)

	s.mux.HandleFunc("GET /{$}", s.handleDashboard)
	s.mux.HandleFunc("GET /services/new", s.handleNewServicePage)
	s.mux.HandleFunc("POST /services", s.handleCreateServiceForm)
	s.mux.HandleFunc("GET /services/{id}/edit", s.handleEditServicePage)
	s.mux.HandleFunc("GET /services/{id}", s.handleServiceDetailPage)
	s.mux.HandleFunc("POST /services/{id}", s.handleUpdateServiceForm)
	s.mux.HandleFunc("POST /services/{id}/delete", s.handleDeleteServiceForm)
	s.mux.HandleFunc("POST /services/{id}/action", s.handleServiceActionForm)

	s.mux.HandleFunc("GET /api/v1/me", s.handleAPIMe)
	s.mux.HandleFunc("GET /api/v1/services", s.handleAPIListServices)
	s.mux.HandleFunc("POST /api/v1/services", s.handleAPICreateService)
	s.mux.HandleFunc("GET /api/v1/services/{id}", s.handleAPIGetService)
	s.mux.HandleFunc("PUT /api/v1/services/{id}", s.handleAPIUpdateService)
	s.mux.HandleFunc("PATCH /api/v1/services/{id}", s.handleAPIPatchService)
	s.mux.HandleFunc("DELETE /api/v1/services/{id}", s.handleAPIDeleteService)
	s.mux.HandleFunc("GET /api/v1/status", s.handleAPIStatus)
	s.mux.HandleFunc("GET /api/v1/units", s.handleAPIUnits)
	s.mux.HandleFunc("POST /api/v1/units/{unit}/action", s.handleAPIUnitAction)
	s.mux.HandleFunc("GET /api/v1/units/{unit}/logs", s.handleAPIUnitLogs)
	s.mux.HandleFunc("GET /api/v1/openapi.yaml", s.handleOpenAPI)
	s.mux.HandleFunc("GET /static/{name}", s.handleStatic)
	s.mux.HandleFunc("/", s.handleNotFound)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	rec := &statusRecorder{ResponseWriter: w}
	s.setSecurityHeaders(rec.Header())
	defer func() {
		if recovered := recover(); recovered != nil {
			s.logger.Error("panic", "path", r.URL.Path, "error", fmt.Sprint(recovered))
			if rec.status == 0 {
				if strings.HasPrefix(r.URL.Path, "/api/") {
					writeAPIError(rec, http.StatusInternalServerError, "internal_error", "erreur interne")
				} else {
					http.Error(rec, "erreur interne", http.StatusInternalServerError)
				}
			}
		}
		s.logger.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	}()
	s.mux.ServeHTTP(rec, r)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	if r.status != 0 {
		return
	}
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(p)
}

func (s *Server) setSecurityHeaders(h http.Header) {
	csp := "default-src 'self'; base-uri 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'"
	h.Set("Content-Security-Policy", csp)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	if strings.HasPrefix(s.cfg.PublicURL, "https://") {
		h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	}
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
		writeAPIError(w, http.StatusNotFound, "not_found", "route inconnue")
		return
	}
	s.renderErrorPage(w, r, http.StatusNotFound, "Page introuvable", "La ressource demandée n'existe pas.")
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	raw, err := assets.FS.ReadFile("static/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	contentType := "application/octet-stream"
	switch {
	case strings.HasSuffix(name, ".css"):
		contentType = "text/css; charset=utf-8"
	case strings.HasSuffix(name, ".js"):
		contentType = "text/javascript; charset=utf-8"
	case strings.HasSuffix(name, ".yaml"):
		contentType = "application/yaml; charset=utf-8"
	case strings.HasSuffix(name, ".svg"):
		contentType = "image/svg+xml"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	raw, err := assets.FS.ReadFile("static/openapi.yaml")
	if err != nil {
		writeAPIError(w, http.StatusNotFound, "not_found", "openapi indisponible")
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

type apiErrorEnvelope struct {
	Error apiErrorBody `json:"error"`
}

type apiErrorBody struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func writeAPIError(w http.ResponseWriter, status int, code, message string) {
	writeAPIErrorFields(w, status, code, message, nil)
}

func writeAPIErrorFields(w http.ResponseWriter, status int, code, message string, fields map[string]string) {
	writeJSON(w, status, apiErrorEnvelope{Error: apiErrorBody{Code: code, Message: message, Fields: fields}})
}

func (s *Server) currentSession(r *http.Request) (*Session, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return nil, false
	}
	return s.sessions.get(cookie.Value)
}

func (s *Server) redirect(w http.ResponseWriter, r *http.Request, status int, location string) {
	w.Header().Set("Location", location)
	w.WriteHeader(status)
}

func (s *Server) setCookie(w http.ResponseWriter, name, value, path string, maxAge int, sameSite http.SameSite, httpOnly bool) {
	c := &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   maxAge,
		HttpOnly: httpOnly,
		Secure:   s.cfg.CookieSecure,
		SameSite: sameSite,
	}
	http.SetCookie(w, c)
}

func (s *Server) clearCookie(w http.ResponseWriter, name, path string, sameSite http.SameSite) {
	c := &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     path,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: sameSite,
	}
	http.SetCookie(w, c)
}

func (s *Server) originAllowed(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	origin = strings.TrimRight(origin, "/")
	for _, allowed := range s.cfg.AllowedOrigins {
		if origin == allowed {
			return true
		}
	}
	return false
}

func (s *Server) formCSRFValid(r *http.Request, sess *Session) bool {
	if !s.originAllowed(r) {
		return false
	}
	return csrfMatches(sess.CSRF, r.PostFormValue("csrf"))
}

func (s *Server) apiCSRFValid(r *http.Request, sess *Session) bool {
	if !s.originAllowed(r) {
		return false
	}
	return csrfMatches(sess.CSRF, r.Header.Get("X-CSRF-Token"))
}

func readLimitedBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	return io.ReadAll(r.Body)
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) (int, string, string, error) {
	if ct := r.Header.Get("Content-Type"); ct != "" {
		mediaType := strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
		if mediaType != "application/json" {
			return http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type application/json requis", errors.New("content-type")
		}
	}
	raw, err := readLimitedBody(w, r)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return http.StatusRequestEntityTooLarge, "payload_too_large", "corps de requête trop volumineux", err
		}
		return http.StatusBadRequest, "invalid_body", "corps de requête invalide", err
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return http.StatusBadRequest, "invalid_json", "JSON invalide", err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return http.StatusBadRequest, "invalid_json", "JSON invalide (données excédentaires)", err
	}
	return 0, "", "", nil
}

func parseIfMatch(r *http.Request) (int64, bool, error) {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" {
		return 0, false, nil
	}
	if raw == "*" {
		return 0, true, nil
	}
	raw = strings.Trim(raw, `"`)
	version, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || version <= 0 {
		return 0, false, errors.New("If-Match invalide")
	}
	return version, true, nil
}

func etag(version int64) string {
	return fmt.Sprintf(`"%d"`, version)
}

func (s *Server) audit(event, actor string, fields map[string]any) {
	args := []any{"event", event, "actor", actor}
	for k, v := range fields {
		args = append(args, k, v)
	}
	s.logger.Info("audit", args...)
}

func sanitizeNext(next string) string {
	u, err := url.Parse(next)
	if err != nil || u.IsAbs() || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") {
		return "/"
	}
	return u.RequestURI()
}
