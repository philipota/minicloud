package keyvault

import (
	"context"
	"errors"
	"net/http"
	"strings"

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

// resolveVaultForRef resolves a secret://<namespace>/<name> ref to its
// canonical vault: internal namespace first, then vault UID, then unique vault
// name. It never creates a vault and returns ok=false when none exists.
func (r *DBRepository) resolveVaultForRef(ctx context.Context, tenantUID, namespace string) (store.KeyVaultVault, bool, error) {
	if v, err := r.st.GetKeyVaultVaultByNamespace(ctx, tenantUID, namespace); err == nil {
		return v, true, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.KeyVaultVault{}, false, err
	}
	if v, err := r.st.GetKeyVaultVault(ctx, tenantUID, namespace); err == nil {
		return v, true, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.KeyVaultVault{}, false, err
	}
	if v, err := r.st.GetKeyVaultVaultByName(ctx, tenantUID, namespace); err == nil {
		return v, true, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.KeyVaultVault{}, false, err
	}
	return store.KeyVaultVault{}, false, nil
}

func (r *DBRepository) resolveOrCreateVaultForRef(ctx context.Context, tenantUID, namespace string) (store.KeyVaultVault, error) {
	if v, ok, err := r.resolveVaultForRef(ctx, tenantUID, namespace); err != nil {
		return store.KeyVaultVault{}, err
	} else if ok {
		return v, nil
	}
	return r.ensureInternalVaultForNamespace(ctx, tenantUID, namespace)
}

// PutSecretRef implements secrets.UnifiedStore: it resolves an existing vault
// by UID or name (never creating a shadow vault), then creates the first
// version of the secret under the canonical vault UID.
func (r *DBRepository) PutSecretRef(ctx context.Context, tenantUID, scopeUID, ref string, plaintext []byte) (domain.Secret, error) {
	namespace, name, ok := splitLiteralSecretRef(ref)
	if !ok {
		return r.sec.PutDirect(ctx, tenantUID, scopeUID, ref, plaintext)
	}
	vault, err := r.resolveOrCreateVaultForRef(ctx, tenantUID, namespace)
	if err != nil {
		return domain.Secret{}, err
	}
	refNS := vaultRefNamespace(vault)
	canonicalRef := currentRef(refNS, name)
	if _, err := r.sec.RevealDirect(ctx, tenantUID, canonicalRef); err == nil {
		return domain.Secret{}, store.ErrConflict
	} else if !errors.Is(err, store.ErrNotFound) {
		return domain.Secret{}, err
	}
	if ref != canonicalRef {
		if _, err := r.sec.RevealDirect(ctx, tenantUID, ref); err == nil {
			return domain.Secret{}, store.ErrConflict
		} else if !errors.Is(err, store.ErrNotFound) {
			return domain.Secret{}, err
		}
	}
	if _, err := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vault.UID, name, ""); err == nil {
		return domain.Secret{}, store.ErrConflict
	} else if !errors.Is(err, store.ErrNotFound) {
		return domain.Secret{}, err
	}
	if _, err := r.putRawSecretVersion(ctx, tenantUID, vault.UID, name, string(plaintext), "", nil); err != nil {
		return domain.Secret{}, err
	}
	return r.st.GetSecretForTenant(ctx, tenantUID, canonicalRef)
}

// RevealSecretRef implements secrets.UnifiedStore. Unified metadata is
// authoritative: if a matching unified record exists, any decryption/lookup
// failure is returned (fail closed) instead of falling back to a stale legacy
// row. The legacy central row is only consulted when no unified record exists.
func (r *DBRepository) RevealSecretRef(ctx context.Context, tenantUID, ref string) ([]byte, error) {
	namespace, rest, ok := splitLiteralSecretRef(ref)
	if !ok {
		return r.sec.RevealDirect(ctx, tenantUID, ref)
	}
	vault, found, err := r.resolveVaultForRef(ctx, tenantUID, namespace)
	if err != nil {
		return nil, err
	}
	if !found {
		return r.sec.RevealDirect(ctx, tenantUID, ref)
	}

	// A literal '@' in the path can either be a unified secret name (for
	// example a direct central ref) or a pinned version separator.
	if idx := strings.LastIndexByte(rest, '@'); idx > 0 && idx+1 < len(rest) {
		literal := rest
		if meta, lerr := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vault.UID, literal, ""); lerr == nil {
			if value, rerr := r.revealVersion(ctx, tenantUID, vault.UID, literal, meta.Version); rerr == nil {
				return []byte(value), nil
			} else {
				return nil, rerr
			}
		} else if !errors.Is(lerr, store.ErrNotFound) {
			return nil, lerr
		}
		baseName, version := rest[:idx], rest[idx+1:]
		if meta, merr := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vault.UID, baseName, version); merr == nil {
			if value, rerr := r.revealVersion(ctx, tenantUID, vault.UID, baseName, meta.Version); rerr == nil {
				return []byte(value), nil
			} else {
				return nil, rerr
			}
		} else if !errors.Is(merr, store.ErrNotFound) {
			return nil, merr
		}
		// If unified metadata exists for the secret name, a missing pinned
		// version is fail-closed and must not read a stale legacy row.
		if _, merr := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vault.UID, baseName, ""); merr == nil {
			return nil, NewError(http.StatusNotFound, ErrorCodeSecretNotFound, "the requested secret version was not found")
		} else if !errors.Is(merr, store.ErrNotFound) {
			return nil, merr
		}
		return r.sec.RevealDirect(ctx, tenantUID, ref)
	}

	if meta, lerr := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vault.UID, rest, ""); lerr == nil {
		if value, rerr := r.revealVersion(ctx, tenantUID, vault.UID, rest, meta.Version); rerr == nil {
			return []byte(value), nil
		} else {
			return nil, rerr
		}
	} else if !errors.Is(lerr, store.ErrNotFound) {
		return nil, lerr
	}
	return r.sec.RevealDirect(ctx, tenantUID, ref)
}

// RotateSecretRef implements secrets.UnifiedStore on the canonical vault UID
// resolved from UID or vault name.
func (r *DBRepository) RotateSecretRef(ctx context.Context, tenantUID, ref string, plaintext []byte) (domain.Secret, error) {
	namespace, name, ok := splitLiteralSecretRef(ref)
	if !ok {
		return r.sec.RotateDirect(ctx, tenantUID, ref, plaintext)
	}
	vault, err := r.resolveOrCreateVaultForRef(ctx, tenantUID, namespace)
	if err != nil {
		return domain.Secret{}, err
	}
	refNS := vaultRefNamespace(vault)
	canonicalRef := currentRef(refNS, name)
	if meta, merr := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vault.UID, name, ""); merr == nil {
		if _, rerr := r.revealVersion(ctx, tenantUID, vault.UID, name, meta.Version); rerr != nil {
			return domain.Secret{}, rerr
		}
	} else if errors.Is(merr, store.ErrNotFound) {
		old, derr := r.sec.RevealDirect(ctx, tenantUID, canonicalRef)
		if derr != nil {
			if ref != canonicalRef {
				if alt, aerr := r.sec.RevealDirect(ctx, tenantUID, ref); aerr == nil {
					old = alt
				} else {
					return domain.Secret{}, derr
				}
			} else {
				return domain.Secret{}, derr
			}
		}
		if _, ierr := r.importCentralRef(ctx, tenantUID, vault.UID, name, string(old)); ierr != nil && !errors.Is(ierr, errMigrationConflict) {
			return domain.Secret{}, ierr
		}
	} else {
		return domain.Secret{}, merr
	}
	if _, err := r.putRawSecretVersion(ctx, tenantUID, vault.UID, name, string(plaintext), "", nil); err != nil {
		return domain.Secret{}, err
	}
	return r.st.GetSecretForTenant(ctx, tenantUID, canonicalRef)
}

// DeleteSecretRef implements secrets.UnifiedStore on the canonical vault UID.
func (r *DBRepository) DeleteSecretRef(ctx context.Context, tenantUID, ref string) error {
	namespace, name, ok := splitLiteralSecretRef(ref)
	if !ok {
		return r.sec.DeleteDirect(ctx, tenantUID, ref)
	}
	vault, found, err := r.resolveVaultForRef(ctx, tenantUID, namespace)
	if err != nil {
		return err
	}
	if found {
		if derr := r.deleteRawSecretAll(ctx, tenantUID, vault.UID, name); derr != nil && !errors.Is(derr, store.ErrNotFound) {
			return derr
		}
	}
	if err := r.sec.DeleteDirect(ctx, tenantUID, ref); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}
