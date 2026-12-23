package providers

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/messagingendpoint"
)

func TestMessagingEndpointOutputsFromResourcePreserveLegacyHostPort(t *testing.T) {
	resource := domain.Resource{
		UID: "messaging-uid-1", Name: "orders", Provider: "messaging", Type: "broker",
		Spec:       json.RawMessage(`{"storageGb":10,"tls":true,"clients":[{"name":"device","passwordSecret":"device-password"}]}`),
		SecretRefs: map[string]string{"client-device": "secret://messaging-uid-1/client-device"},
		Outputs:    map[string]any{"host": "127.0.0.1", "port": 32000, "internalHost": "old.prod.acme.home.lab", "internalPort": 1883},
	}
	outputs := map[string]any{
		"host":         "127.0.0.1",
		"port":         32000,
		"internalHost": "orders.prod.acme.home.lab",
		"internalPort": 1883,
		"internalUrl":  "https://orders.prod.acme.home.lab:1883",
		"engine":       "activemq-artemis",
		"protocols":    "mqtt5,amqp,core",
		"consoleUrl":   "/console",
	}
	merged, err := MessagingEndpointOutputs(resource, outputs)
	if err != nil {
		t.Fatalf("endpoint outputs: %v", err)
	}
	for key, want := range map[string]any{
		"host": "127.0.0.1", "port": 32000,
		"internalHost": "orders.prod.acme.home.lab", "internalPort": 1883,
		"internalUrl": "https://orders.prod.acme.home.lab:1883",
		"engine":      "activemq-artemis", "protocols": "mqtt5,amqp,core",
	} {
		if merged[key] != want {
			t.Fatalf("legacy output %q=%v want %v", key, merged[key], want)
		}
	}
	endpoints, ok := merged["endpoints"].([]messagingendpoint.Endpoint)
	if !ok || len(endpoints) != 4 {
		t.Fatalf("endpoints=%T %+v", merged["endpoints"], merged["endpoints"])
	}
	byProtocol := messagingendpoint.EndpointsByProtocol(endpoints)
	for _, protocol := range messagingendpoint.SupportedProtocols() {
		ep, ok := byProtocol[protocol]
		if !ok {
			t.Fatalf("missing %s endpoint", protocol)
		}
		if ep.Host != "orders.prod.acme.home.lab" || ep.Namespace != "orders" {
			t.Fatalf("endpoint %s=%+v", protocol, ep)
		}
	}
	if ep := byProtocol[messagingendpoint.ProtocolMQTT5]; !ep.TLS || ep.Port != 1883 || !strings.HasPrefix(ep.URL, "mqtts://") {
		t.Fatalf("mqtt5 endpoint=%+v", ep)
	}
	if ep := byProtocol[messagingendpoint.ProtocolAMQP]; !ep.TLS || ep.Port != 5671 || ep.URL != "amqps://orders.prod.acme.home.lab:5671" {
		t.Fatalf("amqp endpoint=%+v", ep)
	}
	if ep := byProtocol[messagingendpoint.ProtocolHTTPManagement]; !ep.TLS || ep.Port != 8443 || !strings.HasSuffix(ep.URL, "/console") {
		t.Fatalf("management endpoint=%+v", ep)
	}
	if got := merged["endpointProtocols"].([]string); strings.Join(got, ",") != "amqp,jms,mqtt5,http-management" {
		t.Fatalf("endpointProtocols=%v", got)
	}
	protocolEndpoints, ok := merged["protocolEndpoints"].(map[messagingendpoint.Protocol]messagingendpoint.Endpoint)
	if !ok || protocolEndpoints[messagingendpoint.ProtocolJMS].URL == "" {
		t.Fatalf("protocolEndpoints=%v", merged["protocolEndpoints"])
	}
	urls, ok := merged["endpointUrls"].(map[string]string)
	if !ok || urls[string(messagingendpoint.ProtocolMQTT5)] == "" {
		t.Fatalf("endpointUrls=%v", merged["endpointUrls"])
	}
	raw, _ := json.Marshal(merged)
	// Provider outputs for endpoints never include the secretRefs value.
	if strings.Contains(string(raw), "secret://") || strings.Contains(string(raw), "device-password") {
		t.Fatalf("endpoint outputs leaked secret material: %s", raw)
	}

	// Missing legacy fields are carried over from r.Outputs when base only has
	// new protocol outputs.
	mergedFromResourceLegacy, err := MessagingEndpointOutputs(resource, map[string]any{"internalHost": "orders.prod.acme.home.lab"})
	if err != nil {
		t.Fatal(err)
	}
	if mergedFromResourceLegacy["host"] != "127.0.0.1" || mergedFromResourceLegacy["port"] != 32000 {
		t.Fatalf("legacy fallback missing: %+v", mergedFromResourceLegacy)
	}

	// Provider method and invalid resource error paths.
	prov := &messagingProvider{}
	eps, err := prov.Endpoints(resource)
	if err != nil || len(eps) != 4 {
		t.Fatalf("provider endpoints=%v err=%v", eps, err)
	}
	if _, err := MessagingEndpointOutputs(domain.Resource{Name: "no-host", Provider: "messaging", Type: "broker"}, nil); err == nil {
		t.Fatal("expected missing host error")
	}
}
