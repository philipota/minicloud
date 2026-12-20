package catalog

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
