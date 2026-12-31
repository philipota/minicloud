package keyvault

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

// Vault kinds stored in the unified KeyVault registry.
const (
	VaultKindResource = "resource"
	VaultKindPlatform = "platform"
	VaultKindInternal = "internal"
)

// VaultRecord is the non-secret identity of a Key Vault in the canonical
// repository.
type VaultRecord struct {
	UID            string `json:"uid"`
	TenantUID      string `json:"tenantUid"`
	Name           string `json:"name"`
	Kind           string `json:"kind,omitempty"`
	Source         string `json:"source,omitempty"`
	Namespace      string `json:"namespace,omitempty"`
	BaseURL        string `json:"baseUrl,omitempty"`
	Version        int    `json:"version,omitempty"`
	KeyVersion     int    `json:"keyVersion,omitempty"`
	KeyFingerprint string `json:"keyFingerprint,omitempty"`
	CreatedBy      string `json:"createdBy,omitempty"`
	UpdatedBy      string `json:"updatedBy,omitempty"`
	CreatedAt      int64  `json:"createdAt,omitempty"`
	UpdatedAt      int64  `json:"updatedAt,omitempty"`
}

// VaultStore is the canonical Key Vault repository shared by the management
// plane (security/keyvault provider actions) and the data plane
// (/api/v1/keyvault). It stores non-secret metadata keyed by
// (tenantUID, vault, name, version) and encrypted values through secrets.Service
// under refs secret://<vaultUID>/<name>@<version> (the current-version ref
// secret://<vaultUID>/<name> remains authoritative for compatibility).
type VaultStore interface {
	EnsureVault(ctx context.Context, tenantUID, vault, baseURL string) (VaultRecord, error)

	ListSecrets(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL string) ([]SecretItem, error)
	ListSecretVersions(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name string) ([]SecretItem, error)
	GetSecretVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*SecretBundle, error)
	PutSecretVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name string, params SecretSetParameters) (*SecretBundle, error)
	UpdateSecretVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string, params SecretUpdateParameters) (*SecretBundle, error)
	DeleteSecretVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*SecretBundle, error)

	ListKeys(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL string) ([]KeyItem, error)
	ListKeyVersions(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name string) ([]KeyItem, error)
	GetKeyVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*KeyBundle, error)
	PutKeyVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name string, params KeyCreateParameters) (*KeyBundle, error)
	UpdateKeyVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string, params KeyUpdateParameters) (*KeyBundle, error)
	DeleteKeyVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*KeyBundle, error)

	ListCertificates(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL string) ([]CertificateItem, error)
	ListCertificateVersions(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name string) ([]CertificateItem, error)
	GetCertificateVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*CertificateBundle, error)
	PutCertificateVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name string, params CertificateCreateParameters) (*CertificateBundle, error)
	UpdateCertificateVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string, params CertificateUpdateParameters) (*CertificateBundle, error)
	DeleteCertificateVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*CertificateBundle, error)
}

// DBRepository implements VaultStore over the control-plane database. Metadata
// lives in keyvault_secret_versions rows; encrypted values live in the central
// secrets table through secrets.Service. The repository is stateless and safe
// for concurrent use; multiple instances over the same store observe each
// other's writes.
type DBRepository struct {
	st  *store.Store
	sec *secrets.Service

	nowFunc     func() time.Time
	certBackend CertificateBackend
	transit     TransitBackend

	// platformMu serializes platform vault mutations so optimistic If-Match
	// checks and their secret writes are atomic within this repository.
	platformMu sync.Mutex

	legacyKey    [32]byte
	legacyKeySet bool
}

// NewDBRepository builds a canonical repository over st and sec.
func NewDBRepository(st *store.Store, sec *secrets.Service) *DBRepository {
	return &DBRepository{st: st, sec: sec, nowFunc: time.Now, certBackend: NewDefaultCertificateBackend()}
}

// SetCertificateBackend overrides the certificate issuance backend (for example
// to delegate to the MiniCloud PKI). It must never return private key material.
func (r *DBRepository) SetCertificateBackend(backend CertificateBackend) {
	if r != nil && backend != nil {
		r.certBackend = backend
	}
}

// SetTransit overrides the symmetric/wrap key operation backend so that
// Encrypt/Decrypt/WrapKey/UnwrapKey delegate to the MiniCloud transit service
// instead of the in-process AES-GCM backend. When nil, the in-process backend
// that seals key material under key:// refs is used.
func (r *DBRepository) SetTransit(backend TransitBackend) {
	if r != nil && backend != nil {
		r.transit = backend
	}
}

func (r *DBRepository) nowUnix() int64 { return r.nowFunc().Unix() }

func vaultRecordFromStore(v store.KeyVaultVault, baseURL string) VaultRecord {
	return VaultRecord{
		UID: v.UID, TenantUID: v.TenantUID, Name: v.Name, Kind: v.Kind, Source: v.Source,
		Namespace: v.Namespace, BaseURL: baseURL, Version: v.Version, KeyVersion: v.KeyVersion,
		KeyFingerprint: v.KeyFingerprint, CreatedBy: v.CreatedBy, UpdatedBy: v.UpdatedBy,
		CreatedAt: v.CreatedAt.Unix(), UpdatedAt: v.UpdatedAt.Unix(),
	}
}

func storeVaultFromRecord(v VaultRecord) store.KeyVaultVault {
	now := time.Now().UTC()
	created := now
	updated := now
	if v.CreatedAt > 0 {
		created = time.Unix(v.CreatedAt, 0).UTC()
	}
	if v.UpdatedAt > 0 {
		updated = time.Unix(v.UpdatedAt, 0).UTC()
	}
	kind := v.Kind
	if kind == "" {
		kind = VaultKindResource
	}
	version := v.Version
	if version <= 0 {
		version = 1
	}
	keyVersion := v.KeyVersion
	if keyVersion <= 0 {
		keyVersion = 1
	}
	fp := v.KeyFingerprint
	if fp == "" {
		fp = vaultFingerprint(v.TenantUID, v.UID, v.Name, keyVersion)
	}
	return store.KeyVaultVault{
		UID: v.UID, TenantUID: v.TenantUID, Name: v.Name, Kind: kind, Source: v.Source,
		Namespace: v.Namespace, BaseURL: v.BaseURL, Version: version, KeyVersion: keyVersion,
		KeyFingerprint: fp, CreatedBy: v.CreatedBy, UpdatedBy: v.UpdatedBy,
		CreatedAt: created, UpdatedAt: updated,
	}
}

func vaultFingerprint(tenantUID, vaultUID, _ string, keyVersion int) string {
	sum := sha256.Sum256([]byte(tenantUID + "|" + vaultUID + "|kv" + fmt.Sprintf("%d", keyVersion)))
	return hex.EncodeToString(sum[:])
}

const internalVaultNamePrefix = "internal:"

func isReservedInternalName(name string) bool {
	return strings.HasPrefix(name, internalVaultNamePrefix)
}

// internalVaultUID derives a tenant-scoped deterministic vault UID for an
// internal secret:// namespace. The same namespace in two tenants maps to two
// distinct vault rows while the external ref stays secret://<namespace>/<name>.
func internalVaultUID(tenantUID, namespace string) string {
	sum := sha256.Sum256([]byte("internal-vault\x00" + tenantUID + "\x00" + namespace))
	return "internal-" + hex.EncodeToString(sum[:16])
}

func internalVaultName(namespace string) string {
	name := internalVaultNamePrefix + namespace
	if len(name) <= 128 {
		return name
	}
	sum := sha256.Sum256([]byte(namespace))
	return internalVaultNamePrefix + hex.EncodeToString(sum[:16])
}

func vaultRefNamespace(v store.KeyVaultVault) string {
	if v.Namespace != "" {
		return v.Namespace
	}
	return v.UID
}

// refNamespace returns the secret:// namespace used for a vault's current and
// versioned secret rows.
func (r *DBRepository) refNamespace(ctx context.Context, tenantUID, vaultUID string) string {
	if v, err := r.st.GetKeyVaultVault(ctx, tenantUID, vaultUID); err == nil && v.Namespace != "" {
		return v.Namespace
	}
	return vaultUID
}

// ResolveVault finds an existing vault for a data-plane request without
// persisting anything. When no vault exists it returns a deterministic
// non-persisted record so reads against unknown vaults stay empty/404 and never
// create registry rows.
func (r *DBRepository) ResolveVault(ctx context.Context, tenantUID, vault, baseURL string) (VaultRecord, bool, error) {
	if res, err := r.findVaultResource(ctx, tenantUID, vault); err == nil {
		if existing, gerr := r.st.GetKeyVaultVault(ctx, tenantUID, res.UID); gerr == nil {
			return vaultRecordFromStore(existing, baseURL), true, nil
		} else if !errors.Is(gerr, store.ErrNotFound) {
			return VaultRecord{}, false, gerr
		}
		if other, gerr := r.st.GetKeyVaultVaultByName(ctx, tenantUID, vault); gerr == nil && other.UID != res.UID {
			return VaultRecord{}, false, store.ErrConflict
		} else if gerr != nil && !errors.Is(gerr, store.ErrNotFound) {
			return VaultRecord{}, false, gerr
		}
		rec := VaultRecord{
			UID: res.UID, TenantUID: tenantUID, Name: vault, Kind: VaultKindResource,
			Source: "security/keyvault", BaseURL: baseURL, Version: 1, KeyVersion: 1,
			KeyFingerprint: vaultFingerprint(tenantUID, res.UID, vault, 1),
		}
		return rec, false, nil
	}
	if existing, err := r.st.GetKeyVaultVault(ctx, tenantUID, vault); err == nil {
		return vaultRecordFromStore(existing, baseURL), true, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return VaultRecord{}, false, err
	}
	if existing, err := r.st.GetKeyVaultVaultByName(ctx, tenantUID, vault); err == nil {
		return vaultRecordFromStore(existing, baseURL), true, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return VaultRecord{}, false, err
	}
	uid := deterministicVaultUID(tenantUID, vault)
	rec := VaultRecord{
		UID: uid, TenantUID: tenantUID, Name: vault, Kind: VaultKindInternal,
		Source: "data-plane", BaseURL: baseURL, Version: 1, KeyVersion: 1,
		KeyFingerprint: vaultFingerprint(tenantUID, uid, vault, 1),
	}
	return rec, false, nil
}

// EnsureVault resolves or creates the canonical vault metadata row for a
// valid authorized write. Vault names are unique per tenant; internal
// namespaces are reserved behind the internal: name prefix and cannot be
// recreated as user vaults.
func (r *DBRepository) EnsureVault(ctx context.Context, tenantUID, vault, baseURL string) (VaultRecord, error) {
	if res, err := r.findVaultResource(ctx, tenantUID, vault); err == nil {
		if existing, gerr := r.st.GetKeyVaultVault(ctx, tenantUID, res.UID); gerr == nil {
			if existing.Name != vault {
				if other, oerr := r.st.GetKeyVaultVaultByName(ctx, tenantUID, vault); oerr == nil && other.UID != existing.UID {
					return VaultRecord{}, store.ErrConflict
				} else if oerr != nil && !errors.Is(oerr, store.ErrNotFound) {
					return VaultRecord{}, oerr
				}
			}
			if existing.Kind != VaultKindResource || existing.Name != vault || existing.Namespace != "" {
				existing.Kind = VaultKindResource
				existing.Name = vault
				existing.Namespace = ""
				existing.BaseURL = baseURL
				if uerr := r.st.UpdateKeyVaultVault(ctx, existing, 0); uerr != nil {
					return VaultRecord{}, uerr
				}
			}
			return vaultRecordFromStore(existing, baseURL), nil
		} else if !errors.Is(gerr, store.ErrNotFound) {
			return VaultRecord{}, gerr
		}
		if other, oerr := r.st.GetKeyVaultVaultByName(ctx, tenantUID, vault); oerr == nil && other.UID != res.UID {
			return VaultRecord{}, store.ErrConflict
		} else if oerr != nil && !errors.Is(oerr, store.ErrNotFound) {
			return VaultRecord{}, oerr
		}
		if internal, ierr := r.st.GetKeyVaultVaultByNamespace(ctx, tenantUID, vault); ierr == nil && internal.Kind == VaultKindInternal && internal.UID != res.UID {
			return VaultRecord{}, store.ErrConflict
		} else if ierr != nil && !errors.Is(ierr, store.ErrNotFound) {
			return VaultRecord{}, ierr
		}
		rec := store.KeyVaultVault{
			UID: res.UID, TenantUID: tenantUID, Name: vault, Kind: VaultKindResource,
			Source: "security/keyvault", BaseURL: baseURL, Version: 1, KeyVersion: 1,
			KeyFingerprint: vaultFingerprint(tenantUID, res.UID, vault, 1),
		}
		if err := r.st.CreateKeyVaultVault(ctx, rec); err != nil {
			if errors.Is(err, store.ErrConflict) {
				if existing, gerr := r.st.GetKeyVaultVault(ctx, tenantUID, res.UID); gerr == nil {
					return vaultRecordFromStore(existing, baseURL), nil
				}
			}
			return VaultRecord{}, err
		}
		return vaultRecordFromStore(rec, baseURL), nil
	}

	if isReservedInternalName(vault) {
		return VaultRecord{}, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "vault name is reserved")
	}
	if existing, err := r.st.GetKeyVaultVault(ctx, tenantUID, vault); err == nil {
		return vaultRecordFromStore(existing, baseURL), nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return VaultRecord{}, err
	}
	if existing, err := r.st.GetKeyVaultVaultByName(ctx, tenantUID, vault); err == nil {
		return vaultRecordFromStore(existing, baseURL), nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return VaultRecord{}, err
	}
	// Reject a user vault name colliding with an internal namespace.
	if internal, err := r.st.GetKeyVaultVaultByNamespace(ctx, tenantUID, vault); err == nil && internal.Kind == VaultKindInternal {
		return VaultRecord{}, store.ErrConflict
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return VaultRecord{}, err
	}

	uid := deterministicVaultUID(tenantUID, vault)
	if existing, err := r.st.GetKeyVaultVault(ctx, tenantUID, uid); err == nil {
		return vaultRecordFromStore(existing, baseURL), nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return VaultRecord{}, err
	}
	rec := store.KeyVaultVault{
		UID: uid, TenantUID: tenantUID, Name: vault, Kind: VaultKindInternal,
		Source: "data-plane", BaseURL: baseURL, Version: 1, KeyVersion: 1,
		KeyFingerprint: vaultFingerprint(tenantUID, uid, vault, 1),
	}
	if err := r.st.CreateKeyVaultVault(ctx, rec); err != nil {
		if errors.Is(err, store.ErrConflict) {
			if existing, gerr := r.st.GetKeyVaultVault(ctx, tenantUID, uid); gerr == nil {
				return vaultRecordFromStore(existing, baseURL), nil
			}
			if existing, gerr := r.st.GetKeyVaultVaultByName(ctx, tenantUID, vault); gerr == nil {
				return vaultRecordFromStore(existing, baseURL), nil
			}
		}
		return VaultRecord{}, err
	}
	return vaultRecordFromStore(rec, baseURL), nil
}

func isVaultConflictError(err error) bool {
	var ke *Error
	return errors.As(err, &ke) && ke != nil && (ke.Code == ErrorCodeConflict || ke.Code == ErrorCodeBadParameter)
}

// EnsureResourceVault registers/updates a security/keyvault resource vault
// using its canonical resource UID, even if the resource row is not visible in
// the local store (for example provider unit tests or bootstrap ordering).
func (r *DBRepository) EnsureResourceVault(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL string) (VaultRecord, error) {
	if vaultUID == "" {
		return VaultRecord{}, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "vault uid is required")
	}
	if vaultName != "" && isReservedInternalName(vaultName) {
		return VaultRecord{}, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "vault name is reserved")
	}
	if existing, err := r.st.GetKeyVaultVault(ctx, tenantUID, vaultUID); err == nil {
		if vaultName != "" && existing.Name != vaultName {
			if other, oerr := r.st.GetKeyVaultVaultByName(ctx, tenantUID, vaultName); oerr == nil && other.UID != vaultUID {
				return VaultRecord{}, NewError(http.StatusConflict, ErrorCodeConflict, "vault name is in conflict")
			} else if oerr != nil && !errors.Is(oerr, store.ErrNotFound) {
				return VaultRecord{}, oerr
			}
		}
		if existing.Kind != VaultKindResource || (vaultName != "" && existing.Name != vaultName) || existing.Namespace != "" {
			if vaultName != "" {
				existing.Name = vaultName
			}
			existing.Kind = VaultKindResource
			existing.Namespace = ""
			existing.BaseURL = baseURL
			if err := r.st.UpdateKeyVaultVault(ctx, existing, 0); err != nil {
				if errors.Is(err, store.ErrConflict) {
					return VaultRecord{}, NewError(http.StatusConflict, ErrorCodeConflict, "vault name is in conflict")
				}
				return VaultRecord{}, err
			}
		}
		return vaultRecordFromStore(existing, baseURL), nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return VaultRecord{}, err
	}
	if vaultName == "" {
		vaultName = vaultUID
	}
	if existing, err := r.st.GetKeyVaultVaultByName(ctx, tenantUID, vaultName); err == nil && existing.UID != vaultUID {
		return VaultRecord{}, NewError(http.StatusConflict, ErrorCodeConflict, "vault name is in conflict")
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return VaultRecord{}, err
	}
	if internal, err := r.st.GetKeyVaultVaultByNamespace(ctx, tenantUID, vaultName); err == nil && internal.Kind == VaultKindInternal && internal.UID != vaultUID {
		return VaultRecord{}, NewError(http.StatusConflict, ErrorCodeConflict, "vault name is in conflict")
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return VaultRecord{}, err
	}
	rec := store.KeyVaultVault{
		UID: vaultUID, TenantUID: tenantUID, Name: vaultName, Kind: VaultKindResource,
		Source: "security/keyvault", BaseURL: baseURL, Version: 1, KeyVersion: 1,
		KeyFingerprint: vaultFingerprint(tenantUID, vaultUID, vaultName, 1),
	}
	if err := r.st.CreateKeyVaultVault(ctx, rec); err != nil {
		if errors.Is(err, store.ErrConflict) {
			if existing, gerr := r.st.GetKeyVaultVault(ctx, tenantUID, vaultUID); gerr == nil {
				return vaultRecordFromStore(existing, baseURL), nil
			}
			return VaultRecord{}, NewError(http.StatusConflict, ErrorCodeConflict, "vault name is in conflict")
		}
		return VaultRecord{}, err
	}
	return vaultRecordFromStore(rec, baseURL), nil
}

// ensureVaultForWrite validates/creates the vault registry row before a
// mutating operation writes secret/key/certificate data. It rejects reserved
// names and name collisions without persisting any value rows.
func (r *DBRepository) ensureVaultForWrite(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL string) error {
	if vaultUID == "" {
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "vault is required")
	}
	if existing, err := r.st.GetKeyVaultVault(ctx, tenantUID, vaultUID); err == nil {
		if existing.Namespace == "" && isReservedInternalName(existing.Name) {
			return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "vault name is reserved")
		}
		return nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if vaultName == "" {
		vaultName = vaultUID
	}
	if res, err := r.findVaultResource(ctx, tenantUID, vaultName); err == nil {
		if res.UID != vaultUID {
			return NewError(http.StatusConflict, ErrorCodeConflict, "vault identity is in conflict")
		}
		if _, err := r.EnsureVault(ctx, tenantUID, vaultName, baseURL); err != nil {
			if errors.Is(err, store.ErrConflict) {
				return NewError(http.StatusConflict, ErrorCodeConflict, "vault name is in conflict")
			}
			return err
		}
		return nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if isReservedInternalName(vaultName) {
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "vault name is reserved")
	}
	if existing, err := r.st.GetKeyVaultVaultByName(ctx, tenantUID, vaultName); err == nil {
		if existing.UID != vaultUID {
			return NewError(http.StatusConflict, ErrorCodeConflict, "vault name is in conflict")
		}
		return nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if internal, err := r.st.GetKeyVaultVaultByNamespace(ctx, tenantUID, vaultName); err == nil && internal.Kind == VaultKindInternal {
		return NewError(http.StatusConflict, ErrorCodeConflict, "vault name is in conflict")
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	now := time.Unix(r.nowUnix(), 0).UTC()
	row := store.KeyVaultVault{
		UID: vaultUID, TenantUID: tenantUID, Name: vaultName, Kind: VaultKindInternal,
		Source: "data-plane", BaseURL: baseURL, Version: 1, KeyVersion: 1,
		KeyFingerprint: vaultFingerprint(tenantUID, vaultUID, vaultName, 1),
		CreatedAt:      now, UpdatedAt: now,
	}
	if err := r.st.CreateKeyVaultVault(ctx, row); err != nil {
		if errors.Is(err, store.ErrConflict) {
			if existing, gerr := r.st.GetKeyVaultVault(ctx, tenantUID, vaultUID); gerr == nil {
				if existing.Namespace == "" && isReservedInternalName(existing.Name) {
					return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "vault name is reserved")
				}
				return nil
			}
			return NewError(http.StatusConflict, ErrorCodeConflict, "vault name is in conflict")
		}
		return err
	}
	return nil
}

// ensureInternalVaultForNamespace resolves or creates the tenant-scoped
// internal vault for a secret:// namespace, without shadowing an existing user
// vault addressed by name.
func (r *DBRepository) ensureInternalVaultForNamespace(ctx context.Context, tenantUID, namespace string) (store.KeyVaultVault, error) {
	if v, err := r.st.GetKeyVaultVaultByNamespace(ctx, tenantUID, namespace); err == nil {
		return v, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.KeyVaultVault{}, err
	}
	if v, err := r.st.GetKeyVaultVaultByName(ctx, tenantUID, namespace); err == nil {
		return v, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.KeyVaultVault{}, err
	}
	uid := internalVaultUID(tenantUID, namespace)
	if v, err := r.st.GetKeyVaultVault(ctx, tenantUID, uid); err == nil {
		return v, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.KeyVaultVault{}, err
	}
	now := time.Unix(r.nowUnix(), 0).UTC()
	row := store.KeyVaultVault{
		UID: uid, TenantUID: tenantUID, Name: internalVaultName(namespace),
		Kind: VaultKindInternal, Source: "secret-ref", Namespace: namespace,
		Version: 1, KeyVersion: 1,
		KeyFingerprint: vaultFingerprint(tenantUID, uid, namespace, 1),
		CreatedAt:      now, UpdatedAt: now,
	}
	if err := r.st.CreateKeyVaultVault(ctx, row); err != nil {
		if errors.Is(err, store.ErrConflict) {
			if v, gerr := r.st.GetKeyVaultVaultByNamespace(ctx, tenantUID, namespace); gerr == nil {
				return v, nil
			}
			if v, gerr := r.st.GetKeyVaultVaultByName(ctx, tenantUID, namespace); gerr == nil {
				return v, nil
			}
			if v, gerr := r.st.GetKeyVaultVault(ctx, tenantUID, uid); gerr == nil {
				return v, nil
			}
		}
		return store.KeyVaultVault{}, err
	}
	return row, nil
}

// GetVaultByUID returns a unified vault metadata record.
func (r *DBRepository) GetVaultByUID(ctx context.Context, tenantUID, vaultUID string) (VaultRecord, error) {
	v, err := r.st.GetKeyVaultVault(ctx, tenantUID, vaultUID)
	if err != nil {
		return VaultRecord{}, err
	}
	return vaultRecordFromStore(v, v.BaseURL), nil
}

// ListVaults returns all unified vaults for a tenant.
func (r *DBRepository) ListVaults(ctx context.Context, tenantUID string) ([]VaultRecord, error) {
	rows, err := r.st.ListKeyVaultVaults(ctx, tenantUID)
	if err != nil {
		return nil, err
	}
	out := make([]VaultRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, vaultRecordFromStore(row, row.BaseURL))
	}
	return out, nil
}

// DeleteVault removes all secret/key/certificate metadata and values plus the
// vault metadata row and history for a tenant+vault UID.
func (r *DBRepository) DeleteVault(ctx context.Context, tenantUID, vaultUID string) error {
	if err := r.DeleteVaultSecrets(ctx, tenantUID, vaultUID); err != nil {
		return err
	}
	if err := r.DeleteVaultKeys(ctx, tenantUID, vaultUID); err != nil {
		return err
	}
	if err := r.DeleteVaultCertificates(ctx, tenantUID, vaultUID); err != nil {
		return err
	}
	if err := r.st.DeleteKeyVaultVault(ctx, tenantUID, vaultUID); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}

func (r *DBRepository) findVaultResource(ctx context.Context, tenantUID, vault string) (vaultResource, error) {
	rows, err := r.st.ListResourcesByProviderType(ctx, "security", "keyvault")
	if err != nil {
		return vaultResource{}, err
	}
	for _, row := range rows {
		if row.TenantUID == tenantUID && row.Name == vault {
			return vaultResource{UID: row.UID, TenantUID: row.TenantUID, Name: row.Name, ProjectUID: row.ProjectUID, GroupUID: row.GroupUID}, nil
		}
	}
	return vaultResource{}, store.ErrNotFound
}

// vaultResource is a minimal view of a keyvault resource used by EnsureVault and
// vault-scoped RBAC.
type vaultResource struct {
	UID        string
	TenantUID  string
	Name       string
	ProjectUID string
	GroupUID   string
}

// ResolveVaultResource returns the keyvault resource identity for a tenant and
// vault name when one is registered, so callers can scope RBAC to the vault
// resource. ok is false when no resource is registered.
func (r *DBRepository) ResolveVaultResource(ctx context.Context, tenantUID, vault string) (uid, projectUID, groupUID string, ok bool) {
	res, err := r.findVaultResource(ctx, tenantUID, vault)
	if err != nil {
		return "", "", "", false
	}
	return res.UID, res.ProjectUID, res.GroupUID, true
}

func deterministicVaultUID(tenantUID, vault string) string {
	sum := sha256.Sum256([]byte(tenantUID + "\x00" + vault))
	return "vault-" + hex.EncodeToString(sum[:8])
}

func versionedRef(vaultUID, name, version string) string {
	return "secret://" + vaultUID + "/" + name + "@" + version
}

func currentRef(vaultUID, name string) string {
	return "secret://" + vaultUID + "/" + name
}

// putOrRotate writes value to ref, creating or rotating the central secret row.
func (r *DBRepository) putOrRotate(ctx context.Context, tenantUID, scopeUID, ref, value string) error {
	if _, err := r.sec.RevealDirect(ctx, tenantUID, ref); err == nil {
		_, err := r.sec.RotateDirect(ctx, tenantUID, ref, []byte(value))
		return err
	} else if errors.Is(err, store.ErrNotFound) {
		_, err := r.sec.PutDirect(ctx, tenantUID, scopeUID, ref, []byte(value))
		return err
	} else {
		return err
	}
}

// putSecretVersionAtomic seals a version's value and persists the versioned
// ref, the current-version ref and the metadata row in one store transaction so
// a crash can never leave an orphaned value or an invisible version. When
// updateCurrent is false the current ref is left untouched (it already holds the
// value, e.g. during central-ref import).
func (r *DBRepository) putSecretVersionAtomic(ctx context.Context, tenantUID, vaultUID, name, version, value string, meta store.KeyVaultSecretVersion, updateCurrent bool) error {
	refNS := r.refNamespace(ctx, tenantUID, vaultUID)
	versioned, err := r.sec.SealSecret(ctx, tenantUID, vaultUID, versionedRef(refNS, name, version), []byte(value))
	if err != nil {
		return err
	}
	var current domain.Secret
	var haveCurrent bool
	var currentExists bool
	if updateCurrent {
		cref := currentRef(refNS, name)
		if _, rerr := r.sec.RevealDirect(ctx, tenantUID, cref); rerr == nil {
			cur, serr := r.sec.RotateSecretSeal(ctx, tenantUID, cref, []byte(value))
			if serr != nil {
				return serr
			}
			current = cur
			haveCurrent = true
			currentExists = true
		} else if errors.Is(rerr, store.ErrNotFound) {
			cur, serr := r.sec.SealSecret(ctx, tenantUID, vaultUID, cref, []byte(value))
			if serr != nil {
				return serr
			}
			current = cur
			haveCurrent = true
			currentExists = false
		} else {
			return rerr
		}
	}
	var currentPtr *domain.Secret
	if haveCurrent {
		currentPtr = &current
	}
	return r.st.PutKeyVaultSecretAtomic(ctx, versioned, currentPtr, currentExists, meta)
}

// revealVersion reads a secret version's value, falling back to the current ref
// for compatibility with legacy central refs that predate versioned refs.
func (r *DBRepository) revealVersion(ctx context.Context, tenantUID, vaultUID, name, version string) (string, error) {
	refNS := r.refNamespace(ctx, tenantUID, vaultUID)
	plain, err := r.sec.RevealDirect(ctx, tenantUID, versionedRef(refNS, name, version))
	if err == nil {
		return string(plain), nil
	}
	if errors.Is(err, store.ErrNotFound) {
		cur, cerr := r.sec.RevealDirect(ctx, tenantUID, currentRef(refNS, name))
		if cerr == nil {
			return string(cur), nil
		} else if !errors.Is(cerr, store.ErrNotFound) {
			return "", cerr
		}
		return "", err
	}
	return "", err
}

func secretBundleFromMeta(baseURL string, m store.KeyVaultSecretVersion, value string) *SecretBundle {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return &SecretBundle{
		Value:       value,
		ID:          base + "/secrets/" + url.PathEscape(m.Name) + "/" + m.Version,
		Name:        m.Name,
		ContentType: m.ContentType,
		Tags:        cloneTags(m.Tags),
		Attributes: SecretAttributes{
			Enabled:       m.Enabled,
			Created:       m.Created,
			Updated:       m.Updated,
			Nbf:           clonePtr(m.Nbf),
			Exp:           clonePtr(m.Exp),
			RecoveryLevel: "Purgeable",
		},
	}
}

func secretItemFromMeta(baseURL string, m store.KeyVaultSecretVersion) SecretItem {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return SecretItem{
		ID:          base + "/secrets/" + url.PathEscape(m.Name) + "/" + m.Version,
		Name:        m.Name,
		ContentType: m.ContentType,
		Tags:        cloneTags(m.Tags),
		Attributes: SecretAttributes{
			Enabled:       m.Enabled,
			Created:       m.Created,
			Updated:       m.Updated,
			Nbf:           clonePtr(m.Nbf),
			Exp:           clonePtr(m.Exp),
			RecoveryLevel: "Purgeable",
		},
	}
}

func mapStoreNotFound(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrNotFound) {
		return NewError(http.StatusNotFound, ErrorCodeSecretNotFound, "the requested secret was not found")
	}
	return err
}

// validateSecretName enforces Azure's strict name grammar on resource vaults,
// while platform vaults and internal vaults accept legacy/extended names
// (including safely encoded slash-separated names).
func (r *DBRepository) validateSecretName(ctx context.Context, tenantUID, vaultUID, name string) *Error {
	if err := validateName(name); err == nil {
		return nil
	}
	if v, err := r.st.GetKeyVaultVault(ctx, tenantUID, vaultUID); err == nil && (v.Kind == VaultKindPlatform || v.Kind == VaultKindInternal) {
		return validatePlatformEntryName(name)
	}
	return validateName(name)
}

func validateVersionToken(version string) *Error {
	if version == "" {
		return nil
	}
	if len(version) > 128 || version == "." || version == ".." {
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "version is invalid")
	}
	for _, r := range version {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			continue
		}
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "version is invalid")
	}
	return nil
}

// ListSecrets returns the latest version metadata for every secret in a vault.
func (r *DBRepository) ListSecrets(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL string) ([]SecretItem, error) {
	rows, err := r.st.ListKeyVaultSecrets(ctx, tenantUID, vaultUID)
	if err != nil {
		return nil, mapSecretBackendError(err)
	}
	items := make([]SecretItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, secretItemFromMeta(baseURL, row))
	}
	return items, nil
}

// ListSecretVersions returns metadata for every version of a secret.
func (r *DBRepository) ListSecretVersions(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name string) ([]SecretItem, error) {
	if err := r.validateSecretName(ctx, tenantUID, vaultUID, name); err != nil {
		return nil, err
	}
	rows, err := r.st.ListKeyVaultSecretVersions(ctx, tenantUID, vaultUID, name)
	if err != nil {
		return nil, mapSecretBackendError(err)
	}
	if len(rows) == 0 {
		return nil, NewError(http.StatusNotFound, ErrorCodeSecretNotFound, "the requested secret was not found")
	}
	items := make([]SecretItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, secretItemFromMeta(baseURL, row))
	}
	return items, nil
}

// GetSecretVersion returns a secret version (latest when version is empty).
func (r *DBRepository) GetSecretVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*SecretBundle, error) {
	if err := r.validateSecretName(ctx, tenantUID, vaultUID, name); err != nil {
		return nil, err
	}
	if err := validateVersionToken(version); err != nil {
		return nil, err
	}
	meta, err := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vaultUID, name, version)
	if err != nil {
		return nil, mapStoreNotFound(err)
	}
	value, err := r.revealVersion(ctx, tenantUID, vaultUID, name, meta.Version)
	if err != nil {
		return nil, mapSecretBackendError(err)
	}
	return secretBundleFromMeta(baseURL, meta, value), nil
}

// PutSecretVersion creates a new version of a secret.
func (r *DBRepository) PutSecretVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name string, params SecretSetParameters) (*SecretBundle, error) {
	if err := r.validateSecretName(ctx, tenantUID, vaultUID, name); err != nil {
		return nil, err
	}
	if params.Value == nil {
		return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "value is required")
	}
	value := *params.Value
	if len(value) > maxSecretBytes {
		return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "secret value is too large")
	}
	enabled := true
	var nbf, exp *int64
	if err := applyAttributes(&enabled, &nbf, &exp, params.Attributes); err != nil {
		return nil, err
	}
	if err := r.ensureVaultForWrite(ctx, tenantUID, vaultUID, vaultName, baseURL); err != nil {
		return nil, mapSecretBackendError(err)
	}
	now := r.nowUnix()
	version := randomVersion()
	meta := store.KeyVaultSecretVersion{
		UID:         randomHex(16),
		TenantUID:   tenantUID,
		VaultUID:    vaultUID,
		Name:        name,
		Version:     version,
		ContentType: params.ContentType,
		Tags:        cloneTags(params.Tags),
		Enabled:     enabled,
		Created:     now,
		Updated:     now,
		Nbf:         nbf,
		Exp:         exp,
	}
	if err := r.putSecretVersionAtomic(ctx, tenantUID, vaultUID, name, version, value, meta, true); err != nil {
		return nil, mapSecretBackendError(err)
	}
	if err := r.syncPlatformVaultMutation(ctx, tenantUID, vaultUID, "update"); err != nil {
		return nil, mapSecretBackendError(err)
	}
	return secretBundleFromMeta(baseURL, meta, value), nil
}

// UpdateSecretVersion updates metadata and attributes of a secret version.
func (r *DBRepository) UpdateSecretVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string, params SecretUpdateParameters) (*SecretBundle, error) {
	if err := r.validateSecretName(ctx, tenantUID, vaultUID, name); err != nil {
		return nil, err
	}
	if err := validateVersionToken(version); err != nil {
		return nil, err
	}
	meta, err := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vaultUID, name, version)
	if err != nil {
		return nil, mapStoreNotFound(err)
	}
	if cerr := checkIfMatch(params.IfMatch, meta.Version); cerr != nil {
		return nil, cerr
	}
	enabled := meta.Enabled
	nbf := clonePtr(meta.Nbf)
	exp := clonePtr(meta.Exp)
	if err := applyAttributes(&enabled, &nbf, &exp, params.Attributes); err != nil {
		return nil, err
	}
	contentType := meta.ContentType
	if params.ContentType != nil {
		contentType = *params.ContentType
	}
	tags := meta.Tags
	if params.Tags != nil {
		tags = cloneTags(*params.Tags)
	}
	updated := r.nowUnix()
	if err := r.st.UpdateKeyVaultSecretVersion(ctx, tenantUID, vaultUID, name, meta.Version, contentType, tags, enabled, updated, nbf, exp); err != nil {
		return nil, mapStoreNotFound(err)
	}
	meta.ContentType = contentType
	meta.Tags = tags
	meta.Enabled = enabled
	meta.Updated = updated
	meta.Nbf = nbf
	meta.Exp = exp
	if err := r.syncPlatformVaultMutation(ctx, tenantUID, vaultUID, "update"); err != nil {
		return nil, mapSecretBackendError(err)
	}
	return secretBundleFromMeta(baseURL, meta, ""), nil
}

// DeleteSecretVersion deletes a secret version, or all versions when version is
// empty.
func (r *DBRepository) DeleteSecretVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*SecretBundle, error) {
	if err := r.validateSecretName(ctx, tenantUID, vaultUID, name); err != nil {
		return nil, err
	}
	if err := validateVersionToken(version); err != nil {
		return nil, err
	}
	meta, err := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vaultUID, name, version)
	if err != nil {
		return nil, mapStoreNotFound(err)
	}
	if version == "" {
		if err := r.deleteSecretValues(ctx, tenantUID, vaultUID, name); err != nil {
			return nil, mapSecretBackendError(err)
		}
		if err := r.st.DeleteKeyVaultSecretVersion(ctx, tenantUID, vaultUID, name, ""); err != nil {
			return nil, mapSecretBackendError(err)
		}
	} else {
		if err := r.deleteSecretValue(ctx, tenantUID, vaultUID, name, meta.Version); err != nil {
			return nil, mapSecretBackendError(err)
		}
		if err := r.st.DeleteKeyVaultSecretVersion(ctx, tenantUID, vaultUID, name, version); err != nil {
			return nil, mapSecretBackendError(err)
		}
		// Refresh the current ref to the new latest version (or clear it when no
		// versions remain) so secret://<vaultUID>/<name> stays authoritative.
		if err := r.refreshCurrentRef(ctx, tenantUID, vaultUID, name); err != nil {
			return nil, mapSecretBackendError(err)
		}
	}
	if err := r.syncPlatformVaultMutation(ctx, tenantUID, vaultUID, "update"); err != nil {
		return nil, mapSecretBackendError(err)
	}
	now := r.nowUnix()
	out := secretBundleFromMeta(baseURL, meta, "")
	out.RecoveryID = strings.TrimRight(baseURL, "/") + "/deletedsecrets/" + url.PathEscape(name) + "/" + meta.Version
	out.DeletedDate = now
	out.ScheduledPurgeDate = now
	return out, nil
}

// refreshCurrentRef points the current-version ref at the latest version's
// value, or removes it when no versions remain.
func (r *DBRepository) refreshCurrentRef(ctx context.Context, tenantUID, vaultUID, name string) error {
	refNS := r.refNamespace(ctx, tenantUID, vaultUID)
	latest, err := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vaultUID, name, "")
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return r.sec.DeleteDirect(ctx, tenantUID, currentRef(refNS, name))
		}
		return err
	}
	value, err := r.revealVersion(ctx, tenantUID, vaultUID, name, latest.Version)
	if err != nil {
		return err
	}
	return r.putOrRotate(ctx, tenantUID, vaultUID, currentRef(refNS, name), value)
}

func (r *DBRepository) deleteSecretValue(ctx context.Context, tenantUID, vaultUID, name, version string) error {
	refNS := r.refNamespace(ctx, tenantUID, vaultUID)
	if err := r.sec.DeleteDirect(ctx, tenantUID, versionedRef(refNS, name, version)); err != nil {
		return err
	}
	return nil
}

func (r *DBRepository) deleteSecretValues(ctx context.Context, tenantUID, vaultUID, name string) error {
	refNS := r.refNamespace(ctx, tenantUID, vaultUID)
	rows, err := r.st.ListKeyVaultSecretVersions(ctx, tenantUID, vaultUID, name)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := r.sec.DeleteDirect(ctx, tenantUID, versionedRef(refNS, name, row.Version)); err != nil {
			return err
		}
	}
	return r.sec.DeleteDirect(ctx, tenantUID, currentRef(refNS, name))
}

// DeleteVaultSecrets removes all secret metadata rows and central secret refs
// for a vault. It is used by resource deprovisioning.
func (r *DBRepository) DeleteVaultSecrets(ctx context.Context, tenantUID, vaultUID string) error {
	refNS := r.refNamespace(ctx, tenantUID, vaultUID)
	if err := r.st.DeleteKeyVaultSecretsForVault(ctx, tenantUID, vaultUID); err != nil {
		return err
	}
	prefix := "secret://" + refNS + "/"
	rows, err := r.st.ListSecrets(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.TenantUID == tenantUID && strings.HasPrefix(row.Ref, prefix) {
			_ = r.sec.DeleteDirect(ctx, tenantUID, row.Ref)
		}
	}
	return nil
}

// Key and certificate persistence lives in repository_keys_certs.go.

// SnapshotPath returns the per-(tenant, vault) encrypted snapshot path. Hashing
// the key keeps arbitrary vault names out of filesystem paths.
func SnapshotPath(stateDir, tenantUID, vault string) string {
	if strings.TrimSpace(stateDir) == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(tenantUID + "|" + vault))
	return filepath.Join(stateDir, "keyvault", fmt.Sprintf("%x.snapshot.json", sum[:]))
}

// MigrationReport summarizes a snapshot/central-ref migration without ever
// carrying secret values.
type MigrationReport struct {
	VaultsMigrated  int      `json:"vaultsMigrated"`
	SecretsImported int      `json:"secretsImported"`
	Conflicts       []string `json:"conflicts,omitempty"`
}

// String returns a redacted, value-free summary.
func (m MigrationReport) String() string {
	return fmt.Sprintf("keyvault.MigrationReport{vaults=%d, imported=%d, conflicts=%d}", m.VaultsMigrated, m.SecretsImported, len(m.Conflicts))
}

var errMigrationConflict = errors.New("keyvault migration conflict")

// MigrateKeyVaultSnapshots imports encrypted snapshot secrets and central refs
// into the canonical repository idempotently. Conflicting snapshot/central
// values for the same vault/name are reported by name only and are never
// overwritten.
func MigrateKeyVaultSnapshots(ctx context.Context, repo *DBRepository, stateDir string) (MigrationReport, error) {
	var report MigrationReport
	stateDir = strings.TrimSpace(stateDir)
	if stateDir == "" || repo == nil {
		return report, nil
	}
	masterKey, err := loadKeyVaultMasterKey(stateDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return report, nil
		}
		return report, err
	}
	resources, err := repo.st.ListResourcesByProviderType(ctx, "security", "keyvault")
	if err != nil {
		return report, err
	}
	allSecrets, err := repo.st.ListSecrets(ctx)
	if err != nil {
		return report, err
	}
	for _, res := range resources {
		tenantUID, vaultUID, vaultName := res.TenantUID, res.UID, res.Name
		snapPath := SnapshotPath(stateDir, tenantUID, vaultName)

		var snapVersions []PersistedSecretVersion
		haveSnapshot := false
		if raw, rerr := os.ReadFile(snapPath); rerr == nil && len(raw) > 0 {
			snapshot, lerr := LoadSecretSnapshot(snapPath, masterKey)
			if lerr != nil {
				return report, lerr
			}
			snapVersions = snapshot.Secrets
			haveSnapshot = true
			report.VaultsMigrated++
		}

		// Latest snapshot value per name, for conflict detection. Snapshots are
		// written oldest-first, so keep the last occurrence (newest).
		snapLatest := map[string]string{}
		for _, v := range snapVersions {
			snapLatest[v.Name] = v.Value
		}

		// Central refs for this vault (current-version refs, no @version).
		prefix := "secret://" + repo.refNamespace(ctx, tenantUID, vaultUID) + "/"
		central := map[string]string{}
		for _, sec := range allSecrets {
			if sec.TenantUID != tenantUID || !strings.HasPrefix(sec.Ref, prefix) {
				continue
			}
			name := strings.TrimPrefix(sec.Ref, prefix)
			if name == "" || strings.Contains(name, "@") {
				continue
			}
			plain, rerr := repo.sec.RevealDirect(ctx, tenantUID, sec.Ref)
			if rerr != nil {
				continue
			}
			central[name] = string(plain)
		}

		conflicts := map[string]bool{}
		for name, cv := range central {
			if sv, ok := snapLatest[name]; ok && sv != cv {
				conflicts[name] = true
			}
		}

		for _, v := range snapVersions {
			if conflicts[v.Name] {
				continue
			}
			imported, ierr := repo.importSnapshotVersion(ctx, tenantUID, vaultUID, v)
			if ierr != nil {
				if errors.Is(ierr, errMigrationConflict) {
					conflicts[v.Name] = true
					continue
				}
				return report, ierr
			}
			if imported {
				report.SecretsImported++
			}
		}

		for name, cv := range central {
			if conflicts[name] {
				continue
			}
			if _, ok := snapLatest[name]; ok {
				continue // already imported from snapshot
			}
			imported, ierr := repo.importCentralRef(ctx, tenantUID, vaultUID, name, cv)
			if ierr != nil {
				if errors.Is(ierr, errMigrationConflict) {
					conflicts[name] = true
					continue
				}
				return report, ierr
			}
			if imported {
				report.SecretsImported++
			}
		}

		for name := range conflicts {
			report.Conflicts = append(report.Conflicts, name)
		}

		// Archive the migrated snapshot only when this vault produced no
		// conflict. A conflicting snapshot stays in place so the conflict is
		// re-reported on every restart and its value is never silently imported
		// or overwritten by the central ref.
		if haveSnapshot && len(conflicts) == 0 {
			if aerr := archiveSnapshot(stateDir, snapPath); aerr != nil && !os.IsNotExist(aerr) {
				return report, aerr
			}
		}
	}
	sort.Strings(report.Conflicts)
	// Retire keyvault.key only once the migration is fully verified (no
	// conflicts). Conflicting snapshots stay archived and still decryptable with
	// the key for manual resolution.
	if len(report.Conflicts) == 0 {
		if err := retireKeyVaultKey(stateDir); err != nil && !os.IsNotExist(err) {
			return report, err
		}
	}
	return report, nil
}

func loadKeyVaultMasterKey(stateDir string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(stateDir, "keyvault.key"))
	if err != nil {
		return nil, err
	}
	if len(raw) != 32 {
		return nil, errors.New("keyvault: master key must be 32 bytes")
	}
	return raw, nil
}

// archiveSnapshot moves a migrated snapshot into keyvault/archive so the backup
// is preserved rather than silently deleted.
func archiveSnapshot(stateDir, snapPath string) error {
	archiveDir := filepath.Join(stateDir, "keyvault", "archive")
	if err := os.MkdirAll(archiveDir, 0o700); err != nil {
		return err
	}
	return os.Rename(snapPath, filepath.Join(archiveDir, filepath.Base(snapPath)))
}

// retireKeyVaultKey renames keyvault.key once the snapshot migration has been
// verified, so the legacy snapshot key is no longer used.
func retireKeyVaultKey(stateDir string) error {
	keyPath := filepath.Join(stateDir, "keyvault.key")
	if _, err := os.Stat(keyPath); err != nil {
		return err
	}
	return os.Rename(keyPath, filepath.Join(stateDir, "keyvault.key.migrated"))
}

// importSnapshotVersion writes a snapshot secret version's value and metadata
// unless the exact version already exists with the same value (idempotent) or a
// different value (conflict). The current ref is refreshed to the imported
// version.
func (r *DBRepository) importSnapshotVersion(ctx context.Context, tenantUID, vaultUID string, v PersistedSecretVersion) (bool, error) {
	_, err := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vaultUID, v.Name, v.Version)
	if err == nil {
		cur, cerr := r.revealVersion(ctx, tenantUID, vaultUID, v.Name, v.Version)
		if cerr != nil {
			return false, cerr
		}
		if cur == v.Value {
			return false, nil
		}
		return false, errMigrationConflict
	} else if !errors.Is(err, store.ErrNotFound) {
		return false, err
	}
	created := v.Created
	if created == 0 {
		created = r.nowUnix()
	}
	updated := v.Updated
	if updated == 0 {
		updated = created
	}
	tags := v.Tags
	if tags == nil {
		tags = map[string]string{}
	}
	meta := store.KeyVaultSecretVersion{
		UID:         randomHex(16),
		TenantUID:   tenantUID,
		VaultUID:    vaultUID,
		Name:        v.Name,
		Version:     v.Version,
		ContentType: v.ContentType,
		Tags:        tags,
		Enabled:     v.Enabled,
		Created:     created,
		Updated:     updated,
		Nbf:         v.Nbf,
		Exp:         v.Exp,
	}
	if err := r.putSecretVersionAtomic(ctx, tenantUID, vaultUID, v.Name, v.Version, v.Value, meta, true); err != nil {
		return false, err
	}
	return true, nil
}

// importCentralRef imports a provider-created central current-version ref as a
// single version, idempotently: if metadata already exists with the same value
// it is skipped (no new version), and if it exists with a different value it is
// reported as a conflict. The current ref is left untouched because it already
// holds the value being imported.
func (r *DBRepository) importCentralRef(ctx context.Context, tenantUID, vaultUID, name, value string) (bool, error) {
	latest, err := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vaultUID, name, "")
	if err == nil {
		cur, cerr := r.revealVersion(ctx, tenantUID, vaultUID, name, latest.Version)
		if cerr != nil {
			return false, cerr
		}
		if cur == value {
			return false, nil
		}
		return false, errMigrationConflict
	} else if !errors.Is(err, store.ErrNotFound) {
		return false, err
	}
	version := randomVersion()
	now := r.nowUnix()
	meta := store.KeyVaultSecretVersion{
		UID:       randomHex(16),
		TenantUID: tenantUID,
		VaultUID:  vaultUID,
		Name:      name,
		Version:   version,
		Enabled:   true,
		Created:   now,
		Updated:   now,
	}
	if err := r.putSecretVersionAtomic(ctx, tenantUID, vaultUID, name, version, value, meta, false); err != nil {
		return false, err
	}
	return true, nil
}
