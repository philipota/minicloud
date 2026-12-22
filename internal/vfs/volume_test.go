package vfs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func vfsPassFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "pass")
	if err := os.WriteFile(p, []byte("correct horse battery staple\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func countChunkFiles(t *testing.T, volume string) int {
	t.Helper()
	count := 0
	err := filepath.Walk(filepath.Join(volume, "chunks"), func(path string, info os.FileInfo, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !info.IsDir() && !strings.HasPrefix(filepath.Base(path), ".") {
			count++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return count
}

func TestVolumeInitPutListExportAndEncryption(t *testing.T) {
	volume := filepath.Join(t.TempDir(), "volume")
	pass := vfsPassFile(t)
	if err := initVolumeWithChunkSize(volume, pass, 64); err != nil {
		t.Fatal(err)
	}
	if err := InitVolume(volume, pass); err == nil {
		t.Fatal("duplicate volume init accepted")
	}
	cfgRaw, err := os.ReadFile(filepath.Join(volume, "volume.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(cfgRaw), "correct horse") {
		t.Fatal("volume config leaks passphrase")
	}
	keyRaw, err := os.ReadFile(filepath.Join(volume, "key.age"))
	if err != nil || !strings.HasPrefix(string(keyRaw), "age-encryption.org/") {
		t.Fatalf("key.age invalid: %q err=%v", keyRaw[:min(30, len(keyRaw))], err)
	}
	srcDir := t.TempDir()
	src := filepath.Join(srcDir, "secret.txt")
	mustWriteVFS(t, src, []byte("top-secret-volume-data-0123456789"), 0o600)
	res, err := PutFile(volume, pass, "/docs/secret.txt", src)
	if err != nil || !res.Created || res.Size != int64(len("top-secret-volume-data-0123456789")) {
		t.Fatalf("put result=%+v err=%v", res, err)
	}
	// Plaintext must not appear in any volume file.
	_ = filepath.Walk(volume, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		raw, _ := os.ReadFile(path)
		if strings.Contains(string(raw), "top-secret-volume-data") {
			t.Fatalf("volume file %s leaks plaintext", path)
		}
		return nil
	})
	entries, err := ListEntries(volume, pass, "/")
	if err != nil || len(entries) != 1 || entries[0].Path != "/docs/secret.txt" {
		t.Fatalf("list=%+v err=%v", entries, err)
	}
	entries, err = ListEntries(volume, pass, "/docs")
	if err != nil || len(entries) != 1 {
		t.Fatalf("list dir=%+v err=%v", entries, err)
	}
	stat, err := StatEntry(volume, pass, "/docs/secret.txt")
	if err != nil || stat.Size != int64(len("top-secret-volume-data-0123456789")) || stat.SHA256 == "" {
		t.Fatalf("stat=%+v err=%v", stat, err)
	}
	out := filepath.Join(t.TempDir(), "exported.txt")
	if err := ExportPath(volume, pass, "/docs/secret.txt", out); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(out); string(raw) != "top-secret-volume-data-0123456789" {
		t.Fatalf("exported=%q", raw)
	}
	bad := filepath.Join(t.TempDir(), "bad")
	_ = os.WriteFile(bad, []byte("wrong password\n"), 0o600)
	if _, err := ListEntries(volume, bad, "/"); err == nil {
		t.Fatal("wrong passphrase listed volume")
	}
	if _, err := PutFile(volume, pass, "../escape.txt", src); err == nil {
		t.Fatal("path traversal accepted")
	}
	if err := ExportPath(volume, pass, "/missing.txt", out); err == nil {
		t.Fatal("missing path exported")
	}
}

func TestVolumeDedupeSyncDeleteGCAndCheck(t *testing.T) {
	volume := filepath.Join(t.TempDir(), "volume")
	pass := vfsPassFile(t)
	if err := initVolumeWithChunkSize(volume, pass, 64); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	mustWriteVFS(t, filepath.Join(src, "a.txt"), []byte(strings.Repeat("same-content-", 20)), 0o600)
	mustWriteVFS(t, filepath.Join(src, "nested", "b.txt"), []byte(strings.Repeat("same-content-", 20)), 0o600)
	mustWriteVFS(t, filepath.Join(src, "unique.txt"), []byte("different-file-content"), 0o600)
	result, err := SyncDirectory(volume, pass, src, "/app", false)
	if err != nil || result.Added != 3 || result.Unchanged != 0 {
		t.Fatalf("sync1=%+v err=%v", result, err)
	}
	objects := countChunkFiles(t, volume)
	if objects == 0 {
		t.Fatal("no chunk object stored")
	}
	// Same content in another path must not duplicate chunks.
	dup := filepath.Join(t.TempDir(), "dup.txt")
	mustWriteVFS(t, dup, []byte(strings.Repeat("same-content-", 20)), 0o600)
	if _, err := PutFile(volume, pass, "/dup.txt", dup); err != nil {
		t.Fatal(err)
	}
	if got := countChunkFiles(t, volume); got != objects {
		t.Fatalf("dedupe failed: before=%d after=%d", objects, got)
	}
	result, err = SyncDirectory(volume, pass, src, "/app", false)
	if err != nil || result.Unchanged != 3 || result.Added != 0 || result.Updated != 0 {
		t.Fatalf("sync unchanged=%+v err=%v", result, err)
	}
	mustWriteVFS(t, filepath.Join(src, "a.txt"), []byte("updated-content"), 0o600)
	mustWriteVFS(t, filepath.Join(src, "new.txt"), []byte("new-file"), 0o600)
	_ = os.Remove(filepath.Join(src, "unique.txt"))
	result, err = SyncDirectory(volume, pass, src, "/app", true)
	if err != nil || result.Updated != 1 || result.Added != 1 || result.Removed != 1 {
		t.Fatalf("sync2=%+v err=%v", result, err)
	}
	entries, err := ListEntries(volume, pass, "/app")
	if err != nil || len(entries) != 3 {
		t.Fatalf("entries after sync=%+v err=%v", entries, err)
	}
	report, err := Check(volume, pass)
	if err != nil || !report.OK || report.Files != 4 || report.UniqueChunks == 0 {
		t.Fatalf("check=%+v err=%v", report, err)
	}
	// Remove exact, then recursive directory.
	if _, err := RemovePath(volume, pass, "/dup.txt", false); err != nil {
		t.Fatal(err)
	}
	if _, err := RemovePath(volume, pass, "/app", false); err == nil {
		t.Fatal("non-recursive directory removal accepted")
	}
	removed, err := RemovePath(volume, pass, "/app", true)
	if err != nil || removed != 3 {
		t.Fatalf("remove recursive=%d err=%v", removed, err)
	}
	gc, err := GC(volume, pass)
	if err != nil || gc.RemovedObjects == 0 || gc.FreedBytes == 0 {
		t.Fatalf("gc=%+v err=%v", gc, err)
	}
	if got := countChunkFiles(t, volume); got != 0 {
		t.Fatalf("chunks remain after gc: %d", got)
	}
	// Directory export reconstructs the tree.
	src2 := t.TempDir()
	mustWriteVFS(t, filepath.Join(src2, "x.txt"), []byte("export-tree-x"), 0o600)
	mustWriteVFS(t, filepath.Join(src2, "sub", "y.txt"), []byte("export-tree-y"), 0o600)
	if _, err := SyncDirectory(volume, pass, src2, "/tree", false); err != nil {
		t.Fatal(err)
	}
	exportDir := filepath.Join(t.TempDir(), "out")
	if err := ExportPath(volume, pass, "/tree", exportDir); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(exportDir, "sub", "y.txt")); string(raw) != "export-tree-y" {
		t.Fatalf("exported tree=%q", raw)
	}
}

func TestVolumeCorruptionMissingChunkAndPassphraseRotation(t *testing.T) {
	volume := filepath.Join(t.TempDir(), "volume")
	pass := vfsPassFile(t)
	if err := initVolumeWithChunkSize(volume, pass, 64); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "file.bin")
	mustWriteVFS(t, src, []byte(strings.Repeat("0123456789abcdef", 40)), 0o600)
	if _, err := PutFile(volume, pass, "/file.bin", src); err != nil {
		t.Fatal(err)
	}
	// Rotate passphrase.
	newPass := filepath.Join(t.TempDir(), "newpass")
	if err := os.WriteFile(newPass, []byte("new correct horse battery staple\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RotatePassphrase(volume, pass, newPass); err != nil {
		t.Fatal(err)
	}
	if _, err := ListEntries(volume, pass, "/"); err == nil {
		t.Fatal("old passphrase still works after rotation")
	}
	entries, err := ListEntries(volume, newPass, "/")
	if err != nil || len(entries) != 1 {
		t.Fatalf("new passphrase list=%+v err=%v", entries, err)
	}
	out := filepath.Join(t.TempDir(), "restored.bin")
	if err := ExportPath(volume, newPass, "/file.bin", out); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(out)
	if string(raw) != strings.Repeat("0123456789abcdef", 40) {
		t.Fatal("rotated volume corrupted data")
	}
	// Corrupt a chunk object: check and export must fail.
	var victim string
	_ = filepath.Walk(filepath.Join(volume, "chunks"), func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && victim == "" {
			victim = path
		}
		return nil
	})
	if victim == "" {
		t.Fatal("no chunk found")
	}
	original, _ := os.ReadFile(victim)
	if err := os.WriteFile(victim, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Check(volume, newPass); err == nil {
		t.Fatal("tampered chunk passed check")
	}
	if err := ExportPath(volume, newPass, "/file.bin", filepath.Join(t.TempDir(), "bad.bin")); err == nil {
		t.Fatal("tampered chunk exported")
	}
	_ = os.Remove(victim)
	if _, err := Check(volume, newPass); err == nil {
		t.Fatal("missing chunk passed check")
	}
	_ = os.WriteFile(victim, original, 0o600)
	if report, err := Check(volume, newPass); err != nil || !report.OK {
		t.Fatalf("restored volume check=%+v err=%v", report, err)
	}
}

func mustWriteVFS(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
}
