package providers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

func TestDriveProviderManagedOIDCClient(t *testing.T) {
	_, rsvc, sec, rt, st := setup(t)
	ctx := context.Background()
	tenants, _ := st.ListTenants(ctx)
	ten := tenants[0]
	projects, _ := st.ListProjects(ctx, ten.UID)
	proj := projects[0]
	groups, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := groups[0]
	_ = createProviderTestVault(t, st, sec, ten, proj, grp, map[string]string{})

	provRaw, _ := rsvc.Provider("storage", "drive")
	driveProv, ok := provRaw.(*driveProvider)
	if !ok {
		t.Fatalf("storage/drive provider=%T", provRaw)
	}
	state := &fakeDriveState{drives: map[string]int{}, admins: map[string]string{}, oidcs: map[string]string{}}
	driveProv.adminFactory = func(ctx context.Context, p *simpleProvider, r domain.Resource, outputs map[string]any) (driveAdmin, error) {
		return &fakeDriveAdmin{state: state}, nil
	}
	uid, _ := domain.NewUID()
	spec := map[string]any{
		"storageGb": 20, "vault": "secrets", "host": "drive.example.test",
		"drive": map[string]any{"name": "team-drive", "quotaGb": 15},
		"oidc":  map[string]any{"name": "minicloud", "issuer": "https://cloud.example.test/identity/acme/v1", "managed": true, "scopes": []string{"openid", "email"}},
	}
	rawSpec, _ := json.Marshal(spec)
	r := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "storage", "drive", "drive"),
		Name: "drive", Provider: "storage", Type: "drive", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small", Spec: rawSpec,
	}
	status, _, refs, err := driveProv.Apply(ctx, domain.Operation{UID: "op-drive-managed-1"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("drive managed apply status=%+v err=%v", status, err)
	}
	if state.oidcs["minicloud"] == "" {
		t.Fatalf("managed drive OIDC not configured: %+v", state.oidcs)
	}
	// The identity store holds a non-empty secret hash for the managed client.
	client, err := st.GetOAuthClient(ctx, ten.UID, store.DriveManagedClientID)
	if err != nil || strings.TrimSpace(client.SecretHash) == "" {
		t.Fatalf("managed drive client hash missing: %+v err=%v", client, err)
	}
	if refs["driveOIDCClientSecret"] == "" || !strings.HasPrefix(refs["driveOIDCClientSecret"], "secret://") {
		t.Fatalf("managed oidc secret ref missing: %v", refs)
	}
	// The secret reaches Sync-in through the projected env and matches KeyVault.
	raw, err := sec.Reveal(ctx, ten.UID, refs["driveOIDCClientSecret"])
	if err != nil || string(raw) != state.oidcs["minicloud"] {
		t.Fatalf("managed secret mismatch: %q err=%v", raw, err)
	}
	last := rt.specs[len(rt.specs)-1]
	if got := last.SecretEnv["SYNCIN_AUTH_OIDC_CLIENTSECRET"]; got != state.oidcs["minicloud"] {
		t.Fatalf("drive oidc secret env=%q want=%q", got, state.oidcs["minicloud"])
	}
}
