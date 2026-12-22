package lldapproxy

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/philipota/arp-homelab/portal/internal/proxyguard"
)

const (
	tokenCookieName   = "token"
	refreshCookieName = "refresh_token"
)

type Config struct {
	ListenAddr        string
	HealthcheckURL    string
	Upstream          string
	AdminUser         string
	AdminPasswordFile string
	RequiredGroup     string
	CookieSecure      bool
	AllowedSource     string
}

type session struct {
	Token        string
	RefreshToken string
	ExpiresAt    time.Time
}

type Server struct {
	cfg        Config
	credential string
	client     *http.Client
	proxy      *httputil.ReverseProxy
	logger     *slog.Logger

	mu      sync.Mutex
	session session
	sources *proxyguard.Allowlist
}

func envOr(env map[string]string, key, fallback string) string {
	if v := strings.TrimSpace(env[key]); v != "" {
		return v
	}
	return fallback
}

func parseBool(value string, fallback bool) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "":
		return fallback, nil
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("valeur booléenne invalide: %q", value)
	}
}

func LoadConfig(env map[string]string) (Config, error) {
	cfg := Config{
		ListenAddr:        envOr(env, "PORTAL_LLDAP_PROXY_LISTEN_ADDR", ""),
		HealthcheckURL:    envOr(env, "PORTAL_LLDAP_PROXY_HEALTHCHECK_URL", ""),
		Upstream:          strings.TrimRight(envOr(env, "PORTAL_LLDAP_UPSTREAM_URL", "http://lldap:17170"), "/"),
		AdminUser:         envOr(env, "PORTAL_LLDAP_ADMIN_USER", "admin"),
		AdminPasswordFile: envOr(env, "PORTAL_LLDAP_ADMIN_PASSWORD_FILE", "/run/secrets/lldap_admin_password"),
		RequiredGroup:     envOr(env, "PORTAL_LLDAP_REQUIRED_GROUP", "admins"),
		AllowedSource:     envOr(env, "PORTAL_LLDAP_PROXY_ALLOWED_SOURCE", ""),
	}
	if cfg.ListenAddr == "" {
		return cfg, errors.New("PORTAL_LLDAP_PROXY_LISTEN_ADDR requis")
	}
	if cfg.HealthcheckURL == "" {
		cfg.HealthcheckURL = "http://127.0.0.1" + ensurePort(cfg.ListenAddr) + "/healthz"
	}
	var err error
	if cfg.CookieSecure, err = parseBool(env["PORTAL_LLDAP_COOKIE_SECURE"], true); err != nil {
		return cfg, fmt.Errorf("PORTAL_LLDAP_COOKIE_SECURE: %w", err)
	}
	u, err := url.Parse(cfg.Upstream)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return cfg, fmt.Errorf("PORTAL_LLDAP_UPSTREAM_URL invalide: %q", cfg.Upstream)
	}
	return cfg, nil
}

func ensurePort(listenAddr string) string {
	if _, port, ok := strings.Cut(listenAddr, ":"); ok && port != "" {
		return ":" + port
	}
	return ":17171"
}

func New(cfg Config, logger *slog.Logger) (*Server, error) {
	if logger == nil {
		logger = slog.Default()
	}
	raw, err := os.ReadFile(cfg.AdminPasswordFile)
	if err != nil {
		return nil, fmt.Errorf("lecture secret LLDAP admin: %w", err)
	}
	credential := strings.TrimSpace(string(raw))
	if credential == "" {
		return nil, errors.New("secret LLDAP admin vide")
	}
	target, err := url.Parse(cfg.Upstream)
	if err != nil || target.Scheme == "" || target.Host == "" {
		return nil, fmt.Errorf("upstream LLDAP invalide: %q", cfg.Upstream)
	}
	rp := httputil.NewSingleHostReverseProxy(target)
	director := rp.Director
	rp.Director = func(req *http.Request) {
		director(req)
		req.Host = target.Host
	}
	s := &Server{
		cfg:        cfg,
		credential: credential,
		client:     &http.Client{Timeout: 10 * time.Second},
		proxy:      rp,
		logger:     logger,
		sources:    proxyguard.New(cfg.AllowedSource),
	}
	return s, nil
}

func (s *Server) authorized(r *http.Request) bool {
	if strings.TrimSpace(r.Header.Get("Remote-User")) == "" {
		return false
	}
	required := strings.TrimSpace(s.cfg.RequiredGroup)
	if required == "" {
		return true
	}
	for _, raw := range strings.Split(r.Header.Get("Remote-Groups"), ",") {
		if strings.EqualFold(strings.TrimSpace(raw), required) {
			return true
		}
	}
	return false
}

func jwtExpiry(token string) (time.Time, bool) {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return time.Time{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}, false
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Exp <= 0 {
		return time.Time{}, false
	}
	return time.Unix(claims.Exp, 0), true
}

func (s *Server) currentSession(ctx context.Context) (session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session.Token != "" && time.Now().Before(s.session.ExpiresAt) {
		return s.session, nil
	}
	payload, err := json.Marshal(map[string]string{
		"username": s.cfg.AdminUser,
		"password": s.credential,
	})
	if err != nil {
		return session{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.Upstream+"/auth/simple/login", strings.NewReader(string(payload)))
	if err != nil {
		return session{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return session{}, fmt.Errorf("connexion LLDAP admin: %w", err)
	}
	defer resp.Body.Close()
	var body struct {
		Token        string `json:"token"`
		RefreshToken string `json:"refreshToken"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return session{}, fmt.Errorf("réponse login LLDAP invalide: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || strings.TrimSpace(body.Token) == "" {
		return session{}, fmt.Errorf("login LLDAP admin échoué (HTTP %d)", resp.StatusCode)
	}
	expires := time.Now().Add(30 * time.Minute)
	if exp, ok := jwtExpiry(body.Token); ok {
		candidate := exp.Add(-5 * time.Minute)
		if candidate.Before(time.Now().Add(2 * time.Minute)) {
			candidate = time.Now().Add(2 * time.Minute)
		}
		expires = candidate
	}
	s.session = session{Token: body.Token, RefreshToken: body.RefreshToken, ExpiresAt: expires}
	s.logger.Info("lldap_sso_admin_login", "upstream", s.cfg.Upstream, "admin_user", s.cfg.AdminUser)
	return s.session, nil
}

func (s *Server) requestCookie(sess session) string {
	parts := []string{tokenCookieName + "=" + sess.Token}
	if sess.RefreshToken != "" {
		parts = append(parts, refreshCookieName+"="+sess.RefreshToken)
	}
	return strings.Join(parts, "; ")
}

func (s *Server) responseCookies(sess session) []*http.Cookie {
	// CookieSecure vaut true par défaut ; false est réservé au développement local HTTP/tests.
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	cookies := []*http.Cookie{{
		Name: tokenCookieName, Value: sess.Token, Path: "/", MaxAge: 86400,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteStrictMode,
	}}
	if sess.RefreshToken != "" {
		// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
		cookies = append(cookies, &http.Cookie{
			Name: refreshCookieName, Value: sess.RefreshToken, Path: "/auth", MaxAge: 30 * 86400,
			HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteStrictMode,
		})
	}
	return cookies
}

type cookieWriter struct {
	http.ResponseWriter
	cookies []*http.Cookie
	wrote   bool
}

func (w *cookieWriter) WriteHeader(code int) {
	if !w.wrote {
		h := w.Header()
		values := h.Values("Set-Cookie")
		h.Del("Set-Cookie")
		for _, value := range values {
			if strings.HasPrefix(value, "token=") || strings.HasPrefix(value, "refresh_token=") {
				continue
			}
			h.Add("Set-Cookie", value)
		}
		for _, cookie := range w.cookies {
			http.SetCookie(w.ResponseWriter, cookie)
		}
		w.wrote = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *cookieWriter) Write(data []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(data)
}

func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		if !s.sources.Allow(r) {
			http.Error(w, "source non autorisée", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/auth/logout" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if !s.authorized(r) {
			http.Error(w, "SSO Authelia requis (groupe admins)", http.StatusForbidden)
			return
		}
		sess, err := s.currentSession(r.Context())
		if err != nil {
			s.logger.Warn("lldap_sso_proxy_error", "error", err.Error())
			http.Error(w, "annuaire temporairement indisponible", http.StatusBadGateway)
			return
		}
		r.Header.Set("Cookie", s.requestCookie(sess))
		r.Header.Set("Authorization", "Bearer "+sess.Token)
		cw := &cookieWriter{ResponseWriter: w, cookies: s.responseCookies(sess)}
		s.proxy.ServeHTTP(cw, r)
	})
}

func (s *Server) Run(ctx context.Context) error {
	srv := &http.Server{
		Addr:              s.cfg.ListenAddr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	s.logger.Info("lldap_sso_proxy_started", "addr", s.cfg.ListenAddr, "upstream", s.cfg.Upstream)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
