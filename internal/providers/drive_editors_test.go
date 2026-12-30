package providers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
)

func TestDriveProviderEditorsConfiguration(t *testing.T) {
	_, rsvc, sec, rt, st := setup(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]
	vault := createProviderTestVault(t, st, sec, ten, proj, grp, map[string]string{
		"drive-admin-password":  "drive-admin-secret",
		"drive-oidc-secret":     "drive-oidc-secret-value",
		"onlyoffice-jwt-secret": "onlyoffice-editor-secret-value",
	})
	provRaw, _ := rsvc.Provider("storage", "drive")
	driveProv, ok := provRaw.(*driveProvider)
	if !ok {
		t.Fatalf("storage/drive provider=%T", provRaw)
	}
	state := &fakeDriveState{drives: map[string]int{}, admins: map[string]string{}, oidcs: map[string]string{}}
	driveProv.adminFactory = func(ctx context.Context, p *simpleProvider, r domain.Resource, outputs map[string]any) (driveAdmin, error) {
		return &fakeDriveAdmin{state: state}, nil
	}
	uid, _ := domain.NewUID()
	spec := map[string]any{
		"storageGb": 20, "vault": vault.Name, "host": "files.example.test",
		"drive": map[string]any{"name": "team-drive", "quotaGb": 15},
		"admin": map[string]any{"username": "root", "email": "root@example.test", "passwordSecret": "drive-admin-password"},
		"oidc":  map[string]any{"name": "minicloud", "issuer": "https://cloud.example.test/identity/acme/v1", "clientId": "portal", "clientSecretSecret": "drive-oidc-secret", "scopes": []string{"openid", "email"}},
		"editors": map[string]any{
			"onlyoffice": map[string]any{
				"externalServer": "https://office.example.test/",
				"secretSecret":   "onlyoffice-jwt-secret",
				"verifySSL":      false,
			},
			"drawio": map[string]any{"externalServer": "https://drawio.example.test/"},
		},
	}
	rawSpec, _ := json.Marshal(spec)
	r := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "storage", "drive", "drive"),
		Name: "drive", Provider: "storage", Type: "drive", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small", Spec: rawSpec,
	}
	status, out, refs, err := driveProv.Apply(ctx, domain.Operation{UID: "op-drive-editors-1"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("drive apply status=%+v err=%v", status, err)
	}
	last := rt.specs[len(rt.specs)-1]
	wantEnv := map[string]string{
		"SYNCIN_SERVER_PUBLICURL":                                     "https://files.example.test",
		"SYNCIN_APPLICATIONS_FILES_EDITORS_ONLYOFFICE_ENABLED":        "true",
		"SYNCIN_APPLICATIONS_FILES_EDITORS_ONLYOFFICE_EXTERNALSERVER": "https://office.example.test",
		"SYNCIN_APPLICATIONS_FILES_EDITORS_ONLYOFFICE_VERIFYSSL":      "false",
		"SYNCIN_APPLICATIONS_FILES_EDITORS_DRAWIO_ENABLED":            "true",
		"SYNCIN_APPLICATIONS_FILES_EDITORS_DRAWIO_EXTERNALSERVER":     "https://drawio.example.test",
	}
	for key, want := range wantEnv {
		if got := last.Env[key]; got != want {
			t.Fatalf("drive env %s=%q want %q (all=%v)", key, got, want, last.Env)
		}
	}
	if got := last.SecretEnv["SYNCIN_APPLICATIONS_FILES_EDITORS_ONLYOFFICE_SECRET"]; got != "onlyoffice-editor-secret-value" {
		t.Fatalf("drive editor secret env=%q", got)
	}
	if got := last.SecretEnv["SYNCIN_AUTH_OIDC_CLIENTSECRET"]; got != "drive-oidc-secret-value" {
		t.Fatalf("drive oidc secret env=%q", got)
	}
	foundOverlay := false
	for _, f := range last.Files {
		if f.Path == "/app/environment/environment.yaml" && strings.Contains(f.Content, "autoCreatePermissions") {
			foundOverlay = true
		}
	}
	if !foundOverlay {
		t.Fatalf("drive overlay missing with editors: %+v", last.Files)
	}
	rawOut, _ := json.Marshal(out)
	if strings.Contains(string(rawOut), "onlyoffice-editor-secret-value") || strings.Contains(string(rawOut), "drive-oidc-secret-value") {
		t.Fatalf("drive secret leaked in outputs: %s", rawOut)
	}
	firstHash, _ := out["driveConfigHash"].(string)
	if firstHash == "" {
		t.Fatal("drive config hash missing")
	}

	// Removing editors drops their env/secret injection and changes the hash.
	r.Outputs, r.SecretRefs = out, refs
	delete(spec, "editors")
	rawSpec, _ = json.Marshal(spec)
	r.Spec = rawSpec
	_, out2, _, err := driveProv.Apply(ctx, domain.Operation{UID: "op-drive-editors-2"}, r)
	if err != nil {
		t.Fatalf("drive apply without editors: %v", err)
	}
	if hash2, _ := out2["driveConfigHash"].(string); hash2 == "" || hash2 == firstHash {
		t.Fatalf("drive hash did not change after editor removal: %q vs %q", hash2, firstHash)
	}
	last = rt.specs[len(rt.specs)-1]
	for _, key := range []string{
		"SYNCIN_APPLICATIONS_FILES_EDITORS_ONLYOFFICE_ENABLED",
		"SYNCIN_APPLICATIONS_FILES_EDITORS_ONLYOFFICE_EXTERNALSERVER",
		"SYNCIN_APPLICATIONS_FILES_EDITORS_ONLYOFFICE_VERIFYSSL",
		"SYNCIN_APPLICATIONS_FILES_EDITORS_DRAWIO_ENABLED",
		"SYNCIN_APPLICATIONS_FILES_EDITORS_DRAWIO_EXTERNALSERVER",
	} {
		if _, ok := last.Env[key]; ok {
			t.Fatalf("drive env %s still set after editor removal: %v", key, last.Env)
		}
	}
	if _, ok := last.SecretEnv["SYNCIN_APPLICATIONS_FILES_EDITORS_ONLYOFFICE_SECRET"]; ok {
		t.Fatalf("drive editor secret still injected after removal: %v", last.SecretEnv)
	}
	if got := last.Env["SYNCIN_SERVER_PUBLICURL"]; got != "https://files.example.test" {
		t.Fatalf("drive public URL lost: %q", got)
	}

	// Editors work without OIDC/admin and default verifySSL to true.
	editorsOnly, err := parseDriveSpec(json.RawMessage(`{"host":"files.example.test","editors":{"onlyoffice":{"externalServer":"https://office.example.test","secretSecret":"onlyoffice-jwt-secret"},"drawio":{"externalServer":"https://drawio.example.test"}}}`))
	if err != nil {
		t.Fatalf("parse editors-only spec: %v", err)
	}
	if editorsOnly.Editors == nil || editorsOnly.Editors.OnlyOffice == nil || editorsOnly.Editors.OnlyOffice.VerifySSL == nil || !*editorsOnly.Editors.OnlyOffice.VerifySSL {
		t.Fatalf("verifySSL default=%+v", editorsOnly.Editors)
	}
}

func TestDriveProviderRejectsInvalidEditors(t *testing.T) {
	cases := []struct {
		name string
		spec string
		want string
	}{
		{"missing onlyoffice server", `{"editors":{"onlyoffice":{"secretSecret":"onlyoffice-jwt-secret"}}}`, "onlyoffice.externalServer"},
		{"invalid onlyoffice scheme", `{"editors":{"onlyoffice":{"externalServer":"ftp://office.example.test","secretSecret":"onlyoffice-jwt-secret"}}}`, "onlyoffice.externalServer"},
		{"missing secret", `{"editors":{"onlyoffice":{"externalServer":"https://office.example.test"}}}`, "secretSecret"},
		{"invalid secret name", `{"editors":{"onlyoffice":{"externalServer":"https://office.example.test","secretSecret":"../secret"}}}`, "secretSecret"},
		{"missing drawio server", `{"editors":{"drawio":{}}}`, "drawio.externalServer"},
		{"invalid drawio url", `{"editors":{"drawio":{"externalServer":"https://"}}}`, "drawio.externalServer"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseDriveSpec(json.RawMessage(tc.spec)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("parseDriveSpec err=%v want substring %q", err, tc.want)
			}
		})
	}
}

func TestDriveProviderEuroOfficeEditorConfiguration(t *testing.T) {
	_, rsvc, sec, rt, st := setup(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]
	vault := createProviderTestVault(t, st, sec, ten, proj, grp, map[string]string{
		"eurooffice-jwt-secret": "eurooffice-editor-secret-value",
	})
	provRaw, _ := rsvc.Provider("storage", "drive")
	driveProv, ok := provRaw.(*driveProvider)
	if !ok {
		t.Fatalf("storage/drive provider=%T", provRaw)
	}
	driveProv.adminFactory = func(ctx context.Context, p *simpleProvider, r domain.Resource, outputs map[string]any) (driveAdmin, error) {
		return &fakeDriveAdmin{state: &fakeDriveState{drives: map[string]int{}, admins: map[string]string{}, oidcs: map[string]string{}}}, nil
	}
	uid, _ := domain.NewUID()
	spec := map[string]any{
		"storageGb": 20, "vault": vault.Name, "host": "files.example.test",
		"editors": map[string]any{
			"eurooffice": map[string]any{
				"externalServer": "https://eurooffice.example.test/",
				"secretSecret":   "eurooffice-jwt-secret",
				"verifySSL":      false,
			},
		},
	}
	rawSpec, _ := json.Marshal(spec)
	r := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "storage", "drive", "drive"),
		Name: "drive", Provider: "storage", Type: "drive", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small", Spec: rawSpec,
	}
	status, out, _, err := driveProv.Apply(ctx, domain.Operation{UID: "op-drive-eurooffice-1"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("drive apply status=%+v err=%v", status, err)
	}
	last := rt.specs[len(rt.specs)-1]
	wantEnv := map[string]string{
		"SYNCIN_APPLICATIONS_FILES_EDITORS_EUROOFFICE_ENABLED":        "true",
		"SYNCIN_APPLICATIONS_FILES_EDITORS_EUROOFFICE_EXTERNALSERVER": "https://eurooffice.example.test",
		"SYNCIN_APPLICATIONS_FILES_EDITORS_EUROOFFICE_VERIFYSSL":      "false",
	}
	for key, want := range wantEnv {
		if got := last.Env[key]; got != want {
			t.Fatalf("drive env %s=%q want %q (all=%v)", key, got, want, last.Env)
		}
	}
	if _, ok := last.Env["SYNCIN_APPLICATIONS_FILES_EDITORS_ONLYOFFICE_ENABLED"]; ok {
		t.Fatalf("onlyoffice unexpectedly enabled with eurooffice: %v", last.Env)
	}
	if got := last.SecretEnv["SYNCIN_APPLICATIONS_FILES_EDITORS_EUROOFFICE_SECRET"]; got != "eurooffice-editor-secret-value" {
		t.Fatalf("drive eurooffice secret env=%q", got)
	}
	if _, ok := last.SecretEnv["SYNCIN_APPLICATIONS_FILES_EDITORS_ONLYOFFICE_SECRET"]; ok {
		t.Fatalf("onlyoffice secret unexpectedly present: %v", last.SecretEnv)
	}
	rawOut, _ := json.Marshal(out)
	if strings.Contains(string(rawOut), "eurooffice-editor-secret-value") {
		t.Fatalf("drive secret leaked in outputs: %s", rawOut)
	}

	// Enabling both OnlyOffice and EuroOffice is ambiguous; Sync-in gives
	// priority to onlyoffice, so reject the configuration explicitly.
	both, err := parseDriveSpec(json.RawMessage(`{"host":"files.example.test","editors":{"onlyoffice":{"externalServer":"https://office.example.test","secretSecret":"onlyoffice-jwt-secret"},"eurooffice":{"externalServer":"https://eurooffice.example.test","secretSecret":"eurooffice-jwt-secret"}}}`))
	if err == nil {
		t.Fatalf("both editors accepted: %+v", both.Editors)
	}
	if !strings.Contains(err.Error(), "onlyoffice") || !strings.Contains(err.Error(), "eurooffice") {
		t.Fatalf("ambiguous editors error=%v", err)
	}
}
