package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/database"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func TestLogicalBackupExternalPostgres(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("MINICLOUD_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("MINICLOUD_TEST_POSTGRES_DSN non défini")
	}
	ctx := context.Background()
	src := filepath.Join(t.TempDir(), "state")
	if err := os.MkdirAll(src, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "bootstrap.json"), []byte(`{"stateDir":"x","databaseMode":"postgresql-external"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "database.dsn"), []byte(dsn), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "secrets.key"), []byte("01234567890123456789012345678901"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "resources", "res-1", "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "resources", "res-1", "data", "file.txt"), []byte("orders"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, _, err := database.OpenStateStore(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := domain.NewUID()
	if err := st.CreateTenant(ctx, domain.Tenant{UID: uid, Name: "logical-" + uid}); err != nil {
		_ = st.Close()
		t.Fatal(err)
	}
	_ = st.Close()
	pass := filepath.Join(t.TempDir(), "pass")
	if err := os.WriteFile(pass, []byte("correct horse battery staple\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "logical.age")
	if err := Create(ctx, src, archive, pass); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "restored")
	if err := os.MkdirAll(dst, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "bootstrap.json"), []byte(`{"stateDir":"target","listenAddr":"127.0.0.1:19999","databaseMode":"postgresql-external","databaseDsnFile":"database.dsn"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "database.dsn"), []byte(dsn), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Restore(ctx, archive, dst, pass, ""); err != nil {
		t.Fatal(err)
	}
	cfgRaw, _ := os.ReadFile(filepath.Join(dst, "bootstrap.json"))
	if !strings.Contains(string(cfgRaw), `"listenAddr":"127.0.0.1:19999"`) {
		t.Fatalf("target bootstrap config overwritten: %s", cfgRaw)
	}
	raw, err := os.ReadFile(filepath.Join(dst, "resources", "res-1", "data", "file.txt"))
	if err != nil || string(raw) != "orders" {
		t.Fatalf("resource=%q err=%v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "state.logical.json")); !os.IsNotExist(err) {
		t.Fatal("logical snapshot should be imported, not left on disk")
	}
	restored, _, err := database.OpenStateStore(ctx, dst)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if _, err := restored.GetTenant(ctx, uid); err != nil {
		t.Fatalf("tenant restored? %v", err)
	}
}
