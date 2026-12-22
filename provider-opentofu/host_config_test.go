package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestConfigureHostOnly(t *testing.T) {
	p := Provider()
	d := schema.TestResourceDataRaw(t, p.Schema, map[string]any{
		"host": []any{map[string]any{"transport": "local"}},
	})
	metaI, diags := p.ConfigureContextFunc(context.Background(), d)
	if diags.HasError() {
		t.Fatalf("configure host-only diags=%v", diags)
	}
	m, ok := metaI.(*providerMeta)
	if !ok {
		t.Fatalf("meta = %T", metaI)
	}
	if m.host == nil {
		t.Fatal("host transport not set")
	}
	if m.client != nil {
		t.Fatal("host-only config must not create an API client")
	}
	if m.hostPrefix != defaultHostPrefix || m.hostStateDir != defaultHostStateDir || m.hostSystemdDir != defaultHostSystemdDir {
		t.Fatalf("defaults = prefix %q state_dir %q systemd_dir %q", m.hostPrefix, m.hostStateDir, m.hostSystemdDir)
	}
	_ = m.host.Close()
}

func TestConfigureDiscoversHostCredentials(t *testing.T) {
	var tokenExchanged bool
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/auth/token", func(w http.ResponseWriter, r *http.Request) {
		tokenExchanged = true
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["clientId"] != "sp-1" || body["clientSecret"] != "s3cret" {
			http.Error(w, `{"error":{"code":"invalid_client","message":"bad"}}`, http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-1", "expires_in": 3600})
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	dir := t.TempDir()
	raw, err := json.Marshal(map[string]any{
		"endpoint":          ts.URL,
		"tenant":            "acme",
		"tenantUid":         "ten-1",
		"ownerPrincipalUid": "usr-1",
		"clientId":          "sp-1",
		"clientSecret":      "s3cret",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "provider-credentials.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	p := Provider()
	d := schema.TestResourceDataRaw(t, p.Schema, map[string]any{
		"host": []any{map[string]any{"transport": "local", "state_dir": dir}},
	})
	metaI, diags := p.ConfigureContextFunc(context.Background(), d)
	if diags.HasError() {
		t.Fatalf("configure discover diags=%v", diags)
	}
	m := metaI.(*providerMeta)
	if m.client == nil {
		t.Fatal("expected API client from discovered credentials")
	}
	if m.tenant != "acme" {
		t.Fatalf("tenant = %q, want acme", m.tenant)
	}
	tok, err := m.client.accessToken(context.Background())
	if err != nil || tok != "tok-1" {
		t.Fatalf("accessToken = %q err=%v", tok, err)
	}
	if !tokenExchanged {
		t.Fatal("expected token exchange against discovered endpoint")
	}
	_ = m.host.Close()
}

func TestConfigureEndpointDoesNotEagerlyDialHost(t *testing.T) {
	knownHosts := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(knownHosts, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	p := Provider()
	d := schema.TestResourceDataRaw(t, p.Schema, map[string]any{
		"endpoint": "http://127.0.0.1:1",
		"token":    "static",
		// A host block whose SSH transport would fail to dial (loopback port 1
		// is closed). Configure must not create it, since the explicit endpoint
		// path does not use the host transport.
		"host": []any{map[string]any{
			"transport":        "ssh",
			"address":          "127.0.0.1",
			"port":             1,
			"user":             "root",
			"known_hosts_file": knownHosts,
		}},
	})
	metaI, diags := p.ConfigureContextFunc(context.Background(), d)
	if diags.HasError() {
		t.Fatalf("configure diags=%v", diags)
	}
	m := metaI.(*providerMeta)
	if m.client == nil {
		t.Fatal("expected API client for explicit endpoint")
	}
	if m.host != nil {
		t.Fatal("endpoint config must not create a host transport (no eager dial)")
	}
}

func TestConfigureRejectsMissingTransport(t *testing.T) {
	p := Provider()
	d := schema.TestResourceDataRaw(t, p.Schema, map[string]any{})
	_, diags := p.ConfigureContextFunc(context.Background(), d)
	if !diags.HasError() {
		t.Fatal("expected configure to fail with no endpoint and no host block")
	}
}
