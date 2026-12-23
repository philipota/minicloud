package keyvault

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Persistent backend and encrypted snapshot errors. None of these errors ever
// contain secret values, encryption keys or raw ciphertext.
var (
	ErrInvalidMasterKey = errors.New("keyvault: master key must be 32 bytes")
	ErrCorruptStore     = errors.New("keyvault: encrypted persistence data is corrupt")
	ErrSnapshotInvalid  = errors.New("keyvault: invalid secret snapshot")
)

const (
	persistenceVersion   = 1
	persistenceAlgorithm = "AES-256-GCM"
	persistenceAADPrefix = "minicloud-keyvault:"
)

// EncryptedSecretBackend implements SecretBackend with AES-256-GCM. Values are
// encrypted individually with a random nonce and bound to their SecretRef via
// AEAD associated data, then optionally persisted to an atomically replaced
// 0600 JSON file. With an empty path the backend is memory-only.
//
// The file only contains metadata (vault URL, secret name, version) and
// base64-encoded nonce/ciphertext; secret values are never written in clear.
type EncryptedSecretBackend struct {
	mu      sync.RWMutex
	key     [32]byte
	path    string
	entries map[string]encryptedSecretEntry
}

type encryptedSecretEntry struct {
	VaultURL   string `json:"vaultUrl"`
	Name       string `json:"name"`
	Version    string `json:"version"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

type encryptedSecretFile struct {
	Version   int                    `json:"version"`
	Algorithm string                 `json:"algorithm"`
	Entries   []encryptedSecretEntry `json:"entries"`
}

// NewEncryptedSecretBackend returns an AES-256-GCM secret backend. When path
// is non-empty, existing entries are loaded from the encrypted file and every
// mutation is written back atomically. masterKey must be exactly 32 bytes.
func NewEncryptedSecretBackend(masterKey []byte, path string) (*EncryptedSecretBackend, error) {
	if len(masterKey) != 32 {
		return nil, ErrInvalidMasterKey
	}
	b := &EncryptedSecretBackend{
		path:    strings.TrimSpace(path),
		entries: make(map[string]encryptedSecretEntry),
	}
	copy(b.key[:], masterKey)
	if b.path != "" {
		if err := b.loadLocked(); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// NewInMemoryEncryptedSecretBackend returns a memory-only AES-256-GCM secret
// backend. Nothing is written to disk.
func NewInMemoryEncryptedSecretBackend(masterKey []byte) (*EncryptedSecretBackend, error) {
	return NewEncryptedSecretBackend(masterKey, "")
}

// NewEncryptedFileSecretBackend returns an AES-256-GCM secret backend backed by
// the file at path.
func NewEncryptedFileSecretBackend(path string, masterKey []byte) (*EncryptedSecretBackend, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("keyvault: persistence path is required")
	}
	return NewEncryptedSecretBackend(masterKey, path)
}

func newGCM(key [32]byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func secretEntryAAD(storageID string) []byte {
	return []byte(persistenceAADPrefix + "secret:" + storageID)
}

func encodeEntry(ref SecretRef, nonce, ciphertext []byte) encryptedSecretEntry {
	return encryptedSecretEntry{
		VaultURL:   ref.VaultURL,
		Name:       ref.Name,
		Version:    ref.Version,
		Nonce:      base64.RawStdEncoding.EncodeToString(nonce),
		Ciphertext: base64.RawStdEncoding.EncodeToString(ciphertext),
	}
}

func (e encryptedSecretEntry) ref() SecretRef {
	return SecretRef{VaultURL: e.VaultURL, Name: e.Name, Version: e.Version}
}

func decodeEnvelope(version int, algorithm string, data string) ([]byte, error) {
	if version != persistenceVersion || algorithm != persistenceAlgorithm {
		return nil, ErrCorruptStore
	}
	raw, err := base64.RawStdEncoding.DecodeString(data)
	if err != nil || len(raw) == 0 {
		return nil, ErrCorruptStore
	}
	return raw, nil
}

func sealValue(key [32]byte, aad, plaintext []byte) (nonce, ciphertext []byte, err error) {
	aead, err := newGCM(key)
	if err != nil {
		return nil, nil, err
	}
	nonce = make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, err
	}
	return nonce, aead.Seal(nil, nonce, plaintext, aad), nil
}

func openValue(key [32]byte, aad, nonce, ciphertext []byte) ([]byte, error) {
	aead, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if len(nonce) != aead.NonceSize() || len(ciphertext) < aead.Overhead() {
		return nil, ErrCorruptStore
	}
	plain, err := aead.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, ErrCorruptStore
	}
	return plain, nil
}

func (b *EncryptedSecretBackend) loadLocked() error {
	raw, err := os.ReadFile(b.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("keyvault: read persistent store: %w", err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	var file encryptedSecretFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return ErrCorruptStore
	}
	if file.Version != persistenceVersion || file.Algorithm != persistenceAlgorithm {
		return ErrCorruptStore
	}
	loaded := make(map[string]encryptedSecretEntry, len(file.Entries))
	for _, entry := range file.Entries {
		if entry.Name == "" || entry.Version == "" {
			return ErrCorruptStore
		}
		if _, err := decodeEnvelope(file.Version, file.Algorithm, entry.Nonce); err != nil {
			return ErrCorruptStore
		}
		ct, err := decodeEnvelope(file.Version, file.Algorithm, entry.Ciphertext)
		if err != nil || len(ct) == 0 {
			return ErrCorruptStore
		}
		id := secretStorageID(entry.ref())
		if _, exists := loaded[id]; exists {
			return ErrCorruptStore
		}
		loaded[id] = entry
	}
	b.entries = loaded
	return nil
}

// Reload re-reads the encrypted file, discarding in-memory entries. It is a
// no-op for an in-memory backend.
func (b *EncryptedSecretBackend) Reload() error {
	if b == nil || b.path == "" {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	// Load into a temporary map first so a corrupt file leaves the current
	// in-memory state intact.
	tmp := &EncryptedSecretBackend{key: b.key, path: b.path, entries: make(map[string]encryptedSecretEntry)}
	if err := tmp.loadLocked(); err != nil {
		return err
	}
	b.entries = tmp.entries
	return nil
}

func (b *EncryptedSecretBackend) persistLocked() error {
	if b.path == "" {
		return nil
	}
	entries := make([]encryptedSecretEntry, 0, len(b.entries))
	for _, entry := range b.entries {
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		return secretStorageID(entries[i].ref()) < secretStorageID(entries[j].ref())
	})
	payload, err := json.Marshal(encryptedSecretFile{
		Version:   persistenceVersion,
		Algorithm: persistenceAlgorithm,
		Entries:   entries,
	})
	if err != nil {
		return errors.New("keyvault: encode persistent store")
	}
	dir := filepath.Dir(b.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("keyvault: create persistent store directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".keyvault-store-*.tmp")
	if err != nil {
		return fmt.Errorf("keyvault: create temporary persistent store: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("keyvault: secure temporary persistent store: %w", err)
	}
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("keyvault: write persistent store: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("keyvault: sync persistent store: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("keyvault: close persistent store: %w", err)
	}
	if err := os.Rename(tmpName, b.path); err != nil {
		return fmt.Errorf("keyvault: replace persistent store: %w", err)
	}
	return nil
}

// PutSecret encrypts and stores value for ref.
func (b *EncryptedSecretBackend) PutSecret(ctx context.Context, ref SecretRef, value string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	id := secretStorageID(ref)
	aad := secretEntryAAD(id)
	nonce, ciphertext, err := sealValue(b.key, aad, []byte(value))
	if err != nil {
		return errors.New("keyvault: encrypt secret failed")
	}
	entry := encodeEntry(ref, nonce, ciphertext)

	b.mu.Lock()
	defer b.mu.Unlock()
	previous, existed := b.entries[id]
	b.entries[id] = entry
	if err := b.persistLocked(); err != nil {
		if existed {
			b.entries[id] = previous
		} else {
			delete(b.entries, id)
		}
		return err
	}
	return nil
}

// GetSecret decrypts and returns the value stored for ref.
func (b *EncryptedSecretBackend) GetSecret(ctx context.Context, ref SecretRef) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	id := secretStorageID(ref)
	b.mu.RLock()
	entry, ok := b.entries[id]
	b.mu.RUnlock()
	if !ok {
		return "", ErrSecretNotFound
	}
	nonce, err := decodeEnvelope(persistenceVersion, persistenceAlgorithm, entry.Nonce)
	if err != nil {
		return "", err
	}
	ciphertext, err := decodeEnvelope(persistenceVersion, persistenceAlgorithm, entry.Ciphertext)
	if err != nil {
		return "", err
	}
	plain, err := openValue(b.key, secretEntryAAD(id), nonce, ciphertext)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// DeleteSecret removes the encrypted value for ref. Deleting an absent secret
// is a no-op, matching DefaultSecretBackend.
func (b *EncryptedSecretBackend) DeleteSecret(ctx context.Context, ref SecretRef) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	id := secretStorageID(ref)
	b.mu.Lock()
	defer b.mu.Unlock()
	previous, existed := b.entries[id]
	if !existed {
		return nil
	}
	delete(b.entries, id)
	if err := b.persistLocked(); err != nil {
		b.entries[id] = previous
		return err
	}
	return nil
}

// Len returns the number of stored secret versions.
func (b *EncryptedSecretBackend) Len() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.entries)
}

// Refs returns the metadata references of stored secret versions sorted by
// storage ID. It never returns secret values.
func (b *EncryptedSecretBackend) Refs() []SecretRef {
	b.mu.RLock()
	defer b.mu.RUnlock()
	type item struct {
		id  string
		ref SecretRef
	}
	items := make([]item, 0, len(b.entries))
	for id, entry := range b.entries {
		items = append(items, item{id: id, ref: entry.ref()})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].id < items[j].id })
	out := make([]SecretRef, len(items))
	for i, it := range items {
		out[i] = it.ref
	}
	return out
}

// Path returns the backing file path, or an empty string for memory-only
// backends.
func (b *EncryptedSecretBackend) Path() string {
	if b == nil {
		return ""
	}
	return b.path
}

// String redacts keys, ciphertext and secret values.
func (b *EncryptedSecretBackend) String() string {
	if b == nil {
		return "keyvault.EncryptedSecretBackend{<nil>}"
	}
	b.mu.RLock()
	n := len(b.entries)
	b.mu.RUnlock()
	if b.path == "" {
		return fmt.Sprintf("keyvault.EncryptedSecretBackend{memory, entries=%d, key=<redacted>}", n)
	}
	return fmt.Sprintf("keyvault.EncryptedSecretBackend{path=%q, entries=%d, key=<redacted>}", b.path, n)
}

// GoString redacts keys, ciphertext and secret values.
func (b *EncryptedSecretBackend) GoString() string { return b.String() }

// PersistedSecretVersion is a versioned Key Vault secret with its metadata.
// Value is populated only by ExportSecretVersions(includeValues=true) and is
// never included in String/GoString output.
type PersistedSecretVersion struct {
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	Value       string            `json:"value,omitempty"`
	ContentType string            `json:"contentType,omitempty"`
	Tags        map[string]string `json:"tags,omitempty"`
	Enabled     bool              `json:"enabled"`
	Created     int64             `json:"created,omitempty"`
	Updated     int64             `json:"updated,omitempty"`
	Nbf         *int64            `json:"nbf,omitempty"`
	Exp         *int64            `json:"exp,omitempty"`
}

// String returns a redacted representation safe for logs and errors.
func (v PersistedSecretVersion) String() string {
	return fmt.Sprintf("keyvault.PersistedSecretVersion{name=%q, version=%q, contentType=%q, enabled=%t, value=<redacted>}",
		v.Name, v.Version, v.ContentType, v.Enabled)
}

// GoString returns a redacted representation safe for %#v formatting.
func (v PersistedSecretVersion) GoString() string { return v.String() }

// SecretSnapshot is an encrypted-at-rest snapshot of all versions of all
// secrets in a vault.
type SecretSnapshot struct {
	Version int                      `json:"version"`
	Secrets []PersistedSecretVersion `json:"secrets"`
}

// String redacts secret values.
func (s SecretSnapshot) String() string {
	return fmt.Sprintf("keyvault.SecretSnapshot{version=%d, secrets=<redacted:%d>}", s.Version, len(s.Secrets))
}

// GoString redacts secret values.
func (s SecretSnapshot) GoString() string { return s.String() }

// ExportSecretVersions returns every version of every secret in the service
// with its metadata. Values are read from the configured SecretBackend only
// when includeValues is true. The order of secret names and versions is
// deterministic, matching ListSecrets/ListSecretVersions.
func (s *Service) ExportSecretVersions(ctx context.Context, vaultURL string, includeValues bool) ([]PersistedSecretVersion, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	s.mu.RLock()
	names := make([]string, 0, len(s.secrets))
	for name, versions := range s.secrets {
		if len(versions) > 0 {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	type pair struct {
		name string
		rec  *secretRecord
	}
	records := make([]pair, 0, len(s.secrets))
	for _, name := range names {
		for _, version := range s.secretOrder[name] {
			rec := s.secrets[name][version]
			if rec == nil {
				continue
			}
			records = append(records, pair{name: name, rec: cloneSecretRecord(rec)})
		}
	}
	s.mu.RUnlock()

	out := make([]PersistedSecretVersion, 0, len(records))
	for _, item := range records {
		rec := item.rec
		v := PersistedSecretVersion{
			Name:        rec.name,
			Version:     rec.version,
			ContentType: rec.contentType,
			Tags:        cloneTags(rec.tags),
			Enabled:     rec.enabled,
			Created:     rec.created,
			Updated:     rec.updated,
			Nbf:         clonePtr(rec.nbf),
			Exp:         clonePtr(rec.exp),
		}
		if includeValues {
			value, err := s.cfg.SecretBackend.GetSecret(ctx, SecretRef{VaultURL: vaultURL, Name: rec.name, Version: rec.version})
			if err != nil {
				return nil, mapSecretBackendError(err)
			}
			v.Value = value
		}
		out = append(out, v)
	}
	return out, nil
}

// RestoreSecretVersions replaces all secret metadata in the service with the
// supplied versioned snapshot and writes each value into the configured
// SecretBackend. Version IDs and metadata are preserved, allowing a restarted
// Service to reload previously versioned secrets. Validation happens before
// any state is mutated.
func (s *Service) RestoreSecretVersions(ctx context.Context, vaultURL string, versions []PersistedSecretVersion) error {
	vaultURL = normalizeVaultURL(vaultURL)
	next := make(map[string]map[string]*secretRecord)
	order := make(map[string][]string)
	for _, in := range versions {
		if validateName(in.Name) != nil {
			return NewError(0, ErrorCodeBadParameter, "snapshot contains an invalid secret name")
		}
		if strings.TrimSpace(in.Version) == "" || len(in.Version) > 127 {
			return NewError(0, ErrorCodeBadParameter, "snapshot contains an invalid secret version")
		}
		if len(in.Value) > maxSecretBytes {
			return NewError(0, ErrorCodeBadParameter, "snapshot contains an oversized secret value")
		}
		if err := validateWindow(in.Nbf, in.Exp); err != nil {
			return err
		}
		if next[in.Name] == nil {
			next[in.Name] = make(map[string]*secretRecord)
		}
		if _, dup := next[in.Name][in.Version]; dup {
			return NewError(0, ErrorCodeBadParameter, "snapshot contains a duplicate secret version")
		}
		rec := &secretRecord{
			name:        in.Name,
			version:     in.Version,
			contentType: in.ContentType,
			tags:        cloneTags(in.Tags),
			enabled:     in.Enabled,
			created:     in.Created,
			updated:     in.Updated,
			nbf:         clonePtr(in.Nbf),
			exp:         clonePtr(in.Exp),
		}
		next[in.Name][in.Version] = rec
		order[in.Name] = append(order[in.Name], in.Version)
	}
	for _, in := range versions {
		ref := SecretRef{VaultURL: vaultURL, Name: in.Name, Version: in.Version}
		if err := s.cfg.SecretBackend.PutSecret(ctx, ref, in.Value); err != nil {
			return mapSecretBackendError(err)
		}
	}
	s.mu.Lock()
	s.secrets = next
	s.secretOrder = order
	s.mu.Unlock()
	return nil
}

// SaveSecretSnapshot exports all secret versions including values and writes
// them to path as an AES-256-GCM encrypted envelope using masterKey.
func (s *Service) SaveSecretSnapshot(ctx context.Context, vaultURL, path string, masterKey []byte) error {
	versions, err := s.ExportSecretVersions(ctx, vaultURL, true)
	if err != nil {
		return err
	}
	snapshot := SecretSnapshot{Version: persistenceVersion, Secrets: versions}
	return SaveSecretSnapshot(path, masterKey, snapshot)
}

// LoadSecretSnapshot reads and decrypts a snapshot from path, then restores
// all secret versions (metadata and values) into the service.
func (s *Service) LoadSecretSnapshot(ctx context.Context, vaultURL, path string, masterKey []byte) error {
	snapshot, err := LoadSecretSnapshot(path, masterKey)
	if err != nil {
		return err
	}
	return s.RestoreSecretVersions(ctx, vaultURL, snapshot.Secrets)
}

// SaveSecretSnapshot writes an encrypted snapshot to path atomically with
// mode 0600.
func SaveSecretSnapshot(path string, masterKey []byte, snapshot SecretSnapshot) error {
	if len(masterKey) != 32 {
		return ErrInvalidMasterKey
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("keyvault: snapshot path is required")
	}
	if snapshot.Version == 0 {
		snapshot.Version = persistenceVersion
	}
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return errors.New("keyvault: encode secret snapshot")
	}
	var key [32]byte
	copy(key[:], masterKey)
	nonce, ciphertext, err := sealValue(key, []byte(persistenceAADPrefix+"snapshot"), payload)
	if err != nil {
		return errors.New("keyvault: encrypt secret snapshot")
	}
	envelope := snapshotEnvelope{
		Version:    persistenceVersion,
		Algorithm:  persistenceAlgorithm,
		Nonce:      base64.RawStdEncoding.EncodeToString(nonce),
		Ciphertext: base64.RawStdEncoding.EncodeToString(ciphertext),
	}
	data, err := json.Marshal(envelope)
	if err != nil {
		return errors.New("keyvault: encode secret snapshot envelope")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("keyvault: create snapshot directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".keyvault-snapshot-*.tmp")
	if err != nil {
		return fmt.Errorf("keyvault: create temporary snapshot: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("keyvault: secure temporary snapshot: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("keyvault: write snapshot: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("keyvault: sync snapshot: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("keyvault: close snapshot: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("keyvault: replace snapshot: %w", err)
	}
	return nil
}

type snapshotEnvelope struct {
	Version    int    `json:"version"`
	Algorithm  string `json:"algorithm"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

// LoadSecretSnapshot reads and decrypts a snapshot written by
// SaveSecretSnapshot. Corrupt or wrongly-keyed snapshots fail closed without
// exposing payload bytes.
func LoadSecretSnapshot(path string, masterKey []byte) (SecretSnapshot, error) {
	if len(masterKey) != 32 {
		return SecretSnapshot{}, ErrInvalidMasterKey
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return SecretSnapshot{}, ErrSnapshotInvalid
		}
		return SecretSnapshot{}, fmt.Errorf("keyvault: read snapshot: %w", err)
	}
	var envelope snapshotEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return SecretSnapshot{}, ErrCorruptStore
	}
	nonce, err := decodeEnvelope(envelope.Version, envelope.Algorithm, envelope.Nonce)
	if err != nil {
		return SecretSnapshot{}, err
	}
	ciphertext, err := decodeEnvelope(envelope.Version, envelope.Algorithm, envelope.Ciphertext)
	if err != nil {
		return SecretSnapshot{}, err
	}
	var key [32]byte
	copy(key[:], masterKey)
	plain, err := openValue(key, []byte(persistenceAADPrefix+"snapshot"), nonce, ciphertext)
	if err != nil {
		return SecretSnapshot{}, err
	}
	var snapshot SecretSnapshot
	if err := json.Unmarshal(plain, &snapshot); err != nil {
		return SecretSnapshot{}, ErrCorruptStore
	}
	if snapshot.Version != persistenceVersion {
		return SecretSnapshot{}, ErrSnapshotInvalid
	}
	for i := range snapshot.Secrets {
		if snapshot.Secrets[i].Name == "" || snapshot.Secrets[i].Version == "" {
			return SecretSnapshot{}, ErrSnapshotInvalid
		}
	}
	return snapshot, nil
}
