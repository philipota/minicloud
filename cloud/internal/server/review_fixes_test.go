package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/auth"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func TestDisabledPrincipalInvalidatesWebSessionAndSSO(t *testing.T) {
	e := newEnv(t)
	st, user, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Session User", "email": "session@local.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user=%d %v", st, user)
	}
	uid := user["uid"].(string)
	rawSession, _, err := e.srv.webSessions.Create(auth.Principal{UID: uid, TenantUID: e.ten.UID, Kind: "user", Email: "session@local.test", Name: "Session User"})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("GET", e.ts.URL+"/api/v1/me", nil)
	req.AddCookie(&http.Cookie{Name: "minicloud_session", Value: rawSession})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("session before disable=%d", res.StatusCode)
	}
	if st, _, _ := e.do("PATCH", "/api/v1/tenants/acme/directory/users/"+uid, e.ownerToken, map[string]any{"disabled": true}, nil); st != 200 {
		t.Fatalf("disable=%d", st)
	}
	req, _ = http.NewRequest("GET", e.ts.URL+"/api/v1/me", nil)
	req.AddCookie(&http.Cookie{Name: "minicloud_session", Value: rawSession})
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("disabled session /me=%d, want 401", res.StatusCode)
	}
	q := url.Values{
		"client_id": {"minicloud-portal"}, "redirect_uri": {"http://127.0.0.1:19999/auth/callback"},
		"response_type": {"code"}, "scope": {"openid"}, "state": {"s1"},
		"code_challenge": {auth.PKCEChallenge("verifier-0123456789-0123456789-0123456789")}, "code_challenge_method": {"S256"},
	}
	req, _ = http.NewRequest("GET", e.ts.URL+"/identity/acme/v1/authorize?"+q.Encode(), nil)
	req.AddCookie(&http.Cookie{Name: "minicloud_session", Value: rawSession})
	noRedirect := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	res, err = noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode == http.StatusFound {
		t.Fatalf("disabled session still authorized SSO: redirect=%s", res.Header.Get("Location"))
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("authorize disabled session=%d, want login page 200", res.StatusCode)
	}
}

func TestRoleAssignmentAuditAndScopeResolution(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	st, proj, _ := e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	if st != 201 {
		t.Fatalf("project=%d %v", st, proj)
	}
	projectUID := proj["uid"].(string)
	_, me, _ := e.do("GET", "/api/v1/me", e.ownerToken, nil, nil)
	ownerUID := me["uid"].(string)
	st, assignment, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": ownerUID, "role": "reader", "scopeType": "project", "scopeUid": "prod",
	}, nil)
	if st != 201 {
		t.Fatalf("assignment=%d %v", st, assignment)
	}
	if assignment["scopeUid"] != projectUID {
		t.Fatalf("scopeUid=%v, want resolved project UID %s", assignment["scopeUid"], projectUID)
	}
	assignmentUID := assignment["uid"].(string)
	events, err := e.st.ListAudit(ctx, e.ten.UID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	foundCreate := false
	for _, ev := range events {
		if ev.Action == "roleAssignments.create" && ev.TargetUID == assignmentUID {
			foundCreate = true
		}
	}
	if !foundCreate {
		t.Fatalf("missing roleAssignments.create audit event: %+v", events)
	}
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/roleAssignments/"+assignmentUID, e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete assignment=%d", st)
	}
	events, _ = e.st.ListAudit(ctx, e.ten.UID, "", 100)
	foundDelete := false
	for _, ev := range events {
		if ev.Action == "roleAssignments.delete" && ev.TargetUID == assignmentUID {
			foundDelete = true
		}
	}
	if !foundDelete {
		t.Fatalf("missing roleAssignments.delete audit event: %+v", events)
	}
}

func TestDeleteGroupRemovesLegacyNamedAssignments(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, group, _ := e.do("POST", "/api/v1/tenants/acme/groups", e.ownerToken, map[string]string{"name": "admins"}, nil)
	raUID, _ := domain.NewUID()
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: raUID, PrincipalUID: "admins", Role: "owner", ScopeType: "tenant", ScopeUID: e.ten.UID, TenantUID: e.ten.UID}); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/groups/"+group["uid"].(string), e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete group=%d", st)
	}
	assignments, err := e.st.ListRoleAssignments(ctx, e.ten.UID)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range assignments {
		if a.UID == raUID || a.PrincipalUID == "admins" {
			t.Fatalf("legacy named assignment survived group delete: %+v", a)
		}
	}
}

func TestMeExposesPermissions(t *testing.T) {
	e := newEnv(t)
	st, me, _ := e.do("GET", "/api/v1/me", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("owner me=%d", st)
	}
	ownerPerms, ok := me["permissions"].(map[string]any)
	if !ok || ownerPerms["rbacManage"] != true || ownerPerms["settingsManage"] != true || ownerPerms["resourcesWrite"] != true || ownerPerms["vaultRead"] != true || ownerPerms["vaultWrite"] != true || ownerPerms["vaultReveal"] != true {
		t.Fatalf("owner permissions=%v", me["permissions"])
	}
	st, readerMe, _ := e.do("GET", "/api/v1/me", e.readerToken, nil, nil)
	if st != 200 {
		t.Fatalf("reader me=%d", st)
	}
	readerPerms, ok := readerMe["permissions"].(map[string]any)
	if !ok || readerPerms["rbacManage"] != false || readerPerms["resourcesWrite"] != false || readerPerms["resourcesRead"] != true || readerPerms["vaultRead"] != true || readerPerms["vaultWrite"] != false || readerPerms["vaultReveal"] != false {
		t.Fatalf("reader permissions=%v", readerMe["permissions"])
	}
	_ = strings.TrimSpace
}
