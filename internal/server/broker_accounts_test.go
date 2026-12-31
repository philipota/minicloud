package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/providers"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
)

type serverBrokerConsoleProvider struct {
	mu          sync.Mutex
	users       map[string]string
	disabled    map[string]bool
	calls       []string
	opened      []string
	consoleErr  error
	failFactory error
	ensureHook  func()
}

func newServerBrokerConsoleProvider() *serverBrokerConsoleProvider {
	return &serverBrokerConsoleProvider{users: map[string]string{}, disabled: map[string]bool{}}
}

func (p *serverBrokerConsoleProvider) PlanUpdate(domain.Resource, domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}
func (p *serverBrokerConsoleProvider) Apply(context.Context, domain.Operation, domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, map[string]any{}, map[string]string{}, nil
}
func (p *serverBrokerConsoleProvider) OpenMessagingArtemisConsoleAdmin(_ context.Context, resource domain.Resource) (providers.MessagingArtemisConsoleAdmin, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failFactory != nil {
		return nil, p.failFactory
	}
	p.opened = append(p.opened, resource.UID)
	return &serverBrokerConsoleAdmin{provider: p}, nil
}

type serverBrokerConsoleAdmin struct{ provider *serverBrokerConsoleProvider }

func (a *serverBrokerConsoleAdmin) EnsureConsoleUser(_ context.Context, username, password string) error {
	a.provider.mu.Lock()
	hook := a.provider.ensureHook
	a.provider.ensureHook = nil
	a.provider.mu.Unlock()
	if hook != nil {
		hook()
	}
	a.provider.mu.Lock()
	defer a.provider.mu.Unlock()
	a.provider.calls = append(a.provider.calls, "ensure:"+username)
	if a.provider.consoleErr != nil {
		return a.provider.consoleErr
	}
	a.provider.users[username] = password
	delete(a.provider.disabled, username)
	return nil
}
func (a *serverBrokerConsoleAdmin) DisableConsoleUser(_ context.Context, username string) error {
	a.provider.mu.Lock()
	defer a.provider.mu.Unlock()
	a.provider.calls = append(a.provider.calls, "disable:"+username)
	if a.provider.consoleErr != nil {
		return a.provider.consoleErr
	}
	a.provider.disabled[username] = true
	return nil
}
func (a *serverBrokerConsoleAdmin) DeleteConsoleUser(_ context.Context, username string) error {
	a.provider.mu.Lock()
	defer a.provider.mu.Unlock()
	a.provider.calls = append(a.provider.calls, "delete:"+username)
	if a.provider.consoleErr != nil {
		return a.provider.consoleErr
	}
	delete(a.provider.users, username)
	delete(a.provider.disabled, username)
	return nil
}

func createServerBrokerResource(t *testing.T, e *testEnv, name, uid string) domain.Resource {
	t.Helper()
	return createServerBrokerResourceWithState(t, e, name, uid, domain.ProvisioningSucceeded)
}

func createServerBrokerResourceWithState(t *testing.T, e *testEnv, name, uid, state string) domain.Resource {
	t.Helper()
	ctx := context.Background()
	projectUID, _ := domain.NewUID()
	if err := e.st.CreateProject(ctx, domain.Project{UID: projectUID, TenantUID: e.ten.UID, Name: "prod-broker-" + name}); err != nil {
		t.Fatal(err)
	}
	project, err := e.st.GetProject(ctx, e.ten.UID, projectUID)
	if err != nil {
		t.Fatal(err)
	}
	groupUID, _ := domain.NewUID()
	if err := e.st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: groupUID, ProjectUID: projectUID, Name: "default"}); err != nil {
		t.Fatal(err)
	}
	resource := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(e.ten.Name, project.Name, "default", "messaging", "broker", name),
		Name: name, Provider: "messaging", Type: "broker", APIVersion: "v1",
		Tenant: e.ten.Name, TenantUID: e.ten.UID,
		Subscription: project.Subscription, SubscriptionUID: project.SubscriptionUID,
		Project: project.Name, ProjectUID: project.UID,
		ResourceGroup: "default", GroupUID: groupUID,
		Location: "local", Plan: "small",
		Spec: json.RawMessage(`{"exposure":"public","host":"mqtt.acme.example.test","consoleHost":"broker.acme.example.test"}`),
	}
	if err := e.st.CreateResource(ctx, resource); err != nil {
		t.Fatal(err)
	}
	created, err := e.st.GetResource(ctx, resource.UID)
	if err != nil {
		t.Fatal(err)
	}
	status := domain.ResourceStatus{ProvisioningState: state}
	if state == domain.ProvisioningSucceeded {
		status.Health = "Healthy"
	}
	if _, err := e.st.UpdateResourceObserved(ctx, resource.UID, created.Generation, status, map[string]any{}, map[string]string{}); err != nil {
		t.Fatal(err)
	}
	updated, err := e.st.GetResource(ctx, resource.UID)
	if err != nil {
		t.Fatal(err)
	}
	return updated
}

func attachBrokerTestProvider(t *testing.T, e *testEnv, withResource bool) *serverBrokerConsoleProvider {
	t.Helper()
	provider := newServerBrokerConsoleProvider()
	e.srv.deps.Resources.RegisterProvider("messaging", "broker", provider)
	if withResource {
		createServerBrokerResource(t, e, "broker", "res-broker")
	}
	e.srv.attachBrokerSharedService(e.srv.SharedServicesRuntime())
	return provider
}

func createBrokerTestUser(t *testing.T, e *testEnv, name, email string) (string, string) {
	t.Helper()
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": name, "email": email, "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user %s=%d %v", name, st, created)
	}
	uid := created["uid"].(string)
	if st, body, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{
		"name": "broker-user", "permissions": []string{"shared/broker/use", "resources/read"},
	}, nil); st != 201 && st != 409 {
		t.Fatalf("create role=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": uid, "role": "broker-user", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 201 {
		t.Fatalf("assign role=%d %v", st, body)
	}
	token, _, err := e.srv.deps.Tokens.Generate(t.Context(), uid, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return uid, token
}

func TestSharedBrokerUnavailableWithoutProviderOrResource(t *testing.T) {
	e := newEnv(t)
	aliceUID, aliceToken := createBrokerTestUser(t, e, "Alice Broker", "alice.broker@example.test")

	// Without any attached broker adapter the service is unavailable, never
	// silently auto-provisioned.
	st, me, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/me", aliceToken, nil, nil)
	if st != http.StatusOK || me["available"] != false {
		t.Fatalf("unavailable me=%d %v", st, me)
	}
	if raw := mustJSON(me); strings.Contains(raw, `"password":`) || strings.Contains(raw, "secret://") {
		t.Fatalf("me leaked secret material: %s", raw)
	}
	if st, body, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/credential", aliceToken, nil, nil); st != http.StatusServiceUnavailable {
		t.Fatalf("credential without provider=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/broker/application-password", aliceToken, nil, nil); st != http.StatusServiceUnavailable {
		t.Fatalf("rotate without provider=%d %v", st, body)
	}

	// Provider present but no messaging/broker resource in the tenant: still
	// unavailable and no console account is created.
	provider := attachBrokerTestProvider(t, e, false)
	if st, body, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/credential", aliceToken, nil, nil); st != http.StatusServiceUnavailable {
		t.Fatalf("credential without resource=%d %v", st, body)
	}
	// The Artemis console SSO is admin-only; owner is a global admin and
	// still receives the clear unavailable state without a broker resource.
	if st, body, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/sso", e.ownerToken, nil, nil); st != http.StatusServiceUnavailable {
		t.Fatalf("sso without resource=%d %v", st, body)
	}
	provider.mu.Lock()
	opened, users := len(provider.opened), len(provider.users)
	provider.mu.Unlock()
	if opened != 0 || users != 0 {
		t.Fatalf("no resource must not open admin or create account: opened=%d users=%d", opened, users)
	}

	// RBAC: reader lacks shared/broker/use, unauthenticated is rejected.
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/me", e.readerToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("reader me=%d", st)
	}
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/credential", e.readerToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("reader credential=%d", st)
	}
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/me", "", nil, nil); st != http.StatusUnauthorized {
		t.Fatalf("anonymous me=%d", st)
	}
	if got := sharedservices.BrokerConsoleUsername(e.ten.UID, aliceUID); me["username"] != got {
		t.Fatalf("username=%v want %s", me["username"], got)
	}

	// A service principal cannot manage a personal broker console account.
	spToken := createServiceToken(t, e, "broker-bot", "owner")
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/me", spToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("service principal me=%d", st)
	}
}

func TestSharedBrokerMeExposesSanitizedEndpointsAndSummary(t *testing.T) {
	e := newEnv(t)
	provider := attachBrokerTestProvider(t, e, true)
	outputs := map[string]any{
		"mqttTlsUrl":                "mqtts://mqtt.acme.example.test:8883",
		"mqttWebSocketTlsUrl":       "wss://mqtt.acme.example.test/mqtt",
		"endpointUrls":              map[string]any{"mqtt5": "mqtts://mqtt.acme.example.test:8883", "amqp": "amqps://mqtt.acme.example.test:5671"},
		"messagingManagedQueues":    []any{"jobs", "events", "jobs"},
		"messagingManagedTopics":    []any{"events", "audit"},
		"messagingManagedAddresses": []any{"events", "jobs"},
		"artemisPassword":           "must-not-leak-broker-secret",
		"secretRefs":                map[string]any{"user-app": "secret://broker/app"},
	}
	resource, err := e.st.GetResource(context.Background(), "res-broker")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.UpdateResourceObserved(context.Background(), resource.UID, resource.Generation,
		domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, nil); err != nil {
		t.Fatal(err)
	}
	_, token := createBrokerTestUser(t, e, "Alice Broker Meta", "alice.broker.meta@example.test")
	provider.mu.Lock()
	openedBefore := len(provider.opened)
	provider.mu.Unlock()

	st, me, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/me", token, nil, nil)
	if st != http.StatusOK || me["available"] != true {
		t.Fatalf("broker me=%d %v", st, me)
	}
	if me["mqttUrl"] != "mqtts://mqtt.acme.example.test:8883" ||
		me["mqttWebSocketUrl"] != "wss://mqtt.acme.example.test/mqtt" ||
		me["amqpUrl"] != "amqps://mqtt.acme.example.test:5671" ||
		me["endpoint"] != "https://broker.acme.example.test" {
		t.Fatalf("broker me endpoints=%v", me)
	}
	summary, ok := me["summary"].(map[string]any)
	if !ok {
		t.Fatalf("broker me summary missing: %v", me)
	}
	for key, want := range map[string][]string{
		"queues":    {"jobs", "events"},
		"topics":    {"events", "audit"},
		"addresses": {"events", "jobs"},
	} {
		rawItems, ok := summary[key].([]any)
		if !ok || len(rawItems) != len(want) {
			t.Fatalf("summary %s=%v want %v", key, summary[key], want)
		}
		for i, wantValue := range want {
			if rawItems[i] != wantValue {
				t.Fatalf("summary %s[%d]=%v want %s", key, i, rawItems[i], wantValue)
			}
		}
	}
	raw := mustJSON(me)
	for _, secret := range []string{"password", "secret://", "must-not-leak-broker-secret", "messagingManagedUsers"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("broker me leaked %q: %s", secret, raw)
		}
	}
	provider.mu.Lock()
	openedAfter := len(provider.opened)
	provider.mu.Unlock()
	if openedAfter != openedBefore+1 {
		t.Fatalf("broker me should not mutate/open console account beyond availability check: before=%d after=%d", openedBefore, openedAfter)
	}
}

func TestSharedBrokerRevealRotateAndNoSecretLeak(t *testing.T) {
	e := newEnv(t)
	provider := attachBrokerTestProvider(t, e, true)
	aliceUID, aliceToken := createBrokerTestUser(t, e, "Alice Broker", "alice.reveal@example.test")
	username := sharedservices.BrokerConsoleUsername(e.ten.UID, aliceUID)

	st, me, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/me", aliceToken, nil, nil)
	if st != http.StatusOK || me["available"] != true || me["username"] != username || me["hasPassword"] != false {
		t.Fatalf("me=%d %v", st, me)
	}
	if me["endpoint"] != "https://broker.acme.example.test" {
		t.Fatalf("endpoint=%v", me["endpoint"])
	}
	if raw := mustJSON(me); strings.Contains(raw, `"password":`) || strings.Contains(raw, "secret://") {
		t.Fatalf("me leaked secret material: %s", raw)
	}
	if st, list, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/accounts", e.ownerToken, nil, nil); st != http.StatusOK || strings.Contains(strings.ToLower(mustJSON(list)), "password") {
		t.Fatalf("accounts list=%d %v", st, list)
	}

	// First reveal generates, stores encrypted and applies the console password.
	st, cred, headers := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/credential", aliceToken, nil, nil)
	if st != http.StatusOK || cred["username"] != username || cred["instance"] != "https://broker.acme.example.test" {
		t.Fatalf("credential=%d %v", st, cred)
	}
	password, _ := cred["password"].(string)
	if password == "" {
		t.Fatal("reveal did not return a password")
	}
	if headers.Get("Cache-Control") != "no-store" {
		t.Fatalf("credential cache-control=%q", headers.Get("Cache-Control"))
	}
	provider.mu.Lock()
	applied := provider.users[username]
	provider.mu.Unlock()
	if applied != password {
		t.Fatalf("console account not applied with revealed password")
	}
	row, err := e.st.GetSecretForTenant(t.Context(), e.ten.UID, sharedservices.BrokerAccountPasswordRef(e.ten.UID, aliceUID))
	if err != nil {
		t.Fatalf("password secret missing: %v", err)
	}
	if strings.Contains(string(row.Ciphertext), password) {
		t.Fatal("broker password stored in clear text")
	}
	stored, err := e.sec.Reveal(t.Context(), e.ten.UID, sharedservices.BrokerAccountPasswordRef(e.ten.UID, aliceUID))
	if err != nil || string(stored) != password {
		t.Fatalf("stored password mismatch err=%v", err)
	}
	if st, me, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/me", aliceToken, nil, nil); st != http.StatusOK || me["hasPassword"] != true {
		t.Fatalf("me after reveal=%d %v", st, me)
	}

	// Rotation replaces the console password and invalidates the previous one.
	st, rotated, headers := e.do("POST", "/api/v1/tenants/acme/shared-services/broker/application-password", aliceToken, map[string]any{}, nil)
	if st != http.StatusOK || rotated["username"] != username {
		t.Fatalf("rotate=%d %v", st, rotated)
	}
	newPassword, _ := rotated["password"].(string)
	if newPassword == "" || newPassword == password {
		t.Fatalf("rotation did not issue a distinct password")
	}
	if headers.Get("Cache-Control") != "no-store" {
		t.Fatalf("rotate cache-control=%q", headers.Get("Cache-Control"))
	}
	provider.mu.Lock()
	appliedAfterRotate := provider.users[username]
	provider.mu.Unlock()
	if appliedAfterRotate != newPassword {
		t.Fatal("rotated password not applied to console account")
	}
	stored, err = e.sec.Reveal(t.Context(), e.ten.UID, sharedservices.BrokerAccountPasswordRef(e.ten.UID, aliceUID))
	if err != nil || string(stored) != newPassword {
		t.Fatalf("stored password not rotated err=%v", err)
	}

	// Audit and account lists never contain either password.
	rawAudit := auditRaw(t, e)
	for _, secret := range []string{password, newPassword} {
		if strings.Contains(rawAudit, secret) {
			t.Fatalf("audit leaked broker password: %s", rawAudit)
		}
	}
	if !strings.Contains(rawAudit, "shared.broker.credential.reveal") || !strings.Contains(rawAudit, "shared.broker.credential.rotate") {
		t.Fatalf("broker audit events missing: %s", rawAudit)
	}
	st, list, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/accounts", e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("accounts list=%d", st)
	}
	rawList := mustJSON(list)
	for _, secret := range []string{password, newPassword} {
		if strings.Contains(rawList, secret) {
			t.Fatalf("accounts list leaked broker password: %s", rawList)
		}
	}

	// Provider failures are sanitized (no upstream secret in HTTP response).
	provider.mu.Lock()
	provider.consoleErr = errors.New("artemis failed with MESSAGING_PASSWORD=" + newPassword)
	provider.mu.Unlock()
	st, failed, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/broker/application-password", aliceToken, map[string]any{}, nil)
	if st != http.StatusBadGateway || strings.Contains(mustJSON(failed), newPassword) {
		t.Fatalf("provider failure response=%d %v", st, failed)
	}
	storedAfterFailure, err := e.sec.Reveal(t.Context(), e.ten.UID, sharedservices.BrokerAccountPasswordRef(e.ten.UID, aliceUID))
	if err != nil || string(storedAfterFailure) != newPassword {
		t.Fatalf("failed rotation did not keep the previous stored password: err=%v", err)
	}
	provider.mu.Lock()
	consoleAfterFailure := provider.users[username]
	provider.mu.Unlock()
	if consoleAfterFailure != newPassword {
		t.Fatal("failed rotation changed the console account password")
	}
}

func TestSharedBrokerSSORedirectsAndRedeemsSingleUseTicket(t *testing.T) {
	e := newEnv(t)
	provider := attachBrokerTestProvider(t, e, true)
	aliceUID, aliceToken := createBrokerTestUser(t, e, "Alice Broker SSO", "alice.broker.sso@example.test")
	if st, body, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{
		"name": "broker-admin-sso", "permissions": []string{"shared/broker/use", "shared/broker/admin"},
	}, nil); st != 201 && st != 409 {
		t.Fatalf("create broker admin role=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": aliceUID, "role": "broker-admin-sso", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 201 {
		t.Fatalf("assign broker admin role=%d %v", st, body)
	}
	username := sharedservices.BrokerConsoleUsername(e.ten.UID, aliceUID)
	path := "/api/v1/tenants/acme/shared-services/broker/sso"

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+path, nil)
	req.Header.Set("Authorization", "Bearer "+aliceToken)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("broker sso status=%d location=%q", res.StatusCode, res.Header.Get("Location"))
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("broker sso Cache-Control=%q", res.Header.Get("Cache-Control"))
	}
	location := res.Header.Get("Location")
	parsed, err := url.Parse(location)
	if err != nil {
		t.Fatalf("broker sso location=%q err=%v", location, err)
	}
	if parsed.Scheme != "https" || parsed.Host != "broker.acme.example.test" || parsed.Path != "/sso/" {
		t.Fatalf("broker sso target=%s%s", parsed.Scheme, parsed.Host+parsed.Path)
	}
	fragment, err := url.ParseQuery(parsed.Fragment)
	if err != nil {
		t.Fatalf("broker sso fragment=%q err=%v", parsed.Fragment, err)
	}
	ticket := fragment.Get("ticket")
	if ticket == "" || fragment.Get("user") != username || fragment.Get("password") != "" {
		t.Fatalf("broker sso fragment=%v", fragment)
	}
	if strings.Contains(parsed.Fragment, "password") {
		t.Fatalf("broker sso fragment must not carry secrets: %q", parsed.Fragment)
	}

	st, body, headers := e.do("POST", path+"/ticket", "", map[string]any{"ticket": ticket}, nil)
	if st != http.StatusOK || body["username"] != username {
		t.Fatalf("redeem broker ticket status=%d body=%v", st, body)
	}
	password, _ := body["password"].(string)
	if password == "" || password == ticket {
		t.Fatalf("redeem broker ticket password missing or equal to ticket: %v", body)
	}
	if headers.Get("Cache-Control") != "no-store" || headers.Get("Pragma") != "no-cache" || headers.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("redeem broker headers cache=%q pragma=%q cors=%q", headers.Get("Cache-Control"), headers.Get("Pragma"), headers.Get("Access-Control-Allow-Origin"))
	}
	provider.mu.Lock()
	applied := provider.users[username]
	provider.mu.Unlock()
	if applied != password {
		t.Fatal("broker sso did not apply the console password")
	}
	if st, _, _ := e.do("POST", path+"/ticket", "", map[string]any{"ticket": ticket}, nil); st != http.StatusNotFound {
		t.Fatalf("broker ticket reuse status=%d", st)
	}
	preflight, _, preflightHeaders := e.do("OPTIONS", path+"/ticket", "", nil, map[string]string{
		"Origin":                        "https://broker.acme.example.test",
		"Access-Control-Request-Method": "POST",
	})
	if preflight != http.StatusNoContent || preflightHeaders.Get("Access-Control-Allow-Origin") != "*" ||
		!strings.Contains(preflightHeaders.Get("Access-Control-Allow-Headers"), "Content-Type") {
		t.Fatalf("broker preflight=%d headers=%v", preflight, preflightHeaders)
	}
	if st, _, _ := e.do("GET", path, e.readerToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("reader broker sso status=%d", st)
	}
	if st, _, _ := e.do("GET", path, "", nil, nil); st != http.StatusUnauthorized {
		t.Fatalf("anonymous broker sso status=%d", st)
	}
	rawAudit := auditRaw(t, e)
	if strings.Contains(rawAudit, password) {
		t.Fatal("audit leaked broker sso password")
	}
	if !strings.Contains(rawAudit, "shared.broker.sso") {
		t.Fatalf("broker sso audit event missing: %s", rawAudit)
	}
}

func TestSharedBrokerRequiresUsableBrokerResource(t *testing.T) {
	for _, state := range []string{
		domain.ProvisioningPending,
		domain.ProvisioningCreating,
		domain.ProvisioningUpdating,
		domain.ProvisioningDeleting,
		domain.ProvisioningFailed,
		domain.ProvisioningCanceled,
	} {
		t.Run(state, func(t *testing.T) {
			e := newEnv(t)
			provider := newServerBrokerConsoleProvider()
			e.srv.deps.Resources.RegisterProvider("messaging", "broker", provider)
			createServerBrokerResourceWithState(t, e, "broker", "res-broker", state)
			e.srv.attachBrokerSharedService(e.srv.SharedServicesRuntime())
			_, token := createBrokerTestUser(t, e, "Alice Unusable", "alice.unusable@example.test")
			beforeAccounts, err := e.st.ListSharedServiceAccounts(context.Background(), e.ten.UID, sharedservices.ServiceBroker)
			if err != nil {
				t.Fatal(err)
			}

			st, me, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/me", token, nil, nil)
			if st != http.StatusOK || me["available"] != false || me["status"] != "Unavailable" {
				t.Fatalf("me with %s resource=%d %v", state, st, me)
			}
			if st, body, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/credential", token, nil, nil); st != http.StatusServiceUnavailable {
				t.Fatalf("credential with %s resource=%d %v", state, st, body)
			}
			if st, body, _ := e.do("POST", "/api/v1/tenants/acme/shared-services/broker/application-password", token, map[string]any{}, nil); st != http.StatusServiceUnavailable {
				t.Fatalf("rotate with %s resource=%d %v", state, st, body)
			}
			provider.mu.Lock()
			opened, users := len(provider.opened), len(provider.users)
			provider.mu.Unlock()
			if opened != 0 || users != 0 {
				t.Fatalf("unusable %s resource opened admin or created account: opened=%d users=%d", state, opened, users)
			}
			afterAccounts, err := e.st.ListSharedServiceAccounts(context.Background(), e.ten.UID, sharedservices.ServiceBroker)
			if err != nil {
				t.Fatal(err)
			}
			if len(afterAccounts) != len(beforeAccounts) {
				t.Fatalf("unusable %s resource changed account rows: %d -> %d", state, len(beforeAccounts), len(afterAccounts))
			}
		})
	}
}

func TestSharedBrokerResolvesOnlyUsableResourceAmongMany(t *testing.T) {
	e := newEnv(t)
	provider := newServerBrokerConsoleProvider()
	e.srv.deps.Resources.RegisterProvider("messaging", "broker", provider)
	createServerBrokerResourceWithState(t, e, "failed-broker", "res-broker-failed", domain.ProvisioningFailed)
	createServerBrokerResourceWithState(t, e, "usable-broker", "res-broker-usable", domain.ProvisioningSucceeded)
	e.srv.attachBrokerSharedService(e.srv.SharedServicesRuntime())
	_, token := createBrokerTestUser(t, e, "Alice Mixed", "alice.mixed@example.test")
	st, me, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/me", token, nil, nil)
	if st != http.StatusOK || me["available"] != true {
		t.Fatalf("me with one usable resource=%d %v", st, me)
	}
	if st, cred, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/credential", token, nil, nil); st != http.StatusOK || cred["password"] == "" {
		t.Fatalf("credential with one usable resource=%d %v", st, cred)
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if len(provider.opened) == 0 || provider.opened[0] != "res-broker-usable" {
		t.Fatalf("provider opened unusable resource: %v", provider.opened)
	}
}

func TestSharedBrokerRevealWaitsForInFlightAccountOperation(t *testing.T) {
	e := newEnv(t)
	provider := attachBrokerTestProvider(t, e, true)
	aliceUID, aliceToken := createBrokerTestUser(t, e, "Alice Lock", "alice.lock@example.test")

	// Backfill and fetch the registry account without generating a password.
	if st, me, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/me", aliceToken, nil, nil); st != http.StatusOK || me["available"] != true {
		t.Fatalf("me=%d %v", st, me)
	}
	accounts, err := e.st.ListSharedServiceAccounts(context.Background(), e.ten.UID, sharedservices.ServiceBroker)
	if err != nil {
		t.Fatal(err)
	}
	var account domain.SharedServiceAccount
	for _, candidate := range accounts {
		if candidate.PrincipalUID == aliceUID {
			account = candidate
		}
	}
	if account.UID == "" {
		t.Fatal("broker account row missing")
	}
	adapter, ok := e.srv.SharedServicesRuntime().Adapter(sharedservices.ServiceBroker)
	if !ok {
		t.Fatal("broker adapter missing")
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	provider.mu.Lock()
	provider.ensureHook = func() { close(entered); <-release }
	provider.mu.Unlock()

	adapterDone := make(chan error, 1)
	go func() {
		adapterDone <- adapter.Ensure(context.Background(), sharedservices.AccountFromDomain(account))
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("adapter Ensure did not reach the console backend")
	}

	provider.mu.Lock()
	openedBaseline := len(provider.opened)
	provider.mu.Unlock()
	type revealResult struct {
		status int
		body   map[string]any
	}
	revealDone := make(chan revealResult, 1)
	go func() {
		st, body, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/credential", aliceToken, nil, nil)
		revealDone <- revealResult{status: st, body: body}
	}()
	select {
	case early := <-revealDone:
		t.Fatalf("reveal completed while account lock held: %d %v", early.status, early.body)
	case <-time.After(100 * time.Millisecond):
	}
	provider.mu.Lock()
	opened := len(provider.opened)
	provider.mu.Unlock()
	if opened != openedBaseline {
		t.Fatalf("reveal opened console admin while account lock held: baseline=%d opened=%d", openedBaseline, opened)
	}
	released = true
	close(release)
	if err := <-adapterDone; err != nil {
		t.Fatalf("adapter Ensure=%v", err)
	}
	select {
	case res := <-revealDone:
		if res.status != http.StatusOK || res.body["password"] == "" {
			t.Fatalf("reveal after release=%d %v", res.status, res.body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("reveal did not complete after releasing account lock")
	}
}

func TestSharedBrokerAccountLifecycleDisableDeleteAndCleanup(t *testing.T) {
	e := newEnv(t)
	provider := attachBrokerTestProvider(t, e, true)
	aliceUID, aliceToken := createBrokerTestUser(t, e, "Alice Lifecycle", "alice.lifecycle@example.test")
	username := sharedservices.BrokerConsoleUsername(e.ten.UID, aliceUID)

	st, cred, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/credential", aliceToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("initial credential=%d %v", st, cred)
	}
	firstPassword := cred["password"].(string)

	// Disabling the user clears the encrypted password and blocks reveal.
	if st, body, _ := e.do("PATCH", "/api/v1/tenants/acme/directory/users/"+aliceUID, e.ownerToken, map[string]any{"disabled": true}, nil); st != http.StatusOK {
		t.Fatalf("disable user=%d %v", st, body)
	}
	if _, err := e.st.GetSecretForTenant(t.Context(), e.ten.UID, sharedservices.BrokerAccountPasswordRef(e.ten.UID, aliceUID)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("disabled user broker secret still present: %v", err)
	}
	if st, body, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/credential", aliceToken, nil, nil); st != http.StatusForbidden && st != http.StatusUnauthorized {
		t.Fatalf("disabled user credential=%d %v", st, body)
	}

	// Re-enabling starts clean and issues a fresh password.
	if st, body, _ := e.do("PATCH", "/api/v1/tenants/acme/directory/users/"+aliceUID, e.ownerToken, map[string]any{"disabled": false}, nil); st != http.StatusOK {
		t.Fatalf("re-enable user=%d %v", st, body)
	}
	freshToken, _, err := e.srv.deps.Tokens.Generate(t.Context(), aliceUID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	aliceToken = freshToken
	st, cred, _ = e.do("GET", "/api/v1/tenants/acme/shared-services/broker/credential", aliceToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("credential after re-enable=%d %v", st, cred)
	}
	if cred["password"] == firstPassword {
		t.Fatal("re-enable reused the deleted broker password")
	}

	// The shared-services adapter disables and deletes console accounts on
	// lifecycle reconciliation.
	rt := e.srv.SharedServicesRuntime()
	adapter, ok := rt.Adapter(sharedservices.ServiceBroker)
	if !ok {
		t.Fatal("broker adapter missing from shared runtime")
	}
	accounts, err := e.st.ListSharedServiceAccounts(t.Context(), e.ten.UID, sharedservices.ServiceBroker)
	if err != nil {
		t.Fatal(err)
	}
	var account domain.SharedServiceAccount
	for _, candidate := range accounts {
		if candidate.PrincipalUID == aliceUID {
			account = candidate
		}
	}
	if account.UID == "" {
		t.Fatal("broker account missing")
	}
	active := sharedservices.AccountFromDomain(account)
	if err := adapter.Ensure(t.Context(), active); err != nil {
		t.Fatal(err)
	}
	if err := adapter.Disable(t.Context(), active); err != nil {
		t.Fatal(err)
	}
	provider.mu.Lock()
	disabled := provider.disabled[username]
	provider.mu.Unlock()
	if !disabled {
		t.Fatal("adapter Disable did not disable console user")
	}
	if err := adapter.Delete(t.Context(), active); err != nil {
		t.Fatal(err)
	}
	provider.mu.Lock()
	_, stillPresent := provider.users[username]
	provider.mu.Unlock()
	if stillPresent {
		t.Fatal("adapter Delete did not delete console user")
	}

	// Deleting the principal cleans the encrypted broker password immediately.
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/broker/credential", aliceToken, nil, nil); st != http.StatusOK {
		t.Fatalf("credential before delete=%d", st)
	}
	if st, body, _ := e.do("DELETE", "/api/v1/tenants/acme/directory/users/"+aliceUID, e.ownerToken, nil, nil); st != http.StatusNoContent {
		t.Fatalf("delete user=%d %v", st, body)
	}
	if _, err := e.st.GetSecretForTenant(t.Context(), e.ten.UID, sharedservices.BrokerAccountPasswordRef(e.ten.UID, aliceUID)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted user broker secret still present: %v", err)
	}
}
