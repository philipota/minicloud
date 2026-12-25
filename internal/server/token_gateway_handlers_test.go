package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/domain"
)

func seedTokenPrincipal(t *testing.T, e *testEnv, uid, kind string) {
	t.Helper()
	ctx := context.Background()
	if _, err := e.st.GetPrincipal(ctx, uid); err != nil {
		if err := e.st.CreateServicePrincipal(ctx, domain.Principal{UID: uid, Kind: kind, TenantUID: e.ten.UID, Name: uid}); err != nil {
			t.Fatal(err)
		}
	}
	ra, _ := domain.NewUID()
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: ra, PrincipalUID: uid, Role: "owner", ScopeType: string(domain.ScopeTenant), ScopeUID: e.ten.UID, TenantUID: e.ten.UID}); err != nil {
		t.Fatal(err)
	}
}

func tokenRequest(t *testing.T, baseURL, token string, payload any, extraHeaders map[string]string) (int, []byte, http.Header) {
	t.Helper()
	var rdr io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(http.MethodPost, baseURL+"/token", rdr)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, raw, res.Header
}

func decodeCloudTokenError(t *testing.T, raw []byte) cloudcompat.ErrorResponse {
	t.Helper()
	var out cloudcompat.ErrorResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode Cloud error %q: %v", string(raw), err)
	}
	return out
}

func TestSQLTokenGatewayMSISPNAndRefusals(t *testing.T) {
	e := newEnv(t)
	seedTokenPrincipal(t, e, "msi-object-42", "managed_identity")
	seedTokenPrincipal(t, e, "spn-object-7", "service_principal")
	now := time.Now().UTC()
	const (
		msiToken   = "sql-msi-token-sensitive"
		spnToken   = "sql-spn-token-sensitive"
		wrongToken = "sql-storage-token-sensitive"
		expired    = "sql-expired-token-sensitive"
		disabled   = "sql-disabled-token-sensitive"
		unknown    = "sql-unknown-token-sensitive"
	)
	verifier := cloudcompat.TokenVerifierFunc(func(_ context.Context, raw string) (cloudcompat.TokenClaims, error) {
		switch raw {
		case msiToken:
			return cloudcompat.TokenClaims{
				Subject: "msi-sub", ObjectID: "msi-object-42", TenantID: e.ten.UID,
				Kind: cloudcompat.TokenKindMSI, Audience: []string{cloudcompat.AudienceSQL},
				ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
			}, nil
		case spnToken:
			return cloudcompat.TokenClaims{
				Subject: "spn-sub", ObjectID: "spn-object-7", ClientID: "spn-client-7", TenantID: e.ten.UID,
				Kind: cloudcompat.TokenKindServicePrincipal, Scope: cloudcompat.AudienceSQL + "/.default",
				ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
			}, nil
		case wrongToken:
			return cloudcompat.TokenClaims{
				Subject: "storage-sub", ObjectID: "storage-object", TenantID: e.ten.UID,
				Kind: cloudcompat.TokenKindMSI, Audience: []string{cloudcompat.AudienceStorage + "/.default"},
				ExpiresAt: now.Add(time.Hour),
			}, nil
		case expired:
			return cloudcompat.TokenClaims{
				Subject: "expired-sub", ObjectID: "expired-object", TenantID: e.ten.UID,
				Kind: cloudcompat.TokenKindMSI, Audience: []string{cloudcompat.AudienceSQL},
				ExpiresAt: now.Add(-time.Minute),
			}, nil
		case disabled:
			return cloudcompat.TokenClaims{
				Subject: "disabled-sub", ObjectID: "disabled-object", TenantID: e.ten.UID,
				Kind: cloudcompat.TokenKindServicePrincipal, Scope: cloudcompat.AudienceSQL + "/.default",
				ExpiresAt: now.Add(time.Hour), Disabled: true,
			}, nil
		default:
			return cloudcompat.TokenClaims{}, errors.New("verifier diagnostic " + raw)
		}
	})
	e.srv.SetCloudTokenVerifier(verifier)
	ts := httptest.NewServer(e.srv.SQLTokenHandler())
	t.Cleanup(ts.Close)

	// MSI token authenticates and returns a redacted SQL credential.
	st, raw, hdr := tokenRequest(t, ts.URL, msiToken, map[string]any{"token": msiToken, "database": "appdb"}, nil)
	if st != http.StatusOK {
		t.Fatalf("sql msi=%d body=%s", st, raw)
	}
	if strings.Contains(string(raw), msiToken) || strings.Contains(string(raw), `"password"`) {
		t.Fatalf("sql response leaked token/password: %s", raw)
	}
	if hdr.Get("x-ms-request-id") == "" {
		t.Fatalf("missing x-ms-request-id: %v", hdr)
	}
	var cred cloudcompat.SQLCredential
	if err := json.Unmarshal(raw, &cred); err != nil {
		t.Fatal(err)
	}
	if cred.Engine != cloudcompat.SQLEnginePostgreSQL || cred.Username != "msi-object-42" || cred.Database != "appdb" || cred.Principal.Kind != cloudcompat.TokenKindMSI {
		t.Fatalf("sql msi credential=%+v body=%s", cred, raw)
	}

	// SPN token via password field and explicit MariaDB engine.
	st, raw, _ = tokenRequest(t, ts.URL, "", map[string]any{"password": spnToken, "engine": "mariadb"}, nil)
	if st != http.StatusOK || strings.Contains(string(raw), spnToken) {
		t.Fatalf("sql spn=%d body=%s", st, raw)
	}
	cred = cloudcompat.SQLCredential{}
	if err := json.Unmarshal(raw, &cred); err != nil {
		t.Fatal(err)
	}
	if cred.Engine != cloudcompat.SQLEngineMariaDB || cred.Username != "spn-object-7" || cred.Principal.Kind != cloudcompat.TokenKindServicePrincipal {
		t.Fatalf("sql spn credential=%+v body=%s", cred, raw)
	}

	// Bearer header is accepted as a token source when body has no token.
	st, raw, _ = tokenRequest(t, ts.URL, msiToken, map[string]any{"engine": "postgresql"}, nil)
	if st != http.StatusOK || strings.Contains(string(raw), msiToken) {
		t.Fatalf("sql bearer=%d body=%s", st, raw)
	}

	refusals := []struct {
		name       string
		payload    map[string]any
		wantStatus int
		wantCode   string
	}{
		{"missing", map[string]any{}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"wrong audience", map[string]any{"token": wrongToken}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"expired", map[string]any{"token": expired}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"disabled", map[string]any{"token": disabled}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"unknown verifier error", map[string]any{"token": unknown}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"scope permission denied", map[string]any{"token": msiToken, "permission": "resources/delete"}, http.StatusForbidden, "AuthorizationFailed"},
		{"unsupported engine", map[string]any{"token": msiToken, "engine": "mysql"}, http.StatusBadRequest, "InvalidRequest"},
	}
	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			st, raw, hdr := tokenRequest(t, ts.URL, "", tc.payload, nil)
			if st != tc.wantStatus {
				t.Fatalf("status=%d want=%d body=%s", st, tc.wantStatus, raw)
			}
			if hdr.Get("x-ms-request-id") == "" {
				t.Fatalf("missing x-ms-request-id: %v", hdr)
			}
			for _, secret := range []string{msiToken, spnToken, wrongToken, expired, disabled, unknown, "verifier diagnostic"} {
				if strings.Contains(string(raw), secret) {
					t.Fatalf("error leaked %q: %s", secret, raw)
				}
			}
			env := decodeCloudTokenError(t, raw)
			if env.Error.Code != tc.wantCode || env.Error.RequestID == "" || env.Error.InnerError == nil {
				t.Fatalf("cloud error=%+v body=%s", env, raw)
			}
		})
	}

	// Audit events never contain tokens or diagnostic material.
	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 500)
	if err != nil {
		t.Fatal(err)
	}
	auditJSON := mustJSON(events)
	for _, secret := range []string{msiToken, spnToken, wrongToken, expired, disabled, unknown, "verifier diagnostic"} {
		if strings.Contains(auditJSON, secret) {
			t.Fatalf("audit leaked %q: %s", secret, auditJSON)
		}
	}
	seen := map[string]bool{}
	for _, ev := range events {
		seen[ev.Action] = true
	}
	if !seen["sql.token.authenticate"] {
		t.Fatalf("missing sql token audit event in %v", seen)
	}
}

func TestCacheTokenGatewayMSISPNAndRefusals(t *testing.T) {
	e := newEnv(t)
	seedTokenPrincipal(t, e, "cache-msi-1", "managed_identity")
	seedTokenPrincipal(t, e, "cache-spn-2", "service_principal")
	now := time.Now().UTC()
	const (
		msiToken      = "cache-msi-token-sensitive"
		spnToken      = "cache-spn-token-sensitive"
		sqlScopeToken = "cache-sql-scope-sensitive"
		expired       = "cache-expired-sensitive"
		unknown       = "cache-unknown-sensitive"
	)
	verifier := cloudcompat.TokenVerifierFunc(func(_ context.Context, raw string) (cloudcompat.TokenClaims, error) {
		switch raw {
		case msiToken:
			return cloudcompat.TokenClaims{
				Subject: "cache-msi-sub", ObjectID: "cache-msi-1", TenantID: e.ten.UID,
				Kind: cloudcompat.TokenKindMSI, Audience: []string{cloudcompat.AudienceCache},
				ExpiresAt: now.Add(time.Hour),
			}, nil
		case spnToken:
			return cloudcompat.TokenClaims{
				Subject: "cache-spn-sub", ObjectID: "cache-spn-2", ClientID: "cache-spn-client", TenantID: e.ten.UID,
				Kind: cloudcompat.TokenKindServicePrincipal, Scope: cloudcompat.AudienceCache + "/.default",
				ExpiresAt: now.Add(time.Hour),
			}, nil
		case sqlScopeToken:
			return cloudcompat.TokenClaims{
				Subject: "sql-sub", ObjectID: "sql-object", TenantID: e.ten.UID,
				Kind: cloudcompat.TokenKindMSI, Audience: []string{cloudcompat.AudienceSQL},
				ExpiresAt: now.Add(time.Hour),
			}, nil
		case expired:
			return cloudcompat.TokenClaims{
				Subject: "expired-sub", ObjectID: "expired-object", TenantID: e.ten.UID,
				Kind: cloudcompat.TokenKindMSI, Audience: []string{cloudcompat.AudienceCache},
				ExpiresAt: now.Add(-time.Minute),
			}, nil
		default:
			return cloudcompat.TokenClaims{}, errors.New("verifier diagnostic " + raw)
		}
	})
	e.srv.SetCloudTokenVerifier(verifier)
	ts := httptest.NewServer(e.srv.CacheTokenHandler())
	t.Cleanup(ts.Close)

	// MSI token authenticates to Valkey credential.
	st, raw, hdr := tokenRequest(t, ts.URL, "", map[string]any{"password": msiToken}, nil)
	if st != http.StatusOK || strings.Contains(string(raw), msiToken) || strings.Contains(string(raw), `"password"`) {
		t.Fatalf("cache msi=%d body=%s", st, raw)
	}
	if hdr.Get("x-ms-request-id") == "" {
		t.Fatalf("missing x-ms-request-id: %v", hdr)
	}
	var cred cloudcompat.CacheCredential
	if err := json.Unmarshal(raw, &cred); err != nil {
		t.Fatal(err)
	}
	if cred.Engine != cloudcompat.CacheEngineValkey || cred.Username != "cache-msi-1" || cred.Role != cloudcompat.CacheRoleDefault || cred.Principal.Kind != cloudcompat.TokenKindMSI {
		t.Fatalf("cache msi credential=%+v body=%s", cred, raw)
	}

	// SPN token with matching ACL username.
	st, raw, _ = tokenRequest(t, ts.URL, spnToken, map[string]any{"username": "CACHE-SPN-2", "token": spnToken}, nil)
	if st != http.StatusOK || strings.Contains(string(raw), spnToken) {
		t.Fatalf("cache spn=%d body=%s", st, raw)
	}
	cred = cloudcompat.CacheCredential{}
	if err := json.Unmarshal(raw, &cred); err != nil {
		t.Fatal(err)
	}
	if cred.Username != "cache-spn-2" || cred.Principal.Kind != cloudcompat.TokenKindServicePrincipal {
		t.Fatalf("cache spn credential=%+v body=%s", cred, raw)
	}

	refusals := []struct {
		name       string
		payload    map[string]any
		wantStatus int
		wantCode   string
	}{
		{"missing", map[string]any{}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"wrong scope", map[string]any{"token": sqlScopeToken}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"expired", map[string]any{"token": expired}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"disabled", map[string]any{"token": msiToken, "username": "someone-else"}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"unknown verifier error", map[string]any{"token": unknown}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"scope permission denied", map[string]any{"token": msiToken, "permission": "resources/delete"}, http.StatusForbidden, "AuthorizationFailed"},
		{"memcached unsupported", map[string]any{"token": msiToken, "engine": "memcached"}, http.StatusBadRequest, "InvalidRequest"},
	}
	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			st, raw, hdr := tokenRequest(t, ts.URL, "", tc.payload, nil)
			if st != tc.wantStatus {
				t.Fatalf("status=%d want=%d body=%s", st, tc.wantStatus, raw)
			}
			if hdr.Get("x-ms-request-id") == "" {
				t.Fatalf("missing x-ms-request-id: %v", hdr)
			}
			for _, secret := range []string{msiToken, spnToken, sqlScopeToken, expired, unknown, "verifier diagnostic"} {
				if strings.Contains(string(raw), secret) {
					t.Fatalf("error leaked %q: %s", secret, raw)
				}
			}
			env := decodeCloudTokenError(t, raw)
			if env.Error.Code != tc.wantCode || env.Error.RequestID == "" || env.Error.InnerError == nil {
				t.Fatalf("cloud error=%+v body=%s", env, raw)
			}
		})
	}

	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 500)
	if err != nil {
		t.Fatal(err)
	}
	auditJSON := mustJSON(events)
	for _, secret := range []string{msiToken, spnToken, sqlScopeToken, expired, unknown, "verifier diagnostic"} {
		if strings.Contains(auditJSON, secret) {
			t.Fatalf("audit leaked %q: %s", secret, auditJSON)
		}
	}
	seen := map[string]bool{}
	for _, ev := range events {
		seen[ev.Action] = true
	}
	if !seen["cache.token.authenticate"] {
		t.Fatalf("missing cache token audit event in %v", seen)
	}
}
