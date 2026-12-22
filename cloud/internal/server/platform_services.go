package server

import (
	"net/http"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/rbac"
)

type platformServiceInfo struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Category     string   `json:"category"`
	Description  string   `json:"description"`
	Scope        string   `json:"scope"`
	Shared       bool     `json:"shared"`
	AlwaysOn     bool     `json:"alwaysOn"`
	Capabilities []string `json:"capabilities"`
	Endpoints    []string `json:"endpoints"`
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
			Endpoints:    []string{"/identity/{tenant}/v1/.well-known/openid-configuration", "/identity/{tenant}/v1/authorize", "/identity/{tenant}/v1/token", "/identity/{tenant}/v1/userinfo", "/identity/{tenant}/v1/jwks", "/identity/{tenant}/v1/revoke", "/identity/{tenant}/v1/introspect", "/auth/login", "/api/v1/tenants/{tenant}/applications", "/api/v1/tenants/{tenant}/applications/{clientId}/roles", "/api/v1/tenants/{tenant}/applications/{clientId}/roleMappings"},
		},
		{
			ID: "ingress", Name: "Ingress TLS partagé", Category: "Réseau & edge",
			Description: "Reverse proxy Go partagé avec certificats ACME certmagic, HTTP-01 et TLS-ALPN-01.",
			Scope:       "platform", Shared: true, AlwaysOn: true,
			Capabilities: []string{"tls", "acme", "reverse-proxy", "http-01", "tls-alpn-01"},
			Endpoints:    []string{"minicloud://ingress"},
		},
		{
			ID: "vault-pool", Name: "MiniCloud KeyVault & Coffre", Category: "Sécurité",
			Description: "Pool natif de secrets chiffrés AES-GCM et coffre de secret sets utilisateur avec AAD contextuelle, rotation de clé et historique.",
			Scope:       "platform", Shared: true, AlwaysOn: true,
			Capabilities: []string{"secrets", "secret-sets", "versions", "rotation", "aes-gcm", "chacha20-poly1305", "hkdf-sha3", "hkdf-sha256", "aad", "transit-encryption", "derived-keys", "convergent-encryption", "audit"},
			Endpoints:    []string{"minicloud://vault", "/api/v1/tenants/{tenant}/vault/sets", "/api/v1/tenants/{tenant}/transit/keys", "/api/v1/tenants/{tenant}/transit/encrypt", "/api/v1/tenants/{tenant}/transit/decrypt"},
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
	}
}

func (s *Server) handlePlatformServices(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionResourcesRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return
	}
	writeJSON(w, 200, map[string]any{"items": platformServices(), "scope": "platform"})
}
