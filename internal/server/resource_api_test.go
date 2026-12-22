package server

import (
	"encoding/json"
	"net/http"
	"testing"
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
	if status != 200 || body["status"] != "Succeeded" {
		t.Fatalf("run=%d %v", status, body)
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
