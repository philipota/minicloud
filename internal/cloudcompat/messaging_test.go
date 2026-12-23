package cloudcompat

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeMessagingQueue struct {
	messages []MessagingMessage
	settled  []MessagingSettleCommand
	peeks    []MessagingReceiveOptions
}

func (q *fakeMessagingQueue) Send(_ context.Context, message MessagingMessage) (MessagingMessage, error) {
	message.SequenceNumber = int64(len(q.messages) + 1)
	if message.LockToken == "" {
		message.LockToken = "lock-" + message.MessageID
	}
	q.messages = append(q.messages, message)
	return message, nil
}

func (q *fakeMessagingQueue) Receive(_ context.Context, opts MessagingReceiveOptions) ([]MessagingMessage, error) {
	q.peeks = append(q.peeks, opts)
	if len(q.messages) == 0 {
		return nil, nil
	}
	n := opts.MaxMessages
	if n <= 0 || n > len(q.messages) {
		n = len(q.messages)
	}
	return append([]MessagingMessage(nil), q.messages[:n]...), nil
}

func (q *fakeMessagingQueue) Settle(_ context.Context, cmd MessagingSettleCommand) error {
	if cmd.LockToken == "missing" {
		return ErrMessagingLockTokenInvalid
	}
	q.settled = append(q.settled, cmd)
	return nil
}

type fakeMessagingTopic struct {
	messages map[string][]MessagingMessage
	settled  []MessagingSettleCommand
}

func (t *fakeMessagingTopic) Publish(_ context.Context, message MessagingMessage) (MessagingMessage, error) {
	if t.messages == nil {
		t.messages = map[string][]MessagingMessage{}
	}
	message.SequenceNumber = int64(len(t.messages["*"]) + 1)
	message.LockToken = "topic-lock-" + message.MessageID
	t.messages["*"] = append(t.messages["*"], message)
	return message, nil
}

func (t *fakeMessagingTopic) Receive(_ context.Context, subscription string, _ MessagingReceiveOptions) ([]MessagingMessage, error) {
	return append([]MessagingMessage(nil), t.messages[subscription]...), nil
}

func (t *fakeMessagingTopic) Settle(_ context.Context, subscription string, cmd MessagingSettleCommand) error {
	t.settled = append(t.settled, cmd)
	return nil
}

type fakeMessagingBroker struct {
	queue *fakeMessagingQueue
	topic *fakeMessagingTopic
}

func (b *fakeMessagingBroker) Queue(_ context.Context, namespace, name string) (MessagingQueue, error) {
	if name == "missing" {
		return nil, ErrMessagingQueueNotFound
	}
	return b.queue, nil
}

func (b *fakeMessagingBroker) Topic(_ context.Context, namespace, name string) (MessagingTopic, error) {
	if name == "missing" {
		return nil, ErrMessagingTopicNotFound
	}
	return b.topic, nil
}

func fakeMessagingVerifier(now time.Time, calls *int) TokenVerifier {
	return TokenVerifierFunc(func(_ context.Context, raw string) (TokenClaims, error) {
		if calls != nil {
			*calls++
		}
		switch raw {
		case "sb-msi-token-sensitive":
			return TokenClaims{
				Subject: "sb-sub", ObjectID: "sb-object-1", TenantID: "tenant-1",
				Kind: TokenKindMSI, Audience: []string{AudienceMessaging},
				ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
			}, nil
		case "sb-spn-token-sensitive":
			return TokenClaims{
				Subject: "sb-spn-sub", ObjectID: "sb-spn-object", ClientID: "sb-client", TenantID: "tenant-1",
				Kind: TokenKindServicePrincipal, Scope: AudienceMessaging + "/.default",
				ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
			}, nil
		case "eh-token-sensitive":
			return TokenClaims{
				Subject: "eh-sub", ObjectID: "eh-object-1", TenantID: "tenant-1",
				Kind: TokenKindMSI, Audience: []string{AudienceMessagingEvents + "/.default"},
				ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
			}, nil
		case "storage-token-sensitive":
			return TokenClaims{
				Subject: "storage-sub", ObjectID: "storage-object-1", TenantID: "tenant-1",
				Kind: TokenKindMSI, Audience: []string{AudienceStorage + "/.default"},
				ExpiresAt: now.Add(time.Hour),
			}, nil
		case "expired-token-sensitive":
			return TokenClaims{
				Subject: "expired-sub", ObjectID: "expired-object", TenantID: "tenant-1",
				Kind: TokenKindMSI, Audience: []string{AudienceMessaging},
				ExpiresAt: now.Add(-time.Minute),
			}, nil
		case "disabled-token-sensitive":
			return TokenClaims{
				Subject: "disabled-sub", ObjectID: "disabled-object", TenantID: "tenant-1",
				Kind: TokenKindServicePrincipal, Scope: AudienceMessaging + "/.default",
				ExpiresAt: now.Add(time.Hour), Disabled: true,
			}, nil
		default:
			return TokenClaims{}, errors.New("verifier diagnostic " + raw)
		}
	})
}

func TestMessagingTokenGatewayJWTCBSAndRefusals(t *testing.T) {
	now := time.Now().UTC()
	calls := 0
	gateway, err := NewMessagingTokenGateway(MessagingTokenGatewayConfig{
		Verifier:  fakeMessagingVerifier(now, &calls),
		Now:       func() time.Time { return now },
		Namespace: "demo",
	})
	if err != nil {
		t.Fatal(err)
	}

	identity, err := gateway.Authenticate(context.Background(), "sb-msi-token-sensitive", MessagingOperationSend)
	if err != nil {
		t.Fatalf("authenticate send: %v", err)
	}
	if identity.Kind != TokenKindMSI || identity.PrincipalID != "sb-object-1" || identity.TenantID != "tenant-1" {
		t.Fatalf("identity=%+v", identity)
	}
	if strings.Contains(identity.String(), "sb-msi-token") || strings.Contains(identity.String(), "token-sensitive") {
		t.Fatalf("identity leaked token material: %s", identity.String())
	}

	identity, err = gateway.Authenticate(context.Background(), "sb-spn-token-sensitive", MessagingOperationReceive)
	if err != nil {
		t.Fatalf("authenticate receive: %v", err)
	}
	if identity.Kind != TokenKindServicePrincipal || identity.PrincipalID != "sb-spn-object" {
		t.Fatalf("spn identity=%+v", identity)
	}

	identity, err = gateway.Authenticate(context.Background(), "eh-token-sensitive", MessagingOperationPublish)
	if err != nil {
		t.Fatalf("authenticate secondary audience publish: %v", err)
	}
	if identity.PrincipalID != "eh-object-1" {
		t.Fatalf("secondary audience identity=%+v", identity)
	}

	// CBS put-token validation binds the audience to the configured namespace.
	cbsReq := MessagingCBSPutTokenRequest{
		Audience:  "amqp://demo.servicebus.windows.net/orders",
		TokenType: "jwt",
		Token:     "sb-msi-token-sensitive",
	}
	identity, err = gateway.AuthenticateCBSOperation(context.Background(), cbsReq, MessagingOperationSend)
	if err != nil {
		t.Fatalf("cbs authenticate: %v", err)
	}
	if identity.PrincipalID != "sb-object-1" {
		t.Fatalf("cbs identity=%+v", identity)
	}
	if _, err := gateway.ValidateCBSAudience("amqps://demo.servicebus.windows.net/orders", ""); err != nil {
		t.Fatalf("validate cbs audience: %v", err)
	}
	for _, aud := range []string{
		"https://demo.servicebus.windows.net/orders",
		"amqp://other.servicebus.windows.net/orders",
		"amqp://demo.example.test/orders",
		"amqp://demo.servicebus.windows.net/../orders",
		"amqp://user:pass@demo.servicebus.windows.net/orders",
	} {
		if _, err := gateway.ValidateCBSAudience(aud, ""); !errors.Is(err, ErrCBSAudience) {
			t.Fatalf("audience %q err=%v, want ErrCBSAudience", aud, err)
		}
	}

	// Unknown operations are refused without even invoking the verifier.
	beforeCalls := calls
	if _, err := gateway.Authenticate(context.Background(), "sb-msi-token-sensitive", MessagingOperation("schedule")); !errors.Is(err, ErrMessagingOperationUnsupported) {
		t.Fatalf("unsupported operation err=%v", err)
	}
	if calls != beforeCalls {
		t.Fatalf("verifier was called for an unsupported operation")
	}

	refusals := []struct {
		name string
		run  func() error
		want error
	}{
		{"jwt wrong audience", func() error {
			_, err := gateway.Authenticate(context.Background(), "storage-token-sensitive", MessagingOperationSend)
			return err
		}, ErrTokenAudience},
		{"jwt expired", func() error {
			_, err := gateway.Authenticate(context.Background(), "expired-token-sensitive", MessagingOperationSend)
			return err
		}, ErrTokenExpired},
		{"jwt disabled", func() error {
			_, err := gateway.Authenticate(context.Background(), "disabled-token-sensitive", MessagingOperationReceive)
			return err
		}, ErrTokenPrincipal},
		{"jwt verifier error", func() error {
			_, err := gateway.Authenticate(context.Background(), "unknown-token-sensitive", MessagingOperationReceive)
			return err
		}, ErrTokenInvalid},
		{"cbs token type", func() error {
			req := cbsReq
			req.TokenType = "sas"
			_, err := gateway.AuthenticateCBS(context.Background(), req)
			return err
		}, ErrCBSTokenType},
		{"cbs audience mismatch", func() error {
			req := cbsReq
			req.Audience = "amqp://other.servicebus.windows.net/orders"
			_, err := gateway.AuthenticateCBS(context.Background(), req)
			return err
		}, ErrCBSAudience},
		{"cbs jwt audience mismatch", func() error {
			req := cbsReq
			req.Token = "storage-token-sensitive"
			_, err := gateway.AuthenticateCBS(context.Background(), req)
			return err
		}, ErrTokenAudience},
	}
	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.run()
			if !errors.Is(err, tc.want) {
				t.Fatalf("err=%v, want %v", err, tc.want)
			}
			for _, secret := range []string{"token-sensitive", "sb-msi-token", "storage-token", "unknown-token", "verifier diagnostic"} {
				if strings.Contains(err.Error(), secret) {
					t.Fatalf("error leaked %q: %s", secret, err.Error())
				}
			}
		})
	}

	// A configured required permission that is absent from the service mapping
	// produces a scope refusal rather than an authorization bypass.
	tight, err := NewMessagingTokenGateway(MessagingTokenGatewayConfig{
		Verifier:           fakeMessagingVerifier(now, nil),
		Now:                func() time.Time { return now },
		RequiredPermission: "resources/delete",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tight.Authenticate(context.Background(), "sb-msi-token-sensitive", MessagingOperationSend); !errors.Is(err, ErrTokenScope) {
		t.Fatalf("required permission err=%v, want ErrTokenScope", err)
	}
	if _, err := NewMessagingTokenGateway(MessagingTokenGatewayConfig{}); !errors.Is(err, ErrTokenVerifierMissing) {
		t.Fatalf("missing verifier err=%v", err)
	}
}

func TestMessagingServiceSendReceiveSettleAndRefusals(t *testing.T) {
	now := time.Now().UTC()
	broker := &fakeMessagingBroker{queue: &fakeMessagingQueue{}, topic: &fakeMessagingTopic{messages: map[string][]MessagingMessage{}}}
	service, err := NewMessagingService(MessagingServiceConfig{
		Verifier:  fakeMessagingVerifier(now, nil),
		Now:       func() time.Time { return now },
		Namespace: "demo",
		Broker:    broker,
	})
	if err != nil {
		t.Fatal(err)
	}

	sent, identity, err := service.Send(context.Background(), "sb-msi-token-sensitive", MessagingSendRequest{
		Namespace: "demo",
		Queue:     "orders",
		Message:   MessagingMessage{Body: "hello", ContentType: "text/plain", Properties: map[string]string{"tier": "gold"}},
	})
	if err != nil {
		t.Fatalf("send queue: %v", err)
	}
	if sent.MessageID == "" || sent.SequenceNumber != 1 || identity.PrincipalID != "sb-object-1" {
		t.Fatalf("sent=%+v identity=%+v", sent, identity)
	}
	received, identity, err := service.Receive(context.Background(), "sb-msi-token-sensitive", MessagingReceiveRequest{
		Namespace:   "demo",
		Queue:       "orders",
		MaxMessages: 5,
		Peek:        true,
	})
	if err != nil {
		t.Fatalf("receive queue: %v", err)
	}
	if len(received) != 1 || received[0].Body != "hello" || received[0].Properties["tier"] != "gold" {
		t.Fatalf("received=%+v", received)
	}
	if len(broker.queue.peeks) != 1 || !broker.queue.peeks[0].Peek || broker.queue.peeks[0].MaxMessages != 5 {
		t.Fatalf("receive options=%+v", broker.queue.peeks)
	}
	if identity.PrincipalID != "sb-object-1" {
		t.Fatalf("receive identity=%+v", identity)
	}
	if _, err := service.Settle(context.Background(), "sb-msi-token-sensitive", MessagingSettleRequest{
		Namespace: "demo",
		Queue:     "orders",
		LockToken: received[0].LockToken,
		Action:    MessagingSettleComplete,
	}); err != nil {
		t.Fatalf("settle complete: %v", err)
	}
	if len(broker.queue.settled) != 1 || broker.queue.settled[0].Action != MessagingSettleComplete {
		t.Fatalf("settled=%+v", broker.queue.settled)
	}

	published, _, err := service.Send(context.Background(), "eh-token-sensitive", MessagingSendRequest{
		Namespace: "demo",
		Topic:     "events",
		Message:   MessagingMessage{Body: "event"},
	})
	if err != nil {
		t.Fatalf("publish topic: %v", err)
	}
	broker.topic.messages["workers"] = []MessagingMessage{published}
	topicReceived, _, err := service.Receive(context.Background(), "eh-token-sensitive", MessagingReceiveRequest{
		Namespace:    "demo",
		Topic:        "events",
		Subscription: "workers",
	})
	if err != nil || len(topicReceived) != 1 || topicReceived[0].Body != "event" {
		t.Fatalf("receive subscription=%+v err=%v", topicReceived, err)
	}
	if _, err := service.Settle(context.Background(), "eh-token-sensitive", MessagingSettleRequest{
		Namespace:        "demo",
		Topic:            "events",
		Subscription:     "workers",
		LockToken:        published.LockToken,
		Action:           MessagingSettleDeadLetter,
		DeadLetterReason: "bad-payload",
	}); err != nil {
		t.Fatalf("settle deadletter: %v", err)
	}

	refusals := []struct {
		name string
		run  func() error
		want error
	}{
		{"wrong cloud scope", func() error {
			_, _, err := service.Send(context.Background(), "storage-token-sensitive", MessagingSendRequest{Namespace: "demo", Queue: "orders", Message: MessagingMessage{Body: "x"}})
			return err
		}, ErrTokenAudience},
		{"missing target", func() error {
			_, _, err := service.Send(context.Background(), "sb-msi-token-sensitive", MessagingSendRequest{Namespace: "demo", Message: MessagingMessage{Body: "x"}})
			return err
		}, ErrMessagingInvalidRequest},
		{"ambiguous target", func() error {
			_, _, err := service.Send(context.Background(), "sb-msi-token-sensitive", MessagingSendRequest{Namespace: "demo", Queue: "q", Topic: "t", Message: MessagingMessage{Body: "x"}})
			return err
		}, ErrMessagingInvalidRequest},
		{"topic receive without subscription", func() error {
			_, _, err := service.Receive(context.Background(), "sb-msi-token-sensitive", MessagingReceiveRequest{Namespace: "demo", Topic: "events"})
			return err
		}, ErrMessagingInvalidRequest},
		{"queue settle without lock token", func() error {
			_, err := service.Settle(context.Background(), "sb-msi-token-sensitive", MessagingSettleRequest{Namespace: "demo", Queue: "orders", Action: MessagingSettleComplete})
			return err
		}, ErrMessagingLockTokenInvalid},
		{"unsupported settle action", func() error {
			_, err := service.Settle(context.Background(), "sb-msi-token-sensitive", MessagingSettleRequest{Namespace: "demo", Queue: "orders", LockToken: "l", Action: MessagingSettleAction("renew-lock")})
			return err
		}, ErrMessagingOperationUnsupported},
		{"missing queue", func() error {
			_, _, err := service.Send(context.Background(), "sb-msi-token-sensitive", MessagingSendRequest{Namespace: "demo", Queue: "missing", Message: MessagingMessage{Body: "x"}})
			return err
		}, ErrMessagingQueueNotFound},
		{"missing topic", func() error {
			_, _, err := service.Receive(context.Background(), "sb-msi-token-sensitive", MessagingReceiveRequest{Namespace: "demo", Topic: "missing", Subscription: "s"})
			return err
		}, ErrMessagingTopicNotFound},
	}
	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.run()
			if !errors.Is(err, tc.want) {
				t.Fatalf("err=%v, want %v", err, tc.want)
			}
		})
	}

	// Advisory operations are documented with a supported matrix and rejected
	// cleanly elsewhere.
	supported := SupportedMessagingOperations()
	seen := map[string]bool{}
	for _, op := range supported {
		seen[op] = true
	}
	for _, want := range []string{"send", "receive", "manage"} {
		if !seen[want] {
			t.Fatalf("supported operations missing %q: %v", want, supported)
		}
	}
	if _, err := ParseMessagingOperation("schedule"); !errors.Is(err, ErrMessagingOperationUnsupported) {
		t.Fatalf("schedule operation err=%v", err)
	}
	if _, err := ParseMessagingOperation(" manage "); err != nil {
		t.Fatalf("manage operation err=%v", err)
	}
	if perm, err := MessagingOperationManageWrite.Permission(); err != nil || perm != "resources/write" {
		t.Fatalf("manage-write permission=%q err=%v", perm, err)
	}
}
