package resources

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/audit"
	"github.com/philipota/arp-homelab/cloud/internal/catalog"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/operations"
	"github.com/philipota/arp-homelab/cloud/internal/quota"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

type fakeProvider struct {
	fail    bool
	replace bool
}

func (f *fakeProvider) PlanUpdate(cur, des domain.Resource) (UpdateDecision, error) {
	return UpdateDecision{InPlace: !f.replace, Replace: f.replace}, nil
}
func (f *fakeProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	if f.fail {
		return domain.ResourceStatus{}, nil, nil, errors.New("boom")
	}
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}, map[string]any{"port": 5432}, map[string]string{"password": "secret://orders/password"}, nil
}

func setup(t *testing.T) (*Service, *store.Store) {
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
	tu, _ := domain.NewUID("tnt")
	pu, _ := domain.NewUID("prj")
	gu, _ := domain.NewUID("rg")
	_ = st.CreateTenant(ctx, domain.Tenant{UID: tu, Name: "acme"})
	_ = st.CreateProject(ctx, domain.Project{UID: pu, TenantUID: tu, Name: "prod"})
	_ = st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"})
	al := audit.NewLogger(st)
	om := operations.NewManager(st, al)
	cat := catalog.NewRegistry()
	_ = cat.Register(catalog.ResourceType{Provider: "db", Kind: "postgresql", Name: "PostgreSQL", Plans: []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 10}}})
	svc := NewService(st, cat, om, al, quota.NewService(st))
	svc.RegisterProvider("db", "postgresql", &fakeProvider{})
	return svc, st
}

func TestResourceLifecycleLocksReplaceAndStale(t *testing.T) {
	ctx := context.Background()
	svc, st := setup(t)
	des := domain.Resource{Name: "orders", Provider: "db", Type: "postgresql", TenantUID: "tnt_x", ProjectUID: "prj_x", GroupUID: "rg_x", Plan: "small", Spec: []byte(`{"storageGb":10}`)}
	// resolve real org from store
	ten, _ := st.GetTenant(ctx, "acme")
	proj, _ := st.GetProject(ctx, ten.UID, "prod")
	rg, _ := st.GetResourceGroup(ctx, proj.UID, "data")
	des.TenantUID, des.ProjectUID, des.GroupUID = ten.UID, proj.UID, rg.UID
	r, op, err := svc.Create(ctx, "u1", ten.Name, proj.Name, rg.Name, des, "idem1")
	if err != nil {
		t.Fatal(err)
	}
	if r.ETag != "1" || op.TargetGeneration != 1 {
		t.Fatalf("r=%+v op=%+v", r, op)
	}
	if err := svc.RunOperation(ctx, op.UID); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetResource(ctx, r.UID)
	if got.Status.ProvisioningState != domain.ProvisioningSucceeded || got.Outputs["port"].(float64) != 5432 {
		t.Fatalf("got=%+v", got)
	}
	// update with replace required
	svc.RegisterProvider("db", "postgresql", &fakeProvider{replace: true})
	if _, _, err := svc.Update(ctx, "u1", got, domain.Resource{Spec: []byte(`{"storageGb":20}`), Plan: "small"}, false, "idem2"); !errors.Is(err, ErrReplacementRequired) {
		t.Fatalf("replace err=%v", err)
	}
	upd, op2, err := svc.Update(ctx, "u1", got, domain.Resource{Spec: []byte(`{"storageGb":20}`), Plan: "small"}, true, "idem2")
	if err != nil || upd.Generation != 2 {
		t.Fatalf("upd=%+v op=%+v err=%v", upd, op2, err)
	}
	// lock blocks update/delete
	lu, _ := domain.NewUID("lck")
	_ = st.CreateLock(ctx, domain.ResourceLock{UID: lu, ScopeType: "resource", ScopeUID: r.UID, Name: "keep", Kind: "CanNotDelete"})
	if _, err := svc.Delete(ctx, "u1", upd, "del1"); !errors.Is(err, ErrLocked) {
		t.Fatalf("delete lock err=%v", err)
	}
	_ = st.DeleteLock(ctx, "resource", r.UID, "keep")
	delOp, err := svc.Delete(ctx, "u1", upd, "del2")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RunOperation(ctx, delOp.UID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetResource(ctx, r.UID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("resource not deleted")
	}
}
