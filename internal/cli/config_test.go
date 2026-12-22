package cli

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestConfigSavePermissionsAndResolution(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "config.json")
	if got := ConfigPath(func(k string) string {
		if k == "MINICLOUD_CONFIG" {
			return path
		}
		return ""
	}); got != path {
		t.Fatalf("ConfigPath=%q", got)
	}
	cfg := Config{CurrentProfile: "dev", Profiles: map[string]Profile{
		"dev": {Server: "https://cloud.example.test", Tenant: "acme", Subscription: "sub1", ClientID: "cid", AuthMethod: "pkce", ExpiresAt: time.Now().UTC().Truncate(time.Second)},
	}}
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("config mode=%o", fi.Mode().Perm())
	}
	di, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if di.Mode().Perm() != 0o700 {
		t.Fatalf("config dir mode=%o", di.Mode().Perm())
	}
	loaded, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.CurrentProfile != "dev" || loaded.Profiles["dev"].Server != "https://cloud.example.test" || loaded.Profiles["dev"].Tenant != "acme" {
		t.Fatalf("loaded=%+v", loaded)
	}
	missing, err := LoadConfig(filepath.Join(dir, "absent.json"))
	if err != nil || missing.Profiles == nil {
		t.Fatalf("missing config=%+v err=%v", missing, err)
	}
}
