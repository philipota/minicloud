package registry

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type Access struct {
	Type    string   `json:"type"`
	Name    string   `json:"name"`
	Actions []string `json:"actions"`
}

type TokenClaims struct {
	jwt.RegisteredClaims
	Access []Access `json:"access,omitempty"`
}

type distributionClaims struct {
	Issuer    string           `json:"iss,omitempty"`
	Subject   string           `json:"sub,omitempty"`
	Audience  string           `json:"aud,omitempty"`
	ExpiresAt *jwt.NumericDate `json:"exp,omitempty"`
	NotBefore *jwt.NumericDate `json:"nbf,omitempty"`
	IssuedAt  *jwt.NumericDate `json:"iat,omitempty"`
	ID        string           `json:"jti,omitempty"`
	Access    []Access         `json:"access,omitempty"`
}

func (c distributionClaims) GetExpirationTime() (*jwt.NumericDate, error) { return c.ExpiresAt, nil }
func (c distributionClaims) GetIssuedAt() (*jwt.NumericDate, error)       { return c.IssuedAt, nil }
func (c distributionClaims) GetNotBefore() (*jwt.NumericDate, error)      { return c.NotBefore, nil }
func (c distributionClaims) GetIssuer() (string, error)                   { return c.Issuer, nil }
func (c distributionClaims) GetSubject() (string, error)                  { return c.Subject, nil }
func (c distributionClaims) GetAudience() (jwt.ClaimStrings, error) {
	return jwt.ClaimStrings{c.Audience}, nil
}
func (c distributionClaims) GetID() (string, error) { return c.ID, nil }

type TokenService struct {
	Signer *Signer
	Issuer string
	TTL    time.Duration
	Now    func() time.Time
}

func (s *TokenService) now() time.Time {
	if s != nil && s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *TokenService) Issue(subject, audience string, access []Access) (string, time.Time, error) {
	if s == nil || s.Signer == nil || s.Signer.Key == nil {
		return "", time.Time{}, errors.New("registry signer requis")
	}
	if strings.TrimSpace(subject) == "" || strings.TrimSpace(audience) == "" {
		return "", time.Time{}, errors.New("subject et audience requis")
	}
	ttl := s.TTL
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	now := s.now()
	exp := now.Add(ttl)
	// Distribution registry auth expects the OCI token audience as a single
	// JSON string ("aud":"service"), not a JWT ClaimStrings array.
	claims := distributionClaims{
		Issuer: s.Issuer, Subject: subject, Audience: audience,
		IssuedAt: jwt.NewNumericDate(now), NotBefore: jwt.NewNumericDate(now.Add(-5 * time.Second)),
		ExpiresAt: jwt.NewNumericDate(exp), ID: fmt.Sprintf("%d", now.UnixNano()),
		Access: access,
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
	tok.Header["kid"] = s.Signer.KeyID
	signed, err := tok.SignedString(s.Signer.Key)
	if err != nil {
		return "", time.Time{}, err
	}
	return signed, exp, nil
}

func VerifyToken(signer *Signer, raw, audience string, now time.Time) (*TokenClaims, error) {
	if signer == nil || signer.Key == nil {
		return nil, errors.New("registry signer requis")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	claims := &TokenClaims{}
	tok, err := jwt.ParseWithClaims(raw, claims, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodES256 {
			return nil, fmt.Errorf("algorithme JWT registry invalide: %v", t.Header["alg"])
		}
		return &signer.Key.PublicKey, nil
	}, jwt.WithAudience(audience), jwt.WithTimeFunc(func() time.Time { return now }))
	if err != nil || !tok.Valid {
		if err == nil {
			err = errors.New("jeton registry invalide")
		}
		return nil, err
	}
	return claims, nil
}

var registryActionRE = regexp.MustCompile(`^[a-z]+$`)

// ParseScope parses an OCI distribution scope such as
// "repository:tenant/project/app:pull,push".
func ParseScope(scope string) (Access, error) {
	scope = strings.TrimSpace(scope)
	parts := strings.Split(scope, ":")
	if len(parts) != 3 || parts[0] != "repository" {
		return Access{}, fmt.Errorf("scope OCI invalide: %q", scope)
	}
	name, err := url.PathUnescape(parts[1])
	if err != nil || strings.TrimSpace(name) == "" {
		return Access{}, fmt.Errorf("scope OCI invalide: %q", scope)
	}
	actions := []string{}
	seen := map[string]bool{}
	for _, action := range strings.Split(parts[2], ",") {
		action = strings.TrimSpace(action)
		if action == "" {
			continue
		}
		if action != "pull" && action != "push" {
			return Access{}, fmt.Errorf("action registry non supportée: %q", action)
		}
		if !registryActionRE.MatchString(action) || seen[action] {
			continue
		}
		seen[action] = true
		actions = append(actions, action)
	}
	if len(actions) == 0 {
		return Access{}, fmt.Errorf("aucune action dans le scope: %q", scope)
	}
	return Access{Type: "repository", Name: name, Actions: actions}, nil
}

// ValidateRepository enforces registry/<tenant>/<project>/<app> and returns
// the app segment.
func ValidateRepository(repo, tenant, project string) (string, error) {
	repo = strings.TrimSpace(repo)
	tenant = strings.TrimSpace(tenant)
	project = strings.TrimSpace(project)
	if repo == "" || tenant == "" || project == "" || strings.Contains(repo, "..") || strings.ContainsAny(repo, " \t\r\n\x00\\") {
		return "", fmt.Errorf("repository registry invalide: %q", repo)
	}
	parts := strings.Split(repo, "/")
	if len(parts) != 3 || parts[0] != tenant || parts[1] != project || parts[2] == "" {
		return "", fmt.Errorf("repository hors namespace %s/%s: %q", tenant, project, repo)
	}
	if strings.ContainsAny(parts[2], " :@") {
		return "", fmt.Errorf("nom d'application registry invalide: %q", parts[2])
	}
	return parts[2], nil
}
