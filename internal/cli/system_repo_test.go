package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/backup"
)

func TestBackupRepoInitSnapshotRestoreJSON(t *testing.T) {
	base := t.TempDir()
	state := filepath.Join(base, "state")
	run := func(args ...string) (int, string, string) {
		env, out, errBuf := testEnv()
		code := Run(args, env)
		return code, out.String(), errBuf.String()
	}
	if code, _, errOut := run("system", "bootstrap", "--state-dir", state, "--listen", "127.0.0.1:0", "--public-url", "http://127.0.0.1:8443"); code != 0 {
		t.Fatalf("bootstrap code=%d err=%s", code, errOut)
	}
	write := func(rel, content string) {
		p := filepath.Join(state, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("resources/res-1/data/file.txt", "resource-v1")
	pass := filepath.Join(base, "pass")
	if err := os.WriteFile(pass, []byte("correct horse battery staple\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(base, "repo")

	code, out, errOut := run("system", "backup-repo", "init", "--repo", repo, "--passphrase-file", pass, "--json")
	if code != 0 {
		t.Fatalf("init code=%d err=%s", code, errOut)
	}
	var initRes map[string]any
	if err := json.Unmarshal([]byte(out), &initRes); err != nil {
		t.Fatalf("init json=%s err=%v", out, err)
	}
	if initRes["path"] != repo {
		t.Fatalf("init path=%v want %s", initRes["path"], repo)
	}

	code, out, errOut = run("system", "backup-repo", "snapshot", "--repo", repo, "--state-dir", state, "--passphrase-file", pass, "--json")
	if code != 0 {
		t.Fatalf("snapshot code=%d err=%s", code, errOut)
	}
	var snapRes struct {
		SnapshotID string `json:"snapshotId"`
		Files      int    `json:"files"`
		Size       int64  `json:"size"`
	}
	if err := json.Unmarshal([]byte(out), &snapRes); err != nil {
		t.Fatalf("snapshot json=%s err=%v", out, err)
	}
	if snapRes.SnapshotID == "" || snapRes.Files == 0 || snapRes.Size == 0 {
		t.Fatalf("snapshot res=%+v", snapRes)
	}

	restored := filepath.Join(base, "restored")
	code, out, errOut = run("system", "backup-repo", "restore", "--repo", repo, "--passphrase-file", pass, "--snapshot", snapRes.SnapshotID, "--state-dir", restored, "--json")
	if code != 0 {
		t.Fatalf("restore code=%d err=%s", code, errOut)
	}
	var restoreRes struct {
		Restored   bool   `json:"restored"`
		SnapshotID string `json:"snapshotId"`
	}
	if err := json.Unmarshal([]byte(out), &restoreRes); err != nil {
		t.Fatalf("restore json=%s err=%v", out, err)
	}
	if !restoreRes.Restored || restoreRes.SnapshotID != snapRes.SnapshotID {
		t.Fatalf("restore res=%+v want snapshotId=%s", restoreRes, snapRes.SnapshotID)
	}
	if raw, err := os.ReadFile(filepath.Join(restored, "resources", "res-1", "data", "file.txt")); err != nil || string(raw) != "resource-v1" {
		t.Fatalf("restored file=%q err=%v", raw, err)
	}
}

func TestSystemBackupRepoCommandsEndToEnd(t *testing.T) {
	base := t.TempDir()
	state := filepath.Join(base, "state")
	run := func(args ...string) (int, string, string) {
		env, out, errBuf := testEnv()
		code := Run(args, env)
		return code, out.String(), errBuf.String()
	}
	if code, _, errOut := run("system", "bootstrap", "--state-dir", state, "--listen", "127.0.0.1:0", "--public-url", "http://127.0.0.1:8443"); code != 0 {
		t.Fatalf("bootstrap code=%d err=%s", code, errOut)
	}
	write := func(rel, content string) {
		p := filepath.Join(state, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("resources/res-1/data/file.txt", "resource-v1")
	pass := filepath.Join(base, "pass")
	if err := os.WriteFile(pass, []byte("correct horse battery staple\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(base, "repo")
	if code, out, errOut := run("system", "backup-repo", "init", "--repo", repo, "--passphrase-file", pass); code != 0 || !strings.Contains(out, "dépôt") {
		t.Fatalf("init code=%d out=%s err=%s", code, out, errOut)
	}
	if code, _, _ := run("system", "backup-repo", "init", "--repo", repo, "--passphrase-file", pass); code == 0 {
		t.Fatal("second init succeeded")
	}
	if code, out, errOut := run("system", "backup-repo", "snapshot", "--repo", repo, "--state-dir", state, "--passphrase-file", pass); code != 0 || !strings.Contains(out, "snapshot créé:") {
		t.Fatalf("snapshot code=%d out=%s err=%s", code, out, errOut)
	}
	write("resources/res-1/data/file.txt", "resource-v2")
	if code, out, errOut := run("system", "backup-repo", "snapshot", "--repo", repo, "--state-dir", state, "--passphrase-file", pass); code != 0 || !strings.Contains(out, "snapshot créé:") {
		t.Fatalf("second snapshot code=%d out=%s err=%s", code, out, errOut)
	}
	code, listOut, listErr := run("system", "backup-repo", "list", "--repo", repo, "--passphrase-file", pass, "--json")
	if code != 0 {
		t.Fatalf("list code=%d err=%s", code, listErr)
	}
	var snaps []backup.SnapshotSummary
	if err := json.Unmarshal([]byte(listOut), &snaps); err != nil || len(snaps) != 2 || snaps[0].ID == "" || snaps[0].ID == snaps[1].ID {
		t.Fatalf("list json=%s err=%v", listOut, err)
	}
	code, tableOut, tableErr := run("system", "backup-repo", "list", "--repo", repo, "--passphrase-file", pass)
	if code != 0 || !strings.Contains(tableOut, snaps[0].ID) || !strings.Contains(tableOut, "CREATED") {
		t.Fatalf("list table code=%d out=%s err=%s", code, tableOut, tableErr)
	}
	code, checkOut, checkErr := run("system", "backup-repo", "check", "--repo", repo, "--passphrase-file", pass, "--json")
	if code != 0 {
		t.Fatalf("check code=%d err=%s", code, checkErr)
	}
	var report backup.VerifyReport
	if err := json.Unmarshal([]byte(checkOut), &report); err != nil || !report.OK || report.Snapshots != 2 || report.UniqueChunks == 0 {
		t.Fatalf("check report=%s err=%v", checkOut, err)
	}
	restored := filepath.Join(base, "restored")
	if code, out, errOut := run("system", "backup-repo", "restore", "--repo", repo, "--passphrase-file", pass, "--snapshot", snaps[1].ID, "--state-dir", restored); code != 0 {
		t.Fatalf("restore code=%d out=%s err=%s", code, out, errOut)
	}
	if raw, err := os.ReadFile(filepath.Join(restored, "resources", "res-1", "data", "file.txt")); err != nil || string(raw) != "resource-v1" {
		t.Fatalf("restored file=%q err=%v", raw, err)
	}
	selective := filepath.Join(base, "selective")
	if code, out, errOut := run("system", "backup-repo", "restore", "--repo", repo, "--passphrase-file", pass, "--snapshot", snaps[0].ID, "--state-dir", selective, "--resource", "res-1"); code != 0 {
		t.Fatalf("selective restore code=%d out=%s err=%s", code, out, errOut)
	}
	if raw, _ := os.ReadFile(filepath.Join(selective, "resources", "res-1", "data", "file.txt")); string(raw) != "resource-v2" {
		t.Fatalf("selective restored file=%q", raw)
	}
	if _, err := os.Stat(filepath.Join(selective, "state.db")); !os.IsNotExist(err) {
		t.Fatal("selective restore wrote state.db")
	}
	if code, _, _ := run("system", "backup-repo", "prune", "--repo", repo, "--passphrase-file", pass, "--keep-last", "1"); code == 0 {
		t.Fatal("prune without --yes succeeded")
	}
	code, dryOut, dryErr := run("system", "backup-repo", "prune", "--repo", repo, "--passphrase-file", pass, "--keep-last", "1", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("prune dry-run code=%d err=%s", code, dryErr)
	}
	var dry backup.PruneReport
	if err := json.Unmarshal([]byte(dryOut), &dry); err != nil || !dry.DryRun || len(dry.Kept) != 1 || len(dry.Removed) != 1 {
		t.Fatalf("dry prune=%s err=%v", dryOut, err)
	}
	code, pruneOut, pruneErr := run("system", "backup-repo", "prune", "--repo", repo, "--passphrase-file", pass, "--keep-last", "1", "--yes", "--json")
	if code != 0 {
		t.Fatalf("prune code=%d err=%s", code, pruneErr)
	}
	var pruned backup.PruneReport
	if err := json.Unmarshal([]byte(pruneOut), &pruned); err != nil || len(pruned.Kept) != 1 || len(pruned.Removed) != 1 || pruned.RemovedObjects == 0 {
		t.Fatalf("prune=%s err=%v", pruneOut, err)
	}
	code, listOut, listErr = run("system", "backup-repo", "list", "--repo", repo, "--passphrase-file", pass, "--json")
	if code != 0 {
		t.Fatalf("list after prune code=%d err=%s", code, listErr)
	}
	if err := json.Unmarshal([]byte(listOut), &snaps); err != nil || len(snaps) != 1 {
		t.Fatalf("list after prune=%s err=%v", listOut, err)
	}
}
