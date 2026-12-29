package jobs

import (
	"context"
	"errors"
	"fmt"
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

	mu            sync.Mutex
	ensured       []sharedservices.Account
	updated       []sharedservices.Account
	disabled      []sharedservices.Account
	deleted       []sharedservices.Account
	ensureErr     error
	failPrincipal string
	deleteErr     error
	reconciles    int
}

func (a *sharedDirectoryFakeAdapter) ServiceID() string { return a.serviceID }

func (a *sharedDirectoryFakeAdapter) Ensure(_ context.Context, account sharedservices.Account) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensured = append(a.ensured, account)
	if a.failPrincipal != "" && account.PrincipalUID != a.failPrincipal {
		return nil
	}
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
	a.failPrincipal = ""
}

func (a *sharedDirectoryFakeAdapter) setEnsureErrFor(principalUID string, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureErr = err
	a.failPrincipal = principalUID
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

func directoryScope(tenantUID, serviceID string) Scope {
	return Scope{
		Key:         sharedDirectoryScopeKey(tenantUID, serviceID),
		TenantUID:   tenantUID,
		InstanceUID: serviceID,
	}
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
	ctx := context.Background()
	if _, err := handler.Scopes(ctx); err == nil {
		t.Fatal("expected store-required error from Scopes")
	}

	st := newSharedDirectoryStore(t)
	ten, _ := seedSharedDirectoryUser(t, st, "meta")
	handler = NewSharedDirectoryHandler(st, nil)
	scopes, err := handler.Scopes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(scopes) != len(domain.DefaultSharedServiceIDs) {
		t.Fatalf("Scopes=%+v", scopes)
	}
	seen := map[string]bool{}
	for _, scope := range scopes {
		if scope.TenantUID != ten.UID || scope.InstanceUID == "" {
			t.Fatalf("scope metadata incomplete: %+v", scope)
		}
		if scope.Key != sharedDirectoryScopeKey(ten.UID, scope.InstanceUID) {
			t.Fatalf("unexpected scope key: %+v", scope)
		}
		seen[scope.InstanceUID] = true
	}
	for _, serviceID := range domain.DefaultSharedServiceIDs {
		if !seen[serviceID] {
			t.Fatalf("missing scope for service %q: %+v", serviceID, scopes)
		}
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
	result, err := handler.Run(ctx, directoryScope(ten.UID, sharedservices.ServiceChat), "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Processed != 1 || result.Succeeded != 1 || result.Skipped != 0 || result.Failed != 0 {
		t.Fatalf("unexpected chat result: %+v", result)
	}
	if result.Cursor == "" {
		t.Fatal("expected handler to report a cursor")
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

	// Running the drive scope backfills the purged drive account and skips it
	// because only chat is configured.
	result, err = handler.Run(ctx, directoryScope(ten.UID, sharedservices.ServiceDrive), "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Processed != 1 || result.Skipped != 1 || result.Succeeded != 0 || result.Failed != 0 {
		t.Fatalf("unexpected drive result: %+v", result)
	}
	all, err := st.ListSharedServiceAccountsAll(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(domain.DefaultSharedServiceIDs) {
		t.Fatalf("backfill did not restore missing accounts: %+v", all)
	}
}

func TestSharedDirectoryHandlerSkipsUnconfiguredServicesWithoutFailure(t *testing.T) {
	ctx := context.Background()
	st := newSharedDirectoryStore(t)
	ten, _ := seedSharedDirectoryUser(t, st, "bob")

	handler := NewSharedDirectoryHandler(st, nil)
	result, err := handler.Run(ctx, directoryScope(ten.UID, sharedservices.ServiceChat), "")
	if err != nil {
		t.Fatalf("nil runtime should skip unconfigured adapters without failure: %v", err)
	}
	if result.Processed != 1 || result.Skipped != 1 || result.Failed != 0 || result.Succeeded != 0 {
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
	scope := directoryScope(ten.UID, sharedservices.ServiceChat)

	result, err := handler.Run(ctx, scope, "")
	if err == nil {
		t.Fatal("expected delete failure to be reported")
	}
	if result.Processed != 1 || result.Failed != 1 || result.Succeeded != 0 || result.Skipped != 0 {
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
	if len(remaining) != len(domain.DefaultSharedServiceIDs) {
		t.Fatalf("failed tombstone must be retained: %+v", remaining)
	}

	adapter.setDeleteErr(nil)
	result, err = handler.Run(ctx, scope, "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Processed != 1 || result.Failed != 0 || result.Succeeded != 1 || result.Skipped != 0 {
		t.Fatalf("unexpected retry result: %+v", result)
	}
	if calls := len(adapter.deletedAccounts()); calls != 2 {
		t.Fatalf("Delete calls after retry=%d want=2", calls)
	}
	remaining, err = st.ListSharedServiceAccountsAll(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != len(domain.DefaultSharedServiceIDs)-1 {
		t.Fatalf("confirmed chat tombstone was not purged: %+v", remaining)
	}
	for _, account := range remaining {
		if account.ServiceID == sharedservices.ServiceChat {
			t.Fatalf("chat tombstone still present: %+v", account)
		}
	}
}

func TestSharedDirectoryHandlerFailureDoesNotPinBatchCursor(t *testing.T) {
	ctx := context.Background()
	st := newSharedDirectoryStore(t)
	tenantUID, err := domain.NewUID()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTenant(ctx, domain.Tenant{UID: tenantUID, Name: "batch-fail"}); err != nil {
		t.Fatal(err)
	}
	users := make(map[string]bool, 3)
	for i := 0; i < 3; i++ {
		subject := fmt.Sprintf("batch-%02d", i)
		user, err := st.UpsertUserBySubject(ctx, tenantUID, subject, subject+"@example.test", subject, nil)
		if err != nil {
			t.Fatal(err)
		}
		users[user.UID] = true
	}
	chatAccounts, err := st.ListSharedServiceAccountsAll(ctx, tenantUID, sharedservices.ServiceChat)
	if err != nil {
		t.Fatal(err)
	}
	if len(chatAccounts) != len(users) {
		t.Fatalf("chat accounts=%d want=%d", len(chatAccounts), len(users))
	}
	failPrincipal := chatAccounts[0].PrincipalUID

	adapter := &sharedDirectoryFakeAdapter{serviceID: sharedservices.ServiceChat}
	leakedSecret := "batch-failure-secret"
	errText := "upstream Bearer token-value password" + "=" + leakedSecret
	adapter.setEnsureErrFor(failPrincipal, errors.New(errText))
	handler := NewSharedDirectoryHandler(st, newChatOnlyRuntime(t, adapter))
	handler.batchSize = 2
	sched := NewScheduler(st, nil)
	if err := sched.Register(handler); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

	report, err := sched.RunOnce(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.Failed != 1 || len(report.Errors) != 1 {
		t.Fatalf("first tick report=%+v", report)
	}
	if strings.Contains(report.Errors[0], leakedSecret) || !strings.Contains(report.Errors[0], "[redacted]") {
		t.Fatalf("first tick error not sanitized: %q", report.Errors[0])
	}
	chatScopeKey := sharedDirectoryScopeKey(tenantUID, sharedservices.ServiceChat)
	def, err := st.GetJobDefinition(ctx, handler.Name(), chatScopeKey)
	if err != nil {
		t.Fatal(err)
	}
	if def.TenantUID != tenantUID {
		t.Fatalf("definition tenant metadata missing: %+v", def)
	}
	if def.Status != "failed" || def.FailureCount != 1 || def.Cursor == "" || def.Cursor == "0" {
		t.Fatalf("partial progress was not persisted: %+v", def)
	}
	seenFirst := map[string]bool{}
	for _, account := range adapter.ensuredAccounts() {
		if users[account.PrincipalUID] && account.ServiceID == sharedservices.ServiceChat {
			seenFirst[account.PrincipalUID] = true
		}
	}
	if len(seenFirst) != 2 {
		t.Fatalf("first batch should process exactly 2 accounts, got %d", len(seenFirst))
	}
	firstCursor := def.Cursor

	report, err = sched.RunOnce(ctx, def.NextRunAt)
	if err != nil {
		t.Fatal(err)
	}
	if report.Failed != 1 {
		t.Fatalf("second tick did not retry failing scope: %+v", report)
	}
	def, err = st.GetJobDefinition(ctx, handler.Name(), chatScopeKey)
	if err != nil {
		t.Fatal(err)
	}
	if def.Cursor == firstCursor {
		t.Fatalf("cursor stayed pinned to the failing batch: %q", def.Cursor)
	}
	seenAfter := map[string]bool{}
	for _, account := range adapter.ensuredAccounts() {
		if users[account.PrincipalUID] && account.ServiceID == sharedservices.ServiceChat {
			seenAfter[account.PrincipalUID] = true
		}
	}
	if len(seenAfter) != len(users) {
		t.Fatalf("later accounts were starved: processed %d/%d bulk users after second tick", len(seenAfter), len(users))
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

	result, err := handler.Run(ctx, directoryScope(ten.UID, sharedservices.ServiceChat), "")
	if err == nil {
		t.Fatal("expected sanitized aggregate error")
	}
	if result.Processed != 2 || result.Failed != 2 || result.Succeeded != 0 || result.Skipped != 0 {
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

func TestSharedDirectoryFailureIsolatedPerServiceAndTenant(t *testing.T) {
	ctx := context.Background()
	st := newSharedDirectoryStore(t)
	tenA, userA := seedSharedDirectoryUser(t, st, "alpha")
	tenB, userB := seedSharedDirectoryUser(t, st, "beta")

	chatAdapter := &sharedDirectoryFakeAdapter{serviceID: sharedservices.ServiceChat}
	leaked := "isolation-secret"
	chatAdapter.setEnsureErrFor(userA.UID, errors.New("chat down password="+leaked))
	meetAdapter := &sharedDirectoryFakeAdapter{serviceID: sharedservices.ServiceMeet}
	rt, err := sharedservices.NewRuntime(sharedservices.RuntimeConfig{
		Adapters: map[string]sharedservices.Adapter{
			sharedservices.ServiceChat: chatAdapter,
			sharedservices.ServiceMeet: meetAdapter,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := NewSharedDirectoryHandler(st, rt)
	sched := NewScheduler(st, nil)
	if err := sched.Register(handler); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

	report, err := sched.RunOnce(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.Failed != 1 || report.Succeeded != len(domain.DefaultSharedServiceIDs)*2-1 || len(report.Errors) != 1 {
		t.Fatalf("first tick report=%+v", report)
	}
	if strings.Contains(report.Errors[0], leaked) || !strings.Contains(report.Errors[0], "[redacted]") {
		t.Fatalf("isolation error leaked secret: %q", report.Errors[0])
	}

	chatAKey := sharedDirectoryScopeKey(tenA.UID, sharedservices.ServiceChat)
	meetAKey := sharedDirectoryScopeKey(tenA.UID, sharedservices.ServiceMeet)
	chatBKey := sharedDirectoryScopeKey(tenB.UID, sharedservices.ServiceChat)
	chatA, err := st.GetJobDefinition(ctx, handler.Name(), chatAKey)
	if err != nil {
		t.Fatal(err)
	}
	meetA, err := st.GetJobDefinition(ctx, handler.Name(), meetAKey)
	if err != nil {
		t.Fatal(err)
	}
	chatB, err := st.GetJobDefinition(ctx, handler.Name(), chatBKey)
	if err != nil {
		t.Fatal(err)
	}
	if chatA.TenantUID != tenA.UID || meetA.TenantUID != tenA.UID || chatB.TenantUID != tenB.UID {
		t.Fatalf("scope tenant metadata: chatA=%+v meetA=%+v chatB=%+v", chatA, meetA, chatB)
	}
	if chatA.Status != "failed" || chatA.FailureCount != 1 {
		t.Fatalf("tenant A chat scope should fail: %+v", chatA)
	}
	if meetA.Status != "succeeded" || meetA.FailureCount != 0 {
		t.Fatalf("tenant A meet scope should not be blocked by chat failure: %+v", meetA)
	}
	if chatB.Status != "succeeded" || chatB.FailureCount != 0 {
		t.Fatalf("tenant B chat scope should not be blocked by tenant A failure: %+v", chatB)
	}
	seenMeetA := false
	for _, account := range meetAdapter.ensuredAccounts() {
		if account.TenantUID == tenA.UID && account.PrincipalUID == userA.UID {
			seenMeetA = true
		}
	}
	if !seenMeetA {
		t.Fatalf("tenant A meet account was not synced: %+v", meetAdapter.ensuredAccounts())
	}
	seenChatB := false
	for _, account := range chatAdapter.ensuredAccounts() {
		if account.TenantUID == tenB.UID && account.PrincipalUID == userB.UID {
			seenChatB = true
		}
	}
	if !seenChatB {
		t.Fatalf("tenant B chat account was not synced: %+v", chatAdapter.ensuredAccounts())
	}

	// Second failure grows only tenant A chat backoff; third tick at now+60s
	// still runs tenant A meet while the failed chat scope is not due.
	report, err = sched.RunOnce(ctx, now.Add(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if report.Failed != 1 {
		t.Fatalf("second tick report=%+v", report)
	}
	chatA, err = st.GetJobDefinition(ctx, handler.Name(), chatAKey)
	if err != nil {
		t.Fatal(err)
	}
	if chatA.FailureCount != 2 || !chatA.NextRunAt.Equal(now.Add(90*time.Second)) {
		t.Fatalf("failed chat scope backoff=%+v want next=%v", chatA, now.Add(90*time.Second))
	}
	meetBeforeThird := 0
	for _, account := range meetAdapter.ensuredAccounts() {
		if account.TenantUID == tenA.UID && account.PrincipalUID == userA.UID {
			meetBeforeThird++
		}
	}
	report, err = sched.RunOnce(ctx, now.Add(60*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if report.Failed != 0 {
		t.Fatalf("third tick should not retry backed-off chat scope: %+v", report)
	}
	meetAfterThird := 0
	for _, account := range meetAdapter.ensuredAccounts() {
		if account.TenantUID == tenA.UID && account.PrincipalUID == userA.UID {
			meetAfterThird++
		}
	}
	if meetAfterThird != meetBeforeThird+1 {
		t.Fatalf("meet scope did not continue while chat backoff active: before=%d after=%d", meetBeforeThird, meetAfterThird)
	}
}

type recordingNotifySecretDeleter struct {
	mu      sync.Mutex
	deleted []string
	err     error
}

func (d *recordingNotifySecretDeleter) Delete(_ context.Context, _ string, ref string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err != nil {
		return d.err
	}
	d.deleted = append(d.deleted, ref)
	return nil
}

func (d *recordingNotifySecretDeleter) snapshot() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.deleted...)
}

func TestSharedDirectoryHandlerDeletesNotifyStateBeforePurgingTombstone(t *testing.T) {
	ctx := context.Background()
	st := newSharedDirectoryStore(t)
	ten, user := seedSharedDirectoryUser(t, st, "notify-delete")
	if err := st.DeletePrincipal(ctx, user.UID); err != nil {
		t.Fatal(err)
	}
	adapter := &sharedDirectoryFakeAdapter{serviceID: sharedservices.ServiceGotify}
	rt, err := sharedservices.NewRuntime(sharedservices.RuntimeConfig{
		Adapters: map[string]sharedservices.Adapter{sharedservices.ServiceGotify: adapter},
	})
	if err != nil {
		t.Fatal(err)
	}
	deleter := &recordingNotifySecretDeleter{}
	handler := NewSharedDirectoryHandler(st, rt, deleter)
	result, err := handler.Run(ctx, directoryScope(ten.UID, sharedservices.ServiceGotify), "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Processed != 1 || result.Succeeded != 1 || result.Failed != 0 {
		t.Fatalf("unexpected result: %+v", result)
	}
	deleted := deleter.snapshot()
	if len(deleted) != len(sharedservices.NotifyStateServices) {
		t.Fatalf("deleted refs=%v", deleted)
	}
	for _, serviceID := range sharedservices.NotifyStateServices {
		want := sharedservices.NotifyAccountStateRef(serviceID, ten.UID, user.UID)
		found := false
		for _, ref := range deleted {
			if ref == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing notify state ref %q in %v", want, deleted)
		}
	}
	remaining, err := st.ListSharedServiceAccountsAll(ctx, ten.UID, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range remaining {
		if account.ServiceID == sharedservices.ServiceGotify && account.PrincipalUID == user.UID {
			t.Fatalf("confirmed gotify tombstone was not purged: %+v", account)
		}
	}
}

func TestSharedDirectoryHandlerKeepsNotifyTombstoneWhenSecretCleanupFails(t *testing.T) {
	ctx := context.Background()
	st := newSharedDirectoryStore(t)
	ten, user := seedSharedDirectoryUser(t, st, "notify-cleanup-fail")
	if err := st.DeletePrincipal(ctx, user.UID); err != nil {
		t.Fatal(err)
	}
	adapter := &sharedDirectoryFakeAdapter{serviceID: sharedservices.ServiceGotify}
	rt, err := sharedservices.NewRuntime(sharedservices.RuntimeConfig{
		Adapters: map[string]sharedservices.Adapter{sharedservices.ServiceGotify: adapter},
	})
	if err != nil {
		t.Fatal(err)
	}
	leaked := "leaked-value"
	deleter := &recordingNotifySecretDeleter{err: errors.New("secret store unavailable token=" + leaked)}
	handler := NewSharedDirectoryHandler(st, rt, deleter)
	result, err := handler.Run(ctx, directoryScope(ten.UID, sharedservices.ServiceGotify), "")
	if err == nil {
		t.Fatal("expected cleanup failure")
	}
	if result.Failed != 1 || result.Succeeded != 0 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if strings.Contains(err.Error(), leaked) || !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("cleanup error was not redacted: %v", err)
	}
	remaining, err := st.ListSharedServiceAccountsAll(ctx, ten.UID, sharedservices.ServiceGotify)
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 1 || remaining[0].PrincipalUID != user.UID || remaining[0].Status != "Deleted" {
		t.Fatalf("tombstone should remain for retry: %+v", remaining)
	}
}
