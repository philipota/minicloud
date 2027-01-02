package settings

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

func setup(t *testing.T) (*Service, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, err := secrets.LoadOrCreateKey(filepath.Join(dir, "k.key"))
	if err != nil {
		t.Fatal(err)
	}
	sec, err := secrets.NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	return NewService(st, sec), st
}

func TestSettingsSectionsValidationAndSecrets(t *testing.T) {
	ctx := context.Background()
	svc, st := setup(t)
	if len(Definitions()) != 12 {
		t.Fatalf("defs=%d", len(Definitions()))
	}
	if len(svc.Schema()) < 12 {
		t.Fatalf("schema=%d", len(svc.Schema()))
	}
	if _, err := svc.Get(ctx, Section("nope")); !errors.Is(err, ErrUnknownSection) {
		t.Fatalf("err=%v", err)
	}
	got, err := svc.Get(ctx, SectionRetention)
	if err != nil || got.Version != 0 || len(got.Value) == 0 {
		t.Fatalf("default=%+v err=%v", got, err)
	}
	if bad, err := svc.Plan(ctx, SectionTLS, json.RawMessage(`{"unknown":true}`)); err != nil || bad.Valid || len(bad.Errors) == 0 {
		t.Fatalf("unknown field accepted: %+v err=%v", bad, err)
	}
	res, err := svc.Plan(ctx, SectionRetention, json.RawMessage(`{"deletedRetentionDays":14}`))
	if err != nil || !res.Valid || !res.Changed {
		t.Fatalf("plan=%+v err=%v", res, err)
	}
	if _, err := st.GetSetting(ctx, string(SectionRetention)); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("plan persisted")
	}
	applied, err := svc.Apply(ctx, SectionRetention, json.RawMessage(`{"deletedRetentionDays":14}`), 0, "u1")
	if err != nil || applied.Version != 1 {
		t.Fatalf("apply=%+v err=%v", applied, err)
	}
	if _, err := svc.Apply(ctx, SectionRetention, json.RawMessage(`{"deletedRetentionDays":30}`), 0, "u1"); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("conflict err=%v", err)
	}
	secApplied, err := svc.Apply(ctx, SectionIdentity, json.RawMessage(`{"issuer":"https://auth.example","clientId":"portal","clientSecret":"top-secret"}`), 0, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if string(secApplied.Value) == "" || stringsContains(string(secApplied.Value), "top-secret") {
		t.Fatalf("secret leaked in apply: %s", secApplied.Value)
	}
	gotSec, err := svc.Get(ctx, SectionIdentity)
	if err != nil {
		t.Fatal(err)
	}
	if stringsContains(string(gotSec.Value), "top-secret") || stringsContains(string(gotSec.Value), "clientSecret") {
		t.Fatalf("secret leaked in get: %s", gotSec.Value)
	}
	raw, _ := st.GetSetting(ctx, string(SectionIdentity))
	if stringsContains(string(raw.Value), "top-secret") {
		t.Fatalf("secret stored plaintext: %s", raw.Value)
	}
	if !stringsContains(string(raw.Value), "secret://") {
		t.Fatalf("secret ref missing: %s", raw.Value)
	}
}

func stringsContains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})())
}

func TestRegistryAndPipelinesSettingsSections(t *testing.T) {
	ctx := context.Background()
	svc, _ := setup(t)
	for _, tc := range []struct {
		section Section
		input   string
	}{
		{SectionRegistry, `{"enabled":true,"endpoint":"registry.home.lab","publicExposure":false,"retentionKeep":10,"quotaMb":1024}`},
		{SectionPipelines, `{"enabled":true,"labels":["linux","podman","saas"],"maxConcurrent":2,"actionMirror":"https://git.home.lab/minicloud/pipelines-tasks","defaultRef":"v1"}`},
	} {
		res, err := svc.Plan(ctx, tc.section, json.RawMessage(tc.input))
		if err != nil || !res.Valid {
			t.Fatalf("%s plan=%+v err=%v", tc.section, res, err)
		}
		got, err := svc.Get(ctx, tc.section)
		if err != nil || len(got.Value) == 0 {
			t.Fatalf("%s get=%+v err=%v", tc.section, got, err)
		}
	}
	if bad, err := svc.Plan(ctx, SectionRegistry, json.RawMessage(`{"unknown":true}`)); err != nil || bad.Valid {
		t.Fatalf("registry unknown field accepted: %+v err=%v", bad, err)
	}
}
