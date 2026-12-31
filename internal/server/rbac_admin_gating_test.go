package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/sharedservices"
)

func rbacTestCreateUser(t *testing.T, e *testEnv, name, email string) (string, string) {
	t.Helper()
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": name, "email": email, "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user %s=%d %v", name, st, created)
	}
	uid := created["uid"].(string)
	token, _, err := e.srv.deps.Tokens.Generate(context.Background(), uid, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return uid, token
}

func rbacTestRole(t *testing.T, e *testEnv, name string, permissions []string) {
	t.Helper()
	if st, body, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{
		"name": name, "permissions": permissions,
	}, nil); st != 201 && st != 409 {
		t.Fatalf("create role %s=%d %v", name, st, body)
	}
}

func rbacTestAssign(t *testing.T, e *testEnv, principalUID, role string) {
	t.Helper()
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": principalUID, "role": role, "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 201 {
		t.Fatalf("assign role %s=%d %v", role, st, body)
	}
}

func rbacTestGroup(t *testing.T, e *testEnv, name string) string {
	t.Helper()
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/groups", e.ownerToken, map[string]string{"name": name}, nil); st != 201 && st != 409 {
		t.Fatalf("create group %s=%d %v", name, st, body)
	}
	_, body, _ := e.do("GET", "/api/v1/tenants/acme/groups", e.ownerToken, nil, nil)
	for _, raw := range body["items"].([]any) {
		group := raw.(map[string]any)
		if group["name"] == name {
			return group["uid"].(string)
		}
	}
	t.Fatalf("group %s not found: %v", name, body)
	return ""
}

func rbacTestAddMember(t *testing.T, e *testEnv, groupUID, userUID string) {
	t.Helper()
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/groups/"+groupUID+"/members", e.ownerToken, map[string]string{"principalUid": userUID}, nil); st != 201 {
		t.Fatalf("add group member=%d %v", st, body)
	}
}

func rbacTestAccessItem(t *testing.T, e *testEnv, token, serviceID string) map[string]any {
	t.Helper()
	st, body, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/access", token, nil, nil)
	if st != 200 {
		t.Fatalf("shared access=%d %v", st, body)
	}
	for _, raw := range body["items"].([]any) {
		item := raw.(map[string]any)
		if item["serviceId"] == serviceID {
			return item
		}
	}
	t.Fatalf("service %s missing from shared access: %v", serviceID, body)
	return nil
}

func rbacTestCreateAppRoleMapping(t *testing.T, e *testEnv, clientID, role, group string) {
	t.Helper()
	base := "/api/v1/tenants/acme/applications/" + clientID
	if st, body, _ := e.do("POST", base+"/roles", e.ownerToken, map[string]string{"role": role}, nil); st != 201 && st != 409 {
		t.Fatalf("create app role %s/%s=%d %v", clientID, role, st, body)
	}
	if st, body, _ := e.do("POST", base+"/roleMappings", e.ownerToken, map[string]string{"group": group, "role": role}, nil); st != 201 && st != 409 {
		t.Fatalf("create app role mapping %s %s->%s=%d %v", clientID, group, role, st, body)
	}
}

func TestBrokerAdminGatingPermissionGroupAndApplicationRole(t *testing.T) {
	e := newEnv(t)
	provider := attachBrokerTestProvider(t, e, true)

	// Standard broker user: self-service only, no admin flag/link, admin action refused.
	standardUID, standardToken := createBrokerTestUser(t, e, "Broker Standard", "broker.standard@example.test")
	st, me, _ := e.do("GET", "/api/v1/me", standardToken, nil, nil)
	if st != 200 || me["brokerAdmin"] != false || me["permissions"].(map[string]any)["sharedBrokerAdmin"] != false {
		t.Fatalf("standard broker /me=%d %v", st, me)
	}
	access := rbacTestAccessItem(t, e, standardToken, "broker")
	if access["canUse"] != true || access["canAdmin"] != false || access["brokerAdmin"] != false || access["adminUrl"] != nil {
		t.Fatalf("standard broker access=%v", access)
	}
	if raw := mustJSON(access); strings.Contains(raw, "adminUrl") || strings.Contains(raw, "password") || strings.Contains(raw, "secret") {
		t.Fatalf("standard broker access leaked admin/secret metadata: %s", raw)
	}
	st, brokerMe, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/me", standardToken, nil, nil)
	if st != 200 || brokerMe["canAdmin"] != false || brokerMe["brokerAdmin"] != false || brokerMe["adminUrl"] != nil {
		t.Fatalf("standard broker /me=%d %v", st, brokerMe)
	}
	if st, body, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/sso", standardToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("standard broker sso=%d %v", st, body)
	}
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/accounts", standardToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("standard broker accounts=%d", st)
	}
	// Self-service remains available with shared/broker/use.
	if st, body, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/credential", standardToken, nil, nil); st != http.StatusOK || body["password"] == "" {
		t.Fatalf("standard broker credential=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/broker/application-password", standardToken, map[string]any{}, nil); st != http.StatusOK || body["password"] == "" {
		t.Fatalf("standard broker rotate=%d %v", st, body)
	}
	provider.mu.Lock()
	openedBeforeAdmin := len(provider.opened)
	provider.mu.Unlock()

	// Group -> custom role shared/broker/admin grants admin.
	rbacTestRole(t, e, "broker-admin-role", []string{"shared/broker/use", "shared/broker/admin"})
	adminGroup := rbacTestGroup(t, e, "broker-admins")
	adminUID, adminToken := rbacTestCreateUser(t, e, "Broker Admin", "broker.admin@example.test")
	rbacTestAddMember(t, e, adminGroup, adminUID)
	rbacTestAssign(t, e, adminGroup, "broker-admin-role")

	st, me, _ = e.do("GET", "/api/v1/me", adminToken, nil, nil)
	if st != 200 || me["brokerAdmin"] != true || me["permissions"].(map[string]any)["sharedBrokerAdmin"] != true {
		t.Fatalf("broker admin /me=%d %v", st, me)
	}
	access = rbacTestAccessItem(t, e, adminToken, "broker")
	if access["canUse"] != true || access["canAdmin"] != true || access["brokerAdmin"] != true || access["adminUrl"] != "/api/v1/tenants/acme/shared-services/broker/sso" {
		t.Fatalf("broker admin access=%v", access)
	}
	if raw := mustJSON(access); strings.Contains(raw, "password") || strings.Contains(raw, "secret") {
		t.Fatalf("broker admin access leaked secret material: %s", raw)
	}
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/accounts", adminToken, nil, nil); st != http.StatusOK {
		t.Fatalf("broker admin accounts=%d", st)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+"/api/v1/tenants/acme/shared-services/broker/sso", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound || !strings.HasPrefix(res.Header.Get("Location"), "https://broker.acme.example.test/sso/#") {
		t.Fatalf("broker admin sso=%d location=%q", res.StatusCode, res.Header.Get("Location"))
	}

	// Owner is a global broker admin without any broker-admin role.
	st, me, _ = e.do("GET", "/api/v1/me", e.ownerToken, nil, nil)
	if st != 200 || me["brokerAdmin"] != true {
		t.Fatalf("owner broker /me=%d %v", st, me)
	}
	access = rbacTestAccessItem(t, e, e.ownerToken, "broker")
	if access["canAdmin"] != true || access["adminUrl"] != "/api/v1/tenants/acme/shared-services/broker/sso" {
		t.Fatalf("owner broker access=%v", access)
	}

	// Application role mapping admin on the managed broker client also grants admin.
	rbacTestCreateAppRoleMapping(t, e, "minicloud-broker", "admin", "broker-app-admins")
	appGroup := rbacTestGroup(t, e, "broker-app-admins")
	appAdminUID, appAdminToken := rbacTestCreateUser(t, e, "Broker App Admin", "broker.appadmin@example.test")
	rbacTestAddMember(t, e, appGroup, appAdminUID)
	rbacTestRole(t, e, "broker-app-use", []string{"shared/broker/use"})
	rbacTestAssign(t, e, appAdminUID, "broker-app-use")
	st, me, _ = e.do("GET", "/api/v1/me", appAdminToken, nil, nil)
	if st != 200 || me["brokerAdmin"] != true {
		t.Fatalf("broker app-role admin /me=%d %v", st, me)
	}
	access = rbacTestAccessItem(t, e, appAdminToken, "broker")
	if access["canAdmin"] != true {
		t.Fatalf("broker app-role admin access=%v", access)
	}
	req, _ = http.NewRequest(http.MethodGet, e.ts.URL+"/api/v1/tenants/acme/shared-services/broker/sso", nil)
	req.Header.Set("Authorization", "Bearer "+appAdminToken)
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("broker app-role admin sso=%d", res.StatusCode)
	}
	_ = provider
	_ = openedBeforeAdmin
	_ = standardUID
}

func TestChatAdminGatingFlagLinkAndServerAction(t *testing.T) {
	clearChatServerEnv(t)
	e := newEnv(t)
	backend, backendSrv := newTestChatBackend(t)
	adapter := newTestChatAdapter(t, backendSrv.URL)
	e.srv.SetSharedChatAdapter(adapter)

	// Standard chat user via group -> custom role: chat use only.
	rbacTestRole(t, e, "chat-users-role", []string{"shared/chat/use"})
	chatGroup := rbacTestGroup(t, e, "chat-users")
	userUID, userToken := rbacTestCreateUser(t, e, "Chat User", "chat.user@example.test")
	rbacTestAddMember(t, e, chatGroup, userUID)
	rbacTestAssign(t, e, chatGroup, "chat-users-role")

	st, me, _ := e.do("GET", "/api/v1/me", userToken, nil, nil)
	if st != 200 || me["chatAdmin"] != false || me["permissions"].(map[string]any)["sharedChatAdmin"] != false {
		t.Fatalf("standard chat /me=%d %v", st, me)
	}
	access := rbacTestAccessItem(t, e, userToken, "chat")
	if access["canUse"] != true || access["canAdmin"] != false || access["chatAdmin"] != false || access["adminUrl"] != nil {
		t.Fatalf("standard chat access=%v", access)
	}
	if raw := mustJSON(access); strings.Contains(raw, "adminUrl") || strings.Contains(strings.ToLower(raw), "secret") || strings.Contains(strings.ToLower(raw), "password") {
		t.Fatalf("standard chat access leaked admin/secret metadata: %s", raw)
	}
	if st, body, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/chat/admin", userToken, nil, nil); st != http.StatusForbidden || strings.Contains(strings.ToLower(mustJSON(body)), "secret") {
		t.Fatalf("standard chat admin action=%d %v", st, body)
	}
	backend.mu.Lock()
	if backend.portalSSO != 0 {
		backend.mu.Unlock()
		t.Fatalf("standard chat admin reached backend: %d", backend.portalSSO)
	}
	backend.mu.Unlock()

	// User self-service SSO remains allowed through shared/chat/use.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+"/api/v1/tenants/acme/shared-services/chat/sso", nil)
	req.Header.Set("Authorization", "Bearer "+userToken)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("standard chat user sso=%d", res.StatusCode)
	}

	// Owner is chat admin: flag, safe admin metadata and authorized action.
	st, me, _ = e.do("GET", "/api/v1/me", e.ownerToken, nil, nil)
	if st != 200 || me["chatAdmin"] != true {
		t.Fatalf("owner chat /me=%d %v", st, me)
	}
	access = rbacTestAccessItem(t, e, e.ownerToken, "chat")
	if access["canUse"] != true || access["canAdmin"] != true || access["adminUrl"] != "/api/v1/tenants/acme/shared-services/chat/admin" {
		t.Fatalf("owner chat access=%v", access)
	}
	if raw := mustJSON(access); strings.Contains(strings.ToLower(raw), "secret") || strings.Contains(strings.ToLower(raw), "password") {
		t.Fatalf("owner chat access leaked secret material: %s", raw)
	}
	req, _ = http.NewRequest(http.MethodGet, e.ts.URL+"/api/v1/tenants/acme/shared-services/chat/admin", nil)
	req.Header.Set("Authorization", "Bearer "+e.ownerToken)
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound || res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("owner chat admin action=%d headers=%v", res.StatusCode, res.Header)
	}

	// Chat application admin role mapping grants chatAdmin and prosody:admin.
	rbacTestCreateAppRoleMapping(t, e, "minicloud-chat", "admin", "chat-admins")
	adminGroup := rbacTestGroup(t, e, "chat-admins")
	adminUID, adminToken := rbacTestCreateUser(t, e, "Chat Admin", "chat.admin@example.test")
	rbacTestAddMember(t, e, adminGroup, adminUID)
	rbacTestRole(t, e, "chat-admin-use", []string{"shared/chat/use"})
	rbacTestAssign(t, e, adminUID, "chat-admin-use")
	st, me, _ = e.do("GET", "/api/v1/me", adminToken, nil, nil)
	if st != 200 || me["chatAdmin"] != true {
		t.Fatalf("chat app-role admin /me=%d %v", st, me)
	}
	access = rbacTestAccessItem(t, e, adminToken, "chat")
	if access["canAdmin"] != true || access["adminUrl"] != "/api/v1/tenants/acme/shared-services/chat/admin" {
		t.Fatalf("chat app-role admin access=%v", access)
	}
	accounts, err := e.st.ListSharedServiceAccounts(context.Background(), e.ten.UID, sharedservices.ServiceChat)
	if err != nil {
		t.Fatal(err)
	}
	foundAdminRole := false
	for _, account := range accounts {
		if account.PrincipalUID == adminUID && len(account.Roles) == 1 && account.Roles[0] == "prosody:admin" {
			foundAdminRole = true
		}
	}
	if !foundAdminRole {
		t.Fatalf("chat app-role admin did not project prosody:admin: %+v", accounts)
	}
	req, _ = http.NewRequest(http.MethodGet, e.ts.URL+"/api/v1/tenants/acme/shared-services/chat/admin", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("chat app-role admin action=%d", res.StatusCode)
	}
}

func TestApplicationRoleClaimForServiceGroupAndNoRoleDenied(t *testing.T) {
	e := newEnv(t)
	redirectURI := "https://service.example.test/callback"
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/applications", e.ownerToken, map[string]any{
		"name": "Service App", "public": false, "trusted": true, "redirectUris": []string{redirectURI},
		"scopes": []string{"openid", "profile", "email", "groups"},
	}, nil)
	if st != 201 {
		t.Fatalf("create app=%d %v", st, created)
	}
	app := created["application"].(map[string]any)
	clientID := app["clientId"].(string)
	clientSecret := created["clientSecret"].(string)
	base := "/api/v1/tenants/acme/applications/" + clientID
	for _, role := range []string{"user", "admin"} {
		if st, body, _ := e.do("POST", base+"/roles", e.ownerToken, map[string]string{"role": role}, nil); st != 201 {
			t.Fatalf("create role %s=%d %v", role, st, body)
		}
	}
	if st, body, _ := e.do("POST", base+"/roleMappings", e.ownerToken, map[string]string{"group": "chat-users", "role": "user"}, nil); st != 201 {
		t.Fatalf("mapping user=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", base+"/roleMappings", e.ownerToken, map[string]string{"group": "chat-admins", "role": "admin"}, nil); st != 201 {
		t.Fatalf("mapping admin=%d %v", st, body)
	}

	// Group with role mapping gets the application role claim.
	group := rbacTestGroup(t, e, "chat-users")
	_, _, _ = e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Claims User", "email": "claims.user@example.test", "password": "password123",
	}, nil)
	// Find the created user uid from the directory list.
	_, users, _ := e.do("GET", "/api/v1/tenants/acme/directory/users", e.ownerToken, nil, nil)
	var userUID string
	for _, raw := range users["items"].([]any) {
		u := raw.(map[string]any)
		if u["email"] == "claims.user@example.test" {
			userUID = u["uid"].(string)
		}
	}
	if userUID == "" {
		t.Fatal("claims user not found")
	}
	rbacTestAddMember(t, e, group, userUID)

	verifier, _ := auth.NewRandomToken(32)
	challenge := auth.PKCEChallenge(verifier)
	authForm := url.Values{
		"client_id": {clientID}, "redirect_uri": {redirectURI}, "response_type": {"code"},
		"scope": {"openid profile email groups"}, "state": {"claims-state"}, "nonce": {"claims-nonce"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"},
		"identifier": {"claims.user@example.test"}, "password": {"password123"},
	}
	noRedirect := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := noRedirect.PostForm(e.ts.URL+"/identity/acme/v1/authorize", authForm)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("authorize=%d", res.StatusCode)
	}
	loc, _ := url.Parse(res.Header.Get("Location"))
	code := loc.Query().Get("code")
	res, err = http.PostForm(e.ts.URL+"/identity/acme/v1/token", url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirectURI},
		"client_id": {clientID}, "client_secret": {clientSecret}, "code_verifier": {verifier},
	})
	if err != nil {
		t.Fatal(err)
	}
	var tokens map[string]any
	_ = json.NewDecoder(res.Body).Decode(&tokens)
	_ = res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("token=%d %v", res.StatusCode, tokens)
	}
	claims := jwtClaimsForTest(t, tokens["id_token"].(string))
	if !hasStringClaim(claims, "roles", "user") || hasStringClaim(claims, "roles", "admin") {
		t.Fatalf("expected only user role claim, got %v", claims)
	}

	// An ungrouped user attached to no role receives no application role claim
	// and, when the application requires a permission, is denied at authorize.
	if st, body, _ := e.do("PATCH", base, e.ownerToken, map[string]any{"requiredPermission": "shared/chat/use"}, nil); st != 200 {
		t.Fatalf("patch requiredPermission=%d %v", st, body)
	}
	_, _, _ = e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "No Role User", "email": "no.role@example.test", "password": "password123",
	}, nil)
	noRoleJarClient := loginIdentitySession(t, e, "no.role@example.test")
	status, deniedLoc := authorizePermissionTarget(t, e, noRoleJarClient, clientID, redirectURI, "no-role")
	if status != http.StatusFound || deniedLoc.Query().Get("error") != "access_denied" || deniedLoc.Query().Get("code") != "" {
		t.Fatalf("no-role authorize status=%d location=%s", status, deniedLoc)
	}

	// Granting the group role lets the user authorize and emit the mapped role.
	// Group membership must carry the permission via role assignment too.
	rbacTestRole(t, e, "chat-use-perm", []string{"shared/chat/use"})
	rbacTestAssign(t, e, group, "chat-use-perm")
	claimsGroupClient := loginIdentitySession(t, e, "claims.user@example.test")
	status, allowedLoc := authorizePermissionTarget(t, e, claimsGroupClient, clientID, redirectURI, "allowed")
	if status != http.StatusFound || allowedLoc.Query().Get("code") == "" || allowedLoc.Query().Get("error") != "" {
		t.Fatalf("granted authorize status=%d location=%s", status, allowedLoc)
	}
}
