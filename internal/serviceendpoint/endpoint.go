// Package serviceendpoint builds stable internal service names and URLs for
// resources reachable from MiniCloud pods.
package serviceendpoint

import (
	"fmt"
	"net"
	"strings"
)

type Endpoint struct {
	Name         string `json:"name"`
	InternalHost string `json:"internalHost"`
	InternalPort int    `json:"internalPort"`
	InternalURL  string `json:"internalUrl"`
	LegacyHost   string `json:"host,omitempty"`
	LegacyPort   int    `json:"port,omitempty"`
}

func NormalizeLabel(value, fallback string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		value = fallback
	}
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		case r == '.' || r == '_' || r == ' ':
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "resource"
	}
	return out
}

// Build returns the deterministic internal DNS name and HTTPS URL for a
// resource port. The legacy host/port remain available for host clients.
func Build(tenant, project, name, internalDomain string, port, legacyPort int, legacyHost string) Endpoint {
	if port <= 0 {
		port = legacyPort
	}
	host := NormalizeLabel(name, "resource") + "." + NormalizeLabel(project, "default") + "." + NormalizeLabel(tenant, "default") + "." + strings.Trim(strings.ToLower(internalDomain), ".")
	if strings.Trim(strings.ToLower(internalDomain), ".") == "" {
		host = NormalizeLabel(name, "resource") + "." + NormalizeLabel(project, "default") + "." + NormalizeLabel(tenant, "default") + ".home.lab"
	}
	return Endpoint{
		Name: name, InternalHost: host, InternalPort: port,
		InternalURL: "https://" + net.JoinHostPort(host, fmt.Sprintf("%d", port)),
		LegacyHost:  legacyHost, LegacyPort: legacyPort,
	}
}
