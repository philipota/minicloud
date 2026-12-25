package server

import (
	"testing"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

func createServiceToken(t *testing.T, e *testEnv, name, role string) string {
	t.Helper()
	p := "/api/v1/tenants/acme"
	st, sp, _ := e.do("POST", p+"/servicePrincipals", e.ownerToken, map[string]string{"name": name}, nil)
	if st != 201 || sp == nil {
		t.Fatalf("create service principal %s: %d %v", name, st, sp)
	}
	clientID, _ := sp["clientId"].(string)
	if role != "" {
		if st, body, _ := e.do("POST", p+"/roleAssignments", e.ownerToken, map[string]string{
			"principalUid": clientID, "role": role, "scopeType": "tenant", "scopeUid": e.ten.UID,
		}, nil); st != 201 {
			t.Fatalf("assign role %s: %d %v", role, st, body)
		}
	}
	_, tok, _ := e.do("POST", "/api/v1/auth/token", "", map[string]string{"clientId": clientID, "clientSecret": sp["clientSecret"].(string)}, nil)
	access, _ := tok["access_token"].(string)
	if access == "" {
		t.Fatal("empty service principal token")
	}
	return access
}

func TestFederatedCredentialRequiresIdentityAdmin(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.PublicURL = e.ts.URL
	p := "/api/v1/tenants/acme"
	st, ua, _ := e.do("POST", p+"/userAssignedIdentities", e.ownerToken, map[string]string{"name": "deployer"}, nil)
	if st != 201 {
		t.Fatalf("uai=%d %v", st, ua)
	}
	contributor := createServiceToken(t, e, "contribf", "contributor")
	body := map[string]any{"name": "ci", "issuer": "https://issuer.example.test", "subject": "attacker", "audiences": []string{"api://minicloud/all"}}
	if st, resp, _ := e.do("POST", p+"/userAssignedIdentities/deployer/federatedIdentityCredentials", contributor, body, nil); st != 403 {
		t.Fatalf("contributor federated create=%d %v", st, resp)
	}
	st, cred, _ := e.do("POST", p+"/userAssignedIdentities/deployer/federatedIdentityCredentials", e.ownerToken, body, nil)
	if st != 201 {
		t.Fatalf("owner federated create=%d %v", st, cred)
	}
	if st, _, _ := e.do("DELETE", p+"/userAssignedIdentities/deployer/federatedIdentityCredentials/ci", contributor, nil, nil); st != 403 {
		t.Fatalf("contributor federated delete=%d", st)
	}
}

func TestManagedIdentityPrivilegedActionsBlockedThroughGroups(t *testing.T) {
	e := newEnv(t)
	p := "/api/v1/tenants/acme"
	_, ua, _ := e.do("POST", p+"/userAssignedIdentities", e.ownerToken, map[string]string{"name": "worker"}, nil)
	principalUID, _ := ua["principalId"].(string)
	_, group, _ := e.do("POST", p+"/groups", e.ownerToken, map[string]string{"name": "admins"}, nil)
	groupUID, _ := group["uid"].(string)
	if st, _, _ := e.do("POST", p+"/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": groupUID, "role": "owner", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 201 {
		t.Fatalf("owner assignment to group=%d", st)
	}
	if st, _, _ := e.do("POST", p+"/groups/"+groupUID+"/members", e.ownerToken, map[string]string{"principalUid": principalUID}, nil); st != 201 {
		t.Fatalf("group member add=%d", st)
	}
	pn := auth.Principal{UID: principalUID, Kind: "managed_identity", TenantUID: e.ten.UID}
	scope := rbac.Scope{Type: domain.ScopeTenant, TenantUID: e.ten.UID}
	if e.srv.allowed(pn, rbac.ActionRBACManage, scope) {
		t.Fatal("managed identity inherited rbac/manage through group")
	}
	if !e.srv.allowed(pn, rbac.ActionResourcesRead, scope) {
		t.Fatal("reader action should remain allowed")
	}
}

func TestProjectAndGroupDeletionRejectsLockedResources(t *testing.T) {
	e := newEnv(t)
	p := "/api/v1/tenants/acme"
	e.do("POST", p+"/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", p+"/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	base := p + "/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	if st, body, _ := e.do("PUT", base, e.ownerToken, map[string]any{"plan": "small", "spec": map[string]any{"storageGb": 10}}, nil); st != 202 {
		t.Fatalf("resource=%d %v", st, body)
	}
	_, res, _ := e.do("GET", base, e.ownerToken, nil, nil)
	uid, _ := res["uid"].(string)
	if st, _, _ := e.do("PUT", p+"/projects/prod/resourceGroups/data/resources/"+uid+"/locks/keep", e.ownerToken, map[string]string{"kind": "CanNotDelete"}, nil); st != 201 {
		t.Fatalf("lock=%d", st)
	}
	if st, body, _ := e.do("DELETE", p+"/projects/prod/resourceGroups/data", e.ownerToken, nil, nil); st != 409 {
		t.Fatalf("locked group delete=%d %v", st, body)
	}
	if st, body, _ := e.do("DELETE", p+"/projects/prod", e.ownerToken, nil, nil); st != 409 {
		t.Fatalf("lock project delete=%d %v", st, body)
	}
	if st, _, _ := e.do("GET", base, e.ownerToken, nil, nil); st != 200 {
		t.Fatalf("resource after refused delete=%d", st)
	}
}

func TestResourceHostUniqueness(t *testing.T) {
	e := newEnv(t)
	p := "/api/v1/tenants/acme"
	e.do("POST", p+"/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", p+"/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "apps"}, nil)
	base := p + "/projects/prod/resourceGroups/apps/providers/db/postgresql/"
	spec := map[string]any{"storageGb": 10, "exposure": "public", "host": "App.Customer-A.example.test."}
	if st, body, _ := e.do("PUT", base+"first", e.ownerToken, map[string]any{"plan": "small", "spec": spec}, nil); st != 202 {
		t.Fatalf("first host=%d %v", st, body)
	}
	if st, body, _ := e.do("PUT", base+"second", e.ownerToken, map[string]any{"plan": "small", "spec": map[string]any{"storageGb": 10, "exposure": "public", "host": "app.customer-a.example.test"}}, nil); st != 409 || body["error"] == nil {
		t.Fatalf("duplicate host=%d %v", st, body)
	}
}
