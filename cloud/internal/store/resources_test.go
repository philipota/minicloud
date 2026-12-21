package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func seedOrg(t *testing.T, st *Store) (domain.Tenant, domain.Project, domain.ResourceGroup) {
	t.Helper()
	ctx := context.Background()
	tu, _ := domain.NewUID("tnt")
	pu, _ := domain.NewUID("prj")
	gu, _ := domain.NewUID("rg")
	ten := domain.Tenant{UID: tu, Name: "acme"}
	proj := domain.Project{UID: pu, TenantUID: tu, Name: "prod"}
	rg := domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"}
	if err := st.CreateTenant(ctx, ten); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateResourceGroup(ctx, rg); err != nil {
		t.Fatal(err)
	}
	return ten, proj, rg
}

func mkRes(t *testing.T, ten domain.Tenant, proj domain.Project, rg domain.ResourceGroup, name string) domain.Resource {
	uid, _ := domain.NewUID("res")
	return domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, rg.Name, "db", "postgresql", name), Name: name,
		Provider: "db", Type: "postgresql", APIVersion: "v1", Tenant: ten.Name, TenantUID: ten.UID,
		Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: rg.Name, GroupUID: rg.UID,
		Location: "local", Plan: "small", Spec: json.RawMessage(`{"storageGb":10}`),
		Status: domain.ResourceStatus{ProvisioningState: domain.ProvisioningPending},
	}
}

func TestResourceStoreLifecycleAndStaleGeneration(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, proj, rg := seedOrg(t, st)
	r := mkRes(t, ten, proj, rg, "orders")
	if err := st.CreateResource(ctx, r); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetResourceByPath(ctx, ten.Name, proj.Name, rg.Name, "db", "postgresql", "orders")
	if err != nil || got.UID != r.UID || got.Generation != 1 {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	r2 := mkRes(t, ten, proj, rg, "orders")
	if err := st.CreateResource(ctx, r2); !errors.Is(err, ErrConflict) {
		t.Fatalf("dup err=%v", err)
	}
	upd, err := st.UpdateResourceDesired(ctx, got.UID, json.RawMessage(`{"storageGb":20}`), "small", map[string]string{"env": "prod"}, 1)
	if err != nil || upd.Generation != 2 || upd.ETag != "2" {
		t.Fatalf("upd=%+v err=%v", upd, err)
	}
	if _, err := st.UpdateResourceDesired(ctx, got.UID, json.RawMessage(`{}`), "small", nil, 1); !errors.Is(err, ErrStaleGeneration) {
		t.Fatalf("stale desired err=%v", err)
	}
	status := domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, ObservedGeneration: 1, Health: "Healthy"}
	if _, err := st.UpdateResourceObserved(ctx, got.UID, 1, status, map[string]any{"port": 5432}, map[string]string{"password": "secret://orders/password"}); !errors.Is(err, ErrStaleGeneration) {
		t.Fatalf("stale observed err=%v", err)
	}
	status.ObservedGeneration = 2
	obs, err := st.UpdateResourceObserved(ctx, got.UID, 2, status, map[string]any{"port": 5432}, map[string]string{"password": "secret://orders/password"})
	if err != nil || obs.Status.ProvisioningState != domain.ProvisioningSucceeded || obs.Outputs["port"].(float64) != 5432 {
		t.Fatalf("obs=%+v err=%v", obs, err)
	}
	if err := st.DeleteResource(ctx, got.UID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetResource(ctx, got.UID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete err=%v", err)
	}
}

func TestTwoTenantsSameResourceNamesAndScopedList(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	t1, p1, g1 := seedOrg(t, st)
	// second tenant
	tu, _ := domain.NewUID("tnt")
	pu, _ := domain.NewUID("prj")
	gu, _ := domain.NewUID("rg")
	t2 := domain.Tenant{UID: tu, Name: "globex"}
	p2 := domain.Project{UID: pu, TenantUID: tu, Name: "prod"}
	g2 := domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"}
	_ = st.CreateTenant(ctx, t2)
	_ = st.CreateProject(ctx, p2)
	_ = st.CreateResourceGroup(ctx, g2)
	if err := st.CreateResource(ctx, mkRes(t, t1, p1, g1, "orders")); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateResource(ctx, mkRes(t, t2, p2, g2, "orders")); err != nil {
		t.Fatalf("same names other tenant: %v", err)
	}
	list, err := st.ListResources(ctx, t1.UID, p1.UID, g1.UID)
	if err != nil || len(list) != 1 || list[0].TenantUID != t1.UID {
		t.Fatalf("list=%+v err=%v", list, err)
	}
}

func TestOperationsLocksAndAudit(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, proj, _ := seedOrg(t, st)
	opUid, _ := domain.NewUID("op")
	op := domain.Operation{UID: opUid, TargetUID: "res_x", TargetKind: "resource", ProjectUID: proj.UID, Kind: "Create", Status: domain.OpPending, Actor: "u1", IdempotencyKey: "k1"}
	if err := st.CreateOperation(ctx, op); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateOperation(ctx, domain.Operation{UID: mustUID(t, "op"), TargetUID: "res_x", TargetKind: "resource", ProjectUID: proj.UID, Kind: "Create", Status: domain.OpPending, Actor: "u1", IdempotencyKey: "k1"}); err == nil {
		t.Fatal("expected idempotency conflict")
	}
	gotOp, err := st.GetOperation(ctx, opUid)
	if err != nil || gotOp.Status != domain.OpPending {
		t.Fatalf("op=%+v err=%v", gotOp, err)
	}
	if err := st.UpdateOperationStatus(ctx, opUid, domain.OpSucceeded, 100, ""); err != nil {
		t.Fatal(err)
	}
	ops, err := st.ListOperations(ctx, proj.UID)
	if err != nil || len(ops) != 1 {
		t.Fatalf("ops=%+v err=%v", ops, err)
	}
	lockUid, _ := domain.NewUID("lck")
	lock := domain.ResourceLock{UID: lockUid, ScopeType: string(domain.ScopeResource), ScopeUID: "res_x", Name: "keep", Kind: "CanNotDelete"}
	if err := st.CreateLock(ctx, lock); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateLock(ctx, domain.ResourceLock{UID: mustUID(t, "lck"), ScopeType: string(domain.ScopeResource), ScopeUID: "res_x", Name: "keep", Kind: "ReadOnly"}); err == nil {
		t.Fatal("expected lock conflict")
	}
	locks, err := st.ListLocksFor(ctx, string(domain.ScopeResource), "res_x")
	if err != nil || len(locks) != 1 {
		t.Fatalf("locks=%+v err=%v", locks, err)
	}
	if err := st.DeleteLock(ctx, string(domain.ScopeResource), "res_x", "keep"); err != nil {
		t.Fatal(err)
	}
	auditUid, _ := domain.NewUID("aud")
	if err := st.AppendAudit(ctx, domain.AuditEvent{UID: auditUid, TenantUID: ten.UID, ProjectUID: proj.UID, ActorUID: "u1", Action: "resources.write", TargetUID: "res_x", Result: "ok", Details: map[string]any{"note": "no-secret"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendAudit(ctx, domain.AuditEvent{UID: mustUID(t, "aud"), TenantUID: "other", Action: "x", Result: "ok"}); err != nil {
		t.Fatal(err)
	}
	events, err := st.ListAudit(ctx, ten.UID, proj.UID, 10)
	if err != nil || len(events) != 1 || events[0].UID != auditUid {
		t.Fatalf("audit=%+v err=%v", events, err)
	}
}

func mustUID(t *testing.T, prefix string) string {
	u, err := domain.NewUID(prefix)
	if err != nil {
		t.Fatal(err)
	}
	return u
}
