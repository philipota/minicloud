package server

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/azurecompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/messagingendpoint"
	"github.com/philipota/minicloud/internal/rbac"
)

type serverMQTTCredentials struct {
	users     map[string]messagingendpoint.Identity
	passwords map[string]string
}

func (v *serverMQTTCredentials) AuthenticatePassword(_ context.Context, _, username, password string) (messagingendpoint.Identity, error) {
	if expected, ok := v.passwords[username]; ok && expected == password {
		if identity, ok := v.users[username]; ok {
			return identity, nil
		}
	}
	return messagingendpoint.Identity{}, errors.New("credential backend diagnostic user=" + username + " password=" + password)
}

func (v *serverMQTTCredentials) AuthenticateClientCertificate(_ context.Context, _, _ string, _ *x509.Certificate) (messagingendpoint.Identity, error) {
	return messagingendpoint.Identity{}, errors.New("certificate backend diagnostic")
}

func serverMQTTIdentityFromToken(t *testing.T, e *testEnv, token string) domain.Principal {
	t.Helper()
	_, principal, ok := e.srv.deps.Tokens.Inspect(context.Background(), token)
	if !ok || principal.UID == "" {
		t.Fatalf("token inspect failed for %q", token)
	}
	return principal
}

func serverMQTTController(t *testing.T, e *testEnv, owner, reader domain.Principal, quotas messagingendpoint.QuotaPolicy) *messagingendpoint.AccessController {
	t.Helper()
	controller, err := messagingendpoint.NewAccessController(messagingendpoint.AccessControllerConfig{
		Authorizer: messagingendpoint.AuthorizerFunc(func(ctx context.Context, identity messagingendpoint.Identity, action rbac.Action, scope rbac.Scope) bool {
			return e.srv.allowed(auth.Principal{
				UID: identity.PrincipalID, TenantUID: identity.TenantID, Kind: identity.Kind,
			}, action, scope)
		}),
		Namespaces: []messagingendpoint.NamespacePolicy{{
			Name: "orders", TenantID: e.ten.UID, Quotas: quotas,
			ACLs: []messagingendpoint.ACLEntry{
				{PrincipalID: owner.UID, TenantID: e.ten.UID, Pattern: "orders/#", Permissions: []messagingendpoint.ACLPermission{messagingendpoint.ACLRead, messagingendpoint.ACLWrite}},
				{PrincipalID: reader.UID, TenantID: e.ten.UID, Pattern: "orders/+", Permissions: []messagingendpoint.ACLPermission{messagingendpoint.ACLRead}},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return controller
}

func serverMQTTRequest(t *testing.T, method, url, token string, body any) (int, []byte, http.Header) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, raw, res.Header
}

func serverMQTTDecodeError(t *testing.T, raw []byte) azurecompat.ErrorResponse {
	t.Helper()
	var env azurecompat.ErrorResponse
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("decode error %q: %v", raw, err)
	}
	return env
}

func TestMQTTAuthorizeHandlerTLSAccountsTokenACLAndNoSecretLeak(t *testing.T) {
	e := newEnv(t)
	owner := serverMQTTIdentityFromToken(t, e, e.ownerToken)
	reader := serverMQTTIdentityFromToken(t, e, e.readerToken)
	e.srv.SetAzureMessagingAccessController(serverMQTTController(t, e, owner, reader, messagingendpoint.QuotaPolicy{}))
	e.srv.SetAzureMessagingCredentialVerifier(&serverMQTTCredentials{
		users: map[string]messagingendpoint.Identity{
			"device": {PrincipalID: owner.UID, TenantID: e.ten.UID, Kind: "messaging_client"},
		},
		passwords: map[string]string{"device": "device-secret-password"},
	})
	const (
		msiToken     = "mqtt-msi-token-sensitive"
		spnToken     = "mqtt-spn-token-sensitive"
		readerToken  = "mqtt-reader-token-sensitive"
		storageToken = "mqtt-storage-token-sensitive"
		expiredToken = "mqtt-expired-token-sensitive"
		unknownToken = "mqtt-unknown-token-sensitive"
		badPassword  = "wrong-password-sensitive"
	)
	now := time.Now().UTC()
	e.srv.SetAzureTokenVerifier(azurecompat.TokenVerifierFunc(func(_ context.Context, raw string) (azurecompat.TokenClaims, error) {
		switch raw {
		case msiToken:
			return azurecompat.TokenClaims{
				Subject: "mqtt-msi-sub", ObjectID: owner.UID, TenantID: e.ten.UID,
				Kind: azurecompat.TokenKindMSI, Audience: []string{azurecompat.AudienceServiceBus},
				ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
			}, nil
		case spnToken:
			return azurecompat.TokenClaims{
				Subject: "mqtt-spn-sub", ObjectID: owner.UID, ClientID: "mqtt-spn-client", TenantID: e.ten.UID,
				Kind: azurecompat.TokenKindServicePrincipal, Scope: azurecompat.AudienceServiceBus + "/.default",
				ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
			}, nil
		case readerToken:
			return azurecompat.TokenClaims{
				Subject: "mqtt-reader-sub", ObjectID: reader.UID, TenantID: e.ten.UID,
				Kind: azurecompat.TokenKindMSI, Audience: []string{azurecompat.AudienceServiceBus},
				ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
			}, nil
		case storageToken:
			return azurecompat.TokenClaims{
				Subject: "storage-sub", ObjectID: owner.UID, TenantID: e.ten.UID,
				Kind: azurecompat.TokenKindMSI, Audience: []string{azurecompat.AudienceStorage + "/.default"},
				ExpiresAt: now.Add(time.Hour),
			}, nil
		case expiredToken:
			return azurecompat.TokenClaims{
				Subject: "expired-sub", ObjectID: owner.UID, TenantID: e.ten.UID,
				Kind: azurecompat.TokenKindMSI, Audience: []string{azurecompat.AudienceServiceBus},
				ExpiresAt: now.Add(-time.Minute),
			}, nil
		default:
			return azurecompat.TokenClaims{}, errors.New("verifier diagnostic raw=" + raw)
		}
	}))
	ts := httptest.NewServer(e.srv.AzureMQTTHandler())
	t.Cleanup(ts.Close)

	// MSI token, MQTT 5 + TLS, ACL allows orders/# publish.
	st, raw, hdr := serverMQTTRequest(t, http.MethodPost, ts.URL+"/", "", map[string]any{
		"namespace": "orders", "protocolVersion": 5, "tls": true,
		"operation": "publish", "destinationKind": "topic", "destination": "orders/created",
		"token": msiToken,
	})
	if st != http.StatusOK {
		t.Fatalf("mqtt token publish=%d body=%s", st, raw)
	}
	if hdr.Get("x-ms-request-id") == "" {
		t.Fatalf("missing x-ms-request-id: %v", hdr)
	}
	var response azureMessagingAuthorizeResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatal(err)
	}
	if !response.Authenticated || !response.Allowed || response.Protocol != messagingendpoint.ProtocolMQTT5 ||
		response.Operation != "publish" || response.AuthMethod != "token" || !response.TLS ||
		response.Principal.PrincipalID != owner.UID || response.Principal.TenantID != e.ten.UID {
		t.Fatalf("response=%+v body=%s", response, raw)
	}
	if strings.Contains(string(raw), msiToken) {
		t.Fatalf("response leaked token: %s", raw)
	}

	// Managed account/client password authentication.
	st, raw, _ = serverMQTTRequest(t, http.MethodPost, ts.URL+"/", "", map[string]any{
		"namespace": "orders", "protocolVersion": 5, "tls": true,
		"operation": "receive", "destinationKind": "queue", "destination": "orders/jobs",
		"username": "device", "password": "device-secret-password",
	})
	if st != http.StatusOK {
		t.Fatalf("mqtt password=%d body=%s", st, raw)
	}
	if strings.Contains(string(raw), "device-secret-password") || strings.Contains(string(raw), `"password":`) {
		t.Fatalf("response leaked password: %s", raw)
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatal(err)
	}
	if response.AuthMethod != "password" || response.Principal.Kind != "messaging_client" || response.Operation != "receive" {
		t.Fatalf("password response=%+v", response)
	}

	// SPN JWT through the Bearer header (consistent with Service Bus tokens).
	st, raw, _ = serverMQTTRequest(t, http.MethodPost, ts.URL+"/", spnToken, map[string]any{
		"namespace": "orders", "protocolVersion": 5, "tls": true,
		"operation": "subscribe", "destinationKind": "topic", "destination": "orders/events",
	})
	if st != http.StatusOK || strings.Contains(string(raw), spnToken) {
		t.Fatalf("mqtt spn=%d body=%s", st, raw)
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatal(err)
	}
	if response.Principal.Kind != azurecompat.TokenKindServicePrincipal || response.Principal.PrincipalID != owner.UID {
		t.Fatalf("spn response=%+v", response)
	}

	// Reader has RBAC read and a read-only ACL: receive allowed, write denied.
	st, raw, _ = serverMQTTRequest(t, http.MethodPost, ts.URL+"/", readerToken, map[string]any{
		"namespace": "orders", "protocolVersion": 5, "tls": true,
		"operation": "receive", "destinationKind": "topic", "destination": "orders/created",
	})
	if st != http.StatusOK {
		t.Fatalf("reader receive=%d body=%s", st, raw)
	}
	st, raw, _ = serverMQTTRequest(t, http.MethodPost, ts.URL+"/", readerToken, map[string]any{
		"namespace": "orders", "protocolVersion": 5, "tls": true,
		"operation": "publish", "destinationKind": "topic", "destination": "orders/created",
	})
	if st != http.StatusForbidden {
		t.Fatalf("reader publish=%d body=%s", st, raw)
	}
	if env := serverMQTTDecodeError(t, raw); env.Error.Code != "AuthorizationFailed" {
		t.Fatalf("reader publish error=%+v", env)
	}

	// ACL denial on an unlisted destination is uniform for owner too.
	st, raw, _ = serverMQTTRequest(t, http.MethodPost, ts.URL+"/", "", map[string]any{
		"namespace": "orders", "protocolVersion": 5, "tls": true,
		"operation": "publish", "destinationKind": "topic", "destination": "billing/private",
		"token": msiToken,
	})
	if st != http.StatusForbidden {
		t.Fatalf("acl denial=%d body=%s", st, raw)
	}

	refusals := []struct {
		name       string
		payload    map[string]any
		wantStatus int
		wantCode   string
		secrets    []string
	}{
		{"missing tls", map[string]any{"namespace": "orders", "protocolVersion": 5, "tls": false, "token": msiToken, "operation": "connect"}, http.StatusBadRequest, "InvalidRequest", []string{msiToken}},
		{"wrong mqtt version", map[string]any{"namespace": "orders", "protocolVersion": 3, "tls": true, "token": msiToken, "operation": "connect"}, http.StatusBadRequest, "InvalidRequest", []string{msiToken}},
		{"missing auth", map[string]any{"namespace": "orders", "protocolVersion": 5, "tls": true, "operation": "connect"}, http.StatusUnauthorized, "AuthenticationFailed", nil},
		{"invalid auth method", map[string]any{"namespace": "orders", "protocolVersion": 5, "tls": true, "authMethod": "none", "token": msiToken, "operation": "connect"}, http.StatusBadRequest, "InvalidRequest", []string{msiToken}},
		{"wrong audience", map[string]any{"namespace": "orders", "protocolVersion": 5, "tls": true, "token": storageToken, "operation": "connect"}, http.StatusUnauthorized, "AuthenticationFailed", []string{storageToken}},
		{"expired token", map[string]any{"namespace": "orders", "protocolVersion": 5, "tls": true, "token": expiredToken, "operation": "connect"}, http.StatusUnauthorized, "AuthenticationFailed", []string{expiredToken}},
		{"unknown verifier", map[string]any{"namespace": "orders", "protocolVersion": 5, "tls": true, "token": unknownToken, "operation": "connect"}, http.StatusUnauthorized, "AuthenticationFailed", []string{unknownToken, "verifier diagnostic"}},
		{"bad password", map[string]any{"namespace": "orders", "protocolVersion": 5, "tls": true, "username": "device", "password": badPassword, "operation": "connect"}, http.StatusUnauthorized, "AuthenticationFailed", []string{badPassword, "credential backend diagnostic"}},
		{"missing namespace", map[string]any{"namespace": "missing", "protocolVersion": 5, "tls": true, "token": msiToken, "operation": "connect"}, http.StatusNotFound, "NotFound", []string{msiToken}},
		{"client cert without peer cert", map[string]any{"namespace": "orders", "protocolVersion": 5, "tls": true, "authMethod": "client-certificate", "operation": "connect"}, http.StatusUnauthorized, "AuthenticationFailed", []string{"certificate backend diagnostic"}},
	}
	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			st, raw, hdr := serverMQTTRequest(t, http.MethodPost, ts.URL+"/", "", tc.payload)
			if st != tc.wantStatus {
				t.Fatalf("status=%d want=%d body=%s", st, tc.wantStatus, raw)
			}
			if hdr.Get("x-ms-request-id") == "" {
				t.Fatalf("missing x-ms-request-id: %v", hdr)
			}
			for _, secret := range append(tc.secrets, msiToken, spnToken, readerToken, storageToken, expiredToken, unknownToken, badPassword, "device-secret-password", "verifier diagnostic", "credential backend diagnostic") {
				if strings.Contains(string(raw), secret) {
					t.Fatalf("error leaked %q: %s", secret, raw)
				}
			}
			env := serverMQTTDecodeError(t, raw)
			if env.Error.Code != tc.wantCode || env.Error.RequestID == "" || env.Error.InnerError == nil {
				t.Fatalf("error=%+v body=%s", env, raw)
			}
		})
	}
	st, raw, _ = serverMQTTRequest(t, http.MethodGet, ts.URL+"/", "", nil)
	if st != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method=%d body=%s", st, raw)
	}

	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	auditJSON := string(mustJSON(events))
	for _, secret := range []string{msiToken, spnToken, readerToken, storageToken, expiredToken, unknownToken, badPassword, "device-secret-password", "verifier diagnostic", "credential backend diagnostic", "certificate backend diagnostic"} {
		if strings.Contains(auditJSON, secret) {
			t.Fatalf("audit leaked %q: %s", secret, auditJSON)
		}
	}
	authorizeAudits := 0
	for _, event := range events {
		if event.Action != "azure.messaging.authorize" {
			continue
		}
		authorizeAudits++
		for _, forbidden := range []string{"token", "password", "certificate"} {
			if _, ok := event.Details[forbidden]; ok {
				t.Fatalf("audit details contain %q: %+v", forbidden, event.Details)
			}
		}
	}
	if authorizeAudits == 0 {
		t.Fatal("missing azure.messaging.authorize audit events")
	}
}

func TestMessagingAuthorizeHandlerParityAcrossProtocols(t *testing.T) {
	e := newEnv(t)
	owner := serverMQTTIdentityFromToken(t, e, e.ownerToken)
	reader := serverMQTTIdentityFromToken(t, e, e.readerToken)
	e.srv.SetAzureMessagingAccessController(serverMQTTController(t, e, owner, reader, messagingendpoint.QuotaPolicy{}))
	const msiToken = "parity-msi-token-sensitive"
	now := time.Now().UTC()
	e.srv.SetAzureTokenVerifier(azurecompat.TokenVerifierFunc(func(_ context.Context, raw string) (azurecompat.TokenClaims, error) {
		if raw != msiToken {
			return azurecompat.TokenClaims{}, errors.New("verifier diagnostic")
		}
		return azurecompat.TokenClaims{
			Subject: "parity-sub", ObjectID: owner.UID, TenantID: e.ten.UID,
			Kind: azurecompat.TokenKindMSI, Audience: []string{azurecompat.AudienceServiceBus},
			ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
		}, nil
	}))
	ts := httptest.NewServer(e.srv.AzureMessagingAuthorizeHandler())
	t.Cleanup(ts.Close)

	for _, protocol := range messagingendpoint.SupportedProtocols() {
		t.Run(string(protocol), func(t *testing.T) {
			st, raw, _ := serverMQTTRequest(t, http.MethodPost, ts.URL+"/", "", map[string]any{
				"protocol": string(protocol), "namespace": "orders", "tls": true,
				"operation": "publish", "destinationKind": "topic", "destination": "orders/created",
				"token": msiToken,
			})
			if st != http.StatusOK {
				t.Fatalf("publish=%d body=%s", st, raw)
			}
			var response azureMessagingAuthorizeResponse
			if err := json.Unmarshal(raw, &response); err != nil {
				t.Fatal(err)
			}
			if response.Protocol != protocol || !response.Allowed || !response.Authenticated {
				t.Fatalf("response=%+v", response)
			}
			st, raw, _ = serverMQTTRequest(t, http.MethodPost, ts.URL+"/", "", map[string]any{
				"protocol": string(protocol), "namespace": "orders", "tls": true,
				"operation": "receive", "destinationKind": "queue", "destination": "orders/jobs",
				"token": msiToken,
			})
			if st != http.StatusOK {
				t.Fatalf("receive=%d body=%s", st, raw)
			}
			st, raw, _ = serverMQTTRequest(t, http.MethodPost, ts.URL+"/", "", map[string]any{
				"protocol": string(protocol), "namespace": "orders", "tls": true,
				"operation": "publish", "destinationKind": "topic", "destination": "billing/private",
				"token": msiToken,
			})
			if st != http.StatusForbidden {
				t.Fatalf("acl deny=%d body=%s", st, raw)
			}
		})
	}

	// MQTT 5 requires TLS; other legs remain usable over cleartext only when requested.
	st, raw, _ := serverMQTTRequest(t, http.MethodPost, ts.URL+"/", "", map[string]any{
		"protocol": "mqtt5", "namespace": "orders", "tls": false,
		"operation": "publish", "destinationKind": "topic", "destination": "orders/created", "token": msiToken,
	})
	if st != http.StatusBadRequest {
		t.Fatalf("mqtt cleartext=%d body=%s", st, raw)
	}
	for _, protocol := range []string{"amqp", "jms", "http-management"} {
		st, raw, _ := serverMQTTRequest(t, http.MethodPost, ts.URL+"/", "", map[string]any{
			"protocol": protocol, "namespace": "orders", "tls": false,
			"operation": "publish", "destinationKind": "topic", "destination": "orders/created", "token": msiToken,
		})
		if st != http.StatusOK {
			t.Fatalf("%s cleartext=%d body=%s", protocol, st, raw)
		}
	}
	for _, payload := range []map[string]any{
		{"namespace": "orders", "tls": true, "operation": "connect", "token": msiToken},
		{"protocol": "kafka", "namespace": "orders", "tls": true, "operation": "connect", "token": msiToken},
	} {
		st, raw, _ := serverMQTTRequest(t, http.MethodPost, ts.URL+"/", "", payload)
		if st != http.StatusBadRequest {
			t.Fatalf("invalid protocol payload=%v status=%d body=%s", payload, st, raw)
		}
	}
}

func serverMQTTCreateMessagingResource(t *testing.T, e *testEnv, name, uid string, outputs map[string]any) domain.Resource {
	t.Helper()
	ctx := context.Background()
	projectUID, _ := domain.NewUID()
	projectName := "prod-" + name
	if err := e.st.CreateProject(ctx, domain.Project{UID: projectUID, TenantUID: e.ten.UID, Name: projectName}); err != nil {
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
		UID: uid, ID: domain.CanonicalResourceID(e.ten.Name, projectName, "default", "messaging", "broker", name),
		Name: name, Provider: "messaging", Type: "broker", APIVersion: "v1",
		Tenant: e.ten.Name, TenantUID: e.ten.UID,
		Subscription: project.Subscription, SubscriptionUID: project.SubscriptionUID,
		Project: project.Name, ProjectUID: project.UID,
		ResourceGroup: "default", GroupUID: groupUID,
		Location: "local", Plan: "small", Spec: json.RawMessage(`{"storageGb":10,"tls":true}`),
		Outputs: outputs,
	}
	if err := e.st.CreateResource(ctx, resource); err != nil {
		t.Fatal(err)
	}
	return resource
}

func TestMessagingEndpointsHandlerResourceRBACRoutesAndNoSecretLeak(t *testing.T) {
	e := newEnv(t)
	resource := serverMQTTCreateMessagingResource(t, e, "orders", "mqtt-endpoint-resource-1", map[string]any{
		"internalHost": "orders.prod.acme.home.lab",
		"internalPort": 1883,
		"host":         "127.0.0.1",
		"port":         32000,
		"consoleUrl":   "/console",
		"ports":        map[string]any{"amqp": 5671, "jms": 61617, "management": 8443},
	})
	ts := httptest.NewServer(e.srv.AzureMessagingEndpointsHandler())
	t.Cleanup(ts.Close)

	st, raw, hdr := serverMQTTRequest(t, http.MethodGet, ts.URL+"/?namespace=orders", e.ownerToken, nil)
	if st != http.StatusOK {
		t.Fatalf("endpoints owner=%d body=%s", st, raw)
	}
	if hdr.Get("x-ms-request-id") == "" {
		t.Fatalf("missing x-ms-request-id: %v", hdr)
	}
	var response azureMessagingEndpointsResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatal(err)
	}
	if response.Namespace != "orders" || response.ResourceUID != resource.UID || len(response.Endpoints) != 4 {
		t.Fatalf("response=%+v body=%s", response, raw)
	}
	byProtocol := messagingendpoint.EndpointsByProtocol(response.Endpoints)
	if ep := byProtocol[messagingendpoint.ProtocolMQTT5]; !ep.TLS || ep.Port != 1883 || ep.Host != "orders.prod.acme.home.lab" || !strings.HasPrefix(ep.URL, "mqtts://") {
		t.Fatalf("mqtt5 endpoint=%+v", ep)
	}
	if ep := byProtocol[messagingendpoint.ProtocolAMQP]; !ep.TLS || ep.Port != 5671 || ep.URL != "amqps://orders.prod.acme.home.lab:5671" {
		t.Fatalf("amqp endpoint=%+v", ep)
	}
	if response.Legacy["host"] != "127.0.0.1" || serverMQTTNumber(response.Legacy["port"]) != 32000 {
		t.Fatalf("legacy=%v", response.Legacy)
	}
	if strings.Join(response.Protocols, ",") != "amqp,jms,mqtt5,http-management" {
		t.Fatalf("protocols=%v", response.Protocols)
	}
	if strings.Contains(string(raw), "secret://") || strings.Contains(string(raw), "device-secret") || strings.Contains(string(raw), `"password":`) {
		t.Fatalf("endpoint response leaked secret material: %s", raw)
	}

	// Reader can read endpoints; unauthenticated and invalid calls are refused.
	st, _, _ = serverMQTTRequest(t, http.MethodGet, ts.URL+"/?namespace=orders", e.readerToken, nil)
	if st != http.StatusOK {
		t.Fatalf("endpoints reader=%d body=%s", st, raw)
	}
	st, _, _ = serverMQTTRequest(t, http.MethodGet, ts.URL+"/?namespace=orders", "", nil)
	if st != http.StatusUnauthorized {
		t.Fatalf("endpoints unauth=%d", st)
	}
	st, raw, _ = serverMQTTRequest(t, http.MethodGet, ts.URL+"/", e.ownerToken, nil)
	if st != http.StatusBadRequest {
		t.Fatalf("missing namespace=%d body=%s", st, raw)
	}
	st, raw, _ = serverMQTTRequest(t, http.MethodGet, ts.URL+"/?namespace=unknown", e.ownerToken, nil)
	if st != http.StatusNotFound {
		t.Fatalf("unknown namespace=%d body=%s", st, raw)
	}
	st, _, _ = serverMQTTRequest(t, http.MethodPost, ts.URL+"/?namespace=orders", e.ownerToken, map[string]any{})
	if st != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method=%d", st)
	}

	// Routes are ready to mount via RegisterAzureMQTTRoutes (idempotent).
	e.srv.SetAzureMessagingAccessController(serverMQTTController(t, e, serverMQTTIdentityFromToken(t, e, e.ownerToken), serverMQTTIdentityFromToken(t, e, e.readerToken), messagingendpoint.QuotaPolicy{}))
	e.srv.RegisterAzureMQTTRoutes()
	e.srv.RegisterAzureMQTTRoutes()
	st, body, _ := e.do(http.MethodGet, "/api/v1/azure/messaging/endpoints?namespace=orders", e.ownerToken, nil, nil)
	if st != http.StatusOK || len(body["endpoints"].([]any)) != 4 {
		t.Fatalf("registered endpoint route=%d body=%v", st, body)
	}

	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 500)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range events {
		if event.Action == "azure.messaging.endpoints.read" && event.Result == "Succeeded" {
			found = true
			if _, ok := event.Details["password"]; ok {
				t.Fatalf("audit details leaked password: %+v", event)
			}
		}
	}
	if !found {
		t.Fatal("missing azure.messaging.endpoints.read audit event")
	}
}

func serverMQTTNumber(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	default:
		return 0
	}
}
