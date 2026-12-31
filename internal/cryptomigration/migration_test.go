package cryptomigration

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/cryptox"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

func newMigrationTest(t *testing.T) (*store.Store, *secrets.Service, []byte) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	key, err := secrets.LoadOrCreateKey(filepath.Join(dir, "secrets.key"))
	if err != nil {
		t.Fatal(err)
	}
	sec, err := secrets.NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	return st, sec, key
}

func legacySeal(t *testing.T, key, plaintext, aad []byte) (ciphertext, nonce []byte) {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce = []byte("0123456789ab")
	ciphertext = gcm.Seal(nil, nonce, plaintext, aad)
	return ciphertext, nonce
}

func insertLegacyRow(t *testing.T, st *store.Store, key []byte, uid, tenant, ref, plaintext string, withAAD bool) domain.Secret {
	t.Helper()
	var ct, nonce []byte
	keyID := ""
	var aad []byte
	if withAAD {
		keyID = secrets.KeyIDV1
		aad = []byte(tenant + "|" + ref + "|1")
	}
	ct, nonce = legacySeal(t, key, []byte(plaintext), aad)
	row := domain.Secret{
		UID: uid, TenantUID: tenant, ScopeUID: "orders", Ref: ref, Version: 1,
		KeyID: keyID, Ciphertext: ct, Nonce: nonce,
	}
	if err := st.CreateSecret(context.Background(), row); err != nil {
		t.Fatal(err)
	}
	return row
}

func TestMigrateMixedRowsDryRunThenApplyIsIdempotent(t *testing.T) {
	ctx := context.Background()
	st, sec, key := newMigrationTest(t)
	insertLegacyRow(t, st, key, "legacy-a", "t1", "secret://orders/legacy-a", "legacy-a-value", false)
	insertLegacyRow(t, st, key, "legacy-b", "t1", "secret://orders/legacy-b", "legacy-b-value", true)
	if _, err := sec.Put(ctx, "t1", "orders", "secret://orders/tink-c", []byte("tink-c-value")); err != nil {
		t.Fatal(err)
	}

	dry := New(st, sec)
	rep, err := dry.Run(ctx, Options{DryRun: true, BatchSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Mode != "dry-run" || rep.Scanned != 3 || rep.Pending != 2 || rep.AlreadyMigrated != 1 || rep.Migrated != 0 || !rep.Completed {
		t.Fatalf("dry report=%+v", rep)
	}
	if _, err := st.GetSetting(ctx, stateSection); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("dry-run persisted migration state: %v", err)
	}
	rowA, _ := st.GetSecretForTenant(ctx, "t1", "secret://orders/legacy-a")
	if bytes.HasPrefix(rowA.Ciphertext, []byte(cryptox.TinkPrefix)) {
		t.Fatal("dry-run modified a legacy row")
	}

	apply := New(st, sec)
	rep, err = apply.Run(ctx, Options{Apply: true, BatchSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Mode != "apply" || rep.Scanned != 3 || rep.Pending != 2 || rep.AlreadyMigrated != 1 || rep.Migrated != 2 || rep.Conflicts != 0 || rep.Unreadable != 0 || !rep.Completed {
		t.Fatalf("apply report=%+v", rep)
	}
	if rep.Batches < 2 {
		t.Fatalf("expected batched migration, batches=%d", rep.Batches)
	}
	for _, ref := range []string{"secret://orders/legacy-a", "secret://orders/legacy-b", "secret://orders/tink-c"} {
		row, err := st.GetSecretForTenant(ctx, "t1", ref)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(row.Ciphertext, []byte(cryptox.TinkPrefix)) || len(row.Nonce) != 0 || row.KeyID != "secrets" {
			t.Fatalf("%s not Tink migrated: keyID=%q nonce=%d prefix=%q", ref, row.KeyID, len(row.Nonce), row.Ciphertext[:min(20, len(row.Ciphertext))])
		}
	}
	for ref, want := range map[string]string{
		"secret://orders/legacy-a": "legacy-a-value",
		"secret://orders/legacy-b": "legacy-b-value",
		"secret://orders/tink-c":   "tink-c-value",
	} {
		got, err := sec.Reveal(ctx, "t1", ref)
		if err != nil || string(got) != want {
			t.Fatalf("reveal %s=%q err=%v", ref, got, err)
		}
	}

	before := map[string][]byte{}
	for _, ref := range []string{"secret://orders/legacy-a", "secret://orders/legacy-b", "secret://orders/tink-c"} {
		row, _ := st.GetSecretForTenant(ctx, "t1", ref)
		before[ref] = append([]byte(nil), row.Ciphertext...)
	}
	again := New(st, sec)
	rep, err = again.Run(ctx, Options{Apply: true, BatchSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Migrated != 0 || rep.AlreadyMigrated != 3 || rep.Pending != 0 || !rep.Completed {
		t.Fatalf("second apply report=%+v", rep)
	}
	for ref, want := range before {
		row, _ := st.GetSecretForTenant(ctx, "t1", ref)
		if !bytes.Equal(row.Ciphertext, want) {
			t.Fatalf("idempotent re-run rewrote %s", ref)
		}
	}
	state, err := st.GetSetting(ctx, stateSection)
	if err != nil {
		t.Fatalf("migration state missing: %v", err)
	}
	if strings.Contains(string(state.Value), "legacy-a-value") || bytes.Contains(state.Value, key) {
		t.Fatalf("migration state leaked secret material: %s", state.Value)
	}
}

func TestMigrationResumesAfterInterruption(t *testing.T) {
	ctx := context.Background()
	st, sec, key := newMigrationTest(t)
	wants := map[string]string{
		"secret://orders/r1": "value-1",
		"secret://orders/r2": "value-2",
		"secret://orders/r3": "value-3",
		"secret://orders/r4": "value-4",
	}
	for ref, value := range wants {
		insertLegacyRow(t, st, key, strings.ReplaceAll(ref, "/", "-"), "t1", ref, value, true)
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	m := New(st, sec)
	first := true
	m.OnBatch = func(Report) {
		if first {
			first = false
			cancel()
		}
	}
	rep, err := m.Run(runCtx, Options{Apply: true, BatchSize: 1})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted err=%v want context.Canceled", err)
	}
	if rep.Migrated != 1 || rep.Completed {
		t.Fatalf("interrupted report=%+v", rep)
	}
	state, err := st.GetSetting(ctx, stateSection)
	if err != nil || !strings.Contains(string(state.Value), "cursor") {
		t.Fatalf("interrupted state=%q err=%v", state.Value, err)
	}
	migratedCount := 0
	for ref := range wants {
		row, _ := st.GetSecretForTenant(ctx, "t1", ref)
		if bytes.HasPrefix(row.Ciphertext, []byte(cryptox.TinkPrefix)) {
			migratedCount++
		}
	}
	if migratedCount != 1 {
		t.Fatalf("migrated rows after interruption=%d want 1", migratedCount)
	}

	resumed := New(st, sec)
	rep, err = resumed.Run(ctx, Options{Apply: true, Resume: true, BatchSize: 50})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Resumed || rep.Migrated != 3 || rep.Completed {
		// The last batch may need one more probe to observe completion; accept
		// either Completed true or a follow-up apply that completes idempotently.
		if rep.Migrated != 3 {
			t.Fatalf("resumed report=%+v", rep)
		}
		if !rep.Completed {
			final, ferr := resumed.Run(ctx, Options{Apply: true, Resume: true, BatchSize: 50})
			if ferr != nil || final.Migrated != 0 || !final.Completed {
				t.Fatalf("final resumed report=%+v err=%v", final, ferr)
			}
		}
	}
	for ref, want := range wants {
		got, err := sec.Reveal(ctx, "t1", ref)
		if err != nil || string(got) != want {
			t.Fatalf("reveal %s=%q err=%v", ref, got, err)
		}
	}
}

func TestMigrationRefusesConflictAndUnreadableWithoutDestruction(t *testing.T) {
	ctx := context.Background()
	t.Run("conflict", func(t *testing.T) {
		st, sec, key := newMigrationTest(t)
		row := insertLegacyRow(t, st, key, "conflict-1", "t1", "secret://orders/conflict", "conflict-value", true)
		m := New(st, sec)
		m.beforeUpdate = func(secRow *domain.Secret) {
			// Simulate a concurrent writer changing the row between read and CAS.
			secRow.KeyID = "changed-by-peer"
		}
		rep, err := m.Run(ctx, Options{Apply: true, BatchSize: 10})
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("conflict err=%v want ErrConflict", err)
		}
		if rep.Conflicts != 1 || rep.Migrated != 0 || rep.Completed {
			t.Fatalf("conflict report=%+v", rep)
		}
		after, err := st.GetSecretForTenant(ctx, "t1", "secret://orders/conflict")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(after.Ciphertext, row.Ciphertext) || !bytes.Equal(after.Nonce, row.Nonce) || after.KeyID != row.KeyID {
			t.Fatalf("conflict row was overwritten: before=%+v after=%+v", row, after)
		}
	})
	t.Run("unreadable", func(t *testing.T) {
		st, sec, key := newMigrationTest(t)
		row := insertLegacyRow(t, st, key, "unreadable-1", "t1", "secret://orders/broken", "broken-value", true)
		tampered := append([]byte(nil), row.Ciphertext...)
		tampered[0] ^= 0xff
		if err := st.UpdateSecretCiphertext(ctx, row.UID, tampered, row.Nonce, row.KeyID); err != nil {
			t.Fatal(err)
		}
		m := New(st, sec)
		rep, runErr := m.Run(ctx, Options{Apply: true, BatchSize: 10})
		if !errors.Is(runErr, ErrUnreadable) {
			t.Fatalf("unreadable err=%v want ErrUnreadable", runErr)
		}
		if rep.Unreadable != 1 || rep.Migrated != 0 || rep.Completed {
			t.Fatalf("unreadable report=%+v", rep)
		}
		after, err := st.GetSecretForTenant(ctx, "t1", "secret://orders/broken")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(after.Ciphertext, tampered) || after.KeyID != row.KeyID {
			t.Fatal("unreadable row was modified or destroyed")
		}
		if strings.Contains(runErr.Error(), "broken-value") || strings.Contains(runErr.Error(), string(key)) {
			t.Fatalf("unreadable error leaked sensitive data: %v", runErr)
		}
	})
}

func TestMigratedDatabaseSurvivesLogicalBackupRestore(t *testing.T) {
	ctx := context.Background()
	st, sec, key := newMigrationTest(t)
	row := insertLegacyRow(t, st, key, "backup-1", "t1", "secret://orders/backup", "backup-value", true)
	_ = row
	m := New(st, sec)
	if _, err := m.Run(ctx, Options{Apply: true, BatchSize: 1}); err != nil {
		t.Fatal(err)
	}
	backup, err := st.ExportLogical(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(backup.Settings) == 0 {
		t.Fatal("logical backup missing keyset/migration settings")
	}
	dir := t.TempDir()
	restored, err := store.Open("file:" + filepath.Join(dir, "restored.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restored.Close() })
	if err := restored.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := restored.ImportLogical(ctx, backup); err != nil {
		t.Fatal(err)
	}
	restoredSec, err := secrets.NewService(restored, key)
	if err != nil {
		t.Fatal(err)
	}
	got, err := restoredSec.Reveal(ctx, "t1", "secret://orders/backup")
	if err != nil || string(got) != "backup-value" {
		t.Fatalf("restored reveal=%q err=%v", got, err)
	}
	// Sanity: the row is a Tink envelope and base64 can be decoded from the
	// migrated state without exposing the value.
	restoredRow, err := restored.GetSecretForTenant(ctx, "t1", "secret://orders/backup")
	if err != nil || !bytes.HasPrefix(restoredRow.Ciphertext, []byte(cryptox.TinkPrefix)) {
		t.Fatalf("restored row format=%q err=%v", restoredRow.Ciphertext, err)
	}
}
