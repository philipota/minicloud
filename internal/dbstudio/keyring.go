package dbstudio

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
)

const (
	keyringVersion    = 1
	keyringMaxKeys    = 16
	keyringPrivateLen = 32
)

// Keyring holds the raw 32-byte X25519 private keys used to open lsb1
// envelopes, indexed by the kid of their public key. It never exposes the
// private key material in logs or error messages.
type Keyring struct {
	version int
	kids    []string
	keys    map[string][]byte
}

// LoadKeyring reads a keyring file of the form
// {"version":1,"keys":["<unpadded base64url of a raw 32-byte X25519 private key>"]}.
// It refuses files that are unreadable, invalid JSON, version other than 1,
// have zero or more than 16 keys, contain non-canonical or wrong-length keys,
// or contain duplicate key ids.
func LoadKeyring(path string) (*Keyring, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("keyring: cannot read keyring file: %w", err)
	}
	var raw struct {
		Version int      `json:"version"`
		Keys    []string `json:"keys"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("keyring: keyring file is not valid JSON")
	}
	if raw.Version != keyringVersion {
		return nil, fmt.Errorf("keyring: unsupported keyring version %d", raw.Version)
	}
	if len(raw.Keys) < 1 || len(raw.Keys) > keyringMaxKeys {
		return nil, fmt.Errorf("keyring: expected 1 to %d keys, got %d", keyringMaxKeys, len(raw.Keys))
	}
	kr := &Keyring{
		version: raw.Version,
		kids:    make([]string, 0, len(raw.Keys)),
		keys:    make(map[string][]byte, len(raw.Keys)),
	}
	for i, encoded := range raw.Keys {
		if len(encoded) != 43 {
			return nil, fmt.Errorf("keyring: key %d is not the unpadded base64url of 32 bytes", i)
		}
		privateKey, err := base64.RawURLEncoding.DecodeString(encoded)
		if err != nil || len(privateKey) != keyringPrivateLen ||
			base64.RawURLEncoding.EncodeToString(privateKey) != encoded {
			return nil, fmt.Errorf("keyring: key %d is not the unpadded base64url of 32 bytes", i)
		}
		private, err := ecdh.X25519().NewPrivateKey(privateKey)
		if err != nil {
			return nil, fmt.Errorf("keyring: key %d is not a valid X25519 private key", i)
		}
		kid := KIDFromPublicKey(private.PublicKey().Bytes())
		if _, exists := kr.keys[kid]; exists {
			return nil, fmt.Errorf("keyring: duplicate key id")
		}
		kr.keys[kid] = append([]byte(nil), privateKey...)
		kr.kids = append(kr.kids, kid)
	}
	return kr, nil
}

// Version returns the validated keyring version (currently 1).
func (k *Keyring) Version() int {
	if k == nil {
		return 0
	}
	return k.version
}

// Kids returns the key ids of the keyring in file order.
func (k *Keyring) Kids() []string {
	if k == nil {
		return nil
	}
	return append([]string(nil), k.kids...)
}

// PrivateKey returns a copy of the raw 32-byte private key for kid.
func (k *Keyring) PrivateKey(kid string) ([]byte, bool) {
	if k == nil {
		return nil, false
	}
	privateKey, ok := k.keys[kid]
	if !ok {
		return nil, false
	}
	return append([]byte(nil), privateKey...), true
}

// Open parses the envelope's kid, selects the matching keyring key and opens
// the envelope with OpenCredential.
func (k *Keyring) Open(binding SealBinding, envelope string) (map[string]string, error) {
	kid, _, _, err := parseLSB1Envelope(envelope)
	if err != nil {
		return nil, err
	}
	if k == nil {
		return nil, envelopeError(LSBCodeUnknownKID)
	}
	privateKey, ok := k.keys[kid]
	if !ok {
		return nil, envelopeError(LSBCodeUnknownKID)
	}
	return OpenCredential(privateKey, binding, envelope)
}

// GenerateKeyPair makes a new X25519 key pair for lsb1 sealing/opening. It
// returns the kid, raw 32-byte public key and raw 32-byte private key.
func GenerateKeyPair() (kid string, publicKey, privateKey []byte, err error) {
	privateKey = make([]byte, keyringPrivateLen)
	if _, err = rand.Read(privateKey); err != nil {
		return "", nil, nil, fmt.Errorf("lsb1: generate private key: %w", err)
	}
	private, err := ecdh.X25519().NewPrivateKey(privateKey)
	if err != nil {
		return "", nil, nil, fmt.Errorf("lsb1: generate private key: %w", err)
	}
	publicKey = append([]byte(nil), private.PublicKey().Bytes()...)
	privateKey = append([]byte(nil), private.Bytes()...)
	return KIDFromPublicKey(publicKey), publicKey, privateKey, nil
}
