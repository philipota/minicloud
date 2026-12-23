package dbstudio

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/secrets"
)

func TestResolveGovernanceDSNFromDeployedStudio(t *testing.T) {
	ctx := context.Background()
	st, ten := testStore(t)
	tenants, _ := st.ListTenants(ctx)
	if len(tenants) == 0 {
		t.Fatal("tenant missing")
	}
	// testStore only creates the tenant; create a minimal project/group for the resource.
	pu, _ := domain.NewUID()
	proj := domain.Project{UID: pu, TenantUID: ten.UID, Name: "homelab"}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	gu, _ := domain.NewUID()
	grp := domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "apps"}
	if err := st.CreateResourceGroup(ctx, grp); err != nil {
		t.Fatal(err)
	}
	ru, _ := domain.NewUID()
	res := domain.Resource{
		UID: ru, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "dbstudio", "studio", "dbstudio"),
		Name: "dbstudio", Provider: "dbstudio", Type: "studio", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: pu,
		ResourceGroup: grp.Name, GroupUID: gu, Location: "local", Plan: "small",
		Spec: json.RawMessage(`{"governanceDatabase":"dbstudio_db"}`),
		Outputs: map[string]any{
			"studioUrl": "https://db.acme.home.lab", "sealerKid": "0123456789abcdef",
			"sealerPublicKey": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		},
		SecretRefs: map[string]string{"governanceDsn": "secret://studio/governance"},
		Status:     domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"},
	}
	if err := st.CreateResource(ctx, res); err != nil {
		t.Fatal(err)
	}
	key, err := secrets.LoadOrCreateKey(filepath.Join(t.TempDir(), "k.key"))
	if err != nil {
		t.Fatal(err)
	}
	secSvc, err := secrets.NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	dsn := "postgresql://libredb_platform:pass@127.0.0.1:15432/dbstudio_db?sslmode=verify-full"
	if _, err := secSvc.Put(ctx, ten.UID, ru, "secret://studio/governance", []byte(dsn)); err != nil {
		t.Fatal(err)
	}
	if got := ResolveGovernanceDSN(ctx, st, secSvc, ten.UID); got != dsn {
		t.Fatalf("resolved DSN=%q want %q", got, dsn)
	}
	// Explicit environment configuration still takes precedence.
	t.Setenv("MINICLOUD_DBSTUDIO_GOVERNANCE_DSN", "postgresql://env@127.0.0.1/envdb")
	if got := ResolveGovernanceDSN(ctx, st, secSvc, ten.UID); got != "postgresql://env@127.0.0.1/envdb" {
		t.Fatalf("env DSN precedence=%q", got)
	}
}
