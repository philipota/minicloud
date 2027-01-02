package jobs

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/pipelines"
	"github.com/philipota/minicloud/internal/settings"
)

type fakePipelinesManager struct {
	opts pipelines.SaaSOptions
	out  pipelines.SaaSResult
	err  error
}

func (f *fakePipelinesManager) Ensure(_ context.Context, opts pipelines.SaaSOptions) (pipelines.SaaSResult, error) {
	f.opts = opts
	return f.out, f.err
}

type fakePipelinesSettings struct {
	raw []byte
	err error
}

func (f fakePipelinesSettings) Get(_ context.Context, section settings.Section) (domain.Setting, error) {
	if section != settings.SectionPipelines {
		return domain.Setting{}, errors.New("unexpected section")
	}
	return domain.Setting{Section: string(section), Value: f.raw}, f.err
}

func TestPipelinesSaaSHandlerReadsSettingsAndReconciles(t *testing.T) {
	ctx := context.Background()
	mgr := &fakePipelinesManager{out: pipelines.SaaSResult{
		Enabled: true,
		Agents: []pipelines.SaaSAgentStatus{
			{Index: 1, Name: "a1", Running: true},
			{Index: 2, Name: "a2", Running: false},
		},
	}}
	raw := []byte(`{"enabled":true,"labels":["linux","podman","saas"],"maxConcurrent":4,"agents":2,"actionMirror":"https://git.example.test/minicloud/pipelines-tasks","defaultRef":"v1"}`)
	h := NewPipelinesSaaSHandler(mgr, fakePipelinesSettings{raw: raw})
	scopes, err := h.Scopes(ctx)
	if err != nil || len(scopes) != 1 || scopes[0].Key != "platform" {
		t.Fatalf("scopes=%+v err=%v", scopes, err)
	}
	result, err := h.Run(ctx, scopes[0], "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Processed != 2 || result.Succeeded != 1 || result.Failed != 1 {
		t.Fatalf("result=%+v", result)
	}
	if !mgr.opts.Enabled || mgr.opts.MaxConcurrent != 4 || mgr.opts.Agents != 2 || strings.Join(mgr.opts.Labels, ",") != "linux,podman,saas" {
		t.Fatalf("opts=%+v", mgr.opts)
	}
}

func TestPipelinesSaaSHandlerNilManagerSkips(t *testing.T) {
	h := NewPipelinesSaaSHandler(nil, fakePipelinesSettings{})
	result, err := h.Run(context.Background(), Scope{Key: "platform"}, "")
	if err != nil || result.Skipped != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
