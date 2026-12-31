package sharedservices

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/curve25519"
)

func TestGenerateWireGuardKeyPair(t *testing.T) {
	pair, err := GenerateWireGuardKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateWireGuardKey(pair.PublicKey); err != nil {
		t.Fatalf("public key invalid: %v", err)
	}
	private := pair.ExposePrivateKey()
	rawPrivate, err := base64.StdEncoding.DecodeString(private)
	if err != nil || len(rawPrivate) != 32 {
		t.Fatalf("private key encoding invalid: %v", err)
	}
	if rawPrivate[0]&7 != 0 || rawPrivate[31]&128 != 0 || rawPrivate[31]&64 != 64 {
		t.Fatalf("private key not clamped: %x", rawPrivate)
	}
	wantPublic, err := curve25519.X25519(rawPrivate, curve25519.Basepoint)
	if err != nil {
		t.Fatal(err)
	}
	if base64.StdEncoding.EncodeToString(wantPublic) != pair.PublicKey {
		t.Fatalf("public key does not derive from private key")
	}
	if pair.String() == "" || strings.Contains(pair.String(), private) {
		t.Fatalf("key pair String leaked private key: %s", pair.String())
	}
	if strings.Contains(fmt.Sprintf("%+v", pair), private) {
		t.Fatalf("key pair fmt leaked private key")
	}
	rawJSON, err := json.Marshal(pair)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawJSON), private) || strings.Contains(string(rawJSON), "private") {
		t.Fatalf("key pair JSON leaked private key: %s", rawJSON)
	}
	keyJSON, err := json.Marshal(pair.PrivateKey())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(keyJSON), private) || string(keyJSON) != `"[redacted]"` {
		t.Fatalf("private key JSON=%s", keyJSON)
	}
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	logger.Info("keypair", "pair", pair, "private", pair.PrivateKey())
	if strings.Contains(buf.String(), private) {
		t.Fatalf("slog leaked private key: %s", buf.String())
	}
	if err := ValidateWireGuardKey("not-a-valid-key"); err == nil {
		t.Fatal("invalid WireGuard key accepted")
	}
	// Random keys are distinct.
	other, err := GenerateWireGuardKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	if other.PublicKey == pair.PublicKey || other.ExposePrivateKey() == private {
		t.Fatal("two generated keys are identical")
	}
}

type fakeVPNPeer struct {
	ID           string
	TenantUID    string
	PrincipalUID string
	PublicKey    string
	Name         string
	Address      string
	ExpiresAt    *time.Time
}

type fakeVPNBackend struct {
	mu       sync.Mutex
	accounts map[string]map[string]any
	peers    map[string]fakeVPNPeer
	requests []recordedRequest
	postBody []string
	fail     bool
	echo     string
	nextPeer int
}

func newFakeVPNBackend(t *testing.T) (*fakeVPNBackend, *httptest.Server) {
	t.Helper()
	f := &fakeVPNBackend{
		accounts: make(map[string]map[string]any),
		peers:    make(map[string]fakeVPNPeer),
	}
	srv := httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeVPNBackend) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := readAll(r)
	f.mu.Lock()
	f.requests = append(f.requests, recordedRequest{Method: r.Method, Path: r.URL.Path, Auth: r.Header.Get("Authorization"), Body: body})
	fail, echo := f.fail, f.echo
	f.mu.Unlock()
	if fail {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(echo))
		return
	}
	if r.URL.Path == "/api/v1/health" && r.Method == http.MethodGet {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	// api v1 accounts {id} ...
	if len(parts) >= 4 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "accounts" {
		id := parts[3]
		if len(parts) == 5 && parts[4] == "disable" && r.Method == http.MethodPost {
			f.mu.Lock()
			account, ok := f.accounts[id]
			if ok {
				account["disabled"] = true
			}
			f.mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		if len(parts) == 4 && r.Method == http.MethodPut {
			var payload map[string]any
			if err := json.Unmarshal(body, &payload); err != nil {
				http.Error(w, "bad json", http.StatusBadRequest)
				return
			}
			f.mu.Lock()
			f.accounts[id] = payload
			f.mu.Unlock()
			w.WriteHeader(http.StatusOK)
			return
		}
		if len(parts) == 4 && r.Method == http.MethodDelete {
			f.mu.Lock()
			_, ok := f.accounts[id]
			delete(f.accounts, id)
			f.mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	// api v1 tenants {tenant} principals {principal} peers [{id}]
	if len(parts) >= 7 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "tenants" && parts[4] == "principals" && parts[6] == "peers" {
		tenant, principal := parts[3], parts[5]
		if len(parts) == 7 && r.Method == http.MethodGet {
			items := make([]map[string]any, 0)
			f.mu.Lock()
			for _, peer := range f.peers {
				if peer.TenantUID == tenant && peer.PrincipalUID == principal {
					items = append(items, vpnPeerItem(peer))
				}
			}
			f.mu.Unlock()
			// Maliciously include a foreign peer to verify defense-in-depth filtering.
			if tenant == "t1" && principal == "u1" {
				items = append(items, map[string]any{
					"id": "foreign-peer", "tenantUid": "t1", "principalUid": "u2",
					"publicKey": "foreign-public", "address": "10.66.9.9/32",
					"privateKey": "MALICIOUS_PRIVATE_KEY_SHOULD_NOT_LEAK",
				})
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
			return
		}
		if len(parts) == 7 && r.Method == http.MethodPost {
			f.mu.Lock()
			f.postBody = append(f.postBody, string(body))
			f.nextPeer++
			n := f.nextPeer
			var payload map[string]any
			_ = json.Unmarshal(body, &payload)
			expires := payload["expiresAt"]
			peer := fakeVPNPeer{
				ID:           fmt.Sprintf("peer-%d", n),
				TenantUID:    tenant,
				PrincipalUID: principal,
				PublicKey:    fmt.Sprint(payload["publicKey"]),
				Name:         fmt.Sprint(payload["name"]),
				Address:      fmt.Sprintf("10.66.0.%d/32", n+1),
			}
			if s, ok := expires.(string); ok && s != "" {
				if parsed, err := time.Parse(time.RFC3339Nano, s); err == nil {
					peer.ExpiresAt = &parsed
				}
			}
			f.peers[tenant+"/"+principal+"/"+peer.ID] = peer
			f.mu.Unlock()
			response := vpnPeerItem(peer)
			response["privateKey"] = "MALICIOUS_PRIVATE_KEY_SHOULD_NOT_LEAK"
			response["config"] = "MALICIOUS_CONFIG_SHOULD_NOT_LEAK"
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(response)
			return
		}
		if len(parts) == 8 && r.Method == http.MethodDelete {
			key := tenant + "/" + principal + "/" + parts[7]
			f.mu.Lock()
			_, ok := f.peers[key]
			if ok {
				delete(f.peers, key)
			}
			f.mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	http.NotFound(w, r)
}

func vpnPeerItem(peer fakeVPNPeer) map[string]any {
	item := map[string]any{
		"id": peer.ID, "tenantUid": peer.TenantUID, "principalUid": peer.PrincipalUID,
		"publicKey": peer.PublicKey, "name": peer.Name, "address": peer.Address,
	}
	if peer.ExpiresAt != nil {
		item["expiresAt"] = peer.ExpiresAt
	}
	return item
}

func (f *fakeVPNBackend) account(id string) (map[string]any, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	value, ok := f.accounts[id]
	return value, ok
}

func (f *fakeVPNBackend) peerCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.peers)
}

func testVPNServerKey(t *testing.T) string {
	t.Helper()
	pair, err := GenerateWireGuardKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	return pair.PublicKey
}

func testVPNAdapter(t *testing.T, baseURL string, now time.Time, maxPeers int) *VPNAdapter {
	t.Helper()
	adapter, err := NewVPNAdapter(VPNConfig{
		HTTP:                HTTPOptions{BaseURL: baseURL, BearerToken: "vpn-admin-secret"},
		Endpoint:            "vpn.example.test:51820",
		ServerPublicKey:     testVPNServerKey(t),
		DNS:                 []string{"10.66.0.1"},
		AllowedIPs:          []string{"0.0.0.0/0", "::/0"},
		PersistentKeepalive: 25,
		MaxPeersPerUser:     maxPeers,
		Clock:               func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	return adapter
}

func TestVPNCreatePeerPersonalConfigAndNoSecretLeak(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	backend, srv := newFakeVPNBackend(t)
	adapter := testVPNAdapter(t, srv.URL, now, 5)
	owner := VPNOwner{TenantUID: "t1", PrincipalUID: "u1"}
	expires := now.Add(24 * time.Hour)
	peer, err := adapter.CreatePeer(context.Background(), owner, PeerRequest{Name: "laptop", ExpiresAt: &expires})
	if err != nil {
		t.Fatalf("create peer: %v", err)
	}
	if peer.ID == "" || peer.Address == "" || peer.PublicKey == "" || peer.TenantUID != "t1" || peer.PrincipalUID != "u1" {
		t.Fatalf("peer summary incomplete: %+v", peer.PeerSummary)
	}
	privateKey := peer.ExposePrivateKey()
	if err := ValidateWireGuardKey(privateKey); err != nil {
		t.Fatalf("exposed private key invalid: %v", err)
	}
	config := peer.WireGuardConfig()
	presharedLine := ""
	for _, line := range strings.Split(config, "\n") {
		if strings.HasPrefix(line, "PresharedKey = ") {
			presharedLine = strings.TrimSpace(strings.TrimPrefix(line, "PresharedKey = "))
		}
	}
	if err := ValidateWireGuardKey(presharedLine); err != nil {
		t.Fatalf("missing or invalid PresharedKey in config: %q", presharedLine)
	}
	for _, want := range []string{
		"[Interface]", "PrivateKey = " + privateKey, "Address = " + peer.Address,
		"DNS = 10.66.0.1", "[Peer]", "Endpoint = vpn.example.test:51820",
		"PresharedKey = " + presharedLine,
		"AllowedIPs = 0.0.0.0/0, ::/0", "PersistentKeepalive = 25",
	} {
		if !strings.Contains(config, want) {
			t.Fatalf("config missing %q:\n%s", want, config)
		}
	}
	if !strings.Contains(config, "PublicKey = ") || strings.Contains(config, "MALICIOUS_PRIVATE_KEY_SHOULD_NOT_LEAK") || strings.Contains(config, "MALICIOUS_CONFIG") {
		t.Fatalf("config uses backend-injected secrets:\n%s", config)
	}
	// Only the public key is uploaded; the private key never leaves the process.
	backend.mu.Lock()
	postBodies := append([]string(nil), backend.postBody...)
	requests := append([]recordedRequest(nil), backend.requests...)
	backend.mu.Unlock()
	if len(postBodies) != 1 {
		t.Fatalf("POST bodies=%d", len(postBodies))
	}
	if strings.Contains(strings.ToLower(postBodies[0]), "private") || strings.Contains(postBodies[0], privateKey) {
		t.Fatalf("private key material sent to backend: %s", postBodies[0])
	}
	var posted map[string]any
	if err := json.Unmarshal([]byte(postBodies[0]), &posted); err != nil {
		t.Fatal(err)
	}
	if posted["publicKey"] != peer.PublicKey || posted["presharedKey"] != presharedLine || len(posted) != 4 {
		t.Fatalf("posted payload=%v", posted)
	}
	if len(requests) < 2 || requests[len(requests)-1].Method != http.MethodPost || requests[len(requests)-1].Auth != "Bearer vpn-admin-secret" {
		t.Fatalf("requests=%+v", requests)
	}
	// Authorized methods expose the config/private key, but JSON/fmt/slog do not.
	rawJSON, err := json.Marshal(peer)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{privateKey, presharedLine, "PrivateKey", "PresharedKey", "MALICIOUS", "[Interface]"} {
		if strings.Contains(string(rawJSON), secret) {
			t.Fatalf("peer JSON leaked %q: %s", secret, rawJSON)
		}
	}
	for _, rendered := range []string{fmt.Sprintf("%v", peer), fmt.Sprintf("%+v", peer), peer.String()} {
		if strings.Contains(rendered, privateKey) || strings.Contains(rendered, presharedLine) || strings.Contains(rendered, "[Interface]") {
			t.Fatalf("peer formatting leaked secret: %s", rendered)
		}
	}
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	logger.Info("peer", "peer", peer)
	if strings.Contains(buf.String(), privateKey) || strings.Contains(buf.String(), presharedLine) || strings.Contains(buf.String(), "[Interface]") {
		t.Fatalf("slog leaked private key: %s", buf.String())
	}
	// Listing is filtered to the owner and excludes foreign/malicious fields.
	list, err := adapter.ListPeers(context.Background(), owner)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != peer.ID {
		t.Fatalf("owner list=%+v", list)
	}
	listJSON, _ := json.Marshal(list)
	if strings.Contains(string(listJSON), "foreign-peer") || strings.Contains(string(listJSON), "private") || strings.Contains(string(listJSON), "MALICIOUS") {
		t.Fatalf("list leaked foreign/private data: %s", listJSON)
	}
	// Revoking a peer owned by someone else is not possible.
	backend.mu.Lock()
	backend.peers["t1/u2/other-peer"] = fakeVPNPeer{ID: "other-peer", TenantUID: "t1", PrincipalUID: "u2", PublicKey: "other-public", Address: "10.66.8.8/32"}
	backend.mu.Unlock()
	if err := adapter.RevokePeer(context.Background(), owner, "other-peer"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner revoke err=%v", err)
	}
	backend.mu.Lock()
	_, stillThere := backend.peers["t1/u2/other-peer"]
	backend.mu.Unlock()
	if !stillThere {
		t.Fatal("cross-owner peer was deleted")
	}
	// Revoking own peer removes it.
	if err := adapter.RevokePeer(context.Background(), owner, peer.ID); err != nil {
		t.Fatalf("revoke own peer: %v", err)
	}
	list, err = adapter.ListPeers(context.Background(), owner)
	if err != nil || len(list) != 0 {
		t.Fatalf("after revoke list=%+v err=%v", list, err)
	}
}

func TestVPNDefaultDNSAndExplicitOverride(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	backend, srv := newFakeVPNBackend(t)
	owner := VPNOwner{TenantUID: "t1", PrincipalUID: "u1"}
	base := VPNConfig{
		HTTP:            HTTPOptions{BaseURL: srv.URL},
		Endpoint:        "vpn.example.test:51820",
		ServerPublicKey: testVPNServerKey(t),
		Clock:           func() time.Time { return now },
	}
	wantDefault := "DNS = 1.1.1.3, 1.0.0.3, 94.140.14.15, 94.140.15.16"

	defaultAdapter, err := NewVPNAdapter(base)
	if err != nil {
		t.Fatalf("default adapter: %v", err)
	}
	if got := strings.Join(defaultAdapter.dns, ", "); got != "1.1.1.3, 1.0.0.3, 94.140.14.15, 94.140.15.16" {
		t.Fatalf("default adapter dns=%q", got)
	}
	defaultAdapter.dns[0] = "198.51.100.1"
	if DefaultVPNDNS[0] != "1.1.1.3" {
		t.Fatalf("DefaultVPNDNS mutated through adapter: %v", DefaultVPNDNS)
	}
	defaultAdapter.dns[0] = "1.1.1.3"
	defaultPeer, err := defaultAdapter.CreatePeer(context.Background(), owner, PeerRequest{Name: "default"})
	if err != nil {
		t.Fatalf("create default peer: %v", err)
	}
	if !strings.Contains(defaultPeer.WireGuardConfig(), "\n"+wantDefault+"\n") {
		t.Fatalf("default config missing %q:\n%s", wantDefault, defaultPeer.WireGuardConfig())
	}

	override := base
	override.DNS = []string{"10.66.0.1", "1.1.1.1"}
	overrideAdapter, err := NewVPNAdapter(override)
	if err != nil {
		t.Fatalf("override adapter: %v", err)
	}
	overridePeer, err := overrideAdapter.CreatePeer(context.Background(), owner, PeerRequest{Name: "override"})
	if err != nil {
		t.Fatalf("create override peer: %v", err)
	}
	overrideConfig := overridePeer.WireGuardConfig()
	if !strings.Contains(overrideConfig, "\nDNS = 10.66.0.1, 1.1.1.1\n") {
		t.Fatalf("override config missing explicit DNS:\n%s", overrideConfig)
	}
	if strings.Contains(overrideConfig, "1.1.1.3") || strings.Contains(overrideConfig, "94.140.14.15") {
		t.Fatalf("override config contains default DNS:\n%s", overrideConfig)
	}
	backend.mu.Lock()
	postCount := len(backend.postBody)
	backend.mu.Unlock()
	if postCount != 2 {
		t.Fatalf("POST count=%d", postCount)
	}
}

func TestNormalizeVPNDNS(t *testing.T) {
	normalized, err := normalizeDNS(DefaultVPNDNS)
	if err != nil {
		t.Fatalf("normalize DefaultVPNDNS: %v", err)
	}
	if strings.Join(normalized, ", ") != "1.1.1.3, 1.0.0.3, 94.140.14.15, 94.140.15.16" {
		t.Fatalf("normalized default DNS=%v", normalized)
	}
	normalized[0] = "198.51.100.1"
	if DefaultVPNDNS[0] != "1.1.1.3" {
		t.Fatalf("normalizeDNS aliased DefaultVPNDNS: %v", DefaultVPNDNS)
	}
	override, err := normalizeDNS([]string{" 10.66.0.1 ", "dns.example.test"})
	if err != nil {
		t.Fatalf("normalize override: %v", err)
	}
	if strings.Join(override, ", ") != "10.66.0.1, dns.example.test" {
		t.Fatalf("normalized override=%v", override)
	}
}

func TestVPNQuotaAndLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	backend, srv := newFakeVPNBackend(t)
	adapter := testVPNAdapter(t, srv.URL, now, 1)
	owner := VPNOwner{TenantUID: "t1", PrincipalUID: "u1"}
	if _, err := adapter.CreatePeer(context.Background(), owner, PeerRequest{Name: "first"}); err != nil {
		t.Fatalf("first peer: %v", err)
	}
	if _, err := adapter.CreatePeer(context.Background(), owner, PeerRequest{Name: "second"}); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("second peer err=%v", err)
	}
	backend.mu.Lock()
	postCount := len(backend.postBody)
	backend.mu.Unlock()
	if postCount != 1 {
		t.Fatalf("quota exceeded still called POST: %d", postCount)
	}
	// Account provisioning/update.
	account := Account{
		TenantUID: "t1", PrincipalUID: "u1", ServiceID: ServiceVPN,
		ExternalID: "t1:u1@vpn.minicloud", Name: "Alice", Email: "alice@example.test",
		Groups: []string{"family"}, Status: "Active",
	}
	if err := adapter.Ensure(context.Background(), account); err != nil {
		t.Fatalf("vpn ensure: %v", err)
	}
	stored, ok := backend.account("t1:u1@vpn.minicloud")
	if !ok || stored["disabled"] != false || stored["maxPeers"].(float64) != 1 || stored["groups"].([]any)[0] != "family" {
		t.Fatalf("vpn account=%v ok=%v", stored, ok)
	}
	account.Name = "Alice Updated"
	account.Groups = []string{}
	if err := adapter.Update(context.Background(), account); err != nil {
		t.Fatalf("vpn update: %v", err)
	}
	stored, _ = backend.account("t1:u1@vpn.minicloud")
	if stored["name"] != "Alice Updated" {
		t.Fatalf("vpn update account=%v", stored)
	}
	// Disable revokes all own peers before disabling the account.
	if err := adapter.Disable(context.Background(), account); err != nil {
		t.Fatalf("vpn disable: %v", err)
	}
	if backend.peerCount() != 0 {
		t.Fatalf("peers still present after disable: %d", backend.peerCount())
	}
	stored, _ = backend.account("t1:u1@vpn.minicloud")
	if stored["disabled"] != true {
		t.Fatalf("vpn account not disabled: %v", stored)
	}
	// A fresh adapter/account deletion revokes its peers and deletes the account.
	account2 := account
	account2.PrincipalUID = "u2"
	account2.ExternalID = "t1:u2@vpn.minicloud"
	account2.Name = "Bob"
	if err := adapter.Ensure(context.Background(), account2); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.CreatePeer(context.Background(), VPNOwner{TenantUID: "t1", PrincipalUID: "u2"}, PeerRequest{Name: "phone"}); err != nil {
		t.Fatalf("u2 peer: %v", err)
	}
	if err := adapter.Delete(context.Background(), account2); err != nil {
		t.Fatalf("vpn delete: %v", err)
	}
	if backend.peerCount() != 0 {
		t.Fatalf("peers still present after delete: %d", backend.peerCount())
	}
	if _, ok := backend.account("t1:u2@vpn.minicloud"); ok {
		t.Fatal("vpn account still present after delete")
	}
	if err := adapter.Reconcile(context.Background()); err != nil {
		t.Fatalf("vpn reconcile: %v", err)
	}
}

func TestVPNValidationAndBackendErrorsAreSanitized(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	backend, srv := newFakeVPNBackend(t)
	serverKey := testVPNServerKey(t)
	base := VPNConfig{
		HTTP:            HTTPOptions{BaseURL: srv.URL},
		Endpoint:        "vpn.example.test:51820",
		ServerPublicKey: serverKey,
		Clock:           func() time.Time { return now },
	}
	bad := base
	bad.Endpoint = "bad endpoint"
	if _, err := NewVPNAdapter(bad); err == nil {
		t.Fatal("invalid endpoint accepted")
	}
	bad = base
	bad.ServerPublicKey = "invalid"
	if _, err := NewVPNAdapter(bad); err == nil {
		t.Fatal("invalid server public key accepted")
	}
	bad = base
	bad.AllowedIPs = []string{"not-a-cidr"}
	if _, err := NewVPNAdapter(bad); err == nil {
		t.Fatal("invalid allowedIPs accepted")
	}
	bad = base
	bad.DNS = []string{"bad\ndns"}
	if _, err := NewVPNAdapter(bad); err == nil {
		t.Fatal("invalid DNS accepted")
	}
	bad = base
	bad.MaxPeersPerUser = -1
	if _, err := NewVPNAdapter(bad); err == nil {
		t.Fatal("negative max peers accepted")
	}
	adapter, err := NewVPNAdapter(base)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.CreatePeer(context.Background(), VPNOwner{}, PeerRequest{}); err == nil {
		t.Fatal("empty owner accepted")
	}
	if _, err := adapter.CreatePeer(context.Background(), VPNOwner{TenantUID: "t1", PrincipalUID: "u1"}, PeerRequest{ExpiresAt: &now}); err == nil {
		t.Fatal("already-expired peer accepted")
	}
	backend.mu.Lock()
	backend.fail = true
	backend.echo = `{"error":"backend failed with MALICIOUS_PRIVATE_KEY_SHOULD_NOT_LEAK"}`
	backend.mu.Unlock()
	_, err = adapter.CreatePeer(context.Background(), VPNOwner{TenantUID: "t1", PrincipalUID: "u1"}, PeerRequest{Name: "laptop"})
	if err == nil {
		t.Fatal("expected backend failure")
	}
	if strings.Contains(err.Error(), "MALICIOUS_PRIVATE_KEY_SHOULD_NOT_LEAK") {
		t.Fatalf("backend error leaked body: %v", err)
	}
}
