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

type certManager interface {
	ManageAsync(ctx context.Context, domains []string) error
	RemoveManaged(subjects []certmagic.SubjectIssuer)
}

type certmagicRuntime struct {
	cm    *certmagic.Config
	cache *certmagic.Cache
}

func (c *certmagicRuntime) ManageAsync(ctx context.Context, domains []string) error {
	return c.cm.ManageAsync(ctx, domains)
}

func (c *certmagicRuntime) RemoveManaged(subjects []certmagic.SubjectIssuer) {
	c.cache.RemoveManaged(subjects)
}

type Server struct {
	mu      sync.RWMutex
	routeMu sync.Mutex
	routes  map[string]*route
	certs   certManager
	managed map[string]bool
	ctx     context.Context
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

func New() *Server {
	return &Server{routes: map[string]*route{}, managed: map[string]bool{}}
}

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

func (s *Server) applyCertChanges(ctx context.Context, manageHosts, unmanageHosts []string) error {
	s.mu.RLock()
	certs, baseCtx := s.certs, s.ctx
	s.mu.RUnlock()
	if certs == nil {
		return nil
	}
	if len(unmanageHosts) > 0 {
		subjects := make([]certmagic.SubjectIssuer, 0, len(unmanageHosts))
		for _, host := range unmanageHosts {
			subjects = append(subjects, certmagic.SubjectIssuer{Subject: host})
		}
		certs.RemoveManaged(subjects)
		s.mu.Lock()
		for _, host := range unmanageHosts {
			delete(s.managed, host)
		}
		s.mu.Unlock()
	}
	if len(manageHosts) == 0 {
		return nil
	}
	if baseCtx == nil {
		baseCtx = ctx
	}
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	if err := certs.ManageAsync(baseCtx, manageHosts); err != nil {
		return fmt.Errorf("gestion certificat ACME: %w", err)
	}
	s.mu.Lock()
	if s.managed == nil {
		s.managed = map[string]bool{}
	}
	for _, host := range manageHosts {
		s.managed[host] = true
	}
	s.mu.Unlock()
	return nil
}

func (s *Server) AddRoute(host, target string) error {
	rt, err := newRoute(host, target)
	if err != nil {
		return err
	}
	s.routeMu.Lock()
	defer s.routeMu.Unlock()
	s.mu.Lock()
	s.routes[rt.host] = &rt
	var manage []string
	if s.certs != nil && !s.managed[rt.host] {
		manage = append(manage, rt.host)
	}
	s.mu.Unlock()
	return s.applyCertChanges(context.Background(), manage, nil)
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
	s.routeMu.Lock()
	defer s.routeMu.Unlock()
	var manageHosts, unmanageHosts []string
	s.mu.Lock()
	for host, rt := range next {
		cur, exists := s.routes[host]
		if exists && cur.target == rt.target {
			continue
		}
		s.routes[host] = rt
	}
	for host := range s.routes {
		if _, ok := next[host]; !ok {
			delete(s.routes, host)
		}
	}
	if s.certs != nil {
		for host := range next {
			if !s.managed[host] {
				manageHosts = append(manageHosts, host)
			}
		}
		for host := range s.managed {
			if _, ok := next[host]; !ok {
				unmanageHosts = append(unmanageHosts, host)
			}
		}
	}
	s.mu.Unlock()
	return s.applyCertChanges(ctx, manageHosts, unmanageHosts)
}

func (s *Server) RemoveRoute(host string) error {
	host = strings.ToLower(strings.TrimSpace(host))
	s.routeMu.Lock()
	defer s.routeMu.Unlock()
	s.mu.Lock()
	if _, ok := s.routes[host]; !ok {
		s.mu.Unlock()
		return errors.New("route introuvable")
	}
	delete(s.routes, host)
	var unmanage []string
	if s.certs != nil && s.managed[host] {
		unmanage = []string{host}
	}
	s.mu.Unlock()
	return s.applyCertChanges(context.Background(), nil, unmanage)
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

func newACMEConfig(ctx context.Context, cfg Config) (*certmagic.Config, *certmagic.Cache, *certmagic.ACMEIssuer, error) {
	if strings.TrimSpace(cfg.StateDir) == "" {
		return nil, nil, nil, errors.New("StateDir requis pour ACME/certmagic")
	}
	storage := &certmagic.FileStorage{Path: filepath.Join(cfg.StateDir, "certmagic")}
	var cm *certmagic.Config
	cache := certmagic.NewCache(certmagic.CacheOptions{GetConfigForCert: func(certmagic.Certificate) (*certmagic.Config, error) { return cm, nil }})
	cm = certmagic.New(cache, certmagic.Config{Storage: storage})
	issuer := certmagic.NewACMEIssuer(cm, certmagic.ACMEIssuer{CA: certmagic.LetsEncryptProductionCA, Email: cfg.ACMEEmail, Agreed: true})
	cm.Issuers = []certmagic.Issuer{issuer}
	if len(cfg.ACMEHosts) > 0 {
		if err := cm.ManageSync(ctx, cfg.ACMEHosts); err != nil {
			cache.Stop()
			return nil, nil, nil, fmt.Errorf("certmagicManage %v: %w", cfg.ACMEHosts, err)
		}
	}
	return cm, cache, issuer, nil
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
		cm, cache, issuer, err := newACMEConfig(ctx, cfg)
		if err != nil {
			return err
		}
		defer cache.Stop()
		tlsCfg = cm.TLSConfig()
		tlsCfg.MinVersion = tls.VersionTLS12
		tlsCfg.NextProtos = append([]string{"h2", "http/1.1"}, tlsCfg.NextProtos...)
		s.routeMu.Lock()
		s.mu.Lock()
		s.certs = &certmagicRuntime{cm: cm, cache: cache}
		hosts := make([]string, 0, len(s.routes))
		for host := range s.routes {
			if !s.managed[host] {
				hosts = append(hosts, host)
			}
		}
		s.mu.Unlock()
		applyErr := s.applyCertChanges(ctx, hosts, nil)
		s.routeMu.Unlock()
		if applyErr != nil {
			return applyErr
		}
		var httpSrv *http.Server
		if cfg.HTTPAddr != "" {
			httpHandler := issuer.HTTPChallengeHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// Redirection HTTPS vers le même Host reçu sur l'ingress public, sans cible arbitraire.
				// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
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
