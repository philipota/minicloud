package azurecompat

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestRetryAfterSecondsAndLROHeaders(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want int
	}{
		{0, 0},
		{-time.Second, 0},
		{100 * time.Millisecond, 1},
		{time.Second, 1},
		{1500 * time.Millisecond, 2},
		{5 * time.Second, 5},
	}
	for _, tc := range cases {
		if got := RetryAfterSeconds(tc.d); got != tc.want {
			t.Fatalf("RetryAfterSeconds(%v) = %d, want %d", tc.d, got, tc.want)
		}
	}

	w := httptest.NewRecorder()
	SetLROHeaders(w, "/ops/1", "https://example.test/ops/1", 3*time.Second)
	if w.Header().Get(HeaderLocation) != "/ops/1" {
		t.Fatalf("Location = %q", w.Header().Get(HeaderLocation))
	}
	if w.Header().Get(HeaderAzureAsyncOperation) != "https://example.test/ops/1" {
		t.Fatalf("Azure-AsyncOperation = %q", w.Header().Get(HeaderAzureAsyncOperation))
	}
	if w.Header().Get(HeaderRetryAfter) != "3" {
		t.Fatalf("Retry-After = %q", w.Header().Get(HeaderRetryAfter))
	}

	w = httptest.NewRecorder()
	SetLROHeaders(w, "", "", 0)
	for _, h := range []string{HeaderLocation, HeaderAzureAsyncOperation, HeaderRetryAfter} {
		if got := w.Header().Get(h); got != "" {
			t.Fatalf("%s should be absent, got %q", h, got)
		}
	}
}

func TestWriteAccepted(t *testing.T) {
	r := httptest.NewRequest(http.MethodPut, "https://example.test/resource?api-version=2024-01-01", nil)
	r.Header.Set(HeaderClientRequestID, "cid-1")
	w := httptest.NewRecorder()
	WriteAccepted(w, r, Operation{
		Location:            "https://example.test/operations/op-1",
		AzureAsyncOperation: "https://example.test/operations/op-1/status",
		RetryAfter:          1500 * time.Millisecond,
	})
	if w.Code != http.StatusAccepted {
		t.Fatalf("status = %d", w.Code)
	}
	if w.Header().Get(HeaderLocation) != "https://example.test/operations/op-1" ||
		w.Header().Get(HeaderAzureAsyncOperation) != "https://example.test/operations/op-1/status" {
		t.Fatalf("LRO headers = %v", w.Header())
	}
	if w.Header().Get(HeaderRetryAfter) != "2" {
		t.Fatalf("Retry-After = %q", w.Header().Get(HeaderRetryAfter))
	}
	if w.Header().Get(HeaderRequestID) != "cid-1" || w.Header().Get(HeaderMSVersion) != "2024-01-01" {
		t.Fatalf("correlation headers = %v", w.Header())
	}
	if w.Body.Len() != 0 {
		t.Fatalf("expected empty body, got %q", w.Body.String())
	}

	w = httptest.NewRecorder()
	WriteAzureAccepted(w, r, "/ops/2", "/ops/2/status", time.Second)
	if w.Code != http.StatusAccepted || w.Header().Get(HeaderRetryAfter) != "1" {
		t.Fatalf("WriteAzureAccepted mismatch: status=%d headers=%v", w.Code, w.Header())
	}

	w = httptest.NewRecorder()
	WriteAccepted(w, r, Operation{Body: map[string]string{"status": "Accepted"}})
	if w.Code != http.StatusAccepted {
		t.Fatalf("body status = %d", w.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode accepted body: %v", err)
	}
	if body["status"] != "Accepted" {
		t.Fatalf("body = %v", body)
	}
}

func TestWriteAzurePage(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "https://example.test/subscriptions/s/resources?api-version=2024-01-01", nil)
	r.Header.Set(HeaderClientRequestID, "p-1")
	w := httptest.NewRecorder()
	WriteAzurePage(w, r, []map[string]any{{"id": "a"}, {"id": "b"}}, "https://example.test/subscriptions/s/resources?$skiptoken=next")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if w.Header().Get(HeaderRequestID) != "p-1" || w.Header().Get(HeaderMSVersion) != "2024-01-01" {
		t.Fatalf("headers = %v", w.Header())
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["nextLink"]; !ok {
		t.Fatalf("nextLink missing: %s", w.Body.String())
	}
	var values []map[string]any
	if err := json.Unmarshal(raw["value"], &values); err != nil || len(values) != 2 {
		t.Fatalf("value = %v err=%v", values, err)
	}

	w = httptest.NewRecorder()
	WritePage(w, r, nil, "")
	if w.Body.String() != `{"value":[]}`+"\n" {
		t.Fatalf("empty page = %q", w.Body.String())
	}
}

func TestBuildNextLinkAndContinuationToken(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "https://example.test/items?api-version=2024-01-01&filter=a&$skiptoken=old", nil)
	next := BuildNextLink(r, "new+token")
	u, err := url.Parse(next)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" || u.Host != "example.test" || u.Path != "/items" {
		t.Fatalf("next link base = %q", next)
	}
	q := u.Query()
	if q.Get("api-version") != "2024-01-01" || q.Get("filter") != "a" || q.Get("$skiptoken") != "new+token" {
		t.Fatalf("next link query = %v", q)
	}
	if next == "" || BuildNextLink(nil, "x") != "" {
		t.Fatal("BuildNextLink nil handling")
	}
	rel := httptest.NewRequest(http.MethodGet, "/items?filter=a", nil)
	if got := BuildNextLink(rel, "tok"); got != "/items?%24skiptoken"+"="+"tok&filter=a" {
		t.Fatalf("relative next link = %q", got)
	}

	for _, key := range []string{"$skiptoken", "skiptoken", "skipToken", "NextMarker", "marker"} {
		req := httptest.NewRequest(http.MethodGet, "/items?"+url.QueryEscape(key)+"=abc", nil)
		if got := ContinuationToken(req); got != "abc" {
			t.Fatalf("ContinuationToken(%s) = %q", key, got)
		}
	}
	if got := ContinuationToken(nil); got != "" {
		t.Fatalf("ContinuationToken(nil) = %q", got)
	}
}

func TestETagParsingAndFormatting(t *testing.T) {
	strong, err := ParseETag(`"abc-1"`)
	if err != nil || strong.Value != "abc-1" || strong.Weak || strong.String() != `"abc-1"` {
		t.Fatalf("strong = %+v err=%v", strong, err)
	}
	weak, err := ParseETag(`W/"abc"`)
	if err != nil || weak.Value != "abc" || !weak.Weak || weak.String() != `W/"abc"` {
		t.Fatalf("weak = %+v err=%v", weak, err)
	}
	if FormatETag("1") != `"1"` {
		t.Fatalf("FormatETag = %q", FormatETag("1"))
	}
	if norm, err := NormalizeETag(`W/"v1"`); err != nil || norm != `W/"v1"` {
		t.Fatalf("NormalizeETag = %q err=%v", norm, err)
	}
	for _, bad := range []string{"", "abc", `"unterminated`, `"has space"`, `"bad` + "\x7f" + `"`, `W/abc`} {
		if _, err := ParseETag(bad); !errors.Is(err, ErrInvalidETag) {
			t.Fatalf("ParseETag(%q) err = %v, want ErrInvalidETag", bad, err)
		}
	}
}

func TestParseIfMatchAndMatches(t *testing.T) {
	empty, err := ParseIfMatch("  ")
	if err != nil || empty.Present() || !empty.Matches(`"1"`) {
		t.Fatalf("empty precondition = %+v err=%v", empty, err)
	}

	wildcard, err := ParseIfMatch("*")
	if err != nil || !wildcard.Wildcard || !wildcard.Present() || !wildcard.Matches(`"1"`) {
		t.Fatalf("wildcard = %+v err=%v", wildcard, err)
	}

	single, err := ParseIfMatch(`"v1"`)
	if err != nil || len(single.Tags) != 1 || !single.Present() {
		t.Fatalf("single = %+v err=%v", single, err)
	}
	if !single.Matches(`"v1"`) || single.Matches(`"v2"`) || single.Matches(`W/"v1"`) {
		t.Fatal("single strong match semantics mismatch")
	}

	list, err := ParseIfMatch(`"a,b", W/"c" , "d"`)
	if err != nil || len(list.Tags) != 3 {
		t.Fatalf("list = %+v err=%v", list, err)
	}
	if !list.Matches(`"a,b"`) || !list.Matches(`"d"`) || list.Matches(`"c"`) {
		t.Fatal("list matching mismatch (weak tags must not satisfy If-Match)")
	}

	for _, bad := range []string{
		`"a",`,
		`, "a"`,
		`"a" "b"`,
		`*, "a"`,
		`"a", *`,
		`v1`,
		`W/"unterminated`,
	} {
		if _, err := ParseIfMatch(bad); !errors.Is(err, ErrInvalidETag) {
			t.Fatalf("ParseIfMatch(%q) err = %v, want ErrInvalidETag", bad, err)
		}
	}

	r := httptest.NewRequest(http.MethodPut, "/x", nil)
	r.Header.Set(HeaderIfMatch, `"v3"`)
	m, err := IfMatchFromRequest(r)
	if err != nil || !m.Matches(`"v3"`) {
		t.Fatalf("IfMatchFromRequest = %+v err=%v", m, err)
	}
	m, err = IfMatchFromRequest(nil)
	if err != nil || m.Present() {
		t.Fatalf("IfMatchFromRequest(nil) = %+v err=%v", m, err)
	}
	ok, err := MatchesIfMatch(`"v4"`, `"v4"`)
	if err != nil || !ok {
		t.Fatalf("MatchesIfMatch = %v err=%v", ok, err)
	}
	if _, err := MatchesIfMatch(`bad`, `"v4"`); !errors.Is(err, ErrInvalidETag) {
		t.Fatalf("MatchesIfMatch invalid err = %v", err)
	}
}
