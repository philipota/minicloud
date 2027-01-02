package bootstrap

import (
	"context"
	"strings"
	"testing"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

type registryTestRuntime struct {
	specs []cloudruntime.ServiceSpec
}

func (r *registryTestRuntime) Ensure(_ context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	r.specs = append(r.specs, spec)
	return cloudruntime.ObservedState{Running: true, HostPorts: map[string]int{"http": 15050}}, nil
}
func (r *registryTestRuntime) Observe(context.Context, string) (cloudruntime.ObservedState, error) {
	return cloudruntime.ObservedState{Running: true}, nil
}
func (r *registryTestRuntime) Delete(context.Context, string) error                { return nil }
func (r *registryTestRuntime) Logs(context.Context, string, int) ([]string, error) { return nil, nil }

func TestEnsureEmbeddedRegistryFlag(t *testing.T) {
	rt := &registryTestRuntime{}
	t.Setenv("MINICLOUD_REGISTRY_EMBEDDED", "")
	if svc, err := ensureEmbeddedRegistry(context.Background(), t.TempDir(), rt, "https://minicloud.example", "home.lab"); err != nil || svc != nil {
		t.Fatalf("disabled registry svc=%v err=%v", svc, err)
	}
	if len(rt.specs) != 0 {
		t.Fatalf("disabled registry deployed specs=%d", len(rt.specs))
	}
	t.Setenv("MINICLOUD_REGISTRY_EMBEDDED", "1")
	svc, err := ensureEmbeddedRegistry(context.Background(), t.TempDir(), rt, "https://minicloud.example", "home.lab")
	if err != nil || svc == nil {
		t.Fatalf("enabled registry svc=%v err=%v", svc, err)
	}
	if len(rt.specs) != 1 || !strings.Contains(rt.specs[0].Image, "registry:3@sha256:") {
		t.Fatalf("specs=%+v", rt.specs)
	}
}
