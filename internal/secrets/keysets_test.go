package secrets

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/philipota/minicloud/internal/cryptox"
	"github.com/philipota/minicloud/internal/store"
)

func newTestKeyringDBOnly(t *testing.T) *store.Store {
	t.Helper()
	db, err := store.Open("file:" + filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestStoreKeySetStoreCreateIsAtomicAndDoesNotOverwrite(t *testing.T) {
	ctx := context.Background()
	db := newTestKeyringDBOnly(t)
	ks := newStoreKeySetStore(db).(interface {
		Create(context.Context, string, []byte) (bool, error)
	})
	first := []byte("encrypted-keyset-first")
	second := []byte("encrypted-keyset-second")
	created, err := ks.Create(ctx, "secrets", first)
	if err != nil || !created {
		t.Fatalf("first create created=%t err=%v", created, err)
	}
	created, err = ks.Create(ctx, "secrets", second)
	if err != nil || created {
		t.Fatalf("second create created=%t err=%v want false", created, err)
	}
	got, err := newStoreKeySetStore(db).Get(ctx, "secrets")
	if err != nil || !bytes.Equal(got, first) {
		t.Fatalf("stored keyset overwritten: got=%q err=%v", got, err)
	}
	if _, err := newStoreKeySetStore(db).Get(ctx, "missing"); !errors.Is(err, cryptox.ErrKeySetNotFound) {
		t.Fatalf("missing keyset err=%v want ErrKeySetNotFound", err)
	}
}

func TestConcurrentServicesUseOnePersistedKeyset(t *testing.T) {
	ctx := context.Background()
	db := newTestKeyringDBOnly(t)
	key := bytes.Repeat([]byte{0x33}, 32)
	svc1, err := NewServiceWithKeyring(db, &Keyring{ActiveKeyID: KeyIDV1, Keys: map[string][]byte{KeyIDV1: key}})
	if err != nil {
		t.Fatal(err)
	}
	svc2, err := NewServiceWithKeyring(db, &Keyring{ActiveKeyID: KeyIDV1, Keys: map[string][]byte{KeyIDV1: key}})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, err := svc1.Put(ctx, "t1", "orders", "secret://orders/a", []byte("alpha"))
		errs <- err
	}()
	go func() {
		defer wg.Done()
		_, err := svc2.Put(ctx, "t1", "orders", "secret://orders/b", []byte("beta"))
		errs <- err
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent put err=%v", err)
		}
	}
	// A fresh service over the same store/key must decrypt ciphertexts written
	// by both services: no process may cache a keyset that was overwritten.
	fresh, err := NewServiceWithKeyring(db, &Keyring{ActiveKeyID: KeyIDV1, Keys: map[string][]byte{KeyIDV1: key}})
	if err != nil {
		t.Fatal(err)
	}
	for ref, want := range map[string]string{"secret://orders/a": "alpha", "secret://orders/b": "beta"} {
		got, err := fresh.Reveal(ctx, "t1", ref)
		if err != nil || string(got) != want {
			t.Fatalf("fresh reveal %s=%q err=%v", ref, got, err)
		}
	}
}
