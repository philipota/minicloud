package host

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalRunArgv(t *testing.T) {
	ctx := context.Background()
	local := NewLocal()
	t.Cleanup(func() { _ = local.Close() })

	out, err := local.Run(ctx, "printf", "%s|%s", "a b", "$HOME;touch /tmp/nope")
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if got, want := string(out), "a b|$HOME;touch /tmp/nope"; got != want {
		t.Fatalf("Run() output = %q, want %q", got, want)
	}
}

func TestLocalWriteFileModeAndAtomicRename(t *testing.T) {
	ctx := context.Background()
	local := NewLocal()
	dir := t.TempDir()
	path := filepath.Join(dir, "credentials.json")

	if err := local.WriteFile(ctx, path, []byte("old"), 0o644); err != nil {
		t.Fatalf("WriteFile old error = %v", err)
	}
	if err := local.WriteFile(ctx, path, []byte("new-secret"), 0o600); err != nil {
		t.Fatalf("WriteFile new error = %v", err)
	}

	got, err := local.ReadFile(ctx, path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if string(got) != "new-secret" {
		t.Fatalf("ReadFile() = %q, want %q", got, "new-secret")
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("mode = %o, want 600", perm)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir() error = %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "credentials.json" {
		t.Fatalf("directory entries = %v, want only credentials.json", entries)
	}
}

func TestLocalSymlinkReadlinkRemove(t *testing.T) {
	ctx := context.Background()
	local := NewLocal()
	dir := t.TempDir()

	target := filepath.Join(dir, "release-a")
	link := filepath.Join(dir, "current")
	if err := local.WriteFile(ctx, target, []byte("binary"), 0o755); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if err := local.Symlink(ctx, target, link); err != nil {
		t.Fatalf("Symlink() error = %v", err)
	}

	got, err := local.Readlink(ctx, link)
	if err != nil {
		t.Fatalf("Readlink() error = %v", err)
	}
	if got != target {
		t.Fatalf("Readlink() = %q, want %q", got, target)
	}

	if err := local.Remove(ctx, link); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	exists, err := local.Exists(ctx, link)
	if err != nil {
		t.Fatalf("Exists() error = %v", err)
	}
	if exists {
		t.Fatal("Exists() = true after Remove(), want false")
	}

	nested := filepath.Join(dir, "a", "b")
	if err := local.MkdirAll(ctx, nested, 0o750); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := local.WriteFile(ctx, filepath.Join(nested, "f"), []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFile nested error = %v", err)
	}
	if err := local.RemoveAll(ctx, filepath.Join(dir, "a")); err != nil {
		t.Fatalf("RemoveAll() error = %v", err)
	}
	exists, err = local.Exists(ctx, filepath.Join(dir, "a"))
	if err != nil {
		t.Fatalf("Exists() error = %v", err)
	}
	if exists {
		t.Fatal("Exists() = true after RemoveAll(), want false")
	}
}

func TestLocalExistsMissing(t *testing.T) {
	ctx := context.Background()
	local := NewLocal()
	path := filepath.Join(t.TempDir(), "missing")

	exists, err := local.Exists(ctx, path)
	if err != nil {
		t.Fatalf("Exists() error = %v", err)
	}
	if exists {
		t.Fatal("Exists() = true, want false")
	}

	if err := local.WriteFile(ctx, path, []byte("present"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	exists, err = local.Exists(ctx, path)
	if err != nil {
		t.Fatalf("Exists() error = %v", err)
	}
	if !exists {
		t.Fatal("Exists() = false, want true")
	}
}
