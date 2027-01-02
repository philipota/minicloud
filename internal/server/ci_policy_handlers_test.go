package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/pipelines"
	"github.com/philipota/minicloud/internal/registry"
	"github.com/philipota/minicloud/internal/releases"
)

type fakePipelineClaims struct {
	claims pipelines.OIDCClaims
	err    error
}

func (f fakePipelineClaims) VerifyPipelinesClaims(context.Context, string) (pipelines.OIDCClaims, error) {
	return f.claims, f.err
}

const ciTestWorkflow = `on:
  push:
    tags: ['v*']
permissions:
  contents: read
  id-token: write
jobs:
  build:
    uses: minicloud/pipelines-tasks/.forgejo/workflows/build-nextjs.yml@v1
    with:
      image: registry.home.lab/acme/prod/web
      node_version: "22"
      port: 8080
`

func setupCIPolicyEnv(t *testing.T, workflow string) (*testEnv, string, string, string) {
	t.Helper()
	ctx := context.Background()
	e := newEnv(t)
	e.srv.cfg.StateDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(e.srv.cfg.StateDir, "platform-registry.json"), []byte(`{"resourceUid":"platform-registry","hostPort":15033,"realm":"https://minicloud.example/api/v1/registry/token","service":"registry.home.lab","endpoint":"registry.home.lab","baseUrl":"https://127.0.0.1:15033"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	projUID, _ := domain.NewUID()
	if err := e.st.CreateProject(ctx, domain.Project{UID: projUID, TenantUID: e.ten.UID, Name: "prod"}); err != nil {
		t.Fatal(err)
	}
	grpUID, _ := domain.NewUID()
	if err := e.st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: grpUID, ProjectUID: projUID, Name: "rg"}); err != nil {
		t.Fatal(err)
	}
	vaultUID, _ := domain.NewUID()
	vault := domain.Resource{
		UID: vaultUID, ID: domain.CanonicalResourceID(e.ten.Name, "prod", "rg", "security", "keyvault", "secrets"),
		Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: e.ten.Name, TenantUID: e.ten.UID, Project: "prod", ProjectUID: projUID,
		ResourceGroup: "rg", GroupUID: grpUID, Location: "local", Plan: "standard",
		Spec: json.RawMessage(`{"tier":"standard"}`), SecretRefs: map[string]string{"admin-pw": "secret://vault/admin-pw"},
	}
	if _, err := e.sec.Put(ctx, e.ten.UID, vaultUID, "secret://vault/admin-pw", []byte("adminpass")); err != nil {
		t.Fatal(err)
	}
	if err := e.st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 40)
	forgejo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "admin" || pass != "adminpass" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/acme/app/raw/.forgejo/workflows/ci.yml" && r.URL.Query().Get("ref") == sha {
			_, _ = w.Write([]byte(workflow))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(forgejo.Close)
	gitUID, _ := domain.NewUID()
	gitRes := domain.Resource{
		UID: gitUID, ID: domain.CanonicalResourceID(e.ten.Name, "prod", "rg", "dev", "git", "git"),
		Name: "git", Provider: "dev", Type: "git", APIVersion: "v1",
		Tenant: e.ten.Name, TenantUID: e.ten.UID, Project: "prod", ProjectUID: projUID,
		ResourceGroup: "rg", GroupUID: grpUID, Location: "local", Plan: "small",
		Spec:    json.RawMessage(`{"vault":"secrets","admin":{"username":"admin","passwordSecret":"admin-pw"}}`),
		Outputs: map[string]any{"internalUrl": forgejo.URL},
	}
	if err := e.st.CreateResource(ctx, gitRes); err != nil {
		t.Fatal(err)
	}
	return e, projUID, grpUID, sha
}

func ciClaims(sha, ref string) pipelines.OIDCClaims {
	return pipelines.OIDCClaims{
		Issuer: "https://git.home.lab/api/actions/oidc", Subject: "repo:acme/app:ref:" + ref,
		Repository: "acme/app", Ref: ref, SHA: sha,
		WorkflowRef: "acme/app/.forgejo/workflows/ci.yml@" + ref, RefProtected: true,
		ExpiresAt: time.Now().UTC().Add(10 * time.Minute), IssuedAt: time.Now().UTC().Add(-time.Minute),
	}
}

func TestCIPolicyAuthorizeIssuesShortScopedPushToken(t *testing.T) {
	e, _, _, sha := setupCIPolicyEnv(t, ciTestWorkflow)
	claims := ciClaims(sha, "refs/tags/v1.2.0")
	e.srv.deps.PipelinesClaims = fakePipelineClaims{claims: claims}
	path := "/api/v1/tenants/acme/pipelines/ci/authorize"
	body := map[string]any{"project": "prod", "repository": "acme/app", "image": "registry.home.lab/acme/prod/web"}
	st, out, _ := e.do("POST", path, "assertion-value", body, nil)
	if st != 200 {
		t.Fatalf("authorize status=%d body=%v", st, out)
	}
	if out["task"] != "NextBuild@1" || out["repository"] != "acme/prod/web" || out["sha"] != sha {
		t.Fatalf("body=%v", out)
	}
	rawToken, _ := out["token"].(string)
	if rawToken == "" {
		t.Fatalf("missing registry token: %v", out)
	}
	svc, err := e.srv.registryTokens()
	if err != nil {
		t.Fatal(err)
	}
	verified, err := registry.VerifyToken(svc.Signer, rawToken, "minicloud-registry", time.Now().UTC())
	if err != nil {
		t.Fatalf("verify token: %v", err)
	}
	if len(verified.Access) != 1 || verified.Access[0].Name != "acme/prod/web" || len(verified.Access[0].Actions) != 2 {
		t.Fatalf("access=%+v", verified.Access)
	}
	// Expired OIDC assertion is rejected.
	expired := claims
	expired.ExpiresAt = time.Now().UTC().Add(-time.Minute)
	e.srv.deps.PipelinesClaims = fakePipelineClaims{claims: expired}
	if st, _, _ := e.do("POST", path, "assertion-value", body, nil); st != 403 {
		t.Fatalf("expired claims status=%d want 403", st)
	}
	// Non-standard workflow is rejected.
	e2, _, _, sha2 := setupCIPolicyEnv(t, `on: push
jobs:
  build:
    runs-on: linux
    steps:
      - run: podman build . && podman push
`)
	e2.srv.deps.PipelinesClaims = fakePipelineClaims{claims: ciClaims(sha2, "refs/tags/v1.2.0")}
	if st, _, _ := e2.do("POST", path, "assertion-value", body, nil); st != 403 {
		t.Fatalf("non-standard workflow status=%d want 403", st)
	}
	// Unknown repository/SHA read failure is rejected.
	unknown := claims
	unknown.WorkflowRef = "acme/app/.forgejo/workflows/missing.yml@refs/tags/v1.2.0"
	e.srv.deps.PipelinesClaims = fakePipelineClaims{claims: unknown}
	if st, _, _ := e.do("POST", path, "assertion-value", body, nil); st != 403 {
		t.Fatalf("missing workflow status=%d want 403", st)
	}
	// Arbitrary/loopback registry hosts are rejected even for a valid workflow.
	e.srv.deps.PipelinesClaims = fakePipelineClaims{claims: claims}
	for _, badImage := range []string{
		"evil.example/acme/prod/web",
		"127.0.0.1:15033/acme/prod/web",
		"169.254.1.2:15033/acme/prod/web",
	} {
		badBody := map[string]any{"project": "prod", "repository": "acme/app", "image": badImage}
		if st, out, _ := e.do("POST", path, "assertion-value", badBody, nil); st != 403 {
			t.Fatalf("image host %q accepted: status=%d out=%v", badImage, st, out)
		}
	}
	// Attestation also rejects a non-canonical registry host.
	attestPath := "/api/v1/tenants/acme/pipelines/ci/attest"
	badAttest := map[string]any{
		"project": "prod", "repository": "acme/app", "image": "evil.example/acme/prod/web",
		"version": "1.2.0", "tag": "v1.2.0", "digest": "sha256:" + strings.Repeat("c", 64),
	}
	if st, _, _ := e.do("POST", attestPath, "assertion-value", badAttest, nil); st != 403 {
		t.Fatalf("evil registry host attestation status=%d want 403", st)
	}
}

func TestCIPolicyAttestSignsStandardRelease(t *testing.T) {
	e, _, _, sha := setupCIPolicyEnv(t, ciTestWorkflow)
	claims := ciClaims(sha, "refs/tags/v1.2.0")
	e.srv.deps.PipelinesClaims = fakePipelineClaims{claims: claims}
	path := "/api/v1/tenants/acme/pipelines/ci/attest"
	digest := "sha256:" + strings.Repeat("c", 64)
	body := map[string]any{
		"project": "prod", "repository": "acme/app", "image": "registry.home.lab/acme/prod/web",
		"version": "1.2.0", "tag": "v1.2.0", "digest": digest,
	}
	st, out, _ := e.do("POST", path, "assertion-value", body, nil)
	if st != 200 {
		t.Fatalf("attest status=%d body=%v", st, out)
	}
	relRaw, _ := out["releaseJson"].(string)
	key, err := releases.LoadOrCreateKey(e.srv.cfg.StateDir + "/release-attestation.key")
	if err != nil {
		t.Fatal(err)
	}
	rel, err := releases.ResolveReleaseBytes([]byte(relRaw), key, "acme", "prod")
	if err != nil {
		t.Fatalf("resolve attested release: %v", err)
	}
	if rel.Task != "NextBuild@1" || rel.Commit != sha || rel.Digest != digest || rel.Repository != "acme/app" {
		t.Fatalf("release=%+v", rel)
	}
	// Attestation is refused when tag doesn't match the protected ref.
	bad := map[string]any{
		"project": "prod", "repository": "acme/app", "image": "registry.home.lab/acme/prod/web",
		"version": "1.3.0", "tag": "v1.3.0", "digest": digest,
	}
	if st, _, _ := e.do("POST", path, "assertion-value", bad, nil); st != 403 {
		t.Fatalf("mismatched tag status=%d want 403", st)
	}
	// Invalid OIDC verification fails closed.
	e.srv.deps.PipelinesClaims = fakePipelineClaims{err: context.Canceled}
	if st, _, _ := e.do("POST", path, "assertion-value", body, nil); st != 401 {
		t.Fatalf("invalid OIDC status=%d want 401", st)
	}
}
