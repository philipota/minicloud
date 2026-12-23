package providers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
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
	genBefore := fakeAdmin.users["reporting"]
	_, out2, refs2, err := sqlProv.Apply(ctx, domain.Operation{UID: "op-sql-2"}, r)
	if err != nil {
		t.Fatalf("repeat sql apply: %v", err)
	}
	if fakeAdmin.users["reporting"] != genBefore {
		t.Fatal("repeat apply rotated generated user password")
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
