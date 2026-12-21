package operations

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/audit"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

func setup(t *testing.T) (*Manager, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, _ := store.Open("file:" + filepath.Join(dir, "s.db"))
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	_ = st.Migrate(ctx)
	return NewManager(st, audit.NewLogger(st)), st
}

func TestOperationLifecycleAndIdempotency(t *testing.T) {
	ctx := context.Background()
	m, _ := setup(t)
	op := domain.Operation{TargetUID: "res_1", TargetKind: "resource", ProjectUID: "p1", Kind: "Create", Status: domain.OpPending, Actor: "u1", IdempotencyKey: "key1"}
	created, isNew, err := m.Create(ctx, op)
	if err != nil || !isNew || created.UID == "" {
		t.Fatalf("create=%+v new=%v err=%v", created, isNew, err)
	}
	replay, isNew, err := m.Create(ctx, op)
	if err != nil || isNew || replay.UID != created.UID {
		t.Fatalf("replay=%+v new=%v err=%v", replay, isNew, err)
	}
	other := op
	other.IdempotencyKey = "key2"
	o2, isNew, _ := m.Create(ctx, other)
	if !isNew || o2.UID == created.UID {
		t.Fatal("different key should create")
	}
	if err := m.Transition(ctx, created.UID, domain.OpRunning, 10, ""); err != nil {
		t.Fatal(err)
	}
	if err := m.Transition(ctx, created.UID, domain.OpSucceeded, 100, ""); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Get(ctx, created.UID)
	if got.Status != domain.OpSucceeded || got.StartedAt == nil || got.FinishedAt == nil {
		t.Fatalf("got=%+v", got)
	}
	if err := m.Transition(ctx, created.UID, "bogus", 0, ""); err == nil {
		t.Fatal("invalid transition accepted")
	}
	list, err := m.List(ctx, "p1")
	if err != nil || len(list) != 2 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
}
