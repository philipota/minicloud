package providers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/operations"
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

// TestSimpleProviderPathSecretBindingReloadMode pins the generic projected
// path binding contract: ReloadMode defaults to file-reload and the absolute
// spec path is normalized beneath the projection root.
func TestSimpleProviderPathSecretBindingReloadMode(t *testing.T) {
	_, rsvc, sec, rt, st := setup(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]
	vaultUID, _ := domain.NewUID()
	if _, err := sec.Put(ctx, ten.UID, vaultUID, "secret://"+vaultUID+"/cert", []byte("CERT-DATA")); err != nil {
		t.Fatal(err)
	}
	vault := domain.Resource{
		UID: vaultUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "security", "keyvault", "secrets"),
		Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`),
		SecretRefs: map[string]string{"cert": "secret://" + vaultUID + "/cert"},
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	prov, _ := rsvc.Provider("sql", "postgresql")
	uid, _ := domain.NewUID()
	r := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "sql", "postgresql", "orders"),
		Name: "orders", Provider: "sql", Type: "postgresql", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small",
		Spec: json.RawMessage(`{"storageGb":10,"vault":"secrets","secrets":[{"name":"cert","path":"/etc/db/cert.pem","mode":384}]}`),
	}
	if _, _, _, err := prov.Apply(ctx, domain.Operation{UID: "op-path"}, r); err != nil {
		t.Fatalf("apply: %v", err)
	}
	last := rt.specs[len(rt.specs)-1]
	// The resource now carries the generated admin password file binding in
	// addition to the user-declared cert path binding; locate the cert binding.
	foundCert := false
	for _, b := range last.SecretBindings {
		if b.Name == "cert" {
			if b.Path != "etc/db/cert.pem" || b.ReloadMode != "file-reload" {
				t.Fatalf("binding=%+v", b)
			}
			foundCert = true
		}
	}
	if !foundCert {
		t.Fatalf("cert binding missing: %+v", last.SecretBindings)
	}
}

// TestLegacyLiteralSpecMigratesAndProviderConsumesEnvSecret verifies the
// end-to-end flow: a persisted legacy provider spec with a literal secret value
// is migrated into the canonical KeyVault on reconcile, and the provider then
// consumes the imported value through the normal env secret path.
func TestLegacyLiteralSpecMigratesAndProviderConsumesEnvSecret(t *testing.T) {
	_, rsvc, sec, rt, st := setup(t)
	rsvc.SetSecretsService(sec)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]

	vaultUID, _ := domain.NewUID()
	vault := domain.Resource{
		UID: vaultUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "security", "keyvault", "secrets"),
		Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`),
		Status: domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"},
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}

	appUID, _ := domain.NewUID()
	app := domain.Resource{
		UID: appUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "sql", "postgresql", "orders"),
		Name: "orders", Provider: "sql", Type: "postgresql", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small", Generation: 1,
		Spec:   json.RawMessage(`{"storageGb":10,"vault":"secrets","secrets":[{"name":"db-password","env":"DB_PASSWORD","value":"legacy-secret-value"}]}`),
		Status: domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"},
	}
	if err := st.CreateResource(ctx, app); err != nil {
		t.Fatal(err)
	}
	om := operations.NewManager(st, audit.NewLogger(st))
	op, created, err := om.Create(ctx, domain.Operation{
		TargetUID: app.UID, TargetKind: "resource", TargetID: app.ID, ProjectUID: app.ProjectUID,
		Kind: "Reconcile", Status: domain.OpPending, TargetGeneration: app.Generation, Actor: "system",
	})
	if err != nil || !created {
		t.Fatalf("op create err=%v created=%v", err, created)
	}
	if err := rsvc.RunOperation(ctx, op.UID); err != nil {
		t.Fatalf("run operation: %v", err)
	}

	// The provider consumed the imported value through the env secret path.
	last := rt.specs[len(rt.specs)-1]
	if last.SecretEnv["DB_PASSWORD"] != "legacy-secret-value" {
		t.Fatalf("provider env secret=%v", last.SecretEnv)
	}
	// The persisted spec no longer contains the literal value.
	persisted, err := st.GetResource(ctx, app.UID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(persisted.Spec), "legacy-secret-value") || strings.Contains(string(persisted.Spec), `"value"`) {
		t.Fatalf("persisted spec still contains literal: %s", persisted.Spec)
	}
	gotVault, _ := st.GetResource(ctx, vault.UID)
	if gotVault.SecretRefs["db-password"] != "secret://"+vault.UID+"/db-password" {
		t.Fatalf("vault secretRefs=%v", gotVault.SecretRefs)
	}
}
