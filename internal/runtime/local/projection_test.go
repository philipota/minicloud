package local

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

func projectionSpec() cloudruntime.ServiceSpec {
	return cloudruntime.ServiceSpec{
		ResourceUID: "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d",
		Name:        "orders",
		Image:       testImage,
		SecretBindings: []cloudruntime.SecretBinding{
			{Name: "token", Ref: "secret://orders/token", Mode: 0o600, Path: "token", ReloadMode: "file-reload"},
		},
		Sidecars: []cloudruntime.Sidecar{{
			Name:  "db",
			Image: testImage,
			SecretBindings: []cloudruntime.SecretBinding{
				{Name: "dbpw", Ref: "secret://orders/dbpw", Mode: 0o600, Path: "db/dbpw", ReloadMode: "container-restart"},
			},
		}},
		SecretProjection: &cloudruntime.SecretProjection{
			TokenURL: "https://cloud.home.lab/identity/t1/v1/token",
			VaultURL: "https://cloud.home.lab/api/v1/keyvault/orders",
			ClientID: "client-1",
			Scope:    "api://minicloud/keyvault",
		},
	}
}

// testProjection returns a structurally complete projection identity for a
// test resource. It mirrors what providers/edge populate in production without
// requiring a store or PKI.
func testProjection(uid string) *cloudruntime.SecretProjection {
	return &cloudruntime.SecretProjection{
		TokenURL: "https://cloud.home.lab/identity/t1/v1/token",
		VaultURL: "https://cloud.home.lab/api/v1/secrets/projection",
		ClientID: "client-" + uid,
		Scope:    "api://minicloud/keyvault",
	}
}

func renderProjectionUnit(t *testing.T, spec cloudruntime.ServiceSpec, rootless, selinux bool) string {
	t.Helper()
	uid, gid := parseUserSpec(spec.User, 1001, 1001)
	unit, err := renderUnit(unitConfig{
		PodmanBin: "/usr/bin/podman", Spec: spec, Rootless: rootless, SELinux: selinux,
		UID: uid, GID: gid, OwnerUID: 1001, OwnerGID: 1001,
		HostPorts: unitHostPorts(), EnvFile: "/state/env", FilesDir: "/state/files", DataDir: "/state/data",
		Secrets:       buildSecretPlan(spec.ResourceUID, spec),
		ProjectionDir: "/state/projection", SecretSyncName: "",
		SidecarBinary:        "/usr/bin/minicloud-sidecar",
		SecretSyncConfigPath: "/state/secret-sync.json", SecretSyncIdentityDir: "/state/msi",
	})
	if err != nil {
		t.Fatal(err)
	}
	return unit
}

func TestRenderUnitProjectionInitOnceBeforeApp(t *testing.T) {
	spec := projectionSpec()
	spec.Files = nil
	unit := renderProjectionUnit(t, spec, false, false)

	// The blocking `--once` sync is a foreground ExecStartPre (--rm, no -d, no
	// --restart) and appears before the watcher and before ExecStart.
	assertOrdered(t, unit, []string{
		"ExecStartPre=", "/usr/bin/podman", "run", "--rm", "--pod", "minicloud-" + spec.ResourceUID + "-pod",
		"secret-sync", "--once",
		"--config", "/run/minicloud/secret-sync/config.json",
		"--root", "/run/minicloud/secrets",
		"ExecStartPre=", "/usr/bin/podman", "run", "-d", "--pod", "minicloud-" + spec.ResourceUID + "-pod",
		"--name", "minicloud-" + spec.ResourceUID + "-secret-sync",
		"secret-sync", "--watch",
		"ExecStart=", "/usr/bin/podman", "run", "-d", "--pod", "minicloud-" + spec.ResourceUID + "-pod",
	})
	if strings.Contains(unit, "secret-sync --once -d") || strings.Contains(unit, "run -d --pod minicloud-"+spec.ResourceUID+"-pod --rm") {
		t.Fatalf("blocking once sync must be foreground (no -d):\n%s", unit)
	}
}

func TestRenderUnitProjectionAppReadOnlySidecarReadWrite(t *testing.T) {
	spec := projectionSpec()
	spec.Files = nil
	unit := renderProjectionUnit(t, spec, false, false)

	// The application mounts the projection read-only.
	if !strings.Contains(unit, "--volume /state/projection:/run/minicloud/secrets:ro") {
		t.Fatalf("app must mount projection read-only:\n%s", unit)
	}
	// Both the once init and the watch sidecar mount it read-write.
	if got := strings.Count(unit, "--volume /state/projection:/run/minicloud/secrets:rw"); got != 2 {
		t.Fatalf("expected 2 read-write projection mounts (once + watch), got %d:\n%s", got, unit)
	}
}

func TestRenderUnitProjectionIdentityMountOnlyInSidecar(t *testing.T) {
	spec := projectionSpec()
	spec.Files = nil
	unit := renderProjectionUnit(t, spec, false, false)

	// The sidecar (once + watch) mounts the identity certificate dir read-only.
	if got := strings.Count(unit, "--volume /state/msi:/run/minicloud/msi:ro"); got < 2 {
		t.Fatalf("secret-sync sidecar must mount identity dir read-only, got %d:\n%s", got, unit)
	}
	// The application container must never mount the identity certificate dir.
	app := appExecStart(unit)
	if app == "" {
		t.Fatalf("ExecStart app line not found:\n%s", unit)
	}
	if strings.Contains(app, "/run/minicloud/msi") {
		t.Fatalf("application must not mount identity cert dir:\n%s", app)
	}
}

func appExecStart(unit string) string {
	idx := strings.Index(unit, "ExecStart=")
	if idx < 0 {
		return ""
	}
	rest := unit[idx:]
	if nl := strings.Index(rest, "\n"); nl >= 0 {
		return rest[:nl]
	}
	return rest
}

func TestBuildSecretSyncConfigHasNoSecretValues(t *testing.T) {
	spec := projectionSpec()
	cfg := buildSecretSyncConfig(spec)
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		`"tokenUrl"`, `"vaultUrl"`, `"clientId"`, `"scope"`,
		"secret://orders/token", "secret://orders/dbpw",
		`"path": "token"`, `"path": "db/dbpw"`,
		`"mode": 384`, // 0600
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("config JSON missing %q:\n%s", want, text)
		}
	}
	// No secret value may ever appear in the config JSON.
	for _, forbidden := range []string{"s3cret", "tok-value", "pw-value", "super-secret"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("secret value leaked in config JSON: %q", forbidden)
		}
	}
	// Bindings are shared with the runtime contract; ensure app + sidecar bindings merge.
	if len(cfg.Bindings) != 2 {
		t.Fatalf("bindings=%d want 2", len(cfg.Bindings))
	}
}

func TestDriverProjectionDirConfigAndCleanup(t *testing.T) {
	runner := &fakeRunner{}
	d, dir := newTestDriver(t, "", "", runner)
	spec := projectionSpec()
	uid := spec.ResourceUID
	if _, err := d.Ensure(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	projDir := projectionDirFor(dir, uid)
	st, err := os.Stat(projDir)
	if err != nil || !st.IsDir() || st.Mode().Perm() != 0o700 {
		t.Fatalf("projection dir st=%v err=%v", st, err)
	}
	cfgPath := secretSyncConfigPathFor(dir, uid)
	st, err = os.Stat(cfgPath)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("config st=%v err=%v", st, err)
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "secret://orders/token") {
		t.Fatalf("config missing binding ref:\n%s", raw)
	}
	for _, forbidden := range []string{"s3cret", "tok-value"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("secret value leaked in config JSON")
		}
	}
	// The app mounts the projection read-only and never sees the identity dir.
	unit := readFile(t, filepath.Join(dir, "systemd", "minicloud-"+uid+".service"))
	if !strings.Contains(unit, projDir+":/run/minicloud/secrets:ro") {
		t.Fatalf("app projection mount missing:\n%s", unit)
	}
	if strings.Contains(appExecStart(unit), "/run/minicloud/msi") {
		t.Fatalf("app must not mount identity dir:\n%s", unit)
	}
	// Delete removes the projection dir and config.
	if err := d.Delete(context.Background(), uid); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(projDir); !os.IsNotExist(err) {
		t.Fatalf("projection dir not removed: %v", err)
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("config not removed: %v", err)
	}
}
