package server

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/mfa"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/settings"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/transit"
	"github.com/philipota/minicloud/internal/vault"
)

// rotationTestRestarter records restarts issued through the runtime.Restarter
// capability wired into the server rotation scheduler.
type rotationTestRestarter struct {
	mu       sync.Mutex
	restarts int
}

func (r *rotationTestRestarter) Restart(context.Context, string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.restarts++
	return nil
}

func (r *rotationTestRestarter) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.restarts
}

// rotationTestProvider returns the reserved rotation restart marker from its
// rotate-secret action, mirroring the simple provider's env-only rotation.
type rotationTestProvider struct{ restart bool }

func (p *rotationTestProvider) PlanUpdate(cur, des domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}
func (p *rotationTestProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}, map[string]any{}, map[string]string{"password": "secret://orders/password"}, nil
}
func (p *rotationTestProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	out := map[string]any{}
	if action == "rotate-secret" && p.restart {
		out[resources.RotationRestartKey] = true
		out[resources.RotationSecretKey] = "password"
	}
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}, out, map[string]string{"password": "secret://orders/password"}, nil
}

func newRotationServer(t *testing.T, restart bool) (*Server, *store.Store, *rotationTestRestarter, *resources.Service) {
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
	key, _ := secrets.LoadOrCreateKey(filepath.Join(dir, "k.key"))
	secSvc, _ := secrets.NewService(st, key)
	vaultSvc, _ := vault.NewService(st, key)
	transitSvc, _ := transit.NewService(st, key)
	mfaSvc := mfa.NewService(st, secSvc)
	setSvc := settings.NewService(st, secSvc)
	al := audit.NewLogger(st)
	ops := operations.NewManager(st, al)
	cat := catalog.NewRegistry()
	_ = cat.Register(catalog.ResourceType{Provider: "db", Kind: "postgresql", Name: "PostgreSQL", Plans: []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 10}}})
	rsvc := resources.NewService(st, cat, ops, al, quota.NewService(st))
	rsvc.RegisterProvider("db", "postgresql", &rotationTestProvider{restart: restart})
	tokSvc := auth.NewTokenService(st)
	restarter := &rotationTestRestarter{}
	srv, err := New(Config{StateDir: dir}, Deps{Store: st, Settings: setSvc, Secrets: secSvc, Vault: vaultSvc, Transit: transitSvc, MFA: mfaSvc, Audit: al, Auth: &auth.Chain{Tokens: tokSvc}, Tokens: tokSvc, Catalog: cat, Quota: quota.NewService(st), Ops: ops, Resources: rsvc, Runtime: restarter})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	return srv, st, restarter, rsvc
}

// TestRotationSchedulerWiredAndReachable verifies the server constructs a
// rotation scheduler, wires it to the runtime Restarter capability, and the
// action layer reaches it so an env-only rotation restarts the unit exactly
// once (and a retry never restarts again).
func TestRotationSchedulerWiredAndReachable(t *testing.T) {
	srv, st, restarter, rsvc := newRotationServer(t, true)
	if srv.RotationScheduler() == nil {
		t.Fatal("rotation scheduler not constructed by New")
	}
	ctx := context.Background()
	tu, _ := domain.NewUID()
	_ = st.CreateTenant(ctx, domain.Tenant{UID: tu, Name: "acme"})
	pu, _ := domain.NewUID()
	_ = st.CreateProject(ctx, domain.Project{UID: pu, TenantUID: tu, Name: "prod"})
	gu, _ := domain.NewUID()
	_ = st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"})
	des := domain.Resource{Name: "orders", Provider: "db", Type: "postgresql", TenantUID: tu, ProjectUID: pu, GroupUID: gu, Plan: "small", Spec: []byte(`{"storageGb":10}`)}
	r, op, err := rsvc.Create(ctx, "owner", "acme", "prod", "data", des, "idem-create")
	if err != nil {
		t.Fatal(err)
	}
	if err := rsvc.RunOperation(ctx, op.UID); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetResource(ctx, r.UID)

	if _, err := rsvc.ActionWithParams(ctx, "owner", got, "rotate-secret", map[string]any{"name": "password"}, "idem-rot-1"); err != nil {
		t.Fatal(err)
	}
	if n := restarter.count(); n != 1 {
		t.Fatalf("restarts=%d want 1", n)
	}
	// Retry the same idempotency key: the operation is not re-run and the
	// scheduler must not restart a second time.
	if _, err := rsvc.ActionWithParams(ctx, "owner", got, "rotate-secret", map[string]any{"name": "password"}, "idem-rot-1"); err != nil {
		t.Fatal(err)
	}
	if n := restarter.count(); n != 1 {
		t.Fatalf("restarts after retry=%d want 1", n)
	}
}
