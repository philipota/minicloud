package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
)

func doSharedSSORequest(t *testing.T, e *testEnv, path, token string) (*http.Response, string) {
	t.Helper()
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res, res.Header.Get("Location")
}

func createSharedSSOResource(t *testing.T, e *testEnv, provider, typ, name, host string) {
	t.Helper()
	ctx := t.Context()
	projectUID, _ := domain.NewUID()
	if err := e.st.CreateProject(ctx, domain.Project{UID: projectUID, TenantUID: e.ten.UID, Name: "sso-" + name}); err != nil {
		t.Fatal(err)
	}
	groupUID, _ := domain.NewUID()
	if err := e.st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: groupUID, ProjectUID: projectUID, Name: "apps"}); err != nil {
		t.Fatal(err)
	}
	res := domain.Resource{UID: "res-sso-" + name, ID: "acme/sso-" + name + "/apps/" + provider + "/" + typ + "/" + name, Name: name, Provider: provider, Type: typ,
		APIVersion: "v1", Tenant: "acme", TenantUID: e.ten.UID, Project: "sso-" + name, ProjectUID: projectUID, ResourceGroup: "apps", GroupUID: groupUID,
		Plan: "small", Spec: []byte(`{"exposure":"public","host":"` + host + `"}`),
		Status: domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded}}
	if err := e.st.CreateResource(ctx, res); err != nil {
		t.Fatalf("create resource %s: %v", name, err)
	}
}

func TestSharedDriveAndGitSSORelaysEnforcePermissionAndResolvePlatformEndpoint(t *testing.T) {
	e := newEnv(t)
	drivePath := "/api/v1/tenants/acme/shared-services/drive/sso"
	gitPath := "/api/v1/tenants/acme/shared-services/git/sso"

	// Authentication and permissions are required before any redirect.
	for _, path := range []string{drivePath, gitPath} {
		if res, loc := doSharedSSORequest(t, e, path, ""); res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s status=%d location=%q", path, res.StatusCode, loc)
		}
		if res, loc := doSharedSSORequest(t, e, path, e.readerToken); res.StatusCode != http.StatusForbidden {
			t.Fatalf("reader %s status=%d location=%q", path, res.StatusCode, loc)
		}
	}

	// Without a custom/platform/resource endpoint the relay fails closed.
	if res, loc := doSharedSSORequest(t, e, drivePath, e.ownerToken); res.StatusCode != http.StatusServiceUnavailable || loc != "" {
		t.Fatalf("missing drive endpoint status=%d location=%q", res.StatusCode, loc)
	}
	if res, loc := doSharedSSORequest(t, e, gitPath, e.ownerToken); res.StatusCode != http.StatusServiceUnavailable || loc != "" {
		t.Fatalf("missing git endpoint status=%d location=%q", res.StatusCode, loc)
	}

	// Platform auto endpoints are used when no resource overrides them.
	e.srv.cfg.PublicURL = "https://minicloud.example.test"
	for _, tc := range []struct {
		path string
		want string
	}{
		{drivePath, "https://drive.minicloud.example.test/api/auth/oidc/login"},
		{gitPath, "https://git.minicloud.example.test/user/oauth2/minicloud"},
	} {
		res, loc := doSharedSSORequest(t, e, tc.path, e.ownerToken)
		if res.StatusCode != http.StatusFound || loc != tc.want {
			t.Fatalf("%s status=%d location=%q want %q", tc.path, res.StatusCode, loc, tc.want)
		}
		if res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Pragma") != "no-cache" || res.Header.Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("%s headers cache=%q pragma=%q referrer=%q", tc.path, res.Header.Get("Cache-Control"), res.Header.Get("Pragma"), res.Header.Get("Referrer-Policy"))
		}
	}

	// Dedicated tenant resources override the platform auto endpoint.
	createSharedSSOResource(t, e, "storage", "drive", "drive", "drive.acme.example.test")
	createSharedSSOResource(t, e, "dev", "git", "forgejo", "git.acme.example.test")
	if res, loc := doSharedSSORequest(t, e, drivePath, e.ownerToken); res.StatusCode != http.StatusFound || loc != "https://drive.acme.example.test/api/auth/oidc/login" {
		t.Fatalf("resource drive status=%d location=%q", res.StatusCode, loc)
	}
	if res, loc := doSharedSSORequest(t, e, gitPath, e.ownerToken); res.StatusCode != http.StatusFound || loc != "https://git.acme.example.test/user/oauth2/minicloud" {
		t.Fatalf("resource git status=%d location=%q", res.StatusCode, loc)
	}

	// Permission is service-specific: shared/drive/use does not grant Git.
	uid := createPermissionTestUser(t, e, "Drive Only", "drive-only@local.test")
	createPermissionTestRole(t, e, "sso-drive-only", []string{"shared/drive/use"})
	assignPermissionTestRole(t, e, uid, "sso-drive-only")
	token, _, err := e.srv.deps.Tokens.Generate(t.Context(), uid, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if res, loc := doSharedSSORequest(t, e, drivePath, token); res.StatusCode != http.StatusFound || !strings.HasPrefix(loc, "https://drive.acme.example.test/api/auth/oidc/login") {
		t.Fatalf("drive-only drive status=%d location=%q", res.StatusCode, loc)
	}
	if res, loc := doSharedSSORequest(t, e, gitPath, token); res.StatusCode != http.StatusForbidden || loc != "" {
		t.Fatalf("drive-only git status=%d location=%q", res.StatusCode, loc)
	}
}
