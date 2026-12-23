package cloudcompat

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/rbac"
)

// Messaging compatibility layer.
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
// rejected with ErrMessagingOperationUnsupported. The broker/queue/topic
// interfaces are injectable so production can delegate to the Artemis
// adapter while tests use deterministic fakes. No raw token is ever returned
// in errors or identity values.

// AudienceMessagingEvents is the secondary messaging token audience.
const AudienceMessagingEvents = "https://eventhubs.azure.net"

const MessagingDefaultHostSuffix = "servicebus.windows.net"

var (
	ErrMessagingInvalidRequest       = errors.New("cloudcompat: invalid messaging request")
	ErrMessagingOperationUnsupported = errors.New("cloudcompat: messaging operation is not supported")
	ErrMessagingBrokerUnavailable    = errors.New("cloudcompat: messaging broker is not configured")
	ErrMessagingAdminUnavailable     = errors.New("cloudcompat: messaging administrator is not configured")
	ErrMessagingQueueNotFound        = errors.New("cloudcompat: messaging queue not found")
	ErrMessagingTopicNotFound        = errors.New("cloudcompat: messaging topic not found")
	ErrMessagingSubscriptionNotFound = errors.New("cloudcompat: messaging subscription not found")
	ErrMessagingEntityExists         = errors.New("cloudcompat: messaging entity already exists")
	ErrMessagingMessageNotFound      = errors.New("cloudcompat: messaging message not found")
	ErrMessagingLockTokenInvalid     = errors.New("cloudcompat: messaging lock token is invalid")
	ErrCBSTokenType                  = errors.New("cloudcompat: unsupported CBS token type")
	ErrCBSAudience                   = errors.New("cloudcompat: CBS audience is not accepted")
)

// MessagingOperation identifies an allowed runtime or management operation.
type MessagingOperation string

const (
	MessagingOperationSend         MessagingOperation = "send"
	MessagingOperationPublish      MessagingOperation = "publish"
	MessagingOperationReceive      MessagingOperation = "receive"
	MessagingOperationPeek         MessagingOperation = "peek"
	MessagingOperationComplete     MessagingOperation = "complete"
	MessagingOperationAbandon      MessagingOperation = "abandon"
	MessagingOperationDeadLetter   MessagingOperation = "deadletter"
	MessagingOperationManage       MessagingOperation = "manage"
	MessagingOperationManageRead   MessagingOperation = "manage-read"
	MessagingOperationManageWrite  MessagingOperation = "manage-write"
	MessagingOperationManageDelete MessagingOperation = "manage-delete"
)

// MessagingSupportedOperations documents the operations understood by the
// Cloud compatibility layer. Any value not represented here is refused.
var MessagingSupportedOperations = []string{
	string(MessagingOperationSend),
	string(MessagingOperationPublish),
	string(MessagingOperationReceive),
	string(MessagingOperationPeek),
	string(MessagingOperationComplete),
	string(MessagingOperationAbandon),
	string(MessagingOperationDeadLetter),
	string(MessagingOperationManage),
	string(MessagingOperationManageRead),
	string(MessagingOperationManageWrite),
	string(MessagingOperationManageDelete),
}

// SupportedMessagingOperations returns a copy of the supported operation
// matrix for documentation endpoints and diagnostics.
func SupportedMessagingOperations() []string {
	return append([]string(nil), MessagingSupportedOperations...)
}

// ParseMessagingOperation normalizes an operation name and rejects anything
// outside the supported matrix.
func ParseMessagingOperation(raw string) (MessagingOperation, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	norm = strings.ReplaceAll(norm, "_", "-")
	switch norm {
	case "send", "publish", "receive", "peek", "complete", "abandon", "deadletter", "dead-letter",
		"manage", "manage-read", "manage-write", "manage-delete":
		if norm == "dead-letter" {
			norm = "deadletter"
		}
		return MessagingOperation(norm), nil
	default:
		return "", fmt.Errorf("%w: %q", ErrMessagingOperationUnsupported, raw)
	}
}

// Permission maps an operation to the MiniCloud RBAC action carried by the
// messaging scope mapping.
func (op MessagingOperation) Permission() (string, error) {
	parsed, err := ParseMessagingOperation(string(op))
	if err != nil {
		return "", err
	}
	switch parsed {
	case MessagingOperationSend, MessagingOperationPublish, MessagingOperationManageWrite:
		return string(rbac.ActionResourcesWrite), nil
	case MessagingOperationReceive, MessagingOperationPeek, MessagingOperationManageRead:
		return string(rbac.ActionResourcesRead), nil
	default:
		return string(rbac.ActionResourcesAction), nil
	}
}

// ParseMessagingSettleAction validates a settlement action.
func ParseMessagingSettleAction(raw string) (MessagingSettleAction, error) {
	switch strings.ToLower(strings.TrimSpace(string(raw))) {
	case "complete":
		return MessagingSettleComplete, nil
	case "abandon":
		return MessagingSettleAbandon, nil
	case "deadletter", "dead-letter":
		return MessagingSettleDeadLetter, nil
	default:
		return "", fmt.Errorf("%w: settle action %q", ErrMessagingOperationUnsupported, raw)
	}
}

// MessagingMessage is the JSON/HTTP representation of an AMQP message body
// and application properties. Sensitive message data is never logged by this
// package.
type MessagingMessage struct {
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

// MessagingReceiveOptions controls a receive/peek operation.
type MessagingReceiveOptions struct {
	MaxMessages int
	Peek        bool
}

// MessagingSettleAction is complete, abandon or deadletter.
type MessagingSettleAction string

const (
	MessagingSettleComplete   MessagingSettleAction = "complete"
	MessagingSettleAbandon    MessagingSettleAction = "abandon"
	MessagingSettleDeadLetter MessagingSettleAction = "deadletter"
)

// MessagingSettleCommand carries settlement data to a queue or topic.
type MessagingSettleCommand struct {
	LockToken        string
	Action           MessagingSettleAction
	DeadLetterReason string
}

// MessagingQueue is the injectable queue runtime contract.
type MessagingQueue interface {
	Send(ctx context.Context, message MessagingMessage) (MessagingMessage, error)
	Receive(ctx context.Context, opts MessagingReceiveOptions) ([]MessagingMessage, error)
	Settle(ctx context.Context, cmd MessagingSettleCommand) error
}

// MessagingTopic is the injectable topic runtime contract. Subscriptions are
// addressed by name on receive/settle.
type MessagingTopic interface {
	Publish(ctx context.Context, message MessagingMessage) (MessagingMessage, error)
	Receive(ctx context.Context, subscription string, opts MessagingReceiveOptions) ([]MessagingMessage, error)
	Settle(ctx context.Context, subscription string, cmd MessagingSettleCommand) error
}

// MessagingBroker opens queue/topic runtime handles for a namespace. In
// production this is implemented by the Artemis adapter.
type MessagingBroker interface {
	Queue(ctx context.Context, namespace, name string) (MessagingQueue, error)
	Topic(ctx context.Context, namespace, name string) (MessagingTopic, error)
}

// MessagingListOptions controls management list pagination.
type MessagingListOptions struct {
	Top       int
	SkipToken string
}

// MessagingQueueInfo is the management projection of a queue.
type MessagingQueueInfo struct {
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

// MessagingTopicInfo is the management projection of a topic/event hub.
type MessagingTopicInfo struct {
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

// MessagingSubscriptionInfo is the management projection of a subscription
// for the subscription destination.
type MessagingSubscriptionInfo struct {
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

// MessagingAdministrator is the injectable management contract for queues,
// topics and subscriptions.
type MessagingAdministrator interface {
	CreateOrUpdateQueue(ctx context.Context, info MessagingQueueInfo) (MessagingQueueInfo, error)
	GetQueue(ctx context.Context, namespace, name string) (MessagingQueueInfo, error)
	ListQueues(ctx context.Context, namespace string, opts MessagingListOptions) ([]MessagingQueueInfo, string, error)
	DeleteQueue(ctx context.Context, namespace, name string) error

	CreateOrUpdateTopic(ctx context.Context, info MessagingTopicInfo) (MessagingTopicInfo, error)
	GetTopic(ctx context.Context, namespace, name string) (MessagingTopicInfo, error)
	ListTopics(ctx context.Context, namespace string, opts MessagingListOptions) ([]MessagingTopicInfo, string, error)
	DeleteTopic(ctx context.Context, namespace, name string) error

	CreateOrUpdateSubscription(ctx context.Context, info MessagingSubscriptionInfo) (MessagingSubscriptionInfo, error)
	GetSubscription(ctx context.Context, namespace, topic, name string) (MessagingSubscriptionInfo, error)
	ListSubscriptions(ctx context.Context, namespace, topic string, opts MessagingListOptions) ([]MessagingSubscriptionInfo, string, error)
	DeleteSubscription(ctx context.Context, namespace, topic, name string) error
}

// MessagingTokenGatewayConfig configures MessagingTokenGateway.
type MessagingTokenGatewayConfig struct {
	// Verifier is required.
	Verifier TokenVerifier
	// Now defaults to time.Now.
	Now func() time.Time
	// ClockSkew is optional leeway applied to nbf/exp.
	ClockSkew time.Duration
	// Audiences accepted for messaging tokens. Empty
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

// MessagingTokenGateway validates MSI/SPN JWTs and CBS put-token requests for
// messaging scope. It reuses the shared TokenVerifier and returns a
// sanitized TokenIdentity.
type MessagingTokenGateway struct {
	cfg       MessagingTokenGatewayConfig
	audiences map[string]ScopeMapping
	suffixes  []string
}

// NewMessagingTokenGateway creates a messaging token gateway.
func NewMessagingTokenGateway(cfg MessagingTokenGatewayConfig) (*MessagingTokenGateway, error) {
	if cfg.Verifier == nil {
		return nil, ErrTokenVerifierMissing
	}
	rawAudiences := cfg.Audiences
	if len(rawAudiences) == 0 {
		rawAudiences = []string{AudienceMessaging, AudienceMessagingEvents}
	}
	mappings := make(map[string]ScopeMapping, len(rawAudiences))
	for _, raw := range rawAudiences {
		audience, err := normalizeMessagingAudience(raw)
		if err != nil {
			return nil, err
		}
		if _, exists := mappings[audience]; !exists {
			mappings[audience] = messagingScopeMapping(audience)
		}
	}
	suffixes := make([]string, 0, len(cfg.HostSuffixes))
	rawSuffixes := cfg.HostSuffixes
	if len(rawSuffixes) == 0 {
		rawSuffixes = []string{MessagingDefaultHostSuffix}
	}
	for _, raw := range rawSuffixes {
		suffix := strings.ToLower(strings.Trim(strings.TrimSpace(raw), "."))
		if suffix == "" {
			return nil, fmt.Errorf("%w: invalid host suffix", ErrCBSAudience)
		}
		suffixes = append(suffixes, suffix)
	}
	return &MessagingTokenGateway{cfg: cfg, audiences: mappings, suffixes: suffixes}, nil
}

func normalizeMessagingAudience(raw string) (string, error) {
	norm, err := NormalizeScope(raw)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(norm, "/.default"), nil
}

func messagingScopeMapping(audience string) ScopeMapping {
	return mappingFor(audience, ServiceMessaging,
		string(rbac.ActionResourcesRead),
		string(rbac.ActionResourcesWrite),
		string(rbac.ActionResourcesAction),
	)
}

func (g *MessagingTokenGateway) authorizeScope(claims TokenClaims, permission string) (ScopeMapping, error) {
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
			audience, normErr := normalizeMessagingAudience(candidate)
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
		if !mapping.AllowsService(ServiceMessaging) {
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
func (g *MessagingTokenGateway) Authenticate(ctx context.Context, rawToken string, operation MessagingOperation) (TokenIdentity, error) {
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
// non-empty. It always requires a messaging service scope.
func (g *MessagingTokenGateway) AuthenticatePermission(ctx context.Context, rawToken, permission string) (TokenIdentity, error) {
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

// MessagingCBSPutTokenRequest represents an AMQP CBS put-token request.
type MessagingCBSPutTokenRequest struct {
	Namespace string `json:"namespace,omitempty"`
	Audience  string `json:"audience"`
	TokenType string `json:"tokenType"`
	Token     string `json:"token"`
}

// ValidateCBSAudience validates an AMQP/CBS put-token audience against the
// configured host suffix and expected namespace. It returns a normalized
// audience suitable for diagnostics (never containing token material).
func (g *MessagingTokenGateway) ValidateCBSAudience(audience, namespace string) (string, error) {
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
	if !matched || !validMessagingNamespace(nsPart) {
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

func validMessagingNamespace(ns string) bool {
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
// bound audience and a messaging service scope).
func (g *MessagingTokenGateway) AuthenticateCBS(ctx context.Context, req MessagingCBSPutTokenRequest) (TokenIdentity, error) {
	return g.AuthenticateCBSOperation(ctx, req, "")
}

// AuthenticateCBSOperation validates a CBS put-token request and, when
// operation is non-empty, enforces the operation's scope permission.
func (g *MessagingTokenGateway) AuthenticateCBSOperation(ctx context.Context, req MessagingCBSPutTokenRequest, operation MessagingOperation) (TokenIdentity, error) {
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

// MessagingSendRequest addresses exactly one queue or topic.
type MessagingSendRequest struct {
	Namespace string
	Queue     string
	Topic     string
	Message   MessagingMessage
}

// MessagingReceiveRequest addresses a queue or a topic subscription.
type MessagingReceiveRequest struct {
	Namespace    string
	Queue        string
	Topic        string
	Subscription string
	MaxMessages  int
	Peek         bool
}

// MessagingSettleRequest settles a locked message.
type MessagingSettleRequest struct {
	Namespace        string
	Queue            string
	Topic            string
	Subscription     string
	LockToken        string
	Action           MessagingSettleAction
	DeadLetterReason string
}

// MessagingServiceConfig configures the runtime service facade.
type MessagingServiceConfig struct {
	Gateway       *MessagingTokenGateway
	Verifier      TokenVerifier
	Now           func() time.Time
	ClockSkew     time.Duration
	Namespace     string
	Broker        MessagingBroker
	Administrator MessagingAdministrator
}

// MessagingService binds token validation to injectable broker and management
// adapters. It is a convenience facade for HTTP handlers and Artemis wiring.
type MessagingService struct {
	gateway *MessagingTokenGateway
	broker  MessagingBroker
	admin   MessagingAdministrator
}

// NewMessagingService creates a runtime/management facade.
func NewMessagingService(cfg MessagingServiceConfig) (*MessagingService, error) {
	gateway := cfg.Gateway
	if gateway == nil {
		var err error
		gateway, err = NewMessagingTokenGateway(MessagingTokenGatewayConfig{
			Verifier:  cfg.Verifier,
			Now:       cfg.Now,
			ClockSkew: cfg.ClockSkew,
			Namespace: cfg.Namespace,
		})
		if err != nil {
			return nil, err
		}
	}
	return &MessagingService{gateway: gateway, broker: cfg.Broker, admin: cfg.Administrator}, nil
}

func normalizeMessagingEntityName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || len(name) > 260 || strings.ContainsAny(name, "/\\?# \t\r\n") {
		return "", fmt.Errorf("%w: invalid entity name", ErrMessagingInvalidRequest)
	}
	return name, nil
}

func validateMessagingTarget(namespace, queue, topic, subscription string, requireSubscription bool) (string, string, string, error) {
	ns, err := normalizeMessagingEntityName(namespace)
	if err != nil {
		return "", "", "", err
	}
	queue = strings.TrimSpace(queue)
	topic = strings.TrimSpace(topic)
	if (queue == "") == (topic == "") {
		return "", "", "", fmt.Errorf("%w: exactly one of queue or topic is required", ErrMessagingInvalidRequest)
	}
	if queue != "" {
		name, err := normalizeMessagingEntityName(queue)
		if err != nil {
			return "", "", "", err
		}
		if requireSubscription && strings.TrimSpace(subscription) != "" {
			return "", "", "", fmt.Errorf("%w: subscription is not valid for a queue", ErrMessagingInvalidRequest)
		}
		return ns, name, "", nil
	}
	name, err := normalizeMessagingEntityName(topic)
	if err != nil {
		return "", "", "", err
	}
	sub := strings.TrimSpace(subscription)
	if requireSubscription {
		sub, err = normalizeMessagingEntityName(sub)
		if err != nil {
			return "", "", "", fmt.Errorf("%w: subscription name is required", ErrMessagingInvalidRequest)
		}
	} else if sub != "" {
		return "", "", "", fmt.Errorf("%w: subscription is not valid for publishing", ErrMessagingInvalidRequest)
	}
	return ns, name, sub, nil
}

// AuthorizeOperation validates a token for operation without touching broker
// or administrator adapters. HTTP handlers can call this before CRUD calls.
func (s *MessagingService) AuthorizeOperation(ctx context.Context, rawToken string, operation MessagingOperation) (TokenIdentity, error) {
	if s == nil || s.gateway == nil {
		return TokenIdentity{}, ErrTokenVerifierMissing
	}
	return s.gateway.Authenticate(ctx, rawToken, operation)
}

// Send publishes/sends one message to a queue or topic.
func (s *MessagingService) Send(ctx context.Context, rawToken string, req MessagingSendRequest) (MessagingMessage, TokenIdentity, error) {
	if s == nil || s.gateway == nil {
		return MessagingMessage{}, TokenIdentity{}, ErrTokenVerifierMissing
	}
	ns, entity, _, err := validateMessagingTarget(req.Namespace, req.Queue, req.Topic, "", false)
	if err != nil {
		return MessagingMessage{}, TokenIdentity{}, err
	}
	op := MessagingOperationSend
	if req.Topic != "" {
		op = MessagingOperationPublish
	}
	identity, err := s.gateway.Authenticate(ctx, rawToken, op)
	if err != nil {
		return MessagingMessage{}, TokenIdentity{}, err
	}
	if s.broker == nil {
		return MessagingMessage{}, TokenIdentity{}, ErrMessagingBrokerUnavailable
	}
	msg := req.Message
	msg.Properties = cloneCloudStringMap(msg.Properties)
	if strings.TrimSpace(msg.MessageID) == "" {
		msg.MessageID = NewRequestID()
	}
	if strings.TrimSpace(req.Queue) != "" {
		queue, err := s.broker.Queue(ctx, ns, entity)
		if err != nil {
			return MessagingMessage{}, identity, sanitizeMessagingBrokerError(err)
		}
		sent, err := queue.Send(ctx, msg)
		if err != nil {
			return MessagingMessage{}, identity, sanitizeMessagingBrokerError(err)
		}
		return sent, identity, nil
	}
	topic, err := s.broker.Topic(ctx, ns, entity)
	if err != nil {
		return MessagingMessage{}, identity, sanitizeMessagingBrokerError(err)
	}
	sent, err := topic.Publish(ctx, msg)
	if err != nil {
		return MessagingMessage{}, identity, sanitizeMessagingBrokerError(err)
	}
	return sent, identity, nil
}

// Receive receives or peeks messages from a queue or topic subscription.
func (s *MessagingService) Receive(ctx context.Context, rawToken string, req MessagingReceiveRequest) ([]MessagingMessage, TokenIdentity, error) {
	if s == nil || s.gateway == nil {
		return nil, TokenIdentity{}, ErrTokenVerifierMissing
	}
	ns, entity, sub, err := validateMessagingTarget(req.Namespace, req.Queue, req.Topic, req.Subscription, req.Topic != "")
	if err != nil {
		return nil, TokenIdentity{}, err
	}
	op := MessagingOperationReceive
	if req.Peek {
		op = MessagingOperationPeek
	}
	identity, err := s.gateway.Authenticate(ctx, rawToken, op)
	if err != nil {
		return nil, TokenIdentity{}, err
	}
	if s.broker == nil {
		return nil, TokenIdentity{}, ErrMessagingBrokerUnavailable
	}
	opts := MessagingReceiveOptions{MaxMessages: req.MaxMessages, Peek: req.Peek}
	if opts.MaxMessages <= 0 {
		opts.MaxMessages = 1
	}
	if req.Queue != "" {
		queue, err := s.broker.Queue(ctx, ns, entity)
		if err != nil {
			return nil, identity, sanitizeMessagingBrokerError(err)
		}
		msgs, err := queue.Receive(ctx, opts)
		if err != nil {
			return nil, identity, sanitizeMessagingBrokerError(err)
		}
		return msgs, identity, nil
	}
	topic, err := s.broker.Topic(ctx, ns, entity)
	if err != nil {
		return nil, identity, sanitizeMessagingBrokerError(err)
	}
	msgs, err := topic.Receive(ctx, sub, opts)
	if err != nil {
		return nil, identity, sanitizeMessagingBrokerError(err)
	}
	return msgs, identity, nil
}

// Settle applies complete, abandon or deadletter to a locked message.
func (s *MessagingService) Settle(ctx context.Context, rawToken string, req MessagingSettleRequest) (TokenIdentity, error) {
	if s == nil || s.gateway == nil {
		return TokenIdentity{}, ErrTokenVerifierMissing
	}
	action, err := ParseMessagingSettleAction(string(req.Action))
	if err != nil {
		return TokenIdentity{}, err
	}
	ns, entity, sub, err := validateMessagingTarget(req.Namespace, req.Queue, req.Topic, req.Subscription, req.Topic != "")
	if err != nil {
		return TokenIdentity{}, err
	}
	lockToken := strings.TrimSpace(req.LockToken)
	if lockToken == "" {
		return TokenIdentity{}, ErrMessagingLockTokenInvalid
	}
	var op MessagingOperation
	switch action {
	case MessagingSettleComplete:
		op = MessagingOperationComplete
	case MessagingSettleAbandon:
		op = MessagingOperationAbandon
	case MessagingSettleDeadLetter:
		op = MessagingOperationDeadLetter
	}
	identity, err := s.gateway.Authenticate(ctx, rawToken, op)
	if err != nil {
		return TokenIdentity{}, err
	}
	if s.broker == nil {
		return TokenIdentity{}, ErrMessagingBrokerUnavailable
	}
	cmd := MessagingSettleCommand{LockToken: lockToken, Action: action, DeadLetterReason: strings.TrimSpace(req.DeadLetterReason)}
	if req.Queue != "" {
		queue, err := s.broker.Queue(ctx, ns, entity)
		if err != nil {
			return identity, sanitizeMessagingBrokerError(err)
		}
		if err := queue.Settle(ctx, cmd); err != nil {
			return identity, sanitizeMessagingBrokerError(err)
		}
		return identity, nil
	}
	topic, err := s.broker.Topic(ctx, ns, entity)
	if err != nil {
		return identity, sanitizeMessagingBrokerError(err)
	}
	if err := topic.Settle(ctx, sub, cmd); err != nil {
		return identity, sanitizeMessagingBrokerError(err)
	}
	return identity, nil
}

func sanitizeMessagingBrokerError(err error) error {
	for _, sentinel := range []error{
		ErrMessagingQueueNotFound, ErrMessagingTopicNotFound, ErrMessagingSubscriptionNotFound,
		ErrMessagingEntityExists, ErrMessagingMessageNotFound, ErrMessagingLockTokenInvalid,
		ErrMessagingInvalidRequest, ErrMessagingOperationUnsupported,
	} {
		if errors.Is(err, sentinel) {
			return sentinel
		}
	}
	return fmt.Errorf("%w", ErrMessagingInvalidRequest)
}
