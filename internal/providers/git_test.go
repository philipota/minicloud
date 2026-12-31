package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/resources"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

type gitExecCall struct {
	Command []string
	Env     map[string]string
	Stdin   string
}

type gitUserState struct {
	Email    string
	Password string
}

type gitAuthState struct {
	Provider     string
	Key          string
	Secret       string
	DiscoveryURL string
	Scopes       string
	GroupClaim   string
	AdminGroup   string
}

type gitFakeRuntime struct {
	*fakeRuntime
	mu    sync.Mutex
	calls []gitExecCall
	users map[string]gitUserState
	auths map[string]gitAuthState
}

func (f *gitFakeRuntime) Exec(ctx context.Context, resourceUID string, command []string, env map[string]string, stdin []byte) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	copiedEnv := map[string]string{}
	for k, v := range env {
		copiedEnv[k] = v
	}
	f.calls = append(f.calls, gitExecCall{Command: append([]string(nil), command...), Env: copiedEnv, Stdin: string(stdin)})
	if len(command) < 3 || command[0] != "forgejo" || command[1] != "admin" {
		return nil, fmt.Errorf("commande inattendue: %v", command)
	}
	flag := func(name string) string {
		for i := 0; i+1 < len(command); i++ {
			if command[i] == name {
				return command[i+1]
			}
		}
		return ""
	}
	switch command[2] {
	case "user":
		if len(command) < 4 {
			return nil, fmt.Errorf("sous-commande user manquante")
		}
		switch command[3] {
		case "list":
			names := make([]string, 0, len(f.users))
			for n := range f.users {
				names = append(names, n)
			}
			sort.Strings(names)
			var b strings.Builder
			for _, n := range names {
				fmt.Fprintf(&b, "%s %s\n", n, f.users[n].Email)
			}
			return []byte(b.String()), nil
		case "create":
			username := flag("--username")
			if username == "" {
				username = flag("-u")
			}
			if username == "" {
				return nil, fmt.Errorf("username requis")
			}
			if _, exists := f.users[username]; exists {
				return nil, fmt.Errorf("utilisateur déjà existant")
			}
			password := flag("--password")
			if password == "" {
				password = string(stdin)
			}
			f.users[username] = gitUserState{Email: flag("--email"), Password: password}
			return []byte("created\n"), nil
		case "delete":
			username := flag("--username")
			delete(f.users, username)
			return nil, nil
		case "change-password":
			username := flag("--username")
			u, ok := f.users[username]
			if !ok {
				return nil, fmt.Errorf("utilisateur introuvable")
			}
			password := flag("--password")
			if password == "" {
				password = string(stdin)
			}
			u.Password = password
			f.users[username] = u
			return nil, nil
		}
	case "auth":
		if len(command) < 4 {
			return nil, fmt.Errorf("sous-commande auth manquante")
		}
		switch command[3] {
		case "list":
			names := make([]string, 0, len(f.auths))
			for n := range f.auths {
				names = append(names, n)
			}
			sort.Strings(names)
			var b strings.Builder
			for i, n := range names {
				fmt.Fprintf(&b, "%d %s\n", i+1, n)
			}
			return []byte(b.String()), nil
		case "delete":
			id := flag("--id")
			names := make([]string, 0, len(f.auths))
			for n := range f.auths {
				names = append(names, n)
			}
			sort.Strings(names)
			for i, n := range names {
				if strconv.Itoa(i+1) == id {
					delete(f.auths, n)
					return nil, nil
				}
			}
			return nil, fmt.Errorf("source introuvable")
		case "add-oauth", "update-oauth":
			name := flag("--name")
			if name == "" {
				return nil, fmt.Errorf("nom auth requis")
			}
			if command[3] == "add-oauth" {
				if _, exists := f.auths[name]; exists {
					return nil, fmt.Errorf("source déjà existante")
				}
			} else if _, exists := f.auths[name]; !exists {
				return nil, fmt.Errorf("source introuvable")
			}
			secret := flag("--secret")
			state := f.auths[name]
			state.Provider = flag("--provider")
			if v := flag("--key"); v != "" {
				state.Key = v
			}
			if secret != "" {
				state.Secret = secret
			}
			if v := flag("--auto-discover-url"); v != "" {
				state.DiscoveryURL = v
			}
			if v := flag("--scopes"); v != "" {
				state.Scopes = v
			}
			if v := flag("--group-claim-name"); v != "" {
				state.GroupClaim = v
			}
			if v := flag("--admin-group"); v != "" {
				state.AdminGroup = v
			}
			f.auths[name] = state
			return nil, nil
		}
	}
	return nil, fmt.Errorf("commande non supportée: %v", command)
}

func (f *gitFakeRuntime) callsMatching(prefix string) []gitExecCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []gitExecCall
	for _, c := range f.calls {
		if strings.HasPrefix(strings.Join(c.Command, " "), prefix) {
			out = append(out, c)
		}
	}
	return out
}

func (f *gitFakeRuntime) allCallsText() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var b strings.Builder
	for _, c := range f.calls {
		b.WriteString(strings.Join(c.Command, " "))
		b.WriteString("\n")
	}
	return b.String()
}

func setupGitEnvironment(t *testing.T) (*catalog.Registry, *resources.Service, *secrets.Service, *gitFakeRuntime, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, _ := secrets.LoadOrCreateKey(filepath.Join(dir, "k.key"))
	sec, _ := secrets.NewService(st, key)
	rt := &gitFakeRuntime{fakeRuntime: &fakeRuntime{}, users: map[string]gitUserState{}, auths: map[string]gitAuthState{}}
	cat := catalog.NewRegistry()
	rsvc := resources.NewService(st, cat, operations.NewManager(st, audit.NewLogger(st)), audit.NewLogger(st), quota.NewService(st))
	if err := RegisterAll(cat, rsvc, rt, sec, st); err != nil {
		t.Fatal(err)
	}
	tu, _ := domain.NewUID()
	pu, _ := domain.NewUID()
	gu, _ := domain.NewUID()
	_ = st.CreateTenant(ctx, domain.Tenant{UID: tu, Name: "acme"})
	_ = st.CreateProject(ctx, domain.Project{UID: pu, TenantUID: tu, Name: "prod"})
	_ = st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: gu, ProjectUID: pu, Name: "data"})
	return cat, rsvc, sec, rt, st
}

var _ cloudruntime.Execer = (*gitFakeRuntime)(nil)

func TestGitProviderForgejoPrivateEnvDefaults(t *testing.T) {
	_, rsvc, _, _, _ := setup(t)
	prov, ok := rsvc.Provider("dev", "git")
	if !ok {
		t.Fatal("dev/git provider missing")
	}
	gitProv, ok := prov.(*gitProvider)
	if !ok {
		t.Fatalf("dev/git provider type=%T", prov)
	}
	env := gitProv.env(domain.Resource{Spec: json.RawMessage(`{"host":"git.acme.example"}`)})
	for key, want := range map[string]string{
		"FORGEJO__server__LANDING_PAGE":                       "login",
		"FORGEJO__service__REQUIRE_SIGNIN_VIEW":               "true",
		"FORGEJO__explore__REQUIRE_SIGNIN_VIEW":               "true",
		"FORGEJO__service_0X2E_explore__REQUIRE_SIGNIN_VIEW":  "true",
		"FORGEJO__repository__DEFAULT_PRIVATE":                "private",
		"FORGEJO__repository__FORCE_PRIVATE":                  "true",
		"FORGEJO__service__DEFAULT_USER_VISIBILITY":           "private",
		"FORGEJO__service__DEFAULT_ORG_VISIBILITY":            "private",
		"FORGEJO__service__DEFAULT_ALLOW_CREATE_ORGANIZATION": "false",
		"FORGEJO__admin__DISABLE_REGULAR_ORG_CREATION":        "true",
	} {
		if env[key] != want {
			t.Fatalf("forgejo env %s=%q want %q", key, env[key], want)
		}
	}
	if env["FORGEJO__server__ROOT_URL"] != "https://git.acme.example/" {
		t.Fatalf("forgejo root URL=%q", env["FORGEJO__server__ROOT_URL"])
	}
	command := strings.Join(gitProv.command, " ")
	if strings.Contains(command, "REQUIRE_SIGNIN_VIEW=false") {
		t.Fatalf("forgejo wrapper still generates insecure app.ini: %s", command)
	}
}

func TestGitProviderManagedOIDCClient(t *testing.T) {
	_, rsvc, sec, rt, st := setupGitEnvironment(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]

	vaultUID, _ := domain.NewUID()
	vault := domain.Resource{
		UID: vaultUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "security", "keyvault", "secrets"),
		Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`),
		SecretRefs: map[string]string{},
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}

	prov, ok := rsvc.Provider("dev", "git")
	if !ok {
		t.Fatal("dev/git provider missing")
	}
	uid, _ := domain.NewUID()
	specRaw, _ := json.Marshal(map[string]any{
		"storageGb": 10, "image": "codeberg.org/forgejo/forgejo:13@sha256:d05b9e587f02a746784d42c815c486b1d4f138646128f990a841833f513fe088", "vault": "secrets",
		"host": "git.acme.example", "exposure": "public",
		"oidc": map[string]any{"name": "minicloud", "issuer": "https://cloud.example.test/identity/acme/v1", "managed": true, "scopes": []string{"openid", "profile", "email", "groups"}},
	})
	r := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "dev", "git", "git"),
		Name: "git", Provider: "dev", Type: "git", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small", Spec: specRaw,
	}
	status, out, refs, err := prov.Apply(ctx, domain.Operation{UID: "op-git-managed-1"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("git managed apply status=%+v err=%v", status, err)
	}
	if len(rt.callsMatching("forgejo admin auth add-oauth")) != 1 {
		t.Fatalf("expected add-oauth once: %s", rt.allCallsText())
	}
	oauthCall := rt.callsMatching("forgejo admin auth add-oauth")[0]
	cmdText := strings.Join(oauthCall.Command, " ")
	if !strings.Contains(cmdText, "--key minicloud-git") || !strings.Contains(cmdText, "--secret ") {
		t.Fatalf("managed add-oauth command=%v", oauthCall.Command)
	}
	if rt.auths["minicloud"].Key != store.GitManagedClientID || rt.auths["minicloud"].Secret == "" {
		t.Fatalf("managed oidc state=%+v", rt.auths["minicloud"])
	}
	// The identity store holds a non-empty secret hash for the managed client.
	client, err := st.GetOAuthClient(ctx, ten.UID, store.GitManagedClientID)
	if err != nil || strings.TrimSpace(client.SecretHash) == "" {
		t.Fatalf("managed git client hash missing: %+v err=%v", client, err)
	}
	if refs["gitOIDCClientSecret"] == "" || !strings.HasPrefix(refs["gitOIDCClientSecret"], "secret://") {
		t.Fatalf("managed oidc secret ref missing: %v", refs)
	}
	// The projected secret matches the one delivered to Forgejo.
	raw, err := sec.Reveal(ctx, ten.UID, refs["gitOIDCClientSecret"])
	if err != nil || string(raw) != rt.auths["minicloud"].Secret {
		t.Fatalf("managed secret mismatch: %q err=%v", raw, err)
	}

	// Idempotent second apply does not recreate the auth source.
	r.Outputs, r.SecretRefs = out, refs
	if _, _, _, err := prov.Apply(ctx, domain.Operation{UID: "op-git-managed-2"}, r); err != nil {
		t.Fatalf("repeat managed apply: %v", err)
	}
	if len(rt.callsMatching("forgejo admin auth add-oauth")) != 1 || len(rt.callsMatching("forgejo admin auth update-oauth")) != 0 {
		t.Fatalf("managed repeat recreated auth: %s", rt.allCallsText())
	}
}

func TestGitProviderAdminOIDCIdempotentAndUpdates(t *testing.T) {
	_, rsvc, sec, rt, st := setupGitEnvironment(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]

	vaultUID, _ := domain.NewUID()
	adminRef := "secret://" + vaultUID + "/forgejo-admin-password"
	oidcRef := "secret://" + vaultUID + "/forgejo-client-secret"
	if _, err := sec.Put(ctx, ten.UID, vaultUID, adminRef, []byte("admin-secret-1")); err != nil {
		t.Fatal(err)
	}
	if _, err := sec.Put(ctx, ten.UID, vaultUID, oidcRef, []byte("oidc-secret-1")); err != nil {
		t.Fatal(err)
	}
	vault := domain.Resource{
		UID: vaultUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "security", "keyvault", "secrets"),
		Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`),
		SecretRefs: map[string]string{"forgejo-admin-password": adminRef, "forgejo-client-secret": oidcRef},
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}

	prov, ok := rsvc.Provider("dev", "git")
	if !ok {
		t.Fatal("dev/git provider missing")
	}
	gitProv, ok := prov.(*gitProvider)
	if !ok {
		t.Fatalf("dev/git provider type=%T, want *gitProvider", prov)
	}
	emailAPICalls := 0
	emailServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		user, pass, ok := req.BasicAuth()
		if !ok || user != "root" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if req.Method == http.MethodGet && req.URL.Path == "/api/v1/repos/search" {
			_, _ = w.Write([]byte(`{"ok":true,"data":[]}`))
			return
		}
		if req.Method == http.MethodGet && (req.URL.Path == "/api/v1/admin/orgs" || req.URL.Path == "/api/v1/admin/users") {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		var body struct {
			Email string `json:"email"`
		}
		_ = json.NewDecoder(req.Body).Decode(&body)
		rt.mu.Lock()
		defer rt.mu.Unlock()
		state, exists := rt.users[user]
		if !exists || state.Password != pass || req.Method != http.MethodPatch || !strings.HasSuffix(req.URL.Path, "/api/v1/admin/users/root") {
			http.Error(w, "bad update", http.StatusUnprocessableEntity)
			return
		}
		state.Email = body.Email
		rt.users[user] = state
		emailAPICalls++
		w.WriteHeader(http.StatusOK)
	}))
	defer emailServer.Close()
	gitProv.apiBase = func(r domain.Resource, outputs map[string]any) string { return emailServer.URL }
	uid, _ := domain.NewUID()
	baseSpec := map[string]any{
		"storageGb": 10, "image": "codeberg.org/forgejo/forgejo:13@sha256:d05b9e587f02a746784d42c815c486b1d4f138646128f990a841833f513fe088", "vault": "secrets",
		"host": "git.acme.example", "exposure": "public",
		"admin": map[string]any{"username": "root", "email": "root@example.test", "passwordSecret": "forgejo-admin-password"},
		"oidc":  map[string]any{"name": "minicloud", "issuer": "https://cloud.example.test/identity/acme/v1", "clientId": "portal", "clientSecretSecret": "forgejo-client-secret", "scopes": []string{"openid", "profile", "email", "groups"}},
	}
	specRaw, _ := json.Marshal(baseSpec)
	r := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "dev", "git", "git"),
		Name: "git", Provider: "dev", Type: "git", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small", Spec: specRaw,
	}
	status, out, refs, err := prov.Apply(ctx, domain.Operation{UID: "op-git-1"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("git apply status=%+v err=%v", status, err)
	}
	gitSpec := rt.specs[len(rt.specs)-1]
	if gitSpec.Env["FORGEJO__server__ROOT_URL"] != "https://git.acme.example/" || gitSpec.Env["FORGEJO__server__DOMAIN"] != "git.acme.example" || gitSpec.Env["FORGEJO__service__DISABLE_REGISTRATION"] != "true" || gitSpec.Env["FORGEJO__oauth2_client__ENABLE_AUTO_REGISTRATION"] != "true" || gitSpec.Env["FORGEJO__oauth2_client__ACCOUNT_LINKING"] != "auto" {
		t.Fatalf("forgejo public env/registration mismatch: %v", gitSpec.Env)
	}
	for key, want := range map[string]string{
		"FORGEJO__server__LANDING_PAGE":                       "login",
		"FORGEJO__service__REQUIRE_SIGNIN_VIEW":               "true",
		"FORGEJO__explore__REQUIRE_SIGNIN_VIEW":               "true",
		"FORGEJO__service_0X2E_explore__REQUIRE_SIGNIN_VIEW":  "true",
		"FORGEJO__repository__DEFAULT_PRIVATE":                "private",
		"FORGEJO__repository__FORCE_PRIVATE":                  "true",
		"FORGEJO__service__DEFAULT_USER_VISIBILITY":           "private",
		"FORGEJO__service__DEFAULT_ORG_VISIBILITY":            "private",
		"FORGEJO__service__DEFAULT_ALLOW_CREATE_ORGANIZATION": "false",
		"FORGEJO__admin__DISABLE_REGULAR_ORG_CREATION":        "true",
	} {
		if gitSpec.Env[key] != want {
			t.Fatalf("forgejo private env %s=%q want %q (env=%v)", key, gitSpec.Env[key], want, gitSpec.Env)
		}
	}
	if strings.Contains(strings.Join(gitSpec.Command, " "), "REQUIRE_SIGNIN_VIEW=false") {
		t.Fatalf("forgejo wrapper still generates insecure app.ini: %v", gitSpec.Command)
	}
	if len(rt.callsMatching("forgejo admin user create")) != 1 || len(rt.callsMatching("forgejo admin auth add-oauth")) != 1 {
		t.Fatalf("expected create+add once, calls=%s", rt.allCallsText())
	}
	if rt.users["root"].Email != "root@example.test" || rt.users["root"].Password != "admin-secret-1" {
		t.Fatalf("admin state=%+v", rt.users["root"])
	}
	if rt.auths["minicloud"].Key != "portal" || rt.auths["minicloud"].Secret != "oidc-secret-1" ||
		rt.auths["minicloud"].GroupClaim != "groups" || rt.auths["minicloud"].AdminGroup != "admins" {
		t.Fatalf("oidc state=%+v", rt.auths["minicloud"])
	}
	if !strings.Contains(strings.Join(rt.callsMatching("forgejo admin user create")[0].Command, " "), "--username root") {
		t.Fatalf("official create CLI username flag missing: %v", rt.callsMatching("forgejo admin user create"))
	}
	createCall := rt.callsMatching("forgejo admin user create")[0]
	if strings.Contains(strings.Join(createCall.Command, " "), "admin-secret-1") {
		t.Fatalf("admin password leaked in argv: %v", createCall.Command)
	}
	if createCall.Stdin != "admin-secret-1" {
		t.Fatalf("admin password not delivered via stdin: %+v", createCall)
	}
	oauthCall := rt.callsMatching("forgejo admin auth add-oauth")[0]
	if !strings.Contains(strings.Join(oauthCall.Command, " "), "--secret oidc-secret-1") {
		t.Fatalf("add-oauth CLI secret flag missing: %v", oauthCall.Command)
	}
	if oauthCall.Stdin != "" {
		t.Fatalf("oauth secret must not be delivered via stdin: %+v", oauthCall)
	}
	rawOut, _ := json.Marshal(out)
	if strings.Contains(string(rawOut), "admin-secret-1") || strings.Contains(string(rawOut), "oidc-secret-1") {
		t.Fatalf("secret leaked in outputs: %s", rawOut)
	}
	if out["port"] == nil {
		t.Fatalf("runtime outputs missing: %v", out)
	}

	// Repeat apply with unchanged spec: no recreate and no update calls.
	r.Outputs, r.SecretRefs = out, refs
	_, out2, refs2, err := prov.Apply(ctx, domain.Operation{UID: "op-git-2"}, r)
	if err != nil {
		t.Fatalf("repeat apply: %v", err)
	}
	if len(rt.callsMatching("forgejo admin user create")) != 1 || len(rt.callsMatching("forgejo admin auth add-oauth")) != 1 {
		t.Fatalf("repeat recreated admin/auth: %s", rt.allCallsText())
	}
	if len(rt.callsMatching("forgejo admin user change-password")) != 0 || len(rt.callsMatching("forgejo admin auth update-oauth")) != 0 {
		t.Fatalf("repeat called updates: %s", rt.allCallsText())
	}

	// Change email, rotate admin password, change OIDC client id and rotate client secret.
	if _, err := sec.Rotate(ctx, ten.UID, adminRef, []byte("admin-secret-2")); err != nil {
		t.Fatal(err)
	}
	if _, err := sec.Rotate(ctx, ten.UID, oidcRef, []byte("oidc-secret-2")); err != nil {
		t.Fatal(err)
	}
	baseSpec["admin"].(map[string]any)["email"] = "root2@example.test"
	baseSpec["oidc"].(map[string]any)["clientId"] = "portal2"
	r.Outputs, r.SecretRefs = out2, refs2
	r.Spec, _ = json.Marshal(baseSpec)
	_, out3, refs3, err := prov.Apply(ctx, domain.Operation{UID: "op-git-3"}, r)
	if err != nil {
		t.Fatalf("update apply: %v", err)
	}
	if len(rt.callsMatching("forgejo admin user create")) != 1 || len(rt.callsMatching("forgejo admin auth add-oauth")) != 1 {
		t.Fatalf("update recreated admin/auth: %s", rt.allCallsText())
	}
	if len(rt.callsMatching("forgejo admin user change-password")) != 1 {
		t.Fatalf("update missed admin password: %s", rt.allCallsText())
	}
	changePwdCall := rt.callsMatching("forgejo admin user change-password")[0]
	if strings.Contains(strings.Join(changePwdCall.Command, " "), "admin-secret-2") {
		t.Fatalf("updated admin password leaked in argv: %v", changePwdCall.Command)
	}
	if changePwdCall.Stdin != "admin-secret-2" {
		t.Fatalf("updated admin password not delivered via stdin: %+v", changePwdCall)
	}
	if emailAPICalls != 1 {
		t.Fatalf("update missed admin email API call: calls=%d", emailAPICalls)
	}
	if len(rt.callsMatching("forgejo admin auth update-oauth")) != 1 {
		t.Fatalf("update missed oidc update: %s", rt.allCallsText())
	}
	updateOauthCall := rt.callsMatching("forgejo admin auth update-oauth")[0]
	if !strings.Contains(strings.Join(updateOauthCall.Command, " "), "--secret oidc-secret-2") {
		t.Fatalf("update-oauth CLI secret flag missing: %v", updateOauthCall.Command)
	}
	if updateOauthCall.Stdin != "" {
		t.Fatalf("updated oidc secret must not be delivered via stdin: %+v", updateOauthCall)
	}
	if rt.users["root"].Email != "root2@example.test" || rt.users["root"].Password != "admin-secret-2" {
		t.Fatalf("updated admin state=%+v", rt.users["root"])
	}
	if rt.auths["minicloud"].Key != "portal2" || rt.auths["minicloud"].Secret != "oidc-secret-2" {
		t.Fatalf("updated oidc state=%+v", rt.auths["minicloud"])
	}
	rawOut3, _ := json.Marshal(out3)
	if strings.Contains(string(rawOut3), "admin-secret-2") || strings.Contains(string(rawOut3), "oidc-secret-2") {
		t.Fatalf("updated secret leaked in outputs: %s", rawOut3)
	}

	// Removing admin and OIDC blocks deletes the previously managed backend
	// configuration and clears its metadata.
	r.Outputs, r.SecretRefs = out3, refs3
	r.Spec = json.RawMessage(`{"storageGb":10,"image":"codeberg.org/forgejo/forgejo:13@sha256:d05b9e587f02a746784d42c815c486b1d4f138646128f990a841833f513fe088","vault":"secrets"}`)
	_, out4, refs4, err := prov.Apply(ctx, domain.Operation{UID: "op-git-4"}, r)
	if err != nil {
		t.Fatalf("removal git apply: %v", err)
	}
	if len(rt.users) != 0 || len(rt.auths) != 0 {
		t.Fatalf("git admin/oidc not deleted: users=%v auths=%v", rt.users, rt.auths)
	}
	if len(rt.callsMatching("forgejo admin user delete")) != 1 || len(rt.callsMatching("forgejo admin auth delete")) != 1 {
		t.Fatalf("git delete commands missing: %s", rt.allCallsText())
	}
	if out4["gitAdminUser"] != nil || out4["gitOIDCName"] != nil {
		t.Fatalf("git metadata not cleared: %v", out4)
	}
	_ = refs4

	// Missing referenced secret fails clearly without leaking values.
	missingID, _ := domain.NewUID()
	missingSpec, _ := json.Marshal(map[string]any{
		"storageGb": 10, "vault": "secrets",
		"admin": map[string]any{"username": "root", "email": "root@example.test", "passwordSecret": "forgejo-missing"},
	})
	rMissing := r
	rMissing.UID, rMissing.ID, rMissing.Name, rMissing.Spec = missingID, domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "dev", "git", "git-missing"), "git-missing", missingSpec
	_, _, _, err = prov.Apply(ctx, domain.Operation{UID: "op-git-missing"}, rMissing)
	if err == nil || !strings.Contains(err.Error(), "forgejo-missing") {
		t.Fatalf("missing secret error=%v", err)
	}
}

type gitPrivacyFakeRepo struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	FullName    string `json:"full_name"`
	Private     bool   `json:"private"`
	Description string `json:"description"`
	Owner       struct {
		Login string `json:"login"`
	} `json:"owner"`
}

type gitPrivacyFakeOrg struct {
	Name                      string `json:"name"`
	Username                  string `json:"username"`
	FullName                  string `json:"full_name"`
	Description               string `json:"description"`
	Website                   string `json:"website"`
	Location                  string `json:"location"`
	Visibility                string `json:"visibility"`
	RepoAdminChangeTeamAccess bool   `json:"repo_admin_change_team_access"`
}

type gitPrivacyFakeUser struct {
	Login      string `json:"login"`
	Email      string `json:"email"`
	Visibility string `json:"visibility"`
}

type gitPrivacyFakeServer struct {
	t      *testing.T
	mu     sync.Mutex
	server *httptest.Server
	pass   string

	repos map[string]*gitPrivacyFakeRepo
	orgs  map[string]*gitPrivacyFakeOrg
	users map[string]*gitPrivacyFakeUser

	repoPatches  []string
	orgPatches   []string
	userPatches  []string
	emailPatches int

	requestCounts     map[string]int
	transientFailures []int

	failOn     string
	failStatus int
}

func newGitPrivacyFakeServer(t *testing.T, pass string) *gitPrivacyFakeServer {
	t.Helper()
	fake := &gitPrivacyFakeServer{
		t:             t,
		pass:          pass,
		repos:         map[string]*gitPrivacyFakeRepo{},
		orgs:          map[string]*gitPrivacyFakeOrg{},
		users:         map[string]*gitPrivacyFakeUser{},
		requestCounts: map[string]int{},
	}
	fake.server = httptest.NewServer(http.HandlerFunc(fake.handle))
	t.Cleanup(fake.server.Close)
	return fake
}

func writeGitPrivacyJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func gitPrivacyPage(keys []string, req *http.Request) []string {
	page, _ := strconv.Atoi(req.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	if limit < 1 {
		limit = 50
	}
	start := (page - 1) * limit
	if start > len(keys) {
		start = len(keys)
	}
	end := start + limit
	if end > len(keys) {
		end = len(keys)
	}
	return keys[start:end]
}

func sortedGitPrivacyKeys[T any](items map[string]*T) []string {
	keys := make([]string, 0, len(items))
	for k := range items {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (f *gitPrivacyFakeServer) requestCount(method, path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requestCounts[method+" "+path]
}

func (f *gitPrivacyFakeServer) queueTransientFailures(statuses ...int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.transientFailures = append(f.transientFailures, statuses...)
}

func (f *gitPrivacyFakeServer) handle(w http.ResponseWriter, req *http.Request) {
	key := req.Method + " " + req.URL.Path
	f.mu.Lock()
	f.requestCounts[key]++
	if len(f.transientFailures) > 0 {
		mode := f.transientFailures[0]
		f.transientFailures = f.transientFailures[1:]
		f.mu.Unlock()
		if mode == 0 {
			if hijacker, ok := w.(http.Hijacker); ok {
				conn, _, err := hijacker.Hijack()
				if err == nil {
					_ = conn.Close()
					return
				}
			}
			http.Error(w, "simulated EOF", http.StatusBadGateway)
			return
		}
		writeGitPrivacyJSON(w, mode, map[string]any{"message": "starting"})
		return
	}
	f.mu.Unlock()
	user, pass, ok := req.BasicAuth()
	if !ok || user != "root" || pass != f.pass {
		writeGitPrivacyJSON(w, http.StatusUnauthorized, map[string]any{"message": "unauthorized " + f.pass})
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failOn != "" && req.Method+" "+req.URL.Path == f.failOn {
		status := f.failStatus
		if status == 0 {
			status = http.StatusInternalServerError
		}
		writeGitPrivacyJSON(w, status, map[string]any{"message": "leak " + f.pass})
		return
	}
	switch {
	case req.Method == http.MethodGet && req.URL.Path == "/api/v1/repos/search":
		keys := sortedGitPrivacyKeys(f.repos)
		page := gitPrivacyPage(keys, req)
		list := make([]gitPrivacyFakeRepo, 0, len(page))
		for _, key := range page {
			list = append(list, *f.repos[key])
		}
		writeGitPrivacyJSON(w, http.StatusOK, map[string]any{"ok": true, "data": list})
	case req.Method == http.MethodPatch && strings.HasPrefix(req.URL.Path, "/api/v1/repos/"):
		parts := strings.Split(strings.TrimPrefix(req.URL.Path, "/api/v1/repos/"), "/")
		if len(parts) != 2 {
			http.Error(w, "bad repo path", http.StatusUnprocessableEntity)
			return
		}
		owner, _ := url.PathUnescape(parts[0])
		name, _ := url.PathUnescape(parts[1])
		key := owner + "/" + name
		repo, exists := f.repos[key]
		if !exists {
			writeGitPrivacyJSON(w, http.StatusNotFound, map[string]any{"message": "not found"})
			return
		}
		var patch struct {
			Private *bool `json:"private"`
		}
		_ = json.NewDecoder(req.Body).Decode(&patch)
		if patch.Private == nil || !*patch.Private {
			http.Error(w, "private=true required", http.StatusUnprocessableEntity)
			return
		}
		if !repo.Private {
			repo.Private = true
			f.repoPatches = append(f.repoPatches, key)
		}
		writeGitPrivacyJSON(w, http.StatusOK, repo)
	case req.Method == http.MethodGet && req.URL.Path == "/api/v1/admin/orgs":
		keys := sortedGitPrivacyKeys(f.orgs)
		page := gitPrivacyPage(keys, req)
		list := make([]gitPrivacyFakeOrg, 0, len(page))
		for _, key := range page {
			list = append(list, *f.orgs[key])
		}
		writeGitPrivacyJSON(w, http.StatusOK, list)
	case req.Method == http.MethodPatch && strings.HasPrefix(req.URL.Path, "/api/v1/orgs/"):
		name, _ := url.PathUnescape(strings.TrimPrefix(req.URL.Path, "/api/v1/orgs/"))
		org, exists := f.orgs[name]
		if !exists {
			writeGitPrivacyJSON(w, http.StatusNotFound, map[string]any{"message": "not found"})
			return
		}
		var patch map[string]any
		_ = json.NewDecoder(req.Body).Decode(&patch)
		// Forgejo clears omitted string fields on PATCH /orgs/{org}; mirror
		// that here so the test fails if the provider drops existing metadata.
		field := func(key string) string {
			value, _ := patch[key].(string)
			return value
		}
		org.FullName = field("full_name")
		org.Description = field("description")
		org.Website = field("website")
		org.Location = field("location")
		if visibility := field("visibility"); visibility != "private" {
			http.Error(w, "private visibility required", http.StatusUnprocessableEntity)
			return
		}
		org.Visibility = "private"
		if value, ok := patch["repo_admin_change_team_access"].(bool); ok {
			org.RepoAdminChangeTeamAccess = value
		} else {
			org.RepoAdminChangeTeamAccess = false
		}
		f.orgPatches = append(f.orgPatches, name)
		writeGitPrivacyJSON(w, http.StatusOK, org)
	case req.Method == http.MethodGet && req.URL.Path == "/api/v1/admin/users":
		keys := sortedGitPrivacyKeys(f.users)
		page := gitPrivacyPage(keys, req)
		list := make([]gitPrivacyFakeUser, 0, len(page))
		for _, key := range page {
			list = append(list, *f.users[key])
		}
		writeGitPrivacyJSON(w, http.StatusOK, list)
	case req.Method == http.MethodPatch && strings.HasPrefix(req.URL.Path, "/api/v1/admin/users/"):
		login, _ := url.PathUnescape(strings.TrimPrefix(req.URL.Path, "/api/v1/admin/users/"))
		account, exists := f.users[login]
		if !exists {
			writeGitPrivacyJSON(w, http.StatusNotFound, map[string]any{"message": "not found"})
			return
		}
		var patch struct {
			Email      *string `json:"email"`
			Visibility *string `json:"visibility"`
		}
		_ = json.NewDecoder(req.Body).Decode(&patch)
		if patch.Email != nil {
			account.Email = *patch.Email
			f.emailPatches++
		}
		if patch.Visibility != nil {
			if *patch.Visibility != "private" {
				http.Error(w, "private visibility required", http.StatusUnprocessableEntity)
				return
			}
			account.Visibility = "private"
			f.userPatches = append(f.userPatches, login)
		}
		writeGitPrivacyJSON(w, http.StatusOK, account)
	default:
		writeGitPrivacyJSON(w, http.StatusNotFound, map[string]any{"message": "unknown route"})
	}
}

func useFastForgejoRetry(t *testing.T, attempts int) {
	t.Helper()
	oldAttempts := forgejoAPIRetryAttempts
	oldInitial := forgejoAPIRetryInitialDelay
	oldMax := forgejoAPIRetryMaxDelay
	forgejoAPIRetryAttempts = attempts
	forgejoAPIRetryInitialDelay = time.Millisecond
	forgejoAPIRetryMaxDelay = 2 * time.Millisecond
	t.Cleanup(func() {
		forgejoAPIRetryAttempts = oldAttempts
		forgejoAPIRetryInitialDelay = oldInitial
		forgejoAPIRetryMaxDelay = oldMax
	})
}

func newGitAdminPrivacyTestTarget(t *testing.T, password string) (*gitProvider, domain.Resource) {
	t.Helper()
	_, rsvc, sec, _, st := setupGitEnvironment(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]

	vaultUID, _ := domain.NewUID()
	adminRef := "secret://" + vaultUID + "/forgejo-admin-password"
	if _, err := sec.Put(ctx, ten.UID, vaultUID, adminRef, []byte(password)); err != nil {
		t.Fatal(err)
	}
	vault := domain.Resource{
		UID: vaultUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "security", "keyvault", "secrets"),
		Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`),
		SecretRefs: map[string]string{"forgejo-admin-password": adminRef},
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	prov, ok := rsvc.Provider("dev", "git")
	if !ok {
		t.Fatal("dev/git provider missing")
	}
	gitProv, ok := prov.(*gitProvider)
	if !ok {
		t.Fatalf("dev/git provider type=%T", prov)
	}
	uid, _ := domain.NewUID()
	specRaw, _ := json.Marshal(map[string]any{
		"storageGb": 10, "image": "codeberg.org/forgejo/forgejo:13@sha256:d05b9e587f02a746784d42c815c486b1d4f138646128f990a841833f513fe088", "vault": "secrets",
		"host": "git.acme.example", "exposure": "public",
		"admin": map[string]any{"username": "root", "email": "root@example.test", "passwordSecret": "forgejo-admin-password"},
	})
	r := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "dev", "git", "git"),
		Name: "git", Provider: "dev", Type: "git", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small", Spec: specRaw,
	}
	return gitProv, r
}

func TestGitProviderReconcilesExistingForgejoEntitiesToPrivate(t *testing.T) {
	_, rsvc, sec, _, st := setupGitEnvironment(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]

	vaultUID, _ := domain.NewUID()
	adminRef := "secret://" + vaultUID + "/forgejo-admin-password"
	if _, err := sec.Put(ctx, ten.UID, vaultUID, adminRef, []byte("admin-secret-1")); err != nil {
		t.Fatal(err)
	}
	vault := domain.Resource{
		UID: vaultUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "security", "keyvault", "secrets"),
		Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`),
		SecretRefs: map[string]string{"forgejo-admin-password": adminRef},
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	prov, ok := rsvc.Provider("dev", "git")
	if !ok {
		t.Fatal("dev/git provider missing")
	}
	gitProv, ok := prov.(*gitProvider)
	if !ok {
		t.Fatalf("dev/git provider type=%T", prov)
	}
	fake := newGitPrivacyFakeServer(t, "admin-secret-1")
	gitProv.apiBase = func(r domain.Resource, outputs map[string]any) string { return fake.server.URL }

	// Existing public repo data must be preserved while visibility changes.
	publicOne := &gitPrivacyFakeRepo{ID: 1, Name: "public-one", FullName: "root/public-one", Private: false, Description: "keep repo one"}
	publicOne.Owner.Login = "root"
	fake.repos["root/public-one"] = publicOne
	for i := 1; i <= 49; i++ {
		name := "private-" + strconv.Itoa(i)
		repo := &gitPrivacyFakeRepo{ID: int64(i + 1), Name: name, FullName: "root/" + name, Private: true, Description: "private repo"}
		repo.Owner.Login = "root"
		fake.repos["root/"+name] = repo
	}
	publicTwo := &gitPrivacyFakeRepo{ID: 51, Name: "public-two", FullName: "root/public-two", Private: false, Description: "keep repo two"}
	publicTwo.Owner.Login = "root"
	fake.repos["root/public-two"] = publicTwo

	fake.orgs["acme-public"] = &gitPrivacyFakeOrg{
		Name: "acme-public", Username: "acme-public", FullName: "Acme Public", Description: "Public org",
		Website: "https://acme.example", Location: "Paris", Visibility: "public", RepoAdminChangeTeamAccess: true,
	}
	fake.orgs["acme-private"] = &gitPrivacyFakeOrg{
		Name: "acme-private", Username: "acme-private", FullName: "Acme Private", Description: "Private org",
		Visibility: "private",
	}
	fake.users["root"] = &gitPrivacyFakeUser{Login: "root", Email: "root@example.test", Visibility: "public"}
	fake.users["alice"] = &gitPrivacyFakeUser{Login: "alice", Email: "alice@example.test", Visibility: "public"}
	fake.users["bob"] = &gitPrivacyFakeUser{Login: "bob", Email: "bob@example.test", Visibility: "private"}

	uid, _ := domain.NewUID()
	specRaw, _ := json.Marshal(map[string]any{
		"storageGb": 10, "image": "codeberg.org/forgejo/forgejo:13@sha256:d05b9e587f02a746784d42c815c486b1d4f138646128f990a841833f513fe088", "vault": "secrets",
		"host": "git.acme.example", "exposure": "public",
		"admin": map[string]any{"username": "root", "email": "root@example.test", "passwordSecret": "forgejo-admin-password"},
	})
	r := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "dev", "git", "git"),
		Name: "git", Provider: "dev", Type: "git", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small", Spec: specRaw,
	}
	status, out, refs, err := prov.Apply(ctx, domain.Operation{UID: "op-git-privacy-1"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("git privacy apply status=%+v err=%v", status, err)
	}

	report, ok := out["gitPrivacyReport"].(map[string]any)
	if !ok {
		t.Fatalf("git privacy report missing: %v", out)
	}
	wantReport := map[string]int{
		"repositoriesScanned": 51, "repositoriesUpdated": 2,
		"organizationsScanned": 2, "organizationsUpdated": 1,
		"usersScanned": 3, "usersUpdated": 2,
	}
	for key, want := range wantReport {
		if got, _ := report[key].(int); got != want {
			t.Fatalf("privacy report %s=%v want %d (report=%v)", key, report[key], want, report)
		}
	}
	rawReport, _ := json.Marshal(report)
	for _, forbidden := range []string{"admin-secret-1", "root/public-one", "acme-public", "alice@example.test"} {
		if strings.Contains(string(rawReport), forbidden) {
			t.Fatalf("privacy report leaked %q: %s", forbidden, rawReport)
		}
	}
	rawOut, _ := json.Marshal(out)
	if strings.Contains(string(rawOut), "admin-secret-1") {
		t.Fatalf("outputs leaked admin secret: %s", rawOut)
	}

	if !fake.repos["root/public-one"].Private || fake.repos["root/public-one"].Description != "keep repo one" {
		t.Fatalf("existing repo migration changed data or left public: %+v", fake.repos["root/public-one"])
	}
	if !fake.repos["root/public-two"].Private || fake.repos["root/public-two"].Description != "keep repo two" {
		t.Fatalf("second-page repo migration failed: %+v", fake.repos["root/public-two"])
	}
	if len(fake.repoPatches) != 2 {
		t.Fatalf("repo patches=%v want 2", fake.repoPatches)
	}
	org := fake.orgs["acme-public"]
	if org.Visibility != "private" || org.FullName != "Acme Public" || org.Description != "Public org" ||
		org.Website != "https://acme.example" || org.Location != "Paris" || !org.RepoAdminChangeTeamAccess {
		t.Fatalf("org migration changed data or left public: %+v", org)
	}
	if len(fake.orgPatches) != 1 || fake.orgPatches[0] != "acme-public" {
		t.Fatalf("org patches=%v", fake.orgPatches)
	}
	if fake.users["root"].Visibility != "private" || fake.users["root"].Email != "root@example.test" ||
		fake.users["alice"].Visibility != "private" || fake.users["bob"].Visibility != "private" {
		t.Fatalf("user migration failed: root=%+v alice=%+v bob=%+v patches=%v email=%d",
			*fake.users["root"], *fake.users["alice"], *fake.users["bob"], fake.userPatches, fake.emailPatches)
	}
	if len(fake.userPatches) != 2 || fake.emailPatches != 0 {
		t.Fatalf("user patches=%v emailPatches=%d", fake.userPatches, fake.emailPatches)
	}

	// Repeat apply is idempotent: nothing is patched again and counts drop to 0.
	r.Outputs, r.SecretRefs = out, refs
	_, out2, refs2, err := prov.Apply(ctx, domain.Operation{UID: "op-git-privacy-2"}, r)
	if err != nil {
		t.Fatalf("repeat git privacy apply: %v", err)
	}
	report2, ok := out2["gitPrivacyReport"].(map[string]any)
	if !ok {
		t.Fatalf("repeat privacy report missing: %v", out2)
	}
	for _, key := range []string{"repositoriesUpdated", "organizationsUpdated", "usersUpdated"} {
		if got, _ := report2[key].(int); got != 0 {
			t.Fatalf("repeat privacy report %s=%v want 0", key, report2[key])
		}
	}
	if got, _ := report2["repositoriesScanned"].(int); got != 51 {
		t.Fatalf("repeat repositoriesScanned=%v want 51", report2["repositoriesScanned"])
	}
	if len(fake.repoPatches) != 2 || len(fake.orgPatches) != 1 || len(fake.userPatches) != 2 || fake.emailPatches != 0 {
		t.Fatalf("idempotent repeat patched again: repos=%v orgs=%v users=%v email=%d",
			fake.repoPatches, fake.orgPatches, fake.userPatches, fake.emailPatches)
	}
	_ = refs2

	// Reconciliation errors fail closed and never expose credentials or the
	// server response body (which intentionally echoes the admin password).
	useFastForgejoRetry(t, 3)
	fake.mu.Lock()
	fake.failOn = "GET /api/v1/admin/orgs"
	fake.failStatus = http.StatusInternalServerError
	fake.mu.Unlock()
	r.Outputs, r.SecretRefs = out2, refs2
	_, _, _, err = prov.Apply(ctx, domain.Operation{UID: "op-git-privacy-3"}, r)
	if err == nil {
		t.Fatal("expected privacy reconciliation failure")
	}
	if !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("privacy error missing HTTP status: %v", err)
	}
	for _, forbidden := range []string{"admin-secret-1", "leak ", "Basic "} {
		if strings.Contains(err.Error(), forbidden) {
			t.Fatalf("privacy error leaked %q: %v", forbidden, err)
		}
	}
}

func TestGitProviderPrivacyAdminAPIReadinessRetries(t *testing.T) {
	useFastForgejoRetry(t, 5)
	prov, r := newGitAdminPrivacyTestTarget(t, "admin-secret-1")
	ctx := context.Background()
	fake := newGitPrivacyFakeServer(t, "admin-secret-1")
	fake.users["root"] = &gitPrivacyFakeUser{Login: "root", Email: "root@example.test", Visibility: "private"}
	prov.apiBase = func(r domain.Resource, outputs map[string]any) string { return fake.server.URL }

	// First attempt hits a transport EOF, second a 502, third succeeds.
	fake.queueTransientFailures(0, http.StatusBadGateway)
	status, out, refs, err := prov.Apply(ctx, domain.Operation{UID: "op-git-retry-1"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("git privacy readiness retry status=%+v err=%v", status, err)
	}
	if got := fake.requestCount(http.MethodGet, "/api/v1/repos/search"); got != 3 {
		t.Fatalf("GET repos/search requests=%d want 3", got)
	}
	fake.mu.Lock()
	remaining := len(fake.transientFailures)
	fake.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("transient failures remaining=%d want 0", remaining)
	}
	if _, ok := out["gitPrivacyReport"]; !ok {
		t.Fatalf("git privacy report missing after retry: %v", out)
	}
	rawOut, _ := json.Marshal(out)
	if strings.Contains(string(rawOut), "admin-secret-1") {
		t.Fatalf("outputs leaked admin secret after retry: %s", rawOut)
	}

	// The existing admin email PATCH uses the same readiness retry: one 503
	// then success updates the email exactly once.
	var spec map[string]any
	if err := json.Unmarshal(r.Spec, &spec); err != nil {
		t.Fatal(err)
	}
	spec["admin"].(map[string]any)["email"] = "root2@example.test"
	r.Spec, _ = json.Marshal(spec)
	r.Outputs, r.SecretRefs = out, refs
	fake.queueTransientFailures(http.StatusServiceUnavailable)
	_, out2, _, err := prov.Apply(ctx, domain.Operation{UID: "op-git-retry-2"}, r)
	if err != nil {
		t.Fatalf("admin email retry apply: %v", err)
	}
	if fake.users["root"].Email != "root2@example.test" || fake.emailPatches != 1 {
		t.Fatalf("admin email update state=%+v emailPatches=%d", *fake.users["root"], fake.emailPatches)
	}
	if got := fake.requestCount(http.MethodPatch, "/api/v1/admin/users/root"); got != 2 {
		t.Fatalf("PATCH admin user requests=%d want 2", got)
	}
	rawOut2, _ := json.Marshal(out2)
	if strings.Contains(string(rawOut2), "admin-secret-1") {
		t.Fatalf("outputs leaked admin secret after email retry: %s", rawOut2)
	}
}

func TestGitProviderPrivacyAdminAPI4xxFailsFast(t *testing.T) {
	useFastForgejoRetry(t, 5)
	prov, r := newGitAdminPrivacyTestTarget(t, "admin-secret-1")
	fake := newGitPrivacyFakeServer(t, "admin-secret-1")
	prov.apiBase = func(r domain.Resource, outputs map[string]any) string { return fake.server.URL }
	fake.mu.Lock()
	fake.failOn = "GET /api/v1/repos/search"
	fake.failStatus = http.StatusUnauthorized
	fake.mu.Unlock()

	_, _, _, err := prov.Apply(context.Background(), domain.Operation{UID: "op-git-4xx"}, r)
	if err == nil {
		t.Fatal("expected permanent 4xx failure")
	}
	if got := fake.requestCount(http.MethodGet, "/api/v1/repos/search"); got != 1 {
		t.Fatalf("GET repos/search requests=%d want 1 (4xx must not retry)", got)
	}
	if !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("4xx error missing status: %v", err)
	}
	for _, forbidden := range []string{"admin-secret-1", "leak "} {
		if strings.Contains(err.Error(), forbidden) {
			t.Fatalf("4xx error leaked %q: %v", forbidden, err)
		}
	}
}

func TestGitProviderPrivacyAdminAPIExhaustionSanitized(t *testing.T) {
	useFastForgejoRetry(t, 3)
	prov, r := newGitAdminPrivacyTestTarget(t, "admin-secret-1")
	fake := newGitPrivacyFakeServer(t, "admin-secret-1")
	prov.apiBase = func(r domain.Resource, outputs map[string]any) string { return fake.server.URL }
	fake.mu.Lock()
	fake.failOn = "GET /api/v1/repos/search"
	fake.failStatus = http.StatusServiceUnavailable
	fake.mu.Unlock()

	status, out, refs, err := prov.Apply(context.Background(), domain.Operation{UID: "op-git-exhaust"}, r)
	if err == nil {
		t.Fatal("expected retry exhaustion failure")
	}
	if status.ProvisioningState != "" || out != nil || refs != nil {
		t.Fatalf("exhaustion should fail closed: status=%+v out=%v refs=%v", status, out, refs)
	}
	if got := fake.requestCount(http.MethodGet, "/api/v1/repos/search"); got != 3 {
		t.Fatalf("GET repos/search requests=%d want 3 attempts", got)
	}
	if !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("exhaustion error missing status: %v", err)
	}
	for _, forbidden := range []string{"admin-secret-1", "leak ", "Basic "} {
		if strings.Contains(err.Error(), forbidden) {
			t.Fatalf("exhaustion error leaked %q: %v", forbidden, err)
		}
	}
}
