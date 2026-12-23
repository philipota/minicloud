package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
)

func TestResourceBackupStoreCRUD(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, proj, rg := seedOrg(t, st)
	r := mkRes(t, ten, proj, rg, "orders")
	if err := st.CreateResource(ctx, r); err != nil {
		t.Fatal(err)
	}
	bUID, _ := domain.NewUID()
	opUID, _ := domain.NewUID()
	backup := domain.ResourceBackup{
		UID: bUID, TenantUID: ten.UID, ProjectUID: proj.UID, ResourceUID: r.UID,
		OperationUID: opUID, Path: "/var/lib/minicloud/backups/" + r.UID + "/x.tar.gz",
		SizeBytes: 1234, CreatedAt: time.Now().UTC(),
	}
	if err := st.CreateResourceBackup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	// operation UID is unique: a second row keyed by the same operation conflicts.
	dup, _ := domain.NewUID()
	if err := st.CreateResourceBackup(ctx, domain.ResourceBackup{
		UID: dup, TenantUID: ten.UID, ProjectUID: proj.UID, ResourceUID: r.UID,
		OperationUID: opUID, Path: "/other.tar.gz", SizeBytes: 0, CreatedAt: time.Now().UTC(),
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("dup operation uid err=%v", err)
	}
	got, err := st.GetResourceBackup(ctx, bUID)
	if err != nil || got.Path != backup.Path || got.SizeBytes != 1234 || got.ResourceUID != r.UID || got.OperationUID != opUID {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	byOp, err := st.GetResourceBackupByOperation(ctx, opUID)
	if err != nil || byOp.UID != bUID {
		t.Fatalf("byOp=%+v err=%v", byOp, err)
	}
	if _, err := st.GetResourceBackupByOperation(ctx, "missing-op"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("byOp missing err=%v", err)
	}
	list, err := st.ListResourceBackups(ctx, r.UID)
	if err != nil || len(list) != 1 || list[0].UID != bUID {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	other, err := st.ListResourceBackups(ctx, "other-resource-uid")
	if err != nil || len(other) != 0 {
		t.Fatalf("other list=%+v err=%v", other, err)
	}
	if err := st.DeleteResourceBackup(ctx, bUID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetResourceBackup(ctx, bUID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete err=%v", err)
	}
	if err := st.DeleteResourceBackup(ctx, bUID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("double delete err=%v", err)
	}
}
