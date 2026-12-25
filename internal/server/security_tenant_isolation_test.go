package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/gatewayruntime"
	"github.com/philipota/minicloud/internal/rbac"
)

func createSecondTenantOwner(t *testing.T, e *testEnv, name string) (domain.Tenant, string) {
	t.Helper()
	ctx := context.Background()
	uid, _ := domain.NewUID()
	ten := domain.Tenant{UID: uid, Name: name}
	if err := e.st.CreateTenant(ctx, ten); err != nil {
		t.Fatal(err)
	}
	owner, err := e.st.UpsertUserBySubject(ctx, ten.UID, name+"-owner", "owner@"+name+".test", "Owner "+name, nil)
	if err != nil {
		t.Fatal(err)
	}
	raUID, _ := domain.NewUID()
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{
		UID: raUID, PrincipalUID: owner.UID, Role: "owner",
		ScopeType: string(domain.ScopeTenant), ScopeUID: ten.UID, TenantUID: ten.UID,
	}); err != nil {
		t.Fatal(err)
	}
	token, _, err := e.srv.deps.Tokens.Generate(ctx, owner.UID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return ten, token
}

func createTenantResource(t *testing.T, e *testEnv, ten domain.Tenant, uid, provider, typ, name string, spec json.RawMessage) domain.Resource {
	t.Helper()
	ctx := context.Background()
	projectUID, _ := domain.NewUID()
	if err := e.st.CreateProject(ctx, domain.Project{UID: projectUID, TenantUID: ten.UID, Name: "prod-" + uid}); err != nil {
		t.Fatal(err)
	}
	project, err := e.st.GetProject(ctx, ten.UID, projectUID)
	if err != nil {
		t.Fatal(err)
	}
	groupUID, _ := domain.NewUID()
	if err := e.st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: groupUID, ProjectUID: projectUID, Name: "default"}); err != nil {
		t.Fatal(err)
	}
	resource := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, project.Name, "default", provider, typ, name),
		Name: name, Provider: provider, Type: typ, APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID,
		Subscription: project.Subscription, SubscriptionUID: project.SubscriptionUID,
		Project: project.Name, ProjectUID: project.UID,
		ResourceGroup: "default", GroupUID: groupUID,
		Location: "local", Plan: "small", Spec: spec,
	}
	if err := e.st.CreateResource(ctx, resource); err != nil {
		t.Fatal(err)
	}
	return resource
}

func TestBlobHandlerTenantIsolation(t *testing.T) {
	e := newEnv(t)
	e.srv.SetBlobBackend(newServerFakeBlobBackend())
	ts := httptest.NewServer(e.srv.BlobHandler())
	t.Cleanup(ts.Close)
	base := ts.URL + "/api/v1/blob"
	_, tenBToken := createSecondTenantOwner(t, e, "globex")

	const secretA = "acme-blob-only-secret"
	st, raw, _ := blobServerRawRequest(t, http.MethodPut, base+"/shared?restype=container", e.ownerToken, nil, nil)
	if st != http.StatusCreated {
		t.Fatalf("tenant A create container=%d body=%s", st, raw)
	}
	st, raw, _ = blobServerRawRequest(t, http.MethodPut, base+"/shared/secret.txt", e.ownerToken, []byte(secretA), map[string]string{"x-ms-blob-type": "BlockBlob"})
	if st != http.StatusCreated {
		t.Fatalf("tenant A put blob=%d body=%s", st, raw)
	}

	// Tenant B cannot read tenant A's container/blob, even with the same names.
	st, raw, _ = blobServerRawRequest(t, http.MethodGet, base+"/shared/secret.txt", tenBToken, nil, nil)
	if st == http.StatusOK || strings.Contains(string(raw), secretA) {
		t.Fatalf("tenant B read tenant A blob=%d body=%s", st, raw)
	}
	st, raw, _ = blobServerRawRequest(t, http.MethodGet, base+"/shared?restype=container&comp=list", tenBToken, nil, nil)
	if st == http.StatusOK && strings.Contains(string(raw), "secret.txt") {
		t.Fatalf("tenant B listed tenant A container contents=%s", raw)
	}
	st, raw, _ = blobServerRawRequest(t, http.MethodGet, base+"?comp=list", tenBToken, nil, nil)
	if st != http.StatusOK || strings.Contains(string(raw), "shared") {
		t.Fatalf("tenant B listed tenant A containers=%d body=%s", st, raw)
	}

	// Tenant B can reuse the same container/blob names in its own namespace.
	const secretB = "globex-blob-only-secret"
	st, raw, _ = blobServerRawRequest(t, http.MethodPut, base+"/shared?restype=container", tenBToken, nil, nil)
	if st != http.StatusCreated {
		t.Fatalf("tenant B create container=%d body=%s", st, raw)
	}
	st, raw, _ = blobServerRawRequest(t, http.MethodPut, base+"/shared/secret.txt", tenBToken, []byte(secretB), map[string]string{"x-ms-blob-type": "BlockBlob"})
	if st != http.StatusCreated {
		t.Fatalf("tenant B put blob=%d body=%s", st, raw)
	}
	st, raw, _ = blobServerRawRequest(t, http.MethodGet, base+"/shared/secret.txt", tenBToken, nil, nil)
	if st != http.StatusOK || string(raw) != secretB {
		t.Fatalf("tenant B own blob=%d body=%s", st, raw)
	}
	st, raw, _ = blobServerRawRequest(t, http.MethodGet, base+"/shared/secret.txt", e.ownerToken, nil, nil)
	if st != http.StatusOK || string(raw) != secretA {
		t.Fatalf("tenant A blob overwritten=%d body=%s", st, raw)
	}
}

func TestMessagingNamespaceResolutionIsTenantScoped(t *testing.T) {
	e := newEnv(t)
	provider := newServerArtemisMessagingProvider()
	e.srv.deps.Resources.RegisterProvider("messaging", "broker", provider)
	if err := e.srv.AttachMessagingArtemis(); err != nil {
		t.Fatal(err)
	}
	tenB, tokenB := createSecondTenantOwner(t, e, "globex")
	createServerArtemisMessagingResource(t, e, "orders", "broker-acme")

	// Tenant B must not resolve tenant A's namespace through the URL.
	st, raw, _ := serverCloudSBRequest(t, http.MethodPut,
		e.ts.URL+"/api/v1/messaging/orders/queues/jobs", tokenB, map[string]any{}, nil)
	if st < 400 || strings.Contains(string(raw), "broker-acme") {
		t.Fatalf("tenant B used tenant A namespace=%d body=%s", st, raw)
	}

	// A same-named namespace resource in tenant B is independent, including
	// the process-local mailbox state.
	createTenantResource(t, e, tenB, "broker-globex", "messaging", "broker", "orders", json.RawMessage(`{"storageGb":10}`))
	st, raw, _ = serverCloudSBRequest(t, http.MethodPut,
		e.ts.URL+"/api/v1/messaging/orders/queues/jobs", tokenB, map[string]any{}, nil)
	if st != http.StatusCreated {
		t.Fatalf("tenant B own namespace=%d body=%s", st, raw)
	}
	st, raw, _ = serverCloudSBRequest(t, http.MethodPut,
		e.ts.URL+"/api/v1/messaging/orders/queues/jobs", e.ownerToken, map[string]any{}, nil)
	if st != http.StatusCreated {
		t.Fatalf("tenant A own namespace=%d body=%s", st, raw)
	}
	const payloadValue = "acme-message-only-secret"
	st, raw, _ = serverCloudSBRequest(t, http.MethodPost,
		e.ts.URL+"/api/v1/messaging/orders/queues/jobs/messages", e.ownerToken, map[string]any{"body": payloadValue}, nil)
	if st != http.StatusCreated {
		t.Fatalf("tenant A send=%d body=%s", st, raw)
	}
	st, raw, _ = serverCloudSBRequest(t, http.MethodGet,
		e.ts.URL+"/api/v1/messaging/orders/queues/jobs/messages?peek=true", tokenB, nil, nil)
	if st != http.StatusOK || strings.Contains(string(raw), payloadValue) {
		t.Fatalf("tenant B saw tenant A message=%d body=%s", st, raw)
	}
}

func TestGatewayHandlerTenantIsolation(t *testing.T) {
	e := newEnv(t)
	backend := startAPIGatewayEchoBackend(t)
	verifier := cloudcompat.TokenVerifierFunc(func(_ context.Context, _ string) (cloudcompat.TokenClaims, error) {
		return cloudcompat.TokenClaims{}, errors.New("no token")
	})
	manager, err := gatewayruntime.NewManager(gatewayruntime.ManagerConfig{
		TokenVerifier:         verifier,
		SQLRequiredPermission: string(rbac.ActionResourcesAction),
		ListenAddress:         "127.0.0.1:0",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	e.srv.AttachGatewayManager(manager)
	e.srv.RegisterGatewayRoutes()

	tenB, tokenB := createSecondTenantOwner(t, e, "globex")
	createTenantResource(t, e, e.ten, "gw-a", "db", "postgresql", "db-a", json.RawMessage(`{"storageGb":10}`))
	createTenantResource(t, e, tenB, "gw-b", "db", "postgresql", "db-b", json.RawMessage(`{"storageGb":10}`))

	startBody := func(uid string) map[string]any {
		return map[string]any{
			"resourceUid":    uid,
			"protocol":       "postgresql",
			"backendAddress": backend.Addr(),
			"listenAddress":  "127.0.0.1:0",
		}
	}
	st, body, _ := e.do("POST", "/api/v1/gateways/gw-a/start", e.ownerToken, startBody("gw-a"), nil)
	if st != http.StatusOK || body["running"] != true {
		t.Fatalf("tenant A start own resource=%d %v", st, body)
	}

	// Tenant B cannot see, start, inspect or stop tenant A's gateway resource.
	st, list, _ := e.do("GET", "/api/v1/gateways", tokenB, nil, nil)
	if st != http.StatusOK || strings.Contains(mustJSON(list), "gw-a") {
		t.Fatalf("tenant B list saw tenant A gateway=%d %v", st, list)
	}
	if st, body, _ := e.do("POST", "/api/v1/gateways/gw-a/start", tokenB, startBody("gw-a"), nil); st == http.StatusOK {
		t.Fatalf("tenant B started tenant A resource=%d %v", st, body)
	}
	if st, body, _ := e.do("GET", "/api/v1/gateways/gw-a", tokenB, nil, nil); st == http.StatusOK {
		t.Fatalf("tenant B status tenant A=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/gateways/gw-a/stop", tokenB, nil, nil); st == http.StatusOK {
		t.Fatalf("tenant B stopped tenant A gateway=%d %v", st, body)
	}
	if st, body, _ := e.do("GET", "/api/v1/gateways/gw-a", e.ownerToken, nil, nil); st != http.StatusOK || body["running"] != true {
		t.Fatalf("tenant A gateway was affected=%d %v", st, body)
	}

	// Tenant B can still manage its own resource.
	st, body, _ = e.do("POST", "/api/v1/gateways/gw-b/start", tokenB, startBody("gw-b"), nil)
	if st != http.StatusOK || body["running"] != true {
		t.Fatalf("tenant B start own resource=%d %v", st, body)
	}
	st, list, _ = e.do("GET", "/api/v1/gateways", tokenB, nil, nil)
	if st != http.StatusOK || !strings.Contains(mustJSON(list), "gw-b") || strings.Contains(mustJSON(list), "gw-a") {
		t.Fatalf("tenant B list own=%d %v", st, list)
	}
}

func TestIdentityTokenManagementRejectsPublicClientAndCrossTenantRevoke(t *testing.T) {
	e := newEnv(t)

	st, created, _ := e.do("POST", "/api/v1/tenants/acme/applications", e.ownerToken, map[string]any{
		"name": "Public SPA", "public": true, "redirectUris": []string{"https://spa.example.test/callback"},
		"scopes": []string{"openid", "profile", "email"},
	}, nil)
	if st != http.StatusCreated {
		t.Fatalf("create public app=%d %v", st, created)
	}
	publicClientID := created["application"].(map[string]any)["clientId"].(string)

	// A public client without secret/assertion and without bearer must not
	// authorize token revocation/introspection.
	resp := postFormAuthed(t, e.ts.URL+"/identity/acme/v1/revoke", "", url.Values{
		"client_id": {publicClientID}, "token": {e.readerToken},
	})
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("public client revoke=%d", resp.StatusCode)
	}
	resp = postFormAuthed(t, e.ts.URL+"/identity/acme/v1/introspect", "", url.Values{
		"client_id": {publicClientID}, "token": {e.readerToken},
	})
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("public client introspect=%d", resp.StatusCode)
	}
	if st, _, _ := e.do("GET", "/api/v1/me", e.readerToken, nil, nil); st != http.StatusOK {
		t.Fatalf("reader token revoked by public client auth: %d", st)
	}

	// An authorized manager for tenant A must not revoke a token from tenant B.
	_, tokenB := createSecondTenantOwner(t, e, "globex")
	resp = postFormAuthed(t, e.ts.URL+"/identity/acme/v1/revoke", e.ownerToken, url.Values{"token": {tokenB}})
	var revoked map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&revoked)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || revoked["revoked"] == true {
		t.Fatalf("cross-tenant revoke=%d %v", resp.StatusCode, revoked)
	}
	if st, _, _ := e.do("GET", "/api/v1/me", tokenB, nil, nil); st != http.StatusOK {
		t.Fatalf("tenant B token revoked from tenant A: %d", st)
	}
}

func TestIdentityTokenManagementAllowsConfidentialClient(t *testing.T) {
	e := newEnv(t)
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/applications", e.ownerToken, map[string]any{
		"name": "Confidential App", "public": false, "redirectUris": []string{"https://app.example.test/callback"},
		"scopes": []string{"openid", "profile"},
	}, nil)
	if st != http.StatusCreated || created["clientSecret"] == nil {
		t.Fatalf("create confidential app=%d %v", st, created)
	}
	clientID := created["application"].(map[string]any)["clientId"].(string)
	clientSecret := created["clientSecret"].(string)
	resp := postFormAuthed(t, e.ts.URL+"/identity/acme/v1/revoke", "", url.Values{
		"client_id": {clientID}, "client_secret": {clientSecret}, "token": {e.readerToken},
	})
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("confidential client revoke=%d", resp.StatusCode)
	}
	if st, _, _ := e.do("GET", "/api/v1/me", e.readerToken, nil, nil); st != http.StatusUnauthorized {
		t.Fatalf("reader token not revoked by confidential client: %d", st)
	}
}
