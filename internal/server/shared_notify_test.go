package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/sharedservices"
)

type fakeNotifyAdapter struct {
	service   string
	mu        sync.Mutex
	passwords map[string]string
	tokens    map[string]map[string]string
	ensured   map[string]bool
	next      int
}

func newFakeNotifyAdapter(service string) *fakeNotifyAdapter {
	return &fakeNotifyAdapter{
		service: service, passwords: map[string]string{}, tokens: map[string]map[string]string{}, ensured: map[string]bool{},
	}
}

func (a *fakeNotifyAdapter) ServiceID() string { return a.service }
func (a *fakeNotifyAdapter) Ensure(_ context.Context, account sharedservices.Account) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensured[account.PrincipalUID] = true
	return nil
}
func (a *fakeNotifyAdapter) Update(ctx context.Context, account sharedservices.Account) error {
	return a.Ensure(ctx, account)
}
func (a *fakeNotifyAdapter) Disable(ctx context.Context, account sharedservices.Account) error {
	return a.Delete(ctx, account)
}
func (a *fakeNotifyAdapter) Delete(_ context.Context, account sharedservices.Account) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.ensured, account.PrincipalUID)
	delete(a.passwords, account.PrincipalUID)
	delete(a.tokens, account.PrincipalUID)
	return nil
}
func (a *fakeNotifyAdapter) Reconcile(context.Context) error { return nil }

func (a *fakeNotifyAdapter) ResetLocalPassword(_ context.Context, account sharedservices.Account, password string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.passwords[account.PrincipalUID] = password
	return nil
}

func (a *fakeNotifyAdapter) checkPassword(account sharedservices.Account, password string) error {
	if a.passwords[account.PrincipalUID] == "" || a.passwords[account.PrincipalUID] != password {
		return &sharedservices.UpstreamError{Service: a.service, Method: http.MethodPost, Path: "/token", StatusCode: http.StatusUnauthorized}
	}
	return nil
}

func (a *fakeNotifyAdapter) CreatePersonalToken(_ context.Context, account sharedservices.Account, password, _ string) (string, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.checkPassword(account, password); err != nil {
		return "", "", err
	}
	a.next++
	id := fmt.Sprintf("app-%d", a.next)
	token := fmt.Sprintf("secret-%s-%d", a.service, a.next)
	if a.service == sharedservices.ServiceNtfy {
		id = token
	}
	if a.tokens[account.PrincipalUID] == nil {
		a.tokens[account.PrincipalUID] = map[string]string{}
	}
	a.tokens[account.PrincipalUID][id] = token
	return id, token, nil
}

func (a *fakeNotifyAdapter) RotatePersonalToken(_ context.Context, account sharedservices.Account, id, password, _ string) (string, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.checkPassword(account, password); err != nil {
		return "", "", err
	}
	if _, ok := a.tokens[account.PrincipalUID][id]; !ok {
		return "", "", sharedservices.ErrNotFound
	}
	a.next++
	token := fmt.Sprintf("secret-%s-%d", a.service, a.next)
	newID := id
	if a.service == sharedservices.ServiceNtfy {
		newID = token
		delete(a.tokens[account.PrincipalUID], id)
	}
	a.tokens[account.PrincipalUID][newID] = token
	return newID, token, nil
}

func (a *fakeNotifyAdapter) RevokePersonalToken(_ context.Context, account sharedservices.Account, id, password string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.checkPassword(account, password); err != nil {
		return err
	}
	delete(a.tokens[account.PrincipalUID], id)
	return nil
}

func (a *fakeNotifyAdapter) tokenCount(principal string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.tokens[principal])
}

func attachFakeNotifyRuntime(t *testing.T, e *testEnv) (*fakeNotifyAdapter, *fakeNotifyAdapter) {
	t.Helper()
	gotify, ntfy := newFakeNotifyAdapter(sharedservices.ServiceGotify), newFakeNotifyAdapter(sharedservices.ServiceNtfy)
	rt, err := sharedservices.NewRuntime(sharedservices.RuntimeConfig{
		Adapters: map[string]sharedservices.Adapter{
			sharedservices.ServiceGotify: gotify,
			sharedservices.ServiceNtfy:   ntfy,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	e.srv.AttachSharedServicesRuntime(rt)
	e.srv.cfg.PublicURL = "https://minicloud.example.test"
	t.Setenv("MINICLOUD_INTERNAL_DOMAIN", "example.test")
	return gotify, ntfy
}

func createNotifyTestUser(t *testing.T, e *testEnv, name, email string) (string, string) {
	t.Helper()
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": name, "email": email, "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user %s=%d %v", name, st, created)
	}
	uid := created["uid"].(string)
	if st, body, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{
		"name": "notify-user", "permissions": []string{"shared/notify/use", "resources/read"},
	}, nil); st != 201 && st != 409 {
		t.Fatalf("create role=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": uid, "role": "notify-user", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 201 {
		t.Fatalf("assign role=%d %v", st, body)
	}
	token, _, err := e.srv.deps.Tokens.Generate(t.Context(), uid, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return uid, token
}

func TestSharedNotifySelfServiceGotifyAndNtfy(t *testing.T) {
	e := newEnv(t)
	gotify, ntfy := attachFakeNotifyRuntime(t, e)
	aliceUID, aliceToken := createNotifyTestUser(t, e, "Alice Notify", "alice.notify@example.test")
	bobUID, bobToken := createNotifyTestUser(t, e, "Bob Notify", "bob.notify@example.test")
	_ = bobUID

	// Permission and authentication controls.
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/gotify/me", "", nil, nil); st != 401 {
		t.Fatalf("unauthenticated me=%d", st)
	}
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/gotify/me", e.readerToken, nil, nil); st != 403 {
		t.Fatalf("reader me=%d", st)
	}
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/unknown/me", aliceToken, nil, nil); st != 404 {
		t.Fatalf("unknown service me=%d", st)
	}

	// Gotify /me advertises native OIDC SSO and the personal account.
	st, gotifyMe, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/gotify/me", aliceToken, nil, nil)
	if st != 200 || gotifyMe["service"] != "gotify" || gotifyMe["username"] != aliceUID || gotifyMe["ssoSupported"] != true {
		t.Fatalf("gotify me=%d %v", st, gotifyMe)
	}
	if sso, _ := gotifyMe["ssoUrl"].(string); !strings.HasPrefix(sso, "https://gotify.minicloud.example.test/") || !strings.HasSuffix(sso, "/auth/oidc/login") {
		t.Fatalf("gotify ssoUrl=%v", gotifyMe["ssoUrl"])
	}
	if raw := mustJSON(gotifyMe); strings.Contains(strings.ToLower(raw), "password") || strings.Contains(raw, "secret-") {
		t.Fatalf("gotify me leaked secret material: %s", raw)
	}
	gotify.mu.Lock()
	if !gotify.ensured[aliceUID] {
		gotify.mu.Unlock()
		t.Fatal("gotify account not ensured")
	}
	gotify.mu.Unlock()

	// ntfy /me advertises no SSO and returns the deterministic personal topic.
	st, ntfyMe, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/ntfy/me", aliceToken, nil, nil)
	wantTopic := sharedservices.NtfyPersonalTopic(e.ten.UID, aliceUID)
	if st != 200 || ntfyMe["service"] != "ntfy" || ntfyMe["ssoSupported"] != false || ntfyMe["personalTopic"] != wantTopic {
		t.Fatalf("ntfy me=%d %v", st, ntfyMe)
	}
	if raw := mustJSON(ntfyMe); strings.Contains(raw, "ssoUrl") || strings.Contains(strings.ToLower(raw), "password") {
		t.Fatalf("ntfy me leaked unexpected fields: %s", raw)
	}
	ntfy.mu.Lock()
	if !ntfy.ensured[aliceUID] {
		ntfy.mu.Unlock()
		t.Fatal("ntfy account not ensured")
	}
	ntfy.mu.Unlock()

	// Gotify token issuance, one-time reveal, listing, rotation, revocation.
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/gotify/tokens", aliceToken, map[string]any{"label": "Laptop"}, nil)
	if st != 201 || created["token"] == nil || created["token"] == "" {
		t.Fatalf("gotify token create=%d %v", st, created)
	}
	gotifySecret, _ := created["token"].(string)
	tokenID, _ := created["id"].(string)
	if gotify.tokenCount(aliceUID) != 1 {
		t.Fatal("gotify token not provisioned in adapter")
	}
	if raw := mustJSON(created); strings.Contains(strings.ToLower(raw), "password") {
		t.Fatalf("gotify token create leaked password: %s", raw)
	}
	st, list, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/gotify/tokens", aliceToken, nil, nil)
	if st != 200 || len(list["items"].([]any)) != 1 || strings.Contains(mustJSON(list), gotifySecret) {
		t.Fatalf("gotify token list=%d %v", st, list)
	}
	// Stored state is encrypted at rest by secrets.Service.
	sec, err := e.st.GetSecretForTenant(t.Context(), e.ten.UID, sharedNotifyStateRef("gotify", e.ten.UID, aliceUID))
	if err != nil {
		t.Fatalf("state secret missing: %v", err)
	}
	if strings.Contains(string(sec.Ciphertext), gotifySecret) || strings.Contains(string(sec.Ciphertext), aliceUID) {
		t.Fatal("token state not encrypted")
	}
	// Bob cannot list, rotate or revoke Alice's token.
	st, bobList, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/gotify/tokens", bobToken, nil, nil)
	if st != 200 || len(bobList["items"].([]any)) != 0 {
		t.Fatalf("bob gotify list=%d %v", st, bobList)
	}
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/shared-services/gotify/tokens/"+tokenID, bobToken, nil, nil); st != 404 {
		t.Fatalf("bob revoke alice token=%d", st)
	}
	if st, _, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/gotify/tokens/"+tokenID+"/rotate", bobToken, nil, nil); st != 404 {
		t.Fatalf("bob rotate alice token=%d", st)
	}
	st, rotated, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/gotify/tokens/"+tokenID+"/rotate", aliceToken, nil, nil)
	rotatedSecret, _ := rotated["token"].(string)
	if st != 200 || rotatedSecret == "" || rotatedSecret == gotifySecret || rotated["id"] != tokenID {
		t.Fatalf("gotify rotate=%d %v", st, rotated)
	}
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/shared-services/gotify/tokens/"+tokenID, aliceToken, nil, nil); st != 204 {
		t.Fatalf("gotify revoke=%d", st)
	}
	if gotify.tokenCount(aliceUID) != 0 {
		t.Fatal("gotify token still present after revoke")
	}
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/gotify/tokens", aliceToken, nil, nil); st != 200 {
		t.Fatalf("gotify list after revoke=%d", st)
	}

	// ntfy token issuance uses the personal topic account and supports rotation.
	st, ntfyCreated, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/ntfy/tokens", aliceToken, map[string]any{"label": "Phone"}, nil)
	if st != 201 || ntfyCreated["token"] == nil {
		t.Fatalf("ntfy token create=%d %v", st, ntfyCreated)
	}
	ntfyID, _ := ntfyCreated["id"].(string)
	ntfySecret, _ := ntfyCreated["token"].(string)
	st, ntfyRotated, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/ntfy/tokens/"+ntfyID+"/rotate", aliceToken, nil, nil)
	if st != 200 || ntfyRotated["token"] == ntfySecret || ntfyRotated["id"] != ntfyID {
		t.Fatalf("ntfy rotate=%d %v", st, ntfyRotated)
	}
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/shared-services/ntfy/tokens/"+ntfyID, aliceToken, nil, nil); st != 204 {
		t.Fatalf("ntfy revoke=%d", st)
	}
	if ntfy.tokenCount(aliceUID) != 0 {
		t.Fatal("ntfy token still present after revoke")
	}

	// Audit records contain no token secret or password.
	rawAudit := auditRaw(t, e)
	for _, value := range []string{gotifySecret, rotatedSecret, ntfySecret} {
		if strings.Contains(rawAudit, value) {
			t.Fatalf("audit leaked token secret: %s", rawAudit)
		}
	}
	if !strings.Contains(rawAudit, "shared.notify.token.create") || !strings.Contains(rawAudit, "shared.notify.token.rotate") || !strings.Contains(rawAudit, "shared.notify.token.revoke") {
		t.Fatalf("notify token audit events missing: %s", rawAudit)
	}
}
