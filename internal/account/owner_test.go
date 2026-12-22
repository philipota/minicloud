package account

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveCurrentAndChownTree(t *testing.T) {
	cur, err := Current()
	if err != nil {
		t.Fatal(err)
	}
	o, err := Resolve("", "")
	if err != nil || o.UID != cur.UID || o.GID != cur.GID {
		t.Fatalf("current=%+v err=%v", o, err)
	}
	o2, err := Resolve(cur.User, cur.Group)
	if err != nil || o2.UID != cur.UID || o2.GID != cur.GID {
		t.Fatalf("resolved=%+v err=%v", o2, err)
	}
	root := t.TempDir()
	file := filepath.Join(root, "sub", "f")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := EnsureOwned(root, cur); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve("__missing_user__", ""); err == nil {
		t.Fatal("missing user accepted")
	}
}
