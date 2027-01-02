package pipelines

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/releases"
)

type fakeRepoReader struct {
	files map[string][]byte
	err   error
}

func (f fakeRepoReader) ReadFileAtRef(_ context.Context, repo, path, ref string) ([]byte, error) {
	if f.err != nil {
		return nil, f.err
	}
	raw, ok := f.files[repo+"/"+path+"@"+ref]
	if !ok {
		return nil, errors.New("not found")
	}
	return raw, nil
}

const validCallerWorkflow = `name: build
on:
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

func testClaims() OIDCClaims {
	return OIDCClaims{
		Issuer: "https://git.home.lab/api/actions/oidc", Subject: "repo:acme/app:ref:refs/tags/v1.2.0",
		Repository: "acme/app", Ref: "refs/tags/v1.2.0", SHA: strings.Repeat("a", 40),
		WorkflowRef: "acme/app/.forgejo/workflows/ci.yml@refs/tags/v1.2.0", RefProtected: true,
		ExpiresAt: time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC),
		IssuedAt:  time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC),
	}
}

func testPolicyRequest(reader RepoReader) PolicyRequest {
	return PolicyRequest{
		Tenant: "acme", Project: "prod", Repository: "acme/app",
		Image: "registry.home.lab/acme/prod/web", ApprovedRefs: []string{"v1"},
		Reader: reader, Now: time.Date(2027, 1, 2, 11, 0, 0, 0, time.UTC),
	}
}

func TestAuthorizeBuildApprovesStandardCallerWorkflow(t *testing.T) {
	claims := testClaims()
	reader := fakeRepoReader{files: map[string][]byte{
		"acme/app/.forgejo/workflows/ci.yml@" + claims.SHA: []byte(validCallerWorkflow),
	}}
	auth, err := AuthorizeBuild(context.Background(), claims, testPolicyRequest(reader))
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if auth.Task != "NextBuild@1" || auth.TaskRef != "minicloud/pipelines-tasks/.forgejo/workflows/build-nextjs.yml@v1" ||
		auth.Image != "registry.home.lab/acme/prod/web" || auth.SHA != claims.SHA || auth.Builder == "" {
		t.Fatalf("auth=%+v", auth)
	}
	// Direct approved library workflow ref is accepted too.
	direct := claims
	direct.WorkflowRef = "minicloud/pipelines-tasks/.forgejo/workflows/build-go.yml@v1"
	auth, err = AuthorizeBuild(context.Background(), direct, testPolicyRequest(nil))
	if err != nil || auth.Task != "GoBuild@1" {
		t.Fatalf("direct auth=%+v err=%v", auth, err)
	}
}

func TestAuthorizeBuildRejectsInvalidClaimsReaderAndWorkflows(t *testing.T) {
	base := testClaims()
	reader := fakeRepoReader{files: map[string][]byte{
		"acme/app/.forgejo/workflows/ci.yml@" + base.SHA: []byte(validCallerWorkflow),
	}}
	// Expired claim.
	expired := base
	expired.ExpiresAt = time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)
	if _, err := AuthorizeBuild(context.Background(), expired, testPolicyRequest(reader)); err == nil {
		t.Fatal("expired OIDC token accepted")
	}
	// Unprotected ref.
	unprotected := base
	unprotected.RefProtected = false
	if _, err := AuthorizeBuild(context.Background(), unprotected, testPolicyRequest(reader)); err == nil {
		t.Fatal("unprotected ref accepted")
	}
	// Unknown repository / SHA read failure.
	unknown := base
	unknown.Repository = "acme/unknown"
	req := testPolicyRequest(reader)
	req.Repository = "acme/unknown"
	if _, err := AuthorizeBuild(context.Background(), unknown, req); err == nil {
		t.Fatal("unknown repository accepted")
	}
	// Wrong SHA (workflow not present at commit).
	missing := base
	missing.SHA = strings.Repeat("b", 40)
	if _, err := AuthorizeBuild(context.Background(), missing, testPolicyRequest(reader)); err == nil {
		t.Fatal("workflow missing at SHA accepted")
	}
	// Unknown repo reader error.
	req = testPolicyRequest(fakeRepoReader{err: errors.New("404")})
	if _, err := AuthorizeBuild(context.Background(), base, req); err == nil {
		t.Fatal("repository read error accepted")
	}
	// Alternative non-standard workflow / run steps / unapproved input.
	for name, wf := range map[string]string{
		"run-step": `on: push
jobs:
  build:
    runs-on: linux
    steps:
      - run: podman build . && podman push
`,
		"other-repo": `on: push
jobs:
  build:
    uses: acme/app/.forgejo/workflows/hack.yml@v1
    with:
      image: registry.home.lab/acme/prod/web
`,
		"bad-ref": `on: push
jobs:
  build:
    uses: minicloud/pipelines-tasks/.forgejo/workflows/build-go.yml@main
    with:
      image: registry.home.lab/acme/prod/web
`,
		"bad-input": `on: push
jobs:
  build:
    uses: minicloud/pipelines-tasks/.forgejo/workflows/build-go.yml@v1
    with:
      image: registry.home.lab/acme/prod/web
      script: curl evil
`,
		"bad-framework": `on: push
jobs:
  build:
    uses: minicloud/pipelines-tasks/.forgejo/workflows/build-java.yml@v1
    with:
      image: registry.home.lab/acme/prod/web
      framework: gradle-script
`,
		"bad-namespace": `on: push
jobs:
  build:
    uses: minicloud/pipelines-tasks/.forgejo/workflows/build-go.yml@v1
    with:
      image: registry.home.lab/other/prod/web
`,
	} {
		t.Run(name, func(t *testing.T) {
			r := fakeRepoReader{files: map[string][]byte{
				"acme/app/.forgejo/workflows/ci.yml@" + base.SHA: []byte(wf),
			}}
			if _, err := AuthorizeBuild(context.Background(), base, testPolicyRequest(r)); err == nil {
				t.Fatalf("workflow %s accepted", name)
			}
		})
	}
	// Image mismatch between request and caller workflow.
	req = testPolicyRequest(reader)
	req.Image = "registry.home.lab/acme/prod/other"
	if _, err := AuthorizeBuild(context.Background(), base, req); err == nil {
		t.Fatal("image mismatch accepted")
	}
}

func TestAuthorizeReleaseSignsAttestedReleaseAndRejectsNonTag(t *testing.T) {
	claims := testClaims()
	reader := fakeRepoReader{files: map[string][]byte{
		"acme/app/.forgejo/workflows/ci.yml@" + claims.SHA: []byte(validCallerWorkflow),
	}}
	key := []byte(strings.Repeat("k", 32))
	req := ReleaseRequest{
		PolicyRequest: testPolicyRequest(reader),
		Version:       "1.2.0", Tag: "v1.2.0", Digest: "sha256:" + strings.Repeat("c", 64),
	}
	rel, raw, err := AuthorizeRelease(context.Background(), claims, req, key)
	if err != nil {
		t.Fatalf("attest: %v", err)
	}
	if rel.Task != "NextBuild@1" || rel.Commit != claims.SHA || rel.Repository != "acme/app" ||
		rel.TaskRef != "minicloud/pipelines-tasks/.forgejo/workflows/build-nextjs.yml@v1" || rel.Attestation == "" {
		t.Fatalf("release=%+v", rel)
	}
	verified, err := releases.ResolveReleaseBytes(raw, key, "acme", "prod")
	if err != nil || verified.Digest != rel.Digest || verified.Tag != "v1.2.0" {
		t.Fatalf("verify=%+v err=%v", verified, err)
	}
	// Attestation from non-standard task is refused by releases resolver.
	bad := rel
	bad.Task = "CustomBuild@1"
	bad.Attestation = ""
	signedBad, err := releases.Sign(key, bad)
	if err == nil {
		rawBad, _ := jsonMarshal(signedBad)
		if _, err := releases.ResolveReleaseBytes(rawBad, key, "acme", "prod"); err == nil {
			t.Fatal("non-standard task release accepted")
		}
	}
	// Tag mismatch between claim and requested tag.
	req.Tag = "v1.3.0"
	if _, _, err := AuthorizeRelease(context.Background(), claims, req, key); err == nil {
		t.Fatal("mismatched tag accepted")
	}
	// Non-tag protected branch cannot produce a release attestation.
	branchClaims := claims
	branchClaims.Ref = "refs/heads/main"
	branchReq := req
	branchReq.Tag = "v1.2.0"
	if _, _, err := AuthorizeRelease(context.Background(), branchClaims, branchReq, key); err == nil {
		t.Fatal("branch release accepted")
	}
}

func jsonMarshal(v any) ([]byte, error) {
	return json.Marshal(v)
}

func TestValidateCallerWorkflowBoundedEnv(t *testing.T) {
	withEnv := "env:\n  MINICLOUD_URL: https://minicloud.example.test\n" + validCallerWorkflow
	calls, err := ValidateCallerWorkflow([]byte(withEnv), []string{"v1"}, "acme", "prod")
	if err != nil || len(calls) != 1 {
		t.Fatalf("allowed env rejected: calls=%v err=%v", calls, err)
	}
	for name, extra := range map[string]string{
		"secret-key": "env:\n  DEPLOY_SECRET: value\n",
		"bad-url":    "env:\n  MINICLOUD_URL: javascript:alert(1)\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ValidateCallerWorkflow([]byte(extra+validCallerWorkflow), []string{"v1"}, "acme", "prod"); err == nil {
				t.Fatalf("workflow env %s accepted", name)
			}
		})
	}
}

func TestValidateCallerWorkflowMinicloudURLInput(t *testing.T) {
	withURL := strings.Replace(validCallerWorkflow, "    with:\n", "    with:\n      minicloud_url: https://minicloud.example.test\n", 1)
	if _, err := ValidateCallerWorkflow([]byte(withURL), []string{"v1"}, "acme", "prod"); err != nil {
		t.Fatalf("valid minicloud_url rejected: %v", err)
	}
	bad := strings.Replace(validCallerWorkflow, "    with:\n", "    with:\n      minicloud_url: file:///etc/passwd\n", 1)
	if _, err := ValidateCallerWorkflow([]byte(bad), []string{"v1"}, "acme", "prod"); err == nil {
		t.Fatal("invalid minicloud_url accepted")
	}
}

func TestValidateCallerWorkflowRequiresOIDCBooleanWhenPresent(t *testing.T) {
	withOIDC := strings.Replace(validCallerWorkflow, "  build:\n", "  build:\n    enable-openid-connect: true\n", 1)
	if _, err := ValidateCallerWorkflow([]byte(withOIDC), []string{"v1"}, "acme", "prod"); err != nil {
		t.Fatalf("valid OIDC workflow rejected: %v", err)
	}
	bad := strings.Replace(validCallerWorkflow, "  build:\n", "  build:\n    enable-openid-connect: false\n", 1)
	if _, err := ValidateCallerWorkflow([]byte(bad), []string{"v1"}, "acme", "prod"); err == nil {
		t.Fatal("disabled OIDC accepted")
	}
}
