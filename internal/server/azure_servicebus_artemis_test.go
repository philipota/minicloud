package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/philipota/minicloud/internal/azurecompat"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/providers"
	"github.com/philipota/minicloud/internal/resources"
)

type serverArtemisServiceBusProvider struct {
	mu      sync.Mutex
	queues  map[string]bool
	topics  map[string]bool
	opened  []string
	failErr error
	ensured int
	deleted int
}

func newServerArtemisServiceBusProvider() *serverArtemisServiceBusProvider {
	return &serverArtemisServiceBusProvider{queues: map[string]bool{}, topics: map[string]bool{}}
}

func (p *serverArtemisServiceBusProvider) PlanUpdate(domain.Resource, domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}
func (p *serverArtemisServiceBusProvider) Apply(context.Context, domain.Operation, domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, map[string]any{}, map[string]string{}, nil
}
func (p *serverArtemisServiceBusProvider) OpenServiceBusArtemisAdmin(_ context.Context, resource domain.Resource) (providers.ServiceBusArtemisAdmin, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failErr != nil {
		return nil, p.failErr
	}
	p.opened = append(p.opened, resource.UID)
	return &serverArtemisServiceBusAdmin{provider: p}, nil
}

type serverArtemisServiceBusAdmin struct {
	provider *serverArtemisServiceBusProvider
}

func (a *serverArtemisServiceBusAdmin) EnsureQueue(_ context.Context, name string) error {
	a.provider.mu.Lock()
	defer a.provider.mu.Unlock()
	a.provider.ensured++
	a.provider.queues[name] = true
	return nil
}
func (a *serverArtemisServiceBusAdmin) DeleteQueue(_ context.Context, name string) error {
	a.provider.mu.Lock()
	defer a.provider.mu.Unlock()
	a.provider.deleted++
	delete(a.provider.queues, name)
	return nil
}
func (a *serverArtemisServiceBusAdmin) EnsureTopic(_ context.Context, name string) error {
	a.provider.mu.Lock()
	defer a.provider.mu.Unlock()
	a.provider.ensured++
	a.provider.topics[name] = true
	return nil
}
func (a *serverArtemisServiceBusAdmin) DeleteTopic(_ context.Context, name string) error {
	a.provider.mu.Lock()
	defer a.provider.mu.Unlock()
	a.provider.deleted++
	delete(a.provider.topics, name)
	return nil
}

func createServerArtemisServiceBusResource(t *testing.T, e *testEnv, name, uid string) domain.Resource {
	t.Helper()
	ctx := context.Background()
	projectUID, _ := domain.NewUID()
	if err := e.st.CreateProject(ctx, domain.Project{UID: projectUID, TenantUID: e.ten.UID, Name: "prod"}); err != nil {
		t.Fatal(err)
	}
	project, err := e.st.GetProject(ctx, e.ten.UID, projectUID)
	if err != nil {
		t.Fatal(err)
	}
	groupUID, _ := domain.NewUID()
	if err := e.st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: groupUID, ProjectUID: projectUID, Name: "default"}); err != nil {
		t.Fatal(err)
	}
	resource := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(e.ten.Name, project.Name, "default", "messaging", "broker", name),
		Name: name, Provider: "messaging", Type: "broker", APIVersion: "v1",
		Tenant: e.ten.Name, TenantUID: e.ten.UID,
		Subscription: project.Subscription, SubscriptionUID: project.SubscriptionUID,
		Project: project.Name, ProjectUID: project.UID,
		ResourceGroup: "default", GroupUID: groupUID,
		Location: "local", Plan: "small", Spec: json.RawMessage(`{"storageGb":10}`),
	}
	if err := e.st.CreateResource(ctx, resource); err != nil {
		t.Fatal(err)
	}
	return resource
}

func TestServiceBusArtemisServerAttachmentRefusesUnconfigured(t *testing.T) {
	e := newEnv(t)
	err := e.srv.AttachAzureServiceBusArtemis()
	if err == nil || !errors.Is(err, providers.ErrServiceBusArtemisUnavailable) || !errors.Is(err, azurecompat.ErrServiceBusAdminUnavailable) {
		t.Fatalf("AttachAzureServiceBusArtemis err=%v", err)
	}
	broker, admin := e.srv.azureServiceBusAdapters()
	if broker != nil || admin != nil {
		t.Fatalf("adapters wired despite refusal: broker=%v admin=%v", broker, admin)
	}
	status, raw, _ := serverAzureSBRequest(t, http.MethodPut,
		e.ts.URL+"/api/v1/azure/servicebus/demo/queues/orders", e.ownerToken, map[string]any{}, nil)
	if status != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured put queue=%d body=%s", status, raw)
	}
	if env := serverAzureSBDecodeError(t, raw); env.Error.Code != "ServiceUnavailable" {
		t.Fatalf("unconfigured error=%+v", env)
	}

	// The development memory fallback is available only through explicit opt-in.
	if err := e.srv.AttachAzureServiceBusArtemisConfig(AzureServiceBusArtemisConfig{AllowMemoryFallback: true}); err != nil {
		t.Fatalf("explicit memory fallback attach: %v", err)
	}
	status, raw, _ = serverAzureSBRequest(t, http.MethodPut,
		e.ts.URL+"/api/v1/azure/servicebus/demo/queues/orders", e.ownerToken, map[string]any{}, nil)
	if status != http.StatusCreated {
		t.Fatalf("fallback put queue=%d body=%s", status, raw)
	}
}

func TestServiceBusArtemisServerAttachmentAndRuntime(t *testing.T) {
	e := newEnv(t)
	provider := newServerArtemisServiceBusProvider()
	e.srv.deps.Resources.RegisterProvider("messaging", "broker", provider)
	if err := e.srv.AttachAzureServiceBusArtemis(); err != nil {
		t.Fatalf("AttachAzureServiceBusArtemis: %v", err)
	}
	base := e.ts.URL + "/api/v1/azure/servicebus/demo"

	// No matching messaging/broker resource yet: refusal, not memory fallback.
	status, raw, _ := serverAzureSBRequest(t, http.MethodPut, base+"/queues/orders", e.ownerToken, map[string]any{}, nil)
	if status != http.StatusServiceUnavailable {
		t.Fatalf("unmapped namespace put queue=%d body=%s", status, raw)
	}
	if env := serverAzureSBDecodeError(t, raw); env.Error.Code != "ServiceUnavailable" {
		t.Fatalf("unmapped namespace error=%+v", env)
	}

	brokerUID, _ := domain.NewUID()
	resource := createServerArtemisServiceBusResource(t, e, "demo", brokerUID)

	status, raw, _ = serverAzureSBRequest(t, http.MethodPut, base+"/queues/orders", e.ownerToken, map[string]any{"maxSizeInMegabytes": 1024}, nil)
	if status != http.StatusCreated {
		t.Fatalf("put queue=%d body=%s", status, raw)
	}
	provider.mu.Lock()
	queueEnsured := provider.queues["orders"]
	opened := append([]string(nil), provider.opened...)
	provider.mu.Unlock()
	if !queueEnsured {
		t.Fatalf("queue not ensured through Artemis provider: %+v", provider.queues)
	}
	if len(opened) == 0 || opened[0] != resource.UID {
		t.Fatalf("opened resources=%v want %s", opened, resource.UID)
	}

	status, raw, _ = serverAzureSBRequest(t, http.MethodPut, base+"/topics/events", e.ownerToken, map[string]any{"partitionCount": 2}, nil)
	if status != http.StatusCreated {
		t.Fatalf("put topic=%d body=%s", status, raw)
	}
	status, raw, _ = serverAzureSBRequest(t, http.MethodPut, base+"/topics/events/subscriptions/workers", e.ownerToken, map[string]any{"maxDeliveryCount": 5}, nil)
	if status != http.StatusCreated {
		t.Fatalf("put subscription=%d body=%s", status, raw)
	}
	status, raw, _ = serverAzureSBRequest(t, http.MethodGet, base+"/topics/events/subscriptions", e.readerToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"name":"workers"`) {
		t.Fatalf("list subscriptions=%d body=%s", status, raw)
	}

	const messageBody = "server-artemis-secret-message"
	status, raw, _ = serverAzureSBRequest(t, http.MethodPost, base+"/queues/orders/messages", e.ownerToken, map[string]any{
		"body":       messageBody,
		"properties": map[string]string{"tier": "server-secret-property"},
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("send queue message=%d body=%s", status, raw)
	}
	var sent azurecompat.ServiceBusMessage
	if err := json.Unmarshal(raw, &sent); err != nil {
		t.Fatal(err)
	}
	if sent.MessageID == "" || sent.Body != messageBody {
		t.Fatalf("sent=%+v body=%s", sent, raw)
	}
	status, raw, _ = serverAzureSBRequest(t, http.MethodGet, base+"/queues/orders/messages?maxMessages=5&peek=true", e.readerToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), messageBody) || strings.Contains(string(raw), `"lockToken":"`) {
		t.Fatalf("peek queue=%d body=%s", status, raw)
	}
	status, raw, _ = serverAzureSBRequest(t, http.MethodGet, base+"/queues/orders/messages?maxMessages=1", e.readerToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), messageBody) {
		t.Fatalf("receive queue=%d body=%s", status, raw)
	}
	var received struct {
		Messages []azurecompat.ServiceBusMessage `json:"messages"`
	}
	if err := json.Unmarshal(raw, &received); err != nil {
		t.Fatal(err)
	}
	if len(received.Messages) != 1 || received.Messages[0].LockToken == "" {
		t.Fatalf("received=%+v body=%s", received, raw)
	}
	status, raw, _ = serverAzureSBRequest(t, http.MethodPost,
		base+"/queues/orders/messages/"+received.Messages[0].LockToken+"/complete", e.ownerToken, map[string]any{}, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"settled":true`) {
		t.Fatalf("settle queue=%d body=%s", status, raw)
	}

	status, raw, _ = serverAzureSBRequest(t, http.MethodPost, base+"/topics/events/messages", e.ownerToken, map[string]any{"body": "topic-secret"}, nil)
	if status != http.StatusCreated {
		t.Fatalf("publish topic=%d body=%s", status, raw)
	}
	status, raw, _ = serverAzureSBRequest(t, http.MethodGet, base+"/topics/events/subscriptions/workers/messages", e.readerToken, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), "topic-secret") {
		t.Fatalf("receive subscription=%d body=%s", status, raw)
	}
	if err := json.Unmarshal(raw, &received); err != nil {
		t.Fatal(err)
	}
	if len(received.Messages) != 1 || received.Messages[0].LockToken == "" {
		t.Fatalf("received subscription=%+v body=%s", received, raw)
	}
	status, raw, _ = serverAzureSBRequest(t, http.MethodPost,
		base+"/topics/events/subscriptions/workers/messages/"+received.Messages[0].LockToken+"/abandon", e.ownerToken, map[string]any{}, nil)
	if status != http.StatusOK {
		t.Fatalf("abandon subscription=%d body=%s", status, raw)
	}

	// Missing entities and invalid locks must not echo message bodies or tokens.
	const secretLockToken = "secret-lock-token-value"
	status, raw, _ = serverAzureSBRequest(t, http.MethodPost, base+"/queues/missing/messages", e.ownerToken, map[string]any{"body": messageBody}, nil)
	if status != http.StatusNotFound || strings.Contains(string(raw), messageBody) {
		t.Fatalf("missing queue send=%d body=%s", status, raw)
	}
	status, raw, _ = serverAzureSBRequest(t, http.MethodPost,
		base+"/queues/orders/messages/"+secretLockToken+"/complete", e.ownerToken, map[string]any{}, nil)
	if status != http.StatusGone || strings.Contains(string(raw), secretLockToken) {
		t.Fatalf("invalid lock settle=%d body=%s", status, raw)
	}

	// Provider failures are sanitized before reaching the HTTP boundary.
	provider.mu.Lock()
	provider.failErr = errors.New("messaging-admin password" + "=" + "server-secret-token")
	provider.mu.Unlock()
	status, raw, _ = serverAzureSBRequest(t, http.MethodPut, base+"/queues/failing", e.ownerToken, map[string]any{}, nil)
	if status != http.StatusServiceUnavailable || strings.Contains(string(raw), "server-secret-token") {
		t.Fatalf("provider failure put queue=%d body=%s", status, raw)
	}
	provider.mu.Lock()
	provider.failErr = nil
	provider.mu.Unlock()

	status, raw, _ = serverAzureSBRequest(t, http.MethodDelete, base+"/queues/orders", e.ownerToken, nil, nil)
	if status != http.StatusNoContent {
		t.Fatalf("delete queue=%d body=%s", status, raw)
	}
	provider.mu.Lock()
	queueDeleted := !provider.queues["orders"]
	deleted := provider.deleted
	provider.mu.Unlock()
	if !queueDeleted || deleted == 0 {
		t.Fatalf("queue delete not delegated: queues=%+v deleted=%d", provider.queues, deleted)
	}
}

func TestServiceBusArtemisServerAttachAfterResourceCreationUsesLazyResolution(t *testing.T) {
	e := newEnv(t)
	provider := newServerArtemisServiceBusProvider()
	e.srv.deps.Resources.RegisterProvider("messaging", "broker", provider)
	if err := e.srv.AttachAzureServiceBusArtemis(); err != nil {
		t.Fatal(err)
	}
	createServerArtemisServiceBusResource(t, e, "later", "broker-later")
	status, raw, _ := serverAzureSBRequest(t, http.MethodPut,
		e.ts.URL+"/api/v1/azure/servicebus/later/queues/jobs", e.ownerToken, map[string]any{}, nil)
	if status != http.StatusCreated {
		t.Fatalf("lazy namespace queue create=%d body=%s", status, raw)
	}

	// Event Hubs host suffix normalization maps to the same namespace resource.
	status, raw, _ = serverAzureSBRequest(t, http.MethodPut,
		e.ts.URL+"/api/v1/azure/servicebus/later.servicebus.windows.net/queues/jobs2", e.ownerToken, map[string]any{}, nil)
	if status != http.StatusCreated {
		t.Fatalf("suffixed namespace queue create=%d body=%s", status, raw)
	}
}
