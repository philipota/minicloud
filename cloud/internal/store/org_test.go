package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	st, err := Open("file:" + filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestOrgHierarchyTenantScoped(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	t1uid, _ := domain.NewUID("tnt")
	t2uid, _ := domain.NewUID("tnt")
	if err := st.CreateTenant(ctx, domain.Tenant{UID: t1uid, Name: "acme"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTenant(ctx, domain.Tenant{UID: t2uid, Name: "globex"}); err != nil {
		t.Fatal(err)
	}
	p1uid, _ := domain.NewUID("prj")
	p2uid, _ := domain.NewUID("prj")
	if err := st.CreateProject(ctx, domain.Project{UID: p1uid, TenantUID: t1uid, Name: "prod"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateProject(ctx, domain.Project{UID: p2uid, TenantUID: t2uid, Name: "prod"}); err != nil {
		t.Fatalf("same name in other tenant: %v", err)
	}
	pdup, _ := domain.NewUID("prj")
	if err := st.CreateProject(ctx, domain.Project{UID: pdup, TenantUID: t1uid, Name: "prod"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate project err=%v", err)
	}
	got, err := st.GetProject(ctx, t1uid, "prod")
	if err != nil || got.UID != p1uid {
		t.Fatalf("get project by name = %+v err=%v", got, err)
	}
	if _, err := st.GetProject(ctx, t2uid, p1uid); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross tenant err=%v", err)
	}
	rgUid, _ := domain.NewUID("rg")
	if err := st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: rgUid, ProjectUID: p1uid, Name: "data"}); err != nil {
		t.Fatal(err)
	}
	rg, err := st.GetResourceGroup(ctx, p1uid, "data")
	if err != nil || rg.UID != rgUid {
		t.Fatalf("rg=%+v err=%v", rg, err)
	}
	var fk int
	if err := st.db.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("fk=%d err=%v", fk, err)
	}
	bad, _ := domain.NewUID("prj")
	if err := st.CreateProject(ctx, domain.Project{UID: bad, TenantUID: "tnt_missing", Name: "x"}); err == nil {
		t.Fatal("expected FK failure")
	}
}
