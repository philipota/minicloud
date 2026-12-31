package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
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
	if sso, _ := gotifyMe["ssoUrl"].(string); !strings.HasPrefix(sso, "https://gotify.minicloud.example.test/auth/oidc/login?") || !strings.Contains(sso, "name=MiniCloud") {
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

	// ntfy /me advertises the MiniCloud SSO bootstrap and personal topic.
	st, ntfyMe, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/ntfy/me", aliceToken, nil, nil)
	wantTopic := sharedservices.NtfyPersonalTopic(e.ten.UID, aliceUID)
	if st != 200 || ntfyMe["service"] != "ntfy" || ntfyMe["ssoSupported"] != true || ntfyMe["personalTopic"] != wantTopic {
		t.Fatalf("ntfy me=%d %v", st, ntfyMe)
	}
	if sso, _ := ntfyMe["ssoUrl"].(string); sso != "https://minicloud.example.test/api/v1/tenants/acme/shared-services/ntfy/sso" {
		t.Fatalf("ntfy ssoUrl=%v", ntfyMe["ssoUrl"])
	}
	if raw := mustJSON(ntfyMe); strings.Contains(strings.ToLower(raw), "password") || strings.Contains(raw, "secret-") {
		t.Fatalf("ntfy me leaked secret material: %s", raw)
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

	// Application password generation for native clients (ntfy Android etc.).
	ntfy.mu.Lock()
	oldPassword := ntfy.passwords[aliceUID]
	ntfy.mu.Unlock()
	st, appPassword, appHeaders := e.do("POST", "/api/v1/tenants/acme/shared-services/ntfy/application-password", aliceToken, nil, nil)
	if st != 200 || appPassword["serviceId"] != "ntfy" || appPassword["username"] != aliceUID ||
		appPassword["password"] == "" || appPassword["password"] == oldPassword ||
		appPassword["instance"] != "https://ntfy.minicloud.example.test" {
		t.Fatalf("ntfy application password=%d %v", st, appPassword)
	}
	if appHeaders.Get("Cache-Control") != "no-store" {
		t.Fatalf("ntfy application password cache=%q", appHeaders.Get("Cache-Control"))
	}
	ntfy.mu.Lock()
	appliedPassword := ntfy.passwords[aliceUID]
	ntfy.mu.Unlock()
	if appliedPassword != appPassword["password"] {
		t.Fatal("generated ntfy application password not applied to adapter")
	}
	// The generic route also supports Chat (owner has shared/chat/use); without
	// a configured adapter it must still fail cleanly without returning a secret.
	st, chatAppPassword, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/chat/application-password", e.ownerToken, nil, nil)
	if st != http.StatusServiceUnavailable {
		t.Fatalf("chat application password without adapter=%d %v", st, chatAppPassword)
	}
	// GET (or any read path) must never reveal the generated password again.
	if st, readBack, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/ntfy/application-password", aliceToken, nil, nil); st == http.StatusOK || strings.Contains(mustJSON(readBack), appPassword["password"].(string)) {
		t.Fatalf("application password readable again: %d %v", st, readBack)
	}
	if st, unknown, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/meet/application-password", aliceToken, nil, nil); st != http.StatusNotFound {
		t.Fatalf("unsupported application password service=%d %v", st, unknown)
	}
	sec, err = e.st.GetSecretForTenant(t.Context(), e.ten.UID, sharedNotifyStateRef("ntfy", e.ten.UID, aliceUID))
	if err != nil {
		t.Fatalf("ntfy state secret missing: %v", err)
	}
	if strings.Contains(string(sec.Ciphertext), appPassword["password"].(string)) {
		t.Fatal("application password stored in clear text")
	}
	rawAudit := auditRaw(t, e)
	if strings.Contains(rawAudit, appPassword["password"].(string)) {
		t.Fatalf("audit leaked notification application password: %s", rawAudit)
	}

	// Audit records contain no token secret or password.
	rawAudit = auditRaw(t, e)
	for _, value := range []string{gotifySecret, rotatedSecret, ntfySecret} {
		if strings.Contains(rawAudit, value) {
			t.Fatalf("audit leaked token secret: %s", rawAudit)
		}
	}
	if !strings.Contains(rawAudit, "shared.notify.token.create") || !strings.Contains(rawAudit, "shared.notify.token.rotate") || !strings.Contains(rawAudit, "shared.notify.token.revoke") {
		t.Fatalf("notify token audit events missing: %s", rawAudit)
	}
}

func assertSharedNotifyStateMissing(t *testing.T, e *testEnv, tenantUID, principalUID string) {
	t.Helper()
	for _, serviceID := range sharedservices.NotifyStateServices {
		ref := sharedNotifyStateRef(serviceID, tenantUID, principalUID)
		if _, err := e.st.GetSecretForTenant(context.Background(), tenantUID, ref); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("notify state %s still present: %v", ref, err)
		}
	}
}

func assertSharedNotifyStatePresent(t *testing.T, e *testEnv, tenantUID, principalUID string) {
	t.Helper()
	for _, serviceID := range sharedservices.NotifyStateServices {
		ref := sharedNotifyStateRef(serviceID, tenantUID, principalUID)
		if _, err := e.st.GetSecretForTenant(context.Background(), tenantUID, ref); err != nil {
			t.Fatalf("notify state %s missing: %v", ref, err)
		}
	}
}

func TestSharedNotifyStateCleanedOnDisableReenableAndPrincipalDelete(t *testing.T) {
	e := newEnv(t)
	attachFakeNotifyRuntime(t, e)
	aliceUID, aliceToken := createNotifyTestUser(t, e, "Alice Cleanup", "alice.cleanup@example.test")

	for _, serviceID := range sharedservices.NotifyStateServices {
		st, created, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/"+serviceID+"/tokens", aliceToken, map[string]any{"label": "Laptop"}, nil)
		if st != 201 || created["token"] == nil {
			t.Fatalf("create %s token=%d %v", serviceID, st, created)
		}
	}
	assertSharedNotifyStatePresent(t, e, e.ten.UID, aliceUID)

	// Disabling the account must delete both notify state secrets.
	if st, body, _ := e.do("PATCH", "/api/v1/tenants/acme/directory/users/"+aliceUID, e.ownerToken, map[string]any{"disabled": true}, nil); st != 200 {
		t.Fatalf("disable user=%d %v", st, body)
	}
	assertSharedNotifyStateMissing(t, e, e.ten.UID, aliceUID)

	// Re-enabling starts from a clean state: no stale token metadata or
	// revocation failures.
	if st, body, _ := e.do("PATCH", "/api/v1/tenants/acme/directory/users/"+aliceUID, e.ownerToken, map[string]any{"disabled": false}, nil); st != 200 {
		t.Fatalf("re-enable user=%d %v", st, body)
	}
	for _, serviceID := range sharedservices.NotifyStateServices {
		st, list, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/"+serviceID+"/tokens", aliceToken, nil, nil)
		if st != 200 || len(list["items"].([]any)) != 0 {
			t.Fatalf("stale %s tokens after re-enable=%d %v", serviceID, st, list)
		}
	}
	assertSharedNotifyStateMissing(t, e, e.ten.UID, aliceUID)

	st, created, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/gotify/tokens", aliceToken, map[string]any{"label": "Fresh"}, nil)
	if st != 201 {
		t.Fatalf("fresh token after re-enable=%d %v", st, created)
	}
	st, created, _ = e.do("POST", "/api/v1/tenants/acme/shared-services/ntfy/tokens", aliceToken, map[string]any{"label": "Fresh"}, nil)
	if st != 201 {
		t.Fatalf("fresh ntfy token after re-enable=%d %v", st, created)
	}
	assertSharedNotifyStatePresent(t, e, e.ten.UID, aliceUID)

	// Deleting the principal removes the per-user notify secrets immediately.
	if st, _, _ := e.do("DELETE", "/api/v1/tenants/acme/directory/users/"+aliceUID, e.ownerToken, nil, nil); st != 204 {
		t.Fatalf("delete user=%d", st)
	}
	assertSharedNotifyStateMissing(t, e, e.ten.UID, aliceUID)
}

func TestSharedNotifyStaleTokenRecordCanBeRevoked(t *testing.T) {
	e := newEnv(t)
	ntfy, _ := attachFakeNotifyRuntime(t, e)
	aliceUID, aliceToken := createNotifyTestUser(t, e, "Alice Stale", "alice.stale@example.test")
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/ntfy/tokens", aliceToken, map[string]any{"label": "Phone"}, nil)
	if st != 201 {
		t.Fatalf("create ntfy token=%d %v", st, created)
	}
	tokenID := created["id"].(string)
	ntfy.mu.Lock()
	delete(ntfy.tokens[aliceUID], tokenID)
	ntfy.mu.Unlock()
	if st, body, _ := e.do("DELETE", "/api/v1/tenants/acme/shared-services/ntfy/tokens/"+tokenID, aliceToken, nil, nil); st != 204 {
		t.Fatalf("revoke stale token=%d %v", st, body)
	}
	st, list, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/ntfy/tokens", aliceToken, nil, nil)
	if st != 200 || len(list["items"].([]any)) != 0 {
		t.Fatalf("stale token record remained=%d %v", st, list)
	}
}

func TestSharedNotifyConcurrentTokenCreateEnforcesLimitWithoutLostRecords(t *testing.T) {
	e := newEnv(t)
	gotify, _ := attachFakeNotifyRuntime(t, e)
	aliceUID, aliceToken := createNotifyTestUser(t, e, "Alice Limit", "alice.limit@example.test")
	const attempts = 25
	var wg sync.WaitGroup
	statuses := make(chan int, attempts)
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			st, _, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/gotify/tokens", aliceToken, map[string]any{"label": fmt.Sprintf("tok-%02d", i)}, nil)
			statuses <- st
		}(i)
	}
	wg.Wait()
	close(statuses)
	created, conflicts, other := 0, 0, 0
	for status := range statuses {
		switch status {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
			conflicts++
		default:
			other++
		}
	}
	if created != sharedNotifyMaxTokens || conflicts != attempts-sharedNotifyMaxTokens || other != 0 {
		t.Fatalf("concurrent create statuses created=%d conflicts=%d other=%d", created, conflicts, other)
	}
	st, list, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/gotify/tokens", aliceToken, nil, nil)
	if st != 200 {
		t.Fatalf("list tokens=%d %v", st, list)
	}
	items := list["items"].([]any)
	if len(items) != sharedNotifyMaxTokens {
		t.Fatalf("token list len=%d want=%d", len(items), sharedNotifyMaxTokens)
	}
	seen := map[string]bool{}
	for _, raw := range items {
		id := raw.(map[string]any)["id"].(string)
		if seen[id] {
			t.Fatalf("duplicate token id in state: %s", id)
		}
		seen[id] = true
	}
	if gotify.tokenCount(aliceUID) != sharedNotifyMaxTokens {
		t.Fatalf("backend tokens=%d want=%d", gotify.tokenCount(aliceUID), sharedNotifyMaxTokens)
	}
}

func TestSharedNotifyConcurrentMutationsPreserveAllRecords(t *testing.T) {
	e := newEnv(t)
	gotify, _ := attachFakeNotifyRuntime(t, e)
	aliceUID, aliceToken := createNotifyTestUser(t, e, "Alice Mutations", "alice.mutations@example.test")
	ids := make([]string, 0, 6)
	for i := 0; i < 6; i++ {
		st, created, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/gotify/tokens", aliceToken, map[string]any{"label": fmt.Sprintf("seed-%d", i)}, nil)
		if st != 201 {
			t.Fatalf("seed token %d=%d %v", i, st, created)
		}
		ids = append(ids, created["id"].(string))
	}
	var wg sync.WaitGroup
	errs := make(chan string, 12)
	run := func(method, path string, want int) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, body, _ := e.do(method, path, aliceToken, nil, nil)
			if st != want {
				errs <- fmt.Sprintf("%s %s=%d want=%d body=%v", method, path, st, want, body)
			}
		}()
	}
	base := "/api/v1/tenants/acme/shared-services/gotify/tokens/"
	run("DELETE", base+ids[0], 204)
	run("DELETE", base+ids[1], 204)
	for i := 2; i < 6; i++ {
		run("POST", base+ids[i]+"/rotate", 200)
	}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			st, body, _ := e.do("POST", base[:len(base)-1], aliceToken, map[string]any{"label": fmt.Sprintf("new-%d", i)}, nil)
			if st != 201 {
				errs <- fmt.Sprintf("create new-%d=%d body=%v", i, st, body)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Fatal(msg)
	}
	st, list, _ := e.do("GET", base[:len(base)-1], aliceToken, nil, nil)
	if st != 200 {
		t.Fatalf("list after concurrent mutations=%d %v", st, list)
	}
	items := list["items"].([]any)
	if len(items) != 8 {
		t.Fatalf("final token count=%d want=8: %v", len(items), list)
	}
	present := map[string]bool{}
	for _, raw := range items {
		present[raw.(map[string]any)["id"].(string)] = true
	}
	if present[ids[0]] || present[ids[1]] {
		t.Fatalf("deleted tokens still present: %v", items)
	}
	for i := 2; i < 6; i++ {
		if !present[ids[i]] {
			t.Fatalf("rotated token %s lost from state: %v", ids[i], items)
		}
	}
	if gotify.tokenCount(aliceUID) != 8 {
		t.Fatalf("backend tokens=%d want=8", gotify.tokenCount(aliceUID))
	}
}

func TestSharedNotifyNtfySSOTransaction(t *testing.T) {
	e := newEnv(t)
	_, ntfy := attachFakeNotifyRuntime(t, e)
	aliceUID, aliceToken := createNotifyTestUser(t, e, "Alice SSO", "alice-sso@example.test")
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	fetch := func() (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, e.ts.URL+"/api/v1/tenants/acme/shared-services/ntfy/sso", nil)
		req.Header.Set("Authorization", "Bearer "+aliceToken)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res, res.Header.Get("Location")
	}
	res, location := fetch()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("ntfy sso status=%d location=%q", res.StatusCode, location)
	}
	if !strings.Contains(strings.ToLower(res.Header.Get("Cache-Control")), "no-store") {
		t.Fatalf("ntfy sso Cache-Control=%q", res.Header.Get("Cache-Control"))
	}
	parsed, err := url.Parse(location)
	if err != nil {
		t.Fatalf("ntfy sso location=%q err=%v", location, err)
	}
	if parsed.Scheme != "https" || parsed.Host != "ntfy.minicloud.example.test" || parsed.Path != "/sso" {
		t.Fatalf("ntfy sso target host/path=%s%s (%q)", parsed.Scheme, parsed.Host, location)
	}
	fragment, err := url.ParseQuery(parsed.Fragment)
	if err != nil {
		t.Fatalf("ntfy sso fragment=%q err=%v", parsed.Fragment, err)
	}
	wantTopic := sharedservices.NtfyPersonalTopic(e.ten.UID, aliceUID)
	firstTicket := fragment.Get("ticket")
	if fragment.Get("user") != aliceUID || fragment.Get("topic") != wantTopic || firstTicket == "" || fragment.Get("token") != "" {
		t.Fatalf("ntfy sso fragment=%v", fragment)
	}
	if strings.Contains(parsed.Fragment, "secret-ntfy-") {
		t.Fatalf("ntfy sso fragment leaked long-lived token: %q", parsed.Fragment)
	}
	if ntfy.tokenCount(aliceUID) != 1 {
		t.Fatalf("ntfy hidden web token count=%d want 1", ntfy.tokenCount(aliceUID))
	}
	// Each SSO click mints a fresh single-use ticket and replaces the web token.
	res, location2 := fetch()
	if res.StatusCode != http.StatusFound || location2 == location {
		t.Fatalf("second ntfy sso status=%d location=%q first=%q", res.StatusCode, location2, location)
	}
	parsed2, _ := url.Parse(location2)
	fragment2, _ := url.ParseQuery(parsed2.Fragment)
	if fragment2.Get("ticket") == "" || fragment2.Get("ticket") == firstTicket {
		t.Fatalf("second ntfy sso did not issue a fresh ticket: %q", parsed2.Fragment)
	}
	if ntfy.tokenCount(aliceUID) != 1 {
		t.Fatalf("ntfy hidden web token duplicated: %d", ntfy.tokenCount(aliceUID))
	}
	// Unauthorized callers cannot mint a ticket.
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/ntfy/sso", "", nil, nil); st != 401 {
		t.Fatalf("unauthenticated ntfy sso status=%d", st)
	}
	rawAudit := auditRaw(t, e)
	if strings.Contains(rawAudit, "secret-ntfy-") {
		t.Fatal("audit leaked ntfy web sso token")
	}
}
