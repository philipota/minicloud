package azurecompat

import (
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/philipota/minicloud/internal/rbac"
)

// MiniCloud service identifiers used by scope mappings. They match the
// service names exposed by the MiniCloud catalog.
const (
	ServiceVault      = "vault"
	ServiceStorage    = "s3"
	ServiceSQL        = "sql"
	ServiceServiceBus = "messaging"
	ServiceManagement = "management"

	// Aliases for callers that use Azure-oriented naming.
	ServiceKeyVault = ServiceVault
	ServiceBlob     = ServiceStorage
)

// Canonical Azure resource audiences accepted by MiniCloud Identity and the
// Azure compatibility middleware.
const (
	AudienceVault      = "https://vault.azure.net"
	AudienceStorage    = "https://storage.azure.com"
	AudienceSQL        = "https://ossrdbms-aad.database.windows.net"
	AudienceServiceBus = "https://servicebus.azure.net"
	AudienceManagement = "https://management.azure.com"
)

var (
	// ErrEmptyScope is returned when a scope string or scope collection is
	// empty.
	ErrEmptyScope = errors.New("azurecompat: empty scope")
	// ErrInvalidScope is returned when a scope is not a valid HTTPS Azure
	// resource scope (for example an unsupported path or scheme).
	ErrInvalidScope = errors.New("azurecompat: invalid scope")
	// ErrUnsupportedScope is returned for a syntactically valid scope whose
	// audience is not mapped by MiniCloud.
	ErrUnsupportedScope = errors.New("azurecompat: unsupported scope")
	// ErrScopeNotAllowed is returned when a token's scopes do not include a
	// mapping allowed for the requested service and permission.
	ErrScopeNotAllowed = errors.New("azurecompat: scope not allowed for service/permission")
)

// ScopeMapping maps one Azure audience/scope to a MiniCloud service and the
// MiniCloud RBAC permissions that tokens for that audience may exercise.
type ScopeMapping struct {
	// Scope is the normalized canonical scope with /.default.
	Scope string `json:"scope"`
	// Audience is the normalized resource URL without /.default.
	Audience string `json:"audience"`
	// Service is the MiniCloud service contract name.
	Service string `json:"service"`
	// Permissions are MiniCloud RBAC action names (see internal/rbac) that
	// may be checked against a token carrying this scope. RBAC still decides
	// whether a principal actually holds the permission.
	Permissions []string `json:"permissions"`
}

// AllowsService reports whether the mapping targets service.
func (m ScopeMapping) AllowsService(service string) bool {
	return strings.EqualFold(strings.TrimSpace(m.Service), strings.TrimSpace(service))
}

// AllowsPermission reports whether permission is part of the mapping's
// MiniCloud permission set.
func (m ScopeMapping) AllowsPermission(permission string) bool {
	permission = strings.TrimSpace(permission)
	if permission == "" {
		return false
	}
	for _, p := range m.Permissions {
		if p == permission {
			return true
		}
	}
	return false
}

func cloneMapping(m ScopeMapping) ScopeMapping {
	out := m
	out.Permissions = append([]string(nil), m.Permissions...)
	return out
}

func mappingFor(audience, service string, permissions ...string) ScopeMapping {
	return ScopeMapping{
		Scope:       audience + "/.default",
		Audience:    audience,
		Service:     service,
		Permissions: permissions,
	}
}

var azureScopeMappings = map[string]ScopeMapping{
	AudienceVault: mappingFor(AudienceVault, ServiceVault,
		string(rbac.ActionVaultRead),
		string(rbac.ActionVaultWrite),
		string(rbac.ActionVaultReveal),
		string(rbac.ActionTransitRead),
		string(rbac.ActionTransitWrite),
		string(rbac.ActionTransitEncrypt),
		string(rbac.ActionTransitDecrypt),
	),
	AudienceStorage: mappingFor(AudienceStorage, ServiceStorage,
		string(rbac.ActionResourcesRead),
		string(rbac.ActionResourcesWrite),
		string(rbac.ActionResourcesDelete),
	),
	AudienceSQL: mappingFor(AudienceSQL, ServiceSQL,
		string(rbac.ActionResourcesRead),
		string(rbac.ActionResourcesWrite),
		string(rbac.ActionResourcesAction),
	),
	AudienceServiceBus: mappingFor(AudienceServiceBus, ServiceServiceBus,
		string(rbac.ActionResourcesRead),
		string(rbac.ActionResourcesWrite),
		string(rbac.ActionResourcesAction),
	),
	AudienceManagement: mappingFor(AudienceManagement, ServiceManagement,
		string(rbac.ActionResourcesRead),
		string(rbac.ActionResourcesWrite),
		string(rbac.ActionResourcesDelete),
		string(rbac.ActionResourcesAction),
		string(rbac.ActionLocksManage),
		string(rbac.ActionRBACManage),
		string(rbac.ActionAuditRead),
		string(rbac.ActionProjectsManage),
		string(rbac.ActionServicePrincipalsManage),
		string(rbac.ActionQuotasRead),
		string(rbac.ActionSettingsRead),
		string(rbac.ActionSettingsManage),
		string(rbac.ActionProvidersManage),
		string(rbac.ActionBackupsManage),
	),
}

// NormalizeScope validates the syntax of an Azure resource scope and returns
// its canonical form: https://<lowercase-host>/.default. Accepts resource URLs
// without a path, with a trailing slash, or with /.default, as returned by
// Azure SDKs and MSI token endpoints.
func NormalizeScope(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", ErrEmptyScope
	}
	if strings.ContainsAny(s, " \t\r\n") {
		return "", fmt.Errorf("%w: contains whitespace", ErrInvalidScope)
	}
	u, err := url.Parse(s)
	if err != nil || u.Opaque != "" {
		return "", fmt.Errorf("%w: %q", ErrInvalidScope, raw)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return "", fmt.Errorf("%w: scheme must be https", ErrInvalidScope)
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", fmt.Errorf("%w: host is required", ErrInvalidScope)
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", fmt.Errorf("%w: query, fragment and userinfo are not allowed", ErrInvalidScope)
	}
	if port := u.Port(); port != "" && port != "443" {
		return "", fmt.Errorf("%w: explicit non-default port is not allowed", ErrInvalidScope)
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", fmt.Errorf("%w: host is required", ErrInvalidScope)
	}
	switch u.Path {
	case "", "/", "/.default":
	default:
		return "", fmt.Errorf("%w: unsupported path %q", ErrInvalidScope, u.Path)
	}
	return "https://" + host + "/.default", nil
}

// NormalizeScopes normalizes a whitespace-separated list of scopes, removes
// duplicates and preserves input order. It validates syntax but does not
// reject audiences that are not Azure-mapped; use ResolveScopes or
// ValidateScope for that.
func NormalizeScopes(raw string) ([]string, error) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return nil, ErrEmptyScope
	}
	out := make([]string, 0, len(fields))
	seen := make(map[string]bool, len(fields))
	for _, field := range fields {
		norm, err := NormalizeScope(field)
		if err != nil {
			return nil, err
		}
		if seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, norm)
	}
	return out, nil
}

// ResolveScope normalizes a scope and maps it to a MiniCloud service and
// permission set. Unknown but well-formed audiences return
// ErrUnsupportedScope.
func ResolveScope(raw string) (ScopeMapping, error) {
	norm, err := NormalizeScope(raw)
	if err != nil {
		return ScopeMapping{}, err
	}
	audience := strings.TrimSuffix(norm, "/.default")
	mapping, ok := azureScopeMappings[audience]
	if !ok {
		return ScopeMapping{}, fmt.Errorf("%w: %s", ErrUnsupportedScope, norm)
	}
	return cloneMapping(mapping), nil
}

// MapScope is an alias for ResolveScope.
func MapScope(raw string) (ScopeMapping, error) { return ResolveScope(raw) }

// ParseScope is an alias for ResolveScope.
func ParseScope(raw string) (ScopeMapping, error) { return ResolveScope(raw) }

// ResolveScopes resolves a whitespace-separated list of scopes, de-duplicating
// mappings by normalized scope while preserving order.
func ResolveScopes(raw string) ([]ScopeMapping, error) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return nil, ErrEmptyScope
	}
	out := make([]ScopeMapping, 0, len(fields))
	seen := make(map[string]bool, len(fields))
	for _, field := range fields {
		mapping, err := ResolveScope(field)
		if err != nil {
			return nil, err
		}
		if seen[mapping.Scope] {
			continue
		}
		seen[mapping.Scope] = true
		out = append(out, mapping)
	}
	return out, nil
}

// ValidateScope returns nil only when raw is a syntactically valid and
// supported Azure scope.
func ValidateScope(raw string) error {
	_, err := ResolveScope(raw)
	return err
}

// ValidateScopes returns nil only when every scope in raw is syntactically
// valid and supported.
func ValidateScopes(raw string) error {
	_, err := ResolveScopes(raw)
	return err
}

// IsSupportedScope reports whether raw normalizes to a mapped Azure audience.
func IsSupportedScope(raw string) bool {
	_, err := ResolveScope(raw)
	return err == nil
}

// AzureAudience returns the normalized resource audience without /.default.
func AzureAudience(raw string) (string, error) {
	norm, err := NormalizeScope(raw)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(norm, "/.default"), nil
}

// Mappings returns a copy of all supported mappings sorted by scope.
func Mappings() []ScopeMapping {
	out := make([]ScopeMapping, 0, len(azureScopeMappings))
	for _, m := range azureScopeMappings {
		out = append(out, cloneMapping(m))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Scope < out[j].Scope })
	return out
}

// MappingForService returns the canonical scope mapping for a MiniCloud
// service.
func MappingForService(service string) (ScopeMapping, bool) {
	service = strings.TrimSpace(service)
	for _, m := range azureScopeMappings {
		if strings.EqualFold(m.Service, service) {
			return cloneMapping(m), true
		}
	}
	return ScopeMapping{}, false
}

// AuthorizeScope resolves raw token scopes and reports whether one of them is
// mapped to service and, when permission is non-empty, includes permission.
// Empty service or permission acts as a wildcard.
func AuthorizeScope(raw, service, permission string) (ScopeMapping, error) {
	mappings, err := ResolveScopes(raw)
	if err != nil {
		return ScopeMapping{}, err
	}
	for _, m := range mappings {
		if service != "" && !m.AllowsService(service) {
			continue
		}
		if permission != "" && !m.AllowsPermission(permission) {
			continue
		}
		return m, nil
	}
	return ScopeMapping{}, fmt.Errorf("%w: service=%q permission=%q", ErrScopeNotAllowed, service, permission)
}
