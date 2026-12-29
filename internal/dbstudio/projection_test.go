package dbstudio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

func projTestStore(t *testing.T) *store.Store {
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

func projTestUID(t *testing.T) string {
	t.Helper()
	uid, err := domain.NewUID()
	if err != nil {
		t.Fatal(err)
	}
	return uid
}

func projTestTenant(t *testing.T, st *store.Store, name string) domain.Tenant {
	t.Helper()
	tenant := domain.Tenant{UID: projTestUID(t), Name: name}
	if err := st.CreateTenant(context.Background(), tenant); err != nil {
		t.Fatal(err)
	}
	return tenant
}

func projTestProject(t *testing.T, st *store.Store, tenant domain.Tenant, name string) domain.Project {
	t.Helper()
	project := domain.Project{UID: projTestUID(t), TenantUID: tenant.UID, Name: name}
	if err := st.CreateProject(context.Background(), project); err != nil {
		t.Fatal(err)
	}
	return project
}

func projTestGroup(t *testing.T, st *store.Store, project domain.Project, name string) domain.ResourceGroup {
	t.Helper()
	group := domain.ResourceGroup{UID: projTestUID(t), ProjectUID: project.UID, Name: name}
	if err := st.CreateResourceGroup(context.Background(), group); err != nil {
		t.Fatal(err)
	}
	return group
}

func projTestCreateResource(t *testing.T, st *store.Store, tenant domain.Tenant, project domain.Project, group domain.ResourceGroup, name, provider, typ, spec string, outputs map[string]any, tags map[string]string, secretRefs map[string]string) domain.Resource {
	t.Helper()
	if strings.TrimSpace(spec) == "" {
		spec = `{}`
	}
	if outputs == nil {
		outputs = map[string]any{}
	}
	if tags == nil {
		tags = map[string]string{}
	}
	if secretRefs == nil {
		secretRefs = map[string]string{}
	}
	r := domain.Resource{
		UID:  projTestUID(t),
		ID:   domain.CanonicalResourceID(tenant.Name, project.Name, group.Name, provider, typ, name),
		Name: name, Provider: provider, Type: typ, APIVersion: "v1",
		Tenant: tenant.Name, TenantUID: tenant.UID,
		Project: project.Name, ProjectUID: project.UID,
		ResourceGroup: group.Name, GroupUID: group.UID,
		Location: "local", Plan: "small", Tags: tags, Spec: json.RawMessage(spec),
		Outputs: outputs, SecretRefs: secretRefs,
		Status: domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"},
	}
	if err := st.CreateResource(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	return r
}

func projTestRole(t *testing.T, st *store.Store, name string, perms ...string) {
	t.Helper()
	if err := st.CreateRoleDefinition(context.Background(), domain.RoleDefinition{Name: name, Permissions: perms}); err != nil {
		t.Fatal(err)
	}
}

func projTestAssign(t *testing.T, st *store.Store, tenantUID, principalUID, role, scopeType, scopeUID string) {
	t.Helper()
	err := st.CreateRoleAssignment(context.Background(), domain.RoleAssignment{
		UID: projTestUID(t), PrincipalUID: principalUID, Role: role,
		ScopeType: scopeType, ScopeUID: scopeUID, TenantUID: tenantUID,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func projTestUser(t *testing.T, st *store.Store, tenantUID, subject, name string) domain.Principal {
	t.Helper()
	user, err := st.UpsertUserBySubject(context.Background(), tenantUID, subject, name+"@example.test", name, nil)
	if err != nil {
		t.Fatal(err)
	}
	return user
}

func projTestSorted(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

func TestEffectiveSubjectEngineAndConnectionID(t *testing.T) {
	if got := EffectiveSubject(domain.Principal{UID: "u1", Subject: "  sub-1  "}); got != "sub-1" {
		t.Fatalf("effective subject=%q", got)
	}
	if got := EffectiveSubject(domain.Principal{UID: "u1"}); got != "u1" {
		t.Fatalf("effective subject fallback=%q", got)
	}
	if got := EffectiveSubject(domain.Principal{UID: "u1", Subject: "   "}); got != "u1" {
		t.Fatalf("effective subject blank fallback=%q", got)
	}

	engineCases := []struct {
		provider, typ, want string
		ok                  bool
	}{
		{"sql", "postgresql", "postgres", true},
		{"sql", "postgres", "postgres", true},
		{"db", "postgresql", "postgres", true},
		{"sql", "mariadb", "mysql", true},
		{"sql", "mysql", "mysql", true},
		{"sql", "tidb", "", false},
		{" SQL ", " PostgreSQL ", "postgres", true},
		{"db", "mysql", "", false},
		{"sql", "redis", "", false},
		{"storage", "s3", "", false},
	}
	for _, tc := range engineCases {
		got, ok := SupportedSQLEngine(tc.provider, tc.typ)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("SupportedSQLEngine(%q,%q)=(%q,%v), want (%q,%v)", tc.provider, tc.typ, got, ok, tc.want, tc.ok)
		}
	}

	id := ConnectionID("res-1", "app")
	sum := sha256.Sum256([]byte("res-1\x00app"))
	want := "mc-" + hex.EncodeToString(sum[:8])
	if id != want {
		t.Fatalf("connection id=%q want=%q", id, want)
	}
	if !regexp.MustCompile(`^mc-[0-9a-f]{16}$`).MatchString(id) || len(id) > 64 || id != strings.ToLower(id) {
		t.Fatalf("invalid connection id=%q", id)
	}
	if id == ConnectionID("res-1", "other") || id == ConnectionID("res-2", "app") {
		t.Fatalf("connection id is not binding resource+database: %q", id)
	}
	if ConnectionID("res-1", "app") != id {
		t.Fatal("connection id is not deterministic")
	}
}

func TestBuildProjectionGrantsRBAC(t *testing.T) {
	ctx := context.Background()
	st := projTestStore(t)
	tenant := projTestTenant(t, st, "acme")
	prod := projTestProject(t, st, tenant, "prod")
	prodGroup := projTestGroup(t, st, prod, "data")
	labs := projTestProject(t, st, tenant, "labs")
	labsGroup := projTestGroup(t, st, labs, "analytics")

	orders := projTestCreateResource(t, st, tenant, prod, prodGroup, "orders", "sql", "postgresql",
		`{"storageGb":10,"databases":[{"name":"audit"},{"name":"app"}]}`,
		map[string]any{"internalHost": "orders.prod.acme.home.lab", "internalPort": 5432},
		map[string]string{"environment": "production"}, nil)
	metrics := projTestCreateResource(t, st, tenant, labs, labsGroup, "metrics", "sql", "postgresql",
		`{"storageGb":10,"databases":[{"name":"metrics"}]}`,
		map[string]any{"internalHost": "metrics.labs.acme.home.lab", "internalPort": 5432},
		map[string]string{"environment": "production"}, nil)

	projTestRole(t, st, "db-reader", "databases/read")
	projTestRole(t, st, "studio-user", "shared/dbstudio/use")

	alice := projTestUser(t, st, tenant.UID, "sub-alice", "Alice")
	projTestAssign(t, st, tenant.UID, alice.UID, "studio-user", string(domain.ScopeTenant), tenant.UID)
	projTestAssign(t, st, tenant.UID, alice.UID, "db-reader", string(domain.ScopeProject), prod.UID)

	bob := projTestUser(t, st, tenant.UID, "sub-bob", "Bob")
	projTestAssign(t, st, tenant.UID, bob.UID, "reader", string(domain.ScopeTenant), tenant.UID)

	carol := projTestUser(t, st, tenant.UID, "sub-carol", "Carol")
	projTestAssign(t, st, tenant.UID, carol.UID, "studio-user", string(domain.ScopeTenant), tenant.UID)
	projTestAssign(t, st, tenant.UID, carol.UID, "db-reader", string(domain.ScopeProject), prod.UID)
	if err := st.UpdateUserProfile(ctx, carol.UID, carol.Name, carol.Email, true); err != nil {
		t.Fatal(err)
	}

	servicePrincipal := domain.Principal{
		UID: projTestUID(t), Kind: "service_principal", TenantUID: tenant.UID,
		Name: "ci", Subject: "sub-ci", SecretHash: "hash",
	}
	if err := st.CreateServicePrincipal(ctx, servicePrincipal); err != nil {
		t.Fatal(err)
	}
	projTestAssign(t, st, tenant.UID, servicePrincipal.UID, "studio-user", string(domain.ScopeTenant), tenant.UID)
	projTestAssign(t, st, tenant.UID, servicePrincipal.UID, "db-reader", string(domain.ScopeProject), prod.UID)

	dave := projTestUser(t, st, tenant.UID, "sub-dave", "Dave")
	projTestAssign(t, st, tenant.UID, dave.UID, "db-reader", string(domain.ScopeProject), prod.UID)

	erin := projTestUser(t, st, tenant.UID, "sub-erin", "Erin")
	projTestAssign(t, st, tenant.UID, erin.UID, "studio-user", string(domain.ScopeTenant), tenant.UID)
	projTestAssign(t, st, tenant.UID, erin.UID, "db-reader", string(domain.ScopeResource), orders.UID)

	frank := projTestUser(t, st, tenant.UID, "sub-frank", "Frank")
	projTestAssign(t, st, tenant.UID, frank.UID, "studio-user", string(domain.ScopeTenant), tenant.UID)
	projTestAssign(t, st, tenant.UID, frank.UID, "db-reader", string(domain.ScopeProject), labs.UID)

	grace := projTestUser(t, st, tenant.UID, "sub-grace", "Grace")
	projTestAssign(t, st, tenant.UID, grace.UID, "studio-user", string(domain.ScopeTenant), tenant.UID)
	analysts, err := st.CreateGroup(ctx, tenant.UID, "analysts")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddGroupMember(ctx, analysts.UID, grace.UID); err != nil {
		t.Fatal(err)
	}
	projTestAssign(t, st, tenant.UID, analysts.UID, "db-reader", string(domain.ScopeProject), prod.UID)

	heidi := projTestUser(t, st, tenant.UID, "sub-heidi", "Heidi")
	projTestAssign(t, st, tenant.UID, heidi.UID, "studio-user", string(domain.ScopeTenant), tenant.UID)
	legacyAnalysts, err := st.CreateGroup(ctx, tenant.UID, "legacy-analysts")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddGroupMember(ctx, legacyAnalysts.UID, heidi.UID); err != nil {
		t.Fatal(err)
	}
	// Legacy compatibility: assignment stored by group name instead of UID.
	projTestAssign(t, st, tenant.UID, legacyAnalysts.Name, "db-reader", string(domain.ScopeProject), prod.UID)

	jane := projTestUser(t, st, tenant.UID, "sub-jane", "Jane")
	projTestAssign(t, st, tenant.UID, jane.UID, "studio-user", string(domain.ScopeTenant), tenant.UID)
	projTestAssign(t, st, tenant.UID, jane.UID, "db-reader", string(domain.ScopeResourceGroup), prodGroup.UID)

	ivan := projTestUser(t, st, tenant.UID, "", "Ivan")
	projTestAssign(t, st, tenant.UID, ivan.UID, "studio-user", string(domain.ScopeTenant), tenant.UID)
	projTestAssign(t, st, tenant.UID, ivan.UID, "db-reader", string(domain.ScopeResource), orders.UID)

	fixedNow := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	opts := ProjectionOptions{Now: func() time.Time { return fixedNow }, DefaultEnvironment: "other"}
	projection, err := BuildProjection(ctx, st, tenant, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(projection.Skipped) != 0 {
		t.Fatalf("unexpected skips: %+v", projection.Skipped)
	}
	if len(projection.Connections) != 3 {
		t.Fatalf("connections=%+v", projection.Connections)
	}
	orderIDs := map[string]string{}
	metricsID := ""
	for _, conn := range projection.Connections {
		if conn.Engine != "postgres" {
			t.Fatalf("engine=%q", conn.Engine)
		}
		switch conn.ResourceUID {
		case orders.UID:
			orderIDs[conn.Database] = conn.ID
		case metrics.UID:
			metricsID = conn.ID
		default:
			t.Fatalf("unexpected connection resource=%q", conn.ResourceUID)
		}
	}
	if len(orderIDs) != 2 || orderIDs["app"] == "" || orderIDs["audit"] == "" || metricsID == "" {
		t.Fatalf("connection map orders=%v metrics=%q", orderIDs, metricsID)
	}
	wantOrders := projTestSorted([]string{orderIDs["app"], orderIDs["audit"]})

	bySubject := map[string][]string{}
	for _, grant := range projection.Grants {
		if grant.Level != "read" || !grant.GrantedAt.Equal(fixedNow) || grant.ExpiresAt != nil {
			t.Fatalf("unexpected grant fields: %+v", grant)
		}
		bySubject[grant.Subject] = append(bySubject[grant.Subject], grant.ConnectionID)
	}
	for subject, ids := range bySubject {
		bySubject[subject] = projTestSorted(ids)
	}
	wantOrdersSubjects := []string{"sub-alice", "sub-erin", "sub-grace", "sub-heidi", "sub-jane", ivan.UID}
	for _, subject := range wantOrdersSubjects {
		if !reflect.DeepEqual(bySubject[subject], wantOrders) {
			t.Fatalf("grants for %q=%v, want orders=%v", subject, bySubject[subject], wantOrders)
		}
	}
	if !reflect.DeepEqual(bySubject["sub-frank"], []string{metricsID}) {
		t.Fatalf("frank grants=%v want [%s]", bySubject["sub-frank"], metricsID)
	}
	for _, subject := range []string{"sub-bob", "sub-carol", "sub-ci", servicePrincipal.UID, "sub-dave", ""} {
		if _, ok := bySubject[subject]; ok {
			t.Fatalf("unexpected grants for %q: %v", subject, bySubject[subject])
		}
	}
	if len(bySubject["sub-alice"]) != 2 || len(bySubject["sub-frank"]) != 1 {
		t.Fatalf("unexpected grant distribution: %+v", bySubject)
	}
	if len(projection.Grants) != 13 {
		t.Fatalf("total grants=%d want 13", len(projection.Grants))
	}

	projection2, err := BuildProjection(ctx, st, tenant, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(projection, projection2) {
		t.Fatalf("projection is not deterministic:\n%+v\n%+v", projection, projection2)
	}
}

func TestBuildProjectionEnginesMultiDatabaseAndMetadata(t *testing.T) {
	ctx := context.Background()
	st := projTestStore(t)
	tenant := projTestTenant(t, st, "acme")
	prod := projTestProject(t, st, tenant, "prod")
	group := projTestGroup(t, st, prod, "data")

	pg := projTestCreateResource(t, st, tenant, prod, group, "pgorders", "sql", "postgresql",
		`{"storageGb":10,"databases":[{"name":"logs"},{"name":"app"}]}`,
		map[string]any{
			"internalHost":        "pgorders.prod.acme.home.lab",
			"internalPort":        5432,
			"sqlManagedDatabases": []any{"app", "logs", "app"},
			"internalUrl":         "postgres://internal/do-not-leak",
			"username":            "app_owner",
			"sqlManagedUsers":     []any{"app_owner"},
		},
		map[string]string{"environment": "production"}, nil)
	shop := projTestCreateResource(t, st, tenant, prod, group, "shop", "sql", "mariadb",
		`{"storageGb":10}`,
		map[string]any{
			"internalHost":        "shop.prod.acme.home.lab",
			"internalPort":        3306,
			"sqlManagedDatabases": []any{"shop_db"},
		},
		map[string]string{"environment": "qa"}, nil)
	legacy := projTestCreateResource(t, st, tenant, prod, group, "legacy", "db", "postgresql",
		`{"databases":[{"name":"legacy_db"}]}`,
		map[string]any{"internalHost": "legacy.prod.acme.home.lab", "internalPort": 5432},
		nil, nil)
	fallback := projTestCreateResource(t, st, tenant, prod, group, "fallback", "sql", "postgresql",
		`{}`,
		map[string]any{
			"host":     "fallback.prod.acme.home.lab",
			"port":     5433,
			"database": "fallback_db",
		},
		map[string]string{"environment": "not-allowed"}, nil)

	fixedNow := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	opts := ProjectionOptions{
		Now:                func() time.Time { return fixedNow },
		DefaultEnvironment: "staging",
	}
	projection, err := BuildProjection(ctx, st, tenant, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(projection.Skipped) != 0 {
		t.Fatalf("unexpected skips: %+v", projection.Skipped)
	}
	if len(projection.Connections) != 5 {
		t.Fatalf("connections=%d want 5: %+v", len(projection.Connections), projection.Connections)
	}
	byKey := map[string]ConnectionSpec{}
	idRE := regexp.MustCompile(`^mc-[0-9a-f]{16}$`)
	for _, conn := range projection.Connections {
		if !idRE.MatchString(conn.ID) || len(conn.ID) > 64 || conn.ID != strings.ToLower(conn.ID) {
			t.Fatalf("invalid connection id %q", conn.ID)
		}
		if conn.ID != ConnectionID(conn.ResourceUID, conn.Database) {
			t.Fatalf("connection id mismatch for %+v", conn)
		}
		if conn.Group != "prod / data" {
			t.Fatalf("group=%q", conn.Group)
		}
		for key := range conn.Definition {
			switch key {
			case "host", "port", "database", "ssl":
			default:
				t.Fatalf("definition contains disallowed key %q: %+v", key, conn.Definition)
			}
		}
		if len(conn.Definition) != 4 {
			t.Fatalf("definition keys=%v", conn.Definition)
		}
		ssl, _ := conn.Definition["ssl"].(map[string]any)
		if ssl["mode"] != "verify-full" {
			t.Fatalf("definition ssl=%v", conn.Definition["ssl"])
		}
		if _, ok := conn.Definition["port"].(int); !ok {
			t.Fatalf("definition port type=%T", conn.Definition["port"])
		}
		byKey[conn.ResourceName+"/"+conn.Database] = conn
	}

	pgApp := byKey["pgorders/app"]
	if pgApp.Engine != "postgres" || pgApp.Environment != "production" || pgApp.Name != "prod/data/pgorders/app (postgres)" {
		t.Fatalf("pg app connection=%+v", pgApp)
	}
	pgLogs := byKey["pgorders/logs"]
	if pgLogs.Engine != "postgres" || pgLogs.ID == pgApp.ID {
		t.Fatalf("pg logs connection=%+v", pgLogs)
	}
	if pgApp.Definition["host"] != "pgorders.prod.acme.home.lab" || pgApp.Definition["port"] != 5432 || pgApp.Definition["database"] != "app" {
		t.Fatalf("pg app definition=%+v", pgApp.Definition)
	}
	if pgApp.ResourceUID != pg.UID {
		t.Fatalf("resource uid=%q want %q", pgApp.ResourceUID, pg.UID)
	}

	shopConn := byKey["shop/shop_db"]
	if shopConn.Engine != "mysql" || shopConn.Environment != "staging" || shopConn.Name != "prod/data/shop/shop_db (mysql)" {
		t.Fatalf("shop connection=%+v", shopConn)
	}
	if shopConn.ResourceUID != shop.UID || shopConn.Definition["port"] != 3306 {
		t.Fatalf("shop connection=%+v", shopConn)
	}
	legacyConn := byKey["legacy/legacy_db"]
	if legacyConn.Engine != "postgres" || legacyConn.Environment != "staging" || legacyConn.ResourceUID != legacy.UID {
		t.Fatalf("legacy connection=%+v", legacyConn)
	}
	fallbackConn := byKey["fallback/fallback_db"]
	if fallbackConn.Engine != "postgres" || fallbackConn.Environment != "staging" ||
		fallbackConn.Definition["host"] != "fallback.prod.acme.home.lab" ||
		fallbackConn.Definition["port"] != 5433 || fallbackConn.ResourceUID != fallback.UID {
		t.Fatalf("fallback connection=%+v", fallbackConn)
	}

	projection2, err := BuildProjection(ctx, st, tenant, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(projection, projection2) {
		t.Fatalf("projection is not stable:\n%+v\n%+v", projection, projection2)
	}

	otherEnv, err := BuildProjection(ctx, st, tenant, ProjectionOptions{Now: func() time.Time { return fixedNow }})
	if err != nil {
		t.Fatal(err)
	}
	envByResource := map[string]string{}
	for _, conn := range otherEnv.Connections {
		envByResource[conn.ResourceName] = conn.Environment
	}
	if envByResource["pgorders"] != "production" || envByResource["shop"] != "other" ||
		envByResource["legacy"] != "other" || envByResource["fallback"] != "other" {
		t.Fatalf("environments=%v", envByResource)
	}
}

func TestBuildProjectionSkipsDeployedDBStudioGovernanceDatabase(t *testing.T) {
	ctx := context.Background()
	st := projTestStore(t)
	tenant := projTestTenant(t, st, "acme")
	prod := projTestProject(t, st, tenant, "prod")
	group := projTestGroup(t, st, prod, "data")
	gov := projTestCreateResource(t, st, tenant, prod, group, "dbstudio-db", "sql", "postgresql",
		`{"storageGb":10}`, map[string]any{"host": "127.0.0.1", "port": 16000, "internalHost": "dbstudio-db.prod.acme.home.lab", "internalPort": 16000, "database": "dbstudio-db"},
		map[string]string{"role": "dbstudio-governance"}, nil)
	projTestCreateResource(t, st, tenant, prod, group, "dbstudio", "dbstudio", "studio",
		`{"governanceDatabase":"dbstudio-db"}`, map[string]any{"governanceDatabase": "dbstudio-db", "governanceDatabaseUid": gov.UID},
		map[string]string{"role": "dbstudio"}, nil)
	app := projTestCreateResource(t, st, tenant, prod, group, "app", "sql", "postgresql",
		`{"databases":[{"name":"orders"}]}`, map[string]any{"internalHost": "app.prod.acme.home.lab", "internalPort": 5432},
		nil, nil)
	projection, err := BuildProjection(ctx, st, tenant, ProjectionOptions{DefaultEnvironment: "other"})
	if err != nil {
		t.Fatal(err)
	}
	if len(projection.Connections) != 1 || projection.Connections[0].ResourceUID != app.UID {
		t.Fatalf("connections=%+v", projection.Connections)
	}
	for _, skip := range projection.Skipped {
		if skip.ResourceUID == gov.UID {
			if !strings.Contains(skip.Reason, "gouvernance") {
				t.Fatalf("skip reason=%q", skip.Reason)
			}
			return
		}
	}
	t.Fatalf("governance database not skipped: %+v", projection.Skipped)
}

func TestBuildProjectionSkipsAndDiagnostics(t *testing.T) {
	ctx := context.Background()
	st := projTestStore(t)
	tenant := projTestTenant(t, st, "acme")
	prod := projTestProject(t, st, tenant, "prod")
	group := projTestGroup(t, st, prod, "data")

	loop := projTestCreateResource(t, st, tenant, prod, group, "loopback", "sql", "postgresql",
		`{"databases":[{"name":"app"}]}`,
		map[string]any{
			"host":            "127.0.0.1",
			"port":            5432,
			"internalUrl":     "postgres://internal/do-not-leak",
			"sqlManagedUsers": []any{"do-not-leak-user"},
		},
		map[string]string{"environment": "production"},
		map[string]string{"db": "secret://orders/db"})
	localLoop := projTestCreateResource(t, st, tenant, prod, group, "local-loop", "sql", "postgresql",
		`{"databases":[{"name":"local_app"}]}`,
		map[string]any{"host": "127.0.0.1", "port": 5432}, nil, nil)
	missingHost := projTestCreateResource(t, st, tenant, prod, group, "missing-host", "sql", "postgresql",
		`{"databases":[{"name":"app"}]}`,
		map[string]any{"port": 5432}, nil, nil)
	missingPort := projTestCreateResource(t, st, tenant, prod, group, "missing-port", "sql", "postgresql",
		`{"databases":[{"name":"app"}]}`,
		map[string]any{"internalHost": "ok.internal"}, nil, nil)
	missingDB := projTestCreateResource(t, st, tenant, prod, group, "missing-db", "sql", "postgresql",
		`{}`,
		map[string]any{"internalHost": "ok.internal", "internalPort": 5432}, nil, nil)
	unsupported := projTestCreateResource(t, st, tenant, prod, group, "unsupported", "sql", "redis",
		`{}`,
		map[string]any{"internalHost": "ok.internal", "internalPort": 6379}, nil, nil)
	unrelated := projTestCreateResource(t, st, tenant, prod, group, "bucket", "storage", "s3",
		`{}`,
		map[string]any{"internalHost": "ok.internal", "internalPort": 9000}, nil, nil)

	fixedNow := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	projection, err := BuildProjection(ctx, st, tenant, ProjectionOptions{Now: func() time.Time { return fixedNow }})
	if err != nil {
		t.Fatal(err)
	}
	if len(projection.Connections) != 0 {
		t.Fatalf("expected no connections, got %+v", projection.Connections)
	}
	reasons := map[string]string{}
	for _, skip := range projection.Skipped {
		reasons[skip.ResourceUID] = skip.Reason
		text := skip.ResourceUID + " " + skip.ConnectionName + " " + skip.Reason
		for _, forbidden := range []string{"secret://", "postgres://", "do-not-leak", "do-not-leak-user", "127.0.0.1", "ok.internal"} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("skip diagnostic leaks %q: %+v", forbidden, skip)
			}
		}
	}
	if len(reasons) != 6 {
		t.Fatalf("skips=%+v", projection.Skipped)
	}
	if reasons[loop.UID] != "adresse interne manquante (loopback)" {
		t.Fatalf("loopback reason=%q", reasons[loop.UID])
	}
	if reasons[localLoop.UID] != "adresse interne manquante (loopback)" {
		t.Fatalf("local loopback reason=%q", reasons[localLoop.UID])
	}
	if reasons[missingHost.UID] != "hôte interne manquant" {
		t.Fatalf("missing host reason=%q", reasons[missingHost.UID])
	}
	if reasons[missingPort.UID] != "port interne manquant" {
		t.Fatalf("missing port reason=%q", reasons[missingPort.UID])
	}
	if reasons[missingDB.UID] != "aucune base de données déclarée" {
		t.Fatalf("missing db reason=%q", reasons[missingDB.UID])
	}
	if reasons[unsupported.UID] != "type SQL non supporté" {
		t.Fatalf("unsupported reason=%q", reasons[unsupported.UID])
	}
	if _, found := reasons[unrelated.UID]; found {
		t.Fatalf("unrelated resource should not produce a SQL skip: %+v", projection.Skipped)
	}

	hostLoopbackProjection, err := BuildProjection(ctx, st, tenant, ProjectionOptions{
		Now:          func() time.Time { return fixedNow },
		HostLoopback: "127.0.0.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	var localLoopConn *ConnectionSpec
	for i := range hostLoopbackProjection.Connections {
		if hostLoopbackProjection.Connections[i].ResourceUID == localLoop.UID {
			localLoopConn = &hostLoopbackProjection.Connections[i]
			break
		}
	}
	if localLoopConn == nil || localLoopConn.Definition["host"] != "127.0.0.1" || localLoopConn.Definition["port"] != 5432 {
		t.Fatalf("host-loopback projection=%+v", localLoopConn)
	}
	if ssl, _ := localLoopConn.Definition["ssl"].(map[string]any); ssl["mode"] != "disable" {
		t.Fatalf("host-loopback ssl=%v", localLoopConn.Definition["ssl"])
	}

	localProjection, err := BuildProjection(ctx, st, tenant, ProjectionOptions{
		Now:            func() time.Time { return fixedNow },
		InternalDomain: "localhost",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(localProjection.Skipped) != 4 {
		t.Fatalf("local skips=%+v", localProjection.Skipped)
	}
	localByResource := map[string]ConnectionSpec{}
	for _, conn := range localProjection.Connections {
		localByResource[conn.ResourceUID] = conn
	}
	localConn, ok := localByResource[localLoop.UID]
	if !ok || localConn.Definition["host"] != "127.0.0.1" || localConn.Definition["port"] != 5432 || localConn.Database != "local_app" {
		t.Fatalf("local loopback connection=%+v ok=%v", localConn, ok)
	}
	if _, ok := localByResource[loop.UID]; !ok {
		t.Fatalf("expected configured loopback resource to be projected: %+v", localProjection.Connections)
	}
}
