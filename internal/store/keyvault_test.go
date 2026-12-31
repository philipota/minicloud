package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
)

// TestPutKeyVaultSecretAtomicRollsBackOnMetadataConflict ensures the versioned
// secret value and its metadata are written in one transaction: when the
// metadata insert fails (unique constraint), the encrypted value write is rolled
// back too, so no orphaned value is left behind.
func TestPutKeyVaultSecretAtomicRollsBackOnMetadataConflict(t *testing.T) {
	ctx := context.Background()
	st, err := Open("file:" + filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	// Pre-create a metadata row occupying the unique (tenant,vault,name,version)
	// key so the atomic write's metadata insert conflicts.
	pre := KeyVaultSecretVersion{UID: "meta-1", TenantUID: "t1", VaultUID: "v1", Name: "n", Version: "v", Enabled: true}
	if err := st.CreateKeyVaultSecretVersion(ctx, pre); err != nil {
		t.Fatal(err)
	}

	versioned := domain.Secret{UID: "sec-1", TenantUID: "t1", ScopeUID: "v1", Ref: "secret://v1/n@v", Version: 1, KeyID: "v1", Ciphertext: []byte("ct"), Nonce: []byte("nn"), CreatedAt: time.Now().UTC()}
	meta := KeyVaultSecretVersion{UID: "meta-2", TenantUID: "t1", VaultUID: "v1", Name: "n", Version: "v", Enabled: true}

	err = st.PutKeyVaultSecretAtomic(ctx, versioned, nil, false, meta)
	if err == nil {
		t.Fatal("expected metadata unique-constraint conflict")
	}
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("err=%v want ErrConflict", err)
	}

	// The encrypted value must have been rolled back with the transaction.
	if _, gerr := st.GetSecret(ctx, "secret://v1/n@v"); !errors.Is(gerr, ErrNotFound) {
		t.Fatalf("versioned value leaked after rollback: err=%v", gerr)
	}
}
