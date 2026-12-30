package keyvault

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

func newTestRepo(t *testing.T) (*DBRepository, *store.Store, *secrets.Service, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, err := secrets.LoadOrCreateKey(filepath.Join(dir, "k.key"))
	if err != nil {
		t.Fatal(err)
	}
	sec, err := secrets.NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	return NewDBRepository(st, sec), st, sec, dir
}

func createKeyVaultResource(t *testing.T, st *store.Store, tenantUID, vaultUID, vaultName string) {
	t.Helper()
	ctx := context.Background()
	if err := st.CreateTenant(ctx, domain.Tenant{UID: tenantUID, Name: "acme"}); err != nil {
		t.Fatal(err)
	}
	pu, _ := domain.NewUID()
	gu, _ := domain.NewUID()
	if err := st.CreateProject(ctx, domain.Project{UID: pu, TenantUID: tenantUID, Name: "prod"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"}); err != nil {
		t.Fatal(err)
	}
	res := domain.Resource{
		UID: vaultUID, ID: domain.CanonicalResourceID("acme", "prod", "data", "security", "keyvault", vaultName),
		Name: vaultName, Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: "acme", TenantUID: tenantUID, Project: "prod", ProjectUID: pu,
		ResourceGroup: "data", GroupUID: gu, Location: "local", Plan: "standard",
	}
	if err := st.CreateResource(ctx, res); err != nil {
		t.Fatal(err)
	}
}

func strptr(s string) *string { return &s }

func TestRepositorySecretVersionsAndReadback(t *testing.T) {
	repo, _, _, _ := newTestRepo(t)
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"

	v1 := "first-value"
	b1, err := repo.PutSecretVersion(ctx, tenant, vaultUID, vaultName, "https://vault.test/api/v1/keyvault/orders", "db-pass", SecretSetParameters{Value: strptr(v1), ContentType: "text/plain", Tags: map[string]string{"env": "prod"}})
	if err != nil {
		t.Fatalf("put v1: %v", err)
	}
	v2 := "second-value"
	b2, err := repo.PutSecretVersion(ctx, tenant, vaultUID, vaultName, "https://vault.test/api/v1/keyvault/orders", "db-pass", SecretSetParameters{Value: strptr(v2)})
	if err != nil {
		t.Fatalf("put v2: %v", err)
	}
	if b1.ID == b2.ID {
		t.Fatalf("expected distinct versions, got %q", b1.ID)
	}

	latest, err := repo.GetSecretVersion(ctx, tenant, vaultUID, vaultName, "https://vault.test/api/v1/keyvault/orders", "db-pass", "")
	if err != nil {
		t.Fatalf("get latest: %v", err)
	}
	if latest.Value != v2 {
		t.Fatalf("latest value=%q want %q", latest.Value, v2)
	}

	old, err := repo.GetSecretVersion(ctx, tenant, vaultUID, vaultName, "https://vault.test/api/v1/keyvault/orders", "db-pass", versionOf(b1.ID))
	if err != nil {
		t.Fatalf("get v1: %v", err)
	}
	if old.Value != v1 {
		t.Fatalf("old value=%q want %q", old.Value, v1)
	}
	if old.ContentType != "text/plain" || old.Tags["env"] != "prod" {
		t.Fatalf("metadata lost on v1: %+v", old)
	}

	items, err := repo.ListSecrets(ctx, tenant, vaultUID, vaultName, "https://vault.test/api/v1/keyvault/orders")
	if err != nil {
		t.Fatalf("list secrets: %v", err)
	}
	if len(items) != 1 || items[0].ID != latest.ID {
		t.Fatalf("list items=%v", items)
	}
	versions, err := repo.ListSecretVersions(ctx, tenant, vaultUID, vaultName, "https://vault.test/api/v1/keyvault/orders", "db-pass")
	if err != nil {
		t.Fatalf("list versions: %v", err)
	}
	if len(versions) != 2 {
		t.Fatalf("versions count=%d want 2", len(versions))
	}

	// The current-version ref remains authoritative for compatibility.
	plain, err := repo.sec.Reveal(ctx, tenant, currentRef(vaultUID, "db-pass"))
	if err != nil || string(plain) != v2 {
		t.Fatalf("current ref reveal=%q err=%v want %q", plain, err, v2)
	}
}

func versionOf(id string) string {
	idx := strings.LastIndex(id, "/")
	if idx < 0 {
		return ""
	}
	return id[idx+1:]
}

func TestRepositoryDeleteSecretVersion(t *testing.T) {
	repo, _, _, _ := newTestRepo(t)
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"

	if _, err := repo.PutSecretVersion(ctx, tenant, vaultUID, vaultName, "https://vault.test", "db-pass", SecretSetParameters{Value: strptr("gone")}); err != nil {
		t.Fatalf("put: %v", err)
	}
	if _, err := repo.DeleteSecretVersion(ctx, tenant, vaultUID, vaultName, "https://vault.test", "db-pass", ""); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := repo.GetSecretVersion(ctx, tenant, vaultUID, vaultName, "https://vault.test", "db-pass", ""); err == nil {
		t.Fatalf("secret still readable after delete")
	}
}

func TestRepositoryInstancesShareState(t *testing.T) {
	repo1, st, sec, _ := newTestRepo(t)
	repo2 := NewDBRepository(st, sec)
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"

	if _, err := repo1.PutSecretVersion(ctx, tenant, vaultUID, vaultName, "https://vault.test", "shared", SecretSetParameters{Value: strptr("seen-across-instances")}); err != nil {
		t.Fatalf("repo1 put: %v", err)
	}
	got, err := repo2.GetSecretVersion(ctx, tenant, vaultUID, vaultName, "https://vault.test", "shared", "")
	if err != nil {
		t.Fatalf("repo2 get: %v", err)
	}
	if got.Value != "seen-across-instances" {
		t.Fatalf("repo2 value=%q", got.Value)
	}
}

func TestMigrateKeyVaultSnapshotsImportsAndReportsConflicts(t *testing.T) {
	repo, st, sec, dir := newTestRepo(t)
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"
	createKeyVaultResource(t, st, tenant, vaultUID, vaultName)

	masterKey := make([]byte, 32)
	for i := range masterKey {
		masterKey[i] = byte(i + 1)
	}
	if err := os.MkdirAll(filepath.Join(dir, "keyvault"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keyvault.key"), masterKey, 0o600); err != nil {
		t.Fatal(err)
	}

	snapshot := SecretSnapshot{
		Version: 1,
		Secrets: []PersistedSecretVersion{
			{Name: "db-pass", Version: "snap-v1", Value: "snapshot-value", Enabled: true},
			{Name: "api-key", Version: "snap-v1", Value: "snapshot-key", Enabled: true},
		},
	}
	if err := SaveSecretSnapshot(SnapshotPath(dir, tenant, vaultName), masterKey, snapshot); err != nil {
		t.Fatal(err)
	}
	// Central ref conflicting on db-pass.
	if _, err := sec.Put(ctx, tenant, vaultUID, currentRef(vaultUID, "db-pass"), []byte("central-value")); err != nil {
		t.Fatal(err)
	}

	report, err := MigrateKeyVaultSnapshots(ctx, repo, dir)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if len(report.Conflicts) != 1 || report.Conflicts[0] != "db-pass" {
		t.Fatalf("conflicts=%v want [db-pass]", report.Conflicts)
	}
	raw, _ := json.Marshal(report)
	if strings.Contains(string(raw), "snapshot-value") || strings.Contains(string(raw), "central-value") {
		t.Fatalf("migration report leaked a secret value: %s", raw)
	}
	if report.SecretsImported != 1 {
		t.Fatalf("imported=%d want 1 (only api-key)", report.SecretsImported)
	}

	// The non-conflicting snapshot secret was imported.
	got, err := repo.GetSecretVersion(ctx, tenant, vaultUID, vaultName, "https://vault.test", "api-key", "")
	if err != nil || got.Value != "snapshot-key" {
		t.Fatalf("api-key after migrate=%+v err=%v", got, err)
	}
	// The conflicting secret was not overwritten/imported.
	if _, err := repo.GetSecretVersion(ctx, tenant, vaultUID, vaultName, "https://vault.test", "db-pass", ""); err == nil {
		t.Fatalf("conflicting secret was imported despite conflict")
	}
}

func TestMigrateKeyVaultSnapshotsIdempotent(t *testing.T) {
	repo, st, _, dir := newTestRepo(t)
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"
	createKeyVaultResource(t, st, tenant, vaultUID, vaultName)

	masterKey := make([]byte, 32)
	if err := os.MkdirAll(filepath.Join(dir, "keyvault"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keyvault.key"), masterKey, 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot := SecretSnapshot{
		Version: 1,
		Secrets: []PersistedSecretVersion{{Name: "db-pass", Version: "snap-v1", Value: "same-value", Enabled: true}},
	}
	if err := SaveSecretSnapshot(SnapshotPath(dir, tenant, vaultName), masterKey, snapshot); err != nil {
		t.Fatal(err)
	}

	first, err := MigrateKeyVaultSnapshots(ctx, repo, dir)
	if err != nil || first.SecretsImported != 1 {
		t.Fatalf("first migrate=%+v err=%v", first, err)
	}
	second, err := MigrateKeyVaultSnapshots(ctx, repo, dir)
	if err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if second.SecretsImported != 0 || len(second.Conflicts) != 0 {
		t.Fatalf("second migrate not idempotent: %+v", second)
	}
}

func TestImportCentralRefIdempotent(t *testing.T) {
	repo, _, sec, _ := newTestRepo(t)
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"
	if _, err := sec.Put(ctx, tenant, vaultUID, currentRef(vaultUID, "db-pass"), []byte("central-value")); err != nil {
		t.Fatal(err)
	}
	imported, err := repo.importCentralRef(ctx, tenant, vaultUID, "db-pass", "central-value")
	if err != nil || !imported {
		t.Fatalf("first import=%v err=%v", imported, err)
	}
	imported, err = repo.importCentralRef(ctx, tenant, vaultUID, "db-pass", "central-value")
	if err != nil || imported {
		t.Fatalf("second import=%v err=%v want skipped", imported, err)
	}
	versions, err := repo.ListSecretVersions(ctx, tenant, vaultUID, vaultName, "https://vault.test", "db-pass")
	if err != nil || len(versions) != 1 {
		t.Fatalf("versions=%d err=%v want 1 (no duplicate on re-import)", len(versions), err)
	}
}

func TestImportCentralRefConflictsOnDifferentExistingValue(t *testing.T) {
	repo, _, sec, _ := newTestRepo(t)
	ctx := context.Background()
	const tenant, vaultUID = "t1", "vault-1"
	if _, err := sec.Put(ctx, tenant, vaultUID, currentRef(vaultUID, "db-pass"), []byte("central-value")); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.importCentralRef(ctx, tenant, vaultUID, "db-pass", "central-value"); err != nil {
		t.Fatal(err)
	}
	// Re-import with a different value for the same name → conflict, no overwrite.
	if _, err := repo.importCentralRef(ctx, tenant, vaultUID, "db-pass", "different-value"); !errors.Is(err, errMigrationConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	got, err := repo.GetSecretVersion(ctx, tenant, vaultUID, "orders", "https://vault.test", "db-pass", "")
	if err != nil || got.Value != "central-value" {
		t.Fatalf("value overwritten on conflict: %+v err=%v", got, err)
	}
}

func setupSnapshotMigrationKey(t *testing.T, dir string) []byte {
	t.Helper()
	masterKey := make([]byte, 32)
	for i := range masterKey {
		masterKey[i] = byte(i + 1)
	}
	if err := os.MkdirAll(filepath.Join(dir, "keyvault"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keyvault.key"), masterKey, 0o600); err != nil {
		t.Fatal(err)
	}
	return masterKey
}

func TestMigrateSnapshotsNewestSnapshotDivergesFromCentral(t *testing.T) {
	repo, st, sec, dir := newTestRepo(t)
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"
	createKeyVaultResource(t, st, tenant, vaultUID, vaultName)
	masterKey := setupSnapshotMigrationKey(t, dir)

	// Oldest == central, but newest differs → must be reported as a conflict and
	// must not silently overwrite the central value.
	snapshot := SecretSnapshot{Version: 1, Secrets: []PersistedSecretVersion{
		{Name: "db-pass", Version: "v1", Value: "old-value", Enabled: true},
		{Name: "db-pass", Version: "v2", Value: "new-value", Enabled: true},
	}}
	if err := SaveSecretSnapshot(SnapshotPath(dir, tenant, vaultName), masterKey, snapshot); err != nil {
		t.Fatal(err)
	}
	if _, err := sec.Put(ctx, tenant, vaultUID, currentRef(vaultUID, "db-pass"), []byte("old-value")); err != nil {
		t.Fatal(err)
	}

	report, err := MigrateKeyVaultSnapshots(ctx, repo, dir)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if len(report.Conflicts) != 1 || report.Conflicts[0] != "db-pass" {
		t.Fatalf("conflicts=%v want [db-pass]", report.Conflicts)
	}
	if _, err := repo.GetSecretVersion(ctx, tenant, vaultUID, vaultName, "https://vault.test", "db-pass", ""); err == nil {
		t.Fatalf("divergent secret imported despite conflict")
	}
}

func TestMigrateSnapshotsNewestMatchesCentral(t *testing.T) {
	repo, st, sec, dir := newTestRepo(t)
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"
	createKeyVaultResource(t, st, tenant, vaultUID, vaultName)
	masterKey := setupSnapshotMigrationKey(t, dir)

	// Newest == central, oldest differs → no conflict; all versions imported.
	snapshot := SecretSnapshot{Version: 1, Secrets: []PersistedSecretVersion{
		{Name: "db-pass", Version: "v1", Value: "old-value", Enabled: true},
		{Name: "db-pass", Version: "v2", Value: "new-value", Enabled: true},
	}}
	if err := SaveSecretSnapshot(SnapshotPath(dir, tenant, vaultName), masterKey, snapshot); err != nil {
		t.Fatal(err)
	}
	if _, err := sec.Put(ctx, tenant, vaultUID, currentRef(vaultUID, "db-pass"), []byte("new-value")); err != nil {
		t.Fatal(err)
	}

	report, err := MigrateKeyVaultSnapshots(ctx, repo, dir)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if len(report.Conflicts) != 0 {
		t.Fatalf("spurious conflicts: %v", report.Conflicts)
	}
	if report.SecretsImported != 2 {
		t.Fatalf("imported=%d want 2", report.SecretsImported)
	}
	got, err := repo.GetSecretVersion(ctx, tenant, vaultUID, vaultName, "https://vault.test", "db-pass", "")
	if err != nil || got.Value != "new-value" {
		t.Fatalf("latest=%+v err=%v want new-value", got, err)
	}
}

func TestRepositoryUpdateSecretVersionIfMatchConflict(t *testing.T) {
	repo, _, _, _ := newTestRepo(t)
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"
	const base = "https://vault.test"
	b1, err := repo.PutSecretVersion(ctx, tenant, vaultUID, vaultName, base, "db-pass", SecretSetParameters{Value: strptr("v1")})
	if err != nil {
		t.Fatal(err)
	}
	b2, err := repo.PutSecretVersion(ctx, tenant, vaultUID, vaultName, base, "db-pass", SecretSetParameters{Value: strptr("v2")})
	if err != nil {
		t.Fatal(err)
	}
	v1 := versionOf(b1.ID)
	v2 := versionOf(b2.ID)

	if _, err := repo.UpdateSecretVersion(ctx, tenant, vaultUID, vaultName, base, "db-pass", v1, SecretUpdateParameters{IfMatch: v2}); err == nil {
		t.Fatal("stale If-Match accepted")
	} else {
		var ke *Error
		if !errors.As(err, &ke) || ke.Code != ErrorCodeConflict {
			t.Fatalf("stale If-Match err=%v want Conflict", err)
		}
	}
	if _, err := repo.UpdateSecretVersion(ctx, tenant, vaultUID, vaultName, base, "db-pass", v1, SecretUpdateParameters{IfMatch: v1, ContentType: strptr("text/plain")}); err != nil {
		t.Fatalf("correct If-Match: %v", err)
	}
}

func TestMigrateConflictPersistsAcrossRestarts(t *testing.T) {
	repo, st, sec, dir := newTestRepo(t)
	ctx := context.Background()
	const tenant, vaultUID, vaultName = "t1", "vault-1", "orders"
	createKeyVaultResource(t, st, tenant, vaultUID, vaultName)
	masterKey := setupSnapshotMigrationKey(t, dir)

	snapshot := SecretSnapshot{Version: 1, Secrets: []PersistedSecretVersion{
		{Name: "db-pass", Version: "v1", Value: "snapshot-value", Enabled: true},
	}}
	if err := SaveSecretSnapshot(SnapshotPath(dir, tenant, vaultName), masterKey, snapshot); err != nil {
		t.Fatal(err)
	}
	if _, err := sec.Put(ctx, tenant, vaultUID, currentRef(vaultUID, "db-pass"), []byte("central-value")); err != nil {
		t.Fatal(err)
	}
	snapPath := SnapshotPath(dir, tenant, vaultName)

	report1, err := MigrateKeyVaultSnapshots(ctx, repo, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(report1.Conflicts) != 1 || report1.Conflicts[0] != "db-pass" {
		t.Fatalf("first conflicts=%v want [db-pass]", report1.Conflicts)
	}
	// A conflicting snapshot must stay in place (not archived) and the key must
	// survive so the conflict can be re-reported and manually resolved.
	if _, err := os.Stat(snapPath); err != nil {
		t.Fatalf("conflicting snapshot archived: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "keyvault.key")); err != nil {
		t.Fatalf("keyvault.key retired despite conflict: %v", err)
	}

	report2, err := MigrateKeyVaultSnapshots(ctx, repo, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(report2.Conflicts) != 1 || report2.Conflicts[0] != "db-pass" {
		t.Fatalf("second conflicts=%v want [db-pass] (must re-report)", report2.Conflicts)
	}
	// The central value must never be silently imported or overwritten.
	if _, err := repo.GetSecretVersion(ctx, tenant, vaultUID, vaultName, "https://vault.test", "db-pass", ""); err == nil {
		t.Fatalf("central ref silently imported despite conflict")
	}
	plain, err := sec.Reveal(ctx, tenant, currentRef(vaultUID, "db-pass"))
	if err != nil || string(plain) != "central-value" {
		t.Fatalf("central ref changed: %q err=%v", plain, err)
	}
}
