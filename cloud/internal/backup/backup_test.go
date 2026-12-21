package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestBackupAndRestoreFullAndSelective(t *testing.T) {
	ctx := context.Background()
	src := filepath.Join(t.TempDir(), "state")
	mustWrite(t, filepath.Join(src, "secrets.key"), []byte("01234567890123456789012345678901"), 0o600)
	mustWrite(t, filepath.Join(src, "resources", "res-1", "data", "file.txt"), []byte("orders-data"), 0o600)
	mustWrite(t, filepath.Join(src, "resources", "res-2", "data", "file.txt"), []byte("other-data"), 0o600)
	mustWrite(t, filepath.Join(src, "bootstrap.json"), []byte(`{"stateDir":"x"}`), 0o600)
	if err := initStateDB(ctx, src); err != nil {
		t.Fatal(err)
	}
	pass := filepath.Join(t.TempDir(), "pass")
	if err := os.WriteFile(pass, []byte("correct horse battery staple\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "state.backup.age")
	if err := Create(ctx, src, archive, pass); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(archive); len(raw) == 0 || string(raw[:3]) != "age" {
		t.Fatalf("not age archive: %q", raw[:min(10, len(raw))])
	}
	// wrong passphrase fails
	bad := filepath.Join(t.TempDir(), "bad")
	_ = os.WriteFile(bad, []byte("wrong\n"), 0o600)
	if err := Restore(ctx, archive, filepath.Join(t.TempDir(), "x"), bad, ""); err == nil {
		t.Fatal("wrong passphrase accepted")
	}
	// full restore
	dst := filepath.Join(t.TempDir(), "restored")
	if err := Restore(ctx, archive, dst, pass, ""); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dst, "resources", "res-1", "data", "file.txt"))
	if err != nil || string(raw) != "orders-data" {
		t.Fatalf("resource1=%q err=%v", raw, err)
	}
	st, _ := os.Stat(filepath.Join(dst, "secrets.key"))
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("key perm=%o", st.Mode().Perm())
	}
	// selective restore only res-1 into fresh dir
	dst2 := filepath.Join(t.TempDir(), "sel")
	if err := Restore(ctx, archive, dst2, pass, "res-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst2, "resources", "res-2")); !os.IsNotExist(err) {
		t.Fatal("res-2 should be excluded")
	}
	if _, err := os.Stat(filepath.Join(dst2, "resources", "res-1", "data", "file.txt")); err != nil {
		t.Fatal(err)
	}
}
func mustWrite(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
}
