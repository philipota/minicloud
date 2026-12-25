package cloudcompat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/rbac"
)

const (
	// CacheService is the MiniCloud service contract name for cache resources.
	CacheService = "cache"
	// AudienceCache is the canonical Cloud Cache for Redis / Valkey token
	// audience accepted by MiniCloud cache token authentication.
	AudienceCache = "https://redis.azure.com"

	// CacheRoleDefault is the default ACL role attached to converted cache
	// credentials when CacheTokenGatewayConfig.DefaultRole is empty.
	CacheRoleDefault = "cache-user"
)

// ErrCacheEngineUnsupported is returned when token authentication is requested
// for an engine that cannot consume username/password credentials (Memcached).
var ErrCacheEngineUnsupported = errors.New("cloudcompat: token authentication is not supported for this cache engine")

// CacheEngine identifies the target cache engine.
type CacheEngine string

const (
	CacheEngineValkey    CacheEngine = "valkey"
	CacheEngineMemcached CacheEngine = "memcached"
)

func normalizeCacheEngine(engine CacheEngine) (CacheEngine, error) {
	switch strings.ToLower(strings.TrimSpace(string(engine))) {
	case "", "valkey":
		return CacheEngineValkey, nil
	case "memcached":
		return CacheEngineMemcached, nil
	default:
		return "", ErrCacheEngineUnsupported
	}
}

var cacheAllowedPermissions = []string{
	string(rbac.ActionResourcesRead),
	string(rbac.ActionResourcesWrite),
	string(rbac.ActionResourcesAction),
}

func cacheScopeMapping(audience string) ScopeMapping {
	return ScopeMapping{
		Scope:       audience + "/.default",
		Audience:    audience,
		Service:     CacheService,
		Permissions: append([]string(nil), cacheAllowedPermissions...),
	}
}

func normalizeCacheAudience(raw string) (string, error) {
	norm, err := NormalizeScope(raw)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(norm, "/.default"), nil
}

// CacheTokenGatewayConfig configures CacheTokenGateway.
type CacheTokenGatewayConfig struct {
	// Verifier is required.
	Verifier TokenVerifier
	// Now defaults to time.Now.
	Now func() time.Time
	// ClockSkew is an optional leeway applied to nbf/exp; defaults to zero.
	ClockSkew time.Duration
	// DefaultEngine is used when a request omits the engine; defaults to
	// Valkey.
	DefaultEngine CacheEngine
	// Audiences lists accepted cache audiences. Empty defaults to
	// AudienceCache (https://redis.azure.com).
	Audiences []string
	// RequiredPermission optionally tightens the cache scope permission (for
	// example rbac.ActionResourcesRead). Empty accepts any cache permission.
	RequiredPermission string
	// MapUsername optionally maps a token identity to a Valkey ACL username.
	MapUsername func(TokenIdentity) (string, error)
	// DefaultRole is the ACL role for converted credentials; defaults to
	// CacheRoleDefault.
	DefaultRole string
	// AllowMemcached permits token auth for Memcached when explicitly enabled.
	// It is false by default because Memcached has no standard token-password
	// credential mechanism.
	AllowMemcached bool
}

// CacheTokenGateway validates MSI/SPN tokens for cache ACL/token login and
// converts them into Valkey credentials (ACL username + token password).
type CacheTokenGateway struct {
	cfg       CacheTokenGatewayConfig
	audiences map[string]ScopeMapping
}

// NewCacheTokenGateway creates a cache token gateway.
func NewCacheTokenGateway(cfg CacheTokenGatewayConfig) (*CacheTokenGateway, error) {
	if cfg.Verifier == nil {
		return nil, ErrTokenVerifierMissing
	}
	if _, err := normalizeCacheEngine(cfg.DefaultEngine); err != nil {
		return nil, err
	}
	if cfg.DefaultEngine == "" {
		cfg.DefaultEngine = CacheEngineValkey
	}
	if strings.TrimSpace(cfg.DefaultRole) == "" {
		cfg.DefaultRole = CacheRoleDefault
	}
	rawAudiences := cfg.Audiences
	if len(rawAudiences) == 0 {
		rawAudiences = []string{AudienceCache}
	}
	mappings := make(map[string]ScopeMapping, len(rawAudiences))
	for _, raw := range rawAudiences {
		audience, err := normalizeCacheAudience(raw)
		if err != nil {
			return nil, err
		}
		if _, exists := mappings[audience]; !exists {
			mappings[audience] = cacheScopeMapping(audience)
		}
	}
	return &CacheTokenGateway{cfg: cfg, audiences: mappings}, nil
}

func (g *CacheTokenGateway) authorizeScope(claims TokenClaims, permission string) (ScopeMapping, error) {
	candidates := tokenCandidateScopes(claims)
	if len(candidates) == 0 {
		return ScopeMapping{}, ErrTokenAudience
	}
	serviceMatched := false
	sawOtherService := false
	sawInvalid := false
	for _, candidate := range candidates {
		mapping, err := ResolveScope(candidate)
		if err == nil {
			if !mapping.AllowsService(CacheService) {
				sawOtherService = true
				continue
			}
			serviceMatched = true
			if permission == "" || mapping.AllowsPermission(permission) {
				return mapping, nil
			}
			continue
		}
		if !errors.Is(err, ErrUnsupportedScope) {
			sawInvalid = true
			continue
		}
		audience, normErr := normalizeCacheAudience(candidate)
		if normErr != nil {
			sawInvalid = true
			continue
		}
		mapping, ok := g.audiences[audience]
		if !ok {
			continue
		}
		serviceMatched = true
		if permission == "" || mapping.AllowsPermission(permission) {
			return mapping, nil
		}
	}
	if serviceMatched {
		return ScopeMapping{}, ErrTokenScope
	}
	if !sawOtherService && sawInvalid {
		return ScopeMapping{}, ErrTokenScope
	}
	return ScopeMapping{}, ErrTokenAudience
}

// CacheAuthRequest is a cache login attempt using an MSI/SPN token. In Valkey
// token login the ACL username is Username (object ID or canonical username)
// and the token is supplied in Password; Token is an explicit alias.
type CacheAuthRequest struct {
	Engine     CacheEngine
	Username   string
	Password   string
	Token      string
	Permission string
}

func (r CacheAuthRequest) rawToken() string {
	if strings.TrimSpace(r.Token) != "" {
		return r.Token
	}
	return r.Password
}

// CacheCredential is the credential returned for a validated cache token.
// Password carries the validated token for downstream ACL authentication and
// is omitted from JSON and String/GoString output.
type CacheCredential struct {
	Engine    CacheEngine   `json:"engine"`
	Username  string        `json:"username"`
	Password  string        `json:"-"`
	Role      string        `json:"role,omitempty"`
	Principal TokenIdentity `json:"principal"`
	ExpiresAt time.Time     `json:"expiresAt"`
}

// String returns a redacted representation safe for logs.
func (c CacheCredential) String() string {
	return fmt.Sprintf("cloudcompat.CacheCredential{engine=%q, username=%q, role=%q, password=<redacted>, principal=%s, expiresAt=%s}",
		c.Engine, c.Username, c.Role, c.Principal.String(), c.ExpiresAt.Format(time.RFC3339))
}

// GoString returns a redacted representation safe for %#v formatting.
func (c CacheCredential) GoString() string { return c.String() }

// Authenticate validates req's token as an MSI/SPN token scoped for cache and
// converts it to a cache ACL credential.
func (g *CacheTokenGateway) Authenticate(ctx context.Context, req CacheAuthRequest) (CacheCredential, error) {
	if g == nil || g.cfg.Verifier == nil {
		return CacheCredential{}, ErrTokenVerifierMissing
	}
	engine := req.Engine
	if strings.TrimSpace(string(engine)) == "" {
		engine = g.cfg.DefaultEngine
	}
	engine, err := normalizeCacheEngine(engine)
	if err != nil {
		return CacheCredential{}, err
	}
	if engine == CacheEngineMemcached && !g.cfg.AllowMemcached {
		return CacheCredential{}, ErrCacheEngineUnsupported
	}
	claims, identity, err := verifyToken(ctx, g.cfg.Verifier, req.rawToken(), tokenValidationConfig{
		now: g.cfg.Now, skew: g.cfg.ClockSkew,
	})
	if err != nil {
		return CacheCredential{}, err
	}
	required := strings.TrimSpace(g.cfg.RequiredPermission)
	requested := strings.TrimSpace(req.Permission)
	if required != "" {
		if _, err := g.authorizeScope(claims, required); err != nil {
			return CacheCredential{}, err
		}
	}
	permission := requested
	if permission == "" {
		permission = required
	}
	if _, err := g.authorizeScope(claims, permission); err != nil {
		return CacheCredential{}, err
	}
	username := ""
	if g.cfg.MapUsername != nil {
		mapped, mapErr := g.cfg.MapUsername(identity)
		if mapErr != nil {
			return CacheCredential{}, ErrTokenPrincipal
		}
		username = strings.TrimSpace(mapped)
	} else {
		username = defaultTokenUsername(identity)
	}
	if username == "" {
		return CacheCredential{}, ErrTokenPrincipal
	}
	if presented := strings.TrimSpace(req.Username); presented != "" {
		matches := strings.EqualFold(presented, username)
		for _, candidate := range []string{identity.PrincipalID, identity.ObjectID, identity.ClientID, identity.Subject} {
			if candidate != "" && strings.EqualFold(presented, candidate) {
				matches = true
				break
			}
		}
		if !matches {
			return CacheCredential{}, ErrTokenPrincipal
		}
	}
	role := strings.TrimSpace(g.cfg.DefaultRole)
	if role == "" {
		role = CacheRoleDefault
	}
	return CacheCredential{
		Engine:    engine,
		Username:  username,
		Password:  strings.TrimSpace(req.rawToken()),
		Role:      role,
		Principal: identity,
		ExpiresAt: identity.ExpiresAt,
	}, nil
}

// ConvertCredential converts a presented ACL username/token pair into a cache
// credential using the configured default engine.
func (g *CacheTokenGateway) ConvertCredential(ctx context.Context, username, token string) (CacheCredential, error) {
	return g.ConvertCredentialForEngine(ctx, username, token, "")
}

// ConvertCredentialForEngine converts a presented ACL username/token pair
// into a cache credential for engine.
func (g *CacheTokenGateway) ConvertCredentialForEngine(ctx context.Context, username, token string, engine CacheEngine) (CacheCredential, error) {
	return g.Authenticate(ctx, CacheAuthRequest{Engine: engine, Username: username, Password: token})
}
