package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// requestRecord captures what the client sent so tests can assert method,
// path, body and headers.
type requestRecord struct {
	Method  string
	Path    string
	Body    string
	IfMatch string
}

type recordingServer struct {
	mu   sync.Mutex
	reqs []requestRecord
}

func (r *recordingServer) record(req *http.Request) {
	raw, _ := io.ReadAll(req.Body)
	req.Body = io.NopCloser(bytes.NewReader(raw))
	r.mu.Lock()
	r.reqs = append(r.reqs, requestRecord{Method: req.Method, Path: req.URL.Path, Body: string(raw), IfMatch: req.Header.Get("If-Match")})
	r.mu.Unlock()
}

func (r *recordingServer) last() requestRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.reqs) == 0 {
		return requestRecord{}
	}
	return r.reqs[len(r.reqs)-1]
}

func (r *recordingServer) count(path, method string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, q := range r.reqs {
		if q.Path == path && (method == "" || q.Method == method) {
			n++
		}
	}
	return n
}

func newClient(t *testing.T, mux *http.ServeMux) *Client {
	t.Helper()
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	c, err := NewClient(ts.URL, "static", "", "")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func writeJSON(t *testing.T, w http.ResponseWriter, status int, v any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		if err := json.NewEncoder(w).Encode(v); err != nil {
			t.Fatal(err)
		}
	}
}

func TestClientExtendedSubscriptions(t *testing.T) {
	mux := http.NewServeMux()
	rec := &recordingServer{}
	sub := map[string]any{"uid": "sub-1", "tenantUid": "ten-1", "name": "gold", "plan": "premium"}
	mux.HandleFunc("/api/v1/tenants/acme/subscriptions", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		switch r.Method {
		case http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"items": []any{sub}})
		case http.MethodPost:
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			writeJSON(t, w, 201, map[string]any{"uid": "sub-1", "tenantUid": "ten-1", "name": body["name"], "plan": body["plan"]})
		}
	})
	mux.HandleFunc("/api/v1/tenants/acme/subscriptions/sub-1", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(t, w, 200, sub)
	})
	mux.HandleFunc("/api/v1/tenants/acme/subscriptions/sub-1/projects", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeJSON(t, w, 201, map[string]any{"uid": "proj-1", "tenantUid": "ten-1", "name": body["name"], "subscriptionUid": "sub-1", "subscription": "gold"})
	})

	c := newClient(t, mux)
	ctx := context.Background()

	created, err := c.CreateSubscription(ctx, "acme", "gold", "premium")
	if err != nil || created.UID != "sub-1" || created.Name != "gold" || created.Plan != "premium" {
		t.Fatalf("create subscription=%+v err=%v", created, err)
	}
	req := rec.last()
	if req.Method != http.MethodPost || req.Path != "/api/v1/tenants/acme/subscriptions" || !strings.Contains(req.Body, `"plan":"premium"`) {
		t.Fatalf("create subscription request=%+v", req)
	}

	got, err := c.GetSubscription(ctx, "acme", "sub-1")
	if err != nil || got.UID != "sub-1" || got.Name != "gold" {
		t.Fatalf("get subscription=%+v err=%v", got, err)
	}

	subs, err := c.ListSubscriptions(ctx, "acme")
	if err != nil || len(subs) != 1 || subs[0].UID != "sub-1" {
		t.Fatalf("list subscriptions=%+v err=%v", subs, err)
	}

	proj, err := c.CreateProjectInSubscription(ctx, "acme", "sub-1", "orders")
	if err != nil || proj.UID != "proj-1" || proj.Name != "orders" {
		t.Fatalf("create project=%+v err=%v", proj, err)
	}
	if req := rec.last(); req.Method != http.MethodPost || req.Path != "/api/v1/tenants/acme/subscriptions/sub-1/projects" || !strings.Contains(req.Body, `"name":"orders"`) {
		t.Fatalf("create project request=%+v", req)
	}

	if err := c.DeleteSubscription(ctx, "acme", "sub-1"); err != nil {
		t.Fatalf("delete subscription err=%v", err)
	}
}

func TestClientExtendedLocks(t *testing.T) {
	mux := http.NewServeMux()
	rec := &recordingServer{}
	lock := map[string]any{"uid": "lock-1", "scopeType": "resource_group", "scopeUid": "rg-1", "name": "my-lock", "kind": "CanNotDelete"}
	resLock := map[string]any{"uid": "lock-2", "scopeType": "resource", "scopeUid": "res-1", "name": "my-lock", "kind": "ReadOnly"}
	mux.HandleFunc("/api/v1/tenants/acme/projects/prod/resourceGroups/data/locks/my-lock", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		switch r.Method {
		case http.MethodPut:
			writeJSON(t, w, 201, lock)
		case http.MethodGet:
			writeJSON(t, w, 200, lock)
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc("/api/v1/tenants/acme/projects/prod/resourceGroups/data/locks", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		writeJSON(t, w, 200, map[string]any{"items": []any{lock}})
	})
	mux.HandleFunc("/api/v1/tenants/acme/projects/prod/resourceGroups/data/resources/res-1/locks/my-lock", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		switch r.Method {
		case http.MethodPut:
			writeJSON(t, w, 201, resLock)
		case http.MethodGet:
			writeJSON(t, w, 200, resLock)
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		}
	})

	c := newClient(t, mux)
	ctx := context.Background()

	created, err := c.CreateLock(ctx, "acme", "prod", "data", "my-lock", "CanNotDelete", "")
	if err != nil || created.UID != "lock-1" || created.ScopeType != "resource_group" {
		t.Fatalf("create lock=%+v err=%v", created, err)
	}
	if req := rec.last(); req.Method != http.MethodPut || req.Path != "/api/v1/tenants/acme/projects/prod/resourceGroups/data/locks/my-lock" || !strings.Contains(req.Body, `"kind":"CanNotDelete"`) {
		t.Fatalf("create lock request=%+v", req)
	}

	got, err := c.GetLock(ctx, "acme", "prod", "data", "my-lock", "")
	if err != nil || got.UID != "lock-1" {
		t.Fatalf("get lock=%+v err=%v", got, err)
	}

	locks, err := c.ListLocks(ctx, "acme", "prod", "data")
	if err != nil || len(locks) != 1 || locks[0].Name != "my-lock" {
		t.Fatalf("list locks=%+v err=%v", locks, err)
	}

	// Resource-scoped lock uses the resource path.
	rcreated, err := c.CreateLock(ctx, "acme", "prod", "data", "my-lock", "ReadOnly", "res-1")
	if err != nil || rcreated.UID != "lock-2" || rcreated.ScopeType != "resource" {
		t.Fatalf("create resource lock=%+v err=%v", rcreated, err)
	}
	if req := rec.last(); req.Path != "/api/v1/tenants/acme/projects/prod/resourceGroups/data/resources/res-1/locks/my-lock" {
		t.Fatalf("resource lock path=%q", req.Path)
	}

	rgot, err := c.GetLock(ctx, "acme", "prod", "data", "my-lock", "res-1")
	if err != nil || rgot.UID != "lock-2" || rgot.ScopeType != "resource" {
		t.Fatalf("get resource lock=%+v err=%v", rgot, err)
	}
	if req := rec.last(); req.Method != http.MethodGet || req.Path != "/api/v1/tenants/acme/projects/prod/resourceGroups/data/resources/res-1/locks/my-lock" {
		t.Fatalf("get resource lock request=%+v", req)
	}

	if err := c.DeleteLock(ctx, "acme", "prod", "data", "my-lock", "res-1"); err != nil {
		t.Fatalf("delete resource lock err=%v", err)
	}
	if err := c.DeleteLock(ctx, "acme", "prod", "data", "my-lock", ""); err != nil {
		t.Fatalf("delete lock err=%v", err)
	}
}

func TestClientExtendedManagedIdentity(t *testing.T) {
	mux := http.NewServeMux()
	rec := &recordingServer{}
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/security/keyvault/main/identity"
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		switch r.Method {
		case http.MethodPut:
			writeJSON(t, w, 201, map[string]any{"principalId": "mi-1", "tenantId": "ten-1", "resourceUid": "res-1", "clientId": "cli-1", "type": "SystemAssigned", "identityKey": "key-once", "tokenEndpoint": "/api/v1/identity/token"})
		case http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"principalId": "mi-1", "tenantId": "ten-1", "resourceUid": "res-1", "clientId": "cli-1", "type": "SystemAssigned"})
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		}
	})

	c := newClient(t, mux)
	ctx := context.Background()

	enabled, err := c.EnableManagedIdentity(ctx, "acme", "prod", "data", "security", "keyvault", "main")
	if err != nil || enabled.PrincipalUID != "mi-1" || enabled.IdentityKey != "key-once" {
		t.Fatalf("enable identity=%+v err=%v", enabled, err)
	}
	if req := rec.last(); req.Method != http.MethodPut || req.Path != base {
		t.Fatalf("enable identity request=%+v", req)
	}

	got, err := c.GetManagedIdentity(ctx, "acme", "prod", "data", "security", "keyvault", "main")
	if err != nil || got.ClientID != "cli-1" {
		t.Fatalf("get identity=%+v err=%v", got, err)
	}

	if err := c.DeleteManagedIdentity(ctx, "acme", "prod", "data", "security", "keyvault", "main"); err != nil {
		t.Fatalf("delete identity err=%v", err)
	}
}

func TestClientExtendedUsers(t *testing.T) {
	mux := http.NewServeMux()
	rec := &recordingServer{}
	user := map[string]any{"uid": "u1", "tenantUid": "ten-1", "kind": "user", "subject": "a@example.test", "name": "Alice", "email": "a@example.test", "authSource": "local", "groups": []string{}, "localGroups": []string{}, "disabled": false, "hasPassword": true}
	mux.HandleFunc("/api/v1/tenants/acme/directory/users", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		switch r.Method {
		case http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"items": []any{user}})
		case http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			writeJSON(t, w, 201, user)
		}
	})
	mux.HandleFunc("/api/v1/tenants/acme/directory/users/u1", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		switch r.Method {
		case http.MethodGet:
			writeJSON(t, w, 200, user)
		case http.MethodPatch:
			writeJSON(t, w, 200, user)
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc("/api/v1/tenants/acme/directory/users/u1/password", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		writeJSON(t, w, 200, map[string]any{"uid": "u1", "updated": true})
	})

	c := newClient(t, mux)
	ctx := context.Background()

	users, err := c.ListUsers(ctx, "acme")
	if err != nil || len(users) != 1 || users[0].UID != "u1" {
		t.Fatalf("list users=%+v err=%v", users, err)
	}

	got, err := c.GetUser(ctx, "acme", "u1")
	if err != nil || got.Email != "a@example.test" {
		t.Fatalf("get user=%+v err=%v", got, err)
	}

	created, err := c.CreateUser(ctx, "acme", "Alice", "a@example.test", "s3cret-pass", []string{"admins"})
	if err != nil || created.UID != "u1" {
		t.Fatalf("create user=%+v err=%v", created, err)
	}
	if req := rec.last(); req.Method != http.MethodPost || !strings.Contains(req.Body, `"password":"s3cret-pass"`) || !strings.Contains(req.Body, `"groups":["admins"]`) {
		t.Fatalf("create user request=%+v", req)
	}

	disabled := true
	updated, err := c.UpdateUser(ctx, "acme", "u1", UserUpdate{Name: strPtr("Alice B"), Disabled: &disabled})
	if err != nil || updated.UID != "u1" {
		t.Fatalf("update user=%+v err=%v", updated, err)
	}
	if req := rec.last(); req.Method != http.MethodPatch || !strings.Contains(req.Body, `"disabled":true`) {
		t.Fatalf("update user request=%+v", req)
	}

	if err := c.SetUserPassword(ctx, "acme", "u1", "new-pass-1"); err != nil {
		t.Fatalf("set password err=%v", err)
	}
	if req := rec.last(); req.Method != http.MethodPost || !strings.Contains(req.Body, `"password":"new-pass-1"`) {
		t.Fatalf("set password request=%+v", req)
	}

	if err := c.DeleteUser(ctx, "acme", "u1"); err != nil {
		t.Fatalf("delete user err=%v", err)
	}
}

func TestClientExtendedGroupMembers(t *testing.T) {
	mux := http.NewServeMux()
	rec := &recordingServer{}
	member := map[string]any{"uid": "u1", "kind": "user", "tenantUid": "ten-1", "name": "Alice", "email": "a@example.test"}
	mux.HandleFunc("/api/v1/tenants/acme/groups/g1/members", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		switch r.Method {
		case http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"items": []any{member}})
		case http.MethodPost:
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			writeJSON(t, w, 201, map[string]any{"groupUid": "g1", "principalUid": body["principalUid"]})
		}
	})
	mux.HandleFunc("/api/v1/tenants/acme/groups/g1/members/u1", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		w.WriteHeader(http.StatusNoContent)
	})

	c := newClient(t, mux)
	ctx := context.Background()

	if err := c.AddGroupMember(ctx, "acme", "g1", "u1"); err != nil {
		t.Fatalf("add member err=%v", err)
	}
	if req := rec.last(); req.Method != http.MethodPost || !strings.Contains(req.Body, `"principalUid":"u1"`) {
		t.Fatalf("add member request=%+v", req)
	}

	members, err := c.ListGroupMembers(ctx, "acme", "g1")
	if err != nil || len(members) != 1 || members[0].UID != "u1" {
		t.Fatalf("list members=%+v err=%v", members, err)
	}

	if err := c.RemoveGroupMember(ctx, "acme", "g1", "u1"); err != nil {
		t.Fatalf("remove member err=%v", err)
	}
	if req := rec.last(); req.Method != http.MethodDelete || req.Path != "/api/v1/tenants/acme/groups/g1/members/u1" {
		t.Fatalf("remove member request=%+v", req)
	}
}

func TestClientExtendedApplications(t *testing.T) {
	mux := http.NewServeMux()
	rec := &recordingServer{}
	mux.HandleFunc("/api/v1/tenants/acme/applications/app-1", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		if r.Method == http.MethodPatch {
			writeJSON(t, w, 200, map[string]any{"application": map[string]any{"clientId": "app-1", "name": "demo2", "public": false, "redirectUris": []string{"https://demo.example.test/cb2"}, "scopes": []string{"openid"}}, "clientSecret": "new-secret"})
			return
		}
		writeJSON(t, w, 200, map[string]any{"clientId": "app-1", "name": "demo"})
	})
	mux.HandleFunc("/api/v1/tenants/acme/applications/app-1/secret", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		writeJSON(t, w, 200, map[string]any{"clientId": "app-1", "clientSecret": "rotated-secret"})
	})

	c := newClient(t, mux)
	ctx := context.Background()

	updated, err := c.UpdateApplication(ctx, "acme", "app-1", ApplicationUpdate{Name: strPtr("demo2")})
	if err != nil || updated.Application.Name != "demo2" || updated.ClientSecret != "new-secret" {
		t.Fatalf("update app=%+v err=%v", updated, err)
	}
	if req := rec.last(); req.Method != http.MethodPatch || req.Path != "/api/v1/tenants/acme/applications/app-1" || !strings.Contains(req.Body, `"name":"demo2"`) {
		t.Fatalf("update app request=%+v", req)
	}

	secret, err := c.RotateApplicationSecret(ctx, "acme", "app-1")
	if err != nil || secret != "rotated-secret" {
		t.Fatalf("rotate secret=%q err=%v", secret, err)
	}
	if req := rec.last(); req.Method != http.MethodPost || req.Path != "/api/v1/tenants/acme/applications/app-1/secret" {
		t.Fatalf("rotate secret request=%+v", req)
	}
}

func TestClientExtendedResourceBackupsAndActions(t *testing.T) {
	mux := http.NewServeMux()
	rec := &recordingServer{}
	base := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/main"
	mux.HandleFunc(base+"/actions/restart", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		writeJSON(t, w, 200, map[string]any{"uid": "op-1", "status": "Succeeded"})
	})
	mux.HandleFunc(base+"/backups", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		switch r.Method {
		case http.MethodPost:
			writeJSON(t, w, 200, map[string]any{"backup": map[string]any{"uid": "bu-1", "resourceUid": "res-1", "path": "/backups/res-1.tar.gz", "sizeBytes": 42}, "operation": map[string]any{"uid": "op-2", "status": "Succeeded"}})
		case http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"items": []any{map[string]any{"uid": "bu-1", "resourceUid": "res-1", "path": "/backups/res-1.tar.gz", "sizeBytes": 42}}})
		}
	})
	mux.HandleFunc(base+"/backups/bu-1", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(t, w, 200, map[string]any{"uid": "bu-1", "resourceUid": "res-1", "path": "/backups/res-1.tar.gz", "sizeBytes": 42})
	})
	mux.HandleFunc(base+"/secrets/db/reveal", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		writeJSON(t, w, 200, map[string]any{"name": "db", "value": "secret-value"})
	})

	c := newClient(t, mux)
	ctx := context.Background()

	op, err := c.ResourceActionOperation(ctx, "acme", "prod", "data", "db", "postgresql", "main", "restart", map[string]any{"force": true})
	if err != nil || op.Status != "Succeeded" {
		t.Fatalf("action op=%+v err=%v", op, err)
	}
	if req := rec.last(); req.Method != http.MethodPost || req.Path != base+"/actions/restart" || !strings.Contains(req.Body, `"force":true`) {
		t.Fatalf("action request=%+v", req)
	}

	backup, bop, err := c.CreateResourceBackup(ctx, "acme", "prod", "data", "db", "postgresql", "main")
	if err != nil || backup.UID != "bu-1" || bop.Status != "Succeeded" {
		t.Fatalf("create backup=%+v op=%+v err=%v", backup, bop, err)
	}

	backups, err := c.ListResourceBackups(ctx, "acme", "prod", "data", "db", "postgresql", "main")
	if err != nil || len(backups) != 1 || backups[0].UID != "bu-1" {
		t.Fatalf("list backups=%+v err=%v", backups, err)
	}

	got, err := c.GetResourceBackup(ctx, "acme", "prod", "data", "db", "postgresql", "main", "bu-1")
	if err != nil || got.Path != "/backups/res-1.tar.gz" {
		t.Fatalf("get backup=%+v err=%v", got, err)
	}

	if err := c.DeleteResourceBackup(ctx, "acme", "prod", "data", "db", "postgresql", "main", "bu-1"); err != nil {
		t.Fatalf("delete backup err=%v", err)
	}

	secret, err := c.RevealSecret(ctx, "acme", "prod", "data", "db", "postgresql", "main", "db")
	if err != nil || secret != "secret-value" {
		t.Fatalf("reveal secret=%q err=%v", secret, err)
	}
	if req := rec.last(); req.Method != http.MethodPost || req.Path != base+"/secrets/db/reveal" {
		t.Fatalf("reveal request=%+v", req)
	}
}

func TestClientExtendedVault(t *testing.T) {
	mux := http.NewServeMux()
	rec := &recordingServer{}
	base := "/api/v1/tenants/acme/vault/sets"
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeJSON(t, w, 201, map[string]any{"uid": "v1", "name": body["name"], "entryCount": 2, "keyVersion": 1, "version": 1})
	})
	mux.HandleFunc(base+"/v1", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		switch r.Method {
		case http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"uid": "v1", "name": "GitHub", "entryCount": 2, "keyVersion": 1, "version": 1})
		case http.MethodPut:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			writeJSON(t, w, 200, map[string]any{"uid": "v1", "name": body["name"], "entryCount": 2, "keyVersion": 1, "version": 2})
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc(base+"/v1/reveal", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		writeJSON(t, w, 200, map[string]any{"uid": "v1", "name": "GitHub", "entryCount": 2, "keyVersion": 1, "version": 1, "entries": map[string]string{"token": "gh-secret"}})
	})
	mux.HandleFunc(base+"/v1/rotate", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		writeJSON(t, w, 200, map[string]any{"uid": "v1", "name": "GitHub", "entryCount": 2, "keyVersion": 2, "version": 3})
	})

	c := newClient(t, mux)
	ctx := context.Background()

	created, err := c.CreateVaultSet(ctx, "acme", "GitHub", map[string]string{"token": "gh-secret", "user": "u"})
	if err != nil || created.UID != "v1" || created.Version != 1 {
		t.Fatalf("create vault=%+v err=%v", created, err)
	}
	if req := rec.last(); req.Method != http.MethodPost || !strings.Contains(req.Body, `"token":"gh-secret"`) {
		t.Fatalf("create vault request=%+v", req)
	}

	got, err := c.GetVaultSet(ctx, "acme", "v1")
	if err != nil || got.Name != "GitHub" {
		t.Fatalf("get vault=%+v err=%v", got, err)
	}

	updated, err := c.UpdateVaultSet(ctx, "acme", "v1", "GitHub Pro", map[string]string{"token": "new-gh"}, 1)
	if err != nil || updated.Version != 2 {
		t.Fatalf("update vault=%+v err=%v", updated, err)
	}
	if req := rec.last(); req.Method != http.MethodPut || req.IfMatch != `"1"` {
		t.Fatalf("update vault request=%+v", req)
	}

	revealed, err := c.RevealVaultSet(ctx, "acme", "v1")
	if err != nil || revealed.Entries["token"] != "gh-secret" {
		t.Fatalf("reveal vault=%+v err=%v", revealed, err)
	}

	rotated, err := c.RotateVaultSet(ctx, "acme", "v1", 2)
	if err != nil || rotated.KeyVersion != 2 || rotated.Version != 3 {
		t.Fatalf("rotate vault=%+v err=%v", rotated, err)
	}
	if req := rec.last(); req.Method != http.MethodPost || req.Path != base+"/v1/rotate" || req.IfMatch != `"2"` {
		t.Fatalf("rotate vault request=%+v", req)
	}

	if err := c.DeleteVaultSet(ctx, "acme", "v1", 3); err != nil {
		t.Fatalf("delete vault err=%v", err)
	}
	if req := rec.last(); req.Method != http.MethodDelete || req.IfMatch != `"3"` {
		t.Fatalf("delete vault request=%+v", req)
	}
}

func TestClientExtendedTransit(t *testing.T) {
	mux := http.NewServeMux()
	rec := &recordingServer{}
	base := "/api/v1/tenants/acme/transit/keys"
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeJSON(t, w, 201, map[string]any{"uid": "tk-1", "name": body["name"], "type": body["type"], "derived": body["derived"], "convergent": body["convergent"], "latestVersion": 1, "minEncryptionVersion": 0})
	})
	mux.HandleFunc(base+"/orders", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		switch r.Method {
		case http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"uid": "tk-1", "name": "orders", "type": "aes256-gcm96", "derived": false, "convergent": false, "latestVersion": 1, "minEncryptionVersion": 0, "versions": []any{map[string]any{"version": 1, "keyFingerprint": "fp-1"}}})
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc(base+"/orders/rotate", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		writeJSON(t, w, 200, map[string]any{"uid": "tk-1", "name": "orders", "type": "aes256-gcm96", "derived": false, "convergent": false, "latestVersion": 2, "minEncryptionVersion": 1})
	})

	c := newClient(t, mux)
	ctx := context.Background()

	created, err := c.CreateTransitKey(ctx, "acme", "orders", "aes256-gcm96", true, false)
	if err != nil || created.LatestVersion != 1 || !created.Derived {
		t.Fatalf("create transit=%+v err=%v", created, err)
	}
	if req := rec.last(); req.Method != http.MethodPost || !strings.Contains(req.Body, `"derived":true`) {
		t.Fatalf("create transit request=%+v", req)
	}

	got, err := c.GetTransitKey(ctx, "acme", "orders")
	if err != nil || got.LatestVersion != 1 || len(got.Versions) != 1 {
		t.Fatalf("get transit=%+v err=%v", got, err)
	}

	rotated, err := c.RotateTransitKey(ctx, "acme", "orders", 1, 1)
	if err != nil || rotated.LatestVersion != 2 {
		t.Fatalf("rotate transit=%+v err=%v", rotated, err)
	}
	if req := rec.last(); req.Method != http.MethodPost || req.IfMatch != `"1"` || !strings.Contains(req.Body, `"minEncryptionVersion":1`) {
		t.Fatalf("rotate transit request=%+v", req)
	}

	if err := c.DeleteTransitKey(ctx, "acme", "orders"); err != nil {
		t.Fatalf("delete transit err=%v", err)
	}
}

func TestClientExtendedSettings(t *testing.T) {
	mux := http.NewServeMux()
	rec := &recordingServer{}
	base := "/api/v1/settings/identity"
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		switch r.Method {
		case http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"section": "identity", "version": 1, "value": json.RawMessage(`{"lockout":3}`)})
		case http.MethodPut:
			writeJSON(t, w, 200, map[string]any{"section": "identity", "version": 2, "value": json.RawMessage(`{"lockout":5}`)})
		case http.MethodDelete:
			writeJSON(t, w, 200, map[string]any{"section": "identity", "version": 3, "value": json.RawMessage(`{"lockout":3}`)})
		}
	})

	c := newClient(t, mux)
	ctx := context.Background()

	got, err := c.GetSetting(ctx, "identity")
	if err != nil || got.Version != 1 || got.Section != "identity" {
		t.Fatalf("get setting=%+v err=%v", got, err)
	}

	put, err := c.PutSetting(ctx, "identity", json.RawMessage(`{"lockout":5}`), 1)
	if err != nil || put.Version != 2 {
		t.Fatalf("put setting=%+v err=%v", put, err)
	}
	if req := rec.last(); req.Method != http.MethodPut || req.IfMatch != `"1"` || !strings.Contains(req.Body, `"lockout":5`) {
		t.Fatalf("put setting request=%+v", req)
	}

	reset, err := c.ResetSetting(ctx, "identity", 2)
	if err != nil || reset.Version != 3 {
		t.Fatalf("reset setting=%+v err=%v", reset, err)
	}
	if req := rec.last(); req.Method != http.MethodDelete || req.IfMatch != `"2"` {
		t.Fatalf("reset setting request=%+v", req)
	}
}

func TestClientExtendedGetResourceUID(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/main", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{"uid": "res-1", "name": "main", "provider": "db", "type": "postgresql"})
	})

	c := newClient(t, mux)
	ctx := context.Background()

	uid, err := c.GetResourceUID(ctx, "acme", "prod", "data", "db", "postgresql", "main")
	if err != nil || uid != "res-1" {
		t.Fatalf("get resource uid=%q err=%v", uid, err)
	}
}

func TestClientExtendedErrorMapping(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tenants/acme/subscriptions/missing", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "souscription introuvable"}})
	})
	mux.HandleFunc("/api/v1/tenants/acme/subscriptions", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 409, map[string]any{"error": map[string]any{"code": "conflict", "message": "souscription existante"}})
	})

	c := newClient(t, mux)
	ctx := context.Background()

	if _, err := c.GetSubscription(ctx, "acme", "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	_, err := c.CreateSubscription(ctx, "acme", "gold", "premium")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 409 || apiErr.Code != "conflict" {
		t.Fatalf("expected APIError 409 conflict, got %v", err)
	}
}

func TestClientExtendedResourceLookupsAndResourceLocks(t *testing.T) {
	mux := http.NewServeMux()
	rec := &recordingServer{}
	res := map[string]any{
		"uid": "res-1", "id": "acme/prod/data/db/postgresql/orders", "name": "orders",
		"provider": "db", "type": "postgresql", "plan": "small", "etag": "3",
		"spec": map[string]any{"storageGb": 10}, "outputs": map[string]any{"port": 5432},
		"secretRefs": map[string]any{"password": "secret://orders/password"},
		"status":     map[string]any{"provisioningState": "Succeeded", "health": "Healthy"},
	}
	mux.HandleFunc("/api/v1/tenants/acme/resources/res-1", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		writeJSON(t, w, 200, res)
	})
	mux.HandleFunc("/api/v1/catalog", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		writeJSON(t, w, 200, map[string]any{"items": []any{
			map[string]any{"provider": "db", "kind": "postgresql", "name": "PostgreSQL", "description": "Managed PostgreSQL"},
		}})
	})
	lock := map[string]any{"uid": "lock-2", "scopeType": "resource", "scopeUid": "res-1", "name": "freeze", "kind": "ReadOnly"}
	mux.HandleFunc("/api/v1/tenants/acme/projects/prod/resourceGroups/data/resources/res-1/locks", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		writeJSON(t, w, 200, map[string]any{"items": []any{lock}})
	})

	c := newClient(t, mux)
	ctx := context.Background()

	got, err := c.GetResourceByUID(ctx, "acme", "res-1")
	if err != nil || got.UID != "res-1" || got.ETag != "3" || got.Status.Health != "Healthy" {
		t.Fatalf("get resource by uid=%+v err=%v", got, err)
	}
	if req := rec.last(); req.Method != http.MethodGet || req.Path != "/api/v1/tenants/acme/resources/res-1" {
		t.Fatalf("get resource by uid request=%+v", req)
	}

	catalog, err := c.ListCatalog(ctx)
	if err != nil || len(catalog) != 1 || catalog[0].Provider != "db" || catalog[0].Kind != "postgresql" {
		t.Fatalf("catalog=%+v err=%v", catalog, err)
	}
	if req := rec.last(); req.Method != http.MethodGet || req.Path != "/api/v1/catalog" {
		t.Fatalf("catalog request=%+v", req)
	}

	locks, err := c.ListResourceLocks(ctx, "acme", "prod", "data", "res-1")
	if err != nil || len(locks) != 1 || locks[0].ScopeType != "resource" || locks[0].Name != "freeze" {
		t.Fatalf("list resource locks=%+v err=%v", locks, err)
	}
	if req := rec.last(); req.Method != http.MethodGet || req.Path != "/api/v1/tenants/acme/projects/prod/resourceGroups/data/resources/res-1/locks" {
		t.Fatalf("list resource locks request=%+v", req)
	}
}

func strPtr(s string) *string { return &s }
