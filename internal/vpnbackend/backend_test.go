package vpnbackend

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordedCommand struct {
	name string
	args []string
}

type fakeRunner struct {
	mu         sync.Mutex
	commands   []recordedCommand
	showPeers  string
	showDump   string
	pingOut    string
	defaultOut string
	failPrefix string
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.commands = append(f.commands, recordedCommand{name: name, args: append([]string(nil), args...)})
	joined := name + " " + strings.Join(args, " ")
	if f.failPrefix != "" && strings.HasPrefix(joined, f.failPrefix) {
		return []byte("simulated failure"), os.ErrInvalid
	}
	if name == "wg" && len(args) == 3 && args[0] == "show" && args[2] == "peers" {
		return []byte(f.showPeers), nil
	}
	if name == "wg" && len(args) == 3 && args[0] == "show" && args[2] == "dump" {
		return []byte(f.showDump), nil
	}
	if name == "ping" {
		if f.pingOut != "" {
			return []byte(f.pingOut), nil
		}
		return []byte("ping unavailable"), os.ErrInvalid
	}
	if name == "iptables" {
		for _, arg := range args {
			if arg == "-C" {
				return []byte("rule does not exist"), os.ErrInvalid
			}
		}
	}
	if name == "ip" && len(args) >= 3 && args[0] == "-4" && args[1] == "route" && args[2] == "show" {
		if f.defaultOut != "" {
			return []byte(f.defaultOut), nil
		}
		return []byte("default via 192.168.1.1 dev bridge0 metric 425\n"), nil
	}
	return nil, nil
}

func (f *fakeRunner) hasCommand(want ...string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, recorded := range f.commands {
		if recorded.name != want[0] {
			continue
		}
		if len(recorded.args) != len(want)-1 {
			continue
		}
		match := true
		for i := range recorded.args {
			if recorded.args[i] != want[i+1] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func testConfig(t *testing.T, runner *fakeRunner) Config {
	t.Helper()
	dataDir := t.TempDir()
	return Config{
		ListenAddr:     "127.0.0.1:0",
		Token:          "vpn-test-token",
		DataDir:        dataDir,
		StateFile:      filepath.Join(dataDir, defaultStateFile),
		PrivateKeyFile: filepath.Join(dataDir, defaultPrivateKey),
		Interface:      "wg0",
		ListenPort:     51820,
		AddressCIDR:    "10.8.0.1/24",
		NAT:            false,
		Runner:         runner,
		Clock:          func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) },
	}
}

func newRunningBackend(t *testing.T, runner *fakeRunner, cfg Config) *Backend {
	t.Helper()
	backend, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := backend.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	return backend
}

func request(t *testing.T, handler http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func generateTestPublicKey(t *testing.T) string {
	t.Helper()
	private, err := GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	public, err := PublicKeyFromPrivate(private)
	if err != nil {
		t.Fatal(err)
	}
	return public
}

func TestAuthAndHealth(t *testing.T) {
	runner := &fakeRunner{}
	backend := newRunningBackend(t, runner, testConfig(t, runner))
	handler := backend.Handler()

	if rec := request(t, handler, http.MethodGet, "/api/v1/health", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated health=%d want 401", rec.Code)
	}
	if rec := request(t, handler, http.MethodGet, "/api/v1/health", "wrong", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token health=%d want 401", rec.Code)
	}
	rec := request(t, handler, http.MethodGet, "/api/v1/health", "vpn-test-token", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ok") {
		t.Fatalf("health=%d %s", rec.Code, rec.Body.String())
	}
	if rec := request(t, handler, http.MethodPost, "/api/v1/health", "vpn-test-token", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST health=%d want 405", rec.Code)
	}
}

func TestPeerLifecycleIsolationAndCommands(t *testing.T) {
	runner := &fakeRunner{}
	backend := newRunningBackend(t, runner, testConfig(t, runner))
	handler := backend.Handler()
	ownerA := "/api/v1/tenants/t1/principals/u1/peers"
	ownerB := "/api/v1/tenants/t1/principals/u2/peers"
	publicA := generateTestPublicKey(t)

	rec := request(t, handler, http.MethodPost, ownerA, "vpn-test-token", map[string]any{"name": "laptop", "publicKey": publicA})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create=%d %s", rec.Code, rec.Body.String())
	}
	rawBody := rec.Body.String()
	for _, forbidden := range []string{"privateKey", "presharedKey", "config"} {
		if strings.Contains(rawBody, forbidden) {
			t.Fatalf("create response leaked %q: %s", forbidden, rawBody)
		}
	}
	var created peerWire
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.Address != "10.8.0.2/32" || created.PublicKey != publicA || created.TenantUID != "t1" || created.PrincipalUID != "u1" {
		t.Fatalf("created peer=%+v", created)
	}
	if !runner.hasCommand("wg", "set", "wg0", "peer", publicA, "allowed-ips", "10.8.0.2/32") {
		t.Fatalf("missing wg set command: %+v", runner.commands)
	}

	publicA2 := generateTestPublicKey(t)
	rec = request(t, handler, http.MethodPost, ownerA, "vpn-test-token", map[string]any{"name": "phone", "publicKey": publicA2})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create2=%d %s", rec.Code, rec.Body.String())
	}
	var created2 peerWire
	_ = json.Unmarshal(rec.Body.Bytes(), &created2)
	if created2.Address != "10.8.0.3/32" {
		t.Fatalf("second address=%q want 10.8.0.3/32", created2.Address)
	}

	// Duplicate public key is rejected.
	if rec := request(t, handler, http.MethodPost, ownerB, "vpn-test-token", map[string]any{"publicKey": publicA}); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate key=%d want 409", rec.Code)
	}
	// Invalid input is rejected without touching the interface.
	if rec := request(t, handler, http.MethodPost, ownerB, "vpn-test-token", map[string]any{"publicKey": "not-a-key"}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid key=%d want 422", rec.Code)
	}
	if rec := request(t, handler, http.MethodPost, ownerB, "vpn-test-token", map[string]any{"publicKey": generateTestPublicKey(t), "expiresAt": time.Date(2026, 12, 29, 11, 0, 0, 0, time.UTC)}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("past expiry=%d want 422", rec.Code)
	}
	if rec := request(t, handler, http.MethodPost, ownerB, "vpn-test-token", map[string]any{"publicKey": generateTestPublicKey(t), "name": "bad\nname"}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad name=%d want 422", rec.Code)
	}

	// Another owner sees nothing and cannot revoke someone else's peer.
	rec = request(t, handler, http.MethodGet, ownerB, "vpn-test-token", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("ownerB list=%d %s", rec.Code, rec.Body.String())
	}
	rec = request(t, handler, http.MethodDelete, ownerB+"/"+created.ID, "vpn-test-token", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("foreign revoke=%d want 404", rec.Code)
	}
	rec = request(t, handler, http.MethodGet, ownerA, "vpn-test-token", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("ownerA list=%d", rec.Code)
	}
	var list struct {
		Items []peerWire `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Items) != 2 {
		t.Fatalf("ownerA items=%d want 2", len(list.Items))
	}
	rec = request(t, handler, http.MethodDelete, ownerA+"/"+created.ID, "vpn-test-token", nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("revoke=%d %s", rec.Code, rec.Body.String())
	}
	if !runner.hasCommand("wg", "set", "wg0", "peer", publicA, "remove") {
		t.Fatalf("missing wg remove command: %+v", runner.commands)
	}
	rec = request(t, handler, http.MethodDelete, ownerA+"/"+created.ID, "vpn-test-token", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("revoke twice=%d want 404", rec.Code)
	}
}

func TestPersistenceReloadAndExpiration(t *testing.T) {
	runner := &fakeRunner{}
	cfg := testConfig(t, runner)
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	cfg.Clock = func() time.Time { return now }
	backend := newRunningBackend(t, runner, cfg)
	handler := backend.Handler()
	path := "/api/v1/tenants/t1/principals/u1/peers"
	public := generateTestPublicKey(t)
	expiry := now.Add(time.Hour)
	rec := request(t, handler, http.MethodPost, path, cfg.Token, map[string]any{"name": "temp", "publicKey": public, "expiresAt": expiry})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create=%d %s", rec.Code, rec.Body.String())
	}
	if info, err := os.Stat(cfg.StateFile); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("state file mode=%v err=%v", info, err)
	}
	if info, err := os.Stat(cfg.PrivateKeyFile); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("private key mode=%v err=%v", info, err)
	}

	runner2 := &fakeRunner{}
	cfg2 := cfg
	cfg2.Runner = runner2
	reloaded, err := New(cfg2)
	if err != nil {
		t.Fatal(err)
	}
	if err := reloaded.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !runner2.hasCommand("wg", "set", "wg0", "peer", public, "allowed-ips", "10.8.0.2/32") {
		t.Fatalf("reloaded backend did not sync persisted peer: %+v", runner2.commands)
	}
	rec = request(t, reloaded.Handler(), http.MethodGet, path, cfg.Token, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), public) {
		t.Fatalf("reloaded list=%d %s", rec.Code, rec.Body.String())
	}

	now = expiry.Add(time.Second)
	if err := reloaded.Cleanup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !runner2.hasCommand("wg", "set", "wg0", "peer", public, "remove") {
		t.Fatalf("expired peer was not removed from WireGuard")
	}
	rec = request(t, reloaded.Handler(), http.MethodGet, path, cfg.Token, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("after expiry list=%d %s", rec.Code, rec.Body.String())
	}
}

func TestAccountsDisableRevokesPeersAndEnforcesQuota(t *testing.T) {
	runner := &fakeRunner{}
	cfg := testConfig(t, runner)
	backend := newRunningBackend(t, runner, cfg)
	handler := backend.Handler()
	accountPath := "/api/v1/accounts/t1%3Aalice%40vpn.minicloud"
	peersPath := "/api/v1/tenants/t1/principals/alice/peers"
	account := map[string]any{
		"serviceId": "vpn", "externalId": "t1:alice@vpn.minicloud",
		"tenantUid": "t1", "principalUid": "alice",
		"name": "Alice", "email": "alice@example.test", "roles": []string{}, "groups": []string{},
		"disabled": false, "maxPeers": 1,
	}
	if rec := request(t, handler, http.MethodPut, accountPath, cfg.Token, account); rec.Code != http.StatusNoContent {
		t.Fatalf("put account=%d %s", rec.Code, rec.Body.String())
	}
	public1 := generateTestPublicKey(t)
	rec := request(t, handler, http.MethodPost, peersPath, cfg.Token, map[string]any{"name": "first", "publicKey": public1})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create first=%d %s", rec.Code, rec.Body.String())
	}
	rec = request(t, handler, http.MethodPost, peersPath, cfg.Token, map[string]any{"name": "second", "publicKey": generateTestPublicKey(t)})
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("quota create=%d want 429 %s", rec.Code, rec.Body.String())
	}
	if rec := request(t, handler, http.MethodPost, accountPath+"/disable", cfg.Token, map[string]any{"disabled": true}); rec.Code != http.StatusNoContent {
		t.Fatalf("disable=%d %s", rec.Code, rec.Body.String())
	}
	if !runner.hasCommand("wg", "set", "wg0", "peer", public1, "remove") {
		t.Fatalf("disable did not revoke peer")
	}
	rec = request(t, handler, http.MethodGet, peersPath, cfg.Token, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("after disable list=%d %s", rec.Code, rec.Body.String())
	}
	rec = request(t, handler, http.MethodPost, peersPath, cfg.Token, map[string]any{"publicKey": generateTestPublicKey(t)})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("disabled create=%d want 403", rec.Code)
	}
	account["disabled"] = false
	if rec := request(t, handler, http.MethodPut, accountPath, cfg.Token, account); rec.Code != http.StatusNoContent {
		t.Fatalf("re-enable=%d %s", rec.Code, rec.Body.String())
	}
	public2 := generateTestPublicKey(t)
	if rec := request(t, handler, http.MethodPost, peersPath, cfg.Token, map[string]any{"publicKey": public2}); rec.Code != http.StatusCreated {
		t.Fatalf("create after re-enable=%d %s", rec.Code, rec.Body.String())
	}
	if rec := request(t, handler, http.MethodDelete, accountPath, cfg.Token, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete account=%d %s", rec.Code, rec.Body.String())
	}
	if !runner.hasCommand("wg", "set", "wg0", "peer", public2, "remove") {
		t.Fatalf("delete account did not revoke peer")
	}
	// Disabling an unknown account is idempotent.
	if rec := request(t, handler, http.MethodPost, "/api/v1/accounts/unknown/disable", cfg.Token, map[string]any{"disabled": true}); rec.Code != http.StatusNoContent {
		t.Fatalf("disable unknown=%d", rec.Code)
	}
}

func TestNATRulesAndLegacyPresharedKey(t *testing.T) {
	runner := &fakeRunner{}
	cfg := testConfig(t, runner)
	cfg.NAT = true
	legacyPrivate, err := GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.DataDir, defaultPrivateKey), []byte(legacyPrivate+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pub := generateTestPublicKey(t)
	pskPrivate, _ := GeneratePrivateKey()
	pskPub, _ := PublicKeyFromPrivate(pskPrivate)
	state := stateData{
		Accounts: map[string]Account{},
		Peers: []Peer{{
			ID: "legacy-1", TenantUID: "t1", PrincipalUID: "u1",
			PublicKey: pub, Name: "legacy", Address: "10.8.0.2/32",
			CreatedAt:    time.Date(2026, 9, 6, 9, 34, 20, 0, time.UTC),
			PresharedKey: pskPub,
		}},
	}
	raw, _ := json.Marshal(state)
	if err := os.WriteFile(filepath.Join(cfg.DataDir, defaultStateFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	backend := newRunningBackend(t, runner, cfg)
	if backend.ServerPublicKey() != mustPublic(t, legacyPrivate) {
		t.Fatalf("server public key mismatch")
	}
	if !runner.hasCommand("iptables", "-t", "nat", "-A", "POSTROUTING", "-s", "10.8.0.0/24", "-o", "bridge0", "-j", "MASQUERADE") {
		t.Fatalf("missing NAT rule: %+v", runner.commands)
	}
	if !runner.hasCommand("iptables", "-A", "FORWARD", "-i", "wg0", "-j", "ACCEPT") {
		t.Fatalf("missing forward rule: %+v", runner.commands)
	}
	foundPSK := false
	runner.mu.Lock()
	for _, cmd := range runner.commands {
		if cmd.name == "wg" && strings.Join(cmd.args, " ") == "set wg0 peer "+pub+" allowed-ips 10.8.0.2/32 preshared-key "+cmd.args[len(cmd.args)-1] && strings.Contains(strings.Join(cmd.args, " "), "preshared-key") {
			foundPSK = true
			if _, err := os.Stat(cmd.args[len(cmd.args)-1]); !os.IsNotExist(err) {
				t.Fatalf("temporary PSK file still exists: %s", cmd.args[len(cmd.args)-1])
			}
		}
	}
	runner.mu.Unlock()
	if !foundPSK {
		t.Fatalf("legacy peer was not applied with its preshared key: %+v", runner.commands)
	}
}

func mustPublic(t *testing.T, private string) string {
	t.Helper()
	public, err := PublicKeyFromPrivate(private)
	if err != nil {
		t.Fatal(err)
	}
	return public
}

func TestConfigFromEnvRequiresTokenAndParsesOptions(t *testing.T) {
	t.Setenv("VPN_BACKEND_TOKEN", "")
	t.Setenv("VPN_BACKEND_TOKEN_FILE", "")
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("missing backend token accepted")
	}
	t.Setenv("VPN_BACKEND_TOKEN", "secret-token")
	t.Setenv("VPN_BACKEND_LISTEN", "127.0.0.1:18090")
	t.Setenv("VPN_WG_INTERFACE", "wg7")
	t.Setenv("VPN_WG_LISTEN_PORT", "51820")
	t.Setenv("VPN_WG_ADDRESS", "10.8.0.1/24")
	t.Setenv("VPN_WG_NAT", "true")
	t.Setenv("VPN_WG_IPTABLES", "iptables-nft")
	cfg, err := ConfigFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Token != "secret-token" || cfg.Interface != "wg7" || cfg.IPTables != "iptables-nft" || !cfg.NAT || cfg.DataDir != "/data" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestPeerListReportsWireGuardStatusRatesAndPing(t *testing.T) {
	runner := &fakeRunner{}
	cfg := testConfig(t, runner)
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	cfg.Clock = func() time.Time { return now }
	backend := newRunningBackend(t, runner, cfg)
	handler := backend.Handler()
	path := "/api/v1/tenants/t1/principals/u1/peers"
	public := generateTestPublicKey(t)
	rec := request(t, handler, http.MethodPost, path, cfg.Token, map[string]any{"name": "laptop", "publicKey": public})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create=%d %s", rec.Code, rec.Body.String())
	}
	runner.mu.Lock()
	runner.showDump = "server-pub\tserver-priv\t51820\toff\n" +
		public + "\t(none)\t198.51.100.10:51820\t10.8.0.2/32\t" + strconv.FormatInt(now.Unix(), 10) + "\t1000\t2000\toff\n"
	runner.pingOut = "64 bytes from 10.8.0.2: seq=0 ttl=64 time=12.5 ms\n"
	runner.mu.Unlock()

	rec = request(t, handler, http.MethodGet, path, cfg.Token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list=%d %s", rec.Code, rec.Body.String())
	}
	var list struct {
		Items []peerWire `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("items=%+v", list.Items)
	}
	peer := list.Items[0]
	if !peer.Active || peer.Status != "active" || peer.RemoteEndpoint != "198.51.100.10:51820" {
		t.Fatalf("active status=%+v", peer)
	}
	if peer.LatestHandshakeAt == nil || !peer.LatestHandshakeAt.Equal(now) || peer.LastHandshakeAgeSeconds == nil || *peer.LastHandshakeAgeSeconds != 0 {
		t.Fatalf("handshake fields=%+v", peer)
	}
	if peer.UploadBytes != 1000 || peer.DownloadBytes != 2000 {
		t.Fatalf("totals=%+v", peer)
	}
	if peer.PingMs == nil || *peer.PingMs != 12.5 {
		t.Fatalf("ping=%v", peer.PingMs)
	}
	// A second sample two seconds later computes upload/download bitrates.
	now = now.Add(2 * time.Second)
	runner.mu.Lock()
	runner.showDump = "server-pub\tserver-priv\t51820\toff\n" +
		public + "\t(none)\t198.51.100.10:51820\t10.8.0.2/32\t" + strconv.FormatInt(now.Unix(), 10) + "\t3500\t7000\toff\n"
	runner.mu.Unlock()
	rec = request(t, handler, http.MethodGet, path, cfg.Token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("second list=%d %s", rec.Code, rec.Body.String())
	}
	list.Items = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	peer = list.Items[0]
	if peer.UploadRateBps != 10000 || peer.DownloadRateBps != 20000 {
		t.Fatalf("rate fields upload=%d download=%d", peer.UploadRateBps, peer.DownloadRateBps)
	}
	// An old handshake marks the peer idle even if its totals are unchanged.
	now = now.Add(10 * time.Minute)
	runner.mu.Lock()
	runner.showDump = "server-pub\tserver-priv\t51820\toff\n" +
		public + "\t(none)\t(none)\t10.8.0.2/32\t" + strconv.FormatInt(now.Add(-5*time.Minute).Unix(), 10) + "\t3500\t7000\toff\n"
	runner.mu.Unlock()
	rec = request(t, handler, http.MethodGet, path, cfg.Token, nil)
	list.Items = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if peer = list.Items[0]; peer.Active || peer.Status != "idle" || peer.RemoteEndpoint != "" || peer.PingMs != nil {
		t.Fatalf("idle status=%+v", peer)
	}
	// Failed handshake attempts can populate WireGuard counters/endpoint while
	// latest-handshake stays at zero. They must not be reported as usage.
	now = now.Add(2 * time.Second)
	runner.mu.Lock()
	runner.showDump = "server-pub\tserver-priv\t51820\toff\n" +
		public + "\t(none)\t198.51.100.20:4242\t10.8.0.2/32\t0\t4096\t2048\toff\n"
	runner.mu.Unlock()
	rec = request(t, handler, http.MethodGet, path, cfg.Token, nil)
	list.Items = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if peer = list.Items[0]; peer.Active || peer.Status != "never" || peer.RemoteEndpoint != "" || peer.UploadBytes != 0 || peer.DownloadBytes != 0 || peer.UploadRateBps != 0 || peer.DownloadRateBps != 0 || peer.LatestHandshakeAt != nil || peer.PingMs != nil {
		t.Fatalf("never-connected status leaked failed-handshake stats: %+v", peer)
	}
}

func TestCreatePeerAppliesPresharedKey(t *testing.T) {
	runner := &fakeRunner{}
	cfg := testConfig(t, runner)
	backend := newRunningBackend(t, runner, cfg)
	server := httptest.NewServer(backend.Handler())
	defer server.Close()
	pub := generateTestPublicKey(t)
	pskPriv, _ := GeneratePrivateKey()
	pskPub, _ := PublicKeyFromPrivate(pskPriv)
	ownerPath := "/api/v1/tenants/t1/principals/u1/peers"
	rec := request(t, backend.Handler(), http.MethodPost, ownerPath, cfg.Token, map[string]any{
		"publicKey": pub, "name": "quantum", "presharedKey": pskPub,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create with psk status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out peerWire
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rec.Body.String(), pskPub) || strings.Contains(rec.Body.String(), "presharedKey") {
		t.Fatalf("create response leaked preshared key")
	}
	found := false
	runner.mu.Lock()
	for _, cmd := range runner.commands {
		joined := strings.Join(cmd.args, " ")
		if cmd.name == "wg" && strings.HasPrefix(joined, "set wg0 peer "+pub+" allowed-ips ") && strings.Contains(joined, " preshared-key ") {
			found = true
		}
	}
	runner.mu.Unlock()
	if !found {
		t.Fatalf("wg set did not apply preshared-key: %+v", runner.commands)
	}
}
