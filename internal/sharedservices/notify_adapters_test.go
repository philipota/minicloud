package sharedservices

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type fakeGotifyState struct {
	mu      sync.Mutex
	users   map[uint]*fakeGotifyUser
	apps    map[uint]*fakeGotifyApp
	nextUID uint
	nextApp uint
	health  int
	echo    string
}

type fakeGotifyUser struct {
	ID    uint
	Name  string
	Pass  string
	Admin bool
}

type fakeGotifyApp struct {
	ID     uint
	UserID uint
	Name   string
	Token  string
}

func newFakeGotify(t *testing.T) (*fakeGotifyState, *httptest.Server) {
	t.Helper()
	f := &fakeGotifyState{users: map[uint]*fakeGotifyUser{}, apps: map[uint]*fakeGotifyApp{}, nextUID: 1, nextApp: 1, health: 200}
	f.users[1] = &fakeGotifyUser{ID: 1, Name: "minicloud", Pass: "admin-secret", Admin: true}
	f.nextUID = 2
	srv := httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeGotifyState) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.health != 200 && r.URL.Path == "/health" {
		w.WriteHeader(f.health)
		_, _ = w.Write([]byte(f.echo))
		return
	}
	if r.URL.Path == "/health" {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"health":"green"}`))
		return
	}
	isAdmin := r.URL.Path == "/user" || strings.HasPrefix(r.URL.Path, "/user/")
	if isAdmin {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "minicloud" || pass != "admin-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(f.echo))
			return
		}
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/user":
		list := make([]map[string]any, 0, len(f.users))
		for _, u := range f.users {
			list = append(list, map[string]any{"id": u.ID, "name": u.Name, "admin": u.Admin})
		}
		_ = json.NewEncoder(w).Encode(list)
	case r.Method == http.MethodPost && r.URL.Path == "/user":
		var body struct {
			Name  string `json:"name"`
			Pass  string `json:"pass"`
			Admin bool   `json:"admin"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, u := range f.users {
			if u.Name == body.Name {
				w.WriteHeader(http.StatusConflict)
				return
			}
		}
		id := f.nextUID
		f.nextUID++
		f.users[id] = &fakeGotifyUser{ID: id, Name: body.Name, Pass: body.Pass, Admin: body.Admin}
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/user/"):
		id, _ := strconv.ParseUint(strings.TrimPrefix(r.URL.Path, "/user/"), 10, 64)
		user := f.users[uint(id)]
		if user == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var body struct {
			Name  string `json:"name"`
			Pass  string `json:"pass"`
			Admin bool   `json:"admin"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		user.Name = body.Name
		user.Admin = body.Admin
		if body.Pass != "" {
			user.Pass = body.Pass
		}
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/user/"):
		id, _ := strconv.ParseUint(strings.TrimPrefix(r.URL.Path, "/user/"), 10, 64)
		if f.users[uint(id)] == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		delete(f.users, uint(id))
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodPost && r.URL.Path == "/application":
		user, pass, ok := r.BasicAuth()
		u := f.findUserLocked(user)
		if !ok || u == nil || u.Pass != pass {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body struct {
			Name string `json:"name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		id := f.nextApp
		f.nextApp++
		token := fmt.Sprintf("gotify-app-%d", id)
		f.apps[id] = &fakeGotifyApp{ID: id, UserID: u.ID, Name: body.Name, Token: token}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "name": body.Name, "token": token})
	case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/application/") && strings.HasSuffix(r.URL.Path, "/security"):
		user, pass, ok := r.BasicAuth()
		u := f.findUserLocked(user)
		if !ok || u == nil || u.Pass != pass {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		rawID := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/application/"), "/security")
		id, _ := strconv.ParseUint(rawID, 10, 64)
		app := f.apps[uint(id)]
		if app == nil || app.UserID != u.ID {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		app.Token = fmt.Sprintf("gotify-app-%d-r", id)
		_ = json.NewEncoder(w).Encode(map[string]any{"regenerateToken": map[string]any{"token": app.Token}})
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/application/"):
		user, pass, ok := r.BasicAuth()
		u := f.findUserLocked(user)
		if !ok || u == nil || u.Pass != pass {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		id, _ := strconv.ParseUint(strings.TrimPrefix(r.URL.Path, "/application/"), 10, 64)
		app := f.apps[uint(id)]
		if app == nil || app.UserID != u.ID {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		delete(f.apps, uint(id))
		w.WriteHeader(http.StatusOK)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeGotifyState) findUserLocked(name string) *fakeGotifyUser {
	for _, u := range f.users {
		if u.Name == name {
			return u
		}
	}
	return nil
}

func TestGotifyAdapterLifecycleAndAdminProtection(t *testing.T) {
	backend, srv := newFakeGotify(t)
	adapter, err := NewGotifyAdapter(GotifyConfig{
		HTTP: HTTPOptions{BaseURL: srv.URL}, AdminUser: "minicloud", AdminPassword: "admin-secret",
		PublicURL: "https://gotify.example.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	account := Account{
		UID: "acct", TenantUID: "t1", PrincipalUID: "user-1", ServiceID: ServiceGotify,
		ExternalID: "t1:alice@gotify.minicloud", Name: "Alice", Status: "Active",
	}
	if err := adapter.Ensure(ctx, account); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	backend.mu.Lock()
	user := backend.findUserLocked("user-1")
	if user == nil || user.Admin {
		backend.mu.Unlock()
		t.Fatalf("provisioned user=%+v", user)
	}
	initialPass := user.Pass
	backend.mu.Unlock()

	// Idempotent ensure does not reset the password.
	if err := adapter.Ensure(ctx, account); err != nil {
		t.Fatalf("ensure idempotent: %v", err)
	}
	backend.mu.Lock()
	if backend.findUserLocked("user-1").Pass != initialPass {
		backend.mu.Unlock()
		t.Fatal("ensure reset password")
	}
	backend.mu.Unlock()

	account.Groups = []string{"admins"}
	if err := adapter.Update(ctx, account); err != nil {
		t.Fatalf("update admin role: %v", err)
	}
	backend.mu.Lock()
	if !backend.findUserLocked("user-1").Admin {
		backend.mu.Unlock()
		t.Fatal("admin role not propagated")
	}
	backend.mu.Unlock()
	if err := adapter.Update(ctx, account); err != nil {
		t.Fatalf("update idempotent: %v", err)
	}

	// The configured admin account is never modified or deleted.
	protected := account
	protected.PrincipalUID = "minicloud"
	if err := adapter.Ensure(ctx, protected); err == nil {
		t.Fatal("protected admin ensure accepted")
	}
	if err := adapter.Delete(ctx, protected); err == nil {
		t.Fatal("protected admin delete accepted")
	}

	if err := adapter.Disable(ctx, account); err != nil {
		t.Fatalf("disable: %v", err)
	}
	backend.mu.Lock()
	if backend.findUserLocked("user-1") != nil {
		backend.mu.Unlock()
		t.Fatal("disable did not delete user")
	}
	admin := backend.findUserLocked("minicloud")
	if admin == nil || !admin.Admin || admin.Pass != "admin-secret" {
		backend.mu.Unlock()
		t.Fatal("admin account modified")
	}
	backend.mu.Unlock()
	if err := adapter.Delete(ctx, account); err != nil {
		t.Fatalf("idempotent delete: %v", err)
	}
	if err := adapter.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	backend.mu.Lock()
	backend.health = http.StatusServiceUnavailable
	backend.echo = "echo admin-secret and bearer hidden"
	backend.mu.Unlock()
	if err := adapter.Reconcile(ctx); err == nil || strings.Contains(err.Error(), "admin-secret") || strings.Contains(err.Error(), "hidden") {
		t.Fatalf("reconcile error leaked backend body: %v", err)
	}
}

func TestGotifyAdapterPersonalTokens(t *testing.T) {
	backend, srv := newFakeGotify(t)
	adapter, err := NewGotifyAdapter(GotifyConfig{HTTP: HTTPOptions{BaseURL: srv.URL}, AdminUser: "minicloud", AdminPassword: "admin-secret"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	account := Account{UID: "acct", TenantUID: "t1", PrincipalUID: "user-2", ServiceID: ServiceGotify, ExternalID: "t1:bob@gotify.minicloud", Status: "Active"}
	if err := adapter.Ensure(ctx, account); err != nil {
		t.Fatal(err)
	}
	const localPass = "local-user-password-0123456789"
	if err := adapter.ResetLocalPassword(ctx, account, localPass); err != nil {
		t.Fatalf("reset password: %v", err)
	}
	backend.mu.Lock()
	if backend.findUserLocked("user-2").Pass != localPass {
		backend.mu.Unlock()
		t.Fatal("password not updated")
	}
	backend.mu.Unlock()
	id, token, err := adapter.CreatePersonalToken(ctx, account, localPass, "Laptop")
	if err != nil {
		t.Fatalf("create token: %v", err)
	}
	if id == "" || token == "" || token == localPass {
		t.Fatalf("token=%q id=%q", token, id)
	}
	newID, rotated, err := adapter.RotatePersonalToken(ctx, account, id, localPass, "Laptop")
	if err != nil || newID != id || rotated == "" || rotated == token {
		t.Fatalf("rotate id=%q token=%q err=%v", newID, rotated, err)
	}
	if err := adapter.RevokePersonalToken(ctx, account, id, localPass); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if err := adapter.RevokePersonalToken(ctx, account, id, localPass); err != nil {
		t.Fatalf("revoke idempotent: %v", err)
	}
	if _, _, err := adapter.CreatePersonalToken(ctx, account, "wrong-password", "Laptop"); err == nil || strings.Contains(err.Error(), "wrong-password") {
		t.Fatalf("wrong password error=%v", err)
	}
	if err := adapter.ResetLocalPassword(ctx, account, "x"); err != nil {
		t.Fatalf("short password update failed: %v", err)
	}
}

type fakeNtfyState struct {
	mu      sync.Mutex
	users   map[string]*fakeNtfyUser
	tokens  map[string]map[string]string
	health  int
	nextTok int

	accountListStatus  int
	failExistingDelete bool
}

type fakeNtfyUser struct {
	Username string
	Password string
	Role     string
	Grants   map[string]string
}

func newFakeNtfy(t *testing.T) (*fakeNtfyState, *httptest.Server) {
	t.Helper()
	f := &fakeNtfyState{
		users: map[string]*fakeNtfyUser{
			"homelab":         {Username: "homelab", Password: "homelab-pass", Role: "user", Grants: map[string]string{"homelab": "rw"}},
			"minicloud-admin": {Username: "minicloud-admin", Password: "admin-secret", Role: "admin", Grants: map[string]string{}},
		},
		tokens: map[string]map[string]string{}, health: 200, nextTok: 1,
	}
	srv := httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeNtfyState) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/v1/health" {
		w.Header().Set("Content-Type", "application/json")
		if f.health != 200 {
			w.WriteHeader(f.health)
			return
		}
		_, _ = w.Write([]byte(`{"healthy":true}`))
		return
	}
	adminPath := strings.HasPrefix(r.URL.Path, "/v1/users")
	if adminPath {
		user, pass, ok := r.BasicAuth()
		u := f.users[user]
		if !ok || u == nil || u.Role != "admin" || u.Password != pass {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/users":
		out := make([]map[string]any, 0, len(f.users))
		for _, u := range f.users {
			grants := make([]map[string]any, 0, len(u.Grants))
			for topic, perm := range u.Grants {
				grants = append(grants, map[string]any{"topic": topic, "permission": perm})
			}
			out = append(out, map[string]any{"username": u.Username, "role": u.Role, "grants": grants})
		}
		_ = json.NewEncoder(w).Encode(out)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/users":
		var body struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if f.users[body.Username] != nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		f.users[body.Username] = &fakeNtfyUser{Username: body.Username, Password: body.Password, Role: "user", Grants: map[string]string{}}
		_, _ = w.Write([]byte(`{"success":true}`))
	case r.Method == http.MethodPut && r.URL.Path == "/v1/users":
		var body struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		u := f.users[body.Username]
		if u == nil {
			f.users[body.Username] = &fakeNtfyUser{Username: body.Username, Password: body.Password, Role: "user", Grants: map[string]string{}}
		} else {
			if u.Role == "admin" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			u.Password = body.Password
		}
		_, _ = w.Write([]byte(`{"success":true}`))
	case r.Method == http.MethodDelete && r.URL.Path == "/v1/users":
		var body struct {
			Username string `json:"username"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		u := f.users[body.Username]
		if u == nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if u.Role == "admin" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		delete(f.users, body.Username)
		delete(f.tokens, body.Username)
		_, _ = w.Write([]byte(`{"success":true}`))
	case r.Method == http.MethodPut && r.URL.Path == "/v1/users/access":
		var body struct {
			Username   string `json:"username"`
			Topic      string `json:"topic"`
			Permission string `json:"permission"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		u := f.users[body.Username]
		if u == nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if u.Grants == nil {
			u.Grants = map[string]string{}
		}
		u.Grants[body.Topic] = body.Permission
		_, _ = w.Write([]byte(`{"success":true}`))
	case r.Method == http.MethodDelete && r.URL.Path == "/v1/users/access":
		var body struct {
			Username string `json:"username"`
			Topic    string `json:"topic"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if u := f.users[body.Username]; u != nil {
			delete(u.Grants, body.Topic)
		}
		_, _ = w.Write([]byte(`{"success":true}`))
	case r.Method == http.MethodGet && r.URL.Path == "/v1/account":
		if f.accountListStatus != 0 {
			w.WriteHeader(f.accountListStatus)
			return
		}
		user, pass, ok := r.BasicAuth()
		u := f.users[user]
		if !ok || u == nil || u.Password != pass {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		tokens := make([]map[string]any, 0, len(f.tokens[user]))
		for token, label := range f.tokens[user] {
			tokens = append(tokens, map[string]any{"token": token, "label": label})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"username": user, "tokens": tokens})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/account/token":
		user, pass, ok := r.BasicAuth()
		u := f.users[user]
		if !ok || u == nil || u.Password != pass {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		token := fmt.Sprintf("tk_%029d", f.nextTok)
		f.nextTok++
		if f.tokens[user] == nil {
			f.tokens[user] = map[string]string{}
		}
		f.tokens[user][token] = "token"
		_ = json.NewEncoder(w).Encode(map[string]any{"token": token})
	case r.Method == http.MethodDelete && r.URL.Path == "/v1/account/token":
		user, pass, ok := r.BasicAuth()
		u := f.users[user]
		if !ok || u == nil || u.Password != pass {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		token := r.Header.Get("X-Token")
		if f.tokens[user] == nil || f.tokens[user][token] == "" {
			// Real ntfy 2.14 returns HTTP 500 because ErrTokenNotFound is not
			// an errHTTP status.
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if f.failExistingDelete {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		delete(f.tokens[user], token)
		_, _ = w.Write([]byte(`{"success":true}`))
	default:
		http.NotFound(w, r)
	}
}

func TestNtfyAdapterLifecycleACLAndProtection(t *testing.T) {
	backend, srv := newFakeNtfy(t)
	adapter, err := NewNtfyAdapter(NtfyConfig{HTTP: HTTPOptions{BaseURL: srv.URL}, AdminUser: "minicloud-admin", AdminPassword: "admin-secret", PublicURL: "https://ntfy.example.test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	account := Account{UID: "acct", TenantUID: "t1", PrincipalUID: "user-1", ServiceID: ServiceNtfy, ExternalID: "t1:alice@ntfy.minicloud", Status: "Active"}
	if err := adapter.Ensure(ctx, account); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	topic := NtfyPersonalTopic("t1", "user-1")
	backend.mu.Lock()
	u := backend.users["user-1"]
	if u == nil || u.Grants[topic] != "rw" || len(u.Grants) != 1 {
		backend.mu.Unlock()
		t.Fatalf("provisioned ntfy user=%+v", u)
	}
	pass := u.Password
	backend.mu.Unlock()

	// Existing extra grants are removed on update; password is preserved.
	backend.mu.Lock()
	backend.users["user-1"].Grants["legacy"] = "rw"
	backend.mu.Unlock()
	if err := adapter.Update(ctx, account); err != nil {
		t.Fatalf("update: %v", err)
	}
	backend.mu.Lock()
	u = backend.users["user-1"]
	if u.Password != pass || len(u.Grants) != 1 || u.Grants[topic] != "rw" {
		backend.mu.Unlock()
		t.Fatalf("updated ntfy user=%+v", u)
	}
	backend.mu.Unlock()

	// Protected admin and homelab users are never touched.
	for _, name := range []string{"minicloud-admin", "homelab"} {
		protected := account
		protected.PrincipalUID = name
		if err := adapter.Delete(ctx, protected); err == nil {
			t.Fatalf("protected %s delete accepted", name)
		}
	}
	if err := adapter.Disable(ctx, account); err != nil {
		t.Fatalf("disable: %v", err)
	}
	backend.mu.Lock()
	if backend.users["user-1"] != nil || backend.users["minicloud-admin"] == nil || backend.users["homelab"] == nil {
		backend.mu.Unlock()
		t.Fatal("disable/protection failed")
	}
	backend.mu.Unlock()
	if err := adapter.Delete(ctx, account); err != nil {
		t.Fatalf("idempotent delete: %v", err)
	}
	if err := adapter.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
}

func TestNtfyAdapterEnsureHandlesNtfy214Duplicate500(t *testing.T) {
	var mu sync.Mutex
	created := false
	var grants []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/users":
			list := []map[string]any{}
			if created {
				list = append(list, map[string]any{"username": "user-race", "role": "user", "grants": grants})
			}
			_ = json.NewEncoder(w).Encode(list)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/users":
			// ntfy 2.14 races on user creation and reports the UNIQUE
			// constraint as HTTP 500 instead of 409.
			created = true
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"code":50001,"error":"UNIQUE constraint failed: user.user"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/v1/users/access":
			var body struct {
				Username   string `json:"username"`
				Topic      string `json:"topic"`
				Permission string `json:"permission"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			grants = append(grants, map[string]any{"topic": body.Topic, "permission": body.Permission})
			_, _ = w.Write([]byte(`{"success":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	adapter, err := NewNtfyAdapter(NtfyConfig{HTTP: HTTPOptions{BaseURL: srv.URL}, AdminUser: "minicloud-admin", AdminPassword: "admin-secret"})
	if err != nil {
		t.Fatal(err)
	}
	account := Account{UID: "acct", TenantUID: "t1", PrincipalUID: "user-race", ServiceID: ServiceNtfy, ExternalID: "t1:user-race@ntfy.minicloud", Status: "Active"}
	if err := adapter.Ensure(context.Background(), account); err != nil {
		t.Fatalf("ensure after ntfy 214 duplicate 500: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	topic := NtfyPersonalTopic("t1", "user-race")
	if !created || len(grants) != 1 || grants[0]["topic"] != topic || grants[0]["permission"] != "rw" {
		t.Fatalf("provisioning incomplete: created=%v grants=%v", created, grants)
	}
}

func TestNtfyAdapterPersonalTokens(t *testing.T) {
	backend, srv := newFakeNtfy(t)
	adapter, err := NewNtfyAdapter(NtfyConfig{HTTP: HTTPOptions{BaseURL: srv.URL}, AdminUser: "minicloud-admin", AdminPassword: "admin-secret"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	account := Account{UID: "acct", TenantUID: "t1", PrincipalUID: "user-2", ServiceID: ServiceNtfy, ExternalID: "t1:bob@ntfy.minicloud", Status: "Active"}
	if err := adapter.Ensure(ctx, account); err != nil {
		t.Fatal(err)
	}
	const localPass = "ntfy-local-password-0123456789"
	if err := adapter.ResetLocalPassword(ctx, account, localPass); err != nil {
		t.Fatalf("reset password: %v", err)
	}
	id, token, err := adapter.CreatePersonalToken(ctx, account, localPass, "Phone")
	if err != nil || id == "" || token == "" {
		t.Fatalf("create id=%q token=%q err=%v", id, token, err)
	}
	newID, rotated, err := adapter.RotatePersonalToken(ctx, account, id, localPass, "Phone")
	if err != nil || newID == "" || newID == id || rotated == token {
		t.Fatalf("rotate old=%q newID=%q rotated=%q err=%v", id, newID, rotated, err)
	}
	backend.mu.Lock()
	if len(backend.tokens["user-2"]) != 1 {
		backend.mu.Unlock()
		t.Fatalf("tokens after rotate=%v", backend.tokens["user-2"])
	}
	backend.mu.Unlock()
	if err := adapter.RevokePersonalToken(ctx, account, newID, localPass); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if err := adapter.RevokePersonalToken(ctx, account, newID, localPass); err != nil {
		t.Fatalf("revoke idempotent: %v", err)
	}
	if _, _, err := adapter.CreatePersonalToken(ctx, account, "bad-password", "Phone"); err == nil {
		t.Fatal("wrong password accepted")
	}
	var up *UpstreamError
	_, _, err = adapter.CreatePersonalToken(ctx, account, "bad-password", "Phone")
	if err == nil || !strings.Contains(err.Error(), "statut HTTP 401") {
		t.Fatalf("upstream error=%v", err)
	}
	_ = up
	_ = io.Discard
}

func TestNtfyAdapterRevocationIsIdempotentAgainstNtfy214Errors(t *testing.T) {
	backend, srv := newFakeNtfy(t)
	adapter, err := NewNtfyAdapter(NtfyConfig{HTTP: HTTPOptions{BaseURL: srv.URL}, AdminUser: "minicloud-admin", AdminPassword: "admin-secret"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	account := Account{UID: "acct", TenantUID: "t1", PrincipalUID: "user-3", ServiceID: ServiceNtfy, ExternalID: "t1:stale@ntfy.minicloud", Status: "Active"}
	if err := adapter.Ensure(ctx, account); err != nil {
		t.Fatal(err)
	}
	const localPass = "ntfy-local-password-0123456789"
	if err := adapter.ResetLocalPassword(ctx, account, localPass); err != nil {
		t.Fatal(err)
	}

	// Unknown token deletion returns 500 from real ntfy; the account probe
	// confirms absence and revocation succeeds idempotently.
	if err := adapter.RevokePersonalToken(ctx, account, "tk_00000000000000000000000000000", localPass); err != nil {
		t.Fatalf("revoke missing token: %v", err)
	}

	// Rotation of a stale/missing old token must succeed and leave only the
	// newly created token, without rolling the new token back.
	staleID, _, err := adapter.CreatePersonalToken(ctx, account, localPass, "Stale")
	if err != nil {
		t.Fatal(err)
	}
	backend.mu.Lock()
	delete(backend.tokens["user-3"], staleID)
	backend.mu.Unlock()
	newID, newToken, err := adapter.RotatePersonalToken(ctx, account, staleID, localPass, "Stale")
	if err != nil || newID == "" || newToken == "" || newID == staleID {
		t.Fatalf("stale rotate newID=%q newToken=%q err=%v", newID, newToken, err)
	}
	backend.mu.Lock()
	if len(backend.tokens["user-3"]) != 1 || backend.tokens["user-3"][newID] == "" {
		tokens := backend.tokens["user-3"]
		backend.mu.Unlock()
		t.Fatalf("backend tokens after stale rotate=%v", tokens)
	}
	backend.mu.Unlock()

	// A genuine 500 where the token is still present remains an error.
	liveID, _, err := adapter.CreatePersonalToken(ctx, account, localPass, "Live")
	if err != nil {
		t.Fatal(err)
	}
	backend.mu.Lock()
	backend.failExistingDelete = true
	backend.mu.Unlock()
	err = adapter.RevokePersonalToken(ctx, account, liveID, localPass)
	backend.mu.Lock()
	backend.failExistingDelete = false
	backend.mu.Unlock()
	if err == nil || !strings.Contains(err.Error(), "statut HTTP 500") {
		t.Fatalf("genuine 500 with token present err=%v", err)
	}
	if strings.Contains(err.Error(), localPass) || strings.Contains(err.Error(), liveID) {
		t.Fatalf("revoke error leaked secret material: %v", err)
	}

	// If the token list probe fails, an ambiguous 500 cannot be treated as
	// success.
	backend.mu.Lock()
	backend.accountListStatus = http.StatusInternalServerError
	backend.mu.Unlock()
	err = adapter.RevokePersonalToken(ctx, account, "tk_00000000000000000000000000000", localPass)
	backend.mu.Lock()
	backend.accountListStatus = 0
	backend.mu.Unlock()
	if err == nil || !strings.Contains(err.Error(), "statut HTTP 500") {
		t.Fatalf("probe failure err=%v", err)
	}

	// Even a probe returning 401 must not be treated as confirmed absence.
	backend.mu.Lock()
	backend.users["user-3"].Password = "changed-elsewhere"
	backend.mu.Unlock()
	err = adapter.RevokePersonalToken(ctx, account, "tk_00000000000000000000000000000", localPass)
	if err == nil {
		t.Fatal("stale password probe should not confirm absence")
	}
}
