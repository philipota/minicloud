package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

type platformServiceInfo struct {
	ID                   string   `json:"id"`
	Name                 string   `json:"name"`
	Category             string   `json:"category"`
	Description          string   `json:"description"`
	Scope                string   `json:"scope"`
	Shared               bool     `json:"shared"`
	AlwaysOn             bool     `json:"alwaysOn"`
	Capabilities         []string `json:"capabilities"`
	Endpoints            []string `json:"endpoints"`
	AlternativeEndpoints []string `json:"alternativeEndpoints,omitempty"`
	AutoEndpoint         string   `json:"autoEndpoint,omitempty"`
	TenantEndpoint       string   `json:"tenantEndpoint,omitempty"`
	EndpointSource       string   `json:"endpointSource,omitempty"`
}

func platformServices() []platformServiceInfo {
	return []platformServiceInfo{
		{
			ID: "control-plane", Name: "MiniCloud Control Plane", Category: "Socle",
			Description: "API MiniCloud centrale : tenants, souscriptions, ressources, opérations, RBAC, audit et réglages.",
			Scope:       "platform", Shared: true, AlwaysOn: true,
			Capabilities: []string{"api", "resources", "operations", "audit", "quotas", "settings", "rbac"},
			Endpoints:    []string{"/api/v1", "/healthz"},
		},
		{
			ID: "identity", Name: "MiniCloud Identity", Category: "Identité & accès",
			Description: "Point d'entrée d'identité central : OIDC, connexion locale, sessions SSO, rôles, groupes, applications clientes, service principals et identités managées.",
			Scope:       "platform", Shared: true, AlwaysOn: true,
			Capabilities: []string{"openid-connect", "authorization-code", "client-credentials", "refresh-token", "pkce", "consent", "revocation", "introspection", "userinfo", "jwks", "sso", "scoped-access", "rbac", "service-principals", "managed-identity", "managed-identity-groups", "groups", "directory-crud", "group-role-mapping", "app-roles", "mfa-totp", "recovery-codes", "security-stamp"},
			Endpoints:    []string{"/identity/{tenantUid}/v1/.well-known/openid-configuration", "/identity/{tenantUid}/v1/authorize", "/identity/{tenantUid}/v1/token", "/identity/{tenantUid}/v1/userinfo", "/identity/{tenantUid}/v1/jwks", "/identity/{tenantUid}/v1/revoke", "/identity/{tenantUid}/v1/introspect", "/auth/login", "/api/v1/tenants/{tenantUid}/applications", "/api/v1/tenants/{tenantUid}/applications/{clientId}/roles", "/api/v1/tenants/{tenantUid}/applications/{clientId}/roleMappings"},
		},
		{
			ID: "edge", Name: "Corvus Edge public", Category: "Réseau & edge",
			Description: "Edge public automatique Corvus : TLS/ACME, WAF, rate limits, autoban, bot challenge et rollback versionné devant l'ingress interne.",
			Scope:       "platform", Shared: true, AlwaysOn: true,
			Capabilities: []string{"tls", "acme", "waf", "rate-limit", "autoban", "bot-challenge", "rollback", "metrics"},
			Endpoints:    []string{"minicloud://edge"},
		},
		{
			ID: "ingress", Name: "Ingress TLS partagé", Category: "Réseau & edge",
			Description: "Reverse proxy Go interne derrière Corvus ; routage par hôte, certificats internes et ACME en mode autonome.",
			Scope:       "platform", Shared: true, AlwaysOn: true,
			Capabilities: []string{"tls", "acme", "reverse-proxy", "http-01", "tls-alpn-01", "headers"},
			Endpoints:    []string{"minicloud://ingress"},
		},
		{
			ID: "vault-pool", Name: "MiniCloud KeyVault & Coffre", Category: "Sécurité",
			Description: "Pool natif de secrets chiffrés AES-GCM et coffre de secret sets utilisateur avec AAD contextuelle, rotation de clé et historique.",
			Scope:       "platform", Shared: true, AlwaysOn: true,
			Capabilities: []string{"secrets", "secret-sets", "versions", "rotation", "aes-gcm", "chacha20-poly1305", "hkdf-sha3", "hkdf-sha256", "aad", "transit-encryption", "derived-keys", "convergent-encryption", "audit"},
			Endpoints:    []string{"minicloud://vault", "/api/v1/tenants/{tenantUid}/vault/sets", "/api/v1/tenants/{tenantUid}/transit/keys", "/api/v1/tenants/{tenantUid}/transit/encrypt", "/api/v1/tenants/{tenantUid}/transit/decrypt"},
		},
		{
			ID: "dns-pool", Name: "MiniCloud DNS partagé", Category: "Réseau & edge",
			Description: "Serveur DNS autoritaire Go partagé servant les zones de toutes les souscriptions.",
			Scope:       "platform", Shared: true, AlwaysOn: true,
			Capabilities: []string{"authoritative-dns", "zones", "records"},
			Endpoints:    []string{"minicloud://dns"},
		},
		{
			ID: "notify-pool", Name: "MiniCloud Notify partagé", Category: "Notifications",
			Description: "Service natif de canaux et messages commun, exposé par ressource Notify dans la souscription.",
			Scope:       "platform", Shared: true, AlwaysOn: true,
			Capabilities: []string{"channels", "messages", "api", "audit"},
			Endpoints:    []string{"/api/v1/notify/{uid}/messages"},
		},
		{
			ID: "dbstudio", Name: "MiniCloud Database Studio", Category: "Données",
			Description: "IDE SQL web LibreDB en mode gouvernance : bases PostgreSQL et MariaDB en lecture seule selon les droits RBAC de l'utilisateur.",
			Scope:       "platform", Shared: true, AlwaysOn: false,
			Capabilities: []string{"sql-ide", "postgresql", "mariadb", "read-only", "governance", "oidc", "audit"},
			Endpoints:    []string{"https://db.{tenantUid}.{internalDomain}"},
		},
		{
			ID: "chat", Name: "MiniCloud Chat", Category: "Communication",
			Description: "Messagerie instantanée et groupes partagés ; compte créé automatiquement pour chaque utilisateur actif.",
			Scope:       "platform", Shared: true, AlwaysOn: true,
			Capabilities: []string{"instant-messaging", "groups", "muc", "sso", "automatic-accounts", "tls"},
			Endpoints:    []string{"https://chat.{tenantUid}.{internalDomain}"},
		},
		{
			ID: "meet", Name: "MiniCloud Meet", Category: "Communication",
			Description: "Visioconférence partagée ; création de réunion réservée aux utilisateurs actifs et partage par lien invité.",
			Scope:       "platform", Shared: true, AlwaysOn: true,
			Capabilities: []string{"video-conferencing", "meetings", "authenticated-creators-only", "share-link", "guest-lobby", "quotas", "tls"},
			Endpoints:    []string{"https://meet.{tenantUid}.{internalDomain}"},
		},
		{
			ID: "vpn", Name: "MiniCloud VPN", Category: "Réseau & edge",
			Description: "Accès VPN personnel self-service pour les utilisateurs autorisés, configurable depuis le portail.",
			Scope:       "platform", Shared: true, AlwaysOn: true,
			Capabilities: []string{"wireguard", "personal-access", "self-service", "permissions", "tls"},
			Endpoints:    []string{"https://vpn.{tenantUid}.{internalDomain}"},
		},
		{
			ID: "git", Name: "MiniCloud Git", Category: "Développement",
			Description: "Forge Git partagée en SaaS soft multi-tenant (bridge Forgejo), comptes/groupes/rôles synchronisés depuis MiniCloud Identity.",
			Scope:       "platform", Shared: true, AlwaysOn: true,
			Capabilities: []string{"git", "web", "repositories", "oidc", "sso", "automatic-accounts", "tls"},
			Endpoints:    []string{"https://git.{tenantUid}.{internalDomain}"},
		},
		{
			ID: "registry", Name: "MiniCloud Container Registry", Category: "Livraison",
			Description: "Registre OCI natif MiniCloud avec auth OIDC/RBAC, namespaces, rétention et GC.",
			Scope:       "platform", Shared: true, AlwaysOn: false,
			Capabilities: []string{"oci-registry", "pull", "push", "gc", "quotas", "tls"},
			Endpoints:    []string{"minicloud://registry"},
		},
		{
			ID: "pipelines", Name: "MiniCloud Pipelines", Category: "Livraison",
			Description: "Agents CI partagés MiniCloud pour Forgejo Actions, tâches de build standardisées et attestation de release.",
			Scope:       "platform", Shared: true, AlwaysOn: false,
			Capabilities: []string{"ci", "runners", "shared-agents", "oidc", "attestation", "tls"},
			Endpoints:    []string{"minicloud://pipelines"},
		},
		{
			ID: "drive", Name: "MiniCloud Drive", Category: "Stockage & fichiers",
			Description: "Espace personnel de fichiers synchronisé, avec compte et quota créés automatiquement pour chaque utilisateur actif.",
			Scope:       "platform", Shared: true, AlwaysOn: true,
			Capabilities: []string{"files", "webdav", "personal-drive", "sso", "automatic-accounts", "tls"},
			Endpoints:    []string{"https://drive.{tenantUid}.{internalDomain}"},
		},
		{
			ID: "gotify", Name: "MiniCloud Notify Gotify", Category: "Notifications",
			Description: "Service de notifications push Gotify fédéré : comptes provisionnés automatiquement, SSO OIDC natif MiniCloud Identity et jetons d'application personnels.",
			Scope:       "platform", Shared: true, AlwaysOn: true,
			Capabilities: []string{"notifications", "push", "oidc", "sso", "automatic-accounts", "personal-tokens", "tls"},
			Endpoints:    []string{"https://gotify.{tenantUid}.{internalDomain}"},
		},
		{
			ID: "ntfy", Name: "MiniCloud Notify ntfy", Category: "Notifications",
			Description: "Service de notifications push ntfy fédéré : comptes et ACL de topics personnels provisionnés automatiquement, jetons personnels et isolation stricte par utilisateur.",
			Scope:       "platform", Shared: true, AlwaysOn: true,
			Capabilities: []string{"notifications", "push", "automatic-accounts", "personal-topics", "acl", "personal-tokens", "tls"},
			Endpoints:    []string{"https://ntfy.{tenantUid}.{internalDomain}"},
		},
		{
			ID: "broker", Name: "MiniCloud Message Broker", Category: "Communication",
			Description: "Courtier de messages et files d'attente partagé avec console web de gestion ; adossé à la ressource messaging/broker du tenant, sans provisioning automatique.",
			Scope:       "platform", Shared: true, AlwaysOn: false,
			Capabilities: []string{"broker", "mqtt5", "amqp", "web-console"},
			Endpoints:    []string{"https://broker.{tenantUid}.{internalDomain}"},
		},
	}
}

var platformSharedURLServiceIDs = map[string]bool{
	"chat": true, "meet": true, "drive": true, "vpn": true, "git": true, "gotify": true, "ntfy": true, "broker": true,
}

func validSharedServiceEndpoint(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && parsed.Host != "" && (parsed.Scheme == "http" || parsed.Scheme == "https") &&
		parsed.User == nil && parsed.RawQuery == "" && parsed.Fragment == ""
}

type platformServiceEndpointResolution struct {
	Primary      string
	Alternatives []string
	Auto         string
	Tenant       string
	Source       string
}

func (s *Server) platformServiceInternalDomain() string {
	if s != nil {
		if value := strings.TrimSpace(s.cfg.InternalDomain); value != "" {
			return value
		}
	}
	if value := strings.TrimSpace(os.Getenv("MINICLOUD_INTERNAL_DOMAIN")); value != "" {
		return value
	}
	return "home.lab"
}

// platformServiceAutoEndpoint derives the default shared-service URL from the
// platform public URL: https://minicloud.example.net -> https://chat.minicloud.example.net.
// Loopback and IP hosts are ignored so local/dev deployments keep the
// tenant-scoped fallback instead of advertising an unreachable subdomain.
func (s *Server) platformServiceAutoEndpoint(serviceID string) string {
	if s == nil {
		return ""
	}
	raw := strings.TrimSpace(s.cfg.PublicURL)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	hostname := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if hostname == "" || hostname == "localhost" || net.ParseIP(hostname) != nil || !strings.Contains(hostname, ".") {
		return ""
	}
	host := serviceID + "." + hostname
	if port := parsed.Port(); port != "" {
		host = net.JoinHostPort(host, port)
	}
	return parsed.Scheme + "://" + host
}

func (s *Server) platformServiceTenantEndpoint(serviceID, tenantUID string) string {
	tenant := strings.ToLower(strings.TrimSpace(tenantUID))
	domainName := strings.ToLower(strings.TrimSpace(s.platformServiceInternalDomain()))
	if tenant == "" || domainName == "" {
		return ""
	}
	return "https://" + serviceID + "." + tenant + "." + domainName
}

func platformResourceEndpoint(serviceID string, resources []domain.Resource) string {
	if serviceID == "broker" {
		res, ok := usableTenantBrokerResource(resources)
		if !ok {
			return ""
		}
		spec := architectureSpecMap(res)
		exposure, _ := spec["exposure"].(string)
		if !strings.EqualFold(strings.TrimSpace(exposure), "public") {
			return ""
		}
		host := ""
		if value, ok := spec["consoleHost"].(string); ok {
			host = strings.TrimSpace(value)
		}
		if host == "" || host == "<nil>" || strings.ContainsAny(host, " /") {
			return ""
		}
		if !strings.Contains(host, "://") {
			host = "https://" + host
		}
		if validSharedServiceEndpoint(host) {
			return strings.TrimRight(host, "/")
		}
		return ""
	}
	wanted := map[string][2]string{
		"drive": {"storage", "drive"},
		"git":   {"dev", "git"},
	}
	pair, ok := wanted[serviceID]
	if !ok {
		return ""
	}
	for _, res := range resources {
		if !strings.EqualFold(res.Provider, pair[0]) || !strings.EqualFold(res.Type, pair[1]) {
			continue
		}
		spec := architectureSpecMap(res)
		host := strings.TrimSpace(fmt.Sprint(spec["host"]))
		if host != "" && host != "<nil>" && !strings.ContainsAny(host, " /") {
			if !strings.Contains(host, "://") {
				host = "https://" + host
			}
			if validSharedServiceEndpoint(host) {
				return strings.TrimRight(host, "/")
			}
		}
		for _, ep := range architectureEndpoints(res) {
			if ep.Visibility == "public" && validSharedServiceEndpoint(ep.Address) {
				return strings.TrimRight(ep.Address, "/")
			}
		}
	}
	return ""
}

func (s *Server) resolvePlatformSharedServiceEndpoints(ctx context.Context, serviceID, tenantUID string, cfg map[string]any, resources []domain.Resource) platformServiceEndpointResolution {
	custom := ""
	if cfg != nil {
		if raw, ok := cfg["endpoint"].(string); ok {
			custom = strings.TrimSpace(raw)
			if custom != "" && !validSharedServiceEndpoint(custom) {
				custom = ""
			}
		}
	}
	auto := s.platformServiceAutoEndpoint(serviceID)
	tenantEndpoint := s.platformServiceTenantEndpoint(serviceID, tenantUID)
	resourceEndpoint := platformResourceEndpoint(serviceID, resources)
	_ = ctx
	// broker is resource-backed: it never advertises the platform auto
	// subdomain, and without a messaging/broker resource in the tenant it stays
	// unresolved (indisponible). A resource without a resolvable public host
	// still falls back to the tenant-scoped URL.
	if serviceID == "broker" {
		auto = ""
		// The broker console is exposed only through the explicitly declared
		// consoleHost on a single usable messaging/broker resource. Without it
		// (or with ambiguous/non-usable resources), no endpoint is advertised;
		// the host stays dedicated to MQTT/WSS.
		if resourceEndpoint == "" {
			tenantEndpoint = ""
		}
	}
	resolved := platformServiceEndpointResolution{Auto: auto, Tenant: tenantEndpoint}
	switch {
	case custom != "":
		resolved.Primary = custom
		resolved.Source = "custom"
	case resourceEndpoint != "":
		resolved.Primary = resourceEndpoint
		resolved.Source = "resource"
	case auto != "":
		resolved.Primary = auto
		resolved.Source = "platform"
	case tenantEndpoint != "":
		resolved.Primary = tenantEndpoint
		resolved.Source = "tenant"
	}
	seen := map[string]bool{}
	if resolved.Primary != "" {
		seen[resolved.Primary] = true
	}
	for _, candidate := range []string{resourceEndpoint, auto, tenantEndpoint} {
		if candidate != "" && !seen[candidate] {
			seen[candidate] = true
			resolved.Alternatives = append(resolved.Alternatives, candidate)
		}
	}
	return resolved
}

func (s *Server) platformTenantResources(ctx context.Context, tenantUID string) []domain.Resource {
	if s == nil || s.deps.Store == nil || strings.TrimSpace(tenantUID) == "" {
		return nil
	}
	items, err := s.deps.Store.ListResources(ctx, tenantUID, "", "")
	if err != nil {
		return nil
	}
	return items
}

func (s *Server) resolvedPlatformServices(ctx context.Context, tenantUID string, configs map[string]map[string]any) []platformServiceInfo {
	items := platformServices()
	resources := s.platformTenantResources(ctx, tenantUID)
	for i := range items {
		if !platformSharedURLServiceIDs[items[i].ID] {
			continue
		}
		var cfg map[string]any
		if configs != nil {
			cfg = configs[items[i].ID]
		}
		resolved := s.resolvePlatformSharedServiceEndpoints(ctx, items[i].ID, tenantUID, cfg, resources)
		if resolved.Primary == "" {
			continue
		}
		items[i].Endpoints = []string{resolved.Primary}
		items[i].AlternativeEndpoints = resolved.Alternatives
		items[i].AutoEndpoint = resolved.Auto
		items[i].TenantEndpoint = resolved.Tenant
		items[i].EndpointSource = resolved.Source
	}
	return items
}

func (s *Server) resolvedPlatformServiceByID(ctx context.Context, tenantUID, serviceID string, cfg map[string]any) (platformServiceInfo, bool) {
	var configs map[string]map[string]any
	if cfg != nil {
		configs = map[string]map[string]any{serviceID: cfg}
	}
	for _, info := range s.resolvedPlatformServices(ctx, tenantUID, configs) {
		if info.ID == serviceID {
			return info, true
		}
	}
	return platformServiceInfo{}, false
}

func (s *Server) sharedServiceConfigFor(ctx context.Context, tenantUID, serviceID string) map[string]any {
	if s == nil || s.deps.Store == nil || strings.TrimSpace(tenantUID) == "" {
		return nil
	}
	configs, _, err := s.loadSharedServiceConfigs(ctx, tenantUID)
	if err != nil {
		return nil
	}
	return configs[serviceID]
}

// sharedServiceBaseURL returns the custom URL when configured, otherwise the
// automatic platform-domain URL. The legacy tenant-scoped URL is deliberately
// not returned here so callers that have their own fallback keep it.
func (s *Server) sharedServiceBaseURL(ctx context.Context, tenantUID, serviceID string) string {
	if !platformSharedURLServiceIDs[serviceID] {
		return ""
	}
	cfg := s.sharedServiceConfigFor(ctx, tenantUID, serviceID)
	resolved := s.resolvePlatformSharedServiceEndpoints(ctx, serviceID, tenantUID, cfg, s.platformTenantResources(ctx, tenantUID))
	if resolved.Source == "custom" || resolved.Source == "platform" || resolved.Source == "resource" {
		return strings.TrimRight(resolved.Primary, "/")
	}
	return ""
}

func (s *Server) handlePlatformServices(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionResourcesRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return
	}
	configs := map[string]map[string]any{}
	if s.deps.Store != nil {
		if loaded, _, err := s.loadSharedServiceConfigs(r.Context(), p.TenantUID); err == nil {
			configs = loaded
		}
	}
	writeJSON(w, 200, map[string]any{"items": s.resolvedPlatformServices(r.Context(), p.TenantUID, configs), "scope": "platform"})
}
