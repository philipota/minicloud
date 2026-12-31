package keyvault

import (
	"context"
	"errors"
	"testing"

	"github.com/philipota/minicloud/internal/store"
)

func TestMigratedPlatformAzureMutationsSyncLegacyAndRestartMigration(t *testing.T) {
	repo, st, _, _ := newTestRepo(t)
	ctx := context.Background()
	master := testLegacyMasterKey(41)
	const (
		tenant = "t1"
		uid    = "legacy-azure-mut"
	)
	seedLegacyVaultSet(t, st, master, tenant, uid, "LegacyAzure", "u1", map[string]string{
		"shared-services/meet/meetings/m1/metadata": "v1",
		"other": "keep",
	})
	if _, err := MigrateVaultSetsToKeyVault(ctx, repo, master); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	// Azure data-plane PUT (new secret version) bumps vault version and syncs
	// the migrated legacy vault_sets row.
	v2 := "v2"
	if _, err := repo.PutSecretVersion(ctx, tenant, uid, "LegacyAzure", "https://vault.test", "shared-services/meet/meetings/m1/metadata", SecretSetParameters{Value: &v2}); err != nil {
		t.Fatalf("azure put: %v", err)
	}
	set, err := repo.GetVaultSet(ctx, tenant, uid)
	if err != nil || set.Version != 2 || set.EntryCount != 2 {
		t.Fatalf("platform vault after azure put=%+v err=%v", set, err)
	}
	legacy, err := st.GetVaultSet(ctx, tenant, uid)
	if err != nil {
		t.Fatalf("legacy row missing after azure put: %v", err)
	}
	if legacy.Version != 2 || legacy.EntryCount != 2 || legacy.KeyFingerprint != set.KeyFingerprint {
		t.Fatalf("legacy row stale after azure put: legacy=%+v unified=%+v", legacy, set)
	}
	entries, err := decryptLegacyVaultSet(master, legacy)
	if err != nil || entries["shared-services/meet/meetings/m1/metadata"] != v2 || entries["other"] != "keep" {
		t.Fatalf("legacy decrypt after azure put=%v err=%v", entries, err)
	}

	// Azure DELETE keeps legacy copy/current version in sync too.
	if _, err := repo.DeleteSecretVersion(ctx, tenant, uid, "LegacyAzure", "https://vault.test", "other", ""); err != nil {
		t.Fatalf("azure delete: %v", err)
	}
	set, err = repo.GetVaultSet(ctx, tenant, uid)
	if err != nil || set.Version != 3 || set.EntryCount != 1 {
		t.Fatalf("platform vault after azure delete=%+v err=%v", set, err)
	}
	legacy, err = st.GetVaultSet(ctx, tenant, uid)
	if err != nil || legacy.Version != 3 || legacy.EntryCount != 1 {
		t.Fatalf("legacy row stale after azure delete=%+v err=%v", legacy, err)
	}
	entries, err = decryptLegacyVaultSet(master, legacy)
	if err != nil || len(entries) != 1 || entries["shared-services/meet/meetings/m1/metadata"] != v2 {
		t.Fatalf("legacy decrypt after azure delete=%v err=%v", entries, err)
	}

	// Restart migration re-runs over the synced legacy row: no conflict and no
	// rollback.
	report, err := MigrateVaultSetsToKeyVault(ctx, repo, master)
	if err != nil {
		t.Fatalf("restart migration: %v", err)
	}
	if len(report.Conflicts) != 0 || report.SetsMigrated != 0 || report.SecretsImported != 0 {
		t.Fatalf("restart migration report=%+v", report)
	}
	revealed, err := repo.RevealVaultSet(ctx, tenant, uid)
	if err != nil || revealed.Version != 3 || revealed.Entries["shared-services/meet/meetings/m1/metadata"] != v2 || revealed.Entries["other"] != "" {
		t.Fatalf("reveal after restart migration=%+v err=%v", revealed, err)
	}
	if history, err := repo.ListVaultSetVersions(ctx, tenant, uid); err != nil || len(history) < 3 {
		t.Fatalf("platform history=%d err=%v", len(history), err)
	}

	// A newly created platform vault (no legacy row) follows the same version
	// bump/history behavior without creating a legacy backup row.
	created, err := repo.CreateVaultSet(ctx, tenant, "u1", "NewPlatform", map[string]string{"password": "p1"})
	if err != nil {
		t.Fatal(err)
	}
	v3 := "p2"
	if _, err := repo.PutSecretVersion(ctx, tenant, created.UID, created.Name, "https://vault.test", "password", SecretSetParameters{Value: &v3}); err != nil {
		t.Fatalf("azure put on created platform: %v", err)
	}
	updated, err := repo.GetVaultSet(ctx, tenant, created.UID)
	if err != nil || updated.Version != 2 || updated.EntryCount != 1 {
		t.Fatalf("created platform after azure put=%+v err=%v", updated, err)
	}
	if _, err := st.GetVaultSet(ctx, tenant, created.UID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("created platform unexpectedly grew legacy row: %v", err)
	}
	if _, err := repo.DeleteSecretVersion(ctx, tenant, created.UID, created.Name, "https://vault.test", "password", ""); err != nil {
		t.Fatalf("azure delete on created platform: %v", err)
	}
	updated, err = repo.GetVaultSet(ctx, tenant, created.UID)
	if err != nil || updated.Version != 3 || updated.EntryCount != 0 {
		t.Fatalf("created platform after azure delete=%+v err=%v", updated, err)
	}
}
