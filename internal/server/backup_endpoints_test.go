package server

import (
	"strings"
	"testing"
)

func TestBackupEndpointsCreateListGetDelete(t *testing.T) {
	e := newEnv(t)
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	status, res, _ := e.do("PUT", base, e.ownerToken, map[string]any{"spec": map[string]any{"storageGb": 10}, "plan": "small"}, nil)
	if status != 202 {
		t.Fatalf("put=%d %v", status, res)
	}
	opID := res["operation"].(map[string]any)["uid"].(string)
	if status, out, _ := e.do("POST", "/api/v1/operations/"+opID+"/run", e.ownerToken, nil, nil); status != 200 || out["status"] != "Succeeded" {
		t.Fatalf("run=%d %v", status, out)
	}

	// Create a durable backup.
	status, body, _ := e.do("POST", base+"/backups", e.ownerToken, nil, nil)
	if status != 200 {
		t.Fatalf("backup create=%d %v", status, body)
	}
	backup := body["backup"].(map[string]any)
	backupUID := backup["uid"].(string)
	if backup["path"] == "" || backup["resourceUid"] == "" || backup["operationUid"] == "" {
		t.Fatalf("backup=%v", backup)
	}
	op := body["operation"].(map[string]any)
	if op["uid"] == "" || op["status"] != "Succeeded" {
		t.Fatalf("op=%v", op)
	}

	// List backups for the resource.
	status, list, _ := e.do("GET", base+"/backups", e.ownerToken, nil, nil)
	if status != 200 || !strings.Contains(mustJSON(list), backupUID) {
		t.Fatalf("list=%d %v", status, list)
	}

	// Get a single backup.
	status, got, _ := e.do("GET", base+"/backups/"+backupUID, e.ownerToken, nil, nil)
	if status != 200 || got["uid"] != backupUID {
		t.Fatalf("get=%d %v", status, got)
	}
	// Get an unknown backup is 404.
	if status, _, _ := e.do("GET", base+"/backups/missing", e.ownerToken, nil, nil); status != 404 {
		t.Fatalf("get missing=%d", status)
	}

	// Reader can list/read but not create/delete.
	if status, _, _ := e.do("GET", base+"/backups", e.readerToken, nil, nil); status != 200 {
		t.Fatalf("reader list=%d", status)
	}
	if status, _, _ := e.do("POST", base+"/backups", e.readerToken, nil, nil); status != 403 {
		t.Fatalf("reader create=%d", status)
	}
	if status, _, _ := e.do("DELETE", base+"/backups/"+backupUID, e.readerToken, nil, nil); status != 403 {
		t.Fatalf("reader delete=%d", status)
	}

	// Delete removes the artifact via the provider, then the row.
	status, _, _ = e.do("DELETE", base+"/backups/"+backupUID, e.ownerToken, nil, nil)
	if status != 204 {
		t.Fatalf("delete=%d", status)
	}
	if len(*e.deletedBackups) != 1 || !strings.HasSuffix((*e.deletedBackups)[0], "/latest.tar.gz") {
		t.Fatalf("deleted=%v", *e.deletedBackups)
	}
	// Get after delete is 404, and delete is idempotent (404 on missing).
	if status, _, _ := e.do("GET", base+"/backups/"+backupUID, e.ownerToken, nil, nil); status != 404 {
		t.Fatalf("get after delete=%d", status)
	}
	if status, _, _ := e.do("DELETE", base+"/backups/"+backupUID, e.ownerToken, nil, nil); status != 404 {
		t.Fatalf("double delete=%d", status)
	}
}
