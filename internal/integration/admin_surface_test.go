package integration

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/bootstrap"
)

type adminCapability struct {
	ID         string
	APIPath    string
	CLIMarker  string
	PortalMark string
	TFMarker   string
}

func readTree(t *testing.T, root string, suffixes ...string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == ".svelte-kit" || d.Name() == "build" {
				return filepath.SkipDir
			}
			return nil
		}
		if len(suffixes) > 0 {
			ok := false
			for _, suffix := range suffixes {
				if strings.HasSuffix(path, suffix) {
					ok = true
					break
				}
			}
			if !ok {
				return nil
			}
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		b.Write(raw)
		b.WriteByte('\n')
		return nil
	})
	if err != nil {
		t.Fatalf("read tree %s: %v", root, err)
	}
	return b.String()
}

func openAPIPaths(t *testing.T) map[string]any {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "state")
	res, err := bootstrap.Bootstrap(context.Background(), bootstrap.Options{StateDir: dir, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example"})
	if err != nil {
		t.Fatal(err)
	}
	_ = res
	srv, err := bootstrap.OpenServer(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	t.Cleanup(srv.Close)
	resp, err := http.Get(ts.URL + "/api/v1/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var doc struct {
		Paths map[string]any `json:"paths"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	return doc.Paths
}

func TestAdminSurfaceMatrixAndParity(t *testing.T) {
	capabilities := []adminCapability{
		{ID: "organization-project", APIPath: "/api/v1/tenants/{tenant}/projects", CLIMarker: `"project"`, PortalMark: "OrganizationProjectsScreen", TFMarker: "minicloud_project"},
		{ID: "identity-users", APIPath: "/api/v1/tenants/{tenant}/directory/users", CLIMarker: `"identity"`, PortalMark: "IdentityUsersScreen", TFMarker: "minicloud_user"},
		{ID: "oidc-applications", APIPath: "/api/v1/tenants/{tenant}/applications", CLIMarker: `"application"`, PortalMark: "IdentityApplicationsScreen", TFMarker: "minicloud_application"},
		{ID: "managed-identities", APIPath: "/api/v1/tenants/{tenant}/managedIdentities", CLIMarker: `"managed-identity"`, PortalMark: "IdentityManagedIdentitiesScreen", TFMarker: "minicloud_user_assigned_identity"},
		{ID: "rbac-roles", APIPath: "/api/v1/roles", CLIMarker: `"role"`, PortalMark: "IdentityRolesScreen", TFMarker: "minicloud_role_assignment"},
		{ID: "resources", APIPath: "/api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}", CLIMarker: `"resource"`, PortalMark: "ResourcesScreen", TFMarker: "minicloud_resource"},
		{ID: "vault-sets", APIPath: "/api/v1/tenants/{tenant}/vault/sets", CLIMarker: `"vault"`, PortalMark: "VaultScreen", TFMarker: "minicloud_vault_set"},
		{ID: "settings", APIPath: "/api/v1/settings", CLIMarker: `"settings"`, PortalMark: "PlatformSettingsScreen", TFMarker: "minicloud_setting"},
		{ID: "catalog", APIPath: "/api/v1/catalog", CLIMarker: `"catalog"`, PortalMark: "ResourceCreateScreen", TFMarker: "minicloud_catalog"},
	}

	matrix := parseMarkdownTable(t, repoFile("docs", "reference", "admin-surface-matrix.md"))
	openapi := openAPIPaths(t)
	cliText := readTree(t, repoFile("internal", "cli"), ".go")
	portalText := readTree(t, repoFile("portal", "src"), ".svelte", ".ts")
	providerText := readTree(t, repoFile("provider-opentofu"), ".go")

	declared := map[string]bool{}
	for _, cap := range capabilities {
		declared[cap.ID] = true
		row, ok := matrix[cap.ID]
		if !ok {
			t.Errorf("admin capability %s missing from admin-surface-matrix.md", cap.ID)
			continue
		}
		if len(row) < 7 {
			t.Errorf("%s: expected columns API, CLI, Portail, Terraform, RBAC/Audit, Tests, Limites; got %v", cap.ID, row)
		}
		for i, cell := range row {
			if strings.TrimSpace(cell) == "" || strings.Contains(strings.ToUpper(cell), "TODO") {
				t.Errorf("%s: admin matrix cell %d empty or TODO", cap.ID, i)
			}
		}
		if _, ok := openapi[cap.APIPath]; !ok {
			t.Errorf("%s: API path %s missing from /api/v1/openapi.json", cap.ID, cap.APIPath)
		}
		if !strings.Contains(cliText, cap.CLIMarker) {
			t.Errorf("%s: CLI marker %q not found", cap.ID, cap.CLIMarker)
		}
		if !strings.Contains(portalText, cap.PortalMark) {
			t.Errorf("%s: portal marker %q not found", cap.ID, cap.PortalMark)
		}
		if !strings.Contains(providerText, cap.TFMarker) {
			t.Errorf("%s: Terraform marker %q not found", cap.ID, cap.TFMarker)
		}
	}
	for id := range matrix {
		if !declared[id] && strings.HasPrefix(id, "cap-") {
			t.Errorf("matrix declares unknown capability %s", id)
		}
	}
}
