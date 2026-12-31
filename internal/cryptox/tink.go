package cryptox

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/tink-crypto/tink-go/v2/aead"
	"github.com/tink-crypto/tink-go/v2/keyset"
	"github.com/tink-crypto/tink-go/v2/mac"
	tinkpb "github.com/tink-crypto/tink-go/v2/proto/tink_go_proto"
	"github.com/tink-crypto/tink-go/v2/tink"
)

// KeySetStore persists already-encrypted Tink keyset blobs by logical name.
// Implementations must not store cleartext keyset material and must return
// ErrKeySetNotFound when a name does not exist.
type KeySetStore interface {
	Get(ctx context.Context, name string) ([]byte, error)
	Put(ctx context.Context, name string, encrypted []byte) error
	Delete(ctx context.Context, name string) error
	List(ctx context.Context) ([]string, error)
}

// atomicKeySetCreator is implemented by KeySetStores that can create a keyset
// only if no keyset with the same name exists. KeySetManager uses it on first
// use so two processes racing to create the same keyset converge on the single
// persisted keyset instead of overwriting each other.
type atomicKeySetCreator interface {
	Create(ctx context.Context, name string, encrypted []byte) (bool, error)
}

// MemoryKeySetStore is an in-memory encrypted keyset store for tests and
// single-process ephemeral services.
type MemoryKeySetStore struct {
	mu    sync.RWMutex
	items map[string][]byte
}

func NewMemoryKeySetStore() *MemoryKeySetStore {
	return &MemoryKeySetStore{items: map[string][]byte{}}
}

func (s *MemoryKeySetStore) Get(_ context.Context, name string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	raw, ok := s.items[name]
	if !ok {
		return nil, ErrKeySetNotFound
	}
	return append([]byte(nil), raw...), nil
}

func (s *MemoryKeySetStore) Put(_ context.Context, name string, encrypted []byte) error {
	if name == "" || len(encrypted) == 0 {
		return ErrKeySetUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items[name] = append([]byte(nil), encrypted...)
	return nil
}

func (s *MemoryKeySetStore) Create(_ context.Context, name string, encrypted []byte) (bool, error) {
	if name == "" || len(encrypted) == 0 {
		return false, ErrKeySetUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.items[name]; exists {
		return false, nil
	}
	s.items[name] = append([]byte(nil), encrypted...)
	return true, nil
}

func (s *MemoryKeySetStore) Delete(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.items, name)
	return nil
}

func (s *MemoryKeySetStore) List(_ context.Context) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	names := make([]string, 0, len(s.items))
	for name := range s.items {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

type fileKeySetFile struct {
	Version int               `json:"version"`
	Items   map[string]string `json:"items"`
}

// FileKeySetStore stores encrypted keyset blobs in a 0600 JSON file replaced
// atomically. The encrypted blobs are produced by KeySetManager using the local
// Tink KMS adapter; this store never sees bare key bytes.
type FileKeySetStore struct {
	mu   sync.Mutex
	path string
}

func NewFileKeySetStore(path string) (*FileKeySetStore, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, ErrKeySetUnavailable
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, ErrKeySetUnavailable
	}
	return &FileKeySetStore{path: path}, nil
}

func (s *FileKeySetStore) readLocked() (map[string][]byte, error) {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string][]byte{}, nil
		}
		return nil, ErrKeySetUnavailable
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string][]byte{}, nil
	}
	var file fileKeySetFile
	if err := json.Unmarshal(raw, &file); err != nil || file.Version != 1 {
		return nil, ErrKeySetUnavailable
	}
	out := make(map[string][]byte, len(file.Items))
	for name, encoded := range file.Items {
		if name == "" {
			return nil, ErrKeySetUnavailable
		}
		decoded, err := base64.RawStdEncoding.DecodeString(encoded)
		if err != nil || len(decoded) == 0 {
			return nil, ErrKeySetUnavailable
		}
		out[name] = decoded
	}
	return out, nil
}

func (s *FileKeySetStore) writeLocked(items map[string][]byte) error {
	encoded := make(map[string]string, len(items))
	for name, raw := range items {
		encoded[name] = base64.RawStdEncoding.EncodeToString(raw)
	}
	payload, err := json.Marshal(fileKeySetFile{Version: 1, Items: encoded})
	if err != nil {
		return ErrKeySetUnavailable
	}
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".keysets-*.tmp")
	if err != nil {
		return ErrKeySetUnavailable
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return ErrKeySetUnavailable
	}
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return ErrKeySetUnavailable
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return ErrKeySetUnavailable
	}
	if err := tmp.Close(); err != nil {
		return ErrKeySetUnavailable
	}
	if err := os.Rename(name, s.path); err != nil {
		return ErrKeySetUnavailable
	}
	return nil
}

func (s *FileKeySetStore) Get(_ context.Context, name string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.readLocked()
	if err != nil {
		return nil, err
	}
	raw, ok := items[name]
	if !ok {
		return nil, ErrKeySetNotFound
	}
	return append([]byte(nil), raw...), nil
}

func (s *FileKeySetStore) Put(_ context.Context, name string, encrypted []byte) error {
	if name == "" || len(encrypted) == 0 {
		return ErrKeySetUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.readLocked()
	if err != nil {
		return err
	}
	items[name] = append([]byte(nil), encrypted...)
	return s.writeLocked(items)
}

func (s *FileKeySetStore) Create(_ context.Context, name string, encrypted []byte) (bool, error) {
	if name == "" || len(encrypted) == 0 {
		return false, ErrKeySetUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.readLocked()
	if err != nil {
		return false, err
	}
	if _, exists := items[name]; exists {
		return false, nil
	}
	items[name] = append([]byte(nil), encrypted...)
	if err := s.writeLocked(items); err != nil {
		return false, err
	}
	return true, nil
}

func (s *FileKeySetStore) Delete(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.readLocked()
	if err != nil {
		return err
	}
	delete(items, name)
	return s.writeLocked(items)
}

func (s *FileKeySetStore) List(_ context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.readLocked()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(items))
	for name := range items {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

type encryptedKeySet struct {
	Version int    `json:"version"`
	Kind    string `json:"kind"`
	Kid     string `json:"kid"`
	Data    string `json:"data"`
}

type handleEntry struct {
	handle *keyset.Handle
	kind   string
}

// KeySetManager loads, creates and rotates named Tink keysets. Keysets are
// persisted encrypted by the active master key in a KeySetStore.
type KeySetManager struct {
	ring  *MasterKeyRing
	store KeySetStore
	mu    sync.Mutex
	cache map[string]handleEntry
}

func NewKeySetManager(ring *MasterKeyRing, store KeySetStore) (*KeySetManager, error) {
	if ring == nil || store == nil {
		return nil, ErrKeySetUnavailable
	}
	return &KeySetManager{ring: ring, store: store, cache: map[string]handleEntry{}}, nil
}

func (m *KeySetManager) ActiveKeyID() string {
	if m == nil {
		return ""
	}
	return m.ring.ActiveKeyID()
}

func (m *KeySetManager) saveLocked(ctx context.Context, name, kind string, handle *keyset.Handle) error {
	return m.saveLockedWithKey(ctx, name, kind, handle, m.ring.ActiveKeyID())
}

func (m *KeySetManager) encodeKeySet(ctx context.Context, kind string, handle *keyset.Handle, masterKeyID string) ([]byte, error) {
	kms, err := m.ring.withKMS(masterKeyID)
	if err != nil {
		return nil, ErrKeySetUnavailable
	}
	var buf bytes.Buffer
	if err := handle.Write(keyset.NewBinaryWriter(&buf), kms); err != nil {
		return nil, ErrKeySetUnavailable
	}
	wrapper, err := json.Marshal(encryptedKeySet{
		Version: 1, Kind: kind, Kid: masterKeyID,
		Data: base64.RawStdEncoding.EncodeToString(buf.Bytes()),
	})
	if err != nil {
		return nil, ErrKeySetUnavailable
	}
	return wrapper, nil
}

func (m *KeySetManager) saveLockedWithKey(ctx context.Context, name, kind string, handle *keyset.Handle, masterKeyID string) error {
	wrapper, err := m.encodeKeySet(ctx, kind, handle, masterKeyID)
	if err != nil {
		return err
	}
	if err := m.store.Put(ctx, name, wrapper); err != nil {
		return ErrKeySetUnavailable
	}
	m.cache[name] = handleEntry{handle: handle, kind: kind}
	return nil
}

// createLocked persists a newly generated keyset atomically when the store
// supports Create. If another process won the creation race, the local handle
// is discarded and the persisted keyset is loaded into the cache so every
// process encrypts with the keyset that is actually stored.
func (m *KeySetManager) createLocked(ctx context.Context, name, kind string, handle *keyset.Handle) (handleEntry, error) {
	wrapper, err := m.encodeKeySet(ctx, kind, handle, m.ring.ActiveKeyID())
	if err != nil {
		return handleEntry{}, err
	}
	if creator, ok := m.store.(atomicKeySetCreator); ok {
		created, err := creator.Create(ctx, name, wrapper)
		if err != nil {
			return handleEntry{}, ErrKeySetUnavailable
		}
		if created {
			entry := handleEntry{handle: handle, kind: kind}
			m.cache[name] = entry
			return entry, nil
		}
		delete(m.cache, name)
		loaded, err := m.loadLocked(ctx, name)
		if err != nil {
			return handleEntry{}, err
		}
		if loaded.kind != kind {
			return handleEntry{}, ErrKeySetKind
		}
		return loaded, nil
	}
	if err := m.store.Put(ctx, name, wrapper); err != nil {
		return handleEntry{}, ErrKeySetUnavailable
	}
	entry := handleEntry{handle: handle, kind: kind}
	m.cache[name] = entry
	return entry, nil
}

func (m *KeySetManager) loadLocked(ctx context.Context, name string) (handleEntry, error) {
	if entry, ok := m.cache[name]; ok {
		return entry, nil
	}
	raw, err := m.store.Get(ctx, name)
	if err != nil {
		return handleEntry{}, err
	}
	var wrapper encryptedKeySet
	if err := json.Unmarshal(raw, &wrapper); err != nil || wrapper.Version != 1 || wrapper.Data == "" || wrapper.Kid == "" {
		return handleEntry{}, ErrKeySetUnavailable
	}
	encrypted, err := base64.RawStdEncoding.DecodeString(wrapper.Data)
	if err != nil || len(encrypted) == 0 {
		return handleEntry{}, ErrKeySetUnavailable
	}
	kms, err := m.ring.withKMS(wrapper.Kid)
	if err != nil {
		return handleEntry{}, ErrUnknownKey
	}
	handle, err := keyset.Read(keyset.NewBinaryReader(bytes.NewReader(encrypted)), kms)
	if err != nil {
		return handleEntry{}, ErrKeySetUnavailable
	}
	entry := handleEntry{handle: handle, kind: wrapper.Kind}
	m.cache[name] = entry
	return entry, nil
}

func (m *KeySetManager) getOrCreateLocked(ctx context.Context, name, kind string, template func() *tinkpb.KeyTemplate) (handleEntry, error) {
	if m == nil || name == "" || !validEnvelopeKeyID(name) {
		return handleEntry{}, ErrKeySetUnavailable
	}
	entry, err := m.loadLocked(ctx, name)
	if err == nil {
		if entry.kind != kind {
			return handleEntry{}, ErrKeySetKind
		}
		return entry, nil
	}
	if !errors.Is(err, ErrKeySetNotFound) {
		return handleEntry{}, err
	}
	handle, err := keyset.NewHandle(template())
	if err != nil {
		return handleEntry{}, ErrKeySetUnavailable
	}
	return m.createLocked(ctx, name, kind, handle)
}

func (m *KeySetManager) aeadPrimitive(ctx context.Context, name string) (tink.AEAD, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, err := m.getOrCreateLocked(ctx, name, "aead", aead.AES256GCMKeyTemplate)
	if err != nil {
		return nil, err
	}
	primitive, err := aead.New(entry.handle)
	if err != nil {
		return nil, ErrKeySetUnavailable
	}
	return primitive, nil
}

func (m *KeySetManager) macPrimitive(ctx context.Context, name string) (tink.MAC, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, err := m.getOrCreateLocked(ctx, name, "mac", mac.HMACSHA256Tag256KeyTemplate)
	if err != nil {
		return nil, err
	}
	primitive, err := mac.New(entry.handle)
	if err != nil {
		return nil, ErrKeySetUnavailable
	}
	return primitive, nil
}

func (m *KeySetManager) AEAD(ctx context.Context, name string) (AEAD, error) {
	if _, err := m.aeadPrimitive(ctx, name); err != nil {
		return nil, err
	}
	return &keySetAEAD{name: name, manager: m, ring: m.ring}, nil
}

func (m *KeySetManager) MAC(ctx context.Context, name string) (MAC, error) {
	if _, err := m.macPrimitive(ctx, name); err != nil {
		return nil, err
	}
	return &keySetMAC{name: name, manager: m}, nil
}

func (m *KeySetManager) WithKey(ctx context.Context, name string, fn func(AEAD) error) error {
	aead, err := m.AEAD(ctx, name)
	if err != nil {
		return err
	}
	return fn(aead)
}

func (m *KeySetManager) rotate(ctx context.Context, name, kind string, template func() *tinkpb.KeyTemplate) error {
	if m == nil || name == "" {
		return ErrKeySetUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, err := m.loadLocked(ctx, name)
	if errors.Is(err, ErrKeySetNotFound) {
		handle, herr := keyset.NewHandle(template())
		if herr != nil {
			return ErrKeySetUnavailable
		}
		return m.saveLocked(ctx, name, kind, handle)
	}
	if err != nil {
		return err
	}
	if entry.kind != kind {
		return ErrKeySetKind
	}
	manager := keyset.NewManagerFromHandle(entry.handle)
	newID, err := manager.Add(template())
	if err != nil {
		return ErrKeySetUnavailable
	}
	if err := manager.SetPrimary(newID); err != nil {
		return ErrKeySetUnavailable
	}
	handle, err := manager.Handle()
	if err != nil {
		return ErrKeySetUnavailable
	}
	return m.saveLocked(ctx, name, kind, handle)
}

func (m *KeySetManager) RotateAEAD(ctx context.Context, name string) error {
	return m.rotate(ctx, name, "aead", aead.AES256GCMKeyTemplate)
}

func (m *KeySetManager) RotateMAC(ctx context.Context, name string) error {
	return m.rotate(ctx, name, "mac", mac.HMACSHA256Tag256KeyTemplate)
}

// RewrapAll re-encrypts every stored keyset with the active master key. Call it
// after rotating the master key and before dropping the previous master key.
func (m *KeySetManager) RewrapAll(ctx context.Context) error {
	if m == nil {
		return ErrKeySetUnavailable
	}
	return m.RewrapAllTo(ctx, m.ring.ActiveKeyID())
}

// RewrapAllTo re-encrypts every stored keyset with masterKeyID without changing
// which master key is active for new keysets. The target key must already be
// present in the master key ring.
func (m *KeySetManager) RewrapAllTo(ctx context.Context, masterKeyID string) error {
	if m == nil || masterKeyID == "" {
		return ErrKeySetUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := m.ring.withKMS(masterKeyID); err != nil {
		return ErrUnknownKey
	}
	names, err := m.store.List(ctx)
	if err != nil {
		return ErrKeySetUnavailable
	}
	for _, name := range names {
		delete(m.cache, name)
		entry, err := m.loadLocked(ctx, name)
		if err != nil {
			return err
		}
		if err := m.saveLockedWithKey(ctx, name, entry.kind, entry.handle, masterKeyID); err != nil {
			return err
		}
	}
	return nil
}

type keySetAEAD struct {
	name    string
	manager *KeySetManager
	ring    *MasterKeyRing
}

func (a *keySetAEAD) Seal(ctx context.Context, plaintext, aad []byte) (Envelope, error) {
	if a == nil || a.manager == nil {
		return Envelope{}, ErrKeySetUnavailable
	}
	primitive, err := a.manager.aeadPrimitive(ctx, a.name)
	if err != nil {
		return Envelope{}, err
	}
	ct, err := primitive.Encrypt(plaintext, aad)
	if err != nil {
		return Envelope{}, ErrKeySetUnavailable
	}
	return Envelope{
		Version: EnvelopeVersionTink, Format: EnvelopeFormatTink, KeyID: a.name,
		Ciphertext: ct,
	}, nil
}

func (a *keySetAEAD) Open(ctx context.Context, env Envelope, aad []byte) ([]byte, error) {
	if a == nil {
		return nil, ErrKeySetUnavailable
	}
	if env.Version == EnvelopeVersionLegacy {
		if a.ring == nil {
			return nil, ErrAuthentication
		}
		return a.ring.legacyOpen(env, aad)
	}
	if env.Version != EnvelopeVersionTink || env.Format != EnvelopeFormatTink || len(env.Ciphertext) == 0 {
		return nil, ErrInvalidEnvelope
	}
	if env.KeyID != a.name {
		return nil, ErrUnknownKey
	}
	if a.manager == nil {
		return nil, ErrKeySetUnavailable
	}
	primitive, err := a.manager.aeadPrimitive(ctx, a.name)
	if err != nil {
		return nil, err
	}
	plain, err := primitive.Decrypt(env.Ciphertext, aad)
	if err != nil {
		return nil, ErrAuthentication
	}
	return plain, nil
}

type keySetMAC struct {
	name    string
	manager *KeySetManager
}

func (m *keySetMAC) Compute(ctx context.Context, message []byte) ([]byte, string, error) {
	if m == nil || m.manager == nil {
		return nil, "", ErrKeySetUnavailable
	}
	primitive, err := m.manager.macPrimitive(ctx, m.name)
	if err != nil {
		return nil, "", err
	}
	tag, err := primitive.ComputeMAC(message)
	if err != nil {
		return nil, "", ErrKeySetUnavailable
	}
	return tag, m.name, nil
}

func (m *keySetMAC) Verify(ctx context.Context, message, tag []byte) error {
	if m == nil || m.manager == nil {
		return ErrKeySetUnavailable
	}
	primitive, err := m.manager.macPrimitive(ctx, m.name)
	if err != nil {
		return err
	}
	if err := primitive.VerifyMAC(tag, message); err != nil {
		return ErrAuthentication
	}
	return nil
}
