package controller

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/credentials"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

type cleanupSecretStore struct {
	mu      sync.Mutex
	deleted []string
}

func (s *cleanupSecretStore) Put(_ context.Context, tenantUID, scopeUID, ref string, _ []byte) (domain.Secret, error) {
	return domain.Secret{UID: "sec", TenantUID: tenantUID, ScopeUID: scopeUID, Ref: ref, Version: 1}, nil
}

func (s *cleanupSecretStore) Delete(_ context.Context, tenantUID, ref string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleted = append(s.deleted, tenantUID+":"+ref)
	return nil
}

func (s *cleanupSecretStore) snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.deleted...)
}

func newCleanupTestBroker(t *testing.T) (*credentials.Broker, *store.Store, *cleanupSecretStore) {
	t.Helper()
	st, err := store.Open("file:" + filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	sec := &cleanupSecretStore{}
	return credentials.NewBroker(st, sec), st, sec
}

func TestCleanupExpiredCredentialsRevokesLeasesThroughBroker(t *testing.T) {
	ctx := context.Background()
	broker, st, sec := newCleanupTestBroker(t)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	makeLease := func(uid, username, ref string, expires time.Time) domain.CredentialLease {
		return domain.CredentialLease{
			UID:         uid,
			TenantUID:   "ten-1",
			ResourceUID: "res-1",
			Username:    username,
			ExpiresAt:   expires,
			SecretRef:   ref,
			Status:      domain.CredentialLeaseStatusActive,
			CreatedAt:   now.Add(-time.Hour),
			UpdatedAt:   now.Add(-time.Hour),
		}
	}
	expired := makeLease("lease-expired", "app", "secret://credentials/lease-expired", now.Add(-time.Minute))
	live := makeLease("lease-live", "reader", "secret://credentials/lease-live", now.Add(time.Hour))
	for _, lease := range []domain.CredentialLease{expired, live} {
		if err := st.CreateCredentialLease(ctx, lease); err != nil {
			t.Fatal(err)
		}
	}

	cleaned, err := CleanupExpiredCredentials(ctx, broker, now)
	if err != nil || cleaned != 1 {
		t.Fatalf("cleanup=%d err=%v", cleaned, err)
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

	// Repeating the cleanup is idempotent.
	cleaned, err = CleanupExpiredCredentials(ctx, broker, now)
	if err != nil || cleaned != 0 {
		t.Fatalf("second cleanup=%d err=%v", cleaned, err)
	}
	if _, err := CleanupExpiredCredentials(ctx, nil, now); !errors.Is(err, ErrCredentialCleanerNotConfigured) {
		t.Fatalf("nil cleaner err=%v", err)
	}
}

type cleanupFakeCleaner struct {
	mu       sync.Mutex
	nows     []time.Time
	cleaned  int
	err      error
	calls    atomic.Int64
	calledCh chan struct{}
}

func (c *cleanupFakeCleaner) CleanupExpired(_ context.Context, now time.Time) (int, error) {
	c.calls.Add(1)
	c.mu.Lock()
	c.nows = append(c.nows, now)
	cleaned, err := c.cleaned, c.err
	c.mu.Unlock()
	if err != nil {
		cleaned = 0
	}
	if c.calledCh != nil {
		select {
		case c.calledCh <- struct{}{}:
		default:
		}
	}
	return cleaned, err
}

func TestCredentialsCleanupHookRunOnceUsesClockAndCallbacks(t *testing.T) {
	ctx := context.Background()
	fixed := time.Date(2026, 12, 23, 13, 0, 0, 0, time.UTC)
	cleaner := &cleanupFakeCleaner{cleaned: 2}
	var cleanedCount int
	var gotErr error
	hook := CredentialsCleanupHook{
		Cleaner:   cleaner,
		Now:       func() time.Time { return fixed },
		OnCleaned: func(n int) { cleanedCount = n },
		OnError:   func(err error) { gotErr = err },
	}
	cleaned, err := hook.RunOnce(ctx, time.Time{})
	if err != nil || cleaned != 2 || cleanedCount != 2 || gotErr != nil {
		t.Fatalf("cleaned=%d err=%v callback=%d gotErr=%v", cleaned, err, cleanedCount, gotErr)
	}
	cleaner.mu.Lock()
	nows := append([]time.Time(nil), cleaner.nows...)
	cleaner.mu.Unlock()
	if len(nows) != 1 || !nows[0].Equal(fixed) {
		t.Fatalf("clock not used: %v", nows)
	}

	sentinel := errors.New("broker unavailable")
	cleaner.err = sentinel
	var reported error
	hook.OnError = func(err error) { reported = err }
	cleaned, err = hook.RunOnce(ctx, fixed.Add(time.Minute))
	if cleaned != 0 || !errors.Is(err, sentinel) || !errors.Is(reported, sentinel) {
		t.Fatalf("error path cleaned=%d err=%v reported=%v", cleaned, err, reported)
	}

	var nilHookErr error
	nilHook := CredentialsCleanupHook{OnError: func(err error) { nilHookErr = err }}
	if _, err := nilHook.RunOnce(ctx, fixed); !errors.Is(err, ErrCredentialCleanerNotConfigured) || !errors.Is(nilHookErr, ErrCredentialCleanerNotConfigured) {
		t.Fatalf("nil cleaner err=%v callback=%v", err, nilHookErr)
	}
}

func TestStartCredentialsCleanupRunsPeriodicallyAndStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cleaner := &cleanupFakeCleaner{cleaned: 1, calledCh: make(chan struct{}, 128)}
	stop := StartCredentialsCleanup(ctx, cleaner, 5*time.Millisecond, nil)
	deadline := time.After(2 * time.Second)
	for i := 0; i < 2; i++ {
		select {
		case <-cleaner.calledCh:
		case <-deadline:
			stop()
			t.Fatalf("cleanup loop did not run periodically: calls=%d", cleaner.calls.Load())
		}
	}
	stop()
	afterStop := cleaner.calls.Load()
	time.Sleep(30 * time.Millisecond)
	if got := cleaner.calls.Load(); got != afterStop {
		t.Fatalf("cleanup loop continued after stop: before=%d after=%d", afterStop, got)
	}
	if afterStop < 2 {
		t.Fatalf("cleanup calls=%d want>=2", afterStop)
	}
}

func TestCredentialsCleanupHookRunStopsOnContextCancel(t *testing.T) {
	cleaner := &cleanupFakeCleaner{cleaned: 1, calledCh: make(chan struct{}, 16)}
	hook := CredentialsCleanupHook{Cleaner: cleaner, Interval: 5 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		hook.Run(ctx)
	}()
	select {
	case <-cleaner.calledCh:
	case <-time.After(2 * time.Second):
		cancel()
		t.Fatal("hook did not run")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("hook did not stop after context cancel")
	}
}
