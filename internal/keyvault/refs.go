package keyvault

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

func splitLiteralSecretRef(ref string) (namespace, name string, ok bool) {
	if !strings.HasPrefix(ref, "secret://") {
		return "", "", false
	}
	rest := strings.TrimPrefix(ref, "secret://")
	if rest == "" || strings.ContainsAny(rest, "\x00\r\n") {
		return "", "", false
	}
	idx := strings.IndexByte(rest, '/')
	if idx <= 0 || idx+1 >= len(rest) {
		return "", "", false
	}
	return rest[:idx], rest[idx+1:], true
}

func splitVersionedSecretRef(ref string) (namespace, name, version string, ok bool) {
	namespace, rest, ok := splitLiteralSecretRef(ref)
	if !ok {
		return "", "", "", false
	}
	if idx := strings.LastIndexByte(rest, '@'); idx > 0 && idx+1 < len(rest) {
		return namespace, rest[:idx], rest[idx+1:], true
	}
	return namespace, rest, "", true
}

func (r *DBRepository) ensureInternalVaultForRef(ctx context.Context, tenantUID, namespace string) (store.KeyVaultVault, error) {
	if v, err := r.st.GetKeyVaultVault(ctx, tenantUID, namespace); err == nil {
		return v, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.KeyVaultVault{}, err
	}
	now := time.Unix(r.nowUnix(), 0).UTC()
	row := store.KeyVaultVault{
		UID: namespace, TenantUID: tenantUID, Name: namespace, Kind: VaultKindInternal,
		Source: "secret-ref", Version: 1, KeyVersion: 1,
		KeyFingerprint: vaultFingerprint(tenantUID, namespace, namespace, 1),
		CreatedAt:      now, UpdatedAt: now,
	}
	if err := r.st.CreateKeyVaultVault(ctx, row); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return r.st.GetKeyVaultVault(ctx, tenantUID, namespace)
		}
		return store.KeyVaultVault{}, err
	}
	return row, nil
}

// PutSecretRef implements secrets.UnifiedStore: it creates the first version
// of a secret ref in the unified repository. It mirrors the historical Put
// contract by returning store.ErrConflict when the ref already exists.
func (r *DBRepository) PutSecretRef(ctx context.Context, tenantUID, scopeUID, ref string, plaintext []byte) (domain.Secret, error) {
	namespace, name, ok := splitLiteralSecretRef(ref)
	if !ok {
		return r.sec.PutDirect(ctx, tenantUID, scopeUID, ref, plaintext)
	}
	vault, err := r.ensureInternalVaultForRef(ctx, tenantUID, namespace)
	if err != nil {
		return domain.Secret{}, err
	}
	if _, err := r.sec.RevealDirect(ctx, tenantUID, ref); err == nil {
		return domain.Secret{}, store.ErrConflict
	} else if !errors.Is(err, store.ErrNotFound) {
		return domain.Secret{}, err
	}
	if _, err := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vault.UID, name, ""); err == nil {
		return domain.Secret{}, store.ErrConflict
	} else if !errors.Is(err, store.ErrNotFound) {
		return domain.Secret{}, err
	}
	if _, err := r.putRawSecretVersion(ctx, tenantUID, vault.UID, name, string(plaintext), "", nil); err != nil {
		return domain.Secret{}, err
	}
	return r.st.GetSecretForTenant(ctx, tenantUID, currentRef(vault.UID, name))
}

// RevealSecretRef implements secrets.UnifiedStore and resolves both current and
// pinned secret:// refs through unified metadata, falling back to the historical
// central row (and vault-name references) for compatibility.
func (r *DBRepository) RevealSecretRef(ctx context.Context, tenantUID, ref string) ([]byte, error) {
	namespace, name, version, ok := splitVersionedSecretRef(ref)
	if !ok {
		return r.sec.RevealDirect(ctx, tenantUID, ref)
	}
	vaultUID := namespace
	if version != "" {
		if meta, err := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vaultUID, name, version); err == nil {
			if value, rerr := r.revealVersion(ctx, tenantUID, vaultUID, name, meta.Version); rerr == nil {
				return []byte(value), nil
			}
		} else if errors.Is(err, store.ErrNotFound) {
			if v, verr := r.vaultByName(ctx, tenantUID, namespace); verr == nil {
				if meta, merr := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, v.UID, name, version); merr == nil {
					if value, rerr := r.revealVersion(ctx, tenantUID, v.UID, name, meta.Version); rerr == nil {
						return []byte(value), nil
					}
				}
			}
		}
		if plain, derr := r.sec.RevealDirect(ctx, tenantUID, ref); derr == nil {
			return plain, nil
		}
		// A ref with '@' may also be a literal internal name rather than a
		// pinned version; fall through to the literal lookup below.
		version = ""
		name = strings.TrimPrefix(ref, "secret://"+namespace+"/")
	}
	if meta, err := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vaultUID, name, ""); err == nil {
		if value, rerr := r.revealVersion(ctx, tenantUID, vaultUID, name, meta.Version); rerr == nil {
			return []byte(value), nil
		}
	} else if errors.Is(err, store.ErrNotFound) {
		if v, verr := r.vaultByName(ctx, tenantUID, namespace); verr == nil {
			if meta, merr := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, v.UID, name, ""); merr == nil {
				if value, rerr := r.revealVersion(ctx, tenantUID, v.UID, name, meta.Version); rerr == nil {
					return []byte(value), nil
				}
			}
		}
	} else {
		return nil, err
	}
	return r.sec.RevealDirect(ctx, tenantUID, ref)
}

func (r *DBRepository) vaultByName(ctx context.Context, tenantUID, name string) (store.KeyVaultVault, error) {
	rows, err := r.st.ListKeyVaultVaults(ctx, tenantUID)
	if err != nil {
		return store.KeyVaultVault{}, err
	}
	for _, row := range rows {
		if row.Name == name {
			return row, nil
		}
	}
	return store.KeyVaultVault{}, store.ErrNotFound
}

// RotateSecretRef implements secrets.UnifiedStore: it creates a new versioned
// secret and rotates the authoritative current ref.
func (r *DBRepository) RotateSecretRef(ctx context.Context, tenantUID, ref string, plaintext []byte) (domain.Secret, error) {
	namespace, name, ok := splitLiteralSecretRef(ref)
	if !ok {
		return r.sec.RotateDirect(ctx, tenantUID, ref, plaintext)
	}
	vault, err := r.ensureInternalVaultForRef(ctx, tenantUID, namespace)
	if err != nil {
		return domain.Secret{}, err
	}
	old, err := r.sec.RevealDirect(ctx, tenantUID, ref)
	if err != nil {
		return domain.Secret{}, err
	}
	if _, merr := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vault.UID, name, ""); errors.Is(merr, store.ErrNotFound) {
		if _, ierr := r.importCentralRef(ctx, tenantUID, vault.UID, name, string(old)); ierr != nil && !errors.Is(ierr, errMigrationConflict) {
			return domain.Secret{}, ierr
		}
	} else if merr != nil {
		return domain.Secret{}, merr
	}
	if _, err := r.putRawSecretVersion(ctx, tenantUID, vault.UID, name, string(plaintext), "", nil); err != nil {
		return domain.Secret{}, err
	}
	return r.st.GetSecretForTenant(ctx, tenantUID, ref)
}

// DeleteSecretRef implements secrets.UnifiedStore and removes every version and
// the authoritative current ref for the unified secret.
func (r *DBRepository) DeleteSecretRef(ctx context.Context, tenantUID, ref string) error {
	namespace, name, ok := splitLiteralSecretRef(ref)
	if !ok {
		return r.sec.DeleteDirect(ctx, tenantUID, ref)
	}
	if vault, err := r.st.GetKeyVaultVault(ctx, tenantUID, namespace); err == nil {
		if derr := r.deleteRawSecretAll(ctx, tenantUID, vault.UID, name); derr != nil && !errors.Is(derr, store.ErrNotFound) {
			return derr
		}
	}
	if err := r.sec.DeleteDirect(ctx, tenantUID, ref); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}
