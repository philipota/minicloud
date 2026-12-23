package ingress

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/caddyserver/certmagic"
	"github.com/mholt/acmez/v3"
	"github.com/philipota/minicloud/internal/pki"
)

type route struct {
	host     string
	target   string
	proxy    *httputil.ReverseProxy
	internal bool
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
	mu              sync.RWMutex
	routeMu         sync.Mutex
	routes          map[string]*route
	certs           certManager
	managed         map[string]bool
	internalCerts   map[string]*tls.Certificate
	internalDomains []string
	pki             *pki.Manager
	ctx             context.Context
}

type Config struct {
	HTTPAddr          string
	HTTPSAddr         string
	CertFile          string
	KeyFile           string
	StateDir          string
	ACMEEmail         string
	ACMEHosts         []string
	ACMEEnabled       bool
	PKI               *pki.Manager
	InternalDomains   []string
	CertRenewInterval time.Duration
	DNS01Solver       acmez.Solver
}

var hostRE = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?$`)

func New() *Server {
	return &Server{routes: map[string]*route{}, managed: map[string]bool{}, internalCerts: map[string]*tls.Certificate{}}
}

// ConfigureInternalCA enables control-plane TLS for hosts matching one of the
// internal domains. Those hosts always receive a leaf from the internal CA and
// are never requested from public ACME.
func (s *Server) ConfigureInternalCA(m *pki.Manager, domains []string) {
	normalized := make([]string, 0, len(domains))
	for _, d := range domains {
		d = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(d)), ".")
		if d != "" {
			normalized = append(normalized, d)
		}
	}
	s.mu.Lock()
	s.pki = m
	s.internalDomains = normalized
	s.mu.Unlock()
}

func (s *Server) isInternalHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.pki == nil {
		return false
	}
	for _, domain := range s.internalDomains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

func internalLeafName(host string) string {
	name := "ingress-" + host
	if len(name) <= 128 && hostRE.MatchString(host) {
		return name
	}
	sum := sha256.Sum256([]byte(host))
	return "ingress-" + hex.EncodeToString(sum[:12])
}

func (s *Server) issueInternalHost(host string, force bool) error {
	s.mu.RLock()
	m := s.pki
	s.mu.RUnlock()
	if m == nil {
		return errors.New("PKI interne non configurée")
	}
	name := internalLeafName(host)
	req := pki.CertificateRequest{DNSNames: []string{host}, ServerAuth: true}
	if force {
		issued, err := m.IssueCertificate(req)
		if err != nil {
			return err
		}
		if _, err := m.SaveLeaf(name, issued); err != nil {
			return err
		}
		if err := m.WriteLeafMetadata(name, req); err != nil {
			return err
		}
	}
	if _, _, _, err := m.EnsureLeaf(name, req, time.Time{}); err != nil {
		return err
	}
	cert, _, err := m.LoadLeaf(name)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.internalCerts[host] = &cert
	s.mu.Unlock()
	return nil
}

func (s *Server) removeInternalHost(host string) {
	s.mu.Lock()
	delete(s.internalCerts, host)
	m := s.pki
	s.mu.Unlock()
	if m != nil {
		_ = m.RemoveLeaf(internalLeafName(host))
	}
}

// RenewInternalCertificates checks the internal CA hierarchy and renews any
// ingress leaf entering its renewal window. It is safe to call periodically.
func (s *Server) RenewInternalCertificates(ctx context.Context) error {
	s.mu.RLock()
	m := s.pki
	s.mu.RUnlock()
	if m == nil {
		return nil
	}
	res, err := m.CheckAndRotate(time.Time{})
	if err != nil {
		return err
	}
	force := res.RootRotated || res.IntermediateRotated
	s.mu.RLock()
	hosts := make([]string, 0, len(s.internalCerts))
	for host := range s.internalCerts {
		hosts = append(hosts, host)
	}
	s.mu.RUnlock()
	for _, host := range hosts {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.issueInternalHost(host, force); err != nil {
			return err
		}
	}
	return nil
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
	if s.isInternalHost(rt.host) {
		if err := s.issueInternalHost(rt.host, false); err != nil {
			return err
		}
		rt.internal = true
	}
	s.mu.Lock()
	s.routes[rt.host] = &rt
	var manage []string
	if !rt.internal && s.certs != nil && !s.managed[rt.host] {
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
	// Classify routes first and issue internal certificates before touching
	// the live route table, so failures leave the previous state intact.
	for host, rt := range next {
		if s.isInternalHost(host) {
			if err := s.issueInternalHost(host, false); err != nil {
				return err
			}
			rt.internal = true
		}
	}
	var manageHosts, unmanageHosts, removedInternal []string
	s.mu.Lock()
	for host, rt := range next {
		cur, exists := s.routes[host]
		if exists && cur.target == rt.target && cur.internal == rt.internal {
			continue
		}
		s.routes[host] = rt
	}
	for host, rt := range s.routes {
		if _, ok := next[host]; !ok {
			delete(s.routes, host)
			if rt.internal {
				removedInternal = append(removedInternal, host)
			}
		}
	}
	for host := range s.internalCerts {
		if _, ok := next[host]; !ok {
			removedInternal = append(removedInternal, host)
		}
	}
	if s.certs != nil {
		for host, rt := range next {
			if rt.internal {
				if s.managed[host] {
					unmanageHosts = append(unmanageHosts, host)
				}
				continue
			}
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
	for _, host := range uniqueStrings(removedInternal) {
		if !s.isInternalHost(host) {
			continue
		}
		if _, still := next[host]; still {
			continue
		}
		s.removeInternalHost(host)
	}
	return s.applyCertChanges(ctx, manageHosts, uniqueStrings(unmanageHosts))
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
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
	rt := s.routes[host]
	delete(s.routes, host)
	var unmanage []string
	if s.certs != nil && s.managed[host] {
		unmanage = []string{host}
	}
	internal := rt != nil && rt.internal
	s.mu.Unlock()
	if internal {
		s.removeInternalHost(host)
	}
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
	issuer := certmagic.NewACMEIssuer(cm, certmagic.ACMEIssuer{CA: certmagic.LetsEncryptProductionCA, Email: cfg.ACMEEmail, Agreed: true, DNS01Solver: cfg.DNS01Solver})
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
	if cfg.PKI != nil || len(cfg.InternalDomains) > 0 {
		s.ConfigureInternalCA(cfg.PKI, cfg.InternalDomains)
	}
	s.mu.RLock()
	hasInternal := s.pki != nil
	s.mu.RUnlock()
	if cfg.HTTPSAddr != "" && !useACME && (cfg.CertFile == "" || cfg.KeyFile == "") && !hasInternal {
		return errors.New("certificat TLS statique (CertFile/KeyFile), ACME ou PKI interne requis pour HTTPS")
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
	if hasInternal {
		baseGetCert := tlsCfg.GetCertificate
		baseCerts := append([]tls.Certificate{}, tlsCfg.Certificates...)
		tlsCfg.GetCertificate = func(hi *tls.ClientHelloInfo) (*tls.Certificate, error) {
			host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(hi.ServerName), "."))
			s.mu.RLock()
			cert := s.internalCerts[host]
			s.mu.RUnlock()
			if cert != nil {
				return cert, nil
			}
			if baseGetCert != nil {
				return baseGetCert(hi)
			}
			if len(baseCerts) > 0 {
				selected := baseCerts[0]
				return &selected, nil
			}
			return nil, fmt.Errorf("aucun certificat TLS pour %q", host)
		}
		tlsCfg.MinVersion = tls.VersionTLS12
		tlsCfg.NextProtos = []string{"h2", "http/1.1"}
	}
	if hasInternal {
		interval := cfg.CertRenewInterval
		if interval <= 0 {
			interval = time.Hour
		}
		go func() {
			if err := s.RenewInternalCertificates(ctx); err != nil {
				log.Printf("ingress: renouvellement certificats internes: %v", err)
			}
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if err := s.RenewInternalCertificates(ctx); err != nil {
						log.Printf("ingress: renouvellement certificats internes: %v", err)
					}
				}
			}
		}()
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
