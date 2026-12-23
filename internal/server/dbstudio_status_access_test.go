package server

import (
	"context"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/domain"
)

func TestDBStudioStatusAccessibleToAuthorizedUsers(t *testing.T) {
	e := newEnv(t)
	_ = setupDBStudioFixture(t, e)
	st, saved, _ := e.do("PUT", "/api/v1/tenants/acme/dbstudio/config", e.ownerToken, map[string]any{
		"enabled": true, "studioUrl": "https://db.acme.home.lab",
		"sealerKid": "0123456789abcdef", "sealerPublicKey": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	}, nil)
	if st != 200 {
		t.Fatalf("config=%d %v", st, saved)
	}
	ctx := context.Background()
	if err := e.st.CreateRoleDefinition(ctx, domain.RoleDefinition{
		Name: "dbstudio-only", Permissions: []string{"shared/dbstudio/use", "databases/read"},
	}); err != nil {
		t.Fatal(err)
	}
	member, err := e.st.UpsertUserBySubject(ctx, e.ten.UID, "member", "m@example.test", "Member", nil)
	if err != nil {
		t.Fatal(err)
	}
	raUID, _ := domain.NewUID()
	if err := e.st.CreateRoleAssignment(ctx, domain.RoleAssignment{
		UID: raUID, PrincipalUID: member.UID, Role: "dbstudio-only",
		ScopeType: "tenant", ScopeUID: e.ten.UID, TenantUID: e.ten.UID,
	}); err != nil {
		t.Fatal(err)
	}
	nobody, err := e.st.UpsertUserBySubject(ctx, e.ten.UID, "nobody", "n@example.test", "Nobody", nil)
	if err != nil {
		t.Fatal(err)
	}
	tokSvc := auth.NewTokenService(e.st)
	memberToken, _, err := tokSvc.Generate(ctx, member.UID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	nobodyToken, _, err := tokSvc.Generate(ctx, nobody.UID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	// A regular authorized user can load the status (needed by the portal to
	// display the Open button) without receiving admin-only diagnostics.
	st, status, _ := e.do("GET", "/api/v1/tenants/acme/dbstudio/status", memberToken, nil, nil)
	if st != 200 {
		t.Fatalf("member status=%d %v", st, status)
	}
	cfg := dbstudioMap(status["config"])
	if cfg["enabled"] != true || status["effectiveUrl"] != "https://db.acme.home.lab" {
		t.Fatalf("member status body=%v", status)
	}
	inner := dbstudioMap(status["status"])
	if dbstudioString(inner, "message") != "" {
		t.Fatalf("non-admin status leaked diagnostic message: %v", inner)
	}
	if _, ok := inner["instanceId"]; ok {
		t.Fatalf("non-admin status leaked instanceId: %v", inner)
	}
	st, conns, _ := e.do("GET", "/api/v1/tenants/acme/dbstudio/connections", memberToken, nil, nil)
	if st != 200 {
		t.Fatalf("member connections=%d %v", st, conns)
	}
	items, _ := conns["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("member connections=%v", conns)
	}
	st, access, _ := e.do("GET", "/api/v1/tenants/acme/dbstudio/access", memberToken, nil, nil)
	if st != 200 || access["enabled"] != true || access["canUse"] != true || access["studioUrl"] != "https://db.acme.home.lab" {
		t.Fatalf("member access=%d %v", st, access)
	}

	// A user with neither DB Studio nor admin read permission gets 403.
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/dbstudio/status", nobodyToken, nil, nil); st != 403 {
		t.Fatalf("nobody status=%d", st)
	}
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/dbstudio/access", nobodyToken, nil, nil); st != 403 {
		t.Fatalf("nobody access=%d", st)
	}
	// A reader without shared/dbstudio/use cannot list connections or mutate config.
	if st, _, _ := e.do("GET", "/api/v1/tenants/acme/dbstudio/connections", e.readerToken, nil, nil); st != 403 {
		t.Fatalf("reader connections=%d", st)
	}
	if st, _, _ := e.do("PUT", "/api/v1/tenants/acme/dbstudio/config", e.readerToken, map[string]any{"enabled": false}, nil); st != 403 {
		t.Fatalf("reader config put=%d", st)
	}
	// Disabling the service always reports the disabled state, even when a
	// governance DSN happens to be configured in the process environment.
	if st, _, _ := e.do("PUT", "/api/v1/tenants/acme/dbstudio/config", e.ownerToken, map[string]any{
		"enabled": false, "studioUrl": "https://db.acme.home.lab",
	}, nil); st != 200 {
		t.Fatalf("owner disable=%d", st)
	}
	st, status, _ = e.do("GET", "/api/v1/tenants/acme/dbstudio/status", e.ownerToken, nil, nil)
	if st != 200 || dbstudioString(dbstudioMap(status["status"]), "state") != "disabled" {
		t.Fatalf("disabled status=%d %v", st, status)
	}
}
