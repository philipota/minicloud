package transit

import (
	"bytes"
	"context"
	"crypto/hkdf"
	"crypto/sha256"
	"crypto/sha3"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	aeadsubtle "github.com/tink-crypto/tink-go/v2/aead/subtle"
	daeadsubtle "github.com/tink-crypto/tink-go/v2/daead/subtle"
	"github.com/tink-crypto/tink-go/v2/keyset"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

const (
	TypeAES128GCM        = "aes128-gcm96"
	TypeAES256GCM        = "aes256-gcm96"
	TypeChaCha20Poly1305 = "chacha20-poly1305"

	cipherPrefix = "mc:v"
	maxPlaintext = 16 << 20
	maxContext   = 64 << 10
)

var (
	ErrInvalid         = errors.New("requête transit invalide")
	ErrAuthentication  = errors.New("authentification transit échouée")
	ErrVersionConflict = errors.New("version de clé transit obsolète")
)

type CreateKeyOptions struct {
	Type       string
	Derived    bool
	Convergent bool
}

type EncryptRequest struct {
	Name           string
	Plaintext      []byte
	Context        []byte
	AssociatedData []byte
	KeyVersion     int
}

type EncryptResult struct {
	Ciphertext string `json:"ciphertext"`
	KeyVersion int    `json:"keyVersion"`
}

type DecryptRequest struct {
	Name           string
	Ciphertext     string
	Context        []byte
	AssociatedData []byte
}

type DecryptResult struct {
	Plaintext  []byte `json:"-"`
	KeyVersion int    `json:"keyVersion"`
}

type Service struct {
	store     *store.Store
	masterKey [32]byte
	mu        sync.Mutex
}

func NewService(st *store.Store, masterKey []byte) (*Service, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("master key must be 32 bytes")
	}
	var key [32]byte
	copy(key[:], masterKey)
	return &Service{store: st, masterKey: key}, nil
}

func normalizeKeyType(raw string) (string, error) {
	t := strings.ToLower(strings.TrimSpace(raw))
	if t == "" {
		t = TypeAES256GCM
	}
	switch t {
	case TypeAES128GCM, TypeAES256GCM, TypeChaCha20Poly1305:
		return t, nil
	default:
		return "", fmt.Errorf("%w: type de clé non supporté", ErrInvalid)
	}
}

func keySize(keyType string) (int, error) {
	switch keyType {
	case TypeAES128GCM:
		return 16, nil
	case TypeAES256GCM, TypeChaCha20Poly1305:
		return 32, nil
	default:
		return 0, fmt.Errorf("%w: type de clé non supporté", ErrInvalid)
	}
}

func validateKeyName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 128 {
		return "", fmt.Errorf("%w: nom de clé invalide", ErrInvalid)
	}
	for _, c := range name {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' {
			continue
		}
		return "", fmt.Errorf("%w: nom de clé invalide", ErrInvalid)
	}
	return name, nil
}

func deriveWrapKey(master [32]byte, tenantUID, keyUID string, version int) ([]byte, error) {
	info := fmt.Sprintf("key/%s/%s/v%d", tenantUID, keyUID, version)
	return hkdf.Key(sha3.New256, master[:], []byte("minicloud-transit/v1"), info, 32)
}

func keyFingerprint(material []byte) string {
	sum := sha3.Sum256(material)
	return hex.EncodeToString(sum[:16])
}

func wrapAAD(key domain.TransitKey, version int, fingerprint string) []byte {
	return []byte(fmt.Sprintf("minicloud-transit:v1|keywrap|tenant=%s|uid=%s|version=%d|type=%s|derived=%t|convergent=%t|fingerprint=%s",
		key.TenantUID, key.UID, version, key.Type, key.Derived, key.Convergent, fingerprint))
}

func (s *Service) openKeyMaterial(key domain.TransitKey, version domain.TransitKeyVersion) ([]byte, error) {
	wrapKey, err := deriveWrapKey(s.masterKey, key.TenantUID, key.UID, version.Version)
	if err != nil {
		return nil, err
	}
	defer clear(wrapKey)
	if len(version.Nonce) != aeadsubtle.AESGCMIVSize {
		return nil, fmt.Errorf("%w: nonce de clé invalide", ErrAuthentication)
	}
	if keyFingerprintFromSealed(version) == "" {
		return nil, fmt.Errorf("%w: empreinte de clé invalide", ErrAuthentication)
	}
	aead, err := aeadsubtle.NewAESGCM(wrapKey)
	if err != nil {
		return nil, fmt.Errorf("%w: clé de version illisible", ErrAuthentication)
	}
	combined := make([]byte, 0, len(version.Nonce)+len(version.Ciphertext))
	combined = append(combined, version.Nonce...)
	combined = append(combined, version.Ciphertext...)
	plain, err := aead.Decrypt(combined, wrapAAD(key, version.Version, version.KeyFingerprint))
	if err != nil {
		return nil, fmt.Errorf("%w: clé de version illisible", ErrAuthentication)
	}
	if keyFingerprint(plain) != version.KeyFingerprint {
		clear(plain)
		return nil, fmt.Errorf("%w: empreinte de clé incohérente", ErrAuthentication)
	}
	return plain, nil
}

func keyFingerprintFromSealed(version domain.TransitKeyVersion) string {
	if len(version.KeyFingerprint) != 32 {
		return ""
	}
	if _, err := hex.DecodeString(version.KeyFingerprint); err != nil {
		return ""
	}
	return version.KeyFingerprint
}

func (s *Service) CreateKey(ctx context.Context, tenantUID, actor, rawName string, opts CreateKeyOptions) (domain.TransitKey, error) {
	name, err := validateKeyName(rawName)
	if err != nil {
		return domain.TransitKey{}, err
	}
	keyType, err := normalizeKeyType(opts.Type)
	if err != nil {
		return domain.TransitKey{}, err
	}
	if opts.Convergent && !opts.Derived {
		return domain.TransitKey{}, fmt.Errorf("%w: le chiffrement convergent exige une clé dérivée", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.store.GetTransitKey(ctx, tenantUID, name); err == nil {
		return domain.TransitKey{}, store.ErrConflict
	} else if !errors.Is(err, store.ErrNotFound) {
		return domain.TransitKey{}, err
	}
	uid, err := domain.NewUID()
	if err != nil {
		return domain.TransitKey{}, err
	}
	now := time.Now().UTC()
	key := domain.TransitKey{
		UID: uid, TenantUID: tenantUID, Name: name, Type: keyType,
		Derived: opts.Derived, Convergent: opts.Convergent,
		LatestVersion: 1, MinEncryptionVersion: 1, CreatedBy: actor,
		CreatedAt: now, UpdatedAt: now,
	}
	template, err := keysetTemplateFor(key)
	if err != nil {
		return domain.TransitKey{}, err
	}
	handle, err := keyset.NewHandle(template)
	if err != nil {
		return domain.TransitKey{}, errors.New("transit: keyset generation failed")
	}
	ciphertext, nonce, fingerprint, err := s.sealKeySet(key, 1, handle)
	if err != nil {
		return domain.TransitKey{}, err
	}
	version := domain.TransitKeyVersion{
		TenantUID: tenantUID, KeyUID: uid, Version: 1, KeyFingerprint: fingerprint,
		Ciphertext: ciphertext, Nonce: nonce, CreatedAt: now,
	}
	if err := s.store.CreateTransitKey(ctx, key, version); err != nil {
		return domain.TransitKey{}, err
	}
	return key, nil
}

func (s *Service) GetKey(ctx context.Context, tenantUID, rawName string) (domain.TransitKeyDetail, error) {
	name, err := validateKeyName(rawName)
	if err != nil {
		return domain.TransitKeyDetail{}, err
	}
	key, err := s.store.GetTransitKey(ctx, tenantUID, name)
	if err != nil {
		return domain.TransitKeyDetail{}, err
	}
	versions, err := s.store.ListTransitKeyVersions(ctx, tenantUID, key.UID)
	if err != nil {
		return domain.TransitKeyDetail{}, err
	}
	return domain.TransitKeyDetail{TransitKey: key, Versions: versions}, nil
}

func (s *Service) ListKeys(ctx context.Context, tenantUID string) ([]domain.TransitKey, error) {
	return s.store.ListTransitKeys(ctx, tenantUID)
}

func (s *Service) DeleteKey(ctx context.Context, tenantUID, rawName string) error {
	name, err := validateKeyName(rawName)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.store.DeleteTransitKey(ctx, tenantUID, name)
}

func (s *Service) RotateKey(ctx context.Context, tenantUID, actor, rawName string, expectedLatest, minEncryptionVersion int) (domain.TransitKey, error) {
	name, err := validateKeyName(rawName)
	if err != nil {
		return domain.TransitKey{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key, err := s.store.GetTransitKey(ctx, tenantUID, name)
	if err != nil {
		return domain.TransitKey{}, err
	}
	if expectedLatest > 0 && key.LatestVersion != expectedLatest {
		return domain.TransitKey{}, ErrVersionConflict
	}
	newVersion := key.LatestVersion + 1
	minVersion := key.MinEncryptionVersion
	if minEncryptionVersion > 0 {
		if minEncryptionVersion < 1 || minEncryptionVersion > newVersion || minEncryptionVersion < key.MinEncryptionVersion {
			return domain.TransitKey{}, fmt.Errorf("%w: version minimale de chiffrement invalide", ErrInvalid)
		}
		minVersion = minEncryptionVersion
	}
	now := time.Now().UTC()
	prior := key
	key.LatestVersion = newVersion
	key.MinEncryptionVersion = minVersion
	key.UpdatedAt = now
	template, err := keysetTemplateFor(key)
	if err != nil {
		return domain.TransitKey{}, err
	}
	handle, err := keyset.NewHandle(template)
	if err != nil {
		return domain.TransitKey{}, errors.New("transit: keyset generation failed")
	}
	ciphertext, nonce, fingerprint, err := s.sealKeySet(key, newVersion, handle)
	if err != nil {
		return domain.TransitKey{}, err
	}
	version := domain.TransitKeyVersion{
		TenantUID: tenantUID, KeyUID: key.UID, Version: newVersion, KeyFingerprint: fingerprint,
		Ciphertext: ciphertext, Nonce: nonce, CreatedAt: now,
	}
	if err := s.store.RotateTransitKey(ctx, prior.LatestVersion, key, version); err != nil {
		if errors.Is(err, store.ErrStaleGeneration) {
			return domain.TransitKey{}, ErrVersionConflict
		}
		return domain.TransitKey{}, err
	}
	_ = actor
	return key, nil
}

func deriveEncryptionMaterial(key domain.TransitKey, material, context []byte) (encKey, hmacKey []byte, err error) {
	size, err := keySize(key.Type)
	if err != nil {
		return nil, nil, err
	}
	if !key.Derived {
		return material, nil, nil
	}
	if len(context) == 0 {
		return nil, nil, fmt.Errorf("%w: contexte requis pour une clé dérivée", ErrInvalid)
	}
	deriveLen := size
	if key.Convergent {
		deriveLen += 32
	}
	derived, err := hkdf.Key(sha256.New, material, nil, string(context), deriveLen)
	if err != nil {
		return nil, nil, err
	}
	return derived[:size], derived[size:], nil
}

func transitAAD(key domain.TransitKey, version int, associatedData []byte) []byte {
	prefix := fmt.Sprintf("minicloud-transit:v1|cipher|tenant=%s|uid=%s|name=%s|version=%d|type=%s|derived=%t|convergent=%t|",
		key.TenantUID, key.UID, key.Name, version, key.Type, key.Derived, key.Convergent)
	aad := make([]byte, 0, len(prefix)+len(associatedData))
	aad = append(aad, prefix...)
	aad = append(aad, associatedData...)
	return aad
}

func (s *Service) versionFor(ctx context.Context, key domain.TransitKey, version int) (domain.TransitKeyVersion, error) {
	if version <= 0 {
		version = key.LatestVersion
	}
	if version < 1 || version > key.LatestVersion {
		return domain.TransitKeyVersion{}, fmt.Errorf("%w: version de clé inconnue", ErrInvalid)
	}
	stored, err := s.store.GetTransitKeyVersion(ctx, key.TenantUID, key.UID, version)
	if err != nil {
		return domain.TransitKeyVersion{}, err
	}
	return stored, nil
}

func (s *Service) Encrypt(ctx context.Context, tenantUID, actor string, req EncryptRequest) (EncryptResult, error) {
	name, err := validateKeyName(req.Name)
	if err != nil {
		return EncryptResult{}, err
	}
	if len(req.Plaintext) > maxPlaintext {
		return EncryptResult{}, fmt.Errorf("%w: plaintext trop volumineux", ErrInvalid)
	}
	if len(req.Context) > maxContext || len(req.AssociatedData) > maxContext {
		return EncryptResult{}, fmt.Errorf("%w: contexte ou données associées trop volumineux", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key, err := s.store.GetTransitKey(ctx, tenantUID, name)
	if err != nil {
		return EncryptResult{}, err
	}
	if key.Derived && len(req.Context) == 0 {
		return EncryptResult{}, fmt.Errorf("%w: contexte requis pour une clé dérivée", ErrInvalid)
	}
	version := req.KeyVersion
	if version == 0 {
		version = key.LatestVersion
	}
	if version < key.MinEncryptionVersion || version > key.LatestVersion {
		return EncryptResult{}, fmt.Errorf("%w: version de clé non autorisée pour le chiffrement", ErrInvalid)
	}
	stored, err := s.versionFor(ctx, key, version)
	if err != nil {
		return EncryptResult{}, err
	}
	handle, isKeyset, err := s.loadKeySet(key, stored)
	if err != nil {
		return EncryptResult{}, err
	}
	aad := transitTinkAAD(key, version, req.Context, req.AssociatedData)
	var payload []byte
	if isKeyset {
		if key.Convergent {
			primitive, err := deterministicAEADFromHandle(handle)
			if err != nil {
				return EncryptResult{}, err
			}
			payload, err = primitive.EncryptDeterministically(req.Plaintext, aad)
			if err != nil {
				return EncryptResult{}, fmt.Errorf("%w: chiffrement échoué", ErrAuthentication)
			}
		} else {
			primitive, err := aeadFromHandle(handle)
			if err != nil {
				return EncryptResult{}, err
			}
			payload, err = primitive.Encrypt(req.Plaintext, aad)
			if err != nil {
				return EncryptResult{}, fmt.Errorf("%w: chiffrement échoué", ErrAuthentication)
			}
		}
	} else {
		material, err := s.openKeyMaterial(key, stored)
		if err != nil {
			return EncryptResult{}, err
		}
		defer clear(material)
		if key.Convergent {
			sivKey, err := deriveSIVKey(material, req.Context)
			if err != nil {
				return EncryptResult{}, errors.New("transit: key derivation failed")
			}
			defer clear(sivKey)
			primitive, err := daeadsubtle.NewAESSIV(sivKey)
			if err != nil {
				return EncryptResult{}, errors.New("transit: key derivation failed")
			}
			payload, err = primitive.EncryptDeterministically(req.Plaintext, aad)
			if err != nil {
				return EncryptResult{}, fmt.Errorf("%w: chiffrement échoué", ErrAuthentication)
			}
		} else {
			encKey, _, err := deriveEncryptionMaterial(key, material, req.Context)
			if err != nil {
				return EncryptResult{}, err
			}
			if len(encKey) > 0 && &encKey[0] != &material[0] {
				defer clear(encKey)
			}
			primitive, err := subtleAEADForKeyType(key.Type, encKey)
			if err != nil {
				return EncryptResult{}, err
			}
			payload, err = primitive.Encrypt(req.Plaintext, aad)
			if err != nil {
				return EncryptResult{}, fmt.Errorf("%w: chiffrement échoué", ErrAuthentication)
			}
		}
	}
	raw := make([]byte, 0, len(tinkCiphertextMarker)+len(payload))
	raw = append(raw, tinkCiphertextMarker...)
	raw = append(raw, payload...)
	ciphertext := cipherPrefix + strconv.Itoa(version) + ":" + base64.StdEncoding.EncodeToString(raw)
	_ = actor
	return EncryptResult{Ciphertext: ciphertext, KeyVersion: version}, nil
}

func parseCiphertext(value string) (int, []byte, error) {
	parts := strings.SplitN(value, ":", 3)
	if len(parts) != 3 || parts[0] != "mc" || !strings.HasPrefix(parts[1], "v") {
		return 0, nil, fmt.Errorf("%w: format de ciphertext non supporté", ErrInvalid)
	}
	version, err := strconv.Atoi(strings.TrimPrefix(parts[1], "v"))
	if err != nil || version <= 0 {
		return 0, nil, fmt.Errorf("%w: version de ciphertext invalide", ErrInvalid)
	}
	raw, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil || len(raw) == 0 {
		return 0, nil, fmt.Errorf("%w: ciphertext invalide", ErrInvalid)
	}
	return version, raw, nil
}

func (s *Service) Decrypt(ctx context.Context, tenantUID, actor string, req DecryptRequest) (DecryptResult, error) {
	name, err := validateKeyName(req.Name)
	if err != nil {
		return DecryptResult{}, err
	}
	if len(req.Context) > maxContext || len(req.AssociatedData) > maxContext {
		return DecryptResult{}, fmt.Errorf("%w: contexte ou données associées trop volumineux", ErrInvalid)
	}
	version, raw, err := parseCiphertext(req.Ciphertext)
	if err != nil {
		return DecryptResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key, err := s.store.GetTransitKey(ctx, tenantUID, name)
	if err != nil {
		return DecryptResult{}, err
	}
	if key.Derived && len(req.Context) == 0 {
		return DecryptResult{}, fmt.Errorf("%w: contexte requis pour une clé dérivée", ErrInvalid)
	}
	if version > key.LatestVersion {
		return DecryptResult{}, fmt.Errorf("%w: version de clé inconnue", ErrInvalid)
	}
	stored, err := s.versionFor(ctx, key, version)
	if err != nil {
		return DecryptResult{}, err
	}
	handle, isKeyset, err := s.loadKeySet(key, stored)
	if err != nil {
		return DecryptResult{}, err
	}
	if isKeyset {
		if !bytes.HasPrefix(raw, []byte(tinkCiphertextMarker)) {
			return DecryptResult{}, fmt.Errorf("%w: format de ciphertext incompatible", ErrAuthentication)
		}
		payload := raw[len(tinkCiphertextMarker):]
		aad := transitTinkAAD(key, version, req.Context, req.AssociatedData)
		var plaintext []byte
		if key.Convergent {
			primitive, err := deterministicAEADFromHandle(handle)
			if err != nil {
				return DecryptResult{}, err
			}
			plaintext, err = primitive.DecryptDeterministically(payload, aad)
			if err != nil {
				return DecryptResult{}, ErrAuthentication
			}
		} else {
			primitive, err := aeadFromHandle(handle)
			if err != nil {
				return DecryptResult{}, err
			}
			plaintext, err = primitive.Decrypt(payload, aad)
			if err != nil {
				return DecryptResult{}, ErrAuthentication
			}
		}
		_ = actor
		return DecryptResult{Plaintext: plaintext, KeyVersion: version}, nil
	}
	material, err := s.openKeyMaterial(key, stored)
	if err != nil {
		return DecryptResult{}, err
	}
	defer clear(material)
	if bytes.HasPrefix(raw, []byte(tinkCiphertextMarker)) {
		payload := raw[len(tinkCiphertextMarker):]
		aad := transitTinkAAD(key, version, req.Context, req.AssociatedData)
		var plaintext []byte
		if key.Convergent {
			sivKey, err := deriveSIVKey(material, req.Context)
			if err != nil {
				return DecryptResult{}, errors.New("transit: key derivation failed")
			}
			defer clear(sivKey)
			primitive, err := daeadsubtle.NewAESSIV(sivKey)
			if err != nil {
				return DecryptResult{}, ErrAuthentication
			}
			plaintext, err = primitive.DecryptDeterministically(payload, aad)
			if err != nil {
				return DecryptResult{}, ErrAuthentication
			}
		} else {
			encKey, _, err := deriveEncryptionMaterial(key, material, req.Context)
			if err != nil {
				return DecryptResult{}, err
			}
			if len(encKey) > 0 && &encKey[0] != &material[0] {
				defer clear(encKey)
			}
			primitive, err := subtleAEADForKeyType(key.Type, encKey)
			if err != nil {
				return DecryptResult{}, err
			}
			plaintext, err = primitive.Decrypt(payload, aad)
			if err != nil {
				return DecryptResult{}, ErrAuthentication
			}
		}
		_ = actor
		return DecryptResult{Plaintext: plaintext, KeyVersion: version}, nil
	}
	// Legacy ciphertext format: nonce||ciphertext, authenticated with the
	// historical metadata AAD (context only contributed to derived key material).
	encKey, hmacKey, err := deriveEncryptionMaterial(key, material, req.Context)
	if err != nil {
		return DecryptResult{}, err
	}
	if len(encKey) > 0 && &encKey[0] != &material[0] {
		defer clear(encKey)
	}
	if len(hmacKey) > 0 {
		defer clear(hmacKey)
	}
	primitive, err := subtleAEADForKeyType(key.Type, encKey)
	if err != nil {
		return DecryptResult{}, err
	}
	plaintext, err := primitive.Decrypt(raw, transitAAD(key, version, req.AssociatedData))
	if err != nil {
		return DecryptResult{}, ErrAuthentication
	}
	_ = actor
	return DecryptResult{Plaintext: plaintext, KeyVersion: version}, nil
}

func (s *Service) Rewrap(ctx context.Context, tenantUID, actor string, req DecryptRequest) (EncryptResult, error) {
	dec, err := s.Decrypt(ctx, tenantUID, actor, req)
	if err != nil {
		return EncryptResult{}, err
	}
	defer clear(dec.Plaintext)
	return s.Encrypt(ctx, tenantUID, actor, EncryptRequest{
		Name: req.Name, Plaintext: dec.Plaintext, Context: req.Context, AssociatedData: req.AssociatedData,
	})
}
