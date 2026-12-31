package keyvault

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

const (
	platformMaxNameRunes   = 128
	platformMaxEntryKey    = 128
	platformMaxEntries     = 512
	platformMaxValueBytes  = 64 << 10
	platformMaxEntriesJSON = 1 << 20
)

func validatePlatformSetName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > platformMaxNameRunes || strings.ContainsAny(name, "\x00\r\n\t") || isReservedInternalName(name) {
		return "", fmt.Errorf("données de coffre invalides: nom invalide")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("données de coffre invalides: nom invalide")
		}
	}
	return name, nil
}

// validatePlatformEntryName preserves the legacy /vault/sets entry-name
// grammar (for example api_key, client_secret or db.password) for platform
// vaults, while Azure-compatible validation remains enforced for resource and
// internal vaults.
func validatePlatformEntryName(name string) *Error {
	if name == "" || name != strings.TrimSpace(name) || len(name) > platformMaxEntryKey || strings.ContainsAny(name, "\x00\r\n\t\\") {
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "name is invalid")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "name is invalid")
		}
	}
	if strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") || strings.Contains(name, "//") {
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "name is invalid")
	}
	for _, segment := range strings.Split(name, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "name is invalid")
		}
	}
	return nil
}

func normalizePlatformEntries(entries map[string]string) (map[string]string, error) {
	if entries == nil {
		return map[string]string{}, nil
	}
	if len(entries) > platformMaxEntries {
		return nil, fmt.Errorf("données de coffre invalides: trop d'entrées")
	}
	out := make(map[string]string, len(entries))
	total := 0
	for rawKey, value := range entries {
		if strings.ContainsAny(rawKey, "\x00\r\n\t") {
			return nil, fmt.Errorf("données de coffre invalides: clé d'entrée invalide")
		}
		key := strings.TrimSpace(rawKey)
		if key == "" || len(key) > platformMaxEntryKey {
			return nil, fmt.Errorf("données de coffre invalides: clé d'entrée invalide")
		}
		for _, r := range key {
			if r < 0x20 || r == 0x7f {
				return nil, fmt.Errorf("données de coffre invalides: clé d'entrée invalide")
			}
		}
		if _, exists := out[key]; exists {
			return nil, fmt.Errorf("données de coffre invalides: clé d'entrée dupliquée: %s", key)
		}
		if len(value) > platformMaxValueBytes {
			return nil, fmt.Errorf("données de coffre invalides: valeur trop longue pour %s", key)
		}
		total += len(key) + len(value)
		if total > platformMaxEntriesJSON {
			return nil, fmt.Errorf("données de coffre invalides: coffre trop volumineux")
		}
		out[key] = value
	}
	return out, nil
}

func (r *DBRepository) putRawSecretVersion(ctx context.Context, tenantUID, vaultUID, name, value, contentType string, tags map[string]string) (store.KeyVaultSecretVersion, error) {
	if len(value) > platformMaxValueBytes {
		return store.KeyVaultSecretVersion{}, NewError(0, ErrorCodeBadParameter, "secret value is too large")
	}
	now := r.nowUnix()
	meta := store.KeyVaultSecretVersion{
		UID: randomHex(16), TenantUID: tenantUID, VaultUID: vaultUID, Name: name,
		Version: randomVersion(), ContentType: contentType, Tags: cloneTags(tags),
		Enabled: true, Created: now, Updated: now,
	}
	if err := r.putSecretVersionAtomic(ctx, tenantUID, vaultUID, name, meta.Version, value, meta, true); err != nil {
		return store.KeyVaultSecretVersion{}, err
	}
	return meta, nil
}

func (r *DBRepository) revealRawLatest(ctx context.Context, tenantUID, vaultUID, name string) (string, error) {
	meta, err := r.st.GetKeyVaultSecretVersion(ctx, tenantUID, vaultUID, name, "")
	if err != nil {
		return "", err
	}
	return r.revealVersion(ctx, tenantUID, vaultUID, name, meta.Version)
}

func (r *DBRepository) deleteRawSecretAll(ctx context.Context, tenantUID, vaultUID, name string) error {
	refNS := r.refNamespace(ctx, tenantUID, vaultUID)
	rows, err := r.st.ListKeyVaultSecretVersions(ctx, tenantUID, vaultUID, name)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := r.sec.DeleteDirect(ctx, tenantUID, versionedRef(refNS, name, row.Version)); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	if err := r.sec.DeleteDirect(ctx, tenantUID, currentRef(refNS, name)); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return r.st.DeleteKeyVaultSecretVersion(ctx, tenantUID, vaultUID, name, "")
}

func (r *DBRepository) vaultEntryCount(ctx context.Context, tenantUID, vaultUID string) int {
	rows, err := r.st.ListKeyVaultSecrets(ctx, tenantUID, vaultUID)
	if err != nil {
		return 0
	}
	return len(rows)
}

func (r *DBRepository) vaultEntries(ctx context.Context, tenantUID, vaultUID string) (map[string]string, error) {
	rows, err := r.st.ListKeyVaultSecrets(ctx, tenantUID, vaultUID)
	if err != nil {
		return nil, err
	}
	entries := make(map[string]string, len(rows))
	for _, row := range rows {
		value, err := r.revealVersion(ctx, tenantUID, vaultUID, row.Name, row.Version)
		if err != nil {
			return nil, err
		}
		entries[row.Name] = value
	}
	return entries, nil
}

func vaultSetFromRecord(rec VaultRecord, entryCount int) domain.VaultSet {
	etag := fmt.Sprintf("%d", rec.Version)
	if rec.Version <= 0 {
		etag = "1"
	}
	return domain.VaultSet{
		UID: rec.UID, TenantUID: rec.TenantUID, Name: rec.Name, EntryCount: entryCount,
		KeyVersion: rec.KeyVersion, KeyFingerprint: rec.KeyFingerprint, Version: rec.Version,
		ETag: etag, CreatedBy: rec.CreatedBy, UpdatedBy: rec.UpdatedBy,
		CreatedAt: time.Unix(rec.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(rec.UpdatedAt, 0).UTC(),
	}
}

func vaultSetVersionFromRecord(v store.KeyVaultVaultVersion) domain.VaultSetVersion {
	return domain.VaultSetVersion{
		UID: v.UID, SetUID: v.VaultUID, TenantUID: v.TenantUID, Version: v.Version,
		Reason: v.Reason, Name: v.Name, KeyVersion: v.KeyVersion,
		KeyFingerprint: v.KeyFingerprint, EntryCount: v.EntryCount,
		CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt.UTC(),
	}
}

func (r *DBRepository) appendVaultHistory(ctx context.Context, rec VaultRecord, reason string, entryCount int) error {
	return r.st.CreateKeyVaultVaultVersion(ctx, store.KeyVaultVaultVersion{
		UID: randomHex(16), TenantUID: rec.TenantUID, VaultUID: rec.UID,
		Version: rec.Version, Reason: reason, Name: rec.Name,
		KeyVersion: rec.KeyVersion, KeyFingerprint: rec.KeyFingerprint,
		EntryCount: entryCount, CreatedBy: rec.UpdatedBy, CreatedAt: time.Unix(rec.UpdatedAt, 0).UTC(),
	})
}

func (r *DBRepository) validateUserVaultNameAvailable(ctx context.Context, tenantUID, name, exceptUID string) error {
	if isReservedInternalName(name) {
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "vault name is reserved")
	}
	if existing, err := r.st.GetKeyVaultVaultByName(ctx, tenantUID, name); err == nil {
		if existing.UID != exceptUID {
			return store.ErrConflict
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if internal, err := r.st.GetKeyVaultVaultByNamespace(ctx, tenantUID, name); err == nil && internal.Kind == VaultKindInternal && internal.UID != exceptUID {
		return store.ErrConflict
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}

// CreateVaultSet creates a platform vault and its secret entries through the
// canonical KeyVault repository (legacy /vault/sets facade).
func (r *DBRepository) CreateVaultSet(ctx context.Context, tenantUID, actor, name string, entries map[string]string) (domain.VaultSet, error) {
	name, err := validatePlatformSetName(name)
	if err != nil {
		return domain.VaultSet{}, err
	}
	normalized, err := normalizePlatformEntries(entries)
	if err != nil {
		return domain.VaultSet{}, err
	}
	r.platformMu.Lock()
	defer r.platformMu.Unlock()
	if err := r.validateUserVaultNameAvailable(ctx, tenantUID, name, ""); err != nil {
		return domain.VaultSet{}, err
	}
	uid, err := domain.NewUID()
	if err != nil {
		return domain.VaultSet{}, err
	}
	now := r.nowUnix()
	recStore := store.KeyVaultVault{
		UID: uid, TenantUID: tenantUID, Name: name, Kind: VaultKindPlatform, Source: "platform",
		Version: 1, KeyVersion: 1, KeyFingerprint: vaultFingerprint(tenantUID, uid, name, 1),
		CreatedBy: actor, UpdatedBy: actor, CreatedAt: time.Unix(now, 0).UTC(), UpdatedAt: time.Unix(now, 0).UTC(),
	}
	if err := r.st.CreateKeyVaultVault(ctx, recStore); err != nil {
		return domain.VaultSet{}, err
	}
	for entryName, value := range normalized {
		if _, err := r.putRawSecretVersion(ctx, tenantUID, uid, entryName, value, "", nil); err != nil {
			_ = r.DeleteVault(ctx, tenantUID, uid)
			return domain.VaultSet{}, err
		}
	}
	rec := vaultRecordFromStore(recStore, "")
	if err := r.appendVaultHistory(ctx, rec, "create", len(normalized)); err != nil {
		_ = r.DeleteVault(ctx, tenantUID, uid)
		return domain.VaultSet{}, err
	}
	return vaultSetFromRecord(rec, len(normalized)), nil
}

// ListVaultSets lists platform vaults for the tenant.
func (r *DBRepository) ListVaultSets(ctx context.Context, tenantUID string) ([]domain.VaultSet, error) {
	rows, err := r.st.ListKeyVaultVaults(ctx, tenantUID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.VaultSet, 0, len(rows))
	for _, row := range rows {
		if row.Kind != VaultKindPlatform {
			continue
		}
		rec := vaultRecordFromStore(row, row.BaseURL)
		count := r.vaultEntryCount(ctx, tenantUID, rec.UID)
		if strings.Contains(rec.Source, ":conflict") {
			if legacy, lerr := r.st.GetVaultSet(ctx, tenantUID, rec.UID); lerr == nil {
				count = legacy.EntryCount
			}
		}
		out = append(out, vaultSetFromRecord(rec, count))
	}
	return out, nil
}

func (r *DBRepository) platformVault(ctx context.Context, tenantUID, uid string) (VaultRecord, error) {
	rec, err := r.GetVaultByUID(ctx, tenantUID, uid)
	if err != nil {
		return VaultRecord{}, err
	}
	if rec.Kind != VaultKindPlatform {
		return VaultRecord{}, store.ErrNotFound
	}
	return rec, nil
}

// GetVaultSet returns platform vault metadata without entries.
func (r *DBRepository) GetVaultSet(ctx context.Context, tenantUID, uid string) (domain.VaultSet, error) {
	rec, err := r.platformVault(ctx, tenantUID, uid)
	if err != nil {
		return domain.VaultSet{}, err
	}
	count := r.vaultEntryCount(ctx, tenantUID, rec.UID)
	if strings.Contains(rec.Source, ":conflict") {
		if legacy, lerr := r.st.GetVaultSet(ctx, tenantUID, rec.UID); lerr == nil {
			count = legacy.EntryCount
		}
	}
	return vaultSetFromRecord(rec, count), nil
}

// RevealVaultSet returns platform vault metadata plus decrypted entry values.
func (r *DBRepository) RevealVaultSet(ctx context.Context, tenantUID, uid string) (domain.VaultSetWithEntries, error) {
	rec, err := r.platformVault(ctx, tenantUID, uid)
	if err != nil {
		return domain.VaultSetWithEntries{}, err
	}
	if strings.Contains(rec.Source, ":conflict") {
		return domain.VaultSetWithEntries{}, NewError(http.StatusConflict, ErrorCodeConflict, "vault migration conflict requires resolution")
	}
	entries, err := r.vaultEntries(ctx, tenantUID, rec.UID)
	if err != nil {
		return domain.VaultSetWithEntries{}, err
	}
	return domain.VaultSetWithEntries{
		VaultSet: vaultSetFromRecord(rec, len(entries)),
		Entries:  entries,
	}, nil
}

// UpdateVaultSet replaces/updates entries and/or renames a platform vault. Each
// changed entry creates a new versioned secret; unchanged values keep their
// existing versions. Removed entries are deleted from the unified vault.
func (r *DBRepository) UpdateVaultSet(ctx context.Context, tenantUID, actor, uid, name string, entries map[string]string, expectedVersion int) (domain.VaultSet, error) {
	r.platformMu.Lock()
	defer r.platformMu.Unlock()
	rec, err := r.platformVault(ctx, tenantUID, uid)
	if err != nil {
		return domain.VaultSet{}, err
	}
	if expectedVersion > 0 && rec.Version != expectedVersion {
		return domain.VaultSet{}, store.ErrStaleGeneration
	}
	if name == "" {
		name = rec.Name
	}
	name, err = validatePlatformSetName(name)
	if err != nil {
		return domain.VaultSet{}, err
	}
	if err := r.validateUserVaultNameAvailable(ctx, tenantUID, name, uid); err != nil {
		return domain.VaultSet{}, err
	}

	var next map[string]string
	if entries == nil {
		next, err = r.vaultEntries(ctx, tenantUID, uid)
		if err != nil {
			return domain.VaultSet{}, err
		}
	} else {
		next, err = normalizePlatformEntries(entries)
		if err != nil {
			return domain.VaultSet{}, err
		}
	}
	current, err := r.vaultEntries(ctx, tenantUID, uid)
	if err != nil {
		return domain.VaultSet{}, err
	}

	// Persist the optimistic metadata check first so a stale If-Match or
	// concurrent update fails before any secret row is mutated.
	original := rec
	checkVersion := expectedVersion
	if checkVersion <= 0 {
		checkVersion = rec.Version
	}
	updatedAt := time.Unix(r.nowUnix(), 0).UTC()
	rec.Name = name
	rec.Version = rec.Version + 1
	if rec.Version <= 1 {
		rec.Version = 2
	}
	rec.UpdatedBy = actor
	rec.UpdatedAt = updatedAt.Unix()
	stored := storeVaultFromRecord(rec)
	stored.CreatedAt = time.Unix(rec.CreatedAt, 0).UTC()
	stored.UpdatedAt = updatedAt
	if err := r.st.UpdateKeyVaultVault(ctx, stored, checkVersion); err != nil {
		return domain.VaultSet{}, err
	}
	revertMetadata := func() {
		oldStored := storeVaultFromRecord(original)
		oldStored.CreatedAt = time.Unix(original.CreatedAt, 0).UTC()
		oldStored.UpdatedAt = time.Unix(original.UpdatedAt, 0).UTC()
		_ = r.st.UpdateKeyVaultVault(ctx, oldStored, rec.Version)
	}
	for existing := range current {
		if _, keep := next[existing]; !keep {
			if err := r.deleteRawSecretAll(ctx, tenantUID, uid, existing); err != nil {
				revertMetadata()
				return domain.VaultSet{}, err
			}
		}
	}
	for entryName, value := range next {
		if old, ok := current[entryName]; ok && old == value {
			continue
		}
		if _, err := r.putRawSecretVersion(ctx, tenantUID, uid, entryName, value, "", nil); err != nil {
			revertMetadata()
			return domain.VaultSet{}, err
		}
	}

	rec = vaultRecordFromStore(stored, "")
	if err := r.appendVaultHistory(ctx, rec, "update", len(next)); err != nil {
		return domain.VaultSet{}, err
	}
	return vaultSetFromRecord(rec, len(next)), nil
}

// RotateVaultSet re-encrypts every platform vault entry by creating a new
// versioned secret and bumps the vault key version.
func (r *DBRepository) RotateVaultSet(ctx context.Context, tenantUID, actor, uid string, expectedVersion int) (domain.VaultSet, error) {
	r.platformMu.Lock()
	defer r.platformMu.Unlock()
	rec, err := r.platformVault(ctx, tenantUID, uid)
	if err != nil {
		return domain.VaultSet{}, err
	}
	if expectedVersion > 0 && rec.Version != expectedVersion {
		return domain.VaultSet{}, store.ErrStaleGeneration
	}
	entries, err := r.vaultEntries(ctx, tenantUID, uid)
	if err != nil {
		return domain.VaultSet{}, err
	}
	original := rec
	checkVersion := expectedVersion
	if checkVersion <= 0 {
		checkVersion = rec.Version
	}
	updatedAt := time.Unix(r.nowUnix(), 0).UTC()
	rec.KeyVersion = rec.KeyVersion + 1
	if rec.KeyVersion <= 1 {
		rec.KeyVersion = 2
	}
	rec.KeyFingerprint = vaultFingerprint(tenantUID, uid, rec.Name, rec.KeyVersion)
	rec.Version = rec.Version + 1
	if rec.Version <= 1 {
		rec.Version = 2
	}
	rec.UpdatedBy = actor
	rec.UpdatedAt = updatedAt.Unix()
	stored := storeVaultFromRecord(rec)
	stored.CreatedAt = time.Unix(rec.CreatedAt, 0).UTC()
	stored.UpdatedAt = updatedAt
	if err := r.st.UpdateKeyVaultVault(ctx, stored, checkVersion); err != nil {
		return domain.VaultSet{}, err
	}
	for entryName, value := range entries {
		if _, err := r.putRawSecretVersion(ctx, tenantUID, uid, entryName, value, "", nil); err != nil {
			oldStored := storeVaultFromRecord(original)
			oldStored.CreatedAt = time.Unix(original.CreatedAt, 0).UTC()
			oldStored.UpdatedAt = time.Unix(original.UpdatedAt, 0).UTC()
			_ = r.st.UpdateKeyVaultVault(ctx, oldStored, rec.Version)
			return domain.VaultSet{}, err
		}
	}
	rec = vaultRecordFromStore(stored, "")
	if err := r.appendVaultHistory(ctx, rec, "rotate", len(entries)); err != nil {
		return domain.VaultSet{}, err
	}
	return vaultSetFromRecord(rec, len(entries)), nil
}

// DeleteVaultSet deletes a platform vault and all its secret versions. Any
// legacy /vault/sets row with the same UID is removed too so a later migration
// cannot resurrect a deleted vault; the original backup still contains it.
func (r *DBRepository) DeleteVaultSet(ctx context.Context, tenantUID, uid string, expectedVersion int) error {
	r.platformMu.Lock()
	defer r.platformMu.Unlock()
	rec, err := r.platformVault(ctx, tenantUID, uid)
	if err != nil {
		return err
	}
	if expectedVersion > 0 && rec.Version != expectedVersion {
		return store.ErrStaleGeneration
	}
	if err := r.DeleteVault(ctx, tenantUID, uid); err != nil {
		return err
	}
	if legacy, lerr := r.st.GetVaultSet(ctx, tenantUID, uid); lerr == nil {
		_ = r.st.DeleteVaultSet(ctx, tenantUID, uid, legacy.Version)
	}
	return nil
}

// ListVaultSetVersions returns platform vault metadata history, newest first.
func (r *DBRepository) ListVaultSetVersions(ctx context.Context, tenantUID, uid string) ([]domain.VaultSetVersion, error) {
	if _, err := r.platformVault(ctx, tenantUID, uid); err != nil {
		return nil, err
	}
	rows, err := r.st.ListKeyVaultVaultVersions(ctx, tenantUID, uid)
	if err != nil {
		return nil, err
	}
	out := make([]domain.VaultSetVersion, 0, len(rows))
	for _, row := range rows {
		out = append(out, vaultSetVersionFromRecord(row))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Version > out[j].Version })
	return out, nil
}

// VaultHistoryEntry is a non-secret metadata revision of any unified vault.
// It never carries secret, key or certificate material.
type VaultHistoryEntry struct {
	UID            string `json:"uid"`
	VaultUID       string `json:"vaultUid"`
	Version        int    `json:"version"`
	Reason         string `json:"reason"`
	Name           string `json:"name"`
	KeyVersion     int    `json:"keyVersion"`
	KeyFingerprint string `json:"keyFingerprint,omitempty"`
	EntryCount     int    `json:"entryCount"`
	CreatedBy      string `json:"createdBy,omitempty"`
	CreatedAt      int64  `json:"createdAt"`
}

// ListVaultHistory returns the metadata revision history for any unified vault
// (platform, resource or internal), newest first. Vaults without recorded
// revisions return an empty list.
func (r *DBRepository) ListVaultHistory(ctx context.Context, tenantUID, vaultUID string) ([]VaultHistoryEntry, error) {
	if _, err := r.st.GetKeyVaultVault(ctx, tenantUID, vaultUID); err != nil {
		return nil, err
	}
	rows, err := r.st.ListKeyVaultVaultVersions(ctx, tenantUID, vaultUID)
	if err != nil {
		return nil, err
	}
	out := make([]VaultHistoryEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, VaultHistoryEntry{
			UID: row.UID, VaultUID: row.VaultUID, Version: row.Version, Reason: row.Reason,
			Name: row.Name, KeyVersion: row.KeyVersion, KeyFingerprint: row.KeyFingerprint,
			EntryCount: row.EntryCount, CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt.Unix(),
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Version > out[j].Version })
	return out, nil
}
