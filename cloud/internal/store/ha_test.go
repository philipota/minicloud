package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func TestLogicalBackupRoundTripSQLite(t *testing.T) {
	ctx := context.Background()
	src := openTest(t)
	tu, _ := domain.NewUID()
	pu, _ := domain.NewUID()
	gu, _ := domain.NewUID()
	if err := src.CreateTenant(ctx, domain.Tenant{UID: tu, Name: "acme"}); err != nil {
		t.Fatal(err)
	}
	if err := src.CreateProject(ctx, domain.Project{UID: pu, TenantUID: tu, Name: "prod"}); err != nil {
		t.Fatal(err)
	}
	if err := src.CreateResourceGroup(ctx, domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"}); err != nil {
		t.Fatal(err)
	}
	ru, _ := domain.NewUID()
	if err := src.CreateResource(ctx, domain.Resource{UID: ru, ID: "acme/prod/data/db/postgresql/orders", Name: "orders", Provider: "db", Type: "postgresql", APIVersion: "v1", Tenant: "acme", TenantUID: tu, Project: "prod", ProjectUID: pu, ResourceGroup: "data", GroupUID: gu, Location: "local", Plan: "small", Spec: json.RawMessage(`{"storageGb":10}`)}); err != nil {
		t.Fatal(err)
	}
	if err := src.SaveSetting(ctx, domain.Setting{Section: "test", Value: []byte(`{"a":1}`), UpdatedBy: "u"}); err != nil {
		t.Fatal(err)
	}
	if err := src.PutAuthFlow(ctx, "k", "raw", []byte(`{"x":1}`), time.Now().UTC().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "logical.json")
	if err := src.ExportLogicalFile(ctx, dest); err != nil {
		t.Fatal(err)
	}
	dst := openTest(t)
	if err := dst.ImportLogicalFile(ctx, dest); err != nil {
		t.Fatal(err)
	}
	got, err := dst.GetResource(ctx, ru)
	if err != nil || got.Name != "orders" || !strings.Contains(string(got.Spec), "storageGb") {
		t.Fatalf("resource=%+v err=%v", got, err)
	}
	st, err := dst.GetSetting(ctx, "test")
	if err != nil || !strings.Contains(string(st.Value), `"a"`) {
		t.Fatalf("setting=%+v err=%v", st, err)
	}
	ten, err := dst.GetTenant(ctx, tu)
	if err != nil || ten.Name != "acme" {
		t.Fatalf("tenant=%+v err=%v", ten, err)
	}
	if _, err := dst.ConsumeAuthFlow(ctx, "k", "raw"); err != nil {
		t.Fatal(err)
	}
}

func TestOperationClaimAtomicAcrossProcesses(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	a, _ := Open("file:" + path)
	defer a.Close()
	b, _ := Open("file:" + path)
	defer b.Close()
	_ = a.Migrate(ctx)
	_ = b.Migrate(ctx)
	uid, _ := domain.NewUID()
	op := domain.Operation{UID: uid, Kind: "Create", Status: domain.OpPending, Actor: "u", CreatedAt: time.Now().UTC()}
	if err := a.CreateOperation(ctx, op); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	okA, errA := a.ClaimOperation(ctx, uid, "node-a", time.Minute, now)
	okB, errB := b.ClaimOperation(ctx, uid, "node-b", time.Minute, now)
	if errA != nil || errB != nil || !okA || okB {
		t.Fatalf("claim a=%v/%v b=%v/%v", okA, errA, okB, errB)
	}
	okB, err := b.ClaimOperation(ctx, uid, "node-b", time.Minute, now.Add(2*time.Minute))
	if err != nil || !okB {
		t.Fatalf("stale claim=%v err=%v", okB, err)
	}
}

func TestSetupTokenSingleUseAcrossProcesses(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	a, _ := Open("file:" + path)
	defer a.Close()
	b, _ := Open("file:" + path)
	defer b.Close()
	_ = a.Migrate(ctx)
	_ = b.Migrate(ctx)
	if err := a.EnsureSetupToken(ctx, "secret-token", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	okA, errA := a.ConsumeSetupToken(ctx, "secret-token", time.Now().UTC())
	okB, errB := b.ConsumeSetupToken(ctx, "secret-token", time.Now().UTC())
	if errA != nil || errB != nil || !okA || okB {
		t.Fatalf("setup a=%v/%v b=%v/%v", okA, errA, okB, errB)
	}
}
