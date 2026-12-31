package secretsync

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestWriteAtomicPreservesMode(t *testing.T) {
	root := t.TempDir()
	if err := WriteAtomic(root, "token", []byte("value"), 0o640); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(root, "token"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o640 {
		t.Fatalf("mode=%o want 640", fi.Mode().Perm())
	}
	// Nested path keeps mode too.
	if err := WriteAtomic(root, "sub/dir/token", []byte("value"), 0o600); err != nil {
		t.Fatal(err)
	}
	fi, err = os.Stat(filepath.Join(root, "sub", "dir", "token"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("nested mode=%o want 600", fi.Mode().Perm())
	}
}

func TestWriteAtomicRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(root, filepath.Join("link", "secret"), []byte("x"), 0o600); err == nil {
		t.Fatal("expected symlink escape to be rejected")
	}
	if _, err := os.Stat(filepath.Join(outside, "secret")); err == nil {
		t.Fatal("secret written outside projection root")
	}
}

func TestWriteAtomicRejectsSymlinkTarget(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "real")
	if err := os.WriteFile(outside, []byte("orig"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "file")); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(root, "file", []byte("new"), 0o600); err == nil {
		t.Fatal("expected symlink target to be rejected")
	}
	got, err := os.ReadFile(outside)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "orig" {
		t.Fatalf("symlink target modified: %q", got)
	}
}

func TestWriteAtomicRejectsPathTraversal(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"../escape", "a/../../escape", "/abs", "..", "."} {
		if err := WriteAtomic(root, p, []byte("x"), 0o600); err == nil {
			t.Fatalf("path %q accepted", p)
		}
	}
}

func TestWriteAtomicNoPartialRead(t *testing.T) {
	root := t.TempDir()
	old := strings.Repeat("A", 4096)
	new := strings.Repeat("B", 4096)
	if err := WriteAtomic(root, "file", []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			got, err := os.ReadFile(filepath.Join(root, "file"))
			if err != nil {
				continue
			}
			if s := string(got); s != old && s != new {
				t.Errorf("partial read of length %d", len(got))
				return
			}
		}
	}()
	if err := WriteAtomic(root, "file", []byte(new), 0o600); err != nil {
		t.Fatal(err)
	}
	close(stop)
	wg.Wait()
	got, err := os.ReadFile(filepath.Join(root, "file"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != new {
		t.Fatalf("final content wrong")
	}
}

func TestWriteBundleConsistentSwapKeepsPrevious(t *testing.T) {
	root := t.TempDir()
	cur := filepath.Join(root, "bundle", "current")

	if err := WriteBundle(root, "bundle", []BundleFile{
		{RelPath: "a", Value: []byte("a1"), Mode: 0o600},
		{RelPath: "b", Value: []byte("b1"), Mode: 0o600},
	}); err != nil {
		t.Fatal(err)
	}
	a1, _ := os.ReadFile(filepath.Join(cur, "a"))
	b1, _ := os.ReadFile(filepath.Join(cur, "b"))
	if string(a1) != "a1" || string(b1) != "b1" {
		t.Fatalf("first bundle read a=%q b=%q", a1, b1)
	}
	prevTarget, err := os.Readlink(cur)
	if err != nil {
		t.Fatal(err)
	}

	if err := WriteBundle(root, "bundle", []BundleFile{
		{RelPath: "a", Value: []byte("a2"), Mode: 0o600},
		{RelPath: "b", Value: []byte("b2"), Mode: 0o600},
	}); err != nil {
		t.Fatal(err)
	}
	a2, _ := os.ReadFile(filepath.Join(cur, "a"))
	b2, _ := os.ReadFile(filepath.Join(cur, "b"))
	if string(a2) != "a2" || string(b2) != "b2" {
		t.Fatalf("swap produced a mixed bundle: a=%q b=%q", a2, b2)
	}

	// Previous release is kept for rollback.
	if _, err := os.Stat(filepath.Join(root, "bundle", prevTarget)); err != nil {
		t.Fatalf("previous release not kept: %v", err)
	}

	// Digest-unchanged swap is a no-op (current already points at it).
	if err := WriteBundle(root, "bundle", []BundleFile{
		{RelPath: "a", Value: []byte("a2"), Mode: 0o600},
		{RelPath: "b", Value: []byte("b2"), Mode: 0o600},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWriteBundleModeChangeCreatesNewRelease(t *testing.T) {
	root := t.TempDir()
	cur := filepath.Join(root, "bundle", "current")

	if err := WriteBundle(root, "bundle", []BundleFile{
		{RelPath: "a", Value: []byte("same"), Mode: 0o600},
	}); err != nil {
		t.Fatal(err)
	}
	firstTarget, err := os.Readlink(cur)
	if err != nil {
		t.Fatal(err)
	}

	// Same content, different mode -> a new release must be created and swapped.
	if err := WriteBundle(root, "bundle", []BundleFile{
		{RelPath: "a", Value: []byte("same"), Mode: 0o640},
	}); err != nil {
		t.Fatal(err)
	}
	secondTarget, err := os.Readlink(cur)
	if err != nil {
		t.Fatal(err)
	}
	if firstTarget == secondTarget {
		t.Fatalf("mode change did not create a new release: %q", secondTarget)
	}
	fi, err := os.Stat(filepath.Join(cur, "a"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o640 {
		t.Fatalf("bundle file mode=%o want 640", fi.Mode().Perm())
	}
}
