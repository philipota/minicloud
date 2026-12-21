package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/philipota/arp-homelab/portal/internal/catalog"
)

func newFakeLLDAP(t *testing.T) (*httptest.Server, *int32) {
	t.Helper()
	var logins int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/simple/login":
			atomic.AddInt32(&logins, 1)
			var body struct {
				Username string `json:"username"`
				Password string `json:"password"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Username != "admin" || body.Password != "lldap-secret" {
				http.Error(w, "bad credentials", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"token": "lldap-admin-token", "refreshToken": "refresh"})
		case "/api/graphql":
			if r.Header.Get("Authorization") != "Bearer lldap-admin-token" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			raw, _ := io.ReadAll(r.Body)
			query := string(raw)
			w.Header().Set("Content-Type", "application/json")
			switch {
			case strings.Contains(query, "DirectoryUsers"):
				_, _ = w.Write([]byte(`{"data":{"users":[
					{"id":"alice","email":"alice@example.test","displayName":"Alice Martin","firstName":"Alice","lastName":"Martin","groups":[{"id":1,"displayName":"admins"},{"id":2,"displayName":"users"}]},
					{"id":"bob","email":"bob@example.test","displayName":"Benoit Lecteur","firstName":"Benoit","lastName":"Lecteur","groups":[{"id":2,"displayName":"users"}]}
				]}}`))
			case strings.Contains(query, "DirectoryGroups"):
				_, _ = w.Write([]byte(`{"data":{"groups":[
					{"id":1,"displayName":"admins","users":[{"id":"alice","email":"alice@example.test","displayName":"Alice Martin"}]},
					{"id":2,"displayName":"users","users":[{"id":"alice","email":"alice@example.test","displayName":"Alice Martin"},{"id":"bob","email":"bob@example.test","displayName":"Benoit Lecteur"}]}
				]}}`))
			default:
				_, _ = w.Write([]byte(`{"errors":[{"message":"unexpected query"}]}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &logins
}

func TestHumaIdentityAndDirectoryEndpoints(t *testing.T) {
	p := newTestPortal(t, []string{"admins", "users"}, "alice")
	if _, err := p.srv.store.Create(catalog.ServiceInput{
		ID: "directory", Name: "Annuaire", Category: "Plateforme",
		URLPublic: "https://lldap-ui.example.test", URLInternal: "https://lldap-ui.home.lab",
		Unit: "lldap.service", Tags: []string{"ldap"},
	}, 0); err != nil {
		t.Fatal(err)
	}
	fakeLLDAP, logins := newFakeLLDAP(t)
	client, err := newDirectoryClient(fakeLLDAP.URL, "admin", "lldap-secret", "")
	if err != nil {
		t.Fatal(err)
	}
	p.srv.directory = client

	admin, _ := p.adminSession(t)

	res := mustDo(t, admin, "GET", p.ts.URL+"/api/v1/identity", nil, nil)
	identityBody := readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("identity = %d body=%s", res.StatusCode, identityBody)
	}
	var identity struct {
		Provider struct {
			Name        string   `json:"name"`
			Issuer      string   `json:"issuer"`
			AdminGroup  string   `json:"admin_group"`
			PasskeysURL string   `json:"passkeys_url"`
			AuthMethods []string `json:"auth_methods"`
		} `json:"provider"`
		User struct {
			Username string   `json:"username"`
			Groups   []string `json:"groups"`
		} `json:"user"`
		Role      string   `json:"role"`
		Groups    []string `json:"groups"`
		Directory struct {
			Provider   string `json:"provider"`
			Configured bool   `json:"configured"`
			URL        string `json:"url"`
		} `json:"directory"`
	}
	if err := json.Unmarshal([]byte(identityBody), &identity); err != nil {
		t.Fatalf("identity JSON: %v", err)
	}
	if identity.Provider.Name != "Authelia" || identity.Provider.Issuer != p.oidc.server.URL ||
		identity.Provider.AdminGroup != "admins" || !strings.HasSuffix(identity.Provider.PasskeysURL, "/settings/two-factor-authentication") ||
		len(identity.Provider.AuthMethods) < 3 {
		t.Fatalf("identity provider = %+v", identity.Provider)
	}
	if identity.User.Username != "alice" || identity.Role != "admin" || len(identity.Groups) < 2 {
		t.Fatalf("identity user/role = %+v", identity)
	}
	if identity.Directory.Provider != "LLDAP" || !identity.Directory.Configured || identity.Directory.URL != "https://lldap-ui.example.test" {
		t.Fatalf("identity directory = %+v", identity.Directory)
	}
	_ = res.Body.Close()

	res = mustDo(t, admin, "GET", p.ts.URL+"/api/v1/directory/users", nil, nil)
	usersBody := readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("directory users = %d body=%s", res.StatusCode, usersBody)
	}
	var users struct {
		Items []DirectoryUser `json:"items"`
		Total int             `json:"total"`
	}
	if err := json.Unmarshal([]byte(usersBody), &users); err != nil {
		t.Fatalf("users JSON: %v", err)
	}
	if users.Total != 2 || len(users.Items) != 2 {
		t.Fatalf("users response = %+v", users)
	}
	var alice, bob DirectoryUser
	for _, u := range users.Items {
		switch u.ID {
		case "alice":
			alice = u
		case "bob":
			bob = u
		}
	}
	if alice.ID != "alice" || !alice.IsAdmin || len(alice.Groups) != 2 || alice.Email != "alice@example.test" {
		t.Fatalf("alice = %+v", alice)
	}
	if bob.ID != "bob" || bob.IsAdmin || len(bob.Groups) != 1 {
		t.Fatalf("bob = %+v", bob)
	}
	_ = res.Body.Close()

	res = mustDo(t, admin, "GET", p.ts.URL+"/api/v1/directory/groups", nil, nil)
	groupsBody := readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("directory groups = %d body=%s", res.StatusCode, groupsBody)
	}
	var groups struct {
		Items []DirectoryGroup `json:"items"`
		Total int              `json:"total"`
	}
	if err := json.Unmarshal([]byte(groupsBody), &groups); err != nil {
		t.Fatalf("groups JSON: %v", err)
	}
	if groups.Total != 2 || len(groups.Items) != 2 {
		t.Fatalf("groups response = %+v", groups)
	}
	var adminsGroup DirectoryGroup
	for _, g := range groups.Items {
		if g.DisplayName == "admins" {
			adminsGroup = g
		}
	}
	if adminsGroup.ID != 1 || !adminsGroup.IsAdminGroup || len(adminsGroup.Members) != 1 || adminsGroup.Members[0].ID != "alice" {
		t.Fatalf("admins group = %+v", adminsGroup)
	}
	_ = res.Body.Close()
	if got := atomic.LoadInt32(logins); got != 1 {
		t.Fatalf("LLDAP logins should be cached, got %d", got)
	}

	// Viewer can read their identity but never the directory (admin-only).
	_, viewerToken, err := p.srv.sessions.create(User{Username: "bob", Name: "Benoit Lecteur", Groups: []string{"users"}})
	if err != nil {
		t.Fatal(err)
	}
	vreq, _ := http.NewRequest("GET", p.ts.URL+"/api/v1/identity", nil)
	vreq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: viewerToken})
	res = mustDoClient(t, &http.Client{}, vreq)
	var viewerIdentity struct {
		Role string `json:"role"`
	}
	if err := json.NewDecoder(res.Body).Decode(&viewerIdentity); err != nil || res.StatusCode != http.StatusOK || viewerIdentity.Role != "viewer" {
		t.Fatalf("viewer identity = %d %+v", res.StatusCode, viewerIdentity)
	}
	_ = res.Body.Close()
	for _, path := range []string{"/api/v1/directory/users", "/api/v1/directory/groups"} {
		req, _ := http.NewRequest("GET", p.ts.URL+path, nil)
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: viewerToken})
		res = mustDoClient(t, &http.Client{}, req)
		if res.StatusCode != http.StatusForbidden {
			t.Fatalf("viewer %s = %d", path, res.StatusCode)
		}
		_ = res.Body.Close()
	}

	// Without an LLDAP client, identity reports configured=false and directory
	// endpoints return a clean 503 instead of leaking errors.
	p2 := newTestPortal(t, []string{"admins"}, "alice")
	admin2, _ := p2.adminSession(t)
	res = mustDo(t, admin2, "GET", p2.ts.URL+"/api/v1/identity", nil, nil)
	var identity2 struct {
		Directory struct {
			Configured bool `json:"configured"`
		} `json:"directory"`
	}
	if err := json.NewDecoder(res.Body).Decode(&identity2); err != nil || res.StatusCode != http.StatusOK || identity2.Directory.Configured {
		t.Fatalf("disabled directory identity = %d %+v", res.StatusCode, identity2)
	}
	_ = res.Body.Close()
	res = mustDo(t, admin2, "GET", p2.ts.URL+"/api/v1/directory/users", nil, nil)
	body2 := readAll(t, res)
	if res.StatusCode != http.StatusServiceUnavailable || !strings.Contains(body2, `"code":"directory_disabled"`) {
		t.Fatalf("disabled directory users = %d %s", res.StatusCode, body2)
	}
	_ = res.Body.Close()
}
