package server

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/philipota/minicloud/internal/credentials"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/secrets"
)

type credentialTestAdmin struct {
	mu           sync.Mutex
	users        map[string]string
	applyCalls   int
	revokeCalls  int
	lastPassword string
	applyErr     error
}

func (a *credentialTestAdmin) ApplyPassword(_ context.Context, username, password string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.applyCalls++
	a.lastPassword = password
	if a.applyErr != nil {
		return fmt.Errorf("engine rejected password %s: %w", password, a.applyErr)
	}
	if a.users == nil {
		a.users = map[string]string{}
	}
	a.users[username] = password
	return nil
}

func (a *credentialTestAdmin) RevokeUser(_ context.Context, username string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.revokeCalls++
	delete(a.users, username)
	return nil
}

func (a *credentialTestAdmin) password(username string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	value, ok := a.users[username]
	return value, ok
}

func (a *credentialTestAdmin) snapshot() (applyCalls, revokeCalls int, lastPassword string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.applyCalls, a.revokeCalls, a.lastPassword
}

type credentialTestProvider struct {
	sec   *secrets.Service
	admin *credentialTestAdmin
}

func (p *credentialTestProvider) PlanUpdate(cur, des domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}

func (p *credentialTestProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	ref := "secret://" + r.UID + "/password"
	if p.sec != nil {
		if _, err := p.sec.Put(ctx, r.TenantUID, r.UID, ref, []byte("admin-secret-value")); err != nil {
			if plain, revealErr := p.sec.Reveal(ctx, r.TenantUID, ref); revealErr != nil || string(plain) != "admin-secret-value" {
				return domain.ResourceStatus{}, nil, nil, err
			}
		}
	}
	outputs := map[string]any{"host": "127.0.0.1", "port": 5432, "username": "app"}
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, map[string]string{"password": ref}, nil
}

func (p *credentialTestProvider) CredentialDatabaseAdmin(context.Context, domain.Resource) (credentials.DatabaseAdmin, error) {
	if p.admin == nil {
		return nil, credentials.ErrDatabaseAdminUnavailable
	}
	return p.admin, nil
}

func setupCredentialTestResource(t *testing.T, e *testEnv, prov resources.Provider) string {
	t.Helper()
	e.srv.deps.Resources.RegisterProvider("db", "postgresql", prov)
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/projects", e.ownerToken, map[string]string{"name": "prod"}, nil); st != 201 {
		t.Fatalf("project=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/projects/prod/resourceGroups", e.ownerToken, map[string]string{"name": "data"}, nil); st != 201 {
		t.Fatalf("group=%d %v", st, body)
	}
	resPath := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	st, body, _ := e.do("PUT", resPath, e.ownerToken, map[string]any{"plan": "small", "spec": map[string]any{"storageGb": 10}}, nil)
	if st != 202 {
		t.Fatalf("resource put=%d %v", st, body)
	}
	op := body["operation"].(map[string]any)
	if st, body, _ := e.do("POST", "/api/v1/operations/"+op["uid"].(string)+"/run", e.ownerToken, nil, nil); st != 200 {
		t.Fatalf("run operation=%d %v", st, body)
	}
	return resPath
}

func TestDatabaseCredentialLeaseIssueListRevoke(t *testing.T) {
	e := newEnv(t)
	admin := &credentialTestAdmin{}
	resPath := setupCredentialTestResource(t, e, &credentialTestProvider{sec: e.sec, admin: admin})
	issuePath := resPath + "/credentials:issue"
	if st, _, _ := e.do("POST", issuePath, e.readerToken, map[string]any{"user": "app", "ttlSeconds": 600}, nil); st != 403 {
		t.Fatalf("reader credential issue=%d", st)
	}
	st, issued, _ := e.do("POST", issuePath, e.ownerToken, map[string]any{"user": "app", "ttlSeconds": 600}, nil)
	if st != 201 || issued["password"] == nil || issued["lease"] == nil {
		t.Fatalf("issue=%d %v", st, issued)
	}
	password := issued["password"].(string)
	lease := issued["lease"].(map[string]any)
	leaseUID := lease["uid"].(string)
	if password == "" || lease["secretRef"] == password || lease["status"] != "active" {
		t.Fatalf("lease=%v", lease)
	}
	if applied, ok := admin.password("app"); !ok || applied != password {
		t.Fatalf("password not applied to database: applied=%q want=%q ok=%v", applied, password, ok)
	}
	// List never exposes password/plaintext.
	st, list, _ := e.do("GET", resPath+"/credentials", e.ownerToken, nil, nil)
	if st != 200 || len(list["items"].([]any)) != 1 || strings.Contains(mustJSON(list), password) {
		t.Fatalf("list=%d %v", st, list)
	}
	// Duplicate active lease conflicts and does not reapply the password.
	if st, _, _ := e.do("POST", issuePath, e.ownerToken, map[string]any{"user": "app", "ttlSeconds": 600}, nil); st != 409 {
		t.Fatalf("duplicate issue status=%d", st)
	}
	if applyCalls, _, _ := admin.snapshot(); applyCalls != 1 {
		t.Fatalf("duplicate issue applied password again: calls=%d", applyCalls)
	}
	// Audit records metadata without password.
	_, audit, _ := e.do("GET", "/api/v1/tenants/acme/projects/prod/audit", e.ownerToken, nil, nil)
	if strings.Contains(mustJSON(audit), password) {
		t.Fatalf("audit leaked password: %v", audit)
	}
	if st, _, _ := e.do("DELETE", resPath+"/credentials/"+leaseUID, e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("revoke status=%d", st)
	}
	if _, ok := admin.password("app"); ok {
		t.Fatal("database user still present after revoke")
	}
	if _, revokeCalls, _ := admin.snapshot(); revokeCalls != 1 {
		t.Fatalf("revoke calls=%d want=1", revokeCalls)
	}
	_, list, _ = e.do("GET", resPath+"/credentials", e.ownerToken, nil, nil)
	if !strings.Contains(mustJSON(list), `"status":"revoked"`) {
		t.Fatalf("lease not revoked: %v", list)
	}
}

func TestDatabaseCredentialIssueFailureRollsBackWithoutLeakingPassword(t *testing.T) {
	e := newEnv(t)
	sentinel := errors.New("engine unavailable")
	admin := &credentialTestAdmin{applyErr: sentinel}
	resPath := setupCredentialTestResource(t, e, &credentialTestProvider{sec: e.sec, admin: admin})
	st, body, _ := e.do("POST", resPath+"/credentials:issue", e.ownerToken, map[string]any{"user": "app", "ttlSeconds": 600}, nil)
	if st != 500 {
		t.Fatalf("issue status=%d body=%v want=500", st, body)
	}
	applyCalls, revokeCalls, attemptedPassword := admin.snapshot()
	if applyCalls != 1 || attemptedPassword == "" {
		t.Fatalf("apply calls=%d password-received=%v", applyCalls, attemptedPassword != "")
	}
	if revokeCalls != 1 {
		t.Fatalf("database rollback calls=%d want=1", revokeCalls)
	}
	raw := mustJSON(body)
	if strings.Contains(raw, attemptedPassword) {
		t.Fatalf("response leaked password: %s", raw)
	}
	// The lease is rolled back and its encrypted secret deleted.
	st, list, _ := e.do("GET", resPath+"/credentials", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("list=%d %v", st, list)
	}
	items := list["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("rolled back leases=%v", items)
	}
	lease := items[0].(map[string]any)
	if lease["status"] != "revoked" {
		t.Fatalf("lease not rolled back: %v", lease)
	}
	if _, err := e.st.GetSecretForTenant(context.Background(), e.ten.UID, lease["secretRef"].(string)); err == nil {
		t.Fatal("orphan lease secret left after failed issue")
	}
	// Audit never exposes the attempted password.
	_, audit, _ := e.do("GET", "/api/v1/tenants/acme/projects/prod/audit", e.ownerToken, nil, nil)
	if strings.Contains(mustJSON(audit), attemptedPassword) {
		t.Fatalf("audit leaked password: %v", audit)
	}
}
