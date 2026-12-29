package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func repoPassFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pass")
	if err := os.WriteFile(path, []byte("correct horse battery staple\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func seedRepoState(t *testing.T) string {
	t.Helper()
	state := filepath.Join(t.TempDir(), "state")
	mustWrite(t, filepath.Join(state, "secrets.key"), []byte("01234567890123456789012345678901"), 0o600)
	mustWrite(t, filepath.Join(state, "resources", "res-1", "data", "file.txt"), []byte("orders-data-0123456789"), 0o600)
	mustWrite(t, filepath.Join(state, "resources", "res-2", "data", "file.txt"), []byte("orders-data-0123456789"), 0o600)
	mustWrite(t, filepath.Join(state, "bootstrap.json"), []byte(`{"stateDir":"x"}`), 0o600)
	if err := initStateDB(context.Background(), state); err != nil {
		t.Fatal(err)
	}
	return state
}

func countObjectFiles(t *testing.T, repo string) int {
	t.Helper()
	count := 0
	err := filepath.Walk(filepath.Join(repo, "objects"), func(path string, info os.FileInfo, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !info.IsDir() && strings.HasSuffix(path, ".age") {
			count++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return count
}

func TestRepoInitEncryptionAndWrongPassphrase(t *testing.T) {
	ctx := context.Background()
	repo := filepath.Join(t.TempDir(), "repo")
	pass := repoPassFile(t)
	if err := initRepoWithChunkSize(repo, pass, 64); err != nil {
		t.Fatal(err)
	}
	if err := InitRepo(repo, pass); err == nil {
		t.Fatal("duplicate repo init accepted")
	}
	cfgRaw, err := os.ReadFile(filepath.Join(repo, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(cfgRaw), "AGE-SECRET-KEY") || strings.Contains(string(cfgRaw), "correct horse") {
		t.Fatal("config leaks private key or passphrase")
	}
	keyRaw, err := os.ReadFile(filepath.Join(repo, "key.age"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(keyRaw), "age-encryption.org/") || strings.Contains(string(keyRaw), "AGE-SECRET-KEY") {
		t.Fatalf("key.age is not encrypted age identity: %q", keyRaw[:min(40, len(keyRaw))])
	}
	state := seedRepoState(t)
	snap, err := CreateSnapshot(ctx, repo, state, pass)
	if err != nil {
		t.Fatal(err)
	}
	if snap.ID == "" || len(snap.Files) == 0 {
		t.Fatalf("snapshot=%+v", snap)
	}
	bad := filepath.Join(t.TempDir(), "bad")
	if err := os.WriteFile(bad, []byte("wrong password\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ListSnapshots(repo, bad); err == nil {
		t.Fatal("wrong passphrase listed snapshots")
	}
	if err := RestoreSnapshot(ctx, repo, bad, snap.ID, filepath.Join(t.TempDir(), "x"), ""); err == nil {
		t.Fatal("wrong passphrase restored snapshot")
	}
	if err := RestoreSnapshot(ctx, repo, pass, snap.ID, filepath.Join(t.TempDir(), "x"), "../escape"); err == nil {
		t.Fatal("path traversal resource UID accepted")
	}
	// No plaintext file content or filename should appear in the repository.
	_ = filepath.Walk(filepath.Join(repo, "objects"), func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		raw, _ := os.ReadFile(path)
		if strings.Contains(string(raw), "orders-data-0123456789") {
			t.Fatalf("object %s contains plaintext", path)
		}
		return nil
	})
	snapRaw, err := os.ReadFile(filepath.Join(repo, "snapshots", snap.ID+".age"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(snapRaw), "resources/res-1") || strings.Contains(string(snapRaw), snap.ID) {
		t.Fatal("snapshot manifest leaks paths or id")
	}
}

func TestRepoDedupeSnapshotsAndRestore(t *testing.T) {
	ctx := context.Background()
	repo := filepath.Join(t.TempDir(), "repo")
	pass := repoPassFile(t)
	if err := initRepoWithChunkSize(repo, pass, 64); err != nil {
		t.Fatal(err)
	}
	state := seedRepoState(t)
	first, err := CreateSnapshot(ctx, repo, state, pass)
	if err != nil {
		t.Fatal(err)
	}
	firstObjects := countObjectFiles(t, repo)
	if firstObjects == 0 {
		t.Fatal("no objects written")
	}
	// Snapshot of unchanged state must deduplicate every chunk.
	second, err := CreateSnapshot(ctx, repo, state, pass)
	if err != nil {
		t.Fatal(err)
	}
	if second.ID == first.ID {
		t.Fatalf("snapshot ids collided: %s", first.ID)
	}
	if got := countObjectFiles(t, repo); got != firstObjects {
		t.Fatalf("objects grew from %d to %d on identical snapshot", firstObjects, got)
	}
	lists, err := ListSnapshots(repo, pass)
	if err != nil {
		t.Fatal(err)
	}
	if len(lists) != 2 || lists[0].ID != second.ID || lists[1].ID != first.ID {
		t.Fatalf("snapshot list=%+v", lists)
	}
	if lists[0].Files != len(second.Files) {
		t.Fatalf("summary files=%d want %d", lists[0].Files, len(second.Files))
	}
	// Full restore.
	dst := filepath.Join(t.TempDir(), "restored")
	if err := RestoreSnapshot(ctx, repo, pass, first.ID, dst, ""); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dst, "resources", "res-1", "data", "file.txt"))
	if err != nil || string(raw) != "orders-data-0123456789" {
		t.Fatalf("restored=%q err=%v", raw, err)
	}
	st, err := os.Stat(filepath.Join(dst, "secrets.key"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("secrets key mode=%v err=%v", st, err)
	}
	// Selective resource restore.
	sel := filepath.Join(t.TempDir(), "selected")
	if err := RestoreSnapshot(ctx, repo, pass, "latest", sel, "res-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(sel, "resources", "res-2")); !os.IsNotExist(err) {
		t.Fatal("res-2 should not be restored selectively")
	}
	if raw, _ := os.ReadFile(filepath.Join(sel, "resources", "res-1", "data", "file.txt")); string(raw) != "orders-data-0123456789" {
		t.Fatalf("selective restore=%q", raw)
	}
	if _, err := os.Stat(filepath.Join(sel, "state.db")); !os.IsNotExist(err) {
		t.Fatal("state.db should not be restored selectively")
	}
	// Adding a changed file creates new chunks without duplicating unchanged ones.
	mustWrite(t, filepath.Join(state, "resources", "res-1", "data", "new.txt"), []byte("orders-data-0123456789-new-tail"), 0o600)
	third, err := CreateSnapshot(ctx, repo, state, pass)
	if err != nil {
		t.Fatal(err)
	}
	if got := countObjectFiles(t, repo); got <= firstObjects || got >= firstObjects+4 {
		t.Fatalf("unexpected object growth: first=%d now=%d", firstObjects, got)
	}
	if len(third.Files) != len(first.Files)+1 {
		t.Fatalf("third snapshot files=%d", len(third.Files))
	}
}

func TestRepoVerifyDetectsMissingAndCorruptObjects(t *testing.T) {
	ctx := context.Background()
	repo := filepath.Join(t.TempDir(), "repo")
	pass := repoPassFile(t)
	if err := initRepoWithChunkSize(repo, pass, 64); err != nil {
		t.Fatal(err)
	}
	state := seedRepoState(t)
	snap, err := CreateSnapshot(ctx, repo, state, pass)
	if err != nil {
		t.Fatal(err)
	}
	report, err := VerifyRepo(repo, pass, "")
	if err != nil || !report.OK || report.Snapshots != 1 || report.UniqueChunks == 0 {
		t.Fatalf("verify report=%+v err=%v", report, err)
	}
	// Corrupt one chunk object.
	var victim string
	_ = filepath.Walk(filepath.Join(repo, "objects"), func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(path, ".age") && victim == "" {
			victim = path
		}
		return nil
	})
	if victim == "" {
		t.Fatal("no object found")
	}
	original, _ := os.ReadFile(victim)
	if err := os.WriteFile(victim, []byte("tampered-age-object"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyRepo(repo, pass, snap.ID); err == nil {
		t.Fatal("corrupted object passed verification")
	}
	if err := RestoreSnapshot(ctx, repo, pass, snap.ID, filepath.Join(t.TempDir(), "bad"), ""); err == nil {
		t.Fatal("corrupted object restored successfully")
	}
	_ = os.Remove(victim)
	if _, err := VerifyRepo(repo, pass, ""); err == nil {
		t.Fatal("missing object passed verification")
	}
	_ = os.WriteFile(victim, original, 0o600)
	if _, err := VerifyRepo(repo, pass, ""); err != nil {
		t.Fatalf("restored repository did not verify: %v", err)
	}
}

func TestRepoPruneRetentionAndGarbageCollection(t *testing.T) {
	ctx := context.Background()
	repo := filepath.Join(t.TempDir(), "repo")
	pass := repoPassFile(t)
	if err := initRepoWithChunkSize(repo, pass, 64); err != nil {
		t.Fatal(err)
	}
	state := seedRepoState(t)
	now := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	snaps := make([]Snapshot, 0, 4)
	for i := 0; i < 4; i++ {
		mustWrite(t, filepath.Join(state, "resources", "res-1", "data", "rolling.txt"), []byte(strings.Repeat(string(rune('a'+i)), 128)), 0o600)
		s, err := createSnapshotAt(ctx, repo, state, pass, now.AddDate(0, 0, i*10), "test-host")
		if err != nil {
			t.Fatal(err)
		}
		snaps = append(snaps, s)
	}
	objectsBefore := countObjectFiles(t, repo)
	if _, err := PruneRepo(repo, pass, PruneOptions{}); err == nil {
		t.Fatal("prune without retention policy accepted")
	}
	dry, err := PruneRepo(repo, pass, PruneOptions{KeepLast: 1, KeepDaily: 2, KeepMonthly: 2, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(dry.Kept) != 2 || len(dry.Removed) != 2 {
		t.Fatalf("dry prune=%+v", dry)
	}
	if got, _ := ListSnapshots(repo, pass); len(got) != 4 {
		t.Fatalf("dry prune modified snapshots: %d", len(got))
	}
	report, err := PruneRepo(repo, pass, PruneOptions{KeepLast: 1, KeepDaily: 2, KeepMonthly: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Kept) != 2 || len(report.Removed) != 2 || report.RemovedObjects == 0 {
		t.Fatalf("prune report=%+v", report)
	}
	remaining, err := ListSnapshots(repo, pass)
	if err != nil || len(remaining) != 2 {
		t.Fatalf("remaining=%+v err=%v", remaining, err)
	}
	if remaining[0].ID != snaps[3].ID || remaining[1].ID != snaps[2].ID {
		t.Fatalf("kept wrong snapshots: %+v want %s and %s", remaining, snaps[3].ID, snaps[2].ID)
	}
	if got := countObjectFiles(t, repo); got >= objectsBefore {
		t.Fatalf("objects not garbage collected: before=%d after=%d", objectsBefore, got)
	}
	if _, err := VerifyRepo(repo, pass, ""); err != nil {
		t.Fatalf("repo invalid after prune: %v", err)
	}
	// Weekly policy selection as well.
	extra, err := createSnapshotAt(ctx, repo, state, pass, time.Date(2026, 2, 2, 10, 0, 0, 0, time.UTC), "test-host")
	if err != nil {
		t.Fatal(err)
	}
	weekly, err := PruneRepo(repo, pass, PruneOptions{KeepWeekly: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(weekly.Kept) != 1 || weekly.Kept[0] != extra.ID {
		t.Fatalf("weekly prune=%+v", weekly)
	}
}

func TestRepoObjectIDsAreKeyedAndNotPlaintextHashes(t *testing.T) {
	ctx := context.Background()
	state := seedRepoState(t)
	expectedSHA := func(content string) string {
		sum := sha256.Sum256([]byte(content))
		return hex.EncodeToString(sum[:])
	}
	marker := "orders-data-0123456789"
	plainHash := expectedSHA(marker)
	collectIDs := func(repo string) map[string]bool {
		ids := map[string]bool{}
		_ = filepath.Walk(filepath.Join(repo, "objects"), func(path string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() && strings.HasSuffix(path, ".age") {
				ids[strings.TrimSuffix(filepath.Base(path), ".age")] = true
			}
			return nil
		})
		return ids
	}
	pass := repoPassFile(t)
	repo1 := filepath.Join(t.TempDir(), "repo1")
	if err := initRepoWithChunkSize(repo1, pass, 64); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateSnapshot(ctx, repo1, state, pass); err != nil {
		t.Fatal(err)
	}
	ids1 := collectIDs(repo1)
	if ids1[plainHash] {
		t.Fatalf("object id exposes plaintext SHA-256: %s", plainHash)
	}
	// A second repository with a different random identity must not produce
	// the same object identifiers for identical plaintext.
	repo2 := filepath.Join(t.TempDir(), "repo2")
	if err := initRepoWithChunkSize(repo2, pass, 64); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateSnapshot(ctx, repo2, state, pass); err != nil {
		t.Fatal(err)
	}
	ids2 := collectIDs(repo2)
	for id := range ids1 {
		if ids2[id] {
			t.Fatalf("object id %s identical across repositories", id)
		}
	}
}

func TestRepoSelectiveRestoreReadablePodsLayout(t *testing.T) {
	ctx := context.Background()
	repo := filepath.Join(t.TempDir(), "repo")
	pass := repoPassFile(t)
	if err := initRepoWithChunkSize(repo, pass, 64); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(t.TempDir(), "state")
	ordersUID, _ := seedReadableDeployments(t, state)
	snap, err := CreateSnapshot(ctx, repo, state, pass)
	if err != nil {
		t.Fatal(err)
	}
	sel := filepath.Join(t.TempDir(), "sel")
	if err := RestoreSnapshot(ctx, repo, pass, snap.ID, sel, ordersUID); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(filepath.Join(sel, "pods", "paas", "acme", "postgresql-orders-0193f4c2", "volumes", "data", "orders.txt")); err != nil || string(raw) != "readable-orders" {
		t.Fatalf("selective repo readable restore=%q err=%v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(sel, "pods", "paas", "acme", "postgresql-other-0193f4c2")); !os.IsNotExist(err) {
		t.Fatalf("other readable deployment restored selectively: %v", err)
	}
	existing := filepath.Join(t.TempDir(), "existing")
	currentDir := filepath.Join(existing, "pods", "paas", "acme", "postgresql-renamed-0193f4c2")
	mustWrite(t, filepath.Join(currentDir, "resource.json"), []byte(`{"uid":"`+ordersUID+`","baseName":"minicloud-paas-acme-postgresql-renamed-0193f4c2","slug":"postgresql-renamed-0193f4c2","dataDirName":"volumes"}`), 0o600)
	if err := RestoreSnapshot(ctx, repo, pass, snap.ID, existing, ordersUID); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(filepath.Join(currentDir, "volumes", "data", "orders.txt")); err != nil || string(raw) != "readable-orders" {
		t.Fatalf("renamed target restore=%q err=%v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(existing, "pods", "paas", "acme", "postgresql-orders-0193f4c2")); !os.IsNotExist(err) {
		t.Fatalf("obsolete readable directory resurrected: %v", err)
	}
	metaRaw, err := os.ReadFile(filepath.Join(currentDir, "resource.json"))
	if err != nil || !strings.Contains(string(metaRaw), "postgresql-renamed-0193f4c2") {
		t.Fatalf("current metadata overwritten: %q err=%v", metaRaw, err)
	}
}
