package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/catalog"
)

func TestResourceAPIAsyncLocksAndSecrets(t *testing.T) {
	e := newEnv(t)
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data"
	status, body, hdr := e.do("PUT", base+"/providers/db/postgresql/orders", e.ownerToken, map[string]any{"spec": map[string]any{"storageGb": 10}, "plan": "small"}, nil)
	if status != 202 || hdr.Get("Location") == "" {
		t.Fatalf("put=%d %v", status, body)
	}
	op := body["operation"].(map[string]any)
	opID := op["uid"].(string)
	status, body, _ = e.do("POST", "/api/v1/operations/"+opID+"/run", e.ownerToken, nil, nil)
	if status != 202 {
		t.Fatalf("run=%d %v", status, body)
	}
	if body = e.waitOperationTerminal(opID); body["status"] != "Succeeded" {
		t.Fatalf("run terminal=%v", body)
	}
	status, res, _ := e.do("GET", base+"/providers/db/postgresql/orders", e.ownerToken, nil, nil)
	if status != 200 || res["status"].(map[string]any)["provisioningState"] != "Succeeded" {
		t.Fatalf("get=%d %v", status, res)
	}
	uid := res["uid"].(string)
	// create secret used by fake provider ref
	if _, err := e.sec.Put(t.Context(), e.ten.UID, "orders", "secret://orders/password", []byte("s3cret")); err != nil {
		t.Fatal(err)
	}
	status, sec, _ := e.do("POST", base+"/providers/db/postgresql/orders/secrets/password/reveal", e.ownerToken, nil, nil)
	if status != 200 || sec["value"] != "s3cret" {
		t.Fatalf("reveal=%d %v", status, sec)
	}
	if status, _, _ = e.do("POST", base+"/providers/db/postgresql/orders/secrets/password/reveal", e.readerToken, nil, nil); status != 403 {
		t.Fatalf("reader reveal=%d", status)
	}
	status, _, _ = e.do("PUT", base+"/locks/keep", e.ownerToken, map[string]string{"kind": "CanNotDelete"}, nil)
	if status != 201 {
		t.Fatalf("lock=%d", status)
	}
	if status, _, _ = e.do("DELETE", base+"/providers/db/postgresql/orders", e.ownerToken, nil, nil); status != 409 {
		t.Fatalf("locked delete=%d", status)
	}
	if status, _, _ = e.do("DELETE", base+"/locks/keep", e.ownerToken, nil, nil); status != 204 {
		t.Fatalf("unlock=%d", status)
	}
	status, opb, _ := e.do("DELETE", base+"/providers/db/postgresql/orders", e.ownerToken, nil, nil)
	if status != 202 {
		t.Fatalf("delete=%d %v", status, opb)
	}
	raw, _ := json.Marshal(sec)
	_ = raw
	_ = http.StatusOK
	_ = uid
}

func TestLockListResourceScopeAndEnforcement(t *testing.T) {
	e := newEnv(t)
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data"

	// Group-scope lock: create, list, get.
	if status, _, _ := e.do("PUT", base+"/locks/keep", e.ownerToken, map[string]string{"kind": "CanNotDelete"}, nil); status != 201 {
		t.Fatalf("group lock put=%d", status)
	}
	status, list, _ := e.do("GET", base+"/locks", e.ownerToken, nil, nil)
	if status != 200 || !strings.Contains(mustJSON(list), `"name":"keep"`) {
		t.Fatalf("locks list=%d %v", status, list)
	}
	status, one, _ := e.do("GET", base+"/locks/keep", e.ownerToken, nil, nil)
	if status != 200 || one["name"] != "keep" || one["scopeType"] != "resource_group" || one["scopeUid"] == "" {
		t.Fatalf("lock get=%d %v", status, one)
	}
	if status, _, _ := e.do("GET", base+"/locks/missing", e.ownerToken, nil, nil); status != 404 {
		t.Fatalf("lock get missing=%d", status)
	}
	// reader can list locks (resources/read) but not manage them.
	if status, _, _ := e.do("GET", base+"/locks", e.readerToken, nil, nil); status != 200 {
		t.Fatalf("reader locks list=%d", status)
	}
	if status, _, _ := e.do("PUT", base+"/locks/x", e.readerToken, map[string]string{"kind": "ReadOnly"}, nil); status != 403 {
		t.Fatalf("reader lock put=%d", status)
	}
	// Group lock delete is idempotent.
	if status, _, _ := e.do("DELETE", base+"/locks/keep", e.ownerToken, nil, nil); status != 204 {
		t.Fatalf("group lock delete=%d", status)
	}
	if status, _, _ := e.do("DELETE", base+"/locks/keep", e.ownerToken, nil, nil); status != 204 {
		t.Fatalf("group lock idempotent delete=%d", status)
	}

	// Create a resource to exercise resource-scope locks.
	status, resBody, _ := e.do("PUT", base+"/providers/db/postgresql/orders", e.ownerToken, map[string]any{"spec": map[string]any{"storageGb": 10}, "plan": "small"}, nil)
	if status != 202 {
		t.Fatalf("resource put=%d %v", status, resBody)
	}
	opID := resBody["operation"].(map[string]any)["uid"].(string)
	if out := e.runOperationAndWait(opID); out["status"] != "Succeeded" {
		t.Fatalf("operation run=%v", out)
	}
	status, res, _ := e.do("GET", base+"/providers/db/postgresql/orders", e.ownerToken, nil, nil)
	if status != 200 {
		t.Fatalf("resource get=%d %v", status, res)
	}
	uid := res["uid"].(string)

	// Resource-scope lock.
	status, lock, _ := e.do("PUT", base+"/resources/"+uid+"/locks/freeze", e.ownerToken, map[string]string{"kind": "CanNotDelete"}, nil)
	if status != 201 || lock["scopeType"] != "resource" || lock["scopeUid"] != uid {
		t.Fatalf("resource lock put=%d %v", status, lock)
	}
	// Enforcement: resource delete blocked by resource-scope lock.
	if status, _, _ := e.do("DELETE", base+"/providers/db/postgresql/orders", e.ownerToken, nil, nil); status != 409 {
		t.Fatalf("resource locked delete=%d", status)
	}
	// Lock on a resource UID outside this group resolves to 404.
	if status, _, _ := e.do("PUT", base+"/resources/other-uid/locks/z", e.ownerToken, map[string]string{"kind": "ReadOnly"}, nil); status != 404 {
		t.Fatalf("resource lock wrong uid=%d", status)
	}
	// Resource lock delete is idempotent.
	if status, _, _ := e.do("DELETE", base+"/resources/"+uid+"/locks/freeze", e.ownerToken, nil, nil); status != 204 {
		t.Fatalf("resource lock delete=%d", status)
	}
	if status, _, _ := e.do("DELETE", base+"/resources/"+uid+"/locks/freeze", e.ownerToken, nil, nil); status != 204 {
		t.Fatalf("resource lock idempotent delete=%d", status)
	}
	// Delete succeeds after unlock.
	if status, _, _ := e.do("DELETE", base+"/providers/db/postgresql/orders", e.ownerToken, nil, nil); status != 202 {
		t.Fatalf("resource delete after unlock=%d", status)
	}
}

func TestResourceScopeLockReadRoutes(t *testing.T) {
	e := newEnv(t)
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data"

	// Create a resource to target with resource-scope locks.
	status, resBody, _ := e.do("PUT", base+"/providers/db/postgresql/orders", e.ownerToken, map[string]any{"spec": map[string]any{"storageGb": 10}, "plan": "small"}, nil)
	if status != 202 {
		t.Fatalf("resource put=%d %v", status, resBody)
	}
	opID := resBody["operation"].(map[string]any)["uid"].(string)
	if out := e.runOperationAndWait(opID); out["status"] != "Succeeded" {
		t.Fatalf("operation run=%v", out)
	}
	status, res, _ := e.do("GET", base+"/providers/db/postgresql/orders", e.ownerToken, nil, nil)
	if status != 200 {
		t.Fatalf("resource get=%d %v", status, res)
	}
	uid := res["uid"].(string)

	// A group-scoped lock must not leak into the resource-scope list.
	if status, _, _ := e.do("PUT", base+"/locks/group-only", e.ownerToken, map[string]string{"kind": "CanNotDelete"}, nil); status != 201 {
		t.Fatalf("group lock put=%d", status)
	}
	if status, _, _ := e.do("PUT", base+"/resources/"+uid+"/locks/freeze", e.ownerToken, map[string]string{"kind": "ReadOnly"}, nil); status != 201 {
		t.Fatalf("resource lock freeze put=%d", status)
	}
	if status, _, _ := e.do("PUT", base+"/resources/"+uid+"/locks/keep", e.ownerToken, map[string]string{"kind": "CanNotDelete"}, nil); status != 201 {
		t.Fatalf("resource lock keep put=%d", status)
	}

	// Resource-scope lock list returns only locks for that resource.
	status, list, _ := e.do("GET", base+"/resources/"+uid+"/locks", e.ownerToken, nil, nil)
	if status != 200 {
		t.Fatalf("resource locks list=%d %v", status, list)
	}
	items := list["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("resource locks list len=%d %v", len(items), list)
	}
	for _, raw := range items {
		lock := raw.(map[string]any)
		if lock["scopeType"] != "resource" || lock["scopeUid"] != uid || lock["name"] == "group-only" {
			t.Fatalf("unexpected resource lock in list: %v", lock)
		}
	}

	// Single resource-scope lock get.
	status, one, _ := e.do("GET", base+"/resources/"+uid+"/locks/freeze", e.ownerToken, nil, nil)
	if status != 200 || one["name"] != "freeze" || one["kind"] != "ReadOnly" || one["scopeType"] != "resource" || one["scopeUid"] != uid {
		t.Fatalf("resource lock get=%d %v", status, one)
	}
	if status, _, _ := e.do("GET", base+"/resources/"+uid+"/locks/missing", e.ownerToken, nil, nil); status != 404 {
		t.Fatalf("resource lock get missing=%d", status)
	}
	// A lock name that only exists at group scope is not visible at resource scope.
	if status, _, _ := e.do("GET", base+"/resources/"+uid+"/locks/group-only", e.ownerToken, nil, nil); status != 404 {
		t.Fatalf("group lock visible at resource scope=%d", status)
	}
	// Unknown resource in this group is 404 for list and get.
	if status, _, _ := e.do("GET", base+"/resources/other-uid/locks", e.ownerToken, nil, nil); status != 404 {
		t.Fatalf("resource lock list wrong uid=%d", status)
	}
	if status, _, _ := e.do("GET", base+"/resources/other-uid/locks/freeze", e.ownerToken, nil, nil); status != 404 {
		t.Fatalf("resource lock get wrong uid=%d", status)
	}

	// Reader has resources/read and can read/list resource-scope locks.
	if status, _, _ := e.do("GET", base+"/resources/"+uid+"/locks", e.readerToken, nil, nil); status != 200 {
		t.Fatalf("reader resource locks list=%d", status)
	}
	if status, _, _ := e.do("GET", base+"/resources/"+uid+"/locks/freeze", e.readerToken, nil, nil); status != 200 {
		t.Fatalf("reader resource lock get=%d", status)
	}
	// A principal with no read permission is forbidden.
	stranger, _ := e.st.UpsertUserBySubject(t.Context(), e.ten.UID, "stranger", "s@example.test", "Stranger", nil)
	strangerToken, _, _ := e.srv.deps.Tokens.Generate(t.Context(), stranger.UID, time.Hour)
	if status, _, _ := e.do("GET", base+"/resources/"+uid+"/locks", strangerToken, nil, nil); status != 403 {
		t.Fatalf("forbidden resource locks list=%d", status)
	}
	if status, _, _ := e.do("GET", base+"/resources/"+uid+"/locks/freeze", strangerToken, nil, nil); status != 403 {
		t.Fatalf("forbidden resource lock get=%d", status)
	}
}

func TestSpecValidationAPIRejectsUnknownProperty(t *testing.T) {
	e := newEnv(t)
	if err := e.srv.deps.Catalog.Register(catalog.ResourceType{
		Provider: "db", Kind: "strict", Name: "Strict DB",
		Plans:      []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 10}},
		SpecSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"storageGb":{"type":"integer","minimum":1}}}`),
	}); err != nil {
		t.Fatal(err)
	}
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	path := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/strict/item"
	status, body, _ := e.do("PUT", path, e.ownerToken, map[string]any{"plan": "small", "spec": map[string]any{"storageGb": 10, "bogus": true}}, nil)
	if status != 422 || !strings.Contains(strings.ToLower(mustJSON(body)), "bogus") {
		t.Fatalf("unknown property put=%d body=%s", status, mustJSON(body))
	}
	status, body, _ = e.do("PUT", path, e.ownerToken, map[string]any{"plan": "small", "spec": map[string]any{"storageGb": 10}}, nil)
	if status != 202 {
		t.Fatalf("valid property put=%d body=%s", status, mustJSON(body))
	}
}
