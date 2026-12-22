package hawtioproxy

import (
	"context"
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
	cookies   []*http.Cookie
	expiresAt time.Time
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

func ensurePort(listenAddr string) string {
	if _, port, ok := strings.Cut(listenAddr, ":"); ok && port != "" {
		return ":" + port
	}
	return ":17172"
}

func LoadConfig(env map[string]string) (Config, error) {
	cfg := Config{
		ListenAddr:        envOr(env, "PORTAL_ARTEMIS_PROXY_LISTEN_ADDR", ""),
		HealthcheckURL:    envOr(env, "PORTAL_ARTEMIS_PROXY_HEALTHCHECK_URL", ""),
		Upstream:          strings.TrimRight(envOr(env, "PORTAL_ARTEMIS_UPSTREAM_URL", "http://artemis:8161"), "/"),
		AdminUser:         envOr(env, "PORTAL_ARTEMIS_ADMIN_USER", "admin"),
		AdminPasswordFile: envOr(env, "PORTAL_ARTEMIS_ADMIN_PASSWORD_FILE", "/run/secrets/artemis_admin_password"),
		RequiredGroup:     envOr(env, "PORTAL_ARTEMIS_REQUIRED_GROUP", "admins"),
		AllowedSource:     envOr(env, "PORTAL_ARTEMIS_PROXY_ALLOWED_SOURCE", ""),
	}
	if cfg.ListenAddr == "" {
		return cfg, errors.New("PORTAL_ARTEMIS_PROXY_LISTEN_ADDR requis")
	}
	if cfg.HealthcheckURL == "" {
		cfg.HealthcheckURL = "http://127.0.0.1" + ensurePort(cfg.ListenAddr) + "/healthz"
	}
	var err error
	if cfg.CookieSecure, err = parseBool(env["PORTAL_ARTEMIS_COOKIE_SECURE"], true); err != nil {
		return cfg, fmt.Errorf("PORTAL_ARTEMIS_COOKIE_SECURE: %w", err)
	}
	u, err := url.Parse(cfg.Upstream)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return cfg, fmt.Errorf("PORTAL_ARTEMIS_UPSTREAM_URL invalide: %q", cfg.Upstream)
	}
	return cfg, nil
}

func New(cfg Config, logger *slog.Logger) (*Server, error) {
	if logger == nil {
		logger = slog.Default()
	}
	raw, err := os.ReadFile(cfg.AdminPasswordFile)
	if err != nil {
		return nil, fmt.Errorf("lecture secret Artemis admin: %w", err)
	}
	credential := strings.TrimSpace(string(raw))
	if credential == "" {
		return nil, errors.New("secret Artemis admin vide")
	}
	target, err := url.Parse(cfg.Upstream)
	if err != nil || target.Scheme == "" || target.Host == "" {
		return nil, fmt.Errorf("upstream Artemis invalide: %q", cfg.Upstream)
	}
	rp := httputil.NewSingleHostReverseProxy(target)
	director := rp.Director
	rp.Director = func(req *http.Request) {
		director(req)
		req.Host = target.Host
	}
	return &Server{
		cfg:        cfg,
		credential: credential,
		client:     &http.Client{Timeout: 10 * time.Second},
		proxy:      rp,
		logger:     logger,
		sources:    proxyguard.New(cfg.AllowedSource),
	}, nil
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

func (s *Server) currentSession(ctx context.Context) (session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.session.cookies) > 0 && time.Now().Before(s.session.expiresAt) {
		return s.session, nil
	}
	payload, err := json.Marshal(map[string]string{
		"username": s.cfg.AdminUser,
		"password": s.credential,
	})
	if err != nil {
		return session{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.Upstream+"/console/auth/login", strings.NewReader(string(payload)))
	if err != nil {
		return session{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return session{}, fmt.Errorf("connexion Artemis admin: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || len(resp.Cookies()) == 0 {
		return session{}, fmt.Errorf("login Artemis admin échoué (HTTP %d)", resp.StatusCode)
	}
	cookies := resp.Cookies()
	s.session = session{cookies: cookies, expiresAt: time.Now().Add(10 * time.Minute)}
	s.logger.Info("artemis_sso_admin_login", "upstream", s.cfg.Upstream, "admin_user", s.cfg.AdminUser)
	return s.session, nil
}

func (s *Server) requestCookie(sess session) string {
	parts := make([]string, 0, len(sess.cookies))
	for _, cookie := range sess.cookies {
		parts = append(parts, cookie.Name+"="+cookie.Value)
	}
	return strings.Join(parts, "; ")
}

func (s *Server) responseCookies(sess session) []*http.Cookie {
	out := make([]*http.Cookie, 0, len(sess.cookies))
	for _, cookie := range sess.cookies {
		// CookieSecure vaut true par défaut ; false est réservé au développement local HTTP/tests.
		// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
		cp := &http.Cookie{
			Name: cookie.Name, Value: cookie.Value, Path: cookie.Path,
			MaxAge: cookie.MaxAge, HttpOnly: true, Secure: s.cfg.CookieSecure,
			SameSite: http.SameSiteStrictMode,
		}
		if cp.Path == "" {
			cp.Path = "/console"
		}
		out = append(out, cp)
	}
	return out
}

type cookieWriter struct {
	http.ResponseWriter
	cookies []*http.Cookie
	names   map[string]bool
	wrote   bool
}

func (w *cookieWriter) WriteHeader(code int) {
	if !w.wrote {
		h := w.Header()
		for _, value := range append([]string(nil), h.Values("Set-Cookie")...) {
			name, _, _ := strings.Cut(strings.SplitN(value, ";", 2)[0], "=")
			if w.names[strings.TrimSpace(name)] || strings.HasPrefix(strings.ToLower(value), "jsessionid") {
				h.Del("Set-Cookie")
			}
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
		if r.URL.Path == "/console/auth/login" || r.URL.Path == "/console/auth/logout" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if !s.authorized(r) {
			http.Error(w, "SSO Authelia requis (groupe admins)", http.StatusForbidden)
			return
		}
		sess, err := s.currentSession(r.Context())
		if err != nil {
			s.logger.Warn("artemis_sso_proxy_error", "error", err.Error())
			http.Error(w, "console Artemis temporairement indisponible", http.StatusBadGateway)
			return
		}
		r.Header.Set("Cookie", s.requestCookie(sess))
		delete(r.Header, "Authorization")
		names := make(map[string]bool, len(sess.cookies))
		for _, cookie := range sess.cookies {
			names[cookie.Name] = true
		}
		cw := &cookieWriter{ResponseWriter: w, cookies: s.responseCookies(sess), names: names}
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
	s.logger.Info("artemis_sso_proxy_started", "addr", s.cfg.ListenAddr, "upstream", s.cfg.Upstream)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
