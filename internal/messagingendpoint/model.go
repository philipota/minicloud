// Package messagingendpoint models the homogeneous, multi-protocol endpoints
// of a single MiniCloud messaging/broker (ActiveMQ Artemis) resource and the
// access policy shared by its AMQP 1.0, JMS, MQTT 5 and HTTP management legs.
//
// Limits are deliberate: activeMQ Artemis remains the only broker and wire
// engine. This package does not implement an MQTT 5, AMQP 1.0 or JMS wire
// state machine and does not duplicate Artemis acceptors. It provides the
// typed endpoint model, deterministic port/TLS/URL/auth projection, additive
// resource outputs and a reusable access controller (tenant, RBAC, ACL,
// per-identity/per-protocol quotas, sanitized audit) so every protocol leg is
// governed by the same rules. Native clients still talk to Artemis; adapters
// (for example an MQTT HTTP bridge) validate authentication and ACLs before
// handing traffic to the broker.
package messagingendpoint

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Protocol identifies one client-facing leg exposed by the shared broker.
type Protocol string

const (
	ProtocolAMQP           Protocol = "amqp"
	ProtocolJMS            Protocol = "jms"
	ProtocolMQTT5          Protocol = "mqtt5"
	ProtocolHTTPManagement Protocol = "http-management"
)

// AuthMethod identifies an authentication mechanism accepted by a protocol
// leg. Passwords cover managed accounts/clients, client-certificate covers
// mTLS and token covers MSI/SPN JWTs validated consistently across legs.
type AuthMethod string

const (
	AuthMethodPassword          AuthMethod = "password"
	AuthMethodClientCertificate AuthMethod = "client-certificate"
	AuthMethodToken             AuthMethod = "token"
)

// DestinationKind identifies a broker entity addressed by an operation.
type DestinationKind string

const (
	DestinationQueue   DestinationKind = "queue"
	DestinationTopic   DestinationKind = "topic"
	DestinationAddress DestinationKind = "address"
)

// Endpoint is the protocol-agnostic view of one leg of the shared broker.
type Endpoint struct {
	Protocol  Protocol     `json:"protocol"`
	Host      string       `json:"host"`
	Port      int          `json:"port"`
	TLS       bool         `json:"tls"`
	URL       string       `json:"url"`
	Auth      []AuthMethod `json:"auth"`
	Namespace string       `json:"namespace,omitempty"`
}

// ProtocolSpec describes the static contract of one protocol leg.
type ProtocolSpec struct {
	Protocol            Protocol          `json:"protocol"`
	Label               string            `json:"label"`
	DefaultPort         int               `json:"defaultPort"`
	DefaultTLSPort      int               `json:"defaultTlsPort"`
	MandatoryTLS        bool              `json:"mandatoryTls"`
	PlainScheme         string            `json:"plainScheme"`
	TLSScheme           string            `json:"tlsScheme"`
	DefaultPath         string            `json:"defaultPath,omitempty"`
	DefaultAuth         []AuthMethod      `json:"defaultAuth"`
	AllowedAuth         []AuthMethod      `json:"allowedAuth"`
	AllowedDestinations []DestinationKind `json:"allowedDestinations"`
}

var (
	// ErrUnsupportedProtocol is returned for an unknown protocol name.
	ErrUnsupportedProtocol = errors.New("messagingendpoint: unsupported protocol")
	// ErrInvalidEndpoint is returned for an invalid endpoint model.
	ErrInvalidEndpoint = errors.New("messagingendpoint: invalid endpoint")
	// ErrInvalidHost is returned when an endpoint host is empty or malformed.
	ErrInvalidHost = errors.New("messagingendpoint: invalid host")
	// ErrInvalidPort is returned when an endpoint port is outside 1-65535.
	ErrInvalidPort = errors.New("messagingendpoint: invalid port")
	// ErrTLSRequired is returned when a protocol mandates TLS and it is absent.
	ErrTLSRequired = errors.New("messagingendpoint: TLS is required for this protocol")
	// ErrInvalidAuthMethod is returned for an unknown or disallowed auth method.
	ErrInvalidAuthMethod = errors.New("messagingendpoint: invalid authentication method")
	// ErrInvalidURL is returned when an endpoint URL is malformed or does not
	// match the protocol/host/port/TLS tuple.
	ErrInvalidURL = errors.New("messagingendpoint: invalid endpoint URL")
	// ErrInvalidNamespace is returned for a malformed broker namespace.
	ErrInvalidNamespace = errors.New("messagingendpoint: invalid namespace")
)

var namespaceRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

var protocolOrder = []Protocol{
	ProtocolAMQP,
	ProtocolJMS,
	ProtocolMQTT5,
	ProtocolHTTPManagement,
}

var protocolSpecs = map[Protocol]ProtocolSpec{
	ProtocolAMQP: {
		Protocol:       ProtocolAMQP,
		Label:          "AMQP 1.0",
		DefaultPort:    5672,
		DefaultTLSPort: 5671,
		PlainScheme:    "amqp",
		TLSScheme:      "amqps",
		DefaultAuth:    []AuthMethod{AuthMethodPassword, AuthMethodClientCertificate, AuthMethodToken},
		AllowedAuth:    []AuthMethod{AuthMethodPassword, AuthMethodClientCertificate, AuthMethodToken},
		AllowedDestinations: []DestinationKind{
			DestinationQueue, DestinationTopic, DestinationAddress,
		},
	},
	ProtocolJMS: {
		Protocol:       ProtocolJMS,
		Label:          "JMS (Artemis Core)",
		DefaultPort:    61616,
		DefaultTLSPort: 61617,
		PlainScheme:    "tcp",
		TLSScheme:      "ssl",
		DefaultAuth:    []AuthMethod{AuthMethodPassword, AuthMethodClientCertificate, AuthMethodToken},
		AllowedAuth:    []AuthMethod{AuthMethodPassword, AuthMethodClientCertificate, AuthMethodToken},
		AllowedDestinations: []DestinationKind{
			DestinationQueue, DestinationTopic, DestinationAddress,
		},
	},
	ProtocolMQTT5: {
		Protocol:       ProtocolMQTT5,
		Label:          "MQTT 5",
		DefaultPort:    1883,
		DefaultTLSPort: 8883,
		MandatoryTLS:   true,
		PlainScheme:    "mqtt",
		TLSScheme:      "mqtts",
		DefaultAuth:    []AuthMethod{AuthMethodPassword, AuthMethodClientCertificate, AuthMethodToken},
		AllowedAuth:    []AuthMethod{AuthMethodPassword, AuthMethodClientCertificate, AuthMethodToken},
		AllowedDestinations: []DestinationKind{
			DestinationTopic, DestinationQueue,
		},
	},
	ProtocolHTTPManagement: {
		Protocol:       ProtocolHTTPManagement,
		Label:          "HTTP management",
		DefaultPort:    8161,
		DefaultTLSPort: 8443,
		PlainScheme:    "http",
		TLSScheme:      "https",
		DefaultPath:    "/console",
		DefaultAuth:    []AuthMethod{AuthMethodPassword, AuthMethodToken},
		AllowedAuth:    []AuthMethod{AuthMethodPassword, AuthMethodToken},
		AllowedDestinations: []DestinationKind{
			DestinationQueue, DestinationTopic, DestinationAddress,
		},
	},
}

func cloneAuthMethods(in []AuthMethod) []AuthMethod {
	if len(in) == 0 {
		return nil
	}
	return append([]AuthMethod(nil), in...)
}

func cloneDestinationKinds(in []DestinationKind) []DestinationKind {
	if len(in) == 0 {
		return nil
	}
	return append([]DestinationKind(nil), in...)
}

func cloneProtocolSpec(spec ProtocolSpec) ProtocolSpec {
	spec.DefaultAuth = cloneAuthMethods(spec.DefaultAuth)
	spec.AllowedAuth = cloneAuthMethods(spec.AllowedAuth)
	spec.AllowedDestinations = cloneDestinationKinds(spec.AllowedDestinations)
	return spec
}

// NormalizeProtocol normalizes user input and protocol aliases to a canonical
// protocol name.
func NormalizeProtocol(raw string) (Protocol, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	norm = strings.ReplaceAll(norm, "_", "-")
	switch norm {
	case "amqp", "amqp1", "amqp-1", "amqp10", "amqp-1.0", "amqp1.0":
		return ProtocolAMQP, nil
	case "jms", "core", "artemis-core", "openwire":
		return ProtocolJMS, nil
	case "mqtt5", "mqtt-5", "mqttv5", "mqtt-v5", "mqtt":
		return ProtocolMQTT5, nil
	case "http-management", "management", "management-http", "http", "console", "http-mgmt":
		return ProtocolHTTPManagement, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrUnsupportedProtocol, raw)
	}
}

// ParseAuthMethod normalizes authentication method aliases.
func ParseAuthMethod(raw string) (AuthMethod, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	norm = strings.ReplaceAll(norm, "_", "-")
	switch norm {
	case "password", "account", "accounts", "client", "client-password", "user", "credentials":
		return AuthMethodPassword, nil
	case "client-certificate", "client-cert", "certificate", "cert", "certificate-auth", "mtls":
		return AuthMethodClientCertificate, nil
	case "token", "jwt", "bearer", "msi", "spn", "msi-spn", "msi/spn":
		return AuthMethodToken, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrInvalidAuthMethod, raw)
	}
}

// ParseDestinationKind normalizes a destination kind.
func ParseDestinationKind(raw string) (DestinationKind, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "queue", "file", "files":
		return DestinationQueue, nil
	case "topic", "topics":
		return DestinationTopic, nil
	case "address", "addresses":
		return DestinationAddress, nil
	case "":
		return DestinationTopic, nil
	default:
		return "", fmt.Errorf("%w: invalid destination kind", ErrInvalidEndpoint)
	}
}

// SupportedProtocols returns the canonical protocol order.
func SupportedProtocols() []Protocol {
	return append([]Protocol(nil), protocolOrder...)
}

// ProtocolMatrix returns a copy of every protocol specification in canonical
// order. It is the documentation/diagnostic matrix for the supported legs.
func ProtocolMatrix() []ProtocolSpec {
	out := make([]ProtocolSpec, 0, len(protocolOrder))
	for _, protocol := range protocolOrder {
		spec, _ := LookupProtocol(protocol)
		out = append(out, spec)
	}
	return out
}

// LookupProtocol returns the static specification for a protocol.
func LookupProtocol(protocol Protocol) (ProtocolSpec, bool) {
	norm, err := NormalizeProtocol(string(protocol))
	if err != nil {
		return ProtocolSpec{}, false
	}
	spec, ok := protocolSpecs[norm]
	if !ok {
		return ProtocolSpec{}, false
	}
	return cloneProtocolSpec(spec), true
}

// ProtocolSupportsAuth reports whether a protocol accepts an auth method.
func ProtocolSupportsAuth(protocol Protocol, method AuthMethod) bool {
	spec, ok := LookupProtocol(protocol)
	if !ok {
		return false
	}
	norm, err := ParseAuthMethod(string(method))
	if err != nil {
		return false
	}
	return authAllowed(spec.AllowedAuth, norm)
}

func authAllowed(allowed []AuthMethod, method AuthMethod) bool {
	for _, candidate := range allowed {
		if candidate == method {
			return true
		}
	}
	return false
}

func normalizeAuthList(protocol Protocol, raw []AuthMethod) ([]AuthMethod, error) {
	spec, ok := LookupProtocol(protocol)
	if !ok {
		return nil, ErrUnsupportedProtocol
	}
	if len(raw) == 0 {
		return cloneAuthMethods(spec.DefaultAuth), nil
	}
	out := make([]AuthMethod, 0, len(raw))
	seen := map[AuthMethod]bool{}
	for _, item := range raw {
		method, err := ParseAuthMethod(string(item))
		if err != nil {
			return nil, err
		}
		if !authAllowed(spec.AllowedAuth, method) {
			return nil, fmt.Errorf("%w: %s does not support %s", ErrInvalidAuthMethod, spec.Protocol, method)
		}
		if seen[method] {
			continue
		}
		seen[method] = true
		out = append(out, method)
	}
	if len(out) == 0 {
		return nil, ErrInvalidAuthMethod
	}
	return out, nil
}

func validateHost(host string) error {
	if host == "" || len(host) > 253 || strings.ContainsAny(host, " \t\r\n/\\@?#%") {
		return ErrInvalidHost
	}
	if strings.Contains(host, "://") {
		return ErrInvalidHost
	}
	if ip := net.ParseIP(host); ip != nil {
		return nil
	}
	trimmed := strings.TrimSuffix(host, ".")
	if trimmed == "" {
		return ErrInvalidHost
	}
	labels := strings.Split(trimmed, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return ErrInvalidHost
		}
		for _, r := range label {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
				continue
			}
			return ErrInvalidHost
		}
	}
	return nil
}

func validateNamespace(namespace string) error {
	if namespace == "" {
		return nil
	}
	if !namespaceRE.MatchString(namespace) {
		return ErrInvalidNamespace
	}
	return nil
}

func validatePort(port int) error {
	if port < 1 || port > 65535 {
		return ErrInvalidPort
	}
	return nil
}

func normalizeURLPath(protocol Protocol, path string) (string, error) {
	spec, ok := LookupProtocol(protocol)
	if !ok {
		return "", ErrUnsupportedProtocol
	}
	path = strings.TrimSpace(path)
	if path == "" {
		path = spec.DefaultPath
	}
	if path == "" {
		return "", nil
	}
	if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#\r\n") {
		return "", ErrInvalidURL
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == ".." || segment == "." {
			return "", ErrInvalidURL
		}
	}
	return path, nil
}

// BuildEndpointURL builds the canonical URL for an endpoint tuple.
func BuildEndpointURL(protocol Protocol, host string, port int, tls bool, path string) (string, error) {
	spec, ok := LookupProtocol(protocol)
	if !ok {
		return "", ErrUnsupportedProtocol
	}
	if err := validateHost(host); err != nil {
		return "", err
	}
	if err := validatePort(port); err != nil {
		return "", err
	}
	scheme := spec.PlainScheme
	if tls {
		scheme = spec.TLSScheme
	}
	if scheme == "" {
		return "", ErrUnsupportedProtocol
	}
	cleanPath, err := normalizeURLPath(protocol, path)
	if err != nil {
		return "", err
	}
	return scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port)) + cleanPath, nil
}

func validateEndpointURL(ep Endpoint, spec ProtocolSpec) error {
	if ep.URL == "" {
		return ErrInvalidURL
	}
	parsed, err := url.Parse(ep.URL)
	if err != nil || parsed.Opaque != "" || parsed.Host == "" {
		return ErrInvalidURL
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return ErrInvalidURL
	}
	wantScheme := spec.PlainScheme
	if ep.TLS {
		wantScheme = spec.TLSScheme
	}
	if !strings.EqualFold(parsed.Scheme, wantScheme) {
		return ErrInvalidURL
	}
	if !strings.EqualFold(strings.TrimSuffix(parsed.Hostname(), "."), strings.TrimSuffix(ep.Host, ".")) {
		return ErrInvalidURL
	}
	port := parsed.Port()
	if port == "" {
		return ErrInvalidURL
	}
	parsedPort, err := strconv.Atoi(port)
	if err != nil || parsedPort != ep.Port {
		return ErrInvalidURL
	}
	path := parsed.EscapedPath()
	if path != "" && path != "/" {
		if ep.Protocol != ProtocolHTTPManagement {
			return ErrInvalidURL
		}
		if _, err := normalizeURLPath(ep.Protocol, path); err != nil {
			return ErrInvalidURL
		}
	}
	return nil
}

// NormalizeEndpoint normalizes aliases and fills deterministic defaults for
// an endpoint (default port, default auth methods, canonical URL).
func NormalizeEndpoint(ep Endpoint) (Endpoint, error) {
	protocol, err := NormalizeProtocol(string(ep.Protocol))
	if err != nil {
		return Endpoint{}, err
	}
	spec, _ := LookupProtocol(protocol)
	ep.Protocol = protocol
	ep.Host = strings.TrimSpace(ep.Host)
	ep.Namespace = strings.TrimSpace(ep.Namespace)
	if err := validateHost(ep.Host); err != nil {
		return Endpoint{}, err
	}
	if err := validateNamespace(ep.Namespace); err != nil {
		return Endpoint{}, err
	}
	if spec.MandatoryTLS && !ep.TLS {
		return Endpoint{}, ErrTLSRequired
	}
	if ep.Port == 0 {
		if ep.TLS {
			ep.Port = spec.DefaultTLSPort
		} else {
			ep.Port = spec.DefaultPort
		}
	}
	if err := validatePort(ep.Port); err != nil {
		return Endpoint{}, err
	}
	auth, err := normalizeAuthList(protocol, ep.Auth)
	if err != nil {
		return Endpoint{}, err
	}
	ep.Auth = auth
	if ep.URL == "" {
		built, err := BuildEndpointURL(protocol, ep.Host, ep.Port, ep.TLS, "")
		if err != nil {
			return Endpoint{}, err
		}
		ep.URL = built
	}
	if err := validateEndpointURL(ep, spec); err != nil {
		return Endpoint{}, err
	}
	return ep, nil
}

// ValidateEndpoint normalizes and validates an endpoint, returning a sentinel
// error without echoing any URL credentials or secret material.
func ValidateEndpoint(ep Endpoint) error {
	_, err := NormalizeEndpoint(ep)
	return err
}
