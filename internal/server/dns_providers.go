package server

import (
	"net/http"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

type dnsProviderInfo struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Kind             string   `json:"kind"` // record | ddns2
	Capabilities     []string `json:"capabilities"`
	Options          []string `json:"options"`
	Secrets          []string `json:"secrets"`
	ZoneRequired     bool     `json:"zoneRequired"`
	HostnameRequired bool     `json:"hostnameRequired"`
}

func dnsProvidersCatalog() []dnsProviderInfo {
	return []dnsProviderInfo{
		{ID: "ovh", Name: "OVH DNS API", Kind: "record", Capabilities: []string{"A", "AAAA", "TXT", "dns-01", "ddns"}, Options: []string{"applicationKey", "subDomain", "fieldType", "zoneId"}, Secrets: []string{"applicationSecret", "consumerKey"}, ZoneRequired: true},
		{ID: "ovh-dynhost", Name: "OVH DynHost", Kind: "ddns2", Capabilities: []string{"A", "AAAA", "ddns"}, Options: []string{"hostname", "username"}, Secrets: []string{"password"}, HostnameRequired: true},
		{ID: "cloudflare", Name: "Cloudflare DNS", Kind: "record", Capabilities: []string{"A", "AAAA", "TXT", "dns-01", "ddns"}, Options: []string{"zoneId", "email"}, Secrets: []string{"apiToken", "apiKey"}, ZoneRequired: true},
		{ID: "hetzner", Name: "Hetzner DNS", Kind: "record", Capabilities: []string{"A", "AAAA", "TXT", "dns-01", "ddns"}, Options: []string{"zoneId"}, Secrets: []string{"apiToken"}, ZoneRequired: true},
		{ID: "desec", Name: "deSEC", Kind: "record", Capabilities: []string{"A", "AAAA", "TXT", "dns-01", "ddns"}, Secrets: []string{"token"}, ZoneRequired: true},
		{ID: "digitalocean", Name: "DigitalOcean DNS", Kind: "record", Capabilities: []string{"A", "AAAA", "TXT", "dns-01", "ddns"}, Secrets: []string{"token"}, ZoneRequired: true},
		{ID: "rfc2136", Name: "RFC 2136 (TSIG)", Kind: "record", Capabilities: []string{"A", "AAAA", "TXT", "dns-01", "ddns"}, Options: []string{"server", "keyName", "algorithm"}, Secrets: []string{"secret"}, ZoneRequired: true},
		{ID: "dyndns2", Name: "DynDNS2 (generic HTTP)", Kind: "ddns2", Capabilities: []string{"A", "AAAA", "ddns"}, Options: []string{"hostname", "queryTemplate", "username", "endpoint"}, Secrets: []string{"password", "token"}, HostnameRequired: true},
		{ID: "duckdns", Name: "DuckDNS", Kind: "ddns2", Capabilities: []string{"A", "AAAA", "ddns"}, Options: []string{"hostname"}, Secrets: []string{"token"}, HostnameRequired: true},
		{ID: "dynv6", Name: "Dynv6", Kind: "ddns2", Capabilities: []string{"A", "AAAA", "ddns"}, Options: []string{"hostname"}, Secrets: []string{"token"}, HostnameRequired: true},
		{ID: "dynu", Name: "Dynu", Kind: "ddns2", Capabilities: []string{"A", "AAAA", "ddns"}, Options: []string{"hostname", "username"}, Secrets: []string{"password", "token"}, HostnameRequired: true},
		{ID: "noip", Name: "No-IP / DynDNS2", Kind: "ddns2", Capabilities: []string{"A", "AAAA", "ddns"}, Options: []string{"hostname", "username"}, Secrets: []string{"password"}, HostnameRequired: true},
		{ID: "freedns", Name: "FreeDNS (afraid.org)", Kind: "ddns2", Capabilities: []string{"A", "AAAA", "ddns"}, Options: []string{"hostname"}, Secrets: []string{"token"}, HostnameRequired: true},
	}
}

func (s *Server) handleDNSProviders(w http.ResponseWriter, r *http.Request) {
	p, _ := s.principal(r)
	if s.forbid(w, p, rbac.ActionResourcesRead, rbac.Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}) {
		return
	}
	writeJSON(w, 200, map[string]any{"items": dnsProvidersCatalog()})
}

// handleDNSProvidersCatalog documents supported partners and is exercised by
// the server test suite through the public route.
