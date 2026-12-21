package ingress

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme/autocert"
)

type route struct {
	host  string
	proxy *httputil.ReverseProxy
}

type Server struct {
	mu     sync.RWMutex
	routes map[string]*httputil.ReverseProxy
}

type Config struct {
	HTTPAddr  string
	HTTPSAddr string
	CertFile  string
	KeyFile   string
	StateDir  string
	ACMEEmail string
	ACMEHosts []string
}

var hostRE = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?$`)

func New() *Server { return &Server{routes: map[string]*httputil.ReverseProxy{}} }

func (s *Server) AddRoute(host, target string) error {
	host = strings.ToLower(strings.TrimSpace(host))
	if !hostRE.MatchString(host) || strings.Contains(host, "..") {
		return fmt.Errorf("hôte invalide: %q", host)
	}
	if !strings.Contains(target, "://") {
		target = "http://" + target
	}
	u, err := url.Parse(target)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("cible invalide: %q", target)
	}
	proxy := httputil.NewSingleHostReverseProxy(u)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		http.Error(w, "service indisponible", http.StatusBadGateway)
	}
	s.mu.Lock()
	s.routes[host] = proxy
	s.mu.Unlock()
	return nil
}

func (s *Server) RemoveRoute(host string) error {
	host = strings.ToLower(strings.TrimSpace(host))
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.routes[host]; !ok {
		return errors.New("route introuvable")
	}
	delete(s.routes, host)
	return nil
}

func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(200)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		host := strings.ToLower(strings.TrimSpace(strings.Split(r.Host, ":")[0]))
		s.mu.RLock()
		proxy := s.routes[host]
		s.mu.RUnlock()
		if proxy == nil {
			http.NotFound(w, r)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

func (s *Server) Run(ctx context.Context, cfg Config) error {
	handler := s.Handler()
	if cfg.HTTPSAddr == "" && cfg.ACMEHosts == nil && cfg.CertFile == "" {
		srv := &http.Server{Addr: cfg.HTTPAddr, Handler: handler, ReadHeaderTimeout: 5 * time.Second}
		go func() {
			<-ctx.Done()
			c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = srv.Shutdown(c)
		}()
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if len(cfg.ACMEHosts) > 0 {
		m := &autocert.Manager{Prompt: autocert.AcceptTOS, HostPolicy: autocert.HostWhitelist(cfg.ACMEHosts...), Cache: autocert.DirCache(cfg.StateDir)}
		if cfg.ACMEEmail != "" {
			m.Email = cfg.ACMEEmail
		}
		tlsCfg.GetCertificate = m.GetCertificate
		if cfg.HTTPAddr != "" {
			go func() { _ = http.ListenAndServe(cfg.HTTPAddr, m.HTTPHandler(nil)) }()
		}
	} else if cfg.CertFile != "" && cfg.KeyFile != "" {
		cert, err := tls.LoadX509KeyPair(cfg.CertFile, cfg.KeyFile)
		if err != nil {
			return err
		}
		tlsCfg.Certificates = []tls.Certificate{cert}
	}
	srv := &http.Server{Addr: cfg.HTTPSAddr, Handler: handler, TLSConfig: tlsCfg, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	if err := srv.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
