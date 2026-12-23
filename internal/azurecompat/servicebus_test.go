package azurecompat

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeServiceBusQueue struct {
	messages []ServiceBusMessage
	settled  []ServiceBusSettleCommand
	peeks    []ServiceBusReceiveOptions
}

func (q *fakeServiceBusQueue) Send(_ context.Context, message ServiceBusMessage) (ServiceBusMessage, error) {
	message.SequenceNumber = int64(len(q.messages) + 1)
	if message.LockToken == "" {
		message.LockToken = "lock-" + message.MessageID
	}
	q.messages = append(q.messages, message)
	return message, nil
}

func (q *fakeServiceBusQueue) Receive(_ context.Context, opts ServiceBusReceiveOptions) ([]ServiceBusMessage, error) {
	q.peeks = append(q.peeks, opts)
	if len(q.messages) == 0 {
		return nil, nil
	}
	n := opts.MaxMessages
	if n <= 0 || n > len(q.messages) {
		n = len(q.messages)
	}
	return append([]ServiceBusMessage(nil), q.messages[:n]...), nil
}

func (q *fakeServiceBusQueue) Settle(_ context.Context, cmd ServiceBusSettleCommand) error {
	if cmd.LockToken == "missing" {
		return ErrServiceBusLockTokenInvalid
	}
	q.settled = append(q.settled, cmd)
	return nil
}

type fakeServiceBusTopic struct {
	messages map[string][]ServiceBusMessage
	settled  []ServiceBusSettleCommand
}

func (t *fakeServiceBusTopic) Publish(_ context.Context, message ServiceBusMessage) (ServiceBusMessage, error) {
	if t.messages == nil {
		t.messages = map[string][]ServiceBusMessage{}
	}
	message.SequenceNumber = int64(len(t.messages["*"]) + 1)
	message.LockToken = "topic-lock-" + message.MessageID
	t.messages["*"] = append(t.messages["*"], message)
	return message, nil
}

func (t *fakeServiceBusTopic) Receive(_ context.Context, subscription string, _ ServiceBusReceiveOptions) ([]ServiceBusMessage, error) {
	return append([]ServiceBusMessage(nil), t.messages[subscription]...), nil
}

func (t *fakeServiceBusTopic) Settle(_ context.Context, subscription string, cmd ServiceBusSettleCommand) error {
	t.settled = append(t.settled, cmd)
	return nil
}

type fakeServiceBusBroker struct {
	queue *fakeServiceBusQueue
	topic *fakeServiceBusTopic
}

func (b *fakeServiceBusBroker) Queue(_ context.Context, namespace, name string) (ServiceBusQueue, error) {
	if name == "missing" {
		return nil, ErrServiceBusQueueNotFound
	}
	return b.queue, nil
}

func (b *fakeServiceBusBroker) Topic(_ context.Context, namespace, name string) (ServiceBusTopic, error) {
	if name == "missing" {
		return nil, ErrServiceBusTopicNotFound
	}
	return b.topic, nil
}

func fakeServiceBusVerifier(now time.Time, calls *int) TokenVerifier {
	return TokenVerifierFunc(func(_ context.Context, raw string) (TokenClaims, error) {
		if calls != nil {
			*calls++
		}
		switch raw {
		case "sb-msi-token-sensitive":
			return TokenClaims{
				Subject: "sb-sub", ObjectID: "sb-object-1", TenantID: "tenant-1",
				Kind: TokenKindMSI, Audience: []string{AudienceServiceBus},
				ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
			}, nil
		case "sb-spn-token-sensitive":
			return TokenClaims{
				Subject: "sb-spn-sub", ObjectID: "sb-spn-object", ClientID: "sb-client", TenantID: "tenant-1",
				Kind: TokenKindServicePrincipal, Scope: AudienceServiceBus + "/.default",
				ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
			}, nil
		case "eh-token-sensitive":
			return TokenClaims{
				Subject: "eh-sub", ObjectID: "eh-object-1", TenantID: "tenant-1",
				Kind: TokenKindMSI, Audience: []string{AudienceEventHubs + "/.default"},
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
				Kind: TokenKindMSI, Audience: []string{AudienceServiceBus},
				ExpiresAt: now.Add(-time.Minute),
			}, nil
		case "disabled-token-sensitive":
			return TokenClaims{
				Subject: "disabled-sub", ObjectID: "disabled-object", TenantID: "tenant-1",
				Kind: TokenKindServicePrincipal, Scope: AudienceServiceBus + "/.default",
				ExpiresAt: now.Add(time.Hour), Disabled: true,
			}, nil
		default:
			return TokenClaims{}, errors.New("verifier diagnostic " + raw)
		}
	})
}

func TestServiceBusTokenGatewayJWTCBSAndRefusals(t *testing.T) {
	now := time.Now().UTC()
	calls := 0
	gateway, err := NewServiceBusTokenGateway(ServiceBusTokenGatewayConfig{
		Verifier:  fakeServiceBusVerifier(now, &calls),
		Now:       func() time.Time { return now },
		Namespace: "demo",
	})
	if err != nil {
		t.Fatal(err)
	}

	identity, err := gateway.Authenticate(context.Background(), "sb-msi-token-sensitive", ServiceBusOperationSend)
	if err != nil {
		t.Fatalf("authenticate send: %v", err)
	}
	if identity.Kind != TokenKindMSI || identity.PrincipalID != "sb-object-1" || identity.TenantID != "tenant-1" {
		t.Fatalf("identity=%+v", identity)
	}
	if strings.Contains(identity.String(), "sb-msi-token") || strings.Contains(identity.String(), "token-sensitive") {
		t.Fatalf("identity leaked token material: %s", identity.String())
	}

	identity, err = gateway.Authenticate(context.Background(), "sb-spn-token-sensitive", ServiceBusOperationReceive)
	if err != nil {
		t.Fatalf("authenticate receive: %v", err)
	}
	if identity.Kind != TokenKindServicePrincipal || identity.PrincipalID != "sb-spn-object" {
		t.Fatalf("spn identity=%+v", identity)
	}

	identity, err = gateway.Authenticate(context.Background(), "eh-token-sensitive", ServiceBusOperationPublish)
	if err != nil {
		t.Fatalf("authenticate event hubs publish: %v", err)
	}
	if identity.PrincipalID != "eh-object-1" {
		t.Fatalf("event hubs identity=%+v", identity)
	}

	// CBS put-token validation binds the audience to the configured namespace.
	cbsReq := ServiceBusCBSPutTokenRequest{
		Audience:  "amqp://demo.servicebus.windows.net/orders",
		TokenType: "jwt",
		Token:     "sb-msi-token-sensitive",
	}
	identity, err = gateway.AuthenticateCBSOperation(context.Background(), cbsReq, ServiceBusOperationSend)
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
	if _, err := gateway.Authenticate(context.Background(), "sb-msi-token-sensitive", ServiceBusOperation("schedule")); !errors.Is(err, ErrServiceBusOperationUnsupported) {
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
			_, err := gateway.Authenticate(context.Background(), "storage-token-sensitive", ServiceBusOperationSend)
			return err
		}, ErrTokenAudience},
		{"jwt expired", func() error {
			_, err := gateway.Authenticate(context.Background(), "expired-token-sensitive", ServiceBusOperationSend)
			return err
		}, ErrTokenExpired},
		{"jwt disabled", func() error {
			_, err := gateway.Authenticate(context.Background(), "disabled-token-sensitive", ServiceBusOperationReceive)
			return err
		}, ErrTokenPrincipal},
		{"jwt verifier error", func() error {
			_, err := gateway.Authenticate(context.Background(), "unknown-token-sensitive", ServiceBusOperationReceive)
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
	tight, err := NewServiceBusTokenGateway(ServiceBusTokenGatewayConfig{
		Verifier:           fakeServiceBusVerifier(now, nil),
		Now:                func() time.Time { return now },
		RequiredPermission: "resources/delete",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tight.Authenticate(context.Background(), "sb-msi-token-sensitive", ServiceBusOperationSend); !errors.Is(err, ErrTokenScope) {
		t.Fatalf("required permission err=%v, want ErrTokenScope", err)
	}
	if _, err := NewServiceBusTokenGateway(ServiceBusTokenGatewayConfig{}); !errors.Is(err, ErrTokenVerifierMissing) {
		t.Fatalf("missing verifier err=%v", err)
	}
}

func TestServiceBusServiceSendReceiveSettleAndRefusals(t *testing.T) {
	now := time.Now().UTC()
	broker := &fakeServiceBusBroker{queue: &fakeServiceBusQueue{}, topic: &fakeServiceBusTopic{messages: map[string][]ServiceBusMessage{}}}
	service, err := NewServiceBusService(ServiceBusServiceConfig{
		Verifier:  fakeServiceBusVerifier(now, nil),
		Now:       func() time.Time { return now },
		Namespace: "demo",
		Broker:    broker,
	})
	if err != nil {
		t.Fatal(err)
	}

	sent, identity, err := service.Send(context.Background(), "sb-msi-token-sensitive", ServiceBusSendRequest{
		Namespace: "demo",
		Queue:     "orders",
		Message:   ServiceBusMessage{Body: "hello", ContentType: "text/plain", Properties: map[string]string{"tier": "gold"}},
	})
	if err != nil {
		t.Fatalf("send queue: %v", err)
	}
	if sent.MessageID == "" || sent.SequenceNumber != 1 || identity.PrincipalID != "sb-object-1" {
		t.Fatalf("sent=%+v identity=%+v", sent, identity)
	}
	received, identity, err := service.Receive(context.Background(), "sb-msi-token-sensitive", ServiceBusReceiveRequest{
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
	if _, err := service.Settle(context.Background(), "sb-msi-token-sensitive", ServiceBusSettleRequest{
		Namespace: "demo",
		Queue:     "orders",
		LockToken: received[0].LockToken,
		Action:    ServiceBusSettleComplete,
	}); err != nil {
		t.Fatalf("settle complete: %v", err)
	}
	if len(broker.queue.settled) != 1 || broker.queue.settled[0].Action != ServiceBusSettleComplete {
		t.Fatalf("settled=%+v", broker.queue.settled)
	}

	published, _, err := service.Send(context.Background(), "eh-token-sensitive", ServiceBusSendRequest{
		Namespace: "demo",
		Topic:     "events",
		Message:   ServiceBusMessage{Body: "event"},
	})
	if err != nil {
		t.Fatalf("publish topic: %v", err)
	}
	broker.topic.messages["workers"] = []ServiceBusMessage{published}
	topicReceived, _, err := service.Receive(context.Background(), "eh-token-sensitive", ServiceBusReceiveRequest{
		Namespace:    "demo",
		Topic:        "events",
		Subscription: "workers",
	})
	if err != nil || len(topicReceived) != 1 || topicReceived[0].Body != "event" {
		t.Fatalf("receive subscription=%+v err=%v", topicReceived, err)
	}
	if _, err := service.Settle(context.Background(), "eh-token-sensitive", ServiceBusSettleRequest{
		Namespace:        "demo",
		Topic:            "events",
		Subscription:     "workers",
		LockToken:        published.LockToken,
		Action:           ServiceBusSettleDeadLetter,
		DeadLetterReason: "bad-payload",
	}); err != nil {
		t.Fatalf("settle deadletter: %v", err)
	}

	refusals := []struct {
		name string
		run  func() error
		want error
	}{
		{"wrong azure scope", func() error {
			_, _, err := service.Send(context.Background(), "storage-token-sensitive", ServiceBusSendRequest{Namespace: "demo", Queue: "orders", Message: ServiceBusMessage{Body: "x"}})
			return err
		}, ErrTokenAudience},
		{"missing target", func() error {
			_, _, err := service.Send(context.Background(), "sb-msi-token-sensitive", ServiceBusSendRequest{Namespace: "demo", Message: ServiceBusMessage{Body: "x"}})
			return err
		}, ErrServiceBusInvalidRequest},
		{"ambiguous target", func() error {
			_, _, err := service.Send(context.Background(), "sb-msi-token-sensitive", ServiceBusSendRequest{Namespace: "demo", Queue: "q", Topic: "t", Message: ServiceBusMessage{Body: "x"}})
			return err
		}, ErrServiceBusInvalidRequest},
		{"topic receive without subscription", func() error {
			_, _, err := service.Receive(context.Background(), "sb-msi-token-sensitive", ServiceBusReceiveRequest{Namespace: "demo", Topic: "events"})
			return err
		}, ErrServiceBusInvalidRequest},
		{"queue settle without lock token", func() error {
			_, err := service.Settle(context.Background(), "sb-msi-token-sensitive", ServiceBusSettleRequest{Namespace: "demo", Queue: "orders", Action: ServiceBusSettleComplete})
			return err
		}, ErrServiceBusLockTokenInvalid},
		{"unsupported settle action", func() error {
			_, err := service.Settle(context.Background(), "sb-msi-token-sensitive", ServiceBusSettleRequest{Namespace: "demo", Queue: "orders", LockToken: "l", Action: ServiceBusSettleAction("renew-lock")})
			return err
		}, ErrServiceBusOperationUnsupported},
		{"missing queue", func() error {
			_, _, err := service.Send(context.Background(), "sb-msi-token-sensitive", ServiceBusSendRequest{Namespace: "demo", Queue: "missing", Message: ServiceBusMessage{Body: "x"}})
			return err
		}, ErrServiceBusQueueNotFound},
		{"missing topic", func() error {
			_, _, err := service.Receive(context.Background(), "sb-msi-token-sensitive", ServiceBusReceiveRequest{Namespace: "demo", Topic: "missing", Subscription: "s"})
			return err
		}, ErrServiceBusTopicNotFound},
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
	supported := SupportedServiceBusOperations()
	seen := map[string]bool{}
	for _, op := range supported {
		seen[op] = true
	}
	for _, want := range []string{"send", "receive", "manage"} {
		if !seen[want] {
			t.Fatalf("supported operations missing %q: %v", want, supported)
		}
	}
	if _, err := ParseServiceBusOperation("schedule"); !errors.Is(err, ErrServiceBusOperationUnsupported) {
		t.Fatalf("schedule operation err=%v", err)
	}
	if _, err := ParseServiceBusOperation(" manage "); err != nil {
		t.Fatalf("manage operation err=%v", err)
	}
	if perm, err := ServiceBusOperationManageWrite.Permission(); err != nil || perm != "resources/write" {
		t.Fatalf("manage-write permission=%q err=%v", perm, err)
	}
}
