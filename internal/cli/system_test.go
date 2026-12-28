package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/lifecycle"
	"github.com/philipota/minicloud/internal/version"
)

func testEnv() (Env, *bytes.Buffer, *bytes.Buffer) {
	var out, errBuf bytes.Buffer
	env := Env{
		Stdin:  strings.NewReader(""),
		Stdout: &out,
		Stderr: &errBuf,
		Getenv: func(string) string { return "" },
	}
	return env, &out, &errBuf
}

func TestGlobalFlagsAndVersion(t *testing.T) {
	g, rest, err := ExtractGlobals([]string{"resource", "list", "--output", "table", "--profile", "dev"})
	if err != nil {
		t.Fatal(err)
	}
	if g.Output != "table" || g.Profile != "dev" || strings.Join(rest, ",") != "resource,list" {
		t.Fatalf("globals=%+v rest=%v", g, rest)
	}
	env, out, errBuf := testEnv()
	if code := Run([]string{"version"}, env); code != 0 || strings.TrimSpace(out.String()) != version.Version {
		t.Fatalf("version code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	env, _, errBuf = testEnv()
	if code := Run([]string{"unknown-command"}, env); code != 2 || errBuf.Len() == 0 {
		t.Fatalf("unknown code=%d err=%q", code, errBuf.String())
	}
}

func TestSystemCommandsExposedInUnifiedCLI(t *testing.T) {
	env, out, errBuf := testEnv()
	if code := Run([]string{"system", "--help"}, env); code != 0 {
		t.Fatalf("system help code=%d err=%s", code, errBuf.String())
	}
	help := out.String()
	for _, want := range []string{"bootstrap", "backup", "backup-repo", "restore", "edge-restore"} {
		if !strings.Contains(help, want) {
			t.Fatalf("system help missing %s: %s", want, help)
		}
	}
	dir := filepath.Join(t.TempDir(), "state")
	env, _, errBuf = testEnv()
	if code := Run([]string{"system", "bootstrap", "--state-dir", dir, "--listen", "127.0.0.1:0", "--public-url", "http://127.0.0.1:8443"}, env); code != 0 {
		t.Fatalf("system bootstrap code=%d err=%s", code, errBuf.String())
	}
	for _, name := range []string{"setup.token", "state.db"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("bootstrap missing %s: %v", name, err)
		}
	}
	env, out, errBuf = testEnv()
	if code := RunSystem([]string{"--version"}, env); code != 0 || strings.TrimSpace(out.String()) != version.Version {
		t.Fatalf("RunSystem version code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	env, _, errBuf = testEnv()
	if code := Run([]string{"system", "unknown"}, env); code != 2 || errBuf.Len() == 0 {
		t.Fatalf("system unknown code=%d err=%q", code, errBuf.String())
	}
	env, _, errBuf = testEnv()
	if code := Run([]string{"system", "edge-restore", "--state-dir", dir, "--file", "corvus.mcbackup"}, env); code != 2 || !strings.Contains(errBuf.String(), "--yes") {
		t.Fatalf("edge-restore without --yes code=%d err=%q", code, errBuf.String())
	}
	env, _, errBuf = testEnv()
	if code := Run([]string{"system", "edge-restore", "--state-dir", dir, "--file", "corvus.mcbackup", "--yes"}, env); code != 1 || !strings.Contains(errBuf.String(), "edge public Corvus désactivé") {
		t.Fatalf("edge-restore on edge-disabled state code=%d err=%q", code, errBuf.String())
	}
}

func TestLifecycleFlagsExposeEdgeOptions(t *testing.T) {
	env, _, _ := testEnv()
	var opts lifecycle.InstallOptions
	var repo string
	if err := lifecycleFlags(&env, "system install", []string{
		"--no-edge", "--edge-image", "ghcr.io/corvus-gateway/gateway:1.12.3@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		"--edge-trusted-proxy", "10.0.0.0/8", "--edge-admin-email", "edge@example.test",
	}, &opts, &repo, nil, nil); err != nil {
		t.Fatal(err)
	}
	if !opts.NoEdge || opts.EdgeImage != "ghcr.io/corvus-gateway/gateway:1.12.3@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" || len(opts.EdgeTrustedProxies) != 1 || opts.EdgeAdminEmail != "edge@example.test" {
		t.Fatalf("parsed edge options=%+v", opts)
	}
}
