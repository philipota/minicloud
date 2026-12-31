package sharedservices

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var sharedServiceEnvKeys = []string{
	"MINICLOUD_CHAT_BACKEND_URL",
	"MINICLOUD_CHAT_BEARER_TOKEN",
	"MINICLOUD_CHAT_BEARER_TOKEN_FILE",
	"MINICLOUD_CHAT_CA_PEM",
	"MINICLOUD_CHAT_CA_FILE",
	"MINICLOUD_CHAT_DOMAIN",
	"MINICLOUD_CHAT_PUBLIC_URL",
	"MINICLOUD_CHAT_PORTAL_URL",
	"MINICLOUD_CHAT_ADMIN_EMAIL",
	"MINICLOUD_CHAT_WEB_TARGET",
	"MINICLOUD_CHAT_EMBEDDED",
	"MINICLOUD_CHAT_RESOURCE_UID",
	"MINICLOUD_DRIVE_BACKEND_URL",
	"MINICLOUD_DRIVE_BEARER_TOKEN",
	"MINICLOUD_DRIVE_BEARER_TOKEN_FILE",
	"MINICLOUD_DRIVE_CA_PEM",
	"MINICLOUD_MEET_BACKEND_URL",
	"MINICLOUD_MEET_BEARER_TOKEN",
	"MINICLOUD_MEET_BEARER_TOKEN_FILE",
	"MINICLOUD_MEET_CA_PEM",
	"MINICLOUD_MEET_CA_FILE",
	"MINICLOUD_MEET_MAX_PARTICIPANTS",
	"MINICLOUD_MEET_DEFAULT_MAX_PARTICIPANTS",
	"MINICLOUD_MEET_DEFAULT_DURATION_MINUTES",
	"MINICLOUD_MEET_MAX_DURATION_MINUTES",
	"MINICLOUD_MEET_AUDIENCE",
	"MINICLOUD_MEET_ISSUER",
	"MINICLOUD_MEET_DOMAIN",
	"MINICLOUD_MEET_JWT_SECRET",
	"MINICLOUD_MEET_JWT_SECRET_FILE",
	"MINICLOUD_MEET_PUBLIC_URL",
	"MINICLOUD_GOTIFY_BACKEND_URL",
	"MINICLOUD_GOTIFY_CA_PEM",
	"MINICLOUD_GOTIFY_CA_FILE",
	"MINICLOUD_GOTIFY_ADMIN_USER",
	"MINICLOUD_GOTIFY_ADMIN_PASSWORD",
	"MINICLOUD_GOTIFY_ADMIN_PASSWORD_FILE",
	"MINICLOUD_GOTIFY_ADMIN_PASSWORD_SECRET",
	"MINICLOUD_GOTIFY_PUBLIC_URL",
	"MINICLOUD_NTFY_BACKEND_URL",
	"MINICLOUD_NTFY_CA_PEM",
	"MINICLOUD_NTFY_CA_FILE",
	"MINICLOUD_NTFY_ADMIN_USER",
	"MINICLOUD_NTFY_ADMIN_PASSWORD",
	"MINICLOUD_NTFY_ADMIN_PASSWORD_FILE",
	"MINICLOUD_NTFY_ADMIN_PASSWORD_SECRET",
	"MINICLOUD_NTFY_PUBLIC_URL",
	"MINICLOUD_VPN_BACKEND_URL",
	"MINICLOUD_VPN_BEARER_TOKEN",
	"MINICLOUD_VPN_BEARER_TOKEN_FILE",
	"MINICLOUD_VPN_CA_PEM",
	"MINICLOUD_VPN_ENDPOINT",
	"MINICLOUD_VPN_SERVER_PUBLIC_KEY",
	"MINICLOUD_VPN_DNS",
	"MINICLOUD_VPN_ALLOWED_IPS",
	"MINICLOUD_VPN_MAX_PEERS",
	"MINICLOUD_VPN_KEEPALIVE",
	"MINICLOUD_GIT_BACKEND_URL",
	"MINICLOUD_GIT_BEARER_TOKEN",
	"MINICLOUD_GIT_BEARER_TOKEN_FILE",
	"MINICLOUD_GIT_CA_PEM",
}

func clearSharedServiceEnv(t *testing.T) {
	t.Helper()
	for _, key := range sharedServiceEnvKeys {
		t.Setenv(key, "")
	}
}

func TestRuntimeFromEnvEmpty(t *testing.T) {
	clearSharedServiceEnv(t)
	rt, err := RuntimeFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if rt != nil {
		t.Fatalf("expected nil runtime without configuration, got %+v", rt.ServiceIDs())
	}
}

func TestRuntimeFromEnvHonorsConfiguredAdapters(t *testing.T) {
	clearSharedServiceEnv(t)
	keyPair, err := GenerateWireGuardKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINICLOUD_CHAT_BACKEND_URL", "https://chat.example.test")
	t.Setenv("MINICLOUD_CHAT_BEARER_TOKEN", "chat-env-token")
	t.Setenv("MINICLOUD_CHAT_DOMAIN", "chat.example.test")
	t.Setenv("MINICLOUD_CHAT_PUBLIC_URL", "https://chat.public.example.test")
	t.Setenv("MINICLOUD_CHAT_WEB_TARGET", "https://127.0.0.1:18092")
	t.Setenv("MINICLOUD_DRIVE_BACKEND_URL", "https://drive.example.test")
	t.Setenv("MINICLOUD_DRIVE_BEARER_TOKEN", "drive-env-token")
	t.Setenv("MINICLOUD_MEET_BACKEND_URL", "https://meet.example.test")
	t.Setenv("MINICLOUD_MEET_BEARER_TOKEN", "meet-env-token")
	t.Setenv("MINICLOUD_MEET_DOMAIN", "meet.example.test")
	t.Setenv("MINICLOUD_MEET_JWT_SECRET", "meet-env-jwt-secret")
	t.Setenv("MINICLOUD_MEET_PUBLIC_URL", "https://meet.example.test")
	t.Setenv("MINICLOUD_VPN_BACKEND_URL", "https://vpn.example.test")
	t.Setenv("MINICLOUD_VPN_BEARER_TOKEN", "vpn-env-token")
	t.Setenv("MINICLOUD_VPN_ENDPOINT", "vpn.example.test:51820")
	t.Setenv("MINICLOUD_VPN_SERVER_PUBLIC_KEY", keyPair.PublicKey)
	t.Setenv("MINICLOUD_VPN_DNS", "10.66.0.1, 1.1.1.1")
	t.Setenv("MINICLOUD_VPN_ALLOWED_IPS", "10.66.0.0/24")
	t.Setenv("MINICLOUD_VPN_MAX_PEERS", "2")
	t.Setenv("MINICLOUD_VPN_KEEPALIVE", "25")

	rt, err := RuntimeFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if rt == nil {
		t.Fatal("expected runtime from env")
	}
	ids := strings.Join(rt.ServiceIDs(), ",")
	if ids != "chat,drive,meet,vpn" {
		t.Fatalf("configured services=%q", ids)
	}
	for _, id := range []string{ServiceChat, ServiceDrive, ServiceMeet, ServiceVPN} {
		if !rt.Configured(id) {
			t.Fatalf("service %s not configured", id)
		}
	}
}

func TestRuntimeFromEnvVPNDefaultsDNSWhenUnset(t *testing.T) {
	clearSharedServiceEnv(t)
	keyPair, err := GenerateWireGuardKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINICLOUD_VPN_BACKEND_URL", "https://vpn.example.test")
	t.Setenv("MINICLOUD_VPN_ENDPOINT", "vpn.example.test:51820")
	t.Setenv("MINICLOUD_VPN_SERVER_PUBLIC_KEY", keyPair.PublicKey)
	rt, err := RuntimeFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	adapter, ok := rt.Adapter(ServiceVPN)
	if !ok {
		t.Fatal("vpn adapter missing")
	}
	vpnAdapter, ok := adapter.(*VPNAdapter)
	if !ok {
		t.Fatalf("unexpected vpn adapter type %T", adapter)
	}
	if got := strings.Join(vpnAdapter.dns, ", "); got != "1.1.1.3, 1.0.0.3, 94.140.14.15, 94.140.15.16" {
		t.Fatalf("default env vpn dns=%q", got)
	}
}

func TestRuntimeFromEnvReturnsConfigurationErrors(t *testing.T) {
	clearSharedServiceEnv(t)
	t.Setenv("MINICLOUD_MEET_DOMAIN", "meet.example.test")
	rt, err := RuntimeFromEnv()
	if err == nil {
		t.Fatal("expected invalid partial Meet configuration to fail")
	}
	if rt != nil {
		t.Fatalf("runtime should be nil on error: %+v", rt.ServiceIDs())
	}
}

func TestRuntimeFromEnvConfiguresNotifyAdaptersAndPasswordFile(t *testing.T) {
	clearSharedServiceEnv(t)
	dir := t.TempDir()
	passFile := filepath.Join(dir, "gotify.pass")
	if err := os.WriteFile(passFile, []byte("gotify-file-password\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINICLOUD_GOTIFY_BACKEND_URL", "https://gotify.example.test")
	t.Setenv("MINICLOUD_GOTIFY_ADMIN_USER", "minicloud")
	t.Setenv("MINICLOUD_GOTIFY_ADMIN_PASSWORD_FILE", passFile)
	t.Setenv("MINICLOUD_GOTIFY_PUBLIC_URL", "https://gotify.example.test")
	t.Setenv("MINICLOUD_NTFY_BACKEND_URL", "https://ntfy.example.test")
	t.Setenv("MINICLOUD_NTFY_ADMIN_USER", "minicloud-admin")
	t.Setenv("MINICLOUD_NTFY_ADMIN_PASSWORD", "ntfy-env-password")
	t.Setenv("MINICLOUD_NTFY_PUBLIC_URL", "https://ntfy.example.test")
	rt, err := RuntimeFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if rt == nil || strings.Join(rt.ServiceIDs(), ",") != "gotify,ntfy" {
		t.Fatalf("runtime=%v", rt)
	}
	gotifyAdapter, ok := rt.Adapter(ServiceGotify)
	if !ok || gotifyAdapter.(*GotifyAdapter).PublicURL() != "https://gotify.example.test" {
		t.Fatalf("gotify adapter=%+v ok=%v", gotifyAdapter, ok)
	}
}

func TestRuntimeFromEnvReadsBearerTokenAndJWTSecretFromFiles(t *testing.T) {
	clearSharedServiceEnv(t)
	dir := t.TempDir()
	chatToken := filepath.Join(dir, "chat.token")
	meetJWT := filepath.Join(dir, "meet.jwt")
	if err := os.WriteFile(chatToken, []byte("chat-file-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(meetJWT, []byte("meet-file-jwt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINICLOUD_CHAT_BACKEND_URL", "https://chat.example.test")
	t.Setenv("MINICLOUD_CHAT_BEARER_TOKEN_FILE", chatToken)
	t.Setenv("MINICLOUD_CHAT_DOMAIN", "chat.example.test")
	t.Setenv("MINICLOUD_CHAT_PUBLIC_URL", "https://chat.example.test")
	t.Setenv("MINICLOUD_MEET_BACKEND_URL", "https://meet.example.test")
	t.Setenv("MINICLOUD_MEET_JWT_SECRET_FILE", meetJWT)
	t.Setenv("MINICLOUD_MEET_DOMAIN", "meet.example.test")
	t.Setenv("MINICLOUD_MEET_PUBLIC_URL", "https://meet.example.test")

	cfg := RuntimeConfigFromEnv()
	if cfg.Chat.HTTP.BearerToken != "chat-file-token" {
		t.Fatalf("chat bearer token from file=%q", cfg.Chat.HTTP.BearerToken)
	}
	if cfg.Meet.JWTSecret != "meet-file-jwt" {
		t.Fatalf("meet jwt secret from file=%q", cfg.Meet.JWTSecret)
	}
}

func TestRuntimeRejectsPartialNotifyConfig(t *testing.T) {
	if _, err := NewRuntime(RuntimeConfig{Gotify: GotifyConfig{PublicURL: "https://gotify.example.test"}}); err == nil {
		t.Fatal("partial gotify config accepted")
	}
	if _, err := NewRuntime(RuntimeConfig{Ntfy: NtfyConfig{AdminPassword: "secret"}}); err == nil {
		t.Fatal("partial ntfy config accepted")
	}
}
