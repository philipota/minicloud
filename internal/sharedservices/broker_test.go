package sharedservices

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

type fakeBrokerBackend struct {
	mu           sync.Mutex
	users        map[string]string // username -> password
	disabled     map[string]bool
	ensureCalls  int
	disableCalls int
	deleteCalls  int
	resetCalls   int
	err          error
}

func newFakeBrokerBackend() *fakeBrokerBackend {
	return &fakeBrokerBackend{users: map[string]string{}, disabled: map[string]bool{}}
}

func (b *fakeBrokerBackend) EnsureAccount(_ context.Context, tenantUID, principalUID, username, password string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureCalls++
	if b.err != nil {
		return b.err
	}
	b.users[username] = password
	delete(b.disabled, username)
	return nil
}

func (b *fakeBrokerBackend) DisableAccount(_ context.Context, _, _ string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.disableCalls++
	if b.err != nil {
		return b.err
	}
	for u := range b.users {
		b.disabled[u] = true
	}
	return nil
}

func (b *fakeBrokerBackend) DeleteAccount(_ context.Context, _, _ string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.deleteCalls++
	if b.err != nil {
		return b.err
	}
	b.users = map[string]string{}
	return nil
}

func (b *fakeBrokerBackend) ResetPassword(_ context.Context, _, _, password string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.resetCalls++
	if b.err != nil {
		return b.err
	}
	for u := range b.users {
		b.users[u] = password
	}
	return nil
}

type fakeBrokerPasswordSource struct {
	value    string
	err      error
	resolves int
}

func (p *fakeBrokerPasswordSource) Resolve(_ context.Context, _, _ string) (string, error) {
	p.resolves++
	if p.err != nil {
		return "", p.err
	}
	return p.value, nil
}

func brokerAccount(tenantUID, principalUID string) Account {
	return Account{
		UID:          principalUID,
		TenantUID:    tenantUID,
		PrincipalUID: principalUID,
		ServiceID:    ServiceBroker,
		ExternalID:   tenantUID + ":" + principalUID + "@broker.minicloud",
		Status:       "Active",
	}
}

func TestBrokerConsoleUsernameIsDeterministicAndTenantScoped(t *testing.T) {
	a := BrokerConsoleUsername("tenant-a", "principal-1")
	b := BrokerConsoleUsername("tenant-a", "principal-1")
	if a != b {
		t.Fatalf("username not deterministic: %q vs %q", a, b)
	}
	if BrokerConsoleUsername("tenant-a", "principal-1") == BrokerConsoleUsername("tenant-b", "principal-1") {
		t.Fatalf("username not tenant-scoped")
	}
	if !strings.HasPrefix(a, "mc-") || len(a) > 64 || strings.ContainsAny(a, ":/@.") {
		t.Fatalf("username not Artemis-safe: %q", a)
	}
}

func TestBrokerAdapterEnsureProvisionsAccountWithPassword(t *testing.T) {
	backend := newFakeBrokerBackend()
	src := &fakeBrokerPasswordSource{value: "generated-password-123"}
	adapter, err := NewBrokerAdapter(BrokerConfig{Backend: backend, Password: src})
	if err != nil {
		t.Fatal(err)
	}
	if adapter.ServiceID() != ServiceBroker {
		t.Fatalf("service id=%q", adapter.ServiceID())
	}
	account := brokerAccount("tenant-a", "principal-1")
	if err := adapter.Ensure(context.Background(), account); err != nil {
		t.Fatal(err)
	}
	username := BrokerConsoleUsername("tenant-a", "principal-1")
	if backend.users[username] != "generated-password-123" {
		t.Fatalf("console account not provisioned: %+v", backend.users)
	}
	if src.resolves != 1 {
		t.Fatalf("password resolves=%d", src.resolves)
	}
}

func TestBrokerAdapterDisableAndDelete(t *testing.T) {
	backend := newFakeBrokerBackend()
	src := &fakeBrokerPasswordSource{value: "pw"}
	adapter, _ := NewBrokerAdapter(BrokerConfig{Backend: backend, Password: src})
	account := brokerAccount("tenant-a", "principal-1")
	if err := adapter.Ensure(context.Background(), account); err != nil {
		t.Fatal(err)
	}
	if err := adapter.Disable(context.Background(), account); err != nil {
		t.Fatal(err)
	}
	if backend.disableCalls != 1 {
		t.Fatalf("disable calls=%d", backend.disableCalls)
	}
	if err := adapter.Delete(context.Background(), account); err != nil {
		t.Fatal(err)
	}
	if backend.deleteCalls != 1 || len(backend.users) != 0 {
		t.Fatalf("delete calls=%d users=%v", backend.deleteCalls, backend.users)
	}
}

func TestBrokerAdapterDisabledAccountIsNotProvisioned(t *testing.T) {
	backend := newFakeBrokerBackend()
	src := &fakeBrokerPasswordSource{value: "pw"}
	adapter, _ := NewBrokerAdapter(BrokerConfig{Backend: backend, Password: src})
	account := brokerAccount("tenant-a", "principal-1")
	account.Disabled = true
	if err := adapter.Ensure(context.Background(), account); err != nil {
		t.Fatal(err)
	}
	if backend.ensureCalls != 0 || backend.disableCalls != 1 {
		t.Fatalf("disabled account should disable, not ensure: ensure=%d disable=%d", backend.ensureCalls, backend.disableCalls)
	}
	if src.resolves != 0 {
		t.Fatalf("password must not be resolved for a disabled account")
	}
}

func TestBrokerAdapterErrorsDoNotLeakPassword(t *testing.T) {
	const leaked = "super-secret-password-value"
	backend := newFakeBrokerBackend()
	backend.err = errors.New("artemis failed: " + leaked)
	src := &fakeBrokerPasswordSource{value: leaked}
	adapter, _ := NewBrokerAdapter(BrokerConfig{Backend: backend, Password: src})
	err := adapter.Ensure(context.Background(), brokerAccount("tenant-a", "principal-1"))
	if err == nil {
		t.Fatal("expected error")
	}
	// The backend's own error may echo its own string, but the adapter must not
	// embed the password itself. Use a password distinct from the backend error.
	backend2 := newFakeBrokerBackend()
	backend2.err = errors.New("artemis unavailable")
	src2 := &fakeBrokerPasswordSource{value: leaked}
	adapter2, _ := NewBrokerAdapter(BrokerConfig{Backend: backend2, Password: src2})
	err2 := adapter2.Ensure(context.Background(), brokerAccount("tenant-a", "principal-1"))
	if err2 == nil || strings.Contains(err2.Error(), leaked) {
		t.Fatalf("adapter error leaked password: %v", err2)
	}
}

func TestNewBrokerAdapterRequiresBackendAndPassword(t *testing.T) {
	if _, err := NewBrokerAdapter(BrokerConfig{}); err == nil {
		t.Fatal("expected error without backend")
	}
	if _, err := NewBrokerAdapter(BrokerConfig{Backend: newFakeBrokerBackend()}); err == nil {
		t.Fatal("expected error without password source")
	}
}
