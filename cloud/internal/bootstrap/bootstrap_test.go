package bootstrap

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

func TestBootstrapAndFirstRunSetup(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	res, err := Bootstrap(context.Background(), Options{StateDir: dir, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example"})
	if err != nil {
		t.Fatal(err)
	}
	if res.SetupToken == "" || len(res.SetupToken) < 20 {
		t.Fatal("missing setup token")
	}
	for _, p := range []string{"secrets.key", "state.db", "bootstrap.json", "setup.token"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Fatalf("missing %s: %v", p, err)
		}
	}
	cfgRaw, _ := os.ReadFile(filepath.Join(dir, "bootstrap.json"))
	if strings.Contains(string(cfgRaw), "setupToken") || strings.Contains(string(cfgRaw), "secret") {
		t.Fatalf("boot config leaks: %s", cfgRaw)
	}
	srv, err := OpenServer(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	payload, _ := json.Marshal(map[string]any{"token": res.SetupToken, "tenant": "acme", "adminSubject": "alice", "adminEmail": "alice@example.test"})
	resp, err := http.Post(ts.URL+"/api/v1/setup", "application/json", strings.NewReader(string(payload)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("setup=%d", resp.StatusCode)
	}
	resp2, err := http.Post(ts.URL+"/api/v1/setup", "application/json", strings.NewReader(string(payload)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode == 201 {
		t.Fatal("setup replay allowed")
	}
}
