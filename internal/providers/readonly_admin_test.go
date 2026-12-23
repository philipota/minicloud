package providers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/credentials"
	"github.com/philipota/minicloud/internal/domain"
)

type readonlyEnsureCall struct {
	Username  string
	Password  string
	Databases []string
}

type fakeReadonlySQLAdmin struct {
	*fakeSQLAdmin
	ensureCalls []readonlyEnsureCall
	revokeCalls []string
	ensureErr   error
	revokeErr   error
}

func newFakeReadonlySQLAdmin() *fakeReadonlySQLAdmin {
	return &fakeReadonlySQLAdmin{fakeSQLAdmin: newFakeSQLAdmin()}
}

func (f *fakeReadonlySQLAdmin) EnsureReadOnlyUser(_ context.Context, username, password string, databases []string) error {
	f.ensureCalls = append(f.ensureCalls, readonlyEnsureCall{
		Username:  username,
		Password:  password,
		Databases: append([]string(nil), databases...),
	})
	if f.ensureErr != nil {
		return f.ensureErr
	}
	f.users[username] = password
	return nil
}

func (f *fakeReadonlySQLAdmin) RevokeReadOnlyUser(_ context.Context, username string) error {
	f.revokeCalls = append(f.revokeCalls, username)
	if f.revokeErr != nil {
		return f.revokeErr
	}
	delete(f.users, username)
	return nil
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestReadOnlyDatabaseAdminPostgreSQL(t *testing.T) {
	_, rsvc, sec, _, st := setup(t)
	ctx := context.Background()
	tenants, err := st.ListTenants(ctx)
	if err != nil || len(tenants) == 0 {
		t.Fatalf("tenants=%v err=%v", tenants, err)
	}
	ten := tenants[0]

	provRaw, ok := rsvc.Provider("sql", "postgresql")
	if !ok {
		t.Fatal("sql/postgresql provider missing")
	}
	sqlProv, ok := provRaw.(*sqlProvider)
	if !ok {
		t.Fatalf("sql/postgresql provider=%T", provRaw)
	}
	const adminPass = "pg-admin-secret-value"
	const readOnlyPass = "ro-pass-secret-value"
	adminRef := "secret://res-ro-pg/password"
	if _, err := sec.Put(ctx, ten.UID, "res-ro-pg", adminRef, []byte(adminPass)); err != nil {
		t.Fatal(err)
	}
	fake := newFakeReadonlySQLAdmin()
	var connections []sqlAdminConn
	sqlProv.adminFactory = func(_ context.Context, engine, addr, user, password string) (sqlAdmin, error) {
		connections = append(connections, sqlAdminConn{Engine: engine, Addr: addr, User: user, Password: password})
		return fake, nil
	}
	resource := domain.Resource{
		UID: "res-ro-pg", TenantUID: ten.UID, Provider: "sql", Type: "postgresql",
		Outputs:    map[string]any{"host": "pg.internal", "port": 5432, "username": "app"},
		SecretRefs: map[string]string{"password": adminRef},
	}
	admin, err := sqlProv.ReadOnlyDatabaseAdmin(ctx, resource)
	if err != nil {
		t.Fatal(err)
	}
	const username = "mc_ro_0123456789abcdef"
	databases := []string{"orders", "analytics"}
	if err := admin.EnsureReadOnlyUser(ctx, resource, username, readOnlyPass, databases); err != nil {
		t.Fatal(err)
	}
	if len(connections) != 1 {
		t.Fatalf("admin connections=%+v", connections)
	}
	if got := connections[0]; got.Engine != "postgresql" || got.Addr != "pg.internal:5432" || got.User != "app" || got.Password != adminPass {
		t.Fatalf("admin connection engine=%q addr=%q user=%q pass-match=%v", got.Engine, got.Addr, got.User, got.Password == adminPass)
	}
	if len(fake.ensureCalls) != 1 {
		t.Fatalf("ensure calls=%+v", fake.ensureCalls)
	}
	if got := fake.ensureCalls[0]; got.Username != username || got.Password != readOnlyPass || !stringSlicesEqual(got.Databases, databases) {
		t.Fatalf("ensure call=%+v", got)
	}
	if fake.users[username] != readOnlyPass {
		t.Fatalf("read-only user not applied: %v", fake.users)
	}

	// Repeated calls are idempotent and leave only the read-only path touched.
	if err := admin.EnsureReadOnlyUser(ctx, resource, username, readOnlyPass, databases); err != nil {
		t.Fatal(err)
	}
	if len(fake.ensureCalls) != 2 || len(fake.revokeCalls) != 0 || len(fake.deleteUser) != 0 || len(fake.deleteDB) != 0 {
		t.Fatalf("repeat ensure calls=%d revoke=%v deleteUser=%v deleteDB=%v", len(fake.ensureCalls), fake.revokeCalls, fake.deleteUser, fake.deleteDB)
	}
	if got := fake.ensureCalls[1]; !stringSlicesEqual(got.Databases, databases) {
		t.Fatalf("repeat ensure databases=%v", got.Databases)
	}

	// Resource type aliases and the provider-level capability both work.
	for _, typ := range []string{"sql/postgresql", "db/postgresql"} {
		alias := resource
		alias.Type = typ
		if err := sqlProv.EnsureReadOnlyUser(ctx, alias, username, readOnlyPass, databases); err != nil {
			t.Fatalf("type %q: %v", typ, err)
		}
	}

	// Revoke is forwarded to the admin and drops the fake user.
	if err := admin.RevokeReadOnlyUser(ctx, resource, username); err != nil {
		t.Fatal(err)
	}
	if len(fake.revokeCalls) != 1 || fake.revokeCalls[0] != username {
		t.Fatalf("revoke calls=%v", fake.revokeCalls)
	}
	if _, exists := fake.users[username]; exists {
		t.Fatalf("user still present after revoke: %v", fake.users)
	}

	// Validation rejects injection-style usernames/databases and empty values
	// before opening the admin connection.
	connsBefore, ensureBefore := len(connections), len(fake.ensureCalls)
	invalidCases := []struct {
		name     string
		username string
		pass     string
		dbs      []string
	}{
		{name: "bad user", username: "bad;drop", pass: readOnlyPass, dbs: databases},
		{name: "empty password", username: username, pass: "", dbs: databases},
		{name: "nul password", username: username, pass: "bad\x00pass", dbs: databases},
		{name: "bad database", username: username, pass: readOnlyPass, dbs: []string{"orders;drop"}},
		{name: "empty databases", username: username, pass: readOnlyPass, dbs: nil},
	}
	for _, tc := range invalidCases {
		err := admin.EnsureReadOnlyUser(ctx, resource, tc.username, tc.pass, tc.dbs)
		if err == nil {
			t.Fatalf("%s: expected error", tc.name)
		}
		if !errors.Is(err, credentials.ErrInvalidCredential) {
			t.Fatalf("%s: err=%v, want ErrInvalidCredential", tc.name, err)
		}
	}
	if len(connections) != connsBefore || len(fake.ensureCalls) != ensureBefore {
		t.Fatalf("invalid args opened admin: connections=%d before=%d ensureCalls=%d before=%d", len(connections), connsBefore, len(fake.ensureCalls), ensureBefore)
	}
	if err := admin.RevokeReadOnlyUser(ctx, resource, "bad;drop"); !errors.Is(err, credentials.ErrInvalidCredential) {
		t.Fatalf("revoke invalid user err=%v", err)
	}

	// Admin errors redact both the new password and the admin password.
	fake.ensureErr = errors.New("sql error with " + readOnlyPass + " and " + adminPass)
	err = admin.EnsureReadOnlyUser(ctx, resource, username, readOnlyPass, databases)
	if err == nil {
		t.Fatal("expected ensure error")
	}
	for _, secret := range []string{readOnlyPass, adminPass} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("ensure error leaked secret %q: %v", secret, err)
		}
	}
	if !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("ensure error missing redaction marker: %v", err)
	}
	fake.ensureErr = nil
	fake.revokeErr = errors.New("revoke failed for " + adminPass)
	err = admin.RevokeReadOnlyUser(ctx, resource, username)
	if err == nil || strings.Contains(err.Error(), adminPass) || !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("revoke error=%v", err)
	}
	fake.revokeErr = nil

	// Admin connection open errors also redact the admin password.
	sqlProv.adminFactory = func(context.Context, string, string, string, string) (sqlAdmin, error) {
		return nil, errors.New("dial failed with " + adminPass)
	}
	err = sqlProv.EnsureReadOnlyUser(ctx, resource, username, readOnlyPass, databases)
	if err == nil || strings.Contains(err.Error(), adminPass) || !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("open error=%v", err)
	}

	// Missing/unsupported configuration returns a typed unavailable error.
	sqlProv.adminFactory = func(context.Context, string, string, string, string) (sqlAdmin, error) {
		return fake, nil
	}
	missingSecret := resource
	missingSecret.SecretRefs = nil
	missingPort := resource
	missingPort.Outputs = map[string]any{"host": "pg.internal"}
	badType := resource
	badType.Type = "sql/redis"
	badProvider := resource
	badProvider.Provider = "cache"
	badHost := resource
	badHost.Outputs = map[string]any{"host": "evil host@example", "port": 5432, "username": "app"}
	for name, res := range map[string]domain.Resource{
		"missing secret": missingSecret,
		"missing port":   missingPort,
		"bad type":       badType,
		"bad provider":   badProvider,
		"bad host":       badHost,
	} {
		if _, err := sqlProv.ReadOnlyDatabaseAdmin(ctx, res); !errors.Is(err, credentials.ErrDatabaseAdminUnavailable) {
			t.Fatalf("%s err=%v, want ErrDatabaseAdminUnavailable", name, err)
		}
	}
	badProv := &sqlProvider{simpleProvider: &simpleProvider{
		sec: sec,
		typ: catalog.ResourceType{Provider: "sql", Kind: "redis"},
	}}
	if _, err := badProv.ReadOnlyDatabaseAdmin(ctx, resource); !errors.Is(err, credentials.ErrDatabaseAdminUnavailable) {
		t.Fatalf("unsupported engine err=%v", err)
	}

	// A legacy admin implementation without readonlySQLAdmin is rejected.
	sqlProv.adminFactory = func(context.Context, string, string, string, string) (sqlAdmin, error) {
		return newFakeSQLAdmin(), nil
	}
	if err := sqlProv.EnsureReadOnlyUser(ctx, resource, username, readOnlyPass, databases); !errors.Is(err, credentials.ErrDatabaseAdminUnavailable) {
		t.Fatalf("admin without readonly capability err=%v", err)
	}
}

func TestReadOnlyDatabaseAdminMariaDBAndTiDB(t *testing.T) {
	_, rsvc, sec, _, st := setup(t)
	ctx := context.Background()
	tenants, err := st.ListTenants(ctx)
	if err != nil || len(tenants) == 0 {
		t.Fatalf("tenants=%v err=%v", tenants, err)
	}
	ten := tenants[0]

	provRaw, ok := rsvc.Provider("sql", "mariadb")
	if !ok {
		t.Fatal("sql/mariadb provider missing")
	}
	sqlProv, ok := provRaw.(*sqlProvider)
	if !ok {
		t.Fatalf("sql/mariadb provider=%T", provRaw)
	}
	const adminPass = "mariadb-admin-secret-value"
	const readOnlyPass = "mariadb-ro-secret-value"
	adminRef := "secret://res-ro-maria/password"
	if _, err := sec.Put(ctx, ten.UID, "res-ro-maria", adminRef, []byte(adminPass)); err != nil {
		t.Fatal(err)
	}
	fake := newFakeReadonlySQLAdmin()
	var connections []sqlAdminConn
	sqlProv.adminFactory = func(_ context.Context, engine, addr, user, password string) (sqlAdmin, error) {
		connections = append(connections, sqlAdminConn{Engine: engine, Addr: addr, User: user, Password: password})
		return fake, nil
	}
	resource := domain.Resource{
		UID: "res-ro-maria", TenantUID: ten.UID, Provider: "sql", Type: "mariadb",
		Outputs:    map[string]any{"host": "127.0.0.1", "port": 3306},
		SecretRefs: map[string]string{"password": adminRef},
	}
	admin, err := sqlProv.ReadOnlyDatabaseAdmin(ctx, resource)
	if err != nil {
		t.Fatal(err)
	}
	const username = "mc_ro_fedcba9876543210"
	databases := []string{"shop_db", "reports"}
	if err := admin.EnsureReadOnlyUser(ctx, resource, username, readOnlyPass, databases); err != nil {
		t.Fatal(err)
	}
	if len(connections) != 1 {
		t.Fatalf("admin connections=%+v", connections)
	}
	if got := connections[0]; got.Engine != "mariadb" || got.Addr != "127.0.0.1:3306" || got.User != "root" || got.Password != adminPass {
		t.Fatalf("admin connection engine=%q addr=%q user=%q pass-match=%v", got.Engine, got.Addr, got.User, got.Password == adminPass)
	}
	if len(fake.ensureCalls) != 1 {
		t.Fatalf("ensure calls=%+v", fake.ensureCalls)
	}
	if got := fake.ensureCalls[0]; got.Username != username || got.Password != readOnlyPass || !stringSlicesEqual(got.Databases, databases) {
		t.Fatalf("ensure call=%+v", got)
	}

	// Idempotent repeat and revoke through the provider-level capability.
	if err := sqlProv.EnsureReadOnlyUser(ctx, resource, username, readOnlyPass, databases); err != nil {
		t.Fatal(err)
	}
	if err := admin.RevokeReadOnlyUser(ctx, resource, username); err != nil {
		t.Fatal(err)
	}
	if len(fake.ensureCalls) != 2 || len(fake.revokeCalls) != 1 || fake.revokeCalls[0] != username {
		t.Fatalf("ensure=%d revoke=%v", len(fake.ensureCalls), fake.revokeCalls)
	}

	// Invalid MariaDB identifiers are refused before admin access.
	invalidCases := []struct {
		name     string
		username string
		pass     string
		dbs      []string
	}{
		{name: "injection user", username: "bad;drop", pass: readOnlyPass, dbs: databases},
		{name: "too long user", username: "mc_ro_" + strings.Repeat("a", 27), pass: readOnlyPass, dbs: databases},
		{name: "bad database", username: username, pass: readOnlyPass, dbs: []string{"shop_db;drop"}},
		{name: "empty password", username: username, pass: "", dbs: databases},
	}
	connsBefore := len(connections)
	for _, tc := range invalidCases {
		err := admin.EnsureReadOnlyUser(ctx, resource, tc.username, tc.pass, tc.dbs)
		if !errors.Is(err, credentials.ErrInvalidCredential) {
			t.Fatalf("%s err=%v, want ErrInvalidCredential", tc.name, err)
		}
	}
	if len(connections) != connsBefore {
		t.Fatalf("invalid args opened admin: connections=%d before=%d", len(connections), connsBefore)
	}

	// MariaDB admin errors redact both password and admin credential.
	fake.ensureErr = errors.New("mysql error " + readOnlyPass + " " + adminPass)
	err = admin.EnsureReadOnlyUser(ctx, resource, username, readOnlyPass, databases)
	if err == nil {
		t.Fatal("expected ensure error")
	}
	for _, secret := range []string{readOnlyPass, adminPass} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("ensure error leaked secret %q: %v", secret, err)
		}
	}
	if !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("ensure error missing redaction marker: %v", err)
	}
	fake.ensureErr = nil
	fake.revokeErr = errors.New("mysql revoke " + adminPass)
	err = admin.RevokeReadOnlyUser(ctx, resource, username)
	if err == nil || strings.Contains(err.Error(), adminPass) || !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("revoke error=%v", err)
	}
	fake.revokeErr = nil

	// Missing config yields typed unavailable errors.
	missingSecret := resource
	missingSecret.SecretRefs = nil
	missingPort := resource
	missingPort.Outputs = map[string]any{"host": "127.0.0.1"}
	for name, res := range map[string]domain.Resource{"missing secret": missingSecret, "missing port": missingPort} {
		if _, err := sqlProv.ReadOnlyDatabaseAdmin(ctx, res); !errors.Is(err, credentials.ErrDatabaseAdminUnavailable) {
			t.Fatalf("%s err=%v, want ErrDatabaseAdminUnavailable", name, err)
		}
	}

	// TiDB uses the MySQL protocol and defaults to the root admin user.
	tidbCapture := newFakeReadonlySQLAdmin()
	tidbProv := &sqlProvider{
		simpleProvider: &simpleProvider{
			sec: sec,
			typ: catalog.ResourceType{Provider: "sql", Kind: "tidb"},
		},
	}
	var tidbConn sqlAdminConn
	tidbProv.adminFactory = func(_ context.Context, engine, addr, user, password string) (sqlAdmin, error) {
		tidbConn = sqlAdminConn{Engine: engine, Addr: addr, User: user, Password: password}
		return tidbCapture, nil
	}
	tidbResource := domain.Resource{
		UID: "res-ro-tidb", TenantUID: ten.UID, Provider: "sql", Type: "sql/tidb",
		Outputs:    map[string]any{"host": "tidb.internal", "port": 4000},
		SecretRefs: map[string]string{"password": adminRef},
	}
	if err := tidbProv.EnsureReadOnlyUser(ctx, tidbResource, username, readOnlyPass, databases); err != nil {
		t.Fatal(err)
	}
	if tidbConn.Engine != "mysql" || tidbConn.Addr != "tidb.internal:4000" || tidbConn.User != "root" || tidbConn.Password != adminPass {
		t.Fatalf("tidb admin connection engine=%q addr=%q user=%q pass-match=%v", tidbConn.Engine, tidbConn.Addr, tidbConn.User, tidbConn.Password == adminPass)
	}
	if len(tidbCapture.ensureCalls) != 1 || !stringSlicesEqual(tidbCapture.ensureCalls[0].Databases, databases) {
		t.Fatalf("tidb ensure calls=%+v", tidbCapture.ensureCalls)
	}
}

func TestReconcileKeepsPlatformReadOnlyUser(t *testing.T) {
	_, rsvc, _, _, st := setup(t)
	ctx := context.Background()
	tenants, err := st.ListTenants(ctx)
	if err != nil || len(tenants) == 0 {
		t.Fatalf("tenants=%v err=%v", tenants, err)
	}
	ten := tenants[0]

	provRaw, ok := rsvc.Provider("sql", "postgresql")
	if !ok {
		t.Fatal("sql/postgresql provider missing")
	}
	sqlProv, ok := provRaw.(*sqlProvider)
	if !ok {
		t.Fatalf("sql/postgresql provider=%T", provRaw)
	}
	fake := newFakeSQLAdmin()
	fake.users["mc_ro_platform"] = "platform-secret"
	sqlProv.adminFactory = func(context.Context, string, string, string, string) (sqlAdmin, error) {
		return fake, nil
	}
	uid, _ := domain.NewUID()
	resource := domain.Resource{
		UID: uid, Name: "orders", Provider: "sql", Type: "postgresql", TenantUID: ten.UID, Plan: "small",
		Spec: json.RawMessage(`{"storageGb":10,"databases":[{"name":"orders"}],"users":[{"name":"reporting","databases":["orders"],"privileges":["SELECT"]}]}`),
	}
	_, out, refs, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-ro-reconcile-1"}, resource)
	if err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if fake.users["mc_ro_platform"] != "platform-secret" {
		t.Fatalf("platform read-only user missing after apply: %v", fake.users)
	}
	resource.Outputs, resource.SecretRefs = out, refs
	resource.Spec = json.RawMessage(`{"storageGb":10}`)
	if _, _, _, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-ro-reconcile-2"}, resource); err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if _, exists := fake.users["reporting"]; exists {
		t.Fatalf("removed spec user still present: %v", fake.users)
	}
	if fake.users["mc_ro_platform"] != "platform-secret" {
		t.Fatalf("platform read-only user removed by reconcile: %v", fake.users)
	}
	for _, deleted := range fake.deleteUser {
		if deleted == "mc_ro_platform" {
			t.Fatalf("reconcile attempted to delete platform read-only user: %v", fake.deleteUser)
		}
	}
}
