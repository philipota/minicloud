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

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/server"
	"github.com/philipota/minicloud/internal/settings"
	"github.com/philipota/minicloud/internal/store"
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

func TestProviderHostResourcesSchema(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatalf("provider InternalValidate: %v", err)
	}

	hostBlock, ok := p.Schema["host"]
	if !ok || hostBlock == nil {
		t.Fatal("provider schema missing `host` block")
	}
	if !hostBlock.Optional || hostBlock.MaxItems != 1 {
		t.Fatalf("host block optional=%v maxItems=%d, want optional single block", hostBlock.Optional, hostBlock.MaxItems)
	}
	hostElem, ok := hostBlock.Elem.(*schema.Resource)
	if !ok {
		t.Fatalf("host block Elem = %T, want *schema.Resource", hostBlock.Elem)
	}
	for _, field := range []string{
		"transport", "address", "port", "user", "private_key_file", "private_key",
		"known_hosts_file", "prefix", "state_dir", "systemd_dir",
	} {
		if hostElem.Schema[field] == nil {
			t.Fatalf("host block missing schema field %q", field)
		}
	}
	transport := hostElem.Schema["transport"]
	if !transport.Required || transport.ValidateFunc == nil {
		t.Fatalf("host transport required=%v validateFunc=%v, want required with validation", transport.Required, transport.ValidateFunc != nil)
	}
	if _, errs := transport.ValidateFunc("local", "transport"); len(errs) != 0 {
		t.Fatalf("host transport rejected local: %v", errs)
	}
	if _, errs := transport.ValidateFunc("ssh", "transport"); len(errs) != 0 {
		t.Fatalf("host transport rejected ssh: %v", errs)
	}
	if _, errs := transport.ValidateFunc("invalid", "transport"); len(errs) == 0 {
		t.Fatal("host transport accepted invalid value")
	}
	if !hostElem.Schema["private_key"].Sensitive {
		t.Fatal("host private_key must be sensitive")
	}

	hostResources := map[string][]string{
		"minicloud_host_installation":    {"prefix", "state_dir", "version", "archive", "systemd", "service_state", "remove_state_on_destroy", "current_version"},
		"minicloud_host_setup":           {"prefix", "state_dir", "tenant", "admin_subject", "admin_email", "client_id", "client_secret", "credentials_file"},
		"minicloud_host_backup_repo":     {"path", "passphrase", "passphrase_file", "keep_last", "keep_daily", "keep_weekly", "keep_monthly", "remove_on_destroy"},
		"minicloud_host_backup_snapshot": {"repo", "passphrase", "state_dir", "resource_uid", "triggers", "delete_on_destroy", "snapshot_id"},
		"minicloud_host_restore":         {"repo", "passphrase", "snapshot_id", "state_dir", "resource_uid", "triggers", "restored"},
	}
	for name, fields := range hostResources {
		res := p.ResourcesMap[name]
		if res == nil {
			t.Fatalf("missing host resource %s", name)
		}
		for _, field := range fields {
			if res.Schema[field] == nil {
				t.Fatalf("%s missing schema field %q", name, field)
			}
		}
	}
	if !p.ResourcesMap["minicloud_host_setup"].Schema["client_secret"].Sensitive {
		t.Fatal("minicloud_host_setup client_secret must be sensitive")
	}
	for _, name := range []string{"minicloud_host_backup_repo", "minicloud_host_backup_snapshot", "minicloud_host_restore"} {
		if !p.ResourcesMap[name].Schema["passphrase"].Sensitive {
			t.Fatalf("%s passphrase must be sensitive", name)
		}
	}
}

func TestProviderPlatformResourcesSchema(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatalf("provider InternalValidate: %v", err)
	}
	resources := map[string][]string{
		"minicloud_subscription":      {"name", "plan", "uid", "state"},
		"minicloud_resource_lock":     {"project", "resource_group", "name", "kind", "provider_type", "type", "resource_name"},
		"minicloud_resource_identity": {"project", "resource_group", "provider_type", "type", "name", "principal_id", "client_id", "identity_key"},
		"minicloud_user":              {"name", "email", "password", "disabled", "uid"},
		"minicloud_group_member":      {"group_uid", "principal_uid"},
		"minicloud_application":       {"name", "redirect_uris", "scopes", "trusted", "public", "rotation_token", "client_secret"},
		"minicloud_dns_record":        {"project", "resource_group", "zone", "name", "type", "value", "ttl"},
		"minicloud_notify_channel":    {"project", "resource_group", "resource", "name", "type", "target"},
		"minicloud_vault_set":         {"name", "entries", "rotation_token", "uid", "version", "key_version"},
		"minicloud_transit_key":       {"name", "type", "derived", "convergent", "min_encryption_version", "rotation_token", "latest_version"},
		"minicloud_setting":           {"section", "value", "version"},
		"minicloud_resource_backup":   {"project", "resource_group", "provider_type", "type", "name", "triggers", "retain_on_destroy", "backup_uid", "path", "size_bytes", "created_at"},
		"minicloud_resource_restore":  {"project", "resource_group", "provider_type", "type", "name", "backup_uid", "triggers", "operation_uid", "operation_status"},
	}
	for name, fields := range resources {
		res := p.ResourcesMap[name]
		if res == nil {
			t.Fatalf("missing resource %s", name)
		}
		for _, field := range fields {
			if res.Schema[field] == nil {
				t.Fatalf("%s missing schema field %q", name, field)
			}
		}
	}
	for _, dataSource := range []string{"minicloud_resource", "minicloud_resource_secret", "minicloud_catalog"} {
		if p.DataSourcesMap[dataSource] == nil {
			t.Fatalf("missing data source %s", dataSource)
		}
	}
	for resourceName, field := range map[string]string{
		"minicloud_user":              "password",
		"minicloud_application":       "client_secret",
		"minicloud_resource_identity": "identity_key",
		"minicloud_vault_set":         "entries",
		"minicloud_setting":           "value",
	} {
		if !p.ResourcesMap[resourceName].Schema[field].Sensitive {
			t.Fatalf("%s.%s must be sensitive", resourceName, field)
		}
	}
	if !p.DataSourcesMap["minicloud_resource_secret"].Schema["value"].Sensitive {
		t.Fatal("minicloud_resource_secret.value must be sensitive")
	}
}
