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

func tokenTestNow() time.Time {
	return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
}

func sqlClaims(now time.Time) TokenClaims {
	return TokenClaims{
		Subject:   "subject-1",
		ClientID:  "client-1",
		ObjectID:  "object-1",
		TenantID:  "tenant-1",
		Kind:      TokenKindMSI,
		Audience:  []string{AudienceSQL},
		ExpiresAt: now.Add(time.Hour),
		NotBefore: now.Add(-time.Minute),
		IssuedAt:  now.Add(-time.Minute),
		TokenID:   "jti-1",
	}
}

func staticVerifier(claims TokenClaims, raw string) TokenVerifier {
	return TokenVerifierFunc(func(_ context.Context, token string) (TokenClaims, error) {
		if token != raw {
			return TokenClaims{}, errors.New("unexpected token " + token)
		}
		return claims, nil
	})
}

func TestSQLTokenGatewayAcceptsMSIAndSPN(t *testing.T) {
	ctx := context.Background()
	now := tokenTestNow()
	cases := []struct {
		name         string
		claims       TokenClaims
		raw          string
		request      SQLAuthRequest
		wantEngine   SQLEngine
		wantUsername string
	}{
		{
			name: "msi system assigned",
			claims: func() TokenClaims {
				c := sqlClaims(now)
				c.Kind = TokenKindMSI
				c.ObjectID = "msi-object-42"
				c.ClientID = ""
				c.Subject = "msi-object-42"
				c.Audience = []string{AudienceSQL}
				return c
			}(),
			raw:          "msi-token-value",
			request:      SQLAuthRequest{Token: "msi-token-value", Database: "appdb"},
			wantEngine:   SQLEnginePostgreSQL,
			wantUsername: "msi-object-42",
		},
		{
			name: "spn credential via password alias on mariadb",
			claims: func() TokenClaims {
				c := sqlClaims(now)
				c.Kind = TokenKindServicePrincipal
				c.ObjectID = "spn-object-7"
				c.ClientID = "spn-client-7"
				c.Subject = "spn-client-7"
				c.Audience = nil
				c.Scope = AudienceSQL + "/.default"
				return c
			}(),
			raw:          "spn-token-value",
			request:      SQLAuthRequest{Engine: SQLEngineMariaDB, Username: "ignored-login", Password: "spn-token-value"},
			wantEngine:   SQLEngineMariaDB,
			wantUsername: "spn-object-7",
		},
		{
			name: "spn scopes list and custom mapper",
			claims: func() TokenClaims {
				c := sqlClaims(now)
				c.Kind = TokenKindServicePrincipal
				c.ObjectID = ""
				c.ClientID = "spn-client-9"
				c.Subject = "spn-client-9"
				c.Audience = nil
				c.Scopes = []string{AudienceSQL + "/.default", AudienceVault + "/.default"}
				return c
			}(),
			raw: "spn-token-custom-map",
			request: SQLAuthRequest{
				Token: "spn-token-custom-map",
			},
			wantEngine:   SQLEnginePostgreSQL,
			wantUsername: "spn-client-9",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			verifier := staticVerifier(tc.claims, tc.raw)
			gateway, err := NewSQLTokenGateway(SQLTokenGatewayConfig{
				Verifier:           verifier,
				Now:                func() time.Time { return now },
				RequiredPermission: string(rbac.ActionResourcesAction),
			})
			if err != nil {
				t.Fatal(err)
			}
			cred, err := gateway.Authenticate(ctx, tc.request)
			if err != nil {
				t.Fatalf("Authenticate: %v", err)
			}
			if cred.Engine != tc.wantEngine {
				t.Fatalf("engine=%q want %q", cred.Engine, tc.wantEngine)
			}
			if cred.Username != tc.wantUsername {
				t.Fatalf("username=%q want %q", cred.Username, tc.wantUsername)
			}
			if tc.request.Database != "" && cred.Database != tc.request.Database {
				t.Fatalf("database=%q", cred.Database)
			}
			if cred.Password != tc.raw {
				t.Fatalf("password credential was not propagated")
			}
			if !cred.ExpiresAt.Equal(tc.claims.ExpiresAt) {
				t.Fatalf("expiresAt=%v want %v", cred.ExpiresAt, tc.claims.ExpiresAt)
			}
			if cred.Principal.Kind == "" || cred.Principal.PrincipalID == "" {
				t.Fatalf("missing principal: %+v", cred.Principal)
			}
			if tc.name == "spn scopes list and custom mapper" {
				// Same principal through ConvertCredential yields the same username.
				converted, err := gateway.ConvertCredential(ctx, "requested", tc.raw)
				if err != nil {
					t.Fatalf("ConvertCredential: %v", err)
				}
				if converted.Username != cred.Username || converted.Engine != SQLEnginePostgreSQL {
					t.Fatalf("ConvertCredential=%+v", converted)
				}
			}
		})
	}
}

func TestSQLTokenGatewayCustomMapperAndEngineConversion(t *testing.T) {
	ctx := context.Background()
	now := tokenTestNow()
	claims := sqlClaims(now)
	claims.Kind = TokenKindServicePrincipal
	claims.ObjectID = "principal-abc"
	const raw = "custom-mapper-token"
	gateway, err := NewSQLTokenGateway(SQLTokenGatewayConfig{
		Verifier: staticVerifier(claims, raw),
		Now:      func() time.Time { return now },
		MapUsername: func(identity TokenIdentity) (string, error) {
			if identity.Kind != TokenKindServicePrincipal || identity.PrincipalID != "principal-abc" {
				return "", errors.New("unexpected identity")
			}
			return "db_user_custom", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cred, err := gateway.ConvertCredentialForEngine(ctx, "whatever", raw, SQLEngineMariaDB)
	if err != nil {
		t.Fatalf("ConvertCredentialForEngine: %v", err)
	}
	if cred.Username != "db_user_custom" || cred.Engine != SQLEngineMariaDB || cred.Password != raw {
		t.Fatalf("credential=%+v", cred)
	}

	// Mapping failures are sanitized and never leak the token.
	leaky, err := NewSQLTokenGateway(SQLTokenGatewayConfig{
		Verifier: staticVerifier(claims, raw),
		Now:      func() time.Time { return now },
		MapUsername: func(TokenIdentity) (string, error) {
			return "", errors.New("mapper saw " + raw)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := leaky.Authenticate(ctx, SQLAuthRequest{Token: raw}); !errors.Is(err, ErrTokenPrincipal) {
		t.Fatalf("mapper error=%v want ErrTokenPrincipal", err)
	} else if strings.Contains(err.Error(), raw) {
		t.Fatalf("mapper error leaked token: %v", err)
	}
}

func TestSQLTokenGatewayRejectsInvalidTokens(t *testing.T) {
	ctx := context.Background()
	now := tokenTestNow()
	validClaims := sqlClaims(now)
	const raw = "valid-sql-token-value"

	build := func(t *testing.T, verifier TokenVerifier, mutate func(*SQLTokenGatewayConfig)) *SQLTokenGateway {
		t.Helper()
		cfg := SQLTokenGatewayConfig{
			Verifier: verifier,
			Now:      func() time.Time { return now },
		}
		if mutate != nil {
			mutate(&cfg)
		}
		gw, err := NewSQLTokenGateway(cfg)
		if err != nil {
			t.Fatalf("NewSQLTokenGateway: %v", err)
		}
		return gw
	}

	t.Run("missing token", func(t *testing.T) {
		gw := build(t, staticVerifier(validClaims, raw), nil)
		if _, err := gw.Authenticate(ctx, SQLAuthRequest{}); !errors.Is(err, ErrTokenMissing) {
			t.Fatalf("err=%v want ErrTokenMissing", err)
		}
		if _, err := gw.Authenticate(ctx, SQLAuthRequest{Token: "  "}); !errors.Is(err, ErrTokenMissing) {
			t.Fatalf("blank err=%v want ErrTokenMissing", err)
		}
	})
	t.Run("malformed raw token", func(t *testing.T) {
		gw := build(t, TokenVerifierFunc(func(context.Context, string) (TokenClaims, error) {
			t.Fatalf("verifier must not be called for malformed tokens")
			return TokenClaims{}, nil
		}), nil)
		if _, err := gw.Authenticate(ctx, SQLAuthRequest{Token: "bad token with spaces"}); !errors.Is(err, ErrTokenInvalid) {
			t.Fatalf("err=%v want ErrTokenInvalid", err)
		}
	})
	t.Run("expired", func(t *testing.T) {
		claims := validClaims
		claims.ExpiresAt = now.Add(-time.Second)
		gw := build(t, staticVerifier(claims, raw), nil)
		if _, err := gw.Authenticate(ctx, SQLAuthRequest{Token: raw}); !errors.Is(err, ErrTokenExpired) {
			t.Fatalf("err=%v want ErrTokenExpired", err)
		}
	})
	t.Run("expires exactly now", func(t *testing.T) {
		claims := validClaims
		claims.ExpiresAt = now
		gw := build(t, staticVerifier(claims, raw), nil)
		if _, err := gw.Authenticate(ctx, SQLAuthRequest{Token: raw}); !errors.Is(err, ErrTokenExpired) {
			t.Fatalf("err=%v want ErrTokenExpired", err)
		}
	})
	t.Run("clock skew allows recently expired", func(t *testing.T) {
		claims := validClaims
		claims.ExpiresAt = now.Add(-10 * time.Second)
		gw := build(t, staticVerifier(claims, raw), func(cfg *SQLTokenGatewayConfig) {
			cfg.ClockSkew = 30 * time.Second
		})
		if _, err := gw.Authenticate(ctx, SQLAuthRequest{Token: raw}); err != nil {
			t.Fatalf("clock skew should accept token: %v", err)
		}
	})
	t.Run("not yet valid", func(t *testing.T) {
		claims := validClaims
		claims.NotBefore = now.Add(time.Minute)
		gw := build(t, staticVerifier(claims, raw), nil)
		if _, err := gw.Authenticate(ctx, SQLAuthRequest{Token: raw}); !errors.Is(err, ErrTokenNotYetValid) {
			t.Fatalf("err=%v want ErrTokenNotYetValid", err)
		}
	})
	t.Run("wrong audience", func(t *testing.T) {
		claims := validClaims
		claims.Audience = []string{AudienceVault + "/.default"}
		claims.Scope = ""
		gw := build(t, staticVerifier(claims, raw), nil)
		_, err := gw.Authenticate(ctx, SQLAuthRequest{Token: raw})
		if !errors.Is(err, ErrTokenAudience) {
			t.Fatalf("err=%v want ErrTokenAudience", err)
		}
		if strings.Contains(err.Error(), raw) {
			t.Fatalf("error leaked token: %v", err)
		}
	})
	t.Run("invalid scope", func(t *testing.T) {
		claims := validClaims
		claims.Audience = []string{"http://ossrdbms-aad.database.windows.net/.default"}
		gw := build(t, staticVerifier(claims, raw), nil)
		_, err := gw.Authenticate(ctx, SQLAuthRequest{Token: raw})
		if !errors.Is(err, ErrTokenScope) {
			t.Fatalf("err=%v want ErrTokenScope", err)
		}
	})
	t.Run("no audience or scope", func(t *testing.T) {
		claims := validClaims
		claims.Audience = nil
		claims.Scope = ""
		claims.Scopes = nil
		gw := build(t, staticVerifier(claims, raw), nil)
		if _, err := gw.Authenticate(ctx, SQLAuthRequest{Token: raw}); !errors.Is(err, ErrTokenAudience) {
			t.Fatalf("err=%v want ErrTokenAudience", err)
		}
	})
	t.Run("scope permission denied", func(t *testing.T) {
		gw := build(t, staticVerifier(validClaims, raw), func(cfg *SQLTokenGatewayConfig) {
			cfg.RequiredPermission = string(rbac.ActionVaultRead)
		})
		if _, err := gw.Authenticate(ctx, SQLAuthRequest{Token: raw}); !errors.Is(err, ErrTokenScope) {
			t.Fatalf("err=%v want ErrTokenScope", err)
		}
	})
	t.Run("verifier error sanitized", func(t *testing.T) {
		verifier := TokenVerifierFunc(func(_ context.Context, token string) (TokenClaims, error) {
			return TokenClaims{}, errors.New("signature failed for " + token)
		})
		gw := build(t, verifier, nil)
		_, err := gw.Authenticate(ctx, SQLAuthRequest{Token: raw})
		if !errors.Is(err, ErrTokenInvalid) {
			t.Fatalf("err=%v want ErrTokenInvalid", err)
		}
		if strings.Contains(err.Error(), raw) || strings.Contains(err.Error(), "signature failed") {
			t.Fatalf("error leaked verifier detail: %v", err)
		}
	})
	t.Run("disabled principal", func(t *testing.T) {
		claims := validClaims
		claims.Disabled = true
		gw := build(t, staticVerifier(claims, raw), nil)
		if _, err := gw.Authenticate(ctx, SQLAuthRequest{Token: raw}); !errors.Is(err, ErrTokenPrincipal) {
			t.Fatalf("err=%v want ErrTokenPrincipal", err)
		}
	})
	t.Run("unknown kind", func(t *testing.T) {
		claims := validClaims
		claims.Kind = "user"
		gw := build(t, staticVerifier(claims, raw), nil)
		if _, err := gw.Authenticate(ctx, SQLAuthRequest{Token: raw}); !errors.Is(err, ErrTokenKind) {
			t.Fatalf("err=%v want ErrTokenKind", err)
		}
	})
	t.Run("missing principal id", func(t *testing.T) {
		claims := validClaims
		claims.Subject, claims.ClientID, claims.ObjectID = "", "", ""
		gw := build(t, staticVerifier(claims, raw), nil)
		if _, err := gw.Authenticate(ctx, SQLAuthRequest{Token: raw}); !errors.Is(err, ErrTokenPrincipal) {
			t.Fatalf("err=%v want ErrTokenPrincipal", err)
		}
	})
	t.Run("missing expiry", func(t *testing.T) {
		claims := validClaims
		claims.ExpiresAt = time.Time{}
		gw := build(t, staticVerifier(claims, raw), nil)
		if _, err := gw.Authenticate(ctx, SQLAuthRequest{Token: raw}); !errors.Is(err, ErrTokenInvalid) {
			t.Fatalf("err=%v want ErrTokenInvalid", err)
		}
	})
	t.Run("unsupported request engine", func(t *testing.T) {
		gw := build(t, staticVerifier(validClaims, raw), nil)
		if _, err := gw.Authenticate(ctx, SQLAuthRequest{Engine: "mysql", Token: raw}); !errors.Is(err, ErrSQLUnsupportedEngine) {
			t.Fatalf("err=%v want ErrSQLUnsupportedEngine", err)
		}
	})
	t.Run("nil verifier and bad default engine", func(t *testing.T) {
		if _, err := NewSQLTokenGateway(SQLTokenGatewayConfig{}); !errors.Is(err, ErrTokenVerifierMissing) {
			t.Fatalf("nil verifier err=%v", err)
		}
		if _, err := NewSQLTokenGateway(SQLTokenGatewayConfig{
			Verifier:      staticVerifier(validClaims, raw),
			DefaultEngine: "oracle",
		}); !errors.Is(err, ErrSQLUnsupportedEngine) {
			t.Fatalf("bad engine err=%v", err)
		}
	})
}

func TestSQLCredentialRedaction(t *testing.T) {
	ctx := context.Background()
	now := tokenTestNow()
	claims := sqlClaims(now)
	const raw = "super-secret-sql-token"
	gateway, err := NewSQLTokenGateway(SQLTokenGatewayConfig{
		Verifier: staticVerifier(claims, raw),
		Now:      func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	cred, err := gateway.Authenticate(ctx, SQLAuthRequest{Token: raw})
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
