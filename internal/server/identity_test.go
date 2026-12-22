package server

import (
	"testing"
)

func TestManagedSystemIdentityLifecycleAndToken(t *testing.T) {
	e := newEnv(t)
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	st, body, _ := e.do("PUT", base, e.ownerToken, map[string]any{"spec": map[string]any{"storageGb": 10}, "plan": "small"}, nil)
	if st != 202 {
		t.Fatalf("resource=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/operations/"+body["operation"].(map[string]any)["uid"].(string)+"/run", e.ownerToken, nil, nil); st != 200 {
		t.Fatalf("run=%d %v", st, body)
	}
	if st, _, _ := e.do("GET", base+"/identity", e.ownerToken, nil, nil); st != 404 {
		t.Fatalf("identity before enable=%d", st)
	}
	st, id, _ := e.do("PUT", base+"/identity", e.ownerToken, nil, nil)
	if st != 201 || id["principalId"] == "" || id["clientId"] == "" || id["identityKey"] == "" || id["tenantId"] != e.ten.UID {
		t.Fatalf("enable=%d %v", st, id)
	}
	st, got, _ := e.do("GET", base+"/identity", e.ownerToken, nil, nil)
	if st != 200 || got["identityKey"] != nil || got["principalId"] != id["principalId"] {
		t.Fatalf("get=%d %v", st, got)
	}
	// wrong key rejected
	if st, _, _ := e.do("POST", "/api/v1/identity/token", "", map[string]string{"resourceUid": got["resourceUid"].(string), "key": "wrong"}, nil); st != 401 {
		t.Fatalf("wrong key=%d", st)
	}
	st, tok, _ := e.do("POST", "/api/v1/identity/token", "", map[string]string{"resourceUid": got["resourceUid"].(string), "key": id["identityKey"].(string)}, nil)
	if st != 200 || tok["access_token"] == "" {
		t.Fatalf("token=%d %v", st, tok)
	}
	miToken := tok["access_token"].(string)
	st, me, _ := e.do("GET", "/api/v1/me", miToken, nil, nil)
	if st != 200 || me["kind"] != "managed_identity" || me["uid"] != id["principalId"] {
		t.Fatalf("me=%d %v", st, me)
	}
	// MSI is a real RBAC principal: reader on tenant can read the resource.
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{"principalUid": id["principalId"].(string), "role": "reader", "scopeType": "tenant", "scopeUid": e.ten.UID}, nil); st != 201 {
		t.Fatalf("role=%d %v", st, body)
	}
	if st, body, _ := e.do("GET", base, miToken, nil, nil); st != 200 {
		t.Fatalf("reader get=%d %v", st, body)
	}
	if st, _, _ := e.do("PUT", base, miToken, map[string]any{"spec": map[string]any{"storageGb": 20}, "plan": "small"}, nil); st != 403 {
		t.Fatalf("reader write=%d", st)
	}
	if st, _, _ := e.do("DELETE", base+"/identity", e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete identity=%d", st)
	}
	if st, _, _ := e.do("GET", "/api/v1/me", miToken, nil, nil); st != 401 {
		t.Fatalf("token after delete=%d", st)
	}
}
