package store

import (
	"context"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store/ent/oauthclient"
)

func TestUpdateOAuthClientReusesLegacyServicePrincipal(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	tenantUID, _ := domain.NewUID()
	clientID, _ := domain.NewUID()
	if err := st.CreateTenant(ctx, domain.Tenant{UID: tenantUID, Name: "legacy"}); err != nil {
		t.Fatal(err)
	}
	spUID, _ := domain.NewUID()
	if err := st.CreateServicePrincipal(ctx, domain.Principal{
		UID: spUID, Kind: "service_principal", TenantUID: tenantUID,
		Subject: "app:" + clientID, Name: "app:" + clientID,
	}); err != nil {
		t.Fatal(err)
	}
	// Simulate a legacy confidential application whose service principal
	// exists but whose principal_uid link was never persisted.
	if _, err := st.client.OAuthClient.Create().
		SetTenantUID(tenantUID).SetClientID(clientID).SetName("legacy-app").
		SetPublic(false).SetPrincipalUID("").SetSecretHash("hash").
		SetRedirectUris([]string{"https://legacy.example/callback"}).
		SetScopes([]string{"openid"}).SetTrusted(false).SetCreatedAt(time.Now().UTC()).SetUpdatedAt(time.Now().UTC()).Save(ctx); err != nil {
		t.Fatal(err)
	}
	err := st.UpdateOAuthClient(ctx, tenantUID, clientID, domain.OAuthClient{
		TenantUID: tenantUID, ClientID: clientID, Name: "legacy-app", Public: false,
		SecretHash: "hash", RedirectURIs: []string{"https://legacy.example/callback", "legacy://oidc/callback"},
		Scopes: []string{"openid"}, Trusted: true,
	})
	if err != nil {
		t.Fatalf("UpdateOAuthClient failed for legacy unlinked principal: %v", err)
	}
	updated, err := st.GetOAuthClient(ctx, tenantUID, clientID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ServicePrincipalID != spUID {
		t.Fatalf("principal not reused: got %q want %q", updated.ServicePrincipalID, spUID)
	}
	n, err := st.client.Principal.Query().Where().Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("duplicate service principal created: total principals=%d", n)
	}
	row, err := st.client.OAuthClient.Query().Where(oauthclient.ClientIDEQ(clientID)).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(row.RedirectUris) != 2 {
		t.Fatalf("redirect URIs not updated: %v", row.RedirectUris)
	}
}
