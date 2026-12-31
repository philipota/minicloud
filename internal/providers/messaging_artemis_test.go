package providers

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/domain"
)

type fakeArtemisMessagingAdmin struct {
	mu            sync.Mutex
	queues        map[string]bool
	topics        map[string]bool
	ensureErr     error
	deleteErr     error
	ensureCalls   int
	deleteCalls   int
	lastQueueName string
	lastTopicName string
}

func newFakeArtemisMessagingAdmin() *fakeArtemisMessagingAdmin {
	return &fakeArtemisMessagingAdmin{queues: map[string]bool{}, topics: map[string]bool{}}
}

func (a *fakeArtemisMessagingAdmin) EnsureQueue(_ context.Context, name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureCalls++
	a.lastQueueName = name
	if a.ensureErr != nil {
		return a.ensureErr
	}
	a.queues[name] = true
	return nil
}
func (a *fakeArtemisMessagingAdmin) DeleteQueue(_ context.Context, name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.deleteCalls++
	if a.deleteErr != nil {
		return a.deleteErr
	}
	delete(a.queues, name)
	return nil
}
func (a *fakeArtemisMessagingAdmin) EnsureTopic(_ context.Context, name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureCalls++
	a.lastTopicName = name
	if a.ensureErr != nil {
		return a.ensureErr
	}
	a.topics[name] = true
	return nil
}
func (a *fakeArtemisMessagingAdmin) DeleteTopic(_ context.Context, name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.deleteCalls++
	if a.deleteErr != nil {
		return a.deleteErr
	}
	delete(a.topics, name)
	return nil
}

func newTestArtemisMessagingBackend(t *testing.T, admin *fakeArtemisMessagingAdmin, now *time.Time) (*MessagingArtemisBackend, *[]string) {
	t.Helper()
	var namespaces []string
	backend, err := NewMessagingArtemisBackend(MessagingArtemisConfig{
		AdminProvider: func(_ context.Context, namespace string) (MessagingArtemisAdmin, error) {
			namespaces = append(namespaces, namespace)
			if admin == nil {
				return nil, errors.New("no admin")
			}
			return admin, nil
		},
		Now: func() time.Time { return *now },
	})
	if err != nil {
		t.Fatalf("NewMessagingArtemisBackend: %v", err)
	}
	return backend, &namespaces
}

func TestMessagingArtemisBackendRefusesUnconfiguredEngine(t *testing.T) {
	if _, err := NewMessagingArtemisBackend(MessagingArtemisConfig{}); err == nil ||
		!errors.Is(err, ErrMessagingArtemisUnavailable) ||
		!errors.Is(err, cloudcompat.ErrMessagingAdminUnavailable) {
		t.Fatalf("unconfigured backend err=%v", err)
	}
	var nilBackend *MessagingArtemisBackend
	if _, err := nilBackend.Queue(context.Background(), "demo", "orders"); err == nil ||
		!errors.Is(err, cloudcompat.ErrMessagingBrokerUnavailable) ||
		!errors.Is(err, ErrMessagingArtemisUnavailable) {
		t.Fatalf("nil backend Queue err=%v", err)
	}
	// Explicit development fallback is allowed only when opted in.
	fallback := NewMessagingArtemisMemoryBackend(nil)
	if _, err := fallback.CreateOrUpdateQueue(context.Background(), cloudcompat.MessagingQueueInfo{Namespace: "demo", Name: "orders"}); err != nil {
		t.Fatalf("memory fallback create queue: %v", err)
	}

	// A messaging provider on a runtime without Execer must refuse the default
	// messaging-admin factory.
	prov := &messagingProvider{simpleProvider: &simpleProvider{rt: runtimeWithoutExec{fakeRuntime: &fakeRuntime{}}}, adminFactory: openMessagingAdmin}
	if _, err := prov.OpenMessagingArtemisAdmin(context.Background(), domain.Resource{UID: "broker"}); err == nil ||
		!errors.Is(err, ErrMessagingArtemisUnavailable) ||
		!errors.Is(err, cloudcompat.ErrMessagingAdminUnavailable) {
		t.Fatalf("OpenMessagingArtemisAdmin without exec err=%v", err)
	}
	var nilProvider *messagingProvider
	if _, err := nilProvider.OpenMessagingArtemisAdmin(context.Background(), domain.Resource{}); !errors.Is(err, ErrMessagingArtemisUnavailable) {
		t.Fatalf("nil provider OpenMessagingArtemisAdmin err=%v", err)
	}
}

func TestMessagingArtemisProviderBridgeUsesMessagingAdmin(t *testing.T) {
	state := &fakeMessagingState{
		users: map[string]string{}, clients: map[string]string{},
		addresses: map[string]string{}, queues: map[string]string{}, topics: map[string]string{},
	}
	prov := &messagingProvider{
		simpleProvider: &simpleProvider{rt: &fakeRuntime{}},
		adminFactory: func(context.Context, *simpleProvider, domain.Resource, map[string]any) (messagingAdmin, error) {
			return &fakeMessagingAdmin{state: state}, nil
		},
	}
	admin, err := prov.OpenMessagingArtemisAdmin(context.Background(), domain.Resource{UID: "broker"})
	if err != nil {
		t.Fatalf("OpenMessagingArtemisAdmin: %v", err)
	}
	if err := admin.EnsureQueue(context.Background(), "orders"); err != nil {
		t.Fatal(err)
	}
	if err := admin.EnsureTopic(context.Background(), "events"); err != nil {
		t.Fatal(err)
	}
	if _, ok := state.queues["orders"]; !ok {
		t.Fatalf("queue not ensured through messaging-admin: %+v", state.queues)
	}
	if _, ok := state.topics["events"]; !ok {
		t.Fatalf("topic not ensured through messaging-admin: %+v", state.topics)
	}
	if err := admin.DeleteQueue(context.Background(), "orders"); err != nil {
		t.Fatal(err)
	}
	if err := admin.DeleteTopic(context.Background(), "events"); err != nil {
		t.Fatal(err)
	}
	if _, ok := state.queues["orders"]; ok {
		t.Fatalf("queue not deleted through messaging-admin: %+v", state.queues)
	}
	if _, ok := state.topics["events"]; ok {
		t.Fatalf("topic not deleted through messaging-admin: %+v", state.topics)
	}

	// The console-account admin shares the same availability guard and delegates
	// ensure/disable/delete without putting the password in an error.
	consoleAdmin, err := prov.OpenMessagingArtemisConsoleAdmin(context.Background(), domain.Resource{UID: "broker"})
	if err != nil {
		t.Fatalf("OpenMessagingArtemisConsoleAdmin: %v", err)
	}
	const consolePassword = "synthetic-console-password"
	if err := consoleAdmin.EnsureConsoleUser(context.Background(), "mc-user", consolePassword); err != nil {
		t.Fatal(err)
	}
	if state.consoleUsers["mc-user"] != consolePassword {
		t.Fatalf("console user not ensured: %+v", state.consoleUsers)
	}
	if err := consoleAdmin.DisableConsoleUser(context.Background(), "mc-user"); err != nil {
		t.Fatal(err)
	}
	if !state.consoleDisabled["mc-user"] {
		t.Fatalf("console user not disabled: %+v", state.consoleDisabled)
	}
	if err := consoleAdmin.DeleteConsoleUser(context.Background(), "mc-user"); err != nil {
		t.Fatal(err)
	}
	if _, ok := state.consoleUsers["mc-user"]; ok {
		t.Fatalf("console user not deleted: %+v", state.consoleUsers)
	}

	// Provider errors are sanitized: no raw command/password text escapes.
	state.consoleErr = errors.New("messaging-admin failed with MESSAGING_PASSWORD=" + consolePassword)
	err = consoleAdmin.EnsureConsoleUser(context.Background(), "mc-other", consolePassword)
	if err == nil || !errors.Is(err, ErrMessagingArtemisUnavailable) || strings.Contains(err.Error(), consolePassword) {
		t.Fatalf("console admin error not sanitized: %v", err)
	}
	state.consoleErr = nil

	// The provider adapter and backend compose: CRUD reaches the fake admin.
	backend, err := NewMessagingArtemisBackend(MessagingArtemisConfig{
		AdminProvider: func(context.Context, string) (MessagingArtemisAdmin, error) { return admin, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backend.CreateOrUpdateQueue(context.Background(), cloudcompat.MessagingQueueInfo{Namespace: "demo", Name: "jobs"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := state.queues["jobs"]; !ok {
		t.Fatalf("backend did not delegate queue create: %+v", state.queues)
	}
}

func TestMessagingArtemisManagementCRUDAndPagination(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	admin := newFakeArtemisMessagingAdmin()
	backend, namespaces := newTestArtemisMessagingBackend(t, admin, &now)

	queue, err := backend.CreateOrUpdateQueue(ctx, cloudcompat.MessagingQueueInfo{
		Namespace: "demo", Name: "orders", MaxSizeInMegabytes: 1024,
	})
	if err != nil {
		t.Fatalf("create queue: %v", err)
	}
	if queue.Name != "orders" || queue.Namespace != "demo" || queue.Status != "Active" ||
		queue.MaxSizeInMegabytes != 1024 || queue.ETag == "" || !queue.CreatedAt.Equal(now) || !queue.UpdatedAt.Equal(now) {
		t.Fatalf("created queue=%+v", queue)
	}
	if !admin.queues["orders"] || len(*namespaces) == 0 || (*namespaces)[0] != "demo" {
		t.Fatalf("admin queues=%+v namespaces=%v", admin.queues, *namespaces)
	}
	if _, err := backend.CreateOrUpdateQueue(ctx, cloudcompat.MessagingQueueInfo{Namespace: "demo", Name: "billing"}); err != nil {
		t.Fatalf("create second queue: %v", err)
	}
	firstVersion := queue.ETag
	now = now.Add(time.Minute)
	updated, err := backend.CreateOrUpdateQueue(ctx, cloudcompat.MessagingQueueInfo{
		Namespace: "demo", Name: "orders", MaxSizeInMegabytes: 2048,
	})
	if err != nil {
		t.Fatalf("update queue: %v", err)
	}
	if updated.ETag == firstVersion || updated.MaxSizeInMegabytes != 2048 || !updated.CreatedAt.Equal(queue.CreatedAt) || !updated.UpdatedAt.Equal(now) {
		t.Fatalf("updated queue=%+v", updated)
	}
	got, err := backend.GetQueue(ctx, "demo", "orders")
	if err != nil || got.MaxSizeInMegabytes != 2048 {
		t.Fatalf("get queue=%+v err=%v", got, err)
	}
	if _, err := backend.GetQueue(ctx, "demo", "missing"); !errors.Is(err, cloudcompat.ErrMessagingQueueNotFound) {
		t.Fatalf("missing queue err=%v", err)
	}
	page, next, err := backend.ListQueues(ctx, "demo", cloudcompat.MessagingListOptions{Top: 1})
	if err != nil || len(page) != 1 || page[0].Name != "billing" || next != "1" {
		t.Fatalf("list queues page=%+v next=%q err=%v", page, next, err)
	}
	page2, next2, err := backend.ListQueues(ctx, "demo", cloudcompat.MessagingListOptions{Top: 1, SkipToken: next})
	if err != nil || len(page2) != 1 || page2[0].Name != "orders" || next2 != "" {
		t.Fatalf("list queues page2=%+v next=%q err=%v", page2, next2, err)
	}
	if _, _, err := backend.ListQueues(ctx, "demo", cloudcompat.MessagingListOptions{SkipToken: "not-a-token"}); !errors.Is(err, cloudcompat.ErrMessagingInvalidRequest) {
		t.Fatalf("bad skip token err=%v", err)
	}

	topic, err := backend.CreateOrUpdateTopic(ctx, cloudcompat.MessagingTopicInfo{Namespace: "demo", Name: "events", PartitionCount: 2})
	if err != nil || topic.Name != "events" || topic.Namespace != "demo" || topic.Status != "Active" || topic.ETag == "" {
		t.Fatalf("create topic=%+v err=%v", topic, err)
	}
	if !admin.topics["events"] {
		t.Fatalf("topic not ensured through admin: %+v", admin.topics)
	}
	if _, err := backend.CreateOrUpdateTopic(ctx, cloudcompat.MessagingTopicInfo{Namespace: "demo", Name: "audit"}); err != nil {
		t.Fatalf("create second topic: %v", err)
	}
	topics, _, err := backend.ListTopics(ctx, "demo", cloudcompat.MessagingListOptions{})
	if err != nil || len(topics) != 2 || topics[0].Name != "audit" || topics[1].Name != "events" {
		t.Fatalf("list topics=%+v err=%v", topics, err)
	}
	if _, err := backend.GetTopic(ctx, "demo", "missing"); !errors.Is(err, cloudcompat.ErrMessagingTopicNotFound) {
		t.Fatalf("missing topic err=%v", err)
	}

	sub, err := backend.CreateOrUpdateSubscription(ctx, cloudcompat.MessagingSubscriptionInfo{
		Namespace: "demo", Topic: "events", Name: "workers", MaxDeliveryCount: 5,
	})
	if err != nil || sub.Name != "workers" || sub.Topic != "events" || sub.Status != "Active" || sub.MaxDeliveryCount != 5 || sub.ETag == "" {
		t.Fatalf("create subscription=%+v err=%v", sub, err)
	}
	now = now.Add(time.Minute)
	sub2, err := backend.CreateOrUpdateSubscription(ctx, cloudcompat.MessagingSubscriptionInfo{
		Namespace: "demo", Topic: "events", Name: "workers", MaxDeliveryCount: 8,
	})
	if err != nil || sub2.MaxDeliveryCount != 8 || !sub2.CreatedAt.Equal(sub.CreatedAt) || sub2.ETag == sub.ETag {
		t.Fatalf("update subscription=%+v err=%v", sub2, err)
	}
	if _, err := backend.CreateOrUpdateSubscription(ctx, cloudcompat.MessagingSubscriptionInfo{
		Namespace: "demo", Topic: "missing", Name: "workers",
	}); !errors.Is(err, cloudcompat.ErrMessagingTopicNotFound) {
		t.Fatalf("subscription missing topic err=%v", err)
	}
	subs, _, err := backend.ListSubscriptions(ctx, "demo", "events", cloudcompat.MessagingListOptions{})
	if err != nil || len(subs) != 1 || subs[0].Name != "workers" {
		t.Fatalf("list subscriptions=%+v err=%v", subs, err)
	}
	if _, err := backend.GetSubscription(ctx, "demo", "events", "missing"); !errors.Is(err, cloudcompat.ErrMessagingSubscriptionNotFound) {
		t.Fatalf("missing subscription err=%v", err)
	}
	if err := backend.DeleteSubscription(ctx, "demo", "events", "workers"); err != nil {
		t.Fatalf("delete subscription: %v", err)
	}
	if _, err := backend.GetSubscription(ctx, "demo", "events", "workers"); !errors.Is(err, cloudcompat.ErrMessagingSubscriptionNotFound) {
		t.Fatalf("deleted subscription err=%v", err)
	}

	if err := backend.DeleteQueue(ctx, "demo", "orders"); err != nil {
		t.Fatalf("delete queue: %v", err)
	}
	if admin.queues["orders"] {
		t.Fatalf("queue not deleted via admin: %+v", admin.queues)
	}
	if _, err := backend.GetQueue(ctx, "demo", "orders"); !errors.Is(err, cloudcompat.ErrMessagingQueueNotFound) {
		t.Fatalf("get deleted queue err=%v", err)
	}
	if err := backend.DeleteQueue(ctx, "demo", "orders"); !errors.Is(err, cloudcompat.ErrMessagingQueueNotFound) {
		t.Fatalf("delete missing queue err=%v", err)
	}
	if err := backend.DeleteTopic(ctx, "demo", "events"); err != nil {
		t.Fatalf("delete topic: %v", err)
	}
	if admin.topics["events"] {
		t.Fatalf("topic not deleted via admin: %+v", admin.topics)
	}
	if _, err := backend.CreateOrUpdateQueue(ctx, cloudcompat.MessagingQueueInfo{Namespace: "demo", Name: "bad/name"}); !errors.Is(err, cloudcompat.ErrMessagingInvalidRequest) {
		t.Fatalf("invalid queue name err=%v", err)
	}
}

func TestMessagingArtemisQueueSendReceivePeekSettle(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 23, 11, 0, 0, 0, time.UTC)
	admin := newFakeArtemisMessagingAdmin()
	backend, _ := newTestArtemisMessagingBackend(t, admin, &now)
	if _, err := backend.CreateOrUpdateQueue(ctx, cloudcompat.MessagingQueueInfo{Namespace: "demo", Name: "orders"}); err != nil {
		t.Fatal(err)
	}
	queue, err := backend.Queue(ctx, "demo", "orders")
	if err != nil {
		t.Fatalf("open queue: %v", err)
	}
	if _, err := backend.Queue(ctx, "demo", "missing"); !errors.Is(err, cloudcompat.ErrMessagingQueueNotFound) {
		t.Fatalf("missing queue broker err=%v", err)
	}

	const body = "private-message-body"
	sent, err := queue.Send(ctx, cloudcompat.MessagingMessage{
		Body: body, Properties: map[string]string{"tier": "private-secret"},
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if sent.MessageID == "" || sent.SequenceNumber != 1 || !sent.EnqueuedTime.Equal(now) || sent.LockToken != "" {
		t.Fatalf("sent=%+v", sent)
	}
	if info, err := backend.GetQueue(ctx, "demo", "orders"); err != nil || info.MessageCount != 1 {
		t.Fatalf("queue count after send info=%+v err=%v", info, err)
	}

	peeked, err := queue.Receive(ctx, cloudcompat.MessagingReceiveOptions{MaxMessages: 5, Peek: true})
	if err != nil || len(peeked) != 1 || peeked[0].Body != body || peeked[0].Properties["tier"] != "private-secret" || peeked[0].LockToken != "" {
		t.Fatalf("peeked=%+v err=%v", peeked, err)
	}
	received, err := queue.Receive(ctx, cloudcompat.MessagingReceiveOptions{MaxMessages: 1})
	if err != nil || len(received) != 1 || received[0].Body != body || received[0].LockToken == "" || received[0].DeliveryCount != 1 || received[0].LockedUntil == nil {
		t.Fatalf("received=%+v err=%v", received, err)
	}
	lockedAgain, err := queue.Receive(ctx, cloudcompat.MessagingReceiveOptions{MaxMessages: 1})
	if err != nil || len(lockedAgain) != 0 {
		t.Fatalf("locked receive=%+v err=%v", lockedAgain, err)
	}
	if peekLocked, err := queue.Receive(ctx, cloudcompat.MessagingReceiveOptions{MaxMessages: 1, Peek: true}); err != nil || len(peekLocked) != 1 || peekLocked[0].LockToken != "" {
		t.Fatalf("peek locked=%+v err=%v", peekLocked, err)
	}

	firstToken := received[0].LockToken
	if err := queue.Settle(ctx, cloudcompat.MessagingSettleCommand{LockToken: firstToken, Action: cloudcompat.MessagingSettleAbandon}); err != nil {
		t.Fatalf("abandon: %v", err)
	}
	redelivered, err := queue.Receive(ctx, cloudcompat.MessagingReceiveOptions{MaxMessages: 1})
	if err != nil || len(redelivered) != 1 || redelivered[0].DeliveryCount != 2 || redelivered[0].LockToken == firstToken {
		t.Fatalf("redelivered=%+v err=%v", redelivered, err)
	}
	if err := queue.Settle(ctx, cloudcompat.MessagingSettleCommand{LockToken: redelivered[0].LockToken, Action: cloudcompat.MessagingSettleComplete}); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if msgs, err := queue.Receive(ctx, cloudcompat.MessagingReceiveOptions{MaxMessages: 1}); err != nil || len(msgs) != 0 {
		t.Fatalf("receive after complete=%+v err=%v", msgs, err)
	}
	if err := queue.Settle(ctx, cloudcompat.MessagingSettleCommand{LockToken: firstToken, Action: cloudcompat.MessagingSettleComplete}); !errors.Is(err, cloudcompat.ErrMessagingLockTokenInvalid) {
		t.Fatalf("settle old lock err=%v", err)
	}
	if info, err := backend.GetQueue(ctx, "demo", "orders"); err != nil || info.MessageCount != 0 {
		t.Fatalf("queue count after complete info=%+v err=%v", info, err)
	}

	// Abandon and dead-letter paths.
	if _, err := queue.Send(ctx, cloudcompat.MessagingMessage{Body: "dead-letter-me"}); err != nil {
		t.Fatal(err)
	}
	toDead, err := queue.Receive(ctx, cloudcompat.MessagingReceiveOptions{})
	if err != nil || len(toDead) != 1 {
		t.Fatalf("receive dead letter=%+v err=%v", toDead, err)
	}
	if err := queue.Settle(ctx, cloudcompat.MessagingSettleCommand{
		LockToken: toDead[0].LockToken, Action: cloudcompat.MessagingSettleDeadLetter, DeadLetterReason: "poison",
	}); err != nil {
		t.Fatalf("deadletter: %v", err)
	}
	if msgs, err := queue.Receive(ctx, cloudcompat.MessagingReceiveOptions{}); err != nil || len(msgs) != 0 {
		t.Fatalf("receive after deadletter=%+v err=%v", msgs, err)
	}

	// Lock expiry returns the message to the receiver.
	if _, err := queue.Send(ctx, cloudcompat.MessagingMessage{Body: "expiring"}); err != nil {
		t.Fatal(err)
	}
	expiring, err := queue.Receive(ctx, cloudcompat.MessagingReceiveOptions{})
	if err != nil || len(expiring) != 1 {
		t.Fatalf("receive expiring=%+v err=%v", expiring, err)
	}
	now = now.Add(defaultMessagingLockDuration + time.Second)
	renewed, err := queue.Receive(ctx, cloudcompat.MessagingReceiveOptions{})
	if err != nil || len(renewed) != 1 || renewed[0].Body != "expiring" || renewed[0].LockToken == expiring[0].LockToken || renewed[0].DeliveryCount != 2 {
		t.Fatalf("renewed after expiry=%+v err=%v", renewed, err)
	}
	if err := queue.Settle(ctx, cloudcompat.MessagingSettleCommand{LockToken: renewed[0].LockToken, Action: cloudcompat.MessagingSettleComplete}); err != nil {
		t.Fatal(err)
	}
}

func TestMessagingArtemisTopicSubscriptionsAndNamespaceIsolation(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	admin := newFakeArtemisMessagingAdmin()
	backend, _ := newTestArtemisMessagingBackend(t, admin, &now)
	if _, err := backend.CreateOrUpdateQueue(ctx, cloudcompat.MessagingQueueInfo{Namespace: "demo", Name: "orders"}); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.CreateOrUpdateQueue(ctx, cloudcompat.MessagingQueueInfo{Namespace: "other", Name: "orders"}); err != nil {
		t.Fatal(err)
	}
	demoQueue, _ := backend.Queue(ctx, "demo", "orders")
	otherQueue, _ := backend.Queue(ctx, "other", "orders")
	if _, err := demoQueue.Send(ctx, cloudcompat.MessagingMessage{Body: "demo-only"}); err != nil {
		t.Fatal(err)
	}
	if msgs, err := otherQueue.Receive(ctx, cloudcompat.MessagingReceiveOptions{}); err != nil || len(msgs) != 0 {
		t.Fatalf("namespace isolation failed: %+v err=%v", msgs, err)
	}

	if _, err := backend.CreateOrUpdateTopic(ctx, cloudcompat.MessagingTopicInfo{Namespace: "demo", Name: "events"}); err != nil {
		t.Fatal(err)
	}
	topic, err := backend.Topic(ctx, "demo", "events")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backend.Topic(ctx, "demo", "missing"); !errors.Is(err, cloudcompat.ErrMessagingTopicNotFound) {
		t.Fatalf("missing topic broker err=%v", err)
	}
	if _, err := backend.CreateOrUpdateSubscription(ctx, cloudcompat.MessagingSubscriptionInfo{Namespace: "demo", Topic: "events", Name: "workers"}); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.CreateOrUpdateSubscription(ctx, cloudcompat.MessagingSubscriptionInfo{Namespace: "demo", Topic: "events", Name: "audit"}); err != nil {
		t.Fatal(err)
	}
	published, err := topic.Publish(ctx, cloudcompat.MessagingMessage{Body: "topic-payload"})
	if err != nil || published.Body != "topic-payload" || published.SequenceNumber == 0 {
		t.Fatalf("publish=%+v err=%v", published, err)
	}
	workersMsgs, err := topic.Receive(ctx, "workers", cloudcompat.MessagingReceiveOptions{})
	if err != nil || len(workersMsgs) != 1 || workersMsgs[0].Body != "topic-payload" {
		t.Fatalf("workers receive=%+v err=%v", workersMsgs, err)
	}
	auditPeek, err := topic.Receive(ctx, "audit", cloudcompat.MessagingReceiveOptions{Peek: true})
	if err != nil || len(auditPeek) != 1 || auditPeek[0].Body != "topic-payload" || auditPeek[0].LockToken != "" {
		t.Fatalf("audit peek=%+v err=%v", auditPeek, err)
	}
	if err := topic.Settle(ctx, "workers", cloudcompat.MessagingSettleCommand{
		LockToken: workersMsgs[0].LockToken, Action: cloudcompat.MessagingSettleComplete,
	}); err != nil {
		t.Fatalf("workers complete: %v", err)
	}
	if msgs, err := topic.Receive(ctx, "workers", cloudcompat.MessagingReceiveOptions{}); err != nil || len(msgs) != 0 {
		t.Fatalf("workers after complete=%+v err=%v", msgs, err)
	}
	auditMsgs, err := topic.Receive(ctx, "audit", cloudcompat.MessagingReceiveOptions{})
	if err != nil || len(auditMsgs) != 1 {
		t.Fatalf("audit receive=%+v err=%v", auditMsgs, err)
	}
	if err := topic.Settle(ctx, "audit", cloudcompat.MessagingSettleCommand{
		LockToken: auditMsgs[0].LockToken, Action: cloudcompat.MessagingSettleDeadLetter, DeadLetterReason: "manual",
	}); err != nil {
		t.Fatalf("audit deadletter: %v", err)
	}
	if _, err := topic.Receive(ctx, "missing", cloudcompat.MessagingReceiveOptions{}); !errors.Is(err, cloudcompat.ErrMessagingSubscriptionNotFound) {
		t.Fatalf("missing subscription receive err=%v", err)
	}
	if err := topic.Settle(ctx, "missing", cloudcompat.MessagingSettleCommand{LockToken: "x", Action: cloudcompat.MessagingSettleComplete}); !errors.Is(err, cloudcompat.ErrMessagingSubscriptionNotFound) {
		t.Fatalf("missing subscription settle err=%v", err)
	}
	if err := backend.DeleteTopic(ctx, "demo", "events"); err != nil {
		t.Fatal(err)
	}
	if _, err := topic.Publish(ctx, cloudcompat.MessagingMessage{Body: "after-delete"}); !errors.Is(err, cloudcompat.ErrMessagingTopicNotFound) {
		t.Fatalf("publish after topic delete err=%v", err)
	}
}

func TestMessagingArtemisErrorsDoNotLeakMessagesOrTokens(t *testing.T) {
	ctx := context.Background()
	const credValue = "super-credValue-token-message-body"
	now := time.Date(2026, 12, 23, 13, 0, 0, 0, time.UTC)
	admin := newFakeArtemisMessagingAdmin()
	admin.ensureErr = errors.New("messaging-admin failed with token=" + credValue)
	backend, _ := newTestArtemisMessagingBackend(t, admin, &now)

	_, err := backend.CreateOrUpdateQueue(ctx, cloudcompat.MessagingQueueInfo{Namespace: "demo", Name: "orders"})
	if err == nil || !errors.Is(err, cloudcompat.ErrMessagingAdminUnavailable) || !errors.Is(err, ErrMessagingArtemisUnavailable) {
		t.Fatalf("admin failure err=%v", err)
	}
	if strings.Contains(err.Error(), credValue) {
		t.Fatalf("admin error leaked credValue: %v", err)
	}

	admin.ensureErr = nil
	admin.deleteErr = errors.New("delete failed " + credValue)
	if _, err := backend.CreateOrUpdateQueue(ctx, cloudcompat.MessagingQueueInfo{Namespace: "demo", Name: "orders"}); err != nil {
		t.Fatal(err)
	}
	if err := backend.DeleteQueue(ctx, "demo", "orders"); err == nil || strings.Contains(err.Error(), credValue) {
		t.Fatalf("delete error=%v", err)
	}
	admin.deleteErr = nil

	// Provider resolution errors are also sanitized.
	leakyProvider, err := NewMessagingArtemisBackend(MessagingArtemisConfig{
		AdminProvider: func(context.Context, string) (MessagingArtemisAdmin, error) {
			return nil, errors.New("resolver token=" + credValue)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := leakyProvider.CreateOrUpdateQueue(ctx, cloudcompat.MessagingQueueInfo{Namespace: "demo", Name: "orders"}); err == nil || strings.Contains(err.Error(), credValue) {
		t.Fatalf("provider error leaked credValue: %v", err)
	}

	queue, err := backend.Queue(ctx, "demo", "orders")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := queue.Send(ctx, cloudcompat.MessagingMessage{Body: credValue}); err != nil {
		t.Fatalf("seed send: %v", err)
	}
	received, err := queue.Receive(ctx, cloudcompat.MessagingReceiveOptions{})
	if err != nil || len(received) != 1 {
		t.Fatalf("seed receive=%+v err=%v", received, err)
	}
	if err := queue.Settle(ctx, cloudcompat.MessagingSettleCommand{LockToken: credValue, Action: cloudcompat.MessagingSettleComplete}); err == nil ||
		!errors.Is(err, cloudcompat.ErrMessagingLockTokenInvalid) || strings.Contains(err.Error(), credValue) {
		t.Fatalf("invalid lock token err=%v", err)
	}
	missing := NewMessagingArtemisMemoryBackend(nil)
	missingQueue, err := missing.CreateOrUpdateQueue(ctx, cloudcompat.MessagingQueueInfo{Namespace: "demo", Name: "orders"})
	if err != nil || missingQueue.Name != "orders" {
		t.Fatalf("memory queue=%+v err=%v", missingQueue, err)
	}
	h, _ := missing.Queue(ctx, "demo", "orders")
	if _, err := h.Send(ctx, cloudcompat.MessagingMessage{Body: credValue}); err != nil {
		t.Fatal(err)
	}
	// Delete the underlying entity and ensure a later receive error does not
	// echo stored message material.
	if err := missing.DeleteQueue(ctx, "demo", "orders"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Receive(ctx, cloudcompat.MessagingReceiveOptions{}); err == nil || strings.Contains(err.Error(), credValue) {
		t.Fatalf("deleted queue receive err=%v", err)
	}
}

type consoleExecRuntime struct {
	*fakeRuntime
	commands [][]string
	envs     []map[string]string
	stdins   [][]byte
}

func (r *consoleExecRuntime) Exec(_ context.Context, _ string, command []string, env map[string]string, stdin []byte) ([]byte, error) {
	r.commands = append(r.commands, append([]string(nil), command...))
	copiedEnv := map[string]string{}
	for k, v := range env {
		copiedEnv[k] = v
	}
	r.envs = append(r.envs, copiedEnv)
	r.stdins = append(r.stdins, append([]byte(nil), stdin...))
	return nil, nil
}

func TestExecMessagingAdminConsoleUserNeverPassesPasswordInArgv(t *testing.T) {
	rt := &consoleExecRuntime{fakeRuntime: &fakeRuntime{}}
	admin := &execMessagingAdmin{p: &simpleProvider{rt: rt}, r: domain.Resource{UID: "broker"}}
	const consolePassword = "synthetic-console-secret"
	if err := admin.EnsureConsoleUser(context.Background(), "mc-alice", consolePassword); err != nil {
		t.Fatal(err)
	}
	if len(rt.commands) != 1 {
		t.Fatalf("commands=%v", rt.commands)
	}
	for _, arg := range rt.commands[0] {
		if strings.Contains(arg, consolePassword) {
			t.Fatalf("password leaked into argv: %v", rt.commands[0])
		}
	}
	if rt.envs[0]["MESSAGING_PASSWORD"] != consolePassword || string(rt.stdins[0]) != consolePassword {
		t.Fatalf("password not sent through env/stdin: env=%v stdin=%q", rt.envs[0], rt.stdins[0])
	}
	joined := strings.Join(rt.commands[0], " ")
	if !strings.Contains(joined, "addUser") || !strings.Contains(joined, "/dev/tcp/127.0.0.1/8161") || !strings.Contains(joined, "minicloud-console-user") {
		t.Fatalf("unexpected command: %v", rt.commands[0])
	}
	if strings.Contains(joined, "artemis user") {
		t.Fatalf("console user management must not spawn the slow Artemis JVM CLI: %v", rt.commands[0])
	}
	if err := admin.DisableConsoleUser(context.Background(), "mc-alice"); err != nil {
		t.Fatal(err)
	}
	if len(rt.commands) != 2 || !strings.Contains(strings.Join(rt.commands[1], " "), "remove") {
		t.Fatalf("unexpected disable command: %v", rt.commands)
	}
}
