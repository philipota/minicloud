package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/domain"
)

func TestSecurityRemediationLogoutInvalidatesServerSession(t *testing.T) {
	e := newEnv(t)
	uid, _ := e.st.GetPrincipal(context.Background(), mustUID(t, e))
	raw, _, err := e.srv.webSessions.Create(auth.Principal{UID: uid.UID, TenantUID: e.ten.UID, Kind: uid.Kind, Email: uid.Email, Name: uid.Name, SecurityStamp: uid.SecurityStamp})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+"/identity/acme/v1/logout", nil)
	req.AddCookie(&http.Cookie{Name: "minicloud_session", Value: raw})
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("logout status=%d", res.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodGet, e.ts.URL+"/api/v1/me", nil)
	req.AddCookie(&http.Cookie{Name: "minicloud_session", Value: raw})
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("session still valid after logout: %d", res.StatusCode)
	}
}

func mustUID(t *testing.T, e *testEnv) string {
	t.Helper()
	_, me, _ := e.do("GET", "/api/v1/me", e.ownerToken, nil, nil)
	uid, _ := me["uid"].(string)
	if uid == "" {
		t.Fatal("owner uid missing")
	}
	return uid
}

func TestSecurityRemediationTokenManagementRequiresAdminBearer(t *testing.T) {
	e := newEnv(t)
	for _, endpoint := range []string{"/identity/acme/v1/introspect", "/identity/acme/v1/revoke"} {
		resp := postFormAuthed(t, e.ts.URL+endpoint, e.readerToken, url.Values{"token": {e.readerToken}})
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("reader %s=%d, want 401", endpoint, resp.StatusCode)
		}
	}
	resp := postFormAuthed(t, e.ts.URL+"/identity/acme/v1/introspect", e.ownerToken, url.Values{"token": {e.readerToken}})
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("owner introspect=%d", resp.StatusCode)
	}
}

func TestSecurityRemediationSharedServicesConfigTenantIsolation(t *testing.T) {
	e := newEnv(t)
	tenB, tokenB := createSecondTenantOwner(t, e, "globex")
	st, before, _ := e.do("GET", "/api/v1/tenants/"+tenB.Name+"/shared-services/meet/config", tokenB, nil, nil)
	if st != http.StatusOK || before["enabled"] != true {
		t.Fatalf("tenant B initial config=%d %v", st, before)
	}
	st, updated, _ := e.do("PUT", "/api/v1/tenants/acme/shared-services/meet/config", e.ownerToken, map[string]any{"enabled": false, "maxParticipants": 2}, nil)
	if st != http.StatusOK || updated["enabled"] != false {
		t.Fatalf("tenant A update=%d %v", st, updated)
	}
	st, after, _ := e.do("GET", "/api/v1/tenants/"+tenB.Name+"/shared-services/meet/config", tokenB, nil, nil)
	if st != http.StatusOK || after["enabled"] != true || after["maxParticipants"] != nil {
		t.Fatalf("tenant A config leaked to tenant B: %d %v", st, after)
	}
}

func TestSecurityRemediationKeyVaultDeprovisionClearsData(t *testing.T) {
	e := newEnv(t)
	e.srv.deps.Resources.RegisterProvider("security", "keyvault", testProvider{})
	ctx := context.Background()
	pu, _ := domain.NewUID()
	gu, _ := domain.NewUID()
	ru, _ := domain.NewUID()
	if err := e.st.CreateProject(ctx, domain.Project{UID: pu, TenantUID: e.ten.UID, Name: "prod"}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"}); err != nil {
		t.Fatal(err)
	}
	res := domain.Resource{
		UID: ru, ID: domain.CanonicalResourceID(e.ten.Name, "prod", "data", "security", "keyvault", "orders"),
		Name: "orders", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: e.ten.Name, TenantUID: e.ten.UID, Project: "prod", ProjectUID: pu,
		ResourceGroup: "data", GroupUID: gu, Location: "local", Plan: "standard", Spec: json.RawMessage(`{}`),
	}
	if err := e.st.CreateResource(ctx, res); err != nil {
		t.Fatal(err)
	}
	const secretValue = "deprovisioned-keyvault-secret"
	st, raw, _ := keyVaultRawRequest(t, e, http.MethodPut, "/api/v1/keyvault/orders/secrets/db-pass?api-version=7.4", e.ownerToken, map[string]any{"value": secretValue}, nil)
	if st != http.StatusOK {
		t.Fatalf("put keyvault secret=%d %s", st, raw)
	}
	snap := keyVaultSnapshotPath(e.srv.cfg.StateDir, e.ten.UID, "orders")
	if _, err := os.Stat(snap); err != nil {
		t.Fatalf("snapshot missing before delete: %v", err)
	}
	op, err := e.srv.deps.Resources.Delete(ctx, mustUID(t, e), res, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.srv.deps.Resources.RunOperation(ctx, op.UID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(snap); !os.IsNotExist(err) {
		t.Fatalf("keyvault snapshot survived deletion: %v", err)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, "/api/v1/keyvault/orders/secrets/db-pass?api-version=7.4", e.ownerToken, nil, nil)
	if st == http.StatusOK || strings.Contains(string(raw), secretValue) {
		t.Fatalf("deleted keyvault still serves secret: %d %s", st, raw)
	}
}

func TestSecurityRemediationAssertionReplayAcrossServers(t *testing.T) {
	e := newEnv(t)
	cfg := e.srv.cfg
	srv2, err := New(cfg, e.srv.deps)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv2.Close)
	exp := time.Now().UTC().Add(5 * time.Minute)
	if !e.srv.consumeAssertionJTI("replay-jti-1", exp) {
		t.Fatal("first server rejected new jti")
	}
	if srv2.consumeAssertionJTI("replay-jti-1", exp) {
		t.Fatal("second server accepted replayed jti")
	}
}

func TestSecurityRemediationOIDCUnverifiedEmailNotLinked(t *testing.T) {
	e := newEnv(t)
	fake := newFakeOIDC(t)
	verified := false
	fake.emailVerified = &verified
	fake.set("attacker-sub", "o@example.test", "Attacker")
	if st, body, _ := e.do("PUT", "/api/v1/settings/identity", e.ownerToken, map[string]string{
		"issuer": fake.server.URL, "clientId": "portal", "clientSecret": "top-secret",
	}, nil); st != 200 {
		t.Fatalf("settings identity=%d %v", st, body)
	}
	owner, err := e.st.FindUserByEmail(context.Background(), e.ten.UID, "o@example.test")
	if err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	res, err := client.Get(e.ts.URL + "/auth/login")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+"/api/v1/me", nil)
	meRes, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var me map[string]any
	_ = json.NewDecoder(meRes.Body).Decode(&me)
	_ = meRes.Body.Close()
	if meRes.StatusCode != 200 {
		t.Fatalf("me after unverified email login=%d %v", meRes.StatusCode, me)
	}
	if me["uid"] == owner.UID {
		t.Fatalf("unverified email linked attacker to owner account: %v", me)
	}
}

func TestSecurityRemediationFederatedIssuerRejectsUnsafeTargets(t *testing.T) {
	e := newEnv(t)
	t.Setenv("MINICLOUD_OIDC_ALLOW_LOOPBACK", "")
	st, ua, _ := e.do("POST", "/api/v1/tenants/acme/userAssignedIdentities", e.ownerToken, map[string]string{"name": "deployer"}, nil)
	if st != 201 {
		t.Fatalf("uai=%d %v", st, ua)
	}
	credURL := "/api/v1/tenants/acme/userAssignedIdentities/deployer/federatedIdentityCredentials"
	badIssuers := []string{"http://127.0.0.1:1234", "https://169.254.169.254", "https://10.0.0.1", "https://[::1]:8443"}
	for i, issuer := range badIssuers {
		st, body, _ := e.do("POST", credURL, e.ownerToken, map[string]any{
			"name": "bad" + string(rune('a'+i)), "issuer": issuer, "subject": "sub", "audiences": []string{"api://minicloud/all"},
		}, nil)
		if st != http.StatusUnprocessableEntity {
			t.Fatalf("issuer %q accepted: %d %v", issuer, st, body)
		}
	}
	st, body, _ := e.do("POST", credURL, e.ownerToken, map[string]any{
		"name": "good", "issuer": "https://issuer.example.test", "subject": "sub", "audiences": []string{"api://minicloud/all"},
	}, nil)
	if st != http.StatusCreated {
		t.Fatalf("public issuer rejected: %d %v", st, body)
	}
}

func TestSecurityRemediationManagedIdentitySensitiveAssignmentsRejected(t *testing.T) {
	e := newEnv(t)
	_, ua, _ := e.do("POST", "/api/v1/tenants/acme/userAssignedIdentities", e.ownerToken, map[string]string{"name": "worker"}, nil)
	principalUID, _ := ua["principalId"].(string)
	if st, body, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{
		"name": "sensitive-reader", "permissions": []string{"resources/read", "secrets/reveal"},
	}, nil); st != http.StatusCreated && st != http.StatusOK {
		t.Fatalf("create custom role=%d %v", st, body)
	}
	for _, role := range []string{"owner", "contributor", "operator", "sensitive-reader"} {
		st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
			"principalUid": principalUID, "role": role, "scopeType": "tenant", "scopeUid": e.ten.UID,
		}, nil)
		if st != http.StatusUnprocessableEntity {
			t.Fatalf("managed identity role %s accepted: %d %v", role, st, body)
		}
	}
	st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": principalUID, "role": "reader", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil)
	if st != http.StatusCreated {
		t.Fatalf("managed identity reader rejected: %d %v", st, body)
	}
}

func TestSecurityRemediationSQLTokenRequiresRBAC(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	spUID, err := domain.NewUID()
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.CreateServicePrincipal(ctx, domain.Principal{UID: spUID, Kind: "service_principal", TenantUID: e.ten.UID, Name: "sql-token-test"}); err != nil {
		t.Fatal(err)
	}
	token, _, err := e.srv.deps.Tokens.GenerateScoped(ctx, spUID, "", []string{cloudcompat.AudienceSQL + "/.default"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, body, _ := e.do("POST", "/api/v1/sql/token", "", map[string]any{"token": token, "engine": "postgresql", "database": "appdb"}, nil)
	if st != http.StatusForbidden {
		t.Fatalf("sql token without RBAC=%d %v", st, body)
	}
	ra, _ := domain.NewUID()
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: ra, PrincipalUID: spUID, Role: "contributor", ScopeType: string(domain.ScopeTenant), ScopeUID: e.ten.UID, TenantUID: e.ten.UID}); err != nil {
		t.Fatal(err)
	}
	st, body, _ = e.do("POST", "/api/v1/sql/token", "", map[string]any{"token": token, "engine": "postgresql", "database": "appdb"}, nil)
	if st != http.StatusOK {
		t.Fatalf("sql token with RBAC=%d %v", st, body)
	}
}

func TestSecurityRemediationOAuthClientCredentialsScopeRestricted(t *testing.T) {
	e := newEnv(t)
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/applications", e.ownerToken, map[string]any{
		"name": "Scoped App", "public": false, "redirectUris": []string{"https://app.example.test/cb"},
		"scopes": []string{"openid", "api://minicloud/resources.read", "offline_access"},
	}, nil)
	if st != http.StatusCreated {
		t.Fatalf("create app=%d %v", st, created)
	}
	app := created["application"].(map[string]any)
	clientID := app["clientId"].(string)
	st, tok := postTokenForm(t, e.ts.URL+"/identity/acme/v1/token", url.Values{
		"grant_type": {"client_credentials"}, "client_id": {clientID},
		"client_secret": {created["clientSecret"].(string)}, "scope": {"api://minicloud/all"},
	})
	if st != http.StatusBadRequest || !strings.Contains(mustJSON(tok), "invalid_scope") {
		t.Fatalf("client_credentials scope escalation=%d %v", st, tok)
	}

	// Reducing application scopes revokes existing refresh tokens.
	ctx := context.Background()
	ownerUID := mustUID(t, e)
	rawRefresh := "refresh-token-to-revoke"
	if err := e.st.CreateOAuthRefreshToken(ctx, domain.OAuthRefreshToken{
		TokenHash: auth.HashOpaqueToken(rawRefresh), TenantUID: e.ten.UID, PrincipalUID: ownerUID,
		ClientID: clientID, Scopes: []string{"openid", "offline_access", "api://minicloud/resources.read"},
		ExpiresAt: time.Now().UTC().Add(time.Hour), CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	st, patched, _ := e.do("PATCH", "/api/v1/tenants/acme/applications/"+clientID, e.ownerToken, map[string]any{
		"scopes": []string{"openid"},
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("patch application=%d %v", st, patched)
	}
	rt, err := e.st.GetOAuthRefreshToken(ctx, auth.HashOpaqueToken(rawRefresh))
	if err != nil || rt.RevokedAt == nil {
		t.Fatalf("refresh token not revoked after scope reduction: err=%v rt=%+v", err, rt)
	}
}

func TestSecurityRemediationCacheTokenRequiresRBAC(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	spUID, _ := domain.NewUID()
	if err := e.st.CreateServicePrincipal(ctx, domain.Principal{UID: spUID, Kind: "service_principal", TenantUID: e.ten.UID, Name: "cache-token-test"}); err != nil {
		t.Fatal(err)
	}
	token, _, err := e.srv.deps.Tokens.GenerateScoped(ctx, spUID, "", []string{cloudcompat.AudienceCache + "/.default"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, body, _ := e.do("POST", "/api/v1/cache/token", "", map[string]any{"token": token, "engine": "valkey"}, nil)
	if st != http.StatusForbidden {
		t.Fatalf("cache token without RBAC=%d %v", st, body)
	}
	ra, _ := domain.NewUID()
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: ra, PrincipalUID: spUID, Role: "reader", ScopeType: string(domain.ScopeTenant), ScopeUID: e.ten.UID, TenantUID: e.ten.UID}); err != nil {
		t.Fatal(err)
	}
	st, body, _ = e.do("POST", "/api/v1/cache/token", "", map[string]any{"token": token, "engine": "valkey"}, nil)
	if st != http.StatusOK {
		t.Fatalf("cache token with reader RBAC=%d %v", st, body)
	}
}

func TestSecurityRemediationGatewayTokenVerifierTenantBound(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	pu, _ := domain.NewUID()
	gu, _ := domain.NewUID()
	ru, _ := domain.NewUID()
	if err := e.st.CreateProject(ctx, domain.Project{UID: pu, TenantUID: e.ten.UID, Name: "prod"}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.CreateResource(ctx, domain.Resource{
		UID: ru, ID: domain.CanonicalResourceID(e.ten.Name, "prod", "data", "db", "postgresql", "orders"),
		Name: "orders", Provider: "db", Type: "postgresql", APIVersion: "v1",
		Tenant: e.ten.Name, TenantUID: e.ten.UID, Project: "prod", ProjectUID: pu,
		ResourceGroup: "data", GroupUID: gu, Location: "local", Plan: "small", Spec: json.RawMessage(`{}`),
	}); err != nil {
		t.Fatal(err)
	}

	// Service principal from another tenant is denied on this resource.
	tenB, _ := createSecondTenantOwner(t, e, "globex")
	spB, _ := domain.NewUID()
	if err := e.st.CreateServicePrincipal(ctx, domain.Principal{UID: spB, Kind: "service_principal", TenantUID: tenB.UID, Name: "foreign-sp"}); err != nil {
		t.Fatal(err)
	}
	raB, _ := domain.NewUID()
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: raB, PrincipalUID: spB, Role: "owner", ScopeType: string(domain.ScopeTenant), ScopeUID: tenB.UID, TenantUID: tenB.UID}); err != nil {
		t.Fatal(err)
	}
	tokenB, _, err := e.srv.deps.Tokens.GenerateScoped(ctx, spB, "", []string{cloudcompat.AudienceSQL + "/.default"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	verifier := e.srv.gatewayTokenVerifier(ru, cloudcompat.GatewayProtocolPostgreSQL)
	if _, err := verifier.VerifyToken(ctx, tokenB); err == nil {
		t.Fatal("cross-tenant token accepted by resource gateway verifier")
	}

	// Same-tenant service principal with RBAC is accepted.
	spA, _ := domain.NewUID()
	if err := e.st.CreateServicePrincipal(ctx, domain.Principal{UID: spA, Kind: "service_principal", TenantUID: e.ten.UID, Name: "local-sp"}); err != nil {
		t.Fatal(err)
	}
	raA, _ := domain.NewUID()
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: raA, PrincipalUID: spA, Role: "owner", ScopeType: string(domain.ScopeTenant), ScopeUID: e.ten.UID, TenantUID: e.ten.UID}); err != nil {
		t.Fatal(err)
	}
	tokenA, _, err := e.srv.deps.Tokens.GenerateScoped(ctx, spA, "", []string{cloudcompat.AudienceSQL + "/.default"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifier.VerifyToken(ctx, tokenA); err != nil {
		t.Fatalf("same-tenant authorized token rejected: %v", err)
	}
}
