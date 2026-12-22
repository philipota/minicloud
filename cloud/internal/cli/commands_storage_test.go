package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/arp-homelab/cloud/internal/vfs"
)

func runCLITest(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	env, out, errBuf := testEnv()
	code := Run(args, env)
	return code, out.String(), errBuf.String()
}

func writeCLITestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestStorageCommandsEndToEnd(t *testing.T) {
	base := t.TempDir()
	pass := filepath.Join(base, "pass")
	newPass := filepath.Join(base, "newpass")
	writeCLITestFile(t, pass, "correct horse battery staple\n")
	writeCLITestFile(t, newPass, "new correct horse battery staple\n")
	volume := filepath.Join(base, "volume")
	if code, out, errOut := runCLITest(t, "storage", "init", "--volume", volume, "--passphrase-file", pass); code != 0 || !strings.Contains(out, "volume") {
		t.Fatalf("init code=%d out=%s err=%s", code, out, errOut)
	}
	if code, _, _ := runCLITest(t, "storage", "init", "--volume", volume, "--passphrase-file", pass); code == 0 {
		t.Fatal("duplicate storage init succeeded")
	}
	src := filepath.Join(base, "src")
	writeCLITestFile(t, filepath.Join(src, "a.txt"), "alpha-content")
	writeCLITestFile(t, filepath.Join(src, "sub", "b.txt"), "beta-content")
	if code, out, errOut := runCLITest(t, "storage", "import", "--volume", volume, "--path", "/docs/a.txt", "--source", filepath.Join(src, "a.txt"), "--passphrase-file", pass, "--json"); code != 0 || !strings.Contains(out, `"path": "/docs/a.txt"`) {
		t.Fatalf("import code=%d out=%s err=%s", code, out, errOut)
	}
	if code, out, errOut := runCLITest(t, "storage", "list", "--volume", volume, "--passphrase-file", pass, "--json"); code != 0 {
		t.Fatalf("list code=%d out=%s err=%s", code, out, errOut)
	} else {
		var entries []vfs.Entry
		if err := json.Unmarshal([]byte(out), &entries); err != nil || len(entries) != 1 || entries[0].Path != "/docs/a.txt" {
			t.Fatalf("list out=%s err=%v", out, err)
		}
	}
	if code, out, errOut := runCLITest(t, "storage", "stat", "--volume", volume, "--path", "/docs/a.txt", "--passphrase-file", pass, "--json"); code != 0 || !strings.Contains(out, `"size": 13`) {
		t.Fatalf("stat code=%d out=%s err=%s", code, out, errOut)
	}
	exported := filepath.Join(base, "exported.txt")
	if code, out, errOut := runCLITest(t, "storage", "export", "--volume", volume, "--path", "/docs/a.txt", "--output", exported, "--passphrase-file", pass); code != 0 {
		t.Fatalf("export code=%d out=%s err=%s", code, out, errOut)
	}
	if raw, _ := os.ReadFile(exported); string(raw) != "alpha-content" {
		t.Fatalf("exported=%q", raw)
	}
	if code, out, errOut := runCLITest(t, "storage", "sync", "--volume", volume, "--source", src, "--path", "/tree", "--passphrase-file", pass, "--json"); code != 0 || !strings.Contains(out, `"added": 2`) {
		t.Fatalf("sync code=%d out=%s err=%s", code, out, errOut)
	}
	exportDir := filepath.Join(base, "tree")
	if code, out, errOut := runCLITest(t, "storage", "export", "--volume", volume, "--path", "/tree", "--output", exportDir, "--passphrase-file", pass); code != 0 {
		t.Fatalf("export tree code=%d out=%s err=%s", code, out, errOut)
	}
	if raw, _ := os.ReadFile(filepath.Join(exportDir, "sub", "b.txt")); string(raw) != "beta-content" {
		t.Fatalf("exported tree=%q", raw)
	}
	if code, out, errOut := runCLITest(t, "storage", "check", "--volume", volume, "--passphrase-file", pass, "--json"); code != 0 || !strings.Contains(out, `"ok": true`) {
		t.Fatalf("check code=%d out=%s err=%s", code, out, errOut)
	}
	if code, _, _ := runCLITest(t, "storage", "remove", "--volume", volume, "--path", "/docs/a.txt", "--passphrase-file", pass); code == 0 {
		t.Fatal("remove without --yes succeeded")
	}
	if code, out, errOut := runCLITest(t, "storage", "remove", "--volume", volume, "--path", "/docs/a.txt", "--passphrase-file", pass, "--yes", "--json"); code != 0 || !strings.Contains(out, `"removed": 1`) {
		t.Fatalf("remove code=%d out=%s err=%s", code, out, errOut)
	}
	if code, out, errOut := runCLITest(t, "storage", "gc", "--volume", volume, "--passphrase-file", pass, "--yes", "--json"); code != 0 || !strings.Contains(out, `"removedObjects"`) {
		t.Fatalf("gc code=%d out=%s err=%s", code, out, errOut)
	}
	if code, out, errOut := runCLITest(t, "storage", "rotate-passphrase", "--volume", volume, "--passphrase-file", pass, "--new-passphrase-file", newPass); code != 0 || !strings.Contains(out, "mot de passe") {
		t.Fatalf("rotate code=%d out=%s err=%s", code, out, errOut)
	}
	if code, _, _ := runCLITest(t, "storage", "list", "--volume", volume, "--passphrase-file", pass); code == 0 {
		t.Fatal("old passphrase still lists after rotate")
	}
	if code, out, errOut := runCLITest(t, "storage", "list", "--volume", volume, "--passphrase-file", newPass, "--json"); code != 0 || !strings.Contains(out, "/tree/a.txt") {
		t.Fatalf("list after rotate code=%d out=%s err=%s", code, out, errOut)
	}
}

func TestConfigCryptoCommandsEndToEnd(t *testing.T) {
	base := t.TempDir()
	pass := filepath.Join(base, "pass")
	newPass := filepath.Join(base, "newpass")
	writeCLITestFile(t, pass, "correct horse battery staple\n")
	writeCLITestFile(t, newPass, "new correct horse battery staple\n")
	plain := filepath.Join(base, "config.json")
	enc := filepath.Join(base, "config.enc.json")
	dec := filepath.Join(base, "config.dec.json")
	rot := filepath.Join(base, "config.rot.json")
	writeCLITestFile(t, plain, "{\n  \"service\": {\"password\": \"s3cr3t-value\", \"port\": 8080, \"enabled\": true}\n}\n")
	if code, out, errOut := runCLITest(t, "config", "encrypt", "--file", plain, "--output", enc, "--passphrase-file", pass); code != 0 {
		t.Fatalf("encrypt code=%d out=%s err=%s", code, out, errOut)
	}
	if raw, _ := os.ReadFile(enc); strings.Contains(string(raw), "s3cr3t-value") || !strings.Contains(string(raw), "ENC[MC1,") {
		t.Fatalf("encrypted config=%s", raw)
	}
	if code, out, errOut := runCLITest(t, "config", "decrypt", "--file", enc, "--output", dec, "--passphrase-file", pass); code != 0 {
		t.Fatalf("decrypt code=%d out=%s err=%s", code, out, errOut)
	}
	raw, _ := os.ReadFile(dec)
	if !strings.Contains(string(raw), "s3cr3t-value") || !strings.Contains(string(raw), `"port": 8080`) {
		t.Fatalf("decrypted config=%s", raw)
	}
	if code, _, _ := runCLITest(t, "config", "decrypt", "--file", enc, "--output", filepath.Join(base, "bad.json"), "--passphrase-file", newPass); code == 0 {
		t.Fatal("wrong passphrase decrypt succeeded")
	}
	if code, out, errOut := runCLITest(t, "config", "rotate", "--file", enc, "--output", rot, "--passphrase-file", pass, "--new-passphrase-file", newPass); code != 0 {
		t.Fatalf("rotate code=%d out=%s err=%s", code, out, errOut)
	}
	if code, _, _ := runCLITest(t, "config", "decrypt", "--file", rot, "--output", filepath.Join(base, "old.json"), "--passphrase-file", pass); code == 0 {
		t.Fatal("old passphrase decrypt succeeded after rotate")
	}
	if code, out, errOut := runCLITest(t, "config", "decrypt", "--file", rot, "--output", filepath.Join(base, "new.json"), "--passphrase-file", newPass); code != 0 {
		t.Fatalf("decrypt rotated code=%d out=%s err=%s", code, out, errOut)
	}
}
