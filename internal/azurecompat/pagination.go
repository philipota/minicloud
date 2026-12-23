package azurecompat

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrInvalidETag is returned when an ETag or If-Match header is malformed.
var ErrInvalidETag = errors.New("azurecompat: invalid ETag")

// Operation describes an Azure long-running operation response.
type Operation struct {
	// Location is the URL where the operation status or created resource can
	// be read.
	Location string
	// AzureAsyncOperation is the URL SDKs poll for operation completion.
	AzureAsyncOperation string
	// RetryAfter is the recommended polling delay. Values <= 0 omit the
	// Retry-After header.
	RetryAfter time.Duration
	// Body is an optional JSON body (for example {"status":"Accepted"}).
	Body any
}

// RetryAfterSeconds converts a polling delay to the integer seconds expected
// in the Retry-After header. Positive sub-second delays round up to 1 second.
func RetryAfterSeconds(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	secs := int(math.Ceil(d.Seconds()))
	if secs < 1 {
		secs = 1
	}
	return secs
}

// SetLROHeaders writes Location, Azure-AsyncOperation and Retry-After headers
// for an asynchronous operation. Empty URLs are omitted; a non-positive delay
// omits Retry-After.
func SetLROHeaders(w http.ResponseWriter, location, azureAsyncOperation string, retryAfter time.Duration) {
	if location != "" {
		w.Header().Set(HeaderLocation, location)
	}
	if azureAsyncOperation != "" {
		w.Header().Set(HeaderAzureAsyncOperation, azureAsyncOperation)
	}
	if secs := RetryAfterSeconds(retryAfter); secs > 0 {
		w.Header().Set(HeaderRetryAfter, strconv.Itoa(secs))
	}
}

// WriteAccepted writes a 202 Accepted LRO response with Azure correlation
// headers, Location, Azure-AsyncOperation and Retry-After.
func WriteAccepted(w http.ResponseWriter, r *http.Request, op Operation) {
	if r != nil {
		SetAzureResponseHeaders(w, r)
	} else {
		w.Header().Set(HeaderRequestID, NewRequestID())
		if w.Header().Get(HeaderMSVersion) == "" {
			w.Header().Set(HeaderMSVersion, DefaultAPIVersion)
		}
	}
	SetLROHeaders(w, op.Location, op.AzureAsyncOperation, op.RetryAfter)
	if op.Body != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(op.Body)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// WriteAzureAccepted is a convenience helper for the common management-plane
// case.
func WriteAzureAccepted(w http.ResponseWriter, r *http.Request, location, azureAsyncOperation string, retryAfter time.Duration) {
	WriteAccepted(w, r, Operation{
		Location:            location,
		AzureAsyncOperation: azureAsyncOperation,
		RetryAfter:          retryAfter,
	})
}

// Page is the Azure list envelope. NextLink is omitted when there are no more
// pages.
type Page struct {
	Value    any    `json:"value"`
	NextLink string `json:"nextLink,omitempty"`
}

// WriteAzurePage writes a 200 OK page envelope {"value":...,"nextLink":...}.
// A nil value is emitted as an empty array, which Azure SDKs expect for empty
// collections.
func WriteAzurePage(w http.ResponseWriter, r *http.Request, value any, nextLink string) {
	if value == nil {
		value = []any{}
	}
	if r != nil {
		SetAzureResponseHeaders(w, r)
	} else {
		ensureErrorHeaders(w, "")
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(Page{Value: value, NextLink: nextLink})
}

// WritePage is an alias for WriteAzurePage.
func WritePage(w http.ResponseWriter, r *http.Request, value any, nextLink string) {
	WriteAzurePage(w, r, value, nextLink)
}

// ContinuationToken reads the continuation token from common Azure/SDK query
// parameter names.
func ContinuationToken(r *http.Request) string {
	if r == nil {
		return ""
	}
	q := r.URL.Query()
	for _, key := range []string{"$skiptoken", "skiptoken", "skipToken", "NextMarker", "marker"} {
		if v := strings.TrimSpace(q.Get(key)); v != "" {
			return v
		}
	}
	return ""
}

// BuildNextLink constructs the nextLink for the current request path, keeping
// existing query parameters (including api-version/filters) and replacing the
// continuation token. The returned URL is relative unless the request URL
// carries a scheme and host.
func BuildNextLink(r *http.Request, nextToken string) string {
	if r == nil || r.URL == nil {
		return ""
	}
	q := r.URL.Query()
	for _, key := range []string{"$skiptoken", "skiptoken", "skipToken", "NextMarker", "marker"} {
		q.Del(key)
	}
	if nextToken != "" {
		q.Set("$skiptoken", nextToken)
	}
	u := url.URL{Path: r.URL.Path, RawQuery: q.Encode()}
	if r.URL.Scheme != "" && r.URL.Host != "" {
		u.Scheme = r.URL.Scheme
		u.Host = r.URL.Host
	}
	return u.String()
}

// ETag is a parsed HTTP entity tag.
type ETag struct {
	Value string
	Weak  bool
}

// ParseETag parses a single quoted HTTP ETag. The opaque value is returned
// unquoted; the Weak flag captures the W/ prefix.
func ParseETag(raw string) (ETag, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ETag{}, fmt.Errorf("%w: empty", ErrInvalidETag)
	}
	weak := false
	if strings.HasPrefix(s, "W/") {
		weak = true
		s = s[2:]
	}
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return ETag{}, fmt.Errorf("%w: %q is not quoted", ErrInvalidETag, raw)
	}
	value := s[1 : len(s)-1]
	for _, r := range value {
		if r == '"' || r < 0x21 || r == 0x7f {
			return ETag{}, fmt.Errorf("%w: invalid character in %q", ErrInvalidETag, raw)
		}
	}
	return ETag{Value: value, Weak: weak}, nil
}

// String returns the canonical quoted ETag (with W/ for weak tags).
func (t ETag) String() string {
	if t.Weak {
		return `W/"` + t.Value + `"`
	}
	return `"` + t.Value + `"`
}

// FormatETag returns a strong quoted ETag for a raw version/value.
func FormatETag(value string) string {
	return ETag{Value: value}.String()
}

// NormalizeETag parses an ETag and returns its canonical quoted form.
func NormalizeETag(raw string) (string, error) {
	t, err := ParseETag(raw)
	if err != nil {
		return "", err
	}
	return t.String(), nil
}

// IfMatch is a parsed If-Match precondition header.
type IfMatch struct {
	Wildcard bool
	Tags     []ETag
}

// Present reports whether an If-Match precondition was supplied.
func (m IfMatch) Present() bool {
	return m.Wildcard || len(m.Tags) > 0
}

// ParseIfMatch parses an If-Match header containing "*", one quoted ETag, or
// a comma-separated list of quoted ETags. An empty header yields an empty
// precondition.
func ParseIfMatch(raw string) (IfMatch, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return IfMatch{}, nil
	}
	if s == "*" {
		return IfMatch{Wildcard: true}, nil
	}
	var out IfMatch
	i := 0
	for i < len(s) {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			break
		}
		if s[i] == ',' {
			return IfMatch{}, fmt.Errorf("%w: empty list element", ErrInvalidETag)
		}
		start := i
		if strings.HasPrefix(s[i:], "W/") {
			i += 2
		}
		if i >= len(s) || s[i] != '"' {
			return IfMatch{}, fmt.Errorf("%w: %q is not quoted", ErrInvalidETag, strings.TrimSpace(s[start:]))
		}
		i++
		for i < len(s) && s[i] != '"' {
			if s[i] < 0x21 || s[i] == 0x7f {
				return IfMatch{}, fmt.Errorf("%w: invalid character", ErrInvalidETag)
			}
			i++
		}
		if i >= len(s) {
			return IfMatch{}, fmt.Errorf("%w: unterminated quoted ETag", ErrInvalidETag)
		}
		i++ // closing quote
		tag, err := ParseETag(s[start:i])
		if err != nil {
			return IfMatch{}, err
		}
		out.Tags = append(out.Tags, tag)
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i < len(s) {
			if s[i] != ',' {
				return IfMatch{}, fmt.Errorf("%w: unexpected character %q", ErrInvalidETag, s[i])
			}
			i++
			rest := strings.TrimSpace(s[i:])
			if rest == "" {
				return IfMatch{}, fmt.Errorf("%w: trailing comma", ErrInvalidETag)
			}
			if strings.HasPrefix(rest, "*") {
				return IfMatch{}, fmt.Errorf("%w: wildcard cannot be combined with tags", ErrInvalidETag)
			}
		}
	}
	if len(out.Tags) == 0 {
		return IfMatch{}, fmt.Errorf("%w: no tags", ErrInvalidETag)
	}
	return out, nil
}

// Matches applies HTTP If-Match strong comparison against the current ETag
// header value. An absent precondition always matches. A wildcard matches any
// existing resource; weak precondition tags never satisfy If-Match.
func (m IfMatch) Matches(current string) bool {
	if !m.Present() {
		return true
	}
	if m.Wildcard {
		return true
	}
	cur, err := ParseETag(current)
	if err != nil || cur.Weak {
		return false
	}
	for _, tag := range m.Tags {
		if !tag.Weak && tag.Value == cur.Value {
			return true
		}
	}
	return false
}

// IfMatchFromRequest parses the If-Match header of r.
func IfMatchFromRequest(r *http.Request) (IfMatch, error) {
	if r == nil {
		return IfMatch{}, nil
	}
	return ParseIfMatch(r.Header.Get(HeaderIfMatch))
}

// MatchesIfMatch parses header and compares it with the current ETag value.
func MatchesIfMatch(header, current string) (bool, error) {
	m, err := ParseIfMatch(header)
	if err != nil {
		return false, err
	}
	return m.Matches(current), nil
}
