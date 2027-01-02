package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/images"
	"github.com/philipota/minicloud/internal/pipelines"
	"github.com/philipota/minicloud/internal/resources"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

type pipelinesAgentSpec struct {
	Git         string   `json:"git"`
	Labels      []string `json:"labels,omitempty"`
	Capacity    int      `json:"capacity,omitempty"`
	Description string   `json:"description,omitempty"`
	Image       string   `json:"image,omitempty"`
}

func (s pipelinesAgentSpec) validate() error {
	if strings.TrimSpace(s.Git) == "" || strings.ContainsAny(s.Git, " \t\r\n\x00/\\") {
		return fmt.Errorf("git requis et invalide: %q", s.Git)
	}
	if s.Capacity < 0 || s.Capacity > 64 {
		return fmt.Errorf("capacity invalide: %d", s.Capacity)
	}
	for _, label := range s.Labels {
		if strings.TrimSpace(label) == "" || strings.ContainsAny(label, "\r\n\x00\"'") {
			return fmt.Errorf("label invalide: %q", label)
		}
	}
	return nil
}

func (s pipelinesAgentSpec) normalized() pipelinesAgentSpec {
	if len(s.Labels) == 0 {
		s.Labels = []string{"linux", "podman", "paas"}
	}
	if s.Capacity == 0 {
		s.Capacity = 1
	}
	if strings.TrimSpace(s.Image) == "" {
		s.Image = images.PipelinesAgent
	}
	return s
}

type pipelinesAgentProvider struct {
	rt       cloudruntime.Runtime
	sec      *secrets.Service
	st       *store.Store
	stateDir string
}

var _ resources.Provider = (*pipelinesAgentProvider)(nil)
var _ resources.Observer = (*pipelinesAgentProvider)(nil)
var _ resources.Deprovisioner = (*pipelinesAgentProvider)(nil)
var _ resources.ParamActioner = (*pipelinesAgentProvider)(nil)

func parsePipelinesAgent(r domain.Resource) (pipelinesAgentSpec, error) {
	var spec pipelinesAgentSpec
	if len(r.Spec) > 0 {
		if err := json.Unmarshal(r.Spec, &spec); err != nil {
			return spec, fmt.Errorf("spec pipelines/agent invalide: %w", err)
		}
	}
	if err := spec.validate(); err != nil {
		return spec, err
	}
	spec = spec.normalized()
	if err := cloudruntime.ValidateImageRef(spec.Image); err != nil {
		return spec, fmt.Errorf("image agent: %w", err)
	}
	return spec, nil
}

func (p *pipelinesAgentProvider) PlanUpdate(current, desired domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true, Restart: true, Reason: "pipelines agent spec update"}, nil
}

func (p *pipelinesAgentProvider) adminClient(ctx context.Context, r domain.Resource, forge string) (*pipelines.ForgejoAdminClient, *domain.Resource, error) {
	git, user, pass, err := resolveGitAdminAuth(ctx, p.st, p.sec, r, forge)
	if err != nil {
		return nil, nil, err
	}
	if git.Provider != "dev" || git.Type != "git" {
		return nil, nil, fmt.Errorf("git doit référencer une ressource dev/git: %s/%s", git.Provider, git.Type)
	}
	baseURL := gitResourceBaseURL(p.stateDir, git.Outputs)
	if baseURL == "" {
		return nil, nil, errors.New("pipelines agent: URL API Forgejo introuvable")
	}
	return &pipelines.ForgejoAdminClient{BaseURL: baseURL, Username: user, Password: pass, HTTPClient: providerForgejoHTTPClient(p.stateDir, git.Outputs, 30*time.Second)}, git, nil
}

func (p *pipelinesAgentProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	spec, err := parsePipelinesAgent(r)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	client, git, err := p.adminClient(ctx, r, spec.Git)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	refs := map[string]string{}
	for k, v := range r.SecretRefs {
		refs[k] = v
	}
	runnerID := int64(0)
	if raw, ok := r.Outputs["runnerId"].(float64); ok {
		runnerID = int64(raw)
	} else if raw, ok := r.Outputs["runnerId"].(int64); ok {
		runnerID = raw
	} else if raw, ok := r.Outputs["runnerId"].(int); ok {
		runnerID = int64(raw)
	}
	var runnerUUID, runnerToken string
	if runnerID > 0 && refs["runnerUUID"] != "" && refs["runnerToken"] != "" {
		if plain, err := p.sec.Reveal(ctx, r.TenantUID, refs["runnerUUID"]); err == nil {
			runnerUUID = string(plain)
		}
		if plain, err := p.sec.Reveal(ctx, r.TenantUID, refs["runnerToken"]); err == nil {
			runnerToken = string(plain)
		}
	}
	if runnerID <= 0 || runnerUUID == "" || runnerToken == "" {
		reg, err := client.RegisterRunner(ctx, r.Name, spec.Description, false)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		runnerID = reg.ID
		runnerUUID = reg.UUID
		runnerToken = reg.Token
		if ref, err := storeGeneratedSecret(ctx, p.sec, r, refs, "runnerUUID", []byte(runnerUUID)); err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		} else {
			refs["runnerUUID"] = ref
		}
		if ref, err := storeGeneratedSecret(ctx, p.sec, r, refs, "runnerToken", []byte(runnerToken)); err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		} else {
			refs["runnerToken"] = ref
		}
	}
	instanceURL, insecure := agentForgejoURL(p.stateDir, git, git.Outputs)
	hostLoopback := false
	if lp, ok := p.rt.(cloudruntime.HostLoopbackProvider); ok && strings.TrimSpace(lp.HostLoopbackHost()) != "" {
		hostLoopback = true
	}
	cfg := pipelines.AgentConfig{
		InstanceURL: instanceURL, UUID: runnerUUID, Token: runnerToken,
		Name: r.Name, Labels: spec.Labels, Capacity: spec.Capacity,
		DockerHost: "unix:///run/podman/podman.sock", WorkDirParent: "/data",
		Insecure: insecure,
		Envs: map[string]string{
			"CONTAINER_HOST": "unix:///var/run/docker.sock",
			"PATH":           "/opt/minicloud/podman-client/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		},
		ContainerOptions: "--volume /opt/minicloud/podman-client:/opt/minicloud/podman-client:ro",
		ValidVolumes:     []string{"/opt/minicloud/podman-client"},
	}
	configRaw, err := cfg.RenderYAML()
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	plan := catalog.Plan{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 5}
	if strings.EqualFold(strings.TrimSpace(r.Plan), "medium") {
		plan = catalog.Plan{Name: "medium", CPUMillicores: 500, MemoryMB: 512, StorageGB: 20}
	} else if r.Plan != "" && !strings.EqualFold(strings.TrimSpace(r.Plan), "small") {
		return domain.ResourceStatus{}, nil, nil, fmt.Errorf("plan inconnu: %s", r.Plan)
	}
	svcSpec := cloudruntime.ServiceSpec{
		ResourceUID: r.UID, Name: r.Name,
		Tenant: r.Tenant, TenantUID: r.TenantUID, ProjectUID: r.ProjectUID,
		ServiceType: "paas", Service: r.Type, Instance: r.Name,
		Image: spec.Image, Args: []string{"daemon", "--config", "/etc/runner/config.yaml"},
		Files:                  []cloudruntime.FileMount{{Path: "/etc/runner/config.yaml", Content: configRaw, Mode: 0o600}},
		Volumes:                []cloudruntime.Volume{{Name: "data", ContainerPath: "/data"}},
		User:                   "0:0",
		HostLoopback:           hostLoopback,
		Devices:                []string{"/dev/fuse"},
		Capabilities:           []string{"SETUID", "SETGID", "SYS_ADMIN", "CHOWN", "FOWNER", "FSETID", "DAC_OVERRIDE", "MKNOD", "SYS_CHROOT", "SETFCAP", "NET_BIND_SERVICE", "NET_RAW", "NET_ADMIN", "SETPCAP", "KILL", "AUDIT_WRITE"},
		SecurityOpts:           []string{"label=disable"},
		DisableIdentitySidecar: true,
		NoNewPrivileges:        true,
		Env: map[string]string{
			"HOME": "/data", "XDG_RUNTIME_DIR": "/data/run",
			"XDG_DATA_HOME": "/data/.local/share", "XDG_CONFIG_HOME": "/data/.config", "TMPDIR": "/data/tmp",
		},
		CPUMillicores: plan.CPUMillicores, MemoryMB: plan.MemoryMB,
	}
	obs, err := p.rt.Ensure(ctx, svcSpec)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	if !obs.Running {
		return domain.ResourceStatus{}, nil, nil, errors.New("pipelines agent: conteneur non démarré")
	}
	outputs := map[string]any{
		"runnerId": runnerID, "labels": spec.Labels, "capacity": spec.Capacity,
		"image": spec.Image, "status": "running", "gitResourceUid": git.UID,
	}
	status := domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy", Usage: map[string]float64{"cpuMillicores": float64(plan.CPUMillicores), "memoryMb": float64(plan.MemoryMB), "storageGb": float64(plan.StorageGB)}}
	return status, outputs, refs, nil
}

func (p *pipelinesAgentProvider) Observe(ctx context.Context, r domain.Resource) (domain.ResourceStatus, error) {
	obs, err := p.rt.Observe(ctx, r.UID)
	if err != nil {
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningFailed, Health: "Degraded"}, err
	}
	if !obs.Running {
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningFailed, Health: "Degraded"}, nil
	}
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, ObservedGeneration: r.Generation, Health: "Healthy"}, nil
}

func (p *pipelinesAgentProvider) Deprovision(ctx context.Context, r domain.Resource) error {
	spec, err := parsePipelinesAgent(r)
	if err == nil {
		if client, _, cerr := p.adminClient(ctx, r, spec.Git); cerr == nil {
			runnerID := int64(0)
			if raw, ok := r.Outputs["runnerId"].(float64); ok {
				runnerID = int64(raw)
			} else if raw, ok := r.Outputs["runnerId"].(int64); ok {
				runnerID = raw
			} else if raw, ok := r.Outputs["runnerId"].(int); ok {
				runnerID = int64(raw)
			}
			if runnerID > 0 {
				_ = client.DeleteRunner(ctx, runnerID)
			}
		}
	}
	return p.rt.Delete(ctx, r.UID)
}

func (p *pipelinesAgentProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	if strings.EqualFold(strings.TrimSpace(action), "restart") {
		return p.Apply(ctx, op, r)
	}
	return domain.ResourceStatus{}, nil, nil, fmt.Errorf("action non supportée pour pipelines/agent: %s", action)
}

func agentForgejoURL(stateDir string, git *domain.Resource, outputs map[string]any) (string, bool) {
	// Prefer the public Forgejo URL when the git resource is exposed: its
	// certificate is trusted by the runner and by job containers, so source
	// checkouts and task action checkouts verify TLS without custom CA setup.
	var spec struct {
		Host string `json:"host"`
	}
	if git != nil && len(git.Spec) > 0 && json.Unmarshal(git.Spec, &spec) == nil {
		if host := strings.TrimSpace(spec.Host); host != "" && host != "127.0.0.1" && !strings.ContainsAny(host, " \t\r\n/") {
			return "https://" + host, false
		}
	}
	host, _ := outputs["host"].(string)
	port := sqlPort(outputs["port"])
	if port > 0 && (strings.TrimSpace(host) == "" || strings.TrimSpace(host) == "127.0.0.1") {
		return fmt.Sprintf("https://169.254.1.2:%d", port), true
	}
	return gitResourceBaseURL(stateDir, outputs), false
}
