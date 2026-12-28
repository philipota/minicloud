package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type fakeSyncInAPI struct {
	mu           sync.Mutex
	loginCount   int
	createUsers  int
	updateUsers  int
	deleteUsers  int
	createSpaces int
	updateSpaces int
	users        map[string]map[string]any
	spaces       []map[string]any
	csrfToken    string
	pass         string
}

func newFakeSyncInAPI(t *testing.T) (*fakeSyncInAPI, *httptest.Server) {
	t.Helper()
	f := &fakeSyncInAPI{
		users:     map[string]map[string]any{"minicloud-internal": {"id": 1, "login": "minicloud-internal", "email": syncInInternalAdminEmail, "role": 0}},
		csrfToken: "csrf-token-value",
		pass:      "internal-credential",
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.loginCount++
		count := f.loginCount
		f.mu.Unlock()
		if body["login"] != syncInInternalAdminLogin || body["password"] != f.pass {
			http.Error(w, `{"message":"Wrong login or password"}`, http.StatusUnauthorized)
			return
		}
		if count == 1 {
			http.Error(w, `{"message":"starting"}`, http.StatusBadGateway)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "sync-in-csrf", Value: f.csrfToken, Path: "/"})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"user":{"id":1,"login":"minicloud-internal"}}`))
	})
	checkMutation := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("sync-in-csrf") != f.csrfToken {
			http.Error(w, `{"message":"Missing CSRF in headers"}`, http.StatusForbidden)
			return false
		}
		return true
	}
	mux.HandleFunc("/api/admin/users/list", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		list := make([]map[string]any, 0, len(f.users))
		for _, user := range f.users {
			list = append(list, user)
		}
		_ = json.NewEncoder(w).Encode(list)
	})
	mux.HandleFunc("/api/admin/users", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !checkMutation(w, r) {
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
			}
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		login, _ := body["login"].(string)
		f.mu.Lock()
		defer f.mu.Unlock()
		if _, exists := f.users[login]; exists {
			http.Error(w, `{"message":"Login already used"}`, http.StatusForbidden)
			return
		}
		f.createUsers++
		entry := map[string]any{"id": len(f.users) + 1, "login": login, "email": body["email"], "role": body["role"], "firstName": body["firstName"], "lastName": body["lastName"], "permissions": body["permissions"]}
		f.users[login] = entry
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(entry)
	})
	mux.HandleFunc("/api/admin/users/", func(w http.ResponseWriter, r *http.Request) {
		if !checkMutation(w, r) {
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/admin/users/")
		f.mu.Lock()
		defer f.mu.Unlock()
		var targetLogin string
		var target map[string]any
		for login, user := range f.users {
			if login == syncInInternalAdminLogin {
				continue
			}
			if user["id"] != nil && jsonNumberString(user["id"]) == id {
				targetLogin, target = login, user
				break
			}
		}
		if target == nil {
			http.Error(w, `{"message":"User not found"}`, http.StatusNotFound)
			return
		}
		switch r.Method {
		case http.MethodPut:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.updateUsers++
			for key, value := range body {
				target[key] = value
			}
			_ = json.NewEncoder(w).Encode(target)
		case http.MethodDelete:
			if r.Header.Get("sync-in-two-fa-password") != f.pass {
				http.Error(w, `{"message":"Missing TWO-FA password"}`, http.StatusForbidden)
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["deleteSpace"] != true {
				http.Error(w, `{"message":"deleteSpace required"}`, http.StatusBadRequest)
				return
			}
			f.deleteUsers++
			delete(f.users, targetLogin)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/app/spaces/admin/list", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(f.spaces)
	})
	mux.HandleFunc("/api/app/spaces", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !checkMutation(w, r) {
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
			}
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.createSpaces++
		space := map[string]any{
			"id":              len(f.spaces) + 1,
			"alias":           body["name"],
			"name":            body["name"],
			"enabled":         true,
			"storageQuota":    body["storageQuota"],
			"storageIndexing": body["storageIndexing"],
			"members":         spaceMembersFromManagers(body["managers"]),
			"roots":           []any{},
		}
		f.spaces = append(f.spaces, space)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(space)
	})
	mux.HandleFunc("/api/app/spaces/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || !checkMutation(w, r) {
			if r.Method != http.MethodPut {
				w.WriteHeader(http.StatusMethodNotAllowed)
			}
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/app/spaces/")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, space := range f.spaces {
			if jsonNumberString(space["id"]) != id {
				continue
			}
			f.updateSpaces++
			space["storageQuota"] = body["storageQuota"]
			space["members"] = spaceMembersFromManagers(body["managers"])
			_ = json.NewEncoder(w).Encode(space)
			return
		}
		http.Error(w, `{"message":"Space not found"}`, http.StatusNotFound)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return f, server
}

func jsonNumberString(value any) string {
	raw, _ := json.Marshal(value)
	return strings.Trim(string(raw), `"`)
}

func spaceMembersFromManagers(raw any) []map[string]any {
	var members []map[string]any
	list, _ := raw.([]any)
	for _, item := range list {
		m, _ := item.(map[string]any)
		id, _ := json.Number(jsonNumberString(m["id"])).Int64()
		members = append(members, map[string]any{
			"id":          id,
			"type":        "user",
			"spaceRole":   1,
			"permissions": m["permissions"],
		})
	}
	return members
}

func TestSyncInAdminClientReconcilesUsersSpacesAndOIDC(t *testing.T) {
	fake, server := newFakeSyncInAPI(t)
	client := newSyncInAdminClient(server.URL, syncInInternalAdminLogin, fake.pass, server.Client())
	ctx := context.Background()

	admin := gitAdminSpec{Username: "root", Email: "root@example.test", PasswordSecret: "unused"}
	if err := client.ensureAdmin(ctx, admin, "root-password-1"); err != nil {
		t.Fatalf("ensureAdmin create: %v", err)
	}
	if fake.createUsers != 1 || fake.users["root"]["email"] != "root@example.test" {
		t.Fatalf("fake=%+v users=%v", fake, fake.users)
	}
	if fake.users["root"]["role"] != float64(0) || fake.users["root"]["permissions"] != "all" {
		t.Fatalf("admin role/permissions=%v", fake.users["root"])
	}
	admin.Email = "root2@example.test"
	if err := client.ensureAdmin(ctx, admin, "root-password-2"); err != nil {
		t.Fatalf("ensureAdmin update: %v", err)
	}
	if fake.updateUsers != 1 || fake.createUsers != 1 {
		t.Fatalf("create=%d update=%d", fake.createUsers, fake.updateUsers)
	}
	if fake.users["root"]["email"] != "root2@example.test" || fake.users["root"]["password"] != "root-password-2" {
		t.Fatalf("updated user=%v", fake.users["root"])
	}
	if logins, err := client.listAdminLogins(ctx); err != nil || strings.Join(logins, ",") != "root" {
		t.Fatalf("admins=%v err=%v", logins, err)
	}

	if err := client.ensureDrive(ctx, "team-files", 5, "root"); err != nil {
		t.Fatalf("ensureDrive create: %v", err)
	}
	if fake.createSpaces != 1 || len(fake.spaces) != 1 || fake.spaces[0]["storageQuota"] != float64(5*1024*1024*1024) {
		t.Fatalf("spaces=%v create=%d", fake.spaces, fake.createSpaces)
	}
	members, _ := fake.spaces[0]["members"].([]map[string]any)
	if len(members) != 2 {
		t.Fatalf("space members=%v", members)
	}
	if names, err := client.listDriveNames(ctx); err != nil || len(names) != 1 || names[0] != "team-files" {
		t.Fatalf("drives=%v err=%v", names, err)
	}
	if err := client.ensureDrive(ctx, "team-files", 5, "root"); err != nil {
		t.Fatalf("ensureDrive idempotent: %v", err)
	}
	if fake.createSpaces != 1 || fake.updateSpaces != 0 {
		t.Fatalf("idempotent call changed state create=%d update=%d", fake.createSpaces, fake.updateSpaces)
	}
	if err := client.ensureDrive(ctx, "team-files", 10, "root"); err != nil {
		t.Fatalf("ensureDrive update: %v", err)
	}
	if fake.updateSpaces != 1 || fake.spaces[0]["storageQuota"] != float64(10*1024*1024*1024) {
		t.Fatalf("updated spaces=%v update=%d", fake.spaces, fake.updateSpaces)
	}

	if err := client.deleteAdmin(ctx, "root"); err != nil {
		t.Fatalf("deleteAdmin: %v", err)
	}
	if fake.deleteUsers != 1 {
		t.Fatalf("deleteUsers=%d", fake.deleteUsers)
	}
	if _, exists := fake.users["root"]; exists {
		t.Fatal("root still present after deleteAdmin")
	}
	if err := client.deleteAdmin(ctx, "root"); err != nil {
		t.Fatalf("deleteAdmin idempotent: %v", err)
	}
	if err := client.deleteAdmin(ctx, syncInInternalAdminLogin); err == nil {
		t.Fatal("internal admin deletion accepted")
	}
}

func TestSyncInAdminClientLoginFailureIsPermanent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"Wrong login or password"}`, http.StatusUnauthorized)
	}))
	defer server.Close()
	client := newSyncInAdminClient(server.URL, syncInInternalAdminLogin, "bad", server.Client())
	err := client.ensureLogin(context.Background())
	if err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("err=%v", err)
	}
}
