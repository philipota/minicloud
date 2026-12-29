package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/philipota/minicloud/internal/host"
	"github.com/philipota/minicloud/internal/lifecycle"
)

// fakeTransport records host operations and returns canned CLI JSON output,
// so resource callbacks can be exercised without a real host or minicloud
// binary.
type fakeTransport struct {
	host.Transport
	mu        sync.Mutex
	runs      []fakeRun
	files     map[string][]byte
	removed   []string
	existing  map[string]bool
	status    []byte
	statusErr error
	install   []byte
	update    []byte
}

type fakeRun struct {
	name string
	args []string
}

func newFakeTransport() *fakeTransport {
	return &fakeTransport{files: map[string][]byte{}, existing: map[string]bool{}}
}

func (f *fakeTransport) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs = append(f.runs, fakeRun{name: name, args: append([]string(nil), args...)})
	if len(args) >= 2 && args[0] == "system" {
		switch args[1] {
		case "install":
			return f.install, nil
		case "update":
			return f.update, nil
		case "status":
			if f.statusErr != nil {
				return nil, f.statusErr
			}
			return f.status, nil
		}
	}
	return nil, nil
}

func (f *fakeTransport) WriteFile(_ context.Context, path string, data []byte, _ fs.FileMode) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files[path] = append([]byte(nil), data...)
	return nil
}

func (f *fakeTransport) MkdirAll(_ context.Context, _ string, _ fs.FileMode) error { return nil }

func (f *fakeTransport) Exists(_ context.Context, path string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.existing[path] {
		return true, nil
	}
	_, ok := f.files[path]
	return ok, nil
}

func (f *fakeTransport) Remove(_ context.Context, path string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, path)
	return nil
}

func (f *fakeTransport) RemoveAll(_ context.Context, path string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, path)
	return nil
}

func (f *fakeTransport) ReadFile(_ context.Context, path string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if b, ok := f.files[path]; ok {
		return b, nil
	}
	return nil, os.ErrNotExist
}

func (f *fakeTransport) runsWithSub(sub string) []fakeRun {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeRun
	for _, r := range f.runs {
		if len(r.args) >= 2 && r.args[0] == "system" && r.args[1] == sub {
			out = append(out, r)
		}
	}
	return out
}

func (f *fakeTransport) removedContains(path string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.removed {
		if p == path {
			return true
		}
	}
	return false
}

// hasRun reports whether any recorded run matches the command name and leading
// arguments (e.g. ("systemctl", "stop", "minicloudd.service")).
func (f *fakeTransport) hasRun(name string, args ...string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.runs {
		if r.name != name || len(r.args) < len(args) {
			continue
		}
		match := true
		for i, a := range args {
			if r.args[i] != a {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func argValue(args []string, flag string) (string, bool) {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == flag {
			return args[i+1], true
		}
	}
	return "", false
}

func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

func statusJSON(prefix, current, previous, publicURL string, healthy *bool) []byte {
	s := map[string]any{
		"prefix":   prefix,
		"current":  current,
		"previous": previous,
		"config": map[string]any{
			"prefix":    prefix,
			"stateDir":  "/var/lib/minicloud",
			"listen":    "127.0.0.1:8443",
			"publicUrl": publicURL,
			"version":   current,
		},
	}
	if healthy != nil {
		s["healthy"] = *healthy
	}
	b, _ := json.Marshal(s)
	return b
}

// statusJSONWithServiceState is statusJSON with an explicit serviceState field,
// as emitted by `minicloud system status --json` on a systemd install.
func statusJSONWithServiceState(prefix, current, previous, publicURL, serviceState string) []byte {
	s := map[string]any{
		"prefix":       prefix,
		"current":      current,
		"previous":     previous,
		"serviceState": serviceState,
		"config": map[string]any{
			"prefix":    prefix,
			"stateDir":  "/var/lib/minicloud",
			"listen":    "127.0.0.1:8443",
			"publicUrl": publicURL,
			"version":   current,
		},
	}
	b, _ := json.Marshal(s)
	return b
}

func writeTestArchive(t *testing.T, dir, version string) string {
	t.Helper()
	files := map[string][]byte{
		"bin/minicloudctl":      []byte("#!/bin/sh\necho fake minicloudctl\n"),
		"bin/minicloudd":        []byte("#!/bin/sh\nexit 0\n"),
		"bin/minicloud-sidecar": []byte("#!/bin/sh\nexit 0\n"),
	}
	p, _, err := lifecycle.WriteArchive(dir, version, "linux", "amd64", files)
	if err != nil {
		t.Fatalf("WriteArchive: %v", err)
	}
	return p
}

func installationData(t *testing.T, cfg map[string]any) *schema.ResourceData {
	t.Helper()
	return schema.TestResourceDataRaw(t, resourceHostInstallation().Schema, cfg)
}

func TestHostInstallationCreateRunsOfficialCLI(t *testing.T) {
	archivePath := writeTestArchive(t, t.TempDir(), "1.0.0")
	healthy := true
	ft := newFakeTransport()
	ft.install = statusJSON("/opt/minicloud", "1.0.0", "", "https://example.test", &healthy)
	prefix := "/opt/minicloud"

	d := installationData(t, map[string]any{
		"prefix":  prefix,
		"version": "1.0.0",
		"archive": archivePath,
	})
	meta := &providerMeta{host: ft}

	if diags := resourceHostInstallation().CreateContext(context.Background(), d, meta); diags.HasError() {
		t.Fatalf("create diags = %v", diags)
	}
	if d.Id() != prefix {
		t.Fatalf("id = %q, want %q", d.Id(), prefix)
	}
	if got := d.Get("current_version").(string); got != "1.0.0" {
		t.Fatalf("current_version = %q, want 1.0.0", got)
	}
	if got := d.Get("api_endpoint").(string); got != "https://example.test" {
		t.Fatalf("api_endpoint = %q", got)
	}

	runs := ft.runsWithSub("install")
	if len(runs) != 1 {
		t.Fatalf("install runs = %d, want 1", len(runs))
	}
	run := runs[0]
	if !strings.HasSuffix(run.name, "/minicloudctl") {
		t.Fatalf("binary name = %q, want suffix /minicloudctl", run.name)
	}
	if v, ok := argValue(run.args, "--prefix"); !ok || v != prefix {
		t.Fatalf("--prefix = %q ok=%v, want %q", v, ok, prefix)
	}
	if v, ok := argValue(run.args, "--archive"); !ok || !strings.HasSuffix(v, lifecycle.ArchiveName("1.0.0", "linux", "amd64")) {
		t.Fatalf("--archive = %q ok=%v", v, ok)
	}
	if v, ok := argValue(run.args, "--version"); !ok || v != "1.0.0" {
		t.Fatalf("--version = %q ok=%v", v, ok)
	}
	if !hasFlag(run.args, "--json") {
		t.Fatal("--json flag missing")
	}
	if hasFlag(run.args, "--no-systemd") {
		t.Fatal("unexpected --no-systemd for systemd=true")
	}
	// The archive and extracted binary must have been staged on the host.
	stagedArchive := 0
	stagedBin := 0
	for p, b := range ft.files {
		if strings.HasSuffix(p, "/minicloudctl") && len(b) > 0 {
			stagedBin++
		}
		if strings.HasSuffix(p, "/"+lifecycle.ArchiveName("1.0.0", "linux", "amd64")) {
			stagedArchive++
		}
	}
	if stagedBin != 1 || stagedArchive != 1 {
		t.Fatalf("staged bin=%d archive=%d, want 1 each", stagedBin, stagedArchive)
	}
}

func TestHostInstallationUpdateUsesTransactionalUpdate(t *testing.T) {
	archivePath := writeTestArchive(t, t.TempDir(), "2.0.0")
	healthy := true
	ft := newFakeTransport()
	ft.update = statusJSON("/opt/minicloud", "2.0.0", "1.0.0", "https://example.test", &healthy)

	d := installationData(t, map[string]any{
		"prefix":  "/opt/minicloud",
		"version": "2.0.0",
		"archive": archivePath,
	})
	d.SetId("/opt/minicloud")
	_ = d.Set("current_version", "1.0.0")

	if diags := resourceHostInstallation().UpdateContext(context.Background(), d, &providerMeta{host: ft}); diags.HasError() {
		t.Fatalf("update diags = %v", diags)
	}
	runs := ft.runsWithSub("update")
	if len(runs) != 1 {
		t.Fatalf("update runs = %d, want 1", len(runs))
	}
	if len(ft.runsWithSub("install")) != 0 {
		t.Fatal("expected no `install` run for a version change")
	}
	if got := d.Get("current_version").(string); got != "2.0.0" {
		t.Fatalf("current_version = %q, want 2.0.0", got)
	}
	if got := d.Get("previous_version").(string); got != "1.0.0" {
		t.Fatalf("previous_version = %q, want 1.0.0", got)
	}
}

func TestHostInstallationUpdateDatabaseModeUsesInstall(t *testing.T) {
	archivePath := writeTestArchive(t, t.TempDir(), "2.0.0")
	healthy := true
	ft := newFakeTransport()
	ft.install = statusJSON("/opt/minicloud", "2.0.0", "1.0.0", "https://example.test", &healthy)
	ft.update = statusJSON("/opt/minicloud", "2.0.0", "1.0.0", "https://example.test", &healthy)

	d := installationData(t, map[string]any{
		"prefix":        "/opt/minicloud",
		"version":       "2.0.0",
		"archive":       archivePath,
		"database_mode": "postgresql",
	})
	d.SetId("/opt/minicloud")
	_ = d.Set("current_version", "1.0.0")
	_ = d.Set("database_mode", "sqlite")
	_ = d.Set("database_mode", "postgresql")

	if diags := resourceHostInstallation().UpdateContext(context.Background(), d, &providerMeta{host: ft}); diags.HasError() {
		t.Fatalf("update diags = %v", diags)
	}
	if len(ft.runsWithSub("install")) != 1 || len(ft.runsWithSub("update")) != 0 {
		t.Fatalf("database migration must use install: install=%d update=%d", len(ft.runsWithSub("install")), len(ft.runsWithSub("update")))
	}
	run := ft.runsWithSub("install")[0]
	if v, ok := argValue(run.args, "--database"); !ok || v != "postgresql" {
		t.Fatalf("--database = %q ok=%v", v, ok)
	}
}

func TestHostInstallationRejectsRunningWithoutSystemd(t *testing.T) {
	archivePath := writeTestArchive(t, t.TempDir(), "1.0.0")
	d := installationData(t, map[string]any{
		"prefix":        "/opt/minicloud",
		"version":       "1.0.0",
		"archive":       archivePath,
		"systemd":       false,
		"service_state": "running",
	})
	diags := resourceHostInstallation().CreateContext(context.Background(), d, &providerMeta{host: newFakeTransport()})
	if !diags.HasError() {
		t.Fatal("expected create to reject service_state=running without systemd")
	}
	if !strings.Contains(diags[0].Summary, "systemd") {
		t.Fatalf("unexpected error: %v", diags[0].Summary)
	}
}

func TestHostInstallationDestroyPreservesStateByDefault(t *testing.T) {
	prefix := "/opt/minicloud"
	stateDir := "/var/lib/minicloud"
	ft := newFakeTransport()

	d := installationData(t, map[string]any{
		"prefix":    prefix,
		"state_dir": stateDir,
		"systemd":   false,
	})
	d.SetId(prefix)

	if diags := resourceHostInstallation().DeleteContext(context.Background(), d, &providerMeta{host: ft}); diags.HasError() {
		t.Fatalf("delete diags = %v", diags)
	}
	if !ft.removedContains(prefix) {
		t.Fatalf("prefix %q not removed; removed = %v", prefix, ft.removed)
	}
	if ft.removedContains(stateDir) {
		t.Fatalf("state dir %q must be preserved by default; removed = %v", stateDir, ft.removed)
	}

	// With remove_state_on_destroy=true, the state dir must be removed.
	ft2 := newFakeTransport()
	d2 := installationData(t, map[string]any{
		"prefix":                  prefix,
		"state_dir":               stateDir,
		"systemd":                 false,
		"remove_state_on_destroy": true,
	})
	d2.SetId(prefix)
	if diags := resourceHostInstallation().DeleteContext(context.Background(), d2, &providerMeta{host: ft2}); diags.HasError() {
		t.Fatalf("delete diags = %v", diags)
	}
	if !ft2.removedContains(stateDir) {
		t.Fatalf("state dir %q should be removed with remove_state_on_destroy=true; removed = %v", stateDir, ft2.removed)
	}
}

func TestHostInstallationReadClearsIDWhenAbsent(t *testing.T) {
	prefix := "/opt/minicloud"
	ft := newFakeTransport() // Exists returns false for every path
	d := installationData(t, map[string]any{"prefix": prefix, "systemd": false})
	d.SetId(prefix)
	if diags := resourceHostInstallation().ReadContext(context.Background(), d, &providerMeta{host: ft}); diags.HasError() {
		t.Fatalf("read diags = %v, want none", diags)
	}
	if d.Id() != "" {
		t.Fatalf("id = %q, want cleared", d.Id())
	}
}

func TestHostInstallationReadErrorsOnStatusFailure(t *testing.T) {
	prefix := "/opt/minicloud"
	bin := filepath.Join(prefix, "current", "bin", "minicloudctl")
	ft := newFakeTransport()
	ft.existing[bin] = true
	ft.statusErr = errors.New("ssh: connection refused")
	d := installationData(t, map[string]any{"prefix": prefix, "systemd": false})
	d.SetId(prefix)
	if diags := resourceHostInstallation().ReadContext(context.Background(), d, &providerMeta{host: ft}); !diags.HasError() {
		t.Fatal("expected read to return an error on status failure")
	}
	if d.Id() == "" {
		t.Fatal("id must not be cleared on a transient status failure")
	}
}

func TestHostInstallationReconcileStopsService(t *testing.T) {
	archivePath := writeTestArchive(t, t.TempDir(), "1.0.0")
	healthy := true
	ft := newFakeTransport()
	ft.install = statusJSON("/opt/minicloud", "1.0.0", "", "https://example.test", &healthy)

	d := installationData(t, map[string]any{
		"prefix":        "/opt/minicloud",
		"version":       "1.0.0",
		"archive":       archivePath,
		"systemd":       true,
		"service_state": "stopped",
	})
	if diags := resourceHostInstallation().CreateContext(context.Background(), d, &providerMeta{host: ft}); diags.HasError() {
		t.Fatalf("create diags = %v", diags)
	}
	if !ft.hasRun("systemctl", "stop", "minicloudd.service") {
		t.Fatal("expected systemctl stop for service_state=stopped")
	}
	if !ft.hasRun("systemctl", "disable", "minicloudd.service") {
		t.Fatal("expected systemctl disable for service_state=stopped")
	}
	if ft.hasRun("systemctl", "start", "minicloudd.service") || ft.hasRun("systemctl", "enable", "minicloudd.service") {
		t.Fatal("unexpected systemctl start/enable for service_state=stopped")
	}
}

func TestHostInstallationReconcileStartsService(t *testing.T) {
	archivePath := writeTestArchive(t, t.TempDir(), "1.0.0")
	healthy := true
	ft := newFakeTransport()
	ft.install = statusJSON("/opt/minicloud", "1.0.0", "", "https://example.test", &healthy)

	d := installationData(t, map[string]any{
		"prefix":        "/opt/minicloud",
		"version":       "1.0.0",
		"archive":       archivePath,
		"systemd":       true,
		"service_state": "running",
	})
	if diags := resourceHostInstallation().CreateContext(context.Background(), d, &providerMeta{host: ft}); diags.HasError() {
		t.Fatalf("create diags = %v", diags)
	}
	if !ft.hasRun("systemctl", "enable", "minicloudd.service") {
		t.Fatal("expected systemctl enable for service_state=running")
	}
	if !ft.hasRun("systemctl", "start", "minicloudd.service") {
		t.Fatal("expected systemctl start for service_state=running")
	}
	if ft.hasRun("systemctl", "stop", "minicloudd.service") || ft.hasRun("systemctl", "disable", "minicloudd.service") {
		t.Fatal("unexpected systemctl stop/disable for service_state=running")
	}
}

func TestHostInstallationRootlessReconcileUsesUserSystemctl(t *testing.T) {
	archivePath := writeTestArchive(t, t.TempDir(), "1.0.0")
	healthy := true
	ft := newFakeTransport()
	ft.install = statusJSON("/home/app/.local/opt/minicloud", "1.0.0", "", "https://example.test", &healthy)

	d := installationData(t, map[string]any{
		"prefix":        "/home/app/.local/opt/minicloud",
		"version":       "1.0.0",
		"archive":       archivePath,
		"systemd":       true,
		"rootless":      true,
		"service_state": "running",
	})
	if diags := resourceHostInstallation().CreateContext(context.Background(), d, &providerMeta{host: ft}); diags.HasError() {
		t.Fatalf("create diags = %v", diags)
	}
	if !ft.hasRun("systemctl", "--user", "enable", "minicloudd.service") {
		t.Fatalf("rootless install must enable the user unit with systemctl --user; runs=%+v", ft.runs)
	}
	if !ft.hasRun("systemctl", "--user", "start", "minicloudd.service") {
		t.Fatalf("rootless install must start the user unit with systemctl --user; runs=%+v", ft.runs)
	}
	if ft.hasRun("systemctl", "enable", "minicloudd.service") || ft.hasRun("systemctl", "start", "minicloudd.service") {
		t.Fatalf("rootless install must never call system systemctl; runs=%+v", ft.runs)
	}
}

func TestHostInstallationRootlessDestroyUsesUserSystemctl(t *testing.T) {
	ft := newFakeTransport()
	d := installationData(t, map[string]any{
		"prefix":    "/home/app/.local/opt/minicloud",
		"state_dir": "/home/app/.local/share/minicloud",
		"rootless":  true,
		"systemd":   true,
	})
	d.SetId("/home/app/.local/opt/minicloud")
	if diags := resourceHostInstallation().DeleteContext(context.Background(), d, &providerMeta{host: ft}); diags.HasError() {
		t.Fatalf("delete diags = %v", diags)
	}
	if !ft.hasRun("systemctl", "--user", "stop", "minicloudd.service") || !ft.hasRun("systemctl", "--user", "disable", "minicloudd.service") {
		t.Fatalf("rootless delete must stop/disable the user unit; runs=%+v", ft.runs)
	}
	if ft.hasRun("systemctl", "stop", "minicloudd.service") || ft.hasRun("systemctl", "disable", "minicloudd.service") {
		t.Fatalf("rootless delete must never call system systemctl; runs=%+v", ft.runs)
	}
}

func TestHostInstallationUpdateReconcilesServiceState(t *testing.T) {
	// A running -> stopped transition must actually stop the unit (the
	// --no-start install flag does not stop an already-running service).
	archivePath := writeTestArchive(t, t.TempDir(), "1.0.0")
	healthy := true
	ft := newFakeTransport()
	ft.install = statusJSON("/opt/minicloud", "1.0.0", "", "https://example.test", &healthy)

	d := installationData(t, map[string]any{
		"prefix":        "/opt/minicloud",
		"version":       "1.0.0",
		"archive":       archivePath,
		"systemd":       true,
		"service_state": "stopped",
	})
	d.SetId("/opt/minicloud")
	_ = d.Set("current_version", "1.0.0")

	if diags := resourceHostInstallation().UpdateContext(context.Background(), d, &providerMeta{host: ft}); diags.HasError() {
		t.Fatalf("update diags = %v", diags)
	}
	if !ft.hasRun("systemctl", "stop", "minicloudd.service") {
		t.Fatal("expected systemctl stop on running->stopped")
	}
	if !ft.hasRun("systemctl", "disable", "minicloudd.service") {
		t.Fatal("expected systemctl disable on running->stopped")
	}
}

func TestHostInstallationReadReflectsServiceState(t *testing.T) {
	prefix := "/opt/minicloud"
	bin := filepath.Join(prefix, "current", "bin", "minicloudctl")

	for _, tc := range []struct {
		reported string
		want     string
	}{
		{"active", "running"},
		{"inactive", "stopped"},
		{"failed", "stopped"},
	} {
		ft := newFakeTransport()
		ft.existing[bin] = true
		ft.status = statusJSONWithServiceState(prefix, "1.0.0", "", "https://example.test", tc.reported)
		d := installationData(t, map[string]any{"prefix": prefix, "systemd": true, "service_state": "running"})
		d.SetId(prefix)
		if diags := resourceHostInstallation().ReadContext(context.Background(), d, &providerMeta{host: ft}); diags.HasError() {
			t.Fatalf("read (%s) diags = %v", tc.reported, diags)
		}
		if got := d.Get("service_state").(string); got != tc.want {
			t.Fatalf("reported %q: service_state = %q, want %q", tc.reported, got, tc.want)
		}
	}
}

func TestHostInstallationNoSystemdDoesNotControlService(t *testing.T) {
	archivePath := writeTestArchive(t, t.TempDir(), "1.0.0")
	healthy := true
	ft := newFakeTransport()
	ft.install = statusJSON("/opt/minicloud", "1.0.0", "", "https://example.test", &healthy)

	d := installationData(t, map[string]any{
		"prefix":        "/opt/minicloud",
		"version":       "1.0.0",
		"archive":       archivePath,
		"systemd":       false,
		"service_state": "stopped",
	})
	if diags := resourceHostInstallation().CreateContext(context.Background(), d, &providerMeta{host: ft}); diags.HasError() {
		t.Fatalf("create diags = %v", diags)
	}
	for _, r := range ft.runs {
		if r.name == "systemctl" {
			t.Fatalf("systemd=false must not run systemctl; got %v %v", r.name, r.args)
		}
	}
}

const fakeMinicloudScript = `#!/bin/sh
set -e
shift               # discard the "system" subcommand group
sub="$1"
shift
prefix=""
state=""
public=""
version=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --prefix) prefix="$2"; shift 2;;
    --state-dir) state="$2"; shift 2;;
    --public-url) public="$2"; shift 2;;
    --version) version="$2"; shift 2;;
    --archive) shift 2;;
    --sha256) shift 2;;
    *) shift;;
  esac
done
self="$(cd "$(dirname "$0")" && pwd)/$(basename "$0")"

emit_status() {
  cur=""
  pub=""
  st=""
  if [ -f "$prefix/current/VERSION" ]; then cur="$(cat "$prefix/current/VERSION")"; fi
  if [ -f "$prefix/current/.public-url" ]; then pub="$(cat "$prefix/current/.public-url")"; fi
  if [ -f "$prefix/current/.state-dir" ]; then st="$(cat "$prefix/current/.state-dir")"; fi
  cat <<EOF
{
  "prefix": "$prefix",
  "current": "$cur",
  "previous": "",
  "config": {
    "prefix": "$prefix",
    "stateDir": "$st",
    "listen": "127.0.0.1:8443",
    "publicUrl": "$pub",
    "version": "$cur"
  }
}
EOF
}

case "$sub" in
  install|update)
    mkdir -p "$prefix/current/bin" "$state"
    cp "$self" "$prefix/current/bin/minicloudctl"
    chmod +x "$prefix/current/bin/minicloudctl"
    printf '%s' "$version" > "$prefix/current/VERSION"
    printf '%s' "$public" > "$prefix/current/.public-url"
    printf '%s' "$state" > "$prefix/current/.state-dir"
    emit_status
    ;;
  status)
    emit_status
    ;;
  *)
    echo "unknown command: $sub" >&2
    exit 2
    ;;
esac
`

func TestHostInstallationLocalTempPrefixNoSystemd(t *testing.T) {
	archiveDir := t.TempDir()
	files := map[string][]byte{
		"bin/minicloudctl":      []byte(fakeMinicloudScript),
		"bin/minicloudd":        []byte("#!/bin/sh\nexit 0\n"),
		"bin/minicloud-sidecar": []byte("#!/bin/sh\nexit 0\n"),
	}
	archivePath, _, err := lifecycle.WriteArchive(archiveDir, "1.0.0", "linux", "amd64", files)
	if err != nil {
		t.Fatalf("WriteArchive: %v", err)
	}

	prefix := filepath.Join(t.TempDir(), "prefix")
	stateDir := filepath.Join(t.TempDir(), "state")
	meta := &providerMeta{host: host.NewLocal()}
	t.Cleanup(func() { _ = meta.host.Close() })

	// Stage under a hermetic base dir so the test never touches real /tmp.
	oldBase := hostStagingBaseDir
	hostStagingBaseDir = filepath.Join(t.TempDir(), "staging")
	t.Cleanup(func() { hostStagingBaseDir = oldBase })
	if err := os.MkdirAll(hostStagingBaseDir, 0o755); err != nil {
		t.Fatalf("mkdir staging base: %v", err)
	}

	res := resourceHostInstallation()
	d := installationData(t, map[string]any{
		"prefix":        prefix,
		"state_dir":     stateDir,
		"version":       "1.0.0",
		"archive":       archivePath,
		"systemd":       false,
		"service_state": "stopped",
		"public_url":    "https://example.test",
	})
	ctx := context.Background()

	if diags := res.CreateContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("create diags = %v", diags)
	}
	if d.Id() != prefix {
		t.Fatalf("id = %q, want %q", d.Id(), prefix)
	}
	if got := d.Get("current_version").(string); got != "1.0.0" {
		t.Fatalf("current_version = %q, want 1.0.0", got)
	}
	if got := d.Get("api_endpoint").(string); got != "https://example.test" {
		t.Fatalf("api_endpoint = %q", got)
	}
	if _, err := os.Stat(filepath.Join(prefix, "current", "bin", "minicloudctl")); err != nil {
		t.Fatalf("installed binary missing: %v", err)
	}
	if entries, err := os.ReadDir(hostStagingBaseDir); err != nil {
		t.Fatalf("read staging base: %v", err)
	} else if len(entries) != 0 {
		t.Fatalf("staging base not cleaned up: %v", entries)
	}

	if diags := res.ReadContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("read diags = %v", diags)
	}
	if d.Id() != prefix {
		t.Fatalf("read cleared id = %q", d.Id())
	}
	if got := d.Get("current_version").(string); got != "1.0.0" {
		t.Fatalf("read current_version = %q, want 1.0.0", got)
	}

	if diags := res.DeleteContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("delete diags = %v", diags)
	}
	if _, err := os.Stat(prefix); !os.IsNotExist(err) {
		t.Fatalf("prefix not removed: stat err = %v", err)
	}
	if _, err := os.Stat(stateDir); err != nil {
		t.Fatalf("state dir must be preserved: stat err = %v", err)
	}
}
