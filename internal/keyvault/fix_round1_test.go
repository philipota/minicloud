package keyvault

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

func TestInternalVaultsAreTenantScopedAndSharedNamespaceIsolated(t *testing.T) {
	repo, _, sec, _ := newTestRepo(t)
	ctx := context.Background()
	sec.SetUnifiedStore(repo)
	const ref = "secret://shared-services/credentials"

	if _, err := sec.Put(ctx, "tenant-a", "scope", ref, []byte("value-tenant-a")); err != nil {
		t.Fatalf("tenant A put: %v", err)
	}
	if _, err := sec.Put(ctx, "tenant-b", "scope", ref, []byte("value-tenant-b")); err != nil {
		t.Fatalf("tenant B put: %v", err)
	}
	for tenant, want := range map[string]string{"tenant-a": "value-tenant-a", "tenant-b": "value-tenant-b"} {
		got, err := sec.Reveal(ctx, tenant, ref)
		if err != nil || string(got) != want {
			t.Fatalf("%s reveal=%q err=%v want %q", tenant, got, err, want)
		}
		vaults, err := repo.ListVaults(ctx, tenant)
		if err != nil || len(vaults) != 1 {
			t.Fatalf("%s vaults=%+v err=%v", tenant, vaults, err)
		}
		if vaults[0].Kind != VaultKindInternal || vaults[0].Namespace != "shared-services" || vaults[0].UID != internalVaultUID(tenant, "shared-services") {
			t.Fatalf("%s vault=%+v", tenant, vaults[0])
		}
	}
	aVaults, _ := repo.ListVaults(ctx, "tenant-a")
	bVaults, _ := repo.ListVaults(ctx, "tenant-b")
	if aVaults[0].UID == bVaults[0].UID {
		t.Fatalf("tenant internal vault UIDs collided: %q", aVaults[0].UID)
	}

	if _, err := sec.Rotate(ctx, "tenant-a", ref, []byte("value-tenant-a-v2")); err != nil {
		t.Fatalf("tenant A rotate: %v", err)
	}
	if got, err := sec.Reveal(ctx, "tenant-a", ref); err != nil || string(got) != "value-tenant-a-v2" {
		t.Fatalf("tenant A rotated reveal=%q err=%v", got, err)
	}
	if got, err := sec.Reveal(ctx, "tenant-b", ref); err != nil || string(got) != "value-tenant-b" {
		t.Fatalf("tenant B changed by A rotation: %q err=%v", got, err)
	}
	if err := sec.Delete(ctx, "tenant-a", ref); err != nil {
		t.Fatalf("tenant A delete: %v", err)
	}
	if _, err := sec.Reveal(ctx, "tenant-a", ref); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("tenant A reveal after delete err=%v", err)
	}
	if got, err := sec.Reveal(ctx, "tenant-b", ref); err != nil || string(got) != "value-tenant-b" {
		t.Fatalf("tenant B deleted with A: %q err=%v", got, err)
	}
}

func TestMigrateLegacyInternalVaultRowsToTenantScopedUID(t *testing.T) {
	repo, st, _, _ := newTestRepo(t)
	ctx := context.Background()
	const (
		tenant    = "t1"
		oldUID    = "shared-services"
		namespace = "shared-services"
	)
	if err := st.CreateKeyVaultVault(ctx, store.KeyVaultVault{
		UID: oldUID, TenantUID: tenant, Name: oldUID, Kind: VaultKindInternal,
		Source: "secret-ref", Version: 1, KeyVersion: 1,
		KeyFingerprint: vaultFingerprint(tenant, oldUID, oldUID, 1),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.putRawSecretVersion(ctx, tenant, oldUID, "token", "legacy-internal-value", "", nil); err != nil {
		t.Fatal(err)
	}
	report, err := MigrateSecretRefsToKeyVault(ctx, repo)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if len(report.Conflicts) != 0 {
		t.Fatalf("unexpected conflicts: %+v", report)
	}
	if _, err := st.GetKeyVaultVault(ctx, tenant, oldUID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("old internal vault row still present: %v", err)
	}
	newUID := internalVaultUID(tenant, namespace)
	vaults, err := repo.ListVaults(ctx, tenant)
	if err != nil || len(vaults) != 1 || vaults[0].UID != newUID || vaults[0].Namespace != namespace || vaults[0].Name != "internal:"+namespace {
		t.Fatalf("migrated vaults=%+v err=%v", vaults, err)
	}
	got, err := repo.RevealSecretRef(ctx, tenant, "secret://"+oldUID+"/token")
	if err != nil || string(got) != "legacy-internal-value" {
		t.Fatalf("reveal after internal migration=%q err=%v", got, err)
	}
	versions, err := repo.ListSecretVersions(ctx, tenant, newUID, vaults[0].Name, "https://vault.test", "token")
	if err != nil || len(versions) != 1 {
		t.Fatalf("versions=%d err=%v", len(versions), err)
	}
}

func TestSecretRefVaultNameAliasUsesCanonicalVaultUID(t *testing.T) {
	repo, _, sec, _ := newTestRepo(t)
	ctx := context.Background()
	sec.SetUnifiedStore(repo)
	created, err := repo.CreateVaultSet(ctx, "t1", "actor", "ByAlias", map[string]string{"seed": "x"})
	if err != nil {
		t.Fatal(err)
	}
	uid := created.UID

	if _, err := sec.Put(ctx, "t1", "", "secret://ByAlias/password", []byte("alias-v1")); err != nil {
		t.Fatalf("put by name: %v", err)
	}
	vaults, err := repo.ListVaults(ctx, "t1")
	if err != nil || len(vaults) != 1 || vaults[0].UID != uid {
		t.Fatalf("put by name created shadow vault: %+v err=%v", vaults, err)
	}
	for _, ref := range []string{"secret://ByAlias/password", "secret://" + uid + "/password"} {
		if got, err := sec.Reveal(ctx, "t1", ref); err != nil || string(got) != "alias-v1" {
			t.Fatalf("reveal %s=%q err=%v", ref, got, err)
		}
	}
	if _, err := sec.Rotate(ctx, "t1", "secret://ByAlias/password", []byte("alias-v2")); err != nil {
		t.Fatalf("rotate by name: %v", err)
	}
	versions, err := repo.ListSecretVersions(ctx, "t1", uid, "ByAlias", "https://vault.test", "password")
	if err != nil || len(versions) != 2 {
		t.Fatalf("versions after rotate by name=%d err=%v", len(versions), err)
	}
	if got, err := sec.Reveal(ctx, "t1", "secret://"+uid+"/password"); err != nil || string(got) != "alias-v2" {
		t.Fatalf("reveal by uid after rotate=%q err=%v", got, err)
	}
	if err := sec.Delete(ctx, "t1", "secret://ByAlias/password"); err != nil {
		t.Fatalf("delete by name: %v", err)
	}
	for _, ref := range []string{"secret://ByAlias/password", "secret://" + uid + "/password"} {
		if _, err := sec.Reveal(ctx, "t1", ref); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("reveal %s after delete err=%v", ref, err)
		}
	}

	// Rotate/delete by UID operate on the same canonical vault too.
	if _, err := sec.Put(ctx, "t1", "", "secret://"+uid+"/uidpass", []byte("uid-v1")); err != nil {
		t.Fatal(err)
	}
	if _, err := sec.Rotate(ctx, "t1", "secret://ByAlias/uidpass", []byte("uid-v2")); err != nil {
		t.Fatal(err)
	}
	if got, err := sec.Reveal(ctx, "t1", "secret://"+uid+"/uidpass"); err != nil || string(got) != "uid-v2" {
		t.Fatalf("uidpass reveal=%q err=%v", got, err)
	}
	if err := sec.Delete(ctx, "t1", "secret://"+uid+"/uidpass"); err != nil {
		t.Fatal(err)
	}
	if _, err := sec.Reveal(ctx, "t1", "secret://ByAlias/uidpass"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("uidpass still readable after uid delete: %v", err)
	}
	vaults, _ = repo.ListVaults(ctx, "t1")
	if len(vaults) != 1 {
		t.Fatalf("alias operations created extra vaults: %+v", vaults)
	}
}

func TestRevealSecretRefFailsClosedOnUnifiedErrors(t *testing.T) {
	repo, st, sec, _ := newTestRepo(t)
	ctx := context.Background()
	sec.SetUnifiedStore(repo)
	created, err := repo.CreateVaultSet(ctx, "t1", "actor", "FailClosed", map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	uid := created.UID
	if _, err := sec.Put(ctx, "t1", "", "secret://"+uid+"/password", []byte("unified-value")); err != nil {
		t.Fatal(err)
	}
	// Stale legacy row with the vault-name ref that would be returned by a
	// fail-open fallback.
	if _, err := repo.sec.PutDirect(ctx, "t1", uid, "secret://FailClosed/password", []byte("stale-legacy-value")); err != nil {
		t.Fatal(err)
	}
	rows, err := st.ListSecrets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	prefix := "secret://" + uid + "/"
	corrupted := 0
	for _, row := range rows {
		if row.TenantUID != "t1" || !strings.HasPrefix(row.Ref, prefix) {
			continue
		}
		tampered := append([]byte(nil), row.Ciphertext...)
		tampered[0] ^= 0xff
		if err := st.UpdateSecretCiphertext(ctx, row.UID, tampered, row.Nonce, row.KeyID); err != nil {
			t.Fatal(err)
		}
		corrupted++
	}
	if corrupted == 0 {
		t.Fatal("no unified ciphertext rows found to corrupt")
	}
	if got, err := repo.RevealSecretRef(ctx, "t1", "secret://FailClosed/password"); err == nil {
		t.Fatalf("reveal fell back to stale legacy row: %q", got)
	}

	// Missing unified value rows while metadata exists must also fail closed.
	if _, err := sec.Put(ctx, "t1", "", "secret://"+uid+"/missing", []byte("unified-missing")); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.sec.PutDirect(ctx, "t1", uid, "secret://FailClosed/missing", []byte("stale-missing")); err != nil {
		t.Fatal(err)
	}
	versions, err := st.ListKeyVaultSecretVersions(ctx, "t1", uid, "missing")
	if err != nil || len(versions) == 0 {
		t.Fatalf("missing metadata versions=%d err=%v", len(versions), err)
	}
	_ = repo.sec.DeleteDirect(ctx, "t1", currentRef(uid, "missing"))
	_ = repo.sec.DeleteDirect(ctx, "t1", versionedRef(uid, "missing", versions[0].Version))
	if got, err := repo.RevealSecretRef(ctx, "t1", "secret://FailClosed/missing"); err == nil {
		t.Fatalf("reveal fell back when unified value missing: %q", got)
	}
}

func TestPlatformVaultOptimisticConcurrencyLeavesStateUnchanged(t *testing.T) {
	repo, _, _, _ := newTestRepo(t)
	ctx := context.Background()
	created, err := repo.CreateVaultSet(ctx, "t1", "actor", "Concurrent", map[string]string{"a": "1", "b": "2"})
	if err != nil {
		t.Fatal(err)
	}
	uid := created.UID

	// Stale If-Match leaves both metadata and entries untouched.
	if _, err := repo.UpdateVaultSet(ctx, "t1", "actor", uid, "Stale", map[string]string{"c": "3"}, 99); !errors.Is(err, store.ErrStaleGeneration) {
		t.Fatalf("stale update err=%v", err)
	}
	set, err := repo.GetVaultSet(ctx, "t1", uid)
	if err != nil || set.Name != "Concurrent" || set.Version != 1 || set.EntryCount != 2 {
		t.Fatalf("state mutated by stale update: %+v err=%v", set, err)
	}
	rev, err := repo.RevealVaultSet(ctx, "t1", uid)
	if err != nil || rev.Entries["a"] != "1" || rev.Entries["b"] != "2" || len(rev.Entries) != 2 {
		t.Fatalf("entries mutated by stale update: %+v err=%v", rev, err)
	}
	if _, err := repo.RotateVaultSet(ctx, "t1", "actor", uid, 99); !errors.Is(err, store.ErrStaleGeneration) {
		t.Fatalf("stale rotate err=%v", err)
	}
	set, _ = repo.GetVaultSet(ctx, "t1", uid)
	if set.Version != 1 || set.KeyVersion != 1 || set.EntryCount != 2 {
		t.Fatalf("state mutated by stale rotate: %+v", set)
	}
	for _, name := range []string{"a", "b"} {
		versions, err := repo.ListSecretVersions(ctx, "t1", uid, "Concurrent", "https://vault.test", name)
		if err != nil || len(versions) != 1 {
			t.Fatalf("secret %s versions mutated: %d err=%v", name, len(versions), err)
		}
	}

	// Concurrent updates with the same expected version: exactly one wins and
	// the losers must not leave partial entry mutations behind.
	start := make(chan struct{})
	errs := make([]error, 2)
	updates := []map[string]string{{"x": "X"}, {"y": "Y"}}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = repo.UpdateVaultSet(ctx, "t1", "actor", uid, "Concurrent", updates[i], 1)
		}(i)
	}
	close(start)
	wg.Wait()
	successes, stales := 0, 0
	winner := -1
	for i, err := range errs {
		switch {
		case err == nil:
			successes++
			winner = i
		case errors.Is(err, store.ErrStaleGeneration):
			stales++
		default:
			t.Fatalf("unexpected concurrent update err=%v", err)
		}
	}
	if successes != 1 || stales != 1 {
		t.Fatalf("concurrent update results successes=%d stales=%d errs=%v", successes, stales, errs)
	}
	rev, err = repo.RevealVaultSet(ctx, "t1", uid)
	if err != nil {
		t.Fatal(err)
	}
	winKey := firstKey(updates[winner])
	if len(rev.Entries) != 1 || rev.Entries[winKey] != updates[winner][winKey] {
		t.Fatalf("partial concurrent mutations: entries=%v winner=%d", rev.Entries, winner)
	}
	set, _ = repo.GetVaultSet(ctx, "t1", uid)
	if set.Version != 2 || set.EntryCount != 1 {
		t.Fatalf("concurrent metadata=%+v", set)
	}
}

func firstKey(m map[string]string) string {
	for k := range m {
		return k
	}
	return ""
}

func TestVaultNameUniquenessAndInternalNamespaceCollisions(t *testing.T) {
	repo, st, _, _ := newTestRepo(t)
	ctx := context.Background()
	if _, err := repo.CreateVaultSet(ctx, "t1", "actor", "Unique", map[string]string{"k": "v"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateVaultSet(ctx, "t1", "actor", "Unique", map[string]string{"k": "v2"}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate platform vault name err=%v want conflict", err)
	}
	// Same name in another tenant is allowed (tenant-scoped uniqueness).
	if err := st.CreateTenant(ctx, domain.Tenant{UID: "t2", Name: "t2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateVaultSet(ctx, "t2", "actor", "Unique", map[string]string{"k": "v"}); err != nil {
		t.Fatalf("same name in other tenant: %v", err)
	}
	// Reserved internal: names are rejected.
	if _, err := repo.CreateVaultSet(ctx, "t1", "actor", "internal:reserved", map[string]string{}); err == nil {
		t.Fatal("reserved internal: name accepted")
	}
	// Internal namespace names are reserved from user platform vaults.
	if _, err := repo.PutSecretRef(ctx, "t1", "", "secret://shared-svc/token", []byte("v")); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateVaultSet(ctx, "t1", "actor", "shared-svc", map[string]string{}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("platform vault colliding with internal namespace err=%v want conflict", err)
	}
	// Existing deterministic resolution returns the same platform vault.
	rec, err := repo.EnsureVault(ctx, "t1", "Unique", "")
	if err != nil || rec.Name != "Unique" || rec.Kind != VaultKindPlatform {
		t.Fatalf("ensure existing platform=%+v err=%v", rec, err)
	}

	// A security/keyvault resource cannot reuse a platform vault name.
	const tenant = "t3"
	if err := st.CreateTenant(ctx, domain.Tenant{UID: tenant, Name: tenant}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateVaultSet(ctx, tenant, "actor", "Collide", map[string]string{}); err != nil {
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
		UID: "res-collide", ID: domain.CanonicalResourceID("t3", "prod", "data", "security", "keyvault", "Collide"),
		Name: "Collide", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: tenant, TenantUID: tenant, Project: "prod", ProjectUID: pu,
		ResourceGroup: "data", GroupUID: gu, Location: "local", Plan: "standard",
	}
	if err := st.CreateResource(ctx, res); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.EnsureVault(ctx, tenant, "Collide", ""); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("resource colliding with platform name err=%v want conflict", err)
	}
}

func TestMigrationConflictReportsPersistedAndUndecryptableSetVisible(t *testing.T) {
	repo, st, _, _ := newTestRepo(t)
	ctx := context.Background()
	master := testLegacyMasterKey(31)
	const tenant, uid = "t1", "legacy-bad-key"
	seedLegacyVaultSet(t, st, master, tenant, uid, "Undecryptable", "u1", map[string]string{"password": "hidden-value"})
	wrongMaster := testLegacyMasterKey(77)
	report, err := MigrateVaultSetsToKeyVault(ctx, repo, wrongMaster)
	if err != nil {
		t.Fatalf("migrate undecryptable: %v", err)
	}
	if len(report.Conflicts) != 1 || report.Conflicts[0] != "set:"+uid {
		t.Fatalf("conflicts=%+v", report)
	}
	raw, _ := json.Marshal(report)
	if strings.Contains(string(raw), "hidden-value") {
		t.Fatalf("conflict report leaked value: %s", raw)
	}
	// The set is visible in the facade/registry metadata (not hidden by 404),
	// while its values remain unavailable.
	set, err := repo.GetVaultSet(ctx, tenant, uid)
	if err != nil || set.Name != "Undecryptable" || set.UID != uid {
		t.Fatalf("conflict set hidden from registry: %+v err=%v", set, err)
	}
	rec, err := repo.GetVaultByUID(ctx, tenant, uid)
	if err != nil || !strings.Contains(rec.Source, ":conflict") {
		t.Fatalf("conflict source=%+v err=%v", rec, err)
	}
	persisted, err := repo.ListMigrationConflicts(ctx, tenant, "vault-set")
	if err != nil || len(persisted) != 1 || persisted[0].Identifier != "set:"+uid {
		t.Fatalf("persisted conflicts=%+v err=%v", persisted, err)
	}
}
