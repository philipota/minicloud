package releases

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func signedTestRelease(t *testing.T, key []byte) ReleaseInfo {
	t.Helper()
	rel := ReleaseInfo{
		Version: "1.2.0", Image: "registry.home.lab/acme/prod/app", Tag: "v1.2.0",
		Digest: "sha256:" + strings.Repeat("a", 64), SourceCommit: "0123456789abcdef", Task: "NextBuild@1",
	}
	signed, err := Sign(key, rel)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func TestForgejoResolveOfficialReleaseAndAttestation(t *testing.T) {
	key := []byte("test-attestation-key")
	signed := signedTestRelease(t, key)
	raw, _ := json.Marshal(signed)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token secret-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/repos/acme/app/releases":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 2, "tag_name": "v1.3.0-rc1", "draft": false, "prerelease": true, "assets": []map[string]any{{"name": "release.json", "browser_download_url": server.URL + "/assets/release-rc.json"}}},
				{"id": 1, "tag_name": "v1.2.0", "draft": false, "prerelease": false, "assets": []map[string]any{{"name": "release.json", "browser_download_url": server.URL + "/assets/release.json"}}},
			})
		case "/assets/release.json":
			_, _ = w.Write(raw)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := &ForgejoClient{BaseURL: server.URL, Token: "secret-token", HTTPClient: server.Client()}
	rel, err := client.Resolve(context.Background(), "acme/app", "release.json", key, "acme", "prod")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if rel.Tag != "v1.2.0" || rel.ImageRef() != "registry.home.lab/acme/prod/app@sha256:"+strings.Repeat("a", 64) {
		t.Fatalf("release=%+v", rel)
	}
}

func TestResolveRejectsBadAttestationAndNamespace(t *testing.T) {
	key := []byte("test-attestation-key")
	signed := signedTestRelease(t, key)
	if _, err := ResolveReleaseBytes([]byte(`{"version":"1.2.0"}`), key, "acme", "prod"); err == nil {
		t.Fatal("incomplete release accepted")
	}
	tampered := signed
	tampered.Digest = "sha256:" + strings.Repeat("b", 64)
	raw, _ := json.Marshal(tampered)
	if _, err := ResolveReleaseBytes(raw, key, "acme", "prod"); err == nil {
		t.Fatal("tampered release accepted")
	}
	other := signedTestRelease(t, key)
	other.Image = "registry.home.lab/other/prod/app"
	other, _ = Sign(key, other)
	raw, _ = json.Marshal(other)
	if _, err := ResolveReleaseBytes(raw, key, "acme", "prod"); err == nil {
		t.Fatal("cross-namespace release accepted")
	}
	badDigest := signedTestRelease(t, key)
	badDigest.Digest = "sha256:not-a-digest"
	if _, err := Sign(key, badDigest); err != nil {
		// Sign itself may validate; either way Resolve must reject.
	}
	raw, _ = json.Marshal(badDigest)
	if _, err := ResolveReleaseBytes(raw, key, "acme", "prod"); err == nil {
		t.Fatal("invalid digest release accepted")
	}
}

func TestValidateImageNamespaceGrammar(t *testing.T) {
	if err := ValidateImageNamespace("registry.home.lab/acme/prod/app", "acme", "prod"); err != nil {
		t.Fatalf("valid namespace rejected: %v", err)
	}
	for _, bad := range []string{
		"registry.home.lab/acme/app", "registry.home.lab/acme/prod", "registry.home.lab/acme/prod/app/extra",
		"registry.home.lab/other/prod/app", "registry.home.lab/acme/other/app", "", "bad host/acme/prod/app",
	} {
		if err := ValidateImageNamespace(bad, "acme", "prod"); err == nil {
			t.Fatalf("invalid namespace accepted: %q", bad)
		}
	}
}

func TestLoadOrCreateAttestationKeyIdempotentAndPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "attestation.key")
	key1, err := LoadOrCreateKey(path)
	if err != nil || len(key1) != 32 {
		t.Fatalf("key1 len=%d err=%v", len(key1), err)
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("key mode err=%v st=%v", err, st)
	}
	key2, err := LoadOrCreateKey(path)
	if err != nil || string(key1) != string(key2) {
		t.Fatalf("key not stable err=%v", err)
	}
}

func TestForgejoClientBasicAuth(t *testing.T) {
	key := []byte("k")
	signed, _ := Sign(key, ReleaseInfo{Version: "1.0.0", Image: "registry.home.lab/acme/prod/app", Tag: "v1.0.0", Digest: "sha256:" + strings.Repeat("c", 64), Task: "StaticBuild@1"})
	raw, _ := json.Marshal(signed)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "admin" || pass != "pw" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/v1/repos/acme/app/releases" {
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 1, "tag_name": "v1.0.0", "assets": []map[string]any{{"name": "release.json", "browser_download_url": server.URL + "/release.json"}}}})
			return
		}
		if r.URL.Path == "/release.json" {
			_, _ = w.Write(raw)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	client := &ForgejoClient{BaseURL: server.URL, Username: "admin", Password: "pw", HTTPClient: server.Client()}
	if _, err := client.Resolve(context.Background(), "acme/app", "release.json", key, "acme", "prod"); err != nil {
		t.Fatalf("resolve basic auth: %v", err)
	}
}
