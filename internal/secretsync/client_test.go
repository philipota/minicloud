package secretsync

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type staticTokenSource string

func (s staticTokenSource) Token(context.Context) (string, error) { return string(s), nil }

func TestClientGetSecretBuildsURLAndParsesBundle(t *testing.T) {
	var gotURL, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.String()
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("ETag", `"v7"`)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"value":"plain-value","id":"https://vault/api/v1/keyvault/orders/secrets/db-pass/v7"}`))
	}))
	defer srv.Close()

	c := &Client{VaultURL: srv.URL + "/api/v1/keyvault/orders", Source: staticTokenSource("bearer-token")}
	value, resolved, etag, err := c.GetSecret(context.Background(), "secret://orders/db-pass", "")
	if err != nil {
		t.Fatal(err)
	}
	if string(value) != "plain-value" || resolved != "v7" || etag != "v7" {
		t.Fatalf("value=%q resolved=%q etag=%q", value, resolved, etag)
	}
	if gotAuth != "Bearer bearer-token" {
		t.Fatalf("authorization=%q", gotAuth)
	}
	if !strings.HasPrefix(gotURL, "/api/v1/keyvault/orders/secrets/db-pass?api-version=7.4") {
		t.Fatalf("url=%q", gotURL)
	}
}

func TestClientGetSecretPinnedVersion(t *testing.T) {
	var gotURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.String()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"value":"x","id":"https://v/api/v1/keyvault/orders/secrets/db-pass/v2"}`))
	}))
	defer srv.Close()
	c := &Client{VaultURL: srv.URL + "/api/v1/keyvault/orders", Source: staticTokenSource("t")}
	if _, _, _, err := c.GetSecret(context.Background(), "secret://orders/db-pass", "v2"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotURL, "/secrets/db-pass/v2?") {
		t.Fatalf("pinned version not in url: %q", gotURL)
	}
}

func TestClientGetSecretDoesNotLeakValueInError(t *testing.T) {
	const sentinel = "SUPERSECRET-leaked-body"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"code":"Forbidden","message":"` + sentinel + `"}}`))
	}))
	defer srv.Close()
	c := &Client{VaultURL: srv.URL + "/api/v1/keyvault/orders", Source: staticTokenSource("t")}
	_, _, _, err := c.GetSecret(context.Background(), "secret://orders/db-pass", "")
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), sentinel) {
		t.Fatalf("error leaked value: %v", err)
	}
}

func TestProjectionClientFetchesByFullRef(t *testing.T) {
	var gotURL, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.String()
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"value":"projected-value","id":"secret://orders/token","version":"3","etag":"3"}`))
	}))
	defer srv.Close()

	c := &ProjectionClient{Endpoint: srv.URL + "/api/v1/secrets/projection", Source: staticTokenSource("bearer-token")}
	value, resolved, etag, err := c.GetSecret(context.Background(), "secret://orders/token", "")
	if err != nil {
		t.Fatal(err)
	}
	if string(value) != "projected-value" || resolved != "3" || etag != "3" {
		t.Fatalf("value=%q resolved=%q etag=%q", value, resolved, etag)
	}
	if gotAuth != "Bearer bearer-token" {
		t.Fatalf("authorization=%q", gotAuth)
	}
	if !strings.Contains(gotURL, "ref="+url.QueryEscape("secret://orders/token")) {
		t.Fatalf("url must carry the full ref: %q", gotURL)
	}
	if strings.Contains(gotURL, "version=") {
		t.Fatalf("empty version must not be sent: %q", gotURL)
	}
}

func TestProjectionClientPinnedVersion(t *testing.T) {
	var gotURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.String()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"value":"x","id":"secret://orders/token","version":"v2","etag":"v2"}`))
	}))
	defer srv.Close()
	c := &ProjectionClient{Endpoint: srv.URL + "/api/v1/secrets/projection", Source: staticTokenSource("t")}
	if _, _, _, err := c.GetSecret(context.Background(), "secret://orders/token", "v2"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotURL, "version="+url.QueryEscape("v2")) {
		t.Fatalf("pinned version missing from url: %q", gotURL)
	}
}

func TestProjectionClientDoesNotLeakValueInError(t *testing.T) {
	const sentinel = "SUPERSECRET-leaked-body"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"` + sentinel + `"}`))
	}))
	defer srv.Close()
	c := &ProjectionClient{Endpoint: srv.URL + "/api/v1/secrets/projection", Source: staticTokenSource("t")}
	_, _, _, err := c.GetSecret(context.Background(), "secret://orders/token", "")
	if err == nil || strings.Contains(err.Error(), sentinel) {
		t.Fatalf("error must not leak the response body: %v", err)
	}
}

func TestSecretNameParsing(t *testing.T) {
	cases := map[string]string{
		"secret://orders/db-pass": "db-pass",
		"db-pass":                 "db-pass",
		"secret://a/b/c":          "c",
	}
	for in, want := range cases {
		got, err := secretName(in)
		if err != nil || got != want {
			t.Fatalf("secretName(%q)=%q,%v want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "secret://", "secret://v/", "secret://v/..", "a/b/../"} {
		if _, err := secretName(bad); err == nil {
			t.Fatalf("secretName(%q) accepted", bad)
		}
	}
}

func TestLoadConfigResolvesRelativeCertPaths(t *testing.T) {
	dir := t.TempDir()
	cfg := `{"tokenUrl":"https://t/token","clientId":"c","vaultUrl":"https://v/api/v1/keyvault/orders","certFile":"cert.pem","keyFile":"key.pem","fullChainFile":"fullchain.pem","caFile":"ca.crt","bindings":[{"name":"t","ref":"secret://orders/t","path":"t"}]}`
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.CertFile != filepath.Join(dir, "cert.pem") || got.FullChainFile != filepath.Join(dir, "fullchain.pem") {
		t.Fatalf("cert paths not resolved: %+v", got)
	}
	if got.TokenURL != "https://t/token" || got.VaultURL != "https://v/api/v1/keyvault/orders" || len(got.Bindings) != 1 {
		t.Fatalf("config=%+v", got)
	}
}
