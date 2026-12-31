package vault

import (
	"context"
	"database/sql"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"errors"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/store/ent"
	entsecret "github.com/philipota/minicloud/internal/store/ent/secret"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestService(t *testing.T) (*Service, *store.Store) {
	t.Helper()
	testDSN = "file:" + filepath.Join(t.TempDir(), "state.db")
	st, err := store.Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, uid := range []string{"tenant-1", "tenant-2"} {
		if err := st.CreateTenant(context.Background(), domain.Tenant{UID: uid, Name: uid}); err != nil {
			t.Fatal(err)
		}
	}
	master := make([]byte, 32)
	for i := range master {
		master[i] = byte(i + 1)
	}
	svc, err := NewService(st, master)
	if err != nil {
		t.Fatal(err)
	}
	return svc, st
}

func TestVaultSetCRUDRevealHistoryAndRotation(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t)
	created, err := svc.Create(ctx, "tenant-1", "user-1", "GitHub", map[string]string{
		"username": "alice",
		"password": "s3cret-value",
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.UID == "" || created.Name != "GitHub" || created.EntryCount != 2 || created.KeyVersion != 1 || created.Version != 1 || created.KeyFingerprint == "" {
		t.Fatalf("created=%+v", created)
	}
	list, err := svc.List(ctx, "tenant-1")
	if err != nil || len(list) != 1 || list[0].UID != created.UID {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	revealed, err := svc.Reveal(ctx, "tenant-1", created.UID)
	if err != nil {
		t.Fatal(err)
	}
	if revealed.Entries["username"] != "alice" || revealed.Entries["password"] != "s3cret-value" {
		t.Fatalf("entries=%v", revealed.Entries)
	}
	if strings.Contains(strings.Join([]string{created.UID, created.Name, created.KeyFingerprint}, " "), "s3cret-value") {
		t.Fatal("secret leaked in metadata")
	}

	updated, err := svc.Update(ctx, "tenant-1", "user-2", created.UID, "GitHub Pro", map[string]string{"password": "rotated-value"}, created.Version)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "GitHub Pro" || updated.Version != 2 || updated.EntryCount != 1 || updated.UpdatedBy != "user-2" || updated.KeyVersion != 1 {
		t.Fatalf("updated=%+v", updated)
	}
	revealed, err = svc.Reveal(ctx, "tenant-1", created.UID)
	if err != nil || revealed.Entries["password"] != "rotated-value" || revealed.Entries["username"] != "" {
		t.Fatalf("revealed=%+v err=%v", revealed, err)
	}

	renamed, err := svc.Update(ctx, "tenant-1", "user-2", created.UID, "GitHub Enterprise", nil, updated.Version)
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Name != "GitHub Enterprise" || renamed.Version != 3 || renamed.EntryCount != 1 {
		t.Fatalf("renamed=%+v", renamed)
	}
	if _, err := svc.Update(ctx, "tenant-1", "user-2", created.UID, "Stale", nil, 1); err == nil {
		t.Fatal("stale update accepted")
	}

	rotated, err := svc.Rotate(ctx, "tenant-1", "user-3", created.UID, renamed.Version)
	if err != nil {
		t.Fatal(err)
	}
	if rotated.Version != 4 || rotated.KeyVersion != 2 || rotated.KeyFingerprint == renamed.KeyFingerprint {
		t.Fatalf("rotated=%+v renamedKey=%+v", rotated, renamed.KeyFingerprint)
	}
	revealed, err = svc.Reveal(ctx, "tenant-1", created.UID)
	if err != nil || revealed.Entries["password"] != "rotated-value" || revealed.KeyVersion != 2 {
		t.Fatalf("revealed after rotate=%+v err=%v", revealed, err)
	}
	versions, err := svc.ListVersions(ctx, "tenant-1", created.UID)
	if err != nil || len(versions) != 4 {
		t.Fatalf("versions=%+v err=%v", versions, err)
	}
	if versions[0].Reason != "rotate" || versions[0].Version != 4 || versions[0].KeyVersion != 2 {
		t.Fatalf("latest version=%+v", versions[0])
	}
	if versions[3].Reason != "create" || versions[3].Version != 1 {
		t.Fatalf("oldest version=%+v", versions[3])
	}

	if err := svc.Delete(ctx, "tenant-1", created.UID, rotated.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, "tenant-1", created.UID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get after delete err=%v", err)
	}
	if _, err := svc.Reveal(ctx, "tenant-1", created.UID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("reveal after delete err=%v", err)
	}
}

func TestVaultAADBindingTenantIsolationAndValidation(t *testing.T) {
	ctx := context.Background()
	svc, st := newTestService(t)
	a, err := svc.Create(ctx, "tenant-1", "u1", "Same", map[string]string{"k": "v"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, "tenant-1", "u1", "Same", map[string]string{"k": "v2"}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate vault name should be rejected: err=%v", err)
	}
	b, err := svc.Create(ctx, "tenant-1", "u1", "Other", map[string]string{"k": "v2"})
	if err != nil || b.UID == a.UID {
		t.Fatalf("second distinct vault should succeed: b=%+v err=%v", b, err)
	}
	if _, err := svc.Create(ctx, "tenant-1", "u1", "internal:reserved", map[string]string{"k": "v"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("reserved internal vault name accepted: err=%v", err)
	}
	if _, err := svc.Reveal(ctx, "tenant-2", a.UID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross tenant reveal err=%v", err)
	}
	for _, tc := range []struct {
		name    string
		entries map[string]string
	}{
		{"", map[string]string{"k": "v"}},
		{"ok", map[string]string{"": "v"}},
		{"ok2", map[string]string{"k\n": "v"}},
	} {
		if _, err := svc.Create(ctx, "tenant-1", "u1", tc.name, tc.entries); err == nil {
			t.Fatalf("invalid create accepted: name=%q entries=%v", tc.name, tc.entries)
		}
	}

	// Direct tampering with the encrypted value must make AEAD authentication fail.
	raw, err := sql.Open("sqlite", testDSN)
	if err != nil {
		t.Fatal(err)
	}
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.SQLite, raw)))
	rows, err := client.Secret.Query().Where(entsecret.RefHasPrefix("secret://" + a.UID + "/")).All(ctx)
	if err != nil || len(rows) == 0 {
		_ = client.Close()
		t.Fatalf("missing encrypted secret values: rows=%d err=%v", len(rows), err)
	}
	for _, row := range rows {
		tampered := append([]byte(nil), row.Ciphertext...)
		if len(tampered) == 0 {
			_ = client.Close()
			t.Fatal("missing encrypted secret value")
		}
		tampered[0] ^= 0xff
		if _, err := client.Secret.UpdateOneID(row.ID).SetCiphertext(tampered).Save(ctx); err != nil {
			_ = client.Close()
			t.Fatal(err)
		}
	}
	_ = client.Close()
	if _, err := svc.Reveal(ctx, "tenant-1", a.UID); err == nil {
		t.Fatal("AAD tamper was not detected")
	}

	// A different master key cannot decrypt existing data.
	other := make([]byte, 32)
	otherSvc, err := NewService(st, other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := otherSvc.Reveal(ctx, "tenant-1", b.UID); err == nil {
		t.Fatal("wrong master key decrypted vault")
	}
}

var testDSN string

func TestVaultSetDualWritesMigratedLegacyRow(t *testing.T) {
	ctx := context.Background()
	svc, st := newTestService(t)
	const (
		tenant = "tenant-1"
		uid    = "legacy-dual"
	)
	now := time.Now().UTC()
	entries := map[string]string{"username": "alice", "password": "legacy-v1"}
	ct, nonce, fp, err := svc.sealEntries(tenant, uid, "Legacy", 1, entries)
	if err != nil {
		t.Fatal(err)
	}
	set := domain.VaultSet{
		UID: uid, TenantUID: tenant, Name: "Legacy", EntryCount: 2,
		KeyVersion: 1, KeyFingerprint: fp, Version: 1, Ciphertext: ct, Nonce: nonce,
		CreatedBy: "u0", UpdatedBy: "u0", CreatedAt: now, UpdatedAt: now,
	}
	version := domain.VaultSetVersion{
		UID: "legacy-dual-v1", SetUID: uid, TenantUID: tenant, Version: 1, Reason: "create",
		Name: "Legacy", KeyVersion: 1, KeyFingerprint: fp, EntryCount: 2,
		Ciphertext: ct, Nonce: nonce, CreatedBy: "u0", CreatedAt: now,
	}
	if err := st.CreateVaultSet(ctx, set, version); err != nil {
		t.Fatal(err)
	}
	if err := svc.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	updated, err := svc.Update(ctx, tenant, "u2", uid, "Legacy Renamed", map[string]string{"password": "new-v2"}, 1)
	if err != nil || updated.Version != 2 || updated.KeyVersion != 1 {
		t.Fatalf("update=%+v err=%v", updated, err)
	}
	legacy, err := st.GetVaultSet(ctx, tenant, uid)
	if err != nil {
		t.Fatalf("legacy row missing after update: %v", err)
	}
	if legacy.Version != 2 || legacy.Name != "Legacy Renamed" || legacy.EntryCount != 1 || legacy.KeyVersion != 1 {
		t.Fatalf("legacy row stale after update: %+v", legacy)
	}
	legacyEntries, err := svc.openEntries(legacy)
	if err != nil || legacyEntries["password"] != "new-v2" || len(legacyEntries) != 1 {
		t.Fatalf("legacy decrypt after update=%v err=%v", legacyEntries, err)
	}

	rotated, err := svc.Rotate(ctx, tenant, "u3", uid, 2)
	if err != nil || rotated.Version != 3 || rotated.KeyVersion != 2 {
		t.Fatalf("rotate=%+v err=%v", rotated, err)
	}
	legacy, err = st.GetVaultSet(ctx, tenant, uid)
	if err != nil {
		t.Fatalf("legacy row missing after rotate: %v", err)
	}
	if legacy.Version != 3 || legacy.KeyVersion != 2 || legacy.KeyFingerprint != rotated.KeyFingerprint {
		t.Fatalf("legacy row stale after rotate: legacy=%+v unified=%+v", legacy, rotated)
	}
	legacyEntries, err = svc.openEntries(legacy)
	if err != nil || legacyEntries["password"] != "new-v2" {
		t.Fatalf("legacy decrypt after rotate=%v err=%v", legacyEntries, err)
	}
	revealed, err := svc.Reveal(ctx, tenant, uid)
	if err != nil || revealed.Entries["password"] != "new-v2" || revealed.KeyFingerprint != legacy.KeyFingerprint {
		t.Fatalf("unified reveal after rotate=%+v err=%v", revealed, err)
	}

	// Re-running migration after unified updates must not re-report conflicts or
	// roll back the dual-written state.
	if err := svc.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if rep := svc.MigrationReport(); len(rep.Conflicts) != 0 {
		t.Fatalf("unexpected conflicts after update migration: %+v", rep)
	}
	if err := svc.Delete(ctx, tenant, uid, rotated.Version); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := st.GetVaultSet(ctx, tenant, uid); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("legacy row still present after delete: %v", err)
	}
}

func TestVaultSetUndecryptableConflictIsListedAndRevealFailsClosed(t *testing.T) {
	ctx := context.Background()
	svc, st := newTestService(t)
	const (
		tenant = "tenant-1"
		uid    = "legacy-bad"
	)
	now := time.Now().UTC()
	ct, nonce, fp, err := svc.sealEntries(tenant, uid, "Legacy Bad", 1, map[string]string{"password": "hidden-value"})
	if err != nil {
		t.Fatal(err)
	}
	ct[0] ^= 0xff
	set := domain.VaultSet{
		UID: uid, TenantUID: tenant, Name: "Legacy Bad", EntryCount: 1,
		KeyVersion: 1, KeyFingerprint: fp, Version: 1, Ciphertext: ct, Nonce: nonce,
		CreatedBy: "u0", UpdatedBy: "u0", CreatedAt: now, UpdatedAt: now,
	}
	version := domain.VaultSetVersion{
		UID: "legacy-bad-v1", SetUID: uid, TenantUID: tenant, Version: 1, Reason: "create",
		Name: "Legacy Bad", KeyVersion: 1, KeyFingerprint: fp, EntryCount: 1,
		Ciphertext: ct, Nonce: nonce, CreatedBy: "u0", CreatedAt: now,
	}
	if err := st.CreateVaultSet(ctx, set, version); err != nil {
		t.Fatal(err)
	}
	if err := svc.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	rep := svc.MigrationReport()
	if len(rep.Conflicts) != 1 || rep.Conflicts[0] != "set:"+uid {
		t.Fatalf("report=%+v", rep)
	}
	list, err := svc.List(ctx, tenant)
	if err != nil || len(list) != 1 || list[0].UID != uid || list[0].Name != "Legacy Bad" {
		t.Fatalf("conflicting set hidden from alias list: %+v err=%v", list, err)
	}
	if got, err := svc.Get(ctx, tenant, uid); err != nil || got.UID != uid {
		t.Fatalf("conflicting set hidden from alias get: %+v err=%v", got, err)
	}
	if _, err := svc.Reveal(ctx, tenant, uid); !errors.Is(err, ErrAuthentication) {
		t.Fatalf("undecryptable reveal err=%v want ErrAuthentication", err)
	}
	conflicts, err := svc.repo.ListMigrationConflicts(ctx, tenant, "vault-set")
	if err != nil || len(conflicts) != 1 || conflicts[0].Identifier != "set:"+uid {
		t.Fatalf("persisted conflicts=%+v err=%v", conflicts, err)
	}
}
