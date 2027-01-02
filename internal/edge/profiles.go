package edge

import (
	"fmt"
	"regexp"
	"strings"
)

var edgePathRE = regexp.MustCompile(`^/[A-Za-z0-9._~/-]+$`)

// EdgeProfile defines the platform default policy for a traffic class.
type EdgeProfile struct {
	Name                   string
	Description            string
	RequestsPerMinute      int
	MinRequestsPerMinute   int
	Burst                  int
	MaxConnections         int
	MaxUploadMB            int
	BodyInspection         string
	BodyOversizePass       []string
	UnderAttack            string
	SecurityHeaders        string
	UpstreamTimeoutSeconds int
	WebSocket              bool
	BypassPaths            []string
}

var edgeProfiles = map[string]EdgeProfile{
	"browser": {
		Name: "browser", Description: "Browser UI with WAF, automatic under-attack challenge and API/OIDC bypasses",
		RequestsPerMinute: 600, MinRequestsPerMinute: 120, Burst: 120, MaxConnections: 100,
		MaxUploadMB: 64, BodyInspection: "block", UnderAttack: "auto", SecurityHeaders: "basic",
		UpstreamTimeoutSeconds: 60, WebSocket: true,
		BypassPaths: []string{"/api", "/identity", "/auth", "/oauth", "/oauth2", "/.well-known", "/healthz", "/metrics"},
	},
	"api": {
		Name: "api", Description: "HTTP API and CLI/OpenTofu clients; WAF active, no bot challenge",
		RequestsPerMinute: 6000, MinRequestsPerMinute: 600, Burst: 600, MaxConnections: 200,
		MaxUploadMB: 64, BodyInspection: "log", UnderAttack: "off", SecurityHeaders: "off",
		UpstreamTimeoutSeconds: 60, WebSocket: true,
		BypassPaths: []string{"/api", "/identity", "/auth", "/oauth", "/oauth2", "/.well-known", "/healthz", "/metrics"},
	},
	"service": {
		Name: "service", Description: "Machine-to-machine service, webhooks and Git smart HTTP",
		RequestsPerMinute: 3000, MinRequestsPerMinute: 300, Burst: 300, MaxConnections: 200,
		MaxUploadMB: 256, BodyInspection: "log", UnderAttack: "off", SecurityHeaders: "off",
		UpstreamTimeoutSeconds: 300, WebSocket: true,
		BypassPaths: []string{"/api", "/healthz", "/metrics", "/webhook", "/webhooks", "/hooks", "/.well-known"},
	},
	"upload": {
		Name: "upload", Description: "Upload service; larger request bodies pass uninspected past listed prefixes",
		RequestsPerMinute: 1200, MinRequestsPerMinute: 60, Burst: 120, MaxConnections: 100,
		MaxUploadMB: 512, BodyInspection: "log", UnderAttack: "off", SecurityHeaders: "basic",
		UpstreamTimeoutSeconds: 300, WebSocket: false,
		BodyOversizePass: []string{"/upload", "/uploads", "/api", "/webhook", "/webhooks"},
		BypassPaths:      []string{"/upload", "/uploads", "/api", "/webhook", "/webhooks", "/healthz", "/metrics"},
	},
	"streaming": {
		Name: "streaming", Description: "WebSocket and long-lived streams",
		RequestsPerMinute: 1200, MinRequestsPerMinute: 60, Burst: 200, MaxConnections: 200,
		MaxUploadMB: 64, BodyInspection: "log", UnderAttack: "off", SecurityHeaders: "off",
		UpstreamTimeoutSeconds: 3600, WebSocket: true,
		BypassPaths: []string{"/ws", "/stream", "/streams", "/api", "/healthz", "/metrics"},
	},
	"static": {
		Name: "static", Description: "Static web content; WAF active with stricter body inspection",
		RequestsPerMinute: 1200, MinRequestsPerMinute: 60, Burst: 200, MaxConnections: 100,
		MaxUploadMB: 16, BodyInspection: "block", UnderAttack: "off", SecurityHeaders: "basic",
		UpstreamTimeoutSeconds: 30, WebSocket: false,
		BypassPaths: []string{"/.well-known", "/healthz", "/metrics"},
	},
	"registry": {
		Name: "registry", Description: "OCI registry API (token-authenticated); large blobs, no WAF body inspection",
		RequestsPerMinute: 6000, MinRequestsPerMinute: 600, Burst: 600, MaxConnections: 200,
		MaxUploadMB: 2048, BodyInspection: "off", UnderAttack: "off", SecurityHeaders: "off",
		UpstreamTimeoutSeconds: 600, WebSocket: false,
		BypassPaths: []string{"/v2", "/healthz", "/metrics"},
	},
}

func Profiles() []EdgeProfile {
	order := []string{"browser", "api", "service", "upload", "streaming", "static", "registry"}
	out := make([]EdgeProfile, 0, len(order))
	for _, name := range order {
		out = append(out, edgeProfiles[name])
	}
	return out
}

func LookupProfile(name string) (EdgeProfile, bool) {
	p, ok := edgeProfiles[strings.ToLower(strings.TrimSpace(name))]
	return p, ok
}

func defaultProfileFor(provider, kind, name string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) + "/" + strings.ToLower(strings.TrimSpace(kind)) {
	case "web/static":
		return "static"
	case "dev/git":
		return "service"
	case "dbstudio/studio":
		return "browser"
	case "messaging/broker":
		return "streaming"
	}
	// Mobile/API consumers of notify bridges must not receive browser challenges.
	lowerName := strings.ToLower(strings.TrimSpace(name))
	for _, fragment := range []string{"ntfy", "gotify", "webhook", "hook"} {
		if strings.Contains(lowerName, fragment) {
			return "service"
		}
	}
	return "browser"
}

var allowedExploitCategories = map[string]bool{
	"traversal": true, "dotfile": true, "scanner": true, "sqli": true,
	"xss": true, "lfi": true, "php-cgi": true, "php-code": true, "log4shell": true,
}

func validateBypassPath(path string) error {
	if path == "" || path[0] != '/' || path == "/" {
		return fmt.Errorf("chemin de bypass invalide: %q", path)
	}
	if strings.Contains(path, "..") || strings.Contains(path, "//") || strings.HasPrefix(path, "/__corvus") {
		return fmt.Errorf("chemin de bypass interdit: %q", path)
	}
	if len(path) > 200 || strings.ContainsAny(path, " \t\r\n\x00?#") || !edgePathRE.MatchString(path) {
		return fmt.Errorf("chemin de bypass invalide: %q", path)
	}
	return nil
}
