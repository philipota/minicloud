package server

import (
	"strings"
	"testing"
)

func TestDatabaseCredentialLeaseIssueListRevoke(t *testing.T) {
	e := newEnv(t)
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil); st != 201 {
		t.Fatalf("project=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil); st != 201 {
		t.Fatalf("group=%d %v", st, body)
	}
	resPath := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	st, body, _ := e.do("PUT", resPath, e.ownerToken, map[string]any{"plan": "small", "spec": map[string]any{"storageGb": 10}}, nil)
	if st != 202 {
		t.Fatalf("resource put=%d %v", st, body)
	}
	op := body["operation"].(map[string]any)
	if st, body, _ := e.do("POST", "/api/v1/operations/"+op["uid"].(string)+"/run", e.ownerToken, nil, nil); st != 200 {
		t.Fatalf("run operation=%d %v", st, body)
	}
	issuePath := resPath + "/credentials:issue"
	if st, _, _ := e.do("POST", issuePath, e.readerToken, map[string]any{"user": "app", "ttlSeconds": 600}, nil); st != 403 {
		t.Fatalf("reader credential issue=%d", st)
	}
	st, issued, _ := e.do("POST", issuePath, e.ownerToken, map[string]any{"user": "app", "ttlSeconds": 600}, nil)
	if st != 201 || issued["password"] == nil || issued["lease"] == nil {
		t.Fatalf("issue=%d %v", st, issued)
	}
	password := issued["password"].(string)
	lease := issued["lease"].(map[string]any)
	leaseUID := lease["uid"].(string)
	if password == "" || lease["secretRef"] == password || lease["status"] != "active" {
		t.Fatalf("lease=%v", lease)
	}
	// List never exposes password/plaintext.
	st, list, _ := e.do("GET", resPath+"/credentials", e.ownerToken, nil, nil)
	if st != 200 || len(list["items"].([]any)) != 1 || strings.Contains(mustJSON(list), password) {
		t.Fatalf("list=%d %v", st, list)
	}
	// Duplicate active lease conflicts.
	if st, _, _ := e.do("POST", issuePath, e.ownerToken, map[string]any{"user": "app", "ttlSeconds": 600}, nil); st != 409 {
		t.Fatalf("duplicate issue status=%d", st)
	}
	// Audit records metadata without password.
	_, audit, _ := e.do("GET", "/api/v1/tenants/acme/projects/prod/audit", e.ownerToken, nil, nil)
	if strings.Contains(mustJSON(audit), password) {
		t.Fatalf("audit leaked password: %v", audit)
	}
	if st, _, _ := e.do("DELETE", resPath+"/credentials/"+leaseUID, e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("revoke status=%d", st)
	}
	_, list, _ = e.do("GET", resPath+"/credentials", e.ownerToken, nil, nil)
	if !strings.Contains(mustJSON(list), `"status":"revoked"`) {
		t.Fatalf("lease not revoked: %v", list)
	}
}
