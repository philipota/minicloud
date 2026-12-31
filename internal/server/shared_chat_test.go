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

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/sharedservices"
)

func clearChatServerEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"MINICLOUD_CHAT_BACKEND_URL", "MINICLOUD_CHAT_BEARER_TOKEN", "MINICLOUD_CHAT_CA_PEM",
		"MINICLOUD_CHAT_CA_FILE", "MINICLOUD_CHAT_DOMAIN", "MINICLOUD_CHAT_PUBLIC_URL",
		"MINICLOUD_CHAT_WEB_TARGET", "MINICLOUD_CHAT_EMBEDDED", "MINICLOUD_CHAT_RESOURCE_UID",
	} {
		t.Setenv(key, "")
	}
}

type testChatBackend struct {
	mu         sync.Mutex
	puts       []map[string]any
	credential int
	portalSSO  int
}

func newTestChatBackend(t *testing.T) (*testChatBackend, *httptest.Server) {
	t.Helper()
	f := &testChatBackend{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer chat-admin-secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/v1/health" && r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/accounts/") && r.Method == http.MethodPut {
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				http.Error(w, "bad", http.StatusBadRequest)
				return
			}
			f.mu.Lock()
			f.puts = append(f.puts, payload)
			f.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/accounts/") && strings.HasSuffix(r.URL.Path, "/credential") && r.Method == http.MethodPost {
			f.mu.Lock()
			f.credential++
			password := fmt.Sprintf("chat-one-time-secret-%d", f.credential)
			f.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"password":     password,
				"websocketUrl": "wss://chat.minicloud.ar-philipot.fr/xmpp-websocket",
				"boshUrl":      "https://chat.minicloud.ar-philipot.fr/http-bind",
				"webUrl":       "https://chat.minicloud.ar-philipot.fr/",
			})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/accounts/") && strings.HasSuffix(r.URL.Path, "/portal-login") && r.Method == http.MethodPost {
			var payload struct {
				Admin bool `json:"admin"`
			}
			if r.ContentLength != 0 {
				_ = json.NewDecoder(r.Body).Decode(&payload)
			}
			f.mu.Lock()
			f.portalSSO++
			f.mu.Unlock()
			path := "/login_result"
			if payload.Admin {
				path = "/minicloud-admin"
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"url": "https://chat.minicloud.ar-philipot.fr" + path + "?code=single-use-code"})
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func newTestChatAdapter(t *testing.T, baseURL string) *sharedservices.ChatAdapter {
	t.Helper()
	adapter, err := sharedservices.NewChatAdapter(sharedservices.ChatConfig{
		HTTP:      sharedservices.HTTPOptions{BaseURL: baseURL, BearerToken: "chat-admin-secret"},
		Domain:    "chat.minicloud.ar-philipot.fr",
		PublicURL: "https://chat.minicloud.ar-philipot.fr",
	})
	if err != nil {
		t.Fatal(err)
	}
	return adapter
}

func TestSharedChatCredentialRBACRotationAndNoSecretLeak(t *testing.T) {
	clearChatServerEnv(t)
	e := newEnv(t)
	backend, backendSrv := newTestChatBackend(t)
	adapter := newTestChatAdapter(t, backendSrv.URL)
	e.srv.SetSharedChatAdapter(adapter)
	path := "/api/v1/tenants/acme/shared-services/chat/credential"

	// Reader lacks shared/chat/use: denied before any backend call.
	if st, body, _ := e.do("POST", path, e.readerToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("reader credential=%d %v", st, body)
	}
	backend.mu.Lock()
	if backend.credential != 0 || len(backend.puts) != 0 {
		t.Fatalf("backend called before RBAC denial: creds=%d puts=%d", backend.credential, len(backend.puts))
	}
	backend.mu.Unlock()

	// Unknown tenant is not found.
	if st, _, _ := e.do("POST", "/api/v1/tenants/other/shared-services/chat/credential", e.ownerToken, nil, nil); st != http.StatusNotFound {
		t.Fatalf("unknown tenant credential=%d", st)
	}

	// Service principals are not users.
	spUID, _ := domain.NewUID()
	if err := e.st.CreateServicePrincipal(t.Context(), domain.Principal{UID: spUID, Kind: "service_principal", TenantUID: e.ten.UID, Name: "bot-chat"}); err != nil {
		t.Fatal(err)
	}
	spToken, _, err := e.srv.deps.Tokens.Generate(context.Background(), spUID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if st, _, _ := e.do("POST", path, spToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("service principal credential=%d want 403", st)
	}

	// Active owner receives a one-time canonical JID/password/WebSocket URL.
	st, body, headers := e.do("POST", path, e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("owner credential=%d %v", st, body)
	}
	jid, _ := body["jid"].(string)
	password, _ := body["password"].(string)
	wsURL, _ := body["websocketUrl"].(string)
	boshURL, _ := body["boshUrl"].(string)
	webURL, _ := body["webUrl"].(string)
	username, _ := body["username"].(string)
	if password != "chat-one-time-secret-1" || jid == "" || !strings.HasSuffix(jid, "@chat.minicloud.ar-philipot.fr") ||
		strings.Contains(jid, "acme:") || username == "" {
		t.Fatalf("credential response=%v", body)
	}
	if body["localpart"] != username || body["domain"] != "chat.minicloud.ar-philipot.fr" ||
		body["server"] != "chat.minicloud.ar-philipot.fr" || body["clientPort"].(float64) != 5223 ||
		body["directTls"] != true || body["portalUrl"] != "https://chat.minicloud.ar-philipot.fr/" {
		t.Fatalf("credential client fields=%v", body)
	}
	if wsURL != "wss://chat.minicloud.ar-philipot.fr/xmpp-websocket" ||
		boshURL != "https://chat.minicloud.ar-philipot.fr/http-bind" ||
		webURL != "https://chat.minicloud.ar-philipot.fr/" {
		t.Fatalf("credential URLs=%v", body)
	}
	if headers.Get("Cache-Control") != "no-store" {
		t.Fatalf("cache control=%q", headers.Get("Cache-Control"))
	}
	backend.mu.Lock()
	if len(backend.puts) == 0 || backend.puts[len(backend.puts)-1]["jid"] != jid || backend.credential != 1 {
		t.Fatalf("backend sync/credential mismatch puts=%v creds=%d", backend.puts, backend.credential)
	}
	backend.mu.Unlock()

	// A second call rotates the password and never exposes it elsewhere.
	st, rotated, _ := e.do("POST", path, e.ownerToken, nil, nil)
	if st != http.StatusOK || rotated["password"] == password {
		t.Fatalf("rotation=%d %v", st, rotated)
	}
	st, accounts, _ := e.do("GET", "/api/v1/tenants/acme/shared-services/chat/accounts", e.ownerToken, nil, nil)
	if st != http.StatusOK || strings.Contains(mustJSON(accounts), password) || strings.Contains(mustJSON(accounts), "chat-one-time-secret") {
		t.Fatalf("accounts leaked credential=%d %v", st, accounts)
	}
	events, err := e.st.ListAudit(context.Background(), e.ten.UID, "", 200)
	if err != nil {
		t.Fatal(err)
	}
	auditRaw := mustJSON(events)
	if strings.Contains(auditRaw, password) || strings.Contains(auditRaw, "chat-one-time-secret") {
		t.Fatalf("audit leaked chat credential: %s", auditRaw)
	}
	if !strings.Contains(auditRaw, "shared.chat.credential.issue") {
		t.Fatalf("missing credential audit event: %s", auditRaw)
	}
}

func TestSharedChatSSORedirectsWithNoStoreAndEnforcesRBAC(t *testing.T) {
	clearChatServerEnv(t)
	e := newEnv(t)
	backend, backendSrv := newTestChatBackend(t)
	adapter := newTestChatAdapter(t, backendSrv.URL)
	e.srv.SetSharedChatAdapter(adapter)
	path := "/api/v1/tenants/acme/shared-services/chat/sso"

	if st, body, _ := e.do("GET", path, e.readerToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("reader chat sso=%d %v", st, body)
	}
	// A user token with shared/chat/use is needed: owner has all permissions as a user.
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+path, nil)
	req.Header.Set("Authorization", "Bearer "+e.ownerToken)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound || !strings.Contains(res.Header.Get("Location"), "/login_result?code=single-use-code") {
		t.Fatalf("owner chat sso=%d location=%q", res.StatusCode, res.Header.Get("Location"))
	}
	if res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("chat sso headers cache=%q referrer=%q", res.Header.Get("Cache-Control"), res.Header.Get("Referrer-Policy"))
	}
	backend.mu.Lock()
	if backend.portalSSO != 1 {
		backend.mu.Unlock()
		t.Fatalf("portal SSO backend calls=%d", backend.portalSSO)
	}
	backend.mu.Unlock()

	// The admin entry point uses the admin landing bridge, never the same path
	// as the standard user portal SSO.
	adminPath := "/api/v1/tenants/acme/shared-services/chat/admin"
	req, _ = http.NewRequest(http.MethodGet, e.ts.URL+adminPath, nil)
	req.Header.Set("Authorization", "Bearer "+e.ownerToken)
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound || !strings.Contains(res.Header.Get("Location"), "/minicloud-admin?code=single-use-code") {
		t.Fatalf("owner chat admin=%d location=%q", res.StatusCode, res.Header.Get("Location"))
	}
	if res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("chat admin headers cache=%q referrer=%q", res.Header.Get("Cache-Control"), res.Header.Get("Referrer-Policy"))
	}
	backend.mu.Lock()
	if backend.portalSSO != 2 {
		backend.mu.Unlock()
		t.Fatalf("portal SSO/admin backend calls=%d", backend.portalSSO)
	}
	backend.mu.Unlock()
}

func TestSharedChatMeReturnsOnlyOwnMetadataWithoutIssuingCredential(t *testing.T) {
	clearChatServerEnv(t)
	e := newEnv(t)
	backend, backendSrv := newTestChatBackend(t)
	adapter := newTestChatAdapter(t, backendSrv.URL)
	e.srv.SetSharedChatAdapter(adapter)
	path := "/api/v1/tenants/acme/shared-services/chat/me"

	// RBAC / principal / tenant checks happen before any backend credential call.
	if st, _, _ := e.do("GET", path, "", nil, nil); st != http.StatusUnauthorized {
		t.Fatalf("anonymous chat me=%d", st)
	}
	if st, _, _ := e.do("GET", path, e.readerToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("reader chat me=%d", st)
	}
	if st, _, _ := e.do("GET", "/api/v1/tenants/other/shared-services/chat/me", e.ownerToken, nil, nil); st != http.StatusNotFound {
		t.Fatalf("other tenant chat me=%d", st)
	}
	spToken := createServiceToken(t, e, "chat-meta-bot", "owner")
	if st, _, _ := e.do("GET", path, spToken, nil, nil); st != http.StatusForbidden {
		t.Fatalf("service principal chat me=%d", st)
	}

	st, own, headers := e.do("GET", path, e.ownerToken, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("owner chat me=%d %v", st, own)
	}
	rawOwn := mustJSON(own)
	if strings.Contains(rawOwn, `"password"`) || strings.Contains(rawOwn, "chat-one-time-secret") {
		t.Fatalf("chat me leaked secret: %s", rawOwn)
	}
	if headers.Get("Cache-Control") != "no-store" || headers.Get("Pragma") != "no-cache" {
		t.Fatalf("chat me headers cache=%q pragma=%q", headers.Get("Cache-Control"), headers.Get("Pragma"))
	}
	ownerJID, _ := own["jid"].(string)
	if ownerJID == "" || !strings.HasSuffix(ownerJID, "@chat.minicloud.ar-philipot.fr") ||
		own["domain"] != "chat.minicloud.ar-philipot.fr" || own["server"] != "chat.minicloud.ar-philipot.fr" ||
		own["clientPort"].(float64) != 5223 || own["directTls"] != true ||
		own["websocketUrl"] != "wss://chat.minicloud.ar-philipot.fr/xmpp-websocket" ||
		own["boshUrl"] != "https://chat.minicloud.ar-philipot.fr/http-bind" ||
		own["portalUrl"] != "https://chat.minicloud.ar-philipot.fr/" ||
		own["webUrl"] != "https://chat.minicloud.ar-philipot.fr/" ||
		own["status"] == "" {
		t.Fatalf("chat me metadata=%v", own)
	}

	// A second user with shared/chat/use only sees their own JID; a query
	// selector cannot target another user's metadata.
	st, created, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Alice Chat Meta", "email": "alice.chat.meta@example.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create chat user=%d %v", st, created)
	}
	aliceUID, _ := created["uid"].(string)
	if st, body, _ := e.do("POST", "/api/v1/roles", e.ownerToken, map[string]any{
		"name": "chat-meta-user", "permissions": []string{"shared/chat/use"},
	}, nil); st != 201 && st != 409 {
		t.Fatalf("create chat role=%d %v", st, body)
	}
	if st, body, _ := e.do("POST", "/api/v1/tenants/acme/roleAssignments", e.ownerToken, map[string]string{
		"principalUid": aliceUID, "role": "chat-meta-user", "scopeType": "tenant", "scopeUid": e.ten.UID,
	}, nil); st != 201 {
		t.Fatalf("assign chat role=%d %v", st, body)
	}
	aliceToken, _, err := e.srv.deps.Tokens.Generate(t.Context(), aliceUID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st, alice, _ := e.do("GET", path+"?principalUid="+e.ownerToken, aliceToken, nil, nil)
	if st != http.StatusOK || alice["principalUid"] != aliceUID {
		t.Fatalf("alice chat me=%d %v", st, alice)
	}
	aliceJID, _ := alice["jid"].(string)
	if aliceJID == "" || aliceJID == ownerJID || strings.Contains(aliceJID, "acme:") {
		t.Fatalf("alice jid=%q owner jid=%q", aliceJID, ownerJID)
	}

	// Metadata derivation never issues/rotates a credential or calls the
	// backend credential endpoint.
	backend.mu.Lock()
	credentials, puts := backend.credential, len(backend.puts)
	backend.mu.Unlock()
	if credentials != 0 || puts != 0 {
		t.Fatalf("chat me issued credential/backend calls: credentials=%d puts=%d", credentials, puts)
	}
}

func TestSharedChatCredentialRequiresConfigurationAndActiveUser(t *testing.T) {
	clearChatServerEnv(t)
	e := newEnv(t)
	path := "/api/v1/tenants/acme/shared-services/chat/credential"
	if st, body, _ := e.do("POST", path, e.ownerToken, nil, nil); st != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured credential=%d %v", st, body)
	}
	// Disabled user token is rejected by authentication.
	st, user, _ := e.do("POST", "/api/v1/tenants/acme/directory/users", e.ownerToken, map[string]any{
		"name": "Disabled Chat", "email": "disabled.chat@example.test", "password": "password123",
	}, nil)
	if st != 201 {
		t.Fatalf("create user=%d %v", st, user)
	}
	uid := user["uid"].(string)
	userToken, _, err := e.srv.deps.Tokens.Generate(context.Background(), uid, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if st, _, _ := e.do("PATCH", "/api/v1/tenants/acme/directory/users/"+uid, e.ownerToken, map[string]any{"disabled": true}, nil); st != 200 {
		t.Fatal("disable user")
	}
	if st, _, _ := e.do("POST", path, userToken, nil, nil); st != http.StatusUnauthorized {
		t.Fatalf("disabled user credential=%d want 401", st)
	}
}

func TestSharedChatHostRoutesToWebPodOrPortal(t *testing.T) {
	clearChatServerEnv(t)
	e := newEnv(t)
	e.srv.cfg.PublicURL = "https://minicloud.example.test"

	// Without a Chat adapter the vanity host keeps the portal redirect.
	req := httptest.NewRequest(http.MethodGet, "http://chat.minicloud.example.test/", nil)
	req.Host = "chat.minicloud.example.test"
	rec := httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "/platform/services?service=chat") {
		t.Fatalf("unconfigured chat host=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "chat-web:%s:%s", r.URL.Path, r.Host)
	}))
	defer target.Close()
	adapter, err := sharedservices.NewChatAdapter(sharedservices.ChatConfig{
		HTTP:      sharedservices.HTTPOptions{BaseURL: "http://127.0.0.1:1"},
		Domain:    "chat.minicloud.example.test",
		PublicURL: "https://chat.minicloud.example.test",
		WebTarget: target.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.srv.SetSharedChatAdapter(adapter)
	if got := e.srv.SharedChatWebTarget(); got != target.URL {
		t.Fatalf("web target=%q", got)
	}
	req = httptest.NewRequest(http.MethodPost, "http://chat.minicloud.example.test/http-bind", strings.NewReader("<body/>"))
	req.Host = "chat.minicloud.example.test"
	rec = httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "chat-web:/http-bind:chat.minicloud.example.test" {
		t.Fatalf("configured chat host=%d body=%q", rec.Code, rec.Body.String())
	}

	// Snikket groups/share hosts also route to the web pod with Host preserved.
	for _, host := range []string{"groups.chat.minicloud.example.test", "share.chat.minicloud.example.test"} {
		req = httptest.NewRequest(http.MethodGet, "http://"+host+"/", nil)
		req.Host = host
		rec = httptest.NewRecorder()
		e.srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "chat-web:/:"+host {
			t.Fatalf("configured %s=%d body=%q", host, rec.Code, rec.Body.String())
		}
	}

	// Meet keeps redirecting to the portal even when Chat is configured.
	req = httptest.NewRequest(http.MethodGet, "http://meet.minicloud.example.test/", nil)
	req.Host = "meet.minicloud.example.test"
	rec = httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "service=meet") {
		t.Fatalf("meet host=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}

	// Configured Chat without a web target no longer redirects to the portal.
	adapterNoTarget, err := sharedservices.NewChatAdapter(sharedservices.ChatConfig{
		HTTP:      sharedservices.HTTPOptions{BaseURL: "http://127.0.0.1:1"},
		Domain:    "chat.minicloud.example.test",
		PublicURL: "https://chat.minicloud.example.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	e.srv.SetSharedChatAdapter(adapterNoTarget)
	req = httptest.NewRequest(http.MethodGet, "http://chat.minicloud.example.test/", nil)
	req.Host = "chat.minicloud.example.test"
	rec = httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(rec, req)
	if rec.Code == http.StatusFound || strings.Contains(rec.Header().Get("Location"), "/platform/services") {
		t.Fatalf("configured chat without target still redirected: %d %q", rec.Code, rec.Header().Get("Location"))
	}
}
