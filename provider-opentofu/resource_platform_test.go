package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// TestSubscriptionResource covers create/read/delete, drift (404 clears ID),
// import by name/uid and ForceNew/sensitive flags for minicloud_subscription.
func TestSubscriptionResource(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_subscription"]
	if res == nil {
		t.Fatal("missing resource minicloud_subscription")
	}
	if !res.Schema["name"].ForceNew {
		t.Fatal("subscription name must be ForceNew")
	}

	var gone atomic.Bool
	mux := http.NewServeMux()
	subBody := func(r *http.Request) map[string]any {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		return map[string]any{"uid": "sub-1", "tenantUid": "ten-1", "name": body["name"], "plan": body["plan"], "state": "active"}
	}
	mux.HandleFunc("/api/v1/tenants/acme/subscriptions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			writeJSON(t, w, 201, subBody(r))
			return
		}
		writeJSON(t, w, 200, map[string]any{"items": []any{map[string]any{"uid": "sub-1", "name": "gold", "plan": "premium", "state": "active"}}})
	})
	subGet := func(w http.ResponseWriter, r *http.Request) {
		if gone.Load() {
			writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "souscription introuvable"}})
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(t, w, 200, map[string]any{"uid": "sub-1", "tenantUid": "ten-1", "name": "gold", "plan": "premium", "state": "active"})
	}
	mux.HandleFunc("/api/v1/tenants/acme/subscriptions/sub-1", subGet)
	mux.HandleFunc("/api/v1/tenants/acme/subscriptions/gold", subGet)

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"name": "gold", "plan": "premium"})
	if diags := res.CreateContext(ctx, d, meta); diags.HasError() || d.Id() != "sub-1" || d.Get("uid") != "sub-1" {
		t.Fatalf("subscription create id=%q uid=%q diags=%v", d.Id(), d.Get("uid"), diags)
	}
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "sub-1" || d.Get("name") != "gold" {
		t.Fatalf("subscription read id=%q diags=%v", d.Id(), diags)
	}
	// Drift: backing object deleted -> Read clears ID.
	gone.Store(true)
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "" {
		t.Fatalf("subscription drift id=%q diags=%v", d.Id(), diags)
	}
	gone.Store(false)
	d.SetId("sub-1")
	if diags := res.DeleteContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("subscription delete diags=%v", diags)
	}

	// Import by name resolves to the subscription UID.
	imp := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	imp.SetId("gold")
	if _, err := res.Importer.StateContext(ctx, imp, meta); err != nil {
		t.Fatalf("subscription import err=%v", err)
	}
	if diags := res.ReadContext(ctx, imp, meta); diags.HasError() || imp.Id() != "sub-1" || imp.Get("name") != "gold" || imp.Get("plan") != "premium" {
		t.Fatalf("subscription import read id=%q name=%q plan=%q diags=%v", imp.Id(), imp.Get("name"), imp.Get("plan"), diags)
	}
}

// TestProjectSubscriptionResource covers the project subscription field
// (optional, ForceNew, default "default") and creation through the
// subscription-scoped project endpoint.
func TestProjectSubscriptionResource(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_project"]
	subSchema := res.Schema["subscription"]
	if subSchema == nil || !subSchema.Optional || !subSchema.ForceNew || subSchema.Default != "default" {
		t.Fatalf("project subscription schema=%+v", subSchema)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tenants/acme/subscriptions/default/projects", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeJSON(t, w, 201, map[string]any{"uid": "prj-default", "name": body["name"], "subscription": "default"})
	})
	mux.HandleFunc("/api/v1/tenants/acme/subscriptions/gold/projects", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeJSON(t, w, 201, map[string]any{"uid": "prj-gold", "name": body["name"], "subscription": "gold"})
	})
	mux.HandleFunc("/api/v1/tenants/acme/projects", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{"items": []any{
			map[string]any{"uid": "prj-default", "name": "orders", "subscription": "default"},
			map[string]any{"uid": "prj-gold", "name": "billing", "subscription": "gold"},
		}})
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	dd := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"name": "orders"})
	if diags := res.CreateContext(ctx, dd, meta); diags.HasError() || dd.Id() != "prj-default" {
		t.Fatalf("default project create id=%q diags=%v", dd.Id(), diags)
	}
	if diags := res.ReadContext(ctx, dd, meta); diags.HasError() || dd.Get("subscription") != "default" {
		t.Fatalf("default project read subscription=%q diags=%v", dd.Get("subscription"), diags)
	}

	gd := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"name": "billing", "subscription": "gold"})
	if diags := res.CreateContext(ctx, gd, meta); diags.HasError() || gd.Id() != "prj-gold" {
		t.Fatalf("gold project create id=%q diags=%v", gd.Id(), diags)
	}
	if diags := res.ReadContext(ctx, gd, meta); diags.HasError() || gd.Get("subscription") != "gold" {
		t.Fatalf("gold project read subscription=%q diags=%v", gd.Get("subscription"), diags)
	}
}

// TestLockResource covers group-scope and resource-scope locks, import parsing
// and drift for minicloud_resource_lock.
func TestLockResource(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_resource_lock"]
	if res == nil {
		t.Fatal("missing resource minicloud_resource_lock")
	}

	var resGone atomic.Bool
	var groupFreezeDeletes int32
	mux := http.NewServeMux()
	groupBase := "/api/v1/tenants/acme/projects/prod/resourceGroups/data"
	mux.HandleFunc(groupBase+"/locks/freeze", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			atomic.AddInt32(&groupFreezeDeletes, 1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "verrou introuvable"}})
	})
	mux.HandleFunc(groupBase+"/locks/keep", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			writeJSON(t, w, 201, map[string]any{"uid": "lock-1", "scopeType": "resource_group", "scopeUid": "rg-1", "name": "keep", "kind": "CanNotDelete"})
		case http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"uid": "lock-1", "scopeType": "resource_group", "scopeUid": "rg-1", "name": "keep", "kind": "CanNotDelete"})
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc(groupBase+"/providers/db/postgresql/orders", func(w http.ResponseWriter, r *http.Request) {
		if resGone.Load() {
			writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "ressource introuvable"}})
			return
		}
		writeJSON(t, w, 200, map[string]any{"uid": "res-1", "name": "orders", "provider": "db", "type": "postgresql"})
	})
	resLockBase := groupBase + "/resources/res-1/locks/freeze"
	mux.HandleFunc(resLockBase, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			writeJSON(t, w, 201, map[string]any{"uid": "lock-2", "scopeType": "resource", "scopeUid": "res-1", "name": "freeze", "kind": "ReadOnly"})
		case http.MethodGet:
			if resGone.Load() {
				writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "verrou introuvable"}})
				return
			}
			writeJSON(t, w, 200, map[string]any{"uid": "lock-2", "scopeType": "resource", "scopeUid": "res-1", "name": "freeze", "kind": "ReadOnly"})
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		}
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	// Group-scope lock.
	gd := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"project": "prod", "resource_group": "data", "name": "keep", "kind": "CanNotDelete"})
	if diags := res.CreateContext(ctx, gd, meta); diags.HasError() || gd.Id() != "prod/data/keep" || gd.Get("scope_type") != "resource_group" {
		t.Fatalf("group lock create id=%q scope=%q diags=%v", gd.Id(), gd.Get("scope_type"), diags)
	}
	if diags := res.ReadContext(ctx, gd, meta); diags.HasError() || gd.Id() != "prod/data/keep" {
		t.Fatalf("group lock read id=%q diags=%v", gd.Id(), diags)
	}

	// Resource-scope lock (optional coordinates).
	rd := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"project": "prod", "resource_group": "data", "name": "freeze", "kind": "ReadOnly", "provider_type": "db", "type": "postgresql", "resource_name": "orders"})
	if diags := res.CreateContext(ctx, rd, meta); diags.HasError() || rd.Id() != "prod/data/freeze/db/postgresql/orders" || rd.Get("scope_type") != "resource" {
		t.Fatalf("resource lock create id=%q scope=%q diags=%v", rd.Id(), rd.Get("scope_type"), diags)
	}
	if diags := res.ReadContext(ctx, rd, meta); diags.HasError() || rd.Id() != "prod/data/freeze/db/postgresql/orders" {
		t.Fatalf("resource lock read id=%q diags=%v", rd.Id(), diags)
	}

	// Import group-scope lock.
	gimp := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	gimp.SetId("prod/data/keep")
	imported, err := res.Importer.StateContext(ctx, gimp, meta)
	if err != nil || len(imported) != 1 || imported[0].Get("project") != "prod" || imported[0].Get("name") != "keep" {
		t.Fatalf("group lock import err=%v len=%d", err, len(imported))
	}
	if diags := res.ReadContext(ctx, imported[0], meta); diags.HasError() || imported[0].Get("scope_type") != "resource_group" {
		t.Fatalf("group lock import read scope=%q diags=%v", imported[0].Get("scope_type"), diags)
	}

	// Import resource-scope lock.
	rimp := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	rimp.SetId("prod/data/freeze/db/postgresql/orders")
	importedR, err := res.Importer.StateContext(ctx, rimp, meta)
	if err != nil || len(importedR) != 1 || importedR[0].Get("resource_name") != "orders" || importedR[0].Get("type") != "postgresql" {
		t.Fatalf("resource lock import err=%v len=%d", err, len(importedR))
	}
	if diags := res.ReadContext(ctx, importedR[0], meta); diags.HasError() || importedR[0].Get("scope_type") != "resource" {
		t.Fatalf("resource lock import read scope=%q diags=%v", importedR[0].Get("scope_type"), diags)
	}

	// Drift: resource-scope lock deleted -> Read clears ID.
	resGone.Store(true)
	if diags := res.ReadContext(ctx, rd, meta); diags.HasError() || rd.Id() != "" {
		t.Fatalf("resource lock drift id=%q diags=%v", rd.Id(), diags)
	}

	// Deleting a resource-scoped lock whose target resource disappeared is a
	// no-op and must never fall back to deleting a same-named group lock.
	if diags := res.DeleteContext(ctx, rd, meta); diags.HasError() {
		t.Fatalf("resource lock delete with missing resource diags=%v", diags)
	}
	if n := atomic.LoadInt32(&groupFreezeDeletes); n != 0 {
		t.Fatalf("resource lock delete fell back to group lock delete %d times", n)
	}
	resGone.Store(false)

	// Delete both is idempotent.
	if diags := res.DeleteContext(ctx, rd, meta); diags.HasError() {
		t.Fatalf("resource lock delete diags=%v", diags)
	}
	if diags := res.DeleteContext(ctx, gd, meta); diags.HasError() {
		t.Fatalf("group lock delete diags=%v", diags)
	}
}

// TestResourceIdentityResource covers enable/read/delete and drift for
// minicloud_resource_identity without any long-lived bootstrap key.
func TestResourceIdentityResource(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_resource_identity"]
	if res == nil {
		t.Fatal("missing resource minicloud_resource_identity")
	}
	if res.Schema["identity_key"] != nil {
		t.Fatal("identity_key must not be exposed by the identity resource")
	}
	if res.Schema["token_endpoint"] == nil {
		t.Fatal("identity resource must expose the sidecar token endpoint")
	}

	var gone atomic.Bool
	mux := http.NewServeMux()
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/security/keyvault/main/identity"
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			writeJSON(t, w, 201, map[string]any{"principalId": "mi-1", "tenantId": "ten-1", "resourceUid": "res-1", "clientId": "cli-1", "type": "SystemAssigned", "tokenEndpoint": "http://127.0.0.1:42690"})
		case http.MethodGet:
			if gone.Load() {
				writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "identité managée absente"}})
				return
			}
			writeJSON(t, w, 200, map[string]any{"principalId": "mi-1", "tenantId": "ten-1", "resourceUid": "res-1", "clientId": "cli-1", "type": "SystemAssigned"})
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		}
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"project": "prod", "resource_group": "data", "provider_type": "security", "type": "keyvault", "name": "main"})
	if diags := res.CreateContext(ctx, d, meta); diags.HasError() || d.Id() != "prod/data/security/keyvault/main" {
		t.Fatalf("identity create id=%q diags=%v", d.Id(), diags)
	}
	if d.Get("principal_id") != "mi-1" || d.Get("client_id") != "cli-1" || d.Get("token_endpoint") != "http://127.0.0.1:42690" {
		t.Fatalf("identity outputs principal=%q client=%q endpoint=%q", d.Get("principal_id"), d.Get("client_id"), d.Get("token_endpoint"))
	}
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() == "" || d.Get("principal_id") != "mi-1" {
		t.Fatalf("identity read id=%q diags=%v", d.Id(), diags)
	}
	// Drift: identity deleted -> Read clears ID.
	gone.Store(true)
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "" {
		t.Fatalf("identity drift id=%q diags=%v", d.Id(), diags)
	}
	gone.Store(false)

	// Import by coordinate path.
	imp := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	imp.SetId("prod/data/security/keyvault/main")
	imported, err := res.Importer.StateContext(ctx, imp, meta)
	if err != nil || len(imported) != 1 || imported[0].Get("name") != "main" || imported[0].Get("provider_type") != "security" {
		t.Fatalf("identity import err=%v len=%d", err, len(imported))
	}
	if diags := res.ReadContext(ctx, imported[0], meta); diags.HasError() || imported[0].Get("principal_id") != "mi-1" {
		t.Fatalf("identity import read principal=%q diags=%v", imported[0].Get("principal_id"), diags)
	}

	if diags := res.DeleteContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("identity delete diags=%v", diags)
	}
}

// TestDataSourceResourceSecretCatalog covers minicloud_resource,
// minicloud_resource_secret and minicloud_catalog data sources.
func TestDataSourceResourceSecretCatalog(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	if p.DataSourcesMap["minicloud_resource"] == nil {
		t.Fatal("missing data source minicloud_resource")
	}
	if p.DataSourcesMap["minicloud_resource_secret"] == nil {
		t.Fatal("missing data source minicloud_resource_secret")
	}
	if p.DataSourcesMap["minicloud_catalog"] == nil {
		t.Fatal("missing data source minicloud_catalog")
	}
	if !p.DataSourcesMap["minicloud_resource_secret"].Schema["value"].Sensitive {
		t.Fatal("resource secret value must be sensitive")
	}

	mux := http.NewServeMux()
	resource := map[string]any{
		"uid": "res-1", "id": "acme/prod/data/db/postgresql/orders", "name": "orders",
		"provider": "db", "type": "postgresql", "plan": "small", "etag": "2",
		"spec":       map[string]any{"storageGb": 10},
		"outputs":    map[string]any{"port": 5432},
		"secretRefs": map[string]any{"password": "secret://orders/password"},
		"status":     map[string]any{"provisioningState": "Succeeded", "health": "Healthy"},
	}
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, resource)
	})
	mux.HandleFunc("/api/v1/tenants/acme/resources/res-1", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, resource)
	})
	mux.HandleFunc(base+"/secrets/password/reveal", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{"name": "password", "value": "s3cret"})
	})
	mux.HandleFunc("/api/v1/catalog", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{"items": []any{
			map[string]any{"provider": "db", "kind": "postgresql", "name": "PostgreSQL", "description": "Managed PostgreSQL"},
			map[string]any{"provider": "compute", "kind": "container-app", "name": "Container App", "description": "Managed Container App"},
		}})
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	// minicloud_resource by coordinates.
	res := p.DataSourcesMap["minicloud_resource"]
	rd := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"project": "prod", "resource_group": "data", "provider_type": "db", "type": "postgresql", "name": "orders"})
	if diags := res.ReadContext(ctx, rd, meta); diags.HasError() || rd.Id() != "res-1" || rd.Get("uid") != "res-1" || rd.Get("etag") != "2" {
		t.Fatalf("resource data source read id=%q diags=%v", rd.Id(), diags)
	}
	if !strings.Contains(rd.Get("spec").(string), "storageGb") || !strings.Contains(rd.Get("outputs_json").(string), "port") || !strings.Contains(rd.Get("secret_refs_json").(string), "password") {
		t.Fatalf("resource data source spec=%q outputs=%q refs=%q", rd.Get("spec"), rd.Get("outputs_json"), rd.Get("secret_refs_json"))
	}
	if rd.Get("provisioning_state") != "Succeeded" || rd.Get("health") != "Healthy" {
		t.Fatalf("resource data source status=%q health=%q", rd.Get("provisioning_state"), rd.Get("health"))
	}

	// Missing both uid and coordinates returns a clear validation error.
	sdMissing := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	if diags := res.ReadContext(ctx, sdMissing, meta); !diags.HasError() {
		t.Fatal("resource data source without uid or coordinates should error")
	}
	// minicloud_resource by uid.
	ru := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"uid": "res-1"})
	if diags := res.ReadContext(ctx, ru, meta); diags.HasError() || ru.Id() != "res-1" || ru.Get("name") != "orders" {
		t.Fatalf("resource by uid read id=%q diags=%v", ru.Id(), diags)
	}

	// minicloud_resource_secret.
	sec := p.DataSourcesMap["minicloud_resource_secret"]
	sd := schema.TestResourceDataRaw(t, sec.Schema, map[string]any{"project": "prod", "resource_group": "data", "provider_type": "db", "type": "postgresql", "name": "orders", "secret": "password"})
	if diags := sec.ReadContext(ctx, sd, meta); diags.HasError() || sd.Get("value") != "s3cret" {
		t.Fatalf("resource secret read value=%q diags=%v", sd.Get("value"), diags)
	}

	// minicloud_catalog.
	cat := p.DataSourcesMap["minicloud_catalog"]
	cd := schema.TestResourceDataRaw(t, cat.Schema, map[string]any{})
	if diags := cat.ReadContext(ctx, cd, meta); diags.HasError() {
		t.Fatalf("catalog read diags=%v", diags)
	}
	if cd.Id() == "" {
		t.Fatal("catalog data source must set a stable non-empty ID")
	}
	types := cd.Get("types").([]any)
	if len(types) != 2 || types[0].(map[string]any)["provider"] != "db" {
		t.Fatalf("catalog types=%v", types)
	}
	if cat.Schema["provider"] != nil {
		t.Fatal("top-level catalog field provider must be renamed (reserved)")
	}
	// Provider filtering via provider_type.
	cf := schema.TestResourceDataRaw(t, cat.Schema, map[string]any{"provider_type": "compute"})
	if diags := cat.ReadContext(ctx, cf, meta); diags.HasError() {
		t.Fatalf("catalog filtered read diags=%v", diags)
	}
	filtered := cf.Get("types").([]any)
	if len(filtered) != 1 || filtered[0].(map[string]any)["provider"] != "compute" || filtered[0].(map[string]any)["kind"] != "container-app" {
		t.Fatalf("catalog filtered types=%v", filtered)
	}
}
