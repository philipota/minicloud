package keyvault

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	aeadsubtle "github.com/tink-crypto/tink-go/v2/aead/subtle"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

// SetLegacyVaultKey configures the master key used to dual-write migrated
// legacy vault_sets rows when platform vaults are mutated through the unified
// Azure data plane.
func (r *DBRepository) SetLegacyVaultKey(masterKey []byte) {
	if r == nil || len(masterKey) != 32 {
		return
	}
	copy(r.legacyKey[:], masterKey)
	r.legacyKeySet = true
}

func (r *DBRepository) sealLegacyVaultSetEntries(tenantUID, setUID, name string, keyVersion int, entries map[string]string) ([]byte, []byte, string, error) {
	if !r.legacyKeySet {
		return nil, nil, "", errors.New("legacy vault key unavailable")
	}
	derived, err := deriveLegacySetKey(r.legacyKey, tenantUID, setUID, keyVersion)
	if err != nil {
		return nil, nil, "", err
	}
	defer clear(derived)
	fingerprint := legacyKeyFingerprint(derived)
	if entries == nil {
		entries = map[string]string{}
	}
	plain, err := json.Marshal(entries)
	if err != nil {
		return nil, nil, "", err
	}
	defer clear(plain)
	aead, err := aeadsubtle.NewAESGCM(derived)
	if err != nil {
		return nil, nil, "", err
	}
	combined, err := aead.Encrypt(plain, legacySetAAD(tenantUID, setUID, name, keyVersion, fingerprint))
	if err != nil || len(combined) < aeadsubtle.AESGCMIVSize {
		return nil, nil, "", errors.New("encryption failed")
	}
	nonce := append([]byte(nil), combined[:aeadsubtle.AESGCMIVSize]...)
	ct := append([]byte(nil), combined[aeadsubtle.AESGCMIVSize:]...)
	return ct, nonce, fingerprint, nil
}

// syncPlatformVaultMutation keeps platform vault metadata version/history and
// any migrated legacy vault_sets row in sync after a secret mutation performed
// through the unified Azure data plane (/api/v1/keyvault/...).
func (r *DBRepository) syncPlatformVaultMutation(ctx context.Context, tenantUID, vaultUID, reason string) error {
	r.platformMu.Lock()
	defer r.platformMu.Unlock()
	v, err := r.st.GetKeyVaultVault(ctx, tenantUID, vaultUID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return err
	}
	if v.Kind != VaultKindPlatform {
		return nil
	}
	entries, err := r.vaultEntries(ctx, tenantUID, vaultUID)
	if err != nil {
		return err
	}
	oldVersion := v.Version
	updatedAt := time.Unix(r.nowUnix(), 0).UTC()
	var legacy domain.VaultSet
	haveLegacy := false
	if l, lerr := r.st.GetVaultSet(ctx, tenantUID, vaultUID); lerr == nil {
		legacy = l
		haveLegacy = true
	} else if !errors.Is(lerr, store.ErrNotFound) {
		return lerr
	}
	var legacyCT, legacyNonce []byte
	newFingerprint := v.KeyFingerprint
	if haveLegacy {
		ct, nonce, fp, serr := r.sealLegacyVaultSetEntries(tenantUID, vaultUID, v.Name, v.KeyVersion, entries)
		if serr != nil {
			return serr
		}
		legacyCT, legacyNonce, newFingerprint = ct, nonce, fp
	}
	v.Version = oldVersion + 1
	if v.Version <= 1 {
		v.Version = 2
	}
	v.KeyFingerprint = newFingerprint
	v.UpdatedBy = "keyvault"
	v.UpdatedAt = updatedAt
	if err := r.st.UpdateKeyVaultVault(ctx, v, oldVersion); err != nil {
		return err
	}
	if haveLegacy {
		next := legacy
		next.Name = v.Name
		next.EntryCount = len(entries)
		next.KeyVersion = v.KeyVersion
		next.KeyFingerprint = newFingerprint
		next.Ciphertext, next.Nonce = legacyCT, legacyNonce
		next.Version = v.Version
		next.ETag = strconv.Itoa(v.Version)
		next.UpdatedBy = "keyvault"
		next.UpdatedAt = updatedAt
		legacyVersion := domain.VaultSetVersion{
			UID: randomHex(16), SetUID: vaultUID, TenantUID: tenantUID, Version: v.Version,
			Reason: reason, Name: v.Name, KeyVersion: v.KeyVersion,
			KeyFingerprint: newFingerprint, EntryCount: len(entries),
			Ciphertext: legacyCT, Nonce: legacyNonce, CreatedBy: "keyvault", CreatedAt: updatedAt,
		}
		if err := r.st.UpdateVaultSet(ctx, legacy.Version, next, legacyVersion); err != nil {
			return err
		}
	}
	rec := vaultRecordFromStore(v, v.BaseURL)
	return r.appendVaultHistory(ctx, rec, reason, len(entries))
}
