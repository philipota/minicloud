package pq

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/mldsa"
	"crypto/mlkem"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha3"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/chacha20poly1305"
)

const (
	Version              = 1
	TypeIdentity         = "minicloud-pq-identity"
	TypePublic           = "minicloud-pq-public"
	EnvelopeType         = "minicloud-envelope"
	CipherChaCha         = "chacha20-poly1305"
	CipherAES            = "aes-256-gcm"
	DefaultChunkSize     = 64 << 10
	DefaultPaddingBucket = 4096
	MaxPlaintext         = 64 << 20
	maxPaddingBucket     = 1 << 20
	maxRecipients        = 64
	maxHeaderBytes       = 1 << 20
	envelopeMagic        = "MCENV1\n"
)

var (
	ErrInvalid        = errors.New("données post-quantiques invalides")
	ErrAuthentication = errors.New("authentification post-quantique échouée")
	ErrNoIdentity     = errors.New("aucune identité destinataire ne correspond")
)

type PublicKey struct {
	Version     int    `json:"version"`
	Type        string `json:"type"`
	X25519      []byte `json:"x25519"`
	MLKEM768    []byte `json:"mlkem768"`
	MLDSA65     []byte `json:"mldsa65"`
	Fingerprint string `json:"fingerprint"`
}

type PrivateKey struct {
	Version  int    `json:"version"`
	Type     string `json:"type"`
	X25519   []byte `json:"x25519"`
	MLKEM768 []byte `json:"mlkem768"`
	MLDSA65  []byte `json:"mldsa65"`
}

type SealOptions struct {
	Cipher        string
	ChunkSize     int
	PaddingBucket int
}

type recipientStanza struct {
	Type            string `json:"type"`
	EphemeralX25519 []byte `json:"ephemeralX25519"`
	MLKEMCiphertext []byte `json:"mlkemCiphertext"`
	WrappedKey      []byte `json:"wrappedKey"`
}

type envelopeHeader struct {
	Version       int               `json:"version"`
	Type          string            `json:"type"`
	Cipher        string            `json:"cipher"`
	ChunkSize     int               `json:"chunkSize"`
	Salt          []byte            `json:"salt"`
	PaddingBucket int               `json:"paddingBucket"`
	Recipients    []recipientStanza `json:"recipients"`
}

type EnvelopeInfo struct {
	Version        int             `json:"version"`
	Type           string          `json:"type"`
	Cipher         string          `json:"cipher"`
	ChunkSize      int             `json:"chunkSize"`
	PaddingBucket  int             `json:"paddingBucket"`
	RecipientCount int             `json:"recipientCount"`
	Recipients     []RecipientInfo `json:"recipients"`
	HeaderBytes    int             `json:"headerBytes"`
	PayloadBytes   int             `json:"payloadBytes"`
}

type RecipientInfo struct {
	Type                 string `json:"type"`
	EphemeralBytes       int    `json:"ephemeralBytes"`
	MLKEMCiphertextBytes int    `json:"mlkemCiphertextBytes"`
	WrappedKeyBytes      int    `json:"wrappedKeyBytes"`
}

func (i EnvelopeInfo) String() string {
	raw, _ := json.Marshal(i)
	return string(raw)
}

func writeField(w io.Writer, data []byte) {
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], uint32(len(data)))
	_, _ = w.Write(length[:])
	_, _ = w.Write(data)
}

func publicFingerprint(pub PublicKey) string {
	h := sha3.New256()
	_, _ = h.Write([]byte("minicloud-pq-public/v1"))
	writeField(h, pub.X25519)
	writeField(h, pub.MLKEM768)
	writeField(h, pub.MLDSA65)
	sum := h.Sum(nil)
	return hex.EncodeToString(sum[:16])
}

func validatePublic(pub PublicKey) error {
	if pub.Version != Version || pub.Type != TypePublic {
		return fmt.Errorf("%w: version ou type de clé publique invalide", ErrInvalid)
	}
	if len(pub.X25519) != 32 || len(pub.MLKEM768) != mlkem.EncapsulationKeySize768 || len(pub.MLDSA65) != 1952 {
		return fmt.Errorf("%w: taille de clé publique invalide", ErrInvalid)
	}
	if _, err := ecdh.X25519().NewPublicKey(pub.X25519); err != nil {
		return fmt.Errorf("%w: clé X25519 invalide", ErrInvalid)
	}
	if _, err := mlkem.NewEncapsulationKey768(pub.MLKEM768); err != nil {
		return fmt.Errorf("%w: clé ML-KEM-768 invalide", ErrInvalid)
	}
	if _, err := mldsa.NewPublicKey(mldsa.MLDSA65(), pub.MLDSA65); err != nil {
		return fmt.Errorf("%w: clé ML-DSA-65 invalide", ErrInvalid)
	}
	return nil
}

func validatePublicWithFingerprint(pub PublicKey) error {
	if err := validatePublic(pub); err != nil {
		return err
	}
	computed := publicFingerprint(pub)
	if pub.Fingerprint != "" && pub.Fingerprint != computed {
		return fmt.Errorf("%w: empreinte de clé publique incohérente", ErrInvalid)
	}
	return nil
}

func validatePrivate(priv PrivateKey) error {
	if priv.Version != Version || priv.Type != TypeIdentity {
		return fmt.Errorf("%w: version ou type d'identité invalide", ErrInvalid)
	}
	if len(priv.X25519) != 32 || len(priv.MLKEM768) != mlkem.SeedSize || len(priv.MLDSA65) != 32 {
		return fmt.Errorf("%w: taille de clé privée invalide", ErrInvalid)
	}
	if _, err := ecdh.X25519().NewPrivateKey(priv.X25519); err != nil {
		return fmt.Errorf("%w: clé privée X25519 invalide", ErrInvalid)
	}
	if _, err := mlkem.NewDecapsulationKey768(priv.MLKEM768); err != nil {
		return fmt.Errorf("%w: clé privée ML-KEM-768 invalide", ErrInvalid)
	}
	if _, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), priv.MLDSA65); err != nil {
		return fmt.Errorf("%w: clé privée ML-DSA-65 invalide", ErrInvalid)
	}
	return nil
}

func GenerateIdentity() (PrivateKey, PublicKey, error) {
	xPriv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return PrivateKey{}, PublicKey{}, err
	}
	mlkemDK, err := mlkem.GenerateKey768()
	if err != nil {
		return PrivateKey{}, PublicKey{}, err
	}
	signingKey, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		return PrivateKey{}, PublicKey{}, err
	}
	priv := PrivateKey{
		Version: Version, Type: TypeIdentity,
		X25519: xPriv.Bytes(), MLKEM768: mlkemDK.Bytes(), MLDSA65: signingKey.Bytes(),
	}
	pub := PublicKey{
		Version: Version, Type: TypePublic,
		X25519: xPriv.PublicKey().Bytes(), MLKEM768: mlkemDK.EncapsulationKey().Bytes(), MLDSA65: signingKey.PublicKey().Bytes(),
	}
	pub.Fingerprint = publicFingerprint(pub)
	return priv, pub, nil
}

func (k PrivateKey) Public() PublicKey {
	if validatePrivate(k) != nil {
		return PublicKey{}
	}
	xPriv, err := ecdh.X25519().NewPrivateKey(k.X25519)
	if err != nil {
		return PublicKey{}
	}
	mlkemDK, err := mlkem.NewDecapsulationKey768(k.MLKEM768)
	if err != nil {
		return PublicKey{}
	}
	signingKey, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), k.MLDSA65)
	if err != nil {
		return PublicKey{}
	}
	pub := PublicKey{
		Version: Version, Type: TypePublic,
		X25519: xPriv.PublicKey().Bytes(), MLKEM768: mlkemDK.EncapsulationKey().Bytes(), MLDSA65: signingKey.PublicKey().Bytes(),
	}
	pub.Fingerprint = publicFingerprint(pub)
	return pub
}

func ParsePublicKey(raw []byte) (PublicKey, error) {
	var pub PublicKey
	if err := json.Unmarshal(raw, &pub); err != nil {
		return PublicKey{}, fmt.Errorf("%w: clé publique JSON invalide", ErrInvalid)
	}
	if err := validatePublicWithFingerprint(pub); err != nil {
		return PublicKey{}, err
	}
	if pub.Fingerprint == "" {
		pub.Fingerprint = publicFingerprint(pub)
	}
	return pub, nil
}

func ParsePrivateKey(raw []byte) (PrivateKey, error) {
	var priv PrivateKey
	if err := json.Unmarshal(raw, &priv); err != nil {
		return PrivateKey{}, fmt.Errorf("%w: identité JSON invalide", ErrInvalid)
	}
	if err := validatePrivate(priv); err != nil {
		return PrivateKey{}, err
	}
	return priv, nil
}

func loadKey(path string, priv bool) ([]byte, error) {
	return os.ReadFile(path)
}

func LoadPublicKey(path string) (PublicKey, error) {
	raw, err := loadKey(path, false)
	if err != nil {
		return PublicKey{}, err
	}
	return ParsePublicKey(raw)
}

func LoadPrivateKey(path string) (PrivateKey, error) {
	raw, err := loadKey(path, true)
	if err != nil {
		return PrivateKey{}, err
	}
	return ParsePrivateKey(raw)
}

func writeKeyFile(path string, raw []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".pq-key-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func SavePrivateKey(path string, priv PrivateKey) error {
	if err := validatePrivate(priv); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(priv, "", "  ")
	if err != nil {
		return err
	}
	return writeKeyFile(path, append(raw, '\n'))
}

func SavePublicKey(path string, pub PublicKey) error {
	if err := validatePublicWithFingerprint(pub); err != nil {
		return err
	}
	if pub.Fingerprint == "" {
		pub.Fingerprint = publicFingerprint(pub)
	}
	raw, err := json.MarshalIndent(pub, "", "  ")
	if err != nil {
		return err
	}
	return writeKeyFile(path, append(raw, '\n'))
}

func normalizeCipher(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "chacha20-poly1305", "chacha20poly1305":
		return CipherChaCha, nil
	case "aes-256-gcm", "aes256-gcm":
		return CipherAES, nil
	default:
		return "", fmt.Errorf("%w: cipher non supporté", ErrInvalid)
	}
}

func aeadForCipher(name string, key []byte) (cipher.AEAD, error) {
	switch name {
	case CipherChaCha:
		return chacha20poly1305.New(key)
	case CipherAES:
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, err
		}
		return cipher.NewGCM(block)
	default:
		return nil, fmt.Errorf("%w: cipher non supporté", ErrInvalid)
	}
}

func normalizeSealOptions(opts SealOptions) (cipherName string, chunkSize, paddingBucket int, err error) {
	cipherName, err = normalizeCipher(opts.Cipher)
	if err != nil {
		return "", 0, 0, err
	}
	chunkSize = opts.ChunkSize
	if chunkSize == 0 {
		chunkSize = DefaultChunkSize
	}
	if chunkSize < 32 || chunkSize > maxPaddingBucket {
		return "", 0, 0, fmt.Errorf("%w: taille de chunk invalide", ErrInvalid)
	}
	switch {
	case opts.PaddingBucket == -1:
		paddingBucket = 0
	case opts.PaddingBucket == 0:
		paddingBucket = DefaultPaddingBucket
	case opts.PaddingBucket < 0 || opts.PaddingBucket > maxPaddingBucket:
		return "", 0, 0, fmt.Errorf("%w: taille de padding invalide", ErrInvalid)
	default:
		paddingBucket = opts.PaddingBucket
	}
	return cipherName, chunkSize, paddingBucket, nil
}

func recipientAAD(cipherName string, chunkSize int, salt []byte, paddingBucket int) []byte {
	return []byte(fmt.Sprintf("minicloud-envelope:v1|recipient|cipher=%s|chunkSize=%d|salt=%s|paddingBucket=%d",
		cipherName, chunkSize, base64.RawStdEncoding.EncodeToString(salt), paddingBucket))
}

func hybridWrapKey(sharedX, sharedPQ, ephemeralPub, recipientXPub, recipientMLKEMPub, mlkemCT []byte) ([]byte, error) {
	h := sha3.New256()
	_, _ = h.Write([]byte("minicloud-envelope/v1/hybrid-kem"))
	for _, field := range [][]byte{ephemeralPub, recipientXPub, recipientMLKEMPub, mlkemCT, sharedX, sharedPQ} {
		writeField(h, field)
	}
	combined := h.Sum(nil)
	key, err := hkdf.Key(sha3.New256, combined, nil, "minicloud-envelope/v1/keywrap", 32)
	if err != nil {
		return nil, err
	}
	clear(combined)
	return key, nil
}

func wrapFileKey(pub PublicKey, fileKey []byte, aad []byte) (recipientStanza, error) {
	if err := validatePublicWithFingerprint(pub); err != nil {
		return recipientStanza{}, err
	}
	recipientX, err := ecdh.X25519().NewPublicKey(pub.X25519)
	if err != nil {
		return recipientStanza{}, err
	}
	ephemeral, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return recipientStanza{}, err
	}
	sharedX, err := ephemeral.ECDH(recipientX)
	if err != nil {
		return recipientStanza{}, err
	}
	defer clear(sharedX)
	mlkemPub, err := mlkem.NewEncapsulationKey768(pub.MLKEM768)
	if err != nil {
		return recipientStanza{}, err
	}
	sharedPQ, mlkemCT := mlkemPub.Encapsulate()
	defer clear(sharedPQ)
	ephemeralPub := ephemeral.PublicKey().Bytes()
	wrapKey, err := hybridWrapKey(sharedX, sharedPQ, ephemeralPub, pub.X25519, pub.MLKEM768, mlkemCT)
	if err != nil {
		return recipientStanza{}, err
	}
	defer clear(wrapKey)
	block, err := aes.NewCipher(wrapKey)
	if err != nil {
		return recipientStanza{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return recipientStanza{}, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return recipientStanza{}, err
	}
	wrapped := append(nonce, gcm.Seal(nil, nonce, fileKey, aad)...)
	return recipientStanza{
		Type: "x25519-mlkem768", EphemeralX25519: ephemeralPub, MLKEMCiphertext: mlkemCT, WrappedKey: wrapped,
	}, nil
}

func headerBinding(headerJSON []byte) []byte {
	binding := make([]byte, 0, len(envelopeMagic)+4+len(headerJSON))
	binding = append(binding, envelopeMagic...)
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], uint32(len(headerJSON)))
	binding = append(binding, length[:]...)
	binding = append(binding, headerJSON...)
	return binding
}

func associatedDataDigest(associatedData []byte) []byte {
	h := sha3.New256()
	_, _ = h.Write([]byte("minicloud-envelope/v1/associated-data"))
	writeField(h, associatedData)
	return h.Sum(nil)
}

func envelopeMAC(fileKey, binding, aadDigest []byte) ([]byte, error) {
	macKey, err := hkdf.Key(sha3.New256, fileKey, nil, "minicloud-envelope/v1/header", 32)
	if err != nil {
		return nil, err
	}
	defer clear(macKey)
	mac := hmac.New(sha256.New, macKey)
	_, _ = mac.Write(binding)
	_, _ = mac.Write(aadDigest)
	return mac.Sum(nil), nil
}

func chunkAAD(binding, aadDigest []byte, index uint64, final bool) []byte {
	aad := make([]byte, 0, len(binding)+len(aadDigest)+9)
	aad = append(aad, binding...)
	aad = append(aad, aadDigest...)
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], index)
	aad = append(aad, counter[:]...)
	if final {
		aad = append(aad, 1)
	} else {
		aad = append(aad, 0)
	}
	return aad
}

func sealPayload(fileKey, salt, binding, aadDigest, framed []byte, cipherName string, chunkSize int) ([]byte, error) {
	payloadKey, err := hkdf.Key(sha3.New256, fileKey, salt, "minicloud-envelope/v1/payload", 32)
	if err != nil {
		return nil, err
	}
	defer clear(payloadKey)
	aead, err := aeadForCipher(cipherName, payloadKey)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	index := uint64(0)
	for offset := 0; offset < len(framed); {
		end := offset + chunkSize
		if end > len(framed) {
			end = len(framed)
		}
		final := end == len(framed)
		nonce := make([]byte, aead.NonceSize())
		copy(nonce, salt[:4])
		binary.BigEndian.PutUint64(nonce[4:], index)
		ct := aead.Seal(nil, nonce, framed[offset:end], chunkAAD(binding, aadDigest, index, final))
		flag := byte(0)
		if final {
			flag = 1
		}
		out.WriteByte(flag)
		var length [4]byte
		binary.BigEndian.PutUint32(length[:], uint32(len(ct)))
		out.Write(length[:])
		out.Write(ct)
		index++
		offset = end
	}
	return out.Bytes(), nil
}

func Seal(plaintext []byte, recipients []PublicKey, opts SealOptions, associatedData []byte) ([]byte, error) {
	if len(recipients) == 0 || len(recipients) > maxRecipients {
		return nil, fmt.Errorf("%w: nombre de destinataires invalide", ErrInvalid)
	}
	seen := map[string]bool{}
	for _, recipient := range recipients {
		if err := validatePublicWithFingerprint(recipient); err != nil {
			return nil, err
		}
		fp := recipient.Fingerprint
		if fp == "" {
			fp = publicFingerprint(recipient)
		}
		if seen[fp] {
			return nil, fmt.Errorf("%w: destinataire dupliqué", ErrInvalid)
		}
		seen[fp] = true
	}
	if len(plaintext) > MaxPlaintext {
		return nil, fmt.Errorf("%w: plaintext trop volumineux", ErrInvalid)
	}
	cipherName, chunkSize, paddingBucket, err := normalizeSealOptions(opts)
	if err != nil {
		return nil, err
	}
	framed := make([]byte, 8+len(plaintext))
	binary.BigEndian.PutUint64(framed[:8], uint64(len(plaintext)))
	copy(framed[8:], plaintext)
	if paddingBucket > 0 {
		paddedLen := ((len(framed) + paddingBucket - 1) / paddingBucket) * paddingBucket
		if paddedLen > len(framed) {
			framed = append(framed, make([]byte, paddedLen-len(framed))...)
		}
	}
	fileKey := make([]byte, 32)
	if _, err := rand.Read(fileKey); err != nil {
		return nil, err
	}
	defer clear(fileKey)
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	aad := recipientAAD(cipherName, chunkSize, salt, paddingBucket)
	header := envelopeHeader{
		Version: Version, Type: EnvelopeType, Cipher: cipherName, ChunkSize: chunkSize,
		Salt: salt, PaddingBucket: paddingBucket,
	}
	for _, recipient := range recipients {
		stanza, err := wrapFileKey(recipient, fileKey, aad)
		if err != nil {
			return nil, err
		}
		header.Recipients = append(header.Recipients, stanza)
	}
	headerJSON, err := json.Marshal(header)
	if err != nil {
		return nil, err
	}
	if len(headerJSON) > maxHeaderBytes {
		return nil, fmt.Errorf("%w: en-tête trop volumineux", ErrInvalid)
	}
	binding := headerBinding(headerJSON)
	aadDigest := associatedDataDigest(associatedData)
	mac, err := envelopeMAC(fileKey, binding, aadDigest)
	if err != nil {
		return nil, err
	}
	payload, err := sealPayload(fileKey, salt, binding, aadDigest, framed, cipherName, chunkSize)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(binding)+len(mac)+len(payload))
	out = append(out, binding...)
	out = append(out, mac...)
	out = append(out, payload...)
	return out, nil
}

type parsedEnvelope struct {
	header      envelopeHeader
	headerJSON  []byte
	binding     []byte
	mac         []byte
	payload     []byte
	chunkSize   int
	paddingSize int
}

func parseEnvelope(data []byte) (parsedEnvelope, error) {
	if len(data) < len(envelopeMagic)+4+32 {
		return parsedEnvelope{}, fmt.Errorf("%w: enveloppe tronquée", ErrInvalid)
	}
	if string(data[:len(envelopeMagic)]) != envelopeMagic {
		return parsedEnvelope{}, fmt.Errorf("%w: format d'enveloppe inconnu", ErrInvalid)
	}
	headerLen := int(binary.BigEndian.Uint32(data[len(envelopeMagic) : len(envelopeMagic)+4]))
	if headerLen <= 0 || headerLen > maxHeaderBytes || len(data) < len(envelopeMagic)+4+headerLen+32 {
		return parsedEnvelope{}, fmt.Errorf("%w: en-tête invalide", ErrInvalid)
	}
	headerJSON := data[len(envelopeMagic)+4 : len(envelopeMagic)+4+headerLen]
	var header envelopeHeader
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		return parsedEnvelope{}, fmt.Errorf("%w: en-tête JSON invalide", ErrInvalid)
	}
	if header.Version != Version || header.Type != EnvelopeType {
		return parsedEnvelope{}, fmt.Errorf("%w: version d'enveloppe invalide", ErrInvalid)
	}
	cipherName, err := normalizeCipher(header.Cipher)
	if err != nil || cipherName != header.Cipher {
		return parsedEnvelope{}, fmt.Errorf("%w: cipher d'enveloppe invalide", ErrInvalid)
	}
	if header.ChunkSize < 32 || header.ChunkSize > maxPaddingBucket || len(header.Salt) != 16 {
		return parsedEnvelope{}, fmt.Errorf("%w: paramètres d'enveloppe invalides", ErrInvalid)
	}
	if header.PaddingBucket < 0 || header.PaddingBucket > maxPaddingBucket {
		return parsedEnvelope{}, fmt.Errorf("%w: padding d'enveloppe invalide", ErrInvalid)
	}
	if len(header.Recipients) == 0 || len(header.Recipients) > maxRecipients {
		return parsedEnvelope{}, fmt.Errorf("%w: destinataires d'enveloppe invalides", ErrInvalid)
	}
	for _, stanza := range header.Recipients {
		if stanza.Type != "x25519-mlkem768" || len(stanza.EphemeralX25519) != 32 ||
			len(stanza.MLKEMCiphertext) != mlkem.CiphertextSize768 || len(stanza.WrappedKey) < 12+16 {
			return parsedEnvelope{}, fmt.Errorf("%w: bloc destinataire invalide", ErrInvalid)
		}
	}
	bindingEnd := len(envelopeMagic) + 4 + headerLen
	mac := append([]byte(nil), data[bindingEnd:bindingEnd+32]...)
	payload := data[bindingEnd+32:]
	if len(payload) < 5 {
		return parsedEnvelope{}, fmt.Errorf("%w: charge utile absente", ErrInvalid)
	}
	return parsedEnvelope{
		header: header, headerJSON: headerJSON, binding: data[:bindingEnd],
		mac: mac, payload: payload, chunkSize: header.ChunkSize, paddingSize: header.PaddingBucket,
	}, nil
}

func InspectEnvelope(data []byte) (EnvelopeInfo, error) {
	parsed, err := parseEnvelope(data)
	if err != nil {
		return EnvelopeInfo{}, err
	}
	info := EnvelopeInfo{
		Version: parsed.header.Version, Type: parsed.header.Type, Cipher: parsed.header.Cipher,
		ChunkSize: parsed.header.ChunkSize, PaddingBucket: parsed.header.PaddingBucket,
		RecipientCount: len(parsed.header.Recipients), HeaderBytes: len(parsed.binding),
		PayloadBytes: len(parsed.payload),
	}
	for _, stanza := range parsed.header.Recipients {
		info.Recipients = append(info.Recipients, RecipientInfo{
			Type: stanza.Type, EphemeralBytes: len(stanza.EphemeralX25519),
			MLKEMCiphertextBytes: len(stanza.MLKEMCiphertext), WrappedKeyBytes: len(stanza.WrappedKey),
		})
	}
	return info, nil
}

func unwrapFileKey(parsed parsedEnvelope, identity PrivateKey, aadDigest []byte) ([]byte, error) {
	if err := validatePrivate(identity); err != nil {
		return nil, err
	}
	xPriv, err := ecdh.X25519().NewPrivateKey(identity.X25519)
	if err != nil {
		return nil, err
	}
	mlkemDK, err := mlkem.NewDecapsulationKey768(identity.MLKEM768)
	if err != nil {
		return nil, err
	}
	pub := identity.Public()
	aad := recipientAAD(parsed.header.Cipher, parsed.header.ChunkSize, parsed.header.Salt, parsed.header.PaddingBucket)
	for _, stanza := range parsed.header.Recipients {
		ephemeral, err := ecdh.X25519().NewPublicKey(stanza.EphemeralX25519)
		if err != nil {
			continue
		}
		sharedX, err := xPriv.ECDH(ephemeral)
		if err != nil {
			continue
		}
		sharedPQ, err := mlkemDK.Decapsulate(stanza.MLKEMCiphertext)
		if err != nil {
			clear(sharedX)
			continue
		}
		wrapKey, err := hybridWrapKey(sharedX, sharedPQ, stanza.EphemeralX25519, pub.X25519, pub.MLKEM768, stanza.MLKEMCiphertext)
		clear(sharedX)
		clear(sharedPQ)
		if err != nil {
			continue
		}
		block, err := aes.NewCipher(wrapKey)
		clear(wrapKey)
		if err != nil {
			continue
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			continue
		}
		nonce := stanza.WrappedKey[:gcm.NonceSize()]
		ciphertext := stanza.WrappedKey[gcm.NonceSize():]
		fileKey, err := gcm.Open(nil, nonce, ciphertext, aad)
		if err != nil || len(fileKey) != 32 {
			clear(fileKey)
			continue
		}
		expected, err := envelopeMAC(fileKey, parsed.binding, aadDigest)
		if err != nil || !hmac.Equal(expected, parsed.mac) {
			clear(fileKey)
			return nil, ErrAuthentication
		}
		return fileKey, nil
	}
	return nil, ErrNoIdentity
}

func openPayload(parsed parsedEnvelope, fileKey, aadDigest []byte) ([]byte, error) {
	payloadKey, err := hkdf.Key(sha3.New256, fileKey, parsed.header.Salt, "minicloud-envelope/v1/payload", 32)
	if err != nil {
		return nil, err
	}
	defer clear(payloadKey)
	aead, err := aeadForCipher(parsed.header.Cipher, payloadKey)
	if err != nil {
		return nil, err
	}
	var framed bytes.Buffer
	index := uint64(0)
	offset := 0
	maxFramed := MaxPlaintext + 8 + maxPaddingBucket
	for {
		if offset >= len(parsed.payload) || len(parsed.payload)-offset < 5 {
			return nil, fmt.Errorf("%w: enregistrement de chunk invalide", ErrInvalid)
		}
		flag := parsed.payload[offset]
		if flag > 1 {
			return nil, fmt.Errorf("%w: drapeau final invalide", ErrInvalid)
		}
		final := flag == 1
		ctLen := int(binary.BigEndian.Uint32(parsed.payload[offset+1 : offset+5]))
		offset += 5
		if ctLen <= 0 || ctLen > parsed.chunkSize+aead.Overhead() || ctLen > len(parsed.payload)-offset {
			return nil, fmt.Errorf("%w: taille de chunk invalide", ErrInvalid)
		}
		ct := parsed.payload[offset : offset+ctLen]
		offset += ctLen
		nonce := make([]byte, aead.NonceSize())
		copy(nonce, parsed.header.Salt[:4])
		binary.BigEndian.PutUint64(nonce[4:], index)
		plain, err := aead.Open(nil, nonce, ct, chunkAAD(parsed.binding, aadDigest, index, final))
		if err != nil {
			return nil, ErrAuthentication
		}
		if framed.Len()+len(plain) > maxFramed {
			return nil, fmt.Errorf("%w: contenu déchiffré trop volumineux", ErrInvalid)
		}
		_, _ = framed.Write(plain)
		index++
		if final {
			if offset != len(parsed.payload) {
				return nil, fmt.Errorf("%w: données après le chunk final", ErrInvalid)
			}
			break
		}
	}
	raw := framed.Bytes()
	if len(raw) < 8 {
		return nil, fmt.Errorf("%w: préfixe de taille absent", ErrInvalid)
	}
	originalLen := binary.BigEndian.Uint64(raw[:8])
	if originalLen > MaxPlaintext || originalLen > uint64(len(raw)-8) {
		return nil, fmt.Errorf("%w: taille originale invalide", ErrInvalid)
	}
	for _, b := range raw[8+originalLen:] {
		if b != 0 {
			return nil, fmt.Errorf("%w: padding invalide", ErrInvalid)
		}
	}
	out := make([]byte, int(originalLen))
	copy(out, raw[8:8+int(originalLen)])
	return out, nil
}

func Open(envelope []byte, identity PrivateKey, associatedData []byte) ([]byte, error) {
	parsed, err := parseEnvelope(envelope)
	if err != nil {
		return nil, err
	}
	aadDigest := associatedDataDigest(associatedData)
	fileKey, err := unwrapFileKey(parsed, identity, aadDigest)
	if err != nil {
		return nil, err
	}
	defer clear(fileKey)
	return openPayload(parsed, fileKey, aadDigest)
}

func Sign(identity PrivateKey, message []byte) ([]byte, error) {
	if err := validatePrivate(identity); err != nil {
		return nil, err
	}
	signingKey, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), identity.MLDSA65)
	if err != nil {
		return nil, err
	}
	return signingKey.SignDeterministic(message, nil)
}

func Verify(public PublicKey, message, signature []byte) error {
	if err := validatePublicWithFingerprint(public); err != nil {
		return err
	}
	verifyKey, err := mldsa.NewPublicKey(mldsa.MLDSA65(), public.MLDSA65)
	if err != nil {
		return err
	}
	if err := mldsa.Verify(verifyKey, message, signature, nil); err != nil {
		return fmt.Errorf("%w: signature ML-DSA-65 invalide", ErrAuthentication)
	}
	return nil
}
