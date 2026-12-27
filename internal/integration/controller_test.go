package integration

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeDirectoryObserver struct {
	state          DirectoryObservedState
	err            error
	calls          int
	gotIntegration ServiceIntegration
}

func (f *fakeDirectoryObserver) ObserveDirectory(_ context.Context, integration ServiceIntegration) (DirectoryObservedState, error) {
	f.calls++
	f.gotIntegration = integration
	return f.state, f.err
}

type fakeDirectoryApplier struct {
	result DirectoryApplyResult
	err    error
	calls  int
	got    DirectoryDesiredState
	gotCtx context.Context
}

func (f *fakeDirectoryApplier) ApplyDirectory(ctx context.Context, desired DirectoryDesiredState) (DirectoryApplyResult, error) {
	f.calls++
	f.gotCtx = ctx
	f.got = desired
	return f.result, f.err
}

func controllerTestIntegration() ServiceIntegration {
	return ServiceIntegration{
		ServiceID:    "chat",
		InstanceID:   "shared",
		TenantUID:    "tenant-1",
		Kind:         KindSaaS,
		Capabilities: []Capability{CapabilityOIDC, CapabilityDirectorySync},
		Config:       map[string]any{"password": "config-password-value"},
		SecretRefs:   map[string]string{"adminToken": "secret-admin-token-value"},
	}
}

var controllerSecretValues = []string{"secret-admin-token-value", "config-password-value"}

func controllerTestDesired() []DirectoryAccount {
	return []DirectoryAccount{
		{
			UID:          "u-alice",
			TenantUID:    "tenant-1",
			PrincipalUID: "p-alice",
			ServiceID:    "chat",
			ExternalID:   "ext-alice",
			Status:       "active",
			Name:         "Alice",
			Email:        "alice@example.test",
			Groups:       []string{"team-a", "team-b"},
			Roles:        []string{"admin"},
			Quota:        5,
		},
		{
			UID:          "u-bob",
			TenantUID:    "tenant-1",
			PrincipalUID: "p-bob",
			ServiceID:    "chat",
			ExternalID:   "ext-bob",
			Status:       "active",
			Name:         "Bob",
			Email:        "bob@example.test",
			Groups:       []string{"team-a"},
			Roles:        []string{"member"},
			Quota:        2,
		},
	}
}

func cloneControllerAccounts(accounts []DirectoryAccount) []DirectoryAccount {
	out := make([]DirectoryAccount, len(accounts))
	for i, account := range accounts {
		out[i] = account
		out[i].Groups = append([]string(nil), account.Groups...)
		out[i].Roles = append([]string(nil), account.Roles...)
	}
	return out
}

func assertNoControllerSecrets(t *testing.T, text string) {
	t.Helper()
	for _, secret := range controllerSecretValues {
		if strings.Contains(text, secret) {
			t.Fatalf("value leaked secret %q: %s", secret, text)
		}
	}
}

func TestControllerReconcileDirectoryNoDrift(t *testing.T) {
	integration := controllerTestIntegration()
	desired := controllerTestDesired()
	applier := &fakeDirectoryApplier{result: DirectoryApplyResult{Processed: len(desired)}}
	observer := &fakeDirectoryObserver{state: DirectoryObservedState{
		Observed: true,
		Accounts: cloneControllerAccounts(desired),
	}}
	registry := NewRegistry()
	if err := registry.Register(Binding{Integration: integration, Directory: applier, Observer: observer}); err != nil {
		t.Fatal(err)
	}
	ctrl := NewController(registry)

	result, err := ctrl.ReconcileDirectory(context.Background(), integration, desired, true)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if !result.Observed {
		t.Fatal("expected observed state")
	}
	if result.Drifted {
		t.Fatalf("unexpected drift: %s", result.Reason)
	}
	if result.Applied {
		t.Fatal("applier should not be marked applied")
	}
	if applier.calls != 0 {
		t.Fatalf("applier calls=%d, want 0", applier.calls)
	}
	if observer.calls != 1 {
		t.Fatalf("observer calls=%d, want 1", observer.calls)
	}
	if result.Result != (DirectoryApplyResult{}) {
		t.Fatalf("result=%+v, want zero", result.Result)
	}
}

func TestControllerReconcileDirectoryCanonicalComparison(t *testing.T) {
	integration := controllerTestIntegration()
	desired := controllerTestDesired()
	observed := cloneControllerAccounts(desired)
	observed[0], observed[1] = observed[1], observed[0]
	observed[1].Groups = []string{"team-b", "team-a"}
	applier := &fakeDirectoryApplier{}
	observer := &fakeDirectoryObserver{state: DirectoryObservedState{Observed: true, Accounts: observed}}
	registry := NewRegistry()
	if err := registry.Register(Binding{Integration: integration, Directory: applier, Observer: observer}); err != nil {
		t.Fatal(err)
	}

	result, err := NewController(registry).ReconcileDirectory(context.Background(), integration, desired, false)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if !result.Observed || result.Drifted || result.Applied {
		t.Fatalf("result=%+v, want observed non-drifted non-applied", result)
	}
	if applier.calls != 0 {
		t.Fatalf("applier calls=%d, want 0", applier.calls)
	}
}

func TestControllerReconcileDirectoryDetectsDriftAndRepairsOnRequest(t *testing.T) {
	integration := controllerTestIntegration()
	desired := controllerTestDesired()
	observed := cloneControllerAccounts(desired)
	observed[0].Roles = []string{"viewer"}
	observed[0].Groups = []string{"team-b"}
	applier := &fakeDirectoryApplier{result: DirectoryApplyResult{Processed: 2, Succeeded: 2}}
	observer := &fakeDirectoryObserver{state: DirectoryObservedState{Observed: true, Accounts: observed}}
	registry := NewRegistry()
	if err := registry.Register(Binding{Integration: integration, Directory: applier, Observer: observer}); err != nil {
		t.Fatal(err)
	}
	ctrl := NewController(registry)

	result, err := ctrl.ReconcileDirectory(context.Background(), integration, desired, false)
	if err != nil {
		t.Fatalf("reconcile without repair: %v", err)
	}
	if !result.Observed || !result.Drifted {
		t.Fatalf("result=%+v, want observed and drifted", result)
	}
	if result.Applied {
		t.Fatal("drift should not be applied when repair=false")
	}
	if applier.calls != 0 {
		t.Fatalf("applier calls=%d, want 0", applier.calls)
	}
	for _, field := range []string{"roles", "groups"} {
		if !strings.Contains(result.Reason, field) {
			t.Fatalf("reason %q does not mention %s", result.Reason, field)
		}
	}
	assertNoControllerSecrets(t, result.Reason)

	result, err = ctrl.ReconcileDirectory(context.Background(), integration, desired, true)
	if err != nil {
		t.Fatalf("reconcile with repair: %v", err)
	}
	if !result.Observed || !result.Drifted || !result.Applied {
		t.Fatalf("result=%+v, want observed, drifted and applied", result)
	}
	if result.Result != applier.result {
		t.Fatalf("result=%+v, want %+v", result.Result, applier.result)
	}
	if applier.calls != 1 {
		t.Fatalf("applier calls=%d, want 1", applier.calls)
	}
	if applier.got.Integration.ServiceID != integration.ServiceID || applier.got.Integration.InstanceID != integration.InstanceID {
		t.Fatalf("applied integration=%+v", applier.got.Integration)
	}
	if len(applier.got.Accounts) != len(desired) {
		t.Fatalf("applied accounts=%d, want %d", len(applier.got.Accounts), len(desired))
	}
	assertNoControllerSecrets(t, result.Reason)
}

func TestControllerReconcileDirectoryDriftReasonsIncludeCountsAndIdentity(t *testing.T) {
	integration := controllerTestIntegration()
	desired := controllerTestDesired()
	observed := cloneControllerAccounts(desired[:1])
	observed[0].Status = "disabled"
	observed[0].Quota = 1
	applier := &fakeDirectoryApplier{}
	observer := &fakeDirectoryObserver{state: DirectoryObservedState{Observed: true, Accounts: observed}}
	registry := NewRegistry()
	if err := registry.Register(Binding{Integration: integration, Directory: applier, Observer: observer}); err != nil {
		t.Fatal(err)
	}

	result, err := NewController(registry).ReconcileDirectory(context.Background(), integration, desired, false)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if !result.Drifted {
		t.Fatal("expected drift")
	}
	for _, fragment := range []string{"count", "ext-alice", "status", "quota", "ext-bob"} {
		if !strings.Contains(result.Reason, fragment) {
			t.Fatalf("reason %q does not mention %q", result.Reason, fragment)
		}
	}
	assertNoControllerSecrets(t, result.Reason)
}

func TestControllerReconcileDirectoryWithoutObserverReapplies(t *testing.T) {
	integration := controllerTestIntegration()
	desired := controllerTestDesired()
	applier := &fakeDirectoryApplier{result: DirectoryApplyResult{Processed: 2, Succeeded: 2}}
	registry := NewRegistry()
	if err := registry.Register(Binding{Integration: integration, Directory: applier}); err != nil {
		t.Fatal(err)
	}

	result, err := NewController(registry).ReconcileDirectory(context.Background(), integration, desired, false)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if result.Observed || result.Drifted {
		t.Fatalf("result=%+v, want unobserved and non-drifted", result)
	}
	if !result.Applied {
		t.Fatal("expected idempotent reapply without observer")
	}
	if applier.calls != 1 {
		t.Fatalf("applier calls=%d, want 1", applier.calls)
	}
	if result.Result != applier.result {
		t.Fatalf("result=%+v, want %+v", result.Result, applier.result)
	}
	if len(applier.got.Accounts) != len(desired) {
		t.Fatalf("applied accounts=%d, want %d", len(applier.got.Accounts), len(desired))
	}
}

func TestControllerReconcileDirectoryWhenObserverCannotVerifyState(t *testing.T) {
	integration := controllerTestIntegration()
	desired := controllerTestDesired()
	applier := &fakeDirectoryApplier{result: DirectoryApplyResult{Processed: 2, Succeeded: 2}}
	observer := &fakeDirectoryObserver{state: DirectoryObservedState{Observed: false, Accounts: desired}}
	registry := NewRegistry()
	if err := registry.Register(Binding{Integration: integration, Directory: applier, Observer: observer}); err != nil {
		t.Fatal(err)
	}

	result, err := NewController(registry).ReconcileDirectory(context.Background(), integration, desired, false)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if result.Observed || result.Drifted {
		t.Fatalf("result=%+v, want unobserved non-drifted", result)
	}
	if !result.Applied || applier.calls != 1 {
		t.Fatalf("result=%+v calls=%d, want applied once", result, applier.calls)
	}
}

func TestControllerReconcileDirectoryRejectsMissingCapabilityAndAdapter(t *testing.T) {
	t.Run("missing capability", func(t *testing.T) {
		integration := controllerTestIntegration()
		integration.Capabilities = []Capability{CapabilityOIDC}
		applier := &fakeDirectoryApplier{}
		registry := NewRegistry()
		if err := registry.Register(Binding{Integration: integration, Directory: applier}); err != nil {
			t.Fatal(err)
		}
		_, err := NewController(registry).ReconcileDirectory(context.Background(), integration, controllerTestDesired(), true)
		if err == nil {
			t.Fatal("expected error for missing directory-sync capability")
		}
		if applier.calls != 0 {
			t.Fatalf("applier calls=%d, want 0", applier.calls)
		}
		assertNoControllerSecrets(t, err.Error())
	})

	t.Run("no directory adapter", func(t *testing.T) {
		integration := controllerTestIntegration()
		observer := &fakeDirectoryObserver{state: DirectoryObservedState{Observed: true, Accounts: controllerTestDesired()}}
		registry := NewRegistry()
		if err := registry.Register(Binding{Integration: integration, Observer: observer}); err != nil {
			t.Fatal(err)
		}
		_, err := NewController(registry).ReconcileDirectory(context.Background(), integration, controllerTestDesired(), true)
		if err == nil {
			t.Fatal("expected error for missing directory adapter")
		}
		if observer.calls != 0 {
			t.Fatalf("observer calls=%d, want 0", observer.calls)
		}
		assertNoControllerSecrets(t, err.Error())
	})

	t.Run("no binding", func(t *testing.T) {
		integration := controllerTestIntegration()
		_, err := NewController(NewRegistry()).ReconcileDirectory(context.Background(), integration, controllerTestDesired(), true)
		if err == nil {
			t.Fatal("expected error for missing binding")
		}
		assertNoControllerSecrets(t, err.Error())
	})

	t.Run("invalid integration", func(t *testing.T) {
		integration := controllerTestIntegration()
		integration.Kind = Kind("invalid")
		_, err := NewController(NewRegistry()).ReconcileDirectory(context.Background(), integration, controllerTestDesired(), true)
		if err == nil {
			t.Fatal("expected error for invalid integration")
		}
		assertNoControllerSecrets(t, err.Error())
	})

	t.Run("missing controller registry", func(t *testing.T) {
		integration := controllerTestIntegration()
		_, err := NewController(nil).ReconcileDirectory(context.Background(), integration, controllerTestDesired(), true)
		if err == nil {
			t.Fatal("expected error for missing registry")
		}
		assertNoControllerSecrets(t, err.Error())
	})
}

func TestControllerReconcileDirectorySanitizesAdapterErrors(t *testing.T) {
	t.Run("observer error", func(t *testing.T) {
		integration := controllerTestIntegration()
		observer := &fakeDirectoryObserver{err: errors.New("observe failed: Authorization: Bearer topsecretbearer " + "token" + "=supersecrettoken " + "password" + "=hunter2")}
		applier := &fakeDirectoryApplier{}
		registry := NewRegistry()
		if err := registry.Register(Binding{Integration: integration, Directory: applier, Observer: observer}); err != nil {
			t.Fatal(err)
		}
		_, err := NewController(registry).ReconcileDirectory(context.Background(), integration, controllerTestDesired(), true)
		if err == nil {
			t.Fatal("expected observer error")
		}
		assertNoControllerSecrets(t, err.Error())
		for _, secret := range []string{"topsecretbearer", "supersecrettoken", "hunter2"} {
			if strings.Contains(err.Error(), secret) {
				t.Fatalf("error leaked %q: %s", secret, err.Error())
			}
		}
		if applier.calls != 0 {
			t.Fatalf("applier calls=%d, want 0 after observer failure", applier.calls)
		}
	})

	t.Run("applier error", func(t *testing.T) {
		integration := controllerTestIntegration()
		desired := controllerTestDesired()
		observed := cloneControllerAccounts(desired)
		observed[0].Roles = []string{"viewer"}
		observer := &fakeDirectoryObserver{state: DirectoryObservedState{Observed: true, Accounts: observed}}
		applier := &fakeDirectoryApplier{err: errors.New("apply failed: " + "client_secret" + "=appliersecret")}
		registry := NewRegistry()
		if err := registry.Register(Binding{Integration: integration, Directory: applier, Observer: observer}); err != nil {
			t.Fatal(err)
		}
		result, err := NewController(registry).ReconcileDirectory(context.Background(), integration, desired, true)
		if err == nil {
			t.Fatal("expected applier error")
		}
		if strings.Contains(err.Error(), "appliersecret") {
			t.Fatalf("error leaked applier secret: %s", err.Error())
		}
		if !result.Observed || !result.Drifted || result.Applied {
			t.Fatalf("result=%+v, want observed drifted not applied", result)
		}
	})
}

func TestNewControllerConfiguresRegistryAndClock(t *testing.T) {
	registry := NewRegistry()
	ctrl := NewController(registry)
	if ctrl.Registry != registry {
		t.Fatal("registry not configured")
	}
	if ctrl.Now == nil {
		t.Fatal("Now clock not configured")
	}
	fixed := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	ctrl.Now = func() time.Time { return fixed }
	if !ctrl.Now().Equal(fixed) {
		t.Fatal("Now clock override not honored")
	}
}

func TestControllerPreservesErrorIdentityAndUsesBindingDescriptor(t *testing.T) {
	integration := controllerTestIntegration()
	bindingIntegration := controllerTestIntegration()
	bindingIntegration.Config = map[string]any{"source": "binding"}
	observer := &fakeDirectoryObserver{err: context.Canceled}
	applier := &fakeDirectoryApplier{}
	registry := NewRegistry()
	if err := registry.Register(Binding{Integration: bindingIntegration, Directory: applier, Observer: observer}); err != nil {
		t.Fatal(err)
	}
	_, err := NewController(registry).ReconcileDirectory(context.Background(), integration, controllerTestDesired(), true)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error identity lost: %v", err)
	}

	observer.err = nil
	observer.state = DirectoryObservedState{Observed: false}
	if _, err := NewController(registry).ReconcileDirectory(context.Background(), integration, controllerTestDesired(), true); err != nil {
		t.Fatal(err)
	}
	if observer.gotIntegration.Config["source"] != "binding" {
		t.Fatalf("observer did not receive binding descriptor: %+v", observer.gotIntegration)
	}
	if applier.got.Integration.Config["source"] != "binding" {
		t.Fatalf("applier desired state did not use binding descriptor: %+v", applier.got.Integration)
	}
}

func TestControllerDetectsNameEmailDisabledDrift(t *testing.T) {
	integration := controllerTestIntegration()
	desired := controllerTestDesired()
	observed := cloneControllerAccounts(desired)
	observed[0].Name = "Different"
	observed[0].Email = "different@example.test"
	observed[0].Disabled = true
	observer := &fakeDirectoryObserver{state: DirectoryObservedState{Observed: true, Accounts: observed}}
	registry := NewRegistry()
	if err := registry.Register(Binding{Integration: integration, Directory: &fakeDirectoryApplier{}, Observer: observer}); err != nil {
		t.Fatal(err)
	}
	result, err := NewController(registry).ReconcileDirectory(context.Background(), integration, desired, false)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Drifted {
		t.Fatal("expected drift")
	}
	for _, field := range []string{"name", "email", "disabled"} {
		if !strings.Contains(result.Reason, field) {
			t.Fatalf("reason %q missing %s", result.Reason, field)
		}
	}
}
