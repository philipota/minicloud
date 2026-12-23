package server

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// cloudSDKHostRoute identifies the Cloud data-plane handler targeted by a
// hostname or path-prefix style SDK request. The rewritten path always points
// at the existing MiniCloud gateway routes; the original /api/v1 routes are
// left untouched by cloudSDKRewriteRequest.
type cloudSDKHostRoute struct {
	kind     string // "vault", "blob", "arm"
	name     string // vault name or storage account when present
	path     string
	basePath string // original path-style SDK base prefix (e.g. /keyvault/orders)
}

// cloudSDKRouteInfo captures enough of the original SDK request to keep
// response URLs (id, nextLink, XML ServiceEndpoint, ...) on the same host/base
// the client used before the gateway path rewrite.
type cloudSDKRouteInfo struct {
	kind      string
	name      string
	host      string // matched SDK hostname (with optional port) for host-based routes
	hostBased bool
	basePath  string // original path-style SDK base prefix for path-based routes
}

type cloudSDKRouteKey struct{}

func cloudSDKRequestRoute(r *http.Request) (cloudSDKRouteInfo, bool) {
	if r == nil {
		return cloudSDKRouteInfo{}, false
	}
	info, ok := r.Context().Value(cloudSDKRouteKey{}).(cloudSDKRouteInfo)
	return info, ok && info.kind != ""
}

func requestScheme(r *http.Request) string {
	scheme := "http"
	if r != nil && r.TLS != nil {
		scheme = "https"
	}
	if r != nil {
		if proto := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); proto == "http" || proto == "https" {
			scheme = proto
		}
	}
	return scheme
}

func requestAuthority(r *http.Request) string {
	if r != nil {
		if host := strings.TrimSpace(r.Host); host != "" {
			return host
		}
	}
	return "localhost"
}

// cloudSDKRouting rewrites SDK-compatible hostnames and prefixes before the
// security middleware and mux see the request. This keeps /api/v1/... routes
// intact while letting Cloud SDK clients address vaults and blob accounts by
// hostname, e.g. https://orders.vault.minicloud.local/secrets/name and
// https://account.blob.minicloud.local/container/blob.
func (s *Server) cloudSDKRouting(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rewritten, ok := cloudSDKRewriteRequest(r); ok {
			next.ServeHTTP(w, rewritten)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// cloudSDKRewriteRequest returns a cloned request with a gateway path when the
// request uses an Cloud SDK hostname or prefix. Existing /api/... paths are
// never rewritten.
func cloudSDKRewriteRequest(r *http.Request) (*http.Request, bool) {
	if r == nil || r.URL == nil {
		return r, false
	}
	path := r.URL.Path
	if path == "" {
		path = "/"
	}
	if strings.HasPrefix(path, "/api/") || path == "/api" {
		return r, false
	}

	if route, ok := cloudSDKRouteFromPath(path); ok {
		info := cloudSDKRouteInfo{kind: route.kind, name: route.name, basePath: route.basePath}
		return cloneCloudSDKRequestWithRoute(r, route.path, info), true
	}

	for _, host := range cloudSDKRequestHosts(r) {
		if vault, ok := cloudSDKVaultFromHost(host); ok {
			rest := strings.TrimPrefix(path, "/")
			rewritten := "/api/v1/keyvault/" + url.PathEscape(vault)
			if rest != "" {
				rewritten += "/" + rest
			}
			info := cloudSDKRouteInfo{kind: "vault", name: vault, host: host, hostBased: true}
			return cloneCloudSDKRequestWithRoute(r, rewritten, info), true
		}
		if account, ok := cloudSDKBlobAccountFromHost(host); ok {
			rest := strings.TrimPrefix(path, "/")
			rewritten := "/api/v1/storage/objects/"
			if rest != "" {
				rewritten += rest
			}
			info := cloudSDKRouteInfo{kind: "blob", name: account, host: host, hostBased: true}
			return cloneCloudSDKRequestWithRoute(r, rewritten, info), true
		}
		if cloudSDKHostIsManagement(host) {
			rest := strings.TrimPrefix(path, "/")
			rewritten := "/api/v1/resources"
			if rest != "" {
				rewritten += "/" + rest
			}
			info := cloudSDKRouteInfo{kind: "arm", host: host, hostBased: true}
			return cloneCloudSDKRequestWithRoute(r, rewritten, info), true
		}
	}
	return r, false
}

func cloneCloudSDKRequest(r *http.Request, newPath string) *http.Request {
	if !strings.HasPrefix(newPath, "/") {
		newPath = "/" + newPath
	}
	cloned := r.Clone(r.Context())
	u := *r.URL
	u.Path = newPath
	u.RawPath = ""
	cloned.URL = &u
	return cloned
}

func cloneCloudSDKRequestWithRoute(r *http.Request, newPath string, info cloudSDKRouteInfo) *http.Request {
	cloned := cloneCloudSDKRequest(r, newPath)
	ctx := context.WithValue(cloned.Context(), cloudSDKRouteKey{}, info)
	return cloned.WithContext(ctx)
}

func cloudSDKRequestHosts(r *http.Request) []string {
	hosts := make([]string, 0, 2)
	if host := strings.TrimSpace(r.Host); host != "" {
		hosts = append(hosts, host)
	}
	if forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); forwarded != "" {
		if idx := strings.IndexByte(forwarded, ','); idx >= 0 {
			forwarded = forwarded[:idx]
		}
		forwarded = strings.TrimSpace(forwarded)
		if forwarded != "" {
			hosts = append(hosts, forwarded)
		}
	}
	return hosts
}

func cloudSDKHostname(raw string) string {
	host := strings.TrimSpace(raw)
	if host == "" {
		return ""
	}
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		host = parsed
	} else {
		// Host headers may omit brackets for plain host:port values.
		if idx := strings.LastIndexByte(host, ':'); idx > 0 && strings.Count(host, ":") == 1 {
			host = host[:idx]
		}
	}
	host = strings.TrimSuffix(strings.TrimSpace(host), ".")
	return strings.ToLower(host)
}

func validCloudSDKResourceName(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" || len(name) > 64 || name == "." || name == ".." {
		return false
	}
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			continue
		}
		return false
	}
	return true
}

func cloudSDKServiceNameFromHost(rawHost, service string) (string, bool) {
	host := cloudSDKHostname(rawHost)
	if host == "" {
		return "", false
	}
	labels := strings.Split(host, ".")
	for i, label := range labels {
		// Standard Cloud-style names: <name>.<service>.<domain...>, e.g.
		// orders.vault.minicloud.local or account.blob.core.windows.net.
		if label == service {
			if i > 0 && validCloudSDKResourceName(labels[i-1]) {
				return strings.ToLower(labels[i-1]), true
			}
			if i+1 < len(labels) && validCloudSDKResourceName(labels[i+1]) {
				return strings.ToLower(labels[i+1]), true
			}
		}
		// Also accept compact forms such as vault-orders.local and
		// orders-vault.local for homelab DNS setups.
		if strings.HasPrefix(label, service+"-") {
			name := strings.TrimPrefix(label, service+"-")
			if validCloudSDKResourceName(name) {
				return strings.ToLower(name), true
			}
		}
		if strings.HasSuffix(label, "-"+service) {
			name := strings.TrimSuffix(label, "-"+service)
			if validCloudSDKResourceName(name) {
				return strings.ToLower(name), true
			}
		}
	}
	return "", false
}

func cloudSDKVaultFromHost(rawHost string) (string, bool) {
	return cloudSDKServiceNameFromHost(rawHost, "vault")
}

func cloudSDKBlobAccountFromHost(rawHost string) (string, bool) {
	return cloudSDKServiceNameFromHost(rawHost, "blob")
}

func cloudSDKHostIsManagement(rawHost string) bool {
	host := cloudSDKHostname(rawHost)
	if host == "" {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if label == "management" || label == "arm" {
			return true
		}
	}
	return false
}

func cloudSDKRouteFromPath(path string) (cloudSDKHostRoute, bool) {
	for _, prefix := range []string{"/keyvault/", "/vault/"} {
		if strings.HasPrefix(path, prefix) {
			rest := strings.TrimPrefix(path, prefix)
			vault, tail, ok := splitCloudSDKPrefixName(rest)
			if !ok || !validCloudSDKResourceName(vault) {
				return cloudSDKHostRoute{}, false
			}
			name := strings.ToLower(vault)
			target := "/api/v1/keyvault/" + url.PathEscape(name)
			if tail != "" {
				target += "/" + tail
			}
			basePath := strings.TrimSuffix(prefix, "/") + "/" + name
			return cloudSDKHostRoute{kind: "vault", name: name, path: target, basePath: basePath}, true
		}
	}
	for _, prefix := range []string{"/storage/blob/", "/storage/", "/blob/"} {
		if strings.HasPrefix(path, prefix) {
			rest := strings.TrimPrefix(path, prefix)
			account, tail, ok := splitCloudSDKPrefixName(rest)
			if !ok || !validCloudSDKResourceName(account) {
				return cloudSDKHostRoute{}, false
			}
			name := strings.ToLower(account)
			target := "/api/v1/storage/objects/"
			if tail != "" {
				target += tail
			}
			basePath := strings.TrimSuffix(prefix, "/") + "/" + name
			return cloudSDKHostRoute{kind: "blob", name: name, path: target, basePath: basePath}, true
		}
	}
	for _, prefix := range []string{"/api/v1/resources/", "/arm/"} {
		if strings.HasPrefix(path, prefix) {
			rest := strings.TrimPrefix(path, prefix)
			return cloudSDKHostRoute{kind: "arm", path: "/api/v1/resources/" + rest}, true
		}
	}
	return cloudSDKHostRoute{}, false
}

func splitCloudSDKPrefixName(rest string) (name, tail string, ok bool) {
	rest = strings.TrimPrefix(rest, "/")
	if rest == "" {
		return "", "", false
	}
	if idx := strings.IndexByte(rest, '/'); idx >= 0 {
		name = rest[:idx]
		tail = rest[idx+1:]
	} else {
		name = rest
	}
	return name, tail, name != ""
}
