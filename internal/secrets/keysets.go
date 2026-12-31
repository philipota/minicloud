package secrets

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sort"
	"sync"

	"github.com/philipota/minicloud/internal/cryptox"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

const keysetSettingSection = "crypto/keysets"

type storedKeySets struct {
	Version int               `json:"version"`
	Items   map[string]string `json:"items"`
}

// storeKeySetStore persists already-encrypted Tink keyset blobs in the
// control-plane settings table. The blobs are produced by cryptox after Tink
// encrypts each keyset with the local master-key KMS, so this layer never sees
// clear keyset material. Logical backups include the settings table, keeping
// restored databases decryptable with the same master key file.
type storeKeySetStore struct {
	st *store.Store
	mu sync.Mutex
}

func newStoreKeySetStore(st *store.Store) cryptox.KeySetStore {
	if st == nil {
		return cryptox.NewMemoryKeySetStore()
	}
	return &storeKeySetStore{st: st}
}

func decodeStoredKeySets(raw []byte) (map[string][]byte, error) {
	if len(raw) == 0 {
		return map[string][]byte{}, nil
	}
	var file storedKeySets
	if err := json.Unmarshal(raw, &file); err != nil || file.Version != 1 {
		return nil, cryptox.ErrKeySetUnavailable
	}
	out := make(map[string][]byte, len(file.Items))
	for name, encoded := range file.Items {
		if name == "" {
			return nil, cryptox.ErrKeySetUnavailable
		}
		blob, err := base64.RawStdEncoding.DecodeString(encoded)
		if err != nil || len(blob) == 0 {
			return nil, cryptox.ErrKeySetUnavailable
		}
		out[name] = blob
	}
	return out, nil
}

func encodeStoredKeySets(items map[string][]byte) ([]byte, error) {
	encoded := make(map[string]string, len(items))
	for name, blob := range items {
		encoded[name] = base64.RawStdEncoding.EncodeToString(blob)
	}
	raw, err := json.Marshal(storedKeySets{Version: 1, Items: encoded})
	if err != nil {
		return nil, cryptox.ErrKeySetUnavailable
	}
	return raw, nil
}

func (s *storeKeySetStore) readLocked(ctx context.Context) (int64, map[string][]byte, error) {
	setting, err := s.st.GetSetting(ctx, keysetSettingSection)
	if errors.Is(err, store.ErrNotFound) {
		return 0, map[string][]byte{}, nil
	}
	if err != nil {
		return 0, nil, cryptox.ErrKeySetUnavailable
	}
	items, err := decodeStoredKeySets(setting.Value)
	if err != nil {
		return 0, nil, cryptox.ErrKeySetUnavailable
	}
	return setting.Version, items, nil
}

func (s *storeKeySetStore) updateLocked(ctx context.Context, mutate func(map[string][]byte) error) error {
	for attempt := 0; attempt < 8; attempt++ {
		version, items, err := s.readLocked(ctx)
		if err != nil {
			return err
		}
		if err := mutate(items); err != nil {
			return err
		}
		raw, err := encodeStoredKeySets(items)
		if err != nil {
			return err
		}
		setting := domain.Setting{
			Section: keysetSettingSection, Value: json.RawMessage(raw), UpdatedBy: "cryptox",
		}
		err = s.st.UpdateSettingIfVersion(ctx, setting, version)
		if err == nil {
			return nil
		}
		if errors.Is(err, store.ErrStaleGeneration) || errors.Is(err, store.ErrConflict) {
			continue
		}
		return cryptox.ErrKeySetUnavailable
	}
	return cryptox.ErrKeySetUnavailable
}

func (s *storeKeySetStore) Get(ctx context.Context, name string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, items, err := s.readLocked(ctx)
	if err != nil {
		return nil, err
	}
	blob, ok := items[name]
	if !ok {
		return nil, cryptox.ErrKeySetNotFound
	}
	return append([]byte(nil), blob...), nil
}

func (s *storeKeySetStore) Put(ctx context.Context, name string, encrypted []byte) error {
	if name == "" || len(encrypted) == 0 {
		return cryptox.ErrKeySetUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updateLocked(ctx, func(items map[string][]byte) error {
		items[name] = append([]byte(nil), encrypted...)
		return nil
	})
}

// Create atomically inserts a keyset only when the name is absent. The
// settings-table compare-and-swap ensures concurrent processes converge on a
// single persisted keyset; a loser receives created=false and must reload the
// persisted keyset rather than caching its own.
func (s *storeKeySetStore) Create(ctx context.Context, name string, encrypted []byte) (bool, error) {
	if name == "" || len(encrypted) == 0 {
		return false, cryptox.ErrKeySetUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for attempt := 0; attempt < 8; attempt++ {
		version, items, err := s.readLocked(ctx)
		if err != nil {
			return false, err
		}
		if _, exists := items[name]; exists {
			return false, nil
		}
		items[name] = append([]byte(nil), encrypted...)
		raw, err := encodeStoredKeySets(items)
		if err != nil {
			return false, err
		}
		setting := domain.Setting{
			Section: keysetSettingSection, Value: json.RawMessage(raw), UpdatedBy: "cryptox",
		}
		err = s.st.UpdateSettingIfVersion(ctx, setting, version)
		if err == nil {
			return true, nil
		}
		if errors.Is(err, store.ErrStaleGeneration) || errors.Is(err, store.ErrConflict) {
			continue
		}
		return false, cryptox.ErrKeySetUnavailable
	}
	return false, cryptox.ErrKeySetUnavailable
}

func (s *storeKeySetStore) Delete(ctx context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updateLocked(ctx, func(items map[string][]byte) error {
		delete(items, name)
		return nil
	})
}

func (s *storeKeySetStore) List(ctx context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, items, err := s.readLocked(ctx)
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
