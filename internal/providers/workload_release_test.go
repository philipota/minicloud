package providers

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/releases"
)

func TestResolveWorkloadReleaseAndContainerAppCheckRelease(t *testing.T) {
	ctx := context.Background()
	_, _, sec, rt, st := setup(t)
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]

	vaultUID, _ := domain.NewUID()
	vault := domain.Resource{UID: vaultUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "security", "keyvault", "secrets"), Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1", Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID, Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`), SecretRefs: map[string]string{"admin-pw": "secret://vault/admin-pw"}}
	if _, err := sec.Put(ctx, ten.UID, vaultUID, "secret://vault/admin-pw", []byte("adminpass")); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}

	stateDir := t.TempDir()
	key, err := releases.LoadOrCreateKey(filepath.Join(stateDir, "release-attestation.key"))
	if err != nil {
		t.Fatal(err)
	}
	signed, _ := releases.Sign(key, releases.ReleaseInfo{
		Version: "1.0.0", Image: "registry.home.lab/" + ten.Name + "/" + proj.Name + "/app", Tag: "v1.0.0",
		Digest: "sha256:" + strings.Repeat("a", 64), Task: "GoBuild@1",
	})
	raw, _ := json.Marshal(signed)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/repos/acme/app/releases" {
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 1, "tag_name": "v1.0.0", "assets": []map[string]any{{"name": "release.json", "browser_download_url": server.URL + "/release.json"}}}})
			return
		}
		if r.URL.Path == "/release.json" {
			_, _ = w.Write(raw)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	// The runtime healthcheck uses HTTPS against the published host port when a
	// stateDir is configured. Start a local TLS probe endpoint and trust its CA.
	probeSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer probeSrv.Close()
	probeURL, _ := url.Parse(probeSrv.URL)
	probePort, _ := strconv.Atoi(probeURL.Port())
	rt.port = probePort
	caPath := filepath.Join(stateDir, "pki", "trust-bundle.pem")
	if err := os.MkdirAll(filepath.Dir(caPath), 0o700); err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: probeSrv.Certificate().Raw})
	if err := os.WriteFile(caPath, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}

	gitUID, _ := domain.NewUID()
	gitRes := domain.Resource{
		UID: gitUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "dev", "git", "git"), Name: "git", Provider: "dev", Type: "git",
		APIVersion: "v1", Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small", Spec: json.RawMessage(`{"vault":"secrets","admin":{"username":"admin","passwordSecret":"admin-pw"}}`),
		Outputs: map[string]any{"internalUrl": server.URL},
	}
	if err := st.CreateResource(ctx, gitRes); err != nil {
		t.Fatal(err)
	}

	appSpec := map[string]any{
		"release": map[string]any{"forge": "git", "repository": "acme/app", "asset": "release.json", "track": "stable"},
		"port":    8080,
	}
	appRaw, _ := json.Marshal(appSpec)
	app := domain.Resource{
		UID: "uid-release-app", ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "compute", "container-app", "app"), Name: "app", Provider: "compute", Type: "container-app",
		APIVersion: "v1", Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small", Spec: appRaw,
	}
	prov := &containerAppProvider{rt: rt, sec: sec, st: st, stateDir: stateDir}
	if _, _, _, err := prov.Apply(ctx, domain.Operation{UID: "op-release"}, app); err != nil {
		t.Fatalf("apply release: %v", err)
	}
	last := rt.specs[len(rt.specs)-1]
	if last.Image != signed.ImageRef() || last.TenantUID != ten.UID || last.ProjectUID != proj.UID {
		t.Fatalf("runtime spec=%+v", last)
	}
}
