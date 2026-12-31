package main

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestApplicationRequiredPermissionSchemaClientAndResource(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatalf("provider InternalValidate: %v", err)
	}
	res := p.ResourcesMap["minicloud_application"]
	if res == nil {
		t.Fatal("missing resource minicloud_application")
	}
	perm := res.Schema["required_permission"]
	if perm == nil || !perm.Optional || perm.ForceNew {
		t.Fatalf("required_permission schema=%+v", perm)
	}

	var mu sync.Mutex
	app := map[string]any{
		"clientId": "app-1", "name": "demo", "public": false, "trusted": false,
		"redirectUris": []string{"https://demo.example.test/cb"}, "scopes": []string{"openid"},
		"requiredPermission": "shared/drive/use",
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tenants/acme/applications", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		if v, ok := body["requiredPermission"]; ok {
			app["requiredPermission"] = v
		}
		mu.Unlock()
		writeJSON(t, w, 201, map[string]any{"application": app, "clientSecret": "sec-1"})
	})
	mux.HandleFunc("/api/v1/tenants/acme/applications/app-1", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			writeJSON(t, w, 200, app)
		case http.MethodPatch:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if v, ok := body["requiredPermission"]; ok {
				app["requiredPermission"] = v
			}
			writeJSON(t, w, 200, map[string]any{"application": app})
		}
	})
	c := newClient(t, mux)
	ctx := context.Background()
	meta := &providerMeta{client: c, tenant: "acme"}

	created, err := c.CreateApplication(ctx, "acme", Application{Name: "demo", RedirectURIs: []string{"https://demo.example.test/cb"}, Scopes: []string{"openid"}, RequiredPermission: "shared/drive/use"})
	if err != nil || created.Application.RequiredPermission != "shared/drive/use" {
		t.Fatalf("create app=%+v err=%v", created, err)
	}
	got, err := c.GetApplication(ctx, "acme", "app-1")
	if err != nil || got.RequiredPermission != "shared/drive/use" {
		t.Fatalf("get app=%+v err=%v", got, err)
	}
	cleared, err := c.UpdateApplication(ctx, "acme", "app-1", ApplicationUpdate{RequiredPermission: strPtr("")})
	if err != nil || cleared.Application.RequiredPermission != "" {
		t.Fatalf("clear app=%+v err=%v", cleared, err)
	}

	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"name": "demo", "redirect_uris": []any{"https://demo.example.test/cb"}, "scopes": []any{"openid"},
		"required_permission": "shared/git/use",
	})
	if diags := res.CreateContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("resource create diags=%v", diags)
	}
	if got := d.Get("required_permission"); got != "shared/git/use" {
		t.Fatalf("resource created required_permission=%q", got)
	}
	upd := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"name": "demo", "redirect_uris": []any{"https://demo.example.test/cb"}, "scopes": []any{"openid"},
		"required_permission": "shared/drive/use",
	})
	upd.SetId("app-1")
	if diags := res.UpdateContext(ctx, upd, meta); diags.HasError() {
		t.Fatalf("resource update diags=%v", diags)
	}
	if got := upd.Get("required_permission"); got != "shared/drive/use" {
		t.Fatalf("resource updated required_permission=%q", got)
	}
}
