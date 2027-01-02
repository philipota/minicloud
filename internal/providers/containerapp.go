package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/projection"
	"github.com/philipota/minicloud/internal/resources"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/serviceendpoint"
	"github.com/philipota/minicloud/internal/store"
)

type containerAppProvider struct {
	rt       cloudruntime.Runtime
	sec      *secrets.Service
	st       *store.Store
	stateDir string
}

type containerSecretSpec struct {
	Name string `json:"name"`
	Env  string `json:"env"`
	Path string `json:"path"`
	Mode uint32 `json:"mode"`
}
type containerProbeSpec struct {
	Path                string `json:"path"`
	Port                int    `json:"port"`
	InitialDelaySeconds int    `json:"initialDelaySeconds"`
	PeriodSeconds       int    `json:"periodSeconds"`
	TimeoutSeconds      int    `json:"timeoutSeconds"`
	FailureThreshold    int    `json:"failureThreshold"`
}
type containerProbesSpec struct {
	Path                string              `json:"path"`
	Port                int                 `json:"port"`
	InitialDelaySeconds int                 `json:"initialDelaySeconds"`
	PeriodSeconds       int                 `json:"periodSeconds"`
	TimeoutSeconds      int                 `json:"timeoutSeconds"`
	FailureThreshold    int                 `json:"failureThreshold"`
	Readiness           *containerProbeSpec `json:"readiness,omitempty"`
	Liveness            *containerProbeSpec `json:"liveness,omitempty"`
	Startup             *containerProbeSpec `json:"startup,omitempty"`
}
type containerAppSidecarSpec struct {
	Name          string            `json:"name"`
	Image         string            `json:"image"`
	Command       []string          `json:"command"`
	Args          []string          `json:"args"`
	Env           map[string]string `json:"env"`
	User          string            `json:"user"`
	Files         json.RawMessage   `json:"files"`
	Capabilities  []string          `json:"capabilities"`
	CPUMillicores int               `json:"cpuMillicores"`
	MemoryMB      int               `json:"memoryMb"`
}

type containerAppSpec struct {
	Image             string                    `json:"image"`
	Port              int                       `json:"port"`
	Command           []string                  `json:"command"`
	Args              []string                  `json:"args"`
	Env               map[string]string         `json:"env"`
	WorkingDir        string                    `json:"workingDir"`
	User              string                    `json:"user"`
	Vault             string                    `json:"vault"`
	Secrets           []containerSecretSpec     `json:"secrets"`
	Probes            containerProbesSpec       `json:"probes"`
	Files             json.RawMessage           `json:"files"`
	Sidecars          []containerAppSidecarSpec `json:"sidecars"`
	ServiceConnectors []serviceConnectorSpec    `json:"serviceConnectors,omitempty"`
	ImagePullSecret   string                    `json:"imagePullSecret,omitempty"`
	Release           *workloadReleaseSpec      `json:"release,omitempty"`
}

var containerAppPlans = []catalog.Plan{
	{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 1},
	{Name: "medium", CPUMillicores: 500, MemoryMB: 512, StorageGB: 5},
	{Name: "large", CPUMillicores: 1000, MemoryMB: 1024, StorageGB: 20},
}

func caPlan(name string) (catalog.Plan, bool) {
	for _, p := range containerAppPlans {
		if p.Name == name {
			return p, true
		}
	}
	return catalog.Plan{}, false
}

func validateContainerProbePath(raw string) (string, error) {
	path := strings.TrimSpace(raw)
	if path == "" {
		return "", nil
	}
	if !strings.HasPrefix(path, "/") {
		return "", errors.New("chemin de sonde invalide: doit commencer par /")
	}
	if strings.HasPrefix(path, "//") {
		return "", errors.New("chemin de sonde invalide: chemin relatif au schéma interdit")
	}
	if strings.ContainsAny(path, "@?#\\") {
		return "", errors.New("chemin de sonde invalide")
	}
	for _, r := range path {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("caractère de contrôle interdit dans le chemin de sonde")
		}
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == ".." {
			return "", errors.New("chemin de sonde invalide: traversée interdite")
		}
	}
	return path, nil
}

func containerProbeURL(scheme string, port int, rawPath string) (*url.URL, error) {
	path, err := validateContainerProbePath(rawPath)
	if err != nil {
		return nil, err
	}
	if port <= 0 || port > 65535 {
		return nil, errors.New("port de sonde invalide")
	}
	host := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	u := &url.URL{Scheme: scheme, Host: host, Path: path}
	ip := net.ParseIP(u.Hostname())
	if u.Hostname() != "127.0.0.1" || u.Port() != strconv.Itoa(port) || ip == nil || !ip.IsLoopback() {
		return nil, errors.New("la sonde doit cibler la boucle locale")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("schéma de sonde invalide")
	}
	return u, nil
}

func validateContainerProbeTiming(p containerProbeSpec, label string) error {
	if p.InitialDelaySeconds < 0 || p.PeriodSeconds < 0 || p.TimeoutSeconds < 0 || p.FailureThreshold < 0 {
		return fmt.Errorf("%s: champs de timing négatifs", label)
	}
	if p.Port < 0 || p.Port > 65535 {
		return fmt.Errorf("%s: port invalide", label)
	}
	if p.Path != "" {
		if _, err := validateContainerProbePath(p.Path); err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
	}
	return nil
}

func (p *containerAppProvider) parse(r domain.Resource) (containerAppSpec, error) {
	var spec containerAppSpec
	if err := json.Unmarshal(r.Spec, &spec); err != nil {
		return spec, fmt.Errorf("spec container-app invalide: %w", err)
	}
	if err := validateWorkloadImageSource(spec.Image, spec.Release); err != nil {
		return spec, err
	}
	if spec.Release == nil {
		if err := cloudruntime.ValidateImageRef(spec.Image); err != nil {
			return spec, err
		}
	}
	for _, value := range append(append([]string{}, spec.Command...), spec.Args...) {
		if strings.ContainsAny(value, "\r\n\x00") {
			return spec, fmt.Errorf("caractère de contrôle interdit dans command/args")
		}
	}
	for _, sidecar := range spec.Sidecars {
		if strings.TrimSpace(sidecar.Name) == "" {
			return spec, errors.New("nom de sidecar requis")
		}
		if err := cloudruntime.ValidateImageRef(sidecar.Image); err != nil {
			return spec, fmt.Errorf("sidecar %s: %w", sidecar.Name, err)
		}
		for _, value := range append(append([]string{}, sidecar.Command...), sidecar.Args...) {
			if strings.ContainsAny(value, "\r\n\x00") {
				return spec, fmt.Errorf("caractère de contrôle interdit dans command/args sidecar %s", sidecar.Name)
			}
		}
	}
	if validated, err := validateContainerProbePath(spec.Probes.Path); err != nil {
		return spec, err
	} else {
		spec.Probes.Path = validated
	}
	if err := validateContainerProbeTiming(containerProbeSpec{
		Path: spec.Probes.Path, Port: spec.Probes.Port,
		InitialDelaySeconds: spec.Probes.InitialDelaySeconds, PeriodSeconds: spec.Probes.PeriodSeconds,
		TimeoutSeconds: spec.Probes.TimeoutSeconds, FailureThreshold: spec.Probes.FailureThreshold,
	}, "probes"); err != nil {
		return spec, err
	}
	for _, nested := range []struct {
		label string
		probe *containerProbeSpec
	}{{"probes.readiness", spec.Probes.Readiness}, {"probes.liveness", spec.Probes.Liveness}, {"probes.startup", spec.Probes.Startup}} {
		if nested.probe != nil {
			if err := validateContainerProbeTiming(*nested.probe, nested.label); err != nil {
				return spec, err
			}
		}
	}
	if err := validateServiceConnectors(spec.ServiceConnectors); err != nil {
		return spec, err
	}
	if spec.Port <= 0 {
		spec.Port = 8080
	}
	return spec, nil
}

// Deprovision removes the workload of a container-app resource without
// deleting its persistent volumes (the runtime preserves data by default).
func (p *containerAppProvider) Deprovision(ctx context.Context, r domain.Resource) error {
	if p.rt == nil {
		return nil
	}
	return p.rt.Delete(ctx, r.UID)
}

func (p *containerAppProvider) findVault(ctx context.Context, r domain.Resource, name string) (domain.Resource, error) {
	if p.st == nil {
		return domain.Resource{}, errors.New("store indisponible")
	}
	list, err := p.st.ListResources(ctx, r.TenantUID, r.ProjectUID, "")
	if err != nil {
		return domain.Resource{}, err
	}
	var matches []domain.Resource
	for _, x := range list {
		if x.Provider == "security" && x.Type == "keyvault" {
			if name == "" || x.Name == name {
				matches = append(matches, x)
			}
		}
	}
	if len(matches) == 0 {
		return domain.Resource{}, fmt.Errorf("KeyVault introuvable: %s", name)
	}
	if name == "" && len(matches) > 1 {
		return domain.Resource{}, errors.New("plusieurs KeyVault dans le projet : préciser spec.vault")
	}
	return matches[0], nil
}

func (p *containerAppProvider) PlanUpdate(current, desired domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true, Restart: true, Reason: "container-app spec/plan update"}, nil
}

func (p *containerAppProvider) Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	spec, err := p.parse(r)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	releaseMeta := map[string]any{}
	if spec.Release != nil {
		rel, err := resolveWorkloadRelease(ctx, p.st, p.sec, p.stateDir, r, spec.Release)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		spec.Image = rel.ImageRef()
		releaseMeta = releaseOutputs(rel)
	}
	if err := resources.RejectLiteralSecretValues(r.Spec); err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	plan, ok := caPlan(r.Plan)
	if !ok {
		return domain.ResourceStatus{}, nil, nil, fmt.Errorf("plan inconnu: %s", r.Plan)
	}
	secretEnv := map[string]string{}
	var files []cloudruntime.FileMount
	var secretBindings []cloudruntime.SecretBinding
	if len(spec.Secrets) > 0 {
		vault, err := p.findVault(ctx, r, spec.Vault)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		for _, s := range spec.Secrets {
			if !vaultSecretNameRE.MatchString(s.Name) {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("nom de secret invalide: %s", s.Name)
			}
			ref := vault.SecretRefs[s.Name]
			if ref == "" {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("secret %q introuvable dans le KeyVault %q", s.Name, vault.Name)
			}
			if s.Env != "" {
				plain, err := p.sec.Reveal(ctx, r.TenantUID, ref)
				if err != nil {
					return domain.ResourceStatus{}, nil, nil, err
				}
				secretEnv[s.Env] = string(plain)
			}
			if s.Path != "" {
				if !strings.HasPrefix(s.Path, "/") || strings.Contains(s.Path, "..") {
					return domain.ResourceStatus{}, nil, nil, fmt.Errorf("chemin de secret invalide: %s", s.Path)
				}
				mode := s.Mode
				if mode == 0 {
					mode = 0o600
				}
				// File secrets are projected by the per-pod secret-sync
				// sidecar; the provider only emits the binding reference, never
				// the secret value.
				secretBindings = append(secretBindings, cloudruntime.SecretBinding{
					Name: s.Name, Ref: ref, Mode: mode,
					Path: strings.TrimPrefix(s.Path, "/"),
				})
			}
			if s.Env == "" && s.Path == "" {
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("secret %s: env ou path requis", s.Name)
			}
		}
	}
	if len(spec.Files) > 0 {
		extra, err := parseContainerAppFiles(spec.Files)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		files = append(files, extra...)
	}
	if len(spec.ServiceConnectors) > 0 {
		raw, err := resolveServiceConnectors(ctx, p.st, r, spec.ServiceConnectors)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		files = append(files, cloudruntime.FileMount{Path: "/run/minicloud/service-connectors.json", Content: string(raw), Mode: 0o644})
	}
	imagePullAuth := ""
	if strings.TrimSpace(spec.ImagePullSecret) != "" {
		vault, err := p.findVault(ctx, r, spec.Vault)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		name := strings.TrimSpace(spec.ImagePullSecret)
		if !vaultSecretNameRE.MatchString(name) {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("nom de secret invalide: %s", spec.ImagePullSecret)
		}
		ref := vault.SecretRefs[name]
		if ref == "" {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("secret %q introuvable dans le KeyVault %q", name, vault.Name)
		}
		plain, err := p.sec.Reveal(ctx, r.TenantUID, ref)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("secret %q introuvable dans le KeyVault %q: %w", name, vault.Name, err)
		}
		if !json.Valid(plain) {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("imagePullSecret %q: contenu auth JSON invalide", name)
		}
		imagePullAuth = string(plain)
	}
	spec.Image, imagePullAuth = workloadRegistryAuth(p.stateDir, r, spec.Image, imagePullAuth)
	var sidecars []cloudruntime.Sidecar
	for _, sc := range spec.Sidecars {
		scFiles, err := parseContainerAppFiles(sc.Files)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, fmt.Errorf("sidecar %s: %w", sc.Name, err)
		}
		sidecars = append(sidecars, cloudruntime.Sidecar{
			Name: sc.Name, Image: sc.Image, Command: sc.Command, Args: sc.Args,
			Env: sc.Env, User: sc.User,
			Capabilities: append([]string(nil), sc.Capabilities...),
			Files:        scFiles, CPUMillicores: sc.CPUMillicores, MemoryMB: sc.MemoryMB,
		})
	}
	env := map[string]string{}
	for k, v := range spec.Env {
		env[k] = v
	}
	var secretProjection *cloudruntime.SecretProjection
	if len(secretBindings) > 0 {
		proj, err := projection.EnsureIdentity(ctx, projection.Config{
			Store:        p.st,
			StateDir:     p.stateDir,
			PublicURL:    providerPublicURL(p.stateDir),
			TenantUID:    r.TenantUID,
			ResourceUID:  r.UID,
			ResourceName: r.Name,
			AllowedRefs:  bindingRefs(secretBindings, nil),
		})
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		secretProjection = &proj
	}
	svcSpec := cloudruntime.ServiceSpec{
		ResourceUID: r.UID, Name: r.Name,
		Tenant: r.Tenant, TenantUID: r.TenantUID, ProjectUID: r.ProjectUID, ServiceType: "paas", Service: r.Type, Instance: r.Name,
		Image: spec.Image, Command: spec.Command, Args: spec.Args,
		Env: env, SecretEnv: secretEnv, Files: files, SecretBindings: secretBindings, SecretProjection: secretProjection,
		WorkingDir: spec.WorkingDir, User: spec.User,
		ImagePullAuth: imagePullAuth,
		Sidecars:      sidecars,
		Ports:         []cloudruntime.Port{{Name: "http", ContainerPort: spec.Port, Protocol: "tcp"}},
		Volumes:       []cloudruntime.Volume{{Name: "data", ContainerPath: "/data"}},
		HostLoopback:  secretProjection != nil,
		CPUMillicores: plan.CPUMillicores, MemoryMB: plan.MemoryMB,
	}
	obs, err := p.rt.Ensure(ctx, svcSpec)
	if err != nil {
		return domain.ResourceStatus{}, nil, nil, err
	}
	hostPort := obs.HostPorts["http"]
	if spec.Release != nil {
		probePath := workloadProbePath(&spec.Probes, spec.Release != nil)
		if probePath != "" {
			if probeErr := probeWorkloadHTTP(p.stateDir, hostPort, probePath); probeErr != nil {
				prev := previousHealthyImage(r, spec.Image)
				if prev != "" {
					oldSpec := svcSpec
					oldSpec.Image = prev
					if restoreObs, restoreErr := p.rt.Ensure(ctx, oldSpec); restoreErr == nil {
						_ = probeWorkloadHTTP(p.stateDir, restoreObs.HostPorts["http"], probePath)
						return domain.ResourceStatus{}, nil, nil, fmt.Errorf("rollout healthcheck %s: %w; rolled back to %s", spec.Image, probeErr, prev)
					}
				}
				return domain.ResourceStatus{}, nil, nil, fmt.Errorf("rollout healthcheck %s: %w", spec.Image, probeErr)
			}
		}
	}
	tenantRef := r.Tenant
	if tenantRef == "" {
		tenantRef = r.TenantUID
	}
	projectRef := r.Project
	if projectRef == "" {
		projectRef = r.ProjectUID
	}
	ep := serviceendpoint.Build(tenantRef, projectRef, r.Name, providerInternalDomain(p.stateDir), hostPort, hostPort, "127.0.0.1")
	outputs := map[string]any{
		"host": "127.0.0.1", "port": hostPort, "engine": "container-app", "image": spec.Image, "appUrl": "/",
		"internalHost": ep.InternalHost, "internalPort": ep.InternalPort, "internalUrl": ep.InternalURL,
	}
	for k, v := range releaseMeta {
		outputs[k] = v
	}
	if previous, _ := r.Outputs["image"].(string); strings.TrimSpace(previous) != "" && previous != spec.Image {
		outputs["previousImage"] = previous
	}
	outputs["lastHealthyImage"] = spec.Image
	status := domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy", Usage: map[string]float64{"cpuMillicores": float64(plan.CPUMillicores), "memoryMb": float64(plan.MemoryMB), "storageGb": float64(plan.StorageGB)}}
	return status, outputs, map[string]string{}, nil
}

func (p *containerAppProvider) Observe(ctx context.Context, r domain.Resource) (domain.ResourceStatus, error) {
	obs, err := p.rt.Observe(ctx, r.UID)
	if err != nil {
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningFailed, Health: "Degraded"}, err
	}
	if !obs.Running {
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningFailed, Health: "Degraded"}, nil
	}
	spec, err := p.parse(r)
	if err == nil && spec.Probes.Path != "" {
		port := 0
		if v, ok := r.Outputs["port"].(float64); ok {
			port = int(v)
		}
		if port > 0 {
			scheme := "http"
			if p.stateDir != "" {
				scheme = "https"
			}
			probeURL, err := containerProbeURL(scheme, port, spec.Probes.Path)
			if err != nil {
				return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Degraded"}, nil
			}
			client := providerHTTPClient(p.stateDir, 2*time.Second)
			resp, err := client.Get(probeURL.String())
			if err != nil {
				return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Degraded"}, nil
			}
			_ = resp.Body.Close()
			if resp.StatusCode >= 400 {
				return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Degraded"}, nil
			}
		}
	}
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, ObservedGeneration: r.Generation, Health: "Healthy"}, nil
}

func (p *containerAppProvider) ActionWithParams(ctx context.Context, op domain.Operation, r domain.Resource, action string, params map[string]any) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	switch strings.ToLower(action) {
	case "check-release":
		spec, err := p.parse(r)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		if spec.Release == nil {
			return domain.ResourceStatus{}, nil, nil, errors.New("check-release requiert spec.release")
		}
		rel, err := resolveWorkloadRelease(ctx, p.st, p.sec, p.stateDir, r, spec.Release)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		if current, _ := r.Outputs["image"].(string); current == normalizeInternalRegistryImage(p.stateDir, rel.ImageRef()) {
			outputs := map[string]any{}
			for k, v := range r.Outputs {
				outputs[k] = v
			}
			for k, v := range releaseOutputs(rel) {
				outputs[k] = v
			}
			return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, r.SecretRefs, nil
		}
		return p.Apply(ctx, op, r)
	case "restart", "rotate-secret":
		return p.Apply(ctx, op, r)
	case "backup":
		bm, ok := p.rt.(cloudruntime.BackupManager)
		if !ok {
			return domain.ResourceStatus{}, nil, nil, errors.New("backup non supporté")
		}
		path, err := bm.Backup(ctx, r.UID)
		if err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		outputs := map[string]any{}
		for k, v := range r.Outputs {
			outputs[k] = v
		}
		outputs["lastBackup"] = path
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, r.SecretRefs, nil
	case "restore":
		bm, ok := p.rt.(cloudruntime.BackupManager)
		if !ok {
			return domain.ResourceStatus{}, nil, nil, errors.New("restore non supporté")
		}
		if backupPath, _ := params["backupPath"].(string); backupPath != "" {
			bam, ok := p.rt.(cloudruntime.BackupArtifactManager)
			if !ok {
				return domain.ResourceStatus{}, nil, nil, errors.New("restore par chemin non supporté")
			}
			if err := bam.RestoreBackup(ctx, r.UID, backupPath); err != nil {
				return domain.ResourceStatus{}, nil, nil, err
			}
		} else if err := bm.Restore(ctx, r.UID); err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		st, outputs, refs, err := p.Apply(ctx, op, r)
		if err != nil {
			return st, outputs, refs, err
		}
		if v, ok := r.Outputs["lastBackup"]; ok {
			outputs["lastBackup"] = v
		}
		return st, outputs, refs, nil
	case "delete-backup":
		bam, ok := p.rt.(cloudruntime.BackupArtifactManager)
		if !ok {
			return domain.ResourceStatus{}, nil, nil, errors.New("delete-backup non supporté")
		}
		backupPath, _ := params["backupPath"].(string)
		if backupPath == "" {
			return domain.ResourceStatus{}, nil, nil, errors.New("backupPath requis pour delete-backup")
		}
		if err := bam.DeleteBackup(ctx, r.UID, backupPath); err != nil {
			return domain.ResourceStatus{}, nil, nil, err
		}
		outputs := map[string]any{}
		for k, v := range r.Outputs {
			outputs[k] = v
		}
		return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"}, outputs, r.SecretRefs, nil
	default:
		return domain.ResourceStatus{}, nil, nil, fmt.Errorf("action non supportée pour container-app: %s", action)
	}
}
