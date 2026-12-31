package chatbackend

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/chatjid"
)

type fakeSnikketUser struct {
	Username    string
	Password    string
	Role        string
	DisplayName string
	Enabled     bool
}

type fakeSnikket struct {
	t          *testing.T
	mu         sync.Mutex
	users      map[string]*fakeSnikketUser
	invites    map[string]map[string]any
	groups     map[string]string
	members    map[string]map[string]bool
	invoices   []map[string]any
	resets     []string
	nextID     int
	bearer     string
	clientID   string
	clientPass string
	ssoToken   string
	ssoLinks   []map[string]any
	port       string

	failListGroups   bool
	failCreateGroup  bool
	failAddMember    bool
	failRemoveMember bool
}

func newFakeSnikket(t *testing.T) (*fakeSnikket, *httptest.Server) {
	t.Helper()
	f := &fakeSnikket{
		t: t, users: map[string]*fakeSnikketUser{}, invites: map[string]map[string]any{},
		groups: map[string]string{}, members: map[string]map[string]bool{},
		bearer: "snikket-admin-token", clientID: "portal-client", clientPass: "portal-secret", ssoToken: "portal-sso-secret",
	}
	srv := httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeSnikket) seedAdmin(username, password string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.users[username] = &fakeSnikketUser{Username: username, Password: password, Role: "prosody:admin", Enabled: true}
}

func (f *fakeSnikket) authenticate(username, password string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	user := f.users[username]
	return user != nil && user.Enabled && user.Password == password
}

func (f *fakeSnikket) handle(w http.ResponseWriter, r *http.Request) {
	if r.Host != "chat.minicloud.ar-philipot.fr" {
		f.t.Errorf("unexpected Host header %q", r.Host)
	}
	path := r.URL.Path
	if path == "/auth/time" {
		_, _ = w.Write([]byte("1"))
		return
	}
	if path == "/portal_login/client" && r.Method == http.MethodPost {
		_ = json.NewEncoder(w).Encode(map[string]string{"client_id": f.clientID, "client_secret": f.clientPass})
		return
	}
	if path == "/minicloud_sso/login" && r.Method == http.MethodPost {
		if r.Header.Get("Authorization") != "Bearer "+f.ssoToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.ssoLinks = append(f.ssoLinks, body)
		username, _ := body["jid"].(string)
		if idx := strings.IndexByte(username, '@'); idx > 0 {
			username = username[:idx]
		}
		user := f.users[username]
		valid := user != nil && user.Enabled
		f.mu.Unlock()
		if !valid {
			http.Error(w, "unknown", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"url": "https://chat.minicloud.ar-philipot.fr/login_result?code=sso-code-1"})
		return
	}
	if path == "/oauth2/token" && r.Method == http.MethodPost {
		id, pass, ok := r.BasicAuth()
		if !ok || id != f.clientID || pass != f.clientPass {
			http.Error(w, "bad client", http.StatusUnauthorized)
			return
		}
		_ = r.ParseForm()
		username := r.Form.Get("username")
		password := r.Form.Get("password")
		f.mu.Lock()
		user := f.users[username]
		valid := user != nil && user.Enabled && user.Password == password && strings.Contains(user.Role, "admin")
		f.mu.Unlock()
		if !valid {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": f.bearer, "token_type": "bearer", "expires_in": 3600})
		return
	}
	if path == "/register_api/register" && r.Method == http.MethodPost {
		var body struct {
			Username string `json:"username"`
			Password string `json:"password"`
			Token    string `json:"token"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		defer f.mu.Unlock()
		invite, ok := f.invites[body.Token]
		if !ok && !strings.HasPrefix(body.Token, "cli-") {
			http.Error(w, "bad invite", http.StatusNotFound)
			return
		}
		roles := []string{"prosody:registered"}
		if strings.HasPrefix(body.Token, "cli-") {
			roles = []string{"prosody:admin"}
		} else if raw, ok := invite["roles"].([]any); ok && len(raw) > 0 {
			roles = roles[:0]
			for _, r := range raw {
				if s, ok := r.(string); ok {
					roles = append(roles, s)
				}
			}
		}
		user := f.users[body.Username]
		if user == nil {
			user = &fakeSnikketUser{Username: body.Username, Role: roles[0], Enabled: true}
			f.users[body.Username] = user
		}
		user.Password = body.Password
		if !strings.HasPrefix(body.Token, "cli-") && len(roles) > 0 {
			user.Role = roles[0]
		}
		delete(f.invites, body.Token)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"jid": body.Username + "@chat.minicloud.ar-philipot.fr"})
		return
	}
	if path == "/host_status_check" && r.Method == http.MethodGet {
		_, _ = w.Write([]byte("ok"))
		return
	}
	if strings.HasPrefix(path, "/admin_api/") {
		if r.Header.Get("Authorization") != "Bearer "+f.bearer {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		f.handleAdmin(w, r, strings.TrimPrefix(path, "/admin_api/"))
		return
	}
	http.NotFound(w, r)
}

func (f *fakeSnikket) handleAdmin(w http.ResponseWriter, r *http.Request, rest string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case rest == "users" || strings.HasPrefix(rest, "users/"):
		parts := strings.Split(strings.Trim(rest, "/"), "/")
		if len(parts) == 2 {
			localpart, _ := url.PathUnescape(parts[1])
			switch r.Method {
			case http.MethodGet:
				user := f.users[localpart]
				if user == nil {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte(`{"error":{"condition":"user-not-found"}}`))
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"username": user.Username, "enabled": user.Enabled, "role": user.Role, "display_name": user.DisplayName,
				})
				return
			case http.MethodPut:
				var body struct {
					Username    string `json:"username"`
					Role        string `json:"role"`
					DisplayName string `json:"display_name"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				user := f.users[localpart]
				if user == nil {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				if body.Role != "" {
					user.Role = body.Role
				}
				if body.DisplayName != "" {
					user.DisplayName = body.DisplayName
				}
				return
			case http.MethodPatch:
				var body struct {
					Enabled *bool `json:"enabled"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				user := f.users[localpart]
				if user == nil {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				if body.Enabled != nil {
					user.Enabled = *body.Enabled
				}
				return
			case http.MethodDelete:
				if f.users[localpart] == nil {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				delete(f.users, localpart)
				return
			}
		}
	case rest == "invites/account" && r.Method == http.MethodPost:
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.nextID++
		token := fmt.Sprintf("invite-%d", f.nextID)
		f.invites[token] = body
		f.invoices = append(f.invoices, body)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": token, "token": token})
		return
	case rest == "invites/reset" && r.Method == http.MethodPost:
		var body struct {
			Username string `json:"username"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if f.users[body.Username] == nil {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"condition":"user-not-found"}}`))
			return
		}
		f.nextID++
		token := fmt.Sprintf("reset-%d", f.nextID)
		f.invites[token] = map[string]any{}
		f.resets = append(f.resets, body.Username)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": token, "token": token})
		return
	case rest == "groups":
		if r.Method == http.MethodGet {
			if f.failListGroups {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":{"condition":"injected-list-groups"}}`))
				return
			}
			out := make([]map[string]string, 0, len(f.groups))
			for id, name := range f.groups {
				out = append(out, map[string]string{"id": id, "name": name})
			}
			_ = json.NewEncoder(w).Encode(out)
			return
		}
		if r.Method == http.MethodPost {
			var body struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if f.failCreateGroup {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":{"condition":"injected-create-group"}}`))
				return
			}
			f.nextID++
			id := fmt.Sprintf("group-%d", f.nextID)
			f.groups[id] = body.Name
			if f.members[id] == nil {
				f.members[id] = map[string]bool{}
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"id": id, "name": body.Name})
			return
		}
	case strings.HasPrefix(rest, "groups/"):
		parts := strings.Split(strings.Trim(rest, "/"), "/")
		if len(parts) == 4 && parts[2] == "members" {
			groupID := parts[1]
			member, _ := url.PathUnescape(parts[3])
			if f.members[groupID] == nil {
				f.members[groupID] = map[string]bool{}
			}
			if r.Method == http.MethodPut {
				if f.failAddMember {
					w.WriteHeader(http.StatusInternalServerError)
					_, _ = w.Write([]byte(`{"error":{"condition":"injected-add-member"}}`))
					return
				}
				f.members[groupID][member] = true
				return
			}
			if r.Method == http.MethodDelete {
				if f.failRemoveMember {
					w.WriteHeader(http.StatusInternalServerError)
					_, _ = w.Write([]byte(`{"error":{"condition":"injected-remove-member"}}`))
					return
				}
				delete(f.members[groupID], member)
				return
			}
		}
	}
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(`{"error":{"condition":"not-found"}}`))
}

type fakeRunner struct {
	mu    sync.Mutex
	calls [][]string
	url   string
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entry := append([]string{name}, args...)
	f.calls = append(f.calls, entry)
	if len(args) >= 2 && args[0] == "shell" && strings.Contains(strings.Join(args, " "), "create_account") {
		return []byte("| " + f.url + "\n"), nil
	}
	return []byte("| ok\n"), nil
}

func testBackendConfig(t *testing.T, serverURL string, runner CommandRunner) Config {
	t.Helper()
	dir := t.TempDir()
	return Config{
		ListenAddr:     "127.0.0.1:0",
		Token:          "chat-control-token",
		SSOToken:       "portal-sso-secret",
		ProsodyURL:     serverURL,
		AdminUsername:  "minicloud-admin",
		AdminPassword:  "service-admin-secret",
		ProsodyctlPath: "/usr/bin/prosodyctl",
		DataDir:        dir,
		StateFile:      filepath.Join(dir, "state.json"),
		Domain:         "chat.minicloud.ar-philipot.fr",
		PublicURL:      "https://chat.minicloud.ar-philipot.fr",
		Clock:          func() time.Time { return time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC) },
		Runner:         runner,
	}
}

func newTestBackend(t *testing.T, fake *fakeSnikket, serverURL string, runner CommandRunner) *Backend {
	t.Helper()
	backend, err := New(testBackendConfig(t, serverURL, runner))
	if err != nil {
		t.Fatal(err)
	}
	_ = fake
	return backend
}

func chatRequest(t *testing.T, handler http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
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

func accountPayload(externalID string) map[string]any {
	return map[string]any{
		"serviceId":    "chat",
		"externalId":   externalID,
		"tenantUid":    "t1",
		"principalUid": "u1",
		"name":         "Alice",
		"email":        "alice@example.test",
		"groups":       []string{"admins", "family"},
		"roles":        []string{"prosody:registered"},
		"disabled":     false,
	}
}

func TestSnikketProvisioningLifecycleCredentialAndDeletion(t *testing.T) {
	fake, srv := newFakeSnikket(t)
	fake.port = srv.URL
	fake.seedAdmin("minicloud-admin", "service-admin-secret")
	runner := &fakeRunner{url: "https://chat.minicloud.ar-philipot.fr/invite/cli-invite-1/"}
	backend := newTestBackend(t, fake, srv.URL, runner)
	handler := backend.Handler()

	if rec := chatRequest(t, handler, http.MethodGet, "/api/v1/health", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth health=%d", rec.Code)
	}
	rec := chatRequest(t, handler, http.MethodGet, "/api/v1/health", "chat-control-token", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"snikket":"ok"`) {
		t.Fatalf("health=%d %s", rec.Code, rec.Body.String())
	}

	const externalID = "t1:alice@chat.minicloud"
	initial := accountPayload(externalID)
	initial["roles"] = []string{"prosody:admin"}
	rec = chatRequest(t, handler, http.MethodPut, "/api/v1/accounts/"+url.PathEscape(externalID), "chat-control-token", initial)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("put=%d %s", rec.Code, rec.Body.String())
	}
	expectedJID, _ := chatjid.CanonicalJID(externalID, "chat.minicloud.ar-philipot.fr")
	localpart, _, _ := strings.Cut(expectedJID, "@")
	fake.mu.Lock()
	user := fake.users[localpart]
	if user == nil || !user.Enabled || user.Role != "prosody:admin" {
		fake.mu.Unlock()
		t.Fatalf("Snikket user=%+v", user)
	}
	if len(fake.invoices) != 1 {
		fake.mu.Unlock()
		t.Fatalf("invites=%v", fake.invoices)
	}
	invite := fake.invoices[0]
	roles, _ := invite["roles"].([]any)
	if len(roles) != 1 || roles[0] != "prosody:admin" {
		fake.mu.Unlock()
		t.Fatalf("invite roles=%v", roles)
	}
	groupIDs, _ := invite["groups"].([]any)
	if len(groupIDs) != 2 {
		fake.mu.Unlock()
		t.Fatalf("invite groups=%v", groupIDs)
	}
	if len(fake.groups) != 2 {
		fake.mu.Unlock()
		t.Fatalf("Snikket groups=%v", fake.groups)
	}
	memberOfGroup := false
	for _, members := range fake.members {
		if members[localpart] {
			memberOfGroup = true
		}
	}
	fake.mu.Unlock()
	if !memberOfGroup {
		t.Fatal("Snikket group membership not synchronized")
	}

	// State contains metadata only, never a password.
	stateRaw, err := os.ReadFile(backend.cfg.StateFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stateRaw), "service-admin-secret") || strings.Contains(string(stateRaw), "password") {
		t.Fatalf("state leaked credential material: %s", stateRaw)
	}
	info, _ := os.Stat(backend.cfg.StateFile)
	if info == nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("state mode=%v", info)
	}

	// Credential rotates the Snikket password through invite/reset and returns
	// the one-time application password plus client fields.
	rec = chatRequest(t, handler, http.MethodPost, "/api/v1/accounts/"+url.PathEscape(externalID)+"/credential", "chat-control-token", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("credential=%d %s", rec.Code, rec.Body.String())
	}
	var first Credential
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	if first.JID != expectedJID || first.Password == "" || len(first.Password) < 32 ||
		first.Server != "chat.minicloud.ar-philipot.fr" || first.ClientPort != 5223 || !first.DirectTLS ||
		first.PortalURL != "https://chat.minicloud.ar-philipot.fr/" ||
		first.WebSocketURL != "wss://chat.minicloud.ar-philipot.fr/xmpp-websocket" ||
		first.BOSHURL != "https://chat.minicloud.ar-philipot.fr/http-bind" {
		t.Fatalf("credential=%+v", first)
	}
	if !fake.authenticate(localpart, first.Password) {
		t.Fatal("issued password does not authenticate against Snikket")
	}
	rec = chatRequest(t, handler, http.MethodPost, "/api/v1/accounts/"+url.PathEscape(externalID)+"/credential", "chat-control-token", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("rotate=%d %s", rec.Code, rec.Body.String())
	}
	var second Credential
	_ = json.Unmarshal(rec.Body.Bytes(), &second)
	if second.Password == first.Password || !fake.authenticate(localpart, second.Password) || fake.authenticate(localpart, first.Password) {
		t.Fatal("credential rotation did not invalidate the old password")
	}

	// Disable is immediate and blocks credential issuance.
	if rec := chatRequest(t, handler, http.MethodPost, "/api/v1/accounts/"+url.PathEscape(externalID)+"/disable", "chat-control-token", map[string]bool{"disabled": true}); rec.Code != http.StatusNoContent {
		t.Fatalf("disable=%d %s", rec.Code, rec.Body.String())
	}
	fake.mu.Lock()
	disabled := !fake.users[localpart].Enabled
	fake.mu.Unlock()
	if !disabled {
		t.Fatal("Snikket user not disabled")
	}
	if rec := chatRequest(t, handler, http.MethodPost, "/api/v1/accounts/"+url.PathEscape(externalID)+"/credential", "chat-control-token", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("disabled credential=%d want 403", rec.Code)
	}
	// Re-enable and downgrade role by updating the MiniCloud account.
	payload := accountPayload(externalID)
	payload["groups"] = []string{}
	payload["roles"] = []string{"prosody:registered"}
	if rec := chatRequest(t, handler, http.MethodPut, "/api/v1/accounts/"+url.PathEscape(externalID), "chat-control-token", payload); rec.Code != http.StatusNoContent {
		t.Fatalf("reactivate=%d %s", rec.Code, rec.Body.String())
	}
	fake.mu.Lock()
	user = fake.users[localpart]
	fake.mu.Unlock()
	if user == nil || !user.Enabled || user.Role != "prosody:registered" {
		t.Fatalf("updated Snikket user=%+v", user)
	}
	// Delete removes the Snikket account and is idempotent.
	if rec := chatRequest(t, handler, http.MethodDelete, "/api/v1/accounts/"+url.PathEscape(externalID), "chat-control-token", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete=%d", rec.Code)
	}
	if rec := chatRequest(t, handler, http.MethodDelete, "/api/v1/accounts/"+url.PathEscape(externalID), "chat-control-token", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("idempotent delete=%d", rec.Code)
	}
	fake.mu.Lock()
	_, stillExists := fake.users[localpart]
	fake.mu.Unlock()
	if stillExists {
		t.Fatal("Snikket user still present after delete")
	}
	if rec := chatRequest(t, handler, http.MethodPost, "/api/v1/accounts/"+url.PathEscape(externalID)+"/credential", "chat-control-token", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted credential=%d want 404", rec.Code)
	}
}

func TestSnikketRoleMappingUsesExplicitRBACRoleNotGroupNames(t *testing.T) {
	fake, srv := newFakeSnikket(t)
	fake.seedAdmin("minicloud-admin", "service-admin-secret")
	runner := &fakeRunner{url: "https://chat.minicloud.ar-philipot.fr/invite/cli-invite/"}
	backend := newTestBackend(t, fake, srv.URL, runner)
	handler := backend.Handler()

	const adminExt = "t1:owner-no-admins-group@chat.minicloud"
	adminPayload := accountPayload(adminExt)
	adminPayload["groups"] = []string{"family"}
	adminPayload["roles"] = []string{"prosody:admin"}
	if rec := chatRequest(t, handler, http.MethodPut, "/api/v1/accounts/"+url.PathEscape(adminExt), "chat-control-token", adminPayload); rec.Code != http.StatusNoContent {
		t.Fatalf("admin put=%d %s", rec.Code, rec.Body.String())
	}
	adminJID, _ := chatjid.CanonicalJID(adminExt, "chat.minicloud.ar-philipot.fr")
	adminLocal, _, _ := strings.Cut(adminJID, "@")

	const nonAdminExt = "t1:member-of-admins-group@chat.minicloud"
	nonAdminPayload := accountPayload(nonAdminExt)
	nonAdminPayload["groups"] = []string{"admins"}
	nonAdminPayload["roles"] = []string{"prosody:registered"}
	if rec := chatRequest(t, handler, http.MethodPut, "/api/v1/accounts/"+url.PathEscape(nonAdminExt), "chat-control-token", nonAdminPayload); rec.Code != http.StatusNoContent {
		t.Fatalf("non-admin put=%d %s", rec.Code, rec.Body.String())
	}
	nonAdminJID, _ := chatjid.CanonicalJID(nonAdminExt, "chat.minicloud.ar-philipot.fr")
	nonAdminLocal, _, _ := strings.Cut(nonAdminJID, "@")

	fake.mu.Lock()
	adminRole := fake.users[adminLocal].Role
	nonAdminRole := fake.users[nonAdminLocal].Role
	fake.mu.Unlock()
	if adminRole != "prosody:admin" {
		t.Fatalf("explicit prosody:admin role mapped to %q", adminRole)
	}
	if nonAdminRole != "prosody:registered" {
		t.Fatalf("admins group without admin role mapped to %q", nonAdminRole)
	}
}

func TestGroupSyncFailuresPropagateAndKeepPersistedState(t *testing.T) {
	fake, srv := newFakeSnikket(t)
	fake.seedAdmin("minicloud-admin", "service-admin-secret")
	runner := &fakeRunner{url: "https://chat.minicloud.ar-philipot.fr/invite/cli-invite/"}
	backend := newTestBackend(t, fake, srv.URL, runner)
	handler := backend.Handler()
	const externalID = "t1:alice@chat.minicloud"
	escaped := url.PathEscape(externalID)
	jid, _ := chatjid.CanonicalJID(externalID, "chat.minicloud.ar-philipot.fr")
	localpart, _, _ := strings.Cut(jid, "@")

	groupID := func(name string) string {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		for id, groupName := range fake.groups {
			if groupName == name {
				return id
			}
		}
		return ""
	}
	groupMember := func(name string) bool {
		id := groupID(name)
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return fake.members[id][localpart]
	}
	put := func(groups []string) int {
		payload := accountPayload(externalID)
		payload["groups"] = groups
		return chatRequest(t, handler, http.MethodPut, "/api/v1/accounts/"+escaped, "chat-control-token", payload).Code
	}
	stateGroups := func() []string {
		backend.mu.Lock()
		defer backend.mu.Unlock()
		return append([]string(nil), backend.state.Accounts[externalID].SnikketGroupIDs...)
	}

	if code := put([]string{"family"}); code != http.StatusNoContent {
		t.Fatalf("initial put=%d", code)
	}
	familyID := groupID("family")
	if familyID == "" || !groupMember("family") {
		t.Fatal("initial family group not synchronized")
	}
	if got := stateGroups(); len(got) != 1 || got[0] != familyID {
		t.Fatalf("initial persisted group IDs=%v want [%s]", got, familyID)
	}

	// listGroups failure must fail the update without removing or recording
	// memberships.
	fake.mu.Lock()
	fake.failListGroups = true
	fake.mu.Unlock()
	if code := put([]string{"family", "work"}); code == http.StatusNoContent {
		t.Fatal("listGroups failure was swallowed")
	}
	if got := stateGroups(); len(got) != 1 || got[0] != familyID {
		t.Fatalf("listGroups failure changed persisted group IDs=%v", got)
	}
	if !groupMember("family") || groupID("work") != "" {
		t.Fatal("listGroups failure altered memberships/groups")
	}
	fake.mu.Lock()
	fake.failListGroups = false
	fake.mu.Unlock()
	if code := put([]string{"family", "work"}); code != http.StatusNoContent {
		t.Fatalf("retry after listGroups failure=%d", code)
	}
	if !groupMember("work") || len(stateGroups()) != 2 {
		t.Fatalf("retry did not synchronize work: membership=%v ids=%v", groupMember("work"), stateGroups())
	}

	// createGroup failure must fail the update and leave state untouched.
	fake.mu.Lock()
	fake.failCreateGroup = true
	fake.mu.Unlock()
	if code := put([]string{"family", "work", "new-group"}); code == http.StatusNoContent {
		t.Fatal("createGroup failure was swallowed")
	}
	if got := stateGroups(); len(got) != 2 {
		t.Fatalf("createGroup failure changed persisted IDs=%v", got)
	}
	fake.mu.Lock()
	fake.failCreateGroup = false
	fake.mu.Unlock()
	if code := put([]string{"family", "work", "new-group"}); code != http.StatusNoContent {
		t.Fatalf("retry after createGroup failure=%d", code)
	}
	if !groupMember("new-group") || len(stateGroups()) != 3 {
		t.Fatalf("retry did not create/sync new-group: membership=%v ids=%v", groupMember("new-group"), stateGroups())
	}

	// addGroupMember failure must stop before removals and retain the old state
	// so a later reconciliation retries without losing existing memberships.
	fake.mu.Lock()
	fake.failAddMember = true
	fake.mu.Unlock()
	if code := put([]string{"family", "new-add"}); code == http.StatusNoContent {
		t.Fatal("addGroupMember failure was swallowed")
	}
	if got := stateGroups(); len(got) != 3 {
		t.Fatalf("add failure persisted partial IDs=%v", got)
	}
	if !groupMember("family") || !groupMember("work") || !groupMember("new-group") {
		t.Fatal("add failure removed existing memberships")
	}
	fake.mu.Lock()
	fake.failAddMember = false
	fake.mu.Unlock()
	if code := put([]string{"family", "new-add"}); code != http.StatusNoContent {
		t.Fatalf("retry after add failure=%d", code)
	}
	if !groupMember("new-add") || !groupMember("family") || groupMember("work") || groupMember("new-group") {
		t.Fatal("retry did not reconcile adds/removals")
	}

	// removeGroupMember failure must fail the update and retain old IDs.
	fake.mu.Lock()
	fake.failRemoveMember = true
	fake.mu.Unlock()
	if code := put([]string{"family"}); code == http.StatusNoContent {
		t.Fatal("removeGroupMember failure was swallowed")
	}
	if got := stateGroups(); len(got) != 2 {
		t.Fatalf("remove failure persisted partial IDs=%v", got)
	}
	if !groupMember("new-add") {
		t.Fatal("remove failure partially removed membership")
	}
	fake.mu.Lock()
	fake.failRemoveMember = false
	fake.mu.Unlock()
	if code := put([]string{"family"}); code != http.StatusNoContent {
		t.Fatalf("retry after remove failure=%d", code)
	}
	if groupMember("new-add") || len(stateGroups()) != 1 {
		t.Fatalf("retry did not remove membership: member=%v ids=%v", groupMember("new-add"), stateGroups())
	}
}

func TestPortalLoginSSOIssuesOneTimeLinkAndRejectsDisabledAccount(t *testing.T) {
	fake, srv := newFakeSnikket(t)
	fake.seedAdmin("minicloud-admin", "service-admin-secret")
	runner := &fakeRunner{url: "https://chat.minicloud.ar-philipot.fr/invite/cli-invite/"}
	backend := newTestBackend(t, fake, srv.URL, runner)
	handler := backend.Handler()
	const externalID = "t1:sso-user@chat.minicloud"
	payload := accountPayload(externalID)
	payload["groups"] = []string{}
	if rec := chatRequest(t, handler, http.MethodPut, "/api/v1/accounts/"+url.PathEscape(externalID), "chat-control-token", payload); rec.Code != http.StatusNoContent {
		t.Fatalf("put=%d %s", rec.Code, rec.Body.String())
	}
	rec := chatRequest(t, handler, http.MethodPost, "/api/v1/accounts/"+url.PathEscape(externalID)+"/portal-login", "chat-control-token", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "login_result?code=sso-code-1") {
		t.Fatalf("portal login=%d %s", rec.Code, rec.Body.String())
	}
	fake.mu.Lock()
	if len(fake.ssoLinks) != 1 || !strings.HasSuffix(fmt.Sprint(fake.ssoLinks[0]["jid"]), "@chat.minicloud.ar-philipot.fr") || fake.ssoLinks[0]["role"] != "prosody:registered" {
		fake.mu.Unlock()
		t.Fatalf("sso links=%v", fake.ssoLinks)
	}
	fake.mu.Unlock()
	if rec := chatRequest(t, handler, http.MethodPost, "/api/v1/accounts/"+url.PathEscape(externalID)+"/disable", "chat-control-token", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("disable=%d %s", rec.Code, rec.Body.String())
	}
	if rec := chatRequest(t, handler, http.MethodPost, "/api/v1/accounts/"+url.PathEscape(externalID)+"/portal-login", "chat-control-token", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("disabled portal login=%d %s", rec.Code, rec.Body.String())
	}
}

func TestPortalAdminLoginUsesAdminRoleAndAdminLandingBridge(t *testing.T) {
	fake, srv := newFakeSnikket(t)
	fake.seedAdmin("minicloud-admin", "service-admin-secret")
	runner := &fakeRunner{url: "https://chat.minicloud.ar-philipot.fr/invite/cli-invite/"}
	backend := newTestBackend(t, fake, srv.URL, runner)
	handler := backend.Handler()
	const externalID = "t1:admin-sso@chat.minicloud"
	payload := accountPayload(externalID)
	payload["groups"] = []string{}
	payload["roles"] = []string{"prosody:registered"}
	if rec := chatRequest(t, handler, http.MethodPut, "/api/v1/accounts/"+url.PathEscape(externalID), "chat-control-token", payload); rec.Code != http.StatusNoContent {
		t.Fatalf("put=%d %s", rec.Code, rec.Body.String())
	}
	rec := chatRequest(t, handler, http.MethodPost, "/api/v1/accounts/"+url.PathEscape(externalID)+"/portal-login", "chat-control-token", map[string]any{"admin": true})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "/minicloud-admin?code=sso-code-1") {
		t.Fatalf("admin portal login=%d %s", rec.Code, rec.Body.String())
	}
	fake.mu.Lock()
	if len(fake.ssoLinks) != 1 || fake.ssoLinks[0]["role"] != "prosody:admin" ||
		!strings.HasSuffix(fmt.Sprint(fake.ssoLinks[0]["jid"]), "@chat.minicloud.ar-philipot.fr") {
		fake.mu.Unlock()
		t.Fatalf("admin sso links=%v", fake.ssoLinks)
	}
	fake.mu.Unlock()
}

func TestSnikketAdminBootstrapViaOfficialInviteFlow(t *testing.T) {
	fake, srv := newFakeSnikket(t)
	runner := &fakeRunner{url: "https://chat.minicloud.ar-philipot.fr/invite/cli-bootstrap/"}
	backend := newTestBackend(t, fake, srv.URL, runner)
	const externalID = "t2:bob@chat.minicloud"
	payload := accountPayload(externalID)
	payload["groups"] = []string{}
	payload["tenantUid"] = "t2"
	payload["principalUid"] = "u2"
	if rec := chatRequest(t, backend.Handler(), http.MethodPut, "/api/v1/accounts/"+url.PathEscape(externalID), "chat-control-token", payload); rec.Code != http.StatusNoContent {
		t.Fatalf("put=%d %s", rec.Code, rec.Body.String())
	}
	fake.mu.Lock()
	admin := fake.users["minicloud-admin"]
	fake.mu.Unlock()
	if admin == nil || admin.Role != "prosody:admin" || admin.Password != "service-admin-secret" {
		t.Fatalf("bootstrapped admin=%+v", admin)
	}
	runner.mu.Lock()
	called := len(runner.calls) > 0
	runner.mu.Unlock()
	if !called {
		t.Fatal("prosodyctl bootstrap was not invoked")
	}
}

func TestBackendValidationAndStateReload(t *testing.T) {
	fake, srv := newFakeSnikket(t)
	fake.seedAdmin("minicloud-admin", "service-admin-secret")
	runner := &fakeRunner{url: "https://chat.minicloud.ar-philipot.fr/invite/cli-invite/"}
	cfg := testBackendConfig(t, srv.URL, runner)
	backend, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	const externalID = "tenant-2:bob smith@chat.minicloud"
	payload := accountPayload(externalID)
	payload["groups"] = []string{}
	payload["tenantUid"] = "tenant-2"
	payload["principalUid"] = "u2"
	escapedID := url.PathEscape(externalID)
	if rec := chatRequest(t, backend.Handler(), http.MethodPut, "/api/v1/accounts/"+escapedID, cfg.Token, payload); rec.Code != http.StatusNoContent {
		t.Fatalf("put=%d %s", rec.Code, rec.Body.String())
	}
	rec := chatRequest(t, backend.Handler(), http.MethodPost, "/api/v1/accounts/"+escapedID+"/credential", cfg.Token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("credential=%d %s", rec.Code, rec.Body.String())
	}
	var cred Credential
	_ = json.Unmarshal(rec.Body.Bytes(), &cred)
	if !fake.authenticate(cred.Localpart, cred.Password) {
		t.Fatal("credentials do not authenticate after reload setup")
	}
	reloaded, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.state.Accounts[externalID]; got.JID != cred.JID || got.Localpart != cred.Localpart {
		t.Fatalf("reloaded state=%+v", got)
	}
	if _, err := New(Config{Token: "t", AdminPassword: "p", DataDir: t.TempDir(), Domain: "bad domain"}); err == nil {
		t.Fatal("invalid domain accepted")
	}
	if _, err := New(Config{Token: "t", DataDir: t.TempDir()}); err == nil {
		t.Fatal("missing admin password accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := backend.Cleanup(ctx); err == nil {
		t.Fatal("expected cancelled ctx error")
	}
}

func TestChatBackendJSONResponsesNoStorePragma(t *testing.T) {
	fake, srv := newFakeSnikket(t)
	fake.seedAdmin("minicloud-admin", "service-admin-secret")
	runner := &fakeRunner{url: "https://chat.minicloud.ar-philipot.fr/invite/cli-invite/"}
	backend := newTestBackend(t, fake, srv.URL, runner)
	handler := backend.Handler()

	rec := chatRequest(t, handler, http.MethodGet, "/api/v1/health", "chat-control-token", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("health=%d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Pragma") != "no-cache" {
		t.Fatalf("health headers cache=%q pragma=%q", rec.Header().Get("Cache-Control"), rec.Header().Get("Pragma"))
	}

	const externalID = "t1:alice@chat.minicloud"
	if rec := chatRequest(t, handler, http.MethodPut, "/api/v1/accounts/"+url.PathEscape(externalID), "chat-control-token", accountPayload(externalID)); rec.Code != http.StatusNoContent {
		t.Fatalf("put=%d %s", rec.Code, rec.Body.String())
	}
	rec = chatRequest(t, handler, http.MethodPost, "/api/v1/accounts/"+url.PathEscape(externalID)+"/credential", "chat-control-token", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("credential=%d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Pragma") != "no-cache" {
		t.Fatalf("credential headers cache=%q pragma=%q", rec.Header().Get("Cache-Control"), rec.Header().Get("Pragma"))
	}
}
