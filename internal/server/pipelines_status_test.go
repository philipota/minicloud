package server

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/pipelines"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/sharedservices"
)

type statusRuntime struct{}

func (statusRuntime) Ensure(context.Context, cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	return cloudruntime.ObservedState{Running: true}, nil
}
func (statusRuntime) Observe(context.Context, string) (cloudruntime.ObservedState, error) {
	return cloudruntime.ObservedState{Running: true}, nil
}
func (statusRuntime) Delete(context.Context, string) error                { return nil }
func (statusRuntime) Logs(context.Context, string, int) ([]string, error) { return nil, nil }

type statusSecrets struct {
	mu     sync.Mutex
	values map[string][]byte
}

func (s *statusSecrets) Put(_ context.Context, _, scope, ref string, plaintext []byte) (domain.Secret, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.values == nil {
		s.values = map[string][]byte{}
	}
	s.values[ref] = append([]byte(nil), plaintext...)
	return domain.Secret{Ref: ref, ScopeUID: scope}, nil
}
func (s *statusSecrets) Reveal(_ context.Context, _, ref string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, ok := s.values[ref]
	if !ok {
		return nil, errors.New("not found")
	}
	return append([]byte(nil), raw...), nil
}
func (s *statusSecrets) Delete(_ context.Context, _, ref string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.values, ref)
	return nil
}

type statusGit struct{}

func (statusGit) ServiceID() string                            { return sharedservices.ServiceGit }
func (statusGit) ActionsEnabled(context.Context) (bool, error) { return true, nil }
func (statusGit) RegisterRunner(_ context.Context, name, _ string, _ bool) (sharedservices.GitRunnerRegistration, error) {
	return sharedservices.GitRunnerRegistration{ID: 42, UUID: "uuid-" + name, Token: "value-" + name, Name: name}, nil
}
func (statusGit) DeleteRunner(context.Context, int64) error { return nil }
func (statusGit) LatestReleaseAsset(context.Context, string, string) (string, []byte, error) {
	return "", nil, sharedservices.ErrCapabilityNotSupported
}
func (statusGit) PutRepoSecret(context.Context, string, string, string) error {
	return sharedservices.ErrCapabilityNotSupported
}

func TestPlatformPipelinesStatusSurfaces(t *testing.T) {
	e := newEnv(t)
	st, body, _ := e.do("GET", "/api/v1/platform/services/pipelines/status", e.readerToken, nil, nil)
	if st != 200 || body["configured"] != false || body["available"] != false || body["error"] != sharedservices.ErrCapabilityNotSupported.Error() {
		t.Fatalf("status=%d body=%v", st, body)
	}
	mgr, err := pipelines.NewPlatformManager(pipelines.PlatformConfig{
		Runtime: statusRuntime{}, Git: statusGit{}, Secrets: &statusSecrets{},
		StateDir: t.TempDir(), InstanceURL: "https://git.saas.example.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Ensure(context.Background(), pipelines.SaaSOptions{Enabled: true, MaxConcurrent: 2}); err != nil {
		t.Fatal(err)
	}
	e.srv.deps.PipelinesSaaS = mgr
	st, body, _ = e.do("GET", "/api/v1/platform/services/pipelines/status", e.readerToken, nil, nil)
	if st != 200 || body["configured"] != true || body["available"] != true || body["running"] != true {
		t.Fatalf("status=%d body=%v", st, body)
	}
	agents, _ := body["agents"].([]any)
	if len(agents) != 1 {
		t.Fatalf("agents=%v", body["agents"])
	}
	raw, _ := json.Marshal(body)
	if strings.Contains(string(raw), "value-") || strings.Contains(string(raw), "uuid-") {
		t.Fatalf("runner credentials leaked in status: %s", raw)
	}
	// Native registry status exposes effective settings without secrets.
	st, body, _ = e.do("GET", "/api/v1/platform/services/registry/status", e.readerToken, nil, nil)
	if st != 200 || body["configured"] != true || body["enabled"] != false {
		t.Fatalf("registry status=%d body=%v", st, body)
	}
}
