package keyvault

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

func testLegacyMasterKey(seed byte) []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = seed + byte(i)
	}
	return key
}

func seedLegacyVaultSet(t *testing.T, st *store.Store, masterKey []byte, tenantUID, uid, name, actor string, entries map[string]string) {
	t.Helper()
	var key [32]byte
	copy(key[:], masterKey)
	chunk, err := deriveLegacySetKey(key, tenantUID, uid, 1)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := legacyKeyFingerprint(chunk)
	plain, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(chunk)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	ciphertext := gcm.Seal(nil, nonce, plain, legacySetAAD(tenantUID, uid, name, 1, fingerprint))
	now := time.Now().UTC()
	set := domain.VaultSet{
		UID: uid, TenantUID: tenantUID, Name: name, EntryCount: len(entries),
		KeyVersion: 1, KeyFingerprint: fingerprint, Version: 1,
		Ciphertext: ciphertext, Nonce: nonce, CreatedBy: actor, UpdatedBy: actor,
		CreatedAt: now, UpdatedAt: now,
	}
	version := domain.VaultSetVersion{
		UID: "ver-" + uid, SetUID: uid, TenantUID: tenantUID, Version: 1,
		Reason: "create", Name: name, KeyVersion: 1, KeyFingerprint: fingerprint,
		EntryCount: len(entries), Ciphertext: ciphertext, Nonce: nonce,
		CreatedBy: actor, CreatedAt: now,
	}
	if err := st.CreateVaultSet(context.Background(), set, version); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateVaultSetsToKeyVaultImportsIdempotently(t *testing.T) {
	repo, st, _, _ := newTestRepo(t)
	ctx := context.Background()
	master := testLegacyMasterKey(11)
	const (
		tenant = "t1"
		uid    = "legacy-set-1"
	)
	seedLegacyVaultSet(t, st, master, tenant, uid, "GitHub", "u1", map[string]string{
		"username": "alice",
		"password": "legacy-super-secret",
	})

	first, err := MigrateVaultSetsToKeyVault(ctx, repo, master)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if first.SetsMigrated != 1 || first.SecretsImported != 2 || len(first.Conflicts) != 0 {
		t.Fatalf("first report=%+v", first)
	}
	rawReport, _ := json.Marshal(first)
	if strings.Contains(string(rawReport), "legacy-super-secret") {
		t.Fatalf("migration report leaked value: %s", rawReport)
	}

	revealed, err := repo.RevealVaultSet(ctx, tenant, uid)
	if err != nil {
		t.Fatalf("reveal unified set: %v", err)
	}
	if revealed.Name != "GitHub" || revealed.EntryCount != 2 || revealed.Entries["username"] != "alice" || revealed.Entries["password"] != "legacy-super-secret" {
		t.Fatalf("revealed=%+v", revealed)
	}
	versions, err := repo.ListVaultSetVersions(ctx, tenant, uid)
	if err != nil || len(versions) != 1 || versions[0].Reason != "create" {
		t.Fatalf("versions=%+v err=%v", versions, err)
	}
	// Existing secret:// refs resolve through the unified facade.
	if plain, err := repo.RevealSecretRef(ctx, tenant, "secret://"+uid+"/password"); err != nil || string(plain) != "legacy-super-secret" {
		t.Fatalf("ref reveal=%q err=%v", plain, err)
	}
	// Metadata lists never contain secret values.
	items, err := repo.ListSecrets(ctx, tenant, uid, "GitHub", "https://vault.test")
	if err != nil || len(items) != 2 {
		t.Fatalf("list secrets=%+v err=%v", items, err)
	}
	rawItems, _ := json.Marshal(items)
	if strings.Contains(string(rawItems), "legacy-super-secret") || strings.Contains(string(rawItems), "alice") {
		t.Fatalf("metadata leaked value: %s", rawItems)
	}

	// A second migration is a no-op and never duplicates secret versions.
	beforeVersions, err := repo.ListSecretVersions(ctx, tenant, uid, "GitHub", "https://vault.test", "password")
	if err != nil || len(beforeVersions) != 1 {
		t.Fatalf("versions before=%d err=%v", len(beforeVersions), err)
	}
	second, err := MigrateVaultSetsToKeyVault(ctx, repo, master)
	if err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if second.SetsMigrated != 0 || second.SecretsImported != 0 || len(second.Conflicts) != 0 {
		t.Fatalf("second report=%+v", second)
	}
	afterVersions, err := repo.ListSecretVersions(ctx, tenant, uid, "GitHub", "https://vault.test", "password")
	if err != nil || len(afterVersions) != 1 {
		t.Fatalf("versions after=%d err=%v", len(afterVersions), err)
	}
}

func TestMigrateVaultSetsReportsConflictsWithoutOverwrite(t *testing.T) {
	repo, st, _, _ := newTestRepo(t)
	ctx := context.Background()
	master := testLegacyMasterKey(23)
	const (
		tenant = "t1"
		uid    = "legacy-conflict"
	)
	seedLegacyVaultSet(t, st, master, tenant, uid, "Duplicate", "u1", map[string]string{
		"password": "legacy-value",
		"username": "alice",
	})
	// Pre-existing unified value for the same vault/entry.
	if _, err := repo.putRawSecretVersion(ctx, tenant, uid, "password", "unified-authoritative-value", "", nil); err != nil {
		t.Fatal(err)
	}

	first, err := MigrateVaultSetsToKeyVault(ctx, repo, master)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if first.SetsMigrated != 1 || first.SecretsImported != 1 {
		t.Fatalf("first report=%+v want sets=1 imported=1", first)
	}
	if len(first.Conflicts) != 1 || first.Conflicts[0] != "set:"+uid+"/password" {
		t.Fatalf("conflicts=%v", first.Conflicts)
	}
	rawReport, _ := json.Marshal(first)
	if strings.Contains(string(rawReport), "legacy-value") || strings.Contains(string(rawReport), "unified-authoritative-value") {
		t.Fatalf("report leaked values: %s", rawReport)
	}
	// The existing unified value must not be overwritten.
	got, err := repo.RevealSecretRef(ctx, tenant, "secret://"+uid+"/password")
	if err != nil || string(got) != "unified-authoritative-value" {
		t.Fatalf("conflicting value changed: %q err=%v", got, err)
	}
	// The non-conflicting entry was imported.
	if _, err := repo.GetSecretVersion(ctx, tenant, uid, "Duplicate", "https://vault.test", "username", ""); err != nil {
		t.Fatalf("username not imported: %v", err)
	}

	// Conflicts are re-reported and still never overwrite.
	second, err := MigrateVaultSetsToKeyVault(ctx, repo, master)
	if err != nil {
		t.Fatal(err)
	}
	if second.SecretsImported != 0 || len(second.Conflicts) != 1 || second.Conflicts[0] != "set:"+uid+"/password" {
		t.Fatalf("second report=%+v", second)
	}
	got, err = repo.RevealSecretRef(ctx, tenant, "secret://"+uid+"/password")
	if err != nil || string(got) != "unified-authoritative-value" {
		t.Fatalf("conflicting value overwritten on rerun: %q err=%v", got, err)
	}
	persisted, err := repo.ListMigrationConflicts(ctx, tenant, "vault-set")
	if err != nil || len(persisted) != 1 || persisted[0].Identifier != "set:"+uid+"/password" {
		t.Fatalf("persisted conflicts=%+v err=%v", persisted, err)
	}
}

func TestMigrateSecretRefsToKeyVaultIdempotentAndConflicts(t *testing.T) {
	repo, _, sec, _ := newTestRepo(t)
	ctx := context.Background()

	// Raw provider-style secret row with no unified metadata yet.
	if _, err := sec.PutDirect(ctx, "t1", "res-app", "secret://res-app/password", []byte("raw-secret-v1")); err != nil {
		t.Fatal(err)
	}
	first, err := MigrateSecretRefsToKeyVault(ctx, repo)
	if err != nil {
		t.Fatalf("migrate refs: %v", err)
	}
	if first.SecretsImported != 1 || len(first.Conflicts) != 0 {
		t.Fatalf("first report=%+v", first)
	}
	rawReport, _ := json.Marshal(first)
	if strings.Contains(string(rawReport), "raw-secret-v1") {
		t.Fatalf("report leaked value: %s", rawReport)
	}
	if plain, err := repo.RevealSecretRef(ctx, "t1", "secret://res-app/password"); err != nil || string(plain) != "raw-secret-v1" {
		t.Fatalf("ref after migrate=%q err=%v", plain, err)
	}
	vaults, err := repo.ListVaults(ctx, "t1")
	if err != nil || len(vaults) != 1 || vaults[0].UID != internalVaultUID("t1", "res-app") ||
		vaults[0].Kind != VaultKindInternal || vaults[0].Namespace != "res-app" || vaults[0].Name != "internal:res-app" {
		t.Fatalf("vaults=%+v err=%v", vaults, err)
	}
	firstVersionCount := func() int {
		rows, _ := repo.st.ListKeyVaultSecretVersions(ctx, "t1", internalVaultUID("t1", "res-app"), "password")
		return len(rows)
	}
	if n := firstVersionCount(); n != 1 {
		t.Fatalf("versions=%d want 1", n)
	}
	second, err := MigrateSecretRefsToKeyVault(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	if second.SecretsImported != 0 || second.VaultsMigrated != 0 || len(second.Conflicts) != 0 {
		t.Fatalf("second report=%+v", second)
	}
	if n := firstVersionCount(); n != 1 {
		t.Fatalf("idempotent migrate duplicated versions: %d", n)
	}

	// Conflict: unified metadata has one value, the central current row has
	// another (simulating an out-of-band legacy write). Migration must report
	// the ref without overwriting either side.
	if _, err := repo.PutSecretRef(ctx, "t1", "", "secret://res-conflict/seed", []byte("seed")); err != nil {
		t.Fatal(err)
	}
	conflictUID := internalVaultUID("t1", "res-conflict")
	if _, err := repo.putRawSecretVersion(ctx, "t1", conflictUID, "password", "unified-value", "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.sec.RotateDirect(ctx, "t1", "secret://res-conflict/password", []byte("out-of-band-value")); err != nil {
		t.Fatal(err)
	}
	conflictReport, err := MigrateSecretRefsToKeyVault(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflictReport.Conflicts) != 1 || conflictReport.Conflicts[0] != "secret://res-conflict/password" {
		t.Fatalf("conflicts=%v", conflictReport.Conflicts)
	}
	rawConflictReport, _ := json.Marshal(conflictReport)
	if strings.Contains(string(rawConflictReport), "unified-value") || strings.Contains(string(rawConflictReport), "out-of-band-value") {
		t.Fatalf("conflict report leaked values: %s", rawConflictReport)
	}
	got, err := repo.GetSecretVersion(ctx, "t1", conflictUID, "internal:res-conflict", "https://vault.test", "password", "")
	if err != nil || got.Value != "unified-value" {
		t.Fatalf("unified metadata overwritten: %+v err=%v", got, err)
	}
	persistedConflicts, err := repo.ListMigrationConflicts(ctx, "t1", "secret-ref")
	if err != nil || len(persistedConflicts) == 0 || !strings.HasPrefix(persistedConflicts[len(persistedConflicts)-1].Identifier, "secret://res-conflict/") {
		t.Fatalf("persisted secret-ref conflicts=%+v err=%v", persistedConflicts, err)
	}
}

func TestLogicalBackupRoundTripPreservesUnifiedKeyVault(t *testing.T) {
	repo, st, _, dir := newTestRepo(t)
	ctx := context.Background()
	const tenant = "t1"
	created, err := repo.CreateVaultSet(ctx, tenant, "u1", "BackupVault", map[string]string{
		"password": "backup-secret-value",
		"username": "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	setUID := created.UID
	if _, err := repo.PutSecretVersion(ctx, tenant, "resource-vault", "orders", "https://vault.test", "db-pass", SecretSetParameters{Value: strptr("resource-secret-value")}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.PutSecretRef(ctx, tenant, "res-internal", "secret://res-internal/app-password", []byte("internal-secret-value")); err != nil {
		t.Fatal(err)
	}
	backup, err := st.ExportLogical(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rawBackup, _ := json.Marshal(backup)
	for _, marker := range []string{"backup-secret-value", "resource-secret-value", "internal-secret-value"} {
		if strings.Contains(string(rawBackup), marker) {
			t.Fatalf("logical backup leaked plaintext value %q", marker)
		}
	}

	// Restore into a fresh database using the same master key.
	keyBytes, err := os.ReadFile(filepath.Join(dir, "k.key"))
	if err != nil {
		t.Fatal(err)
	}
	dir2 := t.TempDir()
	st2, err := store.Open("file:" + filepath.Join(dir2, "restored.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st2.Close() })
	if err := st2.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st2.ImportLogical(ctx, backup); err != nil {
		t.Fatalf("import logical: %v", err)
	}
	sec2, err := secrets.NewService(st2, keyBytes)
	if err != nil {
		t.Fatal(err)
	}
	repo2 := NewDBRepository(st2, sec2)

	revealed, err := repo2.RevealVaultSet(ctx, tenant, setUID)
	if err != nil {
		t.Fatalf("reveal restored platform vault: %v", err)
	}
	if revealed.Name != "BackupVault" || revealed.Entries["password"] != "backup-secret-value" || revealed.Entries["username"] != "alice" {
		t.Fatalf("restored platform vault=%+v", revealed)
	}
	got, err := repo2.GetSecretVersion(ctx, tenant, "resource-vault", "orders", "https://vault.test", "db-pass", "")
	if err != nil || got.Value != "resource-secret-value" {
		t.Fatalf("restored resource secret=%+v err=%v", got, err)
	}
	internal, err := repo2.RevealSecretRef(ctx, tenant, "secret://res-internal/app-password")
	if err != nil || string(internal) != "internal-secret-value" {
		t.Fatalf("restored internal secret=%q err=%v", internal, err)
	}
	// The restored internal vault keeps its namespace binding, and refs keep
	// resolving after post-restore put/rotate operations.
	vaults, err := repo2.ListVaults(ctx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	foundInternal := false
	for _, v := range vaults {
		if v.Namespace == "res-internal" && v.UID == internalVaultUID(tenant, "res-internal") && v.Name == "internal:res-internal" {
			foundInternal = true
		}
	}
	if !foundInternal {
		t.Fatalf("restored internal vault lost namespace binding: %+v", vaults)
	}
	if _, err := repo2.PutSecretRef(ctx, tenant, "", "secret://res-internal/post-restore", []byte("new-after-restore")); err != nil {
		t.Fatalf("post-restore put: %v", err)
	}
	if _, err := repo2.RotateSecretRef(ctx, tenant, "secret://res-internal/app-password", []byte("internal-rotated")); err != nil {
		t.Fatalf("post-restore rotate: %v", err)
	}
	if got, err := repo2.RevealSecretRef(ctx, tenant, "secret://res-internal/app-password"); err != nil || string(got) != "internal-rotated" {
		t.Fatalf("post-restore rotated reveal=%q err=%v", got, err)
	}
	if got, err := repo2.RevealSecretRef(ctx, tenant, "secret://res-internal/post-restore"); err != nil || string(got) != "new-after-restore" {
		t.Fatalf("post-restore new reveal=%q err=%v", got, err)
	}
	if _, err := repo2.ListVaultSetVersions(ctx, tenant, setUID); err != nil && !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("restored vault history unavailable: %v", err)
	}
}

func TestMigrateSecretRefsRecordsResourceNameCollisionAndContinues(t *testing.T) {
	repo, st, sec, _ := newTestRepo(t)
	ctx := context.Background()
	const tenant = "t1"
	if err := st.CreateTenant(ctx, domain.Tenant{UID: tenant, Name: tenant}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateVaultSet(ctx, tenant, "actor", "CollideResource", map[string]string{}); err != nil {
		t.Fatal(err)
	}
	pu, _ := domain.NewUID()
	gu, _ := domain.NewUID()
	if err := st.CreateProject(ctx, domain.Project{UID: pu, TenantUID: tenant, Name: "prod"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"}); err != nil {
		t.Fatal(err)
	}
	res := domain.Resource{
		UID: "res-collide-migrate", ID: domain.CanonicalResourceID(tenant, "prod", "data", "security", "keyvault", "CollideResource"),
		Name: "CollideResource", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: tenant, TenantUID: tenant, Project: "prod", ProjectUID: pu,
		ResourceGroup: "data", GroupUID: gu, Location: "local", Plan: "standard",
	}
	if err := st.CreateResource(ctx, res); err != nil {
		t.Fatal(err)
	}
	// Another valid raw secret row proves migration continues after recording
	// the resource/vault name collision conflict.
	if _, err := sec.PutDirect(ctx, tenant, "other-resource", "secret://other-resource/token", []byte("other-value")); err != nil {
		t.Fatal(err)
	}
	report, err := MigrateSecretRefsToKeyVault(ctx, repo)
	if err != nil {
		t.Fatalf("migration aborted on resource collision: %v", err)
	}
	found := false
	for _, conflict := range report.Conflicts {
		if conflict == "resource:res-collide-migrate" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing collision conflict in report: %+v", report)
	}
	persisted, err := repo.ListMigrationConflicts(ctx, tenant, "secret-ref")
	if err != nil {
		t.Fatal(err)
	}
	foundPersisted := false
	for _, conflict := range persisted {
		if conflict.Identifier == "resource:res-collide-migrate" {
			foundPersisted = true
		}
	}
	if !foundPersisted {
		t.Fatalf("collision conflict not persisted: %+v", persisted)
	}
	if got, err := repo.RevealSecretRef(ctx, tenant, "secret://other-resource/token"); err != nil || string(got) != "other-value" {
		t.Fatalf("migration did not continue after conflict: %q err=%v", got, err)
	}
}
