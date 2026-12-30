package store

import (
	"context"
	"testing"
)

func TestEnsureDriveClientAndSharedServiceRoles(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	ten, _, _ := seedOrg(t, st)
	client, err := st.EnsureDriveClient(ctx, ten.UID)
	if err != nil {
		t.Fatal(err)
	}
	if client.ClientID != DriveManagedClientID || client.Public {
		t.Fatalf("unexpected drive client=%+v", client)
	}
	roles, err := st.ListAppRoles(ctx, ten.UID, DriveManagedClientID)
	if err != nil || len(roles) != 3 {
		t.Fatalf("default roles=%+v err=%v", roles, err)
	}
	// Idempotent: a second ensure must not duplicate roles or the client.
	if again, err := st.EnsureDriveClient(ctx, ten.UID); err != nil || again.ClientID != DriveManagedClientID {
		t.Fatalf("second ensure=%+v err=%v", again, err)
	}
	roles, err = st.ListAppRoles(ctx, ten.UID, DriveManagedClientID)
	if err != nil || len(roles) != 3 {
		t.Fatalf("roles after second ensure=%+v err=%v", roles, err)
	}
}
