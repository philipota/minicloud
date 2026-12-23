package providers

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/credentials"
	"github.com/philipota/minicloud/internal/domain"
)

type failingSQLAdmin struct {
	*fakeSQLAdmin
	applyErr  error
	revokeErr error
}

func (f *failingSQLAdmin) EnsureUser(context.Context, sqlUserDecl, string) error {
	return f.applyErr
}

func (f *failingSQLAdmin) DeleteUser(context.Context, string) error {
	return f.revokeErr
}

func TestSQLProviderCredentialDatabaseAdminAppliesAndRevokes(t *testing.T) {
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
	adminRef := "secret://res-cred-1/password"
	if _, err := sec.Put(ctx, ten.UID, "res-cred-1", adminRef, []byte("admin-secret-value")); err != nil {
		t.Fatal(err)
	}
	fake := newFakeSQLAdmin()
	var gotEngine, gotAddr, gotUser, gotPassword string
	sqlProv.adminFactory = func(_ context.Context, engine, addr, user, password string) (sqlAdmin, error) {
		gotEngine, gotAddr, gotUser, gotPassword = engine, addr, user, password
		return fake, nil
	}
	resource := domain.Resource{
		UID: "res-cred-1", TenantUID: ten.UID, Provider: "sql", Type: "postgresql",
		Outputs:    map[string]any{"host": "db.internal", "port": 5432, "username": "app"},
		SecretRefs: map[string]string{"password": adminRef},
	}
	admin, err := sqlProv.CredentialDatabaseAdmin(ctx, resource)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := admin.(*sqlCredentialAdmin); !ok {
		t.Fatalf("admin=%T", admin)
	}
	if err := admin.ApplyPassword(ctx, "lease_user", "lease-secret-value"); err != nil {
		t.Fatal(err)
	}
	if gotEngine != "postgresql" || gotAddr != "db.internal:5432" || gotUser != "app" || gotPassword != "admin-secret-value" {
		t.Fatalf("admin connection engine=%q addr=%q user=%q pass-match=%v", gotEngine, gotAddr, gotUser, gotPassword == "admin-secret-value")
	}
	if fake.users["lease_user"] != "lease-secret-value" {
		t.Fatalf("password not applied: %v", fake.users)
	}
	if err := admin.RevokeUser(ctx, "lease_user"); err != nil {
		t.Fatal(err)
	}
	if _, exists := fake.users["lease_user"]; exists {
		t.Fatalf("user not revoked: %v", fake.users)
	}
}

func TestSQLProviderCredentialDatabaseAdminMariaDBAndMissingConfiguration(t *testing.T) {
	_, rsvc, sec, _, st := setup(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]

	provRaw, _ := rsvc.Provider("sql", "mariadb")
	sqlProv := provRaw.(*sqlProvider)
	adminRef := "secret://res-cred-2/password"
	if _, err := sec.Put(ctx, ten.UID, "res-cred-2", adminRef, []byte("root-secret")); err != nil {
		t.Fatal(err)
	}
	fake := newFakeSQLAdmin()
	var gotEngine string
	sqlProv.adminFactory = func(_ context.Context, engine, _, _, _ string) (sqlAdmin, error) {
		gotEngine = engine
		return fake, nil
	}
	resource := domain.Resource{
		UID: "res-cred-2", TenantUID: ten.UID, Provider: "sql", Type: "mariadb",
		Outputs:    map[string]any{"host": "127.0.0.1", "port": 3306},
		SecretRefs: map[string]string{"password": adminRef},
	}
	admin, err := sqlProv.CredentialDatabaseAdmin(ctx, resource)
	if err != nil {
		t.Fatal(err)
	}
	if err := admin.ApplyPassword(ctx, "shop_user", "shop-secret"); err != nil {
		t.Fatal(err)
	}
	if gotEngine != "mariadb" || fake.users["shop_user"] != "shop-secret" {
		t.Fatalf("engine=%q users=%v", gotEngine, fake.users)
	}

	// Missing secretRef, port or unsupported engine yields a typed unavailable error.
	cases := []domain.Resource{
		{UID: "r", TenantUID: ten.UID, Provider: "sql", Type: "mariadb", Outputs: map[string]any{"port": 3306}},
		{UID: "r", TenantUID: ten.UID, Provider: "sql", Type: "mariadb", SecretRefs: map[string]string{"password": adminRef}},
	}
	for _, res := range cases {
		if _, err := sqlProv.CredentialDatabaseAdmin(ctx, res); !errors.Is(err, credentials.ErrDatabaseAdminUnavailable) {
			t.Fatalf("resource=%+v err=%v", res, err)
		}
	}
	badProv := &sqlProvider{simpleProvider: &simpleProvider{
		sec: sec,
		typ: catalog.ResourceType{Provider: "sql", Kind: "redis"},
	}}
	if _, err := badProv.CredentialDatabaseAdmin(ctx, domain.Resource{
		UID: "r", TenantUID: ten.UID, Provider: "sql", Type: "redis",
		Outputs: map[string]any{"port": 6379}, SecretRefs: map[string]string{"password": adminRef},
	}); !errors.Is(err, credentials.ErrDatabaseAdminUnavailable) {
		t.Fatalf("unsupported engine err=%v", err)
	}
}

func TestSQLProviderCredentialDatabaseAdminRedactsPasswordsFromErrors(t *testing.T) {
	ctx := context.Background()
	const adminPass = "admin-secret-value"
	const leasePass = "lease-secret-value"
	admin := &sqlCredentialAdmin{
		factory: func(context.Context, string, string, string, string) (sqlAdmin, error) {
			return &failingSQLAdmin{applyErr: errors.New("rejected password " + leasePass + " using " + adminPass)}, nil
		},
		engine: "postgresql", addr: "127.0.0.1:5432", user: "app", adminCredential: adminPass,
	}
	err := admin.ApplyPassword(ctx, "lease_user", leasePass)
	if err == nil {
		t.Fatal("expected apply failure")
	}
	for _, secret := range []string{leasePass, adminPass} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error leaked secret %q: %v", secret, err)
		}
	}
	if !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("error missing redaction marker: %v", err)
	}

	openErrAdmin := &sqlCredentialAdmin{
		factory: func(context.Context, string, string, string, string) (sqlAdmin, error) {
			return nil, errors.New("dial failed for " + adminPass)
		},
		engine: "mariadb", addr: "127.0.0.1:3306", user: "root", adminCredential: adminPass,
	}
	if err := openErrAdmin.ApplyPassword(ctx, "lease_user", leasePass); err == nil || strings.Contains(err.Error(), adminPass) {
		t.Fatalf("open error=%v", err)
	}
	if err := admin.ApplyPassword(ctx, "lease_user", ""); !errors.Is(err, credentials.ErrInvalidCredential) {
		t.Fatalf("empty password err=%v", err)
	}
}
