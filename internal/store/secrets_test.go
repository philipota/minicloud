package store

import (
	"context"
	"path/filepath"
	"testing"
)

// TestSecretsKeyIDColumnAddedOnMigrate ensures a legacy "secrets" table (without
// key_id) gains the column on migration and keeps existing rows readable with an
// empty key id (the legacy, no-AAD format).
func TestSecretsKeyIDColumnAddedOnMigrate(t *testing.T) {
	ctx := context.Background()
	st, err := Open("file:" + filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := nowUTC().Format("2006-01-02 15:04:05.999999999-07:00")
	if _, err := st.sqlDB.ExecContext(ctx, "CREATE TABLE `secrets` (`id` integer PRIMARY KEY AUTOINCREMENT, `uid` varchar(64) NOT NULL UNIQUE, `tenant_uid` varchar(64) NOT NULL, `scope_uid` varchar(64) NOT NULL DEFAULT '', `ref` varchar(255) NOT NULL, `version` integer NOT NULL DEFAULT 1, `ciphertext` blob NOT NULL, `nonce` blob NOT NULL, `created_at` datetime NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.sqlDB.ExecContext(ctx, "CREATE UNIQUE INDEX `secret_tenant_uid_ref` ON `secrets` (`tenant_uid`, `ref`)"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.sqlDB.ExecContext(ctx, "INSERT INTO `secrets` (`uid`,`tenant_uid`,`scope_uid`,`ref`,`version`,`ciphertext`,`nonce`,`created_at`) VALUES ('u1','t1','orders','r1',1,X'00',X'00',?)", now); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate legacy secrets schema: %v", err)
	}
	got, err := st.GetSecretForTenant(ctx, "t1", "r1")
	if err != nil {
		t.Fatal(err)
	}
	if got.KeyID != "" {
		t.Fatalf("legacy key_id=%q want empty", got.KeyID)
	}
}
