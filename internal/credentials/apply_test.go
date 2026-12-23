package credentials

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

var _ DatabaseAdmin = (*SQLDatabaseAdmin)(nil)

type applyFakeAdmin struct {
	mu              sync.Mutex
	users           map[string]string
	applyCalls      int
	revokeCalls     int
	applyErr        func(username, password string) error
	revokeErr       error
	lastPassword    string
	revokedUsername []string
}

func (f *applyFakeAdmin) ApplyPassword(_ context.Context, username, password string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.applyCalls++
	f.lastPassword = password
	if f.applyErr != nil {
		return f.applyErr(username, password)
	}
	if f.users == nil {
		f.users = map[string]string{}
	}
	f.users[username] = password
	return nil
}

func (f *applyFakeAdmin) RevokeUser(_ context.Context, username string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revokeCalls++
	if f.revokeErr != nil {
		return f.revokeErr
	}
	delete(f.users, username)
	f.revokedUsername = append(f.revokedUsername, username)
	return nil
}

func (f *applyFakeAdmin) password(username string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.users[username]
	return p, ok
}

func TestApplierIssueAppliesPasswordAndRevokeRemovesIt(t *testing.T) {
	ctx := context.Background()
	broker, st, sec := newTestBroker(t)
	base := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	broker.now = func() time.Time { return base }
	admin := &applyFakeAdmin{}
	applier := NewApplierWithAdmin(broker, admin)

	issued, err := applier.Issue(ctx, "ten-1", "res-1", "app", 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := admin.password("app"); !ok || got != issued.Password {
		t.Fatalf("password not applied to database: applied=%q want=%q ok=%v", got, issued.Password, ok)
	}
	if issued.Lease.Status != domain.CredentialLeaseStatusActive {
		t.Fatalf("lease status=%q", issued.Lease.Status)
	}
	encoded, err := json.Marshal(issued.Lease)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), issued.Password) {
		t.Fatal("password leaked into lease JSON")
	}
	if stored, ok := sec.get("ten-1", issued.Lease.SecretRef); !ok || string(stored) != issued.Password {
		t.Fatal("lease secret not persisted")
	}

	if err := applier.Revoke(ctx, issued.Lease.UID); err != nil {
		t.Fatal(err)
	}
	if _, ok := admin.password("app"); ok {
		t.Fatal("database user still present after revoke")
	}
	got, err := st.GetCredentialLease(ctx, issued.Lease.UID)
	if err != nil || got.Status != domain.CredentialLeaseStatusRevoked {
		t.Fatalf("lease=%+v err=%v", got, err)
	}
	if _, ok := sec.get("ten-1", issued.Lease.SecretRef); ok {
		t.Fatal("secret still present after revoke")
	}

	// Revoke is idempotent and retries both sides.
	if err := applier.Revoke(ctx, issued.Lease.UID); err != nil {
		t.Fatal(err)
	}
	admin.mu.Lock()
	revokes := admin.revokeCalls
	admin.mu.Unlock()
	if revokes != 2 {
		t.Fatalf("revoke calls=%d want=2", revokes)
	}
	if err := applier.Revoke(ctx, "missing-lease"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing revoke err=%v", err)
	}
}

func TestApplierIssueRollsBackLeaseSecretAndUserOnApplyFailure(t *testing.T) {
	ctx := context.Background()
	broker, st, sec := newTestBroker(t)
	sentinel := errors.New("engine rejected password")
	admin := &applyFakeAdmin{
		applyErr: func(_ string, password string) error {
			return fmt.Errorf("engine rejected %s: %w", password, sentinel)
		},
	}
	applier := NewApplierWithAdmin(broker, admin)

	_, err := applier.Issue(ctx, "ten-1", "res-1", "app", time.Minute)
	if err == nil {
		t.Fatal("expected apply failure")
	}
	if !errors.Is(err, sentinel) {
		t.Fatalf("error did not preserve cause: %v", err)
	}
	admin.mu.Lock()
	password := admin.lastPassword
	revokes := admin.revokeCalls
	admin.mu.Unlock()
	if password == "" {
		t.Fatal("fake admin did not receive a password")
	}
	for _, rendered := range []string{err.Error(), fmt.Sprintf("%+v", err)} {
		if strings.Contains(rendered, password) {
			t.Fatalf("error leaked password: %s", rendered)
		}
	}
	if !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("error missing redaction marker: %v", err)
	}
	if revokes != 1 {
		t.Fatalf("database user rollback calls=%d want=1", revokes)
	}
	sec.mu.Lock()
	secretCount := len(sec.values)
	sec.mu.Unlock()
	if secretCount != 0 {
		t.Fatalf("orphan secrets left after failed apply: %d", secretCount)
	}
	leases, err := st.ListCredentialLeases(ctx, "res-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(leases) != 1 || leases[0].Status != domain.CredentialLeaseStatusRevoked {
		t.Fatalf("failed lease not rolled back: %+v", leases)
	}
}

func TestApplierRotateReplacesPasswordAndRevokesOldLease(t *testing.T) {
	ctx := context.Background()
	broker, st, sec := newTestBroker(t)
	base := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	broker.now = func() time.Time { return base }
	admin := &applyFakeAdmin{}
	applier := NewApplierWithAdmin(broker, admin)

	first, err := applier.Issue(ctx, "ten-1", "res-1", "app", 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	second, err := applier.Rotate(ctx, first.Lease.UID, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if second.Lease.UID == first.Lease.UID || second.Password == first.Password {
		t.Fatalf("rotation did not replace lease/password: first=%+v second=%+v", first.Lease, second.Lease)
	}
	if got, ok := admin.password("app"); !ok || got != second.Password {
		t.Fatalf("database has old password: got=%q want=%q ok=%v", got, second.Password, ok)
	}
	oldLease, err := st.GetCredentialLease(ctx, first.Lease.UID)
	if err != nil || oldLease.Status != domain.CredentialLeaseStatusRevoked {
		t.Fatalf("old lease=%+v err=%v", oldLease, err)
	}
	if _, ok := sec.get("ten-1", first.Lease.SecretRef); ok {
		t.Fatal("old secret still present after rotation")
	}
	newLease, err := st.GetCredentialLease(ctx, second.Lease.UID)
	if err != nil || newLease.Status != domain.CredentialLeaseStatusActive {
		t.Fatalf("new lease=%+v err=%v", newLease, err)
	}
	if stored, ok := sec.get("ten-1", second.Lease.SecretRef); !ok || string(stored) != second.Password {
		t.Fatal("new secret missing after rotation")
	}

	// Rotating an already revoked lease must not touch the active replacement.
	if _, err := applier.Rotate(ctx, first.Lease.UID, time.Minute); !errors.Is(err, ErrLeaseNotActive) {
		t.Fatalf("rotate revoked lease err=%v", err)
	}
	if got, _ := admin.password("app"); got != second.Password {
		t.Fatal("rotate revoked lease altered active password")
	}
}

func TestApplierCleanupExpiredRevokesDatabaseUsersThroughBroker(t *testing.T) {
	ctx := context.Background()
	broker, st, sec := newTestBroker(t)
	base := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	broker.now = func() time.Time { return base }
	admin := &applyFakeAdmin{}
	applier := NewApplierWithAdmin(broker, admin)

	expired, err := applier.Issue(ctx, "ten-1", "res-1", "app", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	live, err := applier.Issue(ctx, "ten-1", "res-1", "reader", 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	cleaned, err := applier.CleanupExpired(ctx, base.Add(2*time.Minute))
	if err != nil || cleaned != 1 {
		t.Fatalf("cleanup=%d err=%v", cleaned, err)
	}
	if _, ok := admin.password("app"); ok {
		t.Fatal("expired database user was not revoked")
	}
	if _, ok := admin.password("reader"); !ok {
		t.Fatal("live database user was revoked")
	}
	got, err := st.GetCredentialLease(ctx, expired.Lease.UID)
	if err != nil || got.Status != domain.CredentialLeaseStatusRevoked {
		t.Fatalf("expired lease=%+v err=%v", got, err)
	}
	if _, ok := sec.get("ten-1", expired.Lease.SecretRef); ok {
		t.Fatal("expired secret not deleted")
	}
	liveLease, err := st.GetCredentialLease(ctx, live.Lease.UID)
	if err != nil || liveLease.Status != domain.CredentialLeaseStatusActive {
		t.Fatalf("live lease=%+v err=%v", liveLease, err)
	}
	cleaned, err = applier.CleanupExpired(ctx, base.Add(2*time.Minute))
	if err != nil || cleaned != 0 {
		t.Fatalf("second cleanup=%d err=%v", cleaned, err)
	}
}

func TestApplierRejectsInvalidConfigurationAndInputs(t *testing.T) {
	ctx := context.Background()
	broker, _, _ := newTestBroker(t)
	if _, err := NewApplier(nil, nil).Issue(ctx, "ten-1", "res-1", "app", time.Minute); err == nil {
		t.Fatal("nil broker accepted")
	}
	if _, err := NewApplier(broker, nil).Issue(ctx, "ten-1", "res-1", "app", time.Minute); err == nil {
		t.Fatal("nil resolver accepted")
	}
	if err := NewApplierWithAdmin(broker, nil).Apply(ctx, domain.CredentialLease{ResourceUID: "res-1", Username: "app"}, "secret"); !errors.Is(err, ErrDatabaseAdminUnavailable) {
		t.Fatalf("missing admin err=%v", err)
	}
	admin := &applyFakeAdmin{}
	applier := NewApplierWithAdmin(broker, admin)
	if err := applier.Apply(ctx, domain.CredentialLease{ResourceUID: "res-1", Username: "bad user"}, "secret"); !errors.Is(err, ErrInvalidCredential) {
		t.Fatalf("invalid username err=%v", err)
	}
	if err := applier.Apply(ctx, domain.CredentialLease{ResourceUID: "res-1", Username: "app"}, ""); !errors.Is(err, ErrInvalidCredential) {
		t.Fatalf("empty password err=%v", err)
	}
	admin.mu.Lock()
	calls := admin.applyCalls
	admin.mu.Unlock()
	if calls != 0 {
		t.Fatalf("admin called on invalid input: %d", calls)
	}
}

type applyFakeExec struct {
	mu        sync.Mutex
	queries   []string
	responses []error
}

func (f *applyFakeExec) ExecContext(_ context.Context, query string, _ ...any) (sql.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	idx := len(f.queries)
	f.queries = append(f.queries, query)
	if idx < len(f.responses) && f.responses[idx] != nil {
		return nil, f.responses[idx]
	}
	return applyFakeResult(0), nil
}

func (f *applyFakeExec) recorded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.queries...)
}

type applyFakeResult int64

func (r applyFakeResult) LastInsertId() (int64, error) { return 0, nil }
func (r applyFakeResult) RowsAffected() (int64, error) { return int64(r), nil }

func TestSQLDatabaseAdminPostgreSQLApplyAndRevoke(t *testing.T) {
	ctx := context.Background()
	exec := &applyFakeExec{
		responses: []error{errors.New(`role "app" does not exist`)},
	}
	admin, err := NewSQLDatabaseAdmin("postgresql", exec)
	if err != nil {
		t.Fatal(err)
	}
	if err := admin.ApplyPassword(ctx, "app", "p'ass"); err != nil {
		t.Fatal(err)
	}
	queries := exec.recorded()
	if len(queries) != 2 {
		t.Fatalf("queries=%v", queries)
	}
	if !strings.Contains(queries[0], `ALTER ROLE "app" WITH LOGIN PASSWORD`) || !strings.Contains(queries[0], `'p''ass'`) {
		t.Fatalf("alter query=%q", queries[0])
	}
	if !strings.HasPrefix(queries[1], `CREATE ROLE "app" WITH LOGIN PASSWORD`) || !strings.Contains(queries[1], `'p''ass'`) {
		t.Fatalf("create query=%q", queries[1])
	}
	if err := admin.RevokeUser(ctx, "app"); err != nil {
		t.Fatal(err)
	}
	queries = exec.recorded()
	if len(queries) != 3 || queries[2] != `DROP ROLE IF EXISTS "app"` {
		t.Fatalf("revoke queries=%v", queries)
	}
}

func TestSQLDatabaseAdminPostgreSQLRedactsEngineErrors(t *testing.T) {
	ctx := context.Background()
	sentinel := errors.New("engine failure")
	exec := &applyFakeExec{
		responses: []error{fmt.Errorf("syntax error near 'p''ass': %w", sentinel)},
	}
	admin, err := NewSQLDatabaseAdmin("postgres", exec)
	if err != nil {
		t.Fatal(err)
	}
	err = admin.ApplyPassword(ctx, "app", "p'ass")
	if !errors.Is(err, sentinel) {
		t.Fatalf("cause not preserved: %v", err)
	}
	if strings.Contains(err.Error(), "p''ass") || strings.Contains(err.Error(), "p'ass") {
		t.Fatalf("engine error leaked password: %v", err)
	}
	if !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("error missing redaction: %v", err)
	}
	if q := exec.recorded(); len(q) != 1 {
		t.Fatalf("non-missing-role error should not create role: %v", q)
	}
}

func TestSQLDatabaseAdminMariaDBApplyAndRevoke(t *testing.T) {
	ctx := context.Background()
	exec := &applyFakeExec{}
	admin, err := NewSQLDatabaseAdmin("mariadb", exec)
	if err != nil {
		t.Fatal(err)
	}
	password := `s3'cr\et`
	if err := admin.ApplyPassword(ctx, "app_2", password); err != nil {
		t.Fatal(err)
	}
	queries := exec.recorded()
	if len(queries) != 2 {
		t.Fatalf("queries=%v", queries)
	}
	literal := `'s3''cr\\et'`
	if !strings.HasPrefix(queries[0], `CREATE USER IF NOT EXISTS 'app_2'@'%' IDENTIFIED BY `) || !strings.Contains(queries[0], literal) {
		t.Fatalf("create query=%q", queries[0])
	}
	if !strings.HasPrefix(queries[1], `ALTER USER 'app_2'@'%' IDENTIFIED BY `) || !strings.Contains(queries[1], literal) {
		t.Fatalf("alter query=%q", queries[1])
	}
	if err := admin.RevokeUser(ctx, "app_2"); err != nil {
		t.Fatal(err)
	}
	queries = exec.recorded()
	if len(queries) != 3 || queries[2] != `DROP USER IF EXISTS 'app_2'@'%'` {
		t.Fatalf("revoke queries=%v", queries)
	}
}

func TestSQLDatabaseAdminMariaDBRedactsEngineErrors(t *testing.T) {
	ctx := context.Background()
	sentinel := errors.New("engine failure")
	exec := &applyFakeExec{
		responses: []error{fmt.Errorf("bad password s3'cr\\et: %w", sentinel)},
	}
	admin, err := NewSQLDatabaseAdmin("mariadb", exec)
	if err != nil {
		t.Fatal(err)
	}
	err = admin.ApplyPassword(ctx, "app", `s3'cr\et`)
	if !errors.Is(err, sentinel) {
		t.Fatalf("cause not preserved: %v", err)
	}
	if strings.Contains(err.Error(), `s3'cr\et`) {
		t.Fatalf("engine error leaked password: %v", err)
	}
	if !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("error missing redaction: %v", err)
	}
	if q := exec.recorded(); len(q) != 1 {
		t.Fatalf("create failure must stop before alter: %v", q)
	}
}

func TestSQLDatabaseAdminValidation(t *testing.T) {
	exec := &applyFakeExec{}
	for _, engine := range []string{"", "mysql", "sqlite"} {
		if _, err := NewSQLDatabaseAdmin(engine, exec); err == nil {
			t.Fatalf("engine %q accepted", engine)
		}
	}
	if _, err := NewSQLDatabaseAdmin("mariadb", nil); err == nil {
		t.Fatal("nil executor accepted")
	}
	admin, err := NewSQLDatabaseAdmin("postgresql", exec)
	if err != nil {
		t.Fatal(err)
	}
	var nilAdmin *SQLDatabaseAdmin
	if err := nilAdmin.ApplyPassword(context.Background(), "app", "secret"); err == nil {
		t.Fatal("nil admin accepted")
	}
	if err := admin.ApplyPassword(context.Background(), "bad user", "secret"); !errors.Is(err, ErrInvalidCredential) {
		t.Fatalf("invalid username err=%v", err)
	}
	if err := admin.ApplyPassword(context.Background(), "app", ""); !errors.Is(err, ErrInvalidCredential) {
		t.Fatalf("empty password err=%v", err)
	}
	if err := admin.RevokeUser(context.Background(), "bad user"); !errors.Is(err, ErrInvalidCredential) {
		t.Fatalf("invalid revoke username err=%v", err)
	}
	if q := exec.recorded(); len(q) != 0 {
		t.Fatalf("executor called on invalid input: %v", q)
	}
}
