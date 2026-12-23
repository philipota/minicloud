package local

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/philipota/minicloud/internal/account"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

type Runner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

// RunWithEnvRunner is implemented by runners that can pass stdin and inject
// environment variables without exposing their values in argv.
type RunWithEnvRunner interface {
	RunWithEnv(ctx context.Context, env map[string]string, stdin []byte, name string, args ...string) ([]byte, error)
}

type OSRunner struct{}

func (OSRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

func (OSRunner) RunWithEnv(ctx context.Context, env map[string]string, stdin []byte, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if len(env) > 0 {
		cmd.Env = os.Environ()
		keys := make([]string, 0, len(env))
		for k := range env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			cmd.Env = append(cmd.Env, k+"="+env[k])
		}
	}
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	return cmd.CombinedOutput()
}

type Config struct {
	StateDir   string
	SystemdDir string
	RuntimeBin string
	OwnerUser  string
	OwnerGroup string
	Runner     Runner
}

type Driver struct {
	cfg      Config
	owner    account.Owner
	ports    *PortAllocator
	rootless bool
}

type resourceMeta struct {
	UID           string         `json:"uid"`
	Name          string         `json:"name"`
	Image         string         `json:"image"`
	Unit          string         `json:"unit"`
	Ports         map[string]int `json:"ports"`
	ContainerName string         `json:"containerName,omitempty"`
	SecretNames   []string       `json:"secretNames,omitempty"`
	Runtime       string         `json:"runtime,omitempty"`
}

func New(cfg Config) (*Driver, error) {
	if strings.TrimSpace(cfg.StateDir) == "" {
		return nil, errors.New("state dir required")
	}
	if strings.TrimSpace(cfg.RuntimeBin) == "" {
		cfg.RuntimeBin = "podman"
	}
	if cfg.Runner == nil {
		cfg.Runner = OSRunner{}
	}
	rootless := os.Geteuid() != 0
	if strings.TrimSpace(cfg.SystemdDir) == "" {
		if rootless {
			base, err := os.UserConfigDir()
			if err != nil {
				return nil, err
			}
			cfg.SystemdDir = filepath.Join(base, "systemd", "user")
		} else {
			cfg.SystemdDir = "/etc/systemd/system"
		}
	}
	if !filepath.IsAbs(cfg.RuntimeBin) {
		if _, isOS := cfg.Runner.(OSRunner); isOS {
			resolved, err := exec.LookPath(cfg.RuntimeBin)
			if err != nil {
				return nil, fmt.Errorf("podman introuvable: %w", err)
			}
			cfg.RuntimeBin = resolved
		}
	}
	owner, err := account.Resolve(cfg.OwnerUser, cfg.OwnerGroup)
	if err != nil {
		return nil, err
	}
	if rootless && owner.UID != os.Geteuid() {
		return nil, fmt.Errorf("podman rootless exige que --app-user corresponde au compte courant (%d), reçu %d", os.Geteuid(), owner.UID)
	}
	if err := os.MkdirAll(filepath.Join(cfg.StateDir, "resources"), 0o700); err != nil {
		return nil, err
	}
	return &Driver{
		cfg: cfg, owner: owner,
		ports: NewPortAllocator(filepath.Join(cfg.StateDir, "ports.json")), rootless: rootless,
	}, nil
}

func (d *Driver) resourceDir(uid string) (string, error) {
	if !uidRE.MatchString(uid) {
		return "", fmt.Errorf("resource uid invalide: %q", uid)
	}
	return filepath.Join(d.cfg.StateDir, "resources", uid), nil
}

func (d *Driver) systemctl(ctx context.Context, args ...string) ([]byte, error) {
	if d.rootless {
		args = append([]string{"--user"}, args...)
	}
	return d.cfg.Runner.Run(ctx, "systemctl", args...)
}

func (d *Driver) loadMeta(uid string) (resourceMeta, string, error) {
	resDir, err := d.resourceDir(uid)
	if err != nil {
		return resourceMeta{}, "", err
	}
	var meta resourceMeta
	raw, err := os.ReadFile(filepath.Join(resDir, "resource.json"))
	if err != nil {
		return resourceMeta{}, resDir, err
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return resourceMeta{}, resDir, err
	}
	if meta.ContainerName == "" {
		meta.ContainerName = containerName(uid)
	}
	return meta, resDir, nil
}

func writeFileMode(path string, data []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func selinuxEnabled() bool {
	_, err := os.Stat("/sys/fs/selinux/enforce")
	return err == nil
}

func sortedEnvLines(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		lines = append(lines, key+"="+values[key])
	}
	return lines
}

func (d *Driver) Ensure(ctx context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	if err := validateLocalSpec(spec); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	resDir, err := d.resourceDir(spec.ResourceUID)
	if err != nil {
		return cloudruntime.ObservedState{}, err
	}
	oldMeta, _, loadErr := d.loadMeta(spec.ResourceUID)
	var oldSecretNames []string
	if loadErr == nil {
		oldSecretNames = oldMeta.SecretNames
	} else if !errors.Is(loadErr, os.ErrNotExist) {
		return cloudruntime.ObservedState{}, loadErr
	}
	unitPath := filepath.Join(d.cfg.SystemdDir, unitServiceName(spec.ResourceUID))
	if loadErr == nil && oldMeta.Runtime != runtimeBackendName {
		_, _ = d.systemctl(ctx, "disable", "--now", unitServiceName(spec.ResourceUID))
		if oldMeta.Unit != "" && oldMeta.Unit != unitPath && filepath.Base(oldMeta.Unit) == unitServiceName(spec.ResourceUID) {
			_ = os.Remove(oldMeta.Unit)
		}
		for _, rel := range []string{"bundle", "rootfs", "run.sh"} {
			_ = os.RemoveAll(filepath.Join(resDir, filepath.FromSlash(rel)))
		}
	}
	secretDir := filepath.Join(resDir, "secrets")
	filesDir := filepath.Join(resDir, "files")
	dataDir := filepath.Join(resDir, "data")
	for _, dir := range []string{resDir, dataDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chown(dir, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	}
	if err := os.RemoveAll(secretDir); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := os.MkdirAll(secretDir, 0o700); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := os.Chmod(secretDir, 0o700); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := os.Chown(secretDir, d.owner.UID, d.owner.GID); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	envFile := filepath.Join(resDir, "env")
	envLines := sortedEnvLines(spec.Env)
	if len(envLines) == 0 {
		_ = os.Remove(envFile)
	} else {
		if err := writeFileMode(envFile, []byte(strings.Join(envLines, "\n")+"\n"), 0o600); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chown(envFile, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	}
	plan := buildSecretPlan(spec.ResourceUID, spec)
	secretNames, err := d.applySecrets(ctx, resDir, spec.ResourceUID, plan, oldSecretNames)
	if err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := os.RemoveAll(filesDir); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := os.MkdirAll(filesDir, 0o700); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := os.Chown(filesDir, d.owner.UID, d.owner.GID); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	for i, f := range spec.Files {
		if f.Secret {
			continue
		}
		mode := os.FileMode(f.Mode)
		if mode == 0 {
			mode = 0o644
		}
		src := filepath.Join(filesDir, strconv.Itoa(i))
		if err := writeFileMode(src, []byte(f.Content), mode); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chown(src, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	}
	for _, v := range spec.Volumes {
		src := filepath.Join(dataDir, v.Name)
		if err := os.MkdirAll(src, 0o700); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := account.EnsureOwned(src, d.owner); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	}
	hostPorts := map[string]int{}
	for _, p := range spec.Ports {
		port := p.HostPort
		if port == 0 {
			port, err = d.ports.Allocate(spec.ResourceUID, p.Name)
			if err != nil {
				return cloudruntime.ObservedState{}, err
			}
		}
		hostPorts[p.Name] = port
	}
	uid, gid := parseUserSpec(spec.User, d.owner.UID, d.owner.GID)
	unitContent, err := renderUnit(unitConfig{
		PodmanBin: d.cfg.RuntimeBin, Spec: spec, Rootless: d.rootless, SELinux: selinuxEnabled(),
		UID: uid, GID: gid, HostPorts: hostPorts,
		EnvFile: func() string {
			if len(spec.Env) == 0 {
				return ""
			}
			return envFile
		}(),
		FilesDir: filesDir, DataDir: dataDir, Secrets: plan,
	})
	if err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := os.MkdirAll(d.cfg.SystemdDir, 0o755); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := writeFileMode(unitPath, []byte(unitContent), 0o644); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	meta := resourceMeta{
		UID: spec.ResourceUID, Name: spec.Name, Image: spec.Image, Unit: unitPath,
		Ports: hostPorts, ContainerName: containerName(spec.ResourceUID), SecretNames: secretNames,
		Runtime: runtimeBackendName,
	}
	metaRaw, _ := json.MarshalIndent(meta, "", "  ")
	metaPath := filepath.Join(resDir, "resource.json")
	if err := writeFileMode(metaPath, metaRaw, 0o600); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := os.Chown(metaPath, d.owner.UID, d.owner.GID); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if out, err := d.systemctl(ctx, "daemon-reload"); err != nil {
		return cloudruntime.ObservedState{}, fmt.Errorf("systemctl daemon-reload: %w: %s", err, strings.TrimSpace(string(out)))
	}
	unitBase := filepath.Base(unitPath)
	activeOut, _ := d.systemctl(ctx, "is-active", unitBase)
	if strings.TrimSpace(string(activeOut)) == "active" {
		if out, err := d.systemctl(ctx, "restart", unitBase); err != nil {
			return cloudruntime.ObservedState{}, fmt.Errorf("systemctl restart: %w: %s", err, strings.TrimSpace(string(out)))
		}
	} else if out, err := d.systemctl(ctx, "enable", "--now", unitBase); err != nil {
		return cloudruntime.ObservedState{}, fmt.Errorf("systemctl enable: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return cloudruntime.ObservedState{Running: true, HostPorts: hostPorts, Unit: unitPath}, nil
}

func (d *Driver) Observe(ctx context.Context, resourceUID string) (cloudruntime.ObservedState, error) {
	meta, _, err := d.loadMeta(resourceUID)
	if errors.Is(err, os.ErrNotExist) {
		return cloudruntime.ObservedState{Running: false}, nil
	}
	if err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if meta.Runtime != runtimeBackendName {
		return cloudruntime.ObservedState{Running: false, HostPorts: meta.Ports, Unit: meta.Unit}, nil
	}
	out, err := d.systemctl(ctx, "is-active", filepath.Base(meta.Unit))
	active := err == nil && strings.TrimSpace(string(out)) == "active"
	return cloudruntime.ObservedState{Running: active, HostPorts: meta.Ports, Unit: meta.Unit}, nil
}

func (d *Driver) Delete(ctx context.Context, resourceUID string) error {
	meta, resDir, err := d.loadMeta(resourceUID)
	if errors.Is(err, os.ErrNotExist) {
		if _, statErr := os.Stat(resDir); os.IsNotExist(statErr) {
			return nil
		}
		meta = resourceMeta{UID: resourceUID, ContainerName: containerName(resourceUID)}
	} else if err != nil {
		return err
	}
	serviceName := unitServiceName(resourceUID)
	unitPath := meta.Unit
	if unitPath == "" || filepath.Base(unitPath) != serviceName {
		unitPath = filepath.Join(d.cfg.SystemdDir, serviceName)
	}
	_, _ = d.systemctl(ctx, "disable", "--now", serviceName)
	if err := os.Remove(unitPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	_, _ = d.systemctl(ctx, "daemon-reload")
	container := meta.ContainerName
	if container == "" {
		container = containerName(resourceUID)
	}
	_, _ = d.cfg.Runner.Run(ctx, d.cfg.RuntimeBin, "rm", "-f", container)
	d.removeSecrets(ctx, resourceUID, meta.SecretNames)
	_ = d.ports.Release(resourceUID)
	return os.RemoveAll(resDir)
}

func (d *Driver) Logs(ctx context.Context, resourceUID string, lines int) ([]string, error) {
	meta, _, err := d.loadMeta(resourceUID)
	if err != nil {
		return nil, err
	}
	if lines <= 0 {
		lines = 100
	}
	container := meta.ContainerName
	if container == "" {
		container = containerName(resourceUID)
	}
	out, err := d.cfg.Runner.Run(ctx, d.cfg.RuntimeBin, "logs", "--tail", strconv.Itoa(lines), container)
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimRight(string(out), "\n"), "\n"), nil
}

// Exec runs an explicit argv command inside a resource container using
// `podman exec -i` (never a shell). Environment values are passed to the
// runner out-of-band and referenced by key in argv, so secrets never appear
// in command arguments.
func (d *Driver) Exec(ctx context.Context, resourceUID string, command []string, env map[string]string, stdin []byte) ([]byte, error) {
	if _, err := d.resourceDir(resourceUID); err != nil {
		return nil, err
	}
	if len(command) == 0 || strings.TrimSpace(command[0]) == "" {
		return nil, errors.New("commande requise")
	}
	container := containerName(resourceUID)
	if meta, _, err := d.loadMeta(resourceUID); err == nil && meta.ContainerName != "" {
		container = meta.ContainerName
	}
	args := []string{"exec", "-i"}
	keys := make([]string, 0, len(env))
	for k := range env {
		if strings.TrimSpace(k) == "" || strings.ContainsAny(k, "=\x00") {
			return nil, fmt.Errorf("variable d'environnement invalide: %q", k)
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "--env", k)
	}
	args = append(args, container, "--")
	args = append(args, command...)
	if runner, ok := d.cfg.Runner.(RunWithEnvRunner); ok {
		return runner.RunWithEnv(ctx, env, stdin, d.cfg.RuntimeBin, args...)
	}
	if len(env) > 0 || len(stdin) > 0 {
		return nil, errors.New("runner ne supporte pas stdin/environnement pour exec")
	}
	return d.cfg.Runner.Run(ctx, d.cfg.RuntimeBin, args...)
}
