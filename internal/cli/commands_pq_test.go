package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPQCLIWorkflow(t *testing.T) {
	base := t.TempDir()
	write := func(rel, content string) string {
		p := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	alicePriv := filepath.Join(base, "keys", "alice.priv.json")
	alicePub := filepath.Join(base, "keys", "alice.pub.json")
	bobPriv := filepath.Join(base, "keys", "bob.priv.json")
	bobPub := filepath.Join(base, "keys", "bob.pub.json")
	code, out, errOut := runCLITest(t, "pq", "keygen", "--private-key", alicePriv, "--public-key", alicePub)
	if code != 0 || !strings.Contains(out, "fingerprint") {
		t.Fatalf("alice keygen code=%d out=%s err=%s", code, out, errOut)
	}
	if st, err := os.Stat(alicePriv); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("alice private mode=%v err=%v", st, err)
	}
	if code, _, errOut := runCLITest(t, "pq", "keygen", "--private-key", bobPriv, "--public-key", bobPub); code != 0 {
		t.Fatalf("bob keygen err=%s", errOut)
	}
	plain := write("plain.txt", "cli-pq-secret")
	sealed := filepath.Join(base, "sealed.mcenv")
	code, out, errOut = runCLITest(t, "pq", "seal",
		"--recipient", alicePub, "--recipient", bobPub,
		"--input", plain, "--output", sealed,
		"--associated-data", "ctx-cli", "--cipher", "aes-256-gcm", "--chunk-size", "64", "--pad-bucket", "128")
	if code != 0 {
		t.Fatalf("seal code=%d out=%s err=%s", code, out, errOut)
	}
	if raw, _ := os.ReadFile(sealed); strings.Contains(string(raw), "cli-pq-secret") {
		t.Fatal("sealed output leaks plaintext")
	}
	code, out, errOut = runCLITest(t, "pq", "inspect", "--file", sealed)
	if code != 0 || !strings.Contains(out, `"recipientCount": 2`) || !strings.Contains(out, `"paddingBucket": 128`) {
		t.Fatalf("inspect code=%d out=%s err=%s", code, out, errOut)
	}
	for name, identity := range map[string]string{"alice": alicePriv, "bob": bobPriv} {
		opened := filepath.Join(base, name+".out")
		if code, out, errOut := runCLITest(t, "pq", "open", "--identity", identity, "--input", sealed, "--output", opened, "--associated-data", "ctx-cli"); code != 0 {
			t.Fatalf("%s open code=%d out=%s err=%s", name, code, out, errOut)
		}
		if raw, _ := os.ReadFile(opened); string(raw) != "cli-pq-secret" {
			t.Fatalf("%s opened=%q", name, raw)
		}
	}
	if code, _, _ := runCLITest(t, "pq", "open", "--identity", alicePriv, "--input", sealed, "--output", filepath.Join(base, "bad.out"), "--associated-data", "wrong"); code == 0 {
		t.Fatal("open with wrong associated data succeeded")
	}
	sig := filepath.Join(base, "plain.sig")
	if code, out, errOut := runCLITest(t, "pq", "sign", "--identity", alicePriv, "--input", plain, "--signature", sig); code != 0 {
		t.Fatalf("sign code=%d out=%s err=%s", code, out, errOut)
	}
	if code, out, errOut := runCLITest(t, "pq", "verify", "--public-key", alicePub, "--input", plain, "--signature", sig); code != 0 || !strings.Contains(out, "valide") {
		t.Fatalf("verify code=%d out=%s err=%s", code, out, errOut)
	}
	if code, _, _ := runCLITest(t, "pq", "verify", "--public-key", bobPub, "--input", plain, "--signature", sig); code == 0 {
		t.Fatal("verify with wrong public key succeeded")
	}
}
