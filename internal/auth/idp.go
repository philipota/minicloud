package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/store"
)

type IdentityProvider struct {
	key   *rsa.PrivateKey
	kid   string
	mu    sync.Mutex
	codes map[string]authorizationCode
	st    *store.Store
}

type authorizationCode struct {
	TenantUID     string
	TenantName    string
	ClientID      string
	RedirectURI   string
	CodeChallenge string
	Principal     Principal
	Nonce         string
	Scope         string
	Confidential  bool
	Expires       time.Time
}

func LoadOrCreateSigningKey(path string) (*rsa.PrivateKey, error) {
	if raw, err := os.ReadFile(path); err == nil {
		return ParseSigningKeyPEM(raw)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	key, err := rsa.GenerateKey(rand.Reader, 3072)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	raw := EncodeSigningKeyPEM(key)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

// GenerateSigningKey génère une clé de signature RSA éphémère en mémoire, sans
// jamais l'écrire sur disque. Réservé au fallback serveur sans store ; en
// production la clé est scellée en base via le bootstrap.
func GenerateSigningKey() (*rsa.PrivateKey, error) {
	return rsa.GenerateKey(rand.Reader, 3072)
}

func keyIDFor(key *rsa.PublicKey) string {
	sum := sha256.Sum256(key.N.Bytes())
	return base64.RawURLEncoding.EncodeToString(sum[:8])
}

func NewIdentityProvider(key *rsa.PrivateKey) *IdentityProvider {
	return &IdentityProvider{key: key, kid: keyIDFor(&key.PublicKey), codes: map[string]authorizationCode{}}
}

// NewIdentityProviderWithStore persiste les codes d'autorisation dans la base
// pour permettre leur consommation par n'importe quelle instance minicloudd.
func NewIdentityProviderWithStore(key *rsa.PrivateKey, st *store.Store) *IdentityProvider {
	p := NewIdentityProvider(key)
	p.st = st
	return p
}

// ParseSigningKeyPEM décode une clé privée RSA PEM (PKCS#1 ou PKCS#8).
func ParseSigningKeyPEM(raw []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, errors.New("clé de signature invalide")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	if keyAny, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		if key, ok := keyAny.(*rsa.PrivateKey); ok {
			return key, nil
		}
	}
	return nil, errors.New("clé de signature RSA invalide")
}

// EncodeSigningKeyPEM encode une clé privée RSA au format PEM PKCS#1.
func EncodeSigningKeyPEM(key *rsa.PrivateKey) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
}

func NewRandomToken(n int) (string, error) { return randomB64(n) }
func PKCEChallenge(verifier string) string { return pkce(verifier) }

func (p *IdentityProvider) IssueCode(tenantUID, tenantName, clientID, redirectURI, codeChallenge string, principal Principal, nonce, scope string, confidential bool, ttl time.Duration) (string, error) {
	raw, err := randomB64(32)
	if err != nil {
		return "", err
	}
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	now := time.Now().UTC()
	item := authorizationCode{
		TenantUID: tenantUID, TenantName: tenantName, ClientID: clientID, RedirectURI: redirectURI,
		CodeChallenge: codeChallenge, Principal: principal, Nonce: nonce, Scope: scope,
		Confidential: confidential, Expires: now.Add(ttl),
	}
	if p.st != nil {
		payload, err := json.Marshal(item)
		if err != nil {
			return "", err
		}
		if err := p.st.PutAuthFlow(context.Background(), "idp-code", raw, payload, item.Expires); err != nil {
			return "", err
		}
		return raw, nil
	}
	p.mu.Lock()
	for k, c := range p.codes {
		if now.After(c.Expires) {
			delete(p.codes, k)
		}
	}
	p.codes[raw] = item
	p.mu.Unlock()
	return raw, nil
}

func (p *IdentityProvider) ConsumeCode(code, tenantUID, clientID, redirectURI, verifier string) (authorizationCode, error) {
	var item authorizationCode
	if p.st != nil {
		flow, err := p.st.ConsumeAuthFlow(context.Background(), "idp-code", code)
		if err != nil {
			return authorizationCode{}, errors.New("code d'autorisation invalide ou expiré")
		}
		if err := json.Unmarshal(flow.Payload, &item); err != nil {
			return authorizationCode{}, errors.New("code d'autorisation invalide ou expiré")
		}
	} else {
		p.mu.Lock()
		var ok bool
		item, ok = p.codes[code]
		if ok {
			delete(p.codes, code)
		}
		p.mu.Unlock()
		if !ok {
			return authorizationCode{}, errors.New("code d'autorisation invalide ou expiré")
		}
	}
	if time.Now().UTC().After(item.Expires) {
		return authorizationCode{}, errors.New("code d'autorisation invalide ou expiré")
	}
	if item.TenantUID != tenantUID || item.ClientID != clientID || item.RedirectURI != redirectURI {
		return authorizationCode{}, errors.New("code d'autorisation ne correspond pas au client")
	}
	if item.CodeChallenge != "" {
		if verifier == "" || pkce(verifier) != item.CodeChallenge {
			return authorizationCode{}, errors.New("code_verifier PKCE invalide")
		}
	} else if !item.Confidential {
		return authorizationCode{}, errors.New("PKCE requis pour un client public")
	}
	return item, nil
}

func (p *IdentityProvider) signJWT(claims map[string]any) (string, error) {
	headerRaw, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": p.kid})
	payloadRaw, _ := json.Marshal(claims)
	enc := base64.RawURLEncoding.EncodeToString
	signing := enc(headerRaw) + "." + enc(payloadRaw)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signing + "." + enc(sig), nil
}

func (p *IdentityProvider) SignIDToken(issuer, clientID string, principal Principal, nonce string, roles []string, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = time.Hour
	}
	now := time.Now().UTC()
	sub := principal.Subject
	if sub == "" {
		sub = principal.UID
	}
	claims := map[string]any{
		"iss": issuer, "sub": sub, "aud": clientID, "iat": now.Unix(), "exp": now.Add(ttl).Unix(),
		"tid": principal.TenantUID, "uid": principal.UID, "name": principal.Name,
		"preferred_username": principal.Name, "email": principal.Email, "email_verified": true,
		"groups": principal.Groups,
	}
	if nonce != "" {
		claims["nonce"] = nonce
	}
	if len(roles) > 0 {
		claims["roles"] = roles
	}
	return p.signJWT(claims)
}

// SignManagedIdentityToken mints a short-lived, app-only RS256 access token
// for a system-assigned managed identity. The token is verifiable with JWKS
// and carries no user delegated scope.
func (p *IdentityProvider) SignManagedIdentityToken(issuer, audience, tenantUID, principalUID, clientID, resourceUID string, ttl time.Duration) (string, time.Time, error) {
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	now := time.Now().UTC()
	expires := now.Add(ttl)
	jti, err := randomB64(16)
	if err != nil {
		return "", time.Time{}, err
	}
	claims := map[string]any{
		"iss": issuer, "sub": principalUID, "oid": principalUID, "tid": tenantUID,
		"aud": audience, "appid": clientID, "azp": clientID, "client_id": clientID,
		"idtyp": "app", "ver": "1.0", "resource_uid": resourceUID,
		"iat": now.Unix(), "nbf": now.Unix(), "exp": expires.Unix(), "jti": jti,
	}
	token, err := p.signJWT(claims)
	if err != nil {
		return "", time.Time{}, err
	}
	return token, expires, nil
}

// VerifyAccessToken verifies the RS256 signature and lifetime of a token
// minted by this identity provider and returns its claims.
func (p *IdentityProvider) VerifyAccessToken(raw string) (map[string]any, error) {
	parts := strings.Split(strings.TrimSpace(raw), ".")
	if len(parts) != 3 {
		return nil, errors.New("jeton invalide")
	}
	headerRaw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("en-tête de jeton invalide")
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(headerRaw, &header); err != nil || header.Alg != "RS256" {
		return nil, errors.New("algorithme de jeton non supporté")
	}
	payloadRaw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("charge de jeton invalide")
	}
	var claims map[string]any
	if err := json.Unmarshal(payloadRaw, &claims); err != nil {
		return nil, errors.New("charge de jeton invalide")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, errors.New("signature de jeton invalide")
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&p.key.PublicKey, crypto.SHA256, sum[:], sig); err != nil {
		return nil, errors.New("signature de jeton invalide")
	}
	now := time.Now().UTC().Unix()
	if exp, ok := claimInt64(claims["exp"]); !ok || now >= exp {
		return nil, errors.New("jeton expiré")
	}
	if nbf, ok := claimInt64(claims["nbf"]); ok && now < nbf {
		return nil, errors.New("jeton pas encore valide")
	}
	return claims, nil
}

func claimInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case float64:
		return int64(n), true
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	case int64:
		return n, true
	case int:
		return int64(n), true
	}
	return 0, false
}

func (p *IdentityProvider) JWKS() map[string]any {
	pub := &p.key.PublicKey
	e := big.NewInt(int64(pub.E)).Bytes()
	enc := base64.RawURLEncoding.EncodeToString
	return map[string]any{"keys": []map[string]any{{
		"kty": "RSA", "kid": p.kid, "use": "sig", "alg": "RS256",
		"n": enc(pub.N.Bytes()), "e": enc(e),
	}}}
}

func (p *IdentityProvider) KeyID() string { return p.kid }

func splitScope(scope string) []string {
	out := []string{}
	for _, s := range strings.Fields(scope) {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func NormalizeScopes(scope string) []string {
	return splitScope(scope)
}

func ScopeLabel(scope string) string {
	switch scope {
	case "openid":
		return "Profil de base"
	case "profile":
		return "Nom et informations de profil"
	case "email":
		return "Adresse e-mail"
	case "groups":
		return "Groupes et rôles"
	case "offline_access":
		return "Accès hors ligne (refresh token)"
	case "api://minicloud/all", "api://minicloud/.default":
		return "Accès API MiniCloud (selon vos rôles RBAC)"
	default:
		return scope
	}
}

var knownAPIActions = map[string]bool{
	"resources.read": true, "resources.write": true, "resources.delete": true, "resources.action": true,
	"secrets.reveal": true, "locks.manage": true, "rbac.manage": true, "audit.read": true,
	"projects.manage": true, "serviceprincipals.manage": true, "quotas.read": true,
	"settings.read": true, "settings.manage": true, "providers.manage": true, "backups.manage": true,
	"all": true, ".default": true,
}

func IsKnownScope(scope string) bool {
	scope = strings.TrimSpace(scope)
	switch scope {
	case "openid", "profile", "email", "groups", "offline_access":
		return true
	}
	if strings.HasPrefix(scope, "api://minicloud/") {
		return knownAPIActions[strings.TrimPrefix(scope, "api://minicloud/")]
	}
	return false
}

func ScopeAllowed(scope string) bool {
	for _, s := range splitScope(scope) {
		if !IsKnownScope(s) {
			return false
		}
	}
	return true
}

func ScopeAllowsAction(scopes []string, action string) bool {
	if len(scopes) == 0 {
		return false
	}
	needed := "api://minicloud/" + strings.ReplaceAll(action, "/", ".")
	for _, scope := range scopes {
		switch strings.TrimSpace(scope) {
		case needed, "api://minicloud/all", "api://minicloud/.default":
			return true
		}
	}
	return false
}

func HasAllScopes(granted, requested []string) bool {
	set := map[string]bool{}
	for _, s := range granted {
		set[strings.TrimSpace(s)] = true
	}
	for _, req := range requested {
		if !set[strings.TrimSpace(req)] {
			return false
		}
	}
	return true
}
