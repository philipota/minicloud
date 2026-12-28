package edge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"

	"github.com/philipota/minicloud/internal/store"
)

type DesiredOptions struct {
	PublicURL            string
	InternalDomain       string
	InternalUpstreamHost string
	InternalUpstreamPort int
	ACMEEmail            string
	TrustedProxies       []string
	PlatformAdminEmail   string
}

type resourceEdgeSpec struct {
	Profile            string
	RateLimitPerMinute int
	MaxUploadMB        int
	Exceptions         []EdgeExploitExemption
	HasOverride        bool
}

type resourcePublicSpec struct {
	Exposure string          `json:"exposure"`
	Host     string          `json:"host"`
	Edge     json.RawMessage `json:"edge"`
}

func normalizeEdgeHost(raw string) (string, error) {
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if host == "" {
		return "", errors.New("hôte vide")
	}
	if len(host) > 253 || strings.ContainsAny(host, " \t\r\n/\\@:?#") || strings.Contains(host, "..") || net.ParseIP(host) != nil {
		return "", fmt.Errorf("hôte invalide: %q", raw)
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", fmt.Errorf("hôte invalide: %q", raw)
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return "", fmt.Errorf("hôte invalide: %q", raw)
			}
		}
	}
	return host, nil
}

func hostWithinDomain(host, domain string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
	if host == "" || domain == "" {
		return false
	}
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func parseResourceEdgeSpec(raw json.RawMessage) (resourceEdgeSpec, error) {
	var out resourceEdgeSpec
	if len(strings.TrimSpace(string(raw))) == 0 || string(raw) == "null" {
		return out, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return out, fmt.Errorf("spec edge invalide: %w", err)
	}
	if len(obj) == 0 {
		return out, nil
	}
	out.HasOverride = true
	for key := range obj {
		switch key {
		case "profile", "rateLimitPerMinute", "maxUploadMb", "exceptions":
		default:
			return out, fmt.Errorf("champ edge refusé: %s", key)
		}
	}
	if v, ok := obj["profile"]; ok {
		if err := json.Unmarshal(v, &out.Profile); err != nil {
			return out, fmt.Errorf("profil edge invalide")
		}
	}
	if v, ok := obj["rateLimitPerMinute"]; ok {
		if err := json.Unmarshal(v, &out.RateLimitPerMinute); err != nil {
			return out, fmt.Errorf("rateLimitPerMinute invalide")
		}
	}
	if v, ok := obj["maxUploadMb"]; ok {
		if err := json.Unmarshal(v, &out.MaxUploadMB); err != nil {
			return out, fmt.Errorf("maxUploadMb invalide")
		}
	}
	if v, ok := obj["exceptions"]; ok {
		dec := json.NewDecoder(strings.NewReader(string(v)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&out.Exceptions); err != nil {
			return out, fmt.Errorf("exceptions edge invalides")
		}
	}
	return out, nil
}

func resolvePolicy(profile EdgeProfile, override resourceEdgeSpec) (EdgePolicy, error) {
	profileName := profile.Name
	if override.Profile != "" {
		selected, ok := LookupProfile(override.Profile)
		if !ok {
			return EdgePolicy{}, fmt.Errorf("profil edge inconnu: %q", override.Profile)
		}
		profile = selected
		profileName = selected.Name
	}
	rpm := profile.RequestsPerMinute
	if override.RateLimitPerMinute != 0 {
		if override.RateLimitPerMinute < profile.MinRequestsPerMinute {
			return EdgePolicy{}, fmt.Errorf("rateLimitPerMinute %d inférieur au plancher du profil %s (%d)", override.RateLimitPerMinute, profileName, profile.MinRequestsPerMinute)
		}
		rpm = override.RateLimitPerMinute
	}
	maxUpload := profile.MaxUploadMB
	if override.MaxUploadMB != 0 {
		if override.MaxUploadMB < 1 || override.MaxUploadMB > 2048 {
			return EdgePolicy{}, fmt.Errorf("maxUploadMb invalide: %d", override.MaxUploadMB)
		}
		maxUpload = override.MaxUploadMB
	}
	exemptions := make([]EdgeExploitExemption, 0, len(override.Exceptions))
	for _, ex := range override.Exceptions {
		category := strings.ToLower(strings.TrimSpace(ex.Category))
		if !allowedExploitCategories[category] {
			return EdgePolicy{}, fmt.Errorf("exception WAF refusée: %q", ex.Category)
		}
		path := strings.TrimSpace(ex.Path)
		if path != "" {
			if err := validateBypassPath(path); err != nil {
				return EdgePolicy{}, err
			}
		}
		exemptions = append(exemptions, EdgeExploitExemption{Category: category, Path: path})
	}
	return EdgePolicy{
		Profile:                profileName,
		TLSForced:              true,
		WAFEnabled:             true,
		RequestsPerMinute:      rpm,
		Burst:                  profile.Burst,
		MaxConnections:         profile.MaxConnections,
		MaxUploadMB:            maxUpload,
		BodyInspection:         profile.BodyInspection,
		BodyOversizePass:       append([]string(nil), profile.BodyOversizePass...),
		UnderAttack:            profile.UnderAttack,
		SecurityHeaders:        profile.SecurityHeaders,
		UpstreamTimeoutSeconds: profile.UpstreamTimeoutSeconds,
		WebSocket:              profile.WebSocket,
		BypassPaths:            append([]string(nil), profile.BypassPaths...),
		ExploitExempt:          exemptions,
	}, nil
}

func rateLimitName(tenantUID, host string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(tenantUID) + "|" + strings.ToLower(strings.TrimSpace(host))))
	return "mc-" + hex.EncodeToString(sum[:8])
}

func outputPort(value any) int {
	switch v := value.(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	case string:
		var n int
		_, _ = fmt.Sscanf(strings.TrimSpace(v), "%d", &n)
		return n
	default:
		return 0
	}
}

func DesiredFromStore(ctx context.Context, st *store.Store, opts DesiredOptions) (EdgeDesired, error) {
	desired := EdgeDesired{
		InternalUpstream: EdgeUpstream{Scheme: "http", Host: strings.TrimSpace(opts.InternalUpstreamHost), Port: opts.InternalUpstreamPort},
		TrustedProxies:   uniqueSorted(opts.TrustedProxies),
		RealIPHeader:     "X-Forwarded-For",
		AutobanExempt:    []string{"127.0.0.1/32", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"},
		AdminEmail:       strings.TrimSpace(opts.PlatformAdminEmail),
	}
	if ip := net.ParseIP(desired.InternalUpstream.Host); ip == nil || !ip.IsLoopback() {
		return desired, fmt.Errorf("upstream edge invalide: l'ingress interne doit être loopback, reçu %q", opts.InternalUpstreamHost)
	}
	if desired.InternalUpstream.Port <= 0 || desired.InternalUpstream.Port > 65535 {
		return desired, fmt.Errorf("port ingress interne invalide: %d", opts.InternalUpstreamPort)
	}
	if st == nil {
		return desired, errors.New("store requis pour l'état désiré edge")
	}

	items, err := st.ListResources(ctx, "", "", "")
	if err != nil {
		return desired, err
	}
	zones := map[string][]string{}
	platformHost := ""
	if raw := strings.TrimSpace(opts.PublicURL); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return desired, fmt.Errorf("publicUrl invalide: %q", raw)
		}
		host, herr := normalizeEdgeHost(u.Hostname())
		if herr == nil && host != "localhost" && !strings.HasSuffix(host, ".localhost") {
			platformHost = host
		}
	}
	seenHosts := map[string]string{}
	if platformHost != "" {
		seenHosts[platformHost] = "plateforme"
	}

	for _, r := range items {
		if r.Provider == "network" && r.Type == "dns-zone" {
			var spec struct {
				Domain string `json:"domain"`
			}
			_ = json.Unmarshal(r.Spec, &spec)
			domain := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(spec.Domain)), ".")
			if domain == "" {
				if out, ok := r.Outputs["zone"].(string); ok {
					domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(out)), ".")
				}
			}
			if domain != "" && r.TenantUID != "" {
				zones[r.TenantUID] = append(zones[r.TenantUID], domain)
			}
		}
	}
	for tenantUID := range zones {
		zones[tenantUID] = uniqueSorted(zones[tenantUID])
	}

	// Platform route for the control plane/portal host.
	if platformHost != "" {
		profile, _ := LookupProfile("browser")
		policy, err := resolvePolicy(profile, resourceEdgeSpec{})
		if err != nil {
			return desired, err
		}
		platformPolicy := policy
		platformPolicy.BypassPaths = uniqueSorted(append([]string(nil), policy.BypassPaths...))
		desired.Routes = append(desired.Routes, EdgeRoute{
			Host: platformHost, Kind: "platform", Platform: true, Profile: "browser", Policy: platformPolicy,
			RateLimit:      EdgeRateLimit{Name: rateLimitName("", platformHost), RequestsPerMinute: platformPolicy.RequestsPerMinute, Burst: platformPolicy.Burst, MaxConnections: platformPolicy.MaxConnections, Host: platformHost},
			UpstreamScheme: desired.InternalUpstream.Scheme, UpstreamHost: desired.InternalUpstream.Host, UpstreamPort: desired.InternalUpstream.Port,
			ACMEEmail: strings.TrimSpace(opts.ACMEEmail),
		})
	}

	for _, r := range items {
		if r.Provider == "network" && r.Type == "dns-zone" {
			continue
		}
		var spec resourcePublicSpec
		if len(r.Spec) > 0 {
			if err := json.Unmarshal(r.Spec, &spec); err != nil {
				return desired, fmt.Errorf("spec ressource %s invalide: %w", r.UID, err)
			}
		}
		if !strings.EqualFold(strings.TrimSpace(spec.Exposure), "public") {
			continue
		}
		host, err := normalizeEdgeHost(spec.Host)
		if err != nil {
			return desired, fmt.Errorf("ressource publique %s: %w", r.UID, err)
		}
		port := outputPort(r.Outputs["port"])
		if port <= 0 {
			// Resource is still provisioning or has no HTTP port output.
			continue
		}
		if port > 65535 {
			return desired, fmt.Errorf("port public invalide pour %s: %d", host, port)
		}
		if owner, exists := seenHosts[host]; exists {
			if owner == "plateforme" || owner == "" {
				return desired, fmt.Errorf("hôte réservé à la plateforme: %s", host)
			}
			return desired, fmt.Errorf("hôte déjà utilisé par une autre ressource: %s", host)
		}
		if platformHost != "" && host == platformHost {
			return desired, fmt.Errorf("hôte réservé à la plateforme: %s", host)
		}
		if !domainOwnedByTenant(host, zones[r.TenantUID]) {
			return desired, fmt.Errorf("domaine non possédé par le tenant %s: %s", r.TenantUID, host)
		}
		override, err := parseResourceEdgeSpec(spec.Edge)
		if err != nil {
			return desired, fmt.Errorf("ressource %s: %w", r.UID, err)
		}
		profileName := defaultProfileFor(r.Provider, r.Type, r.Name)
		profile, _ := LookupProfile(profileName)
		policy, err := resolvePolicy(profile, override)
		if err != nil {
			return desired, fmt.Errorf("ressource %s: %w", r.UID, err)
		}
		seenHosts[host] = r.TenantUID
		desired.Routes = append(desired.Routes, EdgeRoute{
			Host: host, TenantUID: r.TenantUID, ResourceUID: r.UID, Kind: "tenant-resource",
			Profile: policy.Profile, Policy: policy,
			RateLimit: EdgeRateLimit{
				Name: rateLimitName(r.TenantUID, host), RequestsPerMinute: policy.RequestsPerMinute,
				Burst: policy.Burst, MaxConnections: policy.MaxConnections, Host: host, TenantUID: r.TenantUID,
			},
			UpstreamScheme: desired.InternalUpstream.Scheme, UpstreamHost: desired.InternalUpstream.Host, UpstreamPort: desired.InternalUpstream.Port,
			ACMEEmail: strings.TrimSpace(opts.ACMEEmail),
		})
	}

	sort.Slice(desired.Routes, func(i, j int) bool { return desired.Routes[i].Host < desired.Routes[j].Host })
	// Generate per-host explicit bypass exceptions for non-capacity checks.
	skipSet := []string{"under_attack", "challenge", "body"}
	for _, route := range desired.Routes {
		for _, path := range route.Policy.BypassPaths {
			if err := validateBypassPath(path); err != nil {
				return desired, err
			}
			desired.Exceptions = append(desired.Exceptions, EdgeException{
				Name:      "mc-bypass-" + strings.ReplaceAll(strings.TrimPrefix(path, "/"), "/", "-"),
				Reason:    "MiniCloud platform bypass for " + path + " (" + route.Profile + ")",
				Host:      route.Host,
				TenantUID: route.TenantUID,
				Path:      path,
				Skips:     append([]string(nil), skipSet...),
			})
		}
	}
	sort.Slice(desired.Exceptions, func(i, j int) bool {
		if desired.Exceptions[i].Host != desired.Exceptions[j].Host {
			return desired.Exceptions[i].Host < desired.Exceptions[j].Host
		}
		return desired.Exceptions[i].Path < desired.Exceptions[j].Path
	})
	desired.Revision = desiredRevision(desired)
	return desired, nil
}

func domainOwnedByTenant(host string, domains []string) bool {
	for _, domain := range domains {
		if hostWithinDomain(host, domain) {
			return true
		}
	}
	return false
}

func uniqueSorted(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func desiredRevision(desired EdgeDesired) string {
	copy := desired
	copy.Revision = ""
	raw, _ := json.Marshal(copy)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}
