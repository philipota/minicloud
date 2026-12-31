package credentials

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

// Compile-time check that the encrypted secrets service satisfies SecretStore.
var _ SecretStore = (*secrets.Service)(nil)

type memorySecretStore struct {
	mu      sync.Mutex
	values  map[string][]byte
	puts    int
	deletes int
	failPut error
}

func newMemorySecretStore() *memorySecretStore {
	return &memorySecretStore{values: map[string][]byte{}}
}

func secretKey(tenantUID, ref string) string { return tenantUID + "\x00" + ref }

func (m *memorySecretStore) Put(_ context.Context, tenantUID, scopeUID, ref string, plaintext []byte) (domain.Secret, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.puts++
	if m.failPut != nil {
		return domain.Secret{}, m.failPut
	}
	key := secretKey(tenantUID, ref)
	if _, exists := m.values[key]; exists {
		return domain.Secret{}, store.ErrConflict
	}
	m.values[key] = append([]byte(nil), plaintext...)
	return domain.Secret{UID: "sec-" + ref, TenantUID: tenantUID, ScopeUID: scopeUID, Ref: ref, Version: 1}, nil
}

func (m *memorySecretStore) Delete(_ context.Context, tenantUID, ref string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deletes++
	delete(m.values, secretKey(tenantUID, ref))
	return nil
}

func (m *memorySecretStore) get(tenantUID, ref string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.values[secretKey(tenantUID, ref)]
	return append([]byte(nil), v...), ok
}

func newTestBroker(t *testing.T) (*Broker, *store.Store, *memorySecretStore) {
	t.Helper()
	st, err := store.Open("file:" + filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	sec := newMemorySecretStore()
	return NewBroker(st, sec), st, sec
}

func TestBrokerIssueReturnsPasswordOnceAndStoresEncryptedRef(t *testing.T) {
	ctx := context.Background()
	broker, st, sec := newTestBroker(t)
	base := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	broker.now = func() time.Time { return base }

	issued, err := broker.Issue(ctx, "ten-1", "res-1", "app", 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	lease := issued.Lease
	if lease.UID == "" || lease.TenantUID != "ten-1" || lease.ResourceUID != "res-1" ||
		lease.Username != "app" || lease.Status != domain.CredentialLeaseStatusActive {
		t.Fatalf("lease=%+v", lease)
	}
	if !lease.ExpiresAt.Equal(base.Add(15*time.Minute)) || !lease.CreatedAt.Equal(base) || !lease.UpdatedAt.Equal(base) {
		t.Fatalf("timestamps=%+v", lease)
	}
	if issued.Password == "" || strings.Contains(lease.SecretRef, issued.Password) {
		t.Fatalf("secretRef leaks password or password empty: ref=%q", lease.SecretRef)
	}
	raw, err := base64.RawURLEncoding.DecodeString(issued.Password)
	if err != nil || len(raw) != PasswordBytes {
		t.Fatalf("password not base64url(%d bytes): %q err=%v", PasswordBytes, issued.Password, err)
	}
	stored, ok := sec.get("ten-1", lease.SecretRef)
	if !ok || string(stored) != issued.Password {
		t.Fatalf("stored secret missing or different")
	}

	persisted, err := st.GetCredentialLease(ctx, lease.UID)
	if err != nil || persisted.SecretRef != lease.SecretRef || persisted.Username != "app" {
		t.Fatalf("persisted=%+v err=%v", persisted, err)
	}
	encoded, err := json.Marshal(persisted)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), issued.Password) {
		t.Fatal("plaintext password present in lease JSON")
	}
	list, err := st.ListCredentialLeases(ctx, "res-1")
	if err != nil || len(list) != 1 {
		t.Fatalf("list=%+v err=%v", list, err)
	}

	// Issuing another password for the same active user must conflict and not
	// leave an orphan secret behind.
	if _, err := broker.Issue(ctx, "ten-1", "res-1", "app", 15*time.Minute); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate active issue err=%v", err)
	}
	if _, ok := sec.get("ten-1", lease.SecretRef); !ok {
		t.Fatal("existing secret removed on conflict")
	}
	sec.mu.Lock()
	remaining := len(sec.values)
	sec.mu.Unlock()
	if remaining != 1 {
		t.Fatalf("orphan secrets left after rollback: %d", remaining)
	}

	// A second username is independent.
	second, err := broker.Issue(ctx, "ten-1", "res-1", "reader", time.Minute)
	if err != nil || second.Password == issued.Password {
		t.Fatalf("second issue=%+v err=%v", second, err)
	}
}

func TestBrokerRejectsInvalidRequestsAndTTL(t *testing.T) {
	ctx := context.Background()
	broker, st, sec := newTestBroker(t)

	for _, ttl := range []time.Duration{0, -time.Second, MaxTTL + time.Second} {
		if _, err := broker.Issue(ctx, "ten-1", "res-1", "app", ttl); !errors.Is(err, ErrInvalidTTL) {
			t.Fatalf("ttl=%v err=%v", ttl, err)
		}
	}
	for _, args := range [][3]string{{"", "res-1", "app"}, {"ten-1", "", "app"}, {"ten-1", "res-1", "  "}} {
		if _, err := broker.Issue(ctx, args[0], args[1], args[2], time.Minute); !errors.Is(err, ErrInvalidRequest) {
			t.Fatalf("args=%v err=%v", args, err)
		}
	}
	if sec.puts != 0 {
		t.Fatalf("secret store called on invalid input: puts=%d", sec.puts)
	}
	if list, err := st.ListCredentialLeases(ctx, "res-1"); err != nil || len(list) != 0 {
		t.Fatalf("leases created on invalid input: %+v err=%v", list, err)
	}
}

func TestBrokerRevokeIsIdempotentAndDeletesSecret(t *testing.T) {
	ctx := context.Background()
	broker, st, sec := newTestBroker(t)
	issued, err := broker.Issue(ctx, "ten-1", "res-1", "app", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := broker.Revoke(ctx, issued.Lease.UID); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetCredentialLease(ctx, issued.Lease.UID)
	if err != nil || got.Status != domain.CredentialLeaseStatusRevoked {
		t.Fatalf("revoked lease=%+v err=%v", got, err)
	}
	if _, ok := sec.get("ten-1", issued.Lease.SecretRef); ok {
		t.Fatal("secret still present after revoke")
	}
	deletes := sec.deletes
	if err := broker.Revoke(ctx, issued.Lease.UID); err != nil {
		t.Fatalf("second revoke err=%v", err)
	}
	if sec.deletes != deletes+1 {
		t.Fatal("second revoke did not retry secret deletion")
	}
	if err := broker.Revoke(ctx, "missing-lease"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("revoke missing err=%v", err)
	}
}

func TestBrokerCleanupExpiredIsIdempotent(t *testing.T) {
	ctx := context.Background()
	broker, st, sec := newTestBroker(t)
	base := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	broker.now = func() time.Time { return base }

	expired, err := broker.Issue(ctx, "ten-1", "res-1", "app", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	live, err := broker.Issue(ctx, "ten-1", "res-1", "reader", 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	now := base.Add(2 * time.Minute)
	cleaned, err := broker.CleanupExpired(ctx, now)
	if err != nil || cleaned != 1 {
		t.Fatalf("cleanup=%d err=%v", cleaned, err)
	}
	got, err := st.GetCredentialLease(ctx, expired.Lease.UID)
	if err != nil || got.Status != domain.CredentialLeaseStatusRevoked {
		t.Fatalf("expired lease=%+v err=%v", got, err)
	}
	if _, ok := sec.get("ten-1", expired.Lease.SecretRef); ok {
		t.Fatal("expired secret not deleted")
	}
	liveLease, err := st.GetCredentialLease(ctx, live.Lease.UID)
	if err != nil || liveLease.Status != domain.CredentialLeaseStatusActive {
		t.Fatalf("live lease=%+v err=%v", liveLease, err)
	}
	if _, ok := sec.get("ten-1", live.Lease.SecretRef); !ok {
		t.Fatal("live secret deleted")
	}

	// A repeated sweep is a no-op.
	cleaned, err = broker.CleanupExpired(ctx, now)
	if err != nil || cleaned != 0 {
		t.Fatalf("second cleanup=%d err=%v", cleaned, err)
	}
	// Advancing past the live lease expires and cleans it too.
	cleaned, err = broker.CleanupExpired(ctx, base.Add(time.Hour))
	if err != nil || cleaned != 1 {
		t.Fatalf("later cleanup=%d err=%v", cleaned, err)
	}
	if _, ok := sec.get("ten-1", live.Lease.SecretRef); ok {
		t.Fatal("later expired secret not deleted")
	}
}

func TestBrokerIssueRollsBackSecretOnStoreFailure(t *testing.T) {
	ctx := context.Background()
	broker, _, sec := newTestBroker(t)
	first, err := broker.Issue(ctx, "ten-1", "res-1", "app", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := broker.Issue(ctx, "ten-1", "res-1", "app", time.Minute); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("conflict err=%v", err)
	}
	if _, ok := sec.get("ten-1", first.Lease.SecretRef); !ok {
		t.Fatal("rollback removed existing secret")
	}
	sec.mu.Lock()
	count := len(sec.values)
	sec.mu.Unlock()
	if count != 1 {
		t.Fatalf("expected only original secret, got %d", count)
	}
}

func TestBrokerActiveLeaseFindsNonExpiredAndIgnoresRevoked(t *testing.T) {
	ctx := context.Background()
	broker, _, _ := newTestBroker(t)
	base := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	broker.now = func() time.Time { return base }

	issued, err := broker.Issue(ctx, "ten-1", "res-1", "app", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	lease, ok, err := broker.ActiveLease(ctx, "res-1", "app")
	if err != nil || !ok || lease.UID != issued.Lease.UID {
		t.Fatalf("active lease=%+v ok=%v err=%v", lease, ok, err)
	}
	// A different username is not returned.
	if _, ok, err := broker.ActiveLease(ctx, "res-1", "other"); err != nil || ok {
		t.Fatalf("other username lease ok=%v err=%v", ok, err)
	}

	// An expired lease is ignored.
	expired, err := broker.Issue(ctx, "ten-1", "res-1", "reader", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := broker.ActiveLease(ctx, "res-1", "reader"); err != nil || !ok {
		t.Fatalf("reader before expiry ok=%v err=%v", ok, err)
	}
	broker.now = func() time.Time { return base.Add(2 * time.Minute) }
	if _, ok, err := broker.ActiveLease(ctx, "res-1", "reader"); err != nil || ok {
		t.Fatalf("expired lease still active ok=%v err=%v", ok, err)
	}

	// A revoked lease is ignored.
	if err := broker.Revoke(ctx, expired.Lease.UID); err != nil {
		t.Fatal(err)
	}
	broker.now = func() time.Time { return base }
	if _, ok, err := broker.ActiveLease(ctx, "res-1", "reader"); err != nil || ok {
		t.Fatalf("revoked lease still active ok=%v err=%v", ok, err)
	}
}

func TestBrokerDefaultLeaseTTLStaysWithinMax(t *testing.T) {
	if DefaultLeaseTTL <= 0 || DefaultLeaseTTL > MaxTTL {
		t.Fatalf("DefaultLeaseTTL=%v out of (0, MaxTTL=%v]", DefaultLeaseTTL, MaxTTL)
	}
}
