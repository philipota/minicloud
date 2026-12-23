package messagingendpoint

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/rbac"
)

// BrokerConfig is the normalized input used to project every protocol leg of
// a single messaging/broker resource. TLS defaults to true for internal
// endpoints when built from a resource; MQTT 5 is always TLS.
type BrokerConfig struct {
	Namespace      string
	Host           string
	TLS            bool
	Ports          map[Protocol]int
	Auth           map[Protocol][]AuthMethod
	ManagementPath string
}

// BuildBrokerEndpoints builds the four protocol endpoints in canonical order
// (amqp, jms, mqtt5, http-management) from an explicit broker configuration.
func BuildBrokerEndpoints(cfg BrokerConfig) ([]Endpoint, error) {
	host := strings.TrimSpace(cfg.Host)
	if err := validateHost(host); err != nil {
		return nil, err
	}
	namespace := strings.TrimSpace(cfg.Namespace)
	if err := validateNamespace(namespace); err != nil {
		return nil, err
	}
	endpoints := make([]Endpoint, 0, len(protocolOrder))
	for _, protocol := range protocolOrder {
		spec, _ := LookupProtocol(protocol)
		tls := cfg.TLS
		if spec.MandatoryTLS {
			tls = true
		}
		port := cfg.Ports[protocol]
		if port == 0 {
			if tls {
				port = spec.DefaultTLSPort
			} else {
				port = spec.DefaultPort
			}
		}
		path := ""
		if protocol == ProtocolHTTPManagement {
			path = cfg.ManagementPath
		}
		endpointURL, err := BuildEndpointURL(protocol, host, port, tls, path)
		if err != nil {
			return nil, err
		}
		auth := cfg.Auth[protocol]
		if len(auth) == 0 {
			auth = spec.DefaultAuth
		}
		endpoint, err := NormalizeEndpoint(Endpoint{
			Protocol:  protocol,
			Host:      host,
			Port:      port,
			TLS:       tls,
			URL:       endpointURL,
			Auth:      auth,
			Namespace: namespace,
		})
		if err != nil {
			return nil, err
		}
		endpoints = append(endpoints, endpoint)
	}
	return endpoints, nil
}

func parseTLSValue(value any) (known bool, enabled bool) {
	switch typed := value.(type) {
	case bool:
		return true, typed
	case string:
		norm := strings.ToLower(strings.TrimSpace(typed))
		if norm == "" {
			return false, false
		}
		switch norm {
		case "true", "1", "yes", "on", "enabled", "tls", "mtls", "sidecar", "strict":
			return true, true
		case "false", "0", "no", "off", "disabled", "none", "plain", "none-required":
			return true, false
		}
	case float64:
		return true, typed != 0
	case int:
		return true, typed != 0
	case json.Number:
		n, err := typed.Int64()
		if err == nil {
			return true, n != 0
		}
	}
	return false, false
}

func resourceTLSEnabled(r domain.Resource) bool {
	if outputs := r.Outputs; outputs != nil {
		for _, key := range []string{"tls", "tlsEnabled", "tlsMode"} {
			if known, enabled := parseTLSValue(outputs[key]); known {
				return enabled
			}
		}
	}
	if len(r.Spec) > 0 {
		var spec struct {
			TLS any `json:"tls"`
		}
		if json.Unmarshal(r.Spec, &spec) == nil {
			if known, enabled := parseTLSValue(spec.TLS); known {
				return enabled
			}
			if spec.TLS != nil {
				if known, enabled := parseTLSValue(fmt.Sprint(spec.TLS)); known {
					return enabled
				}
			}
		}
	}
	// MiniCloud internal endpoints are TLS-first. A caller that explicitly
	// disables TLS still gets a TLS-only MQTT 5 leg because MQTT 5 mandates it.
	return true
}

func anyIntValue(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int32:
		return int(typed), true
	case int64:
		return int(typed), true
	case float64:
		if typed == float64(int(typed)) {
			return int(typed), true
		}
	case json.Number:
		if n, err := typed.Int64(); err == nil {
			return int(n), true
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(typed)); err == nil {
			return n, true
		}
	}
	return 0, false
}

func protocolAliases(protocol Protocol) []string {
	switch protocol {
	case ProtocolAMQP:
		return []string{"amqp", "amqp10", "amqp1", "amqp-1.0"}
	case ProtocolJMS:
		return []string{"jms", "core", "openwire"}
	case ProtocolMQTT5:
		return []string{"mqtt5", "mqtt", "mqtt-5"}
	case ProtocolHTTPManagement:
		return []string{"http-management", "management", "http", "console"}
	default:
		return nil
	}
}

func portFromMap(m map[string]any, protocol Protocol, tls bool) (int, bool) {
	aliases := protocolAliases(protocol)
	lookup := func(key string) (int, bool) {
		value, ok := m[key]
		if !ok {
			return 0, false
		}
		if nested, ok := value.(map[string]any); ok {
			if nestedTLS, ok := nested["tls"].(bool); ok && nestedTLS != tls {
				return 0, false
			}
			if n, ok := anyIntValue(nested["port"]); ok {
				return n, true
			}
			return 0, false
		}
		return anyIntValue(value)
	}
	if tls {
		for _, alias := range aliases {
			for _, suffix := range []string{"Tls", "TLS", "TlsPort", "TLSPort", "Secure", "SecurePort"} {
				if n, ok := lookup(alias + suffix); ok && n > 0 {
					return n, true
				}
			}
		}
	}
	for _, alias := range aliases {
		if n, ok := lookup(alias); ok && n > 0 {
			return n, true
		}
		if n, ok := lookup(alias + "Port"); ok && n > 0 {
			return n, true
		}
	}
	return 0, false
}

func portFromOutputs(outputs map[string]any, protocol Protocol, tls bool) (int, bool) {
	if outputs == nil {
		return 0, false
	}
	for _, key := range []string{"ports", "protocolPorts", "tcpPorts"} {
		if m, ok := outputs[key].(map[string]any); ok {
			if n, ok := portFromMap(m, protocol, tls); ok {
				return n, true
			}
		}
		if m, ok := outputs[key].(map[string]int); ok {
			generic := make(map[string]any, len(m))
			for k, v := range m {
				generic[k] = v
			}
			if n, ok := portFromMap(generic, protocol, tls); ok {
				return n, true
			}
		}
	}
	flat := map[Protocol][]string{
		ProtocolAMQP:           {"amqpPort", "amqpTLSPort", "amqpsPort"},
		ProtocolJMS:            {"jmsPort", "jmsTLSPort"},
		ProtocolMQTT5:          {"mqtt5Port", "mqttPort", "mqttTLSPort", "mqtt5TLSPort", "mqttsPort"},
		ProtocolHTTPManagement: {"managementPort", "managementTLSPort", "consolePort", "httpPort", "httpsPort"},
	}
	keys := flat[protocol]
	if tls {
		for i, key := range keys {
			if i == 0 && !strings.Contains(strings.ToLower(key), "tls") {
				continue
			}
			if n, ok := anyIntValue(outputs[key]); ok && n > 0 {
				return n, true
			}
		}
		// Flat keys are often generic; accept the first plain key only when
		// TLS is served on the same mapped port.
		for _, key := range keys {
			if n, ok := anyIntValue(outputs[key]); ok && n > 0 {
				return n, true
			}
		}
		return 0, false
	}
	for _, key := range keys {
		lower := strings.ToLower(key)
		if strings.Contains(lower, "tls") || strings.Contains(lower, "https") || strings.HasSuffix(lower, "sport") {
			continue
		}
		if n, ok := anyIntValue(outputs[key]); ok && n > 0 {
			return n, true
		}
	}
	return 0, false
}

func primaryProtocolForResource(r domain.Resource) Protocol {
	switch strings.ToLower(strings.TrimSpace(r.Type)) {
	case "eventbroker", "artemis", "mqtt":
		return ProtocolAMQP
	default:
		return ProtocolMQTT5
	}
}

func authFromOutputs(outputs map[string]any) ([]AuthMethod, error) {
	if outputs == nil {
		return nil, nil
	}
	raw, ok := outputs["authMethods"]
	if !ok {
		raw = outputs["auth"]
	}
	if raw == nil {
		return nil, nil
	}
	var items []string
	switch typed := raw.(type) {
	case string:
		for _, field := range strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
			if strings.TrimSpace(field) != "" {
				items = append(items, field)
			}
		}
	case []string:
		items = append(items, typed...)
	case []any:
		for _, item := range typed {
			if text, ok := item.(string); ok {
				items = append(items, text)
			}
		}
	default:
		return nil, ErrInvalidAuthMethod
	}
	if len(items) == 0 {
		return nil, ErrInvalidAuthMethod
	}
	out := make([]AuthMethod, 0, len(items))
	for _, item := range items {
		method, err := ParseAuthMethod(item)
		if err != nil {
			return nil, err
		}
		out = append(out, method)
	}
	return out, nil
}

func resourceManagementPath(r domain.Resource, outputs map[string]any) string {
	if outputs != nil {
		if raw, ok := outputs["consoleUrl"].(string); ok && strings.HasPrefix(strings.TrimSpace(raw), "/") {
			return strings.TrimSpace(raw)
		}
		if raw, ok := outputs["managementPath"].(string); ok && strings.HasPrefix(strings.TrimSpace(raw), "/") {
			return strings.TrimSpace(raw)
		}
	}
	return ""
}

// EndpointsFromResource projects the multi-protocol endpoints of a
// messaging/broker (or legacy Artemis alias) resource. It reads the stable
// internal host, explicit protocol ports when present and TLS state, and falls
// back to canonical Artemis ports otherwise. Legacy host/port outputs are not
// consumed or rewritten; callers keep them for host-client compatibility.
func EndpointsFromResource(r domain.Resource) ([]Endpoint, error) {
	if provider := strings.ToLower(strings.TrimSpace(r.Provider)); provider != "" && provider != "messaging" {
		return nil, fmt.Errorf("%w: resource provider %q is not messaging", ErrInvalidEndpoint, r.Provider)
	}
	outputs := r.Outputs
	host := ""
	if outputs != nil {
		for _, key := range []string{"internalHost", "host"} {
			if candidate, ok := outputs[key].(string); ok && strings.TrimSpace(candidate) != "" {
				host = strings.TrimSpace(candidate)
				break
			}
		}
	}
	if host == "" {
		return nil, ErrInvalidHost
	}
	tls := resourceTLSEnabled(r)
	namespace := ""
	if outputs != nil {
		for _, key := range []string{"namespace", "namespaceName"} {
			if candidate, ok := outputs[key].(string); ok && strings.TrimSpace(candidate) != "" {
				namespace = strings.TrimSpace(candidate)
				break
			}
		}
	}
	if namespace == "" {
		if strings.TrimSpace(r.Name) != "" {
			namespace = strings.TrimSpace(r.Name)
		} else {
			namespace = strings.TrimSpace(r.UID)
		}
	}
	authOverride, err := authFromOutputs(outputs)
	if err != nil {
		return nil, err
	}
	ports := map[Protocol]int{}
	for _, protocol := range protocolOrder {
		spec, _ := LookupProtocol(protocol)
		effectiveTLS := tls
		if spec.MandatoryTLS {
			effectiveTLS = true
		}
		if port, ok := portFromOutputs(outputs, protocol, effectiveTLS); ok {
			ports[protocol] = port
			continue
		}
		if outputs != nil && protocol == primaryProtocolForResource(r) {
			if port, ok := anyIntValue(outputs["internalPort"]); ok && port > 0 {
				ports[protocol] = port
				continue
			}
			if port, ok := anyIntValue(outputs["port"]); ok && port > 0 {
				ports[protocol] = port
			}
		}
	}
	authByProtocol := map[Protocol][]AuthMethod{}
	if len(authOverride) > 0 {
		for _, protocol := range protocolOrder {
			authByProtocol[protocol] = authOverride
		}
	}
	return BuildBrokerEndpoints(BrokerConfig{
		Namespace:      namespace,
		Host:           host,
		TLS:            tls,
		Ports:          ports,
		Auth:           authByProtocol,
		ManagementPath: resourceManagementPath(r, outputs),
	})
}

// EndpointsByProtocol indexes endpoints by their protocol.
func EndpointsByProtocol(endpoints []Endpoint) map[Protocol]Endpoint {
	out := make(map[Protocol]Endpoint, len(endpoints))
	for _, endpoint := range endpoints {
		out[endpoint.Protocol] = endpoint
	}
	return out
}

// EndpointProtocols returns the protocols present in canonical order.
func EndpointProtocols(endpoints []Endpoint) []string {
	byProtocol := EndpointsByProtocol(endpoints)
	out := make([]string, 0, len(endpoints))
	for _, protocol := range protocolOrder {
		if _, ok := byProtocol[protocol]; ok {
			out = append(out, string(protocol))
		}
	}
	return out
}

// AdditiveEndpointOutputs returns a copy of base (preserving legacy host/port
// and all existing fields) with additive multi-protocol endpoint outputs.
func AdditiveEndpointOutputs(base map[string]any, endpoints []Endpoint) map[string]any {
	out := make(map[string]any, len(base)+3)
	for key, value := range base {
		out[key] = value
	}
	cloned := append([]Endpoint(nil), endpoints...)
	byProtocol := EndpointsByProtocol(cloned)
	urls := make(map[string]string, len(cloned))
	for protocol, endpoint := range byProtocol {
		urls[string(protocol)] = endpoint.URL
	}
	out["endpoints"] = cloned
	out["protocolEndpoints"] = byProtocol
	out["endpointProtocols"] = EndpointProtocols(cloned)
	out["endpointUrls"] = urls
	return out
}

// ACLPermission is a destination permission granted by an ACL entry.
type ACLPermission string

const (
	ACLRead   ACLPermission = "read"
	ACLWrite  ACLPermission = "write"
	ACLManage ACLPermission = "manage"
	ACLDelete ACLPermission = "delete"
)

// ParseACLPermission normalizes an ACL permission.
func ParseACLPermission(raw string) (ACLPermission, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "read", "receive", "consume", "subscribe":
		return ACLRead, nil
	case "write", "send", "publish", "produce":
		return ACLWrite, nil
	case "manage", "admin", "*":
		return ACLManage, nil
	case "delete", "remove":
		return ACLDelete, nil
	default:
		return "", fmt.Errorf("%w: invalid ACL permission %q", ErrInvalidAccessRequest, raw)
	}
}

// Operation is a protocol-independent broker operation.
type Operation string

const (
	OperationConnect      Operation = "connect"
	OperationSend         Operation = "send"
	OperationPublish      Operation = "publish"
	OperationReceive      Operation = "receive"
	OperationPeek         Operation = "peek"
	OperationSubscribe    Operation = "subscribe"
	OperationSettle       Operation = "settle"
	OperationManage       Operation = "manage"
	OperationManageRead   Operation = "manage-read"
	OperationManageWrite  Operation = "manage-write"
	OperationManageDelete Operation = "manage-delete"
)

var operationOrder = []Operation{
	OperationConnect, OperationSend, OperationPublish, OperationReceive, OperationPeek,
	OperationSubscribe, OperationSettle, OperationManage, OperationManageRead,
	OperationManageWrite, OperationManageDelete,
}

// SupportedOperations returns the operation matrix copy.
func SupportedOperations() []Operation {
	return append([]Operation(nil), operationOrder...)
}

// ParseOperation normalizes a protocol-independent operation name.
func ParseOperation(raw string) (Operation, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	norm = strings.ReplaceAll(norm, "_", "-")
	switch norm {
	case "connect":
		return OperationConnect, nil
	case "send":
		return OperationSend, nil
	case "publish":
		return OperationPublish, nil
	case "receive":
		return OperationReceive, nil
	case "peek":
		return OperationPeek, nil
	case "subscribe":
		return OperationSubscribe, nil
	case "settle", "complete", "abandon", "deadletter", "dead-letter":
		return OperationSettle, nil
	case "manage":
		return OperationManage, nil
	case "manage-read", "read-management":
		return OperationManageRead, nil
	case "manage-write", "write-management":
		return OperationManageWrite, nil
	case "manage-delete", "delete-management":
		return OperationManageDelete, nil
	default:
		return "", fmt.Errorf("%w: unsupported operation %q", ErrInvalidAccessRequest, raw)
	}
}

// RBACAction maps an operation to the MiniCloud RBAC action shared by every
// protocol leg.
func (o Operation) RBACAction() (rbac.Action, error) {
	op, err := ParseOperation(string(o))
	if err != nil {
		return "", err
	}
	switch op {
	case OperationConnect, OperationReceive, OperationPeek, OperationSubscribe, OperationManageRead:
		return rbac.ActionResourcesRead, nil
	case OperationSend, OperationPublish, OperationManageWrite:
		return rbac.ActionResourcesWrite, nil
	case OperationManageDelete:
		return rbac.ActionResourcesDelete, nil
	case OperationSettle:
		return rbac.ActionResourcesAction, nil
	case OperationManage:
		return rbac.ActionResourcesAction, nil
	default:
		return "", ErrInvalidAccessRequest
	}
}

// ACLPermission maps an operation to the destination ACL permission required.
func (o Operation) ACLPermission() (ACLPermission, error) {
	op, err := ParseOperation(string(o))
	if err != nil {
		return "", err
	}
	switch op {
	case OperationConnect:
		return "", nil
	case OperationReceive, OperationPeek, OperationSubscribe, OperationManageRead:
		return ACLRead, nil
	case OperationSend, OperationPublish, OperationSettle, OperationManageWrite:
		return ACLWrite, nil
	case OperationManage:
		return ACLManage, nil
	case OperationManageDelete:
		return ACLDelete, nil
	default:
		return "", ErrInvalidAccessRequest
	}
}

// RequiresDestination reports whether an operation addresses a broker entity.
func (o Operation) RequiresDestination() bool {
	op, err := ParseOperation(string(o))
	if err != nil {
		return false
	}
	return op != OperationConnect
}

// Identity is the sanitized caller identity shared across protocol legs. It
// never carries credentials or token material.
type Identity struct {
	PrincipalID string   `json:"principalId"`
	TenantID    string   `json:"tenantId"`
	Kind        string   `json:"kind,omitempty"`
	Groups      []string `json:"groups,omitempty"`
}

// Destination identifies the queue, topic or address affected by an
// operation.
type Destination struct {
	Kind         DestinationKind `json:"kind"`
	Name         string          `json:"name"`
	Subscription string          `json:"subscription,omitempty"`
}

// Validate checks a destination name.
func (d Destination) Validate() error {
	kind, err := ParseDestinationKind(string(d.Kind))
	if err != nil || kind == "" {
		return ErrInvalidAccessRequest
	}
	name := strings.TrimSpace(d.Name)
	if name == "" || len(name) > 260 || strings.ContainsAny(name, " \t\r\n\x00") {
		return ErrInvalidAccessRequest
	}
	if strings.ContainsAny(d.Subscription, " \t\r\n\x00") {
		return ErrInvalidAccessRequest
	}
	return nil
}

// AccessRequest is the protocol-independent authorization request evaluated by
// AccessController. It deliberately has no credential field: authentication
// happens before authorization, and secrets never enter policy or audit.
type AccessRequest struct {
	Protocol    Protocol
	Namespace   string
	Identity    Identity
	AuthMethod  AuthMethod
	Operation   Operation
	Destination Destination
	TLS         bool
}

// Access policy sentinel errors. Returned errors never include token or
// password material.
var (
	ErrUnauthenticated      = errors.New("messagingendpoint: authentication is required")
	ErrNamespaceNotFound    = errors.New("messagingendpoint: namespace not found")
	ErrTenantMismatch       = errors.New("messagingendpoint: tenant is not allowed for namespace")
	ErrNotAuthorized        = errors.New("messagingendpoint: RBAC authorization denied")
	ErrACLDenied            = errors.New("messagingendpoint: ACL denied")
	ErrQuotaExceeded        = errors.New("messagingendpoint: quota exceeded")
	ErrInvalidAccessRequest = errors.New("messagingendpoint: invalid access request")
	ErrAuthorizerMissing    = errors.New("messagingendpoint: RBAC authorizer is not configured")
)

// Authorizer checks the shared MiniCloud RBAC decision for an identity and
// operation action. Implementations delegate to the control plane RBAC engine.
type Authorizer interface {
	Authorize(ctx context.Context, identity Identity, action rbac.Action, scope rbac.Scope) bool
}

// AuthorizerFunc adapts a function to Authorizer.
type AuthorizerFunc func(ctx context.Context, identity Identity, action rbac.Action, scope rbac.Scope) bool

// Authorize implements Authorizer.
func (f AuthorizerFunc) Authorize(ctx context.Context, identity Identity, action rbac.Action, scope rbac.Scope) bool {
	if f == nil {
		return false
	}
	return f(ctx, identity, action, scope)
}

// ACLEntry grants destination permissions to matching identities for one or
// all protocol legs. Empty Protocol matches every leg; empty PrincipalID and
// empty Groups match every identity in the namespace tenant.
type ACLEntry struct {
	PrincipalID     string          `json:"principalId,omitempty"`
	Groups          []string        `json:"groups,omitempty"`
	TenantID        string          `json:"tenantId,omitempty"`
	Protocol        Protocol        `json:"protocol,omitempty"`
	DestinationKind DestinationKind `json:"destinationKind,omitempty"`
	Pattern         string          `json:"pattern"`
	Permissions     []ACLPermission `json:"permissions"`
}

// QuotaPolicy bounds concurrent connections per identity and per protocol leg.
// Zero values are unlimited.
type QuotaPolicy struct {
	MaxConnectionsPerIdentity         int `json:"maxConnectionsPerIdentity,omitempty"`
	MaxConnectionsPerProtocol         int `json:"maxConnectionsPerProtocol,omitempty"`
	MaxConnectionsPerIdentityProtocol int `json:"maxConnectionsPerIdentityProtocol,omitempty"`
}

// NamespacePolicy binds a broker namespace to a tenant and its ACLs/quotas.
type NamespacePolicy struct {
	Name        string
	TenantID    string
	ProjectUID  string
	ResourceUID string
	ACLs        []ACLEntry
	Quotas      QuotaPolicy
}

// AuditRecord is a deliberately sanitized access audit projection. It never
// contains token, password or certificate material.
type AuditRecord struct {
	Protocol        Protocol        `json:"protocol"`
	Namespace       string          `json:"namespace"`
	PrincipalID     string          `json:"principalId,omitempty"`
	TenantID        string          `json:"tenantId,omitempty"`
	Operation       Operation       `json:"operation"`
	DestinationKind DestinationKind `json:"destinationKind,omitempty"`
	Destination     string          `json:"destination,omitempty"`
	Result          string          `json:"result"`
	Reason          string          `json:"reason,omitempty"`
}

// String returns a sanitized representation of the audit record.
func (r AuditRecord) String() string {
	return fmt.Sprintf("messagingendpoint.AuditRecord{protocol=%q, namespace=%q, principal=%q, operation=%q, destination=%q, result=%q}",
		r.Protocol, r.Namespace, r.PrincipalID, r.Operation, r.Destination, r.Result)
}

// AccessControllerConfig configures an AccessController.
type AccessControllerConfig struct {
	Authorizer Authorizer
	Namespaces []NamespacePolicy
	Audit      func(AuditRecord)
}

type compiledACL struct {
	principalID     string
	groups          map[string]bool
	tenantID        string
	protocol        Protocol
	destinationKind DestinationKind
	pattern         *regexp.Regexp
	permissions     map[ACLPermission]bool
}

type compiledNamespace struct {
	name        string
	tenantID    string
	projectUID  string
	resourceUID string
	acls        []compiledACL
	quotas      QuotaPolicy
}

// AccessController evaluates tenant, RBAC, ACL and quota rules uniformly for
// every protocol leg of a broker namespace. It is safe for concurrent use.
type AccessController struct {
	authorizer Authorizer
	audit      func(AuditRecord)

	namespaces map[string]*compiledNamespace

	quotaMu                  sync.Mutex
	activeByIdentity         map[string]int
	activeByProtocol         map[string]int
	activeByIdentityProtocol map[string]int
}

func compileACLPattern(pattern string) (*regexp.Regexp, error) {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return nil, ErrInvalidAccessRequest
	}
	var b strings.Builder
	b.WriteString("^")
	for _, r := range pattern {
		switch r {
		case '#', '*':
			b.WriteString(".*")
		case '+':
			b.WriteString("[^/]+")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

// MatchACLPattern matches a destination name against an ACL pattern. '#' and
// '*' match any sequence, '+' matches one slash-delimited segment.
func MatchACLPattern(pattern, destination string) bool {
	compiled, err := compileACLPattern(pattern)
	if err != nil {
		return false
	}
	return compiled.MatchString(strings.TrimSpace(destination))
}

func compileACL(entry ACLEntry) (compiledACL, error) {
	var out compiledACL
	out.principalID = strings.TrimSpace(entry.PrincipalID)
	out.tenantID = strings.TrimSpace(entry.TenantID)
	if len(entry.Groups) > 0 {
		out.groups = make(map[string]bool, len(entry.Groups))
		for _, group := range entry.Groups {
			if group = strings.TrimSpace(group); group != "" {
				out.groups[group] = true
			}
		}
	}
	if strings.TrimSpace(string(entry.Protocol)) != "" {
		protocol, err := NormalizeProtocol(string(entry.Protocol))
		if err != nil {
			return compiledACL{}, err
		}
		out.protocol = protocol
	}
	if strings.TrimSpace(string(entry.DestinationKind)) != "" {
		kind, err := ParseDestinationKind(string(entry.DestinationKind))
		if err != nil {
			return compiledACL{}, err
		}
		out.destinationKind = kind
	}
	pattern, err := compileACLPattern(entry.Pattern)
	if err != nil {
		return compiledACL{}, err
	}
	out.pattern = pattern
	if len(entry.Permissions) == 0 {
		return compiledACL{}, ErrInvalidAccessRequest
	}
	out.permissions = make(map[ACLPermission]bool, len(entry.Permissions))
	for _, raw := range entry.Permissions {
		perm, err := ParseACLPermission(string(raw))
		if err != nil {
			return compiledACL{}, err
		}
		out.permissions[perm] = true
	}
	return out, nil
}

// NewAccessController compiles namespaces, ACLs and quotas and validates the
// configuration. Authorizer is required: absence fails closed.
func NewAccessController(cfg AccessControllerConfig) (*AccessController, error) {
	if cfg.Authorizer == nil {
		return nil, ErrAuthorizerMissing
	}
	controller := &AccessController{
		authorizer:               cfg.Authorizer,
		audit:                    cfg.Audit,
		namespaces:               make(map[string]*compiledNamespace, len(cfg.Namespaces)),
		activeByIdentity:         map[string]int{},
		activeByProtocol:         map[string]int{},
		activeByIdentityProtocol: map[string]int{},
	}
	for _, policy := range cfg.Namespaces {
		name := strings.TrimSpace(policy.Name)
		if name == "" {
			return nil, ErrInvalidNamespace
		}
		if err := validateNamespace(name); err != nil {
			return nil, err
		}
		if _, exists := controller.namespaces[name]; exists {
			return nil, fmt.Errorf("%w: duplicate namespace %q", ErrInvalidAccessRequest, name)
		}
		tenantID := strings.TrimSpace(policy.TenantID)
		if tenantID == "" {
			return nil, fmt.Errorf("%w: namespace tenant is required", ErrInvalidAccessRequest)
		}
		compiled := &compiledNamespace{
			name:        name,
			tenantID:    tenantID,
			projectUID:  strings.TrimSpace(policy.ProjectUID),
			resourceUID: strings.TrimSpace(policy.ResourceUID),
			quotas:      policy.Quotas,
		}
		for _, entry := range policy.ACLs {
			acl, err := compileACL(entry)
			if err != nil {
				return nil, err
			}
			compiled.acls = append(compiled.acls, acl)
		}
		controller.namespaces[name] = compiled
	}
	return controller, nil
}

func (c *AccessController) rbacScope(policy *compiledNamespace) rbac.Scope {
	if policy.resourceUID != "" {
		return rbac.Scope{
			Type:             domain.ScopeResource,
			TenantUID:        policy.tenantID,
			ProjectUID:       policy.projectUID,
			ResourceGroupUID: "",
			ResourceUID:      policy.resourceUID,
		}
	}
	if policy.projectUID != "" {
		return rbac.Scope{Type: domain.ScopeProject, TenantUID: policy.tenantID, ProjectUID: policy.projectUID}
	}
	return rbac.Scope{Type: domain.ScopeTenant, TenantUID: policy.tenantID}
}

func permissionAllows(granted, required ACLPermission) bool {
	if granted == ACLManage {
		return true
	}
	return granted == required
}

func aclMatchesIdentity(acl compiledACL, identity Identity, tenantID string) bool {
	if acl.tenantID != "" && acl.tenantID != tenantID {
		return false
	}
	if acl.principalID == "" && len(acl.groups) == 0 {
		return true
	}
	if acl.principalID == "*" || (acl.principalID != "" && acl.principalID == identity.PrincipalID) {
		return true
	}
	for _, group := range identity.Groups {
		if acl.groups[group] {
			return true
		}
	}
	return false
}

func namespaceAllowsACL(policy *compiledNamespace, req AccessRequest, required ACLPermission) bool {
	for _, acl := range policy.acls {
		if acl.protocol != "" && acl.protocol != req.Protocol {
			continue
		}
		if acl.destinationKind != "" && acl.destinationKind != req.Destination.Kind {
			continue
		}
		if !acl.pattern.MatchString(strings.TrimSpace(req.Destination.Name)) {
			continue
		}
		if !aclMatchesIdentity(acl, req.Identity, policy.tenantID) {
			continue
		}
		for granted := range acl.permissions {
			if permissionAllows(granted, required) {
				return true
			}
		}
	}
	return false
}

func (c *AccessController) lookupNamespace(name string) (*compiledNamespace, error) {
	if c == nil {
		return nil, ErrAuthorizerMissing
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, ErrNamespaceNotFound
	}
	policy, ok := c.namespaces[name]
	if !ok {
		return nil, ErrNamespaceNotFound
	}
	return policy, nil
}

func (c *AccessController) check(ctx context.Context, req AccessRequest) (*compiledNamespace, Operation, error) {
	if c == nil || c.authorizer == nil {
		return nil, "", ErrAuthorizerMissing
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	protocol, err := NormalizeProtocol(string(req.Protocol))
	if err != nil {
		return nil, "", ErrUnsupportedProtocol
	}
	req.Protocol = protocol
	spec, _ := LookupProtocol(protocol)
	if spec.MandatoryTLS && !req.TLS {
		return nil, "", ErrTLSRequired
	}
	method, err := ParseAuthMethod(string(req.AuthMethod))
	if err != nil {
		return nil, "", ErrInvalidAuthMethod
	}
	if !authAllowed(spec.AllowedAuth, method) {
		return nil, "", ErrInvalidAuthMethod
	}
	req.AuthMethod = method
	identity := req.Identity
	identity.PrincipalID = strings.TrimSpace(identity.PrincipalID)
	identity.TenantID = strings.TrimSpace(identity.TenantID)
	if identity.PrincipalID == "" || identity.TenantID == "" {
		return nil, "", ErrUnauthenticated
	}
	req.Identity = identity
	op, err := ParseOperation(string(req.Operation))
	if err != nil {
		return nil, "", ErrInvalidAccessRequest
	}
	policy, err := c.lookupNamespace(req.Namespace)
	if err != nil {
		return nil, "", err
	}
	if policy.tenantID != identity.TenantID {
		return nil, "", ErrTenantMismatch
	}
	action, err := op.RBACAction()
	if err != nil {
		return nil, "", ErrInvalidAccessRequest
	}
	if !c.authorizer.Authorize(ctx, identity, action, c.rbacScope(policy)) {
		return nil, "", ErrNotAuthorized
	}
	if op.RequiresDestination() {
		kind, err := ParseDestinationKind(string(req.Destination.Kind))
		if err != nil {
			return nil, "", ErrInvalidAccessRequest
		}
		req.Destination.Kind = kind
		if err := req.Destination.Validate(); err != nil {
			return nil, "", ErrInvalidAccessRequest
		}
		required, err := op.ACLPermission()
		if err != nil {
			return nil, "", ErrInvalidAccessRequest
		}
		if !namespaceAllowsACL(policy, req, required) {
			return nil, "", ErrACLDenied
		}
	}
	return policy, op, nil
}

func (c *AccessController) auditRecord(req AccessRequest, op Operation, err error) {
	if c == nil || c.audit == nil {
		return
	}
	protocol, _ := NormalizeProtocol(string(req.Protocol))
	if protocol == "" {
		protocol = req.Protocol
	}
	record := AuditRecord{
		Protocol:        protocol,
		Namespace:       strings.TrimSpace(req.Namespace),
		PrincipalID:     strings.TrimSpace(req.Identity.PrincipalID),
		TenantID:        strings.TrimSpace(req.Identity.TenantID),
		Operation:       op,
		DestinationKind: req.Destination.Kind,
		Destination:     strings.TrimSpace(req.Destination.Name),
		Result:          "Succeeded",
	}
	if err != nil {
		record.Result = "Denied"
		record.Reason = err.Error()
	}
	c.audit(record)
}

// Authorize evaluates the full access policy for a request. Errors are
// sanitized sentinels and never echo credentials.
func (c *AccessController) Authorize(ctx context.Context, req AccessRequest) error {
	policy, op, err := c.check(ctx, req)
	_ = policy
	if err == nil && c != nil && c.audit != nil {
		c.auditRecord(req, op, nil)
	} else if c != nil && c.audit != nil {
		c.auditRecord(req, op, err)
	}
	return err
}

// ConnectionLease tracks one active connection quota reservation. Release is
// idempotent.
type ConnectionLease struct {
	controller *AccessController
	keys       quotaLeaseKeys
	mu         sync.Mutex
	released   bool
}

type quotaLeaseKeys struct {
	identity         string
	protocol         string
	identityProtocol string
}

// Connect authorizes a connection request and reserves per-identity and
// per-protocol connection quota.
func (c *AccessController) Connect(ctx context.Context, req AccessRequest) (*ConnectionLease, error) {
	if strings.TrimSpace(string(req.Operation)) == "" {
		req.Operation = OperationConnect
	} else {
		op, err := ParseOperation(string(req.Operation))
		if err != nil || op != OperationConnect {
			c.auditRecord(req, op, ErrInvalidAccessRequest)
			return nil, ErrInvalidAccessRequest
		}
		req.Operation = op
	}
	policy, op, err := c.check(ctx, req)
	if err != nil {
		c.auditRecord(req, op, err)
		return nil, err
	}
	protocol, _ := NormalizeProtocol(string(req.Protocol))
	namespace := strings.TrimSpace(req.Namespace)
	identityKey := namespace + "|" + policy.tenantID + "|" + strings.TrimSpace(req.Identity.PrincipalID)
	protocolKey := namespace + "|" + string(protocol)
	identityProtocolKey := identityKey + "|" + string(protocol)

	c.quotaMu.Lock()
	exceeded := (policy.quotas.MaxConnectionsPerIdentity > 0 && c.activeByIdentity[identityKey] >= policy.quotas.MaxConnectionsPerIdentity) ||
		(policy.quotas.MaxConnectionsPerProtocol > 0 && c.activeByProtocol[protocolKey] >= policy.quotas.MaxConnectionsPerProtocol) ||
		(policy.quotas.MaxConnectionsPerIdentityProtocol > 0 && c.activeByIdentityProtocol[identityProtocolKey] >= policy.quotas.MaxConnectionsPerIdentityProtocol)
	if !exceeded {
		c.activeByIdentity[identityKey]++
		c.activeByProtocol[protocolKey]++
		c.activeByIdentityProtocol[identityProtocolKey]++
	}
	c.quotaMu.Unlock()
	if exceeded {
		c.auditRecord(req, op, ErrQuotaExceeded)
		return nil, ErrQuotaExceeded
	}
	lease := &ConnectionLease{
		controller: c,
		keys: quotaLeaseKeys{
			identity:         identityKey,
			protocol:         protocolKey,
			identityProtocol: identityProtocolKey,
		},
	}
	c.auditRecord(req, op, nil)
	return lease, nil
}

// Release frees the quota reservation held by a connection lease.
func (l *ConnectionLease) Release() {
	if l == nil || l.controller == nil {
		return
	}
	l.mu.Lock()
	if l.released {
		l.mu.Unlock()
		return
	}
	l.released = true
	l.mu.Unlock()
	c := l.controller
	c.quotaMu.Lock()
	if c.activeByIdentity[l.keys.identity] > 0 {
		c.activeByIdentity[l.keys.identity]--
	}
	if c.activeByProtocol[l.keys.protocol] > 0 {
		c.activeByProtocol[l.keys.protocol]--
	}
	if c.activeByIdentityProtocol[l.keys.identityProtocol] > 0 {
		c.activeByIdentityProtocol[l.keys.identityProtocol]--
	}
	c.quotaMu.Unlock()
}

// ActiveConnections returns the current connection count for a namespace.
func (c *AccessController) ActiveConnections(namespace string) int {
	if c == nil {
		return 0
	}
	namespace = strings.TrimSpace(namespace)
	prefix := namespace + "|"
	c.quotaMu.Lock()
	defer c.quotaMu.Unlock()
	total := 0
	// activeByProtocol has exactly one entry per active connection.
	for key, count := range c.activeByProtocol {
		if strings.HasPrefix(key, prefix) {
			total += count
		}
	}
	return total
}
