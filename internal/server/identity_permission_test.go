package server

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/auth"
)

func createPermissionTestUser(t *testing.T, e *testEnv, name, email string) string {
	t.Helper()
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": name, "email": email, "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user %s=%d %v", name, st, created)
	}
	return created["uid"].(string)
}

func createPermissionTestRole(t *testing.T, e *testEnv, name string, permissions []string) {
	t.Helper()
	if st, body, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{
		"name": name, "permissions": permissions,
	}, nil); st != 201 && st != 409 {
		t.Fatalf("create role %s=%d %v", name, st, body)
	}
}

func assignPermissionTestRole(t *testing.T, e *testEnv, principalUID, role string) {
	t.Helper()
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": principalUID, "role": role, "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 201 {
		t.Fatalf("assign role %s=%d %v", role, st, body)
	}
}

func loginIdentitySession(t *testing.T, e *testEnv, identifier string) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	verifier, _ := auth.NewRandomToken(32)
	q := url.Values{
		"client_id": {"minicloud-portal"}, "redirect_uri": {"http://127.0.0.1:19999/auth/callback"},
		"response_type": {"code"}, "scope": {"openid profile email groups"}, "state": {"login"},
		"code_challenge": {auth.PKCEChallenge(verifier)}, "code_challenge_method": {"S256"},
	}
	res, err := client.Get(e.ts.URL + "/identity/acme/v1/authorize?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("identity login page=%d body=%s", res.StatusCode, page)
	}
	hiddenRE := regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)"`)
	form := url.Values{}
	for _, match := range hiddenRE.FindAllStringSubmatch(string(page), -1) {
		form.Set(match[1], match[2])
	}
	form.Set("identifier", identifier)
	form.Set("password", "password123")
	res, err = client.PostForm(e.ts.URL+"/identity/acme/v1/authorize", form)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound || !strings.Contains(res.Header.Get("Location"), "code=") {
		t.Fatalf("identity login=%d location=%q body=%s", res.StatusCode, res.Header.Get("Location"), body)
	}
	return client
}

func authorizePermissionTarget(t *testing.T, e *testEnv, client *http.Client, clientID, redirectURI, state string) (int, *url.URL) {
	t.Helper()
	q := url.Values{
		"client_id": {clientID}, "redirect_uri": {redirectURI}, "response_type": {"code"},
		"scope": {"openid profile email groups"}, "state": {state},
	}
	res, err := client.Get(e.ts.URL + "/identity/acme/v1/authorize?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	loc, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatalf("authorize location=%q status=%d body=%s err=%v", res.Header.Get("Location"), res.StatusCode, body, err)
	}
	return res.StatusCode, loc
}

func createPermissionTestApp(t *testing.T, e *testEnv, name, redirectURI, requiredPermission string, trusted bool) string {
	t.Helper()
	payload := map[string]any{
		"name": name, "public": false, "trusted": trusted,
		"redirectUris": []string{redirectURI}, "scopes": []string{"openid", "profile", "email", "groups"},
	}
	if requiredPermission != "" {
		payload["requiredPermission"] = requiredPermission
	}
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/applications", e.ownerToken, payload, nil)
	if st != 201 {
		t.Fatalf("create app %s=%d %v", name, st, created)
	}
	return created["application"].(map[string]any)["clientId"].(string)
}

func TestApplicationRequiredPermissionPersistsValidatesAndEnforcesOIDC(t *testing.T) {
	e := newEnv(t)
	redirectURI := "https://drive.example.test/api/auth/oidc/callback"

	// Invalid permissions are rejected at create and patch time.
	st, body, _ := e.do("POST", "/api/v1/tenants/acme/applications", e.ownerToken, map[string]any{
		"name": "Invalid Permission", "redirectUris": []string{redirectURI}, "requiredPermission": "does/not/exist",
	}, nil)
	if st != 422 {
		t.Fatalf("invalid requiredPermission create=%d %v", st, body)
	}

	st, created, _ := e.do("POST", "/api/v1/tenants/acme/applications", e.ownerToken, map[string]any{
		"name": "Drive SSO", "public": false, "trusted": true,
		"redirectUris": []string{redirectURI}, "scopes": []string{"openid", "profile", "email", "groups"},
		"requiredPermission": "shared/drive/use",
	}, nil)
	if st != 201 {
		t.Fatalf("create restricted app=%d %v", st, created)
	}
	app := created["application"].(map[string]any)
	if app["requiredPermission"] != "shared/drive/use" {
		t.Fatalf("created requiredPermission=%v", app["requiredPermission"])
	}
	clientID := app["clientId"].(string)
	base := "/api/v1/tenants/acme/applications/" + clientID
	_, got, _ := e.do("GET", base, e.ownerToken, nil, nil)
	if got["requiredPermission"] != "shared/drive/use" {
		t.Fatalf("persisted requiredPermission=%v", got["requiredPermission"])
	}
	if st, body, _ := e.do("PATCH", base, e.ownerToken, map[string]any{"requiredPermission": "shared/git/use"}, nil); st != 200 || body["application"].(map[string]any)["requiredPermission"] != "shared/git/use" {
		t.Fatalf("patch requiredPermission=%d %v", st, body)
	}
	if st, _, _ := e.do("PATCH", base, e.ownerToken, map[string]any{"requiredPermission": "does/not/exist"}, nil); st != 422 {
		t.Fatalf("invalid requiredPermission patch=%d", st)
	}
	if st, body, _ := e.do("PATCH", base, e.ownerToken, map[string]any{"requiredPermission": ""}, nil); st != 200 || body["application"].(map[string]any)["requiredPermission"] != "" {
		t.Fatalf("clear requiredPermission=%d %v", st, body)
	}
	if st, body, _ := e.do("PATCH", base, e.ownerToken, map[string]any{"requiredPermission": "shared/drive/use"}, nil); st != 200 || body["application"].(map[string]any)["requiredPermission"] != "shared/drive/use" {
		t.Fatalf("restore requiredPermission=%d %v", st, body)
	}

	// An application without requiredPermission stays unchanged for a user with no shared permission.
	openApp := createPermissionTestApp(t, e, "Open App", "https://open.example.test/callback", "", true)
	openRedirect := "https://open.example.test/callback"

	// User with no shared permission is denied before any code is issued.
	noPermUID := createPermissionTestUser(t, e, "No Perm", "noperm@local.test")
	_ = noPermUID
	noPermClient := loginIdentitySession(t, e, "noperm@local.test")
	status, loc := authorizePermissionTarget(t, e, noPermClient, clientID, redirectURI, "state-denied")
	if status != http.StatusFound || loc.Query().Get("error") != "access_denied" || loc.Query().Get("state") != "state-denied" || loc.Query().Get("code") != "" {
		t.Fatalf("missing permission authorize status=%d location=%s", status, loc)
	}
	status, loc = authorizePermissionTarget(t, e, noPermClient, openApp, openRedirect, "state-open")
	if status != http.StatusFound || loc.Query().Get("code") == "" || loc.Query().Get("error") != "" {
		t.Fatalf("unrestricted app authorize status=%d location=%s", status, loc)
	}

	// Permission granted through group -> custom role allows the code.
	driveUID := createPermissionTestUser(t, e, "Drive User", "driveperm@local.test")
	createPermissionTestRole(t, e, "drive-users-role", []string{"shared/drive/use"})
	st, group, _ := e.do("POST", "/api/v1/tenants/acme/groups", e.ownerToken, map[string]string{"name": "drive-users"}, nil)
	if st != 201 && st != 409 {
		t.Fatalf("create drive-users group=%d %v", st, group)
	}
	groupUID := group["uid"].(string)
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/groups/"+groupUID+"/members", e.ownerToken, map[string]string{"principalUid": driveUID}, nil); st != 201 {
		t.Fatalf("add drive user member=%d %v", st, body)
	}
	assignPermissionTestRole(t, e, groupUID, "drive-users-role")
	driveClient := loginIdentitySession(t, e, "driveperm@local.test")
	status, loc = authorizePermissionTarget(t, e, driveClient, clientID, redirectURI, "state-allowed")
	if status != http.StatusFound || loc.Query().Get("code") == "" || loc.Query().Get("state") != "state-allowed" || loc.Query().Get("error") != "" {
		t.Fatalf("permission present authorize status=%d location=%s", status, loc)
	}

	// Removing the group membership blocks the direct authorize URL even with an existing session.
	if st, body, _ := e.do("DELETE", "/api/v1/tenants/acme/groups/"+groupUID+"/members/"+driveUID, e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("remove drive user member=%d %v", st, body)
	}
	status, loc = authorizePermissionTarget(t, e, driveClient, clientID, redirectURI, "state-revoked")
	if status != http.StatusFound || loc.Query().Get("error") != "access_denied" || loc.Query().Get("code") != "" {
		t.Fatalf("removed permission authorize status=%d location=%s", status, loc)
	}

	// Owner/admin with all permissions still passes.
	adminUID := createPermissionTestUser(t, e, "Admin User", "adminperm@local.test")
	st, admins, _ := e.do("POST", "/api/v1/tenants/acme/groups", e.ownerToken, map[string]string{"name": "admins"}, nil)
	if st != 201 && st != 409 {
		t.Fatalf("create admins group=%d %v", st, admins)
	}
	adminsUID := admins["uid"].(string)
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/groups/"+adminsUID+"/members", e.ownerToken, map[string]string{"principalUid": adminUID}, nil); st != 201 {
		t.Fatalf("add admin member=%d %v", st, body)
	}
	assignPermissionTestRole(t, e, adminsUID, "owner")
	adminClient := loginIdentitySession(t, e, "adminperm@local.test")
	status, loc = authorizePermissionTarget(t, e, adminClient, clientID, redirectURI, "state-admin")
	if status != http.StatusFound || loc.Query().Get("code") == "" || loc.Query().Get("error") != "" {
		t.Fatalf("admin authorize status=%d location=%s", status, loc)
	}
}
