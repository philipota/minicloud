package catalog

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestStoreSeedCRUDPersistAndReload(t *testing.T) {
	dir := t.TempDir()
	seed := filepath.Join(dir, "seed.json")
	data := filepath.Join(dir, "data", "portal.json")
	seedRaw := `{"services":[{"id":"git","name":"Git","category":"Collaboration","url_public":"https://git.example","tags":["code"]}]}`
	if err := os.WriteFile(seed, []byte(seedRaw), 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewStore(data)
	if err := store.Load(seed); err != nil {
		t.Fatalf("Load: %v", err)
	}
	items, total := store.List(ListFilter{})
	if total != 1 || len(items) != 1 || items[0].ID != "git" {
		t.Fatalf("unexpected seed list: %+v total=%d", items, total)
	}
	if _, err := store.Create(ServiceInput{ID: "git", Name: "Duplicate"}, 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	created, err := store.Create(ServiceInput{
		ID: "notify", Name: "Notifications", Category: "Plateforme",
		URLPublic: "https://notify.example", Tags: []string{"push", "alerts", "push"},
	}, 0)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.Version != 1 || len(created.Tags) != 2 {
		t.Fatalf("created = %+v", created)
	}
	if _, err := store.Update("notify", ServiceInput{ID: "notify", Name: "Notifications", Tags: []string{}}, 2); !errors.Is(err, ErrVersionMismatch) {
		t.Fatalf("expected version mismatch, got %v", err)
	}
	updated, err := store.Update("notify", ServiceInput{
		ID: "notify", Name: "Notifications", Category: "Plateforme",
		URLPublic: "https://notify.example", Description: "Push", Tags: []string{"alerts"},
	}, 1)
	if err != nil || updated.Version != 2 || updated.Description != "Push" {
		t.Fatalf("Update: %+v err=%v", updated, err)
	}
	name := "Alertes"
	patched, err := store.Patch("notify", ServicePatch{Name: &name}, 2)
	if err != nil || patched.Version != 3 || patched.Name != "Alertes" {
		t.Fatalf("Patch: %+v err=%v", patched, err)
	}
	filtered, total := store.List(ListFilter{Query: "alertes", Tag: "alerts", Limit: 1})
	if total != 1 || len(filtered) != 1 {
		t.Fatalf("List filter: %+v total=%d", filtered, total)
	}
	if err := store.Delete("notify", 2); !errors.Is(err, ErrVersionMismatch) {
		t.Fatalf("expected version mismatch deleting stale version, got %v", err)
	}
	if err := store.Delete("notify", 3); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	reloaded := NewStore(data)
	if err := reloaded.Load(seed); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if _, err := reloaded.Get("notify"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted service still present: %v", err)
	}
	raw, err := os.ReadFile(data)
	if err != nil {
		t.Fatal(err)
	}
	var file File
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Services) != 1 || file.Services[0].ID != "git" {
		t.Fatalf("persisted file = %+v", file)
	}
}

func TestStoreLoadMergesSeedSSOURLsAndNewServices(t *testing.T) {
	dir := t.TempDir()
	seed := filepath.Join(dir, "seed.json")
	data := filepath.Join(dir, "data", "portal.json")
	if err := os.MkdirAll(filepath.Dir(data), 0o700); err != nil {
		t.Fatal(err)
	}
	persisted := `{"schema_version":1,"services":[` +
		`{"id":"git","name":"Git","url_public":"https://git.home.lab","url_internal":"https://forgejo.home.lab","version":2,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},` +
		`{"id":"directory","name":"Annuaire","url_internal":"https://lldap-ui.home.lab","version":1,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},` +
		`{"id":"legacy-custom","name":"Service existant","version":1,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}` +
		`]}`
	if err := os.WriteFile(data, []byte(persisted), 0o600); err != nil {
		t.Fatal(err)
	}
	seedRaw := `{"services":[` +
		`{"id":"git","name":"Git","url_public":"https://forgejo.ar-philipot.fr","url_internal":"https://forgejo.home.lab"},` +
		`{"id":"directory","name":"Annuaire","url_public":"https://lldap-ui.ar-philipot.fr","url_internal":"https://lldap-ui.home.lab"},` +
		`{"id":"security","name":"Sécurité","url_public":"https://crowdsec.ar-philipot.fr","url_internal":"https://crowdsec.home.lab"}` +
		`]}`
	if err := os.WriteFile(seed, []byte(seedRaw), 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewStore(data)
	if err := store.Load(seed); err != nil {
		t.Fatalf("Load: %v", err)
	}
	git, err := store.Get("git")
	if err != nil || git.URLPublic != "https://forgejo.ar-philipot.fr" || git.Version != 3 {
		t.Fatalf("git merge = %+v err=%v", git, err)
	}
	directory, err := store.Get("directory")
	if err != nil || directory.URLPublic != "https://lldap-ui.ar-philipot.fr" || directory.Version != 2 {
		t.Fatalf("directory merge = %+v err=%v", directory, err)
	}
	if _, err := store.Get("security"); err != nil {
		t.Fatalf("new seed service missing: %v", err)
	}
	if _, err := store.Get("legacy-custom"); err != nil {
		t.Fatalf("existing custom service must be preserved: %v", err)
	}
	_, total := store.List(ListFilter{})
	if total != 4 {
		t.Fatalf("total = %d, want 4", total)
	}
	raw, err := os.ReadFile(data)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "https://crowdsec.ar-philipot.fr") {
		t.Fatalf("merged catalog not persisted: %s", raw)
	}
}

func TestStoreValidationAndConcurrency(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "portal.json"))
	if err := store.Load(""); err != nil {
		t.Fatal(err)
	}
	cases := []ServiceInput{
		{ID: "Bad_ID", Name: "x"},
		{ID: "ok", Name: ""},
		{ID: "ok", Name: "ok", URLPublic: "javascript:alert(1)"},
		{ID: "ok", Name: "ok", URLInternal: "https://user:pass@example.com"},
		{ID: "ok", Name: "ok", HealthURL: "ftp://example.com"},
		{ID: "ok", Name: "ok", Tags: []string{"Bad Tag"}},
	}
	for _, in := range cases {
		if _, err := store.Create(in, 0); err == nil {
			t.Fatalf("expected validation error for %+v", in)
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			id := "svc-" + string(rune('a'+n))
			_, _ = store.Create(ServiceInput{ID: id, Name: "Service " + id}, 0)
		}(i)
	}
	wg.Wait()
	_, total := store.List(ListFilter{})
	if total != 8 {
		t.Fatalf("expected 8 services, got %d", total)
	}
}
