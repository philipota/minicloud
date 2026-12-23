package main

import (
	"context"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/philipota/minicloud/internal/host"
)

// backupTransport is a fake host transport for the host backup resources. It
// records every argv and returns canned JSON per `system backup-repo`
// subcommand, so resource callbacks can be exercised without a real host or
// minicloud binary. Temp files (the passphrase file) are recorded with their
// write mode and removal so tests can assert secret hygiene.
type backupTransport struct {
	host.Transport
	mu       sync.Mutex
	runs     []backupRun
	files    map[string][]byte
	modes    map[string]fs.FileMode
	removed  []string
	existing map[string]bool
	out      map[string][]byte // subcommand -> JSON output
	errs     map[string]error  // subcommand -> error
}

type backupRun struct {
	name string
	args []string
}

func newBackupTransport() *backupTransport {
	return &backupTransport{
		files:    map[string][]byte{},
		modes:    map[string]fs.FileMode{},
		existing: map[string]bool{},
		out:      map[string][]byte{},
		errs:     map[string]error{},
	}
}

func (b *backupTransport) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.runs = append(b.runs, backupRun{name: name, args: append([]string(nil), args...)})
	if len(args) >= 3 && args[0] == "system" && args[1] == "backup-repo" {
		sub := args[2]
		if err := b.errs[sub]; err != nil {
			return nil, err
		}
		if o, ok := b.out[sub]; ok {
			return o, nil
		}
	}
	return nil, nil
}

func (b *backupTransport) WriteFile(_ context.Context, path string, data []byte, mode fs.FileMode) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.files[path] = append([]byte(nil), data...)
	b.modes[path] = mode
	return nil
}

func (b *backupTransport) Exists(_ context.Context, path string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.existing[path] {
		return true, nil
	}
	_, ok := b.files[path]
	return ok, nil
}

func (b *backupTransport) Remove(_ context.Context, path string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.removed = append(b.removed, path)
	return nil
}

func (b *backupTransport) RemoveAll(_ context.Context, path string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.removed = append(b.removed, path)
	return nil
}

func (b *backupTransport) runsWithSub(sub string) []backupRun {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []backupRun
	for _, r := range b.runs {
		if len(r.args) >= 3 && r.args[0] == "system" && r.args[1] == "backup-repo" && r.args[2] == sub {
			out = append(out, r)
		}
	}
	return out
}

func (b *backupTransport) removedContains(path string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, p := range b.removed {
		if p == path {
			return true
		}
	}
	return false
}

func TestHostBackupRepoCreateAndPrune(t *testing.T) {
	bt := newBackupTransport()
	bt.out["init"] = []byte(`{"path":"/backup/repo"}`)
	bt.out["check"] = []byte(`{"ok":true,"snapshots":2,"files":10,"chunks":5,"uniqueChunks":5,"bytes":1000,"objects":5,"unreferencedObjects":0}`)
	bt.out["prune"] = []byte(`{"kept":["a"],"removed":["b"],"removedObjects":1,"freedBytes":100,"dryRun":false}`)

	res := resourceHostBackupRepo()
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"path":       "/backup/repo",
		"passphrase": "correct-horse-battery",
		"keep_last":  7,
		"keep_daily": 1,
	})
	meta := &providerMeta{host: bt}

	if diags := res.CreateContext(context.Background(), d, meta); diags.HasError() {
		t.Fatalf("create diags = %v", diags)
	}
	if d.Id() != "/backup/repo" {
		t.Fatalf("id = %q, want /backup/repo", d.Id())
	}
	initRuns := bt.runsWithSub("init")
	if len(initRuns) != 1 {
		t.Fatalf("init runs = %d, want 1", len(initRuns))
	}
	run := initRuns[0]
	if v, ok := argValue(run.args, "--repo"); !ok || v != "/backup/repo" {
		t.Fatalf("--repo = %q ok=%v, want /backup/repo", v, ok)
	}
	if !hasFlag(run.args, "--json") {
		t.Fatal("init missing --json")
	}
	if strings.Contains(strings.Join(run.args, " "), "correct-horse-battery") {
		t.Fatal("passphrase leaked into argv")
	}

	// Update with retention set must prune (with --yes) then verify via check.
	if diags := res.UpdateContext(context.Background(), d, meta); diags.HasError() {
		t.Fatalf("update diags = %v", diags)
	}
	pruneRuns := bt.runsWithSub("prune")
	if len(pruneRuns) != 1 {
		t.Fatalf("prune runs = %d, want 1", len(pruneRuns))
	}
	pr := pruneRuns[0]
	if v, ok := argValue(pr.args, "--keep-last"); !ok || v != "7" {
		t.Fatalf("--keep-last = %q ok=%v, want 7", v, ok)
	}
	if v, ok := argValue(pr.args, "--keep-daily"); !ok || v != "1" {
		t.Fatalf("--keep-daily = %q ok=%v, want 1", v, ok)
	}
	if !hasFlag(pr.args, "--yes") {
		t.Fatal("prune missing --yes")
	}
	if len(bt.runsWithSub("check")) == 0 {
		t.Fatal("update must verify via check")
	}
}

func TestHostBackupSnapshotCreateAndRetainOnDestroy(t *testing.T) {
	bt := newBackupTransport()
	bt.existing[filepath.Join("/backup/repo", "config.json")] = true
	bt.out["snapshot"] = []byte(`{"snapshotId":"20260101T000000Z-abcdef12","files":3,"size":123}`)
	bt.out["list"] = []byte(`[{"id":"20260101T000000Z-abcdef12","createdAt":"2026-01-01T00:00:00Z","source":"host","files":3,"size":123}]`)

	res := resourceHostBackupSnapshot()
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"repo":       "/backup/repo",
		"passphrase": "correct-horse-battery",
		"state_dir":  "/var/lib/minicloud",
	})
	meta := &providerMeta{host: bt}

	if diags := res.CreateContext(context.Background(), d, meta); diags.HasError() {
		t.Fatalf("create diags = %v", diags)
	}
	if d.Id() != "20260101T000000Z-abcdef12" {
		t.Fatalf("id = %q, want snapshot id", d.Id())
	}
	if d.Get("snapshot_id").(string) != "20260101T000000Z-abcdef12" {
		t.Fatalf("snapshot_id = %q", d.Get("snapshot_id"))
	}
	if d.Get("files").(int) != 3 || d.Get("size").(int) != 123 {
		t.Fatalf("files/size = %d/%d, want 3/123", d.Get("files"), d.Get("size"))
	}

	if diags := res.ReadContext(context.Background(), d, meta); diags.HasError() {
		t.Fatalf("read diags = %v", diags)
	}
	if d.Id() == "" {
		t.Fatal("read cleared id")
	}

	// Destroy without delete_on_destroy preserves the snapshot.
	if diags := res.DeleteContext(context.Background(), d, meta); diags.HasError() {
		t.Fatalf("delete diags = %v", diags)
	}
	snapFile := filepath.Join("/backup/repo", "snapshots", "20260101T000000Z-abcdef12.age")
	if bt.removedContains(snapFile) {
		t.Fatal("destroy without delete_on_destroy removed the snapshot")
	}

	// With delete_on_destroy=true the snapshot file is removed.
	bt2 := newBackupTransport()
	bt2.out["list"] = bt.out["list"]
	d2 := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"repo":              "/backup/repo",
		"passphrase":        "correct-horse-battery",
		"state_dir":         "/var/lib/minicloud",
		"delete_on_destroy": true,
	})
	d2.SetId("20260101T000000Z-abcdef12")
	if diags := res.DeleteContext(context.Background(), d2, &providerMeta{host: bt2}); diags.HasError() {
		t.Fatalf("delete diags = %v", diags)
	}
	if !bt2.removedContains(snapFile) {
		t.Fatalf("delete_on_destroy did not remove snapshot; removed = %v", bt2.removed)
	}
}

func TestHostRestoreRunsOncePerTrigger(t *testing.T) {
	bt := newBackupTransport()
	bt.out["restore"] = []byte(`{"restored":true,"snapshotId":"20260101T000000Z-abcdef12"}`)

	res := resourceHostRestore()
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"repo":         "/backup/repo",
		"passphrase":   "correct-horse-battery",
		"snapshot_id":  "latest",
		"state_dir":    "/var/lib/minicloud",
		"resource_uid": "res-1",
		"triggers":     map[string]any{"run": "1"},
	})
	meta := &providerMeta{host: bt}

	if diags := res.CreateContext(context.Background(), d, meta); diags.HasError() {
		t.Fatalf("create diags = %v", diags)
	}
	if d.Id() != "20260101T000000Z-abcdef12" {
		t.Fatalf("id = %q, want resolved snapshot id", d.Id())
	}
	if d.Get("restored").(bool) != true {
		t.Fatalf("restored = %v, want true", d.Get("restored"))
	}
	runs := bt.runsWithSub("restore")
	if len(runs) != 1 {
		t.Fatalf("restore runs = %d, want 1", len(runs))
	}
	run := runs[0]
	if v, ok := argValue(run.args, "--snapshot"); !ok || v != "latest" {
		t.Fatalf("--snapshot = %q ok=%v, want latest", v, ok)
	}
	if v, ok := argValue(run.args, "--resource"); !ok || v != "res-1" {
		t.Fatalf("--resource = %q ok=%v, want res-1", v, ok)
	}
	if !hasFlag(run.args, "--json") {
		t.Fatal("restore missing --json")
	}

	// Read keeps the completed marker; it must not re-run restore.
	if diags := res.ReadContext(context.Background(), d, meta); diags.HasError() {
		t.Fatalf("read diags = %v", diags)
	}
	if d.Id() == "" {
		t.Fatal("read cleared id")
	}
	if len(bt.runsWithSub("restore")) != 1 {
		t.Fatal("read re-ran restore")
	}

	// Delete is a no-op.
	if diags := res.DeleteContext(context.Background(), d, meta); diags.HasError() {
		t.Fatalf("delete diags = %v", diags)
	}
	if len(bt.runsWithSub("restore")) != 1 {
		t.Fatal("delete re-ran restore")
	}

	// triggers must be ForceNew so a change recreates (and re-runs) restore.
	if !res.Schema["triggers"].ForceNew {
		t.Fatal("triggers must be ForceNew")
	}
}

func TestHostBackupCleansTempPassphrase(t *testing.T) {
	const pass = "correct-horse-battery-staple"
	bt := newBackupTransport()
	bt.out["init"] = []byte(`{"path":"/backup/repo"}`)

	d := schema.TestResourceDataRaw(t, resourceHostBackupRepo().Schema, map[string]any{
		"path":       "/backup/repo",
		"passphrase": pass,
	})
	if diags := resourceHostBackupRepo().CreateContext(context.Background(), d, &providerMeta{host: bt}); diags.HasError() {
		t.Fatalf("create diags = %v", diags)
	}

	// The passphrase temp file must be written 0600 and removed after use.
	var tempPath string
	for p, content := range bt.files {
		if string(content) == pass {
			tempPath = p
			if bt.modes[p] != 0o600 {
				t.Fatalf("passphrase temp file mode = %o, want 600", bt.modes[p])
			}
		}
	}
	if tempPath == "" {
		t.Fatal("passphrase temp file not written")
	}
	if !bt.removedContains(tempPath) {
		t.Fatalf("passphrase temp file %q not removed", tempPath)
	}
	for _, r := range bt.runs {
		if strings.Contains(strings.Join(r.args, " "), pass) {
			t.Fatal("passphrase leaked into argv")
		}
	}
}
