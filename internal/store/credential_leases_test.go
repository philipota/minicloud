package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
)

func TestCredentialLeaseStoreCRUD(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	uid, _ := domain.NewUID()

	lease := domain.CredentialLease{
		UID: uid, TenantUID: "ten-1", ResourceUID: "res-1", Username: "app",
		ExpiresAt: now.Add(time.Minute), SecretRef: "secret://credentials/" + uid,
		Status: domain.CredentialLeaseStatusActive, CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateCredentialLease(ctx, lease); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetCredentialLease(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if got.UID != uid || got.TenantUID != lease.TenantUID || got.ResourceUID != lease.ResourceUID ||
		got.Username != lease.Username || !got.ExpiresAt.Equal(lease.ExpiresAt) ||
		got.SecretRef != lease.SecretRef || got.Status != domain.CredentialLeaseStatusActive ||
		!got.CreatedAt.Equal(lease.CreatedAt) || !got.UpdatedAt.Equal(lease.UpdatedAt) {
		t.Fatalf("got=%+v want=%+v", got, lease)
	}

	// UID is unique.
	dupWithOtherKey, _ := domain.NewUID()
	if err := st.CreateCredentialLease(ctx, domain.CredentialLease{
		UID: uid, TenantUID: "ten-2", ResourceUID: "res-2", Username: "other",
		ExpiresAt: now.Add(time.Minute), SecretRef: "secret://credentials/dup",
		Status: domain.CredentialLeaseStatusActive, CreatedAt: now, UpdatedAt: now,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("dup uid err=%v", err)
	}
	_ = dupWithOtherKey

	// Only one active lease per (resource, username).
	dupActive, _ := domain.NewUID()
	if err := st.CreateCredentialLease(ctx, domain.CredentialLease{
		UID: dupActive, TenantUID: "ten-1", ResourceUID: "res-1", Username: "app",
		ExpiresAt: now.Add(time.Minute), SecretRef: "secret://credentials/" + dupActive,
		Status: domain.CredentialLeaseStatusActive, CreatedAt: now, UpdatedAt: now,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("dup active err=%v", err)
	}

	// Another username on the same resource is allowed; status defaults to active.
	otherUID, _ := domain.NewUID()
	other := domain.CredentialLease{
		UID: otherUID, TenantUID: "ten-1", ResourceUID: "res-1", Username: "reader",
		ExpiresAt: now.Add(2 * time.Minute), SecretRef: "secret://credentials/" + otherUID,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateCredentialLease(ctx, other); err != nil {
		t.Fatal(err)
	}
	otherGot, err := st.GetCredentialLease(ctx, otherUID)
	if err != nil || otherGot.Status != domain.CredentialLeaseStatusActive {
		t.Fatalf("other=%+v err=%v", otherGot, err)
	}

	list, err := st.ListCredentialLeases(ctx, "res-1")
	if err != nil || len(list) != 2 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	if empty, err := st.ListCredentialLeases(ctx, "missing-resource"); err != nil || len(empty) != 0 {
		t.Fatalf("empty list=%+v err=%v", empty, err)
	}
	if _, err := st.GetCredentialLease(ctx, "missing-lease"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing get err=%v", err)
	}

	// Expired listing only returns active leases with expires_at <= now.
	expiredBefore, err := st.ListExpiredCredentialLeases(ctx, now)
	if err != nil || len(expiredBefore) != 0 {
		t.Fatalf("before expiry=%+v err=%v", expiredBefore, err)
	}
	expired, err := st.ListExpiredCredentialLeases(ctx, now.Add(90*time.Second))
	if err != nil || len(expired) != 1 || expired[0].UID != uid {
		t.Fatalf("expired=%+v err=%v", expired, err)
	}

	if err := st.RevokeCredentialLease(ctx, uid); err != nil {
		t.Fatal(err)
	}
	revoked, err := st.GetCredentialLease(ctx, uid)
	if err != nil || revoked.Status != domain.CredentialLeaseStatusRevoked || revoked.UpdatedAt.Before(now) {
		t.Fatalf("revoked=%+v err=%v", revoked, err)
	}
	// Revocation is idempotent.
	if err := st.RevokeCredentialLease(ctx, uid); err != nil {
		t.Fatalf("second revoke err=%v", err)
	}
	if err := st.RevokeCredentialLease(ctx, "missing-lease"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoke missing err=%v", err)
	}
	expired, err = st.ListExpiredCredentialLeases(ctx, now.Add(time.Hour))
	if err != nil || len(expired) != 1 || expired[0].UID != otherUID {
		t.Fatalf("expired after revoke=%+v err=%v", expired, err)
	}

	if err := st.DeleteCredentialLease(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetCredentialLease(ctx, uid); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete err=%v", err)
	}
	if err := st.DeleteCredentialLease(ctx, uid); !errors.Is(err, ErrNotFound) {
		t.Fatalf("double delete err=%v", err)
	}
}

func TestCredentialLeaseReissueAndRevokeCycle(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	now := time.Now().UTC()
	create := func(username string) domain.CredentialLease {
		t.Helper()
		uid, _ := domain.NewUID()
		lease := domain.CredentialLease{
			UID: uid, TenantUID: "ten-1", ResourceUID: "res-1", Username: username,
			ExpiresAt: now.Add(time.Minute), SecretRef: "secret://credentials/" + uid,
			Status: domain.CredentialLeaseStatusActive, CreatedAt: now, UpdatedAt: now,
		}
		if err := st.CreateCredentialLease(ctx, lease); err != nil {
			t.Fatal(err)
		}
		return lease
	}

	first := create("app")
	if err := st.RevokeCredentialLease(ctx, first.UID); err != nil {
		t.Fatal(err)
	}
	second := create("app")
	if err := st.RevokeCredentialLease(ctx, second.UID); err != nil {
		t.Fatalf("revoke reissued lease: %v", err)
	}
	got, err := st.GetCredentialLease(ctx, second.UID)
	if err != nil || got.Status != domain.CredentialLeaseStatusRevoked {
		t.Fatalf("reissued=%+v err=%v", got, err)
	}
	list, err := st.ListCredentialLeases(ctx, "res-1")
	if err != nil || len(list) != 1 || list[0].UID != second.UID {
		t.Fatalf("leases after cycle=%+v err=%v", list, err)
	}
}
