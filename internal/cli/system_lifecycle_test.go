package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/account"
	"github.com/philipota/minicloud/internal/lifecycle"
)

func TestMain(m *testing.M) {
	if cur, err := account.Current(); err == nil {
		_ = os.Setenv("MINICLOUD_APP_USER", cur.User)
		_ = os.Setenv("MINICLOUD_APP_GROUP", cur.Group)
	}
	os.Exit(m.Run())
}

func lifecycleWriteArchive(dir, version string) (string, string, error) {
	return lifecycle.WriteArchive(dir, version, "linux", "amd64", map[string][]byte{
		"bin/minicloudctl": []byte("#!/bin/sh\n"), "bin/minicloudd": []byte("#!/bin/sh\n"), "bin/minicloud-sidecar": []byte("#!/bin/sh\n"), "bin/terraform-provider-minicloud": []byte("#!/bin/sh\n"),
	})
}

func TestSystemInstallStatusUpdateRollbackProviderCLI(t *testing.T) {
	dir := t.TempDir()
	archive, _, err := lifecycleWriteArchive(filepath.Join(dir, "r1"), "1.5.0")
	if err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Join(dir, "opt")
	state := filepath.Join(dir, "state")
	env, out, errOut := testEnv()
	env.ConfigPath = filepath.Join(dir, "config.json")
	code := Run([]string{"system", "install", "--prefix", prefix, "--state-dir", state, "--archive", archive, "--no-systemd", "--no-start", "--listen", "127.0.0.1:19443"}, env)
	if code != 0 {
		t.Fatalf("install code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "current: 1.5.0") {
		t.Fatalf("install out=%s", out.String())
	}
	env, out, errOut = testEnv()
	if code := Run([]string{"system", "status", "--prefix", prefix, "--json"}, env); code != 0 {
		t.Fatalf("status code=%d err=%s", code, errOut.String())
	}
	var st map[string]any
	if err := json.Unmarshal(out.Bytes(), &st); err != nil {
		t.Fatalf("status json=%s err=%v", out.String(), err)
	}
	if st["current"] != "1.5.0" {
		t.Fatalf("status=%v", st)
	}
	// provider install from release archive.
	mirror := filepath.Join(dir, "mirror")
	tfrc := filepath.Join(dir, "minicloud.tfrc")
	env, out, errOut = testEnv()
	if code := Run([]string{"system", "provider", "install", "--prefix", prefix, "--to", mirror, "--tfrc", tfrc}, env); code != 0 {
		t.Fatalf("provider code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "TF_CLI_CONFIG_FILE") {
		t.Fatalf("provider out=%s", out.String())
	}
	// Explicit --from-version selection.
	env, out, errOut = testEnv()
	if code := Run([]string{"system", "provider", "install", "--prefix", prefix, "--from-version", "1.5.0", "--to", filepath.Join(dir, "mirror-from")}, env); code != 0 {
		t.Fatalf("provider from-version code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	// update to 2.0.0 without systemd/start
	archive2, _, err := lifecycleWriteArchive(filepath.Join(dir, "r2"), "2.0.0")
	if err != nil {
		t.Fatal(err)
	}
	env, out, errOut = testEnv()
	if code := Run([]string{"system", "update", "--prefix", prefix, "--archive", archive2, "--no-start"}, env); code != 0 {
		t.Fatalf("update code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "current: 2.0.0") || !strings.Contains(out.String(), "previous: 1.5.0") {
		t.Fatalf("update out=%s", out.String())
	}
	cis, _ := os.ReadFile(filepath.Join(prefix, "install.json"))
	if !strings.Contains(string(cis), `"version": "2.0.0"`) {
		t.Fatalf("install.json=%s", cis)
	}
	env, out, errOut = testEnv()
	if code := Run([]string{"system", "rollback", "--prefix", prefix, "--no-start"}, env); code != 0 {
		t.Fatalf("rollback code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "current: 1.5.0") {
		t.Fatalf("rollback out=%s", out.String())
	}
}
