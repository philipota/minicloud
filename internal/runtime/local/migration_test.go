package local

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

func writeLegacyResource(t *testing.T, dir, uid string) (string, string) {
	t.Helper()
	oldUnitDir := filepath.Join(dir, "old-systemd")
	if err := os.MkdirAll(oldUnitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldUnitPath := filepath.Join(oldUnitDir, "minicloud-"+uid+".service")
	if err := os.WriteFile(oldUnitPath, []byte("[Service]\nExecStart=/usr/bin/crun run --bundle old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resDir := filepath.Join(dir, "resources", uid)
	for path, content := range map[string]string{
		"bundle/config.json":   `{"ociVersion":"1.0.2"}`,
		"rootfs/bin/app":       "binary",
		"run.sh":               "#!/bin/sh\n",
		"secrets/OLD_SECRET":   "legacy-secret",
		"data/data/orders.txt": "keep",
	} {
		full := filepath.Join(resDir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	meta := resourceMeta{
		UID: uid, Name: "orders", Image: "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57",
		Unit: oldUnitPath, Ports: map[string]int{"postgres": 15000},
	}
	raw, _ := json.Marshal(meta)
	if err := os.WriteFile(filepath.Join(resDir, "resource.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return oldUnitPath, resDir
}

func TestObserveTreatsLegacyResourceAsStopped(t *testing.T) {
	runner := &fakeRunner{active: true}
	d, dir := newTestDriver(t, "", "", runner)
	uid := "11111111-1111-7111-8111-111111111111"
	writeLegacyResource(t, dir, uid)
	obs, err := d.Observe(context.Background(), uid)
	if err != nil {
		t.Fatal(err)
	}
	if obs.Running {
		t.Fatalf("legacy resource must be reported stopped: %+v", obs)
	}
}

func TestEnsureMigratesLegacyWithoutTouchingData(t *testing.T) {
	runner := &fakeRunner{}
	d, dir := newTestDriver(t, "", "", runner)
	uid := "11111111-1111-7111-8111-111111111111"
	oldUnitPath, resDir := writeLegacyResource(t, dir, uid)
	spec := cloudruntime.ServiceSpec{
		ResourceUID: uid, Name: "orders", Image: "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57",
		SecretEnv: map[string]string{"TOKEN": "new"},
		Ports:     []cloudruntime.Port{{Name: "postgres", ContainerPort: 5432}},
		Volumes:   []cloudruntime.Volume{{Name: "data", ContainerPath: "/var/lib/postgresql/data"}},
	}
	obs, err := d.Ensure(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if !runner.hasCall(systemctlLine("disable", "--now", "minicloud-"+uid+".service")) {
		t.Fatalf("legacy unit not disabled:\n%s", runner.joined())
	}
	if _, err := os.Stat(oldUnitPath); !os.IsNotExist(err) {
		t.Fatalf("legacy unit still exists: %v", err)
	}
	for _, rel := range []string{"bundle", "rootfs", "run.sh"} {
		if _, err := os.Stat(filepath.Join(resDir, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Fatalf("legacy artifact %s still exists: %v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(resDir, "secrets", "OLD_SECRET")); !os.IsNotExist(err) {
		t.Fatalf("legacy plaintext secret still exists: %v", err)
	}
	if raw := readFile(t, filepath.Join(resDir, "data", "data", "orders.txt")); raw != "keep" {
		t.Fatalf("data altered: %q", raw)
	}
	unit := readFile(t, obs.Unit)
	if !strings.Contains(unit, "ExecStart=/usr/bin/podman run") {
		t.Fatalf("new unit not rendered:\n%s", unit)
	}
	var meta resourceMeta
	raw, err := os.ReadFile(filepath.Join(resDir, "resource.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Runtime != localRuntimeName {
		t.Fatalf("meta runtime=%q", meta.Runtime)
	}
	if got := runner.secrets["minicloud-"+uid+"-env-TOKEN"]; got != "new" {
		t.Fatalf("new secret not created: %v", runner.secrets)
	}
	if !runner.hasCall(systemctlLine("enable", "--now", "minicloud-"+uid+".service")) {
		t.Fatalf("new unit not started:\n%s", runner.joined())
	}
}

func TestDeleteRemovesLegacyArtifacts(t *testing.T) {
	runner := &fakeRunner{}
	d, dir := newTestDriver(t, "", "", runner)
	uid := "11111111-1111-7111-8111-111111111111"
	oldUnitPath, resDir := writeLegacyResource(t, dir, uid)
	if err := d.Delete(context.Background(), uid); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldUnitPath); !os.IsNotExist(err) {
		t.Fatalf("legacy unit not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(resDir, "data", "data", "orders.txt")); err != nil {
		t.Fatalf("legacy persistent data must be preserved: %v", err)
	}
	if _, err := os.Stat(filepath.Join(resDir, "meta.json")); !os.IsNotExist(err) {
		t.Fatalf("legacy runtime metadata not removed: %v", err)
	}
	if !runner.hasCall(fmt.Sprintf("/usr/bin/podman pod rm -f minicloud-%s-pod", uid)) {
		t.Fatalf("podman pod not removed:\n%s", runner.joined())
	}
}

func TestEnsureMigratesLegacyUUIDLayoutToReadablePodsLayout(t *testing.T) {
	runner := &fakeRunner{}
	d, dir := newTestDriver(t, "", "", runner)
	uid := "11111111-1111-7111-8111-111111111111"
	oldUnitPath, oldResDir := writeLegacyResource(t, dir, uid)
	spec := cloudruntime.ServiceSpec{
		ResourceUID: uid, Name: "orders",
		Tenant: "acme", ServiceType: "paas", Service: "postgresql", Instance: "orders",
		Image:     "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57",
		SecretEnv: map[string]string{"TOKEN": "new"},
		Ports:     []cloudruntime.Port{{Name: "postgres", ContainerPort: 5432}},
		Volumes:   []cloudruntime.Volume{{Name: "data", ContainerPath: "/var/lib/postgresql/data"}},
	}
	obs, err := d.Ensure(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	names := deploymentNamesFor(spec)
	if filepath.Base(obs.Unit) != names.Unit {
		t.Fatalf("unit=%q want=%q", obs.Unit, names.Unit)
	}
	if !runner.hasCall(systemctlLine("disable", "--now", "minicloud-"+uid+".service")) {
		t.Fatalf("legacy unit not disabled:\n%s", runner.joined())
	}
	if _, err := os.Stat(oldUnitPath); !os.IsNotExist(err) {
		t.Fatalf("legacy unit still exists: %v", err)
	}
	if !runner.hasCall("/usr/bin/podman pod rm -f minicloud-" + uid + "-pod") {
		t.Fatalf("legacy pod not removed:\n%s", runner.joined())
	}
	if _, err := os.Stat(oldResDir); !os.IsNotExist(err) {
		t.Fatalf("legacy UUID directory not removed after migration: %v", err)
	}
	newDir := d.resourceDirFor(names)
	if raw := readFile(t, filepath.Join(newDir, "volumes", "data", "orders.txt")); raw != "keep" {
		t.Fatalf("data altered across legacy->readable migration: %q", raw)
	}
	if !runner.hasCall(systemctlLine("enable", "--now", names.Unit)) {
		t.Fatalf("new readable unit not started:\n%s", runner.joined())
	}
	if _, ok := runner.secrets[names.Base+"-env-TOKEN"]; !ok {
		t.Fatalf("readable secret prefix not used: %v", runner.secrets)
	}
}

func TestEnsureMigratesOrphanLegacyDirectory(t *testing.T) {
	runner := &fakeRunner{}
	d, dir := newTestDriver(t, "", "", runner)
	uid := "22222222-2222-7222-8222-222222222222"
	legacyDir := filepath.Join(dir, "resources", uid)
	if err := os.MkdirAll(filepath.Join(legacyDir, "data", "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "data", "data", "orders.txt"), []byte("orphan-keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	spec := cloudruntime.ServiceSpec{
		ResourceUID: uid, Name: "orders",
		Tenant: "acme", ServiceType: "paas", Service: "postgresql", Instance: "orders",
		Image:   "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57",
		Ports:   []cloudruntime.Port{{Name: "postgres", ContainerPort: 5432}},
		Volumes: []cloudruntime.Volume{{Name: "data", ContainerPath: "/var/lib/postgresql/data"}},
	}
	if _, err := d.Ensure(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	names := deploymentNamesFor(spec)
	if !runner.hasCall(systemctlLine("disable", "--now", "minicloud-"+uid+".service")) {
		t.Fatalf("orphan legacy unit not disabled:\n%s", runner.joined())
	}
	if !runner.hasCall("/usr/bin/podman pod rm -f minicloud-" + uid + "-pod") {
		t.Fatalf("orphan legacy pod not removed:\n%s", runner.joined())
	}
	if _, err := os.Stat(legacyDir); !os.IsNotExist(err) {
		t.Fatalf("orphan legacy directory still exists: %v", err)
	}
	newDir := d.resourceDirFor(names)
	if raw := readFile(t, filepath.Join(newDir, "volumes", "data", "orders.txt")); raw != "orphan-keep" {
		t.Fatalf("orphan data not migrated: %q", raw)
	}
}
