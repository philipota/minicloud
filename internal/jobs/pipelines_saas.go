package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/pipelines"
	"github.com/philipota/minicloud/internal/settings"
)

const (
	pipelinesSaaSJobName  = "pipelines-saas-agents"
	pipelinesSaaSInterval = 30 * time.Second
)

// PipelinesSaaSManager is the subset of the MiniCloud Pipelines SaaS platform
// manager driven by the scheduler.
type PipelinesSaaSManager interface {
	Ensure(ctx context.Context, opts pipelines.SaaSOptions) (pipelines.SaaSResult, error)
}

// PipelinesSaaSSettings reads the effective settings.pipelines section.
type PipelinesSaaSSettings interface {
	Get(ctx context.Context, section settings.Section) (domain.Setting, error)
}

// PipelinesSaaSHandler reconciles the shared runners registered on the Git
// SaaS bridge from the settings.pipelines section. It never talks to dev/git.
type PipelinesSaaSHandler struct {
	Manager  PipelinesSaaSManager
	Settings PipelinesSaaSSettings
}

var _ Handler = (*PipelinesSaaSHandler)(nil)

func NewPipelinesSaaSHandler(manager PipelinesSaaSManager, settingsSvc PipelinesSaaSSettings) *PipelinesSaaSHandler {
	return &PipelinesSaaSHandler{Manager: manager, Settings: settingsSvc}
}

func (h *PipelinesSaaSHandler) Name() string                   { return pipelinesSaaSJobName }
func (h *PipelinesSaaSHandler) DefaultInterval() time.Duration { return pipelinesSaaSInterval }
func (h *PipelinesSaaSHandler) DefaultBatchSize() int          { return 1 }
func (h *PipelinesSaaSHandler) Scopes(context.Context) ([]Scope, error) {
	return []Scope{{Key: "platform"}}, nil
}

func pipelinesSaaSOptions(raw json.RawMessage) (pipelines.SaaSOptions, error) {
	var spec struct {
		Enabled       bool     `json:"enabled"`
		Labels        []string `json:"labels"`
		MaxConcurrent int      `json:"maxConcurrent"`
		Agents        int      `json:"agents"`
		ActionMirror  string   `json:"actionMirror"`
		DefaultRef    string   `json:"defaultRef"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &spec); err != nil {
			return pipelines.SaaSOptions{}, err
		}
	}
	return pipelines.SaaSOptions{
		Enabled:       spec.Enabled,
		Labels:        spec.Labels,
		MaxConcurrent: spec.MaxConcurrent,
		Agents:        spec.Agents,
		ActionMirror:  strings.TrimSpace(spec.ActionMirror),
		DefaultRef:    strings.TrimSpace(spec.DefaultRef),
	}, nil
}

func (h *PipelinesSaaSHandler) Run(ctx context.Context, _ Scope, _ string) (Result, error) {
	result := Result{}
	if h == nil || h.Settings == nil {
		return result, errors.New("pipelines saas: settings requis")
	}
	if h.Manager == nil {
		result.Skipped = 1
		return result, nil
	}
	setting, err := h.Settings.Get(ctx, settings.SectionPipelines)
	if err != nil {
		result.Failed = 1
		return result, err
	}
	opts, err := pipelinesSaaSOptions(setting.Value)
	if err != nil {
		result.Failed = 1
		return result, err
	}
	out, err := h.Manager.Ensure(ctx, opts)
	if err != nil {
		result.Failed = 1
		return result, err
	}
	if out.Skipped || !out.Enabled {
		result.Skipped = 1
		return result, nil
	}
	result.Processed = len(out.Agents)
	for _, agent := range out.Agents {
		if agent.Running {
			result.Succeeded++
		} else {
			result.Failed++
		}
	}
	return result, nil
}
