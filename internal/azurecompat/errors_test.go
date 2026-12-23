package azurecompat

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteErrorEnvelopeAndHeaders(t *testing.T) {
	w := httptest.NewRecorder()
	WriteError(w, http.StatusBadRequest, "InvalidRequest", "bad request", "req-123")

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	if got := w.Header().Get(HeaderRequestID); got != "req-123" {
		t.Fatalf("x-ms-request-id = %q", got)
	}
	if got := w.Header().Get(HeaderMSVersion); got != DefaultAPIVersion {
		t.Fatalf("x-ms-version = %q, want %q", got, DefaultAPIVersion)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content-type = %q", ct)
	}

	var payload struct {
		Error struct {
			Code       string `json:"code"`
			Message    string `json:"message"`
			RequestID  string `json:"requestId"`
			InnerError *struct {
				Code      string `json:"code"`
				RequestID string `json:"requestId"`
			} `json:"innererror"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error body: %v (%s)", err, w.Body.String())
	}
	if payload.Error.Code != "InvalidRequest" || payload.Error.Message != "bad request" || payload.Error.RequestID != "req-123" {
		t.Fatalf("unexpected error body: %+v", payload.Error)
	}
	if payload.Error.InnerError == nil || payload.Error.InnerError.Code != "InvalidRequest" || payload.Error.InnerError.RequestID != "req-123" {
		t.Fatalf("unexpected innererror: %+v", payload.Error.InnerError)
	}
}

func TestWriteErrorGeneratesRequestIDAndPreservesVersion(t *testing.T) {
	w := httptest.NewRecorder()
	w.Header().Set(HeaderMSVersion, "7.4")
	WriteError(w, http.StatusForbidden, "Forbidden", "denied", "")
	first := w.Header().Get(HeaderRequestID)
	if first == "" {
		t.Fatal("expected generated x-ms-request-id")
	}
	if got := w.Header().Get(HeaderMSVersion); got != "7.4" {
		t.Fatalf("x-ms-version = %q, want existing 7.4", got)
	}

	w2 := httptest.NewRecorder()
	WriteError(w2, http.StatusNotFound, "ResourceNotFound", "missing", "")
	if second := w2.Header().Get(HeaderRequestID); second == "" || second == first {
		t.Fatalf("request ids should be unique and nonempty: %q %q", first, second)
	}
}

func TestWriteAzureErrorAliasAndInnerError(t *testing.T) {
	w := httptest.NewRecorder()
	WriteAzureError(w, http.StatusConflict, "Conflict", "stale etag", "r-1")
	if w.Code != http.StatusConflict || w.Header().Get(HeaderRequestID) != "r-1" {
		t.Fatalf("alias response mismatch: status=%d headers=%v", w.Code, w.Header())
	}
	if !strings.Contains(w.Body.String(), `"innererror"`) || !strings.Contains(w.Body.String(), `"requestId":"r-1"`) {
		t.Fatalf("unexpected body: %s", w.Body.String())
	}

	w = httptest.NewRecorder()
	WriteErrorWithInner(w, http.StatusUnauthorized, "Unauthorized", "bad token", &InnerError{Code: "TokenExpired", Message: "expired"}, "r-2")
	var payload ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Error.InnerError == nil || payload.Error.InnerError.Code != "TokenExpired" || payload.Error.InnerError.RequestID != "r-2" {
		t.Fatalf("innererror = %+v", payload.Error.InnerError)
	}
}

func TestWriteErrorForRequestUsesRequestHeaders(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "https://example.test/items?api-version=2024-10-01", nil)
	r.Header.Set(HeaderClientRequestID, "client-9")
	w := httptest.NewRecorder()
	WriteErrorForRequest(w, r, http.StatusBadRequest, "InvalidInput", "missing field")

	if got := w.Header().Get(HeaderRequestID); got != "client-9" {
		t.Fatalf("x-ms-request-id = %q", got)
	}
	if got := w.Header().Get(HeaderClientRequestID); got != "client-9" {
		t.Fatalf("x-ms-client-request-id = %q", got)
	}
	if got := w.Header().Get(HeaderMSVersion); got != "2024-10-01" {
		t.Fatalf("x-ms-version = %q", got)
	}
}

func TestAPIVersionAndRequireAPIVersion(t *testing.T) {
	if got := APIVersion(nil); got != "" {
		t.Fatalf("APIVersion(nil) = %q", got)
	}
	r := httptest.NewRequest(http.MethodGet, "https://example.test/x?api-version=2025-01-01", nil)
	r.Header.Set(HeaderMSVersion, "7.4")
	if got := APIVersion(r); got != "2025-01-01" {
		t.Fatalf("query api-version should win, got %q", got)
	}
	r2 := httptest.NewRequest(http.MethodGet, "https://example.test/x", nil)
	r2.Header.Set(HeaderMSVersion, "7.4")
	if got := APIVersion(r2); got != "7.4" {
		t.Fatalf("x-ms-version fallback = %q", got)
	}

	missing := httptest.NewRequest(http.MethodGet, "https://example.test/x", nil)
	if _, err := RequireAPIVersion(missing, "7.4"); !errors.Is(err, ErrMissingAPIVersion) {
		t.Fatalf("missing version err = %v", err)
	}
	if _, err := RequireAPIVersion(r2, "7.4", "7.5"); err != nil {
		t.Fatalf("supported version rejected: %v", err)
	}
	if _, err := RequireAPIVersion(r2, "7.5"); !errors.Is(err, ErrUnsupportedAPIVersion) {
		t.Fatalf("unsupported version err = %v", err)
	}
	if !ValidateAPIVersion(r2, "7.4") || ValidateAPIVersion(r2, "7.5") {
		t.Fatal("ValidateAPIVersion mismatch")
	}
	if _, err := RequireAPIVersion(r2); err != nil {
		t.Fatalf("no support list should accept nonempty version: %v", err)
	}
}

func TestSetAzureResponseHeaders(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "https://example.test/x", nil)
	r.Header.Set(HeaderRequestID, "incoming-id")
	r.Header.Set(HeaderClientRequestID, "client-id")
	r.Header.Set(HeaderMSVersion, "2020-06-01")
	w := httptest.NewRecorder()
	id := SetAzureResponseHeaders(w, r)
	if id != "incoming-id" || w.Header().Get(HeaderRequestID) != "incoming-id" {
		t.Fatalf("id = %q, header = %q", id, w.Header().Get(HeaderRequestID))
	}
	if w.Header().Get(HeaderClientRequestID) != "client-id" {
		t.Fatal("client request id not echoed")
	}
	if w.Header().Get(HeaderMSVersion) != "2020-06-01" {
		t.Fatalf("version header = %q", w.Header().Get(HeaderMSVersion))
	}
}

func TestNewErrorResponse(t *testing.T) {
	resp := NewErrorResponse("Code", "message", "")
	if resp.Error.Code != "Code" || resp.Error.RequestID == "" || resp.Error.InnerError == nil {
		t.Fatalf("unexpected response: %+v", resp)
	}
}
