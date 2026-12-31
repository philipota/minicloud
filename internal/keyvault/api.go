// Package keyvault implements an Cloud Key Vault compatible data plane for
// MiniCloud. The service keeps versioned metadata in memory and delegates
// cryptographic key operations and certificate issuance/import to injectable
// backends. Secret values, key material and private keys are never written to
// errors or logs, and certificate responses only ever contain public bundles.
package keyvault

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultAPIVersion is emitted in nextLink and accepted when validating
	// api-version query parameters. Any 7.x version is tolerated.
	DefaultAPIVersion = "7.4"
	// DefaultPageSize is the default number of list items per page.
	DefaultPageSize = 25
	maxSecretBytes  = 25 * 1024
	maxBodyBytes    = 1 << 20
	maxCertificate  = 64 * 1024
)

// Cloud Key Vault error codes used by this package.
const (
	ErrorCodeSecretNotFound      = "SecretNotFound"
	ErrorCodeKeyNotFound         = "KeyNotFound"
	ErrorCodeCertificateNotFound = "CertificateNotFound"
	ErrorCodeForbidden           = "Forbidden"
	ErrorCodeBadParameter        = "BadParameter"
	ErrorCodeConflict            = "Conflict"
	ErrorCodeInternalError       = "InternalServerError"
	ErrorCodeNotFound            = "NotFound"
	ErrorCodeMethodNotAllowed    = "MethodNotAllowed"
)

// Sentinel errors that backends may return. The service maps them to stable,
// sanitized Cloud errors without echoing backend messages or request data.
var (
	ErrUnsupportedAlgorithm = errors.New("unsupported algorithm")
	ErrUnsupportedKeyType   = errors.New("unsupported key type")
	ErrBadParameter         = errors.New("bad parameter")
	ErrInvalidInput         = errors.New("invalid input")
	ErrInvalidCiphertext    = errors.New("invalid ciphertext")
	ErrPrivateKeyNotAllowed = errors.New("private key material is not accepted")
	ErrSecretNotFound       = errors.New("secret not found")
)

// InnerError is the optional innererror object of an Cloud error response.
type InnerError struct {
	Code      string `json:"code,omitempty"`
	RequestID string `json:"requestId,omitempty"`
}

// Error is an Cloud Key Vault compatible error. Status is transport metadata
// and is never serialized.
type Error struct {
	Status     int         `json:"-"`
	Code       string      `json:"code"`
	Message    string      `json:"message"`
	InnerError *InnerError `json:"innererror,omitempty"`
	RequestID  string      `json:"requestId,omitempty"`
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Code == "" {
		return e.Message
	}
	return e.Code + ": " + e.Message
}

// WithRequestID returns a copy of the error carrying requestID.
func (e *Error) WithRequestID(requestID string) *Error {
	if e == nil {
		return nil
	}
	c := *e
	c.RequestID = requestID
	return &c
}

// ErrorResponse is the Cloud wire envelope for data-plane failures.
type ErrorResponse struct {
	Error Error `json:"error"`
}

// NewError builds a sanitized Cloud error. When status is zero it is derived
// from the error code.
func NewError(status int, code, message string) *Error {
	if status == 0 {
		status = statusForCode(code)
	}
	if message == "" {
		message = defaultMessage(code)
	}
	return &Error{
		Status:     status,
		Code:       code,
		Message:    message,
		InnerError: &InnerError{Code: code},
	}
}

func statusForCode(code string) int {
	switch code {
	case ErrorCodeSecretNotFound, ErrorCodeKeyNotFound, ErrorCodeCertificateNotFound, ErrorCodeNotFound:
		return http.StatusNotFound
	case ErrorCodeForbidden:
		return http.StatusForbidden
	case ErrorCodeBadParameter:
		return http.StatusBadRequest
	case ErrorCodeConflict:
		return http.StatusConflict
	case ErrorCodeMethodNotAllowed:
		return http.StatusMethodNotAllowed
	default:
		return http.StatusInternalServerError
	}
}

func defaultMessage(code string) string {
	switch code {
	case ErrorCodeSecretNotFound:
		return "the requested secret was not found"
	case ErrorCodeKeyNotFound:
		return "the requested key was not found"
	case ErrorCodeCertificateNotFound:
		return "the requested certificate was not found"
	case ErrorCodeForbidden:
		return "the request is forbidden"
	case ErrorCodeBadParameter:
		return "the request parameters are invalid"
	case ErrorCodeConflict:
		return "the resource is in conflict"
	case ErrorCodeNotFound:
		return "the requested resource was not found"
	case ErrorCodeMethodNotAllowed:
		return "the method is not allowed"
	default:
		return "an internal error occurred"
	}
}

// WriteError writes the Cloud error envelope
// {"error":{"code","message","innererror","requestId"}} and the
// x-ms-request-id header. It mirrors the cloudcompat wire format so handlers
// can later swap to that package without changing the JSON contract.
func WriteError(w http.ResponseWriter, status int, code, message, requestID string) {
	if status == 0 {
		status = statusForCode(code)
	}
	if message == "" {
		message = defaultMessage(code)
	}
	if requestID == "" {
		requestID = randomRequestID()
	}
	w.Header().Set("x-ms-request-id", requestID)
	if w.Header().Get("x-ms-version") == "" {
		w.Header().Set("x-ms-version", DefaultAPIVersion)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if code != "" {
		w.Header().Set("x-ms-error-code", code)
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ErrorResponse{Error: Error{
		Code:       code,
		Message:    message,
		InnerError: &InnerError{Code: code, RequestID: requestID},
		RequestID:  requestID,
	}})
}

// ParseAPIVersion validates and returns the api-version query parameter.
// Missing, malformed, and non-7.x versions are rejected with BadParameter.
func ParseAPIVersion(values url.Values) (string, error) {
	raw := strings.TrimSpace(values.Get("api-version"))
	if raw == "" {
		return "", NewError(http.StatusBadRequest, ErrorCodeBadParameter, "api-version is required")
	}
	if !strings.HasPrefix(raw, "7.") {
		return "", NewError(http.StatusBadRequest, ErrorCodeBadParameter, "unsupported api-version")
	}
	suffix := raw[2:]
	if suffix == "" || len(suffix) > 2 {
		return "", NewError(http.StatusBadRequest, ErrorCodeBadParameter, "unsupported api-version")
	}
	for _, r := range suffix {
		if r < '0' || r > '9' {
			return "", NewError(http.StatusBadRequest, ErrorCodeBadParameter, "unsupported api-version")
		}
	}
	return raw, nil
}

// ---------------------------------------------------------------------------
// Secrets

// SecretAttributes are the Cloud Key Vault attributes of a secret version.
type SecretAttributes struct {
	Enabled       bool   `json:"enabled"`
	Created       int64  `json:"created,omitempty"`
	Updated       int64  `json:"updated,omitempty"`
	Nbf           *int64 `json:"nbf,omitempty"`
	Exp           *int64 `json:"exp,omitempty"`
	RecoveryLevel string `json:"recoveryLevel,omitempty"`
}

// SecretBundle is returned by PUT/GET/PATCH/DELETE secret operations.
type SecretBundle struct {
	Value              string            `json:"value,omitempty"`
	ID                 string            `json:"id"`
	Name               string            `json:"name,omitempty"`
	ContentType        string            `json:"contentType,omitempty"`
	Attributes         SecretAttributes  `json:"attributes"`
	Tags               map[string]string `json:"tags,omitempty"`
	RecoveryID         string            `json:"recoveryId,omitempty"`
	DeletedDate        int64             `json:"deletedDate,omitempty"`
	ScheduledPurgeDate int64             `json:"scheduledPurgeDate,omitempty"`
}

// SecretItem is a secret version metadata entry used by list operations. It
// intentionally has no value field.
type SecretItem struct {
	ID          string            `json:"id"`
	Name        string            `json:"name,omitempty"`
	ContentType string            `json:"contentType,omitempty"`
	Attributes  SecretAttributes  `json:"attributes"`
	Tags        map[string]string `json:"tags,omitempty"`
	Managed     bool              `json:"managed,omitempty"`
}

// SecretListResult is the Cloud list envelope for secrets and versions.
type SecretListResult struct {
	Value    []SecretItem `json:"value"`
	NextLink string       `json:"nextLink,omitempty"`
}

// SecretUpdateAttributes holds mutable secret attributes for PUT and PATCH.
// Nil fields are left unchanged; nbf/exp set to 0 clears the bound.
type SecretUpdateAttributes struct {
	Enabled *bool  `json:"enabled,omitempty"`
	Nbf     *int64 `json:"nbf,omitempty"`
	Exp     *int64 `json:"exp,omitempty"`
}

// SecretSetParameters is the PUT /secrets/{name} request body.
type SecretSetParameters struct {
	Value       *string                 `json:"value"`
	ContentType string                  `json:"contentType,omitempty"`
	Attributes  *SecretUpdateAttributes `json:"attributes,omitempty"`
	Tags        map[string]string       `json:"tags,omitempty"`
}

// SecretUpdateParameters is the PATCH secret request body.
type SecretUpdateParameters struct {
	ContentType *string                 `json:"contentType,omitempty"`
	Attributes  *SecretUpdateAttributes `json:"attributes,omitempty"`
	Tags        *map[string]string      `json:"tags,omitempty"`
	IfMatch     string                  `json:"-"`
}

type secretRecord struct {
	name        string
	version     string
	contentType string
	tags        map[string]string
	enabled     bool
	created     int64
	updated     int64
	nbf         *int64
	exp         *int64
}

func cloneTags(tags map[string]string) map[string]string {
	if tags == nil {
		return nil
	}
	out := make(map[string]string, len(tags))
	for k, v := range tags {
		out[k] = v
	}
	return out
}

func clonePtr[T any](v *T) *T {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

func cloneStringSlice(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func validateName(name string) *Error {
	if name == "" || len(name) > 127 {
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "name is invalid")
	}
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			continue
		}
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "name is invalid")
	}
	return nil
}

func validateWindow(nbf, exp *int64) *Error {
	if nbf != nil && *nbf < 0 {
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "nbf must not be negative")
	}
	if exp != nil && *exp < 0 {
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "exp must not be negative")
	}
	if nbf != nil && exp != nil && *exp <= *nbf {
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "exp must be greater than nbf")
	}
	return nil
}

func applyAttributes(enabled *bool, nbf, exp **int64, in *SecretUpdateAttributes) *Error {
	if in == nil {
		return nil
	}
	if in.Enabled != nil {
		*enabled = *in.Enabled
	}
	if in.Nbf != nil {
		if *in.Nbf < 0 {
			return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "nbf must not be negative")
		}
		if *in.Nbf == 0 {
			*nbf = nil
		} else {
			v := *in.Nbf
			*nbf = &v
		}
	}
	if in.Exp != nil {
		if *in.Exp < 0 {
			return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "exp must not be negative")
		}
		if *in.Exp == 0 {
			*exp = nil
		} else {
			v := *in.Exp
			*exp = &v
		}
	}
	return validateWindow(*nbf, *exp)
}

func normalizeVaultURL(vaultURL string) string {
	base := strings.TrimRight(strings.TrimSpace(vaultURL), "/")
	if base == "" {
		return "https://localhost"
	}
	return base
}

func (r *secretRecord) id(vaultURL string) string {
	return vaultURL + "/secrets/" + url.PathEscape(r.name) + "/" + r.version
}

func (r *secretRecord) attributes() SecretAttributes {
	return SecretAttributes{
		Enabled:       r.enabled,
		Created:       r.created,
		Updated:       r.updated,
		Nbf:           clonePtr(r.nbf),
		Exp:           clonePtr(r.exp),
		RecoveryLevel: "Purgeable",
	}
}

func (r *secretRecord) bundle(vaultURL string, includeValue bool, value string) *SecretBundle {
	b := &SecretBundle{
		ID:          r.id(vaultURL),
		ContentType: r.contentType,
		Attributes:  r.attributes(),
		Tags:        cloneTags(r.tags),
	}
	if includeValue {
		b.Value = value
	}
	return b
}

func (r *secretRecord) item(vaultURL string) SecretItem {
	return SecretItem{
		ID:          r.id(vaultURL),
		Name:        r.name,
		ContentType: r.contentType,
		Attributes:  r.attributes(),
		Tags:        cloneTags(r.tags),
	}
}

// ---------------------------------------------------------------------------
// Keys

// KeyPublicMaterial is optional public JWK material returned by a KeyBackend.
// It never carries private or symmetric key bytes.
type KeyPublicMaterial struct {
	N   string
	E   string
	Crv string
	X   string
	Y   string
}

// KeyData is the Cloud JWK object embedded in a KeyBundle. It has no field for
// private or symmetric key material.
type KeyData struct {
	Kid    string   `json:"kid"`
	Kty    string   `json:"kty"`
	KeyOps []string `json:"key_ops,omitempty"`
	N      string   `json:"n,omitempty"`
	E      string   `json:"e,omitempty"`
	Crv    string   `json:"crv,omitempty"`
	X      string   `json:"x,omitempty"`
	Y      string   `json:"y,omitempty"`
}

// KeyAttributes are the Cloud Key Vault attributes of a key version.
type KeyAttributes struct {
	Enabled       bool   `json:"enabled"`
	Created       int64  `json:"created,omitempty"`
	Updated       int64  `json:"updated,omitempty"`
	Nbf           *int64 `json:"nbf,omitempty"`
	Exp           *int64 `json:"exp,omitempty"`
	RecoveryLevel string `json:"recoveryLevel,omitempty"`
	Exportable    bool   `json:"exportable,omitempty"`
}

// KeyBundle is returned by key CRUD operations.
type KeyBundle struct {
	Key                KeyData           `json:"key"`
	Name               string            `json:"name,omitempty"`
	Attributes         KeyAttributes     `json:"attributes"`
	Tags               map[string]string `json:"tags,omitempty"`
	Managed            bool              `json:"managed,omitempty"`
	RecoveryID         string            `json:"recoveryId,omitempty"`
	DeletedDate        int64             `json:"deletedDate,omitempty"`
	ScheduledPurgeDate int64             `json:"scheduledPurgeDate,omitempty"`
}

// KeyItem is a key version metadata entry used by list operations.
type KeyItem struct {
	Kid        string            `json:"kid"`
	Name       string            `json:"name,omitempty"`
	Attributes KeyAttributes     `json:"attributes"`
	Tags       map[string]string `json:"tags,omitempty"`
	Managed    bool              `json:"managed,omitempty"`
}

// KeyListResult is the Cloud list envelope for keys and versions.
type KeyListResult struct {
	Value    []KeyItem `json:"value"`
	NextLink string    `json:"nextLink,omitempty"`
}

// KeyUpdateAttributes holds mutable key attributes.
type KeyUpdateAttributes struct {
	Enabled    *bool  `json:"enabled,omitempty"`
	Nbf        *int64 `json:"nbf,omitempty"`
	Exp        *int64 `json:"exp,omitempty"`
	Exportable *bool  `json:"exportable,omitempty"`
}

// KeyCreateParameters is the PUT /keys/{name} request body. Both a root-level
// object and an object wrapped in {"key": {...}} are accepted by the handler.
type KeyCreateParameters struct {
	Kty        string               `json:"kty"`
	KeySize    int                  `json:"key_size,omitempty"`
	KeyOps     []string             `json:"key_ops,omitempty"`
	Crv        string               `json:"crv,omitempty"`
	Curve      string               `json:"curve,omitempty"`
	Attributes *KeyUpdateAttributes `json:"attributes,omitempty"`
	Tags       map[string]string    `json:"tags,omitempty"`
}

// KeyUpdateParameters is the PATCH key request body.
type KeyUpdateParameters struct {
	Attributes *KeyUpdateAttributes `json:"attributes,omitempty"`
	Tags       *map[string]string   `json:"tags,omitempty"`
	KeyOps     *[]string            `json:"key_ops,omitempty"`
	IfMatch    string               `json:"-"`
}

// KeyOperationParameters is the body of encrypt/decrypt/sign/verify/wrapkey/
// unwrapkey operations. Values are base64url encoded.
type KeyOperationParameters struct {
	Alg    string `json:"alg"`
	Value  string `json:"value,omitempty"`
	Digest string `json:"digest,omitempty"`
}

// KeyOperationResult is returned by encrypt/decrypt/wrapkey/unwrapkey/sign.
type KeyOperationResult struct {
	Kid   string `json:"kid"`
	Value string `json:"value"`
}

// KeyVerifyResult is returned by verify; Cloud uses a JSON boolean value.
type KeyVerifyResult struct {
	Value bool `json:"value"`
}

// KeyRef identifies a key version for a KeyBackend. It never contains key
// material.
type KeyRef struct {
	VaultURL string
	Name     string
	Version  string
	KID      string
}

// KeyCreateRequest asks a KeyBackend to generate key material for one version.
type KeyCreateRequest struct {
	Ref     KeyRef
	Kty     string
	KeySize int
	Curve   string
	KeyOps  []string
}

// KeyBackend delegates key creation and cryptographic operations (for example
// to the MiniCloud Transit service). Implementations must not log or include
// key material, plaintext, ciphertext or signatures in returned errors.
type KeyBackend interface {
	CreateKey(ctx context.Context, req KeyCreateRequest) (KeyPublicMaterial, error)
	Encrypt(ctx context.Context, key KeyRef, alg string, plaintext []byte) ([]byte, error)
	Decrypt(ctx context.Context, key KeyRef, alg string, ciphertext []byte) ([]byte, error)
	Sign(ctx context.Context, key KeyRef, alg string, digest []byte) ([]byte, error)
	Verify(ctx context.Context, key KeyRef, alg string, digest, signature []byte) (bool, error)
	WrapKey(ctx context.Context, key KeyRef, alg string, keyMaterial []byte) ([]byte, error)
	UnwrapKey(ctx context.Context, key KeyRef, alg string, wrapped []byte) ([]byte, error)
}

// DefaultKeyBackend is a small in-memory AES-GCM backend for oct keys. It
// supports A128GCM, A192GCM and A256GCM for encrypt/decrypt/wrapKey/unwrapKey.
// All other algorithms and key types return sanitized unsupported errors.
type DefaultKeyBackend struct {
	mu   sync.RWMutex
	keys map[string][]byte
}

// NewDefaultKeyBackend returns an empty default key backend.
func NewDefaultKeyBackend() *DefaultKeyBackend {
	return &DefaultKeyBackend{keys: make(map[string][]byte)}
}

func keyStorageID(ref KeyRef) string {
	if ref.KID != "" {
		return ref.KID
	}
	return ref.VaultURL + "|" + ref.Name + "|" + ref.Version
}

func (b *DefaultKeyBackend) CreateKey(_ context.Context, req KeyCreateRequest) (KeyPublicMaterial, error) {
	if !strings.EqualFold(req.Kty, "oct") {
		return KeyPublicMaterial{}, ErrUnsupportedKeyType
	}
	size := req.KeySize
	if size == 0 {
		size = 256
	}
	if size != 128 && size != 192 && size != 256 {
		return KeyPublicMaterial{}, ErrBadParameter
	}
	material := make([]byte, size/8)
	if _, err := rand.Read(material); err != nil {
		return KeyPublicMaterial{}, errors.New("key generation failed")
	}
	b.mu.Lock()
	if b.keys == nil {
		b.keys = make(map[string][]byte)
	}
	b.keys[keyStorageID(req.Ref)] = material
	b.mu.Unlock()
	// Symmetric material is intentionally not returned in public JWK fields.
	return KeyPublicMaterial{}, nil
}

func gcmKeyBytes(alg string) (int, bool) {
	switch strings.ToUpper(alg) {
	case "A128GCM":
		return 16, true
	case "A192GCM":
		return 24, true
	case "A256GCM":
		return 32, true
	default:
		return 0, false
	}
}

func (b *DefaultKeyBackend) keyMaterial(ref KeyRef) ([]byte, error) {
	if b == nil {
		return nil, errors.New("key backend unavailable")
	}
	b.mu.RLock()
	material, ok := b.keys[keyStorageID(ref)]
	if ok {
		material = append([]byte(nil), material...)
	}
	b.mu.RUnlock()
	if !ok || len(material) == 0 {
		return nil, errors.New("key material not found")
	}
	return material, nil
}

func (b *DefaultKeyBackend) gcmEncrypt(ref KeyRef, alg string, plaintext []byte) ([]byte, error) {
	material, err := b.keyMaterial(ref)
	if err != nil {
		return nil, err
	}
	return sealAESGCM(material, alg, plaintext)
}

func (b *DefaultKeyBackend) gcmDecrypt(ref KeyRef, alg string, ciphertext []byte) ([]byte, error) {
	material, err := b.keyMaterial(ref)
	if err != nil {
		return nil, err
	}
	return openAESGCM(material, alg, ciphertext)
}

// sealAESGCM encrypts plaintext with AES-GCM using the supplied symmetric key
// material, prepending the nonce to the ciphertext. It is shared by the default
// in-memory backend and the repository-backed backend.
func sealAESGCM(material []byte, alg string, plaintext []byte) ([]byte, error) {
	expected, ok := gcmKeyBytes(alg)
	if !ok {
		return nil, ErrUnsupportedAlgorithm
	}
	if len(material) != expected {
		return nil, ErrBadParameter
	}
	block, err := aes.NewCipher(material)
	if err != nil {
		return nil, errors.New("cipher unavailable")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("cipher unavailable")
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, errors.New("encryption failed")
	}
	sealed := gcm.Seal(nil, nonce, plaintext, nil)
	out := make([]byte, 0, len(nonce)+len(sealed))
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

// openAESGCM decrypts ciphertext produced by sealAESGCM.
func openAESGCM(material []byte, alg string, ciphertext []byte) ([]byte, error) {
	expected, ok := gcmKeyBytes(alg)
	if !ok {
		return nil, ErrUnsupportedAlgorithm
	}
	if len(material) != expected {
		return nil, ErrBadParameter
	}
	block, err := aes.NewCipher(material)
	if err != nil {
		return nil, errors.New("cipher unavailable")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("cipher unavailable")
	}
	if len(ciphertext) < gcm.NonceSize()+gcm.Overhead() {
		return nil, ErrInvalidCiphertext
	}
	nonce := ciphertext[:gcm.NonceSize()]
	payload := ciphertext[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, payload, nil)
	if err != nil {
		return nil, ErrInvalidCiphertext
	}
	return plaintext, nil
}

func (b *DefaultKeyBackend) Encrypt(_ context.Context, ref KeyRef, alg string, plaintext []byte) ([]byte, error) {
	return b.gcmEncrypt(ref, alg, plaintext)
}

func (b *DefaultKeyBackend) Decrypt(_ context.Context, ref KeyRef, alg string, ciphertext []byte) ([]byte, error) {
	return b.gcmDecrypt(ref, alg, ciphertext)
}

func (b *DefaultKeyBackend) Sign(_ context.Context, _ KeyRef, _ string, _ []byte) ([]byte, error) {
	return nil, ErrUnsupportedAlgorithm
}

func (b *DefaultKeyBackend) Verify(_ context.Context, _ KeyRef, _ string, _, _ []byte) (bool, error) {
	return false, ErrUnsupportedAlgorithm
}

func (b *DefaultKeyBackend) WrapKey(_ context.Context, ref KeyRef, alg string, keyMaterial []byte) ([]byte, error) {
	return b.gcmEncrypt(ref, alg, keyMaterial)
}

func (b *DefaultKeyBackend) UnwrapKey(_ context.Context, ref KeyRef, alg string, wrapped []byte) ([]byte, error) {
	return b.gcmDecrypt(ref, alg, wrapped)
}

type keyRecord struct {
	name       string
	version    string
	kid        string
	kty        string
	crv        string
	keySize    int
	ops        []string
	public     KeyPublicMaterial
	enabled    bool
	exportable bool
	created    int64
	updated    int64
	nbf        *int64
	exp        *int64
	tags       map[string]string
}

func (r *keyRecord) ref(vaultURL string) KeyRef {
	return KeyRef{VaultURL: vaultURL, Name: r.name, Version: r.version, KID: r.kid}
}

func (r *keyRecord) attributes() KeyAttributes {
	return KeyAttributes{
		Enabled:       r.enabled,
		Created:       r.created,
		Updated:       r.updated,
		Nbf:           clonePtr(r.nbf),
		Exp:           clonePtr(r.exp),
		RecoveryLevel: "Purgeable",
		Exportable:    r.exportable,
	}
}

func (r *keyRecord) data() KeyData {
	crv := r.public.Crv
	if crv == "" {
		crv = r.crv
	}
	return KeyData{
		Kid:    r.kid,
		Kty:    r.kty,
		KeyOps: cloneStringSlice(r.ops),
		N:      r.public.N,
		E:      r.public.E,
		Crv:    crv,
		X:      r.public.X,
		Y:      r.public.Y,
	}
}

func (r *keyRecord) bundle() *KeyBundle {
	return &KeyBundle{
		Key:        r.data(),
		Name:       r.name,
		Attributes: r.attributes(),
		Tags:       cloneTags(r.tags),
	}
}

func (r *keyRecord) item() KeyItem {
	return KeyItem{
		Kid:        r.kid,
		Name:       r.name,
		Attributes: r.attributes(),
		Tags:       cloneTags(r.tags),
	}
}

// ---------------------------------------------------------------------------
// Certificates

// CertificateAttributes are the Cloud Key Vault attributes of a certificate
// version.
type CertificateAttributes struct {
	Enabled       bool   `json:"enabled"`
	Created       int64  `json:"created,omitempty"`
	Updated       int64  `json:"updated,omitempty"`
	Nbf           *int64 `json:"nbf,omitempty"`
	Exp           *int64 `json:"exp,omitempty"`
	RecoveryLevel string `json:"recoveryLevel,omitempty"`
}

// CertificateUpdateAttributes holds mutable certificate attributes. It shares
// the secret attribute shape.
type CertificateUpdateAttributes = SecretUpdateAttributes

// CertificateKeyProperties describes requested certificate key properties.
type CertificateKeyProperties struct {
	Kty        string `json:"kty,omitempty"`
	KeySize    int    `json:"key_size,omitempty"`
	ReuseKey   bool   `json:"reuse_key,omitempty"`
	Exportable bool   `json:"exportable,omitempty"`
	Crv        string `json:"crv,omitempty"`
}

// CertificateSecretProperties describes the certificate bundle content type.
type CertificateSecretProperties struct {
	ContentType string `json:"content_type,omitempty"`
}

// SubjectAlternativeNames maps Cloud certificate SAN fields.
type SubjectAlternativeNames struct {
	DNSNames    []string `json:"dns_names,omitempty"`
	Emails      []string `json:"emails,omitempty"`
	UPNs        []string `json:"upns,omitempty"`
	IPAddresses []string `json:"ip_addresses,omitempty"`
}

// X509CertificateProperties describes the requested X.509 certificate.
type X509CertificateProperties struct {
	Subject                 string                   `json:"subject,omitempty"`
	DNSNames                []string                 `json:"dns_names,omitempty"`
	KeyUsage                []string                 `json:"key_usage,omitempty"`
	ValidityInMonths        int                      `json:"validity_in_months,omitempty"`
	Ekus                    []string                 `json:"ekus,omitempty"`
	SubjectAlternativeNames *SubjectAlternativeNames `json:"sans,omitempty"`
}

// IssuerParameters describes the certificate issuer.
type IssuerParameters struct {
	Name            string `json:"name,omitempty"`
	CertificateType string `json:"cert_type,omitempty"`
}

// CertificatePolicy is the Cloud certificate policy object.
type CertificatePolicy struct {
	ID               string                       `json:"id,omitempty"`
	KeyProperties    *CertificateKeyProperties    `json:"key_props,omitempty"`
	SecretProperties *CertificateSecretProperties `json:"secret_props,omitempty"`
	X509Properties   *X509CertificateProperties   `json:"x509_props,omitempty"`
	IssuerParameters *IssuerParameters            `json:"issuer,omitempty"`
	Attributes       *CertificateAttributes       `json:"attributes,omitempty"`
}

// CertificateBundle is returned by certificate CRUD operations. It only ever
// contains the public certificate (`cer`), never a private key or exportable
// secret.
type CertificateBundle struct {
	ID                 string                `json:"id"`
	Name               string                `json:"name,omitempty"`
	Kid                string                `json:"kid,omitempty"`
	Sid                string                `json:"sid,omitempty"`
	Cer                string                `json:"cer,omitempty"`
	ContentType        string                `json:"contentType,omitempty"`
	Attributes         CertificateAttributes `json:"attributes"`
	Tags               map[string]string     `json:"tags,omitempty"`
	Policy             *CertificatePolicy    `json:"policy,omitempty"`
	RecoveryID         string                `json:"recoveryId,omitempty"`
	DeletedDate        int64                 `json:"deletedDate,omitempty"`
	ScheduledPurgeDate int64                 `json:"scheduledPurgeDate,omitempty"`
}

// CertificateItem is a certificate version metadata entry used by list
// operations. It has no certificate or private key material fields.
type CertificateItem struct {
	ID         string                `json:"id"`
	Name       string                `json:"name,omitempty"`
	Attributes CertificateAttributes `json:"attributes"`
	Tags       map[string]string     `json:"tags,omitempty"`
	Managed    bool                  `json:"managed,omitempty"`
}

// CertificateListResult is the Cloud list envelope for certificates.
type CertificateListResult struct {
	Value    []CertificateItem `json:"value"`
	NextLink string            `json:"nextLink,omitempty"`
}

// CertificateCreateParameters is the PUT /certificates/{name} request body.
// Supplying a base64 `value` imports a public certificate; otherwise `policy`
// requests issuance through the CertificateBackend.
type CertificateCreateParameters struct {
	Policy      *CertificatePolicy           `json:"policy,omitempty"`
	Value       string                       `json:"value,omitempty"`
	Password    string                       `json:"pwd,omitempty"`
	ContentType string                       `json:"contentType,omitempty"`
	Attributes  *CertificateUpdateAttributes `json:"attributes,omitempty"`
	Tags        map[string]string            `json:"tags,omitempty"`
}

// CertificateUpdateParameters is the PATCH certificate request body.
type CertificateUpdateParameters struct {
	Attributes *CertificateUpdateAttributes `json:"attributes,omitempty"`
	Tags       *map[string]string           `json:"tags,omitempty"`
	IfMatch    string                       `json:"-"`
}

// CertificateIssueRequest asks a CertificateBackend to issue a certificate.
// The backend returns only public certificate material.
type CertificateIssueRequest struct {
	Name     string
	Policy   CertificatePolicy
	VaultURL string
}

// CertificateImportRequest asks a CertificateBackend to import a certificate.
// Backends must return only public certificate material and reject private key
// export.
type CertificateImportRequest struct {
	Name        string
	Data        []byte
	Password    string
	ContentType string
	Policy      *CertificatePolicy
	VaultURL    string
}

// CertificateMaterial is the public result of certificate issuance or import.
// It deliberately has no private key field.
type CertificateMaterial struct {
	CertificateDER []byte
	KeyID          string
	SecretID       string
	NotBefore      time.Time
	NotAfter       time.Time
	Subject        string
	SerialNumber   string
}

// CertificateBackend delegates certificate issuance and import (for example
// to the MiniCloud PKI). It must never return a private key.
type CertificateBackend interface {
	IssueCertificate(ctx context.Context, req CertificateIssueRequest) (CertificateMaterial, error)
	ImportCertificate(ctx context.Context, req CertificateImportRequest) (CertificateMaterial, error)
}

// DefaultCertificateBackend issues short-lived self-signed public certificates
// and imports public PEM/DER certificates. Generated private keys are discarded
// and never stored or returned.
type DefaultCertificateBackend struct {
	Now func() time.Time
}

// NewDefaultCertificateBackend returns a default certificate backend.
func NewDefaultCertificateBackend() *DefaultCertificateBackend {
	return &DefaultCertificateBackend{Now: time.Now}
}

func (b *DefaultCertificateBackend) now() time.Time {
	if b != nil && b.Now != nil {
		return b.Now().UTC()
	}
	return time.Now().UTC()
}

func (b *DefaultCertificateBackend) IssueCertificate(_ context.Context, req CertificateIssueRequest) (CertificateMaterial, error) {
	now := b.now()
	subject := ""
	dnsNames := []string{}
	validityMonths := 0
	if req.Policy.X509Properties != nil {
		subject = strings.TrimSpace(req.Policy.X509Properties.Subject)
		dnsNames = append(dnsNames, req.Policy.X509Properties.DNSNames...)
		if req.Policy.X509Properties.SubjectAlternativeNames != nil {
			dnsNames = append(dnsNames, req.Policy.X509Properties.SubjectAlternativeNames.DNSNames...)
		}
		validityMonths = req.Policy.X509Properties.ValidityInMonths
	}
	cn := subject
	if strings.HasPrefix(strings.ToUpper(cn), "CN=") {
		cn = cn[3:]
	}
	if cn == "" {
		cn = req.Name
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return CertificateMaterial{}, errors.New("certificate issuance failed")
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return CertificateMaterial{}, errors.New("certificate issuance failed")
	}
	notBefore := now
	notAfter := now.Add(90 * 24 * time.Hour)
	if validityMonths > 0 {
		notAfter = now.AddDate(0, validityMonths, 0)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: cn},
		DNSNames:              dnsNames,
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return CertificateMaterial{}, errors.New("certificate issuance failed")
	}
	// The generated private key is not retained; only the public certificate
	// leaves this function.
	return CertificateMaterial{
		CertificateDER: der,
		NotBefore:      notBefore,
		NotAfter:       notAfter,
		Subject:        tmpl.Subject.String(),
		SerialNumber:   serial.Text(16),
	}, nil
}

func (b *DefaultCertificateBackend) ImportCertificate(_ context.Context, req CertificateImportRequest) (CertificateMaterial, error) {
	if len(req.Data) == 0 {
		return CertificateMaterial{}, ErrBadParameter
	}
	var parsed *x509.Certificate
	rest := req.Data
	sawBlock := false
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		sawBlock = true
		if strings.Contains(strings.ToUpper(block.Type), "PRIVATE KEY") {
			return CertificateMaterial{}, ErrPrivateKeyNotAllowed
		}
		if strings.EqualFold(block.Type, "CERTIFICATE") && parsed == nil {
			cert, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				return CertificateMaterial{}, ErrBadParameter
			}
			parsed = cert
		}
	}
	if !sawBlock {
		cert, err := x509.ParseCertificate(req.Data)
		if err != nil {
			return CertificateMaterial{}, ErrBadParameter
		}
		parsed = cert
	}
	if parsed == nil {
		return CertificateMaterial{}, ErrBadParameter
	}
	return CertificateMaterial{
		CertificateDER: parsed.Raw,
		NotBefore:      parsed.NotBefore,
		NotAfter:       parsed.NotAfter,
		Subject:        parsed.Subject.String(),
		SerialNumber:   parsed.SerialNumber.Text(16),
	}, nil
}

type certificateRecord struct {
	name        string
	version     string
	cer         []byte
	contentType string
	kid         string
	sid         string
	enabled     bool
	created     int64
	updated     int64
	nbf         *int64
	exp         *int64
	tags        map[string]string
	policy      *CertificatePolicy
}

func (r *certificateRecord) id(vaultURL string) string {
	return vaultURL + "/certificates/" + url.PathEscape(r.name) + "/" + r.version
}

func (r *certificateRecord) attributes() CertificateAttributes {
	return CertificateAttributes{
		Enabled:       r.enabled,
		Created:       r.created,
		Updated:       r.updated,
		Nbf:           clonePtr(r.nbf),
		Exp:           clonePtr(r.exp),
		RecoveryLevel: "Purgeable",
	}
}

func (r *certificateRecord) bundle(vaultURL string, includeCer bool) *CertificateBundle {
	b := &CertificateBundle{
		ID:          r.id(vaultURL),
		Name:        r.name,
		Kid:         r.kid,
		Sid:         r.sid,
		ContentType: r.contentType,
		Attributes:  r.attributes(),
		Tags:        cloneTags(r.tags),
		Policy:      cloneCertificatePolicy(r.policy),
	}
	if includeCer {
		b.Cer = base64.StdEncoding.EncodeToString(r.cer)
	}
	return b
}

func (r *certificateRecord) item(vaultURL string) CertificateItem {
	return CertificateItem{
		ID:         r.id(vaultURL),
		Name:       r.name,
		Attributes: r.attributes(),
		Tags:       cloneTags(r.tags),
	}
}

func cloneCertificatePolicy(p *CertificatePolicy) *CertificatePolicy {
	if p == nil {
		return nil
	}
	c := *p
	if p.KeyProperties != nil {
		v := *p.KeyProperties
		c.KeyProperties = &v
	}
	if p.SecretProperties != nil {
		v := *p.SecretProperties
		c.SecretProperties = &v
	}
	if p.X509Properties != nil {
		v := *p.X509Properties
		v.DNSNames = cloneStringSlice(v.DNSNames)
		v.KeyUsage = cloneStringSlice(v.KeyUsage)
		v.Ekus = cloneStringSlice(v.Ekus)
		if v.SubjectAlternativeNames != nil {
			sans := *v.SubjectAlternativeNames
			sans.DNSNames = cloneStringSlice(sans.DNSNames)
			sans.Emails = cloneStringSlice(sans.Emails)
			sans.UPNs = cloneStringSlice(sans.UPNs)
			sans.IPAddresses = cloneStringSlice(sans.IPAddresses)
			v.SubjectAlternativeNames = &sans
		}
		c.X509Properties = &v
	}
	if p.IssuerParameters != nil {
		v := *p.IssuerParameters
		c.IssuerParameters = &v
	}
	if p.Attributes != nil {
		v := *p.Attributes
		v.Nbf = clonePtr(v.Nbf)
		v.Exp = clonePtr(v.Exp)
		c.Attributes = &v
	}
	return &c
}

// ---------------------------------------------------------------------------
// Service

// SecretRef identifies a secret version for a SecretBackend.
type SecretRef struct {
	VaultURL string
	Name     string
	Version  string
}

// SecretBackend optionally persists secret values (for example to the
// MiniCloud Vault service). Implementations must not log or include secret
// values in returned errors.
type SecretBackend interface {
	PutSecret(ctx context.Context, ref SecretRef, value string) error
	GetSecret(ctx context.Context, ref SecretRef) (string, error)
	DeleteSecret(ctx context.Context, ref SecretRef) error
}

// DefaultSecretBackend is the in-memory default SecretBackend.
type DefaultSecretBackend struct {
	mu     sync.RWMutex
	values map[string]string
}

// NewDefaultSecretBackend returns an empty in-memory secret backend.
func NewDefaultSecretBackend() *DefaultSecretBackend {
	return &DefaultSecretBackend{values: make(map[string]string)}
}

func secretStorageID(ref SecretRef) string {
	return ref.VaultURL + "|" + ref.Name + "|" + ref.Version
}

func (b *DefaultSecretBackend) PutSecret(_ context.Context, ref SecretRef, value string) error {
	b.mu.Lock()
	if b.values == nil {
		b.values = make(map[string]string)
	}
	b.values[secretStorageID(ref)] = value
	b.mu.Unlock()
	return nil
}

func (b *DefaultSecretBackend) GetSecret(_ context.Context, ref SecretRef) (string, error) {
	b.mu.RLock()
	value, ok := b.values[secretStorageID(ref)]
	b.mu.RUnlock()
	if !ok {
		return "", ErrSecretNotFound
	}
	return value, nil
}

func (b *DefaultSecretBackend) DeleteSecret(_ context.Context, ref SecretRef) error {
	b.mu.Lock()
	delete(b.values, secretStorageID(ref))
	b.mu.Unlock()
	return nil
}

// Config configures a Key Vault data-plane Service. Zero values are usable:
// an in-memory secret store, default AES-GCM key backend, default certificate
// backend, system clock and DefaultPageSize are used.
type Config struct {
	BaseURL            string
	Now                func() time.Time
	PageSize           int
	SecretBackend      SecretBackend
	KeyBackend         KeyBackend
	CertificateBackend CertificateBackend
	NewVersion         func() string
	NewRequestID       func() string

	// SecretStore, when set, is the canonical repository backing secret
	// operations. TenantUID/VaultUID/VaultName bind the service to a specific
	// vault so secret metadata and values persist through the repository instead
	// of the in-memory maps and SecretBackend.
	SecretStore VaultStore
	TenantUID   string
	VaultUID    string
	VaultName   string
}

// Service is an in-memory Cloud Key Vault compatible data plane. It is safe
// for concurrent HTTP use.
type Service struct {
	cfg Config

	mu          sync.RWMutex
	secrets     map[string]map[string]*secretRecord
	secretOrder map[string][]string
	keys        map[string]map[string]*keyRecord
	keyOrder    map[string][]string
	certs       map[string]map[string]*certificateRecord
	certOrder   map[string][]string
}

// NewService creates a Key Vault data-plane service.
func NewService(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.PageSize <= 0 {
		cfg.PageSize = DefaultPageSize
	}
	if cfg.SecretBackend == nil {
		cfg.SecretBackend = NewDefaultSecretBackend()
	}
	if cfg.KeyBackend == nil {
		cfg.KeyBackend = NewDefaultKeyBackend()
	}
	if cfg.CertificateBackend == nil {
		cfg.CertificateBackend = &DefaultCertificateBackend{Now: cfg.Now}
	}
	if cfg.NewVersion == nil {
		cfg.NewVersion = randomVersion
	}
	if cfg.NewRequestID == nil {
		cfg.NewRequestID = randomRequestID
	}
	return &Service{
		cfg:         cfg,
		secrets:     make(map[string]map[string]*secretRecord),
		secretOrder: make(map[string][]string),
		keys:        make(map[string]map[string]*keyRecord),
		keyOrder:    make(map[string][]string),
		certs:       make(map[string]map[string]*certificateRecord),
		certOrder:   make(map[string][]string),
	}
}

// New is an alias for NewService.
func New(cfg Config) *Service { return NewService(cfg) }

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failure is unrecoverable for security-sensitive IDs;
		// fall back to a non-secret timestamp-derived value rather than panic.
		return fmt.Sprintf("%0*x", n*2, time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func randomVersion() string   { return randomHex(16) }
func randomRequestID() string { return randomHex(16) }

func (s *Service) now() time.Time {
	return s.cfg.Now().UTC()
}

func (s *Service) nowUnix() int64 {
	return s.now().Unix()
}

func (s *Service) pageSize() int {
	if s.cfg.PageSize <= 0 {
		return DefaultPageSize
	}
	return s.cfg.PageSize
}

func cloneSecretRecord(r *secretRecord) *secretRecord {
	c := *r
	c.tags = cloneTags(r.tags)
	c.nbf = clonePtr(r.nbf)
	c.exp = clonePtr(r.exp)
	return &c
}

func cloneKeyRecord(r *keyRecord) *keyRecord {
	c := *r
	c.ops = cloneStringSlice(r.ops)
	c.tags = cloneTags(r.tags)
	c.nbf = clonePtr(r.nbf)
	c.exp = clonePtr(r.exp)
	return &c
}

func cloneCertificateRecord(r *certificateRecord) *certificateRecord {
	c := *r
	c.cer = append([]byte(nil), r.cer...)
	c.tags = cloneTags(r.tags)
	c.nbf = clonePtr(r.nbf)
	c.exp = clonePtr(r.exp)
	c.policy = cloneCertificatePolicy(r.policy)
	return &c
}

// PutSecret creates a new version of a secret.
func (s *Service) PutSecret(ctx context.Context, vaultURL, name string, params SecretSetParameters) (*SecretBundle, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	if s.cfg.SecretStore != nil {
		return s.cfg.SecretStore.PutSecretVersion(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name, params)
	}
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
	now := s.nowUnix()
	version := s.cfg.NewVersion()
	if err := s.cfg.SecretBackend.PutSecret(ctx, SecretRef{VaultURL: vaultURL, Name: name, Version: version}, value); err != nil {
		return nil, mapSecretBackendError(err)
	}
	rec := &secretRecord{
		name:        name,
		version:     version,
		contentType: params.ContentType,
		tags:        cloneTags(params.Tags),
		enabled:     enabled,
		created:     now,
		updated:     now,
		nbf:         nbf,
		exp:         exp,
	}
	s.mu.Lock()
	versions := s.secrets[name]
	if versions == nil {
		versions = make(map[string]*secretRecord)
		s.secrets[name] = versions
	}
	versions[version] = rec
	s.secretOrder[name] = append(s.secretOrder[name], version)
	s.mu.Unlock()
	return rec.bundle(vaultURL, true, value), nil
}

// SetSecret is an alias for PutSecret.
func (s *Service) SetSecret(ctx context.Context, vaultURL, name string, params SecretSetParameters) (*SecretBundle, error) {
	return s.PutSecret(ctx, vaultURL, name, params)
}

func (s *Service) secretLocked(name, version string) (*secretRecord, *Error) {
	versions := s.secrets[name]
	if len(versions) == 0 {
		return nil, NewError(http.StatusNotFound, ErrorCodeSecretNotFound, "the requested secret was not found")
	}
	if version != "" {
		rec := versions[version]
		if rec == nil {
			return nil, NewError(http.StatusNotFound, ErrorCodeSecretNotFound, "the requested secret version was not found")
		}
		return rec, nil
	}
	order := s.secretOrder[name]
	if len(order) == 0 {
		return nil, NewError(http.StatusNotFound, ErrorCodeSecretNotFound, "the requested secret was not found")
	}
	rec := versions[order[len(order)-1]]
	if rec == nil {
		return nil, NewError(http.StatusNotFound, ErrorCodeSecretNotFound, "the requested secret was not found")
	}
	return rec, nil
}

// GetSecret returns a secret version (latest when version is empty).
func (s *Service) GetSecret(ctx context.Context, vaultURL, name, version string) (*SecretBundle, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	if s.cfg.SecretStore != nil {
		return s.cfg.SecretStore.GetSecretVersion(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name, version)
	}
	if err := validateName(name); err != nil {
		return nil, err
	}
	s.mu.RLock()
	rec, verr := s.secretLocked(name, version)
	if verr != nil {
		s.mu.RUnlock()
		return nil, verr
	}
	recCopy := cloneSecretRecord(rec)
	s.mu.RUnlock()
	value, err := s.cfg.SecretBackend.GetSecret(ctx, SecretRef{VaultURL: vaultURL, Name: recCopy.name, Version: recCopy.version})
	if err != nil {
		return nil, mapSecretBackendError(err)
	}
	return recCopy.bundle(vaultURL, true, value), nil
}

func checkIfMatch(ifMatch, current string) *Error {
	if ifMatch == "" || ifMatch == "*" {
		return nil
	}
	if ifMatch != current {
		return NewError(http.StatusConflict, ErrorCodeConflict, "the resource was modified by another request")
	}
	return nil
}

// UpdateSecret updates metadata and attributes of a secret version.
func (s *Service) UpdateSecret(ctx context.Context, vaultURL, name, version string, params SecretUpdateParameters) (*SecretBundle, error) {
	_ = ctx
	vaultURL = normalizeVaultURL(vaultURL)
	if s.cfg.SecretStore != nil {
		return s.cfg.SecretStore.UpdateSecretVersion(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name, version, params)
	}
	if err := validateName(name); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, verr := s.secretLocked(name, version)
	if verr != nil {
		return nil, verr
	}
	if cerr := checkIfMatch(params.IfMatch, rec.version); cerr != nil {
		return nil, cerr
	}
	enabled := rec.enabled
	nbf := clonePtr(rec.nbf)
	exp := clonePtr(rec.exp)
	if err := applyAttributes(&enabled, &nbf, &exp, params.Attributes); err != nil {
		return nil, err
	}
	if params.ContentType != nil {
		rec.contentType = *params.ContentType
	}
	rec.enabled = enabled
	rec.nbf = nbf
	rec.exp = exp
	if params.Tags != nil {
		rec.tags = cloneTags(*params.Tags)
	}
	rec.updated = s.nowUnix()
	return rec.bundle(vaultURL, false, ""), nil
}

// DeleteSecret deletes a secret version, or all versions when version is empty.
func (s *Service) DeleteSecret(ctx context.Context, vaultURL, name, version string) (*SecretBundle, error) {
	return s.deleteSecret(ctx, vaultURL, name, version, "")
}

// DeleteSecretConditional deletes a secret only when ifMatch matches the
// current version.
func (s *Service) DeleteSecretConditional(ctx context.Context, vaultURL, name, version, ifMatch string) (*SecretBundle, error) {
	return s.deleteSecret(ctx, vaultURL, name, version, ifMatch)
}

func (s *Service) deleteSecret(ctx context.Context, vaultURL, name, version, ifMatch string) (*SecretBundle, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	if s.cfg.SecretStore != nil {
		return s.cfg.SecretStore.DeleteSecretVersion(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name, version)
	}
	if err := validateName(name); err != nil {
		return nil, err
	}
	now := s.nowUnix()
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, verr := s.secretLocked(name, version)
	if verr != nil {
		return nil, verr
	}
	if cerr := checkIfMatch(ifMatch, rec.version); cerr != nil {
		return nil, cerr
	}
	if version == "" {
		for _, v := range s.secretOrder[name] {
			if err := s.cfg.SecretBackend.DeleteSecret(ctx, SecretRef{VaultURL: vaultURL, Name: name, Version: v}); err != nil {
				return nil, mapSecretBackendError(err)
			}
		}
		delete(s.secrets, name)
		delete(s.secretOrder, name)
	} else {
		if err := s.cfg.SecretBackend.DeleteSecret(ctx, SecretRef{VaultURL: vaultURL, Name: name, Version: rec.version}); err != nil {
			return nil, mapSecretBackendError(err)
		}
		delete(s.secrets[name], version)
		order := s.secretOrder[name]
		out := order[:0]
		for _, v := range order {
			if v != version {
				out = append(out, v)
			}
		}
		if len(out) == 0 {
			delete(s.secrets, name)
			delete(s.secretOrder, name)
		} else {
			s.secretOrder[name] = out
		}
	}
	out := rec.bundle(vaultURL, false, "")
	out.RecoveryID = vaultURL + "/deletedsecrets/" + url.PathEscape(name) + "/" + rec.version
	out.DeletedDate = now
	out.ScheduledPurgeDate = now
	return out, nil
}

func (s *Service) latestSecretRecordsLocked() []*secretRecord {
	names := make([]string, 0, len(s.secrets))
	for name, versions := range s.secrets {
		order := s.secretOrder[name]
		if len(order) == 0 {
			continue
		}
		if versions[order[len(order)-1]] != nil {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	out := make([]*secretRecord, 0, len(names))
	for _, name := range names {
		order := s.secretOrder[name]
		out = append(out, s.secrets[name][order[len(order)-1]])
	}
	return out
}

// ListSecrets returns the latest version metadata for every secret.
func (s *Service) ListSecrets(ctx context.Context, vaultURL string) ([]SecretItem, error) {
	_ = ctx
	vaultURL = normalizeVaultURL(vaultURL)
	if s.cfg.SecretStore != nil {
		return s.cfg.SecretStore.ListSecrets(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	records := s.latestSecretRecordsLocked()
	items := make([]SecretItem, 0, len(records))
	for _, rec := range records {
		items = append(items, rec.item(vaultURL))
	}
	return items, nil
}

// ListSecretVersions returns metadata for all versions of a secret.
func (s *Service) ListSecretVersions(ctx context.Context, vaultURL, name string) ([]SecretItem, error) {
	_ = ctx
	vaultURL = normalizeVaultURL(vaultURL)
	if s.cfg.SecretStore != nil {
		return s.cfg.SecretStore.ListSecretVersions(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name)
	}
	if err := validateName(name); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.secrets[name]) == 0 {
		return nil, NewError(http.StatusNotFound, ErrorCodeSecretNotFound, "the requested secret was not found")
	}
	order := s.secretOrder[name]
	items := make([]SecretItem, 0, len(order))
	for _, version := range order {
		if rec := s.secrets[name][version]; rec != nil {
			items = append(items, rec.item(vaultURL))
		}
	}
	return items, nil
}

// ---------------------------------------------------------------------------
// Key service methods

func normalizeKeyType(kty string) string {
	switch strings.ToLower(strings.TrimSpace(kty)) {
	case "oct":
		return "oct"
	case "rsa":
		return "RSA"
	case "ec":
		return "EC"
	default:
		return strings.TrimSpace(kty)
	}
}

func defaultKeyOps(kty string) []string {
	switch kty {
	case "oct":
		return []string{"encrypt", "decrypt", "wrapKey", "unwrapKey"}
	case "RSA":
		return []string{"encrypt", "decrypt", "sign", "verify", "wrapKey", "unwrapKey"}
	case "EC":
		return []string{"sign", "verify"}
	default:
		return nil
	}
}

func applyKeyAttributes(enabled, exportable *bool, nbf, exp **int64, in *KeyUpdateAttributes) *Error {
	if in == nil {
		return nil
	}
	if in.Enabled != nil {
		*enabled = *in.Enabled
	}
	if in.Exportable != nil {
		*exportable = *in.Exportable
	}
	return applyAttributes(enabled, nbf, exp, &SecretUpdateAttributes{Enabled: nil, Nbf: in.Nbf, Exp: in.Exp})
}

// CreateKey creates a new key version using the configured KeyBackend.
func (s *Service) CreateKey(ctx context.Context, vaultURL, name string, params KeyCreateParameters) (*KeyBundle, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	if err := validateName(name); err != nil {
		return nil, err
	}
	if s.cfg.SecretStore != nil {
		return s.cfg.SecretStore.PutKeyVersion(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name, params)
	}
	kty := normalizeKeyType(params.Kty)
	if kty == "" {
		return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "kty is required")
	}
	if params.KeySize < 0 {
		return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "key_size is invalid")
	}
	keySize := params.KeySize
	if keySize == 0 {
		switch kty {
		case "oct":
			keySize = 256
		case "RSA":
			keySize = 2048
		case "EC":
			keySize = 256
		}
	}
	curve := strings.TrimSpace(params.Crv)
	if curve == "" {
		curve = strings.TrimSpace(params.Curve)
	}
	if kty == "EC" && curve == "" {
		curve = "P-256"
	}
	ops := cloneStringSlice(params.KeyOps)
	if len(ops) == 0 {
		ops = defaultKeyOps(kty)
	}
	enabled := true
	exportable := false
	var nbf, exp *int64
	if err := applyKeyAttributes(&enabled, &exportable, &nbf, &exp, params.Attributes); err != nil {
		return nil, err
	}
	version := s.cfg.NewVersion()
	kid := vaultURL + "/keys/" + name + "/" + version
	ref := KeyRef{VaultURL: vaultURL, Name: name, Version: version, KID: kid}
	public, err := s.cfg.KeyBackend.CreateKey(ctx, KeyCreateRequest{
		Ref:     ref,
		Kty:     kty,
		KeySize: keySize,
		Curve:   curve,
		KeyOps:  cloneStringSlice(ops),
	})
	if err != nil {
		return nil, mapKeyBackendError(err)
	}
	now := s.nowUnix()
	rec := &keyRecord{
		name:       name,
		version:    version,
		kid:        kid,
		kty:        kty,
		crv:        curve,
		keySize:    keySize,
		ops:        ops,
		public:     public,
		enabled:    enabled,
		exportable: exportable,
		created:    now,
		updated:    now,
		nbf:        nbf,
		exp:        exp,
		tags:       cloneTags(params.Tags),
	}
	s.mu.Lock()
	versions := s.keys[name]
	if versions == nil {
		versions = make(map[string]*keyRecord)
		s.keys[name] = versions
	}
	versions[version] = rec
	s.keyOrder[name] = append(s.keyOrder[name], version)
	s.mu.Unlock()
	return rec.bundle(), nil
}

func (s *Service) keyLocked(name, version string) (*keyRecord, *Error) {
	versions := s.keys[name]
	if len(versions) == 0 {
		return nil, NewError(http.StatusNotFound, ErrorCodeKeyNotFound, "the requested key was not found")
	}
	if version != "" {
		rec := versions[version]
		if rec == nil {
			return nil, NewError(http.StatusNotFound, ErrorCodeKeyNotFound, "the requested key version was not found")
		}
		return rec, nil
	}
	order := s.keyOrder[name]
	if len(order) == 0 {
		return nil, NewError(http.StatusNotFound, ErrorCodeKeyNotFound, "the requested key was not found")
	}
	rec := versions[order[len(order)-1]]
	if rec == nil {
		return nil, NewError(http.StatusNotFound, ErrorCodeKeyNotFound, "the requested key was not found")
	}
	return rec, nil
}

// GetKey returns a key version (latest when version is empty).
func (s *Service) GetKey(ctx context.Context, vaultURL, name, version string) (*KeyBundle, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	if err := validateName(name); err != nil {
		return nil, err
	}
	if s.cfg.SecretStore != nil {
		return s.cfg.SecretStore.GetKeyVersion(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name, version)
	}
	_ = ctx
	s.mu.RLock()
	rec, verr := s.keyLocked(name, version)
	if verr != nil {
		s.mu.RUnlock()
		return nil, verr
	}
	out := rec.bundle()
	s.mu.RUnlock()
	return out, nil
}

// UpdateKey updates key metadata and attributes.
func (s *Service) UpdateKey(ctx context.Context, vaultURL, name, version string, params KeyUpdateParameters) (*KeyBundle, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	if err := validateName(name); err != nil {
		return nil, err
	}
	if s.cfg.SecretStore != nil {
		return s.cfg.SecretStore.UpdateKeyVersion(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name, version, params)
	}
	_ = ctx
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, verr := s.keyLocked(name, version)
	if verr != nil {
		return nil, verr
	}
	if cerr := checkIfMatch(params.IfMatch, rec.version); cerr != nil {
		return nil, cerr
	}
	enabled := rec.enabled
	exportable := rec.exportable
	nbf := clonePtr(rec.nbf)
	exp := clonePtr(rec.exp)
	if err := applyKeyAttributes(&enabled, &exportable, &nbf, &exp, params.Attributes); err != nil {
		return nil, err
	}
	rec.enabled = enabled
	rec.exportable = exportable
	rec.nbf = nbf
	rec.exp = exp
	if params.Tags != nil {
		rec.tags = cloneTags(*params.Tags)
	}
	if params.KeyOps != nil {
		rec.ops = cloneStringSlice(*params.KeyOps)
	}
	rec.updated = s.nowUnix()
	return rec.bundle(), nil
}

// DeleteKey deletes a key version, or all versions when version is empty.
func (s *Service) DeleteKey(ctx context.Context, vaultURL, name, version string) (*KeyBundle, error) {
	return s.deleteKey(ctx, vaultURL, name, version, "")
}

// DeleteKeyConditional deletes a key only when ifMatch matches the version.
func (s *Service) DeleteKeyConditional(ctx context.Context, vaultURL, name, version, ifMatch string) (*KeyBundle, error) {
	return s.deleteKey(ctx, vaultURL, name, version, ifMatch)
}

func (s *Service) deleteKey(ctx context.Context, vaultURL, name, version, ifMatch string) (*KeyBundle, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	if err := validateName(name); err != nil {
		return nil, err
	}
	if s.cfg.SecretStore != nil {
		if ifMatch != "" && ifMatch != "*" {
			bundle, err := s.cfg.SecretStore.GetKeyVersion(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name, version)
			if err != nil {
				return nil, err
			}
			if cerr := checkIfMatch(ifMatch, versionOf(bundle.Key.Kid)); cerr != nil {
				return nil, cerr
			}
		}
		return s.cfg.SecretStore.DeleteKeyVersion(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name, version)
	}
	now := s.nowUnix()
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, verr := s.keyLocked(name, version)
	if verr != nil {
		return nil, verr
	}
	if cerr := checkIfMatch(ifMatch, rec.version); cerr != nil {
		return nil, cerr
	}
	if version == "" {
		delete(s.keys, name)
		delete(s.keyOrder, name)
	} else {
		delete(s.keys[name], version)
		order := s.keyOrder[name]
		out := order[:0]
		for _, v := range order {
			if v != version {
				out = append(out, v)
			}
		}
		if len(out) == 0 {
			delete(s.keys, name)
			delete(s.keyOrder, name)
		} else {
			s.keyOrder[name] = out
		}
	}
	out := rec.bundle()
	out.RecoveryID = vaultURL + "/deletedkeys/" + name + "/" + rec.version
	out.DeletedDate = now
	out.ScheduledPurgeDate = now
	return out, nil
}

func (s *Service) latestKeyRecordsLocked() []*keyRecord {
	names := make([]string, 0, len(s.keys))
	for name, versions := range s.keys {
		order := s.keyOrder[name]
		if len(order) == 0 {
			continue
		}
		if versions[order[len(order)-1]] != nil {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	out := make([]*keyRecord, 0, len(names))
	for _, name := range names {
		order := s.keyOrder[name]
		out = append(out, s.keys[name][order[len(order)-1]])
	}
	return out
}

// ListKeys returns metadata for the latest version of every key.
func (s *Service) ListKeys(ctx context.Context, vaultURL string) ([]KeyItem, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	if s.cfg.SecretStore != nil {
		return s.cfg.SecretStore.ListKeys(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL)
	}
	_ = ctx
	s.mu.RLock()
	defer s.mu.RUnlock()
	records := s.latestKeyRecordsLocked()
	items := make([]KeyItem, 0, len(records))
	for _, rec := range records {
		items = append(items, rec.item())
	}
	return items, nil
}

// ListKeyVersions returns metadata for all versions of a key.
func (s *Service) ListKeyVersions(ctx context.Context, vaultURL, name string) ([]KeyItem, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	if err := validateName(name); err != nil {
		return nil, err
	}
	if s.cfg.SecretStore != nil {
		return s.cfg.SecretStore.ListKeyVersions(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name)
	}
	_ = ctx
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.keys[name]) == 0 {
		return nil, NewError(http.StatusNotFound, ErrorCodeKeyNotFound, "the requested key was not found")
	}
	order := s.keyOrder[name]
	items := make([]KeyItem, 0, len(order))
	for _, version := range order {
		if rec := s.keys[name][version]; rec != nil {
			items = append(items, rec.item())
		}
	}
	return items, nil
}

func canonicalKeyOperation(op string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(op)) {
	case "encrypt":
		return "encrypt", true
	case "decrypt":
		return "decrypt", true
	case "sign":
		return "sign", true
	case "verify":
		return "verify", true
	case "wrapkey":
		return "wrapKey", true
	case "unwrapkey":
		return "unwrapKey", true
	default:
		return "", false
	}
}

func hasKeyOp(ops []string, wanted string) bool {
	for _, op := range ops {
		if strings.EqualFold(op, wanted) {
			return true
		}
	}
	return false
}

func decodeBase64URL(raw string) ([]byte, error) {
	if raw == "" {
		return nil, ErrBadParameter
	}
	if b, err := base64.RawURLEncoding.DecodeString(raw); err == nil {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(raw); err == nil {
		return b, nil
	}
	return nil, ErrBadParameter
}

func encodeBase64URL(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

func decodeCertificateBase64(raw string) ([]byte, error) {
	if raw == "" {
		return nil, ErrBadParameter
	}
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	for _, enc := range encodings {
		if b, err := enc.DecodeString(raw); err == nil {
			return b, nil
		}
	}
	return nil, ErrBadParameter
}

func mapSecretBackendError(err error) *Error {
	if err == nil {
		return nil
	}
	var ae *Error
	if errors.As(err, &ae) && ae != nil {
		if ae.Status == 0 {
			ae.Status = statusForCode(ae.Code)
		}
		if ae.InnerError == nil {
			ae.InnerError = &InnerError{Code: ae.Code}
		}
		return ae
	}
	switch {
	case errors.Is(err, ErrSecretNotFound):
		return NewError(http.StatusNotFound, ErrorCodeSecretNotFound, "the requested secret was not found")
	case errors.Is(err, ErrBadParameter), errors.Is(err, ErrInvalidInput):
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "invalid secret operation input")
	default:
		return NewError(http.StatusInternalServerError, ErrorCodeInternalError, "secret operation failed")
	}
}

func mapKeyBackendError(err error) *Error {
	if err == nil {
		return nil
	}
	var ae *Error
	if errors.As(err, &ae) && ae != nil {
		if ae.Status == 0 {
			ae.Status = statusForCode(ae.Code)
		}
		if ae.InnerError == nil {
			ae.InnerError = &InnerError{Code: ae.Code}
		}
		return ae
	}
	switch {
	case errors.Is(err, ErrUnsupportedAlgorithm):
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "the requested algorithm is not supported")
	case errors.Is(err, ErrUnsupportedKeyType):
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "the requested key type is not supported")
	case errors.Is(err, ErrInvalidCiphertext):
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "invalid ciphertext")
	case errors.Is(err, ErrBadParameter), errors.Is(err, ErrInvalidInput):
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "invalid key operation input")
	default:
		return NewError(http.StatusInternalServerError, ErrorCodeInternalError, "key operation failed")
	}
}

// keyRecordFromBundle reconstructs a keyRecord from a KeyBundle so persisted
// keys can be operated on by KeyOperation. name is the request name; the
// resolved version is taken from the kid.
func keyRecordFromBundle(name string, b *KeyBundle) *keyRecord {
	if b == nil {
		return nil
	}
	return &keyRecord{
		name:       name,
		version:    versionOf(b.Key.Kid),
		kid:        b.Key.Kid,
		kty:        b.Key.Kty,
		crv:        b.Key.Crv,
		ops:        cloneStringSlice(b.Key.KeyOps),
		public:     KeyPublicMaterial{N: b.Key.N, E: b.Key.E, Crv: b.Key.Crv, X: b.Key.X, Y: b.Key.Y},
		enabled:    b.Attributes.Enabled,
		exportable: b.Attributes.Exportable,
		created:    b.Attributes.Created,
		updated:    b.Attributes.Updated,
		nbf:        clonePtr(b.Attributes.Nbf),
		exp:        clonePtr(b.Attributes.Exp),
		tags:       cloneTags(b.Tags),
	}
}

// resolveKey returns the requested key version from the canonical repository
// when one is configured, otherwise from the in-memory store.
func (s *Service) resolveKey(ctx context.Context, vaultURL, name, version string) (*keyRecord, *Error) {
	if s.cfg.SecretStore != nil {
		b, err := s.cfg.SecretStore.GetKeyVersion(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name, version)
		if err != nil {
			var ke *Error
			if errors.As(err, &ke) && ke != nil {
				return nil, ke
			}
			return nil, NewError(http.StatusInternalServerError, ErrorCodeInternalError, "key operation failed")
		}
		return keyRecordFromBundle(name, b), nil
	}
	s.mu.RLock()
	rec, verr := s.keyLocked(name, version)
	if verr != nil {
		s.mu.RUnlock()
		return nil, verr
	}
	rec = cloneKeyRecord(rec)
	s.mu.RUnlock()
	return rec, nil
}

// KeyOperation performs encrypt/decrypt/sign/verify/wrapkey/unwrapkey against
// a key version (latest when version is empty). The returned value is either
// *KeyOperationResult or *KeyVerifyResult.
func (s *Service) KeyOperation(ctx context.Context, vaultURL, name, version, operation string, params KeyOperationParameters) (any, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	if err := validateName(name); err != nil {
		return nil, err
	}
	op, ok := canonicalKeyOperation(operation)
	if !ok {
		return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "unsupported key operation")
	}
	alg := strings.TrimSpace(params.Alg)
	if alg == "" {
		return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "alg is required")
	}
	rec, verr := s.resolveKey(ctx, vaultURL, name, version)
	if verr != nil {
		return nil, verr
	}
	if !rec.enabled {
		return nil, NewError(http.StatusForbidden, ErrorCodeForbidden, "the key is disabled")
	}
	if len(rec.ops) > 0 && !hasKeyOp(rec.ops, op) {
		return nil, NewError(http.StatusForbidden, ErrorCodeForbidden, "the key does not permit this operation")
	}
	ref := rec.ref(vaultURL)
	switch op {
	case "encrypt":
		value, err := decodeBase64URL(params.Value)
		if err != nil {
			return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "value must be base64url encoded")
		}
		out, err := s.cfg.KeyBackend.Encrypt(ctx, ref, alg, value)
		if err != nil {
			return nil, mapKeyBackendError(err)
		}
		return &KeyOperationResult{Kid: rec.kid, Value: encodeBase64URL(out)}, nil
	case "decrypt":
		value, err := decodeBase64URL(params.Value)
		if err != nil {
			return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "value must be base64url encoded")
		}
		out, err := s.cfg.KeyBackend.Decrypt(ctx, ref, alg, value)
		if err != nil {
			return nil, mapKeyBackendError(err)
		}
		return &KeyOperationResult{Kid: rec.kid, Value: encodeBase64URL(out)}, nil
	case "sign":
		digest, err := decodeBase64URL(params.Value)
		if err != nil {
			return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "value must be base64url encoded")
		}
		out, err := s.cfg.KeyBackend.Sign(ctx, ref, alg, digest)
		if err != nil {
			return nil, mapKeyBackendError(err)
		}
		return &KeyOperationResult{Kid: rec.kid, Value: encodeBase64URL(out)}, nil
	case "verify":
		digest, err := decodeBase64URL(params.Digest)
		if err != nil {
			return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "digest must be base64url encoded")
		}
		signature, err := decodeBase64URL(params.Value)
		if err != nil {
			return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "value must be base64url encoded")
		}
		ok, err := s.cfg.KeyBackend.Verify(ctx, ref, alg, digest, signature)
		if err != nil {
			return nil, mapKeyBackendError(err)
		}
		return &KeyVerifyResult{Value: ok}, nil
	case "wrapKey":
		keyMaterial, err := decodeBase64URL(params.Value)
		if err != nil {
			return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "value must be base64url encoded")
		}
		out, err := s.cfg.KeyBackend.WrapKey(ctx, ref, alg, keyMaterial)
		if err != nil {
			return nil, mapKeyBackendError(err)
		}
		return &KeyOperationResult{Kid: rec.kid, Value: encodeBase64URL(out)}, nil
	case "unwrapKey":
		wrapped, err := decodeBase64URL(params.Value)
		if err != nil {
			return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "value must be base64url encoded")
		}
		out, err := s.cfg.KeyBackend.UnwrapKey(ctx, ref, alg, wrapped)
		if err != nil {
			return nil, mapKeyBackendError(err)
		}
		return &KeyOperationResult{Kid: rec.kid, Value: encodeBase64URL(out)}, nil
	default:
		return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "unsupported key operation")
	}
}

// Encrypt performs a key encrypt operation.
func (s *Service) Encrypt(ctx context.Context, vaultURL, name, version string, params KeyOperationParameters) (*KeyOperationResult, error) {
	v, err := s.KeyOperation(ctx, vaultURL, name, version, "encrypt", params)
	if err != nil {
		return nil, err
	}
	return v.(*KeyOperationResult), nil
}

// Decrypt performs a key decrypt operation.
func (s *Service) Decrypt(ctx context.Context, vaultURL, name, version string, params KeyOperationParameters) (*KeyOperationResult, error) {
	v, err := s.KeyOperation(ctx, vaultURL, name, version, "decrypt", params)
	if err != nil {
		return nil, err
	}
	return v.(*KeyOperationResult), nil
}

// Sign performs a key sign operation.
func (s *Service) Sign(ctx context.Context, vaultURL, name, version string, params KeyOperationParameters) (*KeyOperationResult, error) {
	v, err := s.KeyOperation(ctx, vaultURL, name, version, "sign", params)
	if err != nil {
		return nil, err
	}
	return v.(*KeyOperationResult), nil
}

// Verify performs a key verify operation.
func (s *Service) Verify(ctx context.Context, vaultURL, name, version string, params KeyOperationParameters) (*KeyVerifyResult, error) {
	v, err := s.KeyOperation(ctx, vaultURL, name, version, "verify", params)
	if err != nil {
		return nil, err
	}
	return v.(*KeyVerifyResult), nil
}

// WrapKey performs a key wrapkey operation.
func (s *Service) WrapKey(ctx context.Context, vaultURL, name, version string, params KeyOperationParameters) (*KeyOperationResult, error) {
	v, err := s.KeyOperation(ctx, vaultURL, name, version, "wrapkey", params)
	if err != nil {
		return nil, err
	}
	return v.(*KeyOperationResult), nil
}

// UnwrapKey performs a key unwrapkey operation.
func (s *Service) UnwrapKey(ctx context.Context, vaultURL, name, version string, params KeyOperationParameters) (*KeyOperationResult, error) {
	v, err := s.KeyOperation(ctx, vaultURL, name, version, "unwrapkey", params)
	if err != nil {
		return nil, err
	}
	return v.(*KeyOperationResult), nil
}

// ---------------------------------------------------------------------------
// Certificate service methods

func mapCertificateBackendError(err error) *Error {
	if err == nil {
		return nil
	}
	var ae *Error
	if errors.As(err, &ae) && ae != nil {
		if ae.Status == 0 {
			ae.Status = statusForCode(ae.Code)
		}
		if ae.InnerError == nil {
			ae.InnerError = &InnerError{Code: ae.Code}
		}
		return ae
	}
	switch {
	case errors.Is(err, ErrPrivateKeyNotAllowed):
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "private key material is not accepted")
	case errors.Is(err, ErrUnsupportedAlgorithm), errors.Is(err, ErrUnsupportedKeyType):
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "the certificate request is not supported")
	case errors.Is(err, ErrBadParameter), errors.Is(err, ErrInvalidInput):
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "invalid certificate input")
	default:
		return NewError(http.StatusInternalServerError, ErrorCodeInternalError, "certificate operation failed")
	}
}

// CreateCertificate issues or imports a new certificate version. Only public
// certificate material is stored and returned.
func (s *Service) CreateCertificate(ctx context.Context, vaultURL, name string, params CertificateCreateParameters) (*CertificateBundle, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	if err := validateName(name); err != nil {
		return nil, err
	}
	if s.cfg.SecretStore != nil {
		return s.cfg.SecretStore.PutCertificateVersion(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name, params)
	}
	enabled := true
	var nbf, exp *int64
	if err := applyAttributes(&enabled, &nbf, &exp, params.Attributes); err != nil {
		return nil, err
	}
	value := strings.TrimSpace(params.Value)
	var material CertificateMaterial
	var err error
	if value != "" {
		data, derr := decodeCertificateBase64(value)
		if derr != nil {
			return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "certificate value must be base64 encoded")
		}
		material, err = s.cfg.CertificateBackend.ImportCertificate(ctx, CertificateImportRequest{
			Name:        name,
			Data:        data,
			Password:    params.Password,
			ContentType: params.ContentType,
			Policy:      cloneCertificatePolicy(params.Policy),
			VaultURL:    vaultURL,
		})
	} else {
		if params.Policy == nil {
			return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "policy or certificate value is required")
		}
		material, err = s.cfg.CertificateBackend.IssueCertificate(ctx, CertificateIssueRequest{
			Name:     name,
			Policy:   *cloneCertificatePolicy(params.Policy),
			VaultURL: vaultURL,
		})
	}
	if err != nil {
		return nil, mapCertificateBackendError(err)
	}
	if len(material.CertificateDER) == 0 || len(material.CertificateDER) > maxCertificate {
		return nil, NewError(http.StatusInternalServerError, ErrorCodeInternalError, "certificate operation failed")
	}
	parsed, perr := x509.ParseCertificate(material.CertificateDER)
	if perr != nil {
		return nil, NewError(http.StatusInternalServerError, ErrorCodeInternalError, "certificate operation failed")
	}
	notBefore := material.NotBefore
	if notBefore.IsZero() {
		notBefore = parsed.NotBefore
	}
	notAfter := material.NotAfter
	if notAfter.IsZero() {
		notAfter = parsed.NotAfter
	}
	if nbf == nil && !notBefore.IsZero() {
		v := notBefore.UTC().Unix()
		nbf = &v
	}
	if exp == nil && !notAfter.IsZero() {
		v := notAfter.UTC().Unix()
		exp = &v
	}
	if werr := validateWindow(nbf, exp); werr != nil {
		return nil, werr
	}
	contentType := strings.TrimSpace(params.ContentType)
	if contentType == "" && params.Policy != nil && params.Policy.SecretProperties != nil {
		contentType = strings.TrimSpace(params.Policy.SecretProperties.ContentType)
	}
	if contentType == "" {
		contentType = "application/x-x509-ca-cert"
	}
	version := s.cfg.NewVersion()
	now := s.nowUnix()
	rec := &certificateRecord{
		name:        name,
		version:     version,
		cer:         append([]byte(nil), parsed.Raw...),
		contentType: contentType,
		kid:         material.KeyID,
		sid:         material.SecretID,
		enabled:     enabled,
		created:     now,
		updated:     now,
		nbf:         nbf,
		exp:         exp,
		tags:        cloneTags(params.Tags),
		policy:      cloneCertificatePolicy(params.Policy),
	}
	s.mu.Lock()
	versions := s.certs[name]
	if versions == nil {
		versions = make(map[string]*certificateRecord)
		s.certs[name] = versions
	}
	versions[version] = rec
	s.certOrder[name] = append(s.certOrder[name], version)
	s.mu.Unlock()
	return rec.bundle(vaultURL, true), nil
}

func (s *Service) certLocked(name, version string) (*certificateRecord, *Error) {
	versions := s.certs[name]
	if len(versions) == 0 {
		return nil, NewError(http.StatusNotFound, ErrorCodeCertificateNotFound, "the requested certificate was not found")
	}
	if version != "" {
		rec := versions[version]
		if rec == nil {
			return nil, NewError(http.StatusNotFound, ErrorCodeCertificateNotFound, "the requested certificate version was not found")
		}
		return rec, nil
	}
	order := s.certOrder[name]
	if len(order) == 0 {
		return nil, NewError(http.StatusNotFound, ErrorCodeCertificateNotFound, "the requested certificate was not found")
	}
	rec := versions[order[len(order)-1]]
	if rec == nil {
		return nil, NewError(http.StatusNotFound, ErrorCodeCertificateNotFound, "the requested certificate was not found")
	}
	return rec, nil
}

// GetCertificate returns a certificate version (latest when version is empty).
// The returned bundle contains only the public certificate.
func (s *Service) GetCertificate(ctx context.Context, vaultURL, name, version string) (*CertificateBundle, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	if err := validateName(name); err != nil {
		return nil, err
	}
	if s.cfg.SecretStore != nil {
		return s.cfg.SecretStore.GetCertificateVersion(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name, version)
	}
	_ = ctx
	s.mu.RLock()
	rec, verr := s.certLocked(name, version)
	if verr != nil {
		s.mu.RUnlock()
		return nil, verr
	}
	out := rec.bundle(vaultURL, true)
	s.mu.RUnlock()
	return out, nil
}

// GetCertificatePolicy returns the policy associated with a certificate.
func (s *Service) GetCertificatePolicy(ctx context.Context, vaultURL, name, version string) (*CertificatePolicy, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	if err := validateName(name); err != nil {
		return nil, err
	}
	if s.cfg.SecretStore != nil {
		bundle, err := s.cfg.SecretStore.GetCertificateVersion(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name, version)
		if err != nil {
			return nil, err
		}
		policy := cloneCertificatePolicy(bundle.Policy)
		if policy == nil {
			policy = &CertificatePolicy{}
		}
		if policy.ID == "" {
			policy.ID = bundle.ID + "/policy"
		}
		return policy, nil
	}
	_ = ctx
	s.mu.RLock()
	rec, verr := s.certLocked(name, version)
	if verr != nil {
		s.mu.RUnlock()
		return nil, verr
	}
	policy := cloneCertificatePolicy(rec.policy)
	s.mu.RUnlock()
	if policy == nil {
		policy = &CertificatePolicy{}
	}
	if policy.ID == "" {
		policy.ID = rec.id(vaultURL) + "/policy"
	}
	return policy, nil
}

// UpdateCertificate updates certificate metadata and attributes.
func (s *Service) UpdateCertificate(ctx context.Context, vaultURL, name, version string, params CertificateUpdateParameters) (*CertificateBundle, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	if err := validateName(name); err != nil {
		return nil, err
	}
	if s.cfg.SecretStore != nil {
		return s.cfg.SecretStore.UpdateCertificateVersion(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name, version, params)
	}
	_ = ctx
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, verr := s.certLocked(name, version)
	if verr != nil {
		return nil, verr
	}
	if cerr := checkIfMatch(params.IfMatch, rec.version); cerr != nil {
		return nil, cerr
	}
	enabled := rec.enabled
	nbf := clonePtr(rec.nbf)
	exp := clonePtr(rec.exp)
	if err := applyAttributes(&enabled, &nbf, &exp, params.Attributes); err != nil {
		return nil, err
	}
	rec.enabled = enabled
	rec.nbf = nbf
	rec.exp = exp
	if params.Tags != nil {
		rec.tags = cloneTags(*params.Tags)
	}
	rec.updated = s.nowUnix()
	return rec.bundle(vaultURL, true), nil
}

// DeleteCertificate deletes a certificate version, or all versions when
// version is empty.
func (s *Service) DeleteCertificate(ctx context.Context, vaultURL, name, version string) (*CertificateBundle, error) {
	return s.deleteCertificate(ctx, vaultURL, name, version, "")
}

// DeleteCertificateConditional deletes a certificate only when ifMatch matches
// the version.
func (s *Service) DeleteCertificateConditional(ctx context.Context, vaultURL, name, version, ifMatch string) (*CertificateBundle, error) {
	return s.deleteCertificate(ctx, vaultURL, name, version, ifMatch)
}

func (s *Service) deleteCertificate(ctx context.Context, vaultURL, name, version, ifMatch string) (*CertificateBundle, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	if err := validateName(name); err != nil {
		return nil, err
	}
	if s.cfg.SecretStore != nil {
		if ifMatch != "" && ifMatch != "*" {
			bundle, err := s.cfg.SecretStore.GetCertificateVersion(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name, version)
			if err != nil {
				return nil, err
			}
			if cerr := checkIfMatch(ifMatch, versionOf(bundle.ID)); cerr != nil {
				return nil, cerr
			}
		}
		return s.cfg.SecretStore.DeleteCertificateVersion(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name, version)
	}
	now := s.nowUnix()
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, verr := s.certLocked(name, version)
	if verr != nil {
		return nil, verr
	}
	if cerr := checkIfMatch(ifMatch, rec.version); cerr != nil {
		return nil, cerr
	}
	if version == "" {
		delete(s.certs, name)
		delete(s.certOrder, name)
	} else {
		delete(s.certs[name], version)
		order := s.certOrder[name]
		out := order[:0]
		for _, v := range order {
			if v != version {
				out = append(out, v)
			}
		}
		if len(out) == 0 {
			delete(s.certs, name)
			delete(s.certOrder, name)
		} else {
			s.certOrder[name] = out
		}
	}
	out := rec.bundle(vaultURL, false)
	out.RecoveryID = vaultURL + "/deletedcertificates/" + name + "/" + rec.version
	out.DeletedDate = now
	out.ScheduledPurgeDate = now
	return out, nil
}

func (s *Service) latestCertRecordsLocked() []*certificateRecord {
	names := make([]string, 0, len(s.certs))
	for name, versions := range s.certs {
		order := s.certOrder[name]
		if len(order) == 0 {
			continue
		}
		if versions[order[len(order)-1]] != nil {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	out := make([]*certificateRecord, 0, len(names))
	for _, name := range names {
		order := s.certOrder[name]
		out = append(out, s.certs[name][order[len(order)-1]])
	}
	return out
}

// ListCertificates returns metadata for the latest version of every
// certificate.
func (s *Service) ListCertificates(ctx context.Context, vaultURL string) ([]CertificateItem, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	if s.cfg.SecretStore != nil {
		return s.cfg.SecretStore.ListCertificates(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL)
	}
	_ = ctx
	s.mu.RLock()
	defer s.mu.RUnlock()
	records := s.latestCertRecordsLocked()
	items := make([]CertificateItem, 0, len(records))
	for _, rec := range records {
		items = append(items, rec.item(vaultURL))
	}
	return items, nil
}

// ListCertificateVersions returns metadata for all versions of a certificate.
func (s *Service) ListCertificateVersions(ctx context.Context, vaultURL, name string) ([]CertificateItem, error) {
	vaultURL = normalizeVaultURL(vaultURL)
	if err := validateName(name); err != nil {
		return nil, err
	}
	if s.cfg.SecretStore != nil {
		return s.cfg.SecretStore.ListCertificateVersions(ctx, s.cfg.TenantUID, s.cfg.VaultUID, s.cfg.VaultName, vaultURL, name)
	}
	_ = ctx
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.certs[name]) == 0 {
		return nil, NewError(http.StatusNotFound, ErrorCodeCertificateNotFound, "the requested certificate was not found")
	}
	order := s.certOrder[name]
	items := make([]CertificateItem, 0, len(order))
	for _, version := range order {
		if rec := s.certs[name][version]; rec != nil {
			items = append(items, rec.item(vaultURL))
		}
	}
	return items, nil
}

// ---------------------------------------------------------------------------
// HTTP data plane

type keyCreateEnvelope struct {
	KeyCreateParameters
	Key *KeyCreateParameters `json:"key,omitempty"`
}

func (s *Service) vaultBaseURL(r *http.Request) string {
	if base := strings.TrimRight(strings.TrimSpace(s.cfg.BaseURL), "/"); base != "" {
		return base
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if proto := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); proto == "http" || proto == "https" {
		scheme = proto
	}
	host := r.Host
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host
}

func requestIfMatch(r *http.Request) string {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" || raw == "*" {
		return raw
	}
	if len(raw) >= 2 && strings.HasPrefix(raw, `"`) && strings.HasSuffix(raw, `"`) {
		raw = raw[1 : len(raw)-1]
	}
	return raw
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func setETagFromID(w http.ResponseWriter, id string) {
	idx := strings.LastIndex(id, "/")
	if idx >= 0 && idx+1 < len(id) {
		w.Header().Set("ETag", `"`+id[idx+1:]+`"`)
	}
}

func decodeJSONBody(r *http.Request, dst any) *Error {
	if r.Body == nil {
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "request body is required")
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
	if err != nil {
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "request body could not be read")
	}
	if len(data) > maxBodyBytes {
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "request body is too large")
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "request body is required")
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return NewError(http.StatusBadRequest, ErrorCodeBadParameter, "request body is not valid JSON")
	}
	return nil
}

func (s *Service) writeError(w http.ResponseWriter, err error, requestID string) {
	var ke *Error
	if !errors.As(err, &ke) || ke == nil {
		ke = NewError(http.StatusInternalServerError, ErrorCodeInternalError, "internal server error")
	}
	status := ke.Status
	if status == 0 {
		status = statusForCode(ke.Code)
	}
	WriteError(w, status, ke.Code, ke.Message, requestID)
}

func (s *Service) parsePage(r *http.Request) (offset, limit int, perr *Error) {
	limit = s.pageSize()
	q := r.URL.Query()
	if raw := strings.TrimSpace(q.Get("maxresults")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return 0, 0, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "maxresults must be a positive integer")
		}
		limit = n
	}
	if raw := strings.TrimSpace(q.Get("$skiptoken")); raw != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(raw)
		if err != nil {
			decoded, err = base64.URLEncoding.DecodeString(raw)
		}
		if err != nil {
			return 0, 0, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "invalid $skiptoken")
		}
		text := string(decoded)
		if !strings.HasPrefix(text, "offset:") {
			return 0, 0, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "invalid $skiptoken")
		}
		n, err := strconv.Atoi(strings.TrimPrefix(text, "offset:"))
		if err != nil || n < 0 {
			return 0, 0, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "invalid $skiptoken")
		}
		offset = n
	}
	return offset, limit, nil
}

func encodeSkipToken(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte("offset:" + strconv.Itoa(offset)))
}

func pageBounds(total, offset, limit int) (start, end int, hasMore bool) {
	if offset > total {
		offset = total
	}
	if offset < 0 {
		offset = 0
	}
	start = offset
	end = start + limit
	if end > total {
		end = total
	}
	return start, end, end < total
}

func (s *Service) nextLink(r *http.Request, token string) string {
	q := r.URL.Query()
	q.Set("$skiptoken", token)
	if q.Get("api-version") == "" {
		q.Set("api-version", DefaultAPIVersion)
	}
	rawQuery := q.Encode()
	if base := strings.TrimRight(strings.TrimSpace(s.cfg.BaseURL), "/"); base != "" {
		if bu, err := url.Parse(base); err == nil {
			escapedPath := r.URL.EscapedPath()
			decodedPath, derr := url.PathUnescape(escapedPath)
			if derr != nil {
				decodedPath = r.URL.Path
				escapedPath = ""
			}
			baseEscaped := strings.TrimRight(bu.EscapedPath(), "/")
			bu.Path = strings.TrimRight(bu.Path, "/") + decodedPath
			if escapedPath != "" {
				bu.RawPath = baseEscaped + escapedPath
			}
			bu.RawQuery = rawQuery
			return bu.String()
		}
	}
	u := *r.URL
	u.Scheme = "http"
	if r.TLS != nil {
		u.Scheme = "https"
	}
	if proto := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); proto == "http" || proto == "https" {
		u.Scheme = proto
	}
	u.Host = r.Host
	if u.Host == "" {
		u.Host = "localhost"
	}
	u.RawQuery = rawQuery
	return u.String()
}

// ServeHTTP implements the Cloud Key Vault data-plane HTTP routes for
// secrets, keys and certificates.
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	requestID := s.cfg.NewRequestID()
	w.Header().Set("x-ms-request-id", requestID)
	if clientID := strings.TrimSpace(r.Header.Get("x-ms-client-request-id")); clientID != "" {
		w.Header().Set("x-ms-client-request-id", clientID)
	}
	apiVersion, err := ParseAPIVersion(r.URL.Query())
	if err != nil {
		s.writeError(w, err, requestID)
		return
	}
	w.Header().Set("x-ms-version", apiVersion)
	vaultURL := s.vaultBaseURL(r)
	parts, perr := requestPathSegments(r)
	if perr != nil {
		s.writeError(w, perr, requestID)
		return
	}
	if len(parts) == 0 {
		s.writeError(w, NewError(http.StatusNotFound, ErrorCodeNotFound, "the requested resource was not found"), requestID)
		return
	}
	switch parts[0] {
	case "secrets":
		s.handleSecrets(w, r, vaultURL, parts[1:], requestID)
	case "keys":
		s.handleKeys(w, r, vaultURL, parts[1:], requestID)
	case "certificates":
		s.handleCertificates(w, r, vaultURL, parts[1:], requestID)
	default:
		s.writeError(w, NewError(http.StatusNotFound, ErrorCodeNotFound, "the requested resource was not found"), requestID)
	}
}

// requestPathSegments splits the escaped request path before unescaping each
// segment. This keeps an encoded slash (%2F) inside a secret name as part of a
// single path segment instead of misparsing it as a version separator.
func requestPathSegments(r *http.Request) ([]string, *Error) {
	raw := strings.Trim(r.URL.EscapedPath(), "/")
	if raw == "" {
		return nil, nil
	}
	rawParts := strings.Split(raw, "/")
	parts := make([]string, 0, len(rawParts))
	for _, rawPart := range rawParts {
		segment, err := url.PathUnescape(rawPart)
		if err != nil {
			return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "path is invalid")
		}
		if segment == "" || segment == "." || segment == ".." || strings.ContainsAny(segment, "\x00\r\n") {
			return nil, NewError(http.StatusBadRequest, ErrorCodeBadParameter, "path is invalid")
		}
		parts = append(parts, segment)
	}
	return parts, nil
}

func (s *Service) writeSecretPage(w http.ResponseWriter, r *http.Request, items []SecretItem, requestID string) {
	offset, limit, perr := s.parsePage(r)
	if perr != nil {
		s.writeError(w, perr, requestID)
		return
	}
	start, end, more := pageBounds(len(items), offset, limit)
	res := SecretListResult{Value: items[start:end]}
	if res.Value == nil {
		res.Value = []SecretItem{}
	}
	if more {
		res.NextLink = s.nextLink(r, encodeSkipToken(end))
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Service) writeKeyPage(w http.ResponseWriter, r *http.Request, items []KeyItem, requestID string) {
	offset, limit, perr := s.parsePage(r)
	if perr != nil {
		s.writeError(w, perr, requestID)
		return
	}
	start, end, more := pageBounds(len(items), offset, limit)
	res := KeyListResult{Value: items[start:end]}
	if res.Value == nil {
		res.Value = []KeyItem{}
	}
	if more {
		res.NextLink = s.nextLink(r, encodeSkipToken(end))
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Service) writeCertPage(w http.ResponseWriter, r *http.Request, items []CertificateItem, requestID string) {
	offset, limit, perr := s.parsePage(r)
	if perr != nil {
		s.writeError(w, perr, requestID)
		return
	}
	start, end, more := pageBounds(len(items), offset, limit)
	res := CertificateListResult{Value: items[start:end]}
	if res.Value == nil {
		res.Value = []CertificateItem{}
	}
	if more {
		res.NextLink = s.nextLink(r, encodeSkipToken(end))
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Service) writeMethodNotAllowed(w http.ResponseWriter, requestID string) {
	s.writeError(w, NewError(http.StatusMethodNotAllowed, ErrorCodeMethodNotAllowed, "the method is not allowed"), requestID)
}

func (s *Service) handleSecrets(w http.ResponseWriter, r *http.Request, vaultURL string, rest []string, requestID string) {
	if len(rest) == 0 {
		if r.Method != http.MethodGet {
			s.writeMethodNotAllowed(w, requestID)
			return
		}
		items, err := s.ListSecrets(r.Context(), vaultURL)
		if err != nil {
			s.writeError(w, err, requestID)
			return
		}
		s.writeSecretPage(w, r, items, requestID)
		return
	}
	name := rest[0]
	if len(rest) == 1 {
		switch r.Method {
		case http.MethodPut:
			var params SecretSetParameters
			if derr := decodeJSONBody(r, &params); derr != nil {
				s.writeError(w, derr, requestID)
				return
			}
			bundle, err := s.PutSecret(r.Context(), vaultURL, name, params)
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.ID)
			writeJSON(w, http.StatusOK, bundle)
		case http.MethodGet:
			bundle, err := s.GetSecret(r.Context(), vaultURL, name, "")
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.ID)
			writeJSON(w, http.StatusOK, bundle)
		case http.MethodPatch:
			var params SecretUpdateParameters
			if derr := decodeJSONBody(r, &params); derr != nil {
				s.writeError(w, derr, requestID)
				return
			}
			params.IfMatch = requestIfMatch(r)
			bundle, err := s.UpdateSecret(r.Context(), vaultURL, name, "", params)
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.ID)
			writeJSON(w, http.StatusOK, bundle)
		case http.MethodDelete:
			bundle, err := s.deleteSecret(r.Context(), vaultURL, name, "", requestIfMatch(r))
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.ID)
			writeJSON(w, http.StatusOK, bundle)
		default:
			s.writeMethodNotAllowed(w, requestID)
		}
		return
	}
	if len(rest) == 2 && rest[1] == "versions" {
		if r.Method != http.MethodGet {
			s.writeMethodNotAllowed(w, requestID)
			return
		}
		items, err := s.ListSecretVersions(r.Context(), vaultURL, name)
		if err != nil {
			s.writeError(w, err, requestID)
			return
		}
		s.writeSecretPage(w, r, items, requestID)
		return
	}
	if len(rest) == 2 {
		version := rest[1]
		switch r.Method {
		case http.MethodGet:
			bundle, err := s.GetSecret(r.Context(), vaultURL, name, version)
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.ID)
			writeJSON(w, http.StatusOK, bundle)
		case http.MethodPatch:
			var params SecretUpdateParameters
			if derr := decodeJSONBody(r, &params); derr != nil {
				s.writeError(w, derr, requestID)
				return
			}
			params.IfMatch = requestIfMatch(r)
			bundle, err := s.UpdateSecret(r.Context(), vaultURL, name, version, params)
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.ID)
			writeJSON(w, http.StatusOK, bundle)
		case http.MethodDelete:
			bundle, err := s.deleteSecret(r.Context(), vaultURL, name, version, requestIfMatch(r))
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.ID)
			writeJSON(w, http.StatusOK, bundle)
		default:
			s.writeMethodNotAllowed(w, requestID)
		}
		return
	}
	s.writeError(w, NewError(http.StatusNotFound, ErrorCodeNotFound, "the requested resource was not found"), requestID)
}

func (s *Service) handleKeyOperation(w http.ResponseWriter, r *http.Request, vaultURL, name, version, op, requestID string) {
	if r.Method != http.MethodPost {
		s.writeMethodNotAllowed(w, requestID)
		return
	}
	var params KeyOperationParameters
	if derr := decodeJSONBody(r, &params); derr != nil {
		s.writeError(w, derr, requestID)
		return
	}
	result, err := s.KeyOperation(r.Context(), vaultURL, name, version, op, params)
	if err != nil {
		s.writeError(w, err, requestID)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Service) handleKeys(w http.ResponseWriter, r *http.Request, vaultURL string, rest []string, requestID string) {
	if len(rest) == 0 {
		if r.Method != http.MethodGet {
			s.writeMethodNotAllowed(w, requestID)
			return
		}
		items, err := s.ListKeys(r.Context(), vaultURL)
		if err != nil {
			s.writeError(w, err, requestID)
			return
		}
		s.writeKeyPage(w, r, items, requestID)
		return
	}
	name := rest[0]
	if len(rest) == 1 {
		switch r.Method {
		case http.MethodPut:
			var env keyCreateEnvelope
			if derr := decodeJSONBody(r, &env); derr != nil {
				s.writeError(w, derr, requestID)
				return
			}
			params := env.KeyCreateParameters
			if params.Kty == "" && env.Key != nil {
				params = *env.Key
			}
			bundle, err := s.CreateKey(r.Context(), vaultURL, name, params)
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.Key.Kid)
			writeJSON(w, http.StatusOK, bundle)
		case http.MethodGet:
			bundle, err := s.GetKey(r.Context(), vaultURL, name, "")
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.Key.Kid)
			writeJSON(w, http.StatusOK, bundle)
		case http.MethodPatch:
			var params KeyUpdateParameters
			if derr := decodeJSONBody(r, &params); derr != nil {
				s.writeError(w, derr, requestID)
				return
			}
			params.IfMatch = requestIfMatch(r)
			bundle, err := s.UpdateKey(r.Context(), vaultURL, name, "", params)
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.Key.Kid)
			writeJSON(w, http.StatusOK, bundle)
		case http.MethodDelete:
			bundle, err := s.deleteKey(r.Context(), vaultURL, name, "", requestIfMatch(r))
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.Key.Kid)
			writeJSON(w, http.StatusOK, bundle)
		default:
			s.writeMethodNotAllowed(w, requestID)
		}
		return
	}
	if len(rest) == 2 {
		if rest[1] == "versions" {
			if r.Method != http.MethodGet {
				s.writeMethodNotAllowed(w, requestID)
				return
			}
			items, err := s.ListKeyVersions(r.Context(), vaultURL, name)
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			s.writeKeyPage(w, r, items, requestID)
			return
		}
		if _, ok := canonicalKeyOperation(rest[1]); ok && r.Method == http.MethodPost {
			s.handleKeyOperation(w, r, vaultURL, name, "", rest[1], requestID)
			return
		}
		version := rest[1]
		switch r.Method {
		case http.MethodGet:
			bundle, err := s.GetKey(r.Context(), vaultURL, name, version)
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.Key.Kid)
			writeJSON(w, http.StatusOK, bundle)
		case http.MethodPatch:
			var params KeyUpdateParameters
			if derr := decodeJSONBody(r, &params); derr != nil {
				s.writeError(w, derr, requestID)
				return
			}
			params.IfMatch = requestIfMatch(r)
			bundle, err := s.UpdateKey(r.Context(), vaultURL, name, version, params)
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.Key.Kid)
			writeJSON(w, http.StatusOK, bundle)
		case http.MethodDelete:
			bundle, err := s.deleteKey(r.Context(), vaultURL, name, version, requestIfMatch(r))
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.Key.Kid)
			writeJSON(w, http.StatusOK, bundle)
		default:
			s.writeMethodNotAllowed(w, requestID)
		}
		return
	}
	if len(rest) == 3 {
		version := rest[1]
		if op, ok := canonicalKeyOperation(rest[2]); ok {
			s.handleKeyOperation(w, r, vaultURL, name, version, op, requestID)
			return
		}
	}
	s.writeError(w, NewError(http.StatusNotFound, ErrorCodeNotFound, "the requested resource was not found"), requestID)
}

func (s *Service) handleCertificates(w http.ResponseWriter, r *http.Request, vaultURL string, rest []string, requestID string) {
	if len(rest) == 0 {
		if r.Method != http.MethodGet {
			s.writeMethodNotAllowed(w, requestID)
			return
		}
		items, err := s.ListCertificates(r.Context(), vaultURL)
		if err != nil {
			s.writeError(w, err, requestID)
			return
		}
		s.writeCertPage(w, r, items, requestID)
		return
	}
	name := rest[0]
	if len(rest) == 1 {
		switch r.Method {
		case http.MethodPut:
			var params CertificateCreateParameters
			if derr := decodeJSONBody(r, &params); derr != nil {
				s.writeError(w, derr, requestID)
				return
			}
			bundle, err := s.CreateCertificate(r.Context(), vaultURL, name, params)
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.ID)
			writeJSON(w, http.StatusOK, bundle)
		case http.MethodGet:
			bundle, err := s.GetCertificate(r.Context(), vaultURL, name, "")
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.ID)
			writeJSON(w, http.StatusOK, bundle)
		case http.MethodPatch:
			var params CertificateUpdateParameters
			if derr := decodeJSONBody(r, &params); derr != nil {
				s.writeError(w, derr, requestID)
				return
			}
			params.IfMatch = requestIfMatch(r)
			bundle, err := s.UpdateCertificate(r.Context(), vaultURL, name, "", params)
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.ID)
			writeJSON(w, http.StatusOK, bundle)
		case http.MethodDelete:
			bundle, err := s.deleteCertificate(r.Context(), vaultURL, name, "", requestIfMatch(r))
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.ID)
			writeJSON(w, http.StatusOK, bundle)
		default:
			s.writeMethodNotAllowed(w, requestID)
		}
		return
	}
	if len(rest) == 2 && rest[1] == "versions" {
		if r.Method != http.MethodGet {
			s.writeMethodNotAllowed(w, requestID)
			return
		}
		items, err := s.ListCertificateVersions(r.Context(), vaultURL, name)
		if err != nil {
			s.writeError(w, err, requestID)
			return
		}
		s.writeCertPage(w, r, items, requestID)
		return
	}
	if len(rest) == 2 && rest[1] == "policy" {
		if r.Method != http.MethodGet {
			s.writeMethodNotAllowed(w, requestID)
			return
		}
		policy, err := s.GetCertificatePolicy(r.Context(), vaultURL, name, "")
		if err != nil {
			s.writeError(w, err, requestID)
			return
		}
		writeJSON(w, http.StatusOK, policy)
		return
	}
	if len(rest) == 2 {
		version := rest[1]
		switch r.Method {
		case http.MethodGet:
			bundle, err := s.GetCertificate(r.Context(), vaultURL, name, version)
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.ID)
			writeJSON(w, http.StatusOK, bundle)
		case http.MethodPatch:
			var params CertificateUpdateParameters
			if derr := decodeJSONBody(r, &params); derr != nil {
				s.writeError(w, derr, requestID)
				return
			}
			params.IfMatch = requestIfMatch(r)
			bundle, err := s.UpdateCertificate(r.Context(), vaultURL, name, version, params)
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.ID)
			writeJSON(w, http.StatusOK, bundle)
		case http.MethodDelete:
			bundle, err := s.deleteCertificate(r.Context(), vaultURL, name, version, requestIfMatch(r))
			if err != nil {
				s.writeError(w, err, requestID)
				return
			}
			setETagFromID(w, bundle.ID)
			writeJSON(w, http.StatusOK, bundle)
		default:
			s.writeMethodNotAllowed(w, requestID)
		}
		return
	}
	if len(rest) == 3 && rest[2] == "policy" {
		if r.Method != http.MethodGet {
			s.writeMethodNotAllowed(w, requestID)
			return
		}
		policy, err := s.GetCertificatePolicy(r.Context(), vaultURL, name, rest[1])
		if err != nil {
			s.writeError(w, err, requestID)
			return
		}
		writeJSON(w, http.StatusOK, policy)
		return
	}
	s.writeError(w, NewError(http.StatusNotFound, ErrorCodeNotFound, "the requested resource was not found"), requestID)
}
