package controller

import (
	"context"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
)

func TestWorkloadReleaseHandlerScopesAndSkipsNonReleaseResources(t *testing.T) {
	ctx := context.Background()
	deps, st := newControllerJobsTestDeps(t)
	tenUID, _ := domain.NewUID()
	if err := st.CreateTenant(ctx, domain.Tenant{UID: tenUID, Name: "acme"}); err != nil {
		t.Fatal(err)
	}
	h := NewWorkloadReleaseHandler(st, deps.Resources)
	if h.Name() != "workload-release-sync" {
		t.Fatalf("name=%q", h.Name())
	}
	scopes, err := h.Scopes(ctx)
	if err != nil || len(scopes) != 1 || scopes[0].TenantUID != tenUID {
		t.Fatalf("scopes=%+v err=%v", scopes, err)
	}
	res, err := h.Run(ctx, scopes[0], "")
	if err != nil || res.Processed != 0 {
		t.Fatalf("result=%+v err=%v", res, err)
	}
}
