package controller

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/audit"
	"github.com/philipota/arp-homelab/cloud/internal/catalog"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/operations"
	"github.com/philipota/arp-homelab/cloud/internal/quota"
	"github.com/philipota/arp-homelab/cloud/internal/resources"
	"github.com/philipota/arp-homelab/cloud/internal/secrets"
	"github.com/philipota/arp-homelab/cloud/internal/settings"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

type testProvider struct {
	healthy     bool
	applyCount  int
	backupCount int
}

func (p *testProvider) PlanUpdate(cur, des domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}
func (p *testProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	p.applyCount++
	p.healthy = true
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, map[string]any{"port": 5432}, map[string]string{}, nil
}
func (p *testProvider) Observe(ctx context.Context, r domain.Resource) (domain.ResourceStatus, error) {
	if p.healthy {
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, ObservedGeneration: r.Generation, Health: "Healthy"}, nil
	}
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningFailed, Health: "Degraded"}, nil
}
func (p *testProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	if action != "backup" {
		return domain.ResourceStatus{}, nil, nil, errors.New("unsupported")
	}
	p.backupCount++
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, map[string]any{"lastBackup": "/backup.tar.gz"}, map[string]string{}, nil
}

func TestEngineAutoProcessesOpsHealsDriftAndBacksUp(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, _ := secrets.LoadOrCreateKey(filepath.Join(dir, "key"))
	sec, _ := secrets.NewService(st, key)
	setSvc := settings.NewService(st, sec)
	al := audit.NewLogger(st)
	ops := operations.NewManager(st, al)
	cat := catalog.NewRegistry()
	_ = cat.Register(catalog.ResourceType{Provider: "db", Kind: "postgresql", Name: "PG", Plans: []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 64, StorageGB: 1}}, Actions: []string{"backup", "restart"}})
	rt := &testProvider{healthy: false}
	rsvc := resources.NewService(st, cat, ops, al, quota.NewService(st))
	rsvc.RegisterProvider("db", "postgresql", rt)
	tu, _ := domain.NewUID()
	pu, _ := domain.NewUID()
	gu, _ := domain.NewUID()
	_ = st.CreateTenant(ctx, domain.Tenant{UID: tu, Name: "acme"})
	_ = st.CreateProject(ctx, domain.Project{UID: pu, TenantUID: tu, Name: "prod"})
	_ = st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"})
	_, op, err := rsvc.Create(ctx, "u1", "acme", "prod", "data", domain.Resource{Name: "orders", Provider: "db", Type: "postgresql", TenantUID: tu, ProjectUID: pu, GroupUID: gu, Plan: "small", Spec: json.RawMessage(`{"storageGb":1}`)}, "create-1")
	if err != nil {
		t.Fatal(err)
	}
	eng := New(Deps{Store: st, Settings: setSvc, Audit: al, Ops: ops, Resources: rsvc, Catalog: cat})
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	report, err := eng.RunOnce(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.PendingProcessed != 1 || rt.applyCount != 1 || report.Backups != 1 || rt.backupCount != 1 {
		t.Fatalf("report=%+v apply=%d backup=%d", report, rt.applyCount, rt.backupCount)
	}
	_ = op
	// Same day duplicate backup is prevented by idempotency; drift is healed.
	rt.healthy = false
	report, err = eng.RunOnce(ctx, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if rt.applyCount != 2 || rt.backupCount != 1 {
		t.Fatalf("heal apply=%d backup=%d report=%+v", rt.applyCount, rt.backupCount, report)
	}
	// Next day triggers auto backup again.
	report, err = eng.RunOnce(ctx, now.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if rt.backupCount != 2 || report.Backups != 1 {
		t.Fatalf("next day backup=%d report=%+v", rt.backupCount, report)
	}
}

func TestEngineOnlyLeaderProcessesWork(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := "file:" + filepath.Join(dir, "state.db")
	stA, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer stA.Close()
	stB, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer stB.Close()
	if err := stA.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := stB.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	engA := New(Deps{Store: stA})
	engB := New(Deps{Store: stB})
	// Empty deps but lease acquisition happens before work; verify B is follower.
	if _, err := engA.deps.Store.AcquireLease(ctx, engA.leaseName, engA.holder, time.Minute, now); err != nil {
		t.Fatal(err)
	}
	if engA.leaseName != engB.leaseName || engA.holder == engB.holder {
		t.Fatalf("engine identity invalid: %+v %+v", engA, engB)
	}
	// B cannot steal A's live lease.
	ok, err := stB.AcquireLease(ctx, "minicloud-controller", engB.holder, time.Minute, now)
	if err != nil || ok {
		t.Fatalf("follower acquired lease ok=%v err=%v", ok, err)
	}
	// B takes over after expiry.
	ok, err = stB.AcquireLease(ctx, "minicloud-controller", engB.holder, time.Minute, now.Add(2*time.Minute))
	if err != nil || !ok {
		t.Fatalf("follower takeover ok=%v err=%v", ok, err)
	}
}

func TestEngineRecoversExpiredRunningOperation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, _ := secrets.LoadOrCreateKey(filepath.Join(dir, "key"))
	sec, _ := secrets.NewService(st, key)
	setSvc := settings.NewService(st, sec)
	al := audit.NewLogger(st)
	ops := operations.NewManager(st, al)
	cat := catalog.NewRegistry()
	_ = cat.Register(catalog.ResourceType{Provider: "db", Kind: "postgresql", Name: "PG", Plans: []catalog.Plan{{Name: "small", CPUMillicores: 100, MemoryMB: 64, StorageGB: 1}}})
	rt := &testProvider{healthy: false}
	rsvc := resources.NewService(st, cat, ops, al, quota.NewService(st))
	rsvc.RegisterProvider("db", "postgresql", rt)
	tu, _ := domain.NewUID()
	pu, _ := domain.NewUID()
	gu, _ := domain.NewUID()
	_ = st.CreateTenant(ctx, domain.Tenant{UID: tu, Name: "acme"})
	_ = st.CreateProject(ctx, domain.Project{UID: pu, TenantUID: tu, Name: "prod"})
	_ = st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"})
	_, op, err := rsvc.Create(ctx, "u1", "acme", "prod", "data", domain.Resource{Name: "orders", Provider: "db", Type: "postgresql", TenantUID: tu, ProjectUID: pu, GroupUID: gu, Plan: "small", Spec: json.RawMessage(`{"storageGb":1}`)}, "create-1")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	expired := now.Add(-time.Minute)
	if err := st.CreateOperation(ctx, domain.Operation{UID: "crashed", TargetUID: op.TargetUID, TargetKind: "resource", TargetID: op.TargetID, ProjectUID: pu, Kind: "Reconcile", Status: domain.OpRunning, LeaseOwner: "dead-node", LeaseExpiresAt: &expired, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	eng := New(Deps{Store: st, Settings: setSvc, Audit: al, Ops: ops, Resources: rsvc, Catalog: cat})
	report, err := eng.RunOnce(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.PendingProcessed != 2 || rt.applyCount < 1 {
		t.Fatalf("report=%+v apply=%d", report, rt.applyCount)
	}
}
