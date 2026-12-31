package providers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/domain"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

// Messaging runtime and management adapter backed by the
// existing MiniCloud messaging/broker (ActiveMQ Artemis) provider.
//
// Queue and topic create/delete operations are delegated to the typed
// messaging-admin commands already exposed by the messaging provider through
// its adminFactory (EnsureQueue/DeleteQueue/EnsureTopic/DeleteTopic). The
// current messaging-admin command set does not expose subscriptions, message
// send/receive/peek or settlement, and MiniCloud does not embed an AMQP 1.0
// wire client for Artemis. The adapter therefore keeps subscription metadata
// and per-namespace message mailboxes in process memory, shared by every queue
// and topic handle created by the same backend instance.
//
// This in-memory mailbox is an explicit development fallback and injectable
// seam, not a durable broker: it is process-local, lost on restart and is not
// visible to native Artemis AMQP/JMS/MQTT clients. Production callers must
// configure AdminProvider (see Server.AttachMessagingArtemis) and should
// replace the mailbox with a real Artemis transport when one is available.
// Never enable AllowMemoryFallback implicitly in production.

var ErrMessagingArtemisUnavailable = errors.New("providers: messaging Artemis engine is not configured")

type messagingTenantContextKey struct{}

// WithMessagingTenant scopes messaging namespace resolution and in-memory
// queue/topic/mailbox state to a single tenant. Handlers must attach the
// authenticated principal tenant before calling the backend.
func WithMessagingTenant(ctx context.Context, tenantUID string) context.Context {
	return context.WithValue(ctx, messagingTenantContextKey{}, strings.TrimSpace(tenantUID))
}

// MessagingTenantFromContext returns the tenant bound to ctx, if any.
func MessagingTenantFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	tenantUID, _ := ctx.Value(messagingTenantContextKey{}).(string)
	return strings.TrimSpace(tenantUID)
}

func messagingNamespaceKey(ctx context.Context, namespace string) string {
	if tenantUID := MessagingTenantFromContext(ctx); tenantUID != "" {
		return tenantUID + "\x00" + namespace
	}
	return namespace
}

const (
	defaultMessagingLockDuration = 30 * time.Second
	defaultMessagingPageSize     = 100
)

func messagingArtemisAdminUnavailable() error {
	return fmt.Errorf("%w: %w", cloudcompat.ErrMessagingAdminUnavailable, ErrMessagingArtemisUnavailable)
}

func messagingArtemisBrokerUnavailable() error {
	return fmt.Errorf("%w: %w", cloudcompat.ErrMessagingBrokerUnavailable, ErrMessagingArtemisUnavailable)
}

// MessagingArtemisAdmin is the subset of message-broker administration used
// by the Cloud compatibility adapter. Implementations must send secrets only
// through messaging-admin environment variables/stdin and must never leak
// command output containing credentials in returned errors.
type MessagingArtemisAdmin interface {
	EnsureQueue(ctx context.Context, name string) error
	DeleteQueue(ctx context.Context, name string) error
	EnsureTopic(ctx context.Context, name string) error
	DeleteTopic(ctx context.Context, name string) error
}

// MessagingArtemisAdminProvider resolves the Artemis administration adapter
// for a messaging namespace. It returns an error when the namespace
// has no configured messaging/broker resource.
type MessagingArtemisAdminProvider func(ctx context.Context, namespace string) (MessagingArtemisAdmin, error)

// MessagingArtemisAdminSource is implemented by the messaging/broker provider
// so the server can open namespace-scoped admin adapters without importing
// private messaging provider types.
type MessagingArtemisAdminSource interface {
	OpenMessagingArtemisAdmin(ctx context.Context, resource domain.Resource) (MessagingArtemisAdmin, error)
}

type messagingAdminBridge struct {
	admin messagingAdmin
}

func (b *messagingAdminBridge) EnsureQueue(ctx context.Context, name string) error {
	return b.admin.EnsureQueue(ctx, messagingDestinationDecl{Name: name, Durable: true})
}

func (b *messagingAdminBridge) DeleteQueue(ctx context.Context, name string) error {
	return b.admin.DeleteQueue(ctx, name)
}

func (b *messagingAdminBridge) EnsureTopic(ctx context.Context, name string) error {
	return b.admin.EnsureTopic(ctx, messagingDestinationDecl{Name: name, Durable: true})
}

func (b *messagingAdminBridge) DeleteTopic(ctx context.Context, name string) error {
	return b.admin.DeleteTopic(ctx, name)
}

var _ MessagingArtemisAdminSource = (*messagingProvider)(nil)

// OpenMessagingArtemisAdmin opens the typed messaging-admin adapter for a
// messaging/broker resource. It refuses runtimes that cannot execute commands
// unless an injected adminFactory provides an adapter. Raw provider errors are
// replaced by a sanitized availability error so credentials or command output
// cannot escape into Cloud HTTP responses.
func (p *messagingProvider) OpenMessagingArtemisAdmin(ctx context.Context, r domain.Resource) (MessagingArtemisAdmin, error) {
	if p == nil || p.simpleProvider == nil {
		return nil, messagingArtemisAdminUnavailable()
	}
	factory := p.adminFactory
	if p.rt == nil && (factory == nil || reflect.ValueOf(factory).Pointer() == reflect.ValueOf(openMessagingAdmin).Pointer()) {
		return nil, messagingArtemisAdminUnavailable()
	}
	if _, ok := p.rt.(cloudruntime.Execer); !ok && (factory == nil || (p.rt != nil && reflect.ValueOf(factory).Pointer() == reflect.ValueOf(openMessagingAdmin).Pointer())) {
		return nil, messagingArtemisAdminUnavailable()
	}
	if factory == nil {
		factory = openMessagingAdmin
	}
	admin, err := factory(ctx, p.simpleProvider, r, r.Outputs)
	if err != nil || admin == nil {
		return nil, messagingArtemisAdminUnavailable()
	}
	return &messagingAdminBridge{admin: admin}, nil
}

// MessagingArtemisConsoleAdmin manages the Artemis web-console accounts of one
// messaging/broker resource. Implementations must send secrets only through
// messaging-admin environment variables/stdin and must never leak command
// output containing credentials in returned errors.
type MessagingArtemisConsoleAdmin interface {
	EnsureConsoleUser(ctx context.Context, username, password string) error
	DisableConsoleUser(ctx context.Context, username string) error
	DeleteConsoleUser(ctx context.Context, username string) error
}

// MessagingArtemisConsoleAdminSource is implemented by the messaging/broker
// provider so the server can open console-account administration without
// importing private messaging provider types.
type MessagingArtemisConsoleAdminSource interface {
	OpenMessagingArtemisConsoleAdmin(ctx context.Context, resource domain.Resource) (MessagingArtemisConsoleAdmin, error)
}

type messagingConsoleAdminBridge struct {
	admin messagingAdmin
}

func sanitizeMessagingConsoleError(err error) error {
	if err == nil {
		return nil
	}
	return messagingArtemisAdminUnavailable()
}

func (b *messagingConsoleAdminBridge) EnsureConsoleUser(ctx context.Context, username, password string) error {
	return sanitizeMessagingConsoleError(b.admin.EnsureConsoleUser(ctx, username, password))
}

func (b *messagingConsoleAdminBridge) DisableConsoleUser(ctx context.Context, username string) error {
	return sanitizeMessagingConsoleError(b.admin.DisableConsoleUser(ctx, username))
}

func (b *messagingConsoleAdminBridge) DeleteConsoleUser(ctx context.Context, username string) error {
	return sanitizeMessagingConsoleError(b.admin.DeleteConsoleUser(ctx, username))
}

var _ MessagingArtemisConsoleAdminSource = (*messagingProvider)(nil)

// OpenMessagingArtemisConsoleAdmin opens the typed console-account adapter for
// a messaging/broker resource. It mirrors OpenMessagingArtemisAdmin's
// availability guards and sanitizes raw provider errors so credentials or
// command output cannot escape into Cloud HTTP responses.
func (p *messagingProvider) OpenMessagingArtemisConsoleAdmin(ctx context.Context, r domain.Resource) (MessagingArtemisConsoleAdmin, error) {
	if p == nil || p.simpleProvider == nil {
		return nil, messagingArtemisAdminUnavailable()
	}
	factory := p.adminFactory
	if p.rt == nil && (factory == nil || reflect.ValueOf(factory).Pointer() == reflect.ValueOf(openMessagingAdmin).Pointer()) {
		return nil, messagingArtemisAdminUnavailable()
	}
	if _, ok := p.rt.(cloudruntime.Execer); !ok && (factory == nil || (p.rt != nil && reflect.ValueOf(factory).Pointer() == reflect.ValueOf(openMessagingAdmin).Pointer())) {
		return nil, messagingArtemisAdminUnavailable()
	}
	if factory == nil {
		factory = openMessagingAdmin
	}
	admin, err := factory(ctx, p.simpleProvider, r, r.Outputs)
	if err != nil || admin == nil {
		return nil, messagingArtemisAdminUnavailable()
	}
	return &messagingConsoleAdminBridge{admin: admin}, nil
}

// MessagingArtemisConfig configures a MessagingArtemisBackend.
type MessagingArtemisConfig struct {
	// AdminProvider is required in normal operation. It resolves the
	// messaging-admin adapter for a namespace.
	AdminProvider MessagingArtemisAdminProvider
	// AllowMemoryFallback explicitly enables the process-local development
	// fallback when AdminProvider is nil. Never enable this implicitly in
	// production: queue/topic metadata and messages are then not managed by
	// Artemis at all and are lost when the process exits.
	AllowMemoryFallback bool
	// Now overrides the clock used for timestamps and lock expiry.
	Now func() time.Time
	// LockDuration controls the receive lock lease. Defaults to 30 seconds.
	LockDuration time.Duration
}

// MessagingArtemisBackend implements cloudcompat.MessagingBroker and
// cloudcompat.MessagingAdministrator on top of the MiniCloud messaging/broker
// provider. State is isolated by namespace and protected by a mutex; queue and
// topic handles are thin views over the namespace state so sends, receives and
// settlement remain coherent across requests.
type MessagingArtemisBackend struct {
	adminProvider       MessagingArtemisAdminProvider
	allowMemoryFallback bool
	now                 func() time.Time
	lockDuration        time.Duration

	mu         sync.Mutex
	namespaces map[string]*messagingArtemisNamespace
	etag       uint64
}

var (
	_ cloudcompat.MessagingBroker        = (*MessagingArtemisBackend)(nil)
	_ cloudcompat.MessagingAdministrator = (*MessagingArtemisBackend)(nil)
)

// NewMessagingArtemisBackend creates the Artemis compatibility backend. It
// refuses to start without a configured engine (AdminProvider) unless the
// caller explicitly opts into the development memory fallback.
func NewMessagingArtemisBackend(cfg MessagingArtemisConfig) (*MessagingArtemisBackend, error) {
	if cfg.AdminProvider == nil && !cfg.AllowMemoryFallback {
		return nil, messagingArtemisAdminUnavailable()
	}
	return newMessagingArtemisBackend(cfg), nil
}

// NewMessagingArtemisMemoryBackend creates the explicit process-local
// development fallback with no messaging-admin commands. It is intended for
// tests and local development only; see the package-level limitations above.
func NewMessagingArtemisMemoryBackend(now func() time.Time) *MessagingArtemisBackend {
	return newMessagingArtemisBackend(MessagingArtemisConfig{
		AllowMemoryFallback: true,
		Now:                 now,
	})
}

func newMessagingArtemisBackend(cfg MessagingArtemisConfig) *MessagingArtemisBackend {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	lockDuration := cfg.LockDuration
	if lockDuration <= 0 {
		lockDuration = defaultMessagingLockDuration
	}
	return &MessagingArtemisBackend{
		adminProvider:       cfg.AdminProvider,
		allowMemoryFallback: cfg.AllowMemoryFallback,
		now:                 now,
		lockDuration:        lockDuration,
		namespaces:          map[string]*messagingArtemisNamespace{},
	}
}

type messagingArtemisNamespace struct {
	queues   map[string]*messagingArtemisQueue
	topics   map[string]*messagingArtemisTopic
	sequence int64
}

type messagingArtemisQueue struct {
	info    cloudcompat.MessagingQueueInfo
	mailbox messagingArtemisMailbox
}

type messagingArtemisTopic struct {
	info          cloudcompat.MessagingTopicInfo
	subscriptions map[string]*messagingArtemisSubscription
}

type messagingArtemisSubscription struct {
	info    cloudcompat.MessagingSubscriptionInfo
	mailbox messagingArtemisMailbox
}

type messagingArtemisMailbox struct {
	messages    []*messagingArtemisStoredMessage
	deadLetters []messagingArtemisDeadLetter
}

type messagingArtemisStoredMessage struct {
	message     cloudcompat.MessagingMessage
	locked      bool
	lockExpires time.Time
}

type messagingArtemisDeadLetter struct {
	message        cloudcompat.MessagingMessage
	reason         string
	deadLetteredAt time.Time
}

func validateMessagingArtemisName(kind, raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || len(name) > 260 || strings.ContainsAny(name, "/\\?# \t\r\n\x00") {
		return "", fmt.Errorf("%w: invalid %s name", cloudcompat.ErrMessagingInvalidRequest, kind)
	}
	return name, nil
}

func (b *MessagingArtemisBackend) requireAdmin(ctx context.Context, namespace string) (MessagingArtemisAdmin, error) {
	if b == nil {
		return nil, messagingArtemisAdminUnavailable()
	}
	if b.adminProvider == nil {
		if b.allowMemoryFallback {
			return nil, nil
		}
		return nil, messagingArtemisAdminUnavailable()
	}
	admin, err := b.adminProvider(ctx, namespace)
	if err != nil || admin == nil {
		// Deliberately drop the provider error: messaging-admin output may
		// contain credentials or command diagnostics.
		return nil, messagingArtemisAdminUnavailable()
	}
	return admin, nil
}

func (b *MessagingArtemisBackend) nextETagLocked() string {
	b.etag++
	return `"` + strconv.FormatUint(b.etag, 10) + `"`
}

func (b *MessagingArtemisBackend) namespaceLocked(name string) *messagingArtemisNamespace {
	ns := b.namespaces[name]
	if ns == nil {
		ns = &messagingArtemisNamespace{
			queues: map[string]*messagingArtemisQueue{},
			topics: map[string]*messagingArtemisTopic{},
		}
		b.namespaces[name] = ns
	}
	return ns
}

func cloneMessagingMessage(msg cloudcompat.MessagingMessage) cloudcompat.MessagingMessage {
	out := msg
	if msg.Properties != nil {
		out.Properties = make(map[string]string, len(msg.Properties))
		for k, v := range msg.Properties {
			out.Properties[k] = v
		}
	}
	if msg.LockedUntil != nil {
		t := *msg.LockedUntil
		out.LockedUntil = &t
	}
	return out
}

func (b *MessagingArtemisBackend) enqueuedMessageLocked(ns *messagingArtemisNamespace, msg cloudcompat.MessagingMessage) cloudcompat.MessagingMessage {
	out := cloneMessagingMessage(msg)
	if strings.TrimSpace(out.MessageID) == "" {
		out.MessageID = cloudcompat.NewRequestID()
	}
	out.EnqueuedTime = b.now().UTC()
	out.DeliveryCount = 0
	out.LockToken = ""
	out.LockedUntil = nil
	ns.sequence++
	out.SequenceNumber = ns.sequence
	return out
}

func newMessagingLockToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", errors.New("messaging lock token generation failed")
	}
	return hex.EncodeToString(raw[:]), nil
}

func (m *messagingArtemisMailbox) expireLocks(now time.Time) {
	for _, entry := range m.messages {
		if entry.locked && !now.Before(entry.lockExpires) {
			entry.locked = false
			entry.message.LockToken = ""
			entry.message.LockedUntil = nil
			entry.lockExpires = time.Time{}
		}
	}
}

func (b *MessagingArtemisBackend) receiveLocked(mailbox *messagingArtemisMailbox, opts cloudcompat.MessagingReceiveOptions) ([]cloudcompat.MessagingMessage, error) {
	maxMessages := opts.MaxMessages
	if maxMessages <= 0 {
		maxMessages = 1
	}
	now := b.now().UTC()
	mailbox.expireLocks(now)
	if opts.Peek {
		out := make([]cloudcompat.MessagingMessage, 0, min(maxMessages, len(mailbox.messages)))
		for _, entry := range mailbox.messages {
			if len(out) >= maxMessages {
				break
			}
			msg := cloneMessagingMessage(entry.message)
			// Never disclose another receiver's lock token through a peek.
			msg.LockToken = ""
			msg.LockedUntil = nil
			out = append(out, msg)
		}
		return out, nil
	}
	tokens := make([]string, 0, min(maxMessages, len(mailbox.messages)))
	for i := 0; i < maxMessages; i++ {
		token, err := newMessagingLockToken()
		if err != nil {
			return nil, err
		}
		tokens = append(tokens, token)
	}
	out := make([]cloudcompat.MessagingMessage, 0, len(tokens))
	used := 0
	for _, entry := range mailbox.messages {
		if len(out) >= maxMessages {
			break
		}
		if entry.locked {
			continue
		}
		entry.locked = true
		entry.lockExpires = now.Add(b.lockDuration)
		entry.message.DeliveryCount++
		entry.message.LockToken = tokens[used]
		used++
		lockedUntil := entry.lockExpires
		entry.message.LockedUntil = &lockedUntil
		out = append(out, cloneMessagingMessage(entry.message))
	}
	return out, nil
}

func (b *MessagingArtemisBackend) settleLocked(mailbox *messagingArtemisMailbox, cmd cloudcompat.MessagingSettleCommand) error {
	action, err := cloudcompat.ParseMessagingSettleAction(string(cmd.Action))
	if err != nil {
		return err
	}
	token := strings.TrimSpace(cmd.LockToken)
	if token == "" {
		return cloudcompat.ErrMessagingLockTokenInvalid
	}
	now := b.now().UTC()
	mailbox.expireLocks(now)
	index := -1
	for i, entry := range mailbox.messages {
		if entry.locked && entry.message.LockToken == token {
			index = i
			break
		}
	}
	if index < 0 {
		return cloudcompat.ErrMessagingLockTokenInvalid
	}
	entry := mailbox.messages[index]
	switch action {
	case cloudcompat.MessagingSettleComplete:
		mailbox.messages = append(mailbox.messages[:index], mailbox.messages[index+1:]...)
	case cloudcompat.MessagingSettleAbandon:
		entry.locked = false
		entry.lockExpires = time.Time{}
		entry.message.LockToken = ""
		entry.message.LockedUntil = nil
	case cloudcompat.MessagingSettleDeadLetter:
		mailbox.messages = append(mailbox.messages[:index], mailbox.messages[index+1:]...)
		dead := cloneMessagingMessage(entry.message)
		dead.LockToken = ""
		dead.LockedUntil = nil
		mailbox.deadLetters = append(mailbox.deadLetters, messagingArtemisDeadLetter{
			message:        dead,
			reason:         strings.TrimSpace(cmd.DeadLetterReason),
			deadLetteredAt: now,
		})
	}
	return nil
}

func paginateMessagingArtemis[T any](items []T, opts cloudcompat.MessagingListOptions) ([]T, string, error) {
	offset := 0
	if strings.TrimSpace(opts.SkipToken) != "" {
		parsed, err := strconv.Atoi(strings.TrimSpace(opts.SkipToken))
		if err != nil || parsed < 0 {
			return nil, "", cloudcompat.ErrMessagingInvalidRequest
		}
		offset = parsed
	}
	if opts.Top < 0 {
		return nil, "", cloudcompat.ErrMessagingInvalidRequest
	}
	top := opts.Top
	if top == 0 {
		top = defaultMessagingPageSize
	}
	if offset > len(items) {
		return nil, "", cloudcompat.ErrMessagingInvalidRequest
	}
	end := offset + top
	next := ""
	if end < len(items) {
		next = strconv.Itoa(end)
	} else {
		end = len(items)
	}
	out := make([]T, end-offset)
	copy(out, items[offset:end])
	return out, next, nil
}

func (b *MessagingArtemisBackend) queueInfoCopy(queue *messagingArtemisQueue) cloudcompat.MessagingQueueInfo {
	info := queue.info
	info.MessageCount = int64(len(queue.mailbox.messages))
	return info
}

func (b *MessagingArtemisBackend) topicInfoCopy(topic *messagingArtemisTopic) cloudcompat.MessagingTopicInfo {
	info := topic.info
	var count int64
	for _, sub := range topic.subscriptions {
		count += int64(len(sub.mailbox.messages))
	}
	info.MessageCount = count
	return info
}

func (b *MessagingArtemisBackend) subscriptionInfoCopy(sub *messagingArtemisSubscription) cloudcompat.MessagingSubscriptionInfo {
	info := sub.info
	info.MessageCount = int64(len(sub.mailbox.messages))
	return info
}

// CreateOrUpdateQueue provisions the queue through messaging-admin and records
// its Cloud management projection.
func (b *MessagingArtemisBackend) CreateOrUpdateQueue(ctx context.Context, info cloudcompat.MessagingQueueInfo) (cloudcompat.MessagingQueueInfo, error) {
	nsName, err := validateMessagingArtemisName("namespace", info.Namespace)
	if err != nil {
		return cloudcompat.MessagingQueueInfo{}, err
	}
	name, err := validateMessagingArtemisName("queue", info.Name)
	if err != nil {
		return cloudcompat.MessagingQueueInfo{}, err
	}
	admin, err := b.requireAdmin(ctx, nsName)
	if err != nil {
		return cloudcompat.MessagingQueueInfo{}, err
	}
	if admin != nil {
		if err := admin.EnsureQueue(ctx, name); err != nil {
			return cloudcompat.MessagingQueueInfo{}, messagingArtemisAdminUnavailable()
		}
	}
	now := b.now().UTC()
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaceLocked(messagingNamespaceKey(ctx, nsName))
	queue := ns.queues[name]
	if queue == nil {
		queue = &messagingArtemisQueue{}
		ns.queues[name] = queue
	}
	saved := info
	saved.Name = name
	saved.Namespace = nsName
	if strings.TrimSpace(saved.Status) == "" {
		saved.Status = "Active"
	}
	if queue.info.CreatedAt.IsZero() {
		saved.CreatedAt = now
	} else {
		saved.CreatedAt = queue.info.CreatedAt
	}
	saved.UpdatedAt = now
	saved.ETag = b.nextETagLocked()
	queue.info = saved
	return b.queueInfoCopy(queue), nil
}

// GetQueue returns the management projection for a queue.
func (b *MessagingArtemisBackend) GetQueue(ctx context.Context, namespace, name string) (cloudcompat.MessagingQueueInfo, error) {
	if b == nil {
		return cloudcompat.MessagingQueueInfo{}, messagingArtemisAdminUnavailable()
	}
	nsName, err := validateMessagingArtemisName("namespace", namespace)
	if err != nil {
		return cloudcompat.MessagingQueueInfo{}, err
	}
	queueName, err := validateMessagingArtemisName("queue", name)
	if err != nil {
		return cloudcompat.MessagingQueueInfo{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[messagingNamespaceKey(ctx, nsName)]
	if ns == nil || ns.queues[queueName] == nil {
		return cloudcompat.MessagingQueueInfo{}, cloudcompat.ErrMessagingQueueNotFound
	}
	return b.queueInfoCopy(ns.queues[queueName]), nil
}

// ListQueues lists queues for a namespace in deterministic name order.
func (b *MessagingArtemisBackend) ListQueues(ctx context.Context, namespace string, opts cloudcompat.MessagingListOptions) ([]cloudcompat.MessagingQueueInfo, string, error) {
	if b == nil {
		return nil, "", messagingArtemisAdminUnavailable()
	}
	nsName, err := validateMessagingArtemisName("namespace", namespace)
	if err != nil {
		return nil, "", err
	}
	b.mu.Lock()
	items := make([]cloudcompat.MessagingQueueInfo, 0)
	if ns := b.namespaces[messagingNamespaceKey(ctx, nsName)]; ns != nil {
		for _, queue := range ns.queues {
			items = append(items, b.queueInfoCopy(queue))
		}
	}
	b.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return paginateMessagingArtemis(items, opts)
}

// DeleteQueue removes the queue from messaging-admin and drops its mailbox.
func (b *MessagingArtemisBackend) DeleteQueue(ctx context.Context, namespace, name string) error {
	if b == nil {
		return messagingArtemisAdminUnavailable()
	}
	nsName, err := validateMessagingArtemisName("namespace", namespace)
	if err != nil {
		return err
	}
	queueName, err := validateMessagingArtemisName("queue", name)
	if err != nil {
		return err
	}
	nsKey := messagingNamespaceKey(ctx, nsName)
	b.mu.Lock()
	ns := b.namespaces[nsKey]
	if ns == nil || ns.queues[queueName] == nil {
		b.mu.Unlock()
		return cloudcompat.ErrMessagingQueueNotFound
	}
	b.mu.Unlock()
	admin, err := b.requireAdmin(ctx, nsName)
	if err != nil {
		return err
	}
	if admin != nil {
		if err := admin.DeleteQueue(ctx, queueName); err != nil {
			return messagingArtemisAdminUnavailable()
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if ns := b.namespaces[nsKey]; ns != nil {
		if _, ok := ns.queues[queueName]; !ok {
			return cloudcompat.ErrMessagingQueueNotFound
		}
		delete(ns.queues, queueName)
	}
	return nil
}

// CreateOrUpdateTopic provisions the topic through messaging-admin and records
// its management projection.
func (b *MessagingArtemisBackend) CreateOrUpdateTopic(ctx context.Context, info cloudcompat.MessagingTopicInfo) (cloudcompat.MessagingTopicInfo, error) {
	nsName, err := validateMessagingArtemisName("namespace", info.Namespace)
	if err != nil {
		return cloudcompat.MessagingTopicInfo{}, err
	}
	name, err := validateMessagingArtemisName("topic", info.Name)
	if err != nil {
		return cloudcompat.MessagingTopicInfo{}, err
	}
	admin, err := b.requireAdmin(ctx, nsName)
	if err != nil {
		return cloudcompat.MessagingTopicInfo{}, err
	}
	if admin != nil {
		if err := admin.EnsureTopic(ctx, name); err != nil {
			return cloudcompat.MessagingTopicInfo{}, messagingArtemisAdminUnavailable()
		}
	}
	now := b.now().UTC()
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaceLocked(messagingNamespaceKey(ctx, nsName))
	topic := ns.topics[name]
	if topic == nil {
		topic = &messagingArtemisTopic{subscriptions: map[string]*messagingArtemisSubscription{}}
		ns.topics[name] = topic
	}
	saved := info
	saved.Name = name
	saved.Namespace = nsName
	if strings.TrimSpace(saved.Status) == "" {
		saved.Status = "Active"
	}
	if topic.info.CreatedAt.IsZero() {
		saved.CreatedAt = now
	} else {
		saved.CreatedAt = topic.info.CreatedAt
	}
	saved.UpdatedAt = now
	saved.ETag = b.nextETagLocked()
	topic.info = saved
	return b.topicInfoCopy(topic), nil
}

// GetTopic returns the management projection for a topic.
func (b *MessagingArtemisBackend) GetTopic(ctx context.Context, namespace, name string) (cloudcompat.MessagingTopicInfo, error) {
	if b == nil {
		return cloudcompat.MessagingTopicInfo{}, messagingArtemisAdminUnavailable()
	}
	nsName, err := validateMessagingArtemisName("namespace", namespace)
	if err != nil {
		return cloudcompat.MessagingTopicInfo{}, err
	}
	topicName, err := validateMessagingArtemisName("topic", name)
	if err != nil {
		return cloudcompat.MessagingTopicInfo{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[messagingNamespaceKey(ctx, nsName)]
	if ns == nil || ns.topics[topicName] == nil {
		return cloudcompat.MessagingTopicInfo{}, cloudcompat.ErrMessagingTopicNotFound
	}
	return b.topicInfoCopy(ns.topics[topicName]), nil
}

// ListTopics lists topics for a namespace in deterministic name order.
func (b *MessagingArtemisBackend) ListTopics(ctx context.Context, namespace string, opts cloudcompat.MessagingListOptions) ([]cloudcompat.MessagingTopicInfo, string, error) {
	if b == nil {
		return nil, "", messagingArtemisAdminUnavailable()
	}
	nsName, err := validateMessagingArtemisName("namespace", namespace)
	if err != nil {
		return nil, "", err
	}
	b.mu.Lock()
	items := make([]cloudcompat.MessagingTopicInfo, 0)
	if ns := b.namespaces[messagingNamespaceKey(ctx, nsName)]; ns != nil {
		for _, topic := range ns.topics {
			items = append(items, b.topicInfoCopy(topic))
		}
	}
	b.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return paginateMessagingArtemis(items, opts)
}

// DeleteTopic removes the topic from messaging-admin and drops subscriptions.
func (b *MessagingArtemisBackend) DeleteTopic(ctx context.Context, namespace, name string) error {
	if b == nil {
		return messagingArtemisAdminUnavailable()
	}
	nsName, err := validateMessagingArtemisName("namespace", namespace)
	if err != nil {
		return err
	}
	topicName, err := validateMessagingArtemisName("topic", name)
	if err != nil {
		return err
	}
	nsKey := messagingNamespaceKey(ctx, nsName)
	b.mu.Lock()
	ns := b.namespaces[nsKey]
	if ns == nil || ns.topics[topicName] == nil {
		b.mu.Unlock()
		return cloudcompat.ErrMessagingTopicNotFound
	}
	b.mu.Unlock()
	admin, err := b.requireAdmin(ctx, nsName)
	if err != nil {
		return err
	}
	if admin != nil {
		if err := admin.DeleteTopic(ctx, topicName); err != nil {
			return messagingArtemisAdminUnavailable()
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if ns := b.namespaces[nsKey]; ns != nil {
		if _, ok := ns.topics[topicName]; !ok {
			return cloudcompat.ErrMessagingTopicNotFound
		}
		delete(ns.topics, topicName)
	}
	return nil
}

// CreateOrUpdateSubscription records subscriptions in the local management
// projection. The current messaging-admin command set has no subscription
// command, so this metadata lives in the process-local store.
func (b *MessagingArtemisBackend) CreateOrUpdateSubscription(ctx context.Context, info cloudcompat.MessagingSubscriptionInfo) (cloudcompat.MessagingSubscriptionInfo, error) {
	nsName, err := validateMessagingArtemisName("namespace", info.Namespace)
	if err != nil {
		return cloudcompat.MessagingSubscriptionInfo{}, err
	}
	topicName, err := validateMessagingArtemisName("topic", info.Topic)
	if err != nil {
		return cloudcompat.MessagingSubscriptionInfo{}, err
	}
	name, err := validateMessagingArtemisName("subscription", info.Name)
	if err != nil {
		return cloudcompat.MessagingSubscriptionInfo{}, err
	}
	if _, err := b.requireAdmin(ctx, nsName); err != nil {
		return cloudcompat.MessagingSubscriptionInfo{}, err
	}
	now := b.now().UTC()
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[messagingNamespaceKey(ctx, nsName)]
	if ns == nil || ns.topics[topicName] == nil {
		return cloudcompat.MessagingSubscriptionInfo{}, cloudcompat.ErrMessagingTopicNotFound
	}
	topic := ns.topics[topicName]
	sub := topic.subscriptions[name]
	if sub == nil {
		sub = &messagingArtemisSubscription{}
		topic.subscriptions[name] = sub
	}
	saved := info
	saved.Name = name
	saved.Namespace = nsName
	saved.Topic = topicName
	if strings.TrimSpace(saved.Status) == "" {
		saved.Status = "Active"
	}
	if sub.info.CreatedAt.IsZero() {
		saved.CreatedAt = now
	} else {
		saved.CreatedAt = sub.info.CreatedAt
	}
	saved.UpdatedAt = now
	saved.ETag = b.nextETagLocked()
	sub.info = saved
	return b.subscriptionInfoCopy(sub), nil
}

// GetSubscription returns the management projection for a subscription.
func (b *MessagingArtemisBackend) GetSubscription(ctx context.Context, namespace, topic, name string) (cloudcompat.MessagingSubscriptionInfo, error) {
	if b == nil {
		return cloudcompat.MessagingSubscriptionInfo{}, messagingArtemisAdminUnavailable()
	}
	nsName, err := validateMessagingArtemisName("namespace", namespace)
	if err != nil {
		return cloudcompat.MessagingSubscriptionInfo{}, err
	}
	topicName, err := validateMessagingArtemisName("topic", topic)
	if err != nil {
		return cloudcompat.MessagingSubscriptionInfo{}, err
	}
	subName, err := validateMessagingArtemisName("subscription", name)
	if err != nil {
		return cloudcompat.MessagingSubscriptionInfo{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[messagingNamespaceKey(ctx, nsName)]
	if ns == nil || ns.topics[topicName] == nil {
		return cloudcompat.MessagingSubscriptionInfo{}, cloudcompat.ErrMessagingTopicNotFound
	}
	sub := ns.topics[topicName].subscriptions[subName]
	if sub == nil {
		return cloudcompat.MessagingSubscriptionInfo{}, cloudcompat.ErrMessagingSubscriptionNotFound
	}
	return b.subscriptionInfoCopy(sub), nil
}

// ListSubscriptions lists subscriptions for a topic in deterministic order.
func (b *MessagingArtemisBackend) ListSubscriptions(ctx context.Context, namespace, topic string, opts cloudcompat.MessagingListOptions) ([]cloudcompat.MessagingSubscriptionInfo, string, error) {
	if b == nil {
		return nil, "", messagingArtemisAdminUnavailable()
	}
	nsName, err := validateMessagingArtemisName("namespace", namespace)
	if err != nil {
		return nil, "", err
	}
	topicName, err := validateMessagingArtemisName("topic", topic)
	if err != nil {
		return nil, "", err
	}
	b.mu.Lock()
	ns := b.namespaces[messagingNamespaceKey(ctx, nsName)]
	if ns == nil || ns.topics[topicName] == nil {
		b.mu.Unlock()
		return nil, "", cloudcompat.ErrMessagingTopicNotFound
	}
	items := make([]cloudcompat.MessagingSubscriptionInfo, 0, len(ns.topics[topicName].subscriptions))
	for _, sub := range ns.topics[topicName].subscriptions {
		items = append(items, b.subscriptionInfoCopy(sub))
	}
	b.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return paginateMessagingArtemis(items, opts)
}

// DeleteSubscription removes a subscription from the local management
// projection.
func (b *MessagingArtemisBackend) DeleteSubscription(ctx context.Context, namespace, topic, name string) error {
	nsName, err := validateMessagingArtemisName("namespace", namespace)
	if err != nil {
		return err
	}
	topicName, err := validateMessagingArtemisName("topic", topic)
	if err != nil {
		return err
	}
	subName, err := validateMessagingArtemisName("subscription", name)
	if err != nil {
		return err
	}
	if _, err := b.requireAdmin(ctx, nsName); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[messagingNamespaceKey(ctx, nsName)]
	if ns == nil || ns.topics[topicName] == nil {
		return cloudcompat.ErrMessagingTopicNotFound
	}
	if _, ok := ns.topics[topicName].subscriptions[subName]; !ok {
		return cloudcompat.ErrMessagingSubscriptionNotFound
	}
	delete(ns.topics[topicName].subscriptions, subName)
	return nil
}

// Queue opens a runtime handle for an existing queue.
func (b *MessagingArtemisBackend) Queue(ctx context.Context, namespace, name string) (cloudcompat.MessagingQueue, error) {
	if b == nil {
		return nil, messagingArtemisBrokerUnavailable()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	nsName, err := validateMessagingArtemisName("namespace", namespace)
	if err != nil {
		return nil, err
	}
	queueName, err := validateMessagingArtemisName("queue", name)
	if err != nil {
		return nil, err
	}
	nsKey := messagingNamespaceKey(ctx, nsName)
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[nsKey]
	if ns == nil || ns.queues[queueName] == nil {
		return nil, cloudcompat.ErrMessagingQueueNotFound
	}
	return &messagingArtemisQueueHandle{backend: b, namespace: nsKey, name: queueName}, nil
}

// Topic opens a runtime handle for an existing topic.
func (b *MessagingArtemisBackend) Topic(ctx context.Context, namespace, name string) (cloudcompat.MessagingTopic, error) {
	if b == nil {
		return nil, messagingArtemisBrokerUnavailable()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	nsName, err := validateMessagingArtemisName("namespace", namespace)
	if err != nil {
		return nil, err
	}
	topicName, err := validateMessagingArtemisName("topic", name)
	if err != nil {
		return nil, err
	}
	nsKey := messagingNamespaceKey(ctx, nsName)
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[nsKey]
	if ns == nil || ns.topics[topicName] == nil {
		return nil, cloudcompat.ErrMessagingTopicNotFound
	}
	return &messagingArtemisTopicHandle{backend: b, namespace: nsKey, name: topicName}, nil
}

type messagingArtemisQueueHandle struct {
	backend   *MessagingArtemisBackend
	namespace string
	name      string
}

func (h *messagingArtemisQueueHandle) Send(ctx context.Context, message cloudcompat.MessagingMessage) (cloudcompat.MessagingMessage, error) {
	if err := ctx.Err(); err != nil {
		return cloudcompat.MessagingMessage{}, err
	}
	b := h.backend
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[h.namespace]
	if ns == nil || ns.queues[h.name] == nil {
		return cloudcompat.MessagingMessage{}, cloudcompat.ErrMessagingQueueNotFound
	}
	stored := b.enqueuedMessageLocked(ns, message)
	entry := &messagingArtemisStoredMessage{message: cloneMessagingMessage(stored)}
	ns.queues[h.name].mailbox.messages = append(ns.queues[h.name].mailbox.messages, entry)
	return stored, nil
}

func (h *messagingArtemisQueueHandle) Receive(ctx context.Context, opts cloudcompat.MessagingReceiveOptions) ([]cloudcompat.MessagingMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b := h.backend
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[h.namespace]
	if ns == nil || ns.queues[h.name] == nil {
		return nil, cloudcompat.ErrMessagingQueueNotFound
	}
	return b.receiveLocked(&ns.queues[h.name].mailbox, opts)
}

func (h *messagingArtemisQueueHandle) Settle(ctx context.Context, cmd cloudcompat.MessagingSettleCommand) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b := h.backend
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[h.namespace]
	if ns == nil || ns.queues[h.name] == nil {
		return cloudcompat.ErrMessagingQueueNotFound
	}
	return b.settleLocked(&ns.queues[h.name].mailbox, cmd)
}

type messagingArtemisTopicHandle struct {
	backend   *MessagingArtemisBackend
	namespace string
	name      string
}

func (h *messagingArtemisTopicHandle) Publish(ctx context.Context, message cloudcompat.MessagingMessage) (cloudcompat.MessagingMessage, error) {
	if err := ctx.Err(); err != nil {
		return cloudcompat.MessagingMessage{}, err
	}
	b := h.backend
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[h.namespace]
	if ns == nil || ns.topics[h.name] == nil {
		return cloudcompat.MessagingMessage{}, cloudcompat.ErrMessagingTopicNotFound
	}
	stored := b.enqueuedMessageLocked(ns, message)
	topic := ns.topics[h.name]
	for _, sub := range topic.subscriptions {
		entry := &messagingArtemisStoredMessage{message: cloneMessagingMessage(stored)}
		sub.mailbox.messages = append(sub.mailbox.messages, entry)
	}
	return stored, nil
}

func (h *messagingArtemisTopicHandle) subscriptionMailboxLocked(b *MessagingArtemisBackend, subscription string) (*messagingArtemisMailbox, error) {
	subName, err := validateMessagingArtemisName("subscription", subscription)
	if err != nil {
		return nil, err
	}
	ns := b.namespaces[h.namespace]
	if ns == nil || ns.topics[h.name] == nil {
		return nil, cloudcompat.ErrMessagingTopicNotFound
	}
	sub := ns.topics[h.name].subscriptions[subName]
	if sub == nil {
		return nil, cloudcompat.ErrMessagingSubscriptionNotFound
	}
	return &sub.mailbox, nil
}

func (h *messagingArtemisTopicHandle) Receive(ctx context.Context, subscription string, opts cloudcompat.MessagingReceiveOptions) ([]cloudcompat.MessagingMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b := h.backend
	b.mu.Lock()
	defer b.mu.Unlock()
	mailbox, err := h.subscriptionMailboxLocked(b, subscription)
	if err != nil {
		return nil, err
	}
	return b.receiveLocked(mailbox, opts)
}

func (h *messagingArtemisTopicHandle) Settle(ctx context.Context, subscription string, cmd cloudcompat.MessagingSettleCommand) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b := h.backend
	b.mu.Lock()
	defer b.mu.Unlock()
	mailbox, err := h.subscriptionMailboxLocked(b, subscription)
	if err != nil {
		return err
	}
	return b.settleLocked(mailbox, cmd)
}
