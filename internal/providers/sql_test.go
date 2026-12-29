package providers

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/certreload"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/pki"
	"github.com/philipota/minicloud/internal/resources"
)

type sqlAdminConn struct {
	Engine   string
	Addr     string
	User     string
	Password string
}

type sqlGrantCall struct {
	User       string
	Database   string
	Privileges []string
}

type fakeSQLAdmin struct {
	databases     map[string]bool
	users         map[string]string
	grants        []sqlGrantCall
	ensureDB      []string
	deleteDB      []string
	ensureUser    []string
	deleteUser    []string
	grantCalls    int
	lastAdminPass string
	reloadCalls   atomic.Int32
}

func newFakeSQLAdmin() *fakeSQLAdmin {
	return &fakeSQLAdmin{databases: map[string]bool{}, users: map[string]string{}}
}
func (f *fakeSQLAdmin) EnsureDatabase(ctx context.Context, db sqlDatabaseDecl) error {
	f.ensureDB = append(f.ensureDB, db.Name)
	f.databases[db.Name] = true
	return nil
}
func (f *fakeSQLAdmin) DeleteDatabase(ctx context.Context, name string) error {
	f.deleteDB = append(f.deleteDB, name)
	delete(f.databases, name)
	return nil
}
func (f *fakeSQLAdmin) EnsureUser(ctx context.Context, user sqlUserDecl, password string) error {
	f.ensureUser = append(f.ensureUser, user.Name)
	f.users[user.Name] = password
	return nil
}
func (f *fakeSQLAdmin) DeleteUser(ctx context.Context, name string) error {
	f.deleteUser = append(f.deleteUser, name)
	delete(f.users, name)
	return nil
}
func (f *fakeSQLAdmin) Grant(ctx context.Context, user, database string, privileges []string) error {
	f.grantCalls++
	f.grants = append(f.grants, sqlGrantCall{User: user, Database: database, Privileges: append([]string(nil), privileges...)})
	return nil
}
func (f *fakeSQLAdmin) ReloadTLS(ctx context.Context) error {
	f.reloadCalls.Add(1)
	return nil
}

func TestOpenSQLAdminForResourceFallsBackToDedicatedAdmin(t *testing.T) {
	fake := newFakeSQLAdmin()
	attempts := []string{}
	factory := func(_ context.Context, _ string, _, user, _ string) (sqlAdmin, error) {
		attempts = append(attempts, user)
		if user == "app" {
			return nil, errors.New("failed SASL auth: FATAL: password authentication failed for user \"app\" (SQLSTATE 28P01)")
		}
		return fake, nil
	}
	admin, user, err := openSQLAdminForResource(context.Background(), factory, "postgresql", "127.0.0.1:5432", "app", "admin-secret")
	if err != nil || admin == nil || user != "minicloud_admin" {
		t.Fatalf("fallback admin=%v user=%q err=%v", admin, user, err)
	}
	if strings.Join(attempts, ",") != "app,minicloud_admin" {
		t.Fatalf("attempts=%v", attempts)
	}
}

func TestSQLProviderApplyReconcileAndRemoval(t *testing.T) {
	_, rsvc, sec, _, st := setup(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]

	vaultUID, _ := domain.NewUID()
	appRef := "secret://" + vaultUID + "/app-password"
	if _, err := sec.Put(ctx, ten.UID, vaultUID, appRef, []byte("app-secret-value")); err != nil {
		t.Fatal(err)
	}
	vault := domain.Resource{
		UID: vaultUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "security", "keyvault", "secrets"),
		Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`),
		SecretRefs: map[string]string{"app-password": appRef},
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	provRaw, _ := rsvc.Provider("sql", "postgresql")
	sqlProv, ok := provRaw.(*sqlProvider)
	if !ok {
		t.Fatalf("sql/postgresql provider=%T, want *sqlProvider", provRaw)
	}
	fakeAdmin := newFakeSQLAdmin()
	fakeAdmin.databases["unrelated"] = true
	var adminConns []sqlAdminConn
	sqlProv.adminFactory = func(ctx context.Context, engine, addr, user, password string) (sqlAdmin, error) {
		adminConns = append(adminConns, sqlAdminConn{Engine: engine, Addr: addr, User: user, Password: password})
		fakeAdmin.lastAdminPass = password
		return fakeAdmin, nil
	}
	uid, _ := domain.NewUID()
	spec := map[string]any{
		"storageGb": 10, "vault": "secrets",
		"databases": []map[string]any{{"name": "orders", "owner": "app"}},
		"users": []map[string]any{
			{"name": "app", "databases": []string{"orders"}, "privileges": []string{"SELECT", "INSERT"}, "passwordSecret": "app-password"},
			{"name": "reporting", "databases": []string{"orders"}, "privileges": "SELECT"},
		},
	}
	rawSpec, _ := json.Marshal(spec)
	r := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "sql", "postgresql", "orders"),
		Name: "orders", Provider: "sql", Type: "postgresql", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small", Spec: rawSpec,
	}
	status, out, refs, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-sql-1"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("sql apply status=%+v err=%v", status, err)
	}
	if len(adminConns) != 1 || adminConns[0].Engine != "postgresql" || adminConns[0].Addr == "" || adminConns[0].User == "" || adminConns[0].Password == "" {
		t.Fatalf("admin conn=%+v", adminConns)
	}
	if !fakeAdmin.databases["orders"] || fakeAdmin.users["app"] != "app-secret-value" || fakeAdmin.users["reporting"] == "" {
		t.Fatalf("reconciled state db=%v users=%v", fakeAdmin.databases, fakeAdmin.users)
	}
	if fakeAdmin.users["app"] == fakeAdmin.users["reporting"] {
		t.Fatal("generated user password should differ")
	}
	if fakeAdmin.grantCalls != 2 || len(fakeAdmin.grants) != 2 {
		t.Fatalf("grants=%+v", fakeAdmin.grants)
	}
	if refs["user-reporting"] == "" {
		t.Fatalf("generated user password ref missing: %v", refs)
	}
	genPlain, err := sec.Reveal(ctx, ten.UID, refs["user-reporting"])
	if err != nil || string(genPlain) != fakeAdmin.users["reporting"] {
		t.Fatalf("generated user secret reveal err=%v value-matches=%v", err, string(genPlain) == fakeAdmin.users["reporting"])
	}
	rawOut, _ := json.Marshal(out)
	if strings.Contains(string(rawOut), "app-secret-value") || strings.Contains(string(rawOut), fakeAdmin.users["reporting"]) {
		t.Fatalf("sql password leaked in outputs: %s", rawOut)
	}

	// Repeat apply is idempotent and keeps the generated password stable.
	r.Outputs, r.SecretRefs = out, refs
	r.Outputs["adminUsername"] = "minicloud_admin"
	genBefore := fakeAdmin.users["reporting"]
	_, out2, refs2, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-sql-2"}, r)
	if err != nil {
		t.Fatalf("repeat sql apply: %v", err)
	}
	if fakeAdmin.users["reporting"] != genBefore {
		t.Fatal("repeat apply rotated generated user password")
	}
	if out2["adminUsername"] != "minicloud_admin" {
		t.Fatalf("repeat apply lost adminUsername: %v", out2)
	}
	if len(adminConns) < 2 || adminConns[len(adminConns)-1].User != "minicloud_admin" {
		t.Fatalf("repeat apply must reconnect as dedicated admin: %+v", adminConns)
	}
	if len(fakeAdmin.deleteDB) != 0 || len(fakeAdmin.deleteUser) != 0 {
		t.Fatalf("repeat apply deleted objects: db=%v user=%v", fakeAdmin.deleteDB, fakeAdmin.deleteUser)
	}

	// Removing a database/user deletes only previously managed ones, never unrelated data.
	delete(spec, "databases")
	spec["users"] = []map[string]any{{"name": "app", "databases": []string{"orders"}, "privileges": []string{"SELECT"}, "passwordSecret": "app-password"}}
	updatedSpec, _ := json.Marshal(spec)
	r.Spec = updatedSpec
	r.Outputs, r.SecretRefs = out2, refs2
	_, out3, _, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-sql-3"}, r)
	if err != nil {
		t.Fatalf("removal apply: %v", err)
	}
	if fakeAdmin.databases["orders"] || !fakeAdmin.databases["unrelated"] {
		t.Fatalf("removal databases=%v", fakeAdmin.databases)
	}
	if _, exists := fakeAdmin.users["reporting"]; exists {
		t.Fatalf("removed user still present: %v", fakeAdmin.users)
	}
	if _, exists := fakeAdmin.users["app"]; !exists {
		t.Fatalf("required user removed: %v", fakeAdmin.users)
	}
	for _, db := range fakeAdmin.deleteDB {
		if db == "unrelated" {
			t.Fatal("unrelated database deleted")
		}
	}
	_ = out3

	// rotate-secret reconciles users with rotated KeyVault user secrets without
	// rotating the database container admin password.
	prevAdminPass := fakeAdmin.lastAdminPass
	if _, err := sec.Rotate(ctx, ten.UID, appRef, []byte("app-secret-2")); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := sqlProv.ActionWithParams(ctx, domain.Operation{UID: "op-sql-rotate"}, r, "rotate-secret", nil); err != nil {
		t.Fatalf("sql rotate-secret: %v", err)
	}
	if fakeAdmin.lastAdminPass != prevAdminPass {
		t.Fatal("sql rotate-secret unexpectedly rotated database admin password")
	}
	if fakeAdmin.users["app"] != "app-secret-2" {
		t.Fatalf("sql rotate-secret did not reconcile user password: %q", fakeAdmin.users["app"])
	}
}

func TestSQLQuotingEscapesBackslashesForMySQL(t *testing.T) {
	got := quoteMySQLLiteral(`a\b'c`)
	want := `'a\\b''c'`
	if got != want {
		t.Fatalf("quoteMySQLLiteral=%q want %q", got, want)
	}
}

func TestSQLProviderMySQLAndInvalidNames(t *testing.T) {
	cat, rsvc, _, _, _ := setup(t)
	ctx := context.Background()
	provRaw, _ := rsvc.Provider("sql", "mariadb")
	sqlProv, ok := provRaw.(*sqlProvider)
	if !ok {
		t.Fatalf("sql/mariadb provider=%T", provRaw)
	}
	fakeAdmin := newFakeSQLAdmin()
	var engine string
	sqlProv.adminFactory = func(ctx context.Context, eng, addr, user, password string) (sqlAdmin, error) {
		engine = eng
		return fakeAdmin, nil
	}
	r := domain.Resource{
		UID: "uid-mariadb-1", Name: "shop", Provider: "sql", Type: "mariadb", TenantUID: "t1", Plan: "small",
		Spec: json.RawMessage(`{"storageGb":10,"databases":[{"name":"shop_db"}],"users":[{"name":"shop_user","databases":["shop_db"],"privileges":"ALL","passwordSecret":""}]}`),
	}
	if _, _, _, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-mysql"}, r); err != nil {
		t.Fatalf("mysql apply: %v", err)
	}
	if engine != "mariadb" || !fakeAdmin.databases["shop_db"] || fakeAdmin.users["shop_user"] == "" {
		t.Fatalf("mariadb engine=%q db=%v users=%v", engine, fakeAdmin.databases, fakeAdmin.users)
	}

	// Safe identifier validation rejects injection-style names before runtime/admin.
	r.Spec = json.RawMessage(`{"storageGb":10,"databases":[{"name":"bad;drop table x"}]}`)
	if _, _, _, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-bad"}, r); err == nil {
		t.Fatal("invalid database name accepted")
	}
	rt, err := cat.Get("sql", "postgresql")
	if err != nil {
		t.Fatal(err)
	}
	if err := resources.ValidateSpec(rt, json.RawMessage(`{"storageGb":10,"databases":[{"name":"bad;drop"}]}`)); err == nil {
		t.Fatal("schema accepted invalid database name")
	}
}

func TestNativeTLSMaterialRegressionAndSAN(t *testing.T) {
	dir := t.TempDir()
	host := "orders.prod.acme.home.lab"
	pgMounts, pgArgs, err := postgresProviderTLS(dir, "uid-pg-tls", host)
	if err != nil {
		t.Fatal(err)
	}
	pgJoined := strings.Join(pgArgs, " ")
	for _, want := range []string{"ssl=on", "ssl_cert_file=/etc/minicloud/pg/tls/fullchain.pem", "ssl_key_file=/etc/minicloud/pg/tls/key.pem", "ssl_ca_file=/etc/minicloud/pg/tls/ca.crt", "hba_file=/etc/minicloud/pg/pg_hba.conf"} {
		if !strings.Contains(pgJoined, want) {
			t.Fatalf("postgres TLS args missing %q: %v", want, pgArgs)
		}
	}
	foundHBA := false
	for _, m := range pgMounts {
		if m.Path == "/etc/minicloud/pg/pg_hba.conf" {
			foundHBA = true
			if !strings.Contains(m.Content, "hostssl all all 127.0.0.1/32 scram-sha-256") || !strings.Contains(m.Content, "hostnossl all all all reject") {
				t.Fatalf("postgres hba not TLS-only: %s", m.Content)
			}
		}
		if m.Path == "/etc/minicloud/pg/tls/key.pem" && m.Mode != 0o600 {
			t.Fatalf("postgres key mode=%o", m.Mode)
		}
	}
	if !foundHBA {
		t.Fatal("postgres hba mount missing")
	}
	mysqlMounts, mysqlArgs, err := mysqlProviderTLS(dir, "uid-mysql-tls", host)
	if err != nil {
		t.Fatal(err)
	}
	mysqlJoined := strings.Join(mysqlArgs, " ")
	for _, want := range []string{"--ssl-ca=/etc/minicloud/mysql/tls/ca.crt", "--ssl-cert=/etc/minicloud/mysql/tls/fullchain.pem", "--ssl-key=/etc/minicloud/mysql/tls/key.pem", "--require-secure-transport=ON"} {
		if !strings.Contains(mysqlJoined, want) {
			t.Fatalf("mariadb TLS args missing %q: %v", want, mysqlArgs)
		}
	}
	if len(mysqlMounts) != 3 {
		t.Fatalf("mariadb TLS mounts=%v", mysqlMounts)
	}
	issued, caRaw, _, err := providerTLSMaterial(dir, "uid-pg-tls", host)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pki.VerifyLeaf(issued.CertificatePEM, caRaw, host); err != nil {
		t.Fatalf("internal host SAN not verified: %v", err)
	}
	if _, err := pki.VerifyLeaf(issued.CertificatePEM, caRaw, "wrong.example.test"); err == nil {
		t.Fatal("certificate accepted wrong hostname")
	}
	other, err := pki.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Ensure(); err != nil {
		t.Fatal(err)
	}
	otherCA, err := other.TrustBundlePEM()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pki.VerifyLeaf(issued.CertificatePEM, otherCA, host); err == nil {
		t.Fatal("certificate accepted an external/unrelated CA")
	}
	dsn := postgresAdminDSN("127.0.0.1:15432", "app", "pw", "orders", filepath.Join(dir, "pki", "trust-bundle.pem"))
	if !strings.Contains(dsn, "sslmode=verify-full") || !strings.Contains(dsn, "sslrootcert=") {
		t.Fatalf("postgres DSN not TLS verified: %s", dsn)
	}
}

func TestNativeTLSReloadPollCalledOncePerLeafRotation(t *testing.T) {
	dir := t.TempDir()
	uid := "uid-reload-poll"
	host := "orders.prod.acme.home.lab"
	if _, _, _, err := providerTLSMaterial(dir, uid, host); err != nil {
		t.Fatal(err)
	}
	paths, err := nativeTLSLeafPaths(dir, uid)
	if err != nil {
		t.Fatal(err)
	}
	rl := certreload.New()
	reloads := 0
	reload := func(ctx context.Context) error {
		reloads++
		return nil
	}
	if changed, err := pollNativeTLSReload(context.Background(), rl, paths, reload); err != nil || len(changed) != 0 || reloads != 0 {
		t.Fatalf("baseline changed=%v reloads=%d err=%v", changed, reloads, err)
	}
	m, err := pki.NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Ensure(); err != nil {
		t.Fatal(err)
	}
	req := pki.ServerLeafRequest(uid, "home.lab")
	req.DNSNames = append(req.DNSNames, host)
	issued, err := m.IssueCertificate(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SaveLeaf("tls-"+uid, issued); err != nil {
		t.Fatal(err)
	}
	if err := m.WriteLeafMetadata("tls-"+uid, req); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	changed, err := pollNativeTLSReload(context.Background(), rl, paths, reload)
	if err != nil || len(changed) == 0 || reloads != 1 {
		t.Fatalf("rotation changed=%v reloads=%d err=%v", changed, reloads, err)
	}
	if changed, err := pollNativeTLSReload(context.Background(), rl, paths, reload); err != nil || len(changed) != 0 || reloads != 1 {
		t.Fatalf("steady changed=%v reloads=%d err=%v", changed, reloads, err)
	}
}

func TestReloadNativeSQLTLSInvokesTypedHook(t *testing.T) {
	fake := newFakeSQLAdmin()
	var seenEngine, seenAddr, seenUser string
	factory := func(ctx context.Context, engine, addr, user, password string) (sqlAdmin, error) {
		seenEngine, seenAddr, seenUser = engine, addr, user
		return fake, nil
	}
	if err := reloadNativeSQLTLS(context.Background(), factory, "postgresql", "127.0.0.1:15432", "app", "pw", ""); err != nil {
		t.Fatal(err)
	}
	if fake.reloadCalls.Load() != 1 || seenEngine != "postgresql" || seenAddr != "127.0.0.1:15432" || seenUser != "app" {
		t.Fatalf("reload calls=%d engine=%s addr=%s user=%s", fake.reloadCalls.Load(), seenEngine, seenAddr, seenUser)
	}
}

func TestSQLProviderApplyStartsTLSReloadWatcher(t *testing.T) {
	stopAllNativeTLSReloads()
	defer stopAllNativeTLSReloads()
	oldInterval := nativeTLSReloadInterval
	nativeTLSReloadInterval = 10 * time.Millisecond
	defer func() { nativeTLSReloadInterval = oldInterval }()
	cat, rsvc, _, _, _ := setup(t)
	_ = cat
	provRaw, _ := rsvc.Provider("sql", "postgresql")
	sqlProv := provRaw.(*sqlProvider)
	dir := t.TempDir()
	root := filepath.Join(dir, "pki", "trust-bundle.pem")
	sqlProv.simpleProvider.stateDir = dir
	sqlProv.postgresRootCert = root
	fake := newFakeSQLAdmin()
	var factoryCalls atomic.Int32
	sqlProv.adminFactory = func(ctx context.Context, engine, addr, user, password string) (sqlAdmin, error) {
		factoryCalls.Add(1)
		return fake, nil
	}
	uid := "uid-reload-provider"
	r := domain.Resource{
		UID: uid, Name: "orders", Provider: "sql", Type: "postgresql", TenantUID: "t1", Tenant: "acme", ProjectUID: "p1", Project: "prod",
		Plan: "small", Spec: json.RawMessage(`{"storageGb":10}`),
	}
	if _, out, _, err := sqlProv.Apply(context.Background(), domain.Operation{UID: "op-reload"}, r); err != nil || out["internalHost"] == "" {
		t.Fatalf("apply out=%v err=%v", out, err)
	}
	// Rotate the mounted leaf; the watcher must call the typed reload hook.
	m, err := pki.NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	req := pki.ServerLeafRequest(uid, "home.lab")
	req.DNSNames = append(req.DNSNames, "orders.prod.acme.home.lab")
	issued, err := m.IssueCertificate(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SaveLeaf("tls-"+uid, issued); err != nil {
		t.Fatal(err)
	}
	if err := m.WriteLeafMetadata("tls-"+uid, req); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if fake.reloadCalls.Load() >= 1 && factoryCalls.Load() >= 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("TLS reload hook not invoked: reloads=%d factory=%d", fake.reloadCalls.Load(), factoryCalls.Load())
}
