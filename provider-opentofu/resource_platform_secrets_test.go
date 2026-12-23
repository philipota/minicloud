package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func stringMapValue(v any) map[string]string {
	out := map[string]string{}
	if raw, ok := v.(map[string]any); ok {
		for k, val := range raw {
			if s, ok := val.(string); ok {
				out[k] = s
			}
		}
	}
	return out
}

// TestVaultSetResource covers create/read (metadata only, no reveal)/update
// with If-Match/rotate/delete/drift/import and conflict diagnostics.
func TestVaultSetResource(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_vault_set"]
	if res == nil {
		t.Fatal("missing resource minicloud_vault_set")
	}
	if !res.Schema["entries"].Sensitive || res.Schema["entries"].Type != schema.TypeMap {
		t.Fatalf("vault_set entries schema=%+v", res.Schema["entries"])
	}
	for _, field := range []string{"uid", "version", "key_version"} {
		if s := res.Schema[field]; s == nil || !s.Computed {
			t.Fatalf("vault_set %s schema=%+v", field, s)
		}
	}
	if rot := res.Schema["rotation_token"]; rot == nil || !rot.Optional {
		t.Fatalf("vault_set rotation_token schema=%+v", rot)
	}

	var mu sync.Mutex
	gone := false
	name := ""
	entries := map[string]string{}
	version := 0
	keyVersion := 0
	reveals := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tenants/acme/vault/sets", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(t, w, 405, map[string]any{})
			return
		}
		var body struct {
			Name    string            `json:"name"`
			Entries map[string]string `json:"entries"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(t, w, 422, map[string]any{"error": map[string]any{"code": "validation_error", "message": err.Error()}})
			return
		}
		mu.Lock()
		name, entries = body.Name, body.Entries
		version, keyVersion = 1, 1
		mu.Unlock()
		writeJSON(t, w, 201, map[string]any{
			"uid": "vs-1", "tenantUid": "ten-1", "name": body.Name, "entryCount": len(body.Entries),
			"keyVersion": 1, "version": 1,
		})
	})
	mux.HandleFunc("/api/v1/tenants/acme/vault/sets/vs-1", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if gone {
			writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "coffre introuvable"}})
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(t, w, 200, map[string]any{
				"uid": "vs-1", "tenantUid": "ten-1", "name": name, "entryCount": len(entries),
				"keyVersion": keyVersion, "version": version,
			})
		case http.MethodPut:
			if r.Header.Get("If-Match") != `"`+itoaTest(version)+`"` {
				writeJSON(t, w, 409, map[string]any{"error": map[string]any{"code": "precondition_failed", "message": "version du coffre obsolète"}})
				return
			}
			var body struct {
				Name    string            `json:"name"`
				Entries map[string]string `json:"entries"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Name != "" {
				name = body.Name
			}
			entries = body.Entries
			version++
			writeJSON(t, w, 200, map[string]any{
				"uid": "vs-1", "tenantUid": "ten-1", "name": name, "entryCount": len(entries),
				"keyVersion": keyVersion, "version": version,
			})
		case http.MethodDelete:
			if r.Header.Get("If-Match") != `"`+itoaTest(version)+`"` {
				writeJSON(t, w, 409, map[string]any{"error": map[string]any{"code": "precondition_failed", "message": "version du coffre obsolète"}})
				return
			}
			gone = true
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc("/api/v1/tenants/acme/vault/sets/vs-1/reveal", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		reveals++
		mu.Unlock()
		writeJSON(t, w, 200, map[string]any{"uid": "vs-1", "name": name, "entries": entries, "version": version, "keyVersion": keyVersion})
	})
	mux.HandleFunc("/api/v1/tenants/acme/vault/sets/vs-1/rotate", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("If-Match") != `"`+itoaTest(version)+`"` {
			writeJSON(t, w, 409, map[string]any{"error": map[string]any{"code": "precondition_failed", "message": "version du coffre obsolète"}})
			return
		}
		keyVersion++
		version++
		writeJSON(t, w, 200, map[string]any{
			"uid": "vs-1", "tenantUid": "ten-1", "name": name, "entryCount": len(entries),
			"keyVersion": keyVersion, "version": version,
		})
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"name": "app", "entries": map[string]any{"username": "alice", "password": "s3cret-value"},
	})
	if diags := res.CreateContext(ctx, d, meta); diags.HasError() || d.Id() != "vs-1" || d.Get("uid") != "vs-1" || d.Get("version") != 1 || d.Get("key_version") != 1 {
		t.Fatalf("vault_set create id=%q uid=%q version=%v key_version=%v diags=%v", d.Id(), d.Get("uid"), d.Get("version"), d.Get("key_version"), diags)
	}
	mu.Lock()
	if entries["password"] != "s3cret-value" || name != "app" {
		mu.Unlock()
		t.Fatalf("vault_set create sent name=%q entries=%v", name, entries)
	}
	mu.Unlock()

	// Read metadata only; never call reveal or overwrite entries.
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "vs-1" || d.Get("name") != "app" || d.Get("version") != 1 || d.Get("key_version") != 1 {
		t.Fatalf("vault_set read id=%q name=%q version=%v key=%v diags=%v", d.Id(), d.Get("name"), d.Get("version"), d.Get("key_version"), diags)
	}
	if reveals != 0 {
		t.Fatalf("vault_set read called reveal %d times", reveals)
	}
	if got := stringMapValue(d.Get("entries")); got["password"] != "s3cret-value" {
		t.Fatalf("vault_set read clobbered entries=%v", got)
	}

	// Update in place with If-Match from state.
	upd := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"name": "app-renamed", "entries": map[string]any{"password": "rotated-value"},
	})
	upd.SetId("vs-1")
	_ = upd.Set("version", 1)
	_ = upd.Set("key_version", 1)
	if diags := res.UpdateContext(ctx, upd, meta); diags.HasError() || upd.Get("version") != 2 || upd.Get("name") != "app-renamed" {
		t.Fatalf("vault_set update version=%v name=%q diags=%v", upd.Get("version"), upd.Get("name"), diags)
	}
	mu.Lock()
	if version != 2 || name != "app-renamed" || entries["password"] != "rotated-value" {
		mu.Unlock()
		t.Fatal("vault_set update did not persist")
	}
	mu.Unlock()

	// Changing rotation_token rotates using the read version.
	rot := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"rotation_token": "v2",
	})
	rot.SetId("vs-1")
	_ = rot.Set("version", 2)
	_ = rot.Set("key_version", 1)
	if diags := res.UpdateContext(ctx, rot, meta); diags.HasError() || rot.Get("version") != 3 || rot.Get("key_version") != 2 {
		t.Fatalf("vault_set rotate version=%v key=%v diags=%v", rot.Get("version"), rot.Get("key_version"), diags)
	}

	// Stale version conflict maps to clear state-refresh guidance.
	mu.Lock()
	version = 9
	mu.Unlock()
	stale := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"name": "app-renamed", "entries": map[string]any{"password": "new"},
	})
	stale.SetId("vs-1")
	_ = stale.Set("version", 3)
	if diags := res.UpdateContext(ctx, stale, meta); !diags.HasError() || !strings.Contains(strings.ToLower(diags[0].Summary+" "+diags[0].Detail), "refresh") {
		t.Fatalf("vault_set stale update diags=%v", diags)
	}

	// Read drift clears ID when the backing set is deleted.
	mu.Lock()
	gone = true
	mu.Unlock()
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "" {
		t.Fatalf("vault_set drift id=%q diags=%v", d.Id(), diags)
	}

	// Restore, import by uid, delete idempotently.
	mu.Lock()
	gone = false
	version = 4
	mu.Unlock()
	imp := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	imp.SetId("vs-1")
	imported, err := res.Importer.StateContext(ctx, imp, meta)
	if err != nil || len(imported) != 1 {
		t.Fatalf("vault_set import err=%v len=%d", err, len(imported))
	}
	if diags := res.ReadContext(ctx, imported[0], meta); diags.HasError() || imported[0].Get("name") != "app-renamed" || imported[0].Get("version") != 4 || imported[0].Get("key_version") != 2 {
		t.Fatalf("vault_set import read name=%q version=%v key=%v diags=%v", imported[0].Get("name"), imported[0].Get("version"), imported[0].Get("key_version"), diags)
	}
	del := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"name": "app-renamed", "entries": map[string]any{"password": "rotated-value"}})
	del.SetId("vs-1")
	_ = del.Set("version", 4)
	if diags := res.DeleteContext(ctx, del, meta); diags.HasError() {
		t.Fatalf("vault_set delete diags=%v", diags)
	}
	if diags := res.DeleteContext(ctx, del, meta); diags.HasError() {
		t.Fatalf("vault_set second delete diags=%v", diags)
	}
}

// TestTransitKeyResource covers create/read/rotate triggers/conflict/delete
// idempotence/drift/import for minicloud_transit_key.
func TestTransitKeyResource(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_transit_key"]
	if res == nil {
		t.Fatal("missing resource minicloud_transit_key")
	}
	if res.Schema["type"].Default != "aes256-gcm96" {
		t.Fatalf("transit type default=%v", res.Schema["type"].Default)
	}
	if s := res.Schema["latest_version"]; s == nil || !s.Computed {
		t.Fatalf("transit latest_version schema=%+v", s)
	}
	if rot := res.Schema["rotation_token"]; rot == nil || !rot.Optional {
		t.Fatalf("transit rotation_token schema=%+v", rot)
	}
	for _, field := range []string{"name", "type", "derived", "convergent"} {
		if s := res.Schema[field]; s == nil || !s.ForceNew {
			t.Fatalf("transit %s schema=%+v", field, s)
		}
	}

	var mu sync.Mutex
	exists := false
	gone := false
	keyName := ""
	keyType := ""
	derived := false
	convergent := false
	latest := 0
	minVersion := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tenants/acme/transit/keys", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name       string `json:"name"`
			Type       string `json:"type"`
			Derived    bool   `json:"derived"`
			Convergent bool   `json:"convergent"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		defer mu.Unlock()
		if exists {
			writeJSON(t, w, 409, map[string]any{"error": map[string]any{"code": "conflict", "message": "clé transit déjà existante"}})
			return
		}
		exists, gone = true, false
		keyName, keyType, derived, convergent = body.Name, body.Type, body.Derived, body.Convergent
		if keyType == "" {
			keyType = "aes256-gcm96"
		}
		latest, minVersion = 1, 1
		writeJSON(t, w, 201, map[string]any{
			"uid": "tk-1", "name": keyName, "type": keyType, "derived": derived, "convergent": convergent,
			"latestVersion": latest, "minEncryptionVersion": minVersion,
		})
	})
	mux.HandleFunc("/api/v1/tenants/acme/transit/keys/orders", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !exists || gone {
			writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "clé transit introuvable"}})
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(t, w, 200, map[string]any{
				"uid": "tk-1", "name": keyName, "type": keyType, "derived": derived, "convergent": convergent,
				"latestVersion": latest, "minEncryptionVersion": minVersion,
				"versions": []any{map[string]any{"version": 1, "keyFingerprint": "fp"}},
			})
		case http.MethodDelete:
			gone = true
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc("/api/v1/tenants/acme/transit/keys/orders/rotate", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !exists || gone {
			writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "clé transit introuvable"}})
			return
		}
		if r.Header.Get("If-Match") != `"`+itoaTest(latest)+`"` {
			writeJSON(t, w, 409, map[string]any{"error": map[string]any{"code": "precondition_failed", "message": "version de clé transit obsolète"}})
			return
		}
		var body struct {
			MinEncryptionVersion int `json:"minEncryptionVersion"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		latest++
		if body.MinEncryptionVersion > 0 {
			if body.MinEncryptionVersion > latest || body.MinEncryptionVersion < minVersion {
				writeJSON(t, w, 422, map[string]any{"error": map[string]any{"code": "validation_error", "message": "version minimale invalide"}})
				return
			}
			minVersion = body.MinEncryptionVersion
		}
		writeJSON(t, w, 200, map[string]any{
			"uid": "tk-1", "name": keyName, "type": keyType, "derived": derived, "convergent": convergent,
			"latestVersion": latest, "minEncryptionVersion": minVersion,
		})
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"name": "orders", "derived": true, "convergent": true})
	if diags := res.CreateContext(ctx, d, meta); diags.HasError() || d.Id() != "orders" || d.Get("latest_version") != 1 || d.Get("type") != "aes256-gcm96" {
		t.Fatalf("transit create id=%q latest=%v type=%q diags=%v", d.Id(), d.Get("latest_version"), d.Get("type"), diags)
	}
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "orders" || d.Get("latest_version") != 1 || d.Get("min_encryption_version") != 1 || !d.Get("derived").(bool) || !d.Get("convergent").(bool) {
		t.Fatalf("transit read latest=%v min=%v diags=%v", d.Get("latest_version"), d.Get("min_encryption_version"), diags)
	}

	// rotation_token change triggers rotate using latest_version as If-Match.
	rot := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"name": "orders", "type": "aes256-gcm96", "derived": true, "convergent": true,
		"rotation_token": "v2",
	})
	rot.SetId("orders")
	_ = rot.Set("latest_version", 1)
	_ = rot.Set("min_encryption_version", 1)
	if diags := res.UpdateContext(ctx, rot, meta); diags.HasError() || rot.Get("latest_version") != 2 {
		t.Fatalf("transit rotate latest=%v diags=%v", rot.Get("latest_version"), diags)
	}

	// min_encryption_version change also rotates and sends the new minimum.
	rotMin := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"name": "orders", "type": "aes256-gcm96", "derived": true, "convergent": true,
		"min_encryption_version": 2,
	})
	rotMin.SetId("orders")
	_ = rotMin.Set("latest_version", 2)
	if diags := res.UpdateContext(ctx, rotMin, meta); diags.HasError() || rotMin.Get("latest_version") != 3 || rotMin.Get("min_encryption_version") != 2 {
		t.Fatalf("transit min update latest=%v min=%v diags=%v", rotMin.Get("latest_version"), rotMin.Get("min_encryption_version"), diags)
	}

	// Stale version conflict maps to refresh guidance.
	mu.Lock()
	latest = 8
	mu.Unlock()
	stale := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"name": "orders", "type": "aes256-gcm96", "rotation_token": "v3"})
	stale.SetId("orders")
	_ = stale.Set("latest_version", 3)
	if diags := res.UpdateContext(ctx, stale, meta); !diags.HasError() || !strings.Contains(strings.ToLower(diags[0].Summary+" "+diags[0].Detail), "refresh") {
		t.Fatalf("transit stale update diags=%v", diags)
	}

	// Drift clears ID; import by name restores fields.
	mu.Lock()
	gone = true
	mu.Unlock()
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "" {
		t.Fatalf("transit drift id=%q diags=%v", d.Id(), diags)
	}
	mu.Lock()
	gone = false
	latest = 4
	minVersion = 2
	mu.Unlock()
	imp := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	imp.SetId("orders")
	imported, err := res.Importer.StateContext(ctx, imp, meta)
	if err != nil || len(imported) != 1 {
		t.Fatalf("transit import err=%v len=%d", err, len(imported))
	}
	if diags := res.ReadContext(ctx, imported[0], meta); diags.HasError() || imported[0].Get("name") != "orders" || imported[0].Get("latest_version") != 4 || imported[0].Get("min_encryption_version") != 2 {
		t.Fatalf("transit import read name=%q latest=%v min=%v diags=%v", imported[0].Get("name"), imported[0].Get("latest_version"), imported[0].Get("min_encryption_version"), diags)
	}

	// Delete is idempotent.
	del := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"name": "orders"})
	del.SetId("orders")
	if diags := res.DeleteContext(ctx, del, meta); diags.HasError() {
		t.Fatalf("transit delete diags=%v", diags)
	}
	if diags := res.DeleteContext(ctx, del, meta); diags.HasError() {
		t.Fatalf("transit second delete diags=%v", diags)
	}
}

// TestSettingResource covers create/read secret omission/update with If-Match/
// reset delete/conflict diagnostics/drift/import for minicloud_setting.
func TestSettingResource(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_setting"]
	if res == nil {
		t.Fatal("missing resource minicloud_setting")
	}
	if !res.Schema["section"].ForceNew {
		t.Fatal("setting section must be ForceNew")
	}
	if s := res.Schema["version"]; s == nil || !s.Computed {
		t.Fatalf("setting version schema=%+v", s)
	}
	if !res.Schema["value"].Sensitive {
		t.Fatal("setting value must be sensitive because sections may contain write-only secret fields")
	}

	var mu sync.Mutex
	gone := false
	version := 0
	value := map[string]any{}
	lastIfMatch := ""
	lastBody := ""
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/settings/identity", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if gone {
			writeJSON(t, w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "section inconnue"}})
			return
		}
		lastIfMatch = r.Header.Get("If-Match")
		switch r.Method {
		case http.MethodGet:
			// Simulate a server that accidentally echoes a secret field: the
			// provider must still strip known secret fields before state.
			view := map[string]any{}
			for k, v := range value {
				view[k] = v
			}
			writeJSON(t, w, 200, map[string]any{"section": "identity", "version": version, "value": map[string]any{"issuer": view["issuer"], "clientId": view["clientId"], "clientSecret": "server-leak"}})
		case http.MethodPut:
			if lastIfMatch != `"`+itoaTest(version)+`"` {
				writeJSON(t, w, 409, map[string]any{"error": map[string]any{"code": "conflict", "message": "version obsolète"}})
				return
			}
			raw := new(json.RawMessage)
			if err := json.NewDecoder(r.Body).Decode(raw); err != nil {
				writeJSON(t, w, 422, map[string]any{"error": map[string]any{"code": "validation_error", "message": err.Error()}})
				return
			}
			lastBody = string(*raw)
			var parsed map[string]any
			if err := json.Unmarshal(*raw, &parsed); err != nil {
				writeJSON(t, w, 422, map[string]any{"error": map[string]any{"code": "validation_error", "message": "JSON invalide"}})
				return
			}
			clean := map[string]any{}
			for k, v := range parsed {
				if k != "clientSecret" {
					clean[k] = v
				}
			}
			value = clean
			version++
			writeJSON(t, w, 200, map[string]any{"section": "identity", "version": version, "value": value})
		case http.MethodDelete:
			if lastIfMatch != `"`+itoaTest(version)+`"` {
				writeJSON(t, w, 409, map[string]any{"error": map[string]any{"code": "conflict", "message": "version obsolète"}})
				return
			}
			value = map[string]any{"issuer": "", "clientId": ""}
			version++
			writeJSON(t, w, 200, map[string]any{"section": "identity", "version": version, "value": value})
		}
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	ctx := context.Background()

	configuredValue := `{"issuer":"https://auth.example","clientId":"portal","clientSecret":"top-secret"}`
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"section": "identity",
		"value":   configuredValue,
	})
	if diags := res.CreateContext(ctx, d, meta); diags.HasError() || d.Id() != "identity" || d.Get("version") != 1 {
		t.Fatalf("setting create id=%q version=%v diags=%v", d.Id(), d.Get("version"), diags)
	}
	if !strings.Contains(lastBody, "top-secret") {
		t.Fatalf("setting create did not send configured value: %q", lastBody)
	}
	// Configured value (including write-only secret fields) stays in the
	// sensitive state attribute so plans converge; the server's cleaned value
	// must not replace it or echo secrets.
	if d.Get("value") != configuredValue {
		t.Fatalf("setting create state value=%q want %q", d.Get("value"), configuredValue)
	}

	// Read records the new version without clobbering the configured value or
	// leaking echoed secret fields from the server.
	mu.Lock()
	version = 2
	value = map[string]any{"issuer": "https://auth.example", "clientId": "portal"}
	mu.Unlock()
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "identity" || d.Get("section") != "identity" || d.Get("version") != 2 {
		t.Fatalf("setting read id=%q section=%q version=%v diags=%v", d.Id(), d.Get("section"), d.Get("version"), diags)
	}
	if d.Get("value") != configuredValue || strings.Contains(d.Get("value").(string), "server-leak") {
		t.Fatalf("setting read clobbered/leaked value=%q", d.Get("value"))
	}
	if !strings.Contains(d.Get("value").(string), "https://auth.example") {
		t.Fatalf("setting read value=%q", d.Get("value"))
	}

	// Non-secret remote drift replaces the state value with the sanitized
	// server value (still no secret fields).
	mu.Lock()
	value = map[string]any{"issuer": "https://drifted.example", "clientId": "portal"}
	mu.Unlock()
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() {
		t.Fatalf("setting drift read diags=%v", diags)
	}
	if got := d.Get("value").(string); !strings.Contains(got, "https://drifted.example") || strings.Contains(got, "server-leak") || strings.Contains(got, "top-secret") {
		t.Fatalf("setting drift state value=%q", got)
	}
	// Restore matching remote before the update/delete flow below.
	mu.Lock()
	value = map[string]any{"issuer": "https://auth.example", "clientId": "portal"}
	mu.Unlock()
	_ = d.Set("value", configuredValue)

	// Update sends If-Match and raw JSON value.
	upd := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"section": "identity",
		"value":   `{"issuer":"https://new.example","clientId":"portal"}`,
	})
	upd.SetId("identity")
	_ = upd.Set("version", 2)
	if diags := res.UpdateContext(ctx, upd, meta); diags.HasError() || upd.Get("version") != 3 {
		t.Fatalf("setting update version=%v diags=%v", upd.Get("version"), diags)
	}
	mu.Lock()
	if lastIfMatch != `"2"` || !strings.Contains(lastBody, "https://new.example") {
		mu.Unlock()
		t.Fatalf("setting update request if-match=%q body=%q", lastIfMatch, lastBody)
	}
	mu.Unlock()

	// Stale If-Match conflict maps to state refresh guidance.
	stale := schema.TestResourceDataRaw(t, res.Schema, map[string]any{
		"section": "identity",
		"value":   `{"issuer":"https://stale.example","clientId":"portal"}`,
	})
	stale.SetId("identity")
	_ = stale.Set("version", 1)
	if diags := res.UpdateContext(ctx, stale, meta); !diags.HasError() || !strings.Contains(strings.ToLower(diags[0].Summary+" "+diags[0].Detail), "refresh") {
		t.Fatalf("setting stale update diags=%v", diags)
	}

	// Delete resets defaults with If-Match from state.
	if diags := res.DeleteContext(ctx, upd, meta); diags.HasError() {
		t.Fatalf("setting delete diags=%v", diags)
	}
	mu.Lock()
	if lastIfMatch != `"3"` || version != 4 {
		mu.Unlock()
		t.Fatalf("setting reset if-match=%q version=%d", lastIfMatch, version)
	}
	mu.Unlock()

	// Drift: unknown/removed section clears ID.
	mu.Lock()
	gone = true
	mu.Unlock()
	if diags := res.ReadContext(ctx, d, meta); diags.HasError() || d.Id() != "" {
		t.Fatalf("setting drift id=%q diags=%v", d.Id(), diags)
	}
	mu.Lock()
	gone = false
	version = 4
	value = map[string]any{"issuer": "https://import.example", "clientId": "portal"}
	mu.Unlock()
	imp := schema.TestResourceDataRaw(t, res.Schema, map[string]any{})
	imp.SetId("identity")
	imported, err := res.Importer.StateContext(ctx, imp, meta)
	if err != nil || len(imported) != 1 {
		t.Fatalf("setting import err=%v len=%d", err, len(imported))
	}
	if diags := res.ReadContext(ctx, imported[0], meta); diags.HasError() || imported[0].Get("section") != "identity" || imported[0].Get("version") != 4 {
		t.Fatalf("setting import read section=%q version=%v diags=%v", imported[0].Get("section"), imported[0].Get("version"), diags)
	}
	if !strings.Contains(imported[0].Get("value").(string), "https://import.example") {
		t.Fatalf("setting import value=%q", imported[0].Get("value"))
	}
}

// TestTransitKeyCreateWithMinEncryptionVersion covers converging a configured
// min_encryption_version at create time by rotating the key until the server
// reports the requested minimum.
func TestTransitKeyCreateWithMinEncryptionVersion(t *testing.T) {
	p := Provider()
	if err := p.InternalValidate(); err != nil {
		t.Fatal(err)
	}
	res := p.ResourcesMap["minicloud_transit_key"]
	if res == nil {
		t.Fatal("missing resource minicloud_transit_key")
	}
	var mu sync.Mutex
	latest, minVersion := 1, 1
	rotateCalls := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tenants/acme/transit/keys", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name string `json:"name"`
			Type string `json:"type"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeJSON(t, w, 201, map[string]any{
			"uid": "tk-1", "name": body.Name, "type": body.Type,
			"latestVersion": latest, "minEncryptionVersion": minVersion,
		})
	})
	mux.HandleFunc("/api/v1/tenants/acme/transit/keys/orders/rotate", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("If-Match") != `"`+itoaTest(latest)+`"` {
			writeJSON(t, w, 409, map[string]any{"error": map[string]any{"code": "precondition_failed", "message": "version de clé transit obsolète"}})
			return
		}
		var body struct {
			MinEncryptionVersion int `json:"minEncryptionVersion"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		newLatest := latest + 1
		if body.MinEncryptionVersion > 0 {
			if body.MinEncryptionVersion > newLatest || body.MinEncryptionVersion < minVersion {
				writeJSON(t, w, 422, map[string]any{"error": map[string]any{"code": "validation_error", "message": "version minimale invalide"}})
				return
			}
			minVersion = body.MinEncryptionVersion
		}
		latest = newLatest
		rotateCalls++
		writeJSON(t, w, 200, map[string]any{
			"uid": "tk-1", "name": "orders", "type": "aes256-gcm96",
			"latestVersion": latest, "minEncryptionVersion": minVersion,
		})
	})

	c := newClient(t, mux)
	meta := &providerMeta{client: c, tenant: "acme"}
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]any{"name": "orders", "min_encryption_version": 2})
	if diags := res.CreateContext(context.Background(), d, meta); diags.HasError() || d.Get("latest_version") != 2 || d.Get("min_encryption_version") != 2 {
		t.Fatalf("transit create min version latest=%v min=%v diags=%v", d.Get("latest_version"), d.Get("min_encryption_version"), diags)
	}
	mu.Lock()
	calls := rotateCalls
	mu.Unlock()
	if calls != 1 {
		t.Fatalf("transit create min rotate calls=%d, want 1", calls)
	}
}

func itoaTest(v int) string {
	return strconv.Itoa(v)
}
