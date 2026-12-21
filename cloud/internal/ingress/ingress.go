package ingress

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/caddyserver/certmagic"
)

type route struct {
	host  string
	proxy *httputil.ReverseProxy
}

type Server struct {
	mu     sync.RWMutex
	routes map[string]*httputil.ReverseProxy
	cm     *certmagic.Config
	ctx    context.Context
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
	cm, ctx := s.cm, s.ctx
	s.mu.Unlock()
	if cm != nil {
		if ctx == nil {
			ctx = context.Background()
		}
		if err := cm.ManageAsync(ctx, []string{host}); err != nil {
			return fmt.Errorf("gestion certificat ACME: %w", err)
		}
	}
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
	s.mu.Lock()
	s.ctx = ctx
	s.mu.Unlock()
	if len(cfg.ACMEHosts) > 0 {
		if strings.TrimSpace(cfg.StateDir) == "" {
			return errors.New("StateDir requis pour ACME/certmagic")
		}
		storage := &certmagic.FileStorage{Path: filepath.Join(cfg.StateDir, "certmagic")}
		issuer := &certmagic.ACMEIssuer{CA: certmagic.LetsEncryptProductionCA, Email: cfg.ACMEEmail, Agreed: true}
		var cm *certmagic.Config
		cache := certmagic.NewCache(certmagic.CacheOptions{GetConfigForCert: func(certmagic.Certificate) (*certmagic.Config, error) { return cm, nil }})
		cm = certmagic.New(cache, certmagic.Config{Storage: storage, Issuers: []certmagic.Issuer{issuer}})
		if err := cm.ManageSync(ctx, cfg.ACMEHosts); err != nil {
			cache.Stop()
			return fmt.Errorf("certmagicManage %v: %w", cfg.ACMEHosts, err)
		}
		tlsCfg = cm.TLSConfig()
		tlsCfg.MinVersion = tls.VersionTLS12
		tlsCfg.NextProtos = append([]string{"h2", "http/1.1"}, tlsCfg.NextProtos...)
		s.mu.Lock()
		s.cm = cm
		s.mu.Unlock()
		if cfg.HTTPAddr != "" {
			httpHandler := issuer.HTTPChallengeHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "https://"+r.Host+r.URL.RequestURI(), http.StatusMovedPermanently)
			}))
			go func() { _ = http.ListenAndServe(cfg.HTTPAddr, httpHandler) }()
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
