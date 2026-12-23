package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

type Principal struct {
	UID           string   `json:"uid"`
	TenantUID     string   `json:"tenantUid"`
	Kind          string   `json:"kind"`
	Subject       string   `json:"subject,omitempty"`
	Email         string   `json:"email,omitempty"`
	Name          string   `json:"name,omitempty"`
	Groups        []string `json:"groups,omitempty"`
	SecurityStamp string   `json:"-"`
	ClientID      string   `json:"clientId,omitempty"`
	Scopes        []string `json:"scopes,omitempty"`
}

type Authenticator interface {
	Authenticate(ctx context.Context, r *http.Request) (Principal, error)
}

var ErrUnauthenticated = errors.New("unauthenticated")

type TokenService struct{ store *store.Store }

func NewTokenService(st *store.Store) *TokenService { return &TokenService{store: st} }

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (s *TokenService) Generate(ctx context.Context, principalUID string, ttl time.Duration) (string, domain.Token, error) {
	return s.GenerateScoped(ctx, principalUID, "", nil, ttl)
}

func (s *TokenService) GenerateScoped(ctx context.Context, principalUID, clientID string, scopes []string, ttl time.Duration) (string, domain.Token, error) {
	if ttl <= 0 {
		ttl = time.Hour
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", domain.Token{}, err
	}
	raw := base64.RawURLEncoding.EncodeToString(buf)
	uid, err := domain.NewUID()
	if err != nil {
		return "", domain.Token{}, err
	}
	tok := domain.Token{UID: uid, PrincipalUID: principalUID, TokenHash: hashToken(raw), ClientID: clientID, Scopes: append([]string{}, scopes...), ExpiresAt: time.Now().UTC().Add(ttl), CreatedAt: time.Now().UTC()}
	if err := s.store.CreateToken(ctx, tok); err != nil {
		return "", domain.Token{}, err
	}
	return raw, tok, nil
}

// RegisterJWT records a signed JWT access token in the revocation store so it
// can be inspected, introspected and revoked like opaque tokens. The raw token
// is only hashed; it is never persisted in clear text.
func (s *TokenService) RegisterJWT(ctx context.Context, raw, principalUID, clientID string, scopes []string, expiresAt time.Time) (string, error) {
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(principalUID) == "" {
		return "", errors.New("jeton ou principal requis")
	}
	if expiresAt.IsZero() || !expiresAt.After(time.Now().UTC()) {
		expiresAt = time.Now().UTC().Add(time.Minute)
	}
	uid, err := domain.NewUID()
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	tok := domain.Token{
		UID: uid, PrincipalUID: principalUID, TokenHash: hashToken(raw), ClientID: clientID,
		Scopes: append([]string{}, scopes...), ExpiresAt: expiresAt.UTC(), CreatedAt: now,
	}
	if err := s.store.CreateToken(ctx, tok); err != nil {
		return "", err
	}
	return uid, nil
}

func (s *TokenService) Revoke(ctx context.Context, uid string) error {
	return s.store.RevokeToken(ctx, uid)
}

func (s *TokenService) Authenticate(ctx context.Context, raw string) (Principal, error) {
	tok, p, ok := s.Inspect(ctx, raw)
	if !ok {
		return Principal{}, ErrUnauthenticated
	}
	_ = s.store.TouchToken(ctx, tok.UID)
	if groups, err := s.store.EffectiveGroups(ctx, p.TenantUID, p.UID); err == nil {
		p.Groups = groups
	}
	return principalFromToken(tok, p), nil
}

func principalFromToken(tok domain.Token, p domain.Principal) Principal {
	return Principal{UID: p.UID, TenantUID: p.TenantUID, Kind: p.Kind, Subject: p.Subject, Email: p.Email, Name: p.Name, Groups: p.Groups, SecurityStamp: p.SecurityStamp, ClientID: tok.ClientID, Scopes: tok.Scopes}
}

// BearerToken extracts the opaque bearer token from an Authorization header.
func BearerToken(r *http.Request) string { return bearerToken(r) }

func (s *TokenService) Inspect(ctx context.Context, raw string) (domain.Token, domain.Principal, bool) {
	if raw == "" {
		return domain.Token{}, domain.Principal{}, false
	}
	tok, err := s.store.GetTokenByHash(ctx, hashToken(raw))
	if err != nil {
		return domain.Token{}, domain.Principal{}, false
	}
	if tok.RevokedAt != nil || !time.Now().UTC().Before(tok.ExpiresAt) {
		return domain.Token{}, domain.Principal{}, false
	}
	p, err := s.store.GetPrincipal(ctx, tok.PrincipalUID)
	if err != nil || p.Disabled {
		return domain.Token{}, domain.Principal{}, false
	}
	return tok, p, true
}

func (s *TokenService) RevokeRaw(ctx context.Context, raw string) error {
	if raw == "" {
		return nil
	}
	tok, err := s.store.GetTokenByHash(ctx, hashToken(raw))
	if err != nil {
		return err
	}
	if tok.RevokedAt != nil {
		return nil
	}
	return s.store.RevokeToken(ctx, tok.UID)
}

func HashOpaqueToken(raw string) string { return hashToken(raw) }

func bearerToken(r *http.Request) string {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(h) < 7 || !strings.EqualFold(h[:7], "Bearer ") {
		return ""
	}
	return strings.TrimSpace(h[7:])
}

func NewServicePrincipalSecret() (clientID, clientSecret, hash string, err error) {
	clientID, err = domain.NewUID()
	if err != nil {
		return "", "", "", err
	}
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", "", err
	}
	clientSecret = base64.RawURLEncoding.EncodeToString(buf)
	hash, err = HashSecret(clientSecret)
	return
}

func AuthenticateServicePrincipal(ctx context.Context, st *store.Store, clientID, secret string) (Principal, error) {
	p, err := st.GetPrincipal(ctx, clientID)
	if err != nil || p.Kind != "service_principal" || p.Disabled {
		return Principal{}, ErrUnauthenticated
	}
	if !VerifySecret(p.SecretHash, secret) {
		return Principal{}, ErrUnauthenticated
	}
	if groups, err := st.EffectiveGroups(ctx, p.TenantUID, p.UID); err == nil {
		p.Groups = groups
	}
	return Principal{UID: p.UID, TenantUID: p.TenantUID, Kind: p.Kind, Email: p.Email, Name: p.Name, Groups: p.Groups}, nil
}

type Chain struct {
	OIDC   Authenticator
	Tokens *TokenService
}

func (c *Chain) Authenticate(ctx context.Context, r *http.Request) (Principal, error) {
	if c.OIDC != nil {
		if p, err := c.OIDC.Authenticate(ctx, r); err == nil {
			return p, nil
		}
	}
	if c.Tokens != nil {
		return c.Tokens.Authenticate(ctx, bearerToken(r))
	}
	return Principal{}, ErrUnauthenticated
}
