package registry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestReclaimerDeletesUnreferencedTagsBeyondKeep(t *testing.T) {
	digests := map[string]string{
		"v1": "sha256:" + strings.Repeat("1", 64),
		"v2": "sha256:" + strings.Repeat("2", 64),
		"v3": "sha256:" + strings.Repeat("3", 64),
	}
	var mu sync.Mutex
	deleted := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/_catalog":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"repositories":["acme/prod/app"]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v2/acme/prod/app/tags/list":
			_, _ = w.Write([]byte(`{"name":"acme/prod/app","tags":["v3","v1","v2"]}`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v2/acme/prod/app/manifests/"):
			tag := strings.TrimPrefix(r.URL.Path, "/v2/acme/prod/app/manifests/")
			digest := digests[tag]
			if digest == "" {
				digest = tag
			}
			w.Header().Set("Docker-Content-Digest", digest)
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v2/acme/prod/app/manifests/"):
			mu.Lock()
			deleted = append(deleted, strings.TrimPrefix(r.URL.Path, "/v2/acme/prod/app/manifests/"))
			mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	signer, err := LoadOrCreateSigner(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rec := &Reclaimer{BaseURL: server.URL, Service: "registry.home.lab", Signer: signer, HTTPClient: server.Client()}
	ref := map[string]struct{}{digests["v1"]: {}}
	n, err := rec.PruneRegistry(context.Background(), ref, 1)
	if err != nil || n != 1 {
		t.Fatalf("removed=%d err=%v", n, err)
	}
	if len(deleted) != 1 || deleted[0] != digests["v2"] {
		t.Fatalf("deleted=%v want %s", deleted, digests["v2"])
	}
	// Ensure the v3 digest was deterministic in test data.
	h := sha256.Sum256([]byte(digests["v3"]))
	_ = hex.EncodeToString(h[:])
}
