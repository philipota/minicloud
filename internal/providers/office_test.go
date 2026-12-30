package providers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/images"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

func createProviderTestVault(t *testing.T, st *store.Store, sec *secrets.Service, ten domain.Tenant, proj domain.Project, grp domain.ResourceGroup, values map[string]string) domain.Resource {
	t.Helper()
	ctx := context.Background()
	vaultUID, _ := domain.NewUID()
	refs := map[string]string{}
	for name, value := range values {
		ref := "secret://" + vaultUID + "/" + name
		if _, err := sec.Put(ctx, ten.UID, vaultUID, ref, []byte(value)); err != nil {
			t.Fatal(err)
		}
		refs[name] = ref
	}
	vault := domain.Resource{
		UID: vaultUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "security", "keyvault", "secrets"),
		Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`), SecretRefs: refs,
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	return vault
}

func TestEuroOfficeDocumentServerProviderApply(t *testing.T) {
	_, rsvc, sec, rt, st := setup(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]
	vault := createProviderTestVault(t, st, sec, ten, proj, grp, map[string]string{
		"eurooffice-jwt-secret": "eurooffice-jwt-secret-value",
	})
	prov, ok := rsvc.Provider("office", "eurooffice")
	if !ok {
		t.Fatal("office/eurooffice provider missing")
	}
	const image = "ghcr.io/euro-office/documentserver:v9.3.1@sha256:bb7ba0a9609f395c7848f48f86c3219f187d804a28239ec949bc5e97e1e778a5"
	uid, _ := domain.NewUID()
	spec := map[string]any{
		"image": image, "version": "9.3.1", "storageGb": 10, "exposure": "public",
		"host": "eurooffice.example.test", "vault": vault.Name,
		"secrets": []map[string]any{{"name": "eurooffice-jwt-secret", "env": "JWT_SECRET"}},
	}
	raw, _ := json.Marshal(spec)
	r := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "office", "eurooffice", "eurooffice"),
		Name: "eurooffice", Provider: "office", Type: "eurooffice", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small", Spec: raw,
	}
	status, outputs, _, err := prov.Apply(ctx, domain.Operation{UID: "op-eurooffice-1"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("eurooffice apply status=%+v err=%v", status, err)
	}
	if outputs["engine"] != "eurooffice" || outputs["healthPath"] != "/healthcheck" {
		t.Fatalf("eurooffice outputs=%v", outputs)
	}
	last := rt.specs[len(rt.specs)-1]
	if last.Image != image || last.User != "0:0" || last.CPUMillicores != 2000 || last.MemoryMB != 4096 {
		t.Fatalf("eurooffice runtime identity=%s user=%q cpu=%d mem=%d", last.Image, last.User, last.CPUMillicores, last.MemoryMB)
	}
	requiredCaps := []string{"CAP_CHOWN", "CAP_SETUID", "CAP_SETGID", "CAP_DAC_OVERRIDE", "CAP_FOWNER", "CAP_KILL", "CAP_NET_BIND_SERVICE"}
	if len(last.Capabilities) != len(requiredCaps) {
		t.Fatalf("eurooffice capabilities=%v", last.Capabilities)
	}
	for _, want := range requiredCaps {
		found := false
		for _, got := range last.Capabilities {
			if got == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("eurooffice missing capability %s: %v", want, last.Capabilities)
		}
	}
	// Euro-Office images ship pre-populated log/App_Data subdirectories;
	// mounting empty host dirs over lib/log breaks supervisord. Only the empty
	// Data directory is persisted.
	wantVolumes := map[string]string{
		"data": "/var/www/euro-office/Data",
	}
	if len(last.Volumes) != len(wantVolumes) {
		t.Fatalf("eurooffice volumes=%+v", last.Volumes)
	}
	for _, volume := range last.Volumes {
		if wantVolumes[volume.Name] != volume.ContainerPath {
			t.Fatalf("eurooffice volume %q path=%q want %q", volume.Name, volume.ContainerPath, wantVolumes[volume.Name])
		}
	}
	wantEnv := map[string]string{
		"JWT_ENABLED":              "true",
		"JWT_HEADER":               "Authorization",
		"JWT_IN_BODY":              "false",
		"EXAMPLE_ENABLED":          "false",
		"ALLOW_PRIVATE_IP_ADDRESS": "false",
		"USE_UNAUTHORIZED_STORAGE": "true",
	}
	for key, want := range wantEnv {
		if got := last.Env[key]; got != want {
			t.Fatalf("eurooffice env %s=%q want %q (all=%v)", key, got, want, last.Env)
		}
	}
	if last.SecretEnv["JWT_SECRET"] != "eurooffice-jwt-secret-value" {
		t.Fatalf("eurooffice JWT_SECRET env=%v", last.SecretEnv)
	}
	if _, ok := last.Env["JWT_SECRET_FILE"]; ok {
		t.Fatalf("eurooffice uses unsupported JWT_SECRET_FILE: %v", last.Env)
	}
	rawOut, _ := json.Marshal(outputs)
	if strings.Contains(string(rawOut), "eurooffice-jwt-secret-value") {
		t.Fatalf("eurooffice secret leaked in outputs: %s", rawOut)
	}

	badSpec := map[string]any{
		"image": images.EuroOfficeDocumentserver931, "storageGb": 10, "vault": vault.Name,
	}
	badRaw, _ := json.Marshal(badSpec)
	r.Spec = badRaw
	if _, _, _, err := prov.Apply(ctx, domain.Operation{UID: "op-eurooffice-bad"}, r); err == nil || !strings.Contains(err.Error(), "JWT_SECRET") {
		t.Fatalf("eurooffice missing secret err=%v", err)
	}
	unpinnedSpec := map[string]any{
		"image": "ghcr.io/euro-office/documentserver:v9.3.1", "storageGb": 10, "vault": vault.Name,
		"secrets": []map[string]any{{"name": "eurooffice-jwt-secret", "env": "JWT_SECRET"}},
	}
	unpinnedRaw, _ := json.Marshal(unpinnedSpec)
	r.Spec = unpinnedRaw
	if _, _, _, err := prov.Apply(ctx, domain.Operation{UID: "op-eurooffice-unpinned"}, r); err == nil || !strings.Contains(strings.ToLower(err.Error()), "digest") {
		t.Fatalf("eurooffice accepted unpinned image: %v", err)
	}
}

func TestEuroOfficeObserveAllowsStartupGrace(t *testing.T) {
	_, rsvc, _, _, _ := setup(t)
	euroRaw, _ := rsvc.Provider("office", "eurooffice")
	euroProv, ok := euroRaw.(*officeProvider)
	if !ok {
		t.Fatalf("office/eurooffice provider=%T", euroRaw)
	}
	now := time.Date(2026, 12, 30, 7, 0, 0, 0, time.UTC)
	euroProv.nowFn = func() time.Time { return now }
	r := domain.Resource{UID: "u-euro-grace", Provider: "office", Type: "eurooffice", Generation: 1, Outputs: map[string]any{"port": 1, "internalPort": 1}}
	st, err := euroProv.Observe(context.Background(), r)
	if err != nil || st.ProvisioningState != domain.ProvisioningSucceeded || st.Health != "Healthy" {
		t.Fatalf("eurooffice initial startup should remain healthy during grace: status=%+v err=%v", st, err)
	}
	now = now.Add(4 * time.Minute)
	st, err = euroProv.Observe(context.Background(), r)
	if err != nil || st.Health != "Healthy" {
		t.Fatalf("eurooffice still in grace should be healthy: status=%+v err=%v", st, err)
	}
	now = now.Add(2 * time.Minute)
	st, err = euroProv.Observe(context.Background(), r)
	if err != nil || st.Health != "Degraded" {
		t.Fatalf("eurooffice after grace should be degraded: status=%+v err=%v", st, err)
	}
}
