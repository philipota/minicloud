package main

import (
	"context"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/philipota/minicloud/internal/host"
)

// setupTransport is a fake host transport for the setup resource. It keeps an
// in-memory file map (recording write modes) and dials for real so an
// httptest server can serve the setup endpoint over the transport.
type setupTransport struct {
	host.Transport
	mu      sync.Mutex
	files   map[string][]byte
	modes   map[string]fs.FileMode
	removed []string
}

func newSetupTransport() *setupTransport {
	return &setupTransport{files: map[string][]byte{}, modes: map[string]fs.FileMode{}}
}

func (s *setupTransport) ReadFile(_ context.Context, path string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b, ok := s.files[path]; ok {
		return b, nil
	}
	return nil, os.ErrNotExist
}

func (s *setupTransport) WriteFile(_ context.Context, path string, data []byte, mode fs.FileMode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[path] = append([]byte(nil), data...)
	s.modes[path] = mode
	return nil
}

func (s *setupTransport) Exists(_ context.Context, path string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.files[path]
	return ok, nil
}

func (s *setupTransport) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, address)
}

func (s *setupTransport) Remove(_ context.Context, path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removed = append(s.removed, path)
	return nil
}

func (s *setupTransport) RemoveAll(_ context.Context, path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removed = append(s.removed, path)
	return nil
}

func setupData(t *testing.T, cfg map[string]any) *schema.ResourceData {
	t.Helper()
	return schema.TestResourceDataRaw(t, resourceHostSetup().Schema, cfg)
}

func setupInstallJSON(prefix, stateDir, listen string) []byte {
	b, _ := json.Marshal(map[string]any{"prefix": prefix, "stateDir": stateDir, "listen": listen})
	return b
}

func TestHostSetupCreatesTenantAndCredentialsFile(t *testing.T) {
	var gotToken, gotTenant, gotSubject, gotEmail string
	var gotGroups []string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/setup", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		gotToken, _ = body["token"].(string)
		gotTenant, _ = body["tenant"].(string)
		gotSubject, _ = body["adminSubject"].(string)
		gotEmail, _ = body["adminEmail"].(string)
		if gs, ok := body["adminGroups"].([]any); ok {
			for _, g := range gs {
				gotGroups = append(gotGroups, g.(string))
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tenant":            map[string]any{"uid": "ten-1", "name": "acme"},
			"ownerPrincipalUid": "usr-1",
			"servicePrincipal":  map[string]any{"clientId": "sp-1", "clientSecret": "s3cret", "role": "owner"},
		})
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	listen := strings.TrimPrefix(ts.URL, "http://")
	prefix := "/opt/minicloud"
	stateDir := "/var/lib/minicloud"

	st := newSetupTransport()
	st.files[filepath.Join(prefix, "install.json")] = setupInstallJSON(prefix, stateDir, listen)
	st.files[filepath.Join(stateDir, "setup.token")] = []byte("tok-123")

	d := setupData(t, map[string]any{
		"prefix":        prefix,
		"state_dir":     stateDir,
		"tenant":        "acme",
		"admin_subject": "alice",
		"admin_email":   "alice@example.test",
		"admin_groups":  []any{"ops", "platform"},
	})

	if diags := resourceHostSetup().CreateContext(context.Background(), d, &providerMeta{host: st}); diags.HasError() {
		t.Fatalf("create diags = %v", diags)
	}
	if d.Id() != "acme" {
		t.Fatalf("id = %q, want acme", d.Id())
	}
	if got := d.Get("tenant_uid").(string); got != "ten-1" {
		t.Fatalf("tenant_uid = %q, want ten-1", got)
	}
	if got := d.Get("owner_principal_uid").(string); got != "usr-1" {
		t.Fatalf("owner_principal_uid = %q, want usr-1", got)
	}
	if got := d.Get("client_id").(string); got != "sp-1" {
		t.Fatalf("client_id = %q, want sp-1", got)
	}
	if got := d.Get("client_secret").(string); got != "s3cret" {
		t.Fatalf("client_secret = %q, want s3cret", got)
	}
	if got := d.Get("endpoint").(string); got != "http://"+listen {
		t.Fatalf("endpoint = %q, want http://%s", got, listen)
	}
	wantCredsFile := filepath.Join(stateDir, "provider-credentials.json")
	if got := d.Get("credentials_file").(string); got != wantCredsFile {
		t.Fatalf("credentials_file = %q, want %q", got, wantCredsFile)
	}

	// The credentials file must have been written 0600 with the exact keys.
	credsRaw, ok := st.files[wantCredsFile]
	if !ok {
		t.Fatalf("credentials file %q not written", wantCredsFile)
	}
	var creds hostCredentials
	if err := json.Unmarshal(credsRaw, &creds); err != nil {
		t.Fatalf("parse credentials file: %v", err)
	}
	if creds.Endpoint != "http://"+listen || creds.Tenant != "acme" || creds.TenantUID != "ten-1" ||
		creds.OwnerPrincipalUID != "usr-1" || creds.ClientID != "sp-1" || creds.ClientSecret != "s3cret" {
		t.Fatalf("credentials file = %+v", creds)
	}
	if st.modes[wantCredsFile] != 0o600 {
		t.Fatalf("credentials file mode = %o, want 600", st.modes[wantCredsFile])
	}

	// The setup request must carry the token, tenant, admin and groups.
	if gotToken != "tok-123" || gotTenant != "acme" || gotSubject != "alice" || gotEmail != "alice@example.test" {
		t.Fatalf("setup request = token=%q tenant=%q subject=%q email=%q", gotToken, gotTenant, gotSubject, gotEmail)
	}
	if len(gotGroups) != 2 || gotGroups[0] != "ops" || gotGroups[1] != "platform" {
		t.Fatalf("setup request groups = %v", gotGroups)
	}
}

func TestHostSetupImportReadsCredentialsFile(t *testing.T) {
	prefix := "/opt/minicloud"
	stateDir := "/var/lib/minicloud"
	credsPath := filepath.Join(stateDir, "provider-credentials.json")

	st := newSetupTransport()
	creds := hostCredentials{
		Endpoint:          "http://127.0.0.1:8443",
		Tenant:            "acme",
		TenantUID:         "ten-1",
		OwnerPrincipalUID: "usr-1",
		ClientID:          "sp-1",
		ClientSecret:      "s3cret",
	}
	raw, _ := json.Marshal(creds)
	st.files[credsPath] = raw

	d := setupData(t, map[string]any{
		"prefix":        prefix,
		"state_dir":     stateDir,
		"tenant":        "acme",
		"admin_subject": "alice",
	})
	d.SetId("acme")

	got, err := resourceHostSetup().Importer.StateContext(context.Background(), d, &providerMeta{host: st})
	if err != nil {
		t.Fatalf("import err = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("import returned %d resources, want 1", len(got))
	}
	rd := got[0]
	if rd.Id() != "acme" {
		t.Fatalf("import id = %q, want acme", rd.Id())
	}
	if rd.Get("tenant_uid").(string) != "ten-1" || rd.Get("owner_principal_uid").(string) != "usr-1" {
		t.Fatalf("import tenant/owner = %q/%q", rd.Get("tenant_uid"), rd.Get("owner_principal_uid"))
	}
	if rd.Get("client_id").(string) != "sp-1" || rd.Get("client_secret").(string) != "s3cret" {
		t.Fatalf("import client = %q/%q", rd.Get("client_id"), rd.Get("client_secret"))
	}
	if rd.Get("endpoint").(string) != "http://127.0.0.1:8443" {
		t.Fatalf("import endpoint = %q", rd.Get("endpoint"))
	}
	if rd.Get("credentials_file").(string) != credsPath {
		t.Fatalf("import credentials_file = %q", rd.Get("credentials_file"))
	}
}

func TestHostSetupMissingTokenFails(t *testing.T) {
	prefix := "/opt/minicloud"
	stateDir := "/var/lib/minicloud"

	st := newSetupTransport()
	st.files[filepath.Join(prefix, "install.json")] = setupInstallJSON(prefix, stateDir, "127.0.0.1:8443")
	// No setup.token and no provider-credentials.json.

	d := setupData(t, map[string]any{
		"prefix":        prefix,
		"state_dir":     stateDir,
		"tenant":        "acme",
		"admin_subject": "alice",
	})

	diags := resourceHostSetup().CreateContext(context.Background(), d, &providerMeta{host: st})
	if !diags.HasError() {
		t.Fatal("expected create to fail when the setup token is missing")
	}
	if !strings.Contains(diags[0].Summary, "token") {
		t.Fatalf("unexpected error summary: %v", diags[0].Summary)
	}
}

func TestHostSetupReadVerifiesHostCredentialsNotProviderClient(t *testing.T) {
	// Host API (the endpoint recorded in provider-credentials.json): token
	// exchange then a tenant list containing the host tenant.
	hostMux := http.NewServeMux()
	hostMux.HandleFunc("/api/v1/auth/token", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["clientId"] != "sp-host" || body["clientSecret"] != "host-secret" {
			http.Error(w, `{"error":{"code":"invalid_client","message":"bad"}}`, http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-host", "expires_in": 3600})
	})
	hostMux.HandleFunc("/api/v1/tenants", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-host" {
			http.Error(w, `{"error":{"code":"unauthorized","message":"bad"}}`, http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]string{{"uid": "ten-host", "name": "acme"}}})
	})
	hostTS := httptest.NewServer(hostMux)
	defer hostTS.Close()

	// A provider client pointing at a different endpoint whose tenant list is
	// empty. If Read inherited m.client it would clear the ID (drift/recreate).
	otherMux := http.NewServeMux()
	otherMux.HandleFunc("/api/v1/auth/token", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-other", "expires_in": 3600})
	})
	otherMux.HandleFunc("/api/v1/tenants", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
	})
	otherTS := httptest.NewServer(otherMux)
	defer otherTS.Close()
	otherClient, err := NewClient(otherTS.URL, "", "sp-other", "other-secret")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	prefix := "/opt/minicloud"
	stateDir := "/var/lib/minicloud"
	credsPath := filepath.Join(stateDir, "provider-credentials.json")

	st := newSetupTransport()
	creds := hostCredentials{
		Endpoint:          hostTS.URL,
		Tenant:            "acme",
		TenantUID:         "ten-host",
		OwnerPrincipalUID: "usr-1",
		ClientID:          "sp-host",
		ClientSecret:      "host-secret",
	}
	raw, _ := json.Marshal(creds)
	st.files[credsPath] = raw

	d := setupData(t, map[string]any{
		"prefix":        prefix,
		"state_dir":     stateDir,
		"tenant":        "acme",
		"admin_subject": "alice",
	})
	d.SetId("acme")

	meta := &providerMeta{host: st, client: otherClient}
	if diags := resourceHostSetup().ReadContext(context.Background(), d, meta); diags.HasError() {
		t.Fatalf("read diags = %v", diags)
	}
	if d.Id() != "acme" {
		t.Fatalf("read cleared id = %q; must verify against host credentials, not provider client", d.Id())
	}
	if d.Get("tenant_uid").(string) != "ten-host" {
		t.Fatalf("tenant_uid = %q, want ten-host", d.Get("tenant_uid"))
	}
}

func TestHostSetupDeletePreservesTenant(t *testing.T) {
	prefix := "/opt/minicloud"
	stateDir := "/var/lib/minicloud"
	credsPath := filepath.Join(stateDir, "provider-credentials.json")

	st := newSetupTransport()
	st.files[credsPath] = []byte(`{"endpoint":"http://127.0.0.1:8443","tenant":"acme"}`)

	d := setupData(t, map[string]any{
		"prefix":        prefix,
		"state_dir":     stateDir,
		"tenant":        "acme",
		"admin_subject": "alice",
	})
	d.SetId("acme")

	if diags := resourceHostSetup().DeleteContext(context.Background(), d, &providerMeta{host: st}); diags.HasError() {
		t.Fatalf("delete diags = %v", diags)
	}
	if d.Id() != "" {
		t.Fatalf("delete did not clear id: %q", d.Id())
	}
	if _, ok := st.files[credsPath]; !ok {
		t.Fatal("delete must preserve the credentials file")
	}
	if len(st.removed) != 0 {
		t.Fatalf("delete performed removes: %v", st.removed)
	}
}
