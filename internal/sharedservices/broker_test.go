package sharedservices

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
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
	backend.err = errors.New("artemis failed: MESSAGING_PASSWORD=" + leaked)
	src := &fakeBrokerPasswordSource{value: leaked}
	adapter, _ := NewBrokerAdapter(BrokerConfig{Backend: backend, Password: src})
	for _, err := range []error{
		adapter.Ensure(context.Background(), brokerAccount("tenant-a", "principal-1")),
		adapter.Disable(context.Background(), brokerAccount("tenant-a", "principal-1")),
		adapter.Delete(context.Background(), brokerAccount("tenant-a", "principal-1")),
	} {
		if err == nil {
			t.Fatal("expected error")
		}
		if strings.Contains(err.Error(), leaked) || strings.Contains(err.Error(), "MESSAGING_PASSWORD") {
			t.Fatalf("adapter error leaked backend diagnostics: %v", err)
		}
		if !errors.Is(err, ErrBrokerConsoleUnavailable) {
			t.Fatalf("adapter error not sanitized sentinel: %v", err)
		}
	}
}

type blockingBrokerBackend struct {
	fakeBrokerBackend
	entered chan struct{}
	release chan struct{}
}

func (b *blockingBrokerBackend) EnsureAccount(ctx context.Context, tenantUID, principalUID, username, password string) error {
	select {
	case b.entered <- struct{}{}:
	default:
	}
	<-b.release
	return b.fakeBrokerBackend.EnsureAccount(ctx, tenantUID, principalUID, username, password)
}

func TestBrokerAdapterSerializesPerAccountOperations(t *testing.T) {
	backend := &blockingBrokerBackend{
		fakeBrokerBackend: *newFakeBrokerBackend(),
		entered:           make(chan struct{}, 2),
		release:           make(chan struct{}),
	}
	src := &fakeBrokerPasswordSource{value: "pw"}
	adapter, err := NewBrokerAdapter(BrokerConfig{Backend: backend, Password: src})
	if err != nil {
		t.Fatal(err)
	}
	account := brokerAccount("tenant-a", "principal-1")
	var wg sync.WaitGroup
	wg.Add(2)
	errs := make(chan error, 2)
	go func() { defer wg.Done(); errs <- adapter.Ensure(context.Background(), account) }()
	select {
	case <-backend.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("first Ensure did not reach backend")
	}
	go func() { defer wg.Done(); errs <- adapter.Ensure(context.Background(), account) }()
	select {
	case <-backend.entered:
		t.Fatal("second operation entered backend while the first still held the account lock")
	case <-time.After(100 * time.Millisecond):
	}
	close(backend.release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	backend.mu.Lock()
	calls := backend.ensureCalls
	backend.mu.Unlock()
	if calls != 2 {
		t.Fatalf("ensure calls=%d", calls)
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

type recordingBrokerDeleter struct {
	mu   sync.Mutex
	refs []string
}

func (d *recordingBrokerDeleter) Delete(_ context.Context, _, ref string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.refs = append(d.refs, ref)
	return nil
}

func TestDeleteBrokerAccountPasswordSerializesWithAccountLock(t *testing.T) {
	deleter := &recordingBrokerDeleter{}
	unlock := LockBrokerAccount("tenant-a", "principal-1")
	done := make(chan error, 1)
	go func() {
		done <- DeleteBrokerAccountPassword(context.Background(), deleter, "tenant-a", "principal-1")
	}()
	select {
	case err := <-done:
		t.Fatalf("password cleanup ran while account lock held: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	deleter.mu.Lock()
	defer deleter.mu.Unlock()
	if len(deleter.refs) != 1 || deleter.refs[0] != BrokerAccountPasswordRef("tenant-a", "principal-1") {
		t.Fatalf("deleted refs=%v", deleter.refs)
	}
}
