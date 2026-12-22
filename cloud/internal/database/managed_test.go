package database

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cloudruntime "github.com/philipota/arp-homelab/cloud/internal/runtime"
)

func TestParseModes(t *testing.T) {
	cases := map[string]string{
		"":                    "sqlite",
		"sqlite":              "sqlite",
		"mariadb":             "mysql",
		"postgresql":          "postgresql",
		"mariadb-external":    "mysql",
		"postgresql-external": "postgresql",
		"tidb-external":       "mysql",
	}
	for in, driver := range cases {
		p, err := Parse(in)
		if err != nil {
			t.Fatalf("parse %q: %v", in, err)
		}
		if p.Info.Driver != driver {
			t.Fatalf("parse %q driver=%q want %q", in, p.Info.Driver, driver)
		}
	}
	if _, err := Parse("oracle"); err == nil {
		t.Fatal("invalid mode accepted")
	}
}

func TestBuildManagedSpecAndDSN(t *testing.T) {
	parsed, _ := Parse("postgresql")
	spec, err := BuildManagedSpec(t.TempDir(), parsed, 25432, managedCredentials{App: "appsecret"})
	if err != nil {
		t.Fatal(err)
	}
	if !spec.HostNetwork || !strings.Contains(spec.Image, "postgres") || spec.Ports[0].HostPort != 25432 {
		t.Fatalf("spec=%+v", spec)
	}
	if got := ManagedDSN("postgresql", 25432, "appsecret"); !strings.Contains(got, "127.0.0.1:25432/minicloud") {
		t.Fatalf("dsn=%s", got)
	}
	parsed, _ = Parse("mariadb")
	spec, err = BuildManagedSpec(t.TempDir(), parsed, 23306, managedCredentials{App: "a", Root: "r"})
	if err != nil {
		t.Fatal(err)
	}
	if spec.SecretEnv["MARIADB_ROOT_PASSWORD"] != "r" || !strings.Contains(spec.Args[0], "mariadbd") {
		t.Fatalf("mariadb spec=%+v", spec)
	}
	if ManagedUnitForMode("postgresql") != "minicloud-control-plane-db-postgresql.service" {
		t.Fatalf("unit=%s", ManagedUnitForMode("postgresql"))
	}
}

type fakeRunner struct{ cmds []string }

func (f *fakeRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	f.cmds = append(f.cmds, strings.Join(append([]string{name}, args...), " "))
	for _, a := range args {
		if a == "is-active" {
			return []byte("active\n"), nil
		}
	}
	return nil, nil
}

type fakePreparer struct{}

func (fakePreparer) Prepare(ctx context.Context, image, rootfs string) error {
	return os.MkdirAll(rootfs, 0o755)
}

func TestEnsureManagedUsesManagedStateAndCredentials(t *testing.T) {
	dir := t.TempDir()
	runner := &fakeRunner{}
	dsn1, err := EnsureManaged(context.Background(), RuntimeOptions{StateDir: dir, SystemdDir: filepath.Join(dir, "systemd"), Runner: runner, Preparer: fakePreparer{}, SkipWait: true}, "postgresql")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dsn1, "127.0.0.1:") || !strings.Contains(dsn1, "/minicloud") {
		t.Fatalf("dsn=%s", dsn1)
	}
	state, err := LoadManagedState(dir)
	if err != nil || state.Engine != "postgresql" || state.Port <= 0 {
		t.Fatalf("state=%+v err=%v", state, err)
	}
	dsn2, err := EnsureManaged(context.Background(), RuntimeOptions{StateDir: dir, SystemdDir: filepath.Join(dir, "systemd"), Runner: runner, Preparer: fakePreparer{}, SkipWait: true}, "postgresql")
	if err != nil || dsn2 != dsn1 {
		t.Fatalf("second dsn=%s want=%s err=%v", dsn2, dsn1, err)
	}
	unit := filepath.Join(dir, "systemd", "minicloud-control-plane-db-postgresql.service")
	if _, err := os.Stat(unit); err != nil {
		t.Fatalf("unit missing: %v", err)
	}
	if _, err := EnsureManaged(context.Background(), RuntimeOptions{StateDir: dir, SystemdDir: filepath.Join(dir, "systemd"), Runner: runner, Preparer: fakePreparer{}, SkipWait: true}, "mariadb"); err == nil {
		t.Fatal("mode switch accepted")
	}
	if err := RemoveManaged(context.Background(), RuntimeOptions{StateDir: dir, SystemdDir: filepath.Join(dir, "systemd"), Runner: runner, Preparer: fakePreparer{}}, "postgresql"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "database.json")); !os.IsNotExist(err) {
		t.Fatal("managed state not removed")
	}
}

type fakeRuntime struct {
	ensured []cloudruntime.ServiceSpec
}

func (f *fakeRuntime) Ensure(ctx context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	f.ensured = append(f.ensured, spec)
	return cloudruntime.ObservedState{Running: true}, nil
}
func (f *fakeRuntime) Observe(ctx context.Context, uid string) (cloudruntime.ObservedState, error) {
	return cloudruntime.ObservedState{Running: true}, nil
}
func (f *fakeRuntime) Delete(ctx context.Context, uid string) error { return nil }
func (f *fakeRuntime) Logs(ctx context.Context, uid string, lines int) ([]string, error) {
	return nil, nil
}

func TestManagedStateAndCredentials(t *testing.T) {
	dir := t.TempDir()
	creds, err := loadOrCreateCredentials(dir, "mariadb")
	if err != nil || creds.App == "" || creds.Root == "" {
		t.Fatalf("creds=%+v err=%v", creds, err)
	}
	st := ManagedState{Mode: "mariadb", Engine: "mariadb", UID: ManagedUID("mariadb"), Port: 23306, Image: ManagedImage("mariadb"), CreatedAt: time.Now().UTC()}
	if err := saveManagedState(dir, st); err != nil {
		t.Fatal(err)
	}
	got, err := LoadManagedState(dir)
	if err != nil || got.Port != 23306 {
		t.Fatalf("state=%+v err=%v", got, err)
	}
	info, _ := os.Stat(filepath.Join(dir, "database.credentials.json"))
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("perm=%o", info.Mode().Perm())
	}
	dsn, err := ManagedDSNForState(dir)
	if err != nil || !strings.Contains(dsn, "127.0.0.1:23306") {
		t.Fatalf("dsn=%s err=%v", dsn, err)
	}
}

func TestStateConfigDefaultsSQLite(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bootstrap.json"), []byte(`{"stateDir":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, _, err := StateConfig(dir)
	if err != nil || p.Info.Driver != "sqlite" {
		t.Fatalf("parsed=%+v err=%v", p, err)
	}
}

func TestManagedSpecGrantsRequiredCapabilities(t *testing.T) {
	for _, mode := range []string{"postgresql", "mariadb"} {
		parsed, _ := Parse(mode)
		spec, err := BuildManagedSpec(t.TempDir(), parsed, 25432, managedCredentials{App: "a", Root: "r"})
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(spec.Capabilities, ",")
		for _, want := range []string{"CAP_CHOWN", "CAP_SETUID", "CAP_SETGID"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("%s missing %s in %v", mode, want, spec.Capabilities)
			}
		}
	}
}

func TestStateRuntimeBackend(t *testing.T) {
	dir := t.TempDir()
	if got := StateRuntimeBackend(dir); got != "" {
		t.Fatalf("missing config got=%q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "bootstrap.json"), []byte(`{"runtimeBackend":"local-systemd-podman"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := StateRuntimeBackend(dir); got != "local-systemd-podman" {
		t.Fatalf("got=%q", got)
	}
}
