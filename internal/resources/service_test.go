package resources

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/store"
)

type fakeProvider struct {
	fail           bool
	replace        bool
	backupPath     string
	deleted        []string
	deprovisionErr error
	deprovisions   []string
	actionDelay    time.Duration
	actionActive   atomic.Int32
	actionMax      atomic.Int32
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
func (f *fakeProvider) Deprovision(ctx context.Context, r domain.Resource) error {
	f.deprovisions = append(f.deprovisions, r.UID)
	return f.deprovisionErr
}

func (f *fakeProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	active := f.actionActive.Add(1)
	for {
		seen := f.actionMax.Load()
		if active <= seen || f.actionMax.CompareAndSwap(seen, active) {
			break
		}
	}
	if f.actionDelay > 0 {
		time.Sleep(f.actionDelay)
	}
	f.actionActive.Add(-1)
	switch action {
	case "backup":
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}, map[string]any{"port": 5432, "lastBackup": f.backupPath}, map[string]string{"password": "secret://orders/password"}, nil
	case "delete-backup":
		f.deleted = append(f.deleted, params["backupPath"].(string))
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}, map[string]any{"port": 5432}, map[string]string{"password": "secret://orders/password"}, nil
	default:
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}, map[string]any{"port": 5432}, map[string]string{"password": "secret://orders/password"}, nil
	}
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
	tu, _ := domain.NewUID()
	pu, _ := domain.NewUID()
	gu, _ := domain.NewUID()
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
	lu, _ := domain.NewUID()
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

func TestResourceBackupServiceCreateAndDelete(t *testing.T) {
	ctx := context.Background()
	svc, st := setup(t)
	fp := &fakeProvider{backupPath: "/var/lib/minicloud/backups/orders/latest.tar.gz"}
	svc.RegisterProvider("db", "postgresql", fp)
	ten, _ := st.GetTenant(ctx, "acme")
	proj, _ := st.GetProject(ctx, ten.UID, "prod")
	rg, _ := st.GetResourceGroup(ctx, proj.UID, "data")
	des := domain.Resource{Name: "orders", Provider: "db", Type: "postgresql", TenantUID: ten.UID, ProjectUID: proj.UID, GroupUID: rg.UID, Plan: "small", Spec: []byte(`{"storageGb":10}`)}
	r, op, err := svc.Create(ctx, "u1", ten.Name, proj.Name, rg.Name, des, "idem-b")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RunOperation(ctx, op.UID); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetResource(ctx, r.UID)

	backup, bop, err := svc.CreateBackup(ctx, "u1", got, "idem-bk")
	if err != nil {
		t.Fatal(err)
	}
	if backup.UID == "" || backup.ResourceUID != got.UID || backup.Path != fp.backupPath || backup.OperationUID != bop.UID {
		t.Fatalf("backup=%+v op=%+v", backup, bop)
	}
	if bop.Status != domain.OpSucceeded {
		t.Fatalf("op=%+v", bop)
	}
	// The path does not exist in this test, so size is tolerated as 0.
	if backup.SizeBytes != 0 {
		t.Fatalf("size=%d", backup.SizeBytes)
	}

	list, err := st.ListResourceBackups(ctx, got.UID)
	if err != nil || len(list) != 1 || list[0].UID != backup.UID {
		t.Fatalf("list=%+v err=%v", list, err)
	}

	if err := svc.DeleteBackup(ctx, "u1", got, backup.UID); err != nil {
		t.Fatal(err)
	}
	if len(fp.deleted) != 1 || fp.deleted[0] != fp.backupPath {
		t.Fatalf("deleted=%v", fp.deleted)
	}
	if _, err := st.GetResourceBackup(ctx, backup.UID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("after delete err=%v", err)
	}
	if err := svc.DeleteBackup(ctx, "u1", got, backup.UID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("double delete err=%v", err)
	}
}

func TestDeleteDeprovisionsAndRetainsOnFailure(t *testing.T) {
	ctx := context.Background()
	svc, st := setup(t)
	fp := &fakeProvider{deprovisionErr: errors.New("runtime busy")}
	svc.RegisterProvider("db", "postgresql", fp)
	ten, _ := st.GetTenant(ctx, "acme")
	proj, _ := st.GetProject(ctx, ten.UID, "prod")
	rg, _ := st.GetResourceGroup(ctx, proj.UID, "data")
	des := domain.Resource{Name: "orders", Provider: "db", Type: "postgresql", TenantUID: ten.UID, ProjectUID: proj.UID, GroupUID: rg.UID, Plan: "small", Spec: []byte(`{"storageGb":10}`)}
	r, op, err := svc.Create(ctx, "u1", ten.Name, proj.Name, rg.Name, des, "idem-dep")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RunOperation(ctx, op.UID); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetResource(ctx, r.UID)
	delOp, err := svc.Delete(ctx, "u1", got, "del-dep-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RunOperation(ctx, delOp.UID); err == nil {
		t.Fatal("delete succeeded despite deprovision failure")
	}
	if len(fp.deprovisions) != 1 {
		t.Fatalf("deprovisions=%v", fp.deprovisions)
	}
	if _, err := st.GetResource(ctx, r.UID); err != nil {
		t.Fatalf("resource removed after failed deprovision: %v", err)
	}
	fp.deprovisionErr = nil
	delOp2, err := svc.Delete(ctx, "u1", got, "del-dep-2")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RunOperation(ctx, delOp2.UID); err != nil {
		t.Fatal(err)
	}
	if len(fp.deprovisions) != 2 {
		t.Fatalf("deprovisions=%v", fp.deprovisions)
	}
	if _, err := st.GetResource(ctx, r.UID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("resource still present after successful delete: %v", err)
	}
}

func TestInterruptedActionDoesNotApply(t *testing.T) {
	ctx := context.Background()
	svc, st := setup(t)
	fp := &fakeProvider{}
	svc.RegisterProvider("db", "postgresql", fp)
	ten, _ := st.GetTenant(ctx, "acme")
	proj, _ := st.GetProject(ctx, ten.UID, "prod")
	rg, _ := st.GetResourceGroup(ctx, proj.UID, "data")
	des := domain.Resource{Name: "orders", Provider: "db", Type: "postgresql", TenantUID: ten.UID, ProjectUID: proj.UID, GroupUID: rg.UID, Plan: "small", Spec: []byte(`{"storageGb":10}`)}
	r, op, err := svc.Create(ctx, "u1", ten.Name, proj.Name, rg.Name, des, "idem-act")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RunOperation(ctx, op.UID); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetResource(ctx, r.UID)
	actionOp, _, err := svc.ops.Create(ctx, domain.Operation{
		TargetUID: got.UID, TargetKind: "resource", TargetID: got.ID, ProjectUID: got.ProjectUID,
		Kind: "Action:restore", Status: domain.OpPending, TargetGeneration: got.Generation, Actor: "u1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RunOperation(ctx, actionOp.UID); err == nil {
		t.Fatal("interrupted action operation unexpectedly succeeded")
	}
	current, err := st.GetOperation(ctx, actionOp.UID)
	if err != nil || current.Status != domain.OpFailed {
		t.Fatalf("operation status=%v err=%v", current.Status, err)
	}
}

func TestResourceActionsOnSameResourceAreSerialized(t *testing.T) {
	ctx := context.Background()
	svc, st := setup(t)
	ten, _ := st.GetTenant(ctx, "acme")
	proj, _ := st.GetProject(ctx, ten.UID, "prod")
	rg, _ := st.GetResourceGroup(ctx, proj.UID, "data")
	fp := &fakeProvider{actionDelay: 150 * time.Millisecond}
	svc.RegisterProvider("db", "postgresql", fp)
	des := domain.Resource{Name: "orders", Provider: "db", Type: "postgresql", TenantUID: ten.UID, ProjectUID: proj.UID, GroupUID: rg.UID, Plan: "small", Spec: []byte(`{"storageGb":10}`)}
	r, op, err := svc.Create(ctx, "u1", ten.Name, proj.Name, rg.Name, des, "idem-keyvault")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RunOperation(ctx, op.UID); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _ = svc.ActionWithParams(ctx, "u1", r, "put-secret", map[string]any{"name": "s", "value": "v"}, "act-"+string(rune('a'+i)))
		}(i)
	}
	wg.Wait()
	if got := fp.actionMax.Load(); got != 1 {
		t.Fatalf("actions ran concurrently: max active=%d", got)
	}
}
