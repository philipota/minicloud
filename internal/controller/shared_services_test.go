package controller

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/jobs"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
)

type fakeSharedRuntime struct {
	mu       sync.Mutex
	calls    []domain.SharedServiceAccount
	failures map[string]error
}

func (f *fakeSharedRuntime) Sync(ctx context.Context, account domain.SharedServiceAccount) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, account)
	if err := f.failures[account.PrincipalUID+"/"+account.ServiceID]; err != nil {
		return err
	}
	return nil
}

func (f *fakeSharedRuntime) snapshot() []domain.SharedServiceAccount {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]domain.SharedServiceAccount, len(f.calls))
	copy(out, f.calls)
	return out
}

func (f *fakeSharedRuntime) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = nil
}

func newSharedServicesTestEngine(t *testing.T, rt SharedServiceRuntime) (*Engine, *store.Store, *audit.Logger) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	al := audit.NewLogger(st)
	ops := operations.NewManager(st, al)
	cat := catalog.NewRegistry()
	rsvc := resources.NewService(st, cat, ops, al, quota.NewService(st))
	eng := New(Deps{Store: st, Audit: al, Ops: ops, Resources: rsvc, Catalog: cat, SharedServices: rt})
	return eng, st, al
}

func seedSharedServiceTenantUser(t *testing.T, st *store.Store, name, subject string) (domain.Tenant, domain.Principal) {
	t.Helper()
	ctx := context.Background()
	uid, _ := domain.NewUID()
	ten := domain.Tenant{UID: uid, Name: name}
	if err := st.CreateTenant(ctx, ten); err != nil {
		t.Fatal(err)
	}
	return ten, seedSharedServiceUser(t, st, ten.UID, subject)
}

func seedSharedServiceUser(t *testing.T, st *store.Store, tenantUID, subject string) domain.Principal {
	t.Helper()
	p, err := st.UpsertUserBySubject(context.Background(), tenantUID, subject, subject+"@example.test", subject, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRunOnceBackfillsSharedServiceAccountsIdempotently(t *testing.T) {
	ctx := context.Background()
	rt := &fakeSharedRuntime{}
	eng, st, _ := newSharedServicesTestEngine(t, rt)
	ten, user := seedSharedServiceTenantUser(t, st, "acme", "alice")
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

	report, err := eng.RunOnce(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.SharedServices.Accounts != len(domain.DefaultSharedServiceIDs) ||
		report.SharedServices.Synced != len(domain.DefaultSharedServiceIDs) ||
		report.SharedServices.Failed != 0 || len(report.SharedServices.Errors) != 0 {
		t.Fatalf("shared services report=%+v", report.SharedServices)
	}
	calls := rt.snapshot()
	if len(calls) != len(domain.DefaultSharedServiceIDs) {
		t.Fatalf("sync calls=%d want=%d", len(calls), len(domain.DefaultSharedServiceIDs))
	}
	seen := map[string]bool{}
	for _, account := range calls {
		if account.TenantUID != ten.UID || account.PrincipalUID != user.UID || account.Status != "Active" {
			t.Fatalf("unexpected account synced: %+v", account)
		}
		seen[account.ServiceID] = true
	}
	for _, id := range domain.DefaultSharedServiceIDs {
		if !seen[id] {
			t.Fatalf("service %s was not backfilled: %+v", id, calls)
		}
	}

	// A second tick replays the idempotent Sync without duplicating accounts.
	report, err = eng.RunOnce(ctx, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if report.SharedServices.Accounts != 4 || report.SharedServices.Synced != 4 || report.SharedServices.Failed != 0 {
		t.Fatalf("second shared services report=%+v", report.SharedServices)
	}
	if calls := rt.snapshot(); len(calls) != 8 {
		t.Fatalf("idempotent replay calls=%d want=8", len(calls))
	}

	// Report JSON keeps the historical fields and adds sharedServices.
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"pendingProcessed", "pendingErrors", "reconcile", "backups", "purgedOperations", "credentialsCleaned", "sharedServices"} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("report JSON missing %q: %s", key, raw)
		}
	}
}

func TestRunOnceRetriesSharedServiceFailuresIndependently(t *testing.T) {
	ctx := context.Background()
	rt := &fakeSharedRuntime{failures: map[string]error{}}
	eng, st, al := newSharedServicesTestEngine(t, rt)
	ten, alice := seedSharedServiceTenantUser(t, st, "acme", "alice")
	bob := seedSharedServiceUser(t, st, ten.UID, "bob")
	secret := "super-secret-value"
	rt.failures[alice.UID+"/"+sharedservices.ServiceChat] = errors.New("upstream refused token=" + secret)
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

	report, err := eng.RunOnce(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.SharedServices.Accounts != 8 || report.SharedServices.Synced != 7 || report.SharedServices.Failed != 1 {
		t.Fatalf("first shared services report=%+v", report.SharedServices)
	}
	if len(report.SharedServices.Errors) != 1 {
		t.Fatalf("errors=%+v", report.SharedServices.Errors)
	}
	reported := report.SharedServices.Errors[0]
	if reported.AccountUID == "" || reported.TenantUID != ten.UID || reported.PrincipalUID != alice.UID ||
		reported.ServiceID != sharedservices.ServiceChat || reported.Status != "Active" {
		t.Fatalf("reported error identity=%+v", reported)
	}
	if strings.Contains(reported.Error, secret) || !strings.Contains(reported.Error, "[redacted]") {
		t.Fatalf("reported error not redacted: %q", reported.Error)
	}
	for _, account := range rt.snapshot() {
		if account.PrincipalUID == bob.UID && account.ServiceID == sharedservices.ServiceDrive && account.Status != "Active" {
			t.Fatalf("unexpected bob account=%+v", account)
		}
	}

	events, err := al.List(ctx, ten.UID, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Action != "shared.services.resync" || events[0].Result != "Failed" ||
		events[0].TargetUID != reported.AccountUID || events[0].TargetKind != "shared_service_account" {
		t.Fatalf("failure audit events=%+v", events)
	}
	auditRaw, _ := json.Marshal(events)
	if strings.Contains(string(auditRaw), secret) {
		t.Fatalf("audit leaked secret: %s", auditRaw)
	}

	// The failed account is retried on the next tick; the other accounts are
	// replayed idempotently and the failure audit remains the only failure.
	delete(rt.failures, alice.UID+"/"+sharedservices.ServiceChat)
	report, err = eng.RunOnce(ctx, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if report.SharedServices.Accounts != 8 || report.SharedServices.Synced != 8 ||
		report.SharedServices.Failed != 0 || len(report.SharedServices.Errors) != 0 {
		t.Fatalf("retry shared services report=%+v", report.SharedServices)
	}
	if calls := rt.snapshot(); len(calls) != 16 {
		t.Fatalf("retry calls=%d want=16", len(calls))
	}
	events, err = al.List(ctx, ten.UID, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("unexpected additional failure audits=%+v", events)
	}
}

func TestRunOnceSyncsDisabledAndSkipsDeletedSharedServiceAccounts(t *testing.T) {
	ctx := context.Background()
	rt := &fakeSharedRuntime{}
	eng, st, _ := newSharedServicesTestEngine(t, rt)
	ten, alice := seedSharedServiceTenantUser(t, st, "acme", "alice")
	bob := seedSharedServiceUser(t, st, ten.UID, "bob")
	if err := st.UpdateUserProfile(ctx, alice.UID, "alice", "alice@example.test", true); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

	report, err := eng.RunOnce(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.SharedServices.Accounts != 8 || report.SharedServices.Synced != 8 || report.SharedServices.Failed != 0 {
		t.Fatalf("disabled report=%+v", report.SharedServices)
	}
	aliceSeen := false
	for _, account := range rt.snapshot() {
		if account.PrincipalUID == alice.UID {
			aliceSeen = true
			if account.Status != "Disabled" {
				t.Fatalf("disabled account status=%q account=%+v", account.Status, account)
			}
		}
	}
	if !aliceSeen {
		t.Fatal("disabled account was not synchronized")
	}

	// Deleting a principal removes their registry accounts; they are no longer
	// synchronized on subsequent ticks while other accounts remain tracked.
	rt.reset()
	if err := st.DeletePrincipal(ctx, bob.UID); err != nil {
		t.Fatal(err)
	}
	report, err = eng.RunOnce(ctx, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if report.SharedServices.Accounts != 4 || report.SharedServices.Synced != 4 || report.SharedServices.Failed != 0 {
		t.Fatalf("deleted report=%+v", report.SharedServices)
	}
	for _, account := range rt.snapshot() {
		if account.PrincipalUID == bob.UID {
			t.Fatalf("deleted principal account still synchronized: %+v", account)
		}
		if account.TenantUID != ten.UID || account.PrincipalUID != alice.UID {
			t.Fatalf("unexpected account after delete: %+v", account)
		}
	}
}

type recordingSharedAdapter struct {
	serviceID      string
	mu             sync.Mutex
	ensured        []string
	updated        []string
	disabled       []string
	deleted        []string
	reconcileCount int
}

func (a *recordingSharedAdapter) ServiceID() string { return a.serviceID }
func (a *recordingSharedAdapter) Ensure(_ context.Context, account sharedservices.Account) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensured = append(a.ensured, account.Status)
	return nil
}
func (a *recordingSharedAdapter) Update(_ context.Context, account sharedservices.Account) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.updated = append(a.updated, account.Status)
	return nil
}
func (a *recordingSharedAdapter) Disable(_ context.Context, account sharedservices.Account) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.disabled = append(a.disabled, account.Status)
	return nil
}
func (a *recordingSharedAdapter) Delete(_ context.Context, account sharedservices.Account) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.deleted = append(a.deleted, account.Status)
	return nil
}
func (a *recordingSharedAdapter) Reconcile(context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reconcileCount++
	return nil
}

func TestSharedServiceSyncAppliesLifecycleStatusesThroughRuntimeAdapter(t *testing.T) {
	adapter := &recordingSharedAdapter{serviceID: sharedservices.ServiceChat}
	rt, err := sharedservices.NewRuntime(sharedservices.RuntimeConfig{
		Adapters: map[string]sharedservices.Adapter{sharedservices.ServiceChat: adapter},
	})
	if err != nil {
		t.Fatal(err)
	}
	eng := New(Deps{SharedServices: rt})
	accounts := []domain.SharedServiceAccount{
		{UID: "a1", TenantUID: "t1", PrincipalUID: "u1", ServiceID: sharedservices.ServiceChat, ExternalID: "t1:alice@chat", Status: "Active"},
		{UID: "a2", TenantUID: "t1", PrincipalUID: "u2", ServiceID: sharedservices.ServiceChat, ExternalID: "t1:bob@chat", Status: "Disabled"},
		{UID: "a3", TenantUID: "t1", PrincipalUID: "u3", ServiceID: sharedservices.ServiceChat, ExternalID: "t1:carol@chat", Status: "Deleted"},
	}
	report := eng.syncSharedServiceAccounts(context.Background(), accounts)
	if report.Accounts != 3 || report.Synced != 3 || report.Failed != 0 {
		t.Fatalf("report=%+v", report)
	}
	if len(adapter.ensured) != 1 || len(adapter.disabled) != 1 || len(adapter.deleted) != 1 {
		t.Fatalf("adapter calls ensure=%v disable=%v delete=%v", adapter.ensured, adapter.disabled, adapter.deleted)
	}
}

func TestSanitizeSharedServiceErrorDelegatesToJobsRedaction(t *testing.T) {
	cases := []struct {
		input  string
		secret string
	}{
		{"access_token=abc123", "abc123"},
		{"refresh_token=xyz", "xyz"},
		{"client_secret=shh", "shh"},
		{"GITHUB_TOKEN=" + "ghp_1234567890", "ghp_1234567890"},
		{"Authorization: Basic " + "dXNlcjpwYXNz", "dXNlcjpwYXNz"},
		{"password is abc", "abc"},
	}
	for _, tc := range cases {
		err := errors.New(tc.input)
		got := sanitizeSharedServiceError(err)
		if got != jobs.SanitizeError(err) {
			t.Fatalf("shared-services sanitizer diverges for %q: %q != %q", tc.input, got, jobs.SanitizeError(err))
		}
		if strings.Contains(got, tc.secret) || !strings.Contains(got, "[redacted]") {
			t.Fatalf("shared-services sanitizer leaked %q for %q: %q", tc.secret, tc.input, got)
		}
	}
}
