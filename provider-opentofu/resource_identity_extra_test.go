package main

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// TestUserResource covers create/read/update/password/delete/import and drift
// for minicloud_user, plus schema guarantees around password and disabled.
func TestUserResource(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_user"]
	if res == nil {
		t.Fatal("missing resource minicloud_user")
	}
	if !res.Schema["password"].Sensitive {
		t.Fatal("user password must be sensitive")
	}
	if res.Schema["disabled"].Default != false {
		t.Fatalf("user disabled default=%v", res.Schema["disabled"].Default)
	}
	if !res.Schema["uid"].Computed {
		t.Fatal("user uid must be computed")
	}
	if res.Schema["tenant"] == nil || !res.Schema["tenant"].Optional || !res.Schema["tenant"].ForceNew {
		t.Fatalf("user tenant schema=%+v", res.Schema["tenant"])
	}
	if res.Schema["password"].ForceNew {
		t.Fatal("user password must update in place")
	}

	var mu sync.Mutex
	gone := false
	disabled := false
	name := "Alice"
	email := "alice@example.test"
	seenPasswords := []string{}
	seenPatches := []map[string]any{}
	userView := func() map[string]any {
		return map[string]any{
			"uid": "u1", "tenantUid": "ten-1", "kind": "user", "subject": email,
			"name": name, "email": email, "authSource": "local",
			"groups": []string{}, "localGroups": []string{}, "disabled": disabled,
			"hasPassword": true,
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tenants/acme/directory/users", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(t, w, 200, map[string]any{"items": []any{userView()}})
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		seenPasswords = append(seenPasswords, body["password"].(string))
		mu.Lock()
		if v, ok := body["name"].(string); ok {
			name = v
		}
		if v, ok := body["email"].(string); ok {
			email = v
		}
		mu.Unlock()
		writeJSON(t, w, 201, userView())
	})
	mux.HandleFunc("/api/v1/tenants/acme/directory/users/u1", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if gone {
			writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "utilisateur introuvable"}})
			return
		}
		switch r.Method {
		case http.MethodGet:
			view := userView()
			// Even if a server ever returned a password field, Read must not
			// copy it back into state.
			view["password"] = "server-leak"
			writeJSON(t, w, 200, view)
		case http.MethodPatch:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			seenPatches = append(seenPatches, body)
			if v, ok := body["name"].(string); ok {
				name = v
			}
			if v, ok := body["email"].(string); ok {
				email = v
			}
			if v, ok := body["disabled"].(bool); ok {
				disabled = v
			}
			writeJSON(t, w, 200, userView())
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			writeJSON(t, w, 405, map[string]any{})
		}
	})
	rec := &recordingServer{}
	mux.HandleFunc("/api/v1/tenants/acme/directory/users/u1/password", func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		seenPasswords = append(seenPasswords, body["password"])
		mu.Unlock()
		writeJSON(t, w, 200, map[string]any{"uid": "u1", "updated": true})
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"name": "Alice", "email": "alice@example.test", "password": "s3cret-pass-1",
	})
	if diags := res.CreateContext(ctx, d, meta); diags.HasError() || d.Id() != "u1" || d.Get("uid") != "u1" {
		t.Fatalf("user create id=%q uid=%q diags=%v", d.Id(), d.Get("uid"), diags)
	}
	if got := d.Get("password"); got != "s3cret-pass-1" {
		t.Fatalf("user password after create=%q", got)
	}

	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "u1" || d.Get("name") != "Alice" || d.Get("email") != "alice@example.test" || d.Get("disabled") != false {
		t.Fatalf("user read id=%q name=%q email=%q disabled=%v diags=%v", d.Id(), d.Get("name"), d.Get("email"), d.Get("disabled"), diags)
	}
	if got := d.Get("password"); got != "s3cret-pass-1" {
		t.Fatalf("user password after read=%q (Read must never set password)", got)
	}

	// Drift: user deleted server-side -> Read clears ID.
	mu.Lock()
	gone = true
	mu.Unlock()
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "" {
		t.Fatalf("user drift id=%q diags=%v", d.Id(), diags)
	}
	mu.Lock()
	gone = false
	mu.Unlock()
	d.SetId("u1")

	// Update profile and password together.
	upd := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"name": "Alice B", "email": "alice.b@example.test", "password": "new-pass-1234", "disabled": true,
	})
	upd.SetId("u1")
	if diags := res.UpdateContext(ctx, upd, meta); diags.HasError() {
		t.Fatalf("user update diags=%v", diags)
	}
	if len(seenPatches) != 1 || seenPatches[0]["name"] != "Alice B" || seenPatches[0]["email"] != "alice.b@example.test" || seenPatches[0]["disabled"] != true {
		t.Fatalf("user update patches=%v", seenPatches)
	}
	if len(seenPasswords) < 2 || seenPasswords[len(seenPasswords)-1] != "new-pass-1234" {
		t.Fatalf("user passwords=%v", seenPasswords)
	}
	if rec.count("/api/v1/tenants/acme/directory/users/u1/password", http.MethodPost) != 1 {
		t.Fatalf("user password update requests=%d", rec.count("/api/v1/tenants/acme/directory/users/u1/password", http.MethodPost))
	}

	if diags := res.DeleteContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("user delete diags=%v", diags)
	}

	// Import by UID: Read fills profile, password stays empty.
	imp := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	imp.SetId("u1")
	imported, err := res.Importer.StateContext(ctx, imp, meta)
	if err != nil || len(imported) != 1 {
		t.Fatalf("user import err=%v len=%d", err, len(imported))
	}
	if diags := res.ReadContext(ctx, imported[0], meta); diags.HasError() || imported[0].Id() != "u1" || imported[0].Get("uid") != "u1" || imported[0].Get("name") != "Alice B" || imported[0].Get("email") != "alice.b@example.test" {
		t.Fatalf("user import read id=%q uid=%q name=%q email=%q diags=%v", imported[0].Id(), imported[0].Get("uid"), imported[0].Get("name"), imported[0].Get("email"), diags)
	}
	if got := imported[0].Get("password"); got != "" {
		t.Fatalf("user import password=%q, want empty", got)
	}
}

// TestGroupMemberResource covers group membership create/read/delete/import,
// group-name resolution and idempotent delete.
func TestGroupMemberResource(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_group_member"]
	if res == nil {
		t.Fatal("missing resource minicloud_group_member")
	}
	for _, field := range []string{"group_uid", "principal_uid"} {
		s := res.Schema[field]
		if s == nil || !s.Required || !s.ForceNew {
			t.Fatalf("group_member %s schema=%+v", field, s)
		}
	}
	if s := res.Schema["tenant"]; s == nil || !s.Optional || !s.ForceNew {
		t.Fatalf("group_member tenant schema=%+v", s)
	}

	var mu sync.Mutex
	gone := false
	present := true
	deletes := 0
	listCalls := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tenants/acme/groups", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		listCalls++
		if gone {
			writeJSON(t, w, 200, map[string]any{"items": []any{}})
			return
		}
		writeJSON(t, w, 200, map[string]any{"items": []any{map[string]any{"uid": "g1", "name": "admins"}}})
	})
	mux.HandleFunc("/api/v1/tenants/acme/groups/g1/members", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if gone {
			writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "groupe introuvable"}})
			return
		}
		switch r.Method {
		case http.MethodPost:
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["principalUid"] == "" {
				t.Errorf("group member add missing principalUid")
			}
			present = true
			writeJSON(t, w, 201, map[string]any{"groupUid": "g1", "principalUid": body["principalUid"]})
		case http.MethodGet:
			items := []any{}
			if present {
				items = append(items, map[string]any{"uid": "u1", "kind": "user", "tenantUid": "ten-1", "name": "Alice"})
			}
			writeJSON(t, w, 200, map[string]any{"items": items})
		}
	})
	mux.HandleFunc("/api/v1/tenants/acme/groups/g1/members/u1", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		deletes++
		if deletes > 1 {
			writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "membre introuvable"}})
			return
		}
		present = false
		w.WriteHeader(http.StatusNoContent)
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"group_uid": "admins", "principal_uid": "u1"})
	if diags := res.CreateContext(ctx, d, meta); diags.HasError() || d.Id() != "g1/u1" {
		t.Fatalf("group member create id=%q diags=%v", d.Id(), diags)
	}
	if got := d.Get("group_uid"); got != "admins" {
		t.Fatalf("group member group_uid=%q, want configured name preserved in state", got)
	}
	// Read must use the canonical group UID from the ID, not resolve the
	// configured attribute through ListGroups again, and must not rewrite
	// the configured name in state (which would cause ForceNew drift).
	mu.Lock()
	listBefore := listCalls
	mu.Unlock()
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "g1/u1" {
		t.Fatalf("group member read id=%q diags=%v", d.Id(), diags)
	}
	if got := d.Get("group_uid"); got != "admins" {
		t.Fatalf("group member group_uid after read=%q, want configured name preserved", got)
	}
	mu.Lock()
	listAfter := listCalls
	mu.Unlock()
	if listAfter != listBefore {
		t.Fatalf("group member read re-resolved groups: calls %d -> %d", listBefore, listAfter)
	}

	// Missing membership clears ID so Terraform recreates it.
	mu.Lock()
	present = false
	mu.Unlock()
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "" {
		t.Fatalf("group member drift id=%q diags=%v", d.Id(), diags)
	}
	mu.Lock()
	present = true
	mu.Unlock()
	d.SetId("g1/u1")

	// Delete uses the canonical UID from the ID even if the attribute was
	// changed, and is idempotent when the server answers 404 on retry.
	_ = d.Set("group_uid", "another-renamed-group")
	if diags := res.DeleteContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("group member delete diags=%v", diags)
	}
	if diags := res.DeleteContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("group member second delete diags=%v", diags)
	}
	mu.Lock()
	gotDeletes := deletes
	mu.Unlock()
	if gotDeletes != 2 {
		t.Fatalf("group member canonical delete requests=%d, want 2", gotDeletes)
	}

	// Import format group/principal; Read still must not re-resolve groups.
	mu.Lock()
	present = true
	listBefore = listCalls
	mu.Unlock()
	imp := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	imp.SetId(" g1 / u1 ")
	imported, err := res.Importer.StateContext(ctx, imp, meta)
	if err != nil || len(imported) != 1 || imported[0].Get("group_uid") != "g1" || imported[0].Get("principal_uid") != "u1" || imported[0].Id() != "g1/u1" {
		t.Fatalf("group member import err=%v len=%d group=%v principal=%v id=%q", err, len(imported), imp.Get("group_uid"), imp.Get("principal_uid"), imp.Id())
	}
	if diags := res.ReadContext(ctx, imported[0], meta); diags.HasError() || imported[0].Id() != "g1/u1" {
		t.Fatalf("group member import read id=%q diags=%v", imported[0].Id(), diags)
	}
	mu.Lock()
	listAfter = listCalls
	mu.Unlock()
	if listAfter != listBefore {
		t.Fatalf("group member import/read re-resolved groups: calls %d -> %d", listBefore, listAfter)
	}

	// Malformed import is rejected.
	bad := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	bad.SetId("g1")
	if _, err := res.Importer.StateContext(ctx, bad, meta); err == nil {
		t.Fatal("group member malformed import should error")
	}
}

// TestGroupMemberResolutionErrorsAndConflict covers propagation of group-list
// errors during name resolution and idempotent creation on 409 conflict.
func TestGroupMemberResolutionErrorsAndConflict(t *testing.T) {
	p := Provider()
	res := p.ResourcesMap["minicloud_group_member"]
	if res == nil {
		t.Fatal("missing resource minicloud_group_member")
	}
	ctx := context.Background()

	t.Run("list error surfaces diagnostic", func(t *testing.T) {
		addCalls := 0
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v1/tenants/acme/groups", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(t, w, 500, map[string]any{"error": map[string]any{"code": "internal_error", "message": "group list transient failure"}})
		})
		memberHandler := func(w http.ResponseWriter, r *http.Request) {
			addCalls++
			writeJSON(t, w, 201, map[string]any{"groupUid": "g1", "principalUid": "u1"})
		}
		mux.HandleFunc("/api/v1/tenants/acme/groups/admins/members", memberHandler)
		mux.HandleFunc("/api/v1/tenants/acme/groups/g1/members", memberHandler)

		meta := &providerMeta{client: newClient(t, mux), tenant: "acme"}
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"group_uid": "admins", "principal_uid": "u1"})
		diags := res.CreateContext(ctx, d, meta)
		if !diags.HasError() {
			t.Fatalf("group member create with failed group list should error, id=%q", d.Id())
		}
		if addCalls != 0 {
			t.Fatalf("group member add calls=%d, want 0 after resolution error", addCalls)
		}
	})

	t.Run("already member conflict is idempotent", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v1/tenants/acme/groups", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(t, w, 200, map[string]any{"items": []any{map[string]any{"uid": "g1", "name": "admins"}}})
		})
		mux.HandleFunc("/api/v1/tenants/acme/groups/g1/members", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(t, w, 409, map[string]any{"error": map[string]any{"code": "conflict", "message": "membre déjà présent"}})
		})

		meta := &providerMeta{client: newClient(t, mux), tenant: "acme"}
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"group_uid": "admins", "principal_uid": "u1"})
		diags := res.CreateContext(ctx, d, meta)
		if diags.HasError() || d.Id() != "g1/u1" || d.Get("group_uid") != "admins" {
			t.Fatalf("group member conflict create id=%q group=%q diags=%v", d.Id(), d.Get("group_uid"), diags)
		}
	})
}

// TestApplicationUpdateResource covers in-place PATCH updates and sensitive
// secret rotation for minicloud_application.
func TestApplicationUpdateResource(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_application"]
	if res == nil {
		t.Fatal("missing resource minicloud_application")
	}
	for _, field := range []string{"name", "public", "trusted", "redirect_uris", "scopes"} {
		if res.Schema[field].ForceNew {
			t.Fatalf("application %s must be updatable in place", field)
		}
	}
	if !res.Schema["client_secret"].Sensitive {
		t.Fatal("application client_secret must be sensitive")
	}
	rot, ok := res.Schema["rotation_token"]
	if !ok || !rot.Optional || rot.ForceNew {
		t.Fatalf("application rotation_token schema=%+v", rot)
	}
	if res.UpdateContext == nil {
		t.Fatal("application resource missing UpdateContext")
	}

	var mu sync.Mutex
	gone := false
	app := map[string]any{
		"clientId": "app-1", "name": "demo", "public": false, "trusted": false,
		"redirectUris": []string{"https://demo.example.test/cb"}, "scopes": []string{"openid"},
	}
	patches := 0
	rotations := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tenants/acme/applications", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		app["name"] = body["name"]
		app["public"] = body["public"]
		app["trusted"] = body["trusted"]
		app["redirectUris"] = body["redirectUris"]
		app["scopes"] = body["scopes"]
		mu.Unlock()
		writeJSON(t, w, 201, map[string]any{"application": app, "clientSecret": "sec-1"})
	})
	mux.HandleFunc("/api/v1/tenants/acme/applications/app-1", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if gone {
			writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "application introuvable"}})
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(t, w, 200, app)
		case http.MethodPatch:
			patches++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			for _, k := range []string{"name", "public", "trusted", "redirectUris", "scopes"} {
				if v, ok := body[k]; ok {
					app[k] = v
				}
			}
			writeJSON(t, w, 200, map[string]any{"application": app})
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc("/api/v1/tenants/acme/applications/app-1/secret", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		rotations++
		mu.Unlock()
		writeJSON(t, w, 200, map[string]any{"clientId": "app-1", "clientSecret": "rotated-secret"})
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"name": "demo", "redirect_uris": []any{"https://demo.example.test/cb"}, "scopes": []any{"openid"},
	})
	if diags := res.CreateContext(ctx, d, meta); diags.HasError() || d.Id() != "app-1" || d.Get("client_secret") != "sec-1" {
		t.Fatalf("application create id=%q secret=%q diags=%v", d.Id(), d.Get("client_secret"), diags)
	}
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "app-1" || d.Get("name") != "demo" {
		t.Fatalf("application read id=%q name=%q diags=%v", d.Id(), d.Get("name"), diags)
	}

	// In-place profile update must PATCH, not replace, and must not rotate
	// when rotation_token is untouched.
	upd := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"name":          "demo2",
		"public":        true,
		"trusted":       true,
		"redirect_uris": []any{"https://demo.example.test/cb2"},
		"scopes":        []any{"openid", "profile"},
	})
	upd.SetId("app-1")
	_ = upd.Set("client_secret", "stale-secret")
	if diags := res.UpdateContext(ctx, upd, meta); diags.HasError() {
		t.Fatalf("application update diags=%v", diags)
	}
	if patches != 1 {
		t.Fatalf("application patch count=%d, want 1", patches)
	}
	if rotations != 0 {
		t.Fatalf("application rotate count=%d, want 0", rotations)
	}
	if got := upd.Get("client_secret"); got != "" {
		t.Fatalf("application confidential->public secret=%q, want cleared", got)
	}
	if diags := res.ReadContext(ctx, upd, meta); diags.HasError() || upd.Get("name") != "demo2" || upd.Get("public") != true || upd.Get("trusted") != true {
		t.Fatalf("application updated read name=%v public=%v trusted=%v diags=%v", upd.Get("name"), upd.Get("public"), upd.Get("trusted"), diags)
	}
	uris := upd.Get("redirect_uris").([]any)
	scopes := upd.Get("scopes").([]any)
	if len(uris) != 1 || uris[0] != "https://demo.example.test/cb2" || len(scopes) != 2 || scopes[1] != "profile" {
		t.Fatalf("application updated uris=%v scopes=%v", uris, scopes)
	}

	// Changing rotation_token calls rotate-secret and updates sensitive secret.
	rotData := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"name": "demo2", "redirect_uris": []any{"https://demo.example.test/cb2"}, "scopes": []any{"openid", "profile"},
		"rotation_token": "v1",
	})
	rotData.SetId("app-1")
	if diags := res.UpdateContext(ctx, rotData, meta); diags.HasError() {
		t.Fatalf("application rotate update diags=%v", diags)
	}
	if rotations != 1 {
		t.Fatalf("application rotate count after token change=%d, want 1", rotations)
	}
	if got := rotData.Get("client_secret"); got != "rotated-secret" {
		t.Fatalf("application rotated secret=%q", got)
	}

	// Drift: deleted application -> Read clears ID.
	mu.Lock()
	gone = true
	mu.Unlock()
	if diags := res.ReadContext(ctx, upd, meta); diags.HasError() || upd.Id() != "" {
		t.Fatalf("application drift id=%q diags=%v", upd.Id(), diags)
	}
	mu.Lock()
	gone = false
	mu.Unlock()

	if diags := res.DeleteContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("application delete diags=%v", diags)
	}
}

// TestApplicationRoleAndMappingIdempotentConflict verifies declarative role
// and mapping creation succeeds when the server already seeded the same role
// or mapping (HTTP 409), which happens for managed clients such as DB Studio.
func TestApplicationRoleAndMappingIdempotentConflict(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tenants/acme/applications/minicloud-dbstudio/roles", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			writeJSON(t, w, 409, map[string]any{"error": map[string]any{"code": "conflict", "message": "rôle existant"}})
			return
		}
		writeJSON(t, w, 200, map[string]any{"items": []any{map[string]any{"role": "admin", "description": "Administrateur DB Studio"}}})
	})
	mux.HandleFunc("/api/v1/tenants/acme/applications/minicloud-dbstudio/roleMappings", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			writeJSON(t, w, 409, map[string]any{"error": map[string]any{"code": "conflict", "message": "mapping existant"}})
			return
		}
		writeJSON(t, w, 200, map[string]any{"items": []any{map[string]any{"group": "admins", "role": "admin"}}})
	})
	meta := &providerMeta{client: newClient(t, mux), tenant: "acme"}

	roleRes := p.ResourcesMap["minicloud_application_role"]
	roleData := schema.TestResourceDataRaw(t, roleRes.Schema, map[string]any{"client_id": "minicloud-dbstudio", "role": "admin", "description": "Administrateur DB Studio"})
	if diags := roleRes.CreateContext(ctx, roleData, meta); diags.HasError() || roleData.Id() != "minicloud-dbstudio:admin" {
		t.Fatalf("role conflict create id=%q diags=%v", roleData.Id(), diags)
	}
	mapRes := p.ResourcesMap["minicloud_application_role_mapping"]
	mapData := schema.TestResourceDataRaw(t, mapRes.Schema, map[string]any{"client_id": "minicloud-dbstudio", "group": "admins", "role": "admin"})
	if diags := mapRes.CreateContext(ctx, mapData, meta); diags.HasError() || mapData.Id() != "minicloud-dbstudio:admins:admin" {
		t.Fatalf("mapping conflict create id=%q diags=%v", mapData.Id(), diags)
	}

	// Non-409 errors must still fail creation for both resources.
	errorMux := http.NewServeMux()
	errorMux.HandleFunc("/api/v1/tenants/acme/applications/minicloud-dbstudio/roles", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 500, map[string]any{"error": map[string]any{"code": "internal_error", "message": "boom"}})
	})
	errorMux.HandleFunc("/api/v1/tenants/acme/applications/minicloud-dbstudio/roleMappings", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 403, map[string]any{"error": map[string]any{"code": "forbidden", "message": "denied"}})
	})
	errorMeta := &providerMeta{client: newClient(t, errorMux), tenant: "acme"}
	errorRole := schema.TestResourceDataRaw(t, roleRes.Schema, map[string]any{"client_id": "minicloud-dbstudio", "role": "admin"})
	if diags := roleRes.CreateContext(ctx, errorRole, errorMeta); !diags.HasError() || errorRole.Id() != "" {
		t.Fatalf("role 500 create should fail: id=%q diags=%v", errorRole.Id(), diags)
	}
	errorMap := schema.TestResourceDataRaw(t, mapRes.Schema, map[string]any{"client_id": "minicloud-dbstudio", "group": "admins", "role": "admin"})
	if diags := mapRes.CreateContext(ctx, errorMap, errorMeta); !diags.HasError() || errorMap.Id() != "" {
		t.Fatalf("mapping 403 create should fail: id=%q diags=%v", errorMap.Id(), diags)
	}
}
