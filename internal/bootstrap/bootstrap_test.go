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

func TestBootstrapExposesIngressDNSConfig(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	res, err := Bootstrap(context.Background(), Options{
		StateDir: dir, ListenAddr: "127.0.0.1:9443", PublicURL: "https://cloud.example",
		DNSListen: "127.0.0.1:15353", IngressHTTPListen: "127.0.0.1:18080", IngressHTTPSListen: "127.0.0.1:18443",
		ACMEEmail: "admin@example.test", TLSCertFile: "/etc/minicloud/cert.pem", TLSKeyFile: "/etc/minicloud/key.pem", PublicIP: "203.0.113.10",
	})
	if err != nil || res.ListenAddr != "127.0.0.1:9443" {
		t.Fatalf("bootstrap=%+v err=%v", res, err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != "127.0.0.1:9443" || cfg.DNSListen != "127.0.0.1:15353" || cfg.IngressHTTPListen != "127.0.0.1:18080" || cfg.IngressHTTPSListen != "127.0.0.1:18443" || cfg.ACMEEmail != "admin@example.test" || cfg.PublicIP != "203.0.113.10" {
		t.Fatalf("config=%+v", cfg)
	}
}

func TestBootstrapPersistsRuntimeBackendAndLoadDoesNotOverrideFromEnv(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	t.Setenv("MINICLOUD_RUNTIME_BACKEND", "")
	if _, err := Bootstrap(context.Background(), Options{StateDir: dir, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil || cfg.RuntimeBackend != "local-systemd-podman" {
		t.Fatalf("cfg=%+v err=%v", cfg, err)
	}
	t.Setenv("MINICLOUD_RUNTIME_BACKEND", "k3s")
	cfg, err = LoadConfig(dir)
	if err != nil || cfg.RuntimeBackend != "local-systemd-podman" {
		t.Fatalf("persisted backend overridden by env: %+v err=%v", cfg, err)
	}
	if _, err := Bootstrap(context.Background(), Options{StateDir: dir, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example"}); err == nil || !strings.Contains(err.Error(), "changement") {
		t.Fatalf("backend change accepted: %v", err)
	}
	dir2 := filepath.Join(t.TempDir(), "state2")
	if _, err := Bootstrap(context.Background(), Options{StateDir: dir2, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example", RuntimeBackend: "k3s"}); err != nil {
		t.Fatalf("k3s rejected: %v", err)
	}
	if cfg, err := LoadConfig(dir2); err != nil || cfg.RuntimeBackend != "k3s" {
		t.Fatalf("k3s config=%+v err=%v", cfg, err)
	}
}

func TestOpenServerAcceptsPersistedK3sBackend(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	raw := `{"listenAddr":"127.0.0.1:0","stateDir":"` + dir + `","publicUrl":"https://cloud.example","databaseMode":"sqlite","runtimeBackend":"k3s"}`
	if err := os.WriteFile(filepath.Join(dir, "bootstrap.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, err := OpenServer(context.Background(), dir)
	if err != nil {
		t.Fatalf("k3s OpenServer err=%v", err)
	}
	srv.Close()
}
