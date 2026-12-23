package dbstudio

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/philipota/minicloud/internal/dbstudio/contract"
)

// Envelope failure codes documented by LibreDB governance contract v1. No
// envelope error message carries key material or credential plaintext.
const (
	LSBCodeFormat           = "FORMAT"
	LSBCodeUnknownKID       = "UNKNOWN_KID"
	LSBCodeAuthFailed       = "AUTH_FAILED"
	LSBCodeLowOrderPoint    = "LOW_ORDER_POINT"
	LSBCodePlaintextInvalid = "PLAINTEXT_INVALID"
)

// EnvelopeError is an lsb1 envelope opening failure. Its Error method is the
// documented envelope error code exactly.
type EnvelopeError struct {
	Code string
}

func (e *EnvelopeError) Error() string { return e.Code }

func envelopeError(code string) error { return &EnvelopeError{Code: code} }

// SealBinding is the row-bound context an lsb1 envelope is sealed for.
type SealBinding struct {
	ConnectionID string         `json:"connectionId"`
	Level        string         `json:"level"`
	Engine       string         `json:"engine"`
	Definition   map[string]any `json:"definition"`
}

const (
	lsb1Prefix          = "lsb1"
	lsb1HPKEInfo        = "libredb/bridge/secret/v1"
	lsb1KEMID           = 0x0020 // DHKEM(X25519, HKDF-SHA256)
	lsb1KDFID           = 0x0001 // HKDF-SHA256
	lsb1AEADID          = 0x0002 // AES-256-GCM
	lsb1SharedSecretLen = sha256.Size
	lsb1KeyLen          = 32
	lsb1NonceLen        = 12
	lsb1EncLen          = 32
	lsb1MaxSafeInteger  = int64(1) << 53
)

var (
	lsb1EnvelopeRE  = regexp.MustCompile(`^lsb1\.([0-9a-f]{16})\.([A-Za-z0-9_-]{43})\.([A-Za-z0-9_-]{22,})$`)
	lsb1KEMSuiteID  = []byte{'K', 'E', 'M', 0x00, lsb1KEMID}
	lsb1HPKESuiteID = []byte{
		'H', 'P', 'K', 'E',
		0x00, lsb1KEMID,
		0x00, lsb1KDFID,
		0x00, lsb1AEADID,
	}
)

// KIDFromPublicKey returns the lowercase hex of the first 8 bytes of the
// SHA-256 of a raw 32-byte X25519 public key.
func KIDFromPublicKey(publicKey []byte) string {
	sum := sha256.Sum256(publicKey)
	return hex.EncodeToString(sum[:8])
}

// CanonicalDefinitionJCS serializes a definition or other supported JSON value
// as RFC 8785 canonical JSON. Definition values are limited to strings,
// booleans, null, finite numbers within +/- 2^53, arrays and objects; object
// keys are ordered by UTF-16 code units as RFC 8785 requires.
func CanonicalDefinitionJCS(definition map[string]any) ([]byte, error) {
	var buf bytes.Buffer
	if err := writeJCSValue(&buf, definition); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeJCSValue(buf *bytes.Buffer, value any) error {
	switch v := value.(type) {
	case nil:
		buf.WriteString("null")
		return nil
	case string:
		return writeJCSString(buf, v)
	case bool:
		if v {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
		return nil
	case json.Number:
		return writeJCSJSONNumber(buf, string(v))
	case int:
		return writeJCSInt64(buf, int64(v))
	case int8:
		return writeJCSInt64(buf, int64(v))
	case int16:
		return writeJCSInt64(buf, int64(v))
	case int32:
		return writeJCSInt64(buf, int64(v))
	case int64:
		return writeJCSInt64(buf, v)
	case uint:
		return writeJCSQWord(buf, uint64(v))
	case uint8:
		return writeJCSQWord(buf, uint64(v))
	case uint16:
		return writeJCSQWord(buf, uint64(v))
	case uint32:
		return writeJCSQWord(buf, uint64(v))
	case uint64:
		return writeJCSQWord(buf, v)
	case uintptr:
		return writeJCSQWord(buf, uint64(v))
	case float32:
		return writeJCSFloat(buf, float64(v))
	case float64:
		return writeJCSFloat(buf, v)
	case map[string]any:
		return writeJCSObject(buf, v)
	case []any:
		if v == nil {
			buf.WriteString("null")
			return nil
		}
		buf.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeJCSValue(buf, item); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
		return nil
	}

	rv := reflect.ValueOf(value)
	if !rv.IsValid() {
		buf.WriteString("null")
		return nil
	}
	switch rv.Kind() {
	case reflect.Interface, reflect.Pointer:
		if rv.IsNil() {
			buf.WriteString("null")
			return nil
		}
		return writeJCSValue(buf, rv.Elem().Interface())
	case reflect.String:
		return writeJCSString(buf, rv.String())
	case reflect.Bool:
		if rv.Bool() {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
		return nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return writeJCSInt64(buf, rv.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return writeJCSQWord(buf, rv.Uint())
	case reflect.Float32, reflect.Float64:
		return writeJCSFloat(buf, rv.Float())
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return fmt.Errorf("lsb1: JCS object keys must be strings")
		}
		if rv.IsNil() {
			buf.WriteString("{}")
			return nil
		}
		entries := make(map[string]any, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			entries[iter.Key().String()] = iter.Value().Interface()
		}
		return writeJCSObject(buf, entries)
	case reflect.Slice:
		if rv.IsNil() {
			buf.WriteString("null")
			return nil
		}
		fallthrough
	case reflect.Array:
		buf.WriteByte('[')
		for i := 0; i < rv.Len(); i++ {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeJCSValue(buf, rv.Index(i).Interface()); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
		return nil
	default:
		return fmt.Errorf("lsb1: unsupported JCS value type %T", value)
	}
}

func writeJCSObject(buf *bytes.Buffer, object map[string]any) error {
	keys := make([]string, 0, len(object))
	for key := range object {
		if !utf8.ValidString(key) {
			return fmt.Errorf("lsb1: JCS object key is not valid UTF-8")
		}
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		return compareUTF16(keys[i], keys[j]) < 0
	})
	buf.WriteByte('{')
	for i, key := range keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		if err := writeJCSString(buf, key); err != nil {
			return err
		}
		buf.WriteByte(':')
		if err := writeJCSValue(buf, object[key]); err != nil {
			return err
		}
	}
	buf.WriteByte('}')
	return nil
}

func compareUTF16(a, b string) int {
	au := utf16.Encode([]rune(a))
	bu := utf16.Encode([]rune(b))
	limit := len(au)
	if len(bu) < limit {
		limit = len(bu)
	}
	for i := 0; i < limit; i++ {
		if au[i] < bu[i] {
			return -1
		}
		if au[i] > bu[i] {
			return 1
		}
	}
	switch {
	case len(au) < len(bu):
		return -1
	case len(au) > len(bu):
		return 1
	default:
		return 0
	}
}

func writeJCSString(buf *bytes.Buffer, s string) error {
	if !utf8.ValidString(s) {
		return fmt.Errorf("lsb1: JCS string is not valid UTF-8")
	}
	buf.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			buf.WriteString(`\"`)
		case '\\':
			buf.WriteString(`\\`)
		case '\b':
			buf.WriteString(`\b`)
		case '\t':
			buf.WriteString(`\t`)
		case '\n':
			buf.WriteString(`\n`)
		case '\f':
			buf.WriteString(`\f`)
		case '\r':
			buf.WriteString(`\r`)
		default:
			if r < 0x20 {
				fmt.Fprintf(buf, `\u%04x`, r)
			} else {
				buf.WriteRune(r)
			}
		}
	}
	buf.WriteByte('"')
	return nil
}

func writeJCSInt64(buf *bytes.Buffer, n int64) error {
	if n > lsb1MaxSafeInteger || n < -lsb1MaxSafeInteger {
		return fmt.Errorf("lsb1: JCS integer outside safe range")
	}
	buf.WriteString(strconv.FormatInt(n, 10))
	return nil
}

func writeJCSQWord(buf *bytes.Buffer, n uint64) error {
	if n > uint64(lsb1MaxSafeInteger) {
		return fmt.Errorf("lsb1: JCS integer outside safe range")
	}
	buf.WriteString(strconv.FormatUint(n, 10))
	return nil
}

func writeJCSJSONNumber(buf *bytes.Buffer, number string) error {
	if strings.ContainsAny(number, ".eE") {
		f, err := strconv.ParseFloat(number, 64)
		if err != nil {
			return fmt.Errorf("lsb1: invalid JSON number")
		}
		return writeJCSFloat(buf, f)
	}
	n, err := strconv.ParseInt(number, 10, 64)
	if err != nil {
		u, uerr := strconv.ParseUint(number, 10, 64)
		if uerr != nil {
			return fmt.Errorf("lsb1: invalid JSON number")
		}
		return writeJCSQWord(buf, u)
	}
	return writeJCSInt64(buf, n)
}

func writeJCSFloat(buf *bytes.Buffer, f float64) error {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return fmt.Errorf("lsb1: JCS number is not finite")
	}
	if math.Abs(f) > float64(lsb1MaxSafeInteger) {
		return fmt.Errorf("lsb1: JCS number outside safe range")
	}
	if f == 0 {
		buf.WriteByte('0')
		return nil
	}
	if f < 0 {
		buf.WriteByte('-')
		f = -f
	}
	sci := strconv.FormatFloat(f, 'e', -1, 64)
	mantissa, exponentText, ok := strings.Cut(sci, "e")
	if !ok {
		return fmt.Errorf("lsb1: JCS number formatting failed")
	}
	exponent, err := strconv.Atoi(exponentText)
	if err != nil {
		return fmt.Errorf("lsb1: JCS number formatting failed")
	}
	digits := strings.Replace(mantissa, ".", "", 1)
	k := len(digits)
	n := exponent + 1
	switch {
	case k <= n && n <= 21:
		buf.WriteString(digits)
		for i := k; i < n; i++ {
			buf.WriteByte('0')
		}
	case 0 < n && n <= 21:
		buf.WriteString(digits[:n])
		buf.WriteByte('.')
		buf.WriteString(digits[n:])
	case -6 < n && n <= 0:
		buf.WriteString("0.")
		for i := 0; i < -n; i++ {
			buf.WriteByte('0')
		}
		buf.WriteString(digits)
	default:
		e := n - 1
		if k == 1 {
			buf.WriteString(digits)
		} else {
			buf.WriteByte(digits[0])
			buf.WriteByte('.')
			buf.WriteString(digits[1:])
		}
		buf.WriteByte('e')
		if e >= 0 {
			buf.WriteByte('+')
			buf.WriteString(strconv.Itoa(e))
		} else {
			buf.WriteByte('-')
			buf.WriteString(strconv.Itoa(-e))
		}
	}
	return nil
}

// BindingAAD computes the RFC 8785 additional authenticated data bound to an
// envelope: JCS({c: connectionId, d: base64url(SHA-256(JCS(definition))),
// e: engine, k: kid, l: level, s: "lsb1"}).
func BindingAAD(binding SealBinding, kid string) ([]byte, error) {
	definitionJCS, err := CanonicalDefinitionJCS(binding.Definition)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(definitionJCS)
	return CanonicalDefinitionJCS(map[string]any{
		"c": binding.ConnectionID,
		"d": base64.RawURLEncoding.EncodeToString(digest[:]),
		"e": binding.Engine,
		"k": kid,
		"l": binding.Level,
		"s": lsb1Prefix,
	})
}

type lsb1ContractPolicy struct {
	universal   map[string]struct{}
	byEngine    map[string]map[string]struct{}
	maxPlainLen int
}

var (
	lsb1PolicyOnce  sync.Once
	lsb1PolicyValue lsb1ContractPolicy
	lsb1PolicyErr   error
)

func lsb1Policy() (lsb1ContractPolicy, error) {
	lsb1PolicyOnce.Do(func() {
		var manifest struct {
			Plaintext struct {
				Keys     []string `json:"keys"`
				MaxBytes int      `json:"maxBytes"`
			} `json:"plaintext"`
			Engines []struct {
				ID          string `json:"id"`
				Credentials []struct {
					Key string `json:"key"`
				} `json:"credentials"`
			} `json:"engines"`
		}
		if err := json.Unmarshal(contract.ContractV1(), &manifest); err != nil {
			lsb1PolicyErr = fmt.Errorf("lsb1: parse vendored contract manifest: %w", err)
			return
		}
		if len(manifest.Plaintext.Keys) == 0 || manifest.Plaintext.MaxBytes <= 0 {
			lsb1PolicyErr = fmt.Errorf("lsb1: vendored contract has no plaintext policy")
			return
		}
		policy := lsb1ContractPolicy{
			universal:   make(map[string]struct{}, len(manifest.Plaintext.Keys)),
			byEngine:    make(map[string]map[string]struct{}, len(manifest.Engines)),
			maxPlainLen: manifest.Plaintext.MaxBytes,
		}
		for _, key := range manifest.Plaintext.Keys {
			policy.universal[key] = struct{}{}
		}
		for _, engine := range manifest.Engines {
			keys := make(map[string]struct{}, len(engine.Credentials))
			for _, credential := range engine.Credentials {
				keys[credential.Key] = struct{}{}
			}
			policy.byEngine[engine.ID] = keys
		}
		lsb1PolicyValue = policy
	})
	return lsb1PolicyValue, lsb1PolicyErr
}

func (p lsb1ContractPolicy) allowsKey(engine, key string) bool {
	if _, ok := p.universal[key]; ok {
		return true
	}
	if engineKeys, ok := p.byEngine[engine]; ok {
		_, ok = engineKeys[key]
		return ok
	}
	return false
}

func encodeCredentialPlaintext(policy lsb1ContractPolicy, engine string, credential map[string]string) ([]byte, error) {
	for key := range credential {
		if !policy.allowsKey(engine, key) {
			return nil, envelopeError(LSBCodePlaintextInvalid)
		}
	}
	object := make(map[string]any, len(credential))
	for key, value := range credential {
		object[key] = value
	}
	plaintext, err := CanonicalDefinitionJCS(object)
	if err != nil {
		return nil, envelopeError(LSBCodePlaintextInvalid)
	}
	if len(plaintext) > policy.maxPlainLen {
		return nil, envelopeError(LSBCodePlaintextInvalid)
	}
	return plaintext, nil
}

func decodeCredentialPlaintext(policy lsb1ContractPolicy, engine string, plaintext []byte) (map[string]string, error) {
	if len(plaintext) > policy.maxPlainLen || !utf8.Valid(plaintext) {
		return nil, envelopeError(LSBCodePlaintextInvalid)
	}
	decoder := json.NewDecoder(bytes.NewReader(plaintext))
	decoder.UseNumber()
	var raw map[string]any
	if err := decoder.Decode(&raw); err != nil || raw == nil {
		return nil, envelopeError(LSBCodePlaintextInvalid)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, envelopeError(LSBCodePlaintextInvalid)
	}
	credentials := make(map[string]string, len(raw))
	for key, value := range raw {
		if !policy.allowsKey(engine, key) {
			return nil, envelopeError(LSBCodePlaintextInvalid)
		}
		text, ok := value.(string)
		if !ok {
			return nil, envelopeError(LSBCodePlaintextInvalid)
		}
		credentials[key] = text
	}
	return credentials, nil
}

// SealCredential seals credential to publicKey for binding in an lsb1 envelope
// using HPKE base mode (DHKEM(X25519,HKDF-SHA256), HKDF-SHA256, AES-256-GCM)
// with a fresh ephemeral key.
func SealCredential(publicKey []byte, binding SealBinding, credential map[string]string) (string, error) {
	if binding.Level != "read" && binding.Level != "write" {
		return "", fmt.Errorf("lsb1: invalid binding level")
	}
	var ephemeral [32]byte
	if _, err := rand.Read(ephemeral[:]); err != nil {
		return "", fmt.Errorf("lsb1: generate ephemeral key: %w", err)
	}
	return sealWithEphemeral(publicKey, ephemeral[:], binding, credential)
}

func sealWithEphemeral(publicKey, ephemeralPrivateKey []byte, binding SealBinding, credential map[string]string) (string, error) {
	if len(publicKey) != lsb1EncLen {
		return "", fmt.Errorf("lsb1: public key must be 32 bytes")
	}
	if len(ephemeralPrivateKey) != lsb1KeyLen {
		return "", fmt.Errorf("lsb1: ephemeral private key must be 32 bytes")
	}
	if binding.Level != "read" && binding.Level != "write" {
		return "", fmt.Errorf("lsb1: invalid binding level")
	}
	recipientKey, err := ecdh.X25519().NewPublicKey(publicKey)
	if err != nil {
		return "", fmt.Errorf("lsb1: invalid public key")
	}
	ephemeralKey, err := ecdh.X25519().NewPrivateKey(ephemeralPrivateKey)
	if err != nil {
		return "", fmt.Errorf("lsb1: invalid ephemeral private key")
	}
	policy, err := lsb1Policy()
	if err != nil {
		return "", err
	}
	plaintext, err := encodeCredentialPlaintext(policy, binding.Engine, credential)
	if err != nil {
		return "", err
	}
	kid := KIDFromPublicKey(publicKey)
	aad, err := BindingAAD(binding, kid)
	if err != nil {
		return "", err
	}
	enc := ephemeralKey.PublicKey().Bytes()
	dh, err := ephemeralKey.ECDH(recipientKey)
	if err != nil {
		return "", envelopeError(LSBCodeLowOrderPoint)
	}
	sharedSecret := dhkemExtractAndExpand(dh, enc, publicKey)
	key, baseNonce := hpkeKeySchedule(sharedSecret)
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("lsb1: initialize cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("lsb1: initialize AEAD: %w", err)
	}
	sealed := aead.Seal(nil, baseNonce, plaintext, aad)
	return lsb1Prefix + "." + kid + "." +
		base64.RawURLEncoding.EncodeToString(enc) + "." +
		base64.RawURLEncoding.EncodeToString(sealed), nil
}

// OpenCredential opens an lsb1 envelope with a raw 32-byte X25519 private key.
// Failures return *EnvelopeError with one of the documented lsb1 codes.
func OpenCredential(privateKey []byte, binding SealBinding, envelope string) (map[string]string, error) {
	kid, enc, sealed, err := parseLSB1Envelope(envelope)
	if err != nil {
		return nil, err
	}
	if len(privateKey) != lsb1KeyLen {
		return nil, fmt.Errorf("lsb1: private key must be 32 bytes")
	}
	recipientKey, err := ecdh.X25519().NewPrivateKey(privateKey)
	if err != nil {
		return nil, fmt.Errorf("lsb1: invalid private key")
	}
	publicKey := recipientKey.PublicKey().Bytes()
	if KIDFromPublicKey(publicKey) != kid {
		return nil, envelopeError(LSBCodeUnknownKID)
	}
	aad, err := BindingAAD(binding, kid)
	if err != nil {
		return nil, err
	}
	encKey, err := ecdh.X25519().NewPublicKey(enc)
	if err != nil {
		return nil, envelopeError(LSBCodeFormat)
	}
	dh, err := recipientKey.ECDH(encKey)
	if err != nil {
		return nil, envelopeError(LSBCodeLowOrderPoint)
	}
	sharedSecret := dhkemExtractAndExpand(dh, enc, publicKey)
	key, baseNonce := hpkeKeySchedule(sharedSecret)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("lsb1: initialize cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("lsb1: initialize AEAD: %w", err)
	}
	plaintext, err := aead.Open(nil, baseNonce, sealed, aad)
	if err != nil {
		return nil, envelopeError(LSBCodeAuthFailed)
	}
	policy, err := lsb1Policy()
	if err != nil {
		return nil, err
	}
	return decodeCredentialPlaintext(policy, binding.Engine, plaintext)
}

func parseLSB1Envelope(envelope string) (kid string, enc, sealed []byte, err error) {
	matches := lsb1EnvelopeRE.FindStringSubmatch(envelope)
	if matches == nil {
		return "", nil, nil, envelopeError(LSBCodeFormat)
	}
	kid = matches[1]
	enc, err = base64.RawURLEncoding.DecodeString(matches[2])
	if err != nil || len(enc) != lsb1EncLen || base64.RawURLEncoding.EncodeToString(enc) != matches[2] {
		return "", nil, nil, envelopeError(LSBCodeFormat)
	}
	sealed, err = base64.RawURLEncoding.DecodeString(matches[3])
	if err != nil || len(sealed) < 16 || base64.RawURLEncoding.EncodeToString(sealed) != matches[3] {
		return "", nil, nil, envelopeError(LSBCodeFormat)
	}
	return kid, enc, sealed, nil
}

func dhkemExtractAndExpand(dh, enc, recipientPublicKey []byte) []byte {
	kemContext := make([]byte, 0, len(enc)+len(recipientPublicKey))
	kemContext = append(kemContext, enc...)
	kemContext = append(kemContext, recipientPublicKey...)
	eaePRK := labeledExtract(lsb1KEMSuiteID, nil, "eae_prk", dh)
	return labeledExpand(lsb1KEMSuiteID, eaePRK, "shared_secret", kemContext, lsb1SharedSecretLen)
}

func hpkeKeySchedule(sharedSecret []byte) (key, baseNonce []byte) {
	pskIDHash := labeledExtract(lsb1HPKESuiteID, nil, "psk_id_hash", nil)
	infoHash := labeledExtract(lsb1HPKESuiteID, nil, "info_hash", []byte(lsb1HPKEInfo))
	context := make([]byte, 0, 1+len(pskIDHash)+len(infoHash))
	context = append(context, 0x00) // base mode
	context = append(context, pskIDHash...)
	context = append(context, infoHash...)
	secret := labeledExtract(lsb1HPKESuiteID, sharedSecret, "secret", nil)
	key = labeledExpand(lsb1HPKESuiteID, secret, "key", context, lsb1KeyLen)
	baseNonce = labeledExpand(lsb1HPKESuiteID, secret, "base_nonce", context, lsb1NonceLen)
	return key, baseNonce
}

func labeledExtract(suiteID, salt []byte, label string, ikm []byte) []byte {
	labeledIKM := make([]byte, 0, len("HPKE-v1")+len(suiteID)+len(label)+len(ikm))
	labeledIKM = append(labeledIKM, "HPKE-v1"...)
	labeledIKM = append(labeledIKM, suiteID...)
	labeledIKM = append(labeledIKM, label...)
	labeledIKM = append(labeledIKM, ikm...)
	return hkdfExtract(salt, labeledIKM)
}

func labeledExpand(suiteID, prk []byte, label string, info []byte, length int) []byte {
	labeledInfo := make([]byte, 0, 2+len("HPKE-v1")+len(suiteID)+len(label)+len(info))
	labeledInfo = append(labeledInfo, byte(length>>8), byte(length))
	labeledInfo = append(labeledInfo, "HPKE-v1"...)
	labeledInfo = append(labeledInfo, suiteID...)
	labeledInfo = append(labeledInfo, label...)
	labeledInfo = append(labeledInfo, info...)
	return hkdfExpand(prk, labeledInfo, length)
}

func hkdfExtract(salt, ikm []byte) []byte {
	if len(salt) == 0 {
		salt = make([]byte, sha256.Size)
	}
	mac := hmac.New(sha256.New, salt)
	_, _ = mac.Write(ikm)
	return mac.Sum(nil)
}

func hkdfExpand(prk, info []byte, length int) []byte {
	out := make([]byte, 0, length)
	var previous []byte
	for counter := byte(1); len(out) < length; counter++ {
		mac := hmac.New(sha256.New, prk)
		_, _ = mac.Write(previous)
		_, _ = mac.Write(info)
		_, _ = mac.Write([]byte{counter})
		previous = mac.Sum(nil)
		out = append(out, previous...)
	}
	return out[:length]
}
