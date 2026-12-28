package edge

import (
	"net"
	"strings"
)

const (
	DefaultInternalIngressListen = "127.0.0.1:18080"
	DefaultEdgeAdminEmail        = "edge@minicloud.local"
)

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
