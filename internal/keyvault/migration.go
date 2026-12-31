package keyvault

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha3"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

// VaultSetMigrationReport summarizes the legacy /vault/sets migration. It
// carries only counters and conflict identifiers, never secret values.
type VaultSetMigrationReport struct {
	SetsMigrated    int      `json:"setsMigrated"`
	SecretsImported int      `json:"secretsImported"`
	Conflicts       []string `json:"conflicts,omitempty"`
}

func (r VaultSetMigrationReport) String() string {
	return fmt.Sprintf("keyvault.VaultSetMigrationReport{sets=%d, imported=%d, conflicts=%d}", r.SetsMigrated, r.SecretsImported, len(r.Conflicts))
}

// SecretRefMigrationReport summarizes migration of central secret:// rows into
// the unified vaults/secret-versions registry, without values.
type SecretRefMigrationReport struct {
	VaultsMigrated  int      `json:"vaultsMigrated"`
	SecretsImported int      `json:"secretsImported"`
	Conflicts       []string `json:"conflicts,omitempty"`
}

func (r SecretRefMigrationReport) String() string {
	return fmt.Sprintf("keyvault.SecretRefMigrationReport{vaults=%d, imported=%d, conflicts=%d}", r.VaultsMigrated, r.SecretsImported, len(r.Conflicts))
}

var errLegacyVaultDecrypt = errors.New("legacy vault set decryption failed")

func deriveLegacySetKey(masterKey [32]byte, tenantUID, setUID string, keyVersion int) ([]byte, error) {
	info := fmt.Sprintf("set/%s/%s/v%d", tenantUID, setUID, keyVersion)
	return hkdf.Key(sha3.New256, masterKey[:], []byte("minicloud-vault/v1"), info, 32)
}

func legacyKeyFingerprint(key []byte) string {
	sum := sha3.Sum256(key)
	return fmt.Sprintf("%x", sum[:16])
}

func legacySetAAD(tenantUID, setUID, name string, keyVersion int, fingerprint string) []byte {
	return []byte(fmt.Sprintf("minicloud-vault:v1|tenant=%s|set=%s|name=%s|keyVersion=%d|keyFingerprint=%s", tenantUID, setUID, name, keyVersion, fingerprint))
}

// decryptLegacyVaultSet reproduces the historical HKDF/AES-GCM set decryption
// so existing vault_sets can be read once and imported into the unified model.
// Errors never include ciphertext or plaintext.
func decryptLegacyVaultSet(masterKey []byte, set domain.VaultSet) (map[string]string, error) {
	if len(masterKey) != 32 {
		return nil, errLegacyVaultDecrypt
	}
	var key [32]byte
	copy(key[:], masterKey)
	derived, err := deriveLegacySetKey(key, set.TenantUID, set.UID, set.KeyVersion)
	if err != nil {
		return nil, errLegacyVaultDecrypt
	}
	defer clear(derived)
	if legacyKeyFingerprint(derived) != set.KeyFingerprint {
		return nil, errLegacyVaultDecrypt
	}
	block, err := aes.NewCipher(derived)
	if err != nil {
		return nil, errLegacyVaultDecrypt
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errLegacyVaultDecrypt
	}
	if len(set.Nonce) != gcm.NonceSize() {
		return nil, errLegacyVaultDecrypt
	}
	plain, err := gcm.Open(nil, set.Nonce, set.Ciphertext, legacySetAAD(set.TenantUID, set.UID, set.Name, set.KeyVersion, set.KeyFingerprint))
	if err != nil {
		return nil, errLegacyVaultDecrypt
	}
	defer clear(plain)
	var entries map[string]string
	if err := json.Unmarshal(plain, &entries); err != nil {
		return nil, errLegacyVaultDecrypt
	}
	if entries == nil {
		entries = map[string]string{}
	}
	return entries, nil
}

// MigrateVaultSetsToKeyVault imports legacy encrypted vault_sets as platform
// KeyVaults (one vault per set, one versioned secret per entry) idempotently.
// Existing unified values are never overwritten: differences are reported as
// conflicts by vault UID and entry name only.
func MigrateVaultSetsToKeyVault(ctx context.Context, repo *DBRepository, masterKey []byte) (VaultSetMigrationReport, error) {
	var report VaultSetMigrationReport
	if repo == nil || repo.st == nil {
		return report, nil
	}
	sets, err := repo.st.ListAllVaultSetsRaw(ctx)
	if err != nil {
		return report, err
	}
	for _, set := range sets {
		existing, gerr := repo.st.GetKeyVaultVault(ctx, set.TenantUID, set.UID)
		already := gerr == nil
		if gerr != nil && !errors.Is(gerr, store.ErrNotFound) {
			return report, gerr
		}
		// A previously migrated set that has since been updated through the
		// unified facade is authoritative: do not re-check stale legacy values.
		if already && existing.Version > set.Version {
			continue
		}

		entries, derr := decryptLegacyVaultSet(masterKey, set)
		if derr != nil {
			// An undecryptable legacy row is reported as a conflict rather
			// than silently overwriting or deleting anything.
			report.Conflicts = append(report.Conflicts, "set:"+set.UID)
			continue
		}

		conflicts := map[string]bool{}
		imported := 0
		for name, value := range entries {
			latest, lerr := repo.st.GetKeyVaultSecretVersion(ctx, set.TenantUID, set.UID, name, "")
			if lerr == nil {
				existingValue, rerr := repo.revealVersion(ctx, set.TenantUID, set.UID, name, latest.Version)
				if rerr != nil {
					if errors.Is(rerr, store.ErrNotFound) {
						conflicts[name] = true
						continue
					}
					return report, rerr
				}
				if existingValue != value {
					conflicts[name] = true
				}
				continue
			}
			if !errors.Is(lerr, store.ErrNotFound) {
				return report, lerr
			}
			if already {
				// The vault was already migrated; a missing entry was deleted
				// deliberately later and must not be resurrected.
				continue
			}
			if _, err := repo.putRawSecretVersion(ctx, set.TenantUID, set.UID, name, value, "", nil); err != nil {
				return report, err
			}
			imported++
		}

		if !already {
			version := set.Version
			if version <= 0 {
				version = 1
			}
			keyVersion := set.KeyVersion
			if keyVersion <= 0 {
				keyVersion = 1
			}
			fp := set.KeyFingerprint
			if fp == "" {
				fp = vaultFingerprint(set.TenantUID, set.UID, set.Name, keyVersion)
			}
			createdAt := set.CreatedAt
			updatedAt := set.UpdatedAt
			if createdAt.IsZero() {
				createdAt = time.Now().UTC()
			}
			if updatedAt.IsZero() {
				updatedAt = createdAt
			}
			row := store.KeyVaultVault{
				UID: set.UID, TenantUID: set.TenantUID, Name: set.Name,
				Kind: VaultKindPlatform, Source: fmt.Sprintf("vault-set:v%d", set.Version),
				Version: version, KeyVersion: keyVersion, KeyFingerprint: fp,
				CreatedBy: set.CreatedBy, UpdatedBy: set.UpdatedBy,
				CreatedAt: createdAt.UTC(), UpdatedAt: updatedAt.UTC(),
			}
			if err := repo.st.CreateKeyVaultVault(ctx, row); err != nil {
				if !errors.Is(err, store.ErrConflict) {
					return report, err
				}
			} else {
				report.SetsMigrated++
				report.SecretsImported += imported
				if err := copyLegacyVaultSetHistory(ctx, repo, set); err != nil {
					return report, err
				}
			}
		}

		for name := range conflicts {
			report.Conflicts = append(report.Conflicts, "set:"+set.UID+"/"+name)
		}
	}
	sort.Strings(report.Conflicts)
	return report, nil
}

func copyLegacyVaultSetHistory(ctx context.Context, repo *DBRepository, set domain.VaultSet) error {
	versions, err := repo.st.ListVaultSetVersions(ctx, set.TenantUID, set.UID)
	if err == nil && len(versions) > 0 {
		created := false
		for _, v := range versions {
			uid := v.UID
			if uid == "" {
				uid = randomHex(16)
			}
			tenant := v.TenantUID
			if tenant == "" {
				tenant = set.TenantUID
			}
			if err := repo.st.CreateKeyVaultVaultVersion(ctx, store.KeyVaultVaultVersion{
				UID: uid, TenantUID: tenant, VaultUID: set.UID, Version: v.Version,
				Reason: v.Reason, Name: v.Name, KeyVersion: v.KeyVersion,
				KeyFingerprint: v.KeyFingerprint, EntryCount: v.EntryCount,
				CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt.UTC(),
			}); err != nil && !errors.Is(err, store.ErrConflict) {
				return err
			}
			created = true
		}
		if created {
			return nil
		}
	}
	uid := randomHex(16)
	return repo.st.CreateKeyVaultVaultVersion(ctx, store.KeyVaultVaultVersion{
		UID: uid, TenantUID: set.TenantUID, VaultUID: set.UID,
		Version: set.Version, Reason: "create", Name: set.Name,
		KeyVersion: set.KeyVersion, KeyFingerprint: set.KeyFingerprint,
		EntryCount: set.EntryCount, CreatedBy: set.CreatedBy, CreatedAt: set.CreatedAt.UTC(),
	})
}

func parseCurrentSecretRef(ref string) (namespace, name string, ok bool) {
	if !strings.HasPrefix(ref, "secret://") {
		return "", "", false
	}
	rest := strings.TrimPrefix(ref, "secret://")
	if rest == "" || strings.Contains(rest, "@") || strings.ContainsAny(rest, "\x00\r\n") {
		return "", "", false
	}
	idx := strings.IndexByte(rest, '/')
	if idx <= 0 || idx+1 >= len(rest) {
		return "", "", false
	}
	return rest[:idx], rest[idx+1:], true
}

// MigrateSecretRefsToKeyVault imports existing central secret:// rows (resource
// passwords, platform/edge bootstrap refs, etc.) into the unified registry so
// they are represented as versioned KeyVault secrets under internal or existing
// vaults. Existing metadata values are never overwritten; differences are
// reported by ref only, never by value.
func MigrateSecretRefsToKeyVault(ctx context.Context, repo *DBRepository) (SecretRefMigrationReport, error) {
	var report SecretRefMigrationReport
	if repo == nil || repo.st == nil {
		return report, nil
	}
	resources, err := repo.st.ListResourcesByProviderType(ctx, "security", "keyvault")
	if err != nil {
		return report, err
	}
	for _, res := range resources {
		if _, err := repo.EnsureVault(ctx, res.TenantUID, res.Name, ""); err != nil {
			return report, err
		}
	}
	rows, err := repo.st.ListSecrets(ctx)
	if err != nil {
		return report, err
	}
	for _, sec := range rows {
		namespace, name, ok := parseCurrentSecretRef(sec.Ref)
		if !ok {
			continue
		}
		if _, verr := repo.st.GetKeyVaultVault(ctx, sec.TenantUID, namespace); verr != nil {
			if !errors.Is(verr, store.ErrNotFound) {
				return report, verr
			}
			row := store.KeyVaultVault{
				UID: namespace, TenantUID: sec.TenantUID, Name: namespace,
				Kind: VaultKindInternal, Source: "secret-ref", Version: 1, KeyVersion: 1,
				KeyFingerprint: vaultFingerprint(sec.TenantUID, namespace, namespace, 1),
			}
			if err := repo.st.CreateKeyVaultVault(ctx, row); err != nil {
				if !errors.Is(err, store.ErrConflict) {
					return report, err
				}
			} else {
				report.VaultsMigrated++
			}
		}
		plain, rerr := repo.sec.RevealDirect(ctx, sec.TenantUID, sec.Ref)
		if rerr != nil {
			// Unreadable rows are left untouched; report by ref only.
			report.Conflicts = append(report.Conflicts, sec.Ref)
			continue
		}
		imported, ierr := repo.importCentralRef(ctx, sec.TenantUID, namespace, name, string(plain))
		if ierr != nil {
			if errors.Is(ierr, errMigrationConflict) {
				report.Conflicts = append(report.Conflicts, sec.Ref)
				continue
			}
			return report, ierr
		}
		if imported {
			report.SecretsImported++
		}
	}
	sort.Strings(report.Conflicts)
	return report, nil
}
