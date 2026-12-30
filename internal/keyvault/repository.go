package keyvault

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

// VaultRecord is the non-secret identity of a Key Vault in the canonical
// repository.
type VaultRecord struct {
	UID       string `json:"uid"`
	TenantUID string `json:"tenantUid"`
	Name      string `json:"name"`
	BaseURL   string `json:"baseUrl,omitempty"`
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
	GetKeyVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*KeyBundle, error)
	PutKeyVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name string, params KeyCreateParameters) (*KeyBundle, error)
	DeleteKeyVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*KeyBundle, error)

	ListCertificates(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL string) ([]CertificateItem, error)
	GetCertificateVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*CertificateBundle, error)
	PutCertificateVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name string, params CertificateCreateParameters) (*CertificateBundle, error)
	DeleteCertificateVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*CertificateBundle, error)
}

// ErrKeyCertUnsupported marks the keys/certificates persistence boundary: Task
// 10 persists canonical secrets only; keys and certificates are persisted by a
// later task and keep their in-memory data-plane handling for now.
var ErrKeyCertUnsupported = errors.New("keyvault: key and certificate persistence is not yet available")

// DBRepository implements VaultStore over the control-plane database. Metadata
// lives in keyvault_secret_versions rows; encrypted values live in the central
// secrets table through secrets.Service. The repository is stateless and safe
// for concurrent use; multiple instances over the same store observe each
// other's writes.
type DBRepository struct {
	st  *store.Store
	sec *secrets.Service

	mu      sync.Mutex
	nowFunc func() time.Time
}

// NewDBRepository builds a canonical repository over st and sec.
func NewDBRepository(st *store.Store, sec *secrets.Service) *DBRepository {
	return &DBRepository{st: st, sec: sec, nowFunc: time.Now}
}

func (r *DBRepository) nowUnix() int64 { return r.nowFunc().Unix() }

// EnsureVault resolves (or derives) the canonical vault UID for a tenant+vault
// name. A keyvault resource registered under the same tenant and name supplies
// its UID; otherwise a deterministic UID keeps data-plane-only vaults stable
// across instances and restarts.
func (r *DBRepository) EnsureVault(ctx context.Context, tenantUID, vault, baseURL string) (VaultRecord, error) {
	if res, err := r.findVaultResource(ctx, tenantUID, vault); err == nil {
		return VaultRecord{UID: res.UID, TenantUID: tenantUID, Name: vault, BaseURL: baseURL}, nil
	}
	return VaultRecord{UID: deterministicVaultUID(tenantUID, vault), TenantUID: tenantUID, Name: vault, BaseURL: baseURL}, nil
}

func (r *DBRepository) findVaultResource(ctx context.Context, tenantUID, vault string) (vaultResource, error) {
	rows, err := r.st.ListResourcesByProviderType(ctx, "security", "keyvault")
	if err != nil {
		return vaultResource{}, err
	}
	for _, row := range rows {
		if row.TenantUID == tenantUID && row.Name == vault {
			return vaultResource{UID: row.UID, TenantUID: row.TenantUID, Name: row.Name}, nil
		}
	}
	return vaultResource{}, store.ErrNotFound
}

// vaultResource is a minimal view of a keyvault resource used by EnsureVault.
type vaultResource struct {
	UID       string
	TenantUID string
	Name      string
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
	if _, err := r.sec.Reveal(ctx, tenantUID, ref); err == nil {
		_, err := r.sec.Rotate(ctx, tenantUID, ref, []byte(value))
		return err
	} else if errors.Is(err, store.ErrNotFound) {
		_, err := r.sec.Put(ctx, tenantUID, scopeUID, ref, []byte(value))
		return err
	} else {
		return err
	}
}

// putValue writes a version's value to its versioned ref and refreshes the
// current-version ref so secret://<vaultUID>/<name> always resolves to the
// latest value.
func (r *DBRepository) putValue(ctx context.Context, tenantUID, vaultUID, name, version, value string) error {
	if err := r.putOrRotate(ctx, tenantUID, vaultUID, versionedRef(vaultUID, name, version), value); err != nil {
		return err
	}
	return r.putOrRotate(ctx, tenantUID, vaultUID, currentRef(vaultUID, name), value)
}

// revealVersion reads a secret version's value, falling back to the current ref
// for compatibility with legacy central refs that predate versioned refs.
func (r *DBRepository) revealVersion(ctx context.Context, tenantUID, vaultUID, name, version string) (string, error) {
	plain, err := r.sec.Reveal(ctx, tenantUID, versionedRef(vaultUID, name, version))
	if err == nil {
		return string(plain), nil
	}
	if errors.Is(err, store.ErrNotFound) {
		cur, cerr := r.sec.Reveal(ctx, tenantUID, currentRef(vaultUID, name))
		if cerr == nil {
			return string(cur), nil
		}
		return "", err
	}
	return "", err
}

func secretBundleFromMeta(baseURL string, m store.KeyVaultSecretVersion, value string) *SecretBundle {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return &SecretBundle{
		Value:       value,
		ID:          base + "/secrets/" + m.Name + "/" + m.Version,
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
		ID:          base + "/secrets/" + m.Name + "/" + m.Version,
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
	if err := validateName(name); err != nil {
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
	if err := validateName(name); err != nil {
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
	if err := validateName(name); err != nil {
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
	now := r.nowUnix()
	version := randomVersion()
	if err := r.putValue(ctx, tenantUID, vaultUID, name, version, value); err != nil {
		return nil, mapSecretBackendError(err)
	}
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
	if err := r.st.CreateKeyVaultSecretVersion(ctx, meta); err != nil {
		return nil, mapSecretBackendError(err)
	}
	return secretBundleFromMeta(baseURL, meta, value), nil
}

// UpdateSecretVersion updates metadata and attributes of a secret version.
func (r *DBRepository) UpdateSecretVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string, params SecretUpdateParameters) (*SecretBundle, error) {
	if err := validateName(name); err != nil {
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
	return secretBundleFromMeta(baseURL, meta, ""), nil
}

// DeleteSecretVersion deletes a secret version, or all versions when version is
// empty.
func (r *DBRepository) DeleteSecretVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*SecretBundle, error) {
	if err := validateName(name); err != nil {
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
	now := r.nowUnix()
	out := secretBundleFromMeta(baseURL, meta, "")
	out.RecoveryID = baseURL + "/deletedsecrets/" + name + "/" + meta.Version
	out.DeletedDate = now
	out.ScheduledPurgeDate = now
	return out, nil
}

// refreshCurrentRef points the current-version ref at the latest version's
// value, or removes it when no versions remain.
func (r *DBRepository) refreshCurrentRef(ctx context.Context, tenantUID, vaultUID, name string) error {
	latest, err := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vaultUID, name, "")
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return r.sec.Delete(ctx, tenantUID, currentRef(vaultUID, name))
		}
		return err
	}
	value, err := r.revealVersion(ctx, tenantUID, vaultUID, name, latest.Version)
	if err != nil {
		return err
	}
	return r.putOrRotate(ctx, tenantUID, vaultUID, currentRef(vaultUID, name), value)
}

func (r *DBRepository) deleteSecretValue(ctx context.Context, tenantUID, vaultUID, name, version string) error {
	if err := r.sec.Delete(ctx, tenantUID, versionedRef(vaultUID, name, version)); err != nil {
		return err
	}
	return nil
}

func (r *DBRepository) deleteSecretValues(ctx context.Context, tenantUID, vaultUID, name string) error {
	rows, err := r.st.ListKeyVaultSecretVersions(ctx, tenantUID, vaultUID, name)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := r.sec.Delete(ctx, tenantUID, versionedRef(vaultUID, name, row.Version)); err != nil {
			return err
		}
	}
	return r.sec.Delete(ctx, tenantUID, currentRef(vaultUID, name))
}

// DeleteVaultSecrets removes all secret metadata rows and central secret refs
// for a vault. It is used by resource deprovisioning.
func (r *DBRepository) DeleteVaultSecrets(ctx context.Context, tenantUID, vaultUID string) error {
	if err := r.st.DeleteKeyVaultSecretsForVault(ctx, tenantUID, vaultUID); err != nil {
		return err
	}
	prefix := "secret://" + vaultUID + "/"
	rows, err := r.st.ListSecrets(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.TenantUID == tenantUID && strings.HasPrefix(row.Ref, prefix) {
			_ = r.sec.Delete(ctx, tenantUID, row.Ref)
		}
	}
	return nil
}

// Key and certificate persistence is a later task; these methods satisfy the
// VaultStore contract while the data plane keeps in-memory handling.

func (r *DBRepository) ListKeys(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL string) ([]KeyItem, error) {
	return nil, ErrKeyCertUnsupported
}
func (r *DBRepository) GetKeyVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*KeyBundle, error) {
	return nil, ErrKeyCertUnsupported
}
func (r *DBRepository) PutKeyVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name string, params KeyCreateParameters) (*KeyBundle, error) {
	return nil, ErrKeyCertUnsupported
}
func (r *DBRepository) DeleteKeyVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*KeyBundle, error) {
	return nil, ErrKeyCertUnsupported
}
func (r *DBRepository) ListCertificates(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL string) ([]CertificateItem, error) {
	return nil, ErrKeyCertUnsupported
}
func (r *DBRepository) GetCertificateVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*CertificateBundle, error) {
	return nil, ErrKeyCertUnsupported
}
func (r *DBRepository) PutCertificateVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name string, params CertificateCreateParameters) (*CertificateBundle, error) {
	return nil, ErrKeyCertUnsupported
}
func (r *DBRepository) DeleteCertificateVersion(ctx context.Context, tenantUID, vaultUID, vaultName, baseURL, name, version string) (*CertificateBundle, error) {
	return nil, ErrKeyCertUnsupported
}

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
		if raw, rerr := os.ReadFile(snapPath); rerr == nil && len(raw) > 0 {
			snapshot, lerr := LoadSecretSnapshot(snapPath, masterKey)
			if lerr != nil {
				return report, lerr
			}
			snapVersions = snapshot.Secrets
			report.VaultsMigrated++
		}

		// Latest snapshot value per name, for conflict detection.
		snapLatest := map[string]string{}
		for _, v := range snapVersions {
			if _, ok := snapLatest[v.Name]; !ok {
				snapLatest[v.Name] = v.Value
			}
		}

		// Central refs for this vault (current-version refs, no @version).
		prefix := "secret://" + vaultUID + "/"
		central := map[string]string{}
		for _, sec := range allSecrets {
			if sec.TenantUID != tenantUID || !strings.HasPrefix(sec.Ref, prefix) {
				continue
			}
			name := strings.TrimPrefix(sec.Ref, prefix)
			if name == "" || strings.Contains(name, "@") {
				continue
			}
			plain, rerr := repo.sec.Reveal(ctx, tenantUID, sec.Ref)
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
			imported, ierr := repo.importSecretVersion(ctx, tenantUID, vaultUID, v.Name, v.Version, v.Value, v.ContentType, v.Tags, v.Enabled, v.Created, v.Updated, v.Nbf, v.Exp)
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
			imported, ierr := repo.importSecretVersion(ctx, tenantUID, vaultUID, name, "", cv, "", nil, true, 0, 0, nil, nil)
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
	}
	sort.Strings(report.Conflicts)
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

// importSecretVersion writes a version's value and metadata unless the exact
// version already exists with the same value (idempotent) or a different value
// (conflict). An empty version is replaced with a fresh one.
func (r *DBRepository) importSecretVersion(ctx context.Context, tenantUID, vaultUID, name, version, value, contentType string, tags map[string]string, enabled bool, created, updated int64, nbf, exp *int64) (bool, error) {
	if version == "" {
		version = randomVersion()
	}
	_, err := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vaultUID, name, version)
	if err == nil {
		cur, cerr := r.revealVersion(ctx, tenantUID, vaultUID, name, version)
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
	if err := r.putValue(ctx, tenantUID, vaultUID, name, version, value); err != nil {
		return false, err
	}
	if created == 0 {
		created = r.nowUnix()
	}
	if updated == 0 {
		updated = created
	}
	if tags == nil {
		tags = map[string]string{}
	}
	meta := store.KeyVaultSecretVersion{
		UID:         randomHex(16),
		TenantUID:   tenantUID,
		VaultUID:    vaultUID,
		Name:        name,
		Version:     version,
		ContentType: contentType,
		Tags:        tags,
		Enabled:     enabled,
		Created:     created,
		Updated:     updated,
		Nbf:         nbf,
		Exp:         exp,
	}
	if err := r.st.CreateKeyVaultSecretVersion(ctx, meta); err != nil {
		return false, err
	}
	return true, nil
}
