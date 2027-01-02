package providers

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/keyvault"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/resources"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

type fakeRuntime struct {
	specs    []cloudruntime.ServiceSpec
	backups  []string
	deleted  []string
	restored []string
	port     int
}

func (f *fakeRuntime) Ensure(ctx context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	f.specs = append(f.specs, spec)
	ports := map[string]int{}
	for i, p := range spec.Ports {
		if f.port > 0 {
			ports[p.Name] = f.port
		} else {
			ports[p.Name] = 16000 + i
		}
	}
	return cloudruntime.ObservedState{Running: true, HostPorts: ports}, nil
}
func (f *fakeRuntime) Observe(ctx context.Context, uid string) (cloudruntime.ObservedState, error) {
	return cloudruntime.ObservedState{Running: true}, nil
}
func (f *fakeRuntime) Delete(ctx context.Context, uid string) error                  { return nil }
func (f *fakeRuntime) Logs(ctx context.Context, uid string, n int) ([]string, error) { return nil, nil }
func (f *fakeRuntime) Backup(ctx context.Context, uid string) (string, error) {
	return "/backups/" + uid + ".tar.gz", nil
}
func (f *fakeRuntime) Restore(ctx context.Context, uid string) error { return nil }
func (f *fakeRuntime) DeleteBackup(ctx context.Context, uid, path string) error {
	f.deleted = append(f.deleted, path)
	return nil
}
func (f *fakeRuntime) RestoreBackup(ctx context.Context, uid, path string) error {
	f.restored = append(f.restored, path)
	return nil
}

type runtimeWithoutExec struct{ *fakeRuntime }

func TestSimpleProviderExecErrorWithoutExecer(t *testing.T) {
	p := &simpleProvider{rt: runtimeWithoutExec{fakeRuntime: &fakeRuntime{}}, typ: catalog.ResourceType{Provider: "dev", Kind: "git"}}
	_, err := p.execInResource(context.Background(), domain.Resource{UID: "u1"}, []string{"forgejo", "admin", "user", "list"}, nil, nil)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "exec") {
		t.Fatalf("exec without Execer err=%v", err)
	}
}

func setup(t *testing.T) (*catalog.Registry, *resources.Service, *secrets.Service, *fakeRuntime, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, _ := secrets.LoadOrCreateKey(filepath.Join(dir, "k.key"))
	sec, _ := secrets.NewService(st, key)
	rt := &fakeRuntime{}
	cat := catalog.NewRegistry()
	rsvc := resources.NewService(st, cat, operations.NewManager(st, audit.NewLogger(st)), audit.NewLogger(st), quota.NewService(st))
	if err := RegisterAll(cat, rsvc, rt, sec, st); err != nil {
		t.Fatal(err)
	}
	tu, _ := domain.NewUID()
	pu, _ := domain.NewUID()
	gu, _ := domain.NewUID()
	_ = st.CreateTenant(ctx, domain.Tenant{UID: tu, Name: "acme"})
	_ = st.CreateProject(ctx, domain.Project{UID: pu, TenantUID: tu, Name: "prod"})
	_ = st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"})
	return cat, rsvc, sec, rt, st
}

func TestProvidersCatalogSpecsSecretsAndPlan(t *testing.T) {
	cat, rsvc, sec, rt, _ := setup(t)
	for _, k := range [][2]string{{"db", "postgresql"}, {"db", "redis"}, {"messaging", "mqtt"}, {"storage", "s3"}} {
		rtType, err := cat.Get(k[0], k[1])
		if err != nil {
			t.Fatalf("catalog %v: %v", k, err)
		}
		if len(rtType.Plans) == 0 || len(rtType.SecretNames) == 0 {
			t.Fatalf("metadata incomplete %+v", rtType)
		}
		uid, _ := domain.NewUID()
		r := domain.Resource{UID: uid, Name: "demo", Provider: rtType.Provider, Type: rtType.Kind, TenantUID: "t1", Plan: rtType.Plans[0].Name, Spec: json.RawMessage(`{"storageGb":10}`)}
		prov, ok := rsvc.Provider(r.Provider, r.Type)
		if !ok {
			t.Fatalf("provider missing %v", k)
		}
		status, outputs, refs, err := prov.Apply(context.Background(), domain.Operation{UID: "op"}, r)
		if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded || len(refs) == 0 || outputs["port"] == nil {
			t.Fatalf("apply %v status=%+v outputs=%v refs=%v err=%v", k, status, outputs, refs, err)
		}
		firstSecret, _ := sec.Reveal(context.Background(), r.TenantUID, refs[rtType.SecretNames[0]])
		// reuse existing refs
		r.SecretRefs = refs
		_, _, refs2, err := prov.Apply(context.Background(), domain.Operation{UID: "op2"}, r)
		if err != nil {
			t.Fatal(err)
		}
		secondSecret, _ := sec.Reveal(context.Background(), r.TenantUID, refs2[rtType.SecretNames[0]])
		if string(firstSecret) != string(secondSecret) {
			t.Fatal("secret regenerated on re-apply")
		}
		des := r
		des.Plan = rtType.Plans[len(rtType.Plans)-1].Name
		dec, _ := prov.PlanUpdate(r, des)
		if !dec.Restart && !dec.Replace && !dec.InPlace {
			t.Fatalf("empty plan decision %+v", dec)
		}
		des.Spec = json.RawMessage(`{"storageGb":99,"version":"99"}`)
		des.Plan = r.Plan
		dec, _ = prov.PlanUpdate(r, des)
		if !dec.Replace {
			t.Fatalf("storage change should require replace: %+v", dec)
		}
		if act, ok := prov.(resources.Actioner); ok && (k[1] == "postgresql" || k[1] == "s3") {
			st, out, _, err := act.Action(context.Background(), domain.Operation{UID: "op3"}, r, "backup")
			if err != nil || st.ProvisioningState != domain.ProvisioningSucceeded || out["lastBackup"] == nil {
				t.Fatalf("backup action %v: %+v %v %v", k, st, out, err)
			}
		}
	}
	// KeyVault is control-plane native: no runtime container, secrets managed by actions.
	kvType, err := cat.Get("security", "keyvault")
	if err != nil || len(kvType.Plans) == 0 {
		t.Fatalf("keyvault catalog=%+v err=%v", kvType, err)
	}
	kvProv, ok := rsvc.Provider("security", "keyvault")
	if !ok {
		t.Fatal("keyvault provider missing")
	}
	kvUID, _ := domain.NewUID()
	vault := domain.Resource{UID: kvUID, Name: "main", Provider: "security", Type: "keyvault", TenantUID: "t1", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`)}
	st, out, refs, err := kvProv.Apply(context.Background(), domain.Operation{UID: "op-kv"}, vault)
	if err != nil || st.ProvisioningState != domain.ProvisioningSucceeded || out["vaultUri"] == nil {
		t.Fatalf("keyvault apply=%+v %v err=%v", st, out, err)
	}
	pa, ok := kvProv.(resources.ParamActioner)
	if !ok {
		t.Fatal("keyvault not param actioner")
	}
	vault.Outputs = out
	vault.SecretRefs = refs
	st, out2, refs2, err := pa.ActionWithParams(context.Background(), domain.Operation{UID: "op-kv2"}, vault, "put-secret", map[string]any{"name": "db-password", "value": "vault-secret"})
	if err != nil || st.ProvisioningState != domain.ProvisioningSucceeded || refs2["db-password"] == "" {
		t.Fatalf("put-secret=%+v refs=%v err=%v", st, refs2, err)
	}
	plain, err := sec.Reveal(context.Background(), "t1", refs2["db-password"])
	if err != nil || string(plain) != "vault-secret" {
		t.Fatalf("reveal=%q err=%v", plain, err)
	}
	vault.SecretRefs = refs2
	vault.Outputs = out2
	_, _, refs3, err := pa.ActionWithParams(context.Background(), domain.Operation{UID: "op-kv3"}, vault, "rotate-secret", map[string]any{"name": "db-password", "value": "new-vault-secret"})
	if err != nil || refs3["db-password"] != refs2["db-password"] {
		t.Fatalf("rotate refs=%v err=%v", refs3, err)
	}
	plain, _ = sec.Reveal(context.Background(), "t1", refs3["db-password"])
	if string(plain) != "new-vault-secret" {
		t.Fatalf("after rotate=%q", plain)
	}
	if len(rt.specs) == 0 {
		t.Fatal("runtime not used")
	}
}

func TestServiceVerticalsCatalogAndDNS(t *testing.T) {
	cat, rsvc, _, rt, _ := setup(t)
	verticals := [][2]string{{"sql", "postgresql"}, {"sql", "mariadb"}, {"storage", "s3"}, {"storage", "object"}, {"storage", "drive"}, {"cache", "valkey"}, {"cache", "memcached"}, {"compute", "container-app"}, {"network", "dns-zone"}, {"security", "keyvault"}, {"dev", "git"}, {"notify", "notify"}, {"web", "static"}, {"network", "vpn"}, {"messaging", "broker"}, {"db", "redis"}}
	for _, k := range verticals {
		rtType, err := cat.Get(k[0], k[1])
		if err != nil {
			t.Fatalf("missing %v: %v", k, err)
		}
		prov, ok := rsvc.Provider(k[0], k[1])
		if !ok {
			t.Fatalf("provider missing %v", k)
		}
		if k[1] == "dns-zone" || k[1] == "keyvault" || (k[0] == "notify" && k[1] == "notify") {
			continue
		}
		uid, _ := domain.NewUID()
		spec := json.RawMessage(`{"storageGb":10}`)
		if k[1] == "container-app" {
			spec = json.RawMessage(`{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","port":8080}`)
		}
		r := domain.Resource{UID: uid, Name: "svc", Provider: k[0], Type: k[1], TenantUID: "t1", Plan: rtType.Plans[0].Name, Spec: spec}
		st, out, refs, err := prov.Apply(context.Background(), domain.Operation{UID: "op"}, r)
		if err != nil || st.ProvisioningState != domain.ProvisioningSucceeded || out["port"] == nil {
			t.Fatalf("apply %v status=%+v out=%v refs=%v err=%v", k, st, out, refs, err)
		}
	}
	// DNS zone: put/delete records.
	uid, _ := domain.NewUID()
	zone := domain.Resource{UID: uid, Name: "example", Provider: "network", Type: "dns-zone", TenantUID: "t1", Plan: "standard", Spec: json.RawMessage(`{"domain":"example.com"}`)}
	prov, _ := rsvc.Provider("network", "dns-zone")
	st, out, _, err := prov.Apply(context.Background(), domain.Operation{UID: "op"}, zone)
	if err != nil || st.ProvisioningState != domain.ProvisioningSucceeded || out["zone"] != "example.com" {
		t.Fatalf("dns apply=%+v %v err=%v", st, out, err)
	}
	pa := prov.(resources.ParamActioner)
	zone.Outputs = out
	st, out, _, err = pa.ActionWithParams(context.Background(), domain.Operation{UID: "op2"}, zone, "put-record", map[string]any{"name": "www", "type": "A", "value": "192.0.2.10", "ttl": float64(60)})
	if err != nil || st.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("put-record=%+v err=%v", st, err)
	}
	recs := out["records"].(map[string]any)
	if len(recs) != 1 || recs["www/A"] == nil {
		t.Fatalf("records=%v", recs)
	}
	zone.Outputs = out
	_, out, _, err = pa.ActionWithParams(context.Background(), domain.Operation{UID: "op3"}, zone, "delete-record", map[string]any{"name": "www", "type": "A"})
	if err != nil || len(out["records"].(map[string]any)) != 0 {
		t.Fatalf("delete-record err=%v out=%v", err, out)
	}
	if len(rt.specs) < 5 {
		t.Fatalf("runtime specs=%d", len(rt.specs))
	}
}

func TestContainerAppSecretsEnvAndFileMounts(t *testing.T) {
	cat, rsvc, sec, rt, st := setup(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]
	vaultUID, _ := domain.NewUID()
	vault := domain.Resource{UID: vaultUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "security", "keyvault", "secrets"), Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1", Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID, Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`), SecretRefs: map[string]string{"db-password": "secret://vault/db-password", "cert": "secret://vault/cert"}}
	if _, err := sec.Put(ctx, ten.UID, vaultUID, "secret://vault/db-password", []byte("db-secret-value")); err != nil {
		t.Fatal(err)
	}
	if _, err := sec.Put(ctx, ten.UID, vaultUID, "secret://vault/cert", []byte("CERT-PEM-VALUE")); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	appUID, _ := domain.NewUID()
	spec := map[string]any{
		"image": "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea", "port": 8080, "command": []string{"/bin/sh"}, "args": []string{"-c", "nginx -g 'daemon off;'"},
		"env": map[string]string{"APP_ENV": "prod"}, "workingDir": "/app", "user": "1000:1000", "vault": "secrets",
		"secrets": []map[string]any{{"name": "db-password", "env": "DB_PASSWORD"}, {"name": "cert", "path": "/etc/app/cert.pem", "mode": 384}},
		"probes":  map[string]any{"path": "/healthz"},
	}
	raw, _ := json.Marshal(spec)
	app := domain.Resource{UID: appUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "compute", "container-app", "web"), Name: "web", Provider: "compute", Type: "container-app", APIVersion: "v1", Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID, Location: "local", Plan: "small", Spec: raw}
	prov, ok := rsvc.Provider("compute", "container-app")
	if !ok {
		t.Fatal("container-app provider missing")
	}
	status, outputs, _, err := prov.Apply(ctx, domain.Operation{UID: "op"}, app)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("apply=%+v %v err=%v", status, outputs, err)
	}
	if outputs["port"] == nil || outputs["engine"] != "container-app" {
		t.Fatalf("outputs=%v", outputs)
	}
	if outputs["internalHost"] == nil || outputs["internalHost"] == "" || outputs["internalUrl"] == nil || !strings.HasPrefix(outputs["internalUrl"].(string), "https://") {
		t.Fatalf("container-app internal endpoint missing: outputs=%v", outputs)
	}
	last := rt.specs[len(rt.specs)-1]
	if last.Image != "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea" || last.WorkingDir != "/app" || last.User != "1000:1000" {
		t.Fatalf("spec=%+v", last)
	}
	if last.Tenant != ten.Name || last.ServiceType != "paas" || last.Service != "container-app" || last.Instance != "web" {
		t.Fatalf("deployment metadata=%q/%q/%q/%q", last.Tenant, last.ServiceType, last.Service, last.Instance)
	}
	if last.Env["APP_ENV"] != "prod" || last.SecretEnv["DB_PASSWORD"] != "db-secret-value" {
		t.Fatalf("env=%v secrets=%v", last.Env, last.SecretEnv)
	}
	// The path secret is projected as a SecretBinding, never copied as a file
	// mount or resolved into the spec.
	if len(last.Files) != 0 {
		t.Fatalf("path secret must not become a file mount: files=%+v", last.Files)
	}
	if len(last.SecretBindings) != 1 {
		t.Fatalf("bindings=%+v want exactly 1", last.SecretBindings)
	}
	b := last.SecretBindings[0]
	if b.Name != "cert" || b.Ref != "secret://vault/cert" || b.Path != "etc/app/cert.pem" || b.Mode != 384 {
		t.Fatalf("binding=%+v", b)
	}
	if rawOut, _ := json.Marshal(last); strings.Contains(string(rawOut), "CERT-PEM-VALUE") {
		t.Fatalf("path secret value leaked into runtime spec: %s", rawOut)
	}
	if rawOut, _ := json.Marshal(outputs); strings.Contains(string(rawOut), "db-secret-value") || strings.Contains(string(rawOut), "CERT-PEM-VALUE") {
		t.Fatalf("secret leaked in outputs: %s", rawOut)
	}
	// A secret referencing an unknown KeyVault secret must fail cleanly.
	badSpec := map[string]any{"image": "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea", "vault": "secrets", "secrets": []map[string]any{{"name": "missing", "env": "X"}}}
	badRaw, _ := json.Marshal(badSpec)
	app.Spec = badRaw
	if _, _, _, err := prov.Apply(ctx, domain.Operation{UID: "op2"}, app); err == nil {
		t.Fatal("missing secret accepted")
	}
	_ = cat
}

func TestKeyVaultUpdatePropagatesToContainerApp(t *testing.T) {
	cat, rsvc, sec, rt, st := setup(t)
	_ = cat
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]
	// Vault resource + initial secret.
	vaultUID, _ := domain.NewUID()
	if _, err := sec.Put(ctx, ten.UID, vaultUID, "secret://"+vaultUID+"/db-password", []byte("old-secret")); err != nil {
		t.Fatal(err)
	}
	vault := domain.Resource{UID: vaultUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "security", "keyvault", "secrets"), Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1", Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID, Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`), SecretRefs: map[string]string{"db-password": "secret://" + vaultUID + "/db-password"}}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	// Container app referencing the vault secret.
	appUID, _ := domain.NewUID()
	appSpec, _ := json.Marshal(map[string]any{"image": "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea", "vault": "secrets", "secrets": []map[string]any{{"name": "db-password", "env": "DB_PASSWORD"}}})
	app := domain.Resource{UID: appUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "compute", "container-app", "web"), Name: "web", Provider: "compute", Type: "container-app", APIVersion: "v1", Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID, Location: "local", Plan: "small", Spec: appSpec}
	if err := st.CreateResource(ctx, app); err != nil {
		t.Fatal(err)
	}
	// Update vault secret via action; dependent container app must be re-applied with new value.
	op, err := rsvc.ActionWithParams(ctx, "owner", vault, "put-secret", map[string]any{"name": "db-password", "value": "new-secret"}, "kv-update-1")
	if err != nil || op.Status != domain.OpSucceeded {
		t.Fatalf("vault action=%+v err=%v", op, err)
	}
	last := rt.specs[len(rt.specs)-1]
	if last.SecretEnv["DB_PASSWORD"] != "new-secret" {
		t.Fatalf("container app not reconciled with new secret: %+v specs=%d", last.SecretEnv, len(rt.specs))
	}
}

func TestImageOverrideVersionValidation(t *testing.T) {
	cat, rsvc, _, rt, _ := setup(t)
	rtType, err := cat.Get("sql", "postgresql")
	if err != nil {
		t.Fatal(err)
	}
	prov, _ := rsvc.Provider("sql", "postgresql")
	uid, _ := domain.NewUID()
	r := domain.Resource{
		UID: uid, Name: "db", Provider: "sql", Type: "postgresql", TenantUID: "t1", Plan: "small",
		Spec: json.RawMessage(`{"image":"registry.example/postgres:16@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","version":"16","storageGb":10}`),
	}
	if _, _, _, err := prov.Apply(context.Background(), domain.Operation{UID: "op-img"}, r); err != nil {
		t.Fatalf("apply override image: %v", err)
	}
	if got := rt.specs[len(rt.specs)-1].Image; got != "registry.example/postgres:16@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("override image=%q", got)
	}
	r.Spec = json.RawMessage(`{"version":"17","storageGb":10}`)
	if _, _, _, err := prov.Apply(context.Background(), domain.Operation{UID: "op-default"}, r); err != nil {
		t.Fatalf("apply default image: %v", err)
	}
	if got := rt.specs[len(rt.specs)-1].Image; got != "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57" {
		t.Fatalf("default image=%q", got)
	}
	r.Spec = json.RawMessage(`{"version":"","storageGb":10}`)
	if _, _, _, err := prov.Apply(context.Background(), domain.Operation{UID: "op-bad"}, r); err == nil {
		t.Fatal("empty version accepted")
	}
	dec, err := prov.PlanUpdate(r, domain.Resource{Plan: "small", Spec: json.RawMessage(`{"version":"18","storageGb":10}`)})
	if err != nil || !dec.Replace {
		t.Fatalf("version change decision=%+v err=%v", dec, err)
	}
	_ = rtType
}

func TestSimpleServiceSecretInjection(t *testing.T) {
	_, rsvc, sec, rt, st := setup(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]
	vaultUID, _ := domain.NewUID()
	if _, err := sec.Put(ctx, ten.UID, vaultUID, "secret://"+vaultUID+"/db-password", []byte("top-secret")); err != nil {
		t.Fatal(err)
	}
	if _, err := sec.Put(ctx, ten.UID, vaultUID, "secret://"+vaultUID+"/cert", []byte("CERT-DATA")); err != nil {
		t.Fatal(err)
	}
	vault := domain.Resource{
		UID: vaultUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "security", "keyvault", "secrets"),
		Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`),
		SecretRefs: map[string]string{"db-password": "secret://" + vaultUID + "/db-password", "cert": "secret://" + vaultUID + "/cert"},
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	prov, _ := rsvc.Provider("sql", "postgresql")
	uid, _ := domain.NewUID()
	r := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "sql", "postgresql", "orders"),
		Name: "orders", Provider: "sql", Type: "postgresql", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small",
		Spec: json.RawMessage(`{"storageGb":10,"vault":"secrets","secrets":[{"name":"db-password","env":"DB_PASSWORD"},{"name":"cert","path":"/etc/db/cert.pem","mode":384}]}`),
	}
	status, out, _, err := prov.Apply(ctx, domain.Operation{UID: "op-secret"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("apply status=%+v err=%v", status, err)
	}
	last := rt.specs[len(rt.specs)-1]
	if last.SecretEnv["DB_PASSWORD"] != "top-secret" {
		t.Fatalf("secret env=%v", last.SecretEnv)
	}
	foundFile := false
	for _, b := range last.SecretBindings {
		if b.Name == "cert" && b.Path == "etc/db/cert.pem" && b.Mode == 384 && strings.HasPrefix(b.Ref, "secret://") {
			foundFile = true
		}
	}
	if !foundFile {
		t.Fatalf("secret file binding missing: %+v", last.SecretBindings)
	}
	if len(last.Files) != 0 {
		t.Fatalf("path secret must not become a file mount: %+v", last.Files)
	}
	rawOut, _ := json.Marshal(out)
	if strings.Contains(string(rawOut), "top-secret") || strings.Contains(string(rawOut), "CERT-DATA") {
		t.Fatalf("secret leaked in outputs: %s", rawOut)
	}
	r.Spec = json.RawMessage(`{"storageGb":10,"vault":"secrets","secrets":[{"name":"missing","env":"MISSING_SECRET"}]}`)
	if _, _, _, err := prov.Apply(ctx, domain.Operation{UID: "op-missing"}, r); err == nil || !strings.Contains(strings.ToLower(err.Error()), "missing") {
		t.Fatalf("missing secret error=%v", err)
	}
}

func TestVaultDependentSimpleServiceReconciles(t *testing.T) {
	_, rsvc, sec, rt, st := setup(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]
	vaultUID, _ := domain.NewUID()
	if _, err := sec.Put(ctx, ten.UID, vaultUID, "secret://"+vaultUID+"/db-password", []byte("old-secret")); err != nil {
		t.Fatal(err)
	}
	vault := domain.Resource{
		UID: vaultUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "security", "keyvault", "secrets"),
		Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`),
		SecretRefs: map[string]string{"db-password": "secret://" + vaultUID + "/db-password"},
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	svcUID, _ := domain.NewUID()
	svc := domain.Resource{
		UID: svcUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "sql", "postgresql", "orders"),
		Name: "orders", Provider: "sql", Type: "postgresql", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small",
		Spec: json.RawMessage(`{"storageGb":10,"vault":"secrets","secrets":[{"name":"db-password","env":"DB_PASSWORD"}]}`),
	}
	if err := st.CreateResource(ctx, svc); err != nil {
		t.Fatal(err)
	}
	op, err := rsvc.ActionWithParams(ctx, "owner", vault, "put-secret", map[string]any{"name": "db-password", "value": "new-secret"}, "kv-simple-1")
	if err != nil || op.Status != domain.OpSucceeded {
		t.Fatalf("vault action=%+v err=%v", op, err)
	}
	last := rt.specs[len(rt.specs)-1]
	if last.SecretEnv["DB_PASSWORD"] != "new-secret" {
		t.Fatalf("dependent simple service not reconciled: %+v", last.SecretEnv)
	}
}

func TestBackupArtifactProviderActions(t *testing.T) {
	cat, rsvc, _, rt, _ := setup(t)
	_ = cat
	ctx := context.Background()
	rtType, err := cat.Get("db", "postgresql")
	if err != nil {
		t.Fatal(err)
	}
	prov, _ := rsvc.Provider("db", "postgresql")
	uid, _ := domain.NewUID()
	r := domain.Resource{UID: uid, Name: "orders", Provider: "db", Type: "postgresql", TenantUID: "t1", Plan: rtType.Plans[0].Name, Spec: json.RawMessage(`{"storageGb":10}`)}
	pa := prov.(resources.ParamActioner)
	_, out, _, err := pa.ActionWithParams(ctx, domain.Operation{UID: "op1"}, r, "backup", nil)
	if err != nil || out["lastBackup"] != "/backups/"+uid+".tar.gz" {
		t.Fatalf("backup out=%v err=%v", out, err)
	}
	// restore with an explicit backupPath uses RestoreBackup.
	if _, _, _, err := pa.ActionWithParams(ctx, domain.Operation{UID: "op2"}, r, "restore", map[string]any{"backupPath": "/backups/x.tar.gz"}); err != nil {
		t.Fatal(err)
	}
	if len(rt.restored) != 1 || rt.restored[0] != "/backups/x.tar.gz" {
		t.Fatalf("restored=%v", rt.restored)
	}
	// delete-backup calls DeleteBackup on the runtime.
	if _, _, _, err := pa.ActionWithParams(ctx, domain.Operation{UID: "op3"}, r, "delete-backup", map[string]any{"backupPath": "/backups/x.tar.gz"}); err != nil {
		t.Fatal(err)
	}
	if len(rt.deleted) != 1 || rt.deleted[0] != "/backups/x.tar.gz" {
		t.Fatalf("deleted=%v", rt.deleted)
	}
}

func TestKeyVaultDeleteSecretAction(t *testing.T) {
	cat, rsvc, sec, _, _ := setup(t)
	if _, err := cat.Get("security", "keyvault"); err != nil {
		t.Fatal(err)
	}
	prov, _ := rsvc.Provider("security", "keyvault")
	pa := prov.(resources.ParamActioner)
	vault := domain.Resource{UID: "vault-1", Name: "main", Provider: "security", Type: "keyvault", TenantUID: "t1", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`)}
	_, out, refs, err := prov.Apply(context.Background(), domain.Operation{UID: "op"}, vault)
	if err != nil {
		t.Fatal(err)
	}
	vault.Outputs = out
	_, out, refs, err = pa.ActionWithParams(context.Background(), domain.Operation{UID: "op2"}, vault, "put-secret", map[string]any{"name": "api-token", "value": "s3cret"})
	if err != nil || refs["api-token"] == "" {
		t.Fatalf("put refs=%v err=%v", refs, err)
	}
	vault.Outputs = out
	vault.SecretRefs = refs
	_, out, refs, err = pa.ActionWithParams(context.Background(), domain.Operation{UID: "op3"}, vault, "delete-secret", map[string]any{"name": "api-token"})
	if err != nil || refs["api-token"] != "" || out["secretCount"].(float64) != 0 {
		t.Fatalf("delete refs=%v out=%v err=%v", refs, out, err)
	}
	if _, err := sec.Reveal(context.Background(), "t1", "secret://vault-1/api-token"); err == nil {
		t.Fatal("deleted secret still revealed")
	}
}

func TestProvidersPublishStableInternalHostAndURL(t *testing.T) {
	cat, rsvc, _, _, _ := setup(t)
	rt, err := cat.Get("web", "static")
	if err != nil {
		t.Fatal(err)
	}
	prov, _ := rsvc.Provider("web", "static")
	r := domain.Resource{
		UID: "uid-internal-1", Name: "site", Provider: "web", Type: "static",
		Tenant: "acme", TenantUID: "t1", Project: "prod", ResourceGroup: "apps",
		Plan: rt.Plans[0].Name, Spec: json.RawMessage(`{"storageGb":1}`),
	}
	st, out, _, err := prov.Apply(context.Background(), domain.Operation{UID: "op"}, r)
	if err != nil || st.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("apply=%+v %v", st, err)
	}
	if out["internalHost"] != "site.prod.acme.home.lab" || out["internalPort"] == nil || out["internalUrl"] == nil {
		t.Fatalf("internal endpoint outputs missing: %v", out)
	}
	if out["host"] != "127.0.0.1" || out["port"] == nil {
		t.Fatalf("legacy host/port outputs must remain compatible: %v", out)
	}
}

func TestSimpleProviderDeploymentMetadataIsReadable(t *testing.T) {
	cat, rsvc, _, rt, _ := setup(t)
	rtType, err := cat.Get("sql", "postgresql")
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := domain.NewUID()
	r := domain.Resource{
		UID: uid, Name: "orders", Provider: "sql", Type: "postgresql",
		Tenant: "acme", TenantUID: "t1", Plan: rtType.Plans[0].Name,
		Spec: json.RawMessage(`{"storageGb":10}`),
	}
	prov, _ := rsvc.Provider("sql", "postgresql")
	if _, _, _, err := prov.Apply(context.Background(), domain.Operation{UID: "op"}, r); err != nil {
		t.Fatal(err)
	}
	if len(rt.specs) == 0 {
		t.Fatal("runtime not used")
	}
	last := rt.specs[len(rt.specs)-1]
	if last.Tenant != "acme" || last.ServiceType != "paas" || last.Service != "postgresql" || last.Instance != "orders" {
		t.Fatalf("deployment metadata=%q/%q/%q/%q", last.Tenant, last.ServiceType, last.Service, last.Instance)
	}
}

func TestKeyVaultPutSecretRecoversOrphanSecretRow(t *testing.T) {
	_, _, sec, _, st := setup(t)
	ctx := context.Background()
	ref := "secret://vault-1/orphan"
	if _, err := sec.Put(ctx, "t1", "vault-1", ref, []byte("old-value")); err != nil {
		t.Fatal(err)
	}
	prov := &keyVaultProvider{sec: sec, repo: keyvault.NewDBRepository(st, sec)}
	r := domain.Resource{UID: "vault-1", Name: "secrets", TenantUID: "t1"}
	_, _, refs, err := prov.ActionWithParams(ctx, domain.Operation{UID: "op"}, r, "put-secret", map[string]any{"name": "orphan", "value": "new-value"})
	if err != nil {
		t.Fatalf("put-secret orphan: %v", err)
	}
	if refs["orphan"] != ref {
		t.Fatalf("refs=%v", refs)
	}
	plain, err := sec.Reveal(ctx, "t1", ref)
	if err != nil || string(plain) != "new-value" {
		t.Fatalf("revealed=%q err=%v", plain, err)
	}
}

func TestContainerAppSidecarsEnvFilesAndCapabilities(t *testing.T) {
	_, rsvc, _, rt, _ := setup(t)
	prov, ok := rsvc.Provider("compute", "container-app")
	if !ok {
		t.Fatal("container-app provider missing")
	}
	const appImage = "docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea"
	const gatewayImage = "docker.io/library/caddy:2.10-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d"
	spec := map[string]any{
		"image": appImage, "port": 80, "args": []string{"serve"},
		"sidecars": []map[string]any{{
			"name": "gateway", "image": gatewayImage,
			"args":          []string{"run", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile"},
			"env":           map[string]string{"XDG_DATA_HOME": "/tmp/caddy/data", "XDG_CONFIG_HOME": "/tmp/caddy/config"},
			"capabilities":  []string{"CAP_NET_BIND_SERVICE"},
			"cpuMillicores": 50, "memoryMb": 64,
			"files": map[string]any{
				"etc/caddy/Caddyfile": "{ auto_https off }\n:80 { reverse_proxy 127.0.0.1:8080 }",
				"srv/sso.html":        map[string]any{"content": "<html></html>", "mode": 420},
			},
		}},
	}
	raw, _ := json.Marshal(spec)
	r := domain.Resource{
		UID: "uid-sidecar-app", ID: "compute/container-app/ntfy", Name: "ntfy", Provider: "compute", Type: "container-app",
		Tenant: "acme", TenantUID: "t1", Project: "prod", ProjectUID: "p1", Plan: "small", Spec: raw,
	}
	if _, _, _, err := prov.Apply(context.Background(), domain.Operation{UID: "op-sidecar"}, r); err != nil {
		t.Fatalf("apply container-app sidecar: %v", err)
	}
	last := rt.specs[len(rt.specs)-1]
	if len(last.Sidecars) != 1 {
		t.Fatalf("sidecars=%+v", last.Sidecars)
	}
	sc := last.Sidecars[0]
	if sc.Name != "gateway" || sc.Image != gatewayImage || len(sc.Args) != 5 ||
		sc.Env["XDG_DATA_HOME"] != "/tmp/caddy/data" || sc.CPUMillicores != 50 || sc.MemoryMB != 64 {
		t.Fatalf("sidecar=%+v", sc)
	}
	if len(sc.Capabilities) != 1 || sc.Capabilities[0] != "CAP_NET_BIND_SERVICE" {
		t.Fatalf("sidecar capabilities=%v", sc.Capabilities)
	}
	if len(sc.Files) != 2 || sc.Files[0].Path != "/etc/caddy/Caddyfile" || sc.Files[1].Path != "/srv/sso.html" ||
		sc.Files[1].Mode != 420 || sc.Files[1].Content != "<html></html>" {
		t.Fatalf("sidecar files=%+v", sc.Files)
	}

	bad := map[string]any{
		"image": appImage,
		"sidecars": []map[string]any{{
			"name": "gateway", "image": "docker.io/library/caddy:2.10-alpine",
		}},
	}
	badRaw, _ := json.Marshal(bad)
	r.Spec = badRaw
	if _, _, _, err := prov.Apply(context.Background(), domain.Operation{UID: "op-sidecar-bad"}, r); err == nil {
		t.Fatal("unpinned sidecar image accepted")
	}
}

func TestWorkloadCatalogExposesCheckReleaseAction(t *testing.T) {
	cat, _, _, _, _ := setup(t)
	for _, pair := range [][2]string{{"compute", "container-app"}, {"web", "static"}} {
		rt, err := cat.Get(pair[0], pair[1])
		if err != nil {
			t.Fatalf("catalog missing %s/%s: %v", pair[0], pair[1], err)
		}
		found := false
		for _, action := range rt.Actions {
			if action == "check-release" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("%s/%s actions=%v missing check-release", pair[0], pair[1], rt.Actions)
		}
	}
}
