package pipelines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/images"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/sharedservices"
)

const (
	saasStateFileName = "platform-pipelines-saas.json"
	saasSecretPrefix  = "secret://platform/pipelines"
	saasSecretScope   = "platform/pipelines"
)

// ErrInvalidGitSaaSTarget is returned when shared agents are pointed at
// anything other than the Git SaaS bridge. PaaS agents (dev/git) must use the
// pipelines/agent resource and must never be registered on the SaaS backend.
var ErrInvalidGitSaaSTarget = errors.New("pipelines: les agents SaaS doivent cibler le service git SaaS, jamais dev/git")

// GitSaaSTarget is the optional capability contract implemented by the Git
// SaaS HTTP bridge. The ServiceID must be the shared "git" service.
type GitSaaSTarget interface {
	ServiceID() string
	sharedservices.GitCapabilities
}

// PlatformSecretStore is the subset of the control-plane secret service used
// for the shared runners' UUID and cred. Secret values are never returned in
// status or result structures.
type PlatformSecretStore interface {
	Put(ctx context.Context, tenantUID, scopeUID, ref string, plaintext []byte) (domain.Secret, error)
	Reveal(ctx context.Context, tenantUID, ref string) ([]byte, error)
	Delete(ctx context.Context, tenantUID, ref string) error
}

// PlatformConfig wires the MiniCloud Pipelines SaaS platform manager to the
// runtime, secret store and the Git SaaS bridge capabilities.
type PlatformConfig struct {
	Runtime     cloudruntime.Runtime
	Git         GitSaaSTarget
	Secrets     PlatformSecretStore
	StateDir    string
	InstanceURL string
}

// SaaSOptions is the effective settings.pipelines configuration applied on
// each reconciliation.
type SaaSOptions struct {
	Enabled       bool
	Labels        []string
	MaxConcurrent int
	Agents        int
	ActionMirror  string
	DefaultRef    string
}

// SaaSAgentStatus describes one shared runner managed by MiniCloud Pipelines.
type SaaSAgentStatus struct {
	Index       int      `json:"index"`
	Name        string   `json:"name"`
	RunnerID    int64    `json:"runnerId"`
	ResourceUID string   `json:"resourceUid"`
	Labels      []string `json:"labels"`
	Capacity    int      `json:"capacity"`
	Running     bool     `json:"running"`
}

// SaaSResult is returned by Ensure and never contains runner tokens or UUIDs.
type SaaSResult struct {
	Enabled       bool              `json:"enabled"`
	Skipped       bool              `json:"skipped"`
	Deployed      bool              `json:"deployed"`
	Running       bool              `json:"running"`
	Labels        []string          `json:"labels,omitempty"`
	MaxConcurrent int               `json:"maxConcurrent"`
	ActionMirror  string            `json:"actionMirror,omitempty"`
	DefaultRef    string            `json:"defaultRef,omitempty"`
	Agents        []SaaSAgentStatus `json:"agents"`
}

type saasAgentState struct {
	Index       int      `json:"index"`
	Name        string   `json:"name"`
	RunnerID    int64    `json:"runnerId"`
	ResourceUID string   `json:"resourceUid"`
	Labels      []string `json:"labels,omitempty"`
	Capacity    int      `json:"capacity,omitempty"`
	Fingerprint string   `json:"fingerprint,omitempty"`
}

type saasState struct {
	Agents []saasAgentState `json:"agents,omitempty"`
}

type PlatformManager struct {
	cfg PlatformConfig
	mu  sync.Mutex

	// Capabilities check is injectable for tests; it defaults to the value
	// published by the Git SaaS bridge adapter.
	actionsEnabled func(context.Context) (bool, error)
}

func NewPlatformManager(cfg PlatformConfig) (*PlatformManager, error) {
	if cfg.Runtime == nil {
		return nil, errors.New("pipelines: runtime requis")
	}
	if cfg.Secrets == nil {
		return nil, errors.New("pipelines: secret store requis")
	}
	if strings.TrimSpace(cfg.StateDir) == "" {
		return nil, errors.New("pipelines: state dir requis")
	}
	instance := strings.TrimSpace(cfg.InstanceURL)
	if instance == "" {
		return nil, errors.New("pipelines: URL d'instance Git SaaS requise")
	}
	parsed, err := url.Parse(instance)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("pipelines: URL d'instance Git SaaS invalide")
	}
	cfg.InstanceURL = strings.TrimRight(instance, "/")
	cfg.StateDir = strings.TrimSpace(cfg.StateDir)
	return &PlatformManager{cfg: cfg}, nil
}

func (m *PlatformManager) statePath() string {
	return filepath.Join(m.cfg.StateDir, saasStateFileName)
}

func (m *PlatformManager) loadState() (saasState, error) {
	raw, err := os.ReadFile(m.statePath())
	if errors.Is(err, os.ErrNotExist) {
		return saasState{}, nil
	}
	if err != nil {
		return saasState{}, err
	}
	var st saasState
	if err := json.Unmarshal(raw, &st); err != nil {
		return saasState{}, fmt.Errorf("pipelines: état SaaS invalide: %w", err)
	}
	return st, nil
}

func (m *PlatformManager) saveState(st saasState) error {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(m.cfg.StateDir, 0o700); err != nil {
		return err
	}
	tmp := m.statePath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.statePath())
}

func saasAgentName(index int) string {
	return fmt.Sprintf("minicloud-pipelines-saas-%d", index)
}

func saasSecretRef(index int, field string) string {
	return fmt.Sprintf("%s/agent-%d/%s", saasSecretPrefix, index, field)
}

func normalizeSaaSOptions(opts SaaSOptions) (SaaSOptions, error) {
	labels := make([]string, 0, len(opts.Labels)+1)
	seen := map[string]bool{}
	for _, raw := range opts.Labels {
		label := strings.TrimSpace(raw)
		if label == "" || !validLabel(label) {
			return SaaSOptions{}, fmt.Errorf("pipelines: label invalide: %q", raw)
		}
		if strings.EqualFold(label, "paas") {
			return SaaSOptions{}, errors.New("pipelines: le label paas est réservé aux agents PaaS dev/git")
		}
		if !seen[label] {
			seen[label] = true
			labels = append(labels, label)
		}
	}
	if len(labels) == 0 {
		labels = []string{"linux", "podman", "saas"}
	}

	if !seen["saas"] {
		labels = append(labels, "saas")
	}
	if opts.MaxConcurrent <= 0 {
		opts.MaxConcurrent = 1
	}
	if opts.MaxConcurrent > 256 {
		return SaaSOptions{}, fmt.Errorf("pipelines: maxConcurrent trop élevé: %d", opts.MaxConcurrent)
	}
	if opts.Agents <= 0 {
		opts.Agents = 1
	}
	if opts.Agents > 16 {
		return SaaSOptions{}, fmt.Errorf("pipelines: nombre d'agents trop élevé: %d", opts.Agents)
	}
	if opts.Agents > opts.MaxConcurrent {
		return SaaSOptions{}, errors.New("pipelines: le nombre d'agents dépasse maxConcurrent")
	}
	opts.Labels = labels
	if mirror := strings.TrimSpace(opts.ActionMirror); mirror != "" {
		parsed, err := url.Parse(mirror)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return SaaSOptions{}, errors.New("pipelines: miroir d'actions invalide")
		}
		opts.ActionMirror = strings.TrimRight(mirror, "/")
	}
	opts.DefaultRef = strings.TrimSpace(opts.DefaultRef)
	if opts.DefaultRef == "" {
		opts.DefaultRef = "v1"
	}
	return opts, nil
}

// agentCapacity distributes maxConcurrent across the shared agents so the
// sum of runner capacities never exceeds the global bound.
func agentCapacity(total, agents, index int) int {
	if agents <= 0 {
		agents = 1
	}
	base := total / agents
	remainder := total % agents
	if index >= 1 && index <= remainder {
		return base + 1
	}
	return base
}

func (m *PlatformManager) validateTarget() error {
	if m.cfg.Git == nil || strings.TrimSpace(m.cfg.Git.ServiceID()) != sharedservices.ServiceGit {
		return ErrInvalidGitSaaSTarget
	}
	return nil
}

func (m *PlatformManager) agentConfig(agentName, uuid, cred string, labels []string, capacity int) (string, error) {
	cfg := AgentConfig{
		InstanceURL:   m.cfg.InstanceURL,
		UUID:          uuid,
		Token:         cred,
		Name:          agentName,
		Labels:        labels,
		Capacity:      capacity,
		DockerHost:    "unix:///run/podman/podman.sock",
		WorkDirParent: "/data",
	}
	return cfg.RenderYAML()
}

func (m *PlatformManager) agentSpec(agent saasAgentState, configRaw string, capacity int) cloudruntime.ServiceSpec {
	return cloudruntime.ServiceSpec{
		ResourceUID:  agent.ResourceUID,
		Name:         agent.Name,
		Tenant:       "platform",
		ServiceType:  "platform",
		Service:      "pipelines",
		Instance:     agent.Name,
		Image:        images.PipelinesAgent,
		User:         "0:0",
		HostLoopback: true,
		Args:         []string{"daemon", "--config", "/etc/runner/config.yaml"},
		Files:        []cloudruntime.FileMount{{Path: "/etc/runner/config.yaml", Content: configRaw, Mode: 0o600}},
		Volumes:      []cloudruntime.Volume{{Name: "data", ContainerPath: "/data"}},
		// Rootless nested Podman requires the minimal /dev/fuse allowlist,
		// never privileged mode, and never a host Podman socket/state dir.
		Devices:                []string{"/dev/fuse"},
		Capabilities:           []string{"SETUID", "SETGID", "SYS_ADMIN", "CHOWN", "DAC_OVERRIDE", "NET_RAW", "NET_ADMIN", "SETPCAP"},
		SecurityOpts:           []string{"label=disable"},
		DisableIdentitySidecar: true,
		NoNewPrivileges:        true,
		Env: map[string]string{
			"HOME": "/data", "XDG_RUNTIME_DIR": "/data/run",
			"XDG_DATA_HOME": "/data/.local/share", "XDG_CONFIG_HOME": "/data/.config", "TMPDIR": "/data/tmp",
		},
		CPUMillicores: 500,
		MemoryMB:      512,
	}
}

// Ensure reconciles the shared pipelines agents with the Git SaaS backend.
// It is idempotent: runner registrations and runner UUID/cred values are
// persisted in platform secrets/state and reused across reconciles.
func (m *PlatformManager) Ensure(ctx context.Context, opts SaaSOptions) (SaaSResult, error) {
	if m == nil {
		return SaaSResult{}, errors.New("pipelines: manager requis")
	}
	if err := ctx.Err(); err != nil {
		return SaaSResult{}, err
	}
	normalized, err := normalizeSaaSOptions(opts)
	if err != nil {
		return SaaSResult{}, err
	}
	if !normalized.Enabled {
		if rerr := m.Remove(ctx); rerr != nil {
			return SaaSResult{}, rerr
		}
		return SaaSResult{Enabled: false, Skipped: true, Agents: []SaaSAgentStatus{}}, nil
	}
	if err := m.validateTarget(); err != nil {
		return SaaSResult{}, err
	}
	actionsEnabled := m.actionsEnabled
	if actionsEnabled == nil {
		actionsEnabled = m.cfg.Git.ActionsEnabled
	}
	enabled, err := actionsEnabled(ctx)
	if err != nil {
		return SaaSResult{}, fmt.Errorf("pipelines: capacité Actions Git SaaS: %w", err)
	}
	if !enabled {
		return SaaSResult{}, errors.New("pipelines: Actions désactivées sur le service git SaaS")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	state, err := m.loadState()
	if err != nil {
		return SaaSResult{}, err
	}
	existing := map[int]saasAgentState{}
	for _, agent := range state.Agents {
		existing[agent.Index] = agent
	}
	result := SaaSResult{
		Enabled:       true,
		Labels:        append([]string(nil), normalized.Labels...),
		MaxConcurrent: normalized.MaxConcurrent,
		ActionMirror:  normalized.ActionMirror,
		DefaultRef:    normalized.DefaultRef,
		Agents:        make([]SaaSAgentStatus, 0, normalized.Agents),
	}
	updated := map[int]saasAgentState{}
	for index, agent := range existing {
		updated[index] = agent
	}
	snapshotState := func() saasState {
		indices := make([]int, 0, len(updated))
		for index := range updated {
			indices = append(indices, index)
		}
		sort.Ints(indices)
		out := saasState{Agents: make([]saasAgentState, 0, len(indices))}
		for _, index := range indices {
			out.Agents = append(out.Agents, updated[index])
		}
		return out
	}
	allRunning := true
	for i := 0; i < normalized.Agents; i++ {
		name := saasAgentName(i + 1)
		agent, ok := existing[i+1]
		if !ok || strings.TrimSpace(agent.ResourceUID) == "" {
			uid, err := domain.NewUID()
			if err != nil {
				return SaaSResult{}, errors.New("pipelines: génération identifiant agent impossible")
			}
			agent = saasAgentState{Index: i + 1, ResourceUID: uid}
		}
		agent.Name = name
		agent.Labels = append([]string(nil), normalized.Labels...)
		capacity := agentCapacity(normalized.MaxConcurrent, normalized.Agents, i+1)
		agent.Capacity = capacity

		uuidRef := saasSecretRef(i+1, "uuid")
		credRef := saasSecretRef(i+1, "cred")
		uuid := ""
		cred := ""
		if agent.RunnerID > 0 {
			if plain, rerr := m.cfg.Secrets.Reveal(ctx, "", uuidRef); rerr == nil {
				uuid = string(plain)
			}
			if plain, rerr := m.cfg.Secrets.Reveal(ctx, "", credRef); rerr == nil {
				cred = string(plain)
			}
		}
		if agent.RunnerID <= 0 || uuid == "" || cred == "" {
			if agent.RunnerID > 0 {
				// Orphaned registration metadata: try to remove it before
				// registering a fresh runner. Failures are non-fatal.
				_ = m.cfg.Git.DeleteRunner(ctx, agent.RunnerID)
				agent.RunnerID = 0
			}
			reg, rerr := m.cfg.Git.RegisterRunner(ctx, name, "MiniCloud Pipelines SaaS", false)
			if rerr != nil {
				return SaaSResult{}, fmt.Errorf("pipelines: enregistrement runner SaaS %s: %w", name, rerr)
			}
			agent.RunnerID = reg.ID
			uuid = reg.UUID
			cred = reg.Token
			updated[i+1] = agent
			if serr := m.saveState(snapshotState()); serr != nil {
				_ = m.cfg.Git.DeleteRunner(ctx, agent.RunnerID)
				return SaaSResult{}, serr
			}
			if _, perr := m.cfg.Secrets.Put(ctx, "", saasSecretScope, uuidRef, []byte(uuid)); perr != nil {
				if plain, rerr := m.cfg.Secrets.Reveal(ctx, "", uuidRef); rerr != nil || string(plain) != uuid {
					_ = m.cfg.Git.DeleteRunner(ctx, agent.RunnerID)
					return SaaSResult{}, fmt.Errorf("pipelines: stockage UUID runner: %w", perr)
				}
			}
			if _, perr := m.cfg.Secrets.Put(ctx, "", saasSecretScope, credRef, []byte(cred)); perr != nil {
				if plain, rerr := m.cfg.Secrets.Reveal(ctx, "", credRef); rerr != nil || string(plain) != cred {
					_ = m.cfg.Git.DeleteRunner(ctx, agent.RunnerID)
					return SaaSResult{}, fmt.Errorf("pipelines: stockage jeton runner: %w", perr)
				}
			}
		}
		updated[i+1] = agent

		configRaw, err := m.agentConfig(name, uuid, cred, normalized.Labels, capacity)
		if err != nil {
			return SaaSResult{}, err
		}
		spec := m.agentSpec(agent, configRaw, capacity)
		obs, err := m.cfg.Runtime.Ensure(ctx, spec)
		if err != nil {
			_ = m.saveState(snapshotState())
			return SaaSResult{}, fmt.Errorf("pipelines: déploiement agent SaaS %s: %w", name, err)
		}
		if !obs.Running {
			allRunning = false
		}
		result.Agents = append(result.Agents, SaaSAgentStatus{
			Index:       agent.Index,
			Name:        agent.Name,
			RunnerID:    agent.RunnerID,
			ResourceUID: agent.ResourceUID,
			Labels:      append([]string(nil), agent.Labels...),
			Capacity:    agent.Capacity,
			Running:     obs.Running,
		})
	}
	// Reconcile removed agents when the desired count shrinks.
	for index, agent := range existing {
		if index <= normalized.Agents {
			continue
		}
		delete(updated, index)
		if agent.RunnerID > 0 {
			if derr := m.cfg.Git.DeleteRunner(ctx, agent.RunnerID); derr != nil && !errors.Is(derr, sharedservices.ErrCapabilityNotSupported) {
				return SaaSResult{}, fmt.Errorf("pipelines: suppression runner SaaS %s: %w", agent.Name, derr)
			}
		}
		if strings.TrimSpace(agent.ResourceUID) != "" {
			if derr := m.cfg.Runtime.Delete(ctx, agent.ResourceUID); derr != nil {
				return SaaSResult{}, derr
			}
		}
		for _, field := range []string{"uuid", "cred"} {
			_ = m.cfg.Secrets.Delete(ctx, "", saasSecretRef(index, field))
		}
	}
	if err := m.saveState(snapshotState()); err != nil {
		return SaaSResult{}, err
	}
	result.Deployed = true
	result.Running = allRunning
	return result, nil
}

// Status reports the last reconciled shared agents and their runtime state.
// It never reveals runner credentials.
func (m *PlatformManager) Status(ctx context.Context) (SaaSResult, error) {
	if m == nil {
		return SaaSResult{}, errors.New("pipelines: manager requis")
	}
	state, err := m.loadState()
	if err != nil {
		return SaaSResult{}, err
	}
	result := SaaSResult{Agents: make([]SaaSAgentStatus, 0, len(state.Agents))}
	allRunning := len(state.Agents) > 0
	for _, agent := range state.Agents {
		obs, oerr := m.cfg.Runtime.Observe(ctx, agent.ResourceUID)
		running := oerr == nil && obs.Running
		if !running {
			allRunning = false
		}
		result.Agents = append(result.Agents, SaaSAgentStatus{
			Index:       agent.Index,
			Name:        agent.Name,
			RunnerID:    agent.RunnerID,
			ResourceUID: agent.ResourceUID,
			Labels:      append([]string(nil), agent.Labels...),
			Capacity:    agent.Capacity,
			Running:     running,
		})
	}
	result.Running = allRunning
	return result, nil
}

// Remove deprovisions every shared agent pod and runner registration. It is
// idempotent and safe to call when nothing has been deployed.
func (m *PlatformManager) Remove(ctx context.Context) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	state, err := m.loadState()
	if err != nil {
		return err
	}
	if m.cfg.Git != nil && m.cfg.Git.ServiceID() == sharedservices.ServiceGit {
		for _, agent := range state.Agents {
			if agent.RunnerID > 0 {
				if derr := m.cfg.Git.DeleteRunner(ctx, agent.RunnerID); derr != nil && !errors.Is(derr, sharedservices.ErrCapabilityNotSupported) {
					return fmt.Errorf("pipelines: suppression runner SaaS %s: %w", agent.Name, derr)
				}
			}
		}
	}
	for _, agent := range state.Agents {
		if strings.TrimSpace(agent.ResourceUID) != "" {
			if derr := m.cfg.Runtime.Delete(ctx, agent.ResourceUID); derr != nil {
				return derr
			}
		}
		for _, field := range []string{"uuid", "cred"} {
			_ = m.cfg.Secrets.Delete(ctx, "", saasSecretRef(agent.Index, field))
		}
	}
	_ = os.Remove(m.statePath())
	return nil
}
