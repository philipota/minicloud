package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/azurecompat"
)

func TestEventHubsHandlerAliasManagementRuntimeAndRefusals(t *testing.T) {
	e := newEnv(t)
	broker := &serverFakeSBBroker{queue: &serverFakeSBQueue{}, topic: &serverFakeSBTopic{}}
	admin := newServerFakeSBAdmin()
	e.srv.SetAzureServiceBusBackend(broker, admin)
	ts := httptest.NewServer(e.srv.AzureEventHubsHandler())
	t.Cleanup(ts.Close)
	base := ts.URL + "/api/v1/azure/eventhubs/demo"

	// s.auth rejects unauthenticated callers before the alias is evaluated.
	st, raw, _ := serverAzureSBRequest(t, http.MethodGet, base+"/eventhubs", "", nil, nil)
	if st != http.StatusUnauthorized {
		t.Fatalf("unauth list eventhubs=%d body=%s", st, raw)
	}

	// Reader can read management metadata, but cannot create hubs or send.
	st, raw, _ = serverAzureSBRequest(t, http.MethodGet, base+"/eventhubs", e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), `"value":[]`) {
		t.Fatalf("reader list eventhubs=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodPut, base+"/eventhubs/orders", e.readerToken, map[string]any{"partitionCount": 2}, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), "partitionCount") {
		t.Fatalf("reader put eventhub=%d body=%s", st, raw)
	}
	if env := serverAzureSBDecodeError(t, raw); env.Error.Code != "AuthorizationFailed" {
		t.Fatalf("reader put eventhub error=%+v", env)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost, base+"/eventhubs/orders/messages", e.readerToken, map[string]any{"body": "reader-secret-eventhub"}, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), "reader-secret-eventhub") {
		t.Fatalf("reader send eventhub=%d body=%s", st, raw)
	}

	// Owner manages an event hub and a consumer group through Event Hubs aliases.
	st, raw, hdr := serverAzureSBRequest(t, http.MethodPut, base+"/eventhubs/orders", e.ownerToken, map[string]any{"partitionCount": 2}, nil)
	if st != http.StatusCreated {
		t.Fatalf("put eventhub=%d body=%s", st, raw)
	}
	if hdr.Get("x-ms-request-id") == "" {
		t.Fatalf("missing x-ms-request-id: %v", hdr)
	}
	var hub azurecompat.ServiceBusTopicInfo
	if err := json.Unmarshal(raw, &hub); err != nil {
		t.Fatal(err)
	}
	if hub.Name != "orders" || hub.Namespace != "demo" || hub.PartitionCount != 2 || hub.ETag == "" {
		t.Fatalf("eventhub=%+v body=%s", hub, raw)
	}
	// The namespaces/{ns} prefix is accepted through the alias too.
	st, raw, _ = serverAzureSBRequest(t, http.MethodGet, ts.URL+"/api/v1/azure/eventhubs/namespaces/demo/eventhubs/orders", e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), `"name":"orders"`) {
		t.Fatalf("namespaces eventhub get=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodPut, base+"/eventhubs/orders/consumergroups/workers", e.ownerToken, map[string]any{"maxDeliveryCount": 5}, nil)
	if st != http.StatusCreated {
		t.Fatalf("put consumergroup=%d body=%s", st, raw)
	}
	var group azurecompat.ServiceBusSubscriptionInfo
	if err := json.Unmarshal(raw, &group); err != nil {
		t.Fatal(err)
	}
	if group.Name != "workers" || group.Topic != "orders" || group.Namespace != "demo" || group.MaxDeliveryCount != 5 {
		t.Fatalf("consumergroup=%+v body=%s", group, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodGet, base+"/eventhubs/orders/consumergroups/workers", e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), `"maxDeliveryCount":5`) {
		t.Fatalf("get consumergroup=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodGet, base+"/eventhubs/orders/consumergroups", e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), `"name":"workers"`) {
		t.Fatalf("list consumergroups=%d body=%s", st, raw)
	}

	// Runtime send/receive/settle shares the Service Bus engine (no duplication).
	const (
		messageBody   = "eventhubs-secret-message-payload"
		propertyValue = "eventhubs-secret-property"
	)
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost, base+"/eventhubs/orders/messages", e.ownerToken, map[string]any{
		"body":       messageBody,
		"properties": map[string]string{"tier": propertyValue},
	}, nil)
	if st != http.StatusCreated {
		t.Fatalf("send eventhub=%d body=%s", st, raw)
	}
	var sent azurecompat.ServiceBusMessage
	if err := json.Unmarshal(raw, &sent); err != nil {
		t.Fatal(err)
	}
	if sent.MessageID == "" || sent.LockToken == "" || sent.Body != messageBody || sent.Properties["tier"] != propertyValue {
		t.Fatalf("sent=%+v body=%s", sent, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodGet, base+"/eventhubs/orders/consumergroups/workers/messages?maxMessages=5&peek=true", e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), messageBody) {
		t.Fatalf("receive eventhub=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost, base+"/eventhubs/orders/consumergroups/workers/messages/"+sent.LockToken+"/complete", e.ownerToken, map[string]any{}, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), `"settled":true`) {
		t.Fatalf("settle consumergroup=%d body=%s", st, raw)
	}
	if len(broker.topic.settled) != 1 || broker.topic.settled[0].Action != azurecompat.ServiceBusSettleComplete {
		t.Fatalf("settled=%+v", broker.topic.settled)
	}

	// Messaging-scoped JWT works through the alias; another Azure scope is refused.
	_, me, _ := e.do("GET", "/api/v1/me", e.ownerToken, nil, nil)
	ownerUID := me["uid"].(string)
	messagingToken, _, err := e.srv.deps.Tokens.GenerateScoped(context.Background(), ownerUID, "eh-client", []string{azurecompat.AudienceServiceBus + "/.default"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost, base+"/eventhubs/orders/messages", messagingToken, map[string]any{"body": "scoped-eventhubs-send"}, nil)
	if st != http.StatusCreated {
		t.Fatalf("messaging scope send=%d body=%s", st, raw)
	}
	storageToken, _, err := e.srv.deps.Tokens.GenerateScoped(context.Background(), ownerUID, "eh-client", []string{azurecompat.AudienceStorage + "/.default"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodPut, base+"/eventhubs/wrong-scope", storageToken, map[string]any{}, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), "wrong-scope") {
		t.Fatalf("storage scope put eventhub=%d body=%s", st, raw)
	}

	// Entity 404 and unsupported operations are explicit Azure errors.
	st, raw, _ = serverAzureSBRequest(t, http.MethodGet, base+"/eventhubs/missing", e.ownerToken, nil, nil)
	if st != http.StatusNotFound {
		t.Fatalf("missing eventhub=%d body=%s", st, raw)
	}
	if env := serverAzureSBDecodeError(t, raw); env.Error.Code != "NotFound" {
		t.Fatalf("missing eventhub error=%+v", env)
	}
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, base + "/eventhubs/orders/sessions"},
		{http.MethodPut, base + "/eventhubs/orders/rules/rule-1"},
		{http.MethodPost, base + "/eventhubs/orders/messages/schedule"},
		{http.MethodPost, base + "/eventhubs/orders/consumergroups/workers/messages/lock/renew-lock"},
		{http.MethodGet, base + "/eventhubs/orders/consumergroups/workers/checkpoint"},
	} {
		st, raw, hdr := serverAzureSBRequest(t, tc.method, tc.path, e.ownerToken, nil, nil)
		if st != http.StatusNotImplemented {
			t.Fatalf("%s %s status=%d body=%s", tc.method, tc.path, st, raw)
		}
		if hdr.Get("x-ms-request-id") == "" {
			t.Fatalf("missing request id for %s %s", tc.method, tc.path)
		}
		if env := serverAzureSBDecodeError(t, raw); env.Error.Code != "OperationNotSupported" || env.Error.RequestID == "" {
			t.Fatalf("unsupported error=%+v body=%s", env, raw)
		}
	}

	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	auditJSON := string(mustJSON(events))
	for _, forbidden := range []string{messageBody, propertyValue, "reader-secret-eventhub", "scoped-eventhubs-send"} {
		if strings.Contains(auditJSON, forbidden) {
			t.Fatalf("audit leaked %q: %s", forbidden, auditJSON)
		}
	}
	serviceBusAudits := 0
	for _, ev := range events {
		if ev.Action == "azure.servicebus.request" {
			serviceBusAudits++
		}
	}
	if serviceBusAudits == 0 {
		t.Fatal("missing azure.servicebus.request audit events from Event Hubs alias")
	}
}

func TestEventHubsTokenHandlerCBSJWTAndRefusals(t *testing.T) {
	e := newEnv(t)
	now := time.Now().UTC()
	const (
		eventHubsToken  = "server-eventhubs-token-sensitive"
		serviceBusToken = "server-servicebus-token-sensitive"
		storageToken    = "server-eventhubs-storage-token-sensitive"
		expiredToken    = "server-eventhubs-expired-token-sensitive"
		unknownToken    = "server-eventhubs-unknown-token-sensitive"
	)
	verifier := azurecompat.TokenVerifierFunc(func(_ context.Context, raw string) (azurecompat.TokenClaims, error) {
		switch raw {
		case eventHubsToken:
			return azurecompat.TokenClaims{
				Subject: "eh-sub", ObjectID: "eh-object-1", TenantID: e.ten.UID,
				Kind: azurecompat.TokenKindMSI, Audience: []string{azurecompat.AudienceEventHubs + "/.default"},
				ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
			}, nil
		case serviceBusToken:
			return azurecompat.TokenClaims{
				Subject: "sb-sub", ObjectID: "sb-object-1", ClientID: "sb-client", TenantID: e.ten.UID,
				Kind: azurecompat.TokenKindServicePrincipal, Scope: azurecompat.AudienceServiceBus + "/.default",
				ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
			}, nil
		case storageToken:
			return azurecompat.TokenClaims{
				Subject: "storage-sub", ObjectID: "storage-object", TenantID: e.ten.UID,
				Kind: azurecompat.TokenKindMSI, Audience: []string{azurecompat.AudienceStorage + "/.default"},
				ExpiresAt: now.Add(time.Hour),
			}, nil
		case expiredToken:
			return azurecompat.TokenClaims{
				Subject: "expired-sub", ObjectID: "expired-object", TenantID: e.ten.UID,
				Kind: azurecompat.TokenKindMSI, Audience: []string{azurecompat.AudienceEventHubs},
				ExpiresAt: now.Add(-time.Minute),
			}, nil
		default:
			return azurecompat.TokenClaims{}, errors.New("verifier diagnostic raw=" + raw)
		}
	})
	e.srv.SetAzureTokenVerifier(verifier)
	ts := httptest.NewServer(e.srv.AzureEventHubsTokenHandler())
	t.Cleanup(ts.Close)
	tokenURL := ts.URL + "/api/v1/azure/eventhubs/token"

	st, raw, hdr := serverAzureSBRequest(t, http.MethodPost, tokenURL, "", map[string]any{
		"token": eventHubsToken, "operation": "send",
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("eventhubs jwt token=%d body=%s", st, raw)
	}
	if hdr.Get("x-ms-request-id") == "" {
		t.Fatalf("missing x-ms-request-id: %v", hdr)
	}
	var resp azureServiceBusTokenResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Authenticated || resp.Principal.PrincipalID != "eh-object-1" || resp.Operation != "send" ||
		resp.Permission != "resources/write" || strings.Contains(string(raw), eventHubsToken) {
		t.Fatalf("eventhubs jwt response=%+v body=%s", resp, raw)
	}

	// Service Bus JWT through Bearer header and Event Hubs manage/receive ops.
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost, tokenURL, serviceBusToken, map[string]any{"operation": "manage"}, nil)
	if st != http.StatusOK || strings.Contains(string(raw), serviceBusToken) {
		t.Fatalf("servicebus bearer manage token=%d body=%s", st, raw)
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Authenticated || resp.Principal.PrincipalID != "sb-object-1" || resp.Permission != "resources/action" {
		t.Fatalf("manage response=%+v body=%s", resp, raw)
	}

	// CBS put-token validation is delegated unchanged; response never echoes token.
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost, tokenURL, "", map[string]any{
		"namespace": "demo",
		"audience":  "amqp://demo.servicebus.windows.net/eventhubs/orders",
		"tokenType": "jwt",
		"token":     eventHubsToken,
		"operation": "receive",
	}, nil)
	if st != http.StatusOK || strings.Contains(string(raw), eventHubsToken) {
		t.Fatalf("eventhubs cbs token=%d body=%s", st, raw)
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Authenticated || resp.Principal.PrincipalID != "eh-object-1" || resp.Namespace != "demo" || resp.Permission != "resources/read" {
		t.Fatalf("eventhubs cbs response=%+v body=%s", resp, raw)
	}

	refusals := []struct {
		name       string
		payload    map[string]any
		wantStatus int
		wantCode   string
	}{
		{"missing token", map[string]any{"operation": "send"}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"wrong audience token", map[string]any{"token": storageToken, "operation": "send"}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"expired token", map[string]any{"token": expiredToken, "operation": "receive"}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"unknown verifier error", map[string]any{"token": unknownToken, "operation": "manage"}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"unsupported operation", map[string]any{"token": eventHubsToken, "operation": "schedule"}, http.StatusNotImplemented, "OperationNotSupported"},
		{"cbs wrong token type", map[string]any{
			"namespace": "demo", "audience": "amqp://demo.servicebus.windows.net/orders", "tokenType": "sas", "token": eventHubsToken,
		}, http.StatusBadRequest, "InvalidRequest"},
		{"cbs wrong namespace", map[string]any{
			"namespace": "demo", "audience": "amqp://other.servicebus.windows.net/orders", "tokenType": "jwt", "token": eventHubsToken,
		}, http.StatusBadRequest, "InvalidRequest"},
		{"cbs wrong suffix", map[string]any{
			"namespace": "demo", "audience": "amqp://demo.example.test/orders", "tokenType": "jwt", "token": eventHubsToken,
		}, http.StatusBadRequest, "InvalidRequest"},
	}
	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			st, raw, hdr := serverAzureSBRequest(t, http.MethodPost, tokenURL, "", tc.payload, nil)
			if st != tc.wantStatus {
				t.Fatalf("status=%d want=%d body=%s", st, tc.wantStatus, raw)
			}
			if hdr.Get("x-ms-request-id") == "" {
				t.Fatalf("missing x-ms-request-id: %v", hdr)
			}
			for _, secret := range []string{eventHubsToken, serviceBusToken, storageToken, expiredToken, unknownToken, "verifier diagnostic"} {
				if strings.Contains(string(raw), secret) {
					t.Fatalf("error/response leaked %q: %s", secret, raw)
				}
			}
			env := serverAzureSBDecodeError(t, raw)
			if env.Error.Code != tc.wantCode || env.Error.RequestID == "" || env.Error.InnerError == nil {
				t.Fatalf("error=%+v body=%s", env, raw)
			}
		})
	}

	st, raw, _ = serverAzureSBRequest(t, http.MethodGet, tokenURL, "", nil, nil)
	if st != http.StatusMethodNotAllowed {
		t.Fatalf("wrong token method=%d body=%s", st, raw)
	}
	if env := serverAzureSBDecodeError(t, raw); env.Error.Code != "MethodNotAllowed" {
		t.Fatalf("token method error=%+v", env)
	}

	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	auditJSON := string(mustJSON(events))
	for _, secret := range []string{eventHubsToken, serviceBusToken, storageToken, expiredToken, unknownToken, "verifier diagnostic"} {
		if strings.Contains(auditJSON, secret) {
			t.Fatalf("audit leaked %q: %s", secret, auditJSON)
		}
	}
	tokenAudits := 0
	for _, ev := range events {
		if ev.Action == "azure.servicebus.token.authenticate" {
			tokenAudits++
		}
	}
	if tokenAudits == 0 {
		t.Fatal("missing azure.servicebus.token.authenticate audit event")
	}
}

func TestEventHubsRoutesRegistrationRewriteAndUnavailableRefusal(t *testing.T) {
	// Rewrite helper keeps path aliases/query and does not mutate the original request.
	original, err := http.NewRequest(http.MethodPost, "http://example.test/api/v1/azure/eventhubs/demo/eventhubs/orders/consumergroups/workers/messages?maxMessages=5&api-version=7.5", strings.NewReader(`{"body":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	original.Header.Set("x-ms-client-request-id", "req-1")
	rewritten := rewriteAzureEventHubsRequest(original)
	if rewritten.URL.Path != "/api/v1/azure/servicebus/demo/eventhubs/orders/consumergroups/workers/messages" {
		t.Fatalf("rewritten path=%q", rewritten.URL.Path)
	}
	if rewritten.URL.RawQuery != original.URL.RawQuery || rewritten.Method != original.Method ||
		rewritten.Header.Get("x-ms-client-request-id") != "req-1" {
		t.Fatalf("rewritten request lost method/query/headers: %+v", rewritten)
	}
	if original.URL.Path != "/api/v1/azure/eventhubs/demo/eventhubs/orders/consumergroups/workers/messages" {
		t.Fatalf("original request mutated path=%q", original.URL.Path)
	}
	other, _ := url.Parse("http://example.test/api/v1/azure/servicebus/demo/queues")
	plain := &http.Request{URL: other}
	if got := rewriteAzureEventHubsRequest(plain); got != plain {
		t.Fatalf("non-eventhubs request should be unchanged: %+v", got)
	}

	// RegisterAzureEventHubsRoutes mounts both routes on a fresh mux and is idempotent.
	fresh := &Server{mux: newRouteMux()}
	fresh.RegisterAzureEventHubsRoutes()
	fresh.RegisterAzureEventHubsRoutes()
	if !azureEventHubsRoutesPresent(fresh.mux) {
		t.Fatal("RegisterAzureEventHubsRoutes did not mount Event Hubs routes")
	}
	rec := httptest.NewRecorder()
	fresh.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/azure/eventhubs/demo/eventhubs", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("registered eventhubs handler unauth=%d body=%s", rec.Code, rec.Body.String())
	}

	e := newEnv(t)
	e.srv.RegisterAzureEventHubsRoutes()
	e.srv.RegisterAzureEventHubsRoutes() // idempotent even if server.go already mounted the patterns

	// Without an injected backend the alias refuses with 503 ServiceUnavailable.
	st, raw, _ := serverAzureSBRequest(t, http.MethodPut,
		e.ts.URL+"/api/v1/azure/eventhubs/demo/eventhubs/orders", e.ownerToken, map[string]any{}, nil)
	if st != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured eventhubs put=%d body=%s", st, raw)
	}
	if env := serverAzureSBDecodeError(t, raw); env.Error.Code != "ServiceUnavailable" {
		t.Fatalf("unconfigured error=%+v", env)
	}

	broker := &serverFakeSBBroker{queue: &serverFakeSBQueue{}, topic: &serverFakeSBTopic{}}
	admin := newServerFakeSBAdmin()
	e.srv.SetAzureServiceBusBackend(broker, admin)
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost,
		e.ts.URL+"/api/v1/azure/eventhubs/demo/eventhubs/orders/messages", e.ownerToken, map[string]any{"body": "registered-alias"}, nil)
	if st != http.StatusCreated {
		t.Fatalf("registered eventhubs send=%d body=%s", st, raw)
	}

	// Token route is registered too and refuses missing credentials without leaking.
	e.srv.SetAzureTokenVerifier(azurecompat.TokenVerifierFunc(func(context.Context, string) (azurecompat.TokenClaims, error) {
		return azurecompat.TokenClaims{}, errors.New("verifier diagnostic")
	}))
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost,
		e.ts.URL+"/api/v1/azure/eventhubs/token", "", map[string]any{"operation": "send"}, nil)
	if st != http.StatusUnauthorized || strings.Contains(string(raw), "verifier diagnostic") {
		t.Fatalf("registered eventhubs token=%d body=%s", st, raw)
	}
}
