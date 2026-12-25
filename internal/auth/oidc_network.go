package auth

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// LoopbackOIDCAllowed permits loopback OIDC issuers only in a Go test binary
// and only when explicitly opted in. Production binaries ignore the variable.
func LoopbackOIDCAllowed() bool {
	return loopbackOIDCAllowed(flag.Lookup("test.v") != nil)
}

func loopbackOIDCAllowed(testBinary bool) bool {
	if !testBinary {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("MINICLOUD_OIDC_ALLOW_LOOPBACK"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func isLoopbackHostname(host string) bool {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func safeOIDCIP(ip net.IP, allowLoopback bool) bool {
	if ip == nil {
		return false
	}
	if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsPrivate() {
		return false
	}
	if ip.IsLoopback() {
		return allowLoopback
	}
	return true
}

// ValidateExternalIssuerURL rejects HTTP issuers (except explicit local
// loopback test mode), private/link-local/loopback IP literals and malformed
// issuer URLs. DNS names are additionally checked at dial time so a public
// name resolving to an internal address is refused as well.
func ValidateExternalIssuerURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("issuer requis")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.Host == "" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("issuer invalide: %q", raw)
	}
	allowLoopback := LoopbackOIDCAllowed()
	switch strings.ToLower(u.Scheme) {
	case "https":
	case "http":
		if !isLoopbackHostname(u.Hostname()) || !allowLoopback {
			return fmt.Errorf("issuer HTTPS requis: %q", raw)
		}
	default:
		return fmt.Errorf("schéma d'issuer non supporté: %q", raw)
	}
	host := u.Hostname()
	if isLoopbackHostname(host) && !allowLoopback {
		return fmt.Errorf("issuer loopback interdit: %q", raw)
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil && !safeOIDCIP(ip, allowLoopback) {
		return fmt.Errorf("adresse d'issuer interdite: %q", raw)
	}
	return nil
}

func safeOIDCDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	allowLoopback := LoopbackOIDCAllowed()
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, errors.New("adresse OIDC invalide")
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, errors.New("résolution DNS de l'issuer impossible")
	}
	var allowed []net.IP
	for _, candidate := range ips {
		if safeOIDCIP(candidate.IP, allowLoopback) {
			allowed = append(allowed, candidate.IP)
		}
	}
	if len(allowed) == 0 {
		return nil, errors.New("issuer OIDC vers un réseau interdit")
	}
	var lastErr error
	for _, ip := range allowed {
		var dialer net.Dialer
		conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if derr == nil {
			return conn, nil
		}
		lastErr = derr
	}
	if lastErr == nil {
		lastErr = errors.New("connexion issuer OIDC impossible")
	}
	return nil, lastErr
}

func safeOIDCTransport(allowLoopback bool) *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.ResponseHeaderTimeout = 15 * time.Second
	if allowLoopback {
		transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			return safeOIDCDialContext(ctx, network, addr)
		}
	} else {
		transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			return safeOIDCDialContext(ctx, network, addr)
		}
	}
	return transport
}

// NewExternalOIDCHTTPClient builds the safe HTTP client used for external OIDC
// discovery, token exchange and JWKS fetches.
func NewExternalOIDCHTTPClient(timeout time.Duration, caFile string) (*http.Client, error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	transport := safeOIDCTransport(LoopbackOIDCAllowed())
	if strings.TrimSpace(caFile) != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, err
		}
		pool, _ := x509.SystemCertPool()
		if pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("CA PEM invalide")
		}
		transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	return &http.Client{Transport: transport, Timeout: timeout}, nil
}
