package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readExampleHCL(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read example dir %s: %v", dir, err)
	}
	var b strings.Builder
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".tf") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		b.WriteString(string(raw))
		b.WriteString("\n")
	}
	return b.String()
}

func TestHomelabExampleDeclarativeHCL(t *testing.T) {
	bootstrap := readExampleHCL(t, "../examples/homelab/bootstrap")
	platform := readExampleHCL(t, "../examples/homelab/platform")
	if strings.TrimSpace(bootstrap) == "" || strings.TrimSpace(platform) == "" {
		t.Fatal("examples/homelab bootstrap/platform HCL missing")
	}

	for _, want := range []string{
		`resource "minicloud_host_installation"`,
		`resource "minicloud_host_setup"`,
		`resource "minicloud_host_backup_repo"`,
		`resource "minicloud_host_backup_snapshot"`,
		`resource "minicloud_host_restore"`,
		`host {`,
	} {
		if !strings.Contains(bootstrap, want) {
			t.Fatalf("bootstrap HCL missing %q", want)
		}
	}
	for _, want := range []string{
		`resource "minicloud_subscription"`,
		`resource "minicloud_project"`,
		`resource "minicloud_resource_group"`,
		`resource "minicloud_user"`,
		`resource "minicloud_group"`,
		`resource "minicloud_group_member"`,
		`resource "minicloud_role"`,
		`resource "minicloud_role_assignment"`,
		`resource "minicloud_application"`,
		`resource "minicloud_application" "drive"`,
		`resource "minicloud_application_role"`,
		`resource "minicloud_application_role_mapping"`,
		`resource "minicloud_vault_secret"`,
		`resource "minicloud_resource"`,
		`resource "minicloud_dns_record"`,
		`resource "minicloud_notify_channel"`,
		`resource "minicloud_resource_backup"`,
		`resource "minicloud_setting"`,
		`provider "minicloud"`,
		`host {`,
		`type           = "postgresql"`,
		`type           = "s3"`,
		`type           = "git"`,
		`type           = "drive"`,
		`type           = "notify"`,
		`type           = "broker"`,
		`type           = "vpn"`,
		`type           = "static"`,
		`type           = "container-app"`,
		`type           = "studio"`,
		`governanceDatabase = minicloud_resource.dbstudio_governance.name`,
		`databases =`,
		`users =`,
		`buckets =`,
		`peers =`,
		`files =`,
		`admin = {`,
		`oidc = {`,
		`section = "autonomy"`,
		`section = "backup"`,
		`section = "quotas"`,
	} {
		if !strings.Contains(platform, want) {
			t.Fatalf("platform HCL missing %q", want)
		}
	}
	forbidden := []string{
		"hors HCL", "podman exec", "minicloud vault", "provisioner", "local-exec",
		"remote-exec", "null_resource", "configuration initiale manuelle",
	}
	for name, content := range map[string]string{"bootstrap": bootstrap, "platform": platform} {
		lower := strings.ToLower(content)
		for _, marker := range forbidden {
			if strings.Contains(lower, strings.ToLower(marker)) {
				t.Fatalf("%s HCL contains forbidden manual marker %q", name, marker)
			}
		}
	}

	// Drive rename: the example must not advertise any files.<domain> host nor
	// keep the legacy files name/DNS record, and the drive host/OIDC/DNS must
	// point at drive.<domain>.
	for name, content := range map[string]string{"bootstrap": bootstrap, "platform": platform} {
		if strings.Contains(content, "files.") {
			t.Fatalf("%s HCL still references a files.<domain> host", name)
		}
		if strings.Contains(content, `"files"`) {
			t.Fatalf("%s HCL still references the legacy files name/DNS record", name)
		}
	}
	for _, want := range []string{
		`resource "minicloud_dns_record" "drive"`,
		`https://drive.${var.domain}/api/auth/oidc/callback`,
		`required_permission = "shared/git/use"`,
		`required_permission = "shared/drive/use"`,
		`"drive.${var.domain}"`,
		`name = "drive", quotaGb = 20`,
		`resource "minicloud_dns_record" "mqtt"`,
		`resource "minicloud_dns_record" "broker"`,
		`"mqtt.${var.domain}"`,
		`"broker.${var.domain}"`,
		`consoleHost = "broker.${var.domain}"`,
	} {
		if !strings.Contains(platform, want) {
			t.Fatalf("platform HCL missing expected marker %q", want)
		}
	}

	vars, err := os.ReadFile("../examples/homelab/platform/variables.tf")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(vars), "@sha256:") < 9 {
		t.Fatalf("all example image variables must be pinned with @sha256 digests, got %d", strings.Count(string(vars), "@sha256:"))
	}
	for _, secretVar := range []string{"admin_password", "forgejo_admin_password", "drive_admin_password", "sql_app_password", "messaging_app_password", "messaging_client_secret"} {
		if !strings.Contains(string(vars), `variable "`+secretVar+`"`) {
			t.Fatalf("platform variables missing sensitive variable %q", secretVar)
		}
	}
	if strings.Count(string(vars), "sensitive   = true") < 6 {
		t.Fatal("platform variables do not mark all secret variables sensitive")
	}
	if _, err := os.Stat("../examples/homelab/main.tf"); !os.IsNotExist(err) {
		t.Fatalf("legacy examples/homelab/main.tf should be moved to platform/: err=%v", err)
	}
}
