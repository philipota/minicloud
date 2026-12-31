package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

func TestSecurityMigrateCryptoCLI(t *testing.T) {
	ctx := context.Background()
	stateDir := t.TempDir()
	key, err := secrets.LoadOrCreateKey(filepath.Join(stateDir, "secrets.key"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open("file:" + filepath.Join(stateDir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	ct, nonce, err := secrets.Seal(key, []byte("cli-migrate-secret"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.CreateSecret(ctx, domain.Secret{
		UID: "cli-legacy", TenantUID: "t1", ScopeUID: "orders", Ref: "secret://orders/cli", Version: 1,
		Ciphertext: ct, Nonce: nonce,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	envFor := func() (Env, *bytes.Buffer, *bytes.Buffer) {
		var out, errOut bytes.Buffer
		env := Env{Stdout: &out, Stderr: &errOut, Getenv: func(string) string { return "" }}
		return env, &out, &errOut
	}
	env, out, errOut := envFor()
	if code := Run([]string{"security", "migrate-crypto", "--state-dir", stateDir, "--dry-run", "--json"}, env); code != 0 {
		t.Fatalf("dry-run code=%d stderr=%s", code, errOut.String())
	}
	var report map[string]any
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("dry-run output not JSON: %s err=%v", out.String(), err)
	}
	if report["mode"] != "dry-run" || report["pending"].(float64) != 1 || report["migrated"].(float64) != 0 {
		t.Fatalf("dry-run report=%v", report)
	}
	if strings.Contains(out.String(), "cli-migrate-secret") || strings.Contains(errOut.String(), string(key)) {
		t.Fatal("CLI output leaked secret material")
	}

	env, out, errOut = envFor()
	if code := Run([]string{"security", "migrate-crypto", "--state-dir", stateDir, "--apply", "--batch-size", "10", "--json"}, env); code != 0 {
		t.Fatalf("apply code=%d stderr=%s", code, errOut.String())
	}
	var applyReport map[string]any
	if err := json.Unmarshal(out.Bytes(), &applyReport); err != nil {
		t.Fatalf("apply output not JSON: %s err=%v", out.String(), err)
	}
	if applyReport["mode"] != "apply" || applyReport["migrated"].(float64) != 1 || applyReport["completed"] != true {
		t.Fatalf("apply report=%v", applyReport)
	}
	if strings.Contains(out.String(), "cli-migrate-secret") || strings.Contains(errOut.String(), string(key)) {
		t.Fatal("CLI output leaked secret material")
	}

	env, _, errOut = envFor()
	if code := Run([]string{"security", "migrate-crypto", "--state-dir", stateDir}, env); code != 2 {
		t.Fatalf("missing mode code=%d want 2 stderr=%s", code, errOut.String())
	}
	if _, err := os.Stat(filepath.Join(stateDir, "secrets.key")); err != nil {
		t.Fatal(err)
	}

	reopened, err := store.Open("file:" + filepath.Join(stateDir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err := reopened.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	svc, err := secrets.NewService(reopened, key)
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Reveal(ctx, "t1", "secret://orders/cli")
	if err != nil || string(got) != "cli-migrate-secret" {
		t.Fatalf("reveal after CLI migration=%q err=%v", got, err)
	}
}
