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

	"github.com/philipota/minicloud/internal/azurecompat"
	"github.com/philipota/minicloud/internal/domain"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

// Azure Service Bus / Event Hubs runtime and management adapter backed by the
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
// configure AdminProvider (see Server.AttachAzureServiceBusArtemis) and should
// replace the mailbox with a real Artemis transport when one is available.
// Never enable AllowMemoryFallback implicitly in production.

var ErrServiceBusArtemisUnavailable = errors.New("providers: service bus Artemis engine is not configured")

const (
	defaultServiceBusLockDuration = 30 * time.Second
	defaultServiceBusPageSize     = 100
)

func serviceBusArtemisAdminUnavailable() error {
	return fmt.Errorf("%w: %w", azurecompat.ErrServiceBusAdminUnavailable, ErrServiceBusArtemisUnavailable)
}

func serviceBusArtemisBrokerUnavailable() error {
	return fmt.Errorf("%w: %w", azurecompat.ErrServiceBusBrokerUnavailable, ErrServiceBusArtemisUnavailable)
}

// ServiceBusArtemisAdmin is the subset of message-broker administration used
// by the Azure compatibility adapter. Implementations must send secrets only
// through messaging-admin environment variables/stdin and must never leak
// command output containing credentials in returned errors.
type ServiceBusArtemisAdmin interface {
	EnsureQueue(ctx context.Context, name string) error
	DeleteQueue(ctx context.Context, name string) error
	EnsureTopic(ctx context.Context, name string) error
	DeleteTopic(ctx context.Context, name string) error
}

// ServiceBusArtemisAdminProvider resolves the Artemis administration adapter
// for an Azure Service Bus namespace. It returns an error when the namespace
// has no configured messaging/broker resource.
type ServiceBusArtemisAdminProvider func(ctx context.Context, namespace string) (ServiceBusArtemisAdmin, error)

// ServiceBusArtemisAdminSource is implemented by the messaging/broker provider
// so the server can open namespace-scoped admin adapters without importing
// private messaging provider types.
type ServiceBusArtemisAdminSource interface {
	OpenServiceBusArtemisAdmin(ctx context.Context, resource domain.Resource) (ServiceBusArtemisAdmin, error)
}

type messagingAdminServiceBusBridge struct {
	admin messagingAdmin
}

func (b *messagingAdminServiceBusBridge) EnsureQueue(ctx context.Context, name string) error {
	return b.admin.EnsureQueue(ctx, messagingDestinationDecl{Name: name, Durable: true})
}

func (b *messagingAdminServiceBusBridge) DeleteQueue(ctx context.Context, name string) error {
	return b.admin.DeleteQueue(ctx, name)
}

func (b *messagingAdminServiceBusBridge) EnsureTopic(ctx context.Context, name string) error {
	return b.admin.EnsureTopic(ctx, messagingDestinationDecl{Name: name, Durable: true})
}

func (b *messagingAdminServiceBusBridge) DeleteTopic(ctx context.Context, name string) error {
	return b.admin.DeleteTopic(ctx, name)
}

var _ ServiceBusArtemisAdminSource = (*messagingProvider)(nil)

// OpenServiceBusArtemisAdmin opens the typed messaging-admin adapter for a
// messaging/broker resource. It refuses runtimes that cannot execute commands
// unless an injected adminFactory provides an adapter. Raw provider errors are
// replaced by a sanitized availability error so credentials or command output
// cannot escape into Azure HTTP responses.
func (p *messagingProvider) OpenServiceBusArtemisAdmin(ctx context.Context, r domain.Resource) (ServiceBusArtemisAdmin, error) {
	if p == nil || p.simpleProvider == nil {
		return nil, serviceBusArtemisAdminUnavailable()
	}
	factory := p.adminFactory
	if p.rt == nil && (factory == nil || reflect.ValueOf(factory).Pointer() == reflect.ValueOf(openMessagingAdmin).Pointer()) {
		return nil, serviceBusArtemisAdminUnavailable()
	}
	if _, ok := p.rt.(cloudruntime.Execer); !ok && (factory == nil || (p.rt != nil && reflect.ValueOf(factory).Pointer() == reflect.ValueOf(openMessagingAdmin).Pointer())) {
		return nil, serviceBusArtemisAdminUnavailable()
	}
	if factory == nil {
		factory = openMessagingAdmin
	}
	admin, err := factory(ctx, p.simpleProvider, r, r.Outputs)
	if err != nil || admin == nil {
		return nil, serviceBusArtemisAdminUnavailable()
	}
	return &messagingAdminServiceBusBridge{admin: admin}, nil
}

// ServiceBusArtemisConfig configures a ServiceBusArtemisBackend.
type ServiceBusArtemisConfig struct {
	// AdminProvider is required in normal operation. It resolves the
	// messaging-admin adapter for a namespace.
	AdminProvider ServiceBusArtemisAdminProvider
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

// ServiceBusArtemisBackend implements azurecompat.ServiceBusBroker and
// azurecompat.ServiceBusAdministrator on top of the MiniCloud messaging/broker
// provider. State is isolated by namespace and protected by a mutex; queue and
// topic handles are thin views over the namespace state so sends, receives and
// settlement remain coherent across requests.
type ServiceBusArtemisBackend struct {
	adminProvider       ServiceBusArtemisAdminProvider
	allowMemoryFallback bool
	now                 func() time.Time
	lockDuration        time.Duration

	mu         sync.Mutex
	namespaces map[string]*serviceBusArtemisNamespace
	etag       uint64
}

var (
	_ azurecompat.ServiceBusBroker        = (*ServiceBusArtemisBackend)(nil)
	_ azurecompat.ServiceBusAdministrator = (*ServiceBusArtemisBackend)(nil)
)

// NewServiceBusArtemisBackend creates the Artemis compatibility backend. It
// refuses to start without a configured engine (AdminProvider) unless the
// caller explicitly opts into the development memory fallback.
func NewServiceBusArtemisBackend(cfg ServiceBusArtemisConfig) (*ServiceBusArtemisBackend, error) {
	if cfg.AdminProvider == nil && !cfg.AllowMemoryFallback {
		return nil, serviceBusArtemisAdminUnavailable()
	}
	return newServiceBusArtemisBackend(cfg), nil
}

// NewServiceBusArtemisMemoryBackend creates the explicit process-local
// development fallback with no messaging-admin commands. It is intended for
// tests and local development only; see the package-level limitations above.
func NewServiceBusArtemisMemoryBackend(now func() time.Time) *ServiceBusArtemisBackend {
	return newServiceBusArtemisBackend(ServiceBusArtemisConfig{
		AllowMemoryFallback: true,
		Now:                 now,
	})
}

func newServiceBusArtemisBackend(cfg ServiceBusArtemisConfig) *ServiceBusArtemisBackend {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	lockDuration := cfg.LockDuration
	if lockDuration <= 0 {
		lockDuration = defaultServiceBusLockDuration
	}
	return &ServiceBusArtemisBackend{
		adminProvider:       cfg.AdminProvider,
		allowMemoryFallback: cfg.AllowMemoryFallback,
		now:                 now,
		lockDuration:        lockDuration,
		namespaces:          map[string]*serviceBusArtemisNamespace{},
	}
}

type serviceBusArtemisNamespace struct {
	queues   map[string]*serviceBusArtemisQueue
	topics   map[string]*serviceBusArtemisTopic
	sequence int64
}

type serviceBusArtemisQueue struct {
	info    azurecompat.ServiceBusQueueInfo
	mailbox serviceBusArtemisMailbox
}

type serviceBusArtemisTopic struct {
	info          azurecompat.ServiceBusTopicInfo
	subscriptions map[string]*serviceBusArtemisSubscription
}

type serviceBusArtemisSubscription struct {
	info    azurecompat.ServiceBusSubscriptionInfo
	mailbox serviceBusArtemisMailbox
}

type serviceBusArtemisMailbox struct {
	messages    []*serviceBusArtemisStoredMessage
	deadLetters []serviceBusArtemisDeadLetter
}

type serviceBusArtemisStoredMessage struct {
	message     azurecompat.ServiceBusMessage
	locked      bool
	lockExpires time.Time
}

type serviceBusArtemisDeadLetter struct {
	message        azurecompat.ServiceBusMessage
	reason         string
	deadLetteredAt time.Time
}

func validateServiceBusArtemisName(kind, raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || len(name) > 260 || strings.ContainsAny(name, "/\\?# \t\r\n\x00") {
		return "", fmt.Errorf("%w: invalid %s name", azurecompat.ErrServiceBusInvalidRequest, kind)
	}
	return name, nil
}

func (b *ServiceBusArtemisBackend) requireAdmin(ctx context.Context, namespace string) (ServiceBusArtemisAdmin, error) {
	if b == nil {
		return nil, serviceBusArtemisAdminUnavailable()
	}
	if b.adminProvider == nil {
		if b.allowMemoryFallback {
			return nil, nil
		}
		return nil, serviceBusArtemisAdminUnavailable()
	}
	admin, err := b.adminProvider(ctx, namespace)
	if err != nil || admin == nil {
		// Deliberately drop the provider error: messaging-admin output may
		// contain credentials or command diagnostics.
		return nil, serviceBusArtemisAdminUnavailable()
	}
	return admin, nil
}

func (b *ServiceBusArtemisBackend) nextETagLocked() string {
	b.etag++
	return `"` + strconv.FormatUint(b.etag, 10) + `"`
}

func (b *ServiceBusArtemisBackend) namespaceLocked(name string) *serviceBusArtemisNamespace {
	ns := b.namespaces[name]
	if ns == nil {
		ns = &serviceBusArtemisNamespace{
			queues: map[string]*serviceBusArtemisQueue{},
			topics: map[string]*serviceBusArtemisTopic{},
		}
		b.namespaces[name] = ns
	}
	return ns
}

func cloneServiceBusMessage(msg azurecompat.ServiceBusMessage) azurecompat.ServiceBusMessage {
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

func (b *ServiceBusArtemisBackend) enqueuedMessageLocked(ns *serviceBusArtemisNamespace, msg azurecompat.ServiceBusMessage) azurecompat.ServiceBusMessage {
	out := cloneServiceBusMessage(msg)
	if strings.TrimSpace(out.MessageID) == "" {
		out.MessageID = azurecompat.NewRequestID()
	}
	out.EnqueuedTime = b.now().UTC()
	out.DeliveryCount = 0
	out.LockToken = ""
	out.LockedUntil = nil
	ns.sequence++
	out.SequenceNumber = ns.sequence
	return out
}

func newServiceBusLockToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", errors.New("service bus lock token generation failed")
	}
	return hex.EncodeToString(raw[:]), nil
}

func (m *serviceBusArtemisMailbox) expireLocks(now time.Time) {
	for _, entry := range m.messages {
		if entry.locked && !now.Before(entry.lockExpires) {
			entry.locked = false
			entry.message.LockToken = ""
			entry.message.LockedUntil = nil
			entry.lockExpires = time.Time{}
		}
	}
}

func (b *ServiceBusArtemisBackend) receiveLocked(mailbox *serviceBusArtemisMailbox, opts azurecompat.ServiceBusReceiveOptions) ([]azurecompat.ServiceBusMessage, error) {
	maxMessages := opts.MaxMessages
	if maxMessages <= 0 {
		maxMessages = 1
	}
	now := b.now().UTC()
	mailbox.expireLocks(now)
	if opts.Peek {
		out := make([]azurecompat.ServiceBusMessage, 0, min(maxMessages, len(mailbox.messages)))
		for _, entry := range mailbox.messages {
			if len(out) >= maxMessages {
				break
			}
			msg := cloneServiceBusMessage(entry.message)
			// Never disclose another receiver's lock token through a peek.
			msg.LockToken = ""
			msg.LockedUntil = nil
			out = append(out, msg)
		}
		return out, nil
	}
	tokens := make([]string, 0, min(maxMessages, len(mailbox.messages)))
	for i := 0; i < maxMessages; i++ {
		token, err := newServiceBusLockToken()
		if err != nil {
			return nil, err
		}
		tokens = append(tokens, token)
	}
	out := make([]azurecompat.ServiceBusMessage, 0, len(tokens))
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
		out = append(out, cloneServiceBusMessage(entry.message))
	}
	return out, nil
}

func (b *ServiceBusArtemisBackend) settleLocked(mailbox *serviceBusArtemisMailbox, cmd azurecompat.ServiceBusSettleCommand) error {
	action, err := azurecompat.ParseServiceBusSettleAction(string(cmd.Action))
	if err != nil {
		return err
	}
	token := strings.TrimSpace(cmd.LockToken)
	if token == "" {
		return azurecompat.ErrServiceBusLockTokenInvalid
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
		return azurecompat.ErrServiceBusLockTokenInvalid
	}
	entry := mailbox.messages[index]
	switch action {
	case azurecompat.ServiceBusSettleComplete:
		mailbox.messages = append(mailbox.messages[:index], mailbox.messages[index+1:]...)
	case azurecompat.ServiceBusSettleAbandon:
		entry.locked = false
		entry.lockExpires = time.Time{}
		entry.message.LockToken = ""
		entry.message.LockedUntil = nil
	case azurecompat.ServiceBusSettleDeadLetter:
		mailbox.messages = append(mailbox.messages[:index], mailbox.messages[index+1:]...)
		dead := cloneServiceBusMessage(entry.message)
		dead.LockToken = ""
		dead.LockedUntil = nil
		mailbox.deadLetters = append(mailbox.deadLetters, serviceBusArtemisDeadLetter{
			message:        dead,
			reason:         strings.TrimSpace(cmd.DeadLetterReason),
			deadLetteredAt: now,
		})
	}
	return nil
}

func paginateServiceBusArtemis[T any](items []T, opts azurecompat.ServiceBusListOptions) ([]T, string, error) {
	offset := 0
	if strings.TrimSpace(opts.SkipToken) != "" {
		parsed, err := strconv.Atoi(strings.TrimSpace(opts.SkipToken))
		if err != nil || parsed < 0 {
			return nil, "", azurecompat.ErrServiceBusInvalidRequest
		}
		offset = parsed
	}
	if opts.Top < 0 {
		return nil, "", azurecompat.ErrServiceBusInvalidRequest
	}
	top := opts.Top
	if top == 0 {
		top = defaultServiceBusPageSize
	}
	if offset > len(items) {
		return nil, "", azurecompat.ErrServiceBusInvalidRequest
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

func (b *ServiceBusArtemisBackend) queueInfoCopy(queue *serviceBusArtemisQueue) azurecompat.ServiceBusQueueInfo {
	info := queue.info
	info.MessageCount = int64(len(queue.mailbox.messages))
	return info
}

func (b *ServiceBusArtemisBackend) topicInfoCopy(topic *serviceBusArtemisTopic) azurecompat.ServiceBusTopicInfo {
	info := topic.info
	var count int64
	for _, sub := range topic.subscriptions {
		count += int64(len(sub.mailbox.messages))
	}
	info.MessageCount = count
	return info
}

func (b *ServiceBusArtemisBackend) subscriptionInfoCopy(sub *serviceBusArtemisSubscription) azurecompat.ServiceBusSubscriptionInfo {
	info := sub.info
	info.MessageCount = int64(len(sub.mailbox.messages))
	return info
}

// CreateOrUpdateQueue provisions the queue through messaging-admin and records
// its Azure management projection.
func (b *ServiceBusArtemisBackend) CreateOrUpdateQueue(ctx context.Context, info azurecompat.ServiceBusQueueInfo) (azurecompat.ServiceBusQueueInfo, error) {
	nsName, err := validateServiceBusArtemisName("namespace", info.Namespace)
	if err != nil {
		return azurecompat.ServiceBusQueueInfo{}, err
	}
	name, err := validateServiceBusArtemisName("queue", info.Name)
	if err != nil {
		return azurecompat.ServiceBusQueueInfo{}, err
	}
	admin, err := b.requireAdmin(ctx, nsName)
	if err != nil {
		return azurecompat.ServiceBusQueueInfo{}, err
	}
	if admin != nil {
		if err := admin.EnsureQueue(ctx, name); err != nil {
			return azurecompat.ServiceBusQueueInfo{}, serviceBusArtemisAdminUnavailable()
		}
	}
	now := b.now().UTC()
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaceLocked(nsName)
	queue := ns.queues[name]
	if queue == nil {
		queue = &serviceBusArtemisQueue{}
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
func (b *ServiceBusArtemisBackend) GetQueue(_ context.Context, namespace, name string) (azurecompat.ServiceBusQueueInfo, error) {
	if b == nil {
		return azurecompat.ServiceBusQueueInfo{}, serviceBusArtemisAdminUnavailable()
	}
	nsName, err := validateServiceBusArtemisName("namespace", namespace)
	if err != nil {
		return azurecompat.ServiceBusQueueInfo{}, err
	}
	queueName, err := validateServiceBusArtemisName("queue", name)
	if err != nil {
		return azurecompat.ServiceBusQueueInfo{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[nsName]
	if ns == nil || ns.queues[queueName] == nil {
		return azurecompat.ServiceBusQueueInfo{}, azurecompat.ErrServiceBusQueueNotFound
	}
	return b.queueInfoCopy(ns.queues[queueName]), nil
}

// ListQueues lists queues for a namespace in deterministic name order.
func (b *ServiceBusArtemisBackend) ListQueues(_ context.Context, namespace string, opts azurecompat.ServiceBusListOptions) ([]azurecompat.ServiceBusQueueInfo, string, error) {
	if b == nil {
		return nil, "", serviceBusArtemisAdminUnavailable()
	}
	nsName, err := validateServiceBusArtemisName("namespace", namespace)
	if err != nil {
		return nil, "", err
	}
	b.mu.Lock()
	items := make([]azurecompat.ServiceBusQueueInfo, 0)
	if ns := b.namespaces[nsName]; ns != nil {
		for _, queue := range ns.queues {
			items = append(items, b.queueInfoCopy(queue))
		}
	}
	b.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return paginateServiceBusArtemis(items, opts)
}

// DeleteQueue removes the queue from messaging-admin and drops its mailbox.
func (b *ServiceBusArtemisBackend) DeleteQueue(ctx context.Context, namespace, name string) error {
	if b == nil {
		return serviceBusArtemisAdminUnavailable()
	}
	nsName, err := validateServiceBusArtemisName("namespace", namespace)
	if err != nil {
		return err
	}
	queueName, err := validateServiceBusArtemisName("queue", name)
	if err != nil {
		return err
	}
	b.mu.Lock()
	ns := b.namespaces[nsName]
	if ns == nil || ns.queues[queueName] == nil {
		b.mu.Unlock()
		return azurecompat.ErrServiceBusQueueNotFound
	}
	b.mu.Unlock()
	admin, err := b.requireAdmin(ctx, nsName)
	if err != nil {
		return err
	}
	if admin != nil {
		if err := admin.DeleteQueue(ctx, queueName); err != nil {
			return serviceBusArtemisAdminUnavailable()
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if ns := b.namespaces[nsName]; ns != nil {
		if _, ok := ns.queues[queueName]; !ok {
			return azurecompat.ErrServiceBusQueueNotFound
		}
		delete(ns.queues, queueName)
	}
	return nil
}

// CreateOrUpdateTopic provisions the topic through messaging-admin and records
// its management projection.
func (b *ServiceBusArtemisBackend) CreateOrUpdateTopic(ctx context.Context, info azurecompat.ServiceBusTopicInfo) (azurecompat.ServiceBusTopicInfo, error) {
	nsName, err := validateServiceBusArtemisName("namespace", info.Namespace)
	if err != nil {
		return azurecompat.ServiceBusTopicInfo{}, err
	}
	name, err := validateServiceBusArtemisName("topic", info.Name)
	if err != nil {
		return azurecompat.ServiceBusTopicInfo{}, err
	}
	admin, err := b.requireAdmin(ctx, nsName)
	if err != nil {
		return azurecompat.ServiceBusTopicInfo{}, err
	}
	if admin != nil {
		if err := admin.EnsureTopic(ctx, name); err != nil {
			return azurecompat.ServiceBusTopicInfo{}, serviceBusArtemisAdminUnavailable()
		}
	}
	now := b.now().UTC()
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaceLocked(nsName)
	topic := ns.topics[name]
	if topic == nil {
		topic = &serviceBusArtemisTopic{subscriptions: map[string]*serviceBusArtemisSubscription{}}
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
func (b *ServiceBusArtemisBackend) GetTopic(_ context.Context, namespace, name string) (azurecompat.ServiceBusTopicInfo, error) {
	if b == nil {
		return azurecompat.ServiceBusTopicInfo{}, serviceBusArtemisAdminUnavailable()
	}
	nsName, err := validateServiceBusArtemisName("namespace", namespace)
	if err != nil {
		return azurecompat.ServiceBusTopicInfo{}, err
	}
	topicName, err := validateServiceBusArtemisName("topic", name)
	if err != nil {
		return azurecompat.ServiceBusTopicInfo{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[nsName]
	if ns == nil || ns.topics[topicName] == nil {
		return azurecompat.ServiceBusTopicInfo{}, azurecompat.ErrServiceBusTopicNotFound
	}
	return b.topicInfoCopy(ns.topics[topicName]), nil
}

// ListTopics lists topics for a namespace in deterministic name order.
func (b *ServiceBusArtemisBackend) ListTopics(_ context.Context, namespace string, opts azurecompat.ServiceBusListOptions) ([]azurecompat.ServiceBusTopicInfo, string, error) {
	if b == nil {
		return nil, "", serviceBusArtemisAdminUnavailable()
	}
	nsName, err := validateServiceBusArtemisName("namespace", namespace)
	if err != nil {
		return nil, "", err
	}
	b.mu.Lock()
	items := make([]azurecompat.ServiceBusTopicInfo, 0)
	if ns := b.namespaces[nsName]; ns != nil {
		for _, topic := range ns.topics {
			items = append(items, b.topicInfoCopy(topic))
		}
	}
	b.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return paginateServiceBusArtemis(items, opts)
}

// DeleteTopic removes the topic from messaging-admin and drops subscriptions.
func (b *ServiceBusArtemisBackend) DeleteTopic(ctx context.Context, namespace, name string) error {
	if b == nil {
		return serviceBusArtemisAdminUnavailable()
	}
	nsName, err := validateServiceBusArtemisName("namespace", namespace)
	if err != nil {
		return err
	}
	topicName, err := validateServiceBusArtemisName("topic", name)
	if err != nil {
		return err
	}
	b.mu.Lock()
	ns := b.namespaces[nsName]
	if ns == nil || ns.topics[topicName] == nil {
		b.mu.Unlock()
		return azurecompat.ErrServiceBusTopicNotFound
	}
	b.mu.Unlock()
	admin, err := b.requireAdmin(ctx, nsName)
	if err != nil {
		return err
	}
	if admin != nil {
		if err := admin.DeleteTopic(ctx, topicName); err != nil {
			return serviceBusArtemisAdminUnavailable()
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if ns := b.namespaces[nsName]; ns != nil {
		if _, ok := ns.topics[topicName]; !ok {
			return azurecompat.ErrServiceBusTopicNotFound
		}
		delete(ns.topics, topicName)
	}
	return nil
}

// CreateOrUpdateSubscription records subscriptions in the local management
// projection. The current messaging-admin command set has no subscription
// command, so this metadata lives in the process-local store.
func (b *ServiceBusArtemisBackend) CreateOrUpdateSubscription(ctx context.Context, info azurecompat.ServiceBusSubscriptionInfo) (azurecompat.ServiceBusSubscriptionInfo, error) {
	nsName, err := validateServiceBusArtemisName("namespace", info.Namespace)
	if err != nil {
		return azurecompat.ServiceBusSubscriptionInfo{}, err
	}
	topicName, err := validateServiceBusArtemisName("topic", info.Topic)
	if err != nil {
		return azurecompat.ServiceBusSubscriptionInfo{}, err
	}
	name, err := validateServiceBusArtemisName("subscription", info.Name)
	if err != nil {
		return azurecompat.ServiceBusSubscriptionInfo{}, err
	}
	if _, err := b.requireAdmin(ctx, nsName); err != nil {
		return azurecompat.ServiceBusSubscriptionInfo{}, err
	}
	now := b.now().UTC()
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[nsName]
	if ns == nil || ns.topics[topicName] == nil {
		return azurecompat.ServiceBusSubscriptionInfo{}, azurecompat.ErrServiceBusTopicNotFound
	}
	topic := ns.topics[topicName]
	sub := topic.subscriptions[name]
	if sub == nil {
		sub = &serviceBusArtemisSubscription{}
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
func (b *ServiceBusArtemisBackend) GetSubscription(_ context.Context, namespace, topic, name string) (azurecompat.ServiceBusSubscriptionInfo, error) {
	if b == nil {
		return azurecompat.ServiceBusSubscriptionInfo{}, serviceBusArtemisAdminUnavailable()
	}
	nsName, err := validateServiceBusArtemisName("namespace", namespace)
	if err != nil {
		return azurecompat.ServiceBusSubscriptionInfo{}, err
	}
	topicName, err := validateServiceBusArtemisName("topic", topic)
	if err != nil {
		return azurecompat.ServiceBusSubscriptionInfo{}, err
	}
	subName, err := validateServiceBusArtemisName("subscription", name)
	if err != nil {
		return azurecompat.ServiceBusSubscriptionInfo{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[nsName]
	if ns == nil || ns.topics[topicName] == nil {
		return azurecompat.ServiceBusSubscriptionInfo{}, azurecompat.ErrServiceBusTopicNotFound
	}
	sub := ns.topics[topicName].subscriptions[subName]
	if sub == nil {
		return azurecompat.ServiceBusSubscriptionInfo{}, azurecompat.ErrServiceBusSubscriptionNotFound
	}
	return b.subscriptionInfoCopy(sub), nil
}

// ListSubscriptions lists subscriptions for a topic in deterministic order.
func (b *ServiceBusArtemisBackend) ListSubscriptions(_ context.Context, namespace, topic string, opts azurecompat.ServiceBusListOptions) ([]azurecompat.ServiceBusSubscriptionInfo, string, error) {
	if b == nil {
		return nil, "", serviceBusArtemisAdminUnavailable()
	}
	nsName, err := validateServiceBusArtemisName("namespace", namespace)
	if err != nil {
		return nil, "", err
	}
	topicName, err := validateServiceBusArtemisName("topic", topic)
	if err != nil {
		return nil, "", err
	}
	b.mu.Lock()
	ns := b.namespaces[nsName]
	if ns == nil || ns.topics[topicName] == nil {
		b.mu.Unlock()
		return nil, "", azurecompat.ErrServiceBusTopicNotFound
	}
	items := make([]azurecompat.ServiceBusSubscriptionInfo, 0, len(ns.topics[topicName].subscriptions))
	for _, sub := range ns.topics[topicName].subscriptions {
		items = append(items, b.subscriptionInfoCopy(sub))
	}
	b.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return paginateServiceBusArtemis(items, opts)
}

// DeleteSubscription removes a subscription from the local management
// projection.
func (b *ServiceBusArtemisBackend) DeleteSubscription(ctx context.Context, namespace, topic, name string) error {
	nsName, err := validateServiceBusArtemisName("namespace", namespace)
	if err != nil {
		return err
	}
	topicName, err := validateServiceBusArtemisName("topic", topic)
	if err != nil {
		return err
	}
	subName, err := validateServiceBusArtemisName("subscription", name)
	if err != nil {
		return err
	}
	if _, err := b.requireAdmin(ctx, nsName); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[nsName]
	if ns == nil || ns.topics[topicName] == nil {
		return azurecompat.ErrServiceBusTopicNotFound
	}
	if _, ok := ns.topics[topicName].subscriptions[subName]; !ok {
		return azurecompat.ErrServiceBusSubscriptionNotFound
	}
	delete(ns.topics[topicName].subscriptions, subName)
	return nil
}

// Queue opens a runtime handle for an existing queue.
func (b *ServiceBusArtemisBackend) Queue(ctx context.Context, namespace, name string) (azurecompat.ServiceBusQueue, error) {
	if b == nil {
		return nil, serviceBusArtemisBrokerUnavailable()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	nsName, err := validateServiceBusArtemisName("namespace", namespace)
	if err != nil {
		return nil, err
	}
	queueName, err := validateServiceBusArtemisName("queue", name)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[nsName]
	if ns == nil || ns.queues[queueName] == nil {
		return nil, azurecompat.ErrServiceBusQueueNotFound
	}
	return &serviceBusArtemisQueueHandle{backend: b, namespace: nsName, name: queueName}, nil
}

// Topic opens a runtime handle for an existing topic.
func (b *ServiceBusArtemisBackend) Topic(ctx context.Context, namespace, name string) (azurecompat.ServiceBusTopic, error) {
	if b == nil {
		return nil, serviceBusArtemisBrokerUnavailable()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	nsName, err := validateServiceBusArtemisName("namespace", namespace)
	if err != nil {
		return nil, err
	}
	topicName, err := validateServiceBusArtemisName("topic", name)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[nsName]
	if ns == nil || ns.topics[topicName] == nil {
		return nil, azurecompat.ErrServiceBusTopicNotFound
	}
	return &serviceBusArtemisTopicHandle{backend: b, namespace: nsName, name: topicName}, nil
}

type serviceBusArtemisQueueHandle struct {
	backend   *ServiceBusArtemisBackend
	namespace string
	name      string
}

func (h *serviceBusArtemisQueueHandle) Send(ctx context.Context, message azurecompat.ServiceBusMessage) (azurecompat.ServiceBusMessage, error) {
	if err := ctx.Err(); err != nil {
		return azurecompat.ServiceBusMessage{}, err
	}
	b := h.backend
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[h.namespace]
	if ns == nil || ns.queues[h.name] == nil {
		return azurecompat.ServiceBusMessage{}, azurecompat.ErrServiceBusQueueNotFound
	}
	stored := b.enqueuedMessageLocked(ns, message)
	entry := &serviceBusArtemisStoredMessage{message: cloneServiceBusMessage(stored)}
	ns.queues[h.name].mailbox.messages = append(ns.queues[h.name].mailbox.messages, entry)
	return stored, nil
}

func (h *serviceBusArtemisQueueHandle) Receive(ctx context.Context, opts azurecompat.ServiceBusReceiveOptions) ([]azurecompat.ServiceBusMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b := h.backend
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[h.namespace]
	if ns == nil || ns.queues[h.name] == nil {
		return nil, azurecompat.ErrServiceBusQueueNotFound
	}
	return b.receiveLocked(&ns.queues[h.name].mailbox, opts)
}

func (h *serviceBusArtemisQueueHandle) Settle(ctx context.Context, cmd azurecompat.ServiceBusSettleCommand) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b := h.backend
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[h.namespace]
	if ns == nil || ns.queues[h.name] == nil {
		return azurecompat.ErrServiceBusQueueNotFound
	}
	return b.settleLocked(&ns.queues[h.name].mailbox, cmd)
}

type serviceBusArtemisTopicHandle struct {
	backend   *ServiceBusArtemisBackend
	namespace string
	name      string
}

func (h *serviceBusArtemisTopicHandle) Publish(ctx context.Context, message azurecompat.ServiceBusMessage) (azurecompat.ServiceBusMessage, error) {
	if err := ctx.Err(); err != nil {
		return azurecompat.ServiceBusMessage{}, err
	}
	b := h.backend
	b.mu.Lock()
	defer b.mu.Unlock()
	ns := b.namespaces[h.namespace]
	if ns == nil || ns.topics[h.name] == nil {
		return azurecompat.ServiceBusMessage{}, azurecompat.ErrServiceBusTopicNotFound
	}
	stored := b.enqueuedMessageLocked(ns, message)
	topic := ns.topics[h.name]
	for _, sub := range topic.subscriptions {
		entry := &serviceBusArtemisStoredMessage{message: cloneServiceBusMessage(stored)}
		sub.mailbox.messages = append(sub.mailbox.messages, entry)
	}
	return stored, nil
}

func (h *serviceBusArtemisTopicHandle) subscriptionMailboxLocked(b *ServiceBusArtemisBackend, subscription string) (*serviceBusArtemisMailbox, error) {
	subName, err := validateServiceBusArtemisName("subscription", subscription)
	if err != nil {
		return nil, err
	}
	ns := b.namespaces[h.namespace]
	if ns == nil || ns.topics[h.name] == nil {
		return nil, azurecompat.ErrServiceBusTopicNotFound
	}
	sub := ns.topics[h.name].subscriptions[subName]
	if sub == nil {
		return nil, azurecompat.ErrServiceBusSubscriptionNotFound
	}
	return &sub.mailbox, nil
}

func (h *serviceBusArtemisTopicHandle) Receive(ctx context.Context, subscription string, opts azurecompat.ServiceBusReceiveOptions) ([]azurecompat.ServiceBusMessage, error) {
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

func (h *serviceBusArtemisTopicHandle) Settle(ctx context.Context, subscription string, cmd azurecompat.ServiceBusSettleCommand) error {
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
