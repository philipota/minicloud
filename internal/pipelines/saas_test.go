package pipelines

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/images"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/sharedservices"
)

type fakeSaaSRuntime struct {
	mu    sync.Mutex
	specs []cloudruntime.ServiceSpec
}

func (f *fakeSaaSRuntime) Ensure(_ context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.specs = append(f.specs, spec)
	return cloudruntime.ObservedState{Running: true}, nil
}
func (f *fakeSaaSRuntime) Observe(_ context.Context, uid string) (cloudruntime.ObservedState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, spec := range f.specs {
		if spec.ResourceUID == uid {
			return cloudruntime.ObservedState{Running: true}, nil
		}
	}
	return cloudruntime.ObservedState{}, nil
}
func (f *fakeSaaSRuntime) Delete(_ context.Context, uid string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.specs[:0]
	for _, spec := range f.specs {
		if spec.ResourceUID != uid {
			out = append(out, spec)
		}
	}
	f.specs = out
	return nil
}
func (f *fakeSaaSRuntime) Logs(context.Context, string, int) ([]string, error) { return nil, nil }

type fakeSaaSSecretStore struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (f *fakeSaaSSecretStore) Put(_ context.Context, _, scope, ref string, plaintext []byte) (domain.Secret, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.data == nil {
		f.data = map[string][]byte{}
	}
	f.data[ref] = append([]byte(nil), plaintext...)
	return domain.Secret{Ref: ref, ScopeUID: scope}, nil
}
func (f *fakeSaaSSecretStore) Reveal(_ context.Context, _, ref string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, ok := f.data[ref]
	if !ok {
		return nil, errors.New("not found")
	}
	return append([]byte(nil), raw...), nil
}
func (f *fakeSaaSSecretStore) Delete(_ context.Context, _, ref string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.data, ref)
	return nil
}

type fakeGitSaaS struct {
	serviceID string
	enabled   bool
	nextID    int64
	registers int
	deletes   int
	names     []string
	err       error
}

func (f *fakeGitSaaS) ServiceID() string { return f.serviceID }
func (f *fakeGitSaaS) ActionsEnabled(context.Context) (bool, error) {
	return f.enabled, f.err
}
func (f *fakeGitSaaS) RegisterRunner(_ context.Context, name, _ string, _ bool) (sharedservices.GitRunnerRegistration, error) {
	if f.err != nil {
		return sharedservices.GitRunnerRegistration{}, f.err
	}
	f.registers++
	f.nextID++
	f.names = append(f.names, name)
	return sharedservices.GitRunnerRegistration{ID: f.nextID, UUID: "uuid-" + name, Token: "value-" + name, Name: name}, nil
}
func (f *fakeGitSaaS) DeleteRunner(context.Context, int64) error {
	if f.err != nil {
		return f.err
	}
	f.deletes++
	return nil
}
func (f *fakeGitSaaS) LatestReleaseAsset(context.Context, string, string) (string, []byte, error) {
	return "", nil, sharedservices.ErrCapabilityNotSupported
}
func (f *fakeGitSaaS) PutRepoSecret(context.Context, string, string, string) error {
	return sharedservices.ErrCapabilityNotSupported
}

func TestPipelinesSaaSUsesGitBridgeAndReusesRegistrations(t *testing.T) {
	ctx := context.Background()
	rt := &fakeSaaSRuntime{}
	secrets := &fakeSaaSSecretStore{}
	git := &fakeGitSaaS{serviceID: sharedservices.ServiceGit, enabled: true}
	manager, err := NewPlatformManager(PlatformConfig{
		Runtime: rt, Git: git, Secrets: secrets, StateDir: t.TempDir(), InstanceURL: "https://git.saas.example.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	opts := SaaSOptions{
		Enabled: true, Labels: []string{"linux", "podman"}, MaxConcurrent: 4, Agents: 2,
		ActionMirror: "https://git.saas.example.test/minicloud/pipelines-tasks", DefaultRef: "v1",
	}
	result, err := manager.Ensure(ctx, opts)
	if err != nil {
		t.Fatalf("ensure err=%v", err)
	}
	if !result.Deployed || !result.Running || len(result.Agents) != 2 || git.registers != 2 {
		t.Fatalf("result=%+v registers=%d", result, git.registers)
	}
	if strings.Join(result.Labels, ",") != "linux,podman,saas" {
		t.Fatalf("labels=%v", result.Labels)
	}
	for _, agent := range result.Agents {
		if agent.Capacity != 2 || agent.RunnerID <= 0 || !agent.Running {
			t.Fatalf("agent=%+v", agent)
		}
	}
	if len(rt.specs) != 2 {
		t.Fatalf("specs=%d", len(rt.specs))
	}
	for _, spec := range rt.specs {
		if spec.Image != images.ForgejoRunner13 || !spec.DisableIdentitySidecar || !spec.NoNewPrivileges {
			t.Fatalf("spec=%+v", spec)
		}
		if len(spec.Devices) != 1 || spec.Devices[0] != "/dev/fuse" {
			t.Fatalf("devices=%v", spec.Devices)
		}
		if len(spec.Files) != 1 || spec.Files[0].Mode != 0o600 || !strings.Contains(spec.Files[0].Content, "docker_host: unix:///run/podman/podman.sock") {
			t.Fatalf("files=%+v", spec.Files)
		}
		if !strings.Contains(spec.Files[0].Content, "capacity: 2") || strings.Contains(spec.Files[0].Content, "paas") {
			t.Fatalf("config=%s", spec.Files[0].Content)
		}
	}
	// Second reconcile reuses persisted registrations and secrets.
	result, err = manager.Ensure(ctx, opts)
	if err != nil {
		t.Fatalf("ensure 2 err=%v", err)
	}
	if git.registers != 2 || len(rt.specs) != 4 || len(result.Agents) != 2 {
		t.Fatalf("reconcile registered again: registers=%d specs=%d", git.registers, len(rt.specs))
	}
	status, err := manager.Status(ctx)
	if err != nil || len(status.Agents) != 2 || !status.Running {
		t.Fatalf("status=%+v err=%v", status, err)
	}
	if err := manager.Remove(ctx); err != nil {
		t.Fatalf("remove err=%v", err)
	}
	if git.deletes != 2 || len(rt.specs) != 0 {
		t.Fatalf("deletes=%d specs=%d", git.deletes, len(rt.specs))
	}
}

func TestPipelinesSaaSRejectsDevGitAndUnsupportedCapabilities(t *testing.T) {
	ctx := context.Background()
	rt := &fakeSaaSRuntime{}
	secrets := &fakeSaaSSecretStore{}
	for _, id := range []string{"dev/git", "pipelines", ""} {
		manager, err := NewPlatformManager(PlatformConfig{
			Runtime: rt, Git: &fakeGitSaaS{serviceID: id, enabled: true}, Secrets: secrets,
			StateDir: t.TempDir(), InstanceURL: "https://git.saas.example.test",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := manager.Ensure(ctx, SaaSOptions{Enabled: true}); !errors.Is(err, ErrInvalidGitSaaSTarget) {
			t.Fatalf("serviceID=%q err=%v want ErrInvalidGitSaaSTarget", id, err)
		}
	}
	manager, err := NewPlatformManager(PlatformConfig{
		Runtime: rt, Git: &fakeGitSaaS{serviceID: "git", enabled: true}, Secrets: secrets,
		StateDir: t.TempDir(), InstanceURL: "https://git.saas.example.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, opts := range []SaaSOptions{
		{Enabled: true, Labels: []string{"linux", "paas"}},
		{Enabled: true, MaxConcurrent: 2, Agents: 3},
		{Enabled: true, ActionMirror: "javascript:alert(1)"},
	} {
		if _, err := manager.Ensure(ctx, opts); err == nil {
			t.Fatalf("invalid options accepted: %+v", opts)
		}
	}
	// Capability absence from the Git SaaS bridge is surfaced explicitly.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer server.Close()
	bridge, err := sharedservices.NewGitAdapter(sharedservices.GitConfig{HTTP: sharedservices.HTTPOptions{BaseURL: server.URL, Client: server.Client()}})
	if err != nil {
		t.Fatal(err)
	}
	manager, err = NewPlatformManager(PlatformConfig{
		Runtime: rt, Git: bridge, Secrets: secrets, StateDir: t.TempDir(), InstanceURL: "https://git.saas.example.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Ensure(ctx, SaaSOptions{Enabled: true}); !errors.Is(err, sharedservices.ErrCapabilityNotSupported) {
		t.Fatalf("err=%v want ErrCapabilityNotSupported", err)
	}
}

func TestPipelinesSaaSDisabledAndActionsOff(t *testing.T) {
	ctx := context.Background()
	rt := &fakeSaaSRuntime{}
	manager, err := NewPlatformManager(PlatformConfig{
		Runtime: rt, Git: &fakeGitSaaS{serviceID: "git", enabled: false}, Secrets: &fakeSaaSSecretStore{},
		StateDir: t.TempDir(), InstanceURL: "https://git.saas.example.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := manager.Ensure(ctx, SaaSOptions{Enabled: false})
	if err != nil || !result.Skipped || result.Enabled {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if _, err := manager.Ensure(ctx, SaaSOptions{Enabled: true}); err == nil {
		t.Fatal("expected error when Actions are disabled")
	}
}
