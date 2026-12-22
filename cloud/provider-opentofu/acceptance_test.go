package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/audit"
	"github.com/philipota/arp-homelab/cloud/internal/auth"
	"github.com/philipota/arp-homelab/cloud/internal/catalog"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/operations"
	"github.com/philipota/arp-homelab/cloud/internal/quota"
	"github.com/philipota/arp-homelab/cloud/internal/resources"
	"github.com/philipota/arp-homelab/cloud/internal/secrets"
	"github.com/philipota/arp-homelab/cloud/internal/server"
	"github.com/philipota/arp-homelab/cloud/internal/settings"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

type acceptProvider struct{}

func (acceptProvider) PlanUpdate(cur, des domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}
func (acceptProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, map[string]any{"port": 5432}, map[string]string{"password": "secret://tf/orders"}, nil
}

func TestOpenTofuProviderAcceptance(t *testing.T) {
	tofuBin, err := exec.LookPath("tofu")
	if err != nil {
		t.Skip("binaire tofu absent (PATH), acceptance ignorée")
	}
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, _ := secrets.LoadOrCreateKey(filepath.Join(dir, "secrets.key"))
	sec, _ := secrets.NewService(st, key)
	setSvc := settings.NewService(st, sec)
	al := audit.NewLogger(st)
	ops := operations.NewManager(st, al)
	cat := catalog.NewRegistry()
	_ = cat.Register(catalog.ResourceType{Provider: "db", Kind: "postgresql", Name: "PostgreSQL", Plans: []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 10}}})
	q := quota.NewService(st)
	rsvc := resources.NewService(st, cat, ops, al, q)
	rsvc.RegisterProvider("db", "postgresql", acceptProvider{})
	tu, _ := domain.NewUID()
	tenant := domain.Tenant{UID: tu, Name: "acme"}
	if err := st.CreateTenant(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	clientID, clientSecret, hash, err := auth.NewServicePrincipalSecret()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateServicePrincipal(ctx, domain.Principal{UID: clientID, Kind: "service_principal", TenantUID: tu, Name: "tofu", SecretHash: hash}); err != nil {
		t.Fatal(err)
	}
	ra, _ := domain.NewUID()
	if err := st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: ra, PrincipalUID: clientID, Role: "owner", ScopeType: "tenant", ScopeUID: tu, TenantUID: tu}); err != nil {
		t.Fatal(err)
	}
	tok := auth.NewTokenService(st)
	srv, err := server.New(server.Config{StateDir: dir}, server.Deps{Store: st, Settings: setSvc, Secrets: sec, Audit: al, Auth: &auth.Chain{Tokens: tok}, Tokens: tok, Catalog: cat, Quota: q, Ops: ops, Resources: rsvc})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-o", filepath.Join(binDir, "terraform-provider-minicloud"), ".")
	build.Dir = "."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build provider: %v\n%s", err, out)
	}
	rc := filepath.Join(dir, "tofu.rc")
	if err := os.WriteFile(rc, []byte("provider_installation {\n  dev_overrides {\n    \"minicloud/minicloud\" = \""+binDir+"\"\n  }\n  direct {}\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(dir, "tf")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	tf := `terraform {
  required_providers { minicloud = { source = "minicloud/minicloud" } }
}
provider "minicloud" {
  endpoint      = "` + ts.URL + `"
  client_id     = "` + clientID + `"
  client_secret = "` + clientSecret + `"
  tenant        = "acme"
}
resource "minicloud_project" "p" {
  name = "tf-project"
}
resource "minicloud_resource_group" "g" {
  project = minicloud_project.p.name
  name = "tf-rg"
}
resource "minicloud_resource" "orders" {
  project = minicloud_project.p.name
  resource_group = minicloud_resource_group.g.name
  provider_type = "db"
  type = "postgresql"
  name = "orders"
  plan = "small"
  spec = jsonencode({ storageGb = 10 })
}
resource "minicloud_service_principal" "ci" {
  name = "tf-ci"
}
resource "minicloud_role_assignment" "reader" {
  principal_uid = minicloud_service_principal.ci.uid
  role = "reader"
  scope_type = "tenant"
  scope_uid = "` + tu + `"
}
resource "minicloud_group" "admins" {
  name = "tf-admins"
}
resource "minicloud_application" "demo" {
  name = "tf-demo"
  redirect_uris = ["https://demo.example.test/cb"]
}
resource "minicloud_application_role" "demo_admin" {
  client_id = minicloud_application.demo.client_id
  role = "admin"
  description = "Admin"
}
resource "minicloud_application_role_mapping" "admins_demo" {
  client_id = minicloud_application.demo.client_id
  group = minicloud_group.admins.name
  role = minicloud_application_role.demo_admin.role
}
output "project_uid" {
  value = minicloud_project.p.uid
}
output "app_client_id" {
  value = minicloud_application.demo.client_id
}
output "resource_uid" {
  value = minicloud_resource.orders.uid
}
output "sp_secret" {
  value     = minicloud_service_principal.ci.client_secret
  sensitive = true
}
`
	if err := os.WriteFile(filepath.Join(work, "main.tf"), []byte(tf), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		cmd := exec.Command(tofuBin, args...)
		cmd.Dir = work
		cmd.Env = append(os.Environ(), "TF_CLI_CONFIG_FILE="+rc, "TF_IN_AUTOMATION=1", "CHECKPOINT_DISABLE=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tofu %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	applyOut := run("apply", "-auto-approve", "-input=false")
	if !strings.Contains(applyOut, "Apply complete!") {
		t.Fatalf("apply output:\n%s", applyOut)
	}
	planCmd := exec.Command(tofuBin, "plan", "-detailed-exitcode", "-input=false")
	planCmd.Dir = work
	planCmd.Env = append(os.Environ(), "TF_CLI_CONFIG_FILE="+rc, "TF_IN_AUTOMATION=1", "CHECKPOINT_DISABLE=1")
	if out, err := planCmd.CombinedOutput(); err != nil {
		t.Fatalf("plan drift: %v\n%s", err, out)
	}
	// Verify via API that resource exists and is reconciled.
	r, err := st.ListResources(ctx, tu, "", "")
	if err != nil || len(r) != 1 || r[0].Name != "orders" || r[0].Status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("resources=%+v err=%v", r, err)
	}
	destroyOut := run("destroy", "-auto-approve", "-input=false")
	if !strings.Contains(destroyOut, "Destroy complete!") {
		t.Fatalf("destroy output:\n%s", destroyOut)
	}
	projects, _ := st.ListProjects(ctx, tu)
	if len(projects) != 0 {
		t.Fatalf("projects not destroyed: %+v", projects)
	}
	_ = json.Marshal
	_ = time.Second
}
