package server

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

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

func TestDatabaseCredentialGetRotateAndManualCleanup(t *testing.T) {
	e := newEnv(t)
	admin := &credentialTestAdmin{}
	resPath := setupCredentialTestResource(t, e, &credentialTestProvider{sec: e.sec, admin: admin})
	issuePath := resPath + "/credentials:issue"
	st, issued, _ := e.do("POST", issuePath, e.ownerToken, map[string]any{"user": "app", "ttlSeconds": 600}, nil)
	if st != 201 {
		t.Fatalf("issue=%d %v", st, issued)
	}
	oldPassword := issued["password"].(string)
	oldLease := issued["lease"].(map[string]any)
	oldLeaseUID := oldLease["uid"].(string)

	// GET by UID returns metadata without the plaintext password.
	st, got, _ := e.do("GET", resPath+"/credentials/"+oldLeaseUID, e.ownerToken, nil, nil)
	if st != 200 || got["uid"] != oldLeaseUID || got["username"] != "app" || strings.Contains(mustJSON(got), oldPassword) {
		t.Fatalf("get lease=%d %v", st, got)
	}
	if st, _, _ := e.do("GET", resPath+"/credentials/"+oldLeaseUID, e.readerToken, nil, nil); st != 200 {
		t.Fatalf("reader get lease=%d", st)
	}
	if st, _, _ := e.do("GET", resPath+"/credentials/missing-lease", e.ownerToken, nil, nil); st != 404 {
		t.Fatalf("missing lease get=%d", st)
	}

	if st, _, _ := e.do("POST", resPath+"/credentials/"+oldLeaseUID+"/rotate", e.readerToken, map[string]any{"ttlSeconds": 600}, nil); st != 403 {
		t.Fatalf("reader rotate=%d", st)
	}
	if st, _, _ := e.do("POST", resPath+"/credentials/missing-lease/rotate", e.ownerToken, map[string]any{"ttlSeconds": 600}, nil); st != 404 {
		t.Fatalf("missing lease rotate=%d", st)
	}
	if st, _, _ := e.do("POST", resPath+"/credentials/"+oldLeaseUID+"/rotate", e.ownerToken, map[string]any{"ttlSeconds": 5}, nil); st != 422 {
		t.Fatalf("short ttl rotate=%d", st)
	}

	st, rotated, _ := e.do("POST", resPath+"/credentials/"+oldLeaseUID+"/rotate", e.ownerToken, map[string]any{"ttlSeconds": 900}, nil)
	if st != 201 || rotated["password"] == nil || rotated["lease"] == nil {
		t.Fatalf("rotate=%d %v", st, rotated)
	}
	newPassword := rotated["password"].(string)
	newLease := rotated["lease"].(map[string]any)
	newLeaseUID := newLease["uid"].(string)
	if newPassword == oldPassword || newLeaseUID == oldLeaseUID || newLease["status"] != "active" || newLease["username"] != "app" {
		t.Fatalf("rotated lease=%v oldUID=%s", rotated, oldLeaseUID)
	}
	if applied, ok := admin.password("app"); !ok || applied != newPassword {
		t.Fatalf("rotated password not applied: ok=%v appliedMatch=%v", ok, applied == newPassword)
	}
	if applyCalls, revokeCalls, _ := admin.snapshot(); applyCalls != 2 || revokeCalls != 1 {
		t.Fatalf("engine calls after rotate apply=%d revoke=%d", applyCalls, revokeCalls)
	}
	st, oldAfter, _ := e.do("GET", resPath+"/credentials/"+oldLeaseUID, e.ownerToken, nil, nil)
	if st != 200 || oldAfter["status"] != "revoked" {
		t.Fatalf("old lease after rotate=%d %v", st, oldAfter)
	}
	st, newAfter, _ := e.do("GET", resPath+"/credentials/"+newLeaseUID, e.ownerToken, nil, nil)
	if st != 200 || newAfter["status"] != "active" || strings.Contains(mustJSON(newAfter), newPassword) {
		t.Fatalf("new lease after rotate=%d %v", st, newAfter)
	}
	if st, _, _ := e.do("POST", resPath+"/credentials/"+oldLeaseUID+"/rotate", e.ownerToken, nil, nil); st != 409 {
		t.Fatalf("rotate revoked lease=%d", st)
	}

	// Manual cleanup removes expired database users, leases and encrypted secrets.
	st, resBody, _ := e.do("GET", resPath, e.ownerToken, nil, nil)
	if st != 200 || resBody["uid"] == nil {
		t.Fatalf("resource get=%d %v", st, resBody)
	}
	resourceUID := resBody["uid"].(string)
	if err := admin.ApplyPassword(context.Background(), "expired", "expired-engine-password"); err != nil {
		t.Fatal(err)
	}
	expiredUID := "expired-lease-uid"
	expiredRef := "secret://credentials/" + expiredUID
	if _, err := e.sec.Put(context.Background(), e.ten.UID, resourceUID, expiredRef, []byte("expired-secret-password")); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := e.st.CreateCredentialLease(context.Background(), domain.CredentialLease{
		UID: expiredUID, TenantUID: e.ten.UID, ResourceUID: resourceUID, Username: "expired",
		ExpiresAt: now.Add(-time.Minute), SecretRef: expiredRef, Status: domain.CredentialLeaseStatusActive,
		CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now.Add(-2 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := e.do("POST", "/api/v1/credentials/cleanup", e.readerToken, nil, nil); st != 403 {
		t.Fatalf("reader cleanup=%d", st)
	}
	st, cleaned, _ := e.do("POST", "/api/v1/credentials/cleanup", e.ownerToken, nil, nil)
	if st != 200 || cleaned["cleaned"].(float64) < 1 || cleaned["status"] != "Succeeded" {
		t.Fatalf("manual cleanup=%d %v", st, cleaned)
	}
	if _, ok := admin.password("expired"); ok {
		t.Fatal("expired database user still present after manual cleanup")
	}
	expiredLease, err := e.st.GetCredentialLease(context.Background(), expiredUID)
	if err != nil || expiredLease.Status != domain.CredentialLeaseStatusRevoked {
		t.Fatalf("expired lease after cleanup=%+v err=%v", expiredLease, err)
	}
	if _, err := e.st.GetSecretForTenant(context.Background(), e.ten.UID, expiredRef); err == nil {
		t.Fatal("expired lease secret still present after cleanup")
	}
	// Admin and tenant-scoped aliases share the same handler.
	for _, path := range []string{"/api/v1/admin/credentials/cleanup", "/api/v1/tenants/acme/credentials/cleanup"} {
		if st, body, _ := e.do("POST", path, e.ownerToken, nil, nil); st != 200 || body["status"] != "Succeeded" {
			t.Fatalf("cleanup alias %s=%d %v", path, st, body)
		}
	}

	rawAudit := auditRaw(t, e)
	for _, forbidden := range []string{oldPassword, newPassword, "expired-engine-password", "expired-secret-password"} {
		if strings.Contains(rawAudit, forbidden) {
			t.Fatalf("credential audit leaked secret %q: %s", forbidden, rawAudit)
		}
	}
	if !strings.Contains(rawAudit, "credentials.rotate") || !strings.Contains(rawAudit, "credentials.cleanup") {
		t.Fatalf("credential audit actions missing: %s", rawAudit)
	}
}
