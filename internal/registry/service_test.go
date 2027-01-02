package registry

import (
	"context"
	"strings"
	"testing"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

type fakeRuntime struct {
	specs []cloudruntime.ServiceSpec
}

func (f *fakeRuntime) Ensure(_ context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	f.specs = append(f.specs, spec)
	return cloudruntime.ObservedState{Running: true, HostPorts: map[string]int{"http": 15050}}, nil
}
func (f *fakeRuntime) Observe(context.Context, string) (cloudruntime.ObservedState, error) {
	return cloudruntime.ObservedState{Running: true}, nil
}
func (f *fakeRuntime) Delete(context.Context, string) error                { return nil }
func (f *fakeRuntime) Logs(context.Context, string, int) ([]string, error) { return nil, nil }

func TestRegistryServiceEnsureBuildsNativePodSpec(t *testing.T) {
	rt := &fakeRuntime{}
	svc, err := NewService(ServiceConfig{Runtime: rt, StateDir: t.TempDir(), PlatformURL: "https://minicloud.example", InternalDomain: "home.lab"})
	if err != nil {
		t.Fatal(err)
	}
	deploy, err := svc.Ensure(context.Background())
	if err != nil || deploy.HostPort != 15050 {
		t.Fatalf("deploy=%+v err=%v", deploy, err)
	}
	if len(rt.specs) != 1 {
		t.Fatalf("specs=%d", len(rt.specs))
	}
	spec := rt.specs[0]
	if !strings.Contains(spec.Image, "@sha256:") || spec.Image != "docker.io/library/registry:3@sha256:95c869e56b878d8b286aaac5ae39772c9ce0bb4fbfff740ab105ed4e3495f78e" {
		t.Fatalf("image=%q", spec.Image)
	}
	if !spec.DisableIdentitySidecar || len(spec.Volumes) != 1 || spec.Volumes[0].ContainerPath != "/var/lib/registry" {
		t.Fatalf("spec=%+v", spec)
	}
	var config, cert string
	for _, f := range spec.Files {
		switch f.Path {
		case "/etc/distribution/config.yml":
			config = f.Content
		case "/etc/distribution/token-signer.crt":
			cert = f.Content
		}
	}
	for _, want := range []string{
		"rootdirectory: /var/lib/registry", "addr: :5000", "delete:\n    enabled: true",
		"realm: https://minicloud.example/api/v1/registry/token", "service: registry.home.lab",
		"rootcertbundle: /etc/distribution/token-signer.crt",
	} {
		if !strings.Contains(config, want) {
			t.Fatalf("config missing %q:\n%s", want, config)
		}
	}
	if !strings.Contains(cert, "BEGIN CERTIFICATE") {
		t.Fatalf("cert content missing: %q", cert)
	}
	if deploy.BaseURL != "https://127.0.0.1:15050" {
		t.Fatalf("baseUrl=%q", deploy.BaseURL)
	}
	if _, err := LoadDeployment(svc.cfg.StateDir); err != nil {
		t.Fatalf("persisted deployment: %v", err)
	}
	if err := cloudruntime.ValidateServiceSpec(spec); err != nil {
		t.Fatalf("invalid service spec: %v", err)
	}
}

func TestRegistryEndpointFromPlatformURLAndDeployment(t *testing.T) {
	for in, want := range map[string]string{
		"https://minicloud.ar-philipot.fr": "registry.minicloud.ar-philipot.fr",
		"https://cloud.example.test/base":  "registry.cloud.example.test",
		"http://127.0.0.1:8443":            "",
		"http://localhost:8443":            "",
		"":                                 "",
	} {
		if got := EndpointFromPlatformURL(in); got != want {
			t.Fatalf("EndpointFromPlatformURL(%q)=%q want %q", in, got, want)
		}
	}
	rt := &fakeRuntime{}
	svc, err := NewService(ServiceConfig{Runtime: rt, StateDir: t.TempDir(), PlatformURL: "https://minicloud.example", InternalDomain: "home.lab"})
	if err != nil {
		t.Fatal(err)
	}
	dep, err := svc.Ensure(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if dep.Endpoint != "registry.minicloud.example" || dep.EndpointHost() != "registry.minicloud.example" {
		t.Fatalf("deployment endpoint=%q", dep.Endpoint)
	}
	loaded, err := LoadDeployment(svc.cfg.StateDir)
	if err != nil || loaded.EndpointHost() != "registry.minicloud.example" {
		t.Fatalf("loaded=%+v err=%v", loaded, err)
	}
}
