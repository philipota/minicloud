package keyvault

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

const testVaultURL = "https://vault.example.test"

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func fixedClock() *testClock {
	return &testClock{t: time.Unix(1700000000, 0).UTC()}
}

func newVersionSeq() func() string {
	var mu sync.Mutex
	n := 0
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		n++
		return fmt.Sprintf("%032x", n)
	}
}

func newRequestIDSeq() func() string {
	var mu sync.Mutex
	n := 0
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		n++
		return fmt.Sprintf("req-%04d", n)
	}
}

func newTestService(clock *testClock, versions func() string, kb KeyBackend, cb CertificateBackend) *Service {
	cfg := Config{
		BaseURL:      testVaultURL,
		Now:          clock.Now,
		PageSize:     25,
		NewVersion:   versions,
		NewRequestID: newRequestIDSeq(),
	}
	if kb != nil {
		cfg.KeyBackend = kb
	}
	if cb != nil {
		cfg.CertificateBackend = cb
	}
	return NewService(cfg)
}

func request(t *testing.T, s *Service, method, target string, body any, headers map[string]string) (*httptest.ResponseRecorder, []byte) {
	t.Helper()
	var rdr io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rdr = strings.NewReader(b)
	case []byte:
		rdr = bytes.NewReader(b)
	default:
		data, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, testVaultURL+target, rdr)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	return rr, rr.Body.Bytes()
}

func decodeJSON[T any](t *testing.T, data []byte) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decode JSON %q: %v", string(data), err)
	}
	return out
}

func mustAzureError(t *testing.T, rr *httptest.ResponseRecorder, body []byte, status int, code string) ErrorResponse {
	t.Helper()
	if rr.Code != status {
		t.Fatalf("status=%d want %d body=%s", rr.Code, status, string(body))
	}
	env := decodeJSON[ErrorResponse](t, body)
	if env.Error.Code != code {
		t.Fatalf("error code=%q want %q body=%s", env.Error.Code, code, string(body))
	}
	if env.Error.Message == "" {
		t.Fatalf("empty error message: %s", string(body))
	}
	if env.Error.InnerError == nil || env.Error.InnerError.Code != code {
		t.Fatalf("missing or mismatched innererror: %s", string(body))
	}
	rid := rr.Header().Get("x-ms-request-id")
	if rid == "" || env.Error.RequestID != rid {
		t.Fatalf("request id mismatch header=%q body=%q", rid, env.Error.RequestID)
	}
	if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type=%q", ct)
	}
	return env
}

func assertNotContains(t *testing.T, body []byte, forbidden ...string) {
	t.Helper()
	text := string(body)
	for _, f := range forbidden {
		if f != "" && strings.Contains(text, f) {
			t.Fatalf("response leaked %q: %s", f, text)
		}
	}
}

func b64url(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

func TestSecretsWireLifecycleVersionsAndPagination(t *testing.T) {
	clock := fixedClock()
	versions := newVersionSeq()
	s := newTestService(clock, versions, nil, nil)
	v1 := fmt.Sprintf("%032x", 1)
	v2 := fmt.Sprintf("%032x", 2)

	rr, body := request(t, s, http.MethodPut, "/secrets/db-pass?api-version=7.4", map[string]any{
		"value":       "super-secret-value-v1",
		"contentType": "text/plain",
		"tags":        map[string]string{"env": "prod"},
		"attributes":  map[string]any{"enabled": true, "nbf": 100, "exp": 200},
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT v1 status=%d body=%s", rr.Code, string(body))
	}
	if rr.Header().Get("x-ms-request-id") == "" || rr.Header().Get("x-ms-version") != "7.4" {
		t.Fatalf("missing Azure headers: %v", rr.Header())
	}
	var wire map[string]any
	if err := json.Unmarshal(body, &wire); err != nil {
		t.Fatal(err)
	}
	if wire["value"] != "super-secret-value-v1" || wire["id"] != testVaultURL+"/secrets/db-pass/"+v1 {
		t.Fatalf("bad secret bundle: %s", string(body))
	}
	if wire["contentType"] != "text/plain" {
		t.Fatalf("bad contentType: %s", string(body))
	}
	attrs, ok := wire["attributes"].(map[string]any)
	if !ok {
		t.Fatalf("missing attributes: %s", string(body))
	}
	if attrs["enabled"] != true || attrs["created"] != float64(1700000000) || attrs["updated"] != float64(1700000000) ||
		attrs["nbf"] != float64(100) || attrs["exp"] != float64(200) || attrs["recoveryLevel"] != "Purgeable" {
		t.Fatalf("bad attributes: %v", attrs)
	}
	tags, ok := wire["tags"].(map[string]any)
	if !ok || tags["env"] != "prod" {
		t.Fatalf("bad tags: %s", string(body))
	}

	clock.Advance(15 * time.Second)
	rr, body = request(t, s, http.MethodPut, "/secrets/db-pass?api-version=7.4", map[string]any{
		"value": "super-secret-value-v2",
		"tags":  map[string]string{"env": "prod", "v": "2"},
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT v2 status=%d body=%s", rr.Code, string(body))
	}
	b2 := decodeJSON[SecretBundle](t, body)
	if !strings.HasSuffix(b2.ID, "/"+v2) || b2.Value != "super-secret-value-v2" {
		t.Fatalf("bad v2 bundle: %+v", b2)
	}
	if b2.Attributes.Created != 1700000015 || b2.Attributes.Updated != 1700000015 {
		t.Fatalf("bad v2 timestamps: %+v", b2.Attributes)
	}

	rr, body = request(t, s, http.MethodGet, "/secrets/db-pass?api-version=7.4", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET latest status=%d body=%s", rr.Code, string(body))
	}
	latest := decodeJSON[SecretBundle](t, body)
	if latest.Value != "super-secret-value-v2" || !strings.HasSuffix(latest.ID, "/"+v2) {
		t.Fatalf("bad latest secret: %+v", latest)
	}
	rr, body = request(t, s, http.MethodGet, "/secrets/db-pass/"+v1+"?api-version=7.4", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET v1 status=%d body=%s", rr.Code, string(body))
	}
	old := decodeJSON[SecretBundle](t, body)
	if old.Value != "super-secret-value-v1" || !strings.HasSuffix(old.ID, "/"+v1) {
		t.Fatalf("bad old secret: %+v", old)
	}

	// Version list, no values on the wire, followed by nextLink pagination.
	rr, body = request(t, s, http.MethodGet, "/secrets/db-pass/versions?api-version=7.4&maxresults=1", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("versions page1 status=%d body=%s", rr.Code, string(body))
	}
	assertNotContains(t, body, "super-secret-value-v1", "super-secret-value-v2")
	page1 := decodeJSON[SecretListResult](t, body)
	if len(page1.Value) != 1 || !strings.HasSuffix(page1.Value[0].ID, "/"+v1) || page1.NextLink == "" {
		t.Fatalf("bad page1: %s", string(body))
	}
	var rawPage map[string]any
	if err := json.Unmarshal(body, &rawPage); err != nil {
		t.Fatal(err)
	}
	rawItems := rawPage["value"].([]any)
	if _, hasValue := rawItems[0].(map[string]any)["value"]; hasValue {
		t.Fatalf("list item leaked value: %s", string(body))
	}
	nextURL, err := url.Parse(page1.NextLink)
	if err != nil {
		t.Fatal(err)
	}
	if nextURL.Query().Get("api-version") != "7.4" || nextURL.Query().Get("$skiptoken") == "" || nextURL.Query().Get("maxresults") != "1" {
		t.Fatalf("bad nextLink: %s", page1.NextLink)
	}
	if !strings.HasPrefix(page1.NextLink, testVaultURL+"/secrets/db-pass/versions?") {
		t.Fatalf("nextLink is not absolute vault URL: %s", page1.NextLink)
	}
	rr, body = request(t, s, http.MethodGet, strings.TrimPrefix(page1.NextLink, testVaultURL), nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("versions page2 status=%d body=%s", rr.Code, string(body))
	}
	page2 := decodeJSON[SecretListResult](t, body)
	if len(page2.Value) != 1 || !strings.HasSuffix(page2.Value[0].ID, "/"+v2) || page2.NextLink != "" {
		t.Fatalf("bad page2: %s", string(body))
	}
	assertNotContains(t, body, "super-secret-value-v1", "super-secret-value-v2")

	rr, body = request(t, s, http.MethodGet, "/secrets?api-version=7.4", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("list secrets status=%d body=%s", rr.Code, string(body))
	}
	list := decodeJSON[SecretListResult](t, body)
	if len(list.Value) != 1 || !strings.HasSuffix(list.Value[0].ID, "/"+v2) || list.NextLink != "" {
		t.Fatalf("bad secret list: %s", string(body))
	}
	assertNotContains(t, body, "super-secret-value")

	// PATCH metadata only, no value in the response.
	rr, body = request(t, s, http.MethodPatch, "/secrets/db-pass/"+v1+"?api-version=7.4", map[string]any{
		"contentType": "application/json",
		"tags":        map[string]string{"patched": "yes"},
		"attributes":  map[string]any{"enabled": false, "nbf": 150, "exp": 300},
	}, map[string]string{"If-Match": `"` + v1 + `"`})
	if rr.Code != http.StatusOK {
		t.Fatalf("PATCH status=%d body=%s", rr.Code, string(body))
	}
	var patchedWire map[string]any
	if err := json.Unmarshal(body, &patchedWire); err != nil {
		t.Fatal(err)
	}
	if _, hasValue := patchedWire["value"]; hasValue {
		t.Fatalf("PATCH response must not include value: %s", string(body))
	}
	patched := decodeJSON[SecretBundle](t, body)
	if patched.ContentType != "application/json" || patched.Attributes.Enabled || patched.Attributes.Nbf == nil || *patched.Attributes.Nbf != 150 ||
		patched.Attributes.Exp == nil || *patched.Attributes.Exp != 300 || patched.Tags["patched"] != "yes" {
		t.Fatalf("bad patched bundle: %+v", patched)
	}
	rr, body = request(t, s, http.MethodGet, "/secrets/db-pass/"+v1+"?api-version=7.4", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET patched status=%d body=%s", rr.Code, string(body))
	}
	afterPatch := decodeJSON[SecretBundle](t, body)
	if afterPatch.Value != "super-secret-value-v1" || afterPatch.ContentType != "application/json" || afterPatch.Attributes.Enabled {
		t.Fatalf("bad secret after patch: %+v", afterPatch)
	}

	// If-Match conflict.
	rr, body = request(t, s, http.MethodPatch, "/secrets/db-pass/"+v1+"?api-version=7.4", map[string]any{
		"tags": map[string]string{"nope": "true"},
	}, map[string]string{"If-Match": `"` + v2 + `"`})
	mustAzureError(t, rr, body, http.StatusConflict, ErrorCodeConflict)
	assertNotContains(t, body, "super-secret-value")

	// DELETE version then full secret.
	rr, body = request(t, s, http.MethodDelete, "/secrets/db-pass/"+v1+"?api-version=7.4", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("DELETE v1 status=%d body=%s", rr.Code, string(body))
	}
	deleted := decodeJSON[SecretBundle](t, body)
	if !strings.HasSuffix(deleted.ID, "/"+v1) || deleted.Value != "" || deleted.RecoveryID == "" || deleted.DeletedDate == 0 {
		t.Fatalf("bad deleted bundle: %s", string(body))
	}
	rr, body = request(t, s, http.MethodGet, "/secrets/db-pass/"+v1+"?api-version=7.4", nil, nil)
	mustAzureError(t, rr, body, http.StatusNotFound, ErrorCodeSecretNotFound)
	assertNotContains(t, body, "super-secret-value")

	rr, body = request(t, s, http.MethodDelete, "/secrets/db-pass?api-version=7.4", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("DELETE secret status=%d body=%s", rr.Code, string(body))
	}
	rr, body = request(t, s, http.MethodGet, "/secrets/db-pass?api-version=7.4", nil, nil)
	mustAzureError(t, rr, body, http.StatusNotFound, ErrorCodeSecretNotFound)
	rr, body = request(t, s, http.MethodGet, "/secrets/db-pass/versions?api-version=7.4", nil, nil)
	mustAzureError(t, rr, body, http.StatusNotFound, ErrorCodeSecretNotFound)
}

func TestSecretsValidationAPIVersionAndErrors(t *testing.T) {
	clock := fixedClock()
	s := newTestService(clock, newVersionSeq(), nil, nil)

	// api-version parsing.
	rr, body := request(t, s, http.MethodGet, "/secrets", nil, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	rr, body = request(t, s, http.MethodGet, "/secrets?api-version=8.0", nil, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	rr, body = request(t, s, http.MethodGet, "/secrets?api-version=7.x", nil, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	rr, body = request(t, s, http.MethodGet, "/secrets?api-version=7.3", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("7.3 tolerated status=%d body=%s", rr.Code, string(body))
	}

	// Name/value/attribute validation; values never appear in errors.
	rr, body = request(t, s, http.MethodPut, "/secrets/bad_name?api-version=7.4", map[string]any{"value": "hidden-value"}, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	assertNotContains(t, body, "hidden-value")
	rr, body = request(t, s, http.MethodPut, "/secrets/ok?api-version=7.4", map[string]any{"contentType": "text/plain"}, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	rr, body = request(t, s, http.MethodPut, "/secrets/ok?api-version=7.4", map[string]any{
		"value": "hidden-value", "attributes": map[string]any{"nbf": 300, "exp": 200},
	}, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	assertNotContains(t, body, "hidden-value")
	rr, body = request(t, s, http.MethodPut, "/secrets/ok?api-version=7.4", map[string]any{
		"value": "hidden-value", "attributes": map[string]any{"nbf": -1},
	}, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)

	rr, body = request(t, s, http.MethodPut, "/secrets/ok?api-version=7.4", map[string]any{"value": "hidden-value"}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT ok status=%d body=%s", rr.Code, string(body))
	}

	// Malformed JSON must not echo the body (which may contain a secret).
	rr, body = request(t, s, http.MethodPatch, "/secrets/ok?api-version=7.4", `{"attributes":{"enabled":"hidden-value"`, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	assertNotContains(t, body, "hidden-value")

	// Pagination parameter validation.
	rr, body = request(t, s, http.MethodGet, "/secrets?api-version=7.4&maxresults=0", nil, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	rr, body = request(t, s, http.MethodGet, "/secrets?api-version=7.4&maxresults=abc", nil, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	rr, body = request(t, s, http.MethodGet, "/secrets?api-version=7.4&%24skiptoken"+"="+"invalid!!", nil, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)

	// Methods and missing resources.
	rr, body = request(t, s, http.MethodPost, "/secrets/ok?api-version=7.4", map[string]any{}, nil)
	mustAzureError(t, rr, body, http.StatusMethodNotAllowed, ErrorCodeMethodNotAllowed)
	rr, body = request(t, s, http.MethodGet, "/secrets/missing?api-version=7.4", nil, nil)
	mustAzureError(t, rr, body, http.StatusNotFound, ErrorCodeSecretNotFound)
}

func TestKeysWireLifecycleAndAESGCMOperations(t *testing.T) {
	clock := fixedClock()
	versions := newVersionSeq()
	s := newTestService(clock, versions, nil, nil)
	v1 := fmt.Sprintf("%032x", 1)
	v2 := fmt.Sprintf("%032x", 2)

	rr, body := request(t, s, http.MethodPut, "/keys/enc-key?api-version=7.4", map[string]any{
		"kty":        "oct",
		"key_size":   256,
		"key_ops":    []string{"encrypt", "decrypt", "wrapKey", "unwrapKey"},
		"attributes": map[string]any{"enabled": true},
		"tags":       map[string]string{"purpose": "test"},
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT key status=%d body=%s", rr.Code, string(body))
	}
	// No symmetric/private key material may be serialized.
	var rawKey map[string]any
	if err := json.Unmarshal(body, &rawKey); err != nil {
		t.Fatal(err)
	}
	keyObj, ok := rawKey["key"].(map[string]any)
	if !ok {
		t.Fatalf("missing key object: %s", string(body))
	}
	if _, hasK := keyObj["k"]; hasK {
		t.Fatalf("key material leaked: %s", string(body))
	}
	if _, hasD := keyObj["d"]; hasD {
		t.Fatalf("private key leaked: %s", string(body))
	}
	bundle := decodeJSON[KeyBundle](t, body)
	if bundle.Key.Kid != testVaultURL+"/keys/enc-key/"+v1 || bundle.Key.Kty != "oct" ||
		len(bundle.Key.KeyOps) != 4 || bundle.Attributes.Created != 1700000000 || bundle.Tags["purpose"] != "test" {
		t.Fatalf("bad key bundle: %+v", bundle)
	}

	rr, body = request(t, s, http.MethodGet, "/keys/enc-key?api-version=7.4", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET key status=%d body=%s", rr.Code, string(body))
	}
	assertNotContains(t, body, "\"k\"", "\"d\"")
	rr, body = request(t, s, http.MethodGet, "/keys/enc-key/versions?api-version=7.4", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET key versions status=%d body=%s", rr.Code, string(body))
	}
	assertNotContains(t, body, "\"k\"", "\"d\"")

	plaintext := "hello-encrypted-secret"
	rr, body = request(t, s, http.MethodPost, "/keys/enc-key/"+v1+"/encrypt?api-version=7.4", map[string]any{
		"alg": "A256GCM", "value": b64url([]byte(plaintext)),
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("encrypt status=%d body=%s", rr.Code, string(body))
	}
	assertNotContains(t, body, plaintext, b64url([]byte(plaintext)))
	enc := decodeJSON[KeyOperationResult](t, body)
	if enc.Kid != bundle.Key.Kid || enc.Value == "" {
		t.Fatalf("bad encrypt result: %+v", enc)
	}
	ciphertext, err := base64.RawURLEncoding.DecodeString(enc.Value)
	if err != nil {
		t.Fatal(err)
	}
	if string(ciphertext) == plaintext {
		t.Fatal("ciphertext equals plaintext")
	}
	rr, body = request(t, s, http.MethodPost, "/keys/enc-key/"+v1+"/decrypt?api-version=7.4", map[string]any{
		"alg": "A256GCM", "value": enc.Value,
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("decrypt status=%d body=%s", rr.Code, string(body))
	}
	dec := decodeJSON[KeyOperationResult](t, body)
	gotPlain, err := base64.RawURLEncoding.DecodeString(dec.Value)
	if err != nil || string(gotPlain) != plaintext {
		t.Fatalf("bad decrypt result: %+v err=%v", dec, err)
	}
	// Latest-version route (without version segment).
	rr, body = request(t, s, http.MethodPost, "/keys/enc-key/decrypt?api-version=7.4", map[string]any{
		"alg": "A256GCM", "value": enc.Value,
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("latest decrypt status=%d body=%s", rr.Code, string(body))
	}

	// Wrap/unwrap delegated to AES-GCM.
	keyMaterial := []byte("0123456789abcdef0123456789abcdef")
	rr, body = request(t, s, http.MethodPost, "/keys/enc-key/"+v1+"/wrapkey?api-version=7.4", map[string]any{
		"alg": "A256GCM", "value": b64url(keyMaterial),
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("wrapkey status=%d body=%s", rr.Code, string(body))
	}
	wrapped := decodeJSON[KeyOperationResult](t, body)
	assertNotContains(t, body, string(keyMaterial), b64url(keyMaterial))
	rr, body = request(t, s, http.MethodPost, "/keys/enc-key/"+v1+"/unwrapkey?api-version=7.4", map[string]any{
		"alg": "A256GCM", "value": wrapped.Value,
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("unwrapkey status=%d body=%s", rr.Code, string(body))
	}
	unwrapped := decodeJSON[KeyOperationResult](t, body)
	gotKey, err := base64.RawURLEncoding.DecodeString(unwrapped.Value)
	if err != nil || !bytes.Equal(gotKey, keyMaterial) {
		t.Fatalf("bad unwrap result: %+v err=%v", unwrapped, err)
	}

	// Unsupported algorithms/key types and malformed inputs return clean errors.
	rr, body = request(t, s, http.MethodPost, "/keys/enc-key/"+v1+"/encrypt?api-version=7.4", map[string]any{
		"alg": "A128GCM", "value": b64url([]byte(plaintext)),
	}, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	assertNotContains(t, body, plaintext, b64url([]byte(plaintext)))
	rr, body = request(t, s, http.MethodPost, "/keys/enc-key/"+v1+"/encrypt?api-version=7.4", map[string]any{
		"alg": "RS256", "value": b64url([]byte(plaintext)),
	}, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	if !strings.Contains(string(body), "algorithm") {
		t.Fatalf("expected clean algorithm error: %s", string(body))
	}
	assertNotContains(t, body, plaintext, b64url([]byte(plaintext)))
	rr, body = request(t, s, http.MethodPut, "/keys/sign-key?api-version=7.4", map[string]any{
		"kty": "oct", "key_ops": []string{"sign"},
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT sign-key status=%d body=%s", rr.Code, string(body))
	}
	rr, body = request(t, s, http.MethodPost, "/keys/sign-key/sign?api-version=7.4", map[string]any{
		"alg": "HS256", "value": b64url([]byte("digest-secret")),
	}, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	assertNotContains(t, body, "digest-secret", b64url([]byte("digest-secret")))
	rr, body = request(t, s, http.MethodPost, "/keys/enc-key/"+v1+"/encrypt?api-version=7.4", map[string]any{
		"alg": "A256GCM", "value": "not-base64url!!!",
	}, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	assertNotContains(t, body, "not-base64url")
	rr, body = request(t, s, http.MethodPost, "/keys/enc-key/"+v1+"/decrypt?api-version=7.4", map[string]any{
		"alg": "A256GCM", "value": b64url([]byte("short")),
	}, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	rr, body = request(t, s, http.MethodPut, "/keys/rsa-key?api-version=7.4", map[string]any{
		"kty": "RSA", "key_size": 2048,
	}, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	if !strings.Contains(string(body), "key type") {
		t.Fatalf("expected clean key type error: %s", string(body))
	}

	// PATCH attributes/tags, disabled key -> Forbidden, conflict on If-Match.
	rr, body = request(t, s, http.MethodPut, "/keys/enc-key?api-version=7.4", map[string]any{
		"kty": "oct", "key_size": 256,
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT key v2 status=%d body=%s", rr.Code, string(body))
	}
	v2Bundle := decodeJSON[KeyBundle](t, body)
	v2 = v2Bundle.Key.Kid[strings.LastIndex(v2Bundle.Key.Kid, "/")+1:]
	if v2 == v1 || !strings.Contains(v2Bundle.Key.Kid, "/keys/enc-key/") {
		t.Fatalf("expected a distinct second version: %s", string(body))
	}
	rr, body = request(t, s, http.MethodPatch, "/keys/enc-key/"+v2+"?api-version=7.4", map[string]any{
		"tags":       map[string]string{"updated": "yes"},
		"attributes": map[string]any{"enabled": false},
	}, map[string]string{"If-Match": v2})
	if rr.Code != http.StatusOK {
		t.Fatalf("PATCH key status=%d body=%s", rr.Code, string(body))
	}
	patchedKey := decodeJSON[KeyBundle](t, body)
	if patchedKey.Tags["updated"] != "yes" || patchedKey.Attributes.Enabled {
		t.Fatalf("bad patched key: %+v", patchedKey)
	}
	rr, body = request(t, s, http.MethodPost, "/keys/enc-key/"+v2+"/encrypt?api-version=7.4", map[string]any{
		"alg": "A256GCM", "value": b64url([]byte(plaintext)),
	}, nil)
	mustAzureError(t, rr, body, http.StatusForbidden, ErrorCodeForbidden)
	rr, body = request(t, s, http.MethodPatch, "/keys/enc-key/"+v2+"?api-version=7.4", map[string]any{
		"attributes": map[string]any{"enabled": true},
	}, map[string]string{"If-Match": v1})
	mustAzureError(t, rr, body, http.StatusConflict, ErrorCodeConflict)

	// Restricted key_ops -> Forbidden.
	rr, body = request(t, s, http.MethodPut, "/keys/sign-only?api-version=7.4", map[string]any{
		"kty": "oct", "key_ops": []string{"sign"},
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT restricted key status=%d body=%s", rr.Code, string(body))
	}
	rr, body = request(t, s, http.MethodPost, "/keys/sign-only/encrypt?api-version=7.4", map[string]any{
		"alg": "A256GCM", "value": b64url([]byte(plaintext)),
	}, nil)
	mustAzureError(t, rr, body, http.StatusForbidden, ErrorCodeForbidden)

	// Key list pagination and delete lifecycle.
	keySeen := []string{}
	keyTarget := "/keys?api-version=7.4&maxresults=1"
	keyPages := 0
	for {
		rr, body = request(t, s, http.MethodGet, keyTarget, nil, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("list keys status=%d body=%s", rr.Code, string(body))
		}
		keyPage := decodeJSON[KeyListResult](t, body)
		if len(keyPage.Value) != 1 {
			t.Fatalf("bad key list page: %s", string(body))
		}
		assertNotContains(t, body, "\"k\"", "\"d\"")
		keySeen = append(keySeen, keyPage.Value[0].Kid)
		keyPages++
		if keyPage.NextLink == "" {
			break
		}
		if keyPages > 5 {
			t.Fatalf("too many key pages: %v", keySeen)
		}
		keyTarget = strings.TrimPrefix(keyPage.NextLink, testVaultURL)
	}
	if keyPages < 2 || len(keySeen) != keyPages {
		t.Fatalf("bad key pagination pages=%d seen=%v", keyPages, keySeen)
	}

	rr, body = request(t, s, http.MethodDelete, "/keys/enc-key/"+v1+"?api-version=7.4", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("DELETE key version status=%d body=%s", rr.Code, string(body))
	}
	rr, body = request(t, s, http.MethodGet, "/keys/enc-key/"+v1+"?api-version=7.4", nil, nil)
	mustAzureError(t, rr, body, http.StatusNotFound, ErrorCodeKeyNotFound)
	rr, body = request(t, s, http.MethodDelete, "/keys/enc-key?api-version=7.4", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("DELETE key status=%d body=%s", rr.Code, string(body))
	}
	rr, body = request(t, s, http.MethodGet, "/keys/enc-key?api-version=7.4", nil, nil)
	mustAzureError(t, rr, body, http.StatusNotFound, ErrorCodeKeyNotFound)
	rr, body = request(t, s, http.MethodGet, "/keys/missing?api-version=7.4", nil, nil)
	mustAzureError(t, rr, body, http.StatusNotFound, ErrorCodeKeyNotFound)
}

type fakeSecretBackend struct {
	mu        sync.Mutex
	values    map[string]string
	calls     []string
	putErr    error
	getErr    error
	deleteErr error
	lastRef   SecretRef
	lastValue string
}

func newFakeSecretBackend() *fakeSecretBackend {
	return &fakeSecretBackend{values: make(map[string]string)}
}

func (f *fakeSecretBackend) PutSecret(_ context.Context, ref SecretRef, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "PutSecret")
	f.lastRef = ref
	f.lastValue = value
	if f.putErr != nil {
		return f.putErr
	}
	f.values[ref.VaultURL+"|"+ref.Name+"|"+ref.Version] = value
	return nil
}

func (f *fakeSecretBackend) GetSecret(_ context.Context, ref SecretRef) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "GetSecret")
	f.lastRef = ref
	if f.getErr != nil {
		return "", f.getErr
	}
	value, ok := f.values[ref.VaultURL+"|"+ref.Name+"|"+ref.Version]
	if !ok {
		return "", ErrSecretNotFound
	}
	return value, nil
}

func (f *fakeSecretBackend) DeleteSecret(_ context.Context, ref SecretRef) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "DeleteSecret")
	f.lastRef = ref
	if f.deleteErr != nil {
		return f.deleteErr
	}
	delete(f.values, ref.VaultURL+"|"+ref.Name+"|"+ref.Version)
	return nil
}

func (f *fakeSecretBackend) callCount(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == name {
			n++
		}
	}
	return n
}

func (f *fakeSecretBackend) setValue(ref SecretRef, value string) {
	f.mu.Lock()
	f.values[ref.VaultURL+"|"+ref.Name+"|"+ref.Version] = value
	f.mu.Unlock()
}

func TestSecretBackendInjectionAndErrorSanitization(t *testing.T) {
	clock := fixedClock()
	versions := newVersionSeq()
	fake := newFakeSecretBackend()
	s := NewService(Config{
		BaseURL:       testVaultURL,
		Now:           clock.Now,
		NewVersion:    versions,
		NewRequestID:  newRequestIDSeq(),
		SecretBackend: fake,
	})
	v1 := fmt.Sprintf("%032x", 1)

	rr, body := request(t, s, http.MethodPut, "/secrets/vault-backed?api-version=7.4", map[string]any{
		"value": "injected-secret-value",
		"tags":  map[string]string{"backend": "fake"},
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT with secret backend status=%d body=%s", rr.Code, string(body))
	}
	bundle := decodeJSON[SecretBundle](t, body)
	if bundle.Value != "injected-secret-value" || !strings.HasSuffix(bundle.ID, "/"+v1) {
		t.Fatalf("bad bundle: %+v", bundle)
	}
	if fake.lastValue != "injected-secret-value" || fake.lastRef.Name != "vault-backed" || fake.lastRef.Version != v1 || fake.lastRef.VaultURL != testVaultURL {
		t.Fatalf("secret backend not called correctly: ref=%+v value=%q", fake.lastRef, fake.lastValue)
	}

	// GET reads the value from the injected backend, not from metadata.
	ref := SecretRef{VaultURL: testVaultURL, Name: "vault-backed", Version: v1}
	fake.setValue(ref, "value-changed-in-backend")
	rr, body = request(t, s, http.MethodGet, "/secrets/vault-backed?api-version=7.4", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET with secret backend status=%d body=%s", rr.Code, string(body))
	}
	got := decodeJSON[SecretBundle](t, body)
	if got.Value != "value-changed-in-backend" || fake.callCount("GetSecret") != 1 {
		t.Fatalf("GET did not use injected backend: %+v calls=%v", got, fake.calls)
	}

	// PATCH metadata does not touch the backend; DELETE removes backend value.
	rr, body = request(t, s, http.MethodPatch, "/secrets/vault-backed?api-version=7.4", map[string]any{
		"tags": map[string]string{"patched": "yes"},
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("PATCH with secret backend status=%d body=%s", rr.Code, string(body))
	}
	if fake.callCount("GetSecret") != 1 || fake.callCount("PutSecret") != 1 {
		t.Fatalf("PATCH unexpectedly touched secret backend: %v", fake.calls)
	}
	rr, body = request(t, s, http.MethodDelete, "/secrets/vault-backed?api-version=7.4", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("DELETE with secret backend status=%d body=%s", rr.Code, string(body))
	}
	if fake.callCount("DeleteSecret") != 1 {
		t.Fatalf("DELETE did not call secret backend: %v", fake.calls)
	}

	// Backend errors are sanitized and never leak secret values.
	fake.putErr = errors.New("vault backend leaked super-secret-backend-value")
	rr, body = request(t, s, http.MethodPut, "/secrets/backend-fail?api-version=7.4", map[string]any{
		"value": "super-secret-backend-value",
	}, nil)
	mustAzureError(t, rr, body, http.StatusInternalServerError, ErrorCodeInternalError)
	assertNotContains(t, body, "super-secret-backend-value", "vault backend leaked")
	rr, body = request(t, s, http.MethodGet, "/secrets/backend-fail?api-version=7.4", nil, nil)
	mustAzureError(t, rr, body, http.StatusNotFound, ErrorCodeSecretNotFound)

	fake.putErr = nil
	rr, body = request(t, s, http.MethodPut, "/secrets/backend-get-fail?api-version=7.4", map[string]any{
		"value": "super-secret-backend-value",
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT backend-get-fail status=%d body=%s", rr.Code, string(body))
	}
	fake.getErr = errors.New("vault backend leaked super-secret-backend-value")
	rr, body = request(t, s, http.MethodGet, "/secrets/backend-get-fail?api-version=7.4", nil, nil)
	mustAzureError(t, rr, body, http.StatusInternalServerError, ErrorCodeInternalError)
	assertNotContains(t, body, "super-secret-backend-value", "vault backend leaked")
	fake.getErr = ErrSecretNotFound
	rr, body = request(t, s, http.MethodGet, "/secrets/backend-get-fail?api-version=7.4", nil, nil)
	mustAzureError(t, rr, body, http.StatusNotFound, ErrorCodeSecretNotFound)
	fake.getErr = nil
	fake.deleteErr = errors.New("vault backend leaked super-secret-backend-value")
	rr, body = request(t, s, http.MethodDelete, "/secrets/backend-get-fail?api-version=7.4", nil, nil)
	mustAzureError(t, rr, body, http.StatusInternalServerError, ErrorCodeInternalError)
	assertNotContains(t, body, "super-secret-backend-value", "vault backend leaked")
}

type fakeKeyBackend struct {
	mu            sync.Mutex
	calls         []string
	lastAlg       string
	lastKey       KeyRef
	lastDigest    []byte
	lastSignature []byte
	lastInput     []byte
	createPublic  KeyPublicMaterial
	createErr     error
	encryptErr    error
	verifyResult  bool
}

func (f *fakeKeyBackend) record(op string, key KeyRef, alg string, input []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, op)
	f.lastKey = key
	f.lastAlg = alg
	if input != nil {
		f.lastInput = append([]byte(nil), input...)
	}
}

func (f *fakeKeyBackend) CreateKey(_ context.Context, req KeyCreateRequest) (KeyPublicMaterial, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "CreateKey")
	f.lastKey = req.Ref
	if f.createErr != nil {
		return KeyPublicMaterial{}, f.createErr
	}
	return f.createPublic, nil
}

func (f *fakeKeyBackend) Encrypt(_ context.Context, key KeyRef, alg string, plaintext []byte) ([]byte, error) {
	f.record("Encrypt", key, alg, plaintext)
	if f.encryptErr != nil {
		return nil, f.encryptErr
	}
	return []byte("encrypted-result"), nil
}

func (f *fakeKeyBackend) Decrypt(_ context.Context, key KeyRef, alg string, ciphertext []byte) ([]byte, error) {
	f.record("Decrypt", key, alg, ciphertext)
	return []byte("decrypted-result"), nil
}

func (f *fakeKeyBackend) Sign(_ context.Context, key KeyRef, alg string, digest []byte) ([]byte, error) {
	f.record("Sign", key, alg, digest)
	return []byte("signature-result"), nil
}

func (f *fakeKeyBackend) Verify(_ context.Context, key KeyRef, alg string, digest, signature []byte) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "Verify")
	f.lastKey = key
	f.lastAlg = alg
	f.lastDigest = append([]byte(nil), digest...)
	f.lastSignature = append([]byte(nil), signature...)
	return f.verifyResult, nil
}

func (f *fakeKeyBackend) WrapKey(_ context.Context, key KeyRef, alg string, keyMaterial []byte) ([]byte, error) {
	f.record("WrapKey", key, alg, keyMaterial)
	return []byte("wrapped-result"), nil
}

func (f *fakeKeyBackend) UnwrapKey(_ context.Context, key KeyRef, alg string, wrapped []byte) ([]byte, error) {
	f.record("UnwrapKey", key, alg, wrapped)
	return []byte("unwrapped-result"), nil
}

func (f *fakeKeyBackend) callList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func TestKeyBackendInjectionDelegationAndErrorSanitization(t *testing.T) {
	clock := fixedClock()
	versions := newVersionSeq()
	fake := &fakeKeyBackend{
		createPublic: KeyPublicMaterial{N: "modulus", E: "AQAB"},
		verifyResult: true,
	}
	s := newTestService(clock, versions, fake, nil)
	v1 := fmt.Sprintf("%032x", 1)

	rr, body := request(t, s, http.MethodPut, "/keys/signing?api-version=7.4", map[string]any{
		"kty": "RSA", "key_size": 2048, "key_ops": []string{"encrypt", "decrypt", "sign", "verify", "wrapKey", "unwrapKey"},
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT RSA via fake backend status=%d body=%s", rr.Code, string(body))
	}
	bundle := decodeJSON[KeyBundle](t, body)
	if bundle.Key.Kty != "RSA" || bundle.Key.N != "modulus" || bundle.Key.E != "AQAB" ||
		bundle.Key.Kid != testVaultURL+"/keys/signing/"+v1 {
		t.Fatalf("bad fake-backed key bundle: %+v", bundle)
	}

	digest := []byte("digest-bytes")
	rr, body = request(t, s, http.MethodPost, "/keys/signing/"+v1+"/sign?api-version=7.4", map[string]any{
		"alg": "RS256", "value": b64url(digest),
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("sign via fake backend status=%d body=%s", rr.Code, string(body))
	}
	signRes := decodeJSON[KeyOperationResult](t, body)
	gotSig, err := base64.RawURLEncoding.DecodeString(signRes.Value)
	if err != nil || string(gotSig) != "signature-result" {
		t.Fatalf("bad sign result: %+v err=%v", signRes, err)
	}
	if fake.lastAlg != "RS256" || !bytes.Equal(fake.lastInput, digest) || fake.lastKey.KID != bundle.Key.Kid {
		t.Fatalf("sign not delegated correctly: alg=%q input=%q key=%+v", fake.lastAlg, fake.lastInput, fake.lastKey)
	}

	// Verify response is a JSON boolean and signature/digest are delegated.
	rr, body = request(t, s, http.MethodPost, "/keys/signing/"+v1+"/verify?api-version=7.4", map[string]any{
		"alg": "RS256", "digest": b64url(digest), "value": signRes.Value,
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("verify via fake backend status=%d body=%s", rr.Code, string(body))
	}
	var verifyWire map[string]any
	if err := json.Unmarshal(body, &verifyWire); err != nil {
		t.Fatal(err)
	}
	if verifyWire["value"] != true {
		t.Fatalf("verify response must be boolean true: %s", string(body))
	}
	if !bytes.Equal(fake.lastDigest, digest) || !bytes.Equal(fake.lastSignature, gotSig) {
		t.Fatalf("verify not delegated correctly: digest=%q sig=%q", fake.lastDigest, fake.lastSignature)
	}

	input := b64url([]byte("input-material"))
	for _, op := range []string{"encrypt", "decrypt", "wrapkey", "unwrapkey"} {
		rr, body = request(t, s, http.MethodPost, "/keys/signing/"+v1+"/"+op+"?api-version=7.4", map[string]any{
			"alg": "RSA-OAEP-256", "value": input,
		}, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s via fake backend status=%d body=%s", op, rr.Code, string(body))
		}
	}
	calls := strings.Join(fake.callList(), ",")
	for _, want := range []string{"CreateKey", "Encrypt", "Decrypt", "Sign", "Verify", "WrapKey", "UnwrapKey"} {
		if !strings.Contains(calls, want) {
			t.Fatalf("missing backend call %q in %q", want, calls)
		}
	}

	// Backend error text that contains sensitive data must not reach clients.
	fake.encryptErr = errors.New("backend leaked super-secret-plaintext and raw-key-bytes")
	rr, body = request(t, s, http.MethodPost, "/keys/signing/"+v1+"/encrypt?api-version=7.4", map[string]any{
		"alg": "RSA-OAEP-256", "value": input,
	}, nil)
	mustAzureError(t, rr, body, http.StatusInternalServerError, ErrorCodeInternalError)
	assertNotContains(t, body, "super-secret-plaintext", "raw-key-bytes", "input-material", input)

	// Sentinel backend errors map cleanly to BadParameter.
	fake.createErr = ErrUnsupportedKeyType
	rr, body = request(t, s, http.MethodPut, "/keys/unsupported?api-version=7.4", map[string]any{"kty": "OKP"}, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	assertNotContains(t, body, "backend leaked")
}

type fakeCertBackend struct {
	mu           sync.Mutex
	issues       []CertificateIssueRequest
	imports      []CertificateImportRequest
	issueMat     CertificateMaterial
	issueErr     error
	importErr    error
	importResult CertificateMaterial
}

func (f *fakeCertBackend) IssueCertificate(_ context.Context, req CertificateIssueRequest) (CertificateMaterial, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.issues = append(f.issues, req)
	if f.issueErr != nil {
		return CertificateMaterial{}, f.issueErr
	}
	return f.issueMat, nil
}

func (f *fakeCertBackend) ImportCertificate(_ context.Context, req CertificateImportRequest) (CertificateMaterial, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.imports = append(f.imports, req)
	if f.importErr != nil {
		return CertificateMaterial{}, f.importErr
	}
	return f.importResult, nil
}

func makePublicCertPEM(t *testing.T) ([]byte, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "import.example.test"},
		DNSNames:              []string{"import.example.test"},
		NotBefore:             time.Unix(1700000000, 0).UTC(),
		NotAfter:              time.Unix(1731536000, 0).UTC(),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), der
}

func makePrivateKeyPEM(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func TestCertificatesWireIssueImportAndNoPrivateKeyLeak(t *testing.T) {
	clock := fixedClock()
	versions := newVersionSeq()
	s := newTestService(clock, versions, nil, nil)
	v1 := fmt.Sprintf("%032x", 1)

	rr, body := request(t, s, http.MethodPut, "/certificates/web?api-version=7.4", map[string]any{
		"policy": map[string]any{
			"key_props":    map[string]any{"kty": "EC", "key_size": 256, "exportable": false},
			"secret_props": map[string]any{"content_type": "application/x-x509-ca-cert"},
			"x509_props": map[string]any{
				"subject":            "CN=web.example.test",
				"dns_names":          []string{"web.example.test"},
				"validity_in_months": 3,
			},
			"issuer": map[string]any{"name": "self"},
		},
		"attributes": map[string]any{"enabled": true},
		"tags":       map[string]string{"env": "test"},
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT certificate status=%d body=%s", rr.Code, string(body))
	}
	assertNotContains(t, body, "PRIVATE KEY", "privateKey", "private_key", "\"d\"")
	bundle := decodeJSON[CertificateBundle](t, body)
	if bundle.ID != testVaultURL+"/certificates/web/"+v1 || bundle.ContentType != "application/x-x509-ca-cert" ||
		!bundle.Attributes.Enabled || bundle.Tags["env"] != "test" {
		t.Fatalf("bad certificate bundle: %+v", bundle)
	}
	cer, err := base64.StdEncoding.DecodeString(bundle.Cer)
	if err != nil {
		t.Fatalf("cer not standard base64: %v", err)
	}
	parsed, err := x509.ParseCertificate(cer)
	if err != nil {
		t.Fatalf("cer not a valid public certificate: %v", err)
	}
	if len(parsed.DNSNames) != 1 || parsed.DNSNames[0] != "web.example.test" {
		t.Fatalf("bad issued SANs: %v", parsed.DNSNames)
	}
	if parsed.NotAfter.Before(parsed.NotBefore) {
		t.Fatalf("bad validity: %v - %v", parsed.NotBefore, parsed.NotAfter)
	}
	if bundle.Attributes.Nbf == nil || bundle.Attributes.Exp == nil {
		t.Fatalf("certificate attributes should carry validity bounds: %+v", bundle.Attributes)
	}

	rr, body = request(t, s, http.MethodGet, "/certificates/web?api-version=7.4", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET certificate status=%d body=%s", rr.Code, string(body))
	}
	assertNotContains(t, body, "PRIVATE KEY", "privateKey", "private_key")
	gotCert := decodeJSON[CertificateBundle](t, body)
	if gotCert.Cer != bundle.Cer || gotCert.ID != bundle.ID {
		t.Fatalf("GET certificate mismatch: %+v", gotCert)
	}
	rr, body = request(t, s, http.MethodGet, "/certificates/web/versions?api-version=7.4", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET certificate versions status=%d body=%s", rr.Code, string(body))
	}
	assertNotContains(t, body, "PRIVATE KEY", "privateKey", "private_key", "\"cer\"")
	rr, body = request(t, s, http.MethodGet, "/certificates/web/"+v1+"/policy?api-version=7.4", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET certificate policy status=%d body=%s", rr.Code, string(body))
	}
	policy := decodeJSON[CertificatePolicy](t, body)
	if policy.X509Properties == nil || policy.X509Properties.Subject != "CN=web.example.test" {
		t.Fatalf("bad certificate policy: %+v", policy)
	}

	// Import a public PEM certificate.
	pemCert, expectedDER := makePublicCertPEM(t)
	rr, body = request(t, s, http.MethodPut, "/certificates/imported?api-version=7.4", map[string]any{
		"value":       base64.StdEncoding.EncodeToString(pemCert),
		"pwd":         "import-password-secret",
		"contentType": "application/x-pem-file",
		"attributes":  map[string]any{"enabled": true},
		"tags":        map[string]string{"source": "import"},
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("import certificate status=%d body=%s", rr.Code, string(body))
	}
	assertNotContains(t, body, "import-password-secret", "PRIVATE KEY", "privateKey", "private_key")
	imported := decodeJSON[CertificateBundle](t, body)
	gotDER, err := base64.StdEncoding.DecodeString(imported.Cer)
	if err != nil || !bytes.Equal(gotDER, expectedDER) {
		t.Fatalf("bad imported certificate: %+v err=%v", imported, err)
	}
	if imported.ContentType != "application/x-pem-file" || imported.Tags["source"] != "import" {
		t.Fatalf("bad imported metadata: %+v", imported)
	}

	// Importing private key material must be rejected without echoing it.
	privPEM := makePrivateKeyPEM(t)
	privB64 := base64.StdEncoding.EncodeToString(privPEM)
	privKeyBody := strings.TrimSpace(string(privPEM))
	rr, body = request(t, s, http.MethodPut, "/certificates/private-import?api-version=7.4", map[string]any{
		"value": privB64,
		"pwd":   "another-password-secret",
	}, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	assertNotContains(t, body, "PRIVATE KEY", privB64, "another-password-secret")
	if idx := strings.Index(privKeyBody, "\n"); idx > 0 {
		assertNotContains(t, body, privKeyBody[idx+1:idx+17])
	}
	rr, body = request(t, s, http.MethodGet, "/certificates/private-import?api-version=7.4", nil, nil)
	mustAzureError(t, rr, body, http.StatusNotFound, ErrorCodeCertificateNotFound)

	// PATCH, conflict, delete and absence of any private-key export route.
	importVersion := imported.ID[strings.LastIndex(imported.ID, "/")+1:]
	rr, body = request(t, s, http.MethodPatch, "/certificates/imported/"+importVersion+"?api-version=7.4", map[string]any{
		"tags":       map[string]string{"patched": "yes"},
		"attributes": map[string]any{"enabled": false},
	}, map[string]string{"If-Match": `"` + importVersion + `"`})
	if rr.Code != http.StatusOK {
		t.Fatalf("PATCH certificate status=%d body=%s", rr.Code, string(body))
	}
	patchedCert := decodeJSON[CertificateBundle](t, body)
	if patchedCert.Tags["patched"] != "yes" || patchedCert.Attributes.Enabled {
		t.Fatalf("bad patched certificate: %+v", patchedCert)
	}
	assertNotContains(t, body, "PRIVATE KEY", "privateKey", "private_key", "import-password-secret")

	rr, body = request(t, s, http.MethodPatch, "/certificates/imported/"+importVersion+"?api-version=7.4", map[string]any{
		"tags": map[string]string{"bad": "true"},
	}, map[string]string{"If-Match": v1})
	mustAzureError(t, rr, body, http.StatusConflict, ErrorCodeConflict)
	assertNotContains(t, body, "import-password-secret")

	rr, body = request(t, s, http.MethodGet, "/certificates/imported/"+importVersion+"/export?api-version=7.4", nil, nil)
	mustAzureError(t, rr, body, http.StatusNotFound, ErrorCodeNotFound)
	assertNotContains(t, body, "PRIVATE KEY")
	rr, body = request(t, s, http.MethodGet, "/certificates/imported/"+importVersion+"/private?api-version=7.4", nil, nil)
	mustAzureError(t, rr, body, http.StatusNotFound, ErrorCodeNotFound)
	assertNotContains(t, body, "PRIVATE KEY")

	rr, body = request(t, s, http.MethodDelete, "/certificates/imported?api-version=7.4", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("DELETE certificate status=%d body=%s", rr.Code, string(body))
	}
	deleted := decodeJSON[CertificateBundle](t, body)
	if deleted.Cer != "" || deleted.RecoveryID == "" || deleted.DeletedDate == 0 {
		t.Fatalf("bad deleted certificate: %s", string(body))
	}
	rr, body = request(t, s, http.MethodGet, "/certificates/imported?api-version=7.4", nil, nil)
	mustAzureError(t, rr, body, http.StatusNotFound, ErrorCodeCertificateNotFound)
	rr, body = request(t, s, http.MethodGet, "/certificates/missing?api-version=7.4", nil, nil)
	mustAzureError(t, rr, body, http.StatusNotFound, ErrorCodeCertificateNotFound)

	// Certificate list pagination across the three remaining certificates.
	rr, body = request(t, s, http.MethodPut, "/certificates/import-a?api-version=7.4", map[string]any{
		"value": base64.StdEncoding.EncodeToString(pemCert),
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("import-a status=%d body=%s", rr.Code, string(body))
	}
	rr, body = request(t, s, http.MethodPut, "/certificates/import-b?api-version=7.4", map[string]any{
		"value": base64.StdEncoding.EncodeToString(pemCert),
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("import-b status=%d body=%s", rr.Code, string(body))
	}
	seen := []string{}
	target := "/certificates?api-version=7.4&maxresults=1"
	pages := 0
	for {
		rr, body = request(t, s, http.MethodGet, target, nil, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("list certs status=%d body=%s", rr.Code, string(body))
		}
		certPage := decodeJSON[CertificateListResult](t, body)
		if len(certPage.Value) != 1 {
			t.Fatalf("bad cert page size: %s", string(body))
		}
		seen = append(seen, certPage.Value[0].ID)
		pages++
		if certPage.NextLink == "" {
			break
		}
		if pages > 5 {
			t.Fatalf("too many cert pages: %v", seen)
		}
		target = strings.TrimPrefix(certPage.NextLink, testVaultURL)
	}
	if pages != 3 || len(seen) != 3 {
		t.Fatalf("bad cert pagination pages=%d seen=%v", pages, seen)
	}
}

func TestCertificateBackendInjectionAndErrorSanitization(t *testing.T) {
	clock := fixedClock()
	versions := newVersionSeq()
	_, der := makePublicCertPEM(t)
	fake := &fakeCertBackend{
		issueMat: CertificateMaterial{
			CertificateDER: der,
			KeyID:          testVaultURL + "/keys/cert-key/abc",
			SecretID:       testVaultURL + "/secrets/cert-secret/abc",
			NotBefore:      time.Unix(1700000000, 0).UTC(),
			NotAfter:       time.Unix(1700003600, 0).UTC(),
		},
	}
	s := newTestService(clock, versions, nil, fake)

	rr, body := request(t, s, http.MethodPut, "/certificates/injected?api-version=7.4", map[string]any{
		"policy": map[string]any{
			"x509_props": map[string]any{"subject": "CN=injected.example.test", "dns_names": []string{"injected.example.test"}},
		},
		"tags": map[string]string{"via": "fake"},
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("fake issue status=%d body=%s", rr.Code, string(body))
	}
	bundle := decodeJSON[CertificateBundle](t, body)
	if bundle.Kid != fake.issueMat.KeyID || bundle.Sid != fake.issueMat.SecretID {
		t.Fatalf("backend ids not reflected: %+v", bundle)
	}
	if len(fake.issues) != 1 || fake.issues[0].Name != "injected" || fake.issues[0].Policy.X509Properties == nil ||
		fake.issues[0].Policy.X509Properties.Subject != "CN=injected.example.test" {
		t.Fatalf("backend not called with decoded policy: %+v", fake.issues)
	}

	// Import delegates password to the backend but never echoes it.
	fake.importResult = CertificateMaterial{CertificateDER: der}
	rr, body = request(t, s, http.MethodPut, "/certificates/fake-import?api-version=7.4", map[string]any{
		"value": base64.StdEncoding.EncodeToString([]byte("opaque-public-cert-bytes")),
		"pwd":   "fake-import-password",
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("fake import status=%d body=%s", rr.Code, string(body))
	}
	assertNotContains(t, body, "opaque-public-cert-bytes", "fake-import-password")
	if len(fake.imports) != 1 || string(fake.imports[0].Data) != "opaque-public-cert-bytes" || fake.imports[0].Password != "fake-import-password" {
		t.Fatalf("import not delegated correctly: %+v", fake.imports)
	}

	// Backend errors are sanitized and never leak material.
	fake.importErr = errors.New("backend leaked private-key-material-xyz")
	rr, body = request(t, s, http.MethodPut, "/certificates/bad?api-version=7.4", map[string]any{
		"value": base64.StdEncoding.EncodeToString([]byte("input-cert-secret-bytes")),
	}, nil)
	mustAzureError(t, rr, body, http.StatusInternalServerError, ErrorCodeInternalError)
	assertNotContains(t, body, "private-key-material-xyz", "input-cert-secret-bytes")

	// A backend returning non-certificate bytes cannot leak them either.
	fake.importErr = nil
	fake.importResult = CertificateMaterial{CertificateDER: []byte("raw-backend-secret-material")}
	rr, body = request(t, s, http.MethodPut, "/certificates/bad2?api-version=7.4", map[string]any{
		"value": base64.StdEncoding.EncodeToString([]byte("input-cert-secret-bytes")),
	}, nil)
	mustAzureError(t, rr, body, http.StatusInternalServerError, ErrorCodeInternalError)
	assertNotContains(t, body, "raw-backend-secret-material", "input-cert-secret-bytes")

	// Invalid base64 import is rejected without echoing the value.
	rr, body = request(t, s, http.MethodPut, "/certificates/bad3?api-version=7.4", map[string]any{
		"value": "not-base64-private-material!!!",
	}, nil)
	mustAzureError(t, rr, body, http.StatusBadRequest, ErrorCodeBadParameter)
	assertNotContains(t, body, "not-base64-private-material")
}

func TestAzureErrorEnvelopeAndStatuses(t *testing.T) {
	// Direct writer format check.
	rr := httptest.NewRecorder()
	WriteAzureError(rr, http.StatusConflict, ErrorCodeConflict, "the resource is in conflict", "req-direct")
	if rr.Code != http.StatusConflict || rr.Header().Get("x-ms-request-id") != "req-direct" ||
		rr.Header().Get("x-ms-error-code") != ErrorCodeConflict {
		t.Fatalf("bad error headers: status=%d headers=%v", rr.Code, rr.Header())
	}
	env := decodeJSON[ErrorResponse](t, rr.Body.Bytes())
	if env.Error.Code != ErrorCodeConflict || env.Error.Message != "the resource is in conflict" ||
		env.Error.RequestID != "req-direct" || env.Error.InnerError == nil || env.Error.InnerError.Code != ErrorCodeConflict {
		t.Fatalf("bad direct error envelope: %+v", env)
	}

	// Triggered statuses over the wire: NotFound, Forbidden, BadParameter, Conflict.
	clock := fixedClock()
	s := newTestService(clock, newVersionSeq(), nil, nil)
	rr2, body := request(t, s, http.MethodGet, "/secrets/missing?api-version=7.4", nil, nil)
	mustAzureError(t, rr2, body, http.StatusNotFound, ErrorCodeSecretNotFound)
	rr2, body = request(t, s, http.MethodGet, "/keys/missing?api-version=7.4", nil, nil)
	mustAzureError(t, rr2, body, http.StatusNotFound, ErrorCodeKeyNotFound)
	rr2, body = request(t, s, http.MethodGet, "/certificates/missing?api-version=7.4", nil, nil)
	mustAzureError(t, rr2, body, http.StatusNotFound, ErrorCodeCertificateNotFound)
	rr2, body = request(t, s, http.MethodGet, "/secrets/missing", nil, nil)
	mustAzureError(t, rr2, body, http.StatusBadRequest, ErrorCodeBadParameter)
	rr2, body = request(t, s, http.MethodPut, "/secrets/conflict-demo?api-version=7.4", map[string]any{
		"value": "conflict-secret-value",
	}, nil)
	if rr2.Code != http.StatusOK {
		t.Fatalf("seed secret status=%d body=%s", rr2.Code, string(body))
	}
	rr2, body = request(t, s, http.MethodPatch, "/secrets/conflict-demo?api-version=7.4", map[string]any{
		"tags": map[string]string{"x": "y"},
	}, map[string]string{"If-Match": "wrong-version"})
	mustAzureError(t, rr2, body, http.StatusConflict, ErrorCodeConflict)
	assertNotContains(t, body, "conflict-secret-value")
	env = decodeJSON[ErrorResponse](t, body)
	if env.Error.RequestID == "" || env.Error.InnerError == nil {
		t.Fatalf("missing requestId/innererror: %s", string(body))
	}
	// Headers are always present on successful requests too.
	rr2, _ = request(t, s, http.MethodGet, "/secrets/conflict-demo?api-version=7.4", nil, nil)
	if rr2.Header().Get("x-ms-request-id") == "" || rr2.Header().Get("x-ms-version") != "7.4" {
		t.Fatalf("missing success headers: %v", rr2.Header())
	}
}
