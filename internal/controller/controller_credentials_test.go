package controller

import (
	"context"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/resources"
)

func TestRunOnceCleansExpiredCredentialsIdempotently(t *testing.T) {
	ctx := context.Background()
	broker, st, sec := newCleanupTestBroker(t)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	expired := domain.CredentialLease{
		UID: "lease-expired", TenantUID: "ten-1", ResourceUID: "res-1", Username: "app",
		ExpiresAt: now.Add(-time.Minute), SecretRef: "secret://credentials/lease-expired",
		Status: domain.CredentialLeaseStatusActive, CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour),
	}
	live := domain.CredentialLease{
		UID: "lease-live", TenantUID: "ten-1", ResourceUID: "res-1", Username: "reader",
		ExpiresAt: now.Add(time.Hour), SecretRef: "secret://credentials/lease-live",
		Status: domain.CredentialLeaseStatusActive, CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour),
	}
	for _, lease := range []domain.CredentialLease{expired, live} {
		if err := st.CreateCredentialLease(ctx, lease); err != nil {
			t.Fatal(err)
		}
	}

	al := audit.NewLogger(st)
	ops := operations.NewManager(st, al)
	cat := catalog.NewRegistry()
	rsvc := resources.NewService(st, cat, ops, al, quota.NewService(st))
	rsvc.RegisterProvider("db", "postgresql", &testProvider{healthy: true})
	eng := New(Deps{Store: st, Audit: al, Ops: ops, Resources: rsvc, Catalog: cat, Credentials: broker})

	report, err := eng.RunOnce(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.CredentialsCleaned != 1 {
		t.Fatalf("credentials cleaned=%d report=%+v", report.CredentialsCleaned, report)
	}
	got, err := st.GetCredentialLease(ctx, expired.UID)
	if err != nil || got.Status != domain.CredentialLeaseStatusRevoked {
		t.Fatalf("expired lease=%+v err=%v", got, err)
	}
	liveLease, err := st.GetCredentialLease(ctx, live.UID)
	if err != nil || liveLease.Status != domain.CredentialLeaseStatusActive {
		t.Fatalf("live lease=%+v err=%v", liveLease, err)
	}
	deleted := sec.snapshot()
	if len(deleted) != 1 || deleted[0] != "ten-1:"+expired.SecretRef {
		t.Fatalf("deleted secrets=%v", deleted)
	}

	// Running the controller loop again is idempotent.
	report, err = eng.RunOnce(ctx, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if report.CredentialsCleaned != 0 {
		t.Fatalf("second cleanup count=%d want=0", report.CredentialsCleaned)
	}
	if deleted := sec.snapshot(); len(deleted) != 1 {
		t.Fatalf("second cleanup deleted more secrets: %v", deleted)
	}
}

func TestRunOnceDefaultCredentialCleanupUsesStore(t *testing.T) {
	ctx := context.Background()
	_, st, _ := newCleanupTestBroker(t)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	lease := domain.CredentialLease{
		UID: "lease-default", TenantUID: "ten-default", ResourceUID: "res-default", Username: "app",
		ExpiresAt: now.Add(-time.Minute), SecretRef: "secret://credentials/lease-default",
		Status: domain.CredentialLeaseStatusActive, CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour),
	}
	if err := st.CreateCredentialLease(ctx, lease); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSecret(ctx, domain.Secret{
		UID: "sec-default", TenantUID: lease.TenantUID, ScopeUID: lease.ResourceUID,
		Ref: lease.SecretRef, Version: 1, Ciphertext: []byte("ciphertext"), Nonce: []byte("nonce"),
	}); err != nil {
		t.Fatal(err)
	}
	al := audit.NewLogger(st)
	ops := operations.NewManager(st, al)
	cat := catalog.NewRegistry()
	rsvc := resources.NewService(st, cat, ops, al, quota.NewService(st))
	rsvc.RegisterProvider("db", "postgresql", &testProvider{healthy: true})
	eng := New(Deps{Store: st, Audit: al, Ops: ops, Resources: rsvc, Catalog: cat})

	report, err := eng.RunOnce(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.CredentialsCleaned != 1 {
		t.Fatalf("credentials cleaned=%d report=%+v", report.CredentialsCleaned, report)
	}
	got, err := st.GetCredentialLease(ctx, lease.UID)
	if err != nil || got.Status != domain.CredentialLeaseStatusRevoked {
		t.Fatalf("lease=%+v err=%v", got, err)
	}
	if _, err := st.GetSecretForTenant(ctx, lease.TenantUID, lease.SecretRef); err == nil {
		t.Fatal("expired credential secret was not deleted")
	}
}
