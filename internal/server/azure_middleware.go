package server

import (
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/azurecompat"
	"github.com/philipota/minicloud/internal/keyvault"
	"github.com/philipota/minicloud/internal/rbac"
)

// keyVaultServerState owns the Key Vault data-plane services exposed by one
// Server, isolated by tenant and vault name.
type keyVaultServerState struct {
	mu       sync.Mutex
	services map[string]*keyvault.Service
}

var keyVaultStates sync.Map // map[*Server]*keyVaultServerState

func (s *Server) keyVaultState() *keyVaultServerState {
	if existing, ok := keyVaultStates.Load(s); ok {
		return existing.(*keyVaultServerState)
	}
	state := &keyVaultServerState{services: map[string]*keyvault.Service{}}
	actual, _ := keyVaultStates.LoadOrStore(s, state)
	return actual.(*keyVaultServerState)
}

func (s *Server) keyVaultService(tenantUID, vault, baseURL string) *keyvault.Service {
	state := s.keyVaultState()
	key := tenantUID + "|" + vault
	state.mu.Lock()
	defer state.mu.Unlock()
	if svc := state.services[key]; svc != nil {
		return svc
	}
	svc := keyvault.NewService(keyvault.Config{BaseURL: baseURL})
	state.services[key] = svc
	return svc
}

func keyVaultBaseURL(s *Server, r *http.Request, vault string) string {
	base := strings.TrimRight(strings.TrimSpace(s.cfg.PublicURL), "/")
	if base == "" {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		if proto := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); proto == "http" || proto == "https" {
			scheme = proto
		}
		host := strings.TrimSpace(r.Host)
		if host == "" {
			host = "localhost"
		}
		base = scheme + "://" + host
	}
	return base + "/api/v1/keyvault/" + url.PathEscape(vault)
}

type keyVaultRequestInfo struct {
	action      rbac.Action
	auditAction string
	targetKind  string
	resource    string
	name        string
	version     string
}

func keyVaultRequestMeta(method string, parts []string) keyVaultRequestInfo {
	info := keyVaultRequestInfo{action: rbac.ActionVaultRead, auditAction: "keyvault.request", targetKind: "keyvault"}
	if len(parts) == 0 {
		if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
			info.action = rbac.ActionVaultWrite
		}
		return info
	}
	info.resource = parts[0]
	if len(parts) > 1 && parts[1] != "" {
		info.name = parts[1]
	}
	if len(parts) > 2 && parts[2] != "" {
		if info.resource == "keys" && len(parts) == 3 && method == http.MethodPost {
			// /keys/{name}/{operation}: the third segment is an operation, not a version.
		} else {
			info.version = parts[2]
		}
	}
	switch info.resource {
	case "secrets":
		info.targetKind = "keyvault_secret"
		switch method {
		case http.MethodGet:
			versions := len(parts) >= 3 && parts[2] == "versions"
			if len(parts) == 1 || versions {
				info.action = rbac.ActionVaultRead
			} else {
				// Reading a secret bundle reveals its value.
				info.action = rbac.ActionVaultReveal
			}
			switch {
			case len(parts) == 1:
				info.auditAction = "keyvault.secret.list"
			case versions:
				info.auditAction = "keyvault.secret.versions"
			default:
				info.auditAction = "keyvault.secret.get"
			}
		case http.MethodPut:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.secret.set"
		case http.MethodPatch:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.secret.update"
		case http.MethodDelete:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.secret.delete"
		default:
			info.action = rbac.ActionVaultWrite
		}
	case "keys":
		info.targetKind = "keyvault_key"
		switch method {
		case http.MethodGet:
			info.action = rbac.ActionVaultRead
			switch {
			case len(parts) == 1:
				info.auditAction = "keyvault.key.list"
			case len(parts) >= 3 && parts[2] == "versions":
				info.auditAction = "keyvault.key.versions"
			default:
				info.auditAction = "keyvault.key.get"
			}
		case http.MethodPut:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.key.create"
		case http.MethodPatch:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.key.update"
		case http.MethodDelete:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.key.delete"
		case http.MethodPost:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.key.operation"
			if len(parts) >= 3 && parts[len(parts)-1] != "" {
				info.auditAction = "keyvault.key." + parts[len(parts)-1]
			}
		default:
			info.action = rbac.ActionVaultWrite
		}
	case "certificates":
		info.targetKind = "keyvault_certificate"
		switch method {
		case http.MethodGet:
			info.action = rbac.ActionVaultRead
			switch {
			case len(parts) == 1:
				info.auditAction = "keyvault.certificate.list"
			case len(parts) >= 3 && parts[2] == "versions":
				info.auditAction = "keyvault.certificate.versions"
			case len(parts) >= 4 && parts[3] == "policy":
				info.auditAction = "keyvault.certificate.policy"
			default:
				info.auditAction = "keyvault.certificate.get"
			}
		case http.MethodPut:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.certificate.put"
		case http.MethodPatch:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.certificate.update"
		case http.MethodDelete:
			info.action = rbac.ActionVaultWrite
			info.auditAction = "keyvault.certificate.delete"
		default:
			info.action = rbac.ActionVaultWrite
		}
	default:
		if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
			info.action = rbac.ActionVaultWrite
		}
	}
	return info
}

func keyVaultScopesAllow(scopes []string, action rbac.Action) bool {
	if auth.ScopeAllowsAction(scopes, string(action)) {
		return true
	}
	for _, raw := range scopes {
		for _, field := range strings.Fields(raw) {
			mapping, err := azurecompat.ResolveScope(field)
			if err != nil {
				continue
			}
			if mapping.AllowsService(azurecompat.ServiceVault) && mapping.AllowsPermission(string(action)) {
				return true
			}
		}
	}
	return false
}

// keyVaultAllowed accepts both MiniCloud API scopes and Azure Key Vault
// resource scopes, then always enforces MiniCloud RBAC on the principal.
func (s *Server) keyVaultAllowed(p auth.Principal, action rbac.Action, scope rbac.Scope) bool {
	if p.ClientID != "" && p.Kind != "managed_identity" {
		if !keyVaultScopesAllow(p.Scopes, action) {
			return false
		}
		// Scope was validated above; s.allowed re-checks scopes when ClientID is
		// set, so evaluate RBAC with the client ID cleared.
		p.ClientID = ""
	}
	return s.allowed(p, action, scope)
}

func keyVaultTargetUID(vault string, info keyVaultRequestInfo) string {
	if info.name != "" {
		return vault + "/" + info.name
	}
	return vault
}

func keyVaultAuditDetails(vault, method string, info keyVaultRequestInfo, status int, apiVersion string) map[string]any {
	details := map[string]any{
		"vault":    vault,
		"method":   method,
		"status":   status,
		"resource": info.resource,
	}
	if info.name != "" {
		details["name"] = info.name
	}
	if info.version != "" {
		details["version"] = info.version
	}
	if apiVersion != "" {
		details["apiVersion"] = apiVersion
	}
	return details
}
