package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestProviderExtendedResourcesSchemaAndClient(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"minicloud_vault_secret", "minicloud_application", "minicloud_application_role", "minicloud_application_role_mapping"} {
		if p.ResourcesMap[name] == nil {
			t.Fatalf("missing resource %s", name)
		}
	}
	if !p.ResourcesMap["minicloud_vault_secret"].Schema["value"].Sensitive {
		t.Fatal("vault secret value must be sensitive")
	}
	if !p.ResourcesMap["minicloud_application"].Schema["client_secret"].Sensitive {
		t.Fatal("application client_secret must be sensitive")
	}
	if p.DataSourcesMap["minicloud_tenant"] == nil {
		t.Fatal("missing minicloud_tenant data source")
	}
	mux := http.NewServeMux()
	var secretMu sync.Mutex
	secretRefs := map[string]any{"db": "secret://vault-1/db"}
	tenant := "/api/v1/tenants/acme"
	mux.HandleFunc("/api/v1/tenants", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"uid": "ten-1", "name": "acme"}}})
	})
	mux.HandleFunc(tenant+"/applications", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_ = json.NewEncoder(w).Encode(map[string]any{"application": map[string]any{"clientId": "app-1", "name": "demo", "public": false, "redirectUris": []string{"https://demo.example.test/cb"}, "scopes": []string{"openid"}}, "clientSecret": "sec-1"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"clientId": "app-1", "name": "demo"}}})
	})
	mux.HandleFunc(tenant+"/applications/app-1", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"clientId": "app-1", "name": "demo", "public": false, "redirectUris": []string{"https://demo.example.test/cb"}, "scopes": []string{"openid"}})
	})
	mux.HandleFunc(tenant+"/applications/app-1/roles", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_ = json.NewEncoder(w).Encode(map[string]any{"role": "admin", "description": "Admin"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"role": "admin", "description": "Admin"}}})
	})
	mux.HandleFunc(tenant+"/applications/app-1/roles/admin", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc(tenant+"/applications/app-1/roleMappings", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_ = json.NewEncoder(w).Encode(map[string]any{"group": "admins", "role": "admin"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"group": "admins", "role": "admin"}}})
	})
	mux.HandleFunc(tenant+"/applications/app-1/roleMappings/admins/admin", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	vaultPath := tenant + "/projects/prod/resourceGroups/data/providers/security/keyvault/main"
	mux.HandleFunc(vaultPath, func(w http.ResponseWriter, r *http.Request) {
		secretMu.Lock()
		refs := map[string]any{}
		for k, v := range secretRefs {
			refs[k] = v
		}
		secretMu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"uid": "vault-1", "name": "main", "etag": "1", "secretRefs": refs, "status": map[string]any{"provisioningState": "Succeeded"}})
	})
	secretAction := func(op string, remove bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			secretMu.Lock()
			if remove {
				delete(secretRefs, body.Name)
			} else if body.Name != "" {
				secretRefs[body.Name] = "secret://vault-1/" + body.Name
			}
			secretMu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": op, "status": "Succeeded"})
		}
	}
	mux.HandleFunc(vaultPath+"/actions/put-secret", secretAction("op1", false))
	mux.HandleFunc(vaultPath+"/actions/rotate-secret", secretAction("op2", false))
	mux.HandleFunc(vaultPath+"/actions/delete-secret", secretAction("op3", true))
	ts := httptest.NewServer(mux)
	defer ts.Close()
	c, err := NewClient(ts.URL, "static", "", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	created, err := c.CreateApplication(ctx, "acme", Application{Name: "demo", RedirectURIs: []string{"https://demo.example.test/cb"}, Scopes: []string{"openid"}})
	if err != nil || created.Application.ClientID != "app-1" || created.ClientSecret != "sec-1" {
		t.Fatalf("create app=%+v err=%v", created, err)
	}
	if app, err := c.GetApplication(ctx, "acme", "app-1"); err != nil || app.Name != "demo" {
		t.Fatalf("get app=%+v err=%v", app, err)
	}
	if apps, err := c.ListApplications(ctx, "acme"); err != nil || len(apps) != 1 {
		t.Fatalf("list app=%+v err=%v", apps, err)
	}
	role, err := c.CreateApplicationRole(ctx, "acme", "app-1", "admin", "Admin")
	if err != nil || role.Role != "admin" {
		t.Fatalf("role=%+v err=%v", role, err)
	}
	if roles, err := c.ListApplicationRoles(ctx, "acme", "app-1"); err != nil || len(roles) != 1 {
		t.Fatalf("roles=%+v err=%v", roles, err)
	}
	if _, err := c.CreateApplicationRoleMapping(ctx, "acme", "app-1", "admins", "admin"); err != nil {
		t.Fatal(err)
	}
	if mappings, err := c.ListApplicationRoleMappings(ctx, "acme", "app-1"); err != nil || len(mappings) != 1 {
		t.Fatalf("mappings=%+v err=%v", mappings, err)
	}
	if err := c.DeleteApplicationRoleMapping(ctx, "acme", "app-1", "admins", "admin"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteApplicationRole(ctx, "acme", "app-1", "admin"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteApplication(ctx, "acme", "app-1"); err != nil {
		t.Fatal(err)
	}
	if err := c.PutVaultSecret(ctx, "acme", "prod", "data", "main", "api-token", "secret-value", false); err != nil {
		t.Fatal(err)
	}
	if err := c.PutVaultSecret(ctx, "acme", "prod", "data", "main", "api-token", "rotated", true); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteVaultSecret(ctx, "acme", "prod", "data", "main", "api-token"); err != nil {
		t.Fatal(err)
	}
	tenants, err := c.ListTenants(ctx)
	if err != nil || len(tenants) != 1 || tenants[0].UID != "ten-1" {
		t.Fatalf("tenants=%+v err=%v", tenants, err)
	}
	if _, err := c.GetResource(ctx, "acme", "prod", "data", "security", "keyvault", "main"); err != nil || !strings.Contains(mustJSONRes(c, ctx, ts), "vault-1") {
		t.Fatalf("get resource err=%v", err)
	}
	meta := &providerMeta{client: c, tenant: "acme"}
	// Application resource callbacks.
	appRes := p.ResourcesMap["minicloud_application"]
	appData := schema.TestResourceDataRaw(t, appRes.Schema, map[string]any{"name": "demo", "redirect_uris": []any{"https://demo.example.test/cb"}, "scopes": []any{"openid"}})
	if diags := appRes.CreateContext(ctx, appData, meta); diags.HasError() || appData.Id() != "app-1" || appData.Get("client_secret") != "sec-1" {
		t.Fatalf("app create id=%q secret=%q diags=%v", appData.Id(), appData.Get("client_secret"), diags)
	}
	if diags := appRes.ReadContext(ctx, appData, meta); diags.HasError() || appData.Id() != "app-1" {
		t.Fatalf("app read id=%q diags=%v", appData.Id(), diags)
	}
	if diags := appRes.DeleteContext(ctx, appData, meta); diags.HasError() {
		t.Fatalf("app delete diags=%v", diags)
	}
	// Application role callbacks.
	roleRes := p.ResourcesMap["minicloud_application_role"]
	roleData := schema.TestResourceDataRaw(t, roleRes.Schema, map[string]any{"client_id": "app-1", "role": "admin", "description": "Admin"})
	if diags := roleRes.CreateContext(ctx, roleData, meta); diags.HasError() || roleData.Id() != "app-1:admin" {
		t.Fatalf("role create id=%q diags=%v", roleData.Id(), diags)
	}
	if diags := roleRes.ReadContext(ctx, roleData, meta); diags.HasError() || roleData.Id() == "" {
		t.Fatalf("role read id=%q diags=%v", roleData.Id(), diags)
	}
	if diags := roleRes.DeleteContext(ctx, roleData, meta); diags.HasError() {
		t.Fatalf("role delete diags=%v", diags)
	}
	// Mapping callbacks.
	mapRes := p.ResourcesMap["minicloud_application_role_mapping"]
	mapData := schema.TestResourceDataRaw(t, mapRes.Schema, map[string]any{"client_id": "app-1", "group": "admins", "role": "admin"})
	if diags := mapRes.CreateContext(ctx, mapData, meta); diags.HasError() || mapData.Id() != "app-1:admins:admin" {
		t.Fatalf("mapping create id=%q diags=%v", mapData.Id(), diags)
	}
	if diags := mapRes.ReadContext(ctx, mapData, meta); diags.HasError() || mapData.Id() == "" {
		t.Fatalf("mapping read id=%q diags=%v", mapData.Id(), diags)
	}
	if diags := mapRes.DeleteContext(ctx, mapData, meta); diags.HasError() {
		t.Fatalf("mapping delete diags=%v", diags)
	}
	// Vault secret callbacks: create, read, rotate/update, delete, then read clears ID.
	secretRes := p.ResourcesMap["minicloud_vault_secret"]
	secretData := schema.TestResourceDataRaw(t, secretRes.Schema, map[string]any{"project": "prod", "resource_group": "data", "vault": "main", "name": "ui-token", "value": "one"})
	if diags := secretRes.CreateContext(ctx, secretData, meta); diags.HasError() || secretData.Id() != "prod/data/main/ui-token" {
		t.Fatalf("secret create id=%q diags=%v", secretData.Id(), diags)
	}
	if diags := secretRes.ReadContext(ctx, secretData, meta); diags.HasError() || secretData.Id() == "" {
		t.Fatalf("secret read id=%q diags=%v", secretData.Id(), diags)
	}
	_ = secretData.Set("value", "two")
	if diags := secretRes.UpdateContext(ctx, secretData, meta); diags.HasError() {
		t.Fatalf("secret update diags=%v", diags)
	}
	if diags := secretRes.DeleteContext(ctx, secretData, meta); diags.HasError() {
		t.Fatalf("secret delete diags=%v", diags)
	}
	if diags := secretRes.ReadContext(ctx, secretData, meta); diags.HasError() || secretData.Id() != "" {
		t.Fatalf("secret after delete id=%q diags=%v", secretData.Id(), diags)
	}
	// Schema stability for server defaults and required redirect URIs.
	if sc := appRes.Schema["scopes"]; !sc.Optional || !sc.Computed {
		t.Fatalf("scopes must be Optional+Computed to avoid ForceNew drift: %+v", sc)
	}
	if ru := appRes.Schema["redirect_uris"]; !ru.Required || ru.MinItems != 1 {
		t.Fatalf("redirect_uris must be Required with MinItems=1: %+v", ru)
	}
	// Importer tests for roles and mappings.
	roleImport := schema.TestResourceDataRaw(t, roleRes.Schema, map[string]any{})
	roleImport.SetId("app-1/admin")
	imported, err := roleRes.Importer.StateContext(ctx, roleImport, meta)
	if err != nil || len(imported) != 1 {
		t.Fatalf("role import err=%v len=%d", err, len(imported))
	}
	if imported[0].Get("client_id") != "app-1" || imported[0].Get("role") != "admin" {
		t.Fatalf("role imported client=%v role=%v", imported[0].Get("client_id"), imported[0].Get("role"))
	}
	if diags := roleRes.ReadContext(ctx, imported[0], meta); diags.HasError() || imported[0].Get("description") != "Admin" {
		t.Fatalf("imported role read id=%q desc=%v diags=%v", imported[0].Id(), imported[0].Get("description"), diags)
	}
	mappingImport := schema.TestResourceDataRaw(t, mapRes.Schema, map[string]any{})
	mappingImport.SetId("app-1/admins/admin")
	importedMap, err := mapRes.Importer.StateContext(ctx, mappingImport, meta)
	if err != nil || len(importedMap) != 1 {
		t.Fatalf("mapping import err=%v len=%d", err, len(importedMap))
	}
	if importedMap[0].Get("client_id") != "app-1" || importedMap[0].Get("group") != "admins" || importedMap[0].Get("role") != "admin" {
		t.Fatalf("mapping imported client=%v group=%v role=%v", importedMap[0].Get("client_id"), importedMap[0].Get("group"), importedMap[0].Get("role"))
	}
	if diags := mapRes.ReadContext(ctx, importedMap[0], meta); diags.HasError() || importedMap[0].Id() == "" {
		t.Fatalf("imported mapping read id=%q diags=%v", importedMap[0].Id(), diags)
	}
}

func mustJSONRes(c *Client, ctx context.Context, ts *httptest.Server) string {
	r, err := c.GetResource(ctx, "acme", "prod", "data", "security", "keyvault", "main")
	if err != nil {
		return ""
	}
	b, _ := json.Marshal(r)
	return string(b)
}
