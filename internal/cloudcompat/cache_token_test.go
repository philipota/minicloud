package cloudcompat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/rbac"
)

func cacheClaims(now time.Time) TokenClaims {
	return TokenClaims{
		Subject:   "cache-subject",
		ClientID:  "cache-client",
		ObjectID:  "cache-object",
		TenantID:  "tenant-1",
		Kind:      TokenKindMSI,
		Audience:  []string{AudienceCache + "/.default"},
		ExpiresAt: now.Add(time.Hour),
		NotBefore: now.Add(-time.Minute),
		IssuedAt:  now.Add(-time.Minute),
		TokenID:   "cache-jti",
	}
}

func TestCacheTokenGatewayAcceptsMSIAndSPN(t *testing.T) {
	ctx := context.Background()
	now := tokenTestNow()
	cases := []struct {
		name         string
		claims       TokenClaims
		raw          string
		request      CacheAuthRequest
		wantUsername string
		wantEngine   CacheEngine
	}{
		{
			name: "msi with audience only",
			claims: func() TokenClaims {
				c := cacheClaims(now)
				c.Kind = TokenKindMSI
				c.ObjectID = "msi-cache-object"
				c.Audience = []string{AudienceCache}
				return c
			}(),
			raw:          "cache-msi-token",
			request:      CacheAuthRequest{Password: "cache-msi-token"},
			wantUsername: "msi-cache-object",
			wantEngine:   CacheEngineValkey,
		},
		{
			name: "spn with scope and explicit username",
			claims: func() TokenClaims {
				c := cacheClaims(now)
				c.Kind = TokenKindServicePrincipal
				c.ObjectID = "spn-cache-object"
				c.ClientID = "spn-cache-client"
				c.Audience = nil
				c.Scope = AudienceCache + "/.default"
				return c
			}(),
			raw: "cache-spn-token",
			request: CacheAuthRequest{
				Username: "spn-cache-object",
				Token:    "cache-spn-token",
			},
			wantUsername: "spn-cache-object",
			wantEngine:   CacheEngineValkey,
		},
		{
			name: "spn scopes list with client id username and custom role",
			claims: func() TokenClaims {
				c := cacheClaims(now)
				c.Kind = TokenKindServicePrincipal
				c.ObjectID = ""
				c.ClientID = "spn-client-only"
				c.Subject = "spn-client-only"
				c.Audience = nil
				c.Scopes = []string{AudienceCache + "/.default"}
				return c
			}(),
			raw: "cache-spn-token-2",
			request: CacheAuthRequest{
				Username: "SPN-CLIENT-ONLY",
				Password: "cache-spn-token-2",
			},
			wantUsername: "spn-client-only",
			wantEngine:   CacheEngineValkey,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gateway, err := NewCacheTokenGateway(CacheTokenGatewayConfig{
				Verifier:           staticVerifier(tc.claims, tc.raw),
				Now:                func() time.Time { return now },
				DefaultRole:        "cache-reader",
				RequiredPermission: string(rbac.ActionResourcesRead),
			})
			if err != nil {
				t.Fatal(err)
			}
			cred, err := gateway.Authenticate(ctx, tc.request)
			if err != nil {
				t.Fatalf("Authenticate: %v", err)
			}
			if cred.Engine != tc.wantEngine || cred.Username != tc.wantUsername {
				t.Fatalf("credential=%+v", cred)
			}
			if cred.Role != "cache-reader" {
				t.Fatalf("role=%q", cred.Role)
			}
			if cred.Password != tc.raw {
				t.Fatalf("token password not propagated")
			}
			if !cred.ExpiresAt.Equal(tc.claims.ExpiresAt) {
				t.Fatalf("expiresAt=%v want %v", cred.ExpiresAt, tc.claims.ExpiresAt)
			}
			if cred.Principal.Kind == "" || cred.Principal.PrincipalID == "" {
				t.Fatalf("missing principal: %+v", cred.Principal)
			}
		})
	}
}

func TestCacheTokenGatewayConversionAndEngines(t *testing.T) {
	ctx := context.Background()
	now := tokenTestNow()
	claims := cacheClaims(now)
	claims.Kind = TokenKindServicePrincipal
	claims.ObjectID = "principal-cache"
	const raw = "cache-conversion-token"
	gateway, err := NewCacheTokenGateway(CacheTokenGatewayConfig{
		Verifier: staticVerifier(claims, raw),
		Now:      func() time.Time { return now },
		MapUsername: func(identity TokenIdentity) (string, error) {
			if identity.PrincipalID != "principal-cache" {
				return "", errors.New("unexpected principal")
			}
			return "valkey_user", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cred, err := gateway.ConvertCredential(ctx, "valkey_user", raw)
	if err != nil {
		t.Fatalf("ConvertCredential: %v", err)
	}
	if cred.Username != "valkey_user" || cred.Role != CacheRoleDefault || cred.Password != raw {
		t.Fatalf("credential=%+v", cred)
	}
	if _, err := gateway.ConvertCredential(ctx, "someone-else", raw); !errors.Is(err, ErrTokenPrincipal) {
		t.Fatalf("username mismatch err=%v want ErrTokenPrincipal", err)
	}

	// Memcached token auth is refused unless explicitly enabled.
	if _, err := gateway.Authenticate(ctx, CacheAuthRequest{Engine: CacheEngineMemcached, Password: raw}); !errors.Is(err, ErrCacheEngineUnsupported) {
		t.Fatalf("memcached err=%v want ErrCacheEngineUnsupported", err)
	}
	memcachedGateway, err := NewCacheTokenGateway(CacheTokenGatewayConfig{
		Verifier:       staticVerifier(claims, raw),
		Now:            func() time.Time { return now },
		AllowMemcached: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	cred, err = memcachedGateway.Authenticate(ctx, CacheAuthRequest{Engine: CacheEngineMemcached, Password: raw})
	if err != nil {
		t.Fatalf("memcached allowed: %v", err)
	}
	if cred.Engine != CacheEngineMemcached {
		t.Fatalf("engine=%q", cred.Engine)
	}

	// Custom audiences are accepted while other audiences are refused.
	customAudience := "https://cache.example.test"
	customClaims := cacheClaims(now)
	customClaims.Audience = []string{customAudience}
	customGateway, err := NewCacheTokenGateway(CacheTokenGatewayConfig{
		Verifier:  staticVerifier(customClaims, raw),
		Now:       func() time.Time { return now },
		Audiences: []string{customAudience},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := customGateway.Authenticate(ctx, CacheAuthRequest{Password: raw}); err != nil {
		t.Fatalf("custom audience: %v", err)
	}
	if _, err := customGateway.Authenticate(ctx, CacheAuthRequest{Engine: CacheEngineValkey, Password: raw}); err != nil {
		t.Fatalf("custom audience valkey: %v", err)
	}
	defaultGateway, err := NewCacheTokenGateway(CacheTokenGatewayConfig{
		Verifier: staticVerifier(customClaims, raw),
		Now:      func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := defaultGateway.Authenticate(ctx, CacheAuthRequest{Password: raw}); !errors.Is(err, ErrTokenAudience) {
		t.Fatalf("unconfigured audience err=%v want ErrTokenAudience", err)
	}
	if _, err := NewCacheTokenGateway(CacheTokenGatewayConfig{
		Verifier:  staticVerifier(customClaims, raw),
		Audiences: []string{"http://insecure.example.test"},
	}); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("invalid configured audience err=%v want ErrInvalidScope", err)
	}
}

func TestCacheTokenGatewayRejectsInvalidTokens(t *testing.T) {
	ctx := context.Background()
	now := tokenTestNow()
	validClaims := cacheClaims(now)
	const raw = "valid-cache-token-value"

	build := func(t *testing.T, verifier TokenVerifier, mutate func(*CacheTokenGatewayConfig)) *CacheTokenGateway {
		t.Helper()
		cfg := CacheTokenGatewayConfig{
			Verifier: verifier,
			Now:      func() time.Time { return now },
		}
		if mutate != nil {
			mutate(&cfg)
		}
		gw, err := NewCacheTokenGateway(cfg)
		if err != nil {
			t.Fatalf("NewCacheTokenGateway: %v", err)
		}
		return gw
	}

	t.Run("missing token", func(t *testing.T) {
		gw := build(t, staticVerifier(validClaims, raw), nil)
		if _, err := gw.Authenticate(ctx, CacheAuthRequest{}); !errors.Is(err, ErrTokenMissing) {
			t.Fatalf("err=%v want ErrTokenMissing", err)
		}
	})
	t.Run("expired", func(t *testing.T) {
		claims := validClaims
		claims.ExpiresAt = now.Add(-time.Second)
		gw := build(t, staticVerifier(claims, raw), nil)
		if _, err := gw.Authenticate(ctx, CacheAuthRequest{Password: raw}); !errors.Is(err, ErrTokenExpired) {
			t.Fatalf("err=%v want ErrTokenExpired", err)
		}
	})
	t.Run("not yet valid", func(t *testing.T) {
		claims := validClaims
		claims.NotBefore = now.Add(time.Minute)
		gw := build(t, staticVerifier(claims, raw), nil)
		if _, err := gw.Authenticate(ctx, CacheAuthRequest{Password: raw}); !errors.Is(err, ErrTokenNotYetValid) {
			t.Fatalf("err=%v want ErrTokenNotYetValid", err)
		}
	})
	t.Run("wrong audience service", func(t *testing.T) {
		claims := validClaims
		claims.Audience = []string{AudienceSQL + "/.default"}
		claims.Scope = ""
		gw := build(t, staticVerifier(claims, raw), nil)
		_, err := gw.Authenticate(ctx, CacheAuthRequest{Password: raw})
		if !errors.Is(err, ErrTokenAudience) {
			t.Fatalf("err=%v want ErrTokenAudience", err)
		}
		if strings.Contains(err.Error(), raw) {
			t.Fatalf("error leaked token: %v", err)
		}
	})
	t.Run("scope permission denied", func(t *testing.T) {
		gw := build(t, staticVerifier(validClaims, raw), func(cfg *CacheTokenGatewayConfig) {
			cfg.RequiredPermission = string(rbac.ActionVaultRead)
		})
		if _, err := gw.Authenticate(ctx, CacheAuthRequest{Password: raw}); !errors.Is(err, ErrTokenScope) {
			t.Fatalf("err=%v want ErrTokenScope", err)
		}
	})
	t.Run("verifier error sanitized", func(t *testing.T) {
		verifier := TokenVerifierFunc(func(_ context.Context, token string) (TokenClaims, error) {
			return TokenClaims{}, errors.New("bad signature " + token)
		})
		gw := build(t, verifier, nil)
		_, err := gw.Authenticate(ctx, CacheAuthRequest{Password: raw})
		if !errors.Is(err, ErrTokenInvalid) {
			t.Fatalf("err=%v want ErrTokenInvalid", err)
		}
		if strings.Contains(err.Error(), raw) || strings.Contains(err.Error(), "bad signature") {
			t.Fatalf("error leaked verifier detail: %v", err)
		}
	})
	t.Run("disabled principal", func(t *testing.T) {
		claims := validClaims
		claims.Disabled = true
		gw := build(t, staticVerifier(claims, raw), nil)
		if _, err := gw.Authenticate(ctx, CacheAuthRequest{Password: raw}); !errors.Is(err, ErrTokenPrincipal) {
			t.Fatalf("err=%v want ErrTokenPrincipal", err)
		}
	})
	t.Run("unknown kind", func(t *testing.T) {
		claims := validClaims
		claims.Kind = "user"
		gw := build(t, staticVerifier(claims, raw), nil)
		if _, err := gw.Authenticate(ctx, CacheAuthRequest{Password: raw}); !errors.Is(err, ErrTokenKind) {
			t.Fatalf("err=%v want ErrTokenKind", err)
		}
	})
	t.Run("presented username mismatch", func(t *testing.T) {
		gw := build(t, staticVerifier(validClaims, raw), nil)
		if _, err := gw.Authenticate(ctx, CacheAuthRequest{Username: "other-user", Password: raw}); !errors.Is(err, ErrTokenPrincipal) {
			t.Fatalf("err=%v want ErrTokenPrincipal", err)
		}
	})
	t.Run("nil verifier and invalid default engine", func(t *testing.T) {
		if _, err := NewCacheTokenGateway(CacheTokenGatewayConfig{}); !errors.Is(err, ErrTokenVerifierMissing) {
			t.Fatalf("nil verifier err=%v", err)
		}
		if _, err := NewCacheTokenGateway(CacheTokenGatewayConfig{
			Verifier:      staticVerifier(validClaims, raw),
			DefaultEngine: "redis",
		}); !errors.Is(err, ErrCacheEngineUnsupported) {
			t.Fatalf("bad engine err=%v", err)
		}
	})
}

func TestCacheCredentialRedaction(t *testing.T) {
	ctx := context.Background()
	now := tokenTestNow()
	claims := cacheClaims(now)
	const raw = "super-secret-cache-token"
	gateway, err := NewCacheTokenGateway(CacheTokenGatewayConfig{
		Verifier: staticVerifier(claims, raw),
		Now:      func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	cred, err := gateway.Authenticate(ctx, CacheAuthRequest{Password: raw})
	if err != nil {
		t.Fatal(err)
	}
	for _, rendered := range []string{
		fmt.Sprint(cred),
		fmt.Sprintf("%+v", cred),
		fmt.Sprintf("%#v", cred),
	} {
		if strings.Contains(rendered, raw) {
			t.Fatalf("credential formatting leaked token: %s", rendered)
		}
		if !strings.Contains(rendered, "<redacted>") {
			t.Fatalf("credential formatting missing redaction marker: %s", rendered)
		}
	}
	encoded, err := json.Marshal(cred)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), raw) || strings.Contains(string(encoded), `"password"`) {
		t.Fatalf("credential JSON leaked token: %s", encoded)
	}
}
