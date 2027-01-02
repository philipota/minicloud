package jobs

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

type fakeReclaimer struct {
	refs   map[string]struct{}
	keep   int
	pruned int
}

func (f *fakeReclaimer) PruneRegistry(_ context.Context, refs map[string]struct{}, keep int) (int, error) {
	f.refs = refs
	f.keep = keep
	return f.pruned, nil
}

func TestRegistryGCHandlerPreservesAllReferencedDigests(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	tenUID, _ := domain.NewUID()
	projUID, _ := domain.NewUID()
	grpUID, _ := domain.NewUID()
	_ = st.CreateTenant(ctx, domain.Tenant{UID: tenUID, Name: "acme"})
	_ = st.CreateProject(ctx, domain.Project{UID: projUID, TenantUID: tenUID, Name: "prod"})
	_ = st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: grpUID, ProjectUID: projUID, Name: "apps"})
	digestA := "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	digestB := "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	spec, _ := json.Marshal(map[string]any{
		"image":   "registry.home.lab/acme/prod/app@" + digestA,
		"release": map[string]any{"forge": "git", "repository": "acme/app"},
	})
	r := domain.Resource{
		UID: "r1", ID: domain.CanonicalResourceID("acme", "prod", "apps", "compute", "container-app", "app"),
		Name: "app", Provider: "compute", Type: "container-app", APIVersion: "v1",
		Tenant: "acme", TenantUID: tenUID, Project: "prod", ProjectUID: projUID,
		ResourceGroup: "apps", GroupUID: grpUID, Location: "local", Plan: "small", Spec: spec,
		Outputs: map[string]any{"lastHealthyImage": "registry.home.lab/acme/prod/app@" + digestB},
	}
	if err := st.CreateResource(ctx, r); err != nil {
		t.Fatal(err)
	}
	rec := &fakeReclaimer{pruned: 2}
	h := NewRegistryGCHandler(st, rec, 5)
	res, err := h.Run(ctx, Scope{Key: "platform"}, "")
	if err != nil || res.Failed != 0 || res.Succeeded != 2 {
		t.Fatalf("result=%+v err=%v", res, err)
	}
	if rec.keep != 5 {
		t.Fatalf("keep=%d", rec.keep)
	}
	for _, d := range []string{digestA, digestB} {
		if _, ok := rec.refs[d]; !ok {
			t.Fatalf("referenced digest %s not protected: %v", d, rec.refs)
		}
	}
}
