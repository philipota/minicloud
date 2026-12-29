package ingress

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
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
	profile  string
	proxy    *httputil.ReverseProxy
	internal bool
}

// StreamRoute is a public TCP TLS endpoint terminated by MiniCloud in
// minicloud termination mode. The public certificate comes from certmagic and
// the upstream must be an internal-CA TLS listener.
type StreamRoute struct {
	Host       string `json:"host"`
	TargetHost string `json:"targetHost"`
	TargetPort int    `json:"targetPort"`
	ServerName string `json:"serverName"`
}

// RouteConfig describes one ingress route. Profile selects the per-route
// read/write deadline policy (browser, api, service, upload, streaming, static).
type RouteConfig struct {
	Target  string
	Profile string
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

const (
	DefaultReadHeaderTimeout = 10 * time.Second
	// Global server deadlines remain bounded; the route handler then applies
	// the profile-specific deadlines below (upload gets more read time,
	// streaming clears write deadlines, WebSocket upgrades are never capped).
	DefaultReadTimeout                   = 5 * time.Minute
	DefaultWriteTimeout                  = 10 * time.Minute
	DefaultIdleTimeout                   = 2 * time.Minute
	DefaultMaxHeaderBytes                = 1 << 20
	DefaultMaxBodyBytes                  = 512 << 20
	DefaultUpstreamResponseHeaderTimeout = 60 * time.Second
)

type routeTimeouts struct {
	Read  time.Duration
	Write time.Duration
}

var defaultProfileTimeouts = map[string]routeTimeouts{
	"browser":   {Read: 5 * time.Minute, Write: 5 * time.Minute},
	"api":       {Read: 5 * time.Minute, Write: 5 * time.Minute},
	"service":   {Read: 10 * time.Minute, Write: 10 * time.Minute},
	"upload":    {Read: 30 * time.Minute, Write: 10 * time.Minute},
	"streaming": {Read: 0, Write: 0},
	"static":    {Read: 2 * time.Minute, Write: 2 * time.Minute},
}

type Server struct {
	mu              sync.RWMutex
	routeMu         sync.Mutex
	routes          map[string]*route
	certs           certManager
	managed         map[string]bool
	internalCerts   map[string]*tls.Certificate
	pinnedInternal  map[string]bool
	internalDomains []string
	pki             *pki.Manager
	streamMu        sync.RWMutex
	streamRoutes    map[string]StreamRoute
	ctx             context.Context
	trustedProxies  []*net.IPNet
	staticRoutes    map[string]RouteConfig
	maxBodyBytes    int64
	transport       http.RoundTripper
	profileTimeouts map[string]routeTimeouts
	customTimeouts  bool
}

type Config struct {
	HTTPAddr            string
	HTTPSAddr           string
	StreamTLSListen     string
	CertFile            string
	KeyFile             string
	StateDir            string
	ACMEEmail           string
	ACMEHosts           []string
	ACMEEnabled         bool
	PKI                 *pki.Manager
	InternalDomains     []string
	InternalIngressHost string
	CertRenewInterval   time.Duration
	DNS01Solver         acmez.Solver

	// Hardening limits. Zero values use safe defaults.
	ReadHeaderTimeout             time.Duration
	ReadTimeout                   time.Duration
	WriteTimeout                  time.Duration
	IdleTimeout                   time.Duration
	MaxHeaderBytes                int
	MaxBodyBytes                  int64
	UpstreamResponseHeaderTimeout time.Duration
}

var hostRE = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?$`)

func New() *Server {
	return &Server{
		routes: map[string]*route{}, managed: map[string]bool{}, internalCerts: map[string]*tls.Certificate{}, pinnedInternal: map[string]bool{}, streamRoutes: map[string]StreamRoute{},
		maxBodyBytes:    DefaultMaxBodyBytes,
		transport:       newProxyTransport(DefaultUpstreamResponseHeaderTimeout),
		profileTimeouts: defaultProfileTimeouts,
	}
}

func durationOrDefault(value, fallback time.Duration) time.Duration {
	if value <= 0 {
		return fallback
	}
	return value
}

func maxHeaderBytesOrDefault(value int) int {
	if value <= 0 {
		return DefaultMaxHeaderBytes
	}
	return value
}

func maxBodyBytesOrDefault(value int64) int64 {
	if value <= 0 {
		return DefaultMaxBodyBytes
	}
	return value
}

func upstreamResponseHeaderTimeoutOrDefault(value time.Duration) time.Duration {
	return durationOrDefault(value, DefaultUpstreamResponseHeaderTimeout)
}

func newHTTPServer(addr string, handler http.Handler, tlsCfg *tls.Config, cfg Config) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		TLSConfig:         tlsCfg,
		ReadHeaderTimeout: durationOrDefault(cfg.ReadHeaderTimeout, DefaultReadHeaderTimeout),
		ReadTimeout:       durationOrDefault(cfg.ReadTimeout, DefaultReadTimeout),
		WriteTimeout:      durationOrDefault(cfg.WriteTimeout, DefaultWriteTimeout),
		IdleTimeout:       durationOrDefault(cfg.IdleTimeout, DefaultIdleTimeout),
		MaxHeaderBytes:    maxHeaderBytesOrDefault(cfg.MaxHeaderBytes),
	}
}

func newProxyTransport(responseHeaderTimeout time.Duration) *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.ResponseHeaderTimeout = responseHeaderTimeout
	transport.IdleConnTimeout = 90 * time.Second
	transport.MaxIdleConns = 100
	transport.MaxIdleConnsPerHost = 32
	transport.TLSHandshakeTimeout = 10 * time.Second
	transport.ExpectContinueTimeout = time.Second
	transport.ForceAttemptHTTP2 = true
	return transport
}

func (s *Server) SetMaxBodyBytes(limit int64) {
	s.mu.Lock()
	s.maxBodyBytes = maxBodyBytesOrDefault(limit)
	s.mu.Unlock()
}

func (s *Server) currentMaxBodyBytes() int64 {
	s.mu.RLock()
	limit := s.maxBodyBytes
	s.mu.RUnlock()
	return maxBodyBytesOrDefault(limit)
}

func (s *Server) configureProxyTransport(timeout time.Duration) {
	transport := newProxyTransport(upstreamResponseHeaderTimeoutOrDefault(timeout))
	s.mu.RLock()
	m := s.pki
	s.mu.RUnlock()
	if m != nil {
		if raw, err := m.TrustBundlePEM(); err == nil {
			pool := x509.NewCertPool()
			if pool.AppendCertsFromPEM(raw) {
				transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}
			}
		}
	}
	s.mu.Lock()
	s.transport = transport
	for _, rt := range s.routes {
		if rt != nil && rt.proxy != nil {
			rt.proxy.Transport = transport
		}
	}
	s.mu.Unlock()
}

func configureProfileTimeouts(s *Server, cfg Config) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cfg.ReadTimeout > 0 || cfg.WriteTimeout > 0 {
		// An explicit global timeout wins over profile defaults.
		s.customTimeouts = true
		return
	}
	s.customTimeouts = false
	s.profileTimeouts = defaultProfileTimeouts
}

func (s *Server) timeoutForProfile(profile string) (routeTimeouts, bool) {
	s.mu.RLock()
	custom := s.customTimeouts
	table := s.profileTimeouts
	s.mu.RUnlock()
	if custom {
		return routeTimeouts{}, false
	}
	profile = strings.ToLower(strings.TrimSpace(profile))
	if table != nil {
		if t, ok := table[profile]; ok {
			return t, true
		}
	}
	if t, ok := defaultProfileTimeouts[profile]; ok {
		return t, true
	}
	if t, ok := defaultProfileTimeouts["browser"]; ok {
		return t, true
	}
	return routeTimeouts{}, false
}

func isUpgradeRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if strings.TrimSpace(r.Header.Get("Upgrade")) != "" {
		return true
	}
	for _, value := range r.Header.Values("Connection") {
		for _, part := range strings.Split(value, ",") {
			switch strings.ToLower(strings.TrimSpace(part)) {
			case "upgrade", "keep-alive-upgrade":
				return true
			}
		}
	}
	return false
}

func applyRouteDeadlines(w http.ResponseWriter, r *http.Request, timeouts routeTimeouts, ok bool) {
	if !ok || isUpgradeRequest(r) {
		return
	}
	controller := http.NewResponseController(w)
	readDeadline := time.Time{}
	if timeouts.Read > 0 {
		readDeadline = time.Now().Add(timeouts.Read)
	}
	writeDeadline := time.Time{}
	if timeouts.Write > 0 {
		writeDeadline = time.Now().Add(timeouts.Write)
	}
	_ = controller.SetReadDeadline(readDeadline)
	_ = controller.SetWriteDeadline(writeDeadline)
}

func (s *Server) proxyTransport() http.RoundTripper {
	s.mu.RLock()
	transport := s.transport
	s.mu.RUnlock()
	if transport == nil {
		return newProxyTransport(DefaultUpstreamResponseHeaderTimeout)
	}
	return transport
}

// ConfigureTrustedProxies declares the proxy networks whose X-Forwarded-* and
// X-Request-ID headers are trusted. Loopback is appropriate when the only
// caller is the local Corvus edge; direct clients never get to spoof headers.
func (s *Server) ConfigureTrustedProxies(entries []string) error {
	nets := make([]*net.IPNet, 0, len(entries))
	for _, raw := range entries {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if strings.Contains(raw, "/") {
			_, ipnet, err := net.ParseCIDR(raw)
			if err != nil || ipnet == nil {
				return fmt.Errorf("proxy de confiance invalide: %q", raw)
			}
			nets = append(nets, ipnet)
			continue
		}
		ip := net.ParseIP(raw)
		if ip == nil {
			return fmt.Errorf("proxy de confiance invalide: %q", raw)
		}
		bits := 128
		if v4 := ip.To4(); v4 != nil {
			ip = v4
			bits = 32
		}
		nets = append(nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
	}
	s.mu.Lock()
	s.trustedProxies = nets
	s.mu.Unlock()
	return nil
}

// SetStaticRoutes registers platform hosts (for example the control-plane
// public URL) that are merged with store-derived routes on every sync.
func (s *Server) SetStaticRoutes(routes map[string]string) error {
	configs := make(map[string]RouteConfig, len(routes))
	for host, target := range routes {
		configs[host] = RouteConfig{Target: target, Profile: "browser"}
	}
	return s.SetStaticRouteConfigs(configs)
}

// SetStaticRouteConfigs registers platform routes with an explicit ingress
// profile (for example streaming for Chat WebSocket/BOSH).
func (s *Server) SetStaticRouteConfigs(routes map[string]RouteConfig) error {
	validated := map[string]RouteConfig{}
	for host, cfg := range routes {
		profile := strings.ToLower(strings.TrimSpace(cfg.Profile))
		if profile == "" {
			profile = "browser"
		}
		rt, err := newRouteWithProfile(host, cfg.Target, profile, nil)
		if err != nil {
			return err
		}
		if _, exists := validated[rt.host]; exists {
			return fmt.Errorf("hôte statique dupliqué: %q", rt.host)
		}
		validated[rt.host] = RouteConfig{Target: cfg.Target, Profile: profile}
	}
	s.mu.Lock()
	s.staticRoutes = validated
	s.mu.Unlock()
	return nil
}

func (s *Server) staticRoutesSnapshot() map[string]RouteConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]RouteConfig, len(s.staticRoutes))
	for host, cfg := range s.staticRoutes {
		out[host] = cfg
	}
	return out
}

func (s *Server) isTrustedProxy(ip net.IP) bool {
	if ip == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, network := range s.trustedProxies {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

var requestIDRE = regexp.MustCompile(`^[A-Za-z0-9._-]{8,128}$`)

func isValidRequestID(id string) bool { return requestIDRE.MatchString(id) }

func newRequestID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("mc-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

func remoteIPFrom(addr string) net.IP {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		host = strings.TrimSpace(addr)
	}
	return net.ParseIP(strings.Trim(host, "[]"))
}

// prepareForwardedHeaders enforces the ingress trust boundary and returns the
// request id propagated to the upstream and audit trail.
func (s *Server) prepareForwardedHeaders(r *http.Request) string {
	remoteIP := remoteIPFrom(r.RemoteAddr)
	trusted := remoteIP != nil && s.isTrustedProxy(remoteIP)
	requestID := ""
	if trusted {
		if candidate := strings.TrimSpace(r.Header.Get("X-Request-ID")); isValidRequestID(candidate) {
			requestID = candidate
		}
	}
	if requestID == "" {
		requestID = newRequestID()
	}
	r.Header.Set("X-Request-ID", requestID)
	r.Header.Del("Forwarded")

	if trusted {
		chain := splitAndValidateIPs(r.Header.Get("X-Forwarded-For"))
		if len(chain) == 0 {
			chain = []string{remoteIP.String()}
		}
		r.Header.Set("X-Forwarded-For", strings.Join(chain, ", "))
		r.Header.Set("X-Real-IP", chain[0])
		proto := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")))
		if proto != "http" && proto != "https" {
			proto = "http"
			if r.TLS != nil {
				proto = "https"
			}
		}
		r.Header.Set("X-Forwarded-Proto", proto)
		host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
		if host == "" || strings.ContainsAny(host, "\r\n") {
			host = r.Host
		}
		r.Header.Set("X-Forwarded-Host", host)
		return requestID
	}
	clientIP := ""
	if remoteIP != nil {
		clientIP = remoteIP.String()
	}
	r.Header.Set("X-Forwarded-For", clientIP)
	r.Header.Set("X-Real-IP", clientIP)
	proto := "http"
	if r.TLS != nil {
		proto = "https"
	}
	r.Header.Set("X-Forwarded-Proto", proto)
	r.Header.Set("X-Forwarded-Host", r.Host)
	return requestID
}

func splitAndValidateIPs(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		ip := net.ParseIP(strings.TrimSpace(part))
		if ip == nil {
			return nil
		}
		out = append(out, ip.String())
	}
	return out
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
	s.configureProxyTransport(DefaultUpstreamResponseHeaderTimeout)
}

// EnsureInternalHost pins an internal-CA server certificate for host. It is
// used for the fixed internal ingress hostname that Corvus verifies over its
// HTTPS upstream; unlike route certificates it is not removed by route sync.
func (s *Server) EnsureInternalHost(host string) error {
	normalized, err := normalizeHost(host)
	if err != nil {
		return err
	}
	if !s.isInternalHost(normalized) {
		return fmt.Errorf("hôte d'ingress interne hors domaine interne: %q", host)
	}
	s.mu.Lock()
	s.pinnedInternal[normalized] = true
	s.mu.Unlock()
	return s.issueInternalHost(normalized, false)
}

// UpdateStreamRoutes atomically replaces the public TCP TLS stream targets
// (MQTT TLS in minicloud termination mode).
func (s *Server) UpdateStreamRoutes(routes map[string]StreamRoute) error {
	next := make(map[string]StreamRoute, len(routes))
	for rawHost, route := range routes {
		host, err := normalizeHost(rawHost)
		if err != nil {
			return err
		}
		targetHost := strings.TrimSpace(route.TargetHost)
		ip := net.ParseIP(targetHost)
		if targetHost == "" || (ip == nil || !ip.IsLoopback()) {
			return fmt.Errorf("cible stream TLS non loopback pour %s: %q", host, route.TargetHost)
		}
		if route.TargetPort <= 0 || route.TargetPort > 65535 {
			return fmt.Errorf("port cible stream TLS invalide pour %s: %d", host, route.TargetPort)
		}
		serverName := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(route.ServerName)), ".")
		if serverName == "" || !hostRE.MatchString(serverName) {
			return fmt.Errorf("nom serveur stream TLS invalide pour %s: %q", host, route.ServerName)
		}
		next[host] = StreamRoute{Host: host, TargetHost: targetHost, TargetPort: route.TargetPort, ServerName: serverName}
	}
	s.streamMu.Lock()
	s.streamRoutes = next
	s.streamMu.Unlock()
	return nil
}

func (s *Server) streamRoute(host string) (StreamRoute, bool) {
	host = strings.ToLower(strings.TrimSpace(host))
	s.streamMu.RLock()
	route, ok := s.streamRoutes[host]
	s.streamMu.RUnlock()
	return route, ok
}

func (s *Server) runStreamTLS(ctx context.Context, listen string, publicTLS *tls.Config) error {
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return fmt.Errorf("écoute stream TLS %s: %w", listen, err)
	}
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	for {
		raw, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return err
		}
		go s.handleStreamTLS(ctx, raw, publicTLS)
	}
}

func (s *Server) handleStreamTLS(ctx context.Context, raw net.Conn, publicTLS *tls.Config) {
	defer raw.Close()
	conn := tls.Server(raw, publicTLS)
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	if err := conn.HandshakeContext(ctx); err != nil {
		return
	}
	_ = conn.SetDeadline(time.Time{})
	state := conn.ConnectionState()
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(state.ServerName), "."))
	if host == "" {
		return
	}
	route, ok := s.streamRoute(host)
	if !ok {
		return
	}
	s.mu.RLock()
	pkiMgr := s.pki
	s.mu.RUnlock()
	if pkiMgr == nil {
		return
	}
	pem, err := pkiMgr.TrustBundlePEM()
	if err != nil {
		return
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return
	}
	dialCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	dialer := &tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second}, Config: &tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs:    pool,
		ServerName: route.ServerName,
	}}
	upstream, err := dialer.DialContext(dialCtx, "tcp", net.JoinHostPort(route.TargetHost, fmt.Sprintf("%d", route.TargetPort)))
	if err != nil {
		return
	}
	defer upstream.Close()
	done := make(chan struct{}, 1)
	go func() {
		_, _ = io.Copy(upstream, conn)
		if cw, ok := upstream.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
		done <- struct{}{}
	}()
	_, _ = io.Copy(conn, upstream)
	_ = conn.CloseWrite()
	select {
	case <-done:
	case <-ctx.Done():
	}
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
	return newRouteWithTransport(host, target, nil)
}

func newRouteWithTransport(host, target string, transport http.RoundTripper) (route, error) {
	return newRouteWithProfile(host, target, "", transport)
}

func newRouteWithProfile(host, target, profile string, transport http.RoundTripper) (route, error) {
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
	// Construire ReverseProxy directement avec Rewrite (sans Director déprécié)
	// garantit que les en-têtes sanitizés ne sont pas supprimés après coup.
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(u)
			pr.Out.Host = pr.In.Host
			// ReverseProxy deletes these headers before calling Rewrite; restore the
			// sanitized values prepared by the ingress trust-boundary handler.
			for _, name := range []string{"X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-IP", "X-Request-ID"} {
				if values := pr.In.Header.Values(name); len(values) > 0 {
					pr.Out.Header[name] = append([]string(nil), values...)
				}
			}
		},
	}
	if transport != nil {
		proxy.Transport = transport
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "service indisponible", http.StatusBadGateway)
	}
	return route{host: host, target: target, profile: strings.ToLower(strings.TrimSpace(profile)), proxy: proxy}, nil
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
	return s.AddRouteWithProfile(host, target, "")
}

func (s *Server) AddRouteWithProfile(host, target, profile string) error {
	rt, err := newRouteWithProfile(host, target, profile, s.proxyTransport())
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
	configs := make(map[string]RouteConfig, len(routes))
	for host, target := range routes {
		configs[host] = RouteConfig{Target: target}
	}
	return s.UpdateRouteConfigs(ctx, configs)
}

func (s *Server) UpdateRouteConfigs(ctx context.Context, routes map[string]RouteConfig) error {
	next := map[string]*route{}
	for host, cfg := range routes {
		rt, err := newRouteWithProfile(host, cfg.Target, cfg.Profile, s.proxyTransport())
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
		if exists && cur.target == rt.target && cur.internal == rt.internal && cur.profile == rt.profile {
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
		if _, ok := next[host]; !ok && !s.pinnedInternal[host] {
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
		requestID := s.prepareForwardedHeaders(r)
		w.Header().Set("X-Request-ID", requestID)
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
		if r.Body != nil {
			limit := s.currentMaxBodyBytes()
			if r.ContentLength > limit {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		timeouts, hasTimeouts := s.timeoutForProfile(rt.profile)
		applyRouteDeadlines(w, r, timeouts, hasTimeouts)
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
	s.SetMaxBodyBytes(cfg.MaxBodyBytes)
	configureProfileTimeouts(s, cfg)
	if cfg.PKI != nil || len(cfg.InternalDomains) > 0 {
		s.ConfigureInternalCA(cfg.PKI, cfg.InternalDomains)
	}
	if strings.TrimSpace(cfg.InternalIngressHost) != "" && cfg.PKI != nil {
		if err := s.EnsureInternalHost(cfg.InternalIngressHost); err != nil {
			return err
		}
	}
	s.configureProxyTransport(cfg.UpstreamResponseHeaderTimeout)
	handler := s.Handler()
	useACME := cfg.ACMEEnabled || len(cfg.ACMEHosts) > 0
	if cfg.HTTPSAddr == "" && !useACME && cfg.CertFile == "" {
		srv := newHTTPServer(cfg.HTTPAddr, handler, nil, cfg)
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
			httpSrv = newHTTPServer(cfg.HTTPAddr, httpHandler, nil, cfg)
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
	if strings.TrimSpace(cfg.StreamTLSListen) != "" {
		streamTLS := tlsCfg.Clone()
		streamTLS.NextProtos = nil
		go func() {
			if serr := s.runStreamTLS(ctx, cfg.StreamTLSListen, streamTLS); serr != nil {
				log.Printf("ingress: stream TLS: %v", serr)
			}
		}()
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
	srv := newHTTPServer(cfg.HTTPSAddr, handler, tlsCfg, cfg)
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
