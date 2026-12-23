package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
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
			password := env["FORGEJO_ADMIN_PASSWORD"]
			if password == "" {
				password = string(stdin)
			}
			f.users[username] = gitUserState{Email: flag("--email"), Password: password}
			return []byte("created\n"), nil
		case "edit":
			username := flag("--username")
			u, ok := f.users[username]
			if !ok {
				return nil, fmt.Errorf("utilisateur introuvable")
			}
			if email := flag("--email"); email != "" {
				u.Email = email
			}
			f.users[username] = u
			return nil, nil
		case "change-password":
			username := flag("--username")
			u, ok := f.users[username]
			if !ok {
				return nil, fmt.Errorf("utilisateur introuvable")
			}
			password := env["FORGEJO_ADMIN_PASSWORD"]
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
			if len(names) == 0 {
				return nil, nil
			}
			return []byte(strings.Join(names, "\n") + "\n"), nil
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
			secret := env["FORGEJO_OIDC_CLIENT_SECRET"]
			if secret == "" {
				secret = string(stdin)
			}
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
	if _, ok := prov.(*gitProvider); !ok {
		t.Fatalf("dev/git provider type=%T, want *gitProvider", prov)
	}
	uid, _ := domain.NewUID()
	baseSpec := map[string]any{
		"storageGb": 10, "image": "codeberg.org/forgejo/forgejo:13", "vault": "secrets",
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
	if len(rt.callsMatching("forgejo admin user create")) != 1 || len(rt.callsMatching("forgejo admin auth add-oauth")) != 1 {
		t.Fatalf("expected create+add once, calls=%s", rt.allCallsText())
	}
	if rt.users["root"].Email != "root@example.test" || rt.users["root"].Password != "admin-secret-1" {
		t.Fatalf("admin state=%+v", rt.users["root"])
	}
	if rt.auths["minicloud"].Key != "portal" || rt.auths["minicloud"].Secret != "oidc-secret-1" {
		t.Fatalf("oidc state=%+v", rt.auths["minicloud"])
	}
	if strings.Contains(rt.allCallsText(), "admin-secret-1") || strings.Contains(rt.allCallsText(), "oidc-secret-1") {
		t.Fatalf("secret leaked in exec argv: %s", rt.allCallsText())
	}
	rawOut, _ := json.Marshal(out)
	if strings.Contains(string(rawOut), "admin-secret-1") || strings.Contains(string(rawOut), "oidc-secret-1") {
		t.Fatalf("secret leaked in outputs: %s", rawOut)
	}
	if out["port"] == nil {
		t.Fatalf("runtime outputs missing: %v", out)
	}
	for _, call := range append(rt.callsMatching("forgejo admin user create"), rt.callsMatching("forgejo admin auth add-oauth")...) {
		secretPresent := false
		for _, v := range call.Env {
			if v == "admin-secret-1" || v == "oidc-secret-1" {
				secretPresent = true
			}
		}
		if !secretPresent && call.Stdin != "admin-secret-1" && call.Stdin != "oidc-secret-1" {
			t.Fatalf("secret not provided via env/stdin: %+v", call)
		}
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
	if len(rt.callsMatching("forgejo admin user edit")) != 1 || len(rt.callsMatching("forgejo admin user change-password")) != 1 {
		t.Fatalf("update missed admin edit/password: %s", rt.allCallsText())
	}
	if len(rt.callsMatching("forgejo admin auth update-oauth")) != 1 {
		t.Fatalf("update missed oidc update: %s", rt.allCallsText())
	}
	if rt.users["root"].Email != "root2@example.test" || rt.users["root"].Password != "admin-secret-2" {
		t.Fatalf("updated admin state=%+v", rt.users["root"])
	}
	if rt.auths["minicloud"].Key != "portal2" || rt.auths["minicloud"].Secret != "oidc-secret-2" {
		t.Fatalf("updated oidc state=%+v", rt.auths["minicloud"])
	}
	if strings.Contains(rt.allCallsText(), "admin-secret-2") || strings.Contains(rt.allCallsText(), "oidc-secret-2") {
		t.Fatalf("updated secret leaked in argv: %s", rt.allCallsText())
	}
	_ = out3
	_ = refs3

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
