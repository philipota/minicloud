package server

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestTerraformExportScopesAndRBAC(t *testing.T) {
	e := newEnv(t)
	e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil)
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	st, body, _ := e.do("PUT", base, e.ownerToken, map[string]any{"spec": map[string]any{"storageGb": 10}, "plan": "small", "tags": map[string]string{"env": "prod"}}, nil)
	if st != 202 {
		t.Fatalf("resource=%d %v", st, body)
	}
	e.do("POST", "/api/v1/tenants/acme/groups", e.ownerToken, map[string]string{"name": "devs"}, nil)
	e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{"name": "catalog-reader", "permissions": []string{"resources/read"}}, nil)

	get := func(path, token string) (int, string, http.Header) {
		req, _ := http.NewRequest("GET", e.ts.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(raw), res.Header
	}
	status, hcl, hdr := get("/api/v1/tenants/acme/terraform", e.ownerToken)
	if status != 200 || !strings.Contains(hcl, `resource "minicloud_project"`) || !strings.Contains(hcl, `resource "minicloud_resource_group"`) || !strings.Contains(hcl, `resource "minicloud_resource"`) || !strings.Contains(hcl, `"db"`) || !strings.Contains(hcl, `"postgresql"`) {
		t.Fatalf("tenant export=%d\n%s", status, hcl)
	}
	if !strings.Contains(hdr.Get("Content-Disposition"), ".tf") {
		t.Fatalf("header=%v", hdr)
	}
	if !strings.Contains(hcl, `minicloud_group`) || !strings.Contains(hcl, `minicloud_role`) || !strings.Contains(hcl, `minicloud_role_assignment`) {
		t.Fatalf("rbac missing in owner export:\n%s", hcl)
	}
	if strings.Contains(hcl, "clientSecret") || strings.Contains(hcl, "identityKey") {
		t.Fatalf("secret leaked:\n%s", hcl)
	}
	status, resHCL, _ := get(base+"/terraform", e.ownerToken)
	if status != 200 || !strings.Contains(resHCL, `resource "minicloud_resource"`) || !strings.Contains(resHCL, `"orders"`) {
		t.Fatalf("resource export=%d\n%s", status, resHCL)
	}
	status, readerHCL, _ := get("/api/v1/tenants/acme/projects/prod/terraform", e.readerToken)
	if status != 200 || strings.Contains(readerHCL, `resource "minicloud_role_assignment"`) || strings.Contains(readerHCL, `resource "minicloud_service_principal"`) {
		t.Fatalf("reader export=%d\n%s", status, readerHCL)
	}
	if st, _, _ := get("/api/v1/tenants/acme/projects/nope/terraform", e.ownerToken); st != 404 {
		t.Fatalf("unknown project=%d", st)
	}
}
