package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSignerAndTokenIssueVerify(t *testing.T) {
	dir := t.TempDir()
	signer, err := LoadOrCreateSigner(dir)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(dir, "registry-token.key"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("key mode err=%v st=%v", err, st)
	}
	signer2, err := LoadOrCreateSigner(dir)
	if err != nil || signer2.Key.D == nil || signer2.Key.D.Cmp(signer.Key.D) != 0 {
		t.Fatalf("signer not stable err=%v", err)
	}
	svc := &TokenService{Signer: signer, Issuer: "minicloud", TTL: time.Minute, Now: func() time.Time { return time.Unix(1700000000, 0).UTC() }}
	access := []Access{{Type: "repository", Name: "acme/prod/app", Actions: []string{"pull", "push"}}}
	raw, exp, err := svc.Issue("sp-1", "registry.home.lab", access)
	if err != nil || !exp.Equal(time.Unix(1700000060, 0)) {
		t.Fatalf("issue exp=%v err=%v", exp, err)
	}
	claims, err := VerifyToken(signer, raw, "registry.home.lab", time.Unix(1700000030, 0))
	if err != nil || claims.Subject != "sp-1" || len(claims.Access) != 1 || claims.Access[0].Name != "acme/prod/app" {
		t.Fatalf("verify claims=%+v err=%v", claims, err)
	}
	if _, err := VerifyToken(signer, raw, "registry.home.lab", time.Unix(1700000061, 0)); err == nil {
		t.Fatal("expired token accepted")
	}
	if _, err := VerifyToken(signer, raw+"x", "registry.home.lab", time.Unix(1700000030, 0)); err == nil {
		t.Fatal("tampered token accepted")
	}
	if _, err := VerifyToken(signer, raw, "other.aud", time.Unix(1700000030, 0)); err == nil {
		t.Fatal("wrong audience accepted")
	}
}

func TestParseScopeAndRepositoryNamespace(t *testing.T) {
	for _, tc := range []struct {
		scope string
		name  string
		acts  string
	}{
		{"repository:acme/prod/app:pull", "acme/prod/app", "pull"},
		{"repository:acme/prod/app:pull,push", "acme/prod/app", "pull,push"},
	} {
		access, err := ParseScope(tc.scope)
		if err != nil || access.Name != tc.name || strings.Join(access.Actions, ",") != tc.acts {
			t.Fatalf("scope=%s access=%+v err=%v", tc.scope, access, err)
		}
	}
	for _, bad := range []string{"", "repository:acme/prod/app:delete", "foo:bar:pull", "repository::pull"} {
		if _, err := ParseScope(bad); err == nil {
			t.Fatalf("invalid scope accepted: %q", bad)
		}
	}
	if app, err := ValidateRepository("acme/prod/app", "acme", "prod"); err != nil || app != "app" {
		t.Fatalf("valid repo app=%q err=%v", app, err)
	}
	for _, bad := range []string{"acme/app", "acme/prod/app/extra", "other/prod/app", "acme/other/app", "../prod/app"} {
		if _, err := ValidateRepository(bad, "acme", "prod"); err == nil {
			t.Fatalf("invalid repo accepted: %q", bad)
		}
	}
}
