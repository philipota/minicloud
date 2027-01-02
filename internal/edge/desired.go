package edge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/store"
)

type DesiredOptions struct {
	PublicURL               string
	InternalDomain          string
	InternalUpstreamHost    string
	InternalUpstreamPort    int
	TLSProvider             string
	InternalCAPEM           []byte
	StreamBridgeHost        string
	StreamBridgePort        int
	ChatC2SForwardPort      int
	ChatBridgePort          int
	ChatTURNForwardPort     int
	PublicIngressHTTPPort   int
	PublicIngressHTTPSPort  int
	PublicMQTTTLSListenPort int
	ACMEEmail               string
	TrustedProxies          []string
	PlatformAdminEmail      string
}

type resourceEdgeSpec struct {
	Profile            string
	RateLimitPerMinute int
	MaxUploadMB        int
	Exceptions         []EdgeExploitExemption
	HasOverride        bool
}

type resourcePublicSpec struct {
	Exposure    string          `json:"exposure"`
	Host        string          `json:"host"`
	ConsoleHost string          `json:"consoleHost"`
	Edge        json.RawMessage `json:"edge"`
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
		if path == "" {
			return EdgePolicy{}, fmt.Errorf("chemin d'exception WAF requis pour %s", category)
		}
		if err := validateBypassPath(path); err != nil {
			return EdgePolicy{}, err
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
	return corvusManagedPrefix + hex.EncodeToString(sum[:8])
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
	return desiredFromStore(ctx, st, opts, false)
}

func desiredFromStore(ctx context.Context, st *store.Store, opts DesiredOptions, lenient bool) (EdgeDesired, error) {
	tlsProvider, err := NormalizeTLSTermination(opts.TLSProvider)
	if err != nil {
		return EdgeDesired{}, err
	}
	desired := EdgeDesired{
		TLSProvider:         tlsProvider,
		InternalUpstream:    EdgeUpstream{Scheme: "https", Host: strings.TrimSpace(opts.InternalUpstreamHost), Port: opts.InternalUpstreamPort},
		InternalIngressHost: InternalIngressHost(opts.InternalDomain),
		InternalCAPEM:       strings.TrimSpace(string(opts.InternalCAPEM)),
		TrustedProxies:      uniqueSorted(opts.TrustedProxies),
		RealIPHeader:        "X-Forwarded-For",
		AutobanExempt:       []string{"127.0.0.1/32", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"},
		AdminEmail:          strings.TrimSpace(opts.PlatformAdminEmail),
	}
	upstreamHost := strings.TrimSpace(desired.InternalUpstream.Host)
	if ip := net.ParseIP(upstreamHost); upstreamHost != cloudruntime.RootlessHostLoopbackAddr && (ip == nil || !ip.IsLoopback()) {
		return desired, fmt.Errorf("upstream edge invalide: l'ingress interne doit être loopback ou %s en rootless, reçu %q", cloudruntime.RootlessHostLoopbackAddr, opts.InternalUpstreamHost)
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
	platformHost := PublicHost(opts.PublicURL)
	seenHosts := map[string]string{}
	seenStreamPorts := map[int]string{}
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

	// Platform routes for the control plane/portal host and shared-service
	// vanity hostnames (chat/meet/vpn.<platformHost>).
	if platformHost != "" {
		type platformRouteHost struct {
			host    string
			profile string
		}
		platformHosts := []platformRouteHost{{host: platformHost, profile: "browser"}}
		for _, sharedHost := range PlatformSharedHosts(platformHost) {
			profile := "browser"
			if sharedHost == "chat."+platformHost {
				// Chat is a realtime WebSocket/BOSH client surface: use the
				// long-lived streaming profile with WebSocket enabled.
				profile = "streaming"
			}
			if sharedHost == "registry."+platformHost {
				// Registry clients push large OCI layers and must not be
				// challenged or body-inspected by the browser WAF profile.
				profile = "registry"
			}
			platformHosts = append(platformHosts, platformRouteHost{host: sharedHost, profile: profile})
		}
		// Snikket serves the web portal on chat.<host> and dedicated MUC/upload
		// hosts on groups.<chat> and share.<chat> (not covered by a single-level
		// wildcard). Give each its own ACME-ready Corvus route and certificate.
		platformHosts = append(platformHosts,
			platformRouteHost{host: "groups.chat." + platformHost, profile: "browser"},
			platformRouteHost{host: "share.chat." + platformHost, profile: "upload"},
		)
		for _, entry := range platformHosts {
			host := entry.host
			if tlsProvider == TLSTerminationCorvus && host == "chat."+platformHost && opts.ChatC2SForwardPort > 0 {
				if opts.ChatC2SForwardPort > 65535 {
					return desired, fmt.Errorf("port c2s interne Chat invalide: %d", opts.ChatC2SForwardPort)
				}
				if opts.ChatBridgePort < 0 || opts.ChatBridgePort > 65535 {
					return desired, fmt.Errorf("port bridge XMPP invalide: %d", opts.ChatBridgePort)
				}
				forwardHost := strings.TrimSpace(opts.StreamBridgeHost)
				forwardPort := opts.ChatBridgePort
				if forwardHost == "" {
					forwardHost = desired.InternalUpstream.Host
				}
				if forwardPort <= 0 {
					forwardPort = opts.ChatC2SForwardPort
				}
				seenStreamPorts[DefaultCorvusXMPPTLSContainerPort] = host
				desired.Streams = append(desired.Streams, EdgeStream{
					Host: host, IncomingPort: DefaultCorvusXMPPTLSContainerPort,
					ForwardHost: forwardHost, ForwardPort: forwardPort, TLS: true,
					BackendHost: desired.InternalUpstream.Host, BackendPort: opts.ChatC2SForwardPort,
					BackendServerName: host,
				})
				if opts.ChatTURNForwardPort < 0 || opts.ChatTURNForwardPort > 65535 {
					return desired, fmt.Errorf("port TURN interne Chat invalide: %d", opts.ChatTURNForwardPort)
				}
				if opts.ChatTURNForwardPort > 0 {
					if seenStreamPorts[DefaultCorvusTURNSTLSContainerPort] != "" {
						return desired, fmt.Errorf("port stream TURN déjà utilisé")
					}
					seenStreamPorts[DefaultCorvusTURNSTLSContainerPort] = host
					// Public TURN-over-TLS (XEP-0215 turns) is terminated by
					// Corvus with the public ACME certificate for the Chat host
					// and forwarded as plaintext TURN/TCP to the loopback-only
					// coturn listener published by the Chat pod.
					desired.Streams = append(desired.Streams, EdgeStream{
						Host: host, IncomingPort: DefaultCorvusTURNSTLSContainerPort,
						ForwardHost: desired.InternalUpstream.Host, ForwardPort: opts.ChatTURNForwardPort,
						TLS: true,
					})
				}
			}
			seenHosts[host] = "plateforme"
			kind := "platform"
			profileName := entry.profile
			if host != platformHost {
				kind = "platform-shared"
			}
			profile, _ := LookupProfile(profileName)
			policy, err := resolvePolicy(profile, resourceEdgeSpec{})
			if err != nil {
				return desired, err
			}
			desired.Routes = append(desired.Routes, EdgeRoute{
				Host: host, Kind: kind, Platform: true, Profile: profileName, Policy: policy,
				RateLimit:      EdgeRateLimit{Name: rateLimitName("", host), RequestsPerMinute: policy.RequestsPerMinute, Burst: policy.Burst, MaxConnections: policy.MaxConnections, Host: host},
				UpstreamScheme: desired.InternalUpstream.Scheme, UpstreamHost: desired.InternalUpstream.Host, UpstreamPort: desired.InternalUpstream.Port,
				ACMEEmail: strings.TrimSpace(opts.ACMEEmail),
			})
		}
	}

	reject := func(r domain.Resource, host string, reason error) error {
		if !lenient {
			return reason
		}
		desired.Rejected = append(desired.Rejected, EdgeRejected{
			ResourceUID: r.UID, TenantUID: r.TenantUID, Host: host, Reason: reason.Error(),
		})
		return nil
	}

	for _, r := range items {
		if r.Provider == "network" && r.Type == "dns-zone" {
			continue
		}
		var spec resourcePublicSpec
		if len(r.Spec) > 0 {
			if err := json.Unmarshal(r.Spec, &spec); err != nil {
				if rerr := reject(r, "", fmt.Errorf("spec ressource %s invalide: %w", r.UID, err)); rerr != nil {
					return desired, rerr
				}
				continue
			}
		}
		if !strings.EqualFold(strings.TrimSpace(spec.Exposure), "public") {
			continue
		}
		rawHost := strings.TrimSpace(spec.Host)
		host, err := normalizeEdgeHost(rawHost)
		if err != nil {
			if rerr := reject(r, rawHost, fmt.Errorf("ressource publique %s: %w", r.UID, err)); rerr != nil {
				return desired, rerr
			}
			continue
		}
		port := outputPort(r.Outputs["port"])
		if port <= 0 {
			// Resource is still provisioning or has no HTTP port output.
			continue
		}
		if port > 65535 {
			if rerr := reject(r, host, fmt.Errorf("port public invalide pour %s: %d", host, port)); rerr != nil {
				return desired, rerr
			}
			continue
		}
		if IsReservedEdgeDomain(host, platformHost, opts.InternalDomain) {
			if rerr := reject(r, host, fmt.Errorf("hôte réservé à la plateforme: %s", host)); rerr != nil {
				return desired, rerr
			}
			continue
		}
		if owner, exists := seenHosts[host]; exists {
			if owner == "plateforme" || owner == "" {
				if rerr := reject(r, host, fmt.Errorf("hôte réservé à la plateforme: %s", host)); rerr != nil {
					return desired, rerr
				}
				continue
			}
			if rerr := reject(r, host, fmt.Errorf("hôte déjà utilisé par une autre ressource: %s", host)); rerr != nil {
				return desired, rerr
			}
			continue
		}
		if !domainOwnedByTenant(host, zones[r.TenantUID]) {
			if rerr := reject(r, host, fmt.Errorf("domaine non possédé par le tenant %s: %s", r.TenantUID, host)); rerr != nil {
				return desired, rerr
			}
			continue
		}
		if ambiguousDomain(host, r.TenantUID, zones) {
			if rerr := reject(r, host, fmt.Errorf("domaine revendiqué par plusieurs tenants: %s", host)); rerr != nil {
				return desired, rerr
			}
			continue
		}
		override, err := parseResourceEdgeSpec(spec.Edge)
		if err != nil {
			if rerr := reject(r, host, fmt.Errorf("ressource %s: %w", r.UID, err)); rerr != nil {
				return desired, rerr
			}
			continue
		}
		profileName := defaultProfileFor(r.Provider, r.Type, r.Name)
		profile, _ := LookupProfile(profileName)
		policy, err := resolvePolicy(profile, override)
		if err != nil {
			if rerr := reject(r, host, fmt.Errorf("ressource %s: %w", r.UID, err)); rerr != nil {
				return desired, rerr
			}
			continue
		}
		isBroker := strings.EqualFold(strings.TrimSpace(r.Provider), "messaging") && strings.EqualFold(strings.TrimSpace(r.Type), "broker")
		var stream *EdgeStream
		if tlsProvider == TLSTerminationCorvus && isBroker {
			streamPort := outputPort(r.Outputs["mqttPort"])
			if streamPort <= 0 {
				streamPort = outputPort(r.Outputs["mqttStreamPort"])
			}
			if streamPort > 0 {
				if streamPort > 65535 {
					if rerr := reject(r, host, fmt.Errorf("port stream MQTT TLS invalide pour %s: %d", host, streamPort)); rerr != nil {
						return desired, rerr
					}
					continue
				}
				targetHost := "127.0.0.1"
				if value, ok := r.Outputs["host"].(string); ok && strings.TrimSpace(value) != "" {
					targetHost = strings.TrimSpace(value)
				}
				ip := net.ParseIP(targetHost)
				if targetHost == "127.0.0.1" || targetHost == "localhost" || (ip != nil && ip.IsLoopback()) {
					targetHost = desired.InternalUpstream.Host
				} else {
					if rerr := reject(r, host, fmt.Errorf("cible stream MQTT TLS non loopback pour %s: %s", host, targetHost)); rerr != nil {
						return desired, rerr
					}
					continue
				}
				backendName, _ := r.Outputs["internalHost"].(string)
				backendName = strings.Trim(strings.ToLower(strings.TrimSpace(backendName)), ".")
				if backendName == "" {
					if rerr := reject(r, host, fmt.Errorf("nom interne MQTT TLS manquant pour %s", host)); rerr != nil {
						return desired, rerr
					}
					continue
				}
				if owner, exists := seenStreamPorts[DefaultCorvusMQTTTLSContainerPort]; exists {
					if rerr := reject(r, host, fmt.Errorf("port stream MQTT TLS %d déjà utilisé par %s", DefaultCorvusMQTTTLSContainerPort, owner)); rerr != nil {
						return desired, rerr
					}
					continue
				}
				seenStreamPorts[DefaultCorvusMQTTTLSContainerPort] = host
				forwardHost := strings.TrimSpace(opts.StreamBridgeHost)
				forwardPort := opts.StreamBridgePort
				if forwardHost == "" {
					forwardHost = targetHost
				}
				if forwardPort <= 0 {
					forwardPort = streamPort
				}
				stream = &EdgeStream{
					Host: host, TenantUID: r.TenantUID, ResourceUID: r.UID,
					IncomingPort: DefaultCorvusMQTTTLSContainerPort,
					ForwardHost:  forwardHost, ForwardPort: forwardPort, TLS: true,
					BackendHost: targetHost, BackendPort: streamPort, BackendServerName: backendName,
				}
			}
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
		if stream != nil {
			desired.Streams = append(desired.Streams, *stream)
		}
		// A broker may serve its Artemis web console on a dedicated hostname
		// (spec.consoleHost) while spec.host keeps carrying MQTT TLS/WebSocket.
		if isBroker && strings.TrimSpace(spec.ConsoleHost) != "" {
			rawConsoleHost := strings.TrimSpace(spec.ConsoleHost)
			consoleHost, cerr := normalizeEdgeHost(rawConsoleHost)
			if cerr != nil {
				if rerr := reject(r, rawConsoleHost, fmt.Errorf("ressource publique %s: %w", r.UID, cerr)); rerr != nil {
					return desired, rerr
				}
			} else if consoleHost != host {
				rejected := false
				rejectConsole := func(reason error) error {
					rejected = true
					return reject(r, consoleHost, reason)
				}
				if IsReservedEdgeDomain(consoleHost, platformHost, opts.InternalDomain) {
					if rerr := rejectConsole(fmt.Errorf("hôte réservé à la plateforme: %s", consoleHost)); rerr != nil {
						return desired, rerr
					}
				} else if owner, exists := seenHosts[consoleHost]; exists {
					reason := fmt.Errorf("hôte déjà utilisé par une autre ressource: %s", consoleHost)
					if owner == "plateforme" || owner == "" {
						reason = fmt.Errorf("hôte réservé à la plateforme: %s", consoleHost)
					}
					if rerr := rejectConsole(reason); rerr != nil {
						return desired, rerr
					}
				} else if !domainOwnedByTenant(consoleHost, zones[r.TenantUID]) {
					if rerr := rejectConsole(fmt.Errorf("domaine non possédé par le tenant %s: %s", r.TenantUID, consoleHost)); rerr != nil {
						return desired, rerr
					}
				} else if ambiguousDomain(consoleHost, r.TenantUID, zones) {
					if rerr := rejectConsole(fmt.Errorf("domaine revendiqué par plusieurs tenants: %s", consoleHost)); rerr != nil {
						return desired, rerr
					}
				}
				if !rejected {
					seenHosts[consoleHost] = r.TenantUID
					desired.Routes = append(desired.Routes, EdgeRoute{
						Host: consoleHost, TenantUID: r.TenantUID, ResourceUID: r.UID, Kind: "tenant-resource",
						Profile: policy.Profile, Policy: policy,
						RateLimit: EdgeRateLimit{
							Name: rateLimitName(r.TenantUID, consoleHost), RequestsPerMinute: policy.RequestsPerMinute,
							Burst: policy.Burst, MaxConnections: policy.MaxConnections, Host: consoleHost, TenantUID: r.TenantUID,
						},
						UpstreamScheme: desired.InternalUpstream.Scheme, UpstreamHost: desired.InternalUpstream.Host, UpstreamPort: desired.InternalUpstream.Port,
						ACMEEmail: strings.TrimSpace(opts.ACMEEmail),
					})
				}
			}
		}
	}

	if tlsProvider == TLSTerminationMinicloud {
		upstreamHost := desired.InternalUpstream.Host
		httpPort := opts.PublicIngressHTTPPort
		if httpPort <= 0 {
			httpPort = 18080
		}
		httpsPort := opts.PublicIngressHTTPSPort
		if httpsPort <= 0 {
			httpsPort = 18081
		}
		mqttPort := opts.PublicMQTTTLSListenPort
		if mqttPort <= 0 {
			mqttPort = 18082
		}
		desired.Streams = []EdgeStream{
			{Host: "public-http", IncomingPort: DefaultCorvusPassthroughHTTPPort, ForwardHost: upstreamHost, ForwardPort: httpPort},
			{Host: "public-https", IncomingPort: DefaultCorvusPassthroughHTTPSPort, ForwardHost: upstreamHost, ForwardPort: httpsPort},
			{Host: "public-mqtt-tls", IncomingPort: DefaultCorvusMQTTTLSContainerPort, ForwardHost: upstreamHost, ForwardPort: mqttPort},
		}
	}
	sort.Slice(desired.Routes, func(i, j int) bool { return desired.Routes[i].Host < desired.Routes[j].Host })
	sort.Slice(desired.Streams, func(i, j int) bool { return desired.Streams[i].Host < desired.Streams[j].Host })
	// Generate per-host explicit bypass exceptions for non-capacity checks.
	skipSet := []string{"under_attack", "challenge", "body"}
	for _, route := range desired.Routes {
		hostSum := sha256.Sum256([]byte(route.Host))
		hostTag := hex.EncodeToString(hostSum[:4])
		for _, path := range route.Policy.BypassPaths {
			if err := validateBypassPath(path); err != nil {
				return desired, err
			}
			slug := strings.Trim(strings.ReplaceAll(strings.TrimPrefix(path, "/"), "/", "-"), "-")
			if len(slug) > 64 {
				slug = slug[:64]
			}
			name := corvusManagedPrefix + "bypass-" + hostTag
			if slug != "" {
				name += "-" + slug
			}
			desired.Exceptions = append(desired.Exceptions, EdgeException{
				Name:      name,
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

func ambiguousDomain(host, tenantUID string, zones map[string][]string) bool {
	for other, domains := range zones {
		if other == tenantUID {
			continue
		}
		if domainOwnedByTenant(host, domains) {
			return true
		}
	}
	return false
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
