package providers

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

// TestProviderLiteralSecretValueRejected verifies that a provider spec that
// embeds a literal secret value is rejected at apply, before any runtime work.
func TestProviderLiteralSecretValueRejected(t *testing.T) {
	_, rsvc, _, rt, st := setup(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]
	prov, ok := rsvc.Provider("sql", "postgresql")
	if !ok {
		t.Fatal("sql/postgresql provider missing")
	}
	uid, _ := domain.NewUID()
	r := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "sql", "postgresql", "orders"),
		Name: "orders", Provider: "sql", Type: "postgresql", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small",
		Spec: json.RawMessage(`{"storageGb":10,"secrets":[{"name":"db-password","value":"literal-secret-value"}]}`),
	}
	if _, _, _, err := prov.Apply(ctx, domain.Operation{UID: "op-literal"}, r); err == nil {
		t.Fatal("provider spec with literal secret value accepted")
	} else if strings.Contains(err.Error(), "literal-secret-value") {
		t.Fatalf("error must not expose the secret value: %v", err)
	} else if !strings.Contains(err.Error(), "valeur de secret littérale") {
		t.Fatalf("unexpected rejection error: %v", err)
	}
	if len(rt.specs) != 0 {
		t.Fatalf("rejected spec must not reach the runtime: %+v", rt.specs)
	}
}

// TestContainerAppLiteralSecretValueRejected mirrors the rejection on the
// container-app provider path.
func TestContainerAppLiteralSecretValueRejected(t *testing.T) {
	_, rsvc, _, rt, st := setup(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]
	prov, ok := rsvc.Provider("compute", "container-app")
	if !ok {
		t.Fatal("compute/container-app provider missing")
	}
	uid, _ := domain.NewUID()
	r := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "compute", "container-app", "web"),
		Name: "web", Provider: "compute", Type: "container-app", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small",
		Spec: json.RawMessage(`{"image":"` + containerAppTestImage + `","secrets":[{"name":"tok","secretValue":"literal-secret-value"}]}`),
	}
	if _, _, _, err := prov.Apply(ctx, domain.Operation{UID: "op-literal-ca"}, r); err == nil {
		t.Fatal("container-app spec with literal secret value accepted")
	} else if strings.Contains(err.Error(), "literal-secret-value") {
		t.Fatalf("error must not expose the secret value: %v", err)
	}
	if len(rt.specs) != 0 {
		t.Fatalf("rejected spec must not reach the runtime: %+v", rt.specs)
	}
}

// TestMigrateLiteralSecretValuesImportsAndScrubs verifies the one-time legacy
// migration: literal secret values are imported into the canonical KeyVault and
// removed from the spec.
func TestMigrateLiteralSecretValuesImportsAndScrubs(t *testing.T) {
	_, _, sec, _, st := setup(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	r := domain.Resource{
		UID: "legacy-uid", Name: "legacy", Provider: "sql", Type: "postgresql",
		TenantUID: ten.UID, Plan: "small",
		Spec: json.RawMessage(`{"storageGb":10,"secrets":[{"name":"db-password","value":"legacy-secret-value"},{"name":"api-key","secretValue":"legacy-api-key"}]}`),
	}
	scrubbed, refs, err := migrateLiteralSecretValues(ctx, sec, r)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if len(refs) != 2 {
		t.Fatalf("refs=%v want 2", refs)
	}
	if strings.Contains(string(scrubbed), "legacy-secret-value") || strings.Contains(string(scrubbed), "legacy-api-key") {
		t.Fatalf("scrubbed spec still contains a literal secret value: %s", scrubbed)
	}
	if strings.Contains(string(scrubbed), `"value"`) || strings.Contains(string(scrubbed), `"secretValue"`) {
		t.Fatalf("scrubbed spec still contains literal secret fields: %s", scrubbed)
	}
	// Imported values are readable from the canonical KeyVault under their refs.
	seenValues := map[string]bool{}
	for _, ref := range refs {
		raw, err := sec.Reveal(ctx, ten.UID, ref)
		if err != nil {
			t.Fatalf("reveal %s: %v", ref, err)
		}
		seenValues[string(raw)] = true
	}
	if !seenValues["legacy-secret-value"] || !seenValues["legacy-api-key"] {
		t.Fatalf("imported values missing: %v", seenValues)
	}
}

// TestMigrateLiteralSecretValuesFailureExposesFieldNameOnly verifies that a
// KeyVault import failure surfaces only the field name, never the value.
func TestMigrateLiteralSecretValuesFailureExposesFieldNameOnly(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, _ := secrets.LoadOrCreateKey(filepath.Join(dir, "k.key"))
	sec, _ := secrets.NewService(st, key)
	r := domain.Resource{
		UID: "legacy-uid-fail", TenantUID: "t1", Plan: "small",
		Spec: json.RawMessage(`{"secrets":[{"name":"db-password","value":"do-not-leak-me"}]}`),
	}
	// Close the store so the KeyVault import fails deterministically.
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	_, _, err = migrateLiteralSecretValues(ctx, sec, r)
	if err == nil {
		t.Fatal("expected import failure")
	}
	if strings.Contains(err.Error(), "do-not-leak-me") {
		t.Fatalf("error leaked the secret value: %v", err)
	}
	if !strings.Contains(err.Error(), "$.secrets[0].value") {
		t.Fatalf("error must name the offending field: %v", err)
	}
}
