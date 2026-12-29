package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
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

func seedReadableDeployments(t *testing.T, state string) (ordersUID, otherUID string) {
	t.Helper()
	ordersUID = "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4d"
	otherUID = "0193f4c2-7b3d-7c4e-9a10-2f6d8a1b3c4e"
	mustWrite(t, filepath.Join(state, "secrets.key"), []byte("01234567890123456789012345678901"), 0o600)
	mustWrite(t, filepath.Join(state, "pods", "paas", "acme", "postgresql-orders-0193f4c2", "resource.json"),
		[]byte(`{"uid":"`+ordersUID+`","baseName":"minicloud-paas-acme-postgresql-orders-0193f4c2","slug":"postgresql-orders-0193f4c2","dataDirName":"volumes"}`), 0o600)
	mustWrite(t, filepath.Join(state, "pods", "paas", "acme", "postgresql-orders-0193f4c2", "volumes", "data", "orders.txt"),
		[]byte("readable-orders"), 0o600)
	mustWrite(t, filepath.Join(state, "pods", "paas", "acme", "postgresql-other-0193f4c2", "resource.json"),
		[]byte(`{"uid":"`+otherUID+`","baseName":"minicloud-paas-acme-postgresql-other-0193f4c2","slug":"postgresql-other-0193f4c2","dataDirName":"volumes"}`), 0o600)
	mustWrite(t, filepath.Join(state, "pods", "paas", "acme", "postgresql-other-0193f4c2", "volumes", "data", "other.txt"),
		[]byte("readable-other"), 0o600)
	mustWrite(t, filepath.Join(state, "bootstrap.json"), []byte(`{"stateDir":"x"}`), 0o600)
	if err := initStateDB(context.Background(), state); err != nil {
		t.Fatal(err)
	}
	return ordersUID, otherUID
}

func TestBackupAndRestoreReadablePodsLayoutSelective(t *testing.T) {
	ctx := context.Background()
	src := filepath.Join(t.TempDir(), "state")
	ordersUID, _ := seedReadableDeployments(t, src)
	pass := filepath.Join(t.TempDir(), "pass")
	if err := os.WriteFile(pass, []byte("correct horse battery staple\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "readable.age")
	if err := Create(ctx, src, archive, pass); err != nil {
		t.Fatal(err)
	}
	// Full restore keeps the readable tree.
	full := filepath.Join(t.TempDir(), "full")
	if err := Restore(ctx, archive, full, pass, ""); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(filepath.Join(full, "pods", "paas", "acme", "postgresql-orders-0193f4c2", "volumes", "data", "orders.txt")); err != nil || string(raw) != "readable-orders" {
		t.Fatalf("full readable restore=%q err=%v", raw, err)
	}
	// Selective restore into a fresh state restores only the chosen deployment.
	sel := filepath.Join(t.TempDir(), "sel")
	if err := Restore(ctx, archive, sel, pass, ordersUID); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(filepath.Join(sel, "pods", "paas", "acme", "postgresql-orders-0193f4c2", "volumes", "data", "orders.txt")); err != nil || string(raw) != "readable-orders" {
		t.Fatalf("selective readable restore=%q err=%v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(sel, "pods", "paas", "acme", "postgresql-other-0193f4c2")); !os.IsNotExist(err) {
		t.Fatalf("other readable deployment restored selectively: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sel, "secrets.key")); !os.IsNotExist(err) {
		t.Fatalf("secrets.key restored selectively: %v", err)
	}
	// Selective restore follows an existing renamed deployment without
	// resurrecting the old directory or overwriting current metadata.
	existing := filepath.Join(t.TempDir(), "existing")
	currentDir := filepath.Join(existing, "pods", "paas", "acme", "postgresql-renamed-0193f4c2")
	mustWrite(t, filepath.Join(currentDir, "resource.json"), []byte(`{"uid":"`+ordersUID+`","baseName":"minicloud-paas-acme-postgresql-renamed-0193f4c2","slug":"postgresql-renamed-0193f4c2","dataDirName":"volumes"}`), 0o600)
	if err := Restore(ctx, archive, existing, pass, ordersUID); err != nil {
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
