package lifecycle

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"github.com/philipota/minicloud/internal/bootstrap"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/edge"
	"github.com/philipota/minicloud/internal/store"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/account"
)

func TestMain(m *testing.M) {
	if cur, err := account.Current(); err == nil {
		_ = os.Setenv("MINICLOUD_APP_USER", cur.User)
		_ = os.Setenv("MINICLOUD_APP_GROUP", cur.Group)
	}
	os.Exit(m.Run())
}

type fakeRunner struct{ cmds []string }

func (f *fakeRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	f.cmds = append(f.cmds, name+" "+strings.Join(args, " "))
	if name == "systemctl" && len(args) > 0 && args[0] == "is-active" {
		return []byte("active\n"), nil
	}
	return []byte("ok"), nil
}

func makeRelease(t *testing.T, dir, version string) string {
	t.Helper()
	archive, _, err := WriteArchive(dir, version, "linux", "amd64", map[string][]byte{
		"bin/minicloudctl": []byte("#!/bin/sh\n"), "bin/minicloudd": []byte("#!/bin/sh\n"), "bin/minicloud-sidecar": []byte("#!/bin/sh\n"), "bin/terraform-provider-minicloud": []byte("#!/bin/sh\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	return archive
}

func TestInstalledSidecarPathUsesCurrentRelease(t *testing.T) {
	prefix := t.TempDir()
	if got := installedSidecarPath(InstallConfig{Prefix: prefix}); got != "" {
		t.Fatalf("missing sidecar should return empty, got %q", got)
	}
	binDir := filepath.Join(prefix, "current", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sidecar := filepath.Join(binDir, "minicloud-sidecar")
	if err := os.WriteFile(sidecar, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := installedSidecarPath(InstallConfig{Prefix: prefix}); got != sidecar {
		t.Fatalf("sidecar=%q want %q", got, sidecar)
	}
}

func TestStateMigrationLogicalExportImportAndUnsupportedModeSwitch(t *testing.T) {
	ctx := context.Background()
	srcDir := t.TempDir()
	src, err := store.Open("file:" + filepath.Join(srcDir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := src.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	value, _ := json.Marshal("migrated-marker")
	if err := src.SaveSetting(ctx, domain.Setting{Section: "migration-check", Value: value}); err != nil {
		t.Fatal(err)
	}
	_ = src.Close()
	logicalPath, sqlitePath, err := exportStateMigration(ctx, srcDir, "sqlite", "postgresql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(logicalPath); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sqlitePath); err != nil {
		t.Fatal(err)
	}
	dstDir := t.TempDir()
	if err := importStateMigration(ctx, dstDir, logicalPath); err != nil {
		t.Fatal(err)
	}
	dst, err := store.Open("file:" + filepath.Join(dstDir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	setting, err := dst.GetSetting(ctx, "migration-check")
	if err != nil {
		t.Fatal(err)
	}
	var got string
	if err := json.Unmarshal(setting.Value, &got); err != nil || got != "migrated-marker" {
		t.Fatalf("imported marker=%q err=%v", got, err)
	}
	// A non-SQLite source mode cannot be switched to another mode implicitly.
	prefix := t.TempDir()
	if err := SaveInstallConfig(InstallConfig{Prefix: prefix, StateDir: srcDir, DatabaseMode: "postgresql"}); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Manager{Runner: &fakeRunner{}}).Install(ctx, InstallOptions{Prefix: prefix, DatabaseMode: "sqlite", NoSystemd: true}); err == nil || !strings.Contains(err.Error(), "non supporté") {
		t.Fatalf("unsupported mode switch err=%v", err)
	}
}

func TestRootlessSystemdUnitEnablesLingerAndUserSystemctl(t *testing.T) {
	unit := RenderSystemdUnitFor("/opt/minicloud", "/var/lib/minicloud", "", true)
	if !strings.Contains(unit, "WantedBy=default.target") || strings.Contains(unit, "multi-user.target") {
		t.Fatalf("rootless unit must target default.target:\n%s", unit)
	}
	if !strings.Contains(unit, "StartLimitIntervalSec=0") {
		t.Fatalf("unit must not enter permanent start-limit lockout:\n%s", unit)
	}
	if strings.Contains(unit, "RestartSec=") {
		t.Fatalf("unit must not rely on a fixed restart delay for readiness:\n%s", unit)
	}
	runner := &fakeRunner{}
	m := NewManager()
	m.Runner = runner
	cfg := InstallConfig{NoSystemd: false, Rootless: true, AppUser: "app", SystemdDir: t.TempDir()}
	if err := m.startService(context.Background(), cfg, true); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(runner.cmds, "\n")
	for _, want := range []string{
		"loginctl enable-linger app",
		"systemctl --user daemon-reload",
		"systemctl --user enable minicloudd.service",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("rootless start missing %q:\n%s", want, joined)
		}
	}
}

func TestArchiveWriteExtractChecksumAndTraversal(t *testing.T) {
	dir := t.TempDir()
	archive := makeRelease(t, dir, "1.2.3")
	sums, _ := os.ReadFile(filepath.Join(dir, ChecksumsName()))
	sum, err := ChecksumFor(string(sums), filepath.Base(archive))
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyChecksum(archive, sum); err != nil {
		t.Fatal(err)
	}
	// A second architecture merges into the same checksum file.
	archive2, sumsPath2, err := WriteArchive(dir, "1.2.3", "linux", "arm64", map[string][]byte{
		"bin/minicloudctl": []byte("#!/bin/sh\n"), "bin/minicloudd": []byte("#!/bin/sh\n"), "bin/minicloud-sidecar": []byte("#!/bin/sh\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	sums2, _ := os.ReadFile(sumsPath2)
	if _, err := ChecksumFor(string(sums2), filepath.Base(archive)); err != nil {
		t.Fatalf("amd64 checksum lost: %v (%s)", err, sums2)
	}
	if _, err := ChecksumFor(string(sums2), filepath.Base(archive2)); err != nil {
		t.Fatalf("arm64 checksum missing: %v (%s)", err, sums2)
	}
	if err := VerifyChecksum(archive, strings.Repeat("0", 64)); err == nil {
		t.Fatal("bad checksum accepted")
	}
	dest := filepath.Join(dir, "extract")
	ver, err := ExtractArchive(archive, dest)
	if err != nil || ver != "1.2.3" {
		t.Fatalf("extract ver=%q err=%v", ver, err)
	}
	fi, err := os.Stat(filepath.Join(dest, "bin", "minicloudd"))
	if err != nil || fi.Mode().Perm()&0o111 == 0 {
		t.Fatalf("minicloudd mode=%v err=%v", fi, err)
	}
	// traversal archive
	bad := filepath.Join(dir, "bad.tar.gz")
	f, _ := os.Create(bad)
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	_ = tw.WriteHeader(&tar.Header{Name: "../evil", Mode: 0o644, Size: 1})
	_, _ = tw.Write([]byte("x"))
	_ = tw.Close()
	_ = gw.Close()
	_ = f.Close()
	if _, err := ExtractArchive(bad, filepath.Join(dir, "bad")); err == nil {
		t.Fatal("traversal accepted")
	}
}

func TestInstallStatusIdempotentAndProviderInstall(t *testing.T) {
	dir := t.TempDir()
	archive := makeRelease(t, filepath.Join(dir, "release"), "1.2.3")
	prefix := filepath.Join(dir, "opt")
	state := filepath.Join(dir, "state")
	unitDir := filepath.Join(dir, "systemd")
	runner := &fakeRunner{}
	mgr := &Manager{Runner: runner}
	opts := InstallOptions{Prefix: prefix, StateDir: state, Listen: "127.0.0.1:19443", PublicURL: "http://127.0.0.1:19443", SystemdDir: unitDir, Archive: archive, NoStart: true, DNSListen: "127.0.0.1:15353", IngressHTTPListen: "127.0.0.1:18080", ACMEEmail: "a@example.test", PublicIP: "203.0.113.5"}
	st, err := mgr.Install(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if st.Current != "1.2.3" || st.Config.StateDir != state || st.Config.DNSListen != "127.0.0.1:15353" {
		t.Fatalf("status=%+v", st)
	}
	if st.SetupToken == "" {
		t.Fatal("initial install must return the one-time setup token")
	}
	if statusAgain, err := mgr.Status(context.Background(), prefix); err != nil || statusAgain.SetupToken != "" {
		t.Fatalf("status must not reprint setup token: %+v err=%v", statusAgain, err)
	}
	fi, _ := os.Stat(filepath.Join(prefix, "install.json"))
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("install.json mode=%o", fi.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(state, "state.db")); err != nil {
		t.Fatal(err)
	}
	unit, _ := os.ReadFile(filepath.Join(unitDir, "minicloudd.service"))
	if !strings.Contains(string(unit), filepath.Join(prefix, "current", "bin", "minicloudd")) || !strings.Contains(string(unit), "--state-dir "+state) {
		t.Fatalf("unit=%s", unit)
	}
	if len(runner.cmds) < 2 || !strings.Contains(strings.Join(runner.cmds, ","), "daemon-reload") {
		t.Fatalf("systemd cmds=%v", runner.cmds)
	}
	// Provider install.
	dest, err := mgr.ProviderInstall(context.Background(), prefix, "", filepath.Join(dir, "mirror"), filepath.Join(dir, "minicloud.tfrc"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatal(err)
	}
	rc, _ := os.ReadFile(filepath.Join(dir, "minicloud.tfrc"))
	if !strings.Contains(string(rc), "filesystem_mirror") {
		t.Fatalf("tfrc=%s", rc)
	}
	// Dry-run creates nothing and still reports the archive version.
	dryPrefix := filepath.Join(dir, "dry")
	dryStatus, err := mgr.Install(context.Background(), InstallOptions{Prefix: dryPrefix, Archive: archive, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if dryStatus.Current != "1.2.3" || dryStatus.Config.Version != "1.2.3" || dryStatus.HealthURL == "" || dryStatus.SetupToken != "" {
		t.Fatalf("dry-run status=%+v", dryStatus)
	}
	if _, err := os.Stat(dryPrefix); !os.IsNotExist(err) {
		t.Fatal("dry-run modified prefix")
	}
}

func TestUpdateAndAutomaticRollbackAndRollback(t *testing.T) {
	dir := t.TempDir()
	a1 := makeRelease(t, filepath.Join(dir, "r1"), "1.0.0")
	a2 := makeRelease(t, filepath.Join(dir, "r2"), "2.0.0")
	prefix := filepath.Join(dir, "opt")
	state := filepath.Join(dir, "state")
	unitDir := filepath.Join(dir, "systemd")
	runner := &fakeRunner{}
	healthy := true
	mgr := &Manager{Runner: runner, HealthCheck: func(ctx context.Context, listen string) error {
		if !healthy {
			return errors.New("health down")
		}
		return nil
	}, HealthTries: 1, HealthDelay: 1}
	if _, err := mgr.Install(context.Background(), InstallOptions{Prefix: prefix, StateDir: state, SystemdDir: unitDir, Archive: a1, NoStart: true, Listen: "127.0.0.1:19443"}); err != nil {
		t.Fatal(err)
	}
	// Update with failing health: automatic rollback restores 1.0.0.
	healthy = false
	if _, err := mgr.Update(context.Background(), InstallOptions{Prefix: prefix, Archive: a2}); err == nil {
		t.Fatal("expected update failure")
	}
	cur, _ := currentVersionLink(prefix, "current")
	cfg, _ := LoadInstallConfig(prefix)
	if cur != "1.0.0" || cfg.Version != "1.0.0" {
		t.Fatalf("auto rollback cur=%s cfg=%s", cur, cfg.Version)
	}
	if len(ListSnapshots(state)) == 0 {
		t.Fatal("pre-update snapshot missing")
	}
	// Successful update to 2.0.0.
	healthy = true
	if _, err := mgr.Update(context.Background(), InstallOptions{Prefix: prefix, Archive: a2}); err != nil {
		t.Fatal(err)
	}
	cur, _ = currentVersionLink(prefix, "current")
	prev, _ := currentVersionLink(prefix, "previous")
	if cur != "2.0.0" || prev != "1.0.0" {
		t.Fatalf("after update cur=%s prev=%s", cur, prev)
	}
	// Explicit rollback restores 1.0.0.
	if _, err := mgr.Rollback(context.Background(), InstallOptions{Prefix: prefix}); err != nil {
		t.Fatal(err)
	}
	cur, _ = currentVersionLink(prefix, "current")
	if cur != "1.0.0" {
		t.Fatalf("after rollback cur=%s", cur)
	}
	// Restore-state requires --yes.
	if _, err := mgr.Rollback(context.Background(), InstallOptions{Prefix: prefix, RestoreState: true}); err == nil {
		t.Fatal("restore-state without yes accepted")
	}
}

func TestReconfigureOptionsRollbackOnHealthFailure(t *testing.T) {
	dir := t.TempDir()
	a1 := makeRelease(t, filepath.Join(dir, "r1"), "1.0.0")
	prefix := filepath.Join(dir, "opt")
	state := filepath.Join(dir, "state")
	unitDir := filepath.Join(dir, "systemd")
	runner := &fakeRunner{}
	healthy := true
	mgr := &Manager{Runner: runner, HealthCheck: func(ctx context.Context, listen string) error {
		if !healthy {
			return errors.New("health down")
		}
		return nil
	}, HealthTries: 1, HealthDelay: 1}
	base := InstallOptions{
		Prefix: prefix, StateDir: state, SystemdDir: unitDir, Archive: a1,
		Listen: "127.0.0.1:19443", PublicURL: "http://127.0.0.1:19443", IngressHTTPSListen: "127.0.0.1:18080",
	}
	if _, err := mgr.Install(context.Background(), base); err != nil {
		t.Fatal(err)
	}
	// Reconfigure listen/public-url/ingress with a failing healthcheck.
	healthy = false
	reconf := base
	reconf.Listen = "127.0.0.1:19444"
	reconf.PublicURL = "http://127.0.0.1:19444"
	reconf.IngressHTTPSListen = "127.0.0.1:18081"
	if _, err := mgr.Install(context.Background(), reconf); err == nil {
		t.Fatal("expected reconfigure failure")
	}
	cfg, err := LoadInstallConfig(prefix)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != "127.0.0.1:19443" || cfg.PublicURL != "http://127.0.0.1:19443" || cfg.IngressHTTPSListen != "127.0.0.1:18080" || cfg.IngressHTTPListen != "" {
		t.Fatalf("install.json not rolled back: %+v", cfg)
	}
	bootRaw, _ := os.ReadFile(filepath.Join(state, "bootstrap.json"))
	if !strings.Contains(string(bootRaw), "127.0.0.1:19443") || strings.Contains(string(bootRaw), "127.0.0.1:19444") {
		t.Fatalf("bootstrap.json not rolled back: %s", bootRaw)
	}
	cur, _ := currentVersionLink(prefix, "current")
	if cur != "1.0.0" {
		t.Fatalf("current=%s", cur)
	}
	if !strings.Contains(strings.Join(runner.cmds, ","), "restart minicloudd.service") {
		t.Fatalf("old service was not restarted after rollback: %v", runner.cmds)
	}
}

func TestResolveGitHubReleaseLatestFilterAndChecksum(t *testing.T) {
	dir := t.TempDir()
	archive := makeRelease(t, dir, "2.3.4")
	archiveData, _ := os.ReadFile(archive)
	sums, _ := os.ReadFile(filepath.Join(dir, ChecksumsName()))
	var ts *httptest.Server
	ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(strings.ToLower(r.RequestURI), "%2f") {
			http.Error(w, "encoded slash not accepted by GitHub", http.StatusNotFound)
			return
		}
		switch r.URL.Path {
		case "/repos/acme/minicloud/releases":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"tag_name": "v9.9.9", "assets": []map[string]any{}},
				{"tag_name": "minicloud-v2.3.4", "assets": []map[string]any{
					{"name": ArchiveName("2.3.4", "linux", "amd64"), "browser_download_url": ts.URL + "/archive"},
					{"name": ChecksumsName(), "browser_download_url": ts.URL + "/sums"},
				}},
			})
		case "/archive":
			_, _ = w.Write(archiveData)
		case "/sums":
			_, _ = w.Write(sums)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	old := os.Getenv("MINICLOUD_GITHUB_API_URL")
	os.Setenv("MINICLOUD_GITHUB_API_URL", ts.URL)
	defer os.Setenv("MINICLOUD_GITHUB_API_URL", old)
	fetched, err := ResolveGitHubRelease(context.Background(), ts.Client(), "acme/minicloud", "latest")
	if err != nil {
		t.Fatal(err)
	}
	defer fetched.Cleanup()
	if fetched.Version != "2.3.4" {
		t.Fatalf("version=%s", fetched.Version)
	}
}

func TestUpdateNoSystemdSkipsHealthcheck(t *testing.T) {
	dir := t.TempDir()
	a1 := makeRelease(t, filepath.Join(dir, "r1"), "1.0.0")
	a2 := makeRelease(t, filepath.Join(dir, "r2"), "2.0.0")
	prefix := filepath.Join(dir, "opt")
	state := filepath.Join(dir, "state")
	called := false
	mgr := &Manager{Runner: &fakeRunner{}, HealthCheck: func(ctx context.Context, listen string) error {
		called = true
		return errors.New("healthcheck should not run")
	}}
	if _, err := mgr.Install(context.Background(), InstallOptions{Prefix: prefix, StateDir: state, Archive: a1, NoSystemd: true, Listen: "127.0.0.1:19443"}); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Update(context.Background(), InstallOptions{Prefix: prefix, Archive: a2}); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("healthcheck called for --no-systemd install")
	}
	cur, _ := currentVersionLink(prefix, "current")
	if cur != "2.0.0" {
		t.Fatalf("current=%s", cur)
	}
}

func TestUpdateAppliesConfigurationChanges(t *testing.T) {
	dir := t.TempDir()
	a1 := makeRelease(t, filepath.Join(dir, "r1"), "1.0.0")
	a2 := makeRelease(t, filepath.Join(dir, "r2"), "2.0.0")
	prefix := filepath.Join(dir, "opt")
	state := filepath.Join(dir, "state")
	mgr := &Manager{Runner: &fakeRunner{}}
	if _, err := mgr.Install(context.Background(), InstallOptions{
		Prefix: prefix, StateDir: state, Archive: a1, NoSystemd: true, Listen: "127.0.0.1:19443",
		InternalDomain: "home.lab", TLSTermination: "corvus",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Update(context.Background(), InstallOptions{
		Prefix: prefix, Archive: a2, InternalDomain: "internal.example", TLSTermination: "minicloud", EdgeMQTTTLSPort: 9883, AllowPlatformDomainOverlap: true,
	}); err != nil {
		t.Fatal(err)
	}
	installed, err := LoadInstallConfig(prefix)
	if err != nil {
		t.Fatal(err)
	}
	if installed.InternalDomain != "internal.example" || installed.TLSTermination != "minicloud" || installed.EdgeMQTTTLSPort != 9883 || !installed.AllowPlatformDomainOverlap {
		t.Fatalf("install.json did not apply update config: %+v", installed)
	}
	boot, err := bootstrap.LoadConfig(state)
	if err != nil {
		t.Fatal(err)
	}
	if boot.InternalDomain != "internal.example" || boot.TLSTermination != "minicloud" || boot.EdgeMQTTTLSPort != 9883 || !boot.AllowPlatformDomainOverlap {
		t.Fatalf("bootstrap.json did not apply update config: %+v", boot)
	}
}

func TestUpdateDatabaseModeDelegatesToInstallMigration(t *testing.T) {
	dir := t.TempDir()
	prefix := filepath.Join(dir, "opt")
	if err := SaveInstallConfig(InstallConfig{Prefix: prefix, StateDir: filepath.Join(dir, "state"), Version: "1.0.0", DatabaseMode: "postgresql"}); err != nil {
		t.Fatal(err)
	}
	_, err := (&Manager{Runner: &fakeRunner{}}).Update(context.Background(), InstallOptions{Prefix: prefix, DatabaseMode: "sqlite", NoSystemd: true})
	if err == nil || !strings.Contains(err.Error(), "non supporté") {
		t.Fatalf("Update must delegate mode switch to Install migration validation, got %v", err)
	}
}

func TestUpdateSameLocalArchiveRefused(t *testing.T) {
	dir := t.TempDir()
	a1 := makeRelease(t, filepath.Join(dir, "r1"), "1.0.0")
	prefix := filepath.Join(dir, "opt")
	state := filepath.Join(dir, "state")
	mgr := &Manager{Runner: &fakeRunner{}}
	if _, err := mgr.Install(context.Background(), InstallOptions{Prefix: prefix, StateDir: state, Archive: a1, NoSystemd: true, Listen: "127.0.0.1:19443"}); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Update(context.Background(), InstallOptions{Prefix: prefix, Archive: a1}); err == nil {
		t.Fatal("same version local archive accepted")
	}
	cur, _ := currentVersionLink(prefix, "current")
	prev, _ := currentVersionLink(prefix, "previous")
	if cur != "1.0.0" || prev != "" {
		t.Fatalf("same version corrupted links cur=%s prev=%s", cur, prev)
	}
}

func TestFailedFirstInstallCleansStateAndRetryPrintsSetupToken(t *testing.T) {
	dir := t.TempDir()
	archive := makeRelease(t, filepath.Join(dir, "release"), "1.0.0")
	prefix := filepath.Join(dir, "opt")
	state := filepath.Join(dir, "state")
	unitDir := filepath.Join(dir, "systemd")
	healthy := false
	runner := &fakeRunner{}
	mgr := &Manager{Runner: runner, HealthCheck: func(ctx context.Context, listen string) error {
		if !healthy {
			return errors.New("health down")
		}
		return nil
	}}
	opts := InstallOptions{Prefix: prefix, StateDir: state, SystemdDir: unitDir, Archive: archive, Listen: "127.0.0.1:19443"}
	if _, err := mgr.Install(context.Background(), opts); err == nil {
		t.Fatal("expected first install failure")
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("failed first install left state dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(prefix, "install.json")); !os.IsNotExist(err) {
		t.Fatalf("failed first install left install.json: %v", err)
	}
	if _, err := os.Stat(filepath.Join(unitDir, "minicloudd.service")); !os.IsNotExist(err) {
		t.Fatalf("failed first install left unit: %v", err)
	}
	if !strings.Contains(strings.Join(runner.cmds, ","), "disable minicloudd.service") {
		t.Fatalf("failed first install did not disable unit: %v", runner.cmds)
	}
	healthy = true
	st, err := mgr.Install(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if st.SetupToken == "" {
		t.Fatal("retry after failed first install did not print setup token")
	}
	if _, err := os.Stat(filepath.Join(state, "state.db")); err != nil {
		t.Fatalf("retry state missing: %v", err)
	}
}

func TestProviderInstallWithoutInstallConfigAndFromVersion(t *testing.T) {
	dir := t.TempDir()
	archive := makeRelease(t, filepath.Join(dir, "release"), "1.2.3")
	prefix := filepath.Join(dir, "opt")
	state := filepath.Join(dir, "state")
	mgr := &Manager{Runner: &fakeRunner{}}
	if _, err := mgr.Install(context.Background(), InstallOptions{Prefix: prefix, StateDir: state, Archive: archive, NoSystemd: true, Listen: "127.0.0.1:19443"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(prefix, "install.json")); err != nil {
		t.Fatal(err)
	}
	mirror := filepath.Join(dir, "mirror")
	// Resolution via the readable current symlink must not require install.json.
	dest, err := mgr.ProviderInstall(context.Background(), prefix, "", mirror, filepath.Join(dir, "minicloud.tfrc"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatal(err)
	}
	// Explicit --from-version works even without current symlink.
	if err := os.Remove(filepath.Join(prefix, "current")); err != nil {
		t.Fatal(err)
	}
	dest2, err := mgr.ProviderInstall(context.Background(), prefix, "1.2.3", filepath.Join(dir, "mirror-explicit"), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest2); err != nil {
		t.Fatal(err)
	}
}

func setLifecycleMarker(t *testing.T, stateDir, marker string) {
	t.Helper()
	st, err := store.Open("file:" + filepath.Join(stateDir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	value, _ := json.Marshal(marker)
	if err := st.SaveSetting(context.Background(), domain.Setting{Section: "lifecycle-test-marker", Value: value}); err != nil {
		t.Fatal(err)
	}
}

func readLifecycleMarker(t *testing.T, stateDir string) string {
	t.Helper()
	st, err := store.Open("file:" + filepath.Join(stateDir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	setting, err := st.GetSetting(context.Background(), "lifecycle-test-marker")
	if err != nil {
		t.Fatal(err)
	}
	var marker string
	if err := json.Unmarshal(setting.Value, &marker); err != nil {
		t.Fatal(err)
	}
	return marker
}

func TestRollbackRestoreStateSelectsMatchingSnapshotAndIgnoresSafety(t *testing.T) {
	dir := t.TempDir()
	a1 := makeRelease(t, filepath.Join(dir, "r1"), "1.0.0")
	a2 := makeRelease(t, filepath.Join(dir, "r2"), "2.0.0")
	a3 := makeRelease(t, filepath.Join(dir, "r3"), "3.0.0")
	prefix := filepath.Join(dir, "opt")
	state := filepath.Join(dir, "state")
	mgr := &Manager{Runner: &fakeRunner{}, HealthTries: 1, HealthDelay: 1}
	if _, err := mgr.Install(context.Background(), InstallOptions{Prefix: prefix, StateDir: state, Archive: a1, NoSystemd: true, Listen: "127.0.0.1:19443"}); err != nil {
		t.Fatal(err)
	}
	setLifecycleMarker(t, state, "v1")
	if _, err := mgr.Update(context.Background(), InstallOptions{Prefix: prefix, Archive: a2}); err != nil {
		t.Fatal(err)
	}
	setLifecycleMarker(t, state, "v2")
	if _, err := mgr.Update(context.Background(), InstallOptions{Prefix: prefix, Archive: a3}); err != nil {
		t.Fatal(err)
	}
	setLifecycleMarker(t, state, "v3")
	// A newer snapshot for another transition must not be picked for 2.0.0 → 3.0.0.
	if _, err := SnapshotState(context.Background(), state, "9.0.0", "9.1.0"); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Rollback(context.Background(), InstallOptions{Prefix: prefix, RestoreState: true, Yes: true}); err != nil {
		t.Fatal(err)
	}
	cur, _ := currentVersionLink(prefix, "current")
	if cur != "2.0.0" {
		t.Fatalf("current=%s", cur)
	}
	if got := readLifecycleMarker(t, state); got != "v2" {
		t.Fatalf("restored marker=%q want v2", got)
	}
	for _, snap := range ListSnapshots(state) {
		if strings.Contains(snap, "safety") {
			t.Fatalf("safety snapshot leaked into pre-update list: %s", snap)
		}
	}
	entries, err := os.ReadDir(SafetySnapshotDir(state))
	if err != nil || len(entries) == 0 {
		t.Fatalf("safety snapshot dir entries=%v err=%v", entries, err)
	}
}

func TestUpdatePreStartFailureRollsBackAndRestartsOld(t *testing.T) {
	dir := t.TempDir()
	a1 := makeRelease(t, filepath.Join(dir, "r1"), "1.0.0")
	a2 := makeRelease(t, filepath.Join(dir, "r2"), "2.0.0")
	prefix := filepath.Join(dir, "opt")
	state := filepath.Join(dir, "state")
	unitDir := filepath.Join(dir, "systemd")
	runner := &fakeRunner{}
	healthy := true
	mgr := &Manager{Runner: runner, HealthCheck: func(ctx context.Context, listen string) error {
		if !healthy {
			return errors.New("health down")
		}
		return nil
	}}
	if _, err := mgr.Install(context.Background(), InstallOptions{Prefix: prefix, StateDir: state, SystemdDir: unitDir, Archive: a1, NoStart: true, Listen: "127.0.0.1:19443"}); err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(dir, "blocked")
	if err := os.WriteFile(blocked, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _ := LoadInstallConfig(prefix)
	cfg.SystemdDir = blocked
	if err := SaveInstallConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Update(context.Background(), InstallOptions{Prefix: prefix, Archive: a2}); err == nil {
		t.Fatal("expected update failure")
	}
	cur, _ := currentVersionLink(prefix, "current")
	cfgAfter, _ := LoadInstallConfig(prefix)
	if cur != "1.0.0" || cfgAfter.Version != "1.0.0" {
		t.Fatalf("after failed update cur=%s cfg=%s", cur, cfgAfter.Version)
	}
	if !strings.Contains(strings.Join(runner.cmds, ","), "restart minicloudd.service") {
		t.Fatalf("old service was not restarted: %v", runner.cmds)
	}
	// A restart/healthcheck failure of the restored old release must be reported.
	cfgAfter.SystemdDir = unitDir
	if err := SaveInstallConfig(cfgAfter); err != nil {
		t.Fatal(err)
	}
	healthy = false
	_, err := mgr.Update(context.Background(), InstallOptions{Prefix: prefix, Archive: a2})
	if err == nil || !strings.Contains(err.Error(), "rollback incomplet") {
		t.Fatalf("expected incomplete rollback error, got %v", err)
	}
}

func TestInstallDefaultsToAutomaticCorvusEdgeWithInternalIngress(t *testing.T) {
	dir := t.TempDir()
	archive := makeRelease(t, filepath.Join(dir, "release"), "1.2.3")
	prefix := filepath.Join(dir, "opt")
	state := filepath.Join(dir, "state")
	unitDir := filepath.Join(dir, "systemd")
	mgr := &Manager{Runner: &fakeRunner{}}
	st, err := mgr.Install(context.Background(), InstallOptions{
		Prefix: prefix, StateDir: state, SystemdDir: unitDir, Archive: archive,
		Listen: "127.0.0.1:19443", PublicURL: "https://cloud.example.test", NoStart: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !st.Config.EdgeEnabled {
		t.Fatalf("install must enable edge automatically: %+v", st.Config)
	}
	if st.Config.IngressHTTPListen != "" || st.Config.IngressHTTPSListen != edge.DefaultInternalIngressHTTPSListen || st.Config.EdgeMQTTTLSPort != edge.DefaultCorvusMQTTTLSHostPort || st.Config.TLSTermination != edge.TLSTerminationCorvus {
		t.Fatalf("ingress listen=%q https=%q mqtt=%d termination=%q", st.Config.IngressHTTPListen, st.Config.IngressHTTPSListen, st.Config.EdgeMQTTTLSPort, st.Config.TLSTermination)
	}
	if st.Config.EdgeImage != edge.DefaultCorvusImage || !strings.Contains(st.Config.EdgeImage, "@sha256:") {
		t.Fatalf("edge image=%q want pinned digest %q", st.Config.EdgeImage, edge.DefaultCorvusImage)
	}
	if !strings.Contains(st.Config.ACMEEmail, "@") {
		t.Fatalf("edge default install must have a valid ACME contact: %q", st.Config.ACMEEmail)
	}
	cfg, err := bootstrap.LoadConfig(state)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.EdgeEnabled || cfg.IngressHTTPListen != "" || cfg.IngressHTTPSListen != edge.DefaultInternalIngressHTTPSListen || cfg.EdgeMQTTTLSPort != edge.DefaultCorvusMQTTTLSHostPort || cfg.TLSTermination != edge.TLSTerminationCorvus {
		t.Fatalf("bootstrap edge config=%+v", cfg)
	}
}

func TestInstallCanExplicitlyDisableEdge(t *testing.T) {
	dir := t.TempDir()
	archive := makeRelease(t, filepath.Join(dir, "release"), "1.2.3")
	prefix := filepath.Join(dir, "opt")
	state := filepath.Join(dir, "state")
	mgr := &Manager{Runner: &fakeRunner{}}
	st, err := mgr.Install(context.Background(), InstallOptions{
		Prefix: prefix, StateDir: state, SystemdDir: filepath.Join(dir, "systemd"), Archive: archive,
		Listen: "127.0.0.1:19443", PublicURL: "http://127.0.0.1:19443", IngressHTTPListen: "127.0.0.1:18080",
		NoStart: true, NoEdge: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if st.Config.EdgeEnabled {
		t.Fatalf("--no-edge still enabled edge: %+v", st.Config)
	}
	if st.Config.IngressHTTPListen != "127.0.0.1:18080" {
		t.Fatalf("explicit ingress listen should remain when --no-edge: %+v", st.Config)
	}
}

func TestInstallUpgradeEnablesEdgeUnlessExplicitlyDisabled(t *testing.T) {
	dir := t.TempDir()
	archive := makeRelease(t, filepath.Join(dir, "release"), "1.2.3")
	prefix := filepath.Join(dir, "opt")
	state := filepath.Join(dir, "state")
	mgr := &Manager{Runner: &fakeRunner{}}
	if _, err := mgr.Install(context.Background(), InstallOptions{
		Prefix: prefix, StateDir: state, SystemdDir: filepath.Join(dir, "systemd"), Archive: archive,
		Listen: "127.0.0.1:19443", PublicURL: "https://cloud.example.test", NoStart: true, NoEdge: true,
	}); err != nil {
		t.Fatal(err)
	}
	// A subsequent reconfigure/upgrade without --no-edge migrates the legacy
	// public ingress behind the automatic Corvus edge.
	st, err := mgr.Install(context.Background(), InstallOptions{
		Prefix: prefix, StateDir: state, SystemdDir: filepath.Join(dir, "systemd"), Archive: archive,
		Listen: "127.0.0.1:19443", PublicURL: "https://cloud.example.test", NoStart: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !st.Config.EdgeEnabled || st.Config.IngressHTTPListen != "" || st.Config.IngressHTTPSListen != edge.DefaultInternalIngressHTTPSListen {
		t.Fatalf("upgrade did not migrate to edge: %+v", st.Config)
	}
	// Explicit --no-edge must restore a public ingress listener instead of
	// leaving the internal loopback listener with no public TLS endpoint.
	rolled, err := mgr.Install(context.Background(), InstallOptions{
		Prefix: prefix, StateDir: state, SystemdDir: filepath.Join(dir, "systemd"), Archive: archive,
		Listen: "127.0.0.1:19443", PublicURL: "https://cloud.example.test", NoStart: true, NoEdge: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rolled.Config.EdgeEnabled || rolled.Config.IngressHTTPListen != "0.0.0.0:80" || rolled.Config.IngressHTTPSListen != "0.0.0.0:443" {
		t.Fatalf("--no-edge did not restore public ingress: %+v", rolled.Config)
	}
}

func TestInstallEdgeReadinessFailureRollsBackMigration(t *testing.T) {
	dir := t.TempDir()
	archive := makeRelease(t, filepath.Join(dir, "release"), "1.2.3")
	prefix := filepath.Join(dir, "opt")
	state := filepath.Join(dir, "state")
	unitDir := filepath.Join(dir, "systemd")
	runner := &fakeRunner{}
	mgr := &Manager{Runner: runner, HealthCheck: func(ctx context.Context, listen string) error { return nil }}
	if _, err := mgr.Install(context.Background(), InstallOptions{
		Prefix: prefix, StateDir: state, SystemdDir: unitDir, Archive: archive,
		Listen: "127.0.0.1:19443", PublicURL: "https://cloud.example.test",
		IngressHTTPListen: "0.0.0.0:80", IngressHTTPSListen: "0.0.0.0:443", NoEdge: true, NoStart: true,
	}); err != nil {
		t.Fatal(err)
	}
	corvusResDir := filepath.Join(state, "resources", edge.CorvusResourceUID)
	if err := os.MkdirAll(corvusResDir, 0o700); err != nil {
		t.Fatal(err)
	}
	meta := `{"uid":"platform-edge-corvus","name":"edge","image":"corvus","unit":"` + filepath.Join(unitDir, "minicloud-platform-edge-corvus.service") + `","containerName":"minicloud-platform-edge-corvus"}`
	if err := os.WriteFile(filepath.Join(corvusResDir, "resource.json"), []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}
	mgr.EdgeReadyCheck = func(ctx context.Context, stateDir string) error {
		return errors.New("edge bootstrap failed")
	}
	_, err := mgr.Install(context.Background(), InstallOptions{
		Prefix: prefix, StateDir: state, SystemdDir: unitDir, Archive: archive,
		Listen: "127.0.0.1:19443", PublicURL: "https://cloud.example.test",
	})
	if err == nil || !strings.Contains(err.Error(), "edge bootstrap failed") {
		t.Fatalf("expected edge readiness failure, got %v", err)
	}
	cfg, err := LoadInstallConfig(prefix)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.EdgeEnabled || cfg.IngressHTTPListen != "0.0.0.0:80" || cfg.IngressHTTPSListen != "0.0.0.0:443" {
		t.Fatalf("failed edge migration did not restore previous public ingress: %+v", cfg)
	}
	boot, err := bootstrap.LoadConfig(state)
	if err != nil {
		t.Fatal(err)
	}
	if boot.EdgeEnabled || boot.IngressHTTPListen != "0.0.0.0:80" || boot.IngressHTTPSListen != "0.0.0.0:443" {
		t.Fatalf("failed edge migration left internal bootstrap ingress: %+v", boot)
	}
	joined := strings.Join(runner.cmds, "\n")
	if !strings.Contains(joined, "disable --now minicloud-platform-edge-corvus.service") {
		t.Fatalf("failed edge migration left Corvus unit running: %v", runner.cmds)
	}
	if !strings.Contains(joined, "podman pod rm -f minicloud-platform-edge-corvus-pod") {
		t.Fatalf("failed edge migration left Corvus pod running: %v", runner.cmds)
	}
}

func TestDefaultEdgeReadyCheckRequiresRuntimeAndSync(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	t.Setenv("MINICLOUD_EDGE_READY_TIMEOUT", "40ms")
	if err := defaultEdgeReadyCheck(ctx, dir); err == nil {
		t.Fatal("missing edge status accepted")
	}
	if err := st.SaveSetting(ctx, domain.Setting{Section: "edge/status", Value: json.RawMessage(`{"provider":"corvus","available":true,"setupRequired":false,"runtime":{"running":true}}`), UpdatedBy: "edge"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSetting(ctx, domain.Setting{Section: "edge/sync", Value: json.RawMessage(`{"status":"Succeeded","revision":"r1"}`), UpdatedBy: "edge"}); err != nil {
		t.Fatal(err)
	}
	if err := defaultEdgeReadyCheck(ctx, dir); err != nil {
		t.Fatalf("ready edge rejected: %v", err)
	}
}

func TestMarkEdgeStartingInvalidatesStaleReadiness(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSetting(ctx, domain.Setting{Section: "edge/status", Value: json.RawMessage(`{"provider":"corvus","available":true,"runtime":{"running":true}}`), UpdatedBy: "edge"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSetting(ctx, domain.Setting{Section: "edge/sync", Value: json.RawMessage(`{"status":"Succeeded","revision":"old"}`), UpdatedBy: "edge"}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	if err := markEdgeStarting(ctx, dir); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINICLOUD_EDGE_READY_TIMEOUT", "40ms")
	if err := defaultEdgeReadyCheck(ctx, dir); err == nil {
		t.Fatal("stale pre-upgrade edge readiness accepted")
	}
}

func TestUpdateAndProviderInstallPruneOldBuilds(t *testing.T) {
	dir := t.TempDir()
	a1 := makeRelease(t, filepath.Join(dir, "r1"), "1.0.0")
	a2 := makeRelease(t, filepath.Join(dir, "r2"), "2.0.0")
	a3 := makeRelease(t, filepath.Join(dir, "r3"), "3.0.0")
	prefix := filepath.Join(dir, "opt")
	state := filepath.Join(dir, "state")
	unitDir := filepath.Join(dir, "systemd")
	runner := &fakeRunner{}
	mgr := &Manager{Runner: runner, HealthCheck: func(ctx context.Context, listen string) error { return nil }, HealthTries: 1, HealthDelay: 1}
	if _, err := mgr.Install(context.Background(), InstallOptions{Prefix: prefix, StateDir: state, SystemdDir: unitDir, Archive: a1, NoStart: true, Listen: "127.0.0.1:19443"}); err != nil {
		t.Fatal(err)
	}
	for _, archive := range []string{a2, a3} {
		if _, err := mgr.Update(context.Background(), InstallOptions{Prefix: prefix, Archive: archive}); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(prefix, "releases"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if strings.Join(names, ",") != "2.0.0,3.0.0" {
		t.Fatalf("releases after prune=%v want [2.0.0 3.0.0]", names)
	}
	mirror := filepath.Join(dir, "plugins")
	if _, err := mgr.ProviderInstall(context.Background(), prefix, "2.0.0", mirror, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.ProviderInstall(context.Background(), prefix, "", mirror, ""); err != nil {
		t.Fatal(err)
	}
	providers, err := os.ReadDir(filepath.Join(mirror, "registry.opentofu.org", "minicloud", "minicloud"))
	if err != nil {
		t.Fatal(err)
	}
	var versions []string
	for _, entry := range providers {
		versions = append(versions, entry.Name())
	}
	if strings.Join(versions, ",") != "2.0.0,3.0.0" {
		t.Fatalf("providers after prune=%v want [2.0.0 3.0.0]", versions)
	}
}
