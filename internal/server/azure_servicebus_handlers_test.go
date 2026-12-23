package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/azurecompat"
)

type serverFakeSBQueue struct {
	messages []azurecompat.ServiceBusMessage
	settled  []azurecompat.ServiceBusSettleCommand
	peeks    []azurecompat.ServiceBusReceiveOptions
}

func (q *serverFakeSBQueue) Send(_ context.Context, message azurecompat.ServiceBusMessage) (azurecompat.ServiceBusMessage, error) {
	message.SequenceNumber = int64(len(q.messages) + 1)
	message.LockToken = "queue-lock-" + message.MessageID
	q.messages = append(q.messages, message)
	return message, nil
}

func (q *serverFakeSBQueue) Receive(_ context.Context, opts azurecompat.ServiceBusReceiveOptions) ([]azurecompat.ServiceBusMessage, error) {
	q.peeks = append(q.peeks, opts)
	if len(q.messages) == 0 {
		return nil, nil
	}
	n := opts.MaxMessages
	if n <= 0 || n > len(q.messages) {
		n = len(q.messages)
	}
	return append([]azurecompat.ServiceBusMessage(nil), q.messages[:n]...), nil
}

func (q *serverFakeSBQueue) Settle(_ context.Context, cmd azurecompat.ServiceBusSettleCommand) error {
	if cmd.LockToken == "missing" {
		return azurecompat.ErrServiceBusLockTokenInvalid
	}
	q.settled = append(q.settled, cmd)
	return nil
}

type serverFakeSBTopic struct {
	messages []azurecompat.ServiceBusMessage
	settled  []azurecompat.ServiceBusSettleCommand
}

func (t *serverFakeSBTopic) Publish(_ context.Context, message azurecompat.ServiceBusMessage) (azurecompat.ServiceBusMessage, error) {
	message.SequenceNumber = int64(len(t.messages) + 1)
	message.LockToken = "topic-lock-" + message.MessageID
	t.messages = append(t.messages, message)
	return message, nil
}

func (t *serverFakeSBTopic) Receive(_ context.Context, subscription string, _ azurecompat.ServiceBusReceiveOptions) ([]azurecompat.ServiceBusMessage, error) {
	return append([]azurecompat.ServiceBusMessage(nil), t.messages...), nil
}

func (t *serverFakeSBTopic) Settle(_ context.Context, subscription string, cmd azurecompat.ServiceBusSettleCommand) error {
	t.settled = append(t.settled, cmd)
	return nil
}

type serverFakeSBBroker struct {
	queue *serverFakeSBQueue
	topic *serverFakeSBTopic
}

func (b *serverFakeSBBroker) Queue(_ context.Context, namespace, name string) (azurecompat.ServiceBusQueue, error) {
	if name == "missing" {
		return nil, azurecompat.ErrServiceBusQueueNotFound
	}
	return b.queue, nil
}

func (b *serverFakeSBBroker) Topic(_ context.Context, namespace, name string) (azurecompat.ServiceBusTopic, error) {
	if name == "missing" {
		return nil, azurecompat.ErrServiceBusTopicNotFound
	}
	return b.topic, nil
}

type serverFakeSBAdmin struct {
	queues        map[string]azurecompat.ServiceBusQueueInfo
	topics        map[string]azurecompat.ServiceBusTopicInfo
	subscriptions map[string]azurecompat.ServiceBusSubscriptionInfo
	nextETag      int
}

func newServerFakeSBAdmin() *serverFakeSBAdmin {
	return &serverFakeSBAdmin{
		queues:        map[string]azurecompat.ServiceBusQueueInfo{},
		topics:        map[string]azurecompat.ServiceBusTopicInfo{},
		subscriptions: map[string]azurecompat.ServiceBusSubscriptionInfo{},
	}
}

func (a *serverFakeSBAdmin) etag() string {
	a.nextETag++
	return `"` + string(rune('0'+a.nextETag)) + `"`
}

func (a *serverFakeSBAdmin) CreateOrUpdateQueue(_ context.Context, info azurecompat.ServiceBusQueueInfo) (azurecompat.ServiceBusQueueInfo, error) {
	key := info.Namespace + "/" + info.Name
	if info.Status == "" {
		info.Status = "Active"
	}
	info.ETag = a.etag()
	info.UpdatedAt = time.Now().UTC()
	if _, ok := a.queues[key]; !ok {
		info.CreatedAt = info.UpdatedAt
	}
	a.queues[key] = info
	return info, nil
}

func (a *serverFakeSBAdmin) GetQueue(_ context.Context, namespace, name string) (azurecompat.ServiceBusQueueInfo, error) {
	info, ok := a.queues[namespace+"/"+name]
	if !ok {
		return azurecompat.ServiceBusQueueInfo{}, azurecompat.ErrServiceBusQueueNotFound
	}
	return info, nil
}

func (a *serverFakeSBAdmin) ListQueues(_ context.Context, namespace string, opts azurecompat.ServiceBusListOptions) ([]azurecompat.ServiceBusQueueInfo, string, error) {
	items := make([]azurecompat.ServiceBusQueueInfo, 0)
	for _, info := range a.queues {
		if info.Namespace == namespace {
			items = append(items, info)
		}
	}
	// deterministic order for pagination
	for i := 0; i < len(items); i++ {
		for j := i + 1; j < len(items); j++ {
			if items[j].Name < items[i].Name {
				items[i], items[j] = items[j], items[i]
			}
		}
	}
	return fakePageItems(items, opts)
}

func (a *serverFakeSBAdmin) DeleteQueue(_ context.Context, namespace, name string) error {
	key := namespace + "/" + name
	if _, ok := a.queues[key]; !ok {
		return azurecompat.ErrServiceBusQueueNotFound
	}
	delete(a.queues, key)
	return nil
}

func (a *serverFakeSBAdmin) CreateOrUpdateTopic(_ context.Context, info azurecompat.ServiceBusTopicInfo) (azurecompat.ServiceBusTopicInfo, error) {
	key := info.Namespace + "/" + info.Name
	if info.Status == "" {
		info.Status = "Active"
	}
	info.ETag = a.etag()
	info.UpdatedAt = time.Now().UTC()
	if _, ok := a.topics[key]; !ok {
		info.CreatedAt = info.UpdatedAt
	}
	a.topics[key] = info
	return info, nil
}

func (a *serverFakeSBAdmin) GetTopic(_ context.Context, namespace, name string) (azurecompat.ServiceBusTopicInfo, error) {
	info, ok := a.topics[namespace+"/"+name]
	if !ok {
		return azurecompat.ServiceBusTopicInfo{}, azurecompat.ErrServiceBusTopicNotFound
	}
	return info, nil
}

func (a *serverFakeSBAdmin) ListTopics(_ context.Context, namespace string, opts azurecompat.ServiceBusListOptions) ([]azurecompat.ServiceBusTopicInfo, string, error) {
	items := make([]azurecompat.ServiceBusTopicInfo, 0)
	for _, info := range a.topics {
		if info.Namespace == namespace {
			items = append(items, info)
		}
	}
	return fakePageItems(items, opts)
}

func (a *serverFakeSBAdmin) DeleteTopic(_ context.Context, namespace, name string) error {
	key := namespace + "/" + name
	if _, ok := a.topics[key]; !ok {
		return azurecompat.ErrServiceBusTopicNotFound
	}
	delete(a.topics, key)
	return nil
}

func (a *serverFakeSBAdmin) CreateOrUpdateSubscription(_ context.Context, info azurecompat.ServiceBusSubscriptionInfo) (azurecompat.ServiceBusSubscriptionInfo, error) {
	key := info.Namespace + "/" + info.Topic + "/" + info.Name
	if info.Status == "" {
		info.Status = "Active"
	}
	info.ETag = a.etag()
	info.UpdatedAt = time.Now().UTC()
	if _, ok := a.subscriptions[key]; !ok {
		info.CreatedAt = info.UpdatedAt
	}
	a.subscriptions[key] = info
	return info, nil
}

func (a *serverFakeSBAdmin) GetSubscription(_ context.Context, namespace, topic, name string) (azurecompat.ServiceBusSubscriptionInfo, error) {
	info, ok := a.subscriptions[namespace+"/"+topic+"/"+name]
	if !ok {
		return azurecompat.ServiceBusSubscriptionInfo{}, azurecompat.ErrServiceBusSubscriptionNotFound
	}
	return info, nil
}

func (a *serverFakeSBAdmin) ListSubscriptions(_ context.Context, namespace, topic string, opts azurecompat.ServiceBusListOptions) ([]azurecompat.ServiceBusSubscriptionInfo, string, error) {
	items := make([]azurecompat.ServiceBusSubscriptionInfo, 0)
	for _, info := range a.subscriptions {
		if info.Namespace == namespace && info.Topic == topic {
			items = append(items, info)
		}
	}
	return fakePageItems(items, opts)
}

func (a *serverFakeSBAdmin) DeleteSubscription(_ context.Context, namespace, topic, name string) error {
	key := namespace + "/" + topic + "/" + name
	if _, ok := a.subscriptions[key]; !ok {
		return azurecompat.ErrServiceBusSubscriptionNotFound
	}
	delete(a.subscriptions, key)
	return nil
}

func fakePageItems[T any](items []T, opts azurecompat.ServiceBusListOptions) ([]T, string, error) {
	offset := 0
	if opts.SkipToken != "" {
		// Tokens are decimal offsets produced below.
		parsed, err := parseIntToken(opts.SkipToken)
		if err != nil {
			return nil, "", azurecompat.ErrServiceBusInvalidRequest
		}
		offset = parsed
	}
	top := opts.Top
	if top <= 0 {
		top = 100
	}
	if offset > len(items) {
		return nil, "", azurecompat.ErrServiceBusInvalidRequest
	}
	end := offset + top
	next := ""
	if end < len(items) {
		next = itoaToken(end)
	} else {
		end = len(items)
	}
	return append([]T(nil), items[offset:end]...), next, nil
}

func parseIntToken(raw string) (int, error) {
	n := 0
	if raw == "" {
		return 0, errors.New("empty")
	}
	for _, r := range raw {
		if r < '0' || r > '9' {
			return 0, errors.New("invalid token")
		}
		n = n*10 + int(r-'0')
	}
	return n, nil
}

func itoaToken(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func serverAzureSBRequest(t *testing.T, method, url, token string, payload any, headers map[string]string) (int, []byte, http.Header) {
	t.Helper()
	var reader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, raw, res.Header
}

func serverAzureSBDecodeError(t *testing.T, raw []byte) azurecompat.ErrorResponse {
	t.Helper()
	var env azurecompat.ErrorResponse
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("decode service bus error %q: %v", string(raw), err)
	}
	return env
}

func TestServiceBusHandlerManagementRuntimeRBACAndRefusals(t *testing.T) {
	e := newEnv(t)
	broker := &serverFakeSBBroker{queue: &serverFakeSBQueue{}, topic: &serverFakeSBTopic{}}
	admin := newServerFakeSBAdmin()
	e.srv.SetAzureServiceBusBackend(broker, admin)
	ts := httptest.NewServer(e.srv.AzureServiceBusHandler())
	t.Cleanup(ts.Close)
	base := ts.URL + "/api/v1/azure/servicebus/demo"

	// s.auth rejects unauthenticated callers.
	st, raw, _ := serverAzureSBRequest(t, http.MethodGet, base+"/queues", "", nil, nil)
	if st != http.StatusUnauthorized {
		t.Fatalf("unauth list queues=%d body=%s", st, raw)
	}

	// Reader can list/read, but cannot create or send.
	st, raw, _ = serverAzureSBRequest(t, http.MethodGet, base+"/queues", e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), `"value":[]`) {
		t.Fatalf("reader list queues=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodPut, base+"/queues/orders", e.readerToken, map[string]any{"maxSizeInMegabytes": 1024}, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), "1024") {
		t.Fatalf("reader put queue=%d body=%s", st, raw)
	}
	if env := serverAzureSBDecodeError(t, raw); env.Error.Code != "AuthorizationFailed" {
		t.Fatalf("reader put queue error=%+v", env)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost, base+"/queues/orders/messages", e.readerToken, map[string]any{"body": "reader-secret-message"}, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), "reader-secret-message") {
		t.Fatalf("reader send=%d body=%s", st, raw)
	}

	// Owner creates queues and a topic/subscription through management routes.
	st, raw, hdr := serverAzureSBRequest(t, http.MethodPut, base+"/queues/orders", e.ownerToken, map[string]any{"maxSizeInMegabytes": 1024}, nil)
	if st != http.StatusCreated {
		t.Fatalf("put queue=%d body=%s", st, raw)
	}
	if hdr.Get("x-ms-request-id") == "" {
		t.Fatalf("missing x-ms-request-id: %v", hdr)
	}
	var queue azurecompat.ServiceBusQueueInfo
	if err := json.Unmarshal(raw, &queue); err != nil {
		t.Fatal(err)
	}
	if queue.Name != "orders" || queue.Namespace != "demo" || queue.MaxSizeInMegabytes != 1024 || queue.ETag == "" {
		t.Fatalf("queue=%+v body=%s", queue, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodPut, base+"/queues/billing", e.ownerToken, map[string]any{}, nil)
	if st != http.StatusCreated {
		t.Fatalf("put second queue=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodGet, base+"/queues?$top=1", e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("list queue page=%d body=%s", st, raw)
	}
	var queuePage struct {
		Value    []azurecompat.ServiceBusQueueInfo `json:"value"`
		NextLink string                            `json:"nextLink"`
	}
	if err := json.Unmarshal(raw, &queuePage); err != nil {
		t.Fatal(err)
	}
	if len(queuePage.Value) != 1 || queuePage.NextLink == "" || !strings.Contains(queuePage.NextLink, "skiptoken") {
		t.Fatalf("queue page=%+v body=%s", queuePage, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodGet, ts.URL+queuePage.NextLink, e.readerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("list queue page2=%d body=%s", st, raw)
	}
	queuePage = struct {
		Value    []azurecompat.ServiceBusQueueInfo `json:"value"`
		NextLink string                            `json:"nextLink"`
	}{}
	if err := json.Unmarshal(raw, &queuePage); err != nil {
		t.Fatal(err)
	}
	if len(queuePage.Value) != 1 || queuePage.NextLink != "" {
		t.Fatalf("queue page2=%+v body=%s", queuePage, raw)
	}

	st, raw, _ = serverAzureSBRequest(t, http.MethodPut, base+"/topics/events", e.ownerToken, map[string]any{"partitionCount": 2}, nil)
	if st != http.StatusCreated {
		t.Fatalf("put topic=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodPut, base+"/topics/events/subscriptions/workers", e.ownerToken, map[string]any{"maxDeliveryCount": 5}, nil)
	if st != http.StatusCreated {
		t.Fatalf("put subscription=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodGet, base+"/topics/events/subscriptions/workers", e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), `"maxDeliveryCount":5`) {
		t.Fatalf("get subscription=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodGet, base+"/topics/events/subscriptions", e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), `"name":"workers"`) {
		t.Fatalf("list subscriptions=%d body=%s", st, raw)
	}

	// Runtime send/receive/settle on a queue; message body/properties never reach audit.
	const messageBody = "servicebus-secret-message-payload"
	const propertyValue = "gold-secret-property"
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost, base+"/queues/orders/messages", e.ownerToken, map[string]any{
		"body":       messageBody,
		"properties": map[string]string{"tier": propertyValue},
	}, nil)
	if st != http.StatusCreated {
		t.Fatalf("queue send=%d body=%s", st, raw)
	}
	var sent azurecompat.ServiceBusMessage
	if err := json.Unmarshal(raw, &sent); err != nil {
		t.Fatal(err)
	}
	if sent.MessageID == "" || sent.LockToken == "" || sent.Body != messageBody || sent.Properties["tier"] != propertyValue {
		t.Fatalf("sent=%+v body=%s", sent, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodGet, base+"/queues/orders/messages?maxMessages=5&peek=true", e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), messageBody) {
		t.Fatalf("queue receive=%d body=%s", st, raw)
	}
	if len(broker.queue.peeks) != 1 || !broker.queue.peeks[0].Peek || broker.queue.peeks[0].MaxMessages != 5 {
		t.Fatalf("receive options=%+v", broker.queue.peeks)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost, base+"/queues/orders/messages/"+sent.LockToken+"/complete", e.ownerToken, map[string]any{}, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), `"settled":true`) {
		t.Fatalf("settle complete=%d body=%s", st, raw)
	}
	if len(broker.queue.settled) != 1 || broker.queue.settled[0].Action != azurecompat.ServiceBusSettleComplete {
		t.Fatalf("settled=%+v", broker.queue.settled)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost, base+"/queues/orders/messages/"+sent.LockToken+"/renew-lock", e.ownerToken, nil, nil)
	if st != http.StatusNotImplemented {
		t.Fatalf("unsupported settle action=%d body=%s", st, raw)
	}
	if env := serverAzureSBDecodeError(t, raw); env.Error.Code != "OperationNotSupported" || !strings.Contains(env.Error.Message, "receive") {
		t.Fatalf("unsupported settle error=%+v", env)
	}

	// Topic publish, subscription receive and Event Hubs route alias.
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost, base+"/topics/events/messages", e.ownerToken, map[string]any{"body": messageBody}, nil)
	if st != http.StatusCreated {
		t.Fatalf("topic publish=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodGet, base+"/topics/events/subscriptions/workers/messages", e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), messageBody) {
		t.Fatalf("subscription receive=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost, base+"/eventhubs/events/messages", e.ownerToken, map[string]any{"body": "eventhub-alias"}, nil)
	if st != http.StatusCreated {
		t.Fatalf("eventhubs alias publish=%d body=%s", st, raw)
	}

	// Unsupported operations are refused cleanly with 501 OperationNotSupported.
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, base + "/queues/orders/sessions"},
		{http.MethodPut, base + "/queues/orders/rules/rule-1"},
		{http.MethodPost, base + "/queues/orders/messages/schedule"},
		{http.MethodGet, base + "/queues/orders/sessions/messages"},
	} {
		st, raw, hdr := serverAzureSBRequest(t, tc.method, tc.path, e.ownerToken, nil, nil)
		if st != http.StatusNotImplemented {
			t.Fatalf("%s %s status=%d body=%s", tc.method, tc.path, st, raw)
		}
		if hdr.Get("x-ms-request-id") == "" {
			t.Fatalf("missing request id: %v", hdr)
		}
		env := serverAzureSBDecodeError(t, raw)
		if env.Error.Code != "OperationNotSupported" || env.Error.RequestID == "" || env.Error.InnerError == nil {
			t.Fatalf("unsupported error=%+v body=%s", env, raw)
		}
	}

	// Scoped Azure servicebus audience works; another Azure scope is refused.
	_, me, _ := e.do("GET", "/api/v1/me", e.ownerToken, nil, nil)
	ownerUID := me["uid"].(string)
	serviceBusToken, _, err := e.srv.deps.Tokens.GenerateScoped(context.Background(), ownerUID, "sb-client", []string{azurecompat.AudienceServiceBus + "/.default"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost, base+"/queues/orders/messages", serviceBusToken, map[string]any{"body": "scoped-send"}, nil)
	if st != http.StatusCreated {
		t.Fatalf("servicebus scope send=%d body=%s", st, raw)
	}
	storageToken, _, err := e.srv.deps.Tokens.GenerateScoped(context.Background(), ownerUID, "sb-client", []string{azurecompat.AudienceStorage + "/.default"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodPut, base+"/queues/wrong-scope", storageToken, map[string]any{}, nil)
	if st != http.StatusForbidden || strings.Contains(string(raw), "wrong-scope") {
		t.Fatalf("storage scope put queue=%d body=%s", st, raw)
	}

	// Missing entity, delete and audit (no message payload or properties leak).
	st, raw, _ = serverAzureSBRequest(t, http.MethodGet, base+"/queues/missing", e.ownerToken, nil, nil)
	if st != http.StatusNotFound {
		t.Fatalf("missing queue=%d body=%s", st, raw)
	}
	if env := serverAzureSBDecodeError(t, raw); env.Error.Code != "NotFound" {
		t.Fatalf("missing queue error=%+v", env)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodDelete, base+"/queues/orders", e.ownerToken, nil, nil)
	if st != http.StatusNoContent {
		t.Fatalf("delete queue=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodGet, base+"/queues/orders", e.ownerToken, nil, nil)
	if st != http.StatusNotFound {
		t.Fatalf("get deleted queue=%d body=%s", st, raw)
	}

	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	auditJSON := string(mustJSON(events))
	for _, forbidden := range []string{messageBody, propertyValue, "reader-secret-message", "scoped-send"} {
		if strings.Contains(auditJSON, forbidden) {
			t.Fatalf("audit leaked %q: %s", forbidden, auditJSON)
		}
	}
	sbAudits := 0
	for _, ev := range events {
		if ev.Action == "azure.servicebus.request" {
			sbAudits++
			for _, forbidden := range []string{"body", "properties", "token", "password"} {
				if _, ok := ev.Details[forbidden]; ok {
					t.Fatalf("audit details contain %q: %+v", forbidden, ev)
				}
			}
		}
	}
	if sbAudits == 0 {
		t.Fatal("missing azure.servicebus.request audit events")
	}
}

func TestServiceBusTokenHandlerCBSJWTAndRefusals(t *testing.T) {
	e := newEnv(t)
	now := time.Now().UTC()
	const (
		msiToken     = "server-sb-msi-token-sensitive"
		spnToken     = "server-sb-spn-token-sensitive"
		ehToken      = "server-eh-token-sensitive"
		storageToken = "server-storage-token-sensitive"
		expiredToken = "server-expired-token-sensitive"
		unknownToken = "server-unknown-token-sensitive"
	)
	verifier := azurecompat.TokenVerifierFunc(func(_ context.Context, raw string) (azurecompat.TokenClaims, error) {
		switch raw {
		case msiToken:
			return azurecompat.TokenClaims{
				Subject: "sb-sub", ObjectID: "sb-object-1", TenantID: e.ten.UID,
				Kind: azurecompat.TokenKindMSI, Audience: []string{azurecompat.AudienceServiceBus},
				ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
			}, nil
		case spnToken:
			return azurecompat.TokenClaims{
				Subject: "sb-spn-sub", ObjectID: "sb-spn-object", ClientID: "sb-client", TenantID: e.ten.UID,
				Kind: azurecompat.TokenKindServicePrincipal, Scope: azurecompat.AudienceServiceBus + "/.default",
				ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
			}, nil
		case ehToken:
			return azurecompat.TokenClaims{
				Subject: "eh-sub", ObjectID: "eh-object-1", TenantID: e.ten.UID,
				Kind: azurecompat.TokenKindMSI, Audience: []string{azurecompat.AudienceEventHubs + "/.default"},
				ExpiresAt: now.Add(time.Hour),
			}, nil
		case storageToken:
			return azurecompat.TokenClaims{
				Subject: "storage-sub", ObjectID: "storage-object", TenantID: e.ten.UID,
				Kind: azurecompat.TokenKindMSI, Audience: []string{azurecompat.AudienceStorage + "/.default"},
				ExpiresAt: now.Add(time.Hour),
			}, nil
		case expiredToken:
			return azurecompat.TokenClaims{
				Subject: "expired-sub", ObjectID: "expired-object", TenantID: e.ten.UID,
				Kind: azurecompat.TokenKindMSI, Audience: []string{azurecompat.AudienceServiceBus},
				ExpiresAt: now.Add(-time.Minute),
			}, nil
		default:
			return azurecompat.TokenClaims{}, errors.New("verifier diagnostic " + raw)
		}
	})
	e.srv.SetAzureTokenVerifier(verifier)
	ts := httptest.NewServer(e.srv.AzureServiceBusTokenHandler())
	t.Cleanup(ts.Close)

	st, raw, hdr := serverAzureSBRequest(t, http.MethodPost, ts.URL+"/", "", map[string]any{
		"token": msiToken, "operation": "send",
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("jwt token=%d body=%s", st, raw)
	}
	if hdr.Get("x-ms-request-id") == "" {
		t.Fatalf("missing x-ms-request-id: %v", hdr)
	}
	var resp azureServiceBusTokenResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Authenticated || resp.Principal.PrincipalID != "sb-object-1" || resp.Principal.Kind != azurecompat.TokenKindMSI ||
		resp.Operation != "send" || resp.Permission != "resources/write" {
		t.Fatalf("jwt response=%+v body=%s", resp, raw)
	}
	if strings.Contains(string(raw), msiToken) {
		t.Fatalf("token response leaked token: %s", raw)
	}

	// SPN token through the Bearer header and Event Hubs audience.
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost, ts.URL+"/", spnToken, map[string]any{"operation": "receive", "permission": ""}, nil)
	if st != http.StatusOK || strings.Contains(string(raw), spnToken) {
		t.Fatalf("spn token=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost, ts.URL+"/", "", map[string]any{"token": ehToken, "operation": "publish"}, nil)
	if st != http.StatusOK || strings.Contains(string(raw), ehToken) {
		t.Fatalf("eventhubs token=%d body=%s", st, raw)
	}

	// CBS put-token validation.
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost, ts.URL+"/", "", map[string]any{
		"namespace": "demo",
		"audience":  "amqp://demo.servicebus.windows.net/orders",
		"tokenType": "jwt",
		"token":     msiToken,
		"operation": "send",
	}, nil)
	if st != http.StatusOK || strings.Contains(string(raw), msiToken) {
		t.Fatalf("cbs token=%d body=%s", st, raw)
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Authenticated || resp.Principal.PrincipalID != "sb-object-1" || resp.Namespace != "demo" {
		t.Fatalf("cbs response=%+v body=%s", resp, raw)
	}

	refusals := []struct {
		name       string
		payload    map[string]any
		wantStatus int
		wantCode   string
	}{
		{"missing token", map[string]any{"operation": "send"}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"wrong audience token", map[string]any{"token": storageToken, "operation": "send"}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"expired token", map[string]any{"token": expiredToken, "operation": "receive"}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"unknown verifier error", map[string]any{"token": unknownToken, "operation": "receive"}, http.StatusUnauthorized, "AuthenticationFailed"},
		{"unsupported operation", map[string]any{"token": msiToken, "operation": "schedule"}, http.StatusNotImplemented, "OperationNotSupported"},
		{"cbs wrong token type", map[string]any{
			"namespace": "demo", "audience": "amqp://demo.servicebus.windows.net/orders", "tokenType": "sas", "token": msiToken,
		}, http.StatusBadRequest, "InvalidRequest"},
		{"cbs wrong namespace", map[string]any{
			"namespace": "demo", "audience": "amqp://other.servicebus.windows.net/orders", "tokenType": "jwt", "token": msiToken,
		}, http.StatusBadRequest, "InvalidRequest"},
		{"cbs wrong suffix", map[string]any{
			"namespace": "demo", "audience": "amqp://demo.example.test/orders", "tokenType": "jwt", "token": msiToken,
		}, http.StatusBadRequest, "InvalidRequest"},
	}
	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			st, raw, hdr := serverAzureSBRequest(t, http.MethodPost, ts.URL+"/", "", tc.payload, nil)
			if st != tc.wantStatus {
				t.Fatalf("status=%d want=%d body=%s", st, tc.wantStatus, raw)
			}
			if hdr.Get("x-ms-request-id") == "" {
				t.Fatalf("missing x-ms-request-id: %v", hdr)
			}
			for _, secret := range []string{msiToken, spnToken, ehToken, storageToken, expiredToken, unknownToken, "verifier diagnostic"} {
				if strings.Contains(string(raw), secret) {
					t.Fatalf("error/response leaked %q: %s", secret, raw)
				}
			}
			env := serverAzureSBDecodeError(t, raw)
			if env.Error.Code != tc.wantCode || env.Error.RequestID == "" || env.Error.InnerError == nil {
				t.Fatalf("error=%+v body=%s", env, raw)
			}
		})
	}

	st, raw, _ = serverAzureSBRequest(t, http.MethodGet, ts.URL+"/", "", nil, nil)
	if st != http.StatusMethodNotAllowed {
		t.Fatalf("wrong token method=%d body=%s", st, raw)
	}
	if env := serverAzureSBDecodeError(t, raw); env.Error.Code != "MethodNotAllowed" {
		t.Fatalf("token method error=%+v", env)
	}

	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	auditJSON := string(mustJSON(events))
	for _, secret := range []string{msiToken, spnToken, ehToken, storageToken, expiredToken, unknownToken, "verifier diagnostic"} {
		if strings.Contains(auditJSON, secret) {
			t.Fatalf("audit leaked %q: %s", secret, auditJSON)
		}
	}
	tokenAudits := 0
	for _, ev := range events {
		if ev.Action == "azure.servicebus.token.authenticate" {
			tokenAudits++
		}
	}
	if tokenAudits == 0 {
		t.Fatal("missing azure.servicebus.token.authenticate audit event")
	}
}

func TestEventHubsAliasRoutesMirrorServiceBus(t *testing.T) {
	e := newEnv(t)
	broker := &serverFakeSBBroker{queue: &serverFakeSBQueue{}, topic: &serverFakeSBTopic{}}
	admin := newServerFakeSBAdmin()
	e.srv.SetAzureServiceBusBackend(broker, admin)

	// The alias is mounted with authentication and the same path adapter.
	st, raw, _ := serverAzureSBRequest(t, http.MethodPost,
		e.ts.URL+"/api/v1/azure/eventhubs/demo/eventhubs/events/messages",
		"", map[string]any{"body": "unauthenticated"}, nil)
	if st != http.StatusUnauthorized {
		t.Fatalf("eventhubs unauth publish=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost,
		e.ts.URL+"/api/v1/azure/eventhubs/demo/eventhubs/events/messages",
		e.ownerToken, map[string]any{"body": "eventhubs-alias-message"}, nil)
	if st != http.StatusCreated || !strings.Contains(string(raw), "eventhubs-alias-message") {
		t.Fatalf("eventhubs publish=%d body=%s", st, raw)
	}
	st, raw, _ = serverAzureSBRequest(t, http.MethodGet,
		e.ts.URL+"/api/v1/azure/eventhubs/demo/eventhubs/events/consumergroups/workers/messages",
		e.readerToken, nil, nil)
	if st != http.StatusOK || !strings.Contains(string(raw), "eventhubs-alias-message") {
		t.Fatalf("eventhubs receive=%d body=%s", st, raw)
	}

	const ehToken = "eventhubs-alias-msi-token-sensitive"
	verifier := azurecompat.TokenVerifierFunc(func(_ context.Context, raw string) (azurecompat.TokenClaims, error) {
		if raw != ehToken {
			return azurecompat.TokenClaims{}, errors.New("unknown token")
		}
		now := time.Now().UTC()
		return azurecompat.TokenClaims{
			Subject: "eh-sub", ObjectID: "eh-object", TenantID: e.ten.UID,
			Kind: azurecompat.TokenKindMSI, Audience: []string{azurecompat.AudienceEventHubs + "/.default"},
			ExpiresAt: now.Add(time.Hour), NotBefore: now.Add(-time.Minute),
		}, nil
	})
	e.srv.SetAzureTokenVerifier(verifier)
	st, raw, _ = serverAzureSBRequest(t, http.MethodPost, e.ts.URL+"/api/v1/azure/eventhubs/token", "", map[string]any{
		"token": ehToken, "operation": "send",
	}, nil)
	if st != http.StatusOK || strings.Contains(string(raw), ehToken) {
		t.Fatalf("eventhubs token=%d body=%s", st, raw)
	}
}
