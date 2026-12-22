package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/audit"
	"github.com/philipota/arp-homelab/cloud/internal/auth"
	"github.com/philipota/arp-homelab/cloud/internal/catalog"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/mfa"
	"github.com/philipota/arp-homelab/cloud/internal/operations"
	"github.com/philipota/arp-homelab/cloud/internal/quota"
	"github.com/philipota/arp-homelab/cloud/internal/resources"
	"github.com/philipota/arp-homelab/cloud/internal/secrets"
	"github.com/philipota/arp-homelab/cloud/internal/settings"
	"github.com/philipota/arp-homelab/cloud/internal/store"
	"github.com/philipota/arp-homelab/cloud/internal/transit"
	"github.com/philipota/arp-homelab/cloud/internal/vault"
)

type testEnv struct {
	t           *testing.T
	st          *store.Store
	srv         *Server
	ts          *httptest.Server
	ten         domain.Tenant
	ownerToken  string
	readerToken string
	sec         *secrets.Service
}

type testProvider struct{}

func (testProvider) PlanUpdate(cur, des domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}
func (testProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}, map[string]any{"port": 5432}, map[string]string{"password": "secret://orders/password"}, nil
}
func (testProvider) Action(ctx context.Context, op domain.Operation, r domain.Resource, action string) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}, map[string]any{"port": 5432}, map[string]string{"password": "secret://orders/password"}, nil
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, _ := secrets.LoadOrCreateKey(filepath.Join(dir, "k.key"))
	secSvc, _ := secrets.NewService(st, key)
	vaultSvc, _ := vault.NewService(st, key)
	transitSvc, _ := transit.NewService(st, key)
	mfaSvc := mfa.NewService(st, secSvc)
	setSvc := settings.NewService(st, secSvc)
	al := audit.NewLogger(st)
	ops := operations.NewManager(st, al)
	cat := catalog.NewRegistry()
	_ = cat.Register(catalog.ResourceType{Provider: "db", Kind: "postgresql", Name: "PostgreSQL", Plans: []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 10}}})
	rsvc := resources.NewService(st, cat, ops, al, quota.NewService(st))
	rsvc.RegisterProvider("db", "postgresql", testProvider{})
	tokSvc := auth.NewTokenService(st)
	srv, err := New(Config{StateDir: dir}, Deps{Store: st, Settings: setSvc, Secrets: secSvc, Vault: vaultSvc, Transit: transitSvc, MFA: mfaSvc, Audit: al, Auth: &auth.Chain{Tokens: tokSvc}, Tokens: tokSvc, Catalog: cat, Quota: quota.NewService(st), Ops: ops, Resources: rsvc})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	tu, _ := domain.NewUID()
	ten := domain.Tenant{UID: tu, Name: "acme"}
	if err := st.CreateTenant(ctx, ten); err != nil {
		t.Fatal(err)
	}
	owner, _ := st.UpsertUserBySubject(ctx, tu, "owner", "o@example.test", "Owner", nil)
	reader, _ := st.UpsertUserBySubject(ctx, tu, "reader", "r@example.test", "Reader", nil)
	ra1, _ := domain.NewUID()
	_ = st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: ra1, PrincipalUID: owner.UID, Role: "owner", ScopeType: "tenant", ScopeUID: tu, TenantUID: tu})
	ra2, _ := domain.NewUID()
	_ = st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: ra2, PrincipalUID: reader.UID, Role: "reader", ScopeType: "tenant", ScopeUID: tu, TenantUID: tu})
	ot, _, _ := tokSvc.Generate(ctx, owner.UID, time.Hour)
	rt, _, _ := tokSvc.Generate(ctx, reader.UID, time.Hour)
	return &testEnv{t: t, st: st, srv: srv, ts: ts, ten: ten, ownerToken: ot, readerToken: rt, sec: secSvc}
}

func (e *testEnv) do(method, path, token string, body any, headers map[string]string) (int, map[string]any, http.Header) {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, e.ts.URL+path, rd)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out, res.Header
}

func TestFoundationAPIOrgSettingsRBACAndTokens(t *testing.T) {
	e := newEnv(t)
	if status, _, _ := e.do("GET", "/healthz", "", nil, nil); status != 200 {
		t.Fatalf("health=%d", status)
	}
	if status, body, _ := e.do("GET", "/api/v1/me", "", nil, nil); status != 401 || body["error"] == nil {
		t.Fatalf("unauth=%d %v", status, body)
	}
	if status, _, _ := e.do("GET", "/api/v1/openapi.json", "", nil, nil); status != 200 {
		t.Fatalf("openapi=%d", status)
	}
	status, body, _ := e.do("GET", "/api/v1/me", e.ownerToken, nil, nil)
	if status != 200 || body["uid"] == "" {
		t.Fatalf("me=%d %v", status, body)
	}
	status, body, _ = e.do("PUT", "/api/v1/settings/identity", e.ownerToken, map[string]string{"issuer": "https://auth.example", "clientId": "portal", "clientSecret": "top-secret"}, nil)
	if status != 200 || strings.Contains(mustJSON(body), "top-secret") {
		t.Fatalf("settings=%d %s", status, mustJSON(body))
	}
	status, body, hdr := e.do("GET", "/api/v1/settings/identity", e.ownerToken, nil, nil)
	if status != 200 || strings.Contains(mustJSON(body), "top-secret") || hdr.Get("ETag") == "" {
		t.Fatalf("settings get=%d %s hdr=%v", status, mustJSON(body), hdr)
	}
	if status, _, _ = e.do("PUT", "/api/v1/settings/identity", e.ownerToken, map[string]string{"issuer": "https://x.example", "clientId": "x"}, map[string]string{"If-Match": `"0"`}); status != 409 {
		t.Fatalf("etag conflict=%d", status)
	}
	status, body, _ = e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil)
	if status != 201 {
		t.Fatalf("project create=%d %v", status, body)
	}
	if status, _, _ = e.do("POST", "/api/v1/tenants/acme/projects", e.readerToken, map[string]string{"name": "other"}, nil); status != 403 {
		t.Fatalf("reader create=%d", status)
	}
	status, sp, _ := e.do("POST", "/api/v1/tenants/acme/servicePrincipals", e.ownerToken, map[string]string{"name": "ci"}, nil)
	if status != 201 {
		t.Fatalf("sp create=%d %v", status, sp)
	}
	status, tok, _ := e.do("POST", "/api/v1/auth/token", "", map[string]string{"clientId": sp["clientId"].(string), "clientSecret": sp["clientSecret"].(string)}, nil)
	if status != 200 || tok["access_token"] == "" {
		t.Fatalf("token=%d %v", status, tok)
	}
}

func mustJSON(v any) string { raw, _ := json.Marshal(v); return string(raw) }
