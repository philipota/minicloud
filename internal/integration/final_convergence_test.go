package integration

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/azurecompat"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/controller"
	"github.com/philipota/minicloud/internal/credentials"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/messagingendpoint"
	"github.com/philipota/minicloud/internal/mfa"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/rbac"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/server"
	"github.com/philipota/minicloud/internal/settings"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/transit"
	"github.com/philipota/minicloud/internal/vault"
)

type convergenceEnv struct {
	t          *testing.T
	dir        string
	st         *store.Store
	srv        *server.Server
	ts         *httptest.Server
	sec        *secrets.Service
	ten        domain.Tenant
	sub        domain.Subscription
	project    domain.Project
	group      domain.ResourceGroup
	owner      domain.Principal
	reader     domain.Principal
	ownerToken string
	readToken  string
	tokens     *auth.TokenService
	audit      *audit.Logger
	resources  *resources.Service
	catalog    *catalog.Registry
}

func newConvergenceEnv(t *testing.T) *convergenceEnv {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, err := secrets.LoadOrCreateKey(filepath.Join(dir, "secrets.key"))
	if err != nil {
		t.Fatal(err)
	}
	secSvc, err := secrets.NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	vaultSvc, err := vault.NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	transitSvc, err := transit.NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	mfaSvc := mfa.NewService(st, secSvc)
	setSvc := settings.NewService(st, secSvc)
	al := audit.NewLogger(st)
	ops := operations.NewManager(st, al)
	cat := catalog.NewRegistry()
	rsvc := resources.NewService(st, cat, ops, al, quota.NewService(st))
	tokSvc := auth.NewTokenService(st)
	srv, err := server.New(server.Config{StateDir: dir, PublicURL: "https://cloud.example"}, server.Deps{
		Store: st, Settings: setSvc, Secrets: secSvc, Vault: vaultSvc, Transit: transitSvc,
		MFA: mfaSvc, Audit: al, Auth: &auth.Chain{Tokens: tokSvc}, Tokens: tokSvc,
		Catalog: cat, Quota: quota.NewService(st), Ops: ops, Resources: rsvc,
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	t.Cleanup(srv.Close)

	tenantUID, err := domain.NewUID()
	if err != nil {
		t.Fatal(err)
	}
	ten := domain.Tenant{UID: tenantUID, Name: "acme"}
	if err := st.CreateTenant(ctx, ten); err != nil {
		t.Fatal(err)
	}
	sub, err := st.EnsureDefaultSubscription(ctx, ten.UID)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := st.UpsertUserBySubject(ctx, ten.UID, "owner", "owner@example.test", "Owner", nil)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := st.UpsertUserBySubject(ctx, ten.UID, "reader", "reader@example.test", "Reader", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, assignment := range []struct {
		principal string
		role      string
	}{
		{owner.UID, "owner"},
		{reader.UID, "reader"},
	} {
		uid, uidErr := domain.NewUID()
		if uidErr != nil {
			t.Fatal(uidErr)
		}
		if err := st.CreateRoleAssignment(ctx, domain.RoleAssignment{
			UID: uid, PrincipalUID: assignment.principal, Role: assignment.role,
			ScopeType: "tenant", ScopeUID: ten.UID, TenantUID: ten.UID,
		}); err != nil {
			t.Fatal(err)
		}
	}
	ownerToken, _, err := tokSvc.Generate(ctx, owner.UID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	readerToken, _, err := tokSvc.Generate(ctx, reader.UID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	projectUID, err := domain.NewUID()
	if err != nil {
		t.Fatal(err)
	}
	project := domain.Project{
		UID: projectUID, TenantUID: ten.UID,
		SubscriptionUID: sub.UID, Subscription: sub.Name, Name: "prod",
	}
	if err := st.CreateProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	groupUID, err := domain.NewUID()
	if err != nil {
		t.Fatal(err)
	}
	group := domain.ResourceGroup{UID: groupUID, ProjectUID: project.UID, Name: "rg-1"}
	if err := st.CreateResourceGroup(ctx, group); err != nil {
		t.Fatal(err)
	}

	return &convergenceEnv{
		t: t, dir: dir, st: st, srv: srv, ts: ts, sec: secSvc,
		ten: ten, sub: sub, project: project, group: group,
		owner: owner, reader: reader, ownerToken: ownerToken, readToken: readerToken,
		tokens: tokSvc, audit: al, resources: rsvc, catalog: cat,
	}
}

func TestFinalConvergenceDNSStoreBackendIntegration(t *testing.T) {
	env := newConvergenceEnv(t)
	// server.New attaches StoreAzureDNSBackend automatically when a store is present.
	const api = "?api-version=2023-07-01"
	zonePath := "/api/v1/azure/dns/subscriptions/default/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones/example.test"
	status, raw, headers := surfaceDo(t, http.MethodPut, env.ts.URL+zonePath+api, env.ownerToken, map[string]any{
		"location": "global",
		"tags":     map[string]string{"env": "prod"},
	}, nil)
	if status != http.StatusCreated || headers.Get("ETag") == "" {
		t.Fatalf("put DNS zone=%d etag=%q body=%s", status, headers.Get("ETag"), raw)
	}
	if !strings.Contains(string(raw), `"name":"example.test"`) || !strings.Contains(string(raw), `"env":"prod"`) {
		t.Fatalf("DNS zone response=%s", raw)
	}

	recordPath := zonePath + "/A/www"
	status, raw, _ = surfaceDo(t, http.MethodPut, env.ts.URL+recordPath+api, env.ownerToken, map[string]any{
		"properties": map[string]any{
			"TTL":      300,
			"ARecords": []map[string]any{{"ipv4Address": "192.0.2.10"}},
		},
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("put DNS record=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodGet, env.ts.URL+recordPath+api, env.readToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), "192.0.2.10") {
		t.Fatalf("reader get DNS record=%d body=%s", status, raw)
	}

	stored, err := env.st.ListResources(context.Background(), env.ten.UID, env.project.UID, env.group.UID)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, resource := range stored {
		if resource.Provider != "network" || resource.Type != "dns-zone" {
			continue
		}
		found = true
		encoded, marshalErr := json.Marshal(resource.Outputs)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		if !strings.Contains(string(encoded), "www/A") || !strings.Contains(string(encoded), "192.0.2.10") {
			t.Fatalf("DNS record not persisted in store outputs: %s", encoded)
		}
	}
	if !found {
		t.Fatal("Azure DNS zone was not persisted as a network/dns-zone resource")
	}

	status, raw, _ = surfaceDo(t, http.MethodGet, env.ts.URL+zonePath+api, "", nil, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated DNS get=%d body=%s", status, raw)
	}
}

func TestFinalConvergenceServiceBusArtemisFallback(t *testing.T) {
	env := newConvergenceEnv(t)
	base := env.ts.URL + "/api/v1/azure/servicebus/demo"

	// Without an injected backend or a compatible messaging/broker provider the
	// HTTP surface fails honestly with 503 instead of silently using memory.
	status, raw, _ := surfaceDo(t, http.MethodPut, base+"/queues/orders", env.ownerToken, map[string]any{}, nil)
	if status != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured Service Bus put queue=%d body=%s", status, raw)
	}

	if err := env.srv.AttachAzureServiceBusArtemisConfig(server.AzureServiceBusArtemisConfig{AllowMemoryFallback: true}); err != nil {
		t.Fatalf("explicit Artemis memory fallback: %v", err)
	}
	status, raw, _ = surfaceDo(t, http.MethodPut, base+"/queues/orders", env.ownerToken, map[string]any{"maxSizeInMegabytes": 1024}, nil)
	if status != http.StatusCreated {
		t.Fatalf("fallback put queue=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodPut, base+"/topics/events", env.ownerToken, map[string]any{}, nil)
	if status != http.StatusCreated {
		t.Fatalf("fallback put topic=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodPut, base+"/topics/events/subscriptions/workers", env.ownerToken, map[string]any{"maxDeliveryCount": 3}, nil)
	if status != http.StatusCreated {
		t.Fatalf("fallback put subscription=%d body=%s", status, raw)
	}

	const messageBody = "integration-servicebus-secret-body-91c2"
	status, raw, _ = surfaceDo(t, http.MethodPost, base+"/queues/orders/messages", env.ownerToken, map[string]any{
		"body":       messageBody,
		"properties": map[string]string{"tenant": "acme"},
	}, nil)
	if status != http.StatusCreated || !strings.Contains(string(raw), messageBody) {
		t.Fatalf("fallback send=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodGet, base+"/queues/orders/messages?maxMessages=1", env.ownerToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), messageBody) {
		t.Fatalf("fallback receive=%d body=%s", status, raw)
	}
	var received struct {
		Messages []struct {
			LockToken string `json:"lockToken"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &received); err != nil {
		t.Fatal(err)
	}
	if len(received.Messages) != 1 || received.Messages[0].LockToken == "" {
		t.Fatalf("fallback receive missing lock token: %s", raw)
	}
	lockToken := received.Messages[0].LockToken
	status, raw, _ = surfaceDo(t, http.MethodPost, base+"/queues/orders/messages/"+lockToken+"/complete", env.ownerToken, map[string]any{}, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"settled":true`) {
		t.Fatalf("fallback complete=%d body=%s", status, raw)
	}
	if strings.Contains(string(raw), messageBody) {
		t.Fatalf("settle response leaked message body: %s", raw)
	}

	status, raw, _ = surfaceDo(t, http.MethodPost, base+"/topics/events/messages", env.ownerToken, map[string]any{"body": "integration-topic-secret"}, nil)
	if status != http.StatusCreated {
		t.Fatalf("fallback topic publish=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodGet, base+"/topics/events/subscriptions/workers/messages", env.ownerToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), "integration-topic-secret") {
		t.Fatalf("fallback subscription receive=%d body=%s", status, raw)
	}

	events, err := env.st.ListAudit(context.Background(), env.ten.UID, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	auditText := string(encoded)
	for _, forbidden := range []string{messageBody, "integration-topic-secret", lockToken} {
		if strings.Contains(auditText, forbidden) {
			t.Fatalf("Service Bus audit leaked %q: %s", forbidden, auditText)
		}
	}
	var sawAudit bool
	for _, event := range events {
		if event.Action == "azure.servicebus.request" {
			sawAudit = true
			for _, key := range []string{"body", "password", "token", "lockToken"} {
				if _, ok := event.Details[key]; ok {
					t.Fatalf("Service Bus audit details contain %q: %+v", key, event.Details)
				}
			}
		}
	}
	if !sawAudit {
		t.Fatal("missing azure.servicebus.request audit event")
	}
}

type convergenceMQTTCredentials struct {
	users     map[string]messagingendpoint.Identity
	passwords map[string]string
}

func (v *convergenceMQTTCredentials) AuthenticatePassword(_ context.Context, _, username, password string) (messagingendpoint.Identity, error) {
	if expected, ok := v.passwords[username]; ok && expected == password {
		if identity, ok := v.users[username]; ok {
			return identity, nil
		}
	}
	return messagingendpoint.Identity{}, errors.New("credential backend diagnostic")
}

func (v *convergenceMQTTCredentials) AuthenticateClientCertificate(_ context.Context, _, _ string, _ *x509.Certificate) (messagingendpoint.Identity, error) {
	return messagingendpoint.Identity{}, errors.New("certificate backend diagnostic")
}

func seedConvergenceMessagingResource(t *testing.T, env *convergenceEnv, name, uid string, outputs map[string]any) domain.Resource {
	t.Helper()
	resource := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(env.ten.Name, env.project.Name, env.group.Name, "messaging", "broker", name),
		Name: name, Provider: "messaging", Type: "broker", APIVersion: "v1",
		Tenant: env.ten.Name, TenantUID: env.ten.UID,
		Subscription: env.project.Subscription, SubscriptionUID: env.project.SubscriptionUID,
		Project: env.project.Name, ProjectUID: env.project.UID,
		ResourceGroup: env.group.Name, GroupUID: env.group.UID,
		Location: "local", Plan: "small",
		Spec:       json.RawMessage(`{"storageGb":10,"tls":true}`),
		Outputs:    outputs,
		SecretRefs: map[string]string{"device": "secret://messaging-orders/device"},
	}
	if err := env.st.CreateResource(context.Background(), resource); err != nil {
		t.Fatal(err)
	}
	return resource
}

func TestFinalConvergenceMQTTMultiProtocolEndpoints(t *testing.T) {
	env := newConvergenceEnv(t)
	resource := seedConvergenceMessagingResource(t, env, "orders", "messaging-orders-final", map[string]any{
		"internalHost": "orders.prod.acme.home.lab",
		"internalPort": 1883,
		"host":         "127.0.0.1",
		"port":         32000,
		"consoleUrl":   "/console",
		"ports":        map[string]any{"amqp": 5671, "jms": 61617, "management": 8443},
	})

	controller, err := messagingendpoint.NewAccessController(messagingendpoint.AccessControllerConfig{
		Authorizer: messagingendpoint.AuthorizerFunc(func(_ context.Context, identity messagingendpoint.Identity, action rbac.Action, _ rbac.Scope) bool {
			if identity.TenantID != env.ten.UID {
				return false
			}
			switch identity.PrincipalID {
			case env.owner.UID:
				return true
			case env.reader.UID:
				return action == rbac.ActionResourcesRead
			default:
				return false
			}
		}),
		Namespaces: []messagingendpoint.NamespacePolicy{{
			Name: "orders", TenantID: env.ten.UID,
			ACLs: []messagingendpoint.ACLEntry{
				{PrincipalID: env.owner.UID, TenantID: env.ten.UID, Pattern: "orders/#", Permissions: []messagingendpoint.ACLPermission{messagingendpoint.ACLRead, messagingendpoint.ACLWrite}},
				{PrincipalID: env.reader.UID, TenantID: env.ten.UID, Pattern: "orders/+", Permissions: []messagingendpoint.ACLPermission{messagingendpoint.ACLRead}},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	env.srv.SetAzureMessagingAccessController(controller)
	const (
		devicePassword = "integration-device-password-8b31"
		msiToken       = "integration-mqtt-msi-token-sensitive"
		readerToken    = "integration-mqtt-reader-token-sensitive"
	)
	env.srv.SetAzureMessagingCredentialVerifier(&convergenceMQTTCredentials{
		users: map[string]messagingendpoint.Identity{
			"device": {PrincipalID: env.owner.UID, TenantID: env.ten.UID, Kind: "messaging_client"},
		},
		passwords: map[string]string{"device": devicePassword},
	})
	now := time.Now().UTC()
	env.srv.SetAzureTokenVerifier(azurecompat.TokenVerifierFunc(func(_ context.Context, raw string) (azurecompat.TokenClaims, error) {
		switch raw {
		case msiToken:
			return azurecompat.TokenClaims{
				Subject: "mqtt-msi-sub", ObjectID: env.owner.UID, TenantID: env.ten.UID,
				Kind: azurecompat.TokenKindMSI, Audience: []string{azurecompat.AudienceServiceBus},
				ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
			}, nil
		case readerToken:
			return azurecompat.TokenClaims{
				Subject: "mqtt-reader-sub", ObjectID: env.reader.UID, TenantID: env.ten.UID,
				Kind: azurecompat.TokenKindMSI, Audience: []string{azurecompat.AudienceServiceBus},
				ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
			}, nil
		default:
			return azurecompat.TokenClaims{}, errors.New("verifier diagnostic raw=" + raw)
		}
	}))

	// Authenticated endpoint discovery is mounted on the bootstrap/server mux.
	status, raw, _ := surfaceDo(t, http.MethodGet, env.ts.URL+"/api/v1/azure/messaging/endpoints?namespace=orders", env.ownerToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("messaging endpoints=%d body=%s", status, raw)
	}
	if strings.Contains(string(raw), "secret://") || strings.Contains(string(raw), devicePassword) {
		t.Fatalf("messaging endpoints leaked secret metadata: %s", raw)
	}
	var endpoints struct {
		Namespace   string   `json:"namespace"`
		ResourceUID string   `json:"resourceUid"`
		Protocols   []string `json:"protocols"`
		Endpoints   []struct {
			Protocol string `json:"protocol"`
			Host     string `json:"host"`
			Port     int    `json:"port"`
			TLS      bool   `json:"tls"`
			URL      string `json:"url"`
		} `json:"endpoints"`
		Legacy map[string]any `json:"legacy"`
	}
	if err := json.Unmarshal(raw, &endpoints); err != nil {
		t.Fatal(err)
	}
	if endpoints.Namespace != "orders" || endpoints.ResourceUID != resource.UID || len(endpoints.Endpoints) != 4 {
		t.Fatalf("messaging endpoints response=%+v", endpoints)
	}
	if strings.Join(endpoints.Protocols, ",") != "amqp,jms,mqtt5,http-management" {
		t.Fatalf("messaging protocols=%v", endpoints.Protocols)
	}
	byProtocol := map[string]struct {
		Host string
		Port int
		TLS  bool
		URL  string
	}{}
	for _, ep := range endpoints.Endpoints {
		byProtocol[ep.Protocol] = struct {
			Host string
			Port int
			TLS  bool
			URL  string
		}{ep.Host, ep.Port, ep.TLS, ep.URL}
	}
	if ep := byProtocol["mqtt5"]; !ep.TLS || ep.Port != 1883 || !strings.HasPrefix(ep.URL, "mqtts://") {
		t.Fatalf("mqtt5 endpoint=%+v", ep)
	}
	if ep := byProtocol["amqp"]; !ep.TLS || ep.Port != 5671 || ep.URL != "amqps://orders.prod.acme.home.lab:5671" {
		t.Fatalf("amqp endpoint=%+v", ep)
	}
	if endpoints.Legacy["host"] != "127.0.0.1" || endpoints.Legacy["port"] != float64(32000) {
		t.Fatalf("legacy host/port not preserved: %v", endpoints.Legacy)
	}

	// MQTT 5 authorization bridge: TLS and protocolVersion 5 are mandatory.
	authURL := env.ts.URL + "/api/v1/azure/messaging/mqtt/authorize"
	status, raw, _ = surfaceDo(t, http.MethodPost, authURL, "", map[string]any{
		"namespace": "orders", "protocolVersion": 5, "tls": true,
		"operation": "publish", "destinationKind": "topic", "destination": "orders/created", "token": msiToken,
	}, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"allowed":true`) || strings.Contains(string(raw), msiToken) {
		t.Fatalf("mqtt token authorize=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodPost, authURL, "", map[string]any{
		"namespace": "orders", "protocolVersion": 5, "tls": false,
		"operation": "publish", "destinationKind": "topic", "destination": "orders/created", "token": msiToken,
	}, nil)
	if status != http.StatusBadRequest || strings.Contains(string(raw), msiToken) {
		t.Fatalf("mqtt without TLS=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodPost, authURL, "", map[string]any{
		"namespace": "orders", "protocolVersion": 5, "tls": true,
		"operation": "receive", "destinationKind": "queue", "destination": "orders/jobs",
		"username": "device", "password": devicePassword,
	}, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"authMethod":"password"`) || strings.Contains(string(raw), devicePassword) {
		t.Fatalf("mqtt password authorize=%d body=%s", status, raw)
	}

	// The generic authorize route applies the same controller/RBAC/ACL to
	// AMQP 1.0, JMS, MQTT 5 and HTTP management.
	genericURL := env.ts.URL + "/api/v1/azure/messaging/authorize"
	for _, protocol := range []string{"amqp", "jms", "mqtt5", "http-management"} {
		status, raw, _ = surfaceDo(t, http.MethodPost, genericURL, "", map[string]any{
			"protocol": protocol, "namespace": "orders", "tls": true,
			"operation": "publish", "destinationKind": "topic", "destination": "orders/created", "token": msiToken,
		}, nil)
		if status != http.StatusOK || !strings.Contains(string(raw), `"protocol":"`+protocol+`"`) || strings.Contains(string(raw), msiToken) {
			t.Fatalf("protocol parity %s=%d body=%s", protocol, status, raw)
		}
	}
	status, raw, _ = surfaceDo(t, http.MethodPost, genericURL, "", map[string]any{
		"protocol": "mqtt5", "namespace": "orders", "tls": true,
		"operation": "publish", "destinationKind": "topic", "destination": "orders/created", "token": readerToken,
	}, nil)
	if status != http.StatusForbidden || strings.Contains(string(raw), readerToken) {
		t.Fatalf("reader publish should be forbidden=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodPost, genericURL, "", map[string]any{
		"protocol": "amqp", "namespace": "orders", "tls": true,
		"operation": "receive", "destinationKind": "queue", "destination": "orders/jobs", "token": readerToken,
	}, nil)
	if status != http.StatusOK || strings.Contains(string(raw), readerToken) {
		t.Fatalf("reader receive should be allowed=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodPost, genericURL, "", map[string]any{
		"protocol": "kafka", "namespace": "orders", "tls": true, "operation": "connect", "token": msiToken,
	}, nil)
	if status != http.StatusBadRequest || strings.Contains(string(raw), msiToken) {
		t.Fatalf("unsupported protocol=%d body=%s", status, raw)
	}

	events, err := env.st.ListAudit(context.Background(), env.ten.UID, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{msiToken, readerToken, devicePassword, "verifier diagnostic", "credential backend diagnostic"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("messaging audit leaked %q: %s", forbidden, encoded)
		}
	}
	var sawAuthorize, sawEndpoints bool
	for _, event := range events {
		switch event.Action {
		case "azure.messaging.authorize":
			sawAuthorize = true
		case "azure.messaging.endpoints.read":
			sawEndpoints = true
		}
	}
	if !sawAuthorize || !sawEndpoints {
		t.Fatalf("missing messaging audit events: authorize=%v endpoints=%v", sawAuthorize, sawEndpoints)
	}
}

func TestFinalConvergenceGatewayRuntimeStatus(t *testing.T) {
	env := newConvergenceEnv(t)
	const gatewayToken = "integration-gateway-token-secret"
	now := time.Now().UTC()
	env.srv.SetAzureTokenVerifier(azurecompat.TokenVerifierFunc(func(_ context.Context, raw string) (azurecompat.TokenClaims, error) {
		if raw == gatewayToken {
			return azurecompat.TokenClaims{
				Subject: "gateway-msi", ObjectID: env.owner.UID, TenantID: env.ten.UID,
				Kind: azurecompat.TokenKindMSI, Audience: []string{azurecompat.AudienceSQL},
				ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
			}, nil
		}
		return azurecompat.TokenClaims{}, errors.New("gateway verifier diagnostic " + raw)
	}))
	manager, err := env.srv.NewAzureGatewayManager()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	env.srv.AttachAzureGatewayManager(manager)

	const base = "/api/v1/azure/gateways"
	status, raw, _ := surfaceDo(t, http.MethodGet, env.ts.URL+base, "", nil, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated gateway list=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodGet, env.ts.URL+base, env.readToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"gateways":[]`) {
		t.Fatalf("reader gateway list=%d body=%s", status, raw)
	}

	startPath := base + "/pg-runtime/start"
	startBody := map[string]any{
		"protocol":       "postgresql",
		"backendAddress": "127.0.0.1:5432",
		"listenAddress":  "127.0.0.1:0",
		"disableTls":     true,
		"maxConnections": 4,
	}
	status, raw, _ = surfaceDo(t, http.MethodPost, env.ts.URL+startPath, env.readToken, startBody, nil)
	if status != http.StatusForbidden {
		t.Fatalf("reader gateway start=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodPost, env.ts.URL+startPath, env.ownerToken, startBody, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"running":true`) || strings.Contains(string(raw), gatewayToken) {
		t.Fatalf("owner gateway start=%d body=%s", status, raw)
	}
	var started struct {
		ResourceUID   string `json:"resourceUid"`
		ListenAddress string `json:"listenAddress"`
		Running       bool   `json:"running"`
	}
	if err := json.Unmarshal(raw, &started); err != nil {
		t.Fatal(err)
	}
	if started.ResourceUID != "pg-runtime" || started.ListenAddress == "" || !started.Running {
		t.Fatalf("started gateway=%+v", started)
	}

	status, raw, _ = surfaceDo(t, http.MethodGet, env.ts.URL+base+"/pg-runtime", env.readToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"running":true`) || !strings.Contains(string(raw), `"resourceUid":"pg-runtime"`) {
		t.Fatalf("gateway status=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodGet, env.ts.URL+base, env.readToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"resourceUid":"pg-runtime"`) {
		t.Fatalf("gateway list after start=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodGet, env.ts.URL+base+"/missing", env.readToken, nil, nil)
	if status != http.StatusNotFound {
		t.Fatalf("missing gateway status=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodPost, env.ts.URL+base+"/bad/start", env.ownerToken, map[string]any{
		"protocol": "memcached", "backendAddress": "127.0.0.1:11211", "listenAddress": "127.0.0.1:0",
	}, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("invalid gateway protocol=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodPost, env.ts.URL+base+"/pg-runtime/stop", env.ownerToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"running":false`) {
		t.Fatalf("gateway stop=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodGet, env.ts.URL+base+"/pg-runtime", env.readToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"running":false`) {
		t.Fatalf("gateway stopped status=%d body=%s", status, raw)
	}

	events, err := env.st.ListAudit(context.Background(), env.ten.UID, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), gatewayToken) {
		t.Fatalf("gateway audit leaked token: %s", encoded)
	}
}

type convergenceCredentialAdmin struct {
	mu      sync.Mutex
	users   map[string]string
	applied int
	revoked int
}

func (a *convergenceCredentialAdmin) ApplyPassword(_ context.Context, username, password string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.applied++
	if a.users == nil {
		a.users = map[string]string{}
	}
	a.users[username] = password
	return nil
}

func (a *convergenceCredentialAdmin) RevokeUser(_ context.Context, username string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.revoked++
	delete(a.users, username)
	return nil
}

func (a *convergenceCredentialAdmin) password(username string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	value, ok := a.users[username]
	return value, ok
}

type convergenceCredentialProvider struct {
	admin *convergenceCredentialAdmin
}

func (p *convergenceCredentialProvider) PlanUpdate(domain.Resource, domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}

func (p *convergenceCredentialProvider) Apply(context.Context, domain.Operation, domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"},
		map[string]any{"host": "127.0.0.1", "port": 5432, "username": "app"}, nil, nil
}

func (p *convergenceCredentialProvider) CredentialDatabaseAdmin(context.Context, domain.Resource) (credentials.DatabaseAdmin, error) {
	return p.admin, nil
}

func TestFinalConvergenceCredentialsHTTPRoutesRotationGetAndCleanup(t *testing.T) {
	env := newConvergenceEnv(t)
	ctx := context.Background()
	admin := &convergenceCredentialAdmin{users: map[string]string{}}
	env.resources.RegisterProvider("db", "postgresql", &convergenceCredentialProvider{admin: admin})

	const resourceUID = "res-http-credentials-final"
	resource := domain.Resource{
		UID:  resourceUID,
		ID:   domain.CanonicalResourceID(env.ten.Name, env.project.Name, env.group.Name, "db", "postgresql", "orders"),
		Name: "orders", Provider: "db", Type: "postgresql", APIVersion: "v1",
		Tenant: env.ten.Name, TenantUID: env.ten.UID,
		Subscription: env.project.Subscription, SubscriptionUID: env.project.SubscriptionUID,
		Project: env.project.Name, ProjectUID: env.project.UID,
		ResourceGroup: env.group.Name, GroupUID: env.group.UID,
		Location: "local", Plan: "small", Spec: json.RawMessage(`{"storageGb":10}`),
		Status:     domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, ObservedGeneration: 1, Health: "Healthy"},
		Outputs:    map[string]any{"host": "127.0.0.1", "port": 5432, "username": "app"},
		SecretRefs: map[string]string{},
	}
	if err := env.st.CreateResource(ctx, resource); err != nil {
		t.Fatal(err)
	}
	resPath := "/api/v1/tenants/acme/projects/prod/resourceGroups/rg-1/providers/db/postgresql/orders"

	status, raw, _ := surfaceDo(t, http.MethodPost, env.ts.URL+resPath+"/credentials:issue", env.ownerToken, map[string]any{
		"user": "app", "ttlSeconds": 600,
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("HTTP issue credential=%d body=%s", status, raw)
	}
	var issued struct {
		Password string `json:"password"`
		Lease    struct {
			UID      string `json:"uid"`
			Username string `json:"username"`
			Status   string `json:"status"`
		} `json:"lease"`
	}
	if err := json.Unmarshal(raw, &issued); err != nil {
		t.Fatal(err)
	}
	if issued.Password == "" || issued.Lease.UID == "" || issued.Lease.Status != "active" {
		t.Fatalf("issued credential=%+v", issued)
	}
	if got, ok := admin.password("app"); !ok || got != issued.Password {
		t.Fatal("issued password was not applied through the registered DB provider")
	}

	// GET lease by UID returns sanitized metadata only (no password).
	status, raw, _ = surfaceDo(t, http.MethodGet, env.ts.URL+resPath+"/credentials/"+issued.Lease.UID, env.ownerToken, nil, nil)
	if status != http.StatusOK || strings.Contains(string(raw), issued.Password) || !strings.Contains(string(raw), issued.Lease.UID) {
		t.Fatalf("HTTP get lease=%d body=%s", status, raw)
	}

	// HTTP rotation replaces the password and revokes the previous lease.
	status, raw, _ = surfaceDo(t, http.MethodPost, env.ts.URL+resPath+"/credentials/"+issued.Lease.UID+"/rotate", env.ownerToken, map[string]any{"ttlSeconds": 900}, nil)
	if status != http.StatusCreated {
		t.Fatalf("HTTP rotate credential=%d body=%s", status, raw)
	}
	var rotated struct {
		Password string `json:"password"`
		Lease    struct {
			UID    string `json:"uid"`
			Status string `json:"status"`
		} `json:"lease"`
	}
	if err := json.Unmarshal(raw, &rotated); err != nil {
		t.Fatal(err)
	}
	if rotated.Password == "" || rotated.Password == issued.Password || rotated.Lease.UID == issued.Lease.UID || rotated.Lease.Status != "active" {
		t.Fatalf("rotated credential=%+v", rotated)
	}
	if got, ok := admin.password("app"); !ok || got != rotated.Password {
		t.Fatal("rotated password was not applied through the registered DB provider")
	}
	status, raw, _ = surfaceDo(t, http.MethodGet, env.ts.URL+resPath+"/credentials/"+issued.Lease.UID, env.ownerToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"status":"revoked"`) || strings.Contains(string(raw), issued.Password) {
		t.Fatalf("old lease after rotate=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodPost, env.ts.URL+resPath+"/credentials/"+issued.Lease.UID+"/rotate", env.ownerToken, map[string]any{}, nil)
	if status != http.StatusConflict || strings.Contains(string(raw), issued.Password) || strings.Contains(string(raw), rotated.Password) {
		t.Fatalf("rotate revoked lease=%d body=%s", status, raw)
	}

	// HTTP cleanup route: expire a lease through the broker seam, then trigger
	// the mounted cleanup handler.
	broker := credentials.NewBroker(env.st, env.sec)
	applier := credentials.NewApplierWithAdmin(broker, admin)
	expiring, err := applier.Issue(ctx, env.ten.UID, resourceUID, "expiring", time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	status, raw, _ = surfaceDo(t, http.MethodPost, env.ts.URL+"/api/v1/tenants/acme/credentials/cleanup", env.readToken, nil, nil)
	if status != http.StatusForbidden {
		t.Fatalf("reader cleanup=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodPost, env.ts.URL+"/api/v1/tenants/acme/credentials/cleanup", env.ownerToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"cleaned":1`) || strings.Contains(string(raw), expiring.Password) || strings.Contains(string(raw), rotated.Password) {
		t.Fatalf("HTTP cleanup=%d body=%s", status, raw)
	}
	if _, ok := admin.password("expiring"); ok {
		t.Fatal("HTTP cleanup did not revoke the expired DB user")
	}
	expiredLease, err := env.st.GetCredentialLease(ctx, expiring.Lease.UID)
	if err != nil || expiredLease.Status != domain.CredentialLeaseStatusRevoked {
		t.Fatalf("expired lease after HTTP cleanup=%+v err=%v", expiredLease, err)
	}
	if _, err := env.sec.Reveal(ctx, env.ten.UID, expiring.Lease.SecretRef); err == nil {
		t.Fatal("expired secret still readable after HTTP cleanup")
	}

	events, err := env.st.ListAudit(ctx, env.ten.UID, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	auditText := string(encoded)
	for _, secret := range []string{issued.Password, rotated.Password, expiring.Password} {
		if strings.Contains(auditText, secret) {
			t.Fatalf("credential audit leaked password: %s", auditText)
		}
	}
	var sawRotate, sawCleanup bool
	for _, event := range events {
		switch event.Action {
		case "credentials.rotate":
			sawRotate = true
		case "credentials.cleanup":
			sawCleanup = true
		}
	}
	if !sawRotate || !sawCleanup {
		t.Fatalf("missing credential audit events: rotate=%v cleanup=%v", sawRotate, sawCleanup)
	}
}

func TestFinalConvergenceCredentialsBrokerRotationAndControllerCleanup(t *testing.T) {
	env := newConvergenceEnv(t)
	ctx := context.Background()
	admin := &convergenceCredentialAdmin{users: map[string]string{}}
	broker := credentials.NewBroker(env.st, env.sec)
	applier := credentials.NewApplierWithAdmin(broker, admin)
	const resourceUID = "res-final-convergence-credentials"

	first, err := applier.Issue(ctx, env.ten.UID, resourceUID, "app", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := admin.password("app"); !ok || got != first.Password {
		t.Fatal("initial credential was not applied to the database admin seam")
	}
	if stored, err := env.sec.Reveal(ctx, env.ten.UID, first.Lease.SecretRef); err != nil || string(stored) != first.Password {
		t.Fatalf("initial credential secret missing: %q err=%v", stored, err)
	}
	leaseJSON, _ := json.Marshal(first.Lease)
	if strings.Contains(string(leaseJSON), first.Password) {
		t.Fatal("credential password leaked into lease metadata")
	}

	// Rotation is available through credentials.Applier (not exposed as an HTTP route).
	second, err := applier.Rotate(ctx, first.Lease.UID, 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if second.Lease.UID == first.Lease.UID || second.Password == first.Password {
		t.Fatalf("rotation did not replace lease/password: first=%+v second=%+v", first.Lease, second.Lease)
	}
	if got, ok := admin.password("app"); !ok || got != second.Password {
		t.Fatal("rotated password was not applied or old password remains")
	}
	oldLease, err := env.st.GetCredentialLease(ctx, first.Lease.UID)
	if err != nil || oldLease.Status != domain.CredentialLeaseStatusRevoked {
		t.Fatalf("old lease=%+v err=%v", oldLease, err)
	}
	if _, err := env.sec.Reveal(ctx, env.ten.UID, first.Lease.SecretRef); err == nil {
		t.Fatal("old credential secret still readable after rotation")
	}
	if _, err := applier.Rotate(ctx, first.Lease.UID, time.Minute); !errors.Is(err, credentials.ErrLeaseNotActive) {
		t.Fatalf("rotating revoked lease err=%v", err)
	}

	// Controller cleanup hook revokes the SQL user and cleans lease/secret.
	hook := controller.CredentialsCleanupHook{
		Cleaner: applier,
		Now:     func() time.Time { return time.Now().UTC().Add(time.Hour) },
	}
	cleaned, err := hook.RunOnce(ctx, time.Time{})
	if err != nil || cleaned != 1 {
		t.Fatalf("controller cleanup hook cleaned=%d err=%v", cleaned, err)
	}
	if _, ok := admin.password("app"); ok {
		t.Fatal("expired database user was not revoked by controller cleanup")
	}
	cleanedLease, err := env.st.GetCredentialLease(ctx, second.Lease.UID)
	if err != nil || cleanedLease.Status != domain.CredentialLeaseStatusRevoked {
		t.Fatalf("cleaned lease=%+v err=%v", cleanedLease, err)
	}
	if _, err := env.sec.Reveal(ctx, env.ten.UID, second.Lease.SecretRef); err == nil {
		t.Fatal("cleaned credential secret still readable")
	}
	cleaned, err = hook.RunOnce(ctx, time.Time{})
	if err != nil || cleaned != 0 {
		t.Fatalf("cleanup hook should be idempotent: cleaned=%d err=%v", cleaned, err)
	}

	// Direct controller entry point also drives the Applier/Broker seam.
	expired, err := applier.Issue(ctx, env.ten.UID, resourceUID, "app2", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	cleaned, err = controller.CleanupExpiredCredentials(ctx, applier, time.Now().UTC().Add(2*time.Second))
	if err != nil || cleaned != 1 {
		t.Fatalf("Controller cleanup=%d err=%v", cleaned, err)
	}
	if _, ok := admin.password("app2"); ok {
		t.Fatal("expired app2 database user was not revoked")
	}
	expiredLease, err := env.st.GetCredentialLease(ctx, expired.Lease.UID)
	if err != nil || expiredLease.Status != domain.CredentialLeaseStatusRevoked {
		t.Fatalf("expired lease=%+v err=%v", expiredLease, err)
	}
}

func TestFinalConvergenceMeetPatchAndSharedConfigDelete(t *testing.T) {
	env := newConvergenceEnv(t)
	meetingPath := "/api/v1/tenants/acme/shared-services/meet/meetings"
	const (
		initialPassword = "meeting-initial-password-secret"
		updatedPassword = "meeting-updated-password-secret"
	)
	status, raw, _ := surfaceDo(t, http.MethodPost, env.ts.URL+meetingPath, env.ownerToken, map[string]any{
		"title": "Initial room", "lobby": true, "password": initialPassword, "expiresInMinutes": 60,
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("create meeting=%d body=%s", status, raw)
	}
	created := decodeJSONMap(t, raw)
	uid, _ := created["uid"].(string)
	if uid == "" {
		t.Fatalf("create meeting missing uid: %s", raw)
	}
	detailPath := meetingPath + "/" + uid

	status, raw, _ = surfaceDo(t, http.MethodPatch, env.ts.URL+detailPath, env.readToken, map[string]any{"title": "Nope"}, nil)
	if status != http.StatusForbidden || strings.Contains(string(raw), initialPassword) {
		t.Fatalf("reader patch meeting=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodPatch, env.ts.URL+detailPath, env.ownerToken, map[string]any{
		"title": "Updated room", "lobby": false, "password": updatedPassword, "expiresInMinutes": 90,
	}, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"title":"Updated room"`) || !strings.Contains(string(raw), `"hasPassword":true`) {
		t.Fatalf("owner patch meeting=%d body=%s", status, raw)
	}
	for _, secret := range []string{initialPassword, updatedPassword, "passwordHash"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("patch meeting response leaked %q: %s", secret, raw)
		}
	}
	status, raw, _ = surfaceDo(t, http.MethodGet, env.ts.URL+detailPath, env.ownerToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"title":"Updated room"`) || strings.Contains(string(raw), updatedPassword) {
		t.Fatalf("detail after patch=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodGet, env.ts.URL+meetingPath, env.ownerToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"title":"Updated room"`) || strings.Contains(string(raw), updatedPassword) {
		t.Fatalf("list after patch=%d body=%s", status, raw)
	}

	basePath := "/api/v1/tenants/acme/shared-services"
	status, raw, _ = surfaceDo(t, http.MethodPut, env.ts.URL+basePath+"/meet/config", env.ownerToken, map[string]any{
		"enabled": false, "autoProvision": false, "maxParticipants": 15,
	}, nil)
	if status != http.StatusOK {
		t.Fatalf("put meet config=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodPut, env.ts.URL+basePath+"/chat/config", env.ownerToken, map[string]any{"defaultQuota": 1024}, nil)
	if status != http.StatusOK {
		t.Fatalf("put chat config=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodDelete, env.ts.URL+basePath+"/meet/config", env.readToken, nil, nil)
	if status != http.StatusForbidden {
		t.Fatalf("reader delete config=%d body=%s", status, raw)
	}
	status, raw, headers := surfaceDo(t, http.MethodDelete, env.ts.URL+basePath+"/meet/config", env.ownerToken, nil, nil)
	if status != http.StatusOK || headers.Get("ETag") == "" || !strings.Contains(string(raw), `"enabled":true`) || !strings.Contains(string(raw), `"service":"meet"`) {
		t.Fatalf("delete meet config=%d etag=%q body=%s", status, headers.Get("ETag"), raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodGet, env.ts.URL+basePath+"/chat/config", env.ownerToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"defaultQuota":1024`) {
		t.Fatalf("delete meet config altered chat=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodDelete, env.ts.URL+basePath+"/config", env.ownerToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"chat"`) || !strings.Contains(string(raw), `"meet"`) {
		t.Fatalf("delete all config=%d body=%s", status, raw)
	}
	status, raw, _ = surfaceDo(t, http.MethodPost, env.ts.URL+basePath+"/chat/accounts/resync", env.ownerToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"status":"not_configured"`) {
		t.Fatalf("resync without runtime=%d body=%s", status, raw)
	}

	events, err := env.st.ListAudit(context.Background(), env.ten.UID, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	auditText := string(encoded)
	for _, secret := range []string{initialPassword, updatedPassword} {
		if strings.Contains(auditText, secret) {
			t.Fatalf("meet/config audit leaked password %q: %s", secret, auditText)
		}
	}
	for _, action := range []string{"shared.meet.meeting.update", "shared.services.config.delete", "shared.services.resync"} {
		if !strings.Contains(auditText, action) {
			t.Errorf("audit missing action %q: %s", action, auditText)
		}
	}
}

func TestFinalConvergenceObservabilityMetricsAndHealthDetails(t *testing.T) {
	env := newConvergenceEnv(t)
	env.srv.RegisterObservabilityRoutes()

	status, raw, _ := surfaceDo(t, http.MethodGet, env.ts.URL+"/metrics", "", nil, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated metrics=%d body=%s", status, raw)
	}
	status, raw, headers := surfaceDo(t, http.MethodGet, env.ts.URL+"/metrics", env.ownerToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("metrics=%d body=%s", status, raw)
	}
	if ct := headers.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain; version=0.0.4") {
		t.Fatalf("metrics content-type=%q", ct)
	}
	metricsText := string(raw)
	for _, want := range []string{
		"# HELP minicloud_health_status ",
		`minicloud_health_component_status{component="store",status="ok"} 1`,
		`minicloud_health_component_latency_milliseconds{component="pki"}`,
		"minicloud_health_timestamp_seconds ",
	} {
		if !strings.Contains(metricsText, want) {
			t.Errorf("/metrics missing %q:\n%s", want, metricsText)
		}
	}
	for _, forbidden := range []string{env.ownerToken, "-----BEGIN", "PRIVATE KEY"} {
		if strings.Contains(metricsText, forbidden) {
			t.Fatalf("/metrics leaked %q:\n%s", forbidden, metricsText)
		}
	}
	status, _, _ = surfaceDo(t, http.MethodGet, env.ts.URL+"/metrics", env.readToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("reader metrics=%d", status)
	}

	status, raw, _ = surfaceDo(t, http.MethodGet, env.ts.URL+"/api/v1/health/details?component=store", env.ownerToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("health details=%d body=%s", status, raw)
	}
	details := decodeJSONMap(t, raw)
	if details["component"] != "store" {
		t.Fatalf("health details component=%v", details["component"])
	}
	components, _ := details["components"].([]any)
	if len(components) != 1 {
		t.Fatalf("filtered health components=%v body=%s", components, raw)
	}
	if component, _ := components[0].(map[string]any); component["name"] != "store" {
		t.Fatalf("filtered component=%v", components[0])
	}
	history, _ := details["history"].([]any)
	if len(history) != 1 || details["historyLimit"] == nil {
		t.Fatalf("health details history=%v limit=%v", details["history"], details["historyLimit"])
	}
	status, raw, _ = surfaceDo(t, http.MethodGet, env.ts.URL+"/api/v1/health/history?component=store", env.ownerToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"history"`) || strings.Contains(string(raw), env.ownerToken) {
		t.Fatalf("health history=%d body=%s", status, raw)
	}
}

func TestFinalConvergenceOpenAPIAdminMatrixAndHonestDocs(t *testing.T) {
	matrixPath := repoFile("docs", "reference", "admin-surface-matrix.md")
	matrix := parseMarkdownTable(t, matrixPath)
	for _, id := range []string{
		"azure-gateways", "azure-messaging-multiprotocol",
		"database-credentials", "pki-health", "azure-servicebus-management",
		"azure-dns-management", "azure-keyvault",
	} {
		row, ok := matrix[id]
		if !ok {
			t.Errorf("admin capability %s missing from admin-surface-matrix.md", id)
			continue
		}
		if len(row) < 7 {
			t.Errorf("%s: expected 7 audit/RBAC/limits columns, got %v", id, row)
		}
		for i, cell := range row {
			if strings.TrimSpace(cell) == "" || strings.Contains(strings.ToUpper(cell), "TODO") {
				t.Errorf("%s: admin matrix cell %d empty or TODO", id, i)
			}
		}
	}
	matrixRaw, err := os.ReadFile(matrixPath)
	if err != nil {
		t.Fatal(err)
	}
	matrixText := string(matrixRaw)
	for _, required := range []string{
		"Service Bus / Event Hubs",
		"pas de listener AMQP 1.0/CBS wire",
		"SetAzureServiceBusBackend",
		"AllowMemoryFallback",
		"Azure DNS",
		"SetAzureDNSBackend",
		"StoreAzureDNSBackend",
		"SetAzureMessagingAccessController",
		"SetAzureMessagingCredentialVerifier",
		"RegisterAzureMQTTRoutes",
		"AttachAzureGatewayManager",
		"RegisterAzureGatewayRoutes",
		"Prometheus",
		"RegisterObservabilityRoutes",
		"montés via `RegisterObservabilityRoutes` dans `server.go`",
		"DELETE /shared-services/config",
		"PATCH /meet/meetings/{uid}",
		"Applier.Rotate",
		"credentials/{leaseUID}/rotate",
		"credentials/cleanup",
	} {
		if !strings.Contains(matrixText, required) {
			t.Errorf("admin matrix missing honest limitation/wording %q", required)
		}
	}

	azureDoc, err := os.ReadFile(repoFile("docs", "operations", "azure-compat-surfaces.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		"MQTT", "RegisterAzureMQTTRoutes", "RegisterAzureGatewayRoutes",
		"AllowMemoryFallback", "StoreAzureDNSBackend", "SetAzureDNSBackend",
		"pas de listener", "Prometheus", "/metrics", "RegisterObservabilityRoutes",
	} {
		if !strings.Contains(string(azureDoc), required) {
			t.Errorf("azure operations doc missing %q", required)
		}
	}
	healthDoc, err := os.ReadFile(repoFile("docs", "operations", "health.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"/metrics", "Prometheus", "RegisterObservabilityRoutes", "aucune route `/metrics` Prometheus n'est montée par défaut"} {
		if !strings.Contains(string(healthDoc), required) {
			t.Errorf("health operations doc missing honest metrics limitation %q", required)
		}
	}
	credentialsDoc, err := os.ReadFile(repoFile("docs", "operations", "database-credentials.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"Applier.Rotate", "POST .../credentials/{leaseUID}/rotate", "POST /api/v1/credentials/cleanup", "test"} {
		if !strings.Contains(string(credentialsDoc), required) {
			t.Errorf("database credentials doc missing honest rotation/cleanup wording %q", required)
		}
	}

	env := newConvergenceEnv(t)
	status, raw, _ := surfaceDo(t, http.MethodGet, env.ts.URL+"/api/v1/openapi.json", "", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("openapi=%d body=%s", status, raw)
	}
	var doc struct {
		OpenAPI string                    `json:"openapi"`
		Paths   map[string]map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.OpenAPI == "" || len(doc.Paths) == 0 {
		t.Fatalf("invalid OpenAPI document: %s", raw)
	}
	validMethods := map[string]bool{
		"get": true, "put": true, "post": true, "delete": true, "patch": true,
		"head": true, "options": true, "trace": true,
	}
	for path, methods := range doc.Paths {
		if len(methods) == 0 {
			t.Errorf("OpenAPI path %s has no methods", path)
		}
		for method := range methods {
			if !validMethods[strings.ToLower(method)] {
				t.Errorf("OpenAPI path %s has invalid method %q", path, method)
			}
		}
	}
	requiredMethods := map[string][]string{
		"/api/v1/tenants/{tenant}/projects":                                                                                                   {"get", "post"},
		"/api/v1/tenants/{tenant}/shared-services/meet/meetings/{uid}":                                                                        {"get", "patch", "delete"},
		"/api/v1/tenants/{tenant}/shared-services/meet/meetings/{uid}/revoke":                                                                 {"post"},
		"/api/v1/tenants/{tenant}/shared-services/config":                                                                                     {"get", "put", "delete"},
		"/api/v1/tenants/{tenant}/shared-services/{service}/config":                                                                           {"get", "put", "delete"},
		"/api/v1/tenants/{tenant}/shared-services/{service}/accounts/resync":                                                                  {"post"},
		"/api/v1/tenants/{tenant}/shared-services/{service}/accounts/reconcile":                                                               {"post"},
		"/api/v1/tenants/{tenant}/shared-services/resync":                                                                                     {"post"},
		"/api/v1/tenants/{tenant}/shared-services/vpn/peers":                                                                                  {"get", "post"},
		"/api/v1/tenants/{tenant}/shared-services/vpn/peers/{peer}":                                                                           {"delete"},
		"/api/v1/tenants/{tenant}/shared-services/vpn/peers/{peer}/config":                                                                    {"get"},
		"/api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/credentials":                   {"get"},
		"/api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/credentials:issue":             {"post"},
		"/api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/credentials/{leaseUID}":        {"get", "delete"},
		"/api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}/credentials/{leaseUID}/rotate": {"post"},
		"/api/v1/credentials/cleanup":                                                                                                         {"post"},
		"/api/v1/admin/credentials/cleanup":                                                                                                   {"post"},
		"/api/v1/tenants/{tenant}/credentials/cleanup":                                                                                        {"post"},
		"/api/v1/azure/gateways":                 {"get", "head", "post", "delete"},
		"/api/v1/azure/gateways/{rest...}":       {"get", "head", "post", "delete"},
		"/api/v1/azure/messaging/endpoints":      {"get"},
		"/api/v1/azure/messaging/mqtt/authorize": {"post"},
		"/api/v1/azure/messaging/authorize":      {"post"},
		"/api/v1/azure/servicebus/token":         {"post"},
		"/api/v1/azure/servicebus/{rest...}":     {"get", "head", "post", "put", "patch", "delete"},
		"/api/v1/azure/eventhubs/token":          {"post"},
		"/api/v1/azure/eventhubs/{rest...}":      {"get", "head", "post", "put", "patch", "delete"},
		"/api/v1/azure/servicebus/":              {"get", "head", "post", "put", "patch", "delete"},
		"/api/v1/azure/eventhubs/":               {"get", "head", "post", "put", "patch", "delete"},
		"/api/v1/azure/dns/{rest...}":            {"get", "head", "post", "put", "patch", "delete"},
		"/api/v1/azure/dns/":                     {"get", "head", "post", "put", "patch", "delete"},
		"/api/v1/azure/blob/{path...}":           {"get", "head", "put", "post", "delete"},
		"/api/v1/azure/arm/{resourceId...}":      {"get", "head"},
		"/api/v1/azure/sql/token":                {"post"},
		"/api/v1/azure/cache/token":              {"post"},
		"/api/v1/health":                         {"get"},
		"/api/v1/pki/status":                     {"get"},
	}
	for path, wantMethods := range requiredMethods {
		methods, ok := doc.Paths[path]
		if !ok {
			t.Errorf("required OpenAPI path %s missing", path)
			continue
		}
		for _, method := range wantMethods {
			if _, ok := methods[method]; !ok {
				t.Errorf("OpenAPI path %s missing method %s (got %v)", path, method, methods)
			}
		}
	}

	// Probe the real mux for mounted routes without inventing or calling them:
	// unauthenticated requests must be rejected by authentication, not 404/405.
	probes := []struct {
		method string
		path   string
		body   any
		header map[string]string
	}{
		{http.MethodGet, "/api/v1/azure/gateways", nil, nil},
		{http.MethodPost, "/api/v1/azure/gateways", map[string]any{}, nil},
		{http.MethodGet, "/api/v1/azure/messaging/endpoints?namespace=orders", nil, nil},
		{http.MethodPost, "/api/v1/azure/messaging/mqtt/authorize", map[string]any{}, nil},
		{http.MethodPost, "/api/v1/azure/messaging/authorize", map[string]any{"protocol": "amqp"}, nil},
		{http.MethodGet, "/api/v1/azure/servicebus/demo/queues", nil, nil},
		{http.MethodPut, "/api/v1/azure/servicebus/demo/queues/orders", map[string]any{}, nil},
		{http.MethodGet, "/api/v1/azure/dns/subscriptions/default/resourceGroups/rg-1/providers/Microsoft.Network/dnsZones?api-version=2023-07-01", nil, nil},
		{http.MethodGet, "/api/v1/azure/blob/media?restype=container", nil, map[string]string{"x-ms-version": "2021-12-02"}},
		{http.MethodGet, "/api/v1/azure/arm/subscriptions/default/resourcegroups", nil, nil},
		{http.MethodGet, "/api/v1/health", nil, nil},
		{http.MethodGet, "/api/v1/pki/status", nil, nil},
		{http.MethodGet, "/api/v1/tenants/acme/shared-services/vpn/peers", nil, nil},
	}
	for _, probe := range probes {
		status, raw, _ := surfaceDo(t, probe.method, env.ts.URL+probe.path, "", probe.body, probe.header)
		if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
			t.Errorf("route %s %s is not mounted: status=%d body=%s", probe.method, probe.path, status, raw)
			continue
		}
		if status != http.StatusUnauthorized {
			t.Errorf("route %s %s unauthenticated status=%d want 401 body=%s", probe.method, probe.path, status, raw)
		}
	}
}
