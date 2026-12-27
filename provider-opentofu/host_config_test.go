package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
	if m.tenant != "ten-1" {
		t.Fatalf("tenant = %q, want ten-1 (immutable UID)", m.tenant)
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

func TestConfigureMixedEndpointHostKeepsHostDirs(t *testing.T) {
	p := Provider()
	d := schema.TestResourceDataRaw(t, p.Schema, map[string]any{
		"endpoint": "http://127.0.0.1:1",
		"token":    "static",
		"host": []any{map[string]any{
			"transport":   "local",
			"prefix":      "/opt/custom",
			"state_dir":   "/var/lib/custom",
			"systemd_dir": "/etc/custom",
		}},
	})
	metaI, diags := p.ConfigureContextFunc(context.Background(), d)
	if diags.HasError() {
		t.Fatalf("configure mixed diags=%v", diags)
	}
	m := metaI.(*providerMeta)
	if m.client == nil {
		t.Fatal("expected API client for explicit endpoint")
	}
	if m.host != nil {
		t.Fatal("mixed config must not eagerly create the host transport")
	}
	if m.hostPrefix != "/opt/custom" || m.hostStateDir != "/var/lib/custom" || m.hostSystemdDir != "/etc/custom" {
		t.Fatalf("host dirs = %q %q %q, want the host block values", m.hostPrefix, m.hostStateDir, m.hostSystemdDir)
	}
}

func TestHostTransportLazyCached(t *testing.T) {
	m := &providerMeta{hostConfig: &hostConfig{transport: "local"}}
	t1, err := m.hostTransport()
	if err != nil {
		t.Fatalf("hostTransport: %v", err)
	}
	t2, err := m.hostTransport()
	if err != nil {
		t.Fatalf("hostTransport: %v", err)
	}
	if t1 != t2 {
		t.Fatal("expected the lazy host transport to be cached across callbacks")
	}
	_ = t1.Close()
}

func TestHostTransportNotConfigured(t *testing.T) {
	if _, err := (&providerMeta{}).hostTransport(); err == nil {
		t.Fatal("expected error when no host transport is configured")
	}
}

func TestAPIResourceRejectsHostOnlyMeta(t *testing.T) {
	// A host-only provider meta has no API client; API resources must fail
	// with a clear diagnostic instead of a nil-pointer panic.
	d := schema.TestResourceDataRaw(t, resourceProject().Schema, map[string]any{"name": "demo"})
	diags := resourceProject().CreateContext(context.Background(), d, &providerMeta{client: nil})
	if !diags.HasError() {
		t.Fatal("expected API resource to reject a host-only meta")
	}
	if !strings.Contains(diags[0].Summary, "platform credentials") {
		t.Fatalf("unexpected diagnostic summary: %q", diags[0].Summary)
	}
}
