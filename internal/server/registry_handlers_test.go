package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/registry"
)

func TestRegistryTokenEndpointScopesAndRBAC(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	proj := domain.Project{UID: "proj-registry", TenantUID: e.ten.UID, Name: "prod"}
	if err := e.st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	clientID, secret, hash, err := auth.NewServicePrincipalSecret()
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.CreateServicePrincipal(ctx, domain.Principal{UID: clientID, Kind: "service_principal", TenantUID: e.ten.UID, Name: "ci", SecretHash: hash}); err != nil {
		t.Fatal(err)
	}
	raUID, _ := domain.NewUID()
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{UID: raUID, PrincipalUID: clientID, Role: "owner", ScopeType: "tenant", ScopeUID: e.ten.UID, TenantUID: e.ten.UID}); err != nil {
		t.Fatal(err)
	}
	reqURL := e.ts.URL + "/api/v1/tenants/acme/registry/token?service=registry.home.lab&scope=repository:acme/prod/app:pull,push"
	req, _ := http.NewRequest("GET", reqURL, nil)
	req.SetBasicAuth(clientID, secret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("token status=%d", resp.StatusCode)
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || body.Token == "" {
		t.Fatalf("token body err=%v token=%q", err, body.Token)
	}
	signer, err := registry.LoadOrCreateSigner(e.srv.cfg.StateDir + "/registry")
	if err != nil {
		t.Fatal(err)
	}
	claims, err := registry.VerifyToken(signer, body.Token, "registry.home.lab", time.Now().UTC())
	if err != nil || len(claims.Access) != 1 || claims.Access[0].Name != "acme/prod/app" || strings.Join(claims.Access[0].Actions, ",") != "pull,push" {
		t.Fatalf("claims=%+v err=%v", claims, err)
	}

	// Wrong credentials.
	req2, _ := http.NewRequest("GET", reqURL, nil)
	req2.SetBasicAuth(clientID, "wrong")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != 401 {
		t.Fatalf("wrong credentials status=%d", resp2.StatusCode)
	}

	// Arbitrary service audience is rejected.
	badAudURL := e.ts.URL + "/api/v1/tenants/acme/registry/token?service=evil.example&scope=repository:acme/prod/app:pull"
	reqBadAud, _ := http.NewRequest("GET", badAudURL, nil)
	reqBadAud.SetBasicAuth(clientID, secret)
	respBadAud, err := http.DefaultClient.Do(reqBadAud)
	if err != nil {
		t.Fatal(err)
	}
	_ = respBadAud.Body.Close()
	if respBadAud.StatusCode != 400 {
		t.Fatalf("bad audience status=%d want 400", respBadAud.StatusCode)
	}

	// Cross-tenant namespace denied.
	crossURL := e.ts.URL + "/api/v1/tenants/acme/registry/token?service=registry.home.lab&scope=repository:other/prod/app:pull"
	req3, _ := http.NewRequest("GET", crossURL, nil)
	req3.SetBasicAuth(clientID, secret)
	resp3, err := http.DefaultClient.Do(req3)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp3.Body.Close()
	if resp3.StatusCode != 403 {
		t.Fatalf("cross-tenant status=%d", resp3.StatusCode)
	}

}
