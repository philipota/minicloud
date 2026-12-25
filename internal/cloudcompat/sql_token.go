package cloudcompat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Token validation errors. None of these errors contain raw tokens or
// verifier diagnostics that could echo token material.
var (
	ErrTokenMissing         = errors.New("cloudcompat: token is missing")
	ErrTokenInvalid         = errors.New("cloudcompat: token is invalid")
	ErrTokenExpired         = errors.New("cloudcompat: token is expired")
	ErrTokenNotYetValid     = errors.New("cloudcompat: token is not yet valid")
	ErrTokenAudience        = errors.New("cloudcompat: token audience is not accepted")
	ErrTokenScope           = errors.New("cloudcompat: token scope is not allowed")
	ErrTokenKind            = errors.New("cloudcompat: token principal kind is not accepted")
	ErrTokenPrincipal       = errors.New("cloudcompat: token principal is not active or does not match")
	ErrTokenVerifierMissing = errors.New("cloudcompat: token verifier is not configured")
)

// Token principal kinds accepted by the SQL and cache token gateways.
const (
	TokenKindMSI              = "msi"
	TokenKindServicePrincipal = "service_principal"
	TokenKindManagedIdentity  = TokenKindMSI
	TokenKindSPN              = TokenKindServicePrincipal
)

// TokenClaims are the verified claims returned by an injected TokenVerifier.
// The verifier is responsible for signature/JWKS validation; the gateways
// enforce expiry, principal kind/state and Cloud scope/audience mapping.
type TokenClaims struct {
	Subject   string
	ClientID  string
	ObjectID  string
	TenantID  string
	Kind      string
	Audience  []string
	Scope     string
	Scopes    []string
	Roles     []string
	ExpiresAt time.Time
	NotBefore time.Time
	IssuedAt  time.Time
	TokenID   string
	Disabled  bool
}

// TokenVerifier validates a raw bearer token and returns its claims. It is
// injectable so gateways can use MiniCloud Identity's JWKS verifier in
// production and deterministic fakes in tests.
type TokenVerifier interface {
	VerifyToken(ctx context.Context, rawToken string) (TokenClaims, error)
}

// TokenVerifierFunc adapts a function to TokenVerifier.
type TokenVerifierFunc func(ctx context.Context, rawToken string) (TokenClaims, error)

// VerifyToken implements TokenVerifier.
func (f TokenVerifierFunc) VerifyToken(ctx context.Context, rawToken string) (TokenClaims, error) {
	if f == nil {
		return TokenClaims{}, ErrTokenVerifierMissing
	}
	return f(ctx, rawToken)
}

// TokenIdentity is the sanitized principal extracted from a validated token.
// It never contains the raw token.
type TokenIdentity struct {
	Kind        string    `json:"kind"`
	PrincipalID string    `json:"principalId"`
	Subject     string    `json:"subject,omitempty"`
	ClientID    string    `json:"clientId,omitempty"`
	ObjectID    string    `json:"objectId,omitempty"`
	TenantID    string    `json:"tenantId,omitempty"`
	Roles       []string  `json:"roles,omitempty"`
	Scopes      []string  `json:"scopes,omitempty"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

// String returns a representation without token material.
func (i TokenIdentity) String() string {
	return fmt.Sprintf("cloudcompat.TokenIdentity{kind=%q, principalId=%q, tenantId=%q}",
		i.Kind, i.PrincipalID, i.TenantID)
}

type tokenValidationConfig struct {
	now  func() time.Time
	skew time.Duration
}

func (c tokenValidationConfig) clock() time.Time {
	if c.now != nil {
		return c.now().UTC()
	}
	return time.Now().UTC()
}

func normalizeTokenKind(kind string, claims TokenClaims) (string, bool) {
	k := strings.ToLower(strings.TrimSpace(kind))
	k = strings.NewReplacer("-", "_", " ", "_").Replace(k)
	switch k {
	case "msi", "managed_identity", "managedidentity", "system_assigned", "user_assigned", "systemassigned", "userassigned":
		return TokenKindMSI, true
	case "service_principal", "serviceprincipal", "spn", "application", "app":
		return TokenKindServicePrincipal, true
	case "":
		if strings.TrimSpace(claims.ObjectID) != "" {
			return TokenKindMSI, true
		}
		if strings.TrimSpace(claims.ClientID) != "" {
			return TokenKindServicePrincipal, true
		}
		return "", false
	default:
		return "", false
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func tokenCandidateScopes(claims TokenClaims) []string {
	out := make([]string, 0, len(claims.Audience)+len(claims.Scopes)+2)
	seen := make(map[string]bool)
	add := func(scope string) {
		scope = strings.TrimSpace(scope)
		if scope == "" || seen[scope] {
			return
		}
		seen[scope] = true
		out = append(out, scope)
	}
	for _, scope := range claims.Scopes {
		add(scope)
	}
	for _, scope := range strings.Fields(claims.Scope) {
		add(scope)
	}
	for _, audience := range claims.Audience {
		add(audience)
	}
	return out
}

func validRawToken(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ErrTokenMissing
	}
	if strings.ContainsAny(raw, " \t\r\n") {
		return "", ErrTokenInvalid
	}
	for _, r := range raw {
		if r < 0x21 || r == 0x7f {
			return "", ErrTokenInvalid
		}
	}
	return raw, nil
}

func sanitizeVerifierError(err error) error {
	if err == nil {
		return nil
	}
	for _, sentinel := range []error{
		ErrTokenMissing, ErrTokenInvalid, ErrTokenExpired, ErrTokenNotYetValid,
		ErrTokenAudience, ErrTokenScope, ErrTokenKind, ErrTokenPrincipal,
	} {
		if errors.Is(err, sentinel) {
			return sentinel
		}
	}
	return ErrTokenInvalid
}

// verifyToken performs generic MSI/SPN validation shared by SQL and cache
// token gateways. It never includes the raw token or underlying verifier
// error text in returned errors.
func verifyToken(ctx context.Context, verifier TokenVerifier, raw string, cfg tokenValidationConfig) (TokenClaims, TokenIdentity, error) {
	if verifier == nil {
		return TokenClaims{}, TokenIdentity{}, ErrTokenVerifierMissing
	}
	raw, err := validRawToken(raw)
	if err != nil {
		return TokenClaims{}, TokenIdentity{}, err
	}
	if err := ctx.Err(); err != nil {
		return TokenClaims{}, TokenIdentity{}, err
	}
	claims, err := verifier.VerifyToken(ctx, raw)
	if err != nil {
		return TokenClaims{}, TokenIdentity{}, sanitizeVerifierError(err)
	}
	if claims.Disabled {
		return TokenClaims{}, TokenIdentity{}, ErrTokenPrincipal
	}
	kind, ok := normalizeTokenKind(claims.Kind, claims)
	if !ok {
		return TokenClaims{}, TokenIdentity{}, ErrTokenKind
	}
	principalID := firstNonEmpty(claims.ObjectID, claims.ClientID, claims.Subject)
	if principalID == "" {
		return TokenClaims{}, TokenIdentity{}, ErrTokenPrincipal
	}
	if claims.ExpiresAt.IsZero() {
		return TokenClaims{}, TokenIdentity{}, ErrTokenInvalid
	}
	now := cfg.clock()
	if !now.Before(claims.ExpiresAt.Add(cfg.skew)) {
		return TokenClaims{}, TokenIdentity{}, ErrTokenExpired
	}
	if !claims.NotBefore.IsZero() && now.Add(cfg.skew).Before(claims.NotBefore) {
		return TokenClaims{}, TokenIdentity{}, ErrTokenNotYetValid
	}
	scopes := append([]string(nil), claims.Scopes...)
	if scope := strings.TrimSpace(claims.Scope); scope != "" {
		scopes = append(scopes, strings.Fields(scope)...)
	}
	identity := TokenIdentity{
		Kind:        kind,
		PrincipalID: principalID,
		Subject:     strings.TrimSpace(claims.Subject),
		ClientID:    strings.TrimSpace(claims.ClientID),
		ObjectID:    strings.TrimSpace(claims.ObjectID),
		TenantID:    strings.TrimSpace(claims.TenantID),
		Roles:       append([]string(nil), claims.Roles...),
		Scopes:      scopes,
		ExpiresAt:   claims.ExpiresAt.UTC(),
	}
	return claims, identity, nil
}

func defaultTokenUsername(identity TokenIdentity) string {
	base := strings.ToLower(strings.TrimSpace(identity.PrincipalID))
	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	name := strings.Trim(b.String(), "-_")
	if name == "" {
		name = "principal"
	}
	if name[0] >= '0' && name[0] <= '9' {
		name = "u_" + name
	}
	if len(name) > 63 {
		name = strings.TrimRight(name[:63], "-_")
	}
	return name
}

func authorizeServiceTokenScope(claims TokenClaims, service, permission string) (ScopeMapping, error) {
	candidates := tokenCandidateScopes(claims)
	if len(candidates) == 0 {
		return ScopeMapping{}, ErrTokenAudience
	}
	serviceMatched := false
	sawValid := false
	sawInvalid := false
	for _, candidate := range candidates {
		mapping, err := ResolveScope(candidate)
		if err != nil {
			if errors.Is(err, ErrUnsupportedScope) || errors.Is(err, ErrInvalidScope) || errors.Is(err, ErrEmptyScope) {
				sawInvalid = true
			}
			continue
		}
		sawValid = true
		if !mapping.AllowsService(service) {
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
	if !sawValid && sawInvalid {
		return ScopeMapping{}, ErrTokenScope
	}
	return ScopeMapping{}, ErrTokenAudience
}

// SQLEngine identifies the target SQL engine for token login conversion.
type SQLEngine string

const (
	SQLEnginePostgreSQL SQLEngine = "postgresql"
	SQLEngineMariaDB    SQLEngine = "mariadb"
)

// ErrSQLUnsupportedEngine is returned for an unknown SQL engine.
var ErrSQLUnsupportedEngine = errors.New("cloudcompat: unsupported SQL engine")

func normalizeSQLEngine(engine SQLEngine) (SQLEngine, error) {
	switch strings.ToLower(strings.TrimSpace(string(engine))) {
	case "", "postgres", "postgresql", "pg":
		return SQLEnginePostgreSQL, nil
	case "mariadb":
		return SQLEngineMariaDB, nil
	default:
		return "", ErrSQLUnsupportedEngine
	}
}

// SQLTokenGatewayConfig configures SQLTokenGateway.
type SQLTokenGatewayConfig struct {
	// Verifier is required.
	Verifier TokenVerifier
	// Now defaults to time.Now.
	Now func() time.Time
	// ClockSkew is an optional leeway applied to nbf/exp; defaults to zero.
	ClockSkew time.Duration
	// DefaultEngine is used when the request does not specify one.
	DefaultEngine SQLEngine
	// RequiredPermission optionally tightens the SQL scope permission (for
	// example rbac.ActionResourcesAction). Empty accepts any SQL mapping.
	RequiredPermission string
	// MapUsername optionally maps a token identity to a database username.
	// By default a deterministic safe username derived from the principal ID
	// is returned.
	MapUsername func(TokenIdentity) (string, error)
}

// SQLTokenGateway validates MSI/SPN tokens for SQL token login and converts
// them into engine credentials (PostgreSQL or MariaDB username/password).
type SQLTokenGateway struct {
	cfg SQLTokenGatewayConfig
}

// NewSQLTokenGateway creates a SQL token gateway.
func NewSQLTokenGateway(cfg SQLTokenGatewayConfig) (*SQLTokenGateway, error) {
	if cfg.Verifier == nil {
		return nil, ErrTokenVerifierMissing
	}
	if _, err := normalizeSQLEngine(cfg.DefaultEngine); err != nil {
		return nil, err
	}
	if cfg.DefaultEngine == "" {
		cfg.DefaultEngine = SQLEnginePostgreSQL
	}
	return &SQLTokenGateway{cfg: cfg}, nil
}

// SQLAuthRequest is a SQL login attempt using an MSI/SPN token. Token is
// preferred; Password is accepted as an alias because SQL clients present the
// token in the password field.
type SQLAuthRequest struct {
	Engine     SQLEngine
	Username   string
	Token      string
	Password   string
	Database   string
	Permission string
}

func (r SQLAuthRequest) rawToken() string {
	if strings.TrimSpace(r.Token) != "" {
		return r.Token
	}
	return r.Password
}

// SQLCredential is the credential returned for a validated token. Password
// carries the validated token for downstream engine/proxy authentication and
// is omitted from JSON and String/GoString output.
type SQLCredential struct {
	Engine    SQLEngine     `json:"engine"`
	Username  string        `json:"username"`
	Password  string        `json:"-"`
	Database  string        `json:"database,omitempty"`
	Principal TokenIdentity `json:"principal"`
	ExpiresAt time.Time     `json:"expiresAt"`
}

// String returns a redacted representation safe for logs.
func (c SQLCredential) String() string {
	return fmt.Sprintf("cloudcompat.SQLCredential{engine=%q, username=%q, database=%q, password=<redacted>, principal=%s, expiresAt=%s}",
		c.Engine, c.Username, c.Database, c.Principal.String(), c.ExpiresAt.Format(time.RFC3339))
}

// GoString returns a redacted representation safe for %#v formatting.
func (c SQLCredential) GoString() string { return c.String() }

// Authenticate validates req's token as an MSI/SPN token scoped for SQL and
// converts it to a SQL credential. Request.Username is accepted for protocol
// compatibility; the database username is always derived from the validated
// token identity (or MapUsername).
func (g *SQLTokenGateway) Authenticate(ctx context.Context, req SQLAuthRequest) (SQLCredential, error) {
	if g == nil || g.cfg.Verifier == nil {
		return SQLCredential{}, ErrTokenVerifierMissing
	}
	engine := req.Engine
	if strings.TrimSpace(string(engine)) == "" {
		engine = g.cfg.DefaultEngine
	}
	engine, err := normalizeSQLEngine(engine)
	if err != nil {
		return SQLCredential{}, err
	}
	claims, identity, err := verifyToken(ctx, g.cfg.Verifier, req.rawToken(), tokenValidationConfig{
		now: g.cfg.Now, skew: g.cfg.ClockSkew,
	})
	if err != nil {
		return SQLCredential{}, err
	}
	required := strings.TrimSpace(g.cfg.RequiredPermission)
	requested := strings.TrimSpace(req.Permission)
	if required != "" {
		if _, err := authorizeServiceTokenScope(claims, ServiceSQL, required); err != nil {
			return SQLCredential{}, err
		}
	}
	permission := requested
	if permission == "" {
		permission = required
	}
	if _, err := authorizeServiceTokenScope(claims, ServiceSQL, permission); err != nil {
		return SQLCredential{}, err
	}
	username := ""
	if g.cfg.MapUsername != nil {
		mapped, mapErr := g.cfg.MapUsername(identity)
		if mapErr != nil {
			return SQLCredential{}, ErrTokenPrincipal
		}
		username = strings.TrimSpace(mapped)
	} else {
		username = defaultTokenUsername(identity)
	}
	if username == "" {
		return SQLCredential{}, ErrTokenPrincipal
	}
	return SQLCredential{
		Engine:    engine,
		Username:  username,
		Password:  strings.TrimSpace(req.rawToken()),
		Database:  strings.TrimSpace(req.Database),
		Principal: identity,
		ExpiresAt: identity.ExpiresAt,
	}, nil
}

// ConvertCredential converts a presented username/token pair into a SQL
// credential using the configured default engine.
func (g *SQLTokenGateway) ConvertCredential(ctx context.Context, username, token string) (SQLCredential, error) {
	return g.ConvertCredentialForEngine(ctx, username, token, "")
}

// ConvertCredentialForEngine converts a presented username/token pair into a
// SQL credential for engine.
func (g *SQLTokenGateway) ConvertCredentialForEngine(ctx context.Context, username, token string, engine SQLEngine) (SQLCredential, error) {
	return g.Authenticate(ctx, SQLAuthRequest{Engine: engine, Username: username, Token: token})
}
