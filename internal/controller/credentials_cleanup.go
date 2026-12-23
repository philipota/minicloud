package controller

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/credentials"
)

const (
	// DefaultCredentialsCleanupInterval is the default cadence used by the
	// periodic credential lease cleanup hook.
	DefaultCredentialsCleanupInterval = time.Minute
)

// ErrCredentialCleanerNotConfigured is returned when the cleanup hook is used
// without a broker or cleaner.
var ErrCredentialCleanerNotConfigured = errors.New("controller: credential cleaner not configured")

// CredentialLeaseCleaner is the cleanup seam used by the controller. It is
// satisfied by *credentials.Broker and *credentials.Applier (the latter also
// revokes database users before delegating lease cleanup to the broker).
type CredentialLeaseCleaner interface {
	CleanupExpired(ctx context.Context, now time.Time) (int, error)
}

// CleanupExpiredCredentials runs one expiry cleanup pass through broker. It is
// exported so the controller or a dedicated loop can invoke it without changing
// the main controller wiring.
func CleanupExpiredCredentials(ctx context.Context, cleaner CredentialLeaseCleaner, now time.Time) (int, error) {
	if cleaner == nil {
		return 0, ErrCredentialCleanerNotConfigured
	}
	return cleaner.CleanupExpired(ctx, now)
}

// CredentialsCleanupHook is a testable periodic cleanup hook for expired
// credential leases. Call Run from a controller goroutine or call RunOnce from
// an existing scheduler loop.
type CredentialsCleanupHook struct {
	Cleaner   CredentialLeaseCleaner
	Interval  time.Duration
	Now       func() time.Time
	OnError   func(error)
	OnCleaned func(int)
}

func (h CredentialsCleanupHook) interval() time.Duration {
	if h.Interval > 0 {
		return h.Interval
	}
	return DefaultCredentialsCleanupInterval
}

func (h CredentialsCleanupHook) now() time.Time {
	if h.Now != nil {
		return h.Now().UTC()
	}
	return time.Now().UTC()
}

// RunOnce executes one cleanup pass. A zero now uses the hook clock (or the
// current UTC time when no clock is configured).
func (h CredentialsCleanupHook) RunOnce(ctx context.Context, now time.Time) (int, error) {
	if h.Cleaner == nil {
		err := ErrCredentialCleanerNotConfigured
		if h.OnError != nil {
			h.OnError(err)
		}
		return 0, err
	}
	if now.IsZero() {
		now = h.now()
	}
	cleaned, err := h.Cleaner.CleanupExpired(ctx, now)
	if err != nil {
		if h.OnError != nil {
			h.OnError(err)
		}
		return cleaned, err
	}
	if h.OnCleaned != nil && cleaned > 0 {
		h.OnCleaned(cleaned)
	}
	return cleaned, nil
}

// Run performs an immediate cleanup pass and then repeats at the configured
// interval until ctx is cancelled.
func (h CredentialsCleanupHook) Run(ctx context.Context) {
	_, _ = h.RunOnce(ctx, time.Time{})
	ticker := time.NewTicker(h.interval())
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if ctx.Err() != nil {
				return
			}
			_, _ = h.RunOnce(ctx, time.Time{})
		}
	}
}

// StartCredentialsCleanup launches the periodic hook in a background goroutine
// and returns a stop function that cancels the loop and waits for it to exit.
func StartCredentialsCleanup(parent context.Context, cleaner CredentialLeaseCleaner, interval time.Duration, onError func(error)) func() {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	hook := CredentialsCleanupHook{
		Cleaner:  cleaner,
		Interval: interval,
		OnError:  onError,
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		hook.Run(ctx)
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			wg.Wait()
		})
	}
}

// Compile-time check that the broker can be used directly by the hook.
var _ CredentialLeaseCleaner = (*credentials.Broker)(nil)
