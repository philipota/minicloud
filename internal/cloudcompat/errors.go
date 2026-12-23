// Package cloudcompat provides the shared building blocks used by MiniCloud's
// Cloud-compatible management and data-plane surfaces: Cloud-style errors,
// LRO and pagination helpers, Cloud OAuth scope mapping, and resource-management resource
// identifiers.
package cloudcompat

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
)

const (
	// HeaderRequestID is the server-generated request correlation header
	// returned by Cloud-compatible endpoints.
	HeaderRequestID = "x-ms-request-id"
	// HeaderClientRequestID is echoed back when supplied by the caller.
	HeaderClientRequestID = "x-ms-client-request-id"
	// HeaderMSVersion carries the API version used by the request/response.
	HeaderMSVersion = "x-ms-version"
	// HeaderRetryAfter is used on 202 Accepted and throttling responses.
	HeaderRetryAfter = "Retry-After"
	// HeaderLocation points to the operation or created resource URL.
	HeaderLocation = "Location"
	// HeaderAsyncOperation points to the LRO poll URL.
	HeaderAsyncOperation = "Azure-AsyncOperation"
	// HeaderETag contains the resource ETag.
	HeaderETag = "ETag"
	// HeaderIfMatch carries optimistic concurrency preconditions.
	HeaderIfMatch = "If-Match"

	// DefaultAPIVersion is only a response-header fallback when a caller did
	// not provide api-version/x-ms-version. Services must validate their own
	// supported versions with RequireAPIVersion.
	DefaultAPIVersion = "2024-01-01"
)

var (
	// ErrMissingAPIVersion is returned when neither api-version nor
	// x-ms-version is present on a request.
	ErrMissingAPIVersion = errors.New("cloudcompat: api-version is required")
	// ErrUnsupportedAPIVersion is returned when an API version is not in the
	// caller-provided supported list.
	ErrUnsupportedAPIVersion = errors.New("cloudcompat: unsupported api-version")
)

// InnerError is the optional structured detail of an Cloud error. MiniCloud
// always emits at least the error code and request ID in innererror.
type InnerError struct {
	Code      string `json:"code,omitempty"`
	Message   string `json:"message,omitempty"`
	RequestID string `json:"requestId,omitempty"`
}

// ErrorDetail is the body of an Cloud "error" envelope.
type ErrorDetail struct {
	Code       string      `json:"code"`
	Message    string      `json:"message"`
	InnerError *InnerError `json:"innererror,omitempty"`
	RequestID  string      `json:"requestId"`
}

// ErrorResponse is the JSON error envelope:
//
//	{"error":{"code":"...","message":"...","innererror":{"code":"..."},"requestId":"..."}}
type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

// NewRequestID returns a random UUID-v4-like correlation identifier.
func NewRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand failing is exceptional; keep the server responsive and
		// still return a unique-ish ID for logs.
		n := atomic.AddUint64(&requestIDFallback, 1)
		for i := 0; i < 8; i++ {
			b[i] = byte(n >> (8 * i))
		}
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	var out [36]byte
	hex.Encode(out[0:8], b[0:4])
	out[8] = '-'
	hex.Encode(out[9:13], b[4:6])
	out[13] = '-'
	hex.Encode(out[14:18], b[6:8])
	out[18] = '-'
	hex.Encode(out[19:23], b[8:10])
	out[23] = '-'
	hex.Encode(out[24:36], b[10:16])
	return string(out[:])
}

var requestIDFallback uint64

// RequestID returns the incoming x-ms-request-id when present, otherwise a
// freshly generated request ID. x-ms-client-request-id is preferred as a
// fallback because Cloud SDKs commonly send it for client-side correlation.
func RequestID(r *http.Request) string {
	if r != nil {
		if id := strings.TrimSpace(r.Header.Get(HeaderRequestID)); id != "" {
			return id
		}
		if id := strings.TrimSpace(r.Header.Get(HeaderClientRequestID)); id != "" {
			return id
		}
	}
	return NewRequestID()
}

// APIVersion extracts the requested API version. ARM-style requests use the
// api-version query parameter while Storage-style requests use x-ms-version.
func APIVersion(r *http.Request) string {
	if r == nil {
		return ""
	}
	if v := strings.TrimSpace(r.URL.Query().Get("api-version")); v != "" {
		return v
	}
	return strings.TrimSpace(r.Header.Get(HeaderMSVersion))
}

// RequireAPIVersion returns the request API version or an error when it is
// missing or not in the supported list. Passing no supported versions accepts
// any non-empty version string (useful for services with permissive versioning
// or tests).
func RequireAPIVersion(r *http.Request, supported ...string) (string, error) {
	v := APIVersion(r)
	if v == "" {
		return "", ErrMissingAPIVersion
	}
	if len(supported) == 0 {
		return v, nil
	}
	for _, s := range supported {
		if strings.EqualFold(strings.TrimSpace(s), v) {
			return v, nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrUnsupportedAPIVersion, v)
}

// ValidateAPIVersion reports whether the request carries an accepted API
// version.
func ValidateAPIVersion(r *http.Request, supported ...string) bool {
	_, err := RequireAPIVersion(r, supported...)
	return err == nil
}

// SetResponseHeaders sets correlation and version headers on an Cloud
// response. It returns the request ID written to the response.
func SetResponseHeaders(w http.ResponseWriter, r *http.Request) string {
	id := RequestID(r)
	w.Header().Set(HeaderRequestID, id)
	if r != nil {
		if clientID := strings.TrimSpace(r.Header.Get(HeaderClientRequestID)); clientID != "" {
			w.Header().Set(HeaderClientRequestID, clientID)
		}
		if v := APIVersion(r); v != "" {
			w.Header().Set(HeaderMSVersion, v)
		}
	}
	if w.Header().Get(HeaderMSVersion) == "" {
		w.Header().Set(HeaderMSVersion, DefaultAPIVersion)
	}
	return id
}

func ensureErrorHeaders(w http.ResponseWriter, requestID string) string {
	if strings.TrimSpace(requestID) == "" {
		requestID = NewRequestID()
	}
	w.Header().Set(HeaderRequestID, requestID)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if w.Header().Get(HeaderMSVersion) == "" {
		w.Header().Set(HeaderMSVersion, DefaultAPIVersion)
	}
	return requestID
}

// WriteError writes an Cloud error envelope, sets x-ms-request-id (generating
// one when requestID is empty) and ensures x-ms-version is present.
func WriteError(w http.ResponseWriter, status int, code, message, requestID string) {
	requestID = ensureErrorHeaders(w, requestID)
	inner := &InnerError{Code: code, RequestID: requestID}
	writeErrorResponse(w, status, ErrorResponse{Error: ErrorDetail{
		Code:       code,
		Message:    message,
		InnerError: inner,
		RequestID:  requestID,
	}})
}

// WriteErrorWithInner writes an Cloud error envelope with custom innererror
// details. When inner is nil, a default innererror containing the code and
// request ID is emitted.
func WriteErrorWithInner(w http.ResponseWriter, status int, code, message string, inner *InnerError, requestID string) {
	requestID = ensureErrorHeaders(w, requestID)
	if inner == nil {
		inner = &InnerError{Code: code}
	}
	if inner.RequestID == "" {
		inner.RequestID = requestID
	}
	writeErrorResponse(w, status, ErrorResponse{Error: ErrorDetail{
		Code:       code,
		Message:    message,
		InnerError: inner,
		RequestID:  requestID,
	}})
}

// WriteErrorForRequest writes an Cloud error while taking the request ID and
// api-version/x-ms-version from r.
func WriteErrorForRequest(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	id := SetResponseHeaders(w, r)
	writeErrorResponse(w, status, ErrorResponse{Error: ErrorDetail{
		Code:       code,
		Message:    message,
		InnerError: &InnerError{Code: code, RequestID: id},
		RequestID:  id,
	}})
}

func writeErrorResponse(w http.ResponseWriter, status int, payload ErrorResponse) {
	if status < 400 || status > 599 {
		status = http.StatusInternalServerError
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// NewErrorResponse builds an Cloud error envelope without writing it. It is
// useful for custom handlers and tests.
func NewErrorResponse(code, message, requestID string) ErrorResponse {
	if strings.TrimSpace(requestID) == "" {
		requestID = NewRequestID()
	}
	return ErrorResponse{Error: ErrorDetail{
		Code:       code,
		Message:    message,
		InnerError: &InnerError{Code: code, RequestID: requestID},
		RequestID:  requestID,
	}}
}
