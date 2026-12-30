package settings

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

// TestApplySecretWriteFailureLeavesSettingUnchanged verifies that Apply writes
// secret values before committing the Setting JSON path: when the secret write
// fails, the previous setting stays in place and no dangling secret://
// reference is committed.
func TestApplySecretWriteFailureLeavesSettingUnchanged(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	st, err := store.Open("file:" + filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	// A separate secret store that is closed so any secret write fails.
	secretStore, err := store.Open("file:" + filepath.Join(dir, "secret.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := secretStore.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, err := secrets.LoadOrCreateKey(filepath.Join(dir, "k.key"))
	if err != nil {
		t.Fatal(err)
	}
	sec, err := secrets.NewService(secretStore, key)
	if err != nil {
		t.Fatal(err)
	}
	_ = secretStore.Close()

	svc := &Service{store: st, secrets: sec}

	_, err = svc.Apply(ctx, SectionIdentity, json.RawMessage(`{"issuer":"https://auth.example","clientId":"portal","clientSecret":"top-secret"}`), 0, "u1")
	if err == nil {
		t.Fatal("expected secret write failure")
	}

	// No setting (and therefore no secret reference) was committed.
	if _, err := st.GetSetting(ctx, string(SectionIdentity)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("setting committed despite secret write failure: %v", err)
	}
	got, err := svc.Get(ctx, SectionIdentity)
	if err != nil || got.Version != 0 {
		t.Fatalf("setting changed after failed apply: %+v err=%v", got, err)
	}
}

// TestApplyAtomicSecretWritesNoDanglingRef confirms the happy path writes the
// secret value and commits a resolvable reference atomically.
func TestApplyAtomicSecretWritesNoDanglingRef(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, err := secrets.LoadOrCreateKey(filepath.Join(dir, "k.key"))
	if err != nil {
		t.Fatal(err)
	}
	sec, err := secrets.NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(st, sec)

	applied, err := svc.Apply(ctx, SectionIdentity, json.RawMessage(`{"issuer":"https://auth.example","clientId":"portal","clientSecret":"top-secret"}`), 0, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if applied.Version != 1 {
		t.Fatalf("apply version=%d", applied.Version)
	}
	resolved, err := svc.ResolveSecret(ctx, SectionIdentity, "clientSecret")
	if err != nil || resolved != "top-secret" {
		t.Fatalf("resolve=%q err=%v", resolved, err)
	}
}

// TestApplyConcurrentVersionConflictNeverDeletesSecret exercises the TOCTOU
// window between the optimistic version check and the Setting JSON commit. When
// two writers race, exactly one wins and the other returns ErrVersionConflict;
// the loser must never delete the secret ref/value the winner committed, so the
// committed setting keeps resolving its secret.
func TestApplyConcurrentVersionConflictNeverDeletesSecret(t *testing.T) {
	ctx := context.Background()
	svc, _ := setup(t)

	if _, err := svc.Apply(ctx, SectionIdentity, json.RawMessage(`{"issuer":"https://auth.example","clientId":"portal","clientSecret":"seed-value"}`), 0, "seed"); err != nil {
		t.Fatal(err)
	}

	values := []string{"writer-a-value", "writer-b-value"}
	errs := make([]error, len(values))
	var wg sync.WaitGroup
	for i, val := range values {
		wg.Add(1)
		go func(i int, val string) {
			defer wg.Done()
			_, errs[i] = svc.Apply(ctx, SectionIdentity, json.RawMessage(`{"issuer":"https://auth.example","clientId":"portal","clientSecret":"`+val+`"}`), 1, "writer")
		}(i, val)
	}
	wg.Wait()

	wins, conflicts := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			wins++
		case errors.Is(err, ErrVersionConflict):
			conflicts++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if wins != 1 || conflicts != 1 {
		t.Fatalf("wins=%d conflicts=%d want 1/1", wins, conflicts)
	}

	resolved, err := svc.ResolveSecret(ctx, SectionIdentity, "clientSecret")
	if err != nil {
		t.Fatalf("committed secret deleted after concurrent version conflict: %v", err)
	}
	if resolved == "" {
		t.Fatal("committed secret empty")
	}
}
