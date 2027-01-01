package bootstrap

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBootstrapExternalPostgres(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("MINICLOUD_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("MINICLOUD_TEST_POSTGRES_DSN non défini")
	}
	dir := filepath.Join(t.TempDir(), "state")
	res, err := Bootstrap(context.Background(), Options{StateDir: dir, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example", DatabaseMode: "postgresql-external", DatabaseDSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	if res.DatabaseMode != "postgresql-external" || res.SetupToken == "" {
		t.Fatalf("result=%+v", res)
	}
	cfgRaw, _ := os.ReadFile(filepath.Join(dir, "bootstrap.json"))
	if strings.Contains(string(cfgRaw), dsn) || strings.Contains(string(cfgRaw), "postgres://") {
		t.Fatalf("bootstrap.json leaks DSN: %s", cfgRaw)
	}
	cfg, err := LoadConfig(dir)
	if err != nil || cfg.DatabaseMode != "postgresql-external" || cfg.DatabaseDSNFile != "database.dsn" {
		t.Fatalf("config=%+v err=%v", cfg, err)
	}
	info, err := os.Stat(filepath.Join(dir, "database.dsn"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("dsn stat=%v err=%v", info, err)
	}
	// Second bootstrap must reuse DB setup token and not print a divergent one.
	res2, err := Bootstrap(context.Background(), Options{StateDir: dir, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example", DatabaseMode: "postgresql-external"})
	if err != nil {
		t.Fatal(err)
	}
	if res2.SetupToken != res.SetupToken {
		t.Fatalf("setup token changed: %q vs %q", res2.SetupToken, res.SetupToken)
	}
}

func TestOpenControlStoreWaitsForDatabaseReadiness(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(150*time.Millisecond, cancel)
	_, _, err := openControlStore(ctx, t.TempDir(), "postgresql-external", "postgres://minicloud:minicloud@127.0.0.1:1/minicloud?sslmode=disable", "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("openControlStore err=%v want context.Canceled while waiting for database readiness", err)
	}
}
