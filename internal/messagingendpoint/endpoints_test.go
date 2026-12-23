package messagingendpoint

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

func TestMessagingEndpointsBuilderFromResourceAndAdditiveOutputs(t *testing.T) {
	resource := domain.Resource{
		UID: "broker-uid-1", Name: "orders", Provider: "messaging", Type: "broker",
		Spec: json.RawMessage(`{"storageGb":10,"tls":true}`),
		Outputs: map[string]any{
			"internalHost": "orders.prod.acme.home.lab",
			"internalPort": 1883,
			"host":         "127.0.0.1",
			"port":         32000,
			"consoleUrl":   "/console",
			"protocols":    "mqtt5,amqp,core",
			"ports": map[string]any{
				"amqp":       5671,
				"jms":        61617,
				"management": 8443,
			},
		},
	}
	endpoints, err := EndpointsFromResource(resource)
	if err != nil {
		t.Fatalf("endpoints: %v", err)
	}
	if len(endpoints) != 4 {
		t.Fatalf("endpoints=%+v", endpoints)
	}
	byProtocol := EndpointsByProtocol(endpoints)
	wantPorts := map[Protocol]int{
		ProtocolAMQP:           5671,
		ProtocolJMS:            61617,
		ProtocolMQTT5:          1883,
		ProtocolHTTPManagement: 8443,
	}
	wantURLs := map[Protocol]string{
		ProtocolAMQP:           "amqps://orders.prod.acme.home.lab:5671",
		ProtocolJMS:            "ssl://orders.prod.acme.home.lab:61617",
		ProtocolMQTT5:          "mqtts://orders.prod.acme.home.lab:1883",
		ProtocolHTTPManagement: "https://orders.prod.acme.home.lab:8443/console",
	}
	for _, protocol := range SupportedProtocols() {
		ep, ok := byProtocol[protocol]
		if !ok {
			t.Fatalf("missing endpoint %s", protocol)
		}
		if !ep.TLS || ep.Host != "orders.prod.acme.home.lab" || ep.Port != wantPorts[protocol] || ep.URL != wantURLs[protocol] || ep.Namespace != "orders" {
			t.Fatalf("endpoint %s = %+v", protocol, ep)
		}
		if err := ValidateEndpoint(ep); err != nil {
			t.Fatalf("validate endpoint %s: %v", protocol, err)
		}
	}
	if got := EndpointProtocols(endpoints); strings.Join(got, ",") != "amqp,jms,mqtt5,http-management" {
		t.Fatalf("protocols=%v", got)
	}

	base := map[string]any{
		"host": "127.0.0.1", "port": 32000, "internalHost": resource.Outputs["internalHost"],
		"internalPort": resource.Outputs["internalPort"], "protocols": "mqtt5,amqp,core",
	}
	merged := AdditiveEndpointOutputs(base, endpoints)
	if merged["host"] != "127.0.0.1" || merged["port"] != 32000 || merged["protocols"] != "mqtt5,amqp,core" {
		t.Fatalf("legacy outputs changed: %+v", merged)
	}
	if _, ok := base["endpoints"]; ok {
		t.Fatal("AdditiveEndpointOutputs mutated its base map")
	}
	if _, ok := merged["endpoints"].([]Endpoint); !ok {
		t.Fatalf("endpoints output=%T", merged["endpoints"])
	}
	if _, ok := merged["protocolEndpoints"].(map[Protocol]Endpoint); !ok {
		t.Fatalf("protocolEndpoints output=%T", merged["protocolEndpoints"])
	}
	urls, ok := merged["endpointUrls"].(map[string]string)
	if !ok || urls[string(ProtocolMQTT5)] != wantURLs[ProtocolMQTT5] {
		t.Fatalf("endpointUrls=%v", merged["endpointUrls"])
	}
	raw, _ := json.Marshal(merged)
	if strings.Contains(string(raw), "secret://") || strings.Contains(string(raw), "device-password") {
		t.Fatalf("endpoint outputs leaked secret material: %s", raw)
	}

	// Explicit TLS false keeps non-MQTT legs cleartext but MQTT 5 stays TLS-only.
	legacyResource := domain.Resource{
		UID: "legacy-uid", Name: "events", Provider: "messaging", Type: "eventbroker",
		Spec: json.RawMessage(`{"storageGb":10,"tls":false}`),
		Outputs: map[string]any{
			"internalHost": "events.prod.acme.home.lab",
			"internalPort": 5672,
			"host":         "127.0.0.1",
			"port":         32001,
		},
	}
	legacyEndpoints, err := EndpointsFromResource(legacyResource)
	if err != nil {
		t.Fatalf("legacy endpoints: %v", err)
	}
	legacyByProtocol := EndpointsByProtocol(legacyEndpoints)
	if ep := legacyByProtocol[ProtocolAMQP]; ep.TLS || ep.Port != 5672 || ep.URL != "amqp://events.prod.acme.home.lab:5672" {
		t.Fatalf("amqp legacy endpoint=%+v", ep)
	}
	if ep := legacyByProtocol[ProtocolMQTT5]; !ep.TLS || ep.Port != 8883 || !strings.HasPrefix(ep.URL, "mqtts://") {
		t.Fatalf("mqtt5 must stay TLS: %+v", ep)
	}
	if ep := legacyByProtocol[ProtocolJMS]; ep.TLS || ep.Port != 61616 {
		t.Fatalf("jms legacy endpoint=%+v", ep)
	}
	if ep := legacyByProtocol[ProtocolHTTPManagement]; ep.TLS || ep.Port != 8161 || !strings.HasSuffix(ep.URL, "/console") {
		t.Fatalf("management legacy endpoint=%+v", ep)
	}

	if _, err := EndpointsFromResource(domain.Resource{Name: "no-host", Provider: "messaging", Type: "broker"}); !errors.Is(err, ErrInvalidHost) {
		t.Fatalf("missing host err=%v", err)
	}
	if _, err := EndpointsFromResource(domain.Resource{Name: "db", Provider: "sql", Type: "postgresql", Outputs: map[string]any{"internalHost": "db.home.lab"}}); !errors.Is(err, ErrInvalidEndpoint) {
		t.Fatalf("non messaging resource err=%v", err)
	}
}

func TestMessagingEndpointAccessControlParityAcrossProtocols(t *testing.T) {
	ctx := context.Background()
	allowed := map[string]map[rbac.Action]bool{
		"app":     {rbac.ActionResourcesRead: true, rbac.ActionResourcesWrite: true, rbac.ActionResourcesAction: true},
		"reader":  {rbac.ActionResourcesRead: true},
		"device1": {rbac.ActionResourcesRead: true, rbac.ActionResourcesWrite: true},
	}
	authorizer := AuthorizerFunc(func(_ context.Context, identity Identity, action rbac.Action, _ rbac.Scope) bool {
		if identity.TenantID != "tenant-1" {
			return false
		}
		return allowed[identity.PrincipalID][action]
	})
	audits := []AuditRecord{}
	controller, err := NewAccessController(AccessControllerConfig{
		Authorizer: authorizer,
		Audit: func(record AuditRecord) {
			audits = append(audits, record)
		},
		Namespaces: []NamespacePolicy{{
			Name: "orders", TenantID: "tenant-1",
			ACLs: []ACLEntry{
				{PrincipalID: "app", TenantID: "tenant-1", Pattern: "orders/#", Permissions: []ACLPermission{ACLRead, ACLWrite}},
				{PrincipalID: "reader", TenantID: "tenant-1", Pattern: "orders/+", Permissions: []ACLPermission{ACLRead}},
				{Groups: []string{"devices"}, TenantID: "tenant-1", Pattern: "telemetry/+", Permissions: []ACLPermission{ACLRead}},
				{PrincipalID: "app", TenantID: "tenant-1", Protocol: ProtocolMQTT5, Pattern: "mqtt/only", DestinationKind: DestinationTopic, Permissions: []ACLPermission{ACLWrite}},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewAccessController(AccessControllerConfig{Namespaces: []NamespacePolicy{{Name: "x", TenantID: "t"}}}); !errors.Is(err, ErrAuthorizerMissing) {
		t.Fatalf("missing authorizer err=%v", err)
	}

	newRequest := func(protocol Protocol, operation Operation, kind DestinationKind, destination string) AccessRequest {
		return AccessRequest{
			Protocol:   protocol,
			Namespace:  "orders",
			Identity:   Identity{PrincipalID: "app", TenantID: "tenant-1", Kind: "service_principal"},
			AuthMethod: AuthMethodToken,
			Operation:  operation,
			Destination: Destination{
				Kind: kind, Name: destination,
			},
			TLS: true,
		}
	}

	// Same allow/deny outcomes for every protocol leg.
	for _, protocol := range SupportedProtocols() {
		if err := controller.Authorize(ctx, newRequest(protocol, OperationPublish, DestinationTopic, "orders/created")); err != nil {
			t.Fatalf("%s publish allowed: %v", protocol, err)
		}
		if err := controller.Authorize(ctx, newRequest(protocol, OperationReceive, DestinationQueue, "orders/created")); err != nil {
			t.Fatalf("%s receive allowed: %v", protocol, err)
		}
		if err := controller.Authorize(ctx, newRequest(protocol, OperationPublish, DestinationTopic, "billing/private")); !errors.Is(err, ErrACLDenied) {
			t.Fatalf("%s ACL denial err=%v", protocol, err)
		}
		// Reader has RBAC read but no write permission.
		readerReq := newRequest(protocol, OperationPublish, DestinationTopic, "orders/created")
		readerReq.Identity = Identity{PrincipalID: "reader", TenantID: "tenant-1", Kind: "user"}
		if err := controller.Authorize(ctx, readerReq); !errors.Is(err, ErrNotAuthorized) {
			t.Fatalf("%s reader write err=%v", protocol, err)
		}
		readerReq.Operation = OperationReceive
		if err := controller.Authorize(ctx, readerReq); err != nil {
			t.Fatalf("%s reader read: %v", protocol, err)
		}
		// Wrong tenant, malformed auth/operation and missing ACL fail identically.
		wrongTenant := newRequest(protocol, OperationPublish, DestinationTopic, "orders/created")
		wrongTenant.Identity.TenantID = "tenant-2"
		if err := controller.Authorize(ctx, wrongTenant); !errors.Is(err, ErrTenantMismatch) {
			t.Fatalf("%s wrong tenant err=%v", protocol, err)
		}
		badAuth := newRequest(protocol, OperationPublish, DestinationTopic, "orders/created")
		badAuth.AuthMethod = AuthMethod("none")
		if err := controller.Authorize(ctx, badAuth); !errors.Is(err, ErrInvalidAuthMethod) {
			t.Fatalf("%s bad auth err=%v", protocol, err)
		}
	}

	// MQTT 5 fails without TLS; other legs accept cleartext only when asked.
	mqttReq := newRequest(ProtocolMQTT5, OperationPublish, DestinationTopic, "orders/created")
	mqttReq.TLS = false
	if err := controller.Authorize(ctx, mqttReq); !errors.Is(err, ErrTLSRequired) {
		t.Fatalf("mqtt5 tls required err=%v", err)
	}
	amqpReq := newRequest(ProtocolAMQP, OperationPublish, DestinationTopic, "orders/created")
	amqpReq.TLS = false
	if err := controller.Authorize(ctx, amqpReq); err != nil {
		t.Fatalf("amqp cleartext unexpected: %v", err)
	}
	if err := controller.Authorize(ctx, newRequest(ProtocolHTTPManagement, OperationPublish, DestinationTopic, "orders/created")); err != nil {
		t.Fatalf("management publish: %v", err)
	}

	// Protocol-scoped ACL applies to one leg only.
	if err := controller.Authorize(ctx, newRequest(ProtocolMQTT5, OperationPublish, DestinationTopic, "mqtt/only")); err != nil {
		t.Fatalf("mqtt protocol ACL: %v", err)
	}
	if err := controller.Authorize(ctx, newRequest(ProtocolAMQP, OperationPublish, DestinationTopic, "mqtt/only")); !errors.Is(err, ErrACLDenied) {
		t.Fatalf("amqp protocol ACL leak err=%v", err)
	}

	// Group ACL with single-segment wildcard.
	deviceReq := newRequest(ProtocolMQTT5, OperationReceive, DestinationTopic, "telemetry/device-1")
	deviceReq.Identity = Identity{PrincipalID: "device1", TenantID: "tenant-1", Kind: "device", Groups: []string{"devices"}}
	deviceReq.AuthMethod = AuthMethodPassword
	if err := controller.Authorize(ctx, deviceReq); err != nil {
		t.Fatalf("group ACL: %v", err)
	}
	deviceReq.Destination.Name = "telemetry/device-1/extra"
	if err := controller.Authorize(ctx, deviceReq); !errors.Is(err, ErrACLDenied) {
		t.Fatalf("group ACL single-segment err=%v", err)
	}
	if !MatchACLPattern("orders/#", "orders/a/b") || MatchACLPattern("telemetry/+", "telemetry/a/b") || !MatchACLPattern("*", "anything") {
		t.Fatal("ACL pattern matching mismatch")
	}

	// Invalid destination and missing namespace are refused.
	if err := controller.Authorize(ctx, newRequest(ProtocolAMQP, OperationPublish, DestinationTopic, "")); !errors.Is(err, ErrInvalidAccessRequest) {
		t.Fatalf("empty destination err=%v", err)
	}
	missingNamespace := newRequest(ProtocolAMQP, OperationPublish, DestinationTopic, "orders/created")
	missingNamespace.Namespace = "missing"
	if err := controller.Authorize(ctx, missingNamespace); !errors.Is(err, ErrNamespaceNotFound) {
		t.Fatalf("missing namespace err=%v", err)
	}

	if len(audits) == 0 {
		t.Fatal("expected sanitized audit records")
	}
	denied := 0
	for _, record := range audits {
		if record.Result == "Denied" {
			denied++
		}
		lower := strings.ToLower(record.String())
		for _, forbidden := range []string{"password", "token", "secret", "client-certificate"} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("audit leaked %q: %s", forbidden, record.String())
			}
		}
		if strings.Contains(record.String(), "billing/private") && record.Result == "Succeeded" {
			t.Fatalf("denied destination recorded as success: %+v", record)
		}
	}
	if denied == 0 {
		t.Fatal("expected denied audit records")
	}
}

func TestMessagingEndpointQuotasPerIdentityAndProtocol(t *testing.T) {
	ctx := context.Background()
	authorizer := AuthorizerFunc(func(_ context.Context, identity Identity, action rbac.Action, _ rbac.Scope) bool {
		return action == rbac.ActionResourcesRead
	})
	identity := Identity{PrincipalID: "app", TenantID: "tenant-1"}
	connect := func(principal string, protocol Protocol) AccessRequest {
		return AccessRequest{
			Protocol: protocol, Namespace: "orders", Identity: Identity{PrincipalID: principal, TenantID: "tenant-1"},
			AuthMethod: AuthMethodToken, Operation: OperationConnect, TLS: true,
		}
	}

	identityQuota, err := NewAccessController(AccessControllerConfig{
		Authorizer: authorizer,
		Namespaces: []NamespacePolicy{{
			Name: "orders", TenantID: "tenant-1",
			Quotas: QuotaPolicy{MaxConnectionsPerIdentity: 1},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = identity
	first, err := identityQuota.Connect(ctx, connect("app", ProtocolAMQP))
	if err != nil {
		t.Fatalf("first connect: %v", err)
	}
	if _, err := identityQuota.Connect(ctx, connect("app", ProtocolJMS)); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("identity quota err=%v", err)
	}
	if got := identityQuota.ActiveConnections("orders"); got != 1 {
		t.Fatalf("active=%d", got)
	}
	first.Release()
	first.Release() // idempotent
	if got := identityQuota.ActiveConnections("orders"); got != 0 {
		t.Fatalf("active after release=%d", got)
	}
	second, err := identityQuota.Connect(ctx, connect("app", ProtocolJMS))
	if err != nil {
		t.Fatalf("connect after release: %v", err)
	}
	second.Release()

	protocolQuota, err := NewAccessController(AccessControllerConfig{
		Authorizer: authorizer,
		Namespaces: []NamespacePolicy{{
			Name: "orders", TenantID: "tenant-1",
			Quotas: QuotaPolicy{MaxConnectionsPerProtocol: 1},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	amqpLease, err := protocolQuota.Connect(ctx, connect("app", ProtocolAMQP))
	if err != nil {
		t.Fatalf("app amqp connect: %v", err)
	}
	if _, err := protocolQuota.Connect(ctx, connect("reader", ProtocolAMQP)); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("protocol quota err=%v", err)
	}
	jmsLease, err := protocolQuota.Connect(ctx, connect("reader", ProtocolJMS))
	if err != nil {
		t.Fatalf("other protocol should be allowed: %v", err)
	}
	amqpLease.Release()
	jmsLease.Release()
	if got := protocolQuota.ActiveConnections("orders"); got != 0 {
		t.Fatalf("active after releases=%d", got)
	}

	identityProtocolQuota, err := NewAccessController(AccessControllerConfig{
		Authorizer: authorizer,
		Namespaces: []NamespacePolicy{{
			Name: "orders", TenantID: "tenant-1",
			Quotas: QuotaPolicy{MaxConnectionsPerIdentityProtocol: 1},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := identityProtocolQuota.Connect(ctx, connect("app", ProtocolMQTT5))
	if err != nil {
		t.Fatalf("mqtt connect: %v", err)
	}
	if _, err := identityProtocolQuota.Connect(ctx, connect("app", ProtocolMQTT5)); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("identity protocol quota err=%v", err)
	}
	lease.Release()
}
