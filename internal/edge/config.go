package edge

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strings"
)

const (
	// DefaultInternalIngressListen is the legacy plaintext HTTP ingress listener.
	DefaultInternalIngressListen = "127.0.0.1:18080"
	// DefaultInternalIngressHTTPSListen is the loopback HTTPS listener used
	// both as Corvus' verified upstream (corvus termination mode) and as the
	// public TLS termination listener reached through Corvus passthrough
	// (minicloud termination mode).
	DefaultInternalIngressHTTPSListen = "127.0.0.1:18081"
	// DefaultPublicMQTTTLSListen is the loopback TLS listener managed by
	// MiniCloud that terminates public MQTT TLS in minicloud termination mode.
	DefaultPublicMQTTTLSListen = "127.0.0.1:18082"
	DefaultEdgeAdminEmail      = "edge@minicloud.local"
	corvusManagedPrefix        = "mc-edge-"
)

const (
	TLSTerminationCorvus    = "corvus"
	TLSTerminationMinicloud = "minicloud"
)

func validEdgeEmail(raw string) bool {
	raw = strings.TrimSpace(raw)
	return raw != "" && len(raw) <= 254 && strings.Contains(raw, "@") && !strings.ContainsAny(raw, "\r\n\x00")
}

// NormalizeACMEEmail selects a valid ACME contact for the automatic edge,
// falling back to configured admin contacts before the local default.
func NormalizeACMEEmail(current, admin, edgeAdmin string) string {
	for _, candidate := range []string{current, admin, edgeAdmin} {
		if validEdgeEmail(candidate) {
			return strings.TrimSpace(candidate)
		}
	}
	return DefaultEdgeAdminEmail
}

// PublicHost returns the normalized public hostname from a public URL, or
// empty for loopback/IP development URLs.
func PublicHost(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return ""
	}
	host, err := normalizeEdgeHost(u.Hostname())
	if err != nil || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return ""
	}
	return host
}

// PlatformSharedHosts returns the public vanity hosts used by the shared
// services (chat, meet, vpn) under the platform hostname.
func PlatformSharedHosts(platformHost string) []string {
	platformHost = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(platformHost)), ".")
	if platformHost == "" {
		return nil
	}
	return []string{
		"chat." + platformHost,
		"meet." + platformHost,
		"vpn." + platformHost,
		"registry." + platformHost,
	}
}

// IsReservedPlatformHost reserves the platform hostname and all its
// subdomains for platform routes (e.g. control plane and platform services).
func IsReservedPlatformHost(host, platformHost string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	platformHost = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(platformHost)), ".")
	if host == "" || platformHost == "" {
		return false
	}
	return host == platformHost || strings.HasSuffix(host, "."+platformHost)
}

// IsReservedEdgeDomain reports whether host is covered by the public platform
// host or by the platform internal domain (both reserved for platform use).
func IsReservedEdgeDomain(host, platformHost, internalDomain string) bool {
	return IsReservedPlatformHost(host, platformHost) || IsReservedPlatformHost(host, internalDomain)
}

// OverlapsDomain reports whether a or b is equal to, or a parent/child of, the
// other. Used to prevent tenant DNS zones from claiming the internal domain.
func OverlapsDomain(a, b string) bool {
	a = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(a)), ".")
	b = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(b)), ".")
	if a == "" || b == "" {
		return false
	}
	return a == b || strings.HasSuffix(a, "."+b) || strings.HasSuffix(b, "."+a)
}

// NormalizeTLSTermination validates the administrator-selected public TLS
// termination point. Empty defaults to Corvus.
func NormalizeTLSTermination(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	switch value {
	case "", TLSTerminationCorvus:
		return TLSTerminationCorvus, nil
	case TLSTerminationMinicloud:
		return TLSTerminationMinicloud, nil
	default:
		return "", fmt.Errorf("terminaison TLS invalide: %q (attendu: corvus ou minicloud)", raw)
	}
}

// InternalIngressHost is the internal-CA DNS name used by Corvus to verify
// the MiniCloud ingress certificate.
func InternalIngressHost(internalDomain string) string {
	domain := strings.Trim(strings.ToLower(strings.TrimSpace(internalDomain)), ".")
	if domain == "" {
		domain = "home.lab"
	}
	return "ingress." + domain
}

// ValidateInternalIngressListen validates a loopback listener on an
// unprivileged port used behind the public edge.
func ValidateInternalIngressListen(raw string) error {
	if !IsInternalIngressListen(raw) {
		return fmt.Errorf("écoute ingress interne invalide: %q (loopback non privilégié requis)", raw)
	}
	return nil
}

// NormalizeLoopbackListen returns raw when it is already a safe loopback
// listener, otherwise fallback (which must itself be a safe loopback listener).
func NormalizeLoopbackListen(raw, fallback string) string {
	if IsInternalIngressListen(raw) {
		return strings.TrimSpace(raw)
	}
	if IsInternalIngressListen(fallback) {
		return strings.TrimSpace(fallback)
	}
	return DefaultInternalIngressHTTPSListen
}

// NormalizeEdgeIngress resolves the ingress listeners for the selected public
// TLS termination mode. In corvus mode ingress only serves loopback HTTPS for
// Corvus' verified internal-CA upstream. In minicloud mode ingress serves the
// public HTTP (ACME/redirect) and HTTPS termination listeners behind Corvus
// raw TCP passthrough.
func NormalizeEdgeIngress(tlsTermination, rawHTTP, rawHTTPS string) (string, string, error) {
	mode, err := NormalizeTLSTermination(tlsTermination)
	if err != nil {
		return "", "", err
	}
	if mode == TLSTerminationMinicloud {
		httpListen := NormalizeLoopbackListen(rawHTTP, DefaultInternalIngressListen)
		httpsListen := NormalizeLoopbackListen(rawHTTPS, DefaultInternalIngressHTTPSListen)
		if httpListen == httpsListen {
			return "", "", fmt.Errorf("écoutes ingress HTTP et HTTPS identiques (%s)", httpListen)
		}
		return httpListen, httpsListen, nil
	}
	httpsListen := rawHTTPS
	if !IsInternalIngressListen(httpsListen) {
		// Migration: an old configuration only set ingress_http=127.0.0.1:18080;
		// prefer the dedicated HTTPS default rather than reusing the plaintext
		// listener.
		httpsListen = DefaultInternalIngressHTTPSListen
	}
	_ = rawHTTP
	return "", NormalizeLoopbackListen(httpsListen, DefaultInternalIngressHTTPSListen), nil
}

// ValidateEdgeOverride validates a resource spec.edge object without resolving
// its profile defaults. It is used at resource admission time.
func ValidateEdgeOverride(raw json.RawMessage) error {
	override, err := parseResourceEdgeSpec(raw)
	if err != nil {
		return err
	}
	if override.Profile != "" {
		if _, ok := LookupProfile(override.Profile); !ok {
			return fmt.Errorf("profil edge inconnu: %q", override.Profile)
		}
	}
	if override.RateLimitPerMinute < 0 || override.RateLimitPerMinute > 100000 {
		return fmt.Errorf("rateLimitPerMinute invalide: %d", override.RateLimitPerMinute)
	}
	if override.MaxUploadMB < 0 || override.MaxUploadMB > 2048 {
		return fmt.Errorf("maxUploadMb invalide: %d", override.MaxUploadMB)
	}
	for _, ex := range override.Exceptions {
		if !allowedExploitCategories[strings.ToLower(strings.TrimSpace(ex.Category))] {
			return fmt.Errorf("exception WAF refusée: %q", ex.Category)
		}
		if strings.TrimSpace(ex.Path) == "" {
			return fmt.Errorf("chemin d'exception WAF requis")
		}
		if err := validateBypassPath(strings.TrimSpace(ex.Path)); err != nil {
			return err
		}
	}
	return nil
}

// IsInternalIngressListen reports whether raw is a safe loopback listener for
// MiniCloud ingress behind the edge (loopback, valid port, not 80/443).
func IsInternalIngressListen(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	host, portText, err := net.SplitHostPort(raw)
	if err != nil {
		return false
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil || !ip.IsLoopback() {
		return false
	}
	port := outputPort(portText)
	if port <= 0 || port > 65535 || port == 80 || port == 443 {
		return false
	}
	return true
}

// NormalizeInternalIngressListen preserves an explicit safe loopback listener
// and otherwise moves ingress to the default private listener.
func NormalizeInternalIngressListen(raw string) string {
	if IsInternalIngressListen(raw) {
		return strings.TrimSpace(raw)
	}
	return DefaultInternalIngressListen
}
