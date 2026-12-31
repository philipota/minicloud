package resources

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/keyvault"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

func setupLiteralMigration(t *testing.T) (*Service, *store.Store, *secrets.Service, domain.Tenant, domain.Project, domain.ResourceGroup) {
	t.Helper()
	svc, st := setup(t)
	ctx := context.Background()
	key, _ := secrets.LoadOrCreateKey(filepath.Join(t.TempDir(), "k.key"))
	sec, _ := secrets.NewService(st, key)
	svc.SetSecretsService(sec)
	ten, _ := st.GetTenant(ctx, "acme")
	proj, _ := st.GetProject(ctx, ten.UID, "prod")
	rg, _ := st.GetResourceGroup(ctx, proj.UID, "data")
	return svc, st, sec, ten, proj, rg
}

func createVault(t *testing.T, ctx context.Context, st *store.Store, ten domain.Tenant, proj domain.Project, rg domain.ResourceGroup) domain.Resource {
	t.Helper()
	uid, _ := domain.NewUID()
	vault := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, rg.Name, "security", "keyvault", "secrets"),
		Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: rg.Name, GroupUID: rg.UID,
		Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`),
		Status: domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"},
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	return vault
}

func TestMigrateLiteralSecretsImportsScrubsAndUpdatesVaultRefs(t *testing.T) {
	svc, st, sec, ten, proj, rg := setupLiteralMigration(t)
	ctx := context.Background()
	vault := createVault(t, ctx, st, ten, proj, rg)
	uid, _ := domain.NewUID()
	legacy := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, rg.Name, "db", "postgresql", "orders"),
		Name: "orders", Provider: "db", Type: "postgresql", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: rg.Name, GroupUID: rg.UID,
		Location: "local", Plan: "small", Generation: 1,
		Spec:   json.RawMessage(`{"storageGb":10,"vault":"secrets","secrets":[{"name":"db-password","env":"DB_PASSWORD","value":"legacy-secret-value"}]}`),
		Status: domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"},
	}
	if err := st.CreateResource(ctx, legacy); err != nil {
		t.Fatal(err)
	}

	updated, migrated, err := svc.migrateLiteralSecrets(ctx, legacy)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if !migrated {
		t.Fatal("expected a migration to happen")
	}
	if strings.Contains(string(updated.Spec), "legacy-secret-value") || strings.Contains(string(updated.Spec), `"value"`) {
		t.Fatalf("scrubbed spec still contains literal: %s", updated.Spec)
	}

	// The vault's SecretRefs map now points at the imported secret name.
	gotVault, err := st.GetResource(ctx, vault.UID)
	if err != nil {
		t.Fatal(err)
	}
	if gotVault.SecretRefs["db-password"] != "secret://"+vault.UID+"/db-password" {
		t.Fatalf("vault secretRefs=%v", gotVault.SecretRefs)
	}
	raw, err := sec.Reveal(ctx, ten.UID, "secret://"+vault.UID+"/db-password")
	if err != nil || string(raw) != "legacy-secret-value" {
		t.Fatalf("imported value=%q err=%v", raw, err)
	}

	// The persisted resource spec is scrubbed too.
	persisted, err := st.GetResource(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(persisted.Spec), "legacy-secret-value") || strings.Contains(string(persisted.Spec), `"value"`) {
		t.Fatalf("persisted spec still contains literal: %s", persisted.Spec)
	}

	// Idempotent: a second migration over the scrubbed spec is a no-op.
	_, migratedAgain, err := svc.migrateLiteralSecrets(ctx, persisted)
	if err != nil {
		t.Fatal(err)
	}
	if migratedAgain {
		t.Fatal("second migration should be a no-op")
	}
}

func TestMigrateLiteralSecretsRetryDoesNotDuplicateImportedVersion(t *testing.T) {
	svc, st, sec, ten, proj, rg := setupLiteralMigration(t)
	ctx := context.Background()
	vault := createVault(t, ctx, st, ten, proj, rg)
	uid, _ := domain.NewUID()
	legacy := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, rg.Name, "db", "postgresql", "orders"),
		Name: "orders", Provider: "db", Type: "postgresql", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: rg.Name, GroupUID: rg.UID,
		Location: "local", Plan: "small", Generation: 1,
		Spec:   json.RawMessage(`{"storageGb":10,"vault":"secrets","secrets":[{"name":"db-password","env":"DB_PASSWORD","value":"legacy-secret-value"}]}`),
		Status: domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"},
	}
	if err := st.CreateResource(ctx, legacy); err != nil {
		t.Fatal(err)
	}

	// Simulate a prior partial attempt: the import and the vault ref update
	// succeeded, but the scrub step failed, leaving the literal in the spec.
	repo := keyvault.NewDBRepository(st, sec)
	value := "legacy-secret-value"
	if _, err := repo.PutSecretVersion(ctx, ten.UID, vault.UID, vault.Name, "", "db-password", keyvault.SecretSetParameters{Value: &value}); err != nil {
		t.Fatal(err)
	}
	gotVault, err := st.GetResource(ctx, vault.UID)
	if err != nil {
		t.Fatal(err)
	}
	refs := map[string]string{"db-password": "secret://" + vault.UID + "/db-password"}
	if _, err := st.UpdateResourceObserved(ctx, vault.UID, gotVault.Generation, gotVault.Status, gotVault.Outputs, refs); err != nil {
		t.Fatal(err)
	}

	updated, migrated, err := svc.migrateLiteralSecrets(ctx, legacy)
	if err != nil {
		t.Fatalf("retry migration: %v", err)
	}
	if !migrated {
		t.Fatal("expected scrub migration on retry")
	}
	if strings.Contains(string(updated.Spec), "legacy-secret-value") || strings.Contains(string(updated.Spec), `"value"`) {
		t.Fatalf("scrubbed spec still contains literal: %s", updated.Spec)
	}
	// The retry must not create a duplicate KeyVault secret version.
	versions, err := st.ListKeyVaultSecretVersions(ctx, ten.UID, vault.UID, "db-password")
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 1 {
		t.Fatalf("retry created duplicate versions: %d", len(versions))
	}
}

func TestMigrateLiteralSecretsRejectsNonMigratableEntry(t *testing.T) {
	svc, st, _, ten, proj, rg := setupLiteralMigration(t)
	ctx := context.Background()
	createVault(t, ctx, st, ten, proj, rg)
	uid, _ := domain.NewUID()
	// Entry lacks an env/path consumer: must fail naming only the field.
	legacy := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, rg.Name, "db", "postgresql", "orders"),
		Name: "orders", Provider: "db", Type: "postgresql",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: rg.Name, GroupUID: rg.UID,
		Location: "local", Plan: "small",
		Spec:   json.RawMessage(`{"vault":"secrets","secrets":[{"name":"db-password","value":"do-not-leak-me"}]}`),
		Status: domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"},
	}
	if err := st.CreateResource(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	_, _, err := svc.migrateLiteralSecrets(ctx, legacy)
	if err == nil {
		t.Fatal("expected migration failure")
	}
	if strings.Contains(err.Error(), "do-not-leak-me") {
		t.Fatalf("error leaked the value: %v", err)
	}
	if !strings.Contains(err.Error(), "$.secrets[0].value") {
		t.Fatalf("error must name the field: %v", err)
	}
}

func TestMigrateLiteralSecretsFailureExposesFieldNameOnly(t *testing.T) {
	svc, st, _, ten, proj, rg := setupLiteralMigration(t)
	ctx := context.Background()
	vault := createVault(t, ctx, st, ten, proj, rg)
	_ = vault
	uid, _ := domain.NewUID()
	legacy := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, rg.Name, "db", "postgresql", "orders"),
		Name: "orders", Provider: "db", Type: "postgresql",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: rg.Name, GroupUID: rg.UID,
		Location: "local", Plan: "small",
		Spec:   json.RawMessage(`{"vault":"secrets","secrets":[{"name":"db-password","env":"DB_PASSWORD","value":"do-not-leak-me"}]}`),
		Status: domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"},
	}
	if err := st.CreateResource(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	// Close the store so the KeyVault import fails deterministically.
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	_, _, err := svc.migrateLiteralSecrets(ctx, legacy)
	if err == nil {
		t.Fatal("expected import failure")
	}
	if strings.Contains(err.Error(), "do-not-leak-me") {
		t.Fatalf("error leaked the value: %v", err)
	}
	if !strings.Contains(err.Error(), "$.secrets[0].value") {
		t.Fatalf("error must name the field: %v", err)
	}
}

func TestRunOperationMigratesLegacyLiteralSpecBeforeApply(t *testing.T) {
	svc, st, _, ten, proj, rg := setupLiteralMigration(t)
	ctx := context.Background()
	vault := createVault(t, ctx, st, ten, proj, rg)

	// Create a clean resource, then patch the persisted spec to the legacy
	// literal form (simulating a pre-rejection persisted spec).
	r, op, err := svc.Create(ctx, "u1", ten.Name, proj.Name, rg.Name, domain.Resource{
		Name: "orders", Provider: "db", Type: "postgresql",
		TenantUID: ten.UID, ProjectUID: proj.UID, GroupUID: rg.UID, Plan: "small",
		Spec: json.RawMessage(`{"storageGb":10,"vault":"secrets","secrets":[{"name":"db-password","env":"DB_PASSWORD"}]}`),
	}, "idem1")
	if err != nil {
		t.Fatal(err)
	}
	legacySpec := json.RawMessage(`{"storageGb":10,"vault":"secrets","secrets":[{"name":"db-password","env":"DB_PASSWORD","value":"legacy-secret-value"}]}`)
	if err := st.UpdateResourceSpec(ctx, r.UID, legacySpec, r.Generation); err != nil {
		t.Fatal(err)
	}
	if err := svc.RunOperation(ctx, op.UID); err != nil {
		t.Fatalf("run operation: %v", err)
	}

	persisted, err := st.GetResource(ctx, r.UID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(persisted.Spec), "legacy-secret-value") || strings.Contains(string(persisted.Spec), `"value"`) {
		t.Fatalf("stored spec still contains literal: %s", persisted.Spec)
	}
	gotVault, _ := st.GetResource(ctx, vault.UID)
	if gotVault.SecretRefs["db-password"] != "secret://"+vault.UID+"/db-password" {
		t.Fatalf("vault secretRefs=%v", gotVault.SecretRefs)
	}
}

func TestRunOperationFailsOnNonMigratableLiteralSecret(t *testing.T) {
	svc, st, _, ten, proj, rg := setupLiteralMigration(t)
	ctx := context.Background()
	createVault(t, ctx, st, ten, proj, rg)
	r, op, err := svc.Create(ctx, "u1", ten.Name, proj.Name, rg.Name, domain.Resource{
		Name: "orders", Provider: "db", Type: "postgresql",
		TenantUID: ten.UID, ProjectUID: proj.UID, GroupUID: rg.UID, Plan: "small",
		Spec: json.RawMessage(`{"storageGb":10}`),
	}, "idem1")
	if err != nil {
		t.Fatal(err)
	}
	// Patch to a legacy spec whose entry has no env/path consumer: the apply
	// must fail naming only the field.
	legacySpec := json.RawMessage(`{"vault":"secrets","secrets":[{"name":"db-password","value":"do-not-leak-me"}]}`)
	if err := st.UpdateResourceSpec(ctx, r.UID, legacySpec, r.Generation); err != nil {
		t.Fatal(err)
	}
	err = svc.RunOperation(ctx, op.UID)
	if err == nil {
		t.Fatal("expected apply failure")
	}
	if strings.Contains(err.Error(), "do-not-leak-me") {
		t.Fatalf("error leaked the value: %v", err)
	}
	if !strings.Contains(err.Error(), "$.secrets[0].value") {
		t.Fatalf("error must name the field: %v", err)
	}
}

func TestValidateSpecRejectsLiteralSecretValue(t *testing.T) {
	rt := catalog.ResourceType{Provider: "sql", Kind: "postgresql", Name: "PostgreSQL"}
	err := ValidateSpec(rt, json.RawMessage(`{"secrets":[{"name":"db-password","env":"DB_PASSWORD","value":"do-not-leak-me"}]}`))
	if err == nil {
		t.Fatal("literal secret value accepted at plan time")
	}
	if strings.Contains(err.Error(), "do-not-leak-me") {
		t.Fatalf("error leaked the value: %v", err)
	}
	if !strings.Contains(err.Error(), "$.secrets[0].value") {
		t.Fatalf("error must name the field: %v", err)
	}
}

func TestUpdateRejectsLiteralSecretValue(t *testing.T) {
	svc, st := setup(t)
	ctx := context.Background()
	ten, _ := st.GetTenant(ctx, "acme")
	proj, _ := st.GetProject(ctx, ten.UID, "prod")
	rg, _ := st.GetResourceGroup(ctx, proj.UID, "data")
	r, _, err := svc.Create(ctx, "u1", ten.Name, proj.Name, rg.Name, domain.Resource{
		Name: "orders", Provider: "db", Type: "postgresql",
		TenantUID: ten.UID, ProjectUID: proj.UID, GroupUID: rg.UID, Plan: "small",
		Spec: json.RawMessage(`{"storageGb":10}`),
	}, "idem1")
	if err != nil {
		t.Fatal(err)
	}
	desired := r
	desired.Spec = json.RawMessage(`{"storageGb":10,"secrets":[{"name":"db-password","value":"do-not-leak-me"}]}`)
	if _, _, err := svc.Update(ctx, "u1", r, desired, false, "idem2"); err == nil {
		t.Fatal("update with literal secret value accepted")
	} else if strings.Contains(err.Error(), "do-not-leak-me") {
		t.Fatalf("error leaked the value: %v", err)
	}
}
