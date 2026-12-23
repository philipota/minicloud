package main

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// TestResourceBackupLifecycle covers create/read/drift/delete/retain/import
// and trigger ForceNew for minicloud_resource_backup.
func TestResourceBackupLifecycle(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_resource_backup"]
	if res == nil {
		t.Fatal("missing resource minicloud_resource_backup")
	}
	if !res.Schema["triggers"].ForceNew {
		t.Fatal("backup triggers must be ForceNew")
	}
	if s := res.Schema["retain_on_destroy"]; s == nil || s.Default != false {
		t.Fatalf("backup retain_on_destroy schema=%+v", s)
	}
	for _, field := range []string{"backup_uid", "path", "size_bytes", "created_at"} {
		if s := res.Schema[field]; s == nil || !s.Computed {
			t.Fatalf("backup %s schema=%+v", field, s)
		}
	}

	var mu sync.Mutex
	gone := false
	createCalls := 0
	deleteCalls := 0
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders/backups"
	backup := map[string]any{
		"uid": "bk-1", "tenantUid": "ten-1", "projectUid": "p1", "resourceUid": "res-1",
		"operationUid": "op-1", "path": "/var/lib/minicloud/backups/res-1/bk-1.tar.gz",
		"sizeBytes": 42, "createdAt": "2026-12-23T10:00:00Z",
	}
	mux := http.NewServeMux()
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(t, w, 405, map[string]any{})
			return
		}
		mu.Lock()
		createCalls++
		mu.Unlock()
		writeJSON(t, w, 200, map[string]any{
			"backup":    backup,
			"operation": map[string]any{"uid": "op-1", "status": "Succeeded"},
		})
	})
	mux.HandleFunc(base+"/bk-1", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if gone {
			writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "sauvegarde introuvable"}})
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(t, w, 200, backup)
		case http.MethodDelete:
			deleteCalls++
			gone = true
			w.WriteHeader(http.StatusNoContent)
		}
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"project": "prod", "resource_group": "data", "provider_type": "db", "type": "postgresql", "name": "orders",
		"triggers": map[string]any{"reason": "first"},
	})
	if diags := res.CreateContext(ctx, d, meta); diags.HasError() || d.Id() != "bk-1" || d.Get("backup_uid") != "bk-1" || d.Get("size_bytes") != 42 {
		t.Fatalf("backup create id=%q uid=%q size=%v diags=%v", d.Id(), d.Get("backup_uid"), d.Get("size_bytes"), diags)
	}
	if d.Get("path") != "/var/lib/minicloud/backups/res-1/bk-1.tar.gz" || d.Get("created_at") == "" {
		t.Fatalf("backup outputs path=%q created_at=%q", d.Get("path"), d.Get("created_at"))
	}
	if createCalls != 1 {
		t.Fatalf("backup create calls=%d", createCalls)
	}

	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "bk-1" || d.Get("backup_uid") != "bk-1" {
		t.Fatalf("backup read id=%q diags=%v", d.Id(), diags)
	}
	mu.Lock()
	gone = true
	mu.Unlock()
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "" {
		t.Fatalf("backup drift id=%q diags=%v", d.Id(), diags)
	}

	// Import reconstructs coordinates and ID from the path.
	mu.Lock()
	gone = false
	mu.Unlock()
	imp := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	imp.SetId("prod/data/db/postgresql/orders/bk-1")
	imported, err := res.Importer.StateContext(ctx, imp, meta)
	if err != nil || len(imported) != 1 || imported[0].Id() != "bk-1" || imported[0].Get("name") != "orders" || imported[0].Get("provider_type") != "db" {
		t.Fatalf("backup import err=%v len=%d id=%q", err, len(imported), imp.Id())
	}
	if diags := res.ReadContext(ctx, imported[0], meta); diags.HasError() || imported[0].Get("path") == "" {
		t.Fatalf("backup import read diags=%v path=%q", diags, imported[0].Get("path"))
	}

	// Delete removes the artifact, then is idempotent.
	del := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"project": "prod", "resource_group": "data", "provider_type": "db", "type": "postgresql", "name": "orders",
	})
	del.SetId("bk-1")
	if diags := res.DeleteContext(ctx, del, meta); diags.HasError() {
		t.Fatalf("backup delete diags=%v", diags)
	}
	if diags := res.DeleteContext(ctx, del, meta); diags.HasError() {
		t.Fatalf("backup second delete diags=%v", diags)
	}
	if deleteCalls != 1 {
		t.Fatalf("backup delete calls=%d", deleteCalls)
	}

	// retain_on_destroy keeps the backup artifact.
	mu.Lock()
	gone = false
	mu.Unlock()
	retain := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"project": "prod", "resource_group": "data", "provider_type": "db", "type": "postgresql", "name": "orders",
		"retain_on_destroy": true,
	})
	retain.SetId("bk-1")
	if diags := res.DeleteContext(ctx, retain, meta); diags.HasError() {
		t.Fatalf("backup retain delete diags=%v", diags)
	}
	if deleteCalls != 1 {
		t.Fatalf("backup retain_on_destroy still deleted: calls=%d", deleteCalls)
	}
}

func TestResourceBackupOperationFailure(t *testing.T) {
	res := Provider().ResourcesMap["minicloud_resource_backup"]
	if res == nil {
		t.Fatal("missing resource minicloud_resource_backup")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders/backups", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{
			"backup":    map[string]any{"uid": "bk-fail"},
			"operation": map[string]any{"uid": "op-fail", "status": "Failed", "error": "runtime backup failed"},
		})
	})
	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"project": "prod", "resource_group": "data", "provider_type": "db", "type": "postgresql", "name": "orders",
	})
	if diags := res.CreateContext(context.Background(), d, meta); !diags.HasError() || d.Id() != "" {
		t.Fatalf("backup failed op id=%q diags=%v", d.Id(), diags)
	}
}

// TestResourceRestoreLifecycle covers restore with an explicit backup UID,
// restore latest, Read drift, no-op Delete and import.
func TestResourceRestoreLifecycle(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_resource_restore"]
	if res == nil {
		t.Fatal("missing resource minicloud_resource_restore")
	}
	for _, field := range []string{"backup_uid", "triggers"} {
		if s := res.Schema[field]; s == nil || !s.ForceNew {
			t.Fatalf("restore %s schema=%+v", field, s)
		}
	}

	var mu sync.Mutex
	resourceGone := false
	restores := 0
	var lastParams map[string]any
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	mux := http.NewServeMux()
	mux.HandleFunc(base+"/backups/bk-1", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{
			"uid": "bk-1", "path": "/var/lib/minicloud/backups/res-1/bk-1.tar.gz", "sizeBytes": 42,
		})
	})
	mux.HandleFunc(base+"/actions/restore", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		restores++
		lastParams = nil
		_ = json.NewDecoder(r.Body).Decode(&lastParams)
		mu.Unlock()
		writeJSON(t, w, 200, map[string]any{"uid": "op-restore-1", "status": "Succeeded"})
	})
	mux.HandleFunc("/api/v1/operations/op-restore-1", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{"uid": "op-restore-1", "status": "Succeeded"})
	})
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if resourceGone {
			writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "ressource introuvable"}})
			return
		}
		writeJSON(t, w, 200, map[string]any{"uid": "res-1", "name": "orders", "provider": "db", "type": "postgresql"})
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"project": "prod", "resource_group": "data", "provider_type": "db", "type": "postgresql", "name": "orders",
		"backup_uid": "bk-1", "triggers": map[string]any{"reason": "r1"},
	})
	if diags := res.CreateContext(ctx, d, meta); diags.HasError() || d.Id() == "" || d.Get("operation_status") != "Succeeded" {
		t.Fatalf("restore create id=%q status=%q diags=%v", d.Id(), d.Get("operation_status"), diags)
	}
	mu.Lock()
	if restores != 1 || lastParams["backupPath"] != "/var/lib/minicloud/backups/res-1/bk-1.tar.gz" {
		mu.Unlock()
		t.Fatalf("restore action calls=%d params=%v", restores, lastParams)
	}
	mu.Unlock()

	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() == "" {
		t.Fatalf("restore read id=%q diags=%v", d.Id(), diags)
	}
	mu.Lock()
	resourceGone = true
	mu.Unlock()
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "" {
		t.Fatalf("restore drift id=%q diags=%v", d.Id(), diags)
	}

	// Restore latest when backup_uid is omitted sends no backupPath.
	latest := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"project": "prod", "resource_group": "data", "provider_type": "db", "type": "postgresql", "name": "orders",
	})
	if diags := res.CreateContext(ctx, latest, meta); diags.HasError() {
		t.Fatalf("restore latest create diags=%v", diags)
	}
	mu.Lock()
	if restores != 2 || len(lastParams) != 0 {
		mu.Unlock()
		t.Fatalf("restore latest calls=%d params=%v", restores, lastParams)
	}
	mu.Unlock()

	// Delete is a no-op.
	if diags := res.DeleteContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("restore delete diags=%v", diags)
	}

	// Import reconstructs coordinates from the ID.
	mu.Lock()
	resourceGone = false
	mu.Unlock()
	imp := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	imp.SetId("prod/data/db/postgresql/orders/bk-1")
	imported, err := res.Importer.StateContext(ctx, imp, meta)
	if err != nil || len(imported) != 1 || imported[0].Get("backup_uid") != "bk-1" || imported[0].Get("name") != "orders" || imported[0].Get("project") != "prod" {
		t.Fatalf("restore import err=%v len=%d", err, len(imported))
	}
	if diags := res.ReadContext(ctx, imported[0], meta); diags.HasError() || imported[0].Id() == "" {
		t.Fatalf("restore import read diags=%v", diags)
	}
}

func TestResourceRestoreOperationFailure(t *testing.T) {
	res := Provider().ResourcesMap["minicloud_resource_restore"]
	if res == nil {
		t.Fatal("missing resource minicloud_resource_restore")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders/actions/restore", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{"uid": "op-fail", "status": "Failed", "error": "restore failed"})
	})
	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"project": "prod", "resource_group": "data", "provider_type": "db", "type": "postgresql", "name": "orders",
	})
	if diags := res.CreateContext(context.Background(), d, meta); !diags.HasError() || d.Id() != "" {
		t.Fatalf("restore failed op id=%q diags=%v", d.Id(), diags)
	}
}

func TestResourceRestoreUnknownBackupUID(t *testing.T) {
	res := Provider().ResourcesMap["minicloud_resource_restore"]
	if res == nil {
		t.Fatal("missing resource minicloud_resource_restore")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders/backups/missing", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "sauvegarde introuvable"}})
	})
	actionCalled := false
	mux.HandleFunc("/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders/actions/restore", func(w http.ResponseWriter, r *http.Request) {
		actionCalled = true
		writeJSON(t, w, 200, map[string]any{"uid": "op", "status": "Succeeded"})
	})
	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"project": "prod", "resource_group": "data", "provider_type": "db", "type": "postgresql", "name": "orders",
		"backup_uid": "missing",
	})
	if diags := res.CreateContext(context.Background(), d, meta); !diags.HasError() || actionCalled {
		t.Fatalf("restore unknown backup diags=%v actionCalled=%v", diags, actionCalled)
	}
}
