package main

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestHostInstallationDNSProvidersFileSchema(t *testing.T) {
	res := resourceHostInstallation()
	if res.Schema["dns_providers_file"] == nil {
		t.Fatal("minicloud_host_installation schema missing dns_providers_file")
	}
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"dns_providers_file": "/etc/minicloud/dns-providers.json"})
	args := hostInstallationArgs(d, "/tmp/minicloud.tar.gz", "1.0.0", "deadbeef")
	found := false
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--dns-providers-file" && args[i+1] == "/etc/minicloud/dns-providers.json" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("--dns-providers-file missing from args: %v", args)
	}
}

func TestGenericResourceOperationFailuresPreserveState(t *testing.T) {
	res := resourceGeneric()
	ctx := context.Background()

	t.Run("create accepted then failed keeps id", func(t *testing.T) {
		mux := http.NewServeMux()
		base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
		mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPut {
				t.Fatalf("unexpected method %s", r.Method)
			}
			writeJSON(t, w, http.StatusAccepted, map[string]any{
				"resource": map[string]any{
					"uid": "res-1", "name": "orders", "project": "prod", "resourceGroup": "data",
					"provider": "db", "type": "postgresql", "plan": "small", "location": "local",
					"spec": map[string]any{"storageGb": 10}, "etag": "1",
				},
				"operation": map[string]any{"uid": "op-create", "status": "Pending"},
			})
		})
		mux.HandleFunc("/api/v1/operations/op-create/run", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(t, w, http.StatusAccepted, map[string]any{"uid": "op-create", "status": "Pending"})
		})
		mux.HandleFunc("/api/v1/operations/op-create", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(t, w, http.StatusOK, map[string]any{"uid": "op-create", "status": "Failed", "error": "provider failed"})
		})
		meta := &providerMeta{client: newClient(t, mux), tenant: "acme"}
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
			"project": "prod", "resource_group": "data", "provider_type": "db", "type": "postgresql", "name": "orders",
			"plan": "small", "spec": `{"storageGb":10}`, "location": "local",
		})
		diags := res.CreateContext(ctx, d, meta)
		if !diags.HasError() {
			t.Fatal("create with failed operation must return an error")
		}
		if d.Id() != "res-1" {
			t.Fatalf("create failed operation id=%q, want res-1", d.Id())
		}
	})

	t.Run("update failed operation errors and preserves state", func(t *testing.T) {
		mux := http.NewServeMux()
		base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
		mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPut {
				t.Fatalf("unexpected method %s", r.Method)
			}
			writeJSON(t, w, http.StatusAccepted, map[string]any{
				"resource": map[string]any{
					"uid": "res-1", "name": "orders", "project": "prod", "resourceGroup": "data",
					"provider": "db", "type": "postgresql", "plan": "small", "location": "local",
					"spec": map[string]any{"storageGb": 20}, "etag": "2",
				},
				"operation": map[string]any{"uid": "op-update", "status": "Pending"},
			})
		})
		mux.HandleFunc("/api/v1/operations/op-update/run", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(t, w, http.StatusAccepted, map[string]any{"uid": "op-update", "status": "Pending"})
		})
		mux.HandleFunc("/api/v1/operations/op-update", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(t, w, http.StatusOK, map[string]any{"uid": "op-update", "status": "Failed", "error": "invalid spec"})
		})
		meta := &providerMeta{client: newClient(t, mux), tenant: "acme"}
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
			"project": "prod", "resource_group": "data", "provider_type": "db", "type": "postgresql", "name": "orders",
			"plan": "small", "spec": `{"storageGb":20}`, "location": "local", "etag": "1",
		})
		d.SetId("res-1")
		diags := res.UpdateContext(ctx, d, meta)
		if !diags.HasError() {
			t.Fatal("update with failed operation must return an error")
		}
		if d.Id() != "res-1" {
			t.Fatalf("update failed operation id=%q, want res-1", d.Id())
		}
	})

	t.Run("delete failed operation keeps id", func(t *testing.T) {
		mux := http.NewServeMux()
		base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
		mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodDelete {
				t.Fatalf("unexpected method %s", r.Method)
			}
			writeJSON(t, w, http.StatusAccepted, map[string]any{"uid": "op-del", "status": "Pending"})
		})
		mux.HandleFunc("/api/v1/operations/op-del/run", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(t, w, http.StatusAccepted, map[string]any{"uid": "op-del", "status": "Pending"})
		})
		mux.HandleFunc("/api/v1/operations/op-del", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(t, w, http.StatusOK, map[string]any{"uid": "op-del", "status": "Failed", "error": "locked"})
		})
		meta := &providerMeta{client: newClient(t, mux), tenant: "acme"}
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
			"project": "prod", "resource_group": "data", "provider_type": "db", "type": "postgresql", "name": "orders",
			"plan": "small", "spec": `{"storageGb":10}`, "location": "local", "etag": "1",
		})
		d.SetId("res-1")
		diags := res.DeleteContext(ctx, d, meta)
		if !diags.HasError() {
			t.Fatal("delete with failed operation must return an error")
		}
		if d.Id() != "res-1" {
			t.Fatalf("failed delete dropped state id=%q", d.Id())
		}
	})
}

func TestGenericResourceImportReadAndDrift(t *testing.T) {
	res := resourceGeneric()
	ctx := context.Background()
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	uidPath := "/api/v1/tenants/acme/resources/res-1"

	var mu sync.Mutex
	gone := false
	resource := map[string]any{
		"uid": "res-1", "id": "/subscriptions/sub/resourceGroups/data/providers/db/postgresql/orders",
		"name": "orders", "project": "prod", "resourceGroup": "data", "provider": "db", "type": "postgresql",
		"plan": "standard", "location": "eu-west-1", "tags": map[string]any{"env": "prod"},
		"spec": map[string]any{"storageGb": 10}, "etag": "1",
		"status":     map[string]any{"provisioningState": "Succeeded"},
		"outputs":    map[string]any{"port": 5432},
		"secretRefs": map[string]any{"password": "secret://orders/password"},
	}
	snapshot := func() map[string]any {
		mu.Lock()
		defer mu.Unlock()
		out := map[string]any{}
		for k, v := range resource {
			out[k] = v
		}
		return out
	}
	handleGet := func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		isGone := gone
		mu.Unlock()
		if isGone {
			writeJSON(t, w, http.StatusNotFound, map[string]any{"error": map[string]any{"code": "not_found", "message": "introuvable"}})
			return
		}
		writeJSON(t, w, http.StatusOK, snapshot())
	}
	mux := http.NewServeMux()
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			handleGet(w, r)
			return
		}
		t.Fatalf("unexpected method %s", r.Method)
	})
	mux.HandleFunc(uidPath, handleGet)

	meta := &providerMeta{client: newClient(t, mux), tenant: "acme"}

	// Composite import keeps the canonical UID as state ID and fills coordinates/attributes.
	imp := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	imp.SetId("acme/prod/data/db/postgresql/orders")
	imported, err := res.Importer.StateContext(ctx, imp, meta)
	if err != nil || len(imported) != 1 {
		t.Fatalf("import err=%v len=%d", err, len(imported))
	}
	if imported[0].Id() != "res-1" {
		t.Fatalf("import state id=%q, want res-1", imported[0].Id())
	}
	if diags := res.ReadContext(ctx, imported[0], meta); diags.HasError() {
		t.Fatalf("import read diags=%v", diags)
	}
	rd := imported[0]
	if rd.Get("project") != "prod" || rd.Get("resource_group") != "data" || rd.Get("provider_type") != "db" || rd.Get("type") != "postgresql" || rd.Get("name") != "orders" {
		t.Fatalf("import coordinates project=%q group=%q provider=%q type=%q name=%q", rd.Get("project"), rd.Get("resource_group"), rd.Get("provider_type"), rd.Get("type"), rd.Get("name"))
	}
	if rd.Get("plan") != "standard" || rd.Get("location") != "eu-west-1" || !strings.Contains(rd.Get("spec").(string), "storageGb") {
		t.Fatalf("import attributes plan=%q location=%q spec=%q", rd.Get("plan"), rd.Get("location"), rd.Get("spec"))
	}
	if tags, ok := rd.Get("tags").(map[string]any); !ok || tags["env"] != "prod" {
		t.Fatalf("import tags=%#v", rd.Get("tags"))
	}

	// Out-of-band changes are surfaced by Read.
	mu.Lock()
	resource["plan"] = "premium"
	resource["location"] = "eu-central-1"
	resource["tags"] = map[string]any{"env": "staging"}
	resource["spec"] = map[string]any{"storageGb": 20}
	mu.Unlock()
	if diags := res.ReadContext(ctx, rd, meta); diags.HasError() {
		t.Fatalf("drift read diags=%v", diags)
	}
	if rd.Get("plan") != "premium" || rd.Get("location") != "eu-central-1" {
		t.Fatalf("drift not detected plan=%q location=%q", rd.Get("plan"), rd.Get("location"))
	}
	if tags, ok := rd.Get("tags").(map[string]any); !ok || tags["env"] != "staging" {
		t.Fatalf("drift tags=%#v", rd.Get("tags"))
	}
	if !strings.Contains(rd.Get("spec").(string), "20") {
		t.Fatalf("drift spec=%q", rd.Get("spec"))
	}

	// Import by UID resolves coordinates through the lookup endpoint.
	uidImp := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	uidImp.SetId("res-1")
	uidImported, err := res.Importer.StateContext(ctx, uidImp, meta)
	if err != nil || len(uidImported) != 1 {
		t.Fatalf("uid import err=%v len=%d", err, len(uidImported))
	}
	if diags := res.ReadContext(ctx, uidImported[0], meta); diags.HasError() {
		t.Fatalf("uid import read diags=%v", diags)
	}
	if uidImported[0].Id() != "res-1" || uidImported[0].Get("project") != "prod" || uidImported[0].Get("name") != "orders" {
		t.Fatalf("uid import id=%q project=%q name=%q", uidImported[0].Id(), uidImported[0].Get("project"), uidImported[0].Get("name"))
	}

	// Missing backing resource clears state ID.
	mu.Lock()
	gone = true
	mu.Unlock()
	if diags := res.ReadContext(ctx, rd, meta); diags.HasError() || rd.Id() != "" {
		t.Fatalf("drift delete id=%q diags=%v", rd.Id(), diags)
	}

	// Malformed composite import is rejected.
	bad := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	bad.SetId("prod/data")
	if _, err := res.Importer.StateContext(ctx, bad, meta); err == nil {
		t.Fatal("malformed resource import must fail")
	}
}

func TestResourceGroupImportReadAndDrift(t *testing.T) {
	res := resourceResourceGroup()
	ctx := context.Background()

	var mu sync.Mutex
	projects := []map[string]any{{"uid": "prj-1", "name": "prod"}}
	groups := []map[string]any{{"uid": "rg-1", "name": "data", "projectUid": "prj-1"}}
	snapshotGroups := func() []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		out := make([]map[string]any, len(groups))
		copy(out, groups)
		return out
	}
	mux := http.NewServeMux()
	// NewClient uses a static token; project list/get handlers below only need JSON.
	// Encode lists matching the provider client response envelope.
	mux.HandleFunc("/api/v1/tenants/acme/projects", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		items := append([]map[string]any(nil), projects...)
		mu.Unlock()
		writeJSON(t, w, http.StatusOK, map[string]any{"items": items})
	})
	mux.HandleFunc("/api/v1/tenants/acme/projects/prod/resourceGroups", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, http.StatusOK, map[string]any{"items": snapshotGroups()})
	})
	meta := &providerMeta{client: newClient(t, mux), tenant: "acme"}

	// Composite import resolves the UID while keeping the canonical UID state ID.
	imp := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	imp.SetId("prod/data")
	imported, err := res.Importer.StateContext(ctx, imp, meta)
	if err != nil || len(imported) != 1 {
		t.Fatalf("resource group import err=%v len=%d", err, len(imported))
	}
	if imported[0].Id() != "rg-1" || imported[0].Get("project") != "prod" || imported[0].Get("name") != "data" || imported[0].Get("uid") != "rg-1" {
		t.Fatalf("resource group import id=%q project=%q name=%q uid=%q", imported[0].Id(), imported[0].Get("project"), imported[0].Get("name"), imported[0].Get("uid"))
	}
	if diags := res.ReadContext(ctx, imported[0], meta); diags.HasError() {
		t.Fatalf("resource group import read diags=%v", diags)
	}
	if imported[0].Get("project") != "prod" || imported[0].Get("name") != "data" || imported[0].Get("uid") != "rg-1" {
		t.Fatalf("resource group read project=%q name=%q uid=%q", imported[0].Get("project"), imported[0].Get("name"), imported[0].Get("uid"))
	}

	// Out-of-band rename is detected.
	mu.Lock()
	groups = []map[string]any{{"uid": "rg-1", "name": "data-renamed", "projectUid": "prj-1"}}
	mu.Unlock()
	if diags := res.ReadContext(ctx, imported[0], meta); diags.HasError() {
		t.Fatalf("resource group drift read diags=%v", diags)
	}
	if imported[0].Get("name") != "data-renamed" {
		t.Fatalf("resource group drift name=%q", imported[0].Get("name"))
	}

	// Import by UID resolves project by scanning projects.
	mu.Lock()
	groups = []map[string]any{{"uid": "rg-1", "name": "data", "projectUid": "prj-1"}}
	mu.Unlock()
	uidImp := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	uidImp.SetId("rg-1")
	uidImported, err := res.Importer.StateContext(ctx, uidImp, meta)
	if err != nil || len(uidImported) != 1 {
		t.Fatalf("resource group uid import err=%v len=%d", err, len(uidImported))
	}
	if diags := res.ReadContext(ctx, uidImported[0], meta); diags.HasError() {
		t.Fatalf("resource group uid import read diags=%v", diags)
	}
	if uidImported[0].Id() != "rg-1" || uidImported[0].Get("project") != "prod" || uidImported[0].Get("name") != "data" {
		t.Fatalf("resource group uid import id=%q project=%q name=%q", uidImported[0].Id(), uidImported[0].Get("project"), uidImported[0].Get("name"))
	}

	// Missing group clears state ID.
	mu.Lock()
	groups = nil
	mu.Unlock()
	if diags := res.ReadContext(ctx, uidImported[0], meta); diags.HasError() || uidImported[0].Id() != "" {
		t.Fatalf("resource group drift delete id=%q diags=%v", uidImported[0].Id(), diags)
	}

	// Malformed import is rejected.
	bad := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	bad.SetId("prod/data/extra")
	if _, err := res.Importer.StateContext(ctx, bad, meta); err == nil {
		t.Fatal("malformed resource group import must fail")
	}

}

func TestHostInstallationEdgeSchemaAndArgs(t *testing.T) {
	res := resourceHostInstallation()
	for _, field := range []string{"edge_enabled", "edge_image", "edge_trusted_proxies", "edge_admin_email"} {
		if res.Schema[field] == nil {
			t.Fatalf("minicloud_host_installation schema missing %s", field)
		}
	}
	if res.Schema["edge_enabled"].Default != true {
		t.Fatalf("edge_enabled default=%v want true", res.Schema["edge_enabled"].Default)
	}
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"edge_enabled":         true,
		"edge_image":           "ghcr.io/corvus-gateway/gateway:1.12.3@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		"edge_trusted_proxies": []any{"10.0.0.0/8"},
		"edge_admin_email":     "edge@example.test",
	})
	args := hostInstallationArgs(d, "/tmp/minicloud.tar.gz", "1.0.0", "deadbeef")
	if hasFlag(args, "--no-edge") {
		t.Fatalf("edge_enabled=true emitted --no-edge: %v", args)
	}
	for _, want := range [][2]string{
		{"--edge-image", "ghcr.io/corvus-gateway/gateway:1.12.3@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"},
		{"--edge-trusted-proxy", "10.0.0.0/8"},
		{"--edge-admin-email", "edge@example.test"},
	} {
		if v, ok := argValue(args, want[0]); !ok || v != want[1] {
			t.Fatalf("%s=%q ok=%v want %q; args=%v", want[0], v, ok, want[1], args)
		}
	}
	d2 := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"edge_enabled": false})
	args2 := hostInstallationArgs(d2, "/tmp/minicloud.tar.gz", "1.0.0", "deadbeef")
	if !hasFlag(args2, "--no-edge") {
		t.Fatalf("edge_enabled=false missing --no-edge: %v", args2)
	}
}

func TestHostInstallationRootlessAndEdgePortsSchemaAndArgs(t *testing.T) {
	res := resourceHostInstallation()
	for _, field := range []string{"rootless", "edge_http_port", "edge_https_port", "edge_mqtt_tls_port", "tls_termination", "allow_platform_domain_overlap"} {
		if res.Schema[field] == nil {
			t.Fatalf("minicloud_host_installation schema missing %s", field)
		}
	}
	if res.Schema["rootless"].Default != false {
		t.Fatalf("rootless default=%v want false", res.Schema["rootless"].Default)
	}
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"rootless":                      true,
		"edge_http_port":                8080,
		"edge_https_port":               8443,
		"edge_mqtt_tls_port":            8883,
		"tls_termination":               "minicloud",
		"allow_platform_domain_overlap": true,
	})
	args := hostInstallationArgs(d, "/tmp/minicloud.tar.gz", "0.5.0", "deadbeef")
	if !hasFlag(args, "--rootless") || !hasFlag(args, "--allow-platform-domain-overlap") {
		t.Fatalf("rootless/overlap flags missing: %v", args)
	}
	for _, want := range [][2]string{{"--edge-http-port", "8080"}, {"--edge-https-port", "8443"}, {"--edge-mqtt-tls-port", "8883"}, {"--tls-termination", "minicloud"}} {
		if v, ok := argValue(args, want[0]); !ok || v != want[1] {
			t.Fatalf("%s=%q ok=%v want %q; args=%v", want[0], v, ok, want[1], args)
		}
	}
	d2 := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	if hasFlag(hostInstallationArgs(d2, "/tmp/minicloud.tar.gz", "0.5.0", "deadbeef"), "--rootless") {
		t.Fatal("rootless=false emitted --rootless")
	}
	for _, bad := range []map[string]any{
		{"edge_http_port": 80},
		{"edge_https_port": 70000},
		{"edge_mqtt_tls_port": 80},
		{"edge_http_port": 8443, "edge_https_port": 8443},
		{"edge_mqtt_tls_port": 8443, "edge_https_port": 8443},
	} {
		dBad := schema.TestResourceDataRaw(t, res.Schema, bad)
		if diags := hostInstallationValidate(dBad); !diags.HasError() {
			t.Fatalf("invalid edge ports accepted: %v", bad)
		}
	}
}
