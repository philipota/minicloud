package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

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
