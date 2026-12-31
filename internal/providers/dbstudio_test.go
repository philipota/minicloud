package providers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
)

type fakeDBStudioAdmin struct {
	statements []string
	closed     bool
}

func (f *fakeDBStudioAdmin) Exec(_ context.Context, sql string, _ ...any) error {
	f.statements = append(f.statements, sql)
	return nil
}
func (f *fakeDBStudioAdmin) Close(context.Context) error { f.closed = true; return nil }

func TestDBStudioProviderDeploysStudioWithGovernancePostgres(t *testing.T) {
	cat, rsvc, sec, rt, st := setup(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]
	if _, err := sec.Put(ctx, ten.UID, "gov", "secret://gov/password", []byte("gov-admin-password")); err != nil {
		t.Fatal(err)
	}
	gov := domain.Resource{
		UID: "gov-db-uid", ID: "acme/prod/data/sql/postgresql/dbstudio_db", Name: "dbstudio_db",
		Provider: "sql", Type: "postgresql", Tenant: ten.Name, TenantUID: ten.UID,
		Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small", Spec: json.RawMessage(`{}`),
		Outputs: map[string]any{
			"host": "127.0.0.1", "port": 15432, "internalHost": "dbstudio_db.prod.acme.home.lab",
			"internalPort": 15432, "database": "dbstudio_db", "username": "app",
		},
		SecretRefs: map[string]string{"password": "secret://gov/password"},
		Status:     domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"},
	}
	if err := st.CreateResource(ctx, gov); err != nil {
		t.Fatal(err)
	}
	rtType, err := cat.Get("dbstudio", "studio")
	if err != nil {
		t.Fatal(err)
	}
	studio := domain.Resource{
		UID: "studio-uid", ID: "acme/prod/apps/dbstudio/studio/dbstudio", Name: "dbstudio",
		Provider: "dbstudio", Type: "studio", Tenant: ten.Name, TenantUID: ten.UID,
		Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: rtType.Plans[0].Name,
		Spec: json.RawMessage(`{"governanceDatabase":"dbstudio_db","studioUrl":"https://db.acme.home.lab","oidcIssuer":"https://cloud.acme.home.lab/identity/acme/v1","exposure":"public","host":"db.acme.home.lab"}`),
	}
	prov, ok := rsvc.Provider("dbstudio", "studio")
	if !ok {
		t.Fatal("dbstudio/studio provider missing")
	}
	dp, ok := prov.(*dbstudioProvider)
	if !ok {
		t.Fatalf("provider type %T", prov)
	}
	admin := &fakeDBStudioAdmin{}
	dp.connect = func(_ context.Context, dsn string) (dbStudioSQLAdmin, error) {
		if !strings.Contains(dsn, "dbstudio_db") || !strings.Contains(dsn, "127.0.0.1:15432") {
			t.Fatalf("unexpected governance DSN %q", dsn)
		}
		return admin, nil
	}
	status, outputs, refs, err := prov.Apply(ctx, domain.Operation{UID: "op-studio"}, studio)
	if err != nil {
		t.Fatalf("apply studio: %v", err)
	}
	if status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("status=%+v", status)
	}
	if !admin.closed || len(admin.statements) < 6 {
		t.Fatalf("governance admin statements=%d closed=%v", len(admin.statements), admin.closed)
	}
	joined := strings.Join(admin.statements, "\n")
	for _, want := range []string{"libredb_platform", "libredb_studio", "libredb_storage", "libredb_storage_t_" + strings.ReplaceAll(ten.UID, "-", "_"), "CREATE SCHEMA", "GRANT USAGE, CREATE ON SCHEMA"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("governance SQL missing %q", want)
		}
	}
	if !strings.Contains(joined, `CREATE TABLE IF NOT EXISTS "bridge".connection`) {
		t.Fatalf("governance migration SQL not applied")
	}
	if outputs["studioUrl"] != "https://db.acme.home.lab" || outputs["governanceDatabase"] != "dbstudio_db" || outputs["governanceDatabaseUid"] != gov.UID || !strings.HasPrefix(fmt.Sprint(outputs["internalUrl"]), "https://") {
		t.Fatalf("outputs=%v", outputs)
	}
	kid, _ := outputs["sealerKid"].(string)
	pubB64, _ := outputs["sealerPublicKey"].(string)
	if len(kid) != 16 || pubB64 == "" {
		t.Fatalf("sealer outputs kid=%q pub=%q", kid, pubB64)
	}
	if _, err := base64.RawURLEncoding.DecodeString(pubB64); err != nil {
		t.Fatalf("sealer public key invalid: %v", err)
	}
	for _, key := range []string{"governanceDsn", "governancePassword", "studioPassword", "storagePassword", "oidcClientSecret", "sealerPrivateKey", "jwtSecret", "storageEncryptionKey", "keyring"} {
		if refs[key] == "" {
			t.Fatalf("missing secret ref %q: %v", key, refs)
		}
	}
	dsnRaw, err := sec.Reveal(ctx, ten.UID, refs["governanceDsn"])
	if err != nil || !strings.Contains(string(dsnRaw), "libredb_platform") || !strings.Contains(string(dsnRaw), "127.0.0.1:15432") {
		t.Fatalf("governance host DSN=%q err=%v", dsnRaw, err)
	}
	if len(rt.specs) == 0 {
		t.Fatal("studio container not applied through runtime")
	}
	spec := rt.specs[len(rt.specs)-1]
	if spec.Image != "ghcr.io/libredb/libredb-studio:2.5.0@sha256:50ced4daf2d0f424b4a528a7f9033778fe28129ac4ff79dfe92a1f587fbd2984" || spec.Ports[0].ContainerPort != 3000 || spec.HostNetwork || !spec.HostLoopback {
		t.Fatalf("studio runtime spec=%+v", spec)
	}
	if !strings.Contains(spec.SecretEnv["GOVERNANCE_POSTGRES_URL"], "169.254.1.2:15432") {
		t.Fatalf("rootless governance URL=%q", spec.SecretEnv["GOVERNANCE_POSTGRES_URL"])
	}
	if len(spec.TCPTLSBridges) == 0 {
		t.Fatalf("expected SQL bridges in studio spec: %+v", spec)
	}
	bridge := spec.TCPTLSBridges[0]
	if bridge.ListenPort != 15432 || bridge.TargetHost != "169.254.1.2" || bridge.TargetPort != 15432 || bridge.ServerName != "dbstudio_db.prod.acme.home.lab" || len(bridge.ALPN) != 1 || bridge.ALPN[0] != "postgresql" {
		t.Fatalf("unexpected SQL bridge: %+v", bridge)
	}
	if spec.Env["NEXT_PUBLIC_AUTH_PROVIDER"] != "oidc" || spec.Env["OIDC_CLIENT_ID"] != "minicloud-dbstudio" ||
		spec.Env["GOVERNANCE_POSTGRES_SCHEMA"] != "bridge" || spec.Env["STORAGE_POSTGRES_SCHEMA"] != "libredb_storage_t_"+strings.ReplaceAll(ten.UID, "-", "_") ||
		spec.Env["ALLOW_CUSTOM_CONNECTIONS"] != "false" || spec.Env["LIBREDB_AGENT_ENABLED"] != "false" {
		t.Fatalf("studio env=%v", spec.Env)
	}
	for _, key := range []string{"OIDC_CLIENT_SECRET", "GOVERNANCE_POSTGRES_URL", "STORAGE_POSTGRES_URL", "JWT_SECRET", "STORAGE_ENCRYPTION_KEY"} {
		if spec.SecretEnv[key] == "" {
			t.Fatalf("missing secret env %q", key)
		}
	}
	foundKeyring := false
	for _, b := range spec.SecretBindings {
		if b.Path == "libredb_keyring.json" && b.Name == "keyring" && b.Mode == 0o400 && b.ReloadMode == "container-restart" && strings.HasPrefix(b.Ref, "secret://") {
			foundKeyring = true
		}
	}
	if !foundKeyring {
		t.Fatalf("keyring binding missing: %+v", spec.SecretBindings)
	}
	if spec.Env["GOVERNANCE_PRIVATE_KEYS_FILE"] != "/run/minicloud/secrets/libredb_keyring.json" {
		t.Fatalf("keyring file path=%q", spec.Env["GOVERNANCE_PRIVATE_KEYS_FILE"])
	}
	keyringRaw, err := sec.Reveal(ctx, ten.UID, refs["keyring"])
	if err != nil || !strings.Contains(string(keyringRaw), `"version":1`) {
		t.Fatalf("keyring secret=%q err=%v", keyringRaw, err)
	}
	cfgRaw, err := st.GetSetting(ctx, "dbstudio:"+ten.UID)
	if err != nil {
		t.Fatal(err)
	}
	var cfg dbStudioTenantConfig
	if err := json.Unmarshal(cfgRaw.Value, &cfg); err != nil {
		t.Fatal(err)
	}
	if !cfg.Enabled || cfg.StudioURL != "https://db.acme.home.lab" || cfg.SealerKID != kid || cfg.SealerPublicKey != pubB64 {
		t.Fatalf("tenant config=%+v", cfg)
	}
	client, err := st.GetOAuthClient(ctx, ten.UID, "minicloud-dbstudio")
	if err != nil || len(client.RedirectURIs) != 1 || client.RedirectURIs[0] != "https://db.acme.home.lab/api/auth/oidc/callback" || client.SecretHash == "" {
		t.Fatalf("OIDC client=%+v err=%v", client, err)
	}

	// Re-apply preserves generated secrets and sealer key.
	studio.Outputs, studio.SecretRefs = outputs, refs
	if _, outputs2, _, err := prov.Apply(ctx, domain.Operation{UID: "op-studio-2"}, studio); err != nil {
		t.Fatalf("re-apply: %v", err)
	} else if outputs2["sealerKid"] != kid {
		t.Fatalf("sealer rotated on re-apply: %v vs %s", outputs2["sealerKid"], kid)
	}
}

func TestDBStudioProviderRequiresGovernanceDatabase(t *testing.T) {
	_, rsvc, _, _, st := setup(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]
	studio := domain.Resource{
		UID: "studio-missing-gov", ID: "acme/prod/apps/dbstudio/studio/x", Name: "studio", Provider: "dbstudio", Type: "studio",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small", Spec: json.RawMessage(`{"governanceDatabase":"missing"}`),
	}
	prov, ok := rsvc.Provider("dbstudio", "studio")
	if !ok {
		t.Fatal("provider missing")
	}
	if dp, ok := prov.(*dbstudioProvider); ok {
		dp.connect = func(context.Context, string) (dbStudioSQLAdmin, error) {
			t.Fatal("must not connect when governance database is missing")
			return nil, nil
		}
	}
	if _, _, _, err := prov.Apply(ctx, domain.Operation{UID: "op-missing"}, studio); err == nil || !strings.Contains(err.Error(), "introuvable") {
		t.Fatalf("missing governance error=%v", err)
	}
}
