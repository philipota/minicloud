package messagingendpoint

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestEndpointModelRegistryAndValidation(t *testing.T) {
	protocols := SupportedProtocols()
	want := []Protocol{ProtocolAMQP, ProtocolJMS, ProtocolMQTT5, ProtocolHTTPManagement}
	if len(protocols) != len(want) {
		t.Fatalf("protocols=%v want=%v", protocols, want)
	}
	for i := range want {
		if protocols[i] != want[i] {
			t.Fatalf("protocol order=%v want=%v", protocols, want)
		}
		spec, ok := LookupProtocol(protocols[i])
		if !ok || spec.DefaultPort == 0 || spec.DefaultTLSPort == 0 || len(spec.DefaultAuth) == 0 || len(spec.AllowedAuth) == 0 {
			t.Fatalf("incomplete spec for %s: %+v ok=%v", protocols[i], spec, ok)
		}
	}
	matrix := ProtocolMatrix()
	if len(matrix) != 4 {
		t.Fatalf("matrix=%v", matrix)
	}
	for _, raw := range []string{"amqp", "AMQP_1.0", "amqp10"} {
		if p, err := NormalizeProtocol(raw); err != nil || p != ProtocolAMQP {
			t.Fatalf("normalize %q = %q err=%v", raw, p, err)
		}
	}
	if _, err := NormalizeProtocol("kafka"); !errors.Is(err, ErrUnsupportedProtocol) {
		t.Fatalf("unsupported protocol err=%v", err)
	}

	valid := []Endpoint{
		{Protocol: ProtocolAMQP, Host: "broker.prod.acme.home.lab", TLS: true, Namespace: "orders"},
		{Protocol: ProtocolJMS, Host: "broker.prod.acme.home.lab", TLS: false, Auth: []AuthMethod{"account", "msi"}},
		{Protocol: ProtocolMQTT5, Host: "broker.prod.acme.home.lab", TLS: true},
		{Protocol: ProtocolHTTPManagement, Host: "broker.prod.acme.home.lab", TLS: true, Port: 8443},
	}
	for _, endpoint := range valid {
		normalized, err := NormalizeEndpoint(endpoint)
		if err != nil {
			t.Fatalf("normalize %+v: %v", endpoint, err)
		}
		if normalized.URL == "" || normalized.Port == 0 || len(normalized.Auth) == 0 {
			t.Fatalf("normalized incomplete: %+v", normalized)
		}
		if err := ValidateEndpoint(normalized); err != nil {
			t.Fatalf("validate %+v: %v", normalized, err)
		}
		raw, _ := json.Marshal(normalized)
		for _, key := range []string{`"protocol"`, `"host"`, `"port"`, `"tls"`, `"url"`, `"auth"`} {
			if !strings.Contains(string(raw), key) {
				t.Fatalf("json missing %s: %s", key, raw)
			}
		}
	}

	// MQTT 5 mandates TLS; builder/validation must refuse a cleartext leg.
	if _, err := NormalizeEndpoint(Endpoint{Protocol: ProtocolMQTT5, Host: "broker.home.lab", TLS: false}); !errors.Is(err, ErrTLSRequired) {
		t.Fatalf("mqtt5 cleartext err=%v", err)
	}
	if err := ValidateEndpoint(Endpoint{Protocol: ProtocolMQTT5, Host: "broker.home.lab", TLS: true, Port: 1883, URL: "mqtt://broker.home.lab:1883"}); !errors.Is(err, ErrInvalidURL) {
		t.Fatalf("mqtt5 plain url err=%v", err)
	}
	if err := ValidateEndpoint(Endpoint{Protocol: ProtocolHTTPManagement, Host: "", TLS: true}); !errors.Is(err, ErrInvalidHost) {
		t.Fatalf("empty host err=%v", err)
	}
	if err := ValidateEndpoint(Endpoint{Protocol: ProtocolAMQP, Host: "broker home", TLS: true}); !errors.Is(err, ErrInvalidHost) {
		t.Fatalf("bad host err=%v", err)
	}
	if err := ValidateEndpoint(Endpoint{Protocol: ProtocolAMQP, Host: "broker.home.lab", TLS: true, Port: 70000}); !errors.Is(err, ErrInvalidPort) {
		t.Fatalf("bad port err=%v", err)
	}
	if err := ValidateEndpoint(Endpoint{Protocol: ProtocolAMQP, Host: "broker.home.lab", TLS: true, Auth: []AuthMethod{"none"}}); !errors.Is(err, ErrInvalidAuthMethod) {
		t.Fatalf("bad auth err=%v", err)
	}
	if err := ValidateEndpoint(Endpoint{Protocol: ProtocolHTTPManagement, Host: "broker.home.lab", TLS: true, Auth: []AuthMethod{AuthMethodClientCertificate}}); !errors.Is(err, ErrInvalidAuthMethod) {
		t.Fatalf("management client-certificate should be rejected: %v", err)
	}
	if err := ValidateEndpoint(Endpoint{Protocol: ProtocolAMQP, Host: "broker.home.lab", TLS: true, Namespace: "bad namespace"}); !errors.Is(err, ErrInvalidNamespace) {
		t.Fatalf("bad namespace err=%v", err)
	}
	if err := ValidateEndpoint(Endpoint{
		Protocol: ProtocolAMQP, Host: "broker.home.lab", Port: 5671, TLS: true,
		URL: "amqps://user:top-secret@broker.home.lab:5671",
	}); !errors.Is(err, ErrInvalidURL) {
		t.Fatalf("userinfo url err=%v", err)
	}
	if err := ValidateEndpoint(Endpoint{
		Protocol: ProtocolAMQP, Host: "broker.home.lab", Port: 5671, TLS: true,
		URL: "amqps://other.home.lab:5671",
	}); !errors.Is(err, ErrInvalidURL) {
		t.Fatalf("host mismatch url err=%v", err)
	}
	if !ProtocolSupportsAuth(ProtocolMQTT5, AuthMethodToken) || !ProtocolSupportsAuth(ProtocolMQTT5, AuthMethodClientCertificate) {
		t.Fatal("MQTT 5 must accept account/client and MSI/SPN/JWT authentication")
	}
	if ProtocolSupportsAuth(ProtocolHTTPManagement, AuthMethodClientCertificate) {
		t.Fatal("management HTTP must not advertise client-certificate auth")
	}
}

func TestMessagingEndpointValidationErrorsDoNotEchoSecrets(t *testing.T) {
	secret := "super-secret-password-value"
	endpoint := Endpoint{
		Protocol: ProtocolAMQP,
		Host:     "broker.home.lab",
		Port:     5671,
		TLS:      true,
		URL:      "amqps://" + secret + "@broker.home.lab:5671",
	}
	err := ValidateEndpoint(endpoint)
	if !errors.Is(err, ErrInvalidURL) {
		t.Fatalf("err=%v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("validation error leaked secret: %v", err)
	}
	if _, err := BuildEndpointURL(ProtocolMQTT5, "broker home "+secret, 8883, true, ""); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("build URL err=%v", err)
	}
}
