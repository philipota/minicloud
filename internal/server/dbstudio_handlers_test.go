package server

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
)

func dbstudioMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func dbstudioString(v any, key string) string {
	m := dbstudioMap(v)
	s, _ := m[key].(string)
	return s
}

func setupDBStudioFixture(t *testing.T, e *testEnv) domain.Resource {
	t.Helper()
	ctx := context.Background()
	pu, _ := domain.NewUID()
	proj := domain.Project{UID: pu, TenantUID: e.ten.UID, Name: "homelab"}
	if err := e.st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	gu, _ := domain.NewUID()
	grp := domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"}
	if err := e.st.CreateResourceGroup(ctx, grp); err != nil {
		t.Fatal(err)
	}
	ru, _ := domain.NewUID()
	res := domain.Resource{
		UID: ru, ID: domain.CanonicalResourceID(e.ten.Name, proj.Name, grp.Name, "sql", "postgresql", "homelab"),
		Name: "homelab", Provider: "sql", Type: "postgresql", APIVersion: "v1",
		Tenant: e.ten.Name, TenantUID: e.ten.UID, Project: proj.Name, ProjectUID: pu,
		ResourceGroup: grp.Name, GroupUID: gu, Location: "local", Plan: "small",
		Spec: json.RawMessage(`{"databases":[{"name":"app"}]}`),
		Outputs: map[string]any{
			"host": "127.0.0.1", "port": 15432, "internalHost": "homelab.db.home.lab", "internalPort": 5432,
			"database": "app", "engine": "postgresql",
		},
		Tags:   map[string]string{"environment": "development"},
		Status: domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"},
	}
	if err := e.st.CreateResource(ctx, res); err != nil {
		t.Fatal(err)
	}
	return res
}

func newDBStudioStudioFixture(t *testing.T, e *testEnv) (string, string) {
	t.Helper()
	ctx := context.Background()
	pu, _ := domain.NewUID()
	proj := domain.Project{UID: pu, TenantUID: e.ten.UID, Name: "homelab"}
	if err := e.st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	gu, _ := domain.NewUID()
	grp := domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"}
	if err := e.st.CreateResourceGroup(ctx, grp); err != nil {
		t.Fatal(err)
	}
	ru, _ := domain.NewUID()
	secretRef := "secret://" + ru + "/oidcClientSecret"
	res := domain.Resource{
		UID: ru, ID: domain.CanonicalResourceID(e.ten.Name, proj.Name, grp.Name, "dbstudio", "studio", "dbstudio"),
		Name: "dbstudio", Provider: "dbstudio", Type: "studio", APIVersion: "v1",
		Tenant: e.ten.Name, TenantUID: e.ten.UID, Project: proj.Name, ProjectUID: pu,
		ResourceGroup: grp.Name, GroupUID: gu, Location: "local", Plan: "small",
		Spec:       json.RawMessage(`{"governanceDatabase":"homelab"}`),
		SecretRefs: map[string]string{"oidcClientSecret": secretRef},
	}
	if err := e.st.CreateResource(ctx, res); err != nil {
		t.Fatal(err)
	}
	if _, err := e.sec.Put(ctx, e.ten.UID, ru, secretRef, []byte("old-oidc-secret")); err != nil {
		t.Fatal(err)
	}
	return ru, secretRef
}

func TestDBStudioClientSecretRotationUpdatesHashAndSecretRef(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	ru, secretRef := newDBStudioStudioFixture(t, e)
	var reconciled []domain.Resource
	e.srv.dbstudioReconcileHook = func(_ context.Context, _ domain.Tenant, resources []domain.Resource) {
		reconciled = resources
	}

	st, rotated, _ := e.do("POST", "/api/v1/tenants/acme/dbstudio/client-secret", e.ownerToken, nil, nil)
	if st != 200 || dbstudioString(rotated, "clientSecret") == "" || rotated["clientId"] != "minicloud-dbstudio" {
		t.Fatalf("client secret rotation status=%d body=%v", st, rotated)
	}
	clientSecret := dbstudioString(rotated, "clientSecret")
	got, err := e.sec.Reveal(ctx, e.ten.UID, secretRef)
	if err != nil || string(got) != clientSecret {
		t.Fatalf("secretRef not rotated: got=%q err=%v want=%q", got, err, clientSecret)
	}
	client, err := e.st.GetOAuthClient(ctx, e.ten.UID, "minicloud-dbstudio")
	if err != nil {
		t.Fatal(err)
	}
	if !auth.VerifySecret(client.SecretHash, clientSecret) {
		t.Fatalf("oauth client hash does not match rotated secret")
	}
	if len(reconciled) != 1 || reconciled[0].UID != ru {
		t.Fatalf("reconcile/apply not triggered for studio resource: %+v", reconciled)
	}
}

func TestDBStudioClientSecretRotationRollsBackOnHashFailure(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, secretRef := newDBStudioStudioFixture(t, e)
	reconciled := 0
	e.srv.dbstudioReconcileHook = func(_ context.Context, _ domain.Tenant, resources []domain.Resource) {
		reconciled += len(resources)
	}
	e.srv.dbstudioOAuthSecretUpdateHook = func(context.Context, string, string, string) error {
		return errors.New("injected hash update failure")
	}

	st, _, _ := e.do("POST", "/api/v1/tenants/acme/dbstudio/client-secret", e.ownerToken, nil, nil)
	if st != 500 {
		t.Fatalf("rotation with hash failure status=%d, want 500", st)
	}
	got, err := e.sec.Reveal(ctx, e.ten.UID, secretRef)
	if err != nil || string(got) != "old-oidc-secret" {
		t.Fatalf("secretRef not rolled back: got=%q err=%v want=old-oidc-secret", got, err)
	}
	if reconciled != 0 {
		t.Fatalf("reconcile/apply must not run after hash failure, got %d calls", reconciled)
	}
}

func TestDBStudioConfigSecretAndPermissions(t *testing.T) {
	e := newEnv(t)
	_ = setupDBStudioFixture(t, e)

	st, cfg, _ := e.do("GET", "/api/v1/tenants/acme/dbstudio/config", e.ownerToken, nil, nil)
	if st != 200 || dbstudioMap(cfg["config"])["governanceSchema"] != "bridge" {
		t.Fatalf("default config status=%d body=%v", st, cfg)
	}
	// Reject unknown secret-bearing fields.
	st, _, _ = e.do("PUT", "/api/v1/tenants/acme/dbstudio/config", e.ownerToken, map[string]any{
		"enabled": true, "studioUrl": "https://db.acme.home.lab", "clientSecret": "must-not-be-accepted",
	}, nil)
	if st != 422 {
		t.Fatalf("secret field should be refused, status=%d", st)
	}
	st, saved, _ := e.do("PUT", "/api/v1/tenants/acme/dbstudio/config", e.ownerToken, map[string]any{
		"enabled": true, "studioUrl": "https://db.acme.home.lab", "governanceSchema": "bridge",
		"instanceId": "studio-acme", "sealerKid": "0123456789abcdef",
		"sealerPublicKey": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	}, nil)
	if st != 200 || dbstudioMap(saved["config"])["enabled"] != true {
		t.Fatalf("save config status=%d body=%v", st, saved)
	}
	st, rotated, _ := e.do("POST", "/api/v1/tenants/acme/dbstudio/client-secret", e.ownerToken, nil, nil)
	if st != 200 || dbstudioString(rotated, "clientSecret") == "" || rotated["clientId"] != "minicloud-dbstudio" {
		t.Fatalf("client secret status=%d body=%v", st, rotated)
	}
	if strings.Contains(mustJSON(saved), "clientSecret") {
		t.Fatal("config GET leaked a secret")
	}
	if st, _, _ := e.do("PUT", "/api/v1/tenants/acme/dbstudio/config", e.readerToken, map[string]any{"enabled": false}, nil); st != 403 {
		t.Fatalf("reader config PUT status=%d", st)
	}
}

func TestDBStudioConnectionsStatusActivityAndResync(t *testing.T) {
	e := newEnv(t)
	res := setupDBStudioFixture(t, e)
	_ = res
	st, saved, _ := e.do("PUT", "/api/v1/tenants/acme/dbstudio/config", e.ownerToken, map[string]any{
		"enabled": true, "studioUrl": "https://db.acme.home.lab",
		"sealerKid": "0123456789abcdef", "sealerPublicKey": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	}, nil)
	if st != 200 {
		t.Fatalf("config=%d %v", st, saved)
	}
	st, conns, _ := e.do("GET", "/api/v1/tenants/acme/dbstudio/connections", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("connections=%d %v", st, conns)
	}
	items, _ := conns["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("expected one connection, got %v", conns)
	}
	conn := dbstudioMap(items[0])
	if conn["engine"] != "postgres" || conn["database"] != "app" || conn["readOnly"] != true {
		t.Fatalf("connection=%v", conn)
	}
	raw := mustJSON(conns)
	for _, forbidden := range []string{"password", "read_secret", "readSecret", "envelope", "lsb1."} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("connections leaked %q: %s", forbidden, raw)
		}
	}
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/dbstudio/connections", e.readerToken, nil, nil); st != 403 {
		t.Fatalf("reader connections status=%d", st)
	}
	st, status, _ := e.do("GET", "/api/v1/tenants/acme/dbstudio/status", e.ownerToken, nil, nil)
	if st != 200 || dbstudioMap(status["status"])["state"] == "" {
		t.Fatalf("status=%d %v", st, status)
	}
	st, activity, _ := e.do("GET", "/api/v1/tenants/acme/dbstudio/activity", e.ownerToken, nil, nil)
	if st != 200 || activity["governance"] != "not_configured" {
		t.Fatalf("activity=%d %v", st, activity)
	}
	st, resync, _ := e.do("POST", "/api/v1/tenants/acme/dbstudio/resync", e.ownerToken, nil, nil)
	if st != 200 || resync["status"] != "not_configured" {
		t.Fatalf("resync=%d %v", st, resync)
	}
	st, platform, _ := e.do("GET", "/api/v1/platform/services", e.readerToken, nil, nil)
	if st != 200 || !strings.Contains(mustJSON(platform), `"dbstudio"`) {
		t.Fatalf("platform services=%d %v", st, platform)
	}
}
