package sharedservices

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/chatjid"
	"github.com/philipota/minicloud/internal/domain"
)

func TestRuntimeLifecycleAcrossAllSharedAdapters(t *testing.T) {
	ctx := context.Background()
	accountBackend, accountSrv := newFakeAccountBackend(t)
	vpnBackend, vpnSrv := newFakeVPNBackend(t)
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	rt, err := NewRuntime(RuntimeConfig{
		Chat:  ChatConfig{HTTP: HTTPOptions{BaseURL: accountSrv.URL, BearerToken: "chat-token"}, Domain: "chat.example.test"},
		Drive: DriveConfig{HTTP: HTTPOptions{BaseURL: accountSrv.URL}, DefaultQuotaBytes: 2 << 30},
		Meet:  MeetConfig{HTTP: HTTPOptions{BaseURL: accountSrv.URL}, Domain: "meet.example.test", JWTSecret: "meet-jwt-secret", Clock: func() time.Time { return now }},
		VPN: VPNConfig{
			HTTP:     HTTPOptions{BaseURL: vpnSrv.URL, BearerToken: "vpn-token"},
			Endpoint: "vpn.example.test:51820", ServerPublicKey: testVPNServerKey(t),
			Clock: func() time.Time { return now },
		},
		Git: GitConfig{HTTP: HTTPOptions{BaseURL: accountSrv.URL, BearerToken: "git-token"}},
	})
	if err != nil {
		t.Fatalf("new runtime: %v", err)
	}
	ids := rt.ServiceIDs()
	if len(ids) != 5 || ids[0] != ServiceChat || ids[1] != ServiceDrive || ids[2] != ServiceGit || ids[3] != ServiceMeet || ids[4] != ServiceVPN {
		t.Fatalf("service ids=%v", ids)
	}

	accounts := []domain.SharedServiceAccount{
		{UID: "a-chat", TenantUID: "t1", PrincipalUID: "u1", ServiceID: ServiceChat, ExternalID: "t1:alice@chat.example.test", Status: "Active"},
		{UID: "a-drive", TenantUID: "t1", PrincipalUID: "u1", ServiceID: ServiceDrive, ExternalID: "t1:alice@drive.example.test", Status: "Active"},
		{UID: "a-meet", TenantUID: "t1", PrincipalUID: "u1", ServiceID: ServiceMeet, ExternalID: "t1:alice@meet.example.test", Status: "Active"},
		{UID: "a-vpn", TenantUID: "t1", PrincipalUID: "u1", ServiceID: ServiceVPN, ExternalID: "t1:alice@vpn.example.test", Status: "Active"},
		{UID: "a-git", TenantUID: "t1", PrincipalUID: "u1", ServiceID: ServiceGit, ExternalID: "t1:alice@git.example.test", Status: "Active", Roles: []string{"write"}},
	}
	if err := rt.EnsureAll(ctx, accounts); err != nil {
		t.Fatalf("ensure all: %v", err)
	}
	for _, account := range accounts {
		if account.ServiceID == ServiceVPN {
			stored, ok := vpnBackend.account(account.ExternalID)
			if !ok || stored["disabled"] != false {
				t.Fatalf("vpn account=%v ok=%v", stored, ok)
			}
			continue
		}
		stored, ok := accountBackend.account(account.ExternalID)
		if !ok || stored["disabled"] != false {
			t.Fatalf("%s account=%v ok=%v", account.ServiceID, stored, ok)
		}
	}

	// Update propagates profile changes for each adapter.
	accounts[0].Status = "Active"
	for i := range accounts {
		if err := rt.Update(ctx, accounts[i]); err != nil {
			t.Fatalf("update %s: %v", accounts[i].ServiceID, err)
		}
	}

	// Sync with Disabled status calls Disable for every service.
	for i := range accounts {
		accounts[i].Status = "Disabled"
		if err := rt.Sync(ctx, accounts[i]); err != nil {
			t.Fatalf("sync disabled %s: %v", accounts[i].ServiceID, err)
		}
	}
	for _, account := range accounts {
		if account.ServiceID == ServiceVPN {
			stored, _ := vpnBackend.account(account.ExternalID)
			if stored["disabled"] != true {
				t.Fatalf("vpn account not disabled: %v", stored)
			}
			continue
		}
		stored, _ := accountBackend.account(account.ExternalID)
		if stored["disabled"] != true {
			t.Fatalf("%s account not disabled: %v", account.ServiceID, stored)
		}
	}

	// Delete removes every account; Sync with Deleted maps to Delete.
	for i := range accounts {
		accounts[i].Status = "Deleted"
		if err := rt.Sync(ctx, accounts[i]); err != nil {
			t.Fatalf("sync deleted %s: %v", accounts[i].ServiceID, err)
		}
	}
	for _, account := range accounts {
		if account.ServiceID == ServiceVPN {
			if _, ok := vpnBackend.account(account.ExternalID); ok {
				t.Fatalf("vpn account still present: %s", account.ExternalID)
			}
			continue
		}
		if _, ok := accountBackend.account(account.ExternalID); ok {
			t.Fatalf("%s account still present: %s", account.ServiceID, account.ExternalID)
		}
	}

	if err := rt.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile all: %v", err)
	}
	if err := rt.ReconcileService(ctx, ServiceVPN); err != nil {
		t.Fatalf("reconcile vpn: %v", err)
	}
}

func TestRuntimeInjectedAdaptersAndErrors(t *testing.T) {
	ctx := context.Background()
	accountBackend, accountSrv := newFakeAccountBackend(t)
	rt, err := NewRuntime(RuntimeConfig{
		Chat: ChatConfig{HTTP: HTTPOptions{BaseURL: accountSrv.URL}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := rt.Adapter(ServiceChat); !ok {
		t.Fatal("chat adapter missing")
	}
	if _, ok := rt.Adapter(ServiceVPN); ok {
		t.Fatal("unexpected vpn adapter")
	}
	if !rt.Configured(ServiceChat) {
		t.Fatal("chat should be configured")
	}
	if rt.Configured(ServiceVPN) {
		t.Fatal("vpn should not be configured")
	}
	var nilRuntime *Runtime
	if nilRuntime.Configured(ServiceChat) {
		t.Fatal("nil runtime should not report configured adapter")
	}
	if err := rt.Ensure(ctx, domain.SharedServiceAccount{
		TenantUID: "t1", PrincipalUID: "u1", ServiceID: ServiceVPN, ExternalID: "t1:alice@vpn",
	}); !errors.Is(err, ErrServiceNotConfigured) {
		t.Fatalf("missing service err=%v", err)
	}
	if err := rt.ReconcileService(ctx, ServiceVPN); !errors.Is(err, ErrServiceNotConfigured) {
		t.Fatalf("missing reconcile err=%v", err)
	}
	if err := rt.Ensure(ctx, domain.SharedServiceAccount{
		TenantUID: "t1", PrincipalUID: "u1", ServiceID: "", ExternalID: "x",
	}); err == nil {
		t.Fatal("empty service accepted")
	}
	// An injected adapter takes precedence and is called directly.
	adapter, err := NewChatAdapter(ChatConfig{HTTP: HTTPOptions{BaseURL: accountSrv.URL}, Domain: "custom.test"})
	if err != nil {
		t.Fatal(err)
	}
	overridden, err := NewRuntime(RuntimeConfig{
		Chat:     ChatConfig{HTTP: HTTPOptions{BaseURL: "https://unused.invalid"}},
		Adapters: map[string]Adapter{ServiceChat: adapter},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := overridden.Ensure(ctx, domain.SharedServiceAccount{
		TenantUID: "t1", PrincipalUID: "u1", ServiceID: ServiceChat, ExternalID: "t1:bob",
	}); err != nil {
		t.Fatalf("injected adapter ensure: %v", err)
	}
	stored, ok := accountBackend.account("t1:bob")
	expectedJID, err := chatjid.CanonicalJID("t1:bob", "custom.test")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || stored["jid"] != expectedJID {
		t.Fatalf("injected adapter payload=%v ok=%v want jid %q", stored, ok, expectedJID)
	}
	// Invalid partial configs fail fast instead of silently falling back.
	if _, err := NewRuntime(RuntimeConfig{Meet: MeetConfig{Domain: "meet.partial.test"}}); err == nil {
		t.Fatal("partial meet config accepted")
	}
	if _, err := NewRuntime(RuntimeConfig{VPN: VPNConfig{Endpoint: "vpn.example.test:51820"}}); err == nil {
		t.Fatal("partial vpn config accepted")
	}
	if _, err := NewRuntime(RuntimeConfig{Adapters: map[string]Adapter{ServiceChat: nil}}); err == nil {
		t.Fatal("nil injected adapter accepted")
	}
}
