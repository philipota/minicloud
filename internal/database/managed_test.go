package database

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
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
	argsJoined := strings.Join(spec.Args, " ")
	if !strings.Contains(argsJoined, "ssl=on") || !strings.Contains(argsJoined, "hba_file=/etc/minicloud/pg/pg_hba.conf") {
		t.Fatalf("postgres args missing TLS: %v", spec.Args)
	}
	var hasCert, hasKey, hasHBA bool
	for _, f := range spec.Files {
		switch f.Path {
		case "/etc/minicloud/pg/server.crt":
			hasCert = strings.Contains(f.Content, "BEGIN CERTIFICATE")
		case "/etc/minicloud/pg/server.key":
			hasKey = strings.Contains(f.Content, "BEGIN PRIVATE KEY") && f.Secret && f.Mode == 0o600
		case "/etc/minicloud/pg/pg_hba.conf":
			hasHBA = strings.Contains(f.Content, "hostssl") && strings.Contains(f.Content, "hostnossl all all all reject")
		}
	}
	if !hasCert || !hasKey || !hasHBA {
		t.Fatalf("postgres TLS files missing/incomplete: cert=%v key=%v hba=%v", hasCert, hasKey, hasHBA)
	}
	got := ManagedDSN("postgresql", 25432, "appsecret")
	if !strings.Contains(got, "127.0.0.1:25432/minicloud") || !strings.Contains(got, "sslmode=verify-full") {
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

type fakeRuntime struct {
	ensured  []cloudruntime.ServiceSpec
	deleted  []string
	observed []string
	calls    int
}

func (f *fakeRuntime) Ensure(ctx context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	f.calls++
	f.ensured = append(f.ensured, spec)
	return cloudruntime.ObservedState{Running: true}, nil
}
func (f *fakeRuntime) Observe(ctx context.Context, uid string) (cloudruntime.ObservedState, error) {
	f.calls++
	f.observed = append(f.observed, uid)
	return cloudruntime.ObservedState{Running: true}, nil
}
func (f *fakeRuntime) Delete(ctx context.Context, uid string) error {
	f.calls++
	f.deleted = append(f.deleted, uid)
	return nil
}
func (f *fakeRuntime) Logs(ctx context.Context, uid string, lines int) ([]string, error) {
	f.calls++
	return nil, nil
}

func TestEnsureManagedUsesManagedStateAndCredentials(t *testing.T) {
	dir := t.TempDir()
	rt := &fakeRuntime{}
	dsn1, err := EnsureManaged(context.Background(), RuntimeOptions{StateDir: dir, Runtime: rt, SkipWait: true}, "postgresql")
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
	if len(rt.ensured) != 1 || rt.ensured[0].ResourceUID != ManagedUID("postgresql") || rt.ensured[0].SecretEnv["POSTGRES_PASSWORD"] == "" {
		t.Fatalf("ensured=%+v", rt.ensured)
	}
	dsn2, err := EnsureManaged(context.Background(), RuntimeOptions{StateDir: dir, Runtime: rt, SkipWait: true}, "postgresql")
	if err != nil || dsn2 != dsn1 || len(rt.ensured) != 2 {
		t.Fatalf("second dsn=%s want=%s err=%v ensured=%d", dsn2, dsn1, err, len(rt.ensured))
	}
	if _, err := EnsureManaged(context.Background(), RuntimeOptions{StateDir: dir, Runtime: rt, SkipWait: true}, "mariadb"); err == nil {
		t.Fatal("mode switch accepted")
	}
	if running, err := ObserveManaged(context.Background(), RuntimeOptions{StateDir: dir, Runtime: rt}, "postgresql"); err != nil || !running || len(rt.observed) != 1 || rt.observed[0] != state.UID {
		t.Fatalf("observe running=%v err=%v observed=%v", running, err, rt.observed)
	}
	if err := RemoveManaged(context.Background(), RuntimeOptions{StateDir: dir, Runtime: rt}, "postgresql"); err != nil {
		t.Fatal(err)
	}
	if len(rt.deleted) != 1 || rt.deleted[0] != ManagedUID("postgresql") {
		t.Fatalf("deleted=%v", rt.deleted)
	}
	if _, err := os.Stat(filepath.Join(dir, "database.json")); !os.IsNotExist(err) {
		t.Fatal("managed state not removed")
	}
}

func TestEnsureManagedRequiresRuntimeAndRejectsExternalModes(t *testing.T) {
	dir := t.TempDir()
	if _, err := EnsureManaged(context.Background(), RuntimeOptions{StateDir: dir, SkipWait: true}, "postgresql"); err == nil || !strings.Contains(err.Error(), "runtime") {
		t.Fatalf("missing runtime accepted: %v", err)
	}
	for _, mode := range []string{"sqlite", "postgresql-external", "mariadb-external", "tidb-external"} {
		rt := &fakeRuntime{}
		if _, err := EnsureManaged(context.Background(), RuntimeOptions{StateDir: dir, Runtime: rt, SkipWait: true}, mode); err == nil || !strings.Contains(err.Error(), "non managé localement") {
			t.Fatalf("%s EnsureManaged err=%v", mode, err)
		}
		if err := RemoveManaged(context.Background(), RuntimeOptions{StateDir: dir, Runtime: rt}, mode); err == nil || !strings.Contains(err.Error(), "non managé localement") {
			t.Fatalf("%s RemoveManaged err=%v", mode, err)
		}
		if running, err := ObserveManaged(context.Background(), RuntimeOptions{StateDir: dir, Runtime: rt}, mode); err == nil || running || !strings.Contains(err.Error(), "non managé localement") {
			t.Fatalf("%s ObserveManaged running=%v err=%v", mode, running, err)
		}
		if rt.calls != 0 {
			t.Fatalf("%s called runtime %d times", mode, rt.calls)
		}
	}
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
