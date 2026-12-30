package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/sharedservices"
)

type testVPNPeer struct {
	ID                      string
	TenantUID               string
	PrincipalUID            string
	PublicKey               string
	Name                    string
	Address                 string
	CreatedAt               time.Time
	ExpiresAt               *time.Time
	Active                  bool
	Status                  string
	LatestHandshakeAt       *time.Time
	LastHandshakeAgeSeconds *int64
	Endpoint                string
	UploadBytes             uint64
	DownloadBytes           uint64
	UploadRateBps           uint64
	DownloadRateBps         uint64
	PingMs                  *float64
}

type testVPNService struct {
	mu     sync.Mutex
	peers  map[string]testVPNPeer
	nextID int
}

func newTestVPNService(t *testing.T) (*testVPNService, *httptest.Server) {
	t.Helper()
	f := &testVPNService{peers: map[string]testVPNPeer{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/health" && r.Method == http.MethodGet {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) < 7 || parts[0] != "api" || parts[1] != "v1" || parts[2] != "tenants" || parts[4] != "principals" || parts[6] != "peers" {
			http.NotFound(w, r)
			return
		}
		tenant, principal := parts[3], parts[5]
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case len(parts) == 7 && r.Method == http.MethodGet:
			items := make([]map[string]any, 0)
			for _, peer := range f.peers {
				if peer.TenantUID == tenant && peer.PrincipalUID == principal {
					items = append(items, testVPNPeerJSON(peer))
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
		case len(parts) == 7 && r.Method == http.MethodPost:
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				http.Error(w, "bad json", http.StatusBadRequest)
				return
			}
			f.nextID++
			peer := testVPNPeer{
				ID:           fmt.Sprintf("peer-%d", f.nextID),
				TenantUID:    tenant,
				PrincipalUID: principal,
				PublicKey:    fmt.Sprint(payload["publicKey"]),
				Name:         fmt.Sprint(payload["name"]),
				Address:      fmt.Sprintf("10.66.0.%d/32", f.nextID+10),
				CreatedAt:    time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC),
			}
			if raw, ok := payload["expiresAt"].(string); ok && raw != "" {
				if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
					peer.ExpiresAt = &parsed
				}
			}
			f.peers[tenant+"/"+principal+"/"+peer.ID] = peer
			response := testVPNPeerJSON(peer)
			response["privateKey"] = "BACKEND_MALICIOUS_PRIVATE_KEY"
			response["config"] = "BACKEND_MALICIOUS_CONFIG"
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(response)
		case len(parts) == 8 && r.Method == http.MethodDelete:
			key := tenant + "/" + principal + "/" + parts[7]
			if _, ok := f.peers[key]; !ok {
				http.NotFound(w, r)
				return
			}
			delete(f.peers, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func testVPNPeerJSON(peer testVPNPeer) map[string]any {
	item := map[string]any{
		"id": peer.ID, "tenantUid": peer.TenantUID, "principalUid": peer.PrincipalUID,
		"publicKey": peer.PublicKey, "name": peer.Name, "address": peer.Address,
		"createdAt": peer.CreatedAt,
		"active":    peer.Active, "status": peer.Status,
		"uploadBytes": peer.UploadBytes, "downloadBytes": peer.DownloadBytes,
		"uploadRateBps": peer.UploadRateBps, "downloadRateBps": peer.DownloadRateBps,
	}
	if peer.ExpiresAt != nil {
		item["expiresAt"] = peer.ExpiresAt
	}
	if peer.LatestHandshakeAt != nil {
		item["latestHandshakeAt"] = peer.LatestHandshakeAt
	}
	if peer.LastHandshakeAgeSeconds != nil {
		item["lastHandshakeAgeSeconds"] = *peer.LastHandshakeAgeSeconds
	}
	if peer.Endpoint != "" {
		item["remoteEndpoint"] = peer.Endpoint
	}
	if peer.PingMs != nil {
		item["pingMs"] = *peer.PingMs
	}
	return item
}

func newTestVPNAdapter(t *testing.T, baseURL string) *sharedservices.VPNAdapter {
	t.Helper()
	keyPair, err := sharedservices.GenerateWireGuardKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	adapter, err := sharedservices.NewVPNAdapter(sharedservices.VPNConfig{
		HTTP:                sharedservices.HTTPOptions{BaseURL: baseURL, BearerToken: "vpn-admin-secret"},
		Endpoint:            "vpn.example.test:51820",
		ServerPublicKey:     keyPair.PublicKey,
		DNS:                 []string{"10.66.0.1"},
		AllowedIPs:          []string{"0.0.0.0/0", "::/0"},
		PersistentKeepalive: 25,
		MaxPeersPerUser:     1,
		Clock:               func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	return adapter
}

type vpnTestEnv struct {
	*testEnv
	fake       *testVPNService
	adapter    *sharedservices.VPNAdapter
	bobToken   string
	bobUID     string
	readerPath string
}

// wireGuardPrivateKeyFromConfig extracts the base64 private key from a rendered
// WireGuard config for tests.
func wireGuardPrivateKeyFromConfig(t *testing.T, config string) string {
	t.Helper()
	for _, line := range strings.Split(config, "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "PrivateKey = "); ok {
			return v
		}
	}
	t.Fatalf("config has no PrivateKey line: %s", config)
	return ""
}

func newVPNTestEnv(t *testing.T) *vpnTestEnv {
	t.Helper()
	e := newEnv(t)
	backend, backendSrv := newTestVPNService(t)
	adapter := newTestVPNAdapter(t, backendSrv.URL)
	e.srv.SetSharedVPNAdapter(adapter)
	st, user, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Bob VPN", "email": "bob.vpn@example.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create bob=%d %v", st, user)
	}
	bobUID := user["uid"].(string)
	if st, body, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{
		"name": "vpn-only", "permissions": []string{"shared/vpn/connect"},
	}, nil); st != 201 {
		t.Fatalf("create role=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": bobUID, "role": "vpn-only", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 201 {
		t.Fatalf("assign role=%d %v", st, body)
	}
	bobToken, _, err := e.srv.deps.Tokens.Generate(context.Background(), bobUID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return &vpnTestEnv{
		testEnv: e, fake: backend, adapter: adapter, bobToken: bobToken, bobUID: bobUID,
		readerPath: "/api/v1/tenants/acme/shared-services/vpn/peers",
	}
}

func TestSharedVPNPeerSelfServiceIsolationAndNoSecretLeak(t *testing.T) {
	env := newVPNTestEnv(t)
	peersPath := env.readerPath

	// Calling the access endpoint also lazily registers the VPN routes.
	st, access, _ := env.do("GET", "/api/v1/tenants/acme/shared-services/access", env.ownerToken, nil, nil)
	if st != 200 || !strings.Contains(mustJSON(access), `"canConnect":true`) {
		t.Fatalf("access=%d %v", st, access)
	}
	// Reader lacks shared/vpn/connect and is denied before any backend call.
	if st, body, _ := env.do("GET", peersPath, env.readerToken, nil, nil); st != 403 {
		t.Fatalf("reader peers=%d %v", st, body)
	}
	if st, body, _ := env.do("POST", peersPath, env.readerToken, map[string]any{"name": "blocked"}, nil); st != 403 {
		t.Fatalf("reader create=%d %v", st, body)
	}
	// Owner creates a personal peer; config and private key are returned only
	// in this authorized response and the dedicated config endpoint.
	st, created, _ := env.do("POST", peersPath, env.ownerToken, map[string]any{"name": "laptop"}, nil)
	if st != 201 {
		t.Fatalf("owner create=%d %v", st, created)
	}
	peerID := created["id"].(string)
	config, _ := created["config"].(string)
	if peerID == "" || !strings.HasPrefix(config, "[Interface]") {
		t.Fatalf("create response missing config: %v", created)
	}
	privateKey := wireGuardPrivateKeyFromConfig(t, config)
	if alias, _ := created["privateKey"].(string); alias != privateKey {
		t.Fatalf("create privateKey alias %q diverges from config key %q", alias, privateKey)
	}
	if err := sharedservices.ValidateWireGuardKey(privateKey); err != nil {
		t.Fatalf("invalid private key: %v", err)
	}
	if !strings.Contains(config, "PrivateKey = "+privateKey) || strings.Contains(config, "MALICIOUS") {
		t.Fatalf("invalid wireguard config: %s", config)
	}
	// Quota is enforced (1 peer per user) with no extra backend peer.
	if st, body, _ := env.do("POST", peersPath, env.ownerToken, map[string]any{"name": "second"}, nil); st != 429 {
		t.Fatalf("quota create=%d %v", st, body)
	}
	// The dedicated config endpoint serves the same config and alias to the owner.
	configPath := peersPath + "/" + peerID + "/config"
	st, configBody, _ := env.do("GET", configPath, env.ownerToken, nil, nil)
	if st != 200 || configBody["config"] != config {
		t.Fatalf("owner config=%d %v", st, configBody)
	}
	if configBody["privateKey"] != privateKey {
		t.Fatalf("config privateKey alias=%v want %q", configBody["privateKey"], privateKey)
	}
	// Listing returns only non-sensitive summaries, never private key/config.
	st, list, _ := env.do("GET", peersPath, env.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("owner list=%d %v", st, list)
	}
	items := list["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != peerID {
		t.Fatalf("owner list items=%v", list)
	}
	rawList := mustJSON(list)
	for _, forbidden := range []string{privateKey, "[Interface]", "PrivateKey", "privateKey", "config", "MALICIOUS"} {
		if strings.Contains(rawList, forbidden) {
			t.Fatalf("list leaked %q: %s", forbidden, rawList)
		}
	}
	// Another user with shared/vpn/connect cannot see, configure or revoke the
	// owner's peer.
	if st, body, _ := env.do("GET", peersPath, env.bobToken, nil, nil); st != 200 || len(body["items"].([]any)) != 0 {
		t.Fatalf("bob list=%d %v", st, body)
	}
	if st, _, _ := env.do("GET", configPath, env.bobToken, nil, nil); st != 404 {
		t.Fatalf("bob config of owner peer=%d", st)
	}
	if st, _, _ := env.do("DELETE", peersPath+"/"+peerID, env.bobToken, nil, nil); st != 404 {
		t.Fatalf("bob revoke of owner peer=%d", st)
	}
	if st, list, _ = env.do("GET", peersPath, env.ownerToken, nil, nil); st != 200 || len(list["items"].([]any)) != 1 {
		t.Fatalf("owner peer was affected by bob: %v", list)
	}
	// Bob can create and read his own peer.
	st, bobCreated, _ := env.do("POST", peersPath, env.bobToken, map[string]any{"name": "phone"}, nil)
	if st != 201 {
		t.Fatalf("bob create=%d %v", st, bobCreated)
	}
	bobPeerID := bobCreated["id"].(string)
	if st, body, _ := env.do("GET", peersPath+"/"+bobPeerID+"/config", env.bobToken, nil, nil); st != 200 || body["config"] == "" {
		t.Fatalf("bob own config=%d %v", st, body)
	}
	if st, _, _ := env.do("GET", peersPath+"/"+bobPeerID+"/config", env.ownerToken, nil, nil); st != 404 {
		t.Fatalf("owner config of bob peer=%d", st)
	}
	// Owner revokes own peer; config disappears; quota frees another peer.
	if st, _, _ := env.do("DELETE", peersPath+"/"+peerID, env.ownerToken, nil, nil); st != 204 {
		t.Fatalf("owner revoke=%d", st)
	}
	if st, _, _ := env.do("GET", configPath, env.ownerToken, nil, nil); st != 404 {
		t.Fatalf("config after revoke=%d", st)
	}
	if st, list, _ := env.do("GET", peersPath, env.ownerToken, nil, nil); st != 200 || len(list["items"].([]any)) != 0 {
		t.Fatalf("owner list after revoke=%v", list)
	}
	if st, body, _ := env.do("POST", peersPath, env.ownerToken, map[string]any{"name": "tablet"}, nil); st != 201 {
		t.Fatalf("owner recreate after revoke=%d %v", st, body)
	}
	// Audit events never contain private keys, config, room-style secrets or JWT secrets.
	rawAudit := auditRaw(t, env.testEnv)
	for _, forbidden := range []string{privateKey, "[Interface]", "PrivateKey", "vpn-admin-secret", "BACKEND_MALICIOUS"} {
		if strings.Contains(rawAudit, forbidden) {
			t.Fatalf("audit leaked %q: %s", forbidden, rawAudit)
		}
	}
	for _, action := range []string{"shared.vpn.peer.create", "shared.vpn.peer.revoke", "shared.vpn.peer.config"} {
		if !strings.Contains(rawAudit, action) {
			t.Fatalf("audit missing %s: %s", action, rawAudit)
		}
	}
}

func TestSharedVPNUsesEnvironmentConfiguration(t *testing.T) {
	e := newEnv(t)
	_, backendSrv := newTestVPNService(t)
	keyPair, err := sharedservices.GenerateWireGuardKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINICLOUD_VPN_BACKEND_URL", backendSrv.URL)
	t.Setenv("MINICLOUD_VPN_BEARER_TOKEN", "env-vpn-token")
	t.Setenv("MINICLOUD_VPN_ENDPOINT", "vpn.env.test:51820")
	t.Setenv("MINICLOUD_VPN_SERVER_PUBLIC_KEY", keyPair.PublicKey)
	t.Setenv("MINICLOUD_VPN_DNS", "10.66.0.1")
	t.Setenv("MINICLOUD_VPN_ALLOWED_IPS", "10.66.0.0/24")
	t.Setenv("MINICLOUD_VPN_MAX_PEERS", "2")
	e.srv.RegisterSharedVPNRoutes()
	path := "/api/v1/tenants/acme/shared-services/vpn/peers"
	st, body, _ := e.do("POST", path, e.ownerToken, map[string]any{"name": "env-peer"}, nil)
	if st != 201 {
		t.Fatalf("env create=%d %v", st, body)
	}
	config, _ := body["config"].(string)
	if !strings.Contains(config, "Endpoint = vpn.env.test:51820") || !strings.Contains(config, "AllowedIPs = 10.66.0.0/24") {
		t.Fatalf("env config=%q", config)
	}
}

func TestSharedVPNPeerConfigPersistsAcrossRestartAndFallback(t *testing.T) {
	env := newVPNTestEnv(t)
	peersPath := env.readerPath
	st, created, _ := env.do("POST", peersPath, env.ownerToken, map[string]any{"name": "restart-laptop"}, nil)
	if st != 201 {
		t.Fatalf("create=%d %v", st, created)
	}
	peerID := created["id"].(string)
	config := created["config"].(string)
	privateKey := wireGuardPrivateKeyFromConfig(t, config)
	configPath := peersPath + "/" + peerID + "/config"

	// Simulate a full server restart with fresh in-memory state but the same
	// persistent store and encrypted secrets service.
	srv2, err := New(Config{StateDir: t.TempDir()}, env.srv.deps)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv2.Close)
	srv2.SetSharedVPNAdapter(env.adapter)
	srv2.RegisterSharedVPNRoutes()
	ts2 := httptest.NewServer(srv2.Handler())
	t.Cleanup(ts2.Close)
	req, _ := http.NewRequest(http.MethodGet, ts2.URL+configPath, nil)
	req.Header.Set("Authorization", "Bearer "+env.ownerToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("config after restart=%d", res.StatusCode)
	}
	var restarted map[string]any
	if err := json.NewDecoder(res.Body).Decode(&restarted); err != nil {
		t.Fatal(err)
	}
	if restarted["config"] != config {
		t.Fatalf("restart config mismatch: %v", restarted)
	}
	if restarted["privateKey"] != privateKey {
		t.Fatalf("restart privateKey alias=%v want %q", restarted["privateKey"], privateKey)
	}
	// The persisted payload is encrypted and never contains plaintext material.
	secretsList := auditRaw(t, env.testEnv)
	for _, forbidden := range []string{config, privateKey} {
		if strings.Contains(secretsList, forbidden) {
			t.Fatalf("audit leaked persisted VPN material")
		}
	}

	// Revocation removes the persisted secret too.
	if st, _, _ := env.do("DELETE", peersPath+"/"+peerID, env.ownerToken, nil, nil); st != 204 {
		t.Fatalf("revoke=%d", st)
	}
	req2, _ := http.NewRequest(http.MethodGet, ts2.URL+configPath, nil)
	req2.Header.Set("Authorization", "Bearer "+env.ownerToken)
	res2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer res2.Body.Close()
	if res2.StatusCode != http.StatusNotFound {
		t.Fatalf("config after revoke and restart=%d", res2.StatusCode)
	}

	// Without the encrypted secret service, the re-fetch cannot reveal the
	// configuration and returns 404: no plaintext cache remains in process.
	fallbackEnv := newVPNTestEnv(t)
	fallbackEnv.srv.deps.Secrets = nil
	st, fallbackCreated, _ := fallbackEnv.do("POST", fallbackEnv.readerPath, fallbackEnv.ownerToken, map[string]any{"name": "fallback"}, nil)
	if st != 201 {
		t.Fatalf("fallback create=%d %v", st, fallbackCreated)
	}
	fallbackPeerID := fallbackCreated["id"].(string)
	if st, _, _ := fallbackEnv.do("GET", fallbackEnv.readerPath+"/"+fallbackPeerID+"/config", fallbackEnv.ownerToken, nil, nil); st != http.StatusNotFound {
		t.Fatalf("fallback config without secret service=%d", st)
	}
}

func TestSharedVPNListPropagatesPeerRuntimeStatus(t *testing.T) {
	env := newVPNTestEnv(t)
	path := env.readerPath
	st, created, _ := env.do("POST", path, env.ownerToken, map[string]any{"name": "status-laptop"}, nil)
	if st != 201 {
		t.Fatalf("create=%d %v", st, created)
	}
	peerID := created["id"].(string)
	handshake := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	age := int64(4)
	ping := 18.75
	env.fake.mu.Lock()
	peerKey := ""
	var peer testVPNPeer
	for key, candidate := range env.fake.peers {
		if candidate.ID == peerID {
			peerKey = key
			peer = candidate
			break
		}
	}
	if peerKey == "" {
		env.fake.mu.Unlock()
		t.Fatalf("fake peer %s not found", peerID)
	}
	peer.Active = true
	peer.Status = "active"
	peer.LatestHandshakeAt = &handshake
	peer.LastHandshakeAgeSeconds = &age
	peer.Endpoint = "198.51.100.10:51820"
	peer.UploadBytes = 1000
	peer.DownloadBytes = 2000
	peer.UploadRateBps = 10000
	peer.DownloadRateBps = 20000
	peer.PingMs = &ping
	env.fake.peers[peerKey] = peer
	env.fake.mu.Unlock()
	st, list, _ := env.do("GET", path, env.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("list=%d %v", st, list)
	}
	item := list["items"].([]any)[0].(map[string]any)
	for key, want := range map[string]any{
		"active": true, "status": "active", "remoteEndpoint": "198.51.100.10:51820",
		"uploadBytes": float64(1000), "downloadBytes": float64(2000),
		"uploadRateBps": float64(10000), "downloadRateBps": float64(20000),
		"lastHandshakeAgeSeconds": float64(4), "pingMs": 18.75,
	} {
		if item[key] != want {
			t.Fatalf("field %s=%v want %v (item=%v)", key, item[key], want, item)
		}
	}
}
