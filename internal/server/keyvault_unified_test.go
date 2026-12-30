package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/keyvault"
	"github.com/philipota/minicloud/internal/mfa"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/providers"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/resources"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/settings"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/transit"
	"github.com/philipota/minicloud/internal/vault"
)

type unifiedRuntime struct{}

func (unifiedRuntime) Ensure(ctx context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	return cloudruntime.ObservedState{Running: true}, nil
}
func (unifiedRuntime) Observe(ctx context.Context, resourceUID string) (cloudruntime.ObservedState, error) {
	return cloudruntime.ObservedState{Running: true}, nil
}
func (unifiedRuntime) Delete(ctx context.Context, resourceUID string) error { return nil }
func (unifiedRuntime) Logs(ctx context.Context, resourceUID string, lines int) ([]string, error) {
	return nil, nil
}

// newKeyVaultUnifiedEnv builds a server whose resources service carries the real
// security/keyvault provider and whose data plane is backed by the canonical DB
// repository, both sharing the same store and secrets service.
func newKeyVaultUnifiedEnv(t *testing.T) *testEnv {
	t.Helper()
	t.Setenv("MINICLOUD_OIDC_ALLOW_LOOPBACK", "1")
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
	key, _ := secrets.LoadOrCreateKey(filepath.Join(dir, "k.key"))
	secSvc, _ := secrets.NewService(st, key)
	vaultSvc, _ := vault.NewService(st, key)
	transitSvc, _ := transit.NewService(st, key)
	mfaSvc := mfa.NewService(st, secSvc)
	setSvc := settings.NewService(st, secSvc)
	al := audit.NewLogger(st)
	ops := operations.NewManager(st, al)
	cat := catalog.NewRegistry()
	rsvc := resources.NewService(st, cat, ops, al, quota.NewService(st))
	if err := providers.RegisterAll(cat, rsvc, unifiedRuntime{}, secSvc, st, dir); err != nil {
		t.Fatal(err)
	}
	tokSvc := auth.NewTokenService(st)
	srv, err := New(Config{StateDir: dir}, Deps{Store: st, Settings: setSvc, Secrets: secSvc, Vault: vaultSvc, Transit: transitSvc, MFA: mfaSvc, Audit: al, Auth: &auth.Chain{Tokens: tokSvc}, Tokens: tokSvc, Catalog: cat, Quota: quota.NewService(st), Ops: ops, Resources: rsvc})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	t.Cleanup(srv.Close)
	tu, _ := domain.NewUID()
	ten := domain.Tenant{UID: tu, Name: "acme"}
	if err := st.CreateTenant(ctx, ten); err != nil {
		t.Fatal(err)
	}
	owner, _ := st.UpsertUserBySubject(ctx, tu, "owner", "o@example.test", "Owner", nil)
	ra1, _ := domain.NewUID()
	_ = st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: ra1, PrincipalUID: owner.UID, Role: "owner", ScopeType: "tenant", ScopeUID: tu, TenantUID: tu})
	ot, _, _ := tokSvc.Generate(ctx, owner.UID, time.Hour)
	return &testEnv{t: t, st: st, srv: srv, ts: ts, ten: ten, ownerToken: ot, sec: secSvc}
}

func createVaultResourceUnified(t *testing.T, e *testEnv, vaultUID, vaultName string) domain.Resource {
	t.Helper()
	ctx := context.Background()
	pu, _ := domain.NewUID()
	gu, _ := domain.NewUID()
	if err := e.st.CreateProject(ctx, domain.Project{UID: pu, TenantUID: e.ten.UID, Name: "prod"}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"}); err != nil {
		t.Fatal(err)
	}
	res := domain.Resource{
		UID: vaultUID, ID: domain.CanonicalResourceID(e.ten.Name, "prod", "data", "security", "keyvault", vaultName),
		Name: vaultName, Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: e.ten.Name, TenantUID: e.ten.UID, Project: "prod", ProjectUID: pu,
		ResourceGroup: "data", GroupUID: gu, Location: "local", Plan: "standard",
	}
	if err := e.st.CreateResource(ctx, res); err != nil {
		t.Fatal(err)
	}
	return res
}

func TestKeyVaultUnifiedProviderAndDataPlaneShareRepository(t *testing.T) {
	e := newKeyVaultUnifiedEnv(t)
	ctx := context.Background()
	const vaultName = "orders"
	vaultUID, _ := domain.NewUID()
	res := createVaultResourceUnified(t, e, vaultUID, vaultName)
	base := "/api/v1/keyvault/" + vaultName

	// Provider put-secret is visible through the data plane.
	if _, err := e.srv.deps.Resources.ActionWithParams(ctx, mustUID(t, e), res, "put-secret", map[string]any{"name": "db-pass", "value": "provider-secret-value"}, ""); err != nil {
		t.Fatalf("provider put-secret: %v", err)
	}
	st, raw, _ := keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/db-pass?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusOK || keyVaultDecode[keyvault.SecretBundle](t, raw).Value != "provider-secret-value" {
		t.Fatalf("provider secret not visible via data plane: %d %s", st, raw)
	}

	// Data plane PUT is visible to the provider through the canonical ref.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodPut, base+"/secrets/db-pass?api-version=7.4", e.ownerToken, map[string]any{"value": "dataplane-secret-value"}, nil)
	if st != http.StatusOK {
		t.Fatalf("data plane put: %d %s", st, raw)
	}
	plain, err := e.sec.Reveal(ctx, e.ten.UID, "secret://"+vaultUID+"/db-pass")
	if err != nil || string(plain) != "dataplane-secret-value" {
		t.Fatalf("data plane secret not visible to provider ref: %q err=%v", plain, err)
	}

	// Versions list shows both versions; ETag tracks the current version.
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/db-pass/versions?api-version=7.4", e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("versions: %d %s", st, raw)
	}
	list := keyVaultDecode[keyvault.SecretListResult](t, raw)
	if len(list.Value) != 2 {
		t.Fatalf("versions count=%d want 2", len(list.Value))
	}

	// No snapshot file is written after migration to the canonical repository.
	matches, _ := filepath.Glob(filepath.Join(e.srv.cfg.StateDir, "keyvault", "*.snapshot.json"))
	if len(matches) != 0 {
		t.Fatalf("snapshot files still written after migration: %v", matches)
	}
	if _, err := os.Stat(filepath.Join(e.srv.cfg.StateDir, "keyvault.key")); !os.IsNotExist(err) {
		t.Fatalf("keyvault.key still written after migration: %v", err)
	}

	// Provider delete-secret removes the secret from both planes.
	if _, err := e.srv.deps.Resources.ActionWithParams(ctx, mustUID(t, e), res, "delete-secret", map[string]any{"name": "db-pass"}, ""); err != nil {
		t.Fatalf("provider delete-secret: %v", err)
	}
	st, raw, _ = keyVaultRawRequest(t, e, http.MethodGet, base+"/secrets/db-pass?api-version=7.4", e.ownerToken, nil, nil)
	if st == http.StatusOK || strings.Contains(string(raw), "dataplane-secret-value") {
		t.Fatalf("deleted secret still served: %d %s", st, raw)
	}
}
