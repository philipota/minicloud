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

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/mfa"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/settings"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/transit"
	"github.com/philipota/minicloud/internal/vault"
)

type testEnv struct {
	t              *testing.T
	st             *store.Store
	srv            *Server
	ts             *httptest.Server
	ten            domain.Tenant
	ownerToken     string
	readerToken    string
	sec            *secrets.Service
	deletedBackups *[]string
}

type testProvider struct {
	deletedBackups *[]string
}

func (tp testProvider) PlanUpdate(cur, des domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}
func (tp testProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}, map[string]any{"port": 5432}, map[string]string{"password": "secret://orders/password"}, nil
}
func (tp testProvider) Action(ctx context.Context, op domain.Operation, r domain.Resource, action string) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	return tp.ActionWithParams(ctx, op, r, action, nil)
}
func (tp testProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	outputs := map[string]any{"port": 5432}
	switch action {
	case "backup":
		outputs["lastBackup"] = "/backups/" + r.UID + "/latest.tar.gz"
	case "delete-backup":
		if tp.deletedBackups != nil {
			*tp.deletedBackups = append(*tp.deletedBackups, params["backupPath"].(string))
		}
	}
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}, outputs, map[string]string{"password": "secret://orders/password"}, nil
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	t.Setenv("MINICLOUD_OIDC_ALLOW_LOOPBACK", "1")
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
	var deletedBackups []string
	rsvc.RegisterProvider("db", "postgresql", testProvider{deletedBackups: &deletedBackups})
	tokSvc := auth.NewTokenService(st)
	srv, err := New(Config{StateDir: dir}, Deps{Store: st, Settings: setSvc, Secrets: secSvc, Vault: vaultSvc, Transit: transitSvc, MFA: mfaSvc, Audit: al, Auth: &auth.Chain{Tokens: tokSvc}, Tokens: tokSvc, Catalog: cat, Quota: quota.NewService(st), Ops: ops, Resources: rsvc})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	t.Cleanup(srv.Close)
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
	return &testEnv{t: t, st: st, srv: srv, ts: ts, ten: ten, ownerToken: ot, readerToken: rt, sec: secSvc, deletedBackups: &deletedBackups}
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

func (e *testEnv) waitOperationTerminal(uid string) map[string]any {
	e.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		st, op, _ := e.do("GET", "/api/v1/operations/"+uid, e.ownerToken, nil, nil)
		if st == http.StatusOK {
			switch op["status"] {
			case "Succeeded", "Failed", "Canceled":
				return op
			}
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("opération %s non terminale: status=%d body=%v", uid, st, op)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (e *testEnv) runOperationAndWait(uid string) map[string]any {
	e.t.Helper()
	st, body, _ := e.do("POST", "/api/v1/operations/"+uid+"/run", e.ownerToken, nil, nil)
	if st != http.StatusAccepted {
		e.t.Fatalf("run operation=%d %v", st, body)
	}
	return e.waitOperationTerminal(uid)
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

func TestSettingsReset(t *testing.T) {
	e := newEnv(t)
	// Create a setting.
	status, body, _ := e.do("PUT", "/api/v1/settings/retention", e.ownerToken, map[string]any{"deletedRetentionDays": 30}, nil)
	if status != 200 || body["version"].(float64) != 1 {
		t.Fatalf("put setting=%d %v", status, body)
	}
	// Reset with matching If-Match resets to defaults and increments the version.
	status, body, _ = e.do("DELETE", "/api/v1/settings/retention", e.ownerToken, nil, map[string]string{"If-Match": `"1"`})
	if status != 200 || body["version"].(float64) != 2 {
		t.Fatalf("reset=%d %v", status, body)
	}
	status, got, _ := e.do("GET", "/api/v1/settings/retention", e.ownerToken, nil, nil)
	if status != 200 || !strings.Contains(mustJSON(got), `"deletedRetentionDays":7`) {
		t.Fatalf("reset defaults=%d %v", status, got)
	}
	// Update again, then stale If-Match reset is rejected.
	status, body, _ = e.do("PUT", "/api/v1/settings/retention", e.ownerToken, map[string]any{"deletedRetentionDays": 42}, map[string]string{"If-Match": `"2"`})
	if status != 200 || body["version"].(float64) != 3 {
		t.Fatalf("put again=%d %v", status, body)
	}
	if status, _, _ := e.do("DELETE", "/api/v1/settings/retention", e.ownerToken, nil, map[string]string{"If-Match": `"1"`}); status != 409 {
		t.Fatalf("stale reset=%d", status)
	}
	// Correct If-Match still works.
	status, body, _ = e.do("DELETE", "/api/v1/settings/retention", e.ownerToken, nil, map[string]string{"If-Match": `"3"`})
	if status != 200 || body["version"].(float64) != 4 {
		t.Fatalf("reset correct=%d %v", status, body)
	}
	// Unknown section -> 404.
	if status, _, _ := e.do("DELETE", "/api/v1/settings/nope", e.ownerToken, nil, nil); status != 404 {
		t.Fatalf("reset unknown=%d", status)
	}
	// reader cannot reset (settings/manage).
	if status, _, _ := e.do("DELETE", "/api/v1/settings/retention", e.readerToken, nil, nil); status != 403 {
		t.Fatalf("reader reset=%d", status)
	}
}
