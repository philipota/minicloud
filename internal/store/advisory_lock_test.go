package store

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// TestWithAdvisoryLockSQLiteSerializesWriters verifies the SQLite path actually
// serialises concurrent rotators: the default driver must not be a silent
// no-op. Two independent Store connections on the same file simulate two
// processes; a deferred transaction would let the callbacks overlap, while
// BEGIN IMMEDIATE (set via _txlock in the DSN) keeps max concurrent == 1.
func TestWithAdvisoryLockSQLiteSerializesWriters(t *testing.T) {
	dsn := "file:" + filepath.Join(t.TempDir(), "state.db")
	stA, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stA.Close() }()
	stB, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stB.Close() }()
	if err := stA.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var active, maxActive int
	enter := func() {
		mu.Lock()
		active++
		if active > maxActive {
			maxActive = active
		}
		mu.Unlock()
	}
	leave := func() {
		mu.Lock()
		active--
		mu.Unlock()
	}

	const workers = 4
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		st := stA
		if i%2 == 1 {
			st = stB
		}
		wg.Add(1)
		go func(st *Store) {
			defer wg.Done()
			err := st.WithAdvisoryLock(context.Background(), 0x4d434b52, func(ctx context.Context, _ SecretRotator) error {
				enter()
				time.Sleep(40 * time.Millisecond)
				leave()
				return nil
			})
			if err != nil {
				errs <- err
			}
		}(st)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("WithAdvisoryLock: %v", err)
	}
	if maxActive != 1 {
		t.Fatalf("advisory lock did not serialize: max concurrent=%d", maxActive)
	}
}
