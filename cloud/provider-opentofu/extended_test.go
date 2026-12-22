package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
		_ = json.NewEncoder(w).Encode(map[string]any{"uid": "vault-1", "name": "main", "etag": "1", "secretRefs": map[string]any{"db": "secret://vault-1/db"}, "status": map[string]any{"provisioningState": "Succeeded"}})
	})
	mux.HandleFunc(vaultPath+"/actions/put-secret", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"uid": "op1", "status": "Succeeded"})
	})
	mux.HandleFunc(vaultPath+"/actions/rotate-secret", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"uid": "op2", "status": "Succeeded"})
	})
	mux.HandleFunc(vaultPath+"/actions/delete-secret", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"uid": "op3", "status": "Succeeded"})
	})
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
}

func mustJSONRes(c *Client, ctx context.Context, ts *httptest.Server) string {
	r, err := c.GetResource(ctx, "acme", "prod", "data", "security", "keyvault", "main")
	if err != nil {
		return ""
	}
	b, _ := json.Marshal(r)
	return string(b)
}
