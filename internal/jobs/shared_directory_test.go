package jobs

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/sharedservices"
	"github.com/philipota/minicloud/internal/store"
)

type sharedDirectoryFakeAdapter struct {
	serviceID string

	mu         sync.Mutex
	ensured    []sharedservices.Account
	updated    []sharedservices.Account
	disabled   []sharedservices.Account
	deleted    []sharedservices.Account
	ensureErr  error
	deleteErr  error
	reconciles int
}

func (a *sharedDirectoryFakeAdapter) ServiceID() string { return a.serviceID }

func (a *sharedDirectoryFakeAdapter) Ensure(_ context.Context, account sharedservices.Account) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensured = append(a.ensured, account)
	return a.ensureErr
}

func (a *sharedDirectoryFakeAdapter) Update(_ context.Context, account sharedservices.Account) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.updated = append(a.updated, account)
	return nil
}

func (a *sharedDirectoryFakeAdapter) Disable(_ context.Context, account sharedservices.Account) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.disabled = append(a.disabled, account)
	return nil
}

func (a *sharedDirectoryFakeAdapter) Delete(_ context.Context, account sharedservices.Account) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.deleted = append(a.deleted, account)
	return a.deleteErr
}

func (a *sharedDirectoryFakeAdapter) Reconcile(context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reconciles++
	return nil
}

func (a *sharedDirectoryFakeAdapter) setEnsureErr(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureErr = err
}

func (a *sharedDirectoryFakeAdapter) setDeleteErr(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.deleteErr = err
}

func (a *sharedDirectoryFakeAdapter) ensuredAccounts() []sharedservices.Account {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]sharedservices.Account(nil), a.ensured...)
}

func (a *sharedDirectoryFakeAdapter) deletedAccounts() []sharedservices.Account {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]sharedservices.Account(nil), a.deleted...)
}

func newSharedDirectoryStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open("file:" + filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st
}

func seedSharedDirectoryUser(t *testing.T, st *store.Store, subject string) (domain.Tenant, domain.Principal) {
	t.Helper()
	ctx := context.Background()
	tenantUID, err := domain.NewUID()
	if err != nil {
		t.Fatal(err)
	}
	ten := domain.Tenant{UID: tenantUID, Name: subject + "-tenant"}
	if err := st.CreateTenant(ctx, ten); err != nil {
		t.Fatal(err)
	}
	name := strings.ToUpper(subject[:1]) + subject[1:]
	user, err := st.UpsertUserBySubject(ctx, ten.UID, subject, subject+"@example.test", name, []string{"admins"})
	if err != nil {
		t.Fatal(err)
	}
	return ten, user
}

func newChatOnlyRuntime(t *testing.T, adapter sharedservices.Adapter) *sharedservices.Runtime {
	t.Helper()
	rt, err := sharedservices.NewRuntime(sharedservices.RuntimeConfig{
		Adapters: map[string]sharedservices.Adapter{sharedservices.ServiceChat: adapter},
	})
	if err != nil {
		t.Fatal(err)
	}
	return rt
}

func TestSharedDirectoryHandlerMetadata(t *testing.T) {
	handler := NewSharedDirectoryHandler(nil, nil)
	if handler.Name() != "directory-sync-shared" {
		t.Fatalf("Name=%q", handler.Name())
	}
	if handler.DefaultInterval() != 30*time.Second {
		t.Fatalf("DefaultInterval=%v", handler.DefaultInterval())
	}
	if handler.DefaultBatchSize() != 500 {
		t.Fatalf("DefaultBatchSize=%d", handler.DefaultBatchSize())
	}
	scopes, err := handler.Scopes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(scopes) != 1 || scopes[0].Key != "platform" {
		t.Fatalf("Scopes=%+v", scopes)
	}
}

func TestSharedDirectoryHandlerBackfillsAndSyncsConfiguredAccounts(t *testing.T) {
	ctx := context.Background()
	st := newSharedDirectoryStore(t)
	ten, user := seedSharedDirectoryUser(t, st, "alice")
	devs, err := st.CreateGroup(ctx, ten.UID, "devs")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddGroupMember(ctx, devs.UID, user.UID); err != nil {
		t.Fatal(err)
	}
	driveAccounts, err := st.ListSharedServiceAccounts(ctx, ten.UID, sharedservices.ServiceDrive)
	if err != nil {
		t.Fatal(err)
	}
	if len(driveAccounts) != 1 {
		t.Fatalf("drive accounts=%+v", driveAccounts)
	}
	if err := st.PurgeSharedServiceAccount(ctx, driveAccounts[0].UID); err != nil {
		t.Fatal(err)
	}

	adapter := &sharedDirectoryFakeAdapter{serviceID: sharedservices.ServiceChat}
	handler := NewSharedDirectoryHandler(st, newChatOnlyRuntime(t, adapter))
	result, err := handler.Run(ctx, Scope{Key: "platform"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Processed != 4 || result.Succeeded != 1 || result.Skipped != 3 || result.Failed != 0 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.Cursor == "" {
		t.Fatal("expected handler to report a cursor")
	}

	all, err := st.ListSharedServiceAccountsAll(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(domain.DefaultSharedServiceIDs) {
		t.Fatalf("backfill did not restore missing accounts: %+v", all)
	}

	ensured := adapter.ensuredAccounts()
	if len(ensured) != 1 {
		t.Fatalf("chat Ensure calls=%d want=1", len(ensured))
	}
	got := ensured[0]
	if got.ServiceID != sharedservices.ServiceChat || got.TenantUID != ten.UID || got.PrincipalUID != user.UID {
		t.Fatalf("unexpected adapter account identity: %+v", got)
	}
	if got.Name != "Alice" || got.Email != "alice@example.test" {
		t.Fatalf("adapter account profile not populated: %+v", got)
	}
	if strings.Join(got.Groups, ",") != "admins,devs" {
		t.Fatalf("adapter account groups=%v want [admins devs]", got.Groups)
	}
	if got.Status != "Active" {
		t.Fatalf("adapter account status=%q", got.Status)
	}
}

func TestSharedDirectoryHandlerSkipsUnconfiguredServicesWithoutFailure(t *testing.T) {
	ctx := context.Background()
	st := newSharedDirectoryStore(t)
	ten, _ := seedSharedDirectoryUser(t, st, "bob")

	handler := NewSharedDirectoryHandler(st, nil)
	result, err := handler.Run(ctx, Scope{Key: "platform"}, "")
	if err != nil {
		t.Fatalf("nil runtime should skip unconfigured adapters without failure: %v", err)
	}
	if result.Processed != 4 || result.Skipped != 4 || result.Failed != 0 || result.Succeeded != 0 {
		t.Fatalf("unexpected result: %+v", result)
	}
	all, err := st.ListSharedServiceAccountsAll(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(domain.DefaultSharedServiceIDs) {
		t.Fatalf("unconfigured accounts should remain registered: %+v", all)
	}
}

func TestSharedDirectoryHandlerDeletesTombstonesAndPurgesOnlyAfterSuccess(t *testing.T) {
	ctx := context.Background()
	st := newSharedDirectoryStore(t)
	ten, user := seedSharedDirectoryUser(t, st, "carol")
	if err := st.DeletePrincipal(ctx, user.UID); err != nil {
		t.Fatal(err)
	}

	adapter := &sharedDirectoryFakeAdapter{serviceID: sharedservices.ServiceChat}
	adapter.setDeleteErr(errors.New("upstream refused Bearer top-secret-token password=hunter2"))
	handler := NewSharedDirectoryHandler(st, newChatOnlyRuntime(t, adapter))

	result, err := handler.Run(ctx, Scope{Key: "platform"}, "")
	if err == nil {
		t.Fatal("expected delete failure to be reported")
	}
	if result.Processed != 4 || result.Failed != 1 || result.Succeeded != 0 || result.Skipped != 3 {
		t.Fatalf("unexpected failed result: %+v", result)
	}
	msg := err.Error()
	for _, leaked := range []string{"top-secret-token", "hunter2", "Bearer"} {
		if strings.Contains(msg, leaked) {
			t.Fatalf("error leaked %q: %s", leaked, msg)
		}
	}
	if !strings.Contains(msg, "[redacted]") {
		t.Fatalf("error was not redacted: %s", msg)
	}
	deleted := adapter.deletedAccounts()
	if len(deleted) != 1 || deleted[0].Status != "Deleted" || deleted[0].PrincipalUID != user.UID {
		t.Fatalf("unexpected Delete calls: %+v", deleted)
	}
	remaining, err := st.ListSharedServiceAccountsAll(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 4 {
		t.Fatalf("failed tombstone must be retained: %+v", remaining)
	}

	adapter.setDeleteErr(nil)
	result, err = handler.Run(ctx, Scope{Key: "platform"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Processed != 4 || result.Failed != 0 || result.Succeeded != 1 || result.Skipped != 3 {
		t.Fatalf("unexpected retry result: %+v", result)
	}
	if calls := len(adapter.deletedAccounts()); calls != 2 {
		t.Fatalf("Delete calls after retry=%d want=2", calls)
	}
	remaining, err = st.ListSharedServiceAccountsAll(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 3 {
		t.Fatalf("confirmed chat tombstone was not purged: %+v", remaining)
	}
	for _, account := range remaining {
		if account.ServiceID == sharedservices.ServiceChat {
			t.Fatalf("chat tombstone still present: %+v", account)
		}
	}
}

func TestSharedDirectoryHandlerAggregatesSanitizedAdapterErrors(t *testing.T) {
	ctx := context.Background()
	st := newSharedDirectoryStore(t)
	ten, _ := seedSharedDirectoryUser(t, st, "dave")
	if _, err := st.UpsertUserBySubject(ctx, ten.UID, "erin", "erin@example.test", "Erin", nil); err != nil {
		t.Fatal(err)
	}

	adapter := &sharedDirectoryFakeAdapter{serviceID: sharedservices.ServiceChat}
	leakedPassword := "leaked-password"
	adapter.setEnsureErr(errors.New("Authorization: Bearer leaked-bearer-token password=" + leakedPassword))
	handler := NewSharedDirectoryHandler(st, newChatOnlyRuntime(t, adapter))

	result, err := handler.Run(ctx, Scope{Key: "platform"}, "")
	if err == nil {
		t.Fatal("expected sanitized aggregate error")
	}
	if result.Processed != 8 || result.Failed != 2 || result.Succeeded != 0 || result.Skipped != 6 {
		t.Fatalf("unexpected result: %+v", result)
	}
	msg := err.Error()
	for _, leaked := range []string{"leaked-bearer-token", leakedPassword, "Bearer"} {
		if strings.Contains(msg, leaked) {
			t.Fatalf("aggregate error leaked %q: %s", leaked, msg)
		}
	}
	if got := strings.Count(msg, "[redacted]"); got < 2 {
		t.Fatalf("aggregate error did not redact both failures (%d): %s", got, msg)
	}
}
