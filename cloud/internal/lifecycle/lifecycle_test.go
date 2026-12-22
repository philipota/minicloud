package lifecycle

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
		"bin/minicloud": []byte("#!/bin/sh\n"), "bin/cloudd": []byte("#!/bin/sh\n"), "bin/terraform-provider-minicloud": []byte("#!/bin/sh\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	return archive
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
		"bin/minicloud": []byte("#!/bin/sh\n"), "bin/cloudd": []byte("#!/bin/sh\n"),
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
	fi, err := os.Stat(filepath.Join(dest, "bin", "cloudd"))
	if err != nil || fi.Mode().Perm()&0o111 == 0 {
		t.Fatalf("cloudd mode=%v err=%v", fi, err)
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
	unit, _ := os.ReadFile(filepath.Join(unitDir, "minicloud.service"))
	if !strings.Contains(string(unit), filepath.Join(prefix, "current", "bin", "cloudd")) || !strings.Contains(string(unit), "--state-dir "+state) {
		t.Fatalf("unit=%s", unit)
	}
	if len(runner.cmds) < 2 || !strings.Contains(strings.Join(runner.cmds, ","), "daemon-reload") {
		t.Fatalf("systemd cmds=%v", runner.cmds)
	}
	// Provider install.
	dest, err := mgr.ProviderInstall(context.Background(), prefix, filepath.Join(dir, "mirror"), filepath.Join(dir, "minicloud.tfrc"))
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

func TestResolveGitHubReleaseLatestFilterAndChecksum(t *testing.T) {
	dir := t.TempDir()
	archive := makeRelease(t, dir, "2.3.4")
	archiveData, _ := os.ReadFile(archive)
	sums, _ := os.ReadFile(filepath.Join(dir, ChecksumsName()))
	var ts *httptest.Server
	ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
