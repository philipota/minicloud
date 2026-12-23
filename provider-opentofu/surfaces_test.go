package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestPlatformSurfaceSchemasAndLifecycle(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"minicloud_shared_service_access", "minicloud_database_credentials"} {
		if p.DataSourcesMap[name] == nil {
			t.Fatalf("missing data source %s", name)
		}
	}
	credRes := p.ResourcesMap["minicloud_database_credential"]
	if credRes == nil {
		t.Fatal("missing resource minicloud_database_credential")
	}
	if s := credRes.Schema["password"]; s == nil || !s.Computed || !s.Sensitive {
		t.Fatalf("password schema=%+v", s)
	}
	for _, field := range []string{"project", "resource_group", "provider_type", "type", "name", "user", "ttl_seconds"} {
		if s := credRes.Schema[field]; s == nil || !s.ForceNew {
			t.Fatalf("credential field %s schema=%+v", field, s)
		}
	}
	// The list data source must never expose password material.
	credDSSchema := p.DataSourcesMap["minicloud_database_credentials"]
	if _, ok := credDSSchema.Schema["password"]; ok {
		t.Fatal("credentials data source must not expose password")
	}
	credListSchema := credDSSchema.Schema["credentials"].Elem.(*schema.Resource).Schema
	if _, ok := credListSchema["password"]; ok {
		t.Fatal("credentials list must not expose password")
	}

	var mu sync.Mutex
	var issueBody string
	revoked := false
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	lease := map[string]any{
		"uid": "lease-1", "tenantUid": "ten-1", "resourceUid": "res-1",
		"username": "app", "secretRef": "secret://credentials/lease-1",
		"status": "active", "expiresAt": "2026-12-23T11:00:00Z",
		"createdAt": "2026-12-23T10:00:00Z", "updatedAt": "2026-12-23T10:00:00Z",
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tenants/acme/shared-services/access", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		writeJSON(t, w, 200, map[string]any{
			"principalUid": "prin-1",
			"items": []any{
				map[string]any{"serviceId": "chat", "canUse": true},
				map[string]any{"serviceId": "vpn", "canConnect": true, "canManageOwn": true},
			},
		})
	})
	mux.HandleFunc("/api/v1/tenants/acme/resources/res-1", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{
			"uid": "res-1", "project": "prod", "resourceGroup": "data",
			"provider": "db", "type": "postgresql", "name": "orders",
		})
	})
	mux.HandleFunc(base+"/credentials:issue", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		issueBody = string(raw)
		mu.Unlock()
		writeJSON(t, w, 201, map[string]any{"lease": lease, "password": "one-time-secret"})
	})
	mux.HandleFunc(base+"/credentials", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		mu.Lock()
		current := map[string]any{}
		for k, v := range lease {
			current[k] = v
		}
		if revoked {
			current["status"] = "revoked"
		}
		mu.Unlock()
		writeJSON(t, w, 200, map[string]any{"items": []any{current}})
	})
	mux.HandleFunc(base+"/credentials/lease-1", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		mu.Lock()
		revoked = true
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	accessDS := p.DataSourcesMap["minicloud_shared_service_access"]
	ad := schema.TestResourceDataRaw(t, accessDS.Schema, map[string]any{})
	if diags := accessDS.ReadContext(ctx, ad, meta); diags.HasError() || ad.Id() != "acme/shared-service-access" {
		t.Fatalf("access read id=%q diags=%v", ad.Id(), diags)
	}
	if ad.Get("principal_uid") != "prin-1" {
		t.Fatalf("principal_uid=%q", ad.Get("principal_uid"))
	}
	items := ad.Get("items").([]any)
	if len(items) != 2 || items[1].(map[string]any)["can_connect"] != true {
		t.Fatalf("access items=%v", items)
	}

	rd := schema.TestResourceDataRaw(t, credRes.Schema, map[string]any{
		"project": "prod", "resource_group": "data", "provider_type": "db",
		"type": "postgresql", "name": "orders", "user": "app", "ttl_seconds": 600,
	})
	if diags := credRes.CreateContext(ctx, rd, meta); diags.HasError() || rd.Id() != "lease-1" {
		t.Fatalf("credential create id=%q diags=%v", rd.Id(), diags)
	}
	if rd.Get("password") != "one-time-secret" || rd.Get("status") != "active" || rd.Get("username") != "app" {
		t.Fatalf("credential state password=%q status=%q username=%q", rd.Get("password"), rd.Get("status"), rd.Get("username"))
	}
	mu.Lock()
	body := issueBody
	mu.Unlock()
	for _, want := range []string{`"user":"app"`, `"ttlSeconds":600`} {
		if !strings.Contains(body, want) {
			t.Fatalf("issue body missing %q: %s", want, body)
		}
	}
	if diags := credRes.ReadContext(ctx, rd, meta); diags.HasError() || rd.Id() != "lease-1" || rd.Get("password") != "one-time-secret" {
		t.Fatalf("credential read id=%q password=%q diags=%v", rd.Id(), rd.Get("password"), diags)
	}

	credDSData := schema.TestResourceDataRaw(t, credDSSchema.Schema, map[string]any{"resource_uid": "res-1"})
	if diags := credDSSchema.ReadContext(ctx, credDSData, meta); diags.HasError() || credDSData.Id() != "acme/res-1" {
		t.Fatalf("credentials ds id=%q diags=%v", credDSData.Id(), diags)
	}
	creds := credDSData.Get("credentials").([]any)
	if len(creds) != 1 || creds[0].(map[string]any)["uid"] != "lease-1" {
		t.Fatalf("credentials ds=%v", creds)
	}
	if _, ok := creds[0].(map[string]any)["password"]; ok {
		t.Fatal("credentials data source returned password")
	}

	if diags := credRes.DeleteContext(ctx, rd, meta); diags.HasError() {
		t.Fatalf("credential delete diags=%v", diags)
	}
	if diags := credRes.ReadContext(ctx, rd, meta); diags.HasError() || rd.Id() != "" {
		t.Fatalf("revoked lease should clear id, got %q diags=%v", rd.Id(), diags)
	}

	// Import reconstructs coordinates and lease ID.
	imp := schema.TestResourceDataRaw(t, credRes.Schema, map[string]any{})
	imp.SetId("prod/data/db/postgresql/orders/lease-1")
	imported, err := credRes.Importer.StateContext(ctx, imp, meta)
	if err != nil || len(imported) != 1 || imported[0].Id() != "lease-1" || imported[0].Get("name") != "orders" {
		t.Fatalf("credential import err=%v imported=%v", err, imported)
	}
}

func TestVPNPeerResourceAndDataSource(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_vpn_peer"]
	if res == nil {
		t.Fatal("missing resource minicloud_vpn_peer")
	}
	for _, field := range []string{"config", "private_key"} {
		if s := res.Schema[field]; s == nil || !s.Computed || !s.Sensitive {
			t.Fatalf("vpn %s schema=%+v", field, s)
		}
	}
	ds := p.DataSourcesMap["minicloud_vpn_peers"]
	if ds == nil {
		t.Fatal("missing data source minicloud_vpn_peers")
	}
	peerSchema := ds.Schema["peers"].Elem.(*schema.Resource).Schema
	if _, ok := peerSchema["config"]; ok {
		t.Fatal("vpn peers data source must not expose config")
	}
	if _, ok := peerSchema["private_key"]; ok {
		t.Fatal("vpn peers data source must not expose private key")
	}

	var mu sync.Mutex
	var createBody string
	revoked := false
	base := "/api/v1/tenants/acme/shared-services/vpn/peers"
	mux := http.NewServeMux()
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			mu.Lock()
			items := []any{}
			if !revoked {
				items = append(items, map[string]any{
					"id": "peer-1", "tenantUid": "ten-1", "principalUid": "prin-1",
					"publicKey": "PUBLIC_KEY", "name": "laptop", "address": "10.66.0.11/32",
					"allowedIPs": []string{"0.0.0.0/0"}, "createdAt": "2026-12-23T10:00:00Z",
				})
			}
			mu.Unlock()
			writeJSON(t, w, 200, map[string]any{"items": items})
		case http.MethodPost:
			raw, _ := io.ReadAll(r.Body)
			mu.Lock()
			createBody = string(raw)
			mu.Unlock()
			writeJSON(t, w, 201, map[string]any{
				"id": "peer-2", "tenantUid": "ten-1", "principalUid": "prin-1",
				"publicKey": "NEW_PUBLIC_KEY", "name": "phone", "address": "10.66.0.12/32",
				"createdAt": "2026-12-23T11:00:00Z", "config": "[Interface]\nPrivateKey = SECRET\n",
				"privateKey": "SECRET",
			})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc(base+"/peer-2", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		mu.Lock()
		revoked = true
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	rd := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"name": "phone", "expires_at": "2026-12-24T10:00:00Z",
	})
	if diags := res.CreateContext(ctx, rd, meta); diags.HasError() || rd.Id() != "peer-2" {
		t.Fatalf("vpn create id=%q diags=%v", rd.Id(), diags)
	}
	if rd.Get("config") != "[Interface]\nPrivateKey = SECRET\n" || rd.Get("private_key") != "SECRET" || rd.Get("public_key") != "NEW_PUBLIC_KEY" {
		t.Fatalf("vpn create state config=%q private=%q public=%q", rd.Get("config"), rd.Get("private_key"), rd.Get("public_key"))
	}
	mu.Lock()
	body := createBody
	mu.Unlock()
	for _, want := range []string{`"name":"phone"`, `"expiresAt":"2026-12-24T10:00:00Z"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("vpn create body missing %q: %s", want, body)
		}
	}
	if diags := res.ReadContext(ctx, rd, meta); diags.HasError() || rd.Id() != "" {
		// peer-2 is not in the list mock; Read must treat it as gone.
		t.Fatalf("vpn read after create id=%q diags=%v", rd.Id(), diags)
	}

	dsData := schema.TestResourceDataRaw(t, ds.Schema, map[string]any{})
	if diags := ds.ReadContext(ctx, dsData, meta); diags.HasError() || dsData.Id() != "acme/vpn-peers" {
		t.Fatalf("vpn peers ds id=%q diags=%v", dsData.Id(), diags)
	}
	peers := dsData.Get("peers").([]any)
	if len(peers) != 1 || peers[0].(map[string]any)["id"] != "peer-1" || peers[0].(map[string]any)["name"] != "laptop" {
		t.Fatalf("vpn peers ds=%v", peers)
	}
	if _, ok := peers[0].(map[string]any)["private_key"]; ok {
		t.Fatal("vpn peers data source leaked private key")
	}

	// Read/Delete existing peer lifecycle.
	rd2 := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"name": "laptop"})
	rd2.SetId("peer-1")
	if diags := res.ReadContext(ctx, rd2, meta); diags.HasError() || rd2.Id() != "peer-1" || rd2.Get("public_key") != "PUBLIC_KEY" {
		t.Fatalf("vpn read peer-1 id=%q public=%q diags=%v", rd2.Id(), rd2.Get("public_key"), diags)
	}
	rd3 := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"name": "phone"})
	rd3.SetId("peer-2")
	if diags := res.DeleteContext(ctx, rd3, meta); diags.HasError() {
		t.Fatalf("vpn delete diags=%v", diags)
	}
}
