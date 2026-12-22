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
	host   string
	target string
	proxy  *httputil.ReverseProxy
}

type Server struct {
	mu     sync.RWMutex
	routes map[string]*route
	cm     *certmagic.Config
	ctx    context.Context
}

type Config struct {
	HTTPAddr    string
	HTTPSAddr   string
	CertFile    string
	KeyFile     string
	StateDir    string
	ACMEEmail   string
	ACMEHosts   []string
	ACMEEnabled bool
}

var hostRE = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?$`)

func New() *Server { return &Server{routes: map[string]*route{}} }

func normalizeHost(host string) (string, error) {
	host = strings.ToLower(strings.TrimSpace(host))
	if !hostRE.MatchString(host) || strings.Contains(host, "..") {
		return "", fmt.Errorf("hôte invalide: %q", host)
	}
	return host, nil
}

func newRoute(host, target string) (route, error) {
	host, err := normalizeHost(host)
	if err != nil {
		return route{}, err
	}
	if !strings.Contains(target, "://") {
		target = "http://" + target
	}
	u, err := url.Parse(target)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Fragment != "" {
		return route{}, fmt.Errorf("cible invalide: %q", target)
	}
	proxy := httputil.NewSingleHostReverseProxy(u)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		http.Error(w, "service indisponible", http.StatusBadGateway)
	}
	return route{host: host, target: target, proxy: proxy}, nil
}

func (s *Server) manageCert(hosts []string) error {
	if len(hosts) == 0 {
		return nil
	}
	s.mu.RLock()
	cm, ctx := s.cm, s.ctx
	s.mu.RUnlock()
	if cm == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := cm.ManageAsync(ctx, hosts); err != nil {
		return fmt.Errorf("gestion certificat ACME: %w", err)
	}
	return nil
}

func (s *Server) AddRoute(host, target string) error {
	rt, err := newRoute(host, target)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.routes[rt.host] = &rt
	s.mu.Unlock()
	return s.manageCert([]string{rt.host})
}

func (s *Server) UpdateRoutes(ctx context.Context, routes map[string]string) error {
	next := map[string]*route{}
	for host, target := range routes {
		rt, err := newRoute(host, target)
		if err != nil {
			return err
		}
		if _, exists := next[rt.host]; exists {
			return fmt.Errorf("hôte dupliqué: %q", rt.host)
		}
		next[rt.host] = &rt
	}
	changed := []string{}
	s.mu.Lock()
	for host, rt := range next {
		cur, exists := s.routes[host]
		if exists && cur.target == rt.target {
			continue
		}
		s.routes[host] = rt
		changed = append(changed, host)
	}
	for host := range s.routes {
		if _, ok := next[host]; !ok {
			delete(s.routes, host)
		}
	}
	cm, cctx := s.cm, s.ctx
	s.mu.Unlock()
	if cm != nil && len(changed) > 0 {
		if cctx == nil {
			cctx = ctx
		}
		if cctx == nil {
			cctx = context.Background()
		}
		if err := cm.ManageAsync(cctx, changed); err != nil {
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
		rt := s.routes[host]
		s.mu.RUnlock()
		if rt == nil || rt.proxy == nil {
			http.NotFound(w, r)
			return
		}
		rt.proxy.ServeHTTP(w, r)
	})
}

func (s *Server) Run(ctx context.Context, cfg Config) error {
	handler := s.Handler()
	useACME := cfg.ACMEEnabled || len(cfg.ACMEHosts) > 0
	if cfg.HTTPSAddr == "" && !useACME && cfg.CertFile == "" {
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
	if cfg.HTTPSAddr != "" && !useACME && (cfg.CertFile == "" || cfg.KeyFile == "") {
		return errors.New("certificat TLS statique (CertFile/KeyFile) ou ACME requis pour HTTPS")
	}
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	s.mu.Lock()
	s.ctx = ctx
	s.mu.Unlock()
	if useACME {
		if strings.TrimSpace(cfg.StateDir) == "" {
			return errors.New("StateDir requis pour ACME/certmagic")
		}
		storage := &certmagic.FileStorage{Path: filepath.Join(cfg.StateDir, "certmagic")}
		issuer := &certmagic.ACMEIssuer{CA: certmagic.LetsEncryptProductionCA, Email: cfg.ACMEEmail, Agreed: true}
		var cm *certmagic.Config
		cache := certmagic.NewCache(certmagic.CacheOptions{GetConfigForCert: func(certmagic.Certificate) (*certmagic.Config, error) { return cm, nil }})
		defer cache.Stop()
		cm = certmagic.New(cache, certmagic.Config{Storage: storage, Issuers: []certmagic.Issuer{issuer}})
		if len(cfg.ACMEHosts) > 0 {
			if err := cm.ManageSync(ctx, cfg.ACMEHosts); err != nil {
				return fmt.Errorf("certmagicManage %v: %w", cfg.ACMEHosts, err)
			}
		}
		tlsCfg = cm.TLSConfig()
		tlsCfg.MinVersion = tls.VersionTLS12
		tlsCfg.NextProtos = append([]string{"h2", "http/1.1"}, tlsCfg.NextProtos...)
		s.mu.Lock()
		s.cm = cm
		hosts := make([]string, 0, len(s.routes))
		for host := range s.routes {
			hosts = append(hosts, host)
		}
		s.mu.Unlock()
		if len(hosts) > 0 {
			if err := cm.ManageAsync(ctx, hosts); err != nil {
				return fmt.Errorf("gestion certificat ACME: %w", err)
			}
		}
		var httpSrv *http.Server
		if cfg.HTTPAddr != "" {
			httpHandler := issuer.HTTPChallengeHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "https://"+r.Host+r.URL.RequestURI(), http.StatusMovedPermanently)
			}))
			httpSrv = &http.Server{Addr: cfg.HTTPAddr, Handler: httpHandler, ReadHeaderTimeout: 5 * time.Second}
			errCh := make(chan error, 1)
			go func() { errCh <- httpSrv.ListenAndServe() }()
			defer func() {
				c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = httpSrv.Shutdown(c)
			}()
			go func() {
				<-ctx.Done()
				c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = httpSrv.Shutdown(c)
			}()
			select {
			case err := <-errCh:
				if err != nil && !errors.Is(err, http.ErrServerClosed) {
					return err
				}
			default:
			}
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
