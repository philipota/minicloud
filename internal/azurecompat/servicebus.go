package azurecompat

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/rbac"
)

// Azure Service Bus / Event Hubs compatibility layer.
//
// Supported operations are deliberately small and explicit:
//   - runtime: send/publish, receive, peek, complete, abandon, dead-letter;
//   - management: queues, topics and subscriptions (create/get/list/delete);
//   - authentication: MSI/SPN JWT bearer tokens for servicebus.azure.net and
//     eventhubs.azure.net, plus AMQP CBS put-token validation (jwt token type,
//     audience bound to the expected namespace/entity host).
//
// Operations outside this matrix (sessions, scheduled messages, transactions,
// rules/filters, batch, renew-lock, management of consumer groups beyond the
// topic/subscription alias, and any full AMQP 1.0 wire state machine) are
// rejected with ErrServiceBusOperationUnsupported. The broker/queue/topic
// interfaces are injectable so production can delegate to the Artemis
// adapter while tests use deterministic fakes. No raw token is ever returned
// in errors or identity values.

// AudienceEventHubs is the canonical Azure Event Hubs token audience.
const AudienceEventHubs = "https://eventhubs.azure.net"

const ServiceBusDefaultHostSuffix = "servicebus.windows.net"

var (
	ErrServiceBusInvalidRequest       = errors.New("azurecompat: invalid service bus request")
	ErrServiceBusOperationUnsupported = errors.New("azurecompat: service bus operation is not supported")
	ErrServiceBusBrokerUnavailable    = errors.New("azurecompat: service bus broker is not configured")
	ErrServiceBusAdminUnavailable     = errors.New("azurecompat: service bus administrator is not configured")
	ErrServiceBusQueueNotFound        = errors.New("azurecompat: service bus queue not found")
	ErrServiceBusTopicNotFound        = errors.New("azurecompat: service bus topic not found")
	ErrServiceBusSubscriptionNotFound = errors.New("azurecompat: service bus subscription not found")
	ErrServiceBusEntityExists         = errors.New("azurecompat: service bus entity already exists")
	ErrServiceBusMessageNotFound      = errors.New("azurecompat: service bus message not found")
	ErrServiceBusLockTokenInvalid     = errors.New("azurecompat: service bus lock token is invalid")
	ErrCBSTokenType                   = errors.New("azurecompat: unsupported CBS token type")
	ErrCBSAudience                    = errors.New("azurecompat: CBS audience is not accepted")
)

// ServiceBusOperation identifies an allowed runtime or management operation.
type ServiceBusOperation string

const (
	ServiceBusOperationSend         ServiceBusOperation = "send"
	ServiceBusOperationPublish      ServiceBusOperation = "publish"
	ServiceBusOperationReceive      ServiceBusOperation = "receive"
	ServiceBusOperationPeek         ServiceBusOperation = "peek"
	ServiceBusOperationComplete     ServiceBusOperation = "complete"
	ServiceBusOperationAbandon      ServiceBusOperation = "abandon"
	ServiceBusOperationDeadLetter   ServiceBusOperation = "deadletter"
	ServiceBusOperationManage       ServiceBusOperation = "manage"
	ServiceBusOperationManageRead   ServiceBusOperation = "manage-read"
	ServiceBusOperationManageWrite  ServiceBusOperation = "manage-write"
	ServiceBusOperationManageDelete ServiceBusOperation = "manage-delete"
)

// ServiceBusSupportedOperations documents the operations understood by the
// Azure compatibility layer. Any value not represented here is refused.
var ServiceBusSupportedOperations = []string{
	string(ServiceBusOperationSend),
	string(ServiceBusOperationPublish),
	string(ServiceBusOperationReceive),
	string(ServiceBusOperationPeek),
	string(ServiceBusOperationComplete),
	string(ServiceBusOperationAbandon),
	string(ServiceBusOperationDeadLetter),
	string(ServiceBusOperationManage),
	string(ServiceBusOperationManageRead),
	string(ServiceBusOperationManageWrite),
	string(ServiceBusOperationManageDelete),
}

// SupportedServiceBusOperations returns a copy of the supported operation
// matrix for documentation endpoints and diagnostics.
func SupportedServiceBusOperations() []string {
	return append([]string(nil), ServiceBusSupportedOperations...)
}

// ParseServiceBusOperation normalizes an operation name and rejects anything
// outside the supported matrix.
func ParseServiceBusOperation(raw string) (ServiceBusOperation, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	norm = strings.ReplaceAll(norm, "_", "-")
	switch norm {
	case "send", "publish", "receive", "peek", "complete", "abandon", "deadletter", "dead-letter",
		"manage", "manage-read", "manage-write", "manage-delete":
		if norm == "dead-letter" {
			norm = "deadletter"
		}
		return ServiceBusOperation(norm), nil
	default:
		return "", fmt.Errorf("%w: %q", ErrServiceBusOperationUnsupported, raw)
	}
}

// Permission maps an operation to the MiniCloud RBAC action carried by the
// servicebus/eventhubs Azure scope mapping.
func (op ServiceBusOperation) Permission() (string, error) {
	parsed, err := ParseServiceBusOperation(string(op))
	if err != nil {
		return "", err
	}
	switch parsed {
	case ServiceBusOperationSend, ServiceBusOperationPublish, ServiceBusOperationManageWrite:
		return string(rbac.ActionResourcesWrite), nil
	case ServiceBusOperationReceive, ServiceBusOperationPeek, ServiceBusOperationManageRead:
		return string(rbac.ActionResourcesRead), nil
	default:
		return string(rbac.ActionResourcesAction), nil
	}
}

// ParseServiceBusSettleAction validates a settlement action.
func ParseServiceBusSettleAction(raw string) (ServiceBusSettleAction, error) {
	switch strings.ToLower(strings.TrimSpace(string(raw))) {
	case "complete":
		return ServiceBusSettleComplete, nil
	case "abandon":
		return ServiceBusSettleAbandon, nil
	case "deadletter", "dead-letter":
		return ServiceBusSettleDeadLetter, nil
	default:
		return "", fmt.Errorf("%w: settle action %q", ErrServiceBusOperationUnsupported, raw)
	}
}

// ServiceBusMessage is the JSON/HTTP representation of an AMQP message body
// and application properties. Sensitive message data is never logged by this
// package.
type ServiceBusMessage struct {
	MessageID      string            `json:"messageId,omitempty"`
	CorrelationID  string            `json:"correlationId,omitempty"`
	ContentType    string            `json:"contentType,omitempty"`
	Body           string            `json:"body"`
	Properties     map[string]string `json:"properties,omitempty"`
	EnqueuedTime   time.Time         `json:"enqueuedTime,omitempty"`
	SequenceNumber int64             `json:"sequenceNumber,omitempty"`
	DeliveryCount  int               `json:"deliveryCount,omitempty"`
	LockToken      string            `json:"lockToken,omitempty"`
	LockedUntil    *time.Time        `json:"lockedUntil,omitempty"`
}

// ServiceBusReceiveOptions controls a receive/peek operation.
type ServiceBusReceiveOptions struct {
	MaxMessages int
	Peek        bool
}

// ServiceBusSettleAction is complete, abandon or deadletter.
type ServiceBusSettleAction string

const (
	ServiceBusSettleComplete   ServiceBusSettleAction = "complete"
	ServiceBusSettleAbandon    ServiceBusSettleAction = "abandon"
	ServiceBusSettleDeadLetter ServiceBusSettleAction = "deadletter"
)

// ServiceBusSettleCommand carries settlement data to a queue or topic.
type ServiceBusSettleCommand struct {
	LockToken        string
	Action           ServiceBusSettleAction
	DeadLetterReason string
}

// ServiceBusQueue is the injectable queue runtime contract.
type ServiceBusQueue interface {
	Send(ctx context.Context, message ServiceBusMessage) (ServiceBusMessage, error)
	Receive(ctx context.Context, opts ServiceBusReceiveOptions) ([]ServiceBusMessage, error)
	Settle(ctx context.Context, cmd ServiceBusSettleCommand) error
}

// ServiceBusTopic is the injectable topic runtime contract. Subscriptions are
// addressed by name on receive/settle.
type ServiceBusTopic interface {
	Publish(ctx context.Context, message ServiceBusMessage) (ServiceBusMessage, error)
	Receive(ctx context.Context, subscription string, opts ServiceBusReceiveOptions) ([]ServiceBusMessage, error)
	Settle(ctx context.Context, subscription string, cmd ServiceBusSettleCommand) error
}

// ServiceBusBroker opens queue/topic runtime handles for a namespace. In
// production this is implemented by the Artemis adapter.
type ServiceBusBroker interface {
	Queue(ctx context.Context, namespace, name string) (ServiceBusQueue, error)
	Topic(ctx context.Context, namespace, name string) (ServiceBusTopic, error)
}

// ServiceBusListOptions controls management list pagination.
type ServiceBusListOptions struct {
	Top       int
	SkipToken string
}

// ServiceBusQueueInfo is the management projection of a queue.
type ServiceBusQueueInfo struct {
	Name                             string    `json:"name"`
	Namespace                        string    `json:"namespace,omitempty"`
	Status                           string    `json:"status,omitempty"`
	LockDuration                     string    `json:"lockDuration,omitempty"`
	MaxSizeInMegabytes               int       `json:"maxSizeInMegabytes,omitempty"`
	RequiresDuplicateDetection       bool      `json:"requiresDuplicateDetection,omitempty"`
	RequiresSession                  bool      `json:"requiresSession,omitempty"`
	DeadLetteringOnMessageExpiration bool      `json:"deadLetteringOnMessageExpiration,omitempty"`
	EnablePartitioning               bool      `json:"enablePartitioning,omitempty"`
	MessageCount                     int64     `json:"messageCount,omitempty"`
	ETag                             string    `json:"etag,omitempty"`
	CreatedAt                        time.Time `json:"createdAt,omitempty"`
	UpdatedAt                        time.Time `json:"updatedAt,omitempty"`
}

// ServiceBusTopicInfo is the management projection of a topic/event hub.
type ServiceBusTopicInfo struct {
	Name               string    `json:"name"`
	Namespace          string    `json:"namespace,omitempty"`
	Status             string    `json:"status,omitempty"`
	MaxSizeInMegabytes int       `json:"maxSizeInMegabytes,omitempty"`
	EnablePartitioning bool      `json:"enablePartitioning,omitempty"`
	PartitionCount     int       `json:"partitionCount,omitempty"`
	MessageCount       int64     `json:"messageCount,omitempty"`
	ETag               string    `json:"etag,omitempty"`
	CreatedAt          time.Time `json:"createdAt,omitempty"`
	UpdatedAt          time.Time `json:"updatedAt,omitempty"`
}

// ServiceBusSubscriptionInfo is the management projection of a subscription
// (or Event Hubs consumer group alias).
type ServiceBusSubscriptionInfo struct {
	Name                             string    `json:"name"`
	Namespace                        string    `json:"namespace,omitempty"`
	Topic                            string    `json:"topic,omitempty"`
	Status                           string    `json:"status,omitempty"`
	LockDuration                     string    `json:"lockDuration,omitempty"`
	MaxDeliveryCount                 int       `json:"maxDeliveryCount,omitempty"`
	DeadLetteringOnMessageExpiration bool      `json:"deadLetteringOnMessageExpiration,omitempty"`
	DefaultMessageTimeToLive         string    `json:"defaultMessageTimeToLive,omitempty"`
	MessageCount                     int64     `json:"messageCount,omitempty"`
	ETag                             string    `json:"etag,omitempty"`
	CreatedAt                        time.Time `json:"createdAt,omitempty"`
	UpdatedAt                        time.Time `json:"updatedAt,omitempty"`
}

// ServiceBusAdministrator is the injectable management contract for queues,
// topics and subscriptions.
type ServiceBusAdministrator interface {
	CreateOrUpdateQueue(ctx context.Context, info ServiceBusQueueInfo) (ServiceBusQueueInfo, error)
	GetQueue(ctx context.Context, namespace, name string) (ServiceBusQueueInfo, error)
	ListQueues(ctx context.Context, namespace string, opts ServiceBusListOptions) ([]ServiceBusQueueInfo, string, error)
	DeleteQueue(ctx context.Context, namespace, name string) error

	CreateOrUpdateTopic(ctx context.Context, info ServiceBusTopicInfo) (ServiceBusTopicInfo, error)
	GetTopic(ctx context.Context, namespace, name string) (ServiceBusTopicInfo, error)
	ListTopics(ctx context.Context, namespace string, opts ServiceBusListOptions) ([]ServiceBusTopicInfo, string, error)
	DeleteTopic(ctx context.Context, namespace, name string) error

	CreateOrUpdateSubscription(ctx context.Context, info ServiceBusSubscriptionInfo) (ServiceBusSubscriptionInfo, error)
	GetSubscription(ctx context.Context, namespace, topic, name string) (ServiceBusSubscriptionInfo, error)
	ListSubscriptions(ctx context.Context, namespace, topic string, opts ServiceBusListOptions) ([]ServiceBusSubscriptionInfo, string, error)
	DeleteSubscription(ctx context.Context, namespace, topic, name string) error
}

// ServiceBusTokenGatewayConfig configures ServiceBusTokenGateway.
type ServiceBusTokenGatewayConfig struct {
	// Verifier is required.
	Verifier TokenVerifier
	// Now defaults to time.Now.
	Now func() time.Time
	// ClockSkew is optional leeway applied to nbf/exp.
	ClockSkew time.Duration
	// Audiences accepted for Azure Service Bus / Event Hubs tokens. Empty
	// defaults to servicebus.azure.net and eventhubs.azure.net.
	Audiences []string
	// Namespace optionally binds CBS audiences to a namespace (for example
	// "demo" or "demo.servicebus.windows.net").
	Namespace string
	// HostSuffixes accepted in CBS audience hosts. Empty defaults to
	// servicebus.windows.net.
	HostSuffixes []string
	// RequiredPermission optionally tightens every token to one permission.
	RequiredPermission string
}

// ServiceBusTokenGateway validates MSI/SPN JWTs and CBS put-token requests for
// Service Bus and Event Hubs. It reuses the shared TokenVerifier and returns a
// sanitized TokenIdentity.
type ServiceBusTokenGateway struct {
	cfg       ServiceBusTokenGatewayConfig
	audiences map[string]ScopeMapping
	suffixes  []string
}

// NewServiceBusTokenGateway creates a Service Bus/Event Hubs token gateway.
func NewServiceBusTokenGateway(cfg ServiceBusTokenGatewayConfig) (*ServiceBusTokenGateway, error) {
	if cfg.Verifier == nil {
		return nil, ErrTokenVerifierMissing
	}
	rawAudiences := cfg.Audiences
	if len(rawAudiences) == 0 {
		rawAudiences = []string{AudienceServiceBus, AudienceEventHubs}
	}
	mappings := make(map[string]ScopeMapping, len(rawAudiences))
	for _, raw := range rawAudiences {
		audience, err := normalizeServiceBusAudience(raw)
		if err != nil {
			return nil, err
		}
		if _, exists := mappings[audience]; !exists {
			mappings[audience] = serviceBusScopeMapping(audience)
		}
	}
	suffixes := make([]string, 0, len(cfg.HostSuffixes))
	rawSuffixes := cfg.HostSuffixes
	if len(rawSuffixes) == 0 {
		rawSuffixes = []string{ServiceBusDefaultHostSuffix}
	}
	for _, raw := range rawSuffixes {
		suffix := strings.ToLower(strings.Trim(strings.TrimSpace(raw), "."))
		if suffix == "" {
			return nil, fmt.Errorf("%w: invalid host suffix", ErrCBSAudience)
		}
		suffixes = append(suffixes, suffix)
	}
	return &ServiceBusTokenGateway{cfg: cfg, audiences: mappings, suffixes: suffixes}, nil
}

func normalizeServiceBusAudience(raw string) (string, error) {
	norm, err := NormalizeScope(raw)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(norm, "/.default"), nil
}

func serviceBusScopeMapping(audience string) ScopeMapping {
	return mappingFor(audience, ServiceServiceBus,
		string(rbac.ActionResourcesRead),
		string(rbac.ActionResourcesWrite),
		string(rbac.ActionResourcesAction),
	)
}

func (g *ServiceBusTokenGateway) authorizeScope(claims TokenClaims, permission string) (ScopeMapping, error) {
	candidates := tokenCandidateScopes(claims)
	if len(candidates) == 0 {
		return ScopeMapping{}, ErrTokenAudience
	}
	serviceMatched := false
	sawValid := false
	sawInvalid := false
	for _, candidate := range candidates {
		mapping, err := ResolveScope(candidate)
		if err != nil {
			audience, normErr := normalizeServiceBusAudience(candidate)
			if normErr != nil {
				sawInvalid = true
				continue
			}
			custom, ok := g.audiences[audience]
			if !ok {
				if errors.Is(err, ErrUnsupportedScope) {
					continue
				}
				sawInvalid = true
				continue
			}
			mapping = custom
			err = nil
		}
		sawValid = true
		if !mapping.AllowsService(ServiceServiceBus) {
			continue
		}
		serviceMatched = true
		if permission == "" || mapping.AllowsPermission(permission) {
			return mapping, nil
		}
	}
	if serviceMatched {
		return ScopeMapping{}, ErrTokenScope
	}
	if !sawValid && sawInvalid {
		return ScopeMapping{}, ErrTokenScope
	}
	return ScopeMapping{}, ErrTokenAudience
}

// Authenticate validates a bearer JWT for operation and returns the sanitized
// identity. Unknown operations are refused before token inspection.
func (g *ServiceBusTokenGateway) Authenticate(ctx context.Context, rawToken string, operation ServiceBusOperation) (TokenIdentity, error) {
	if g == nil || g.cfg.Verifier == nil {
		return TokenIdentity{}, ErrTokenVerifierMissing
	}
	permission, err := operation.Permission()
	if err != nil {
		return TokenIdentity{}, err
	}
	if configured := strings.TrimSpace(g.cfg.RequiredPermission); configured != "" {
		permission = configured
	}
	return g.AuthenticatePermission(ctx, rawToken, permission)
}

// AuthenticatePermission validates a bearer JWT and enforces permission when
// non-empty. It always requires a servicebus/eventhubs service scope.
func (g *ServiceBusTokenGateway) AuthenticatePermission(ctx context.Context, rawToken, permission string) (TokenIdentity, error) {
	if g == nil || g.cfg.Verifier == nil {
		return TokenIdentity{}, ErrTokenVerifierMissing
	}
	claims, identity, err := verifyToken(ctx, g.cfg.Verifier, rawToken, tokenValidationConfig{
		now: g.cfg.Now, skew: g.cfg.ClockSkew,
	})
	if err != nil {
		return TokenIdentity{}, err
	}
	if _, err := g.authorizeScope(claims, strings.TrimSpace(permission)); err != nil {
		return TokenIdentity{}, err
	}
	return identity, nil
}

// ServiceBusCBSPutTokenRequest represents an AMQP CBS put-token request.
type ServiceBusCBSPutTokenRequest struct {
	Namespace string `json:"namespace,omitempty"`
	Audience  string `json:"audience"`
	TokenType string `json:"tokenType"`
	Token     string `json:"token"`
}

// ValidateCBSAudience validates an AMQP/CBS put-token audience against the
// configured host suffix and expected namespace. It returns a normalized
// audience suitable for diagnostics (never containing token material).
func (g *ServiceBusTokenGateway) ValidateCBSAudience(audience, namespace string) (string, error) {
	if g == nil {
		return "", ErrCBSAudience
	}
	raw := strings.TrimSpace(audience)
	if raw == "" || strings.ContainsAny(raw, " \t\r\n") {
		return "", ErrCBSAudience
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Opaque != "" || parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return "", ErrCBSAudience
	}
	scheme := strings.ToLower(parsed.Scheme)
	switch scheme {
	case "amqp", "amqps", "sb":
	default:
		return "", ErrCBSAudience
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "" {
		return "", ErrCBSAudience
	}
	nsPart := ""
	matched := false
	for _, suffix := range g.suffixes {
		if strings.HasSuffix(host, "."+suffix) {
			nsPart = strings.TrimSuffix(host, "."+suffix)
			matched = true
			break
		}
	}
	if !matched || !validServiceBusNamespace(nsPart) {
		return "", ErrCBSAudience
	}
	expected := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(namespace), "."))
	if expected == "" {
		expected = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(g.cfg.Namespace), "."))
	}
	if expected != "" && host != expected && nsPart != expected {
		return "", ErrCBSAudience
	}
	path := strings.TrimSpace(parsed.EscapedPath())
	if path != "" && path != "/" {
		if !strings.HasPrefix(path, "/") || strings.Contains(path, "//") || strings.Contains(path, "..") {
			return "", ErrCBSAudience
		}
		path = strings.TrimSuffix(path, "/")
	} else {
		path = ""
	}
	port := parsed.Port()
	if port != "" {
		// Preserve explicit ports only when numeric; url.Parse already validates
		// the syntax, but keep the normalized audience deterministic.
		host = host + ":" + port
	}
	return scheme + "://" + host + path, nil
}

func validServiceBusNamespace(ns string) bool {
	if ns == "" || len(ns) > 63 || strings.Contains(ns, ".") {
		return false
	}
	for _, r := range ns {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			continue
		}
		return false
	}
	if ns[0] == '-' || ns[len(ns)-1] == '-' {
		return false
	}
	return true
}

// AuthenticateCBS validates a CBS put-token request (jwt token type, namespace
// bound audience and a Service Bus/Event Hubs service scope).
func (g *ServiceBusTokenGateway) AuthenticateCBS(ctx context.Context, req ServiceBusCBSPutTokenRequest) (TokenIdentity, error) {
	return g.AuthenticateCBSOperation(ctx, req, "")
}

// AuthenticateCBSOperation validates a CBS put-token request and, when
// operation is non-empty, enforces the operation's scope permission.
func (g *ServiceBusTokenGateway) AuthenticateCBSOperation(ctx context.Context, req ServiceBusCBSPutTokenRequest, operation ServiceBusOperation) (TokenIdentity, error) {
	if g == nil || g.cfg.Verifier == nil {
		return TokenIdentity{}, ErrTokenVerifierMissing
	}
	tokenType := strings.ToLower(strings.TrimSpace(req.TokenType))
	if tokenType != "jwt" {
		return TokenIdentity{}, ErrCBSTokenType
	}
	if _, err := g.ValidateCBSAudience(req.Audience, req.Namespace); err != nil {
		return TokenIdentity{}, err
	}
	if strings.TrimSpace(string(operation)) != "" {
		return g.Authenticate(ctx, req.Token, operation)
	}
	return g.AuthenticatePermission(ctx, req.Token, "")
}

// ServiceBusSendRequest addresses exactly one queue or topic.
type ServiceBusSendRequest struct {
	Namespace string
	Queue     string
	Topic     string
	Message   ServiceBusMessage
}

// ServiceBusReceiveRequest addresses a queue or a topic subscription.
type ServiceBusReceiveRequest struct {
	Namespace    string
	Queue        string
	Topic        string
	Subscription string
	MaxMessages  int
	Peek         bool
}

// ServiceBusSettleRequest settles a locked message.
type ServiceBusSettleRequest struct {
	Namespace        string
	Queue            string
	Topic            string
	Subscription     string
	LockToken        string
	Action           ServiceBusSettleAction
	DeadLetterReason string
}

// ServiceBusServiceConfig configures the runtime service facade.
type ServiceBusServiceConfig struct {
	Gateway       *ServiceBusTokenGateway
	Verifier      TokenVerifier
	Now           func() time.Time
	ClockSkew     time.Duration
	Namespace     string
	Broker        ServiceBusBroker
	Administrator ServiceBusAdministrator
}

// ServiceBusService binds token validation to injectable broker and management
// adapters. It is a convenience facade for HTTP handlers and Artemis wiring.
type ServiceBusService struct {
	gateway *ServiceBusTokenGateway
	broker  ServiceBusBroker
	admin   ServiceBusAdministrator
}

// NewServiceBusService creates a runtime/management facade.
func NewServiceBusService(cfg ServiceBusServiceConfig) (*ServiceBusService, error) {
	gateway := cfg.Gateway
	if gateway == nil {
		var err error
		gateway, err = NewServiceBusTokenGateway(ServiceBusTokenGatewayConfig{
			Verifier:  cfg.Verifier,
			Now:       cfg.Now,
			ClockSkew: cfg.ClockSkew,
			Namespace: cfg.Namespace,
		})
		if err != nil {
			return nil, err
		}
	}
	return &ServiceBusService{gateway: gateway, broker: cfg.Broker, admin: cfg.Administrator}, nil
}

func normalizeServiceBusEntityName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || len(name) > 260 || strings.ContainsAny(name, "/\\?# \t\r\n") {
		return "", fmt.Errorf("%w: invalid entity name", ErrServiceBusInvalidRequest)
	}
	return name, nil
}

func validateServiceBusTarget(namespace, queue, topic, subscription string, requireSubscription bool) (string, string, string, error) {
	ns, err := normalizeServiceBusEntityName(namespace)
	if err != nil {
		return "", "", "", err
	}
	queue = strings.TrimSpace(queue)
	topic = strings.TrimSpace(topic)
	if (queue == "") == (topic == "") {
		return "", "", "", fmt.Errorf("%w: exactly one of queue or topic is required", ErrServiceBusInvalidRequest)
	}
	if queue != "" {
		name, err := normalizeServiceBusEntityName(queue)
		if err != nil {
			return "", "", "", err
		}
		if requireSubscription && strings.TrimSpace(subscription) != "" {
			return "", "", "", fmt.Errorf("%w: subscription is not valid for a queue", ErrServiceBusInvalidRequest)
		}
		return ns, name, "", nil
	}
	name, err := normalizeServiceBusEntityName(topic)
	if err != nil {
		return "", "", "", err
	}
	sub := strings.TrimSpace(subscription)
	if requireSubscription {
		sub, err = normalizeServiceBusEntityName(sub)
		if err != nil {
			return "", "", "", fmt.Errorf("%w: subscription name is required", ErrServiceBusInvalidRequest)
		}
	} else if sub != "" {
		return "", "", "", fmt.Errorf("%w: subscription is not valid for publishing", ErrServiceBusInvalidRequest)
	}
	return ns, name, sub, nil
}

// AuthorizeOperation validates a token for operation without touching broker
// or administrator adapters. HTTP handlers can call this before CRUD calls.
func (s *ServiceBusService) AuthorizeOperation(ctx context.Context, rawToken string, operation ServiceBusOperation) (TokenIdentity, error) {
	if s == nil || s.gateway == nil {
		return TokenIdentity{}, ErrTokenVerifierMissing
	}
	return s.gateway.Authenticate(ctx, rawToken, operation)
}

// Send publishes/sends one message to a queue or topic.
func (s *ServiceBusService) Send(ctx context.Context, rawToken string, req ServiceBusSendRequest) (ServiceBusMessage, TokenIdentity, error) {
	if s == nil || s.gateway == nil {
		return ServiceBusMessage{}, TokenIdentity{}, ErrTokenVerifierMissing
	}
	ns, entity, _, err := validateServiceBusTarget(req.Namespace, req.Queue, req.Topic, "", false)
	if err != nil {
		return ServiceBusMessage{}, TokenIdentity{}, err
	}
	op := ServiceBusOperationSend
	if req.Topic != "" {
		op = ServiceBusOperationPublish
	}
	identity, err := s.gateway.Authenticate(ctx, rawToken, op)
	if err != nil {
		return ServiceBusMessage{}, TokenIdentity{}, err
	}
	if s.broker == nil {
		return ServiceBusMessage{}, TokenIdentity{}, ErrServiceBusBrokerUnavailable
	}
	msg := req.Message
	msg.Properties = cloneAzureStringMap(msg.Properties)
	if strings.TrimSpace(msg.MessageID) == "" {
		msg.MessageID = NewRequestID()
	}
	if strings.TrimSpace(req.Queue) != "" {
		queue, err := s.broker.Queue(ctx, ns, entity)
		if err != nil {
			return ServiceBusMessage{}, identity, sanitizeServiceBusBrokerError(err)
		}
		sent, err := queue.Send(ctx, msg)
		if err != nil {
			return ServiceBusMessage{}, identity, sanitizeServiceBusBrokerError(err)
		}
		return sent, identity, nil
	}
	topic, err := s.broker.Topic(ctx, ns, entity)
	if err != nil {
		return ServiceBusMessage{}, identity, sanitizeServiceBusBrokerError(err)
	}
	sent, err := topic.Publish(ctx, msg)
	if err != nil {
		return ServiceBusMessage{}, identity, sanitizeServiceBusBrokerError(err)
	}
	return sent, identity, nil
}

// Receive receives or peeks messages from a queue or topic subscription.
func (s *ServiceBusService) Receive(ctx context.Context, rawToken string, req ServiceBusReceiveRequest) ([]ServiceBusMessage, TokenIdentity, error) {
	if s == nil || s.gateway == nil {
		return nil, TokenIdentity{}, ErrTokenVerifierMissing
	}
	ns, entity, sub, err := validateServiceBusTarget(req.Namespace, req.Queue, req.Topic, req.Subscription, req.Topic != "")
	if err != nil {
		return nil, TokenIdentity{}, err
	}
	op := ServiceBusOperationReceive
	if req.Peek {
		op = ServiceBusOperationPeek
	}
	identity, err := s.gateway.Authenticate(ctx, rawToken, op)
	if err != nil {
		return nil, TokenIdentity{}, err
	}
	if s.broker == nil {
		return nil, TokenIdentity{}, ErrServiceBusBrokerUnavailable
	}
	opts := ServiceBusReceiveOptions{MaxMessages: req.MaxMessages, Peek: req.Peek}
	if opts.MaxMessages <= 0 {
		opts.MaxMessages = 1
	}
	if req.Queue != "" {
		queue, err := s.broker.Queue(ctx, ns, entity)
		if err != nil {
			return nil, identity, sanitizeServiceBusBrokerError(err)
		}
		msgs, err := queue.Receive(ctx, opts)
		if err != nil {
			return nil, identity, sanitizeServiceBusBrokerError(err)
		}
		return msgs, identity, nil
	}
	topic, err := s.broker.Topic(ctx, ns, entity)
	if err != nil {
		return nil, identity, sanitizeServiceBusBrokerError(err)
	}
	msgs, err := topic.Receive(ctx, sub, opts)
	if err != nil {
		return nil, identity, sanitizeServiceBusBrokerError(err)
	}
	return msgs, identity, nil
}

// Settle applies complete, abandon or deadletter to a locked message.
func (s *ServiceBusService) Settle(ctx context.Context, rawToken string, req ServiceBusSettleRequest) (TokenIdentity, error) {
	if s == nil || s.gateway == nil {
		return TokenIdentity{}, ErrTokenVerifierMissing
	}
	action, err := ParseServiceBusSettleAction(string(req.Action))
	if err != nil {
		return TokenIdentity{}, err
	}
	ns, entity, sub, err := validateServiceBusTarget(req.Namespace, req.Queue, req.Topic, req.Subscription, req.Topic != "")
	if err != nil {
		return TokenIdentity{}, err
	}
	lockToken := strings.TrimSpace(req.LockToken)
	if lockToken == "" {
		return TokenIdentity{}, ErrServiceBusLockTokenInvalid
	}
	var op ServiceBusOperation
	switch action {
	case ServiceBusSettleComplete:
		op = ServiceBusOperationComplete
	case ServiceBusSettleAbandon:
		op = ServiceBusOperationAbandon
	case ServiceBusSettleDeadLetter:
		op = ServiceBusOperationDeadLetter
	}
	identity, err := s.gateway.Authenticate(ctx, rawToken, op)
	if err != nil {
		return TokenIdentity{}, err
	}
	if s.broker == nil {
		return TokenIdentity{}, ErrServiceBusBrokerUnavailable
	}
	cmd := ServiceBusSettleCommand{LockToken: lockToken, Action: action, DeadLetterReason: strings.TrimSpace(req.DeadLetterReason)}
	if req.Queue != "" {
		queue, err := s.broker.Queue(ctx, ns, entity)
		if err != nil {
			return identity, sanitizeServiceBusBrokerError(err)
		}
		if err := queue.Settle(ctx, cmd); err != nil {
			return identity, sanitizeServiceBusBrokerError(err)
		}
		return identity, nil
	}
	topic, err := s.broker.Topic(ctx, ns, entity)
	if err != nil {
		return identity, sanitizeServiceBusBrokerError(err)
	}
	if err := topic.Settle(ctx, sub, cmd); err != nil {
		return identity, sanitizeServiceBusBrokerError(err)
	}
	return identity, nil
}

func sanitizeServiceBusBrokerError(err error) error {
	for _, sentinel := range []error{
		ErrServiceBusQueueNotFound, ErrServiceBusTopicNotFound, ErrServiceBusSubscriptionNotFound,
		ErrServiceBusEntityExists, ErrServiceBusMessageNotFound, ErrServiceBusLockTokenInvalid,
		ErrServiceBusInvalidRequest, ErrServiceBusOperationUnsupported,
	} {
		if errors.Is(err, sentinel) {
			return sentinel
		}
	}
	return fmt.Errorf("%w", ErrServiceBusInvalidRequest)
}
