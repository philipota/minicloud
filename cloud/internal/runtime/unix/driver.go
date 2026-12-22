package unix

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/philipota/arp-homelab/cloud/internal/account"
	cloudruntime "github.com/philipota/arp-homelab/cloud/internal/runtime"
)

type Runner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

type OSRunner struct{}

func (OSRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

type Config struct {
	StateDir   string
	SystemdDir string
	RuntimeBin string
	OwnerUser  string
	OwnerGroup string
	Runner     Runner
	// Preparer est conservé pour compatibilité API ; avec Podman, les images
	// sont tirées et gérées par Podman lui-même.
	Preparer ImagePreparer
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
	RootFS        string         `json:"rootfs,omitempty"`
}

var uidRE = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

func New(cfg Config) (*Driver, error) {
	if strings.TrimSpace(cfg.StateDir) == "" {
		return nil, errors.New("state dir required")
	}
	if cfg.RuntimeBin == "" {
		cfg.RuntimeBin = "podman"
	}
	if cfg.Runner == nil {
		cfg.Runner = OSRunner{}
	}
	if cfg.SystemdDir == "" {
		cfg.SystemdDir = "/etc/systemd/system"
	}
	owner, err := account.Resolve(cfg.OwnerUser, cfg.OwnerGroup)
	if err != nil {
		return nil, err
	}
	rootless := os.Geteuid() != 0
	if rootless && owner.UID != os.Geteuid() {
		return nil, fmt.Errorf("podman rootless exige que --app-user corresponde au compte courant (%d), reçu %d", os.Geteuid(), owner.UID)
	}
	if err := os.MkdirAll(filepath.Join(cfg.StateDir, "resources"), 0o700); err != nil {
		return nil, err
	}
	return &Driver{cfg: cfg, owner: owner, ports: NewPortAllocator(filepath.Join(cfg.StateDir, "ports.json")), rootless: rootless}, nil
}

func (d *Driver) resourceDir(uid string) (string, error) {
	if !uidRE.MatchString(uid) {
		return "", fmt.Errorf("resource uid invalide: %q", uid)
	}
	return filepath.Join(d.cfg.StateDir, "resources", uid), nil
}

func sortedEnv(maps ...map[string]string) []string {
	merged := map[string]string{}
	for _, m := range maps {
		for k, v := range m {
			merged[k] = v
		}
	}
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+merged[k])
	}
	return out
}

func selinuxEnabled() bool {
	_, err := os.Stat("/sys/fs/selinux/enforce")
	return err == nil
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func parseUserSpec(spec string, defaultUID, defaultGID int) (int, int) {
	uid, gid := defaultUID, defaultGID
	if strings.TrimSpace(spec) == "" {
		return uid, gid
	}
	parts := strings.SplitN(spec, ":", 2)
	if v, err := strconv.Atoi(parts[0]); err == nil {
		uid = v
	}
	if len(parts) == 2 {
		if v, err := strconv.Atoi(parts[1]); err == nil {
			gid = v
		}
	} else {
		gid = uid
	}
	return uid, gid
}

func podmanMountOption(containerPath string, readOnly bool) string {
	opt := "rw"
	if readOnly {
		opt = "ro"
	}
	if selinuxEnabled() {
		opt += ",Z"
	}
	return opt
}

func (d *Driver) podmanRunArgs(spec cloudruntime.ServiceSpec, resDir, dataDir, envFile string, hostPorts map[string]int, uid, gid int) ([]string, error) {
	containerName := "minicloud-" + spec.ResourceUID
	args := []string{"run", "--rm", "--replace", "--name", containerName,
		"--label", "minicloud.resource=" + spec.ResourceUID, "--pull=missing", "--cap-drop=ALL"}
	args = append(args, "--user", fmt.Sprintf("%d:%d", uid, gid))
	if d.rootless {
		args = append(args, "--userns=keep-id:uid="+strconv.Itoa(uid)+",gid="+strconv.Itoa(gid))
	}
	if len(spec.Capabilities) > 0 {
		for _, cap := range spec.Capabilities {
			args = append(args, "--cap-add", strings.TrimPrefix(cap, "CAP_"))
		}
	}
	if spec.MemoryMB > 0 {
		args = append(args, "--memory", strconv.Itoa(spec.MemoryMB)+"m")
	}
	if spec.CPUMillicores > 0 {
		args = append(args, "--cpus", strconv.FormatFloat(float64(spec.CPUMillicores)/1000, 'f', 3, 64))
	}
	if spec.HostNetwork {
		args = append(args, "--network", "host")
	} else {
		for _, p := range spec.Ports {
			hostPort := hostPorts[p.Name]
			if hostPort <= 0 || p.ContainerPort <= 0 {
				continue
			}
			proto := strings.ToLower(strings.TrimSpace(p.Protocol))
			if proto == "" {
				proto = "tcp"
			}
			args = append(args, "--publish", fmt.Sprintf("127.0.0.1:%d:%d/%s", hostPort, p.ContainerPort, proto))
		}
	}
	if len(spec.Env) > 0 || len(spec.SecretEnv) > 0 {
		args = append(args, "--env-file", envFile)
	}
	if spec.WorkingDir != "" {
		args = append(args, "--workdir", spec.WorkingDir)
	}
	for _, v := range spec.Volumes {
		src := filepath.Join(dataDir, v.Name)
		args = append(args, "--volume", src+":"+v.ContainerPath+":"+podmanMountOption(v.ContainerPath, false))
	}
	return args, nil
}

func (d *Driver) buildPodmanArgs(spec cloudruntime.ServiceSpec, resDir, dataDir, envFile string, hostPorts map[string]int, uid, gid int) ([]string, error) {
	args, err := d.podmanRunArgs(spec, resDir, dataDir, envFile, hostPorts, uid, gid)
	if err != nil {
		return nil, err
	}
	// Fichiers montés en lecture seule.
	filesDir := filepath.Join(resDir, "files")
	for i, f := range spec.Files {
		if !strings.HasPrefix(f.Path, "/") || strings.Contains(f.Path, "..") {
			return nil, fmt.Errorf("chemin de fichier invalide: %q", f.Path)
		}
		src := filepath.Join(filesDir, strconv.Itoa(i))
		args = append(args, "--volume", src+":"+f.Path+":"+podmanMountOption(f.Path, true))
	}
	command := []string{}
	switch {
	case len(spec.Command) > 0:
		args = append(args, "--entrypoint", spec.Command[0])
		command = append(command, spec.Command[1:]...)
		command = append(command, spec.Args...)
	case len(spec.Args) > 0:
		args = append(args, "--entrypoint", spec.Args[0])
		command = append(command, spec.Args[1:]...)
	}
	args = append(args, spec.Image)
	args = append(args, command...)
	return args, nil
}

func (d *Driver) Ensure(ctx context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	resDir, err := d.resourceDir(spec.ResourceUID)
	if err != nil {
		return cloudruntime.ObservedState{}, err
	}
	secretDir := filepath.Join(resDir, "secrets")
	filesDir := filepath.Join(resDir, "files")
	dataDir := filepath.Join(resDir, "data")
	for _, dir := range []string{resDir, secretDir, filesDir, dataDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	}
	for _, dir := range []string{resDir, secretDir, dataDir} {
		if err := os.Chown(dir, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	}
	for name, value := range spec.SecretEnv {
		p := filepath.Join(secretDir, name)
		if err := os.WriteFile(p, []byte(value), 0o600); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		_ = os.Chmod(p, 0o600)
		if err := os.Chown(p, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	}
	envFile := filepath.Join(resDir, "env")
	envLines := sortedEnv(spec.Env, spec.SecretEnv)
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
	hostPorts := map[string]int{}
	for _, p := range spec.Ports {
		port := p.HostPort
		if port == 0 {
			var err error
			port, err = d.ports.Allocate(spec.ResourceUID, p.Name)
			if err != nil {
				return cloudruntime.ObservedState{}, err
			}
		}
		hostPorts[p.Name] = port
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
		if !strings.HasPrefix(f.Path, "/") || strings.Contains(f.Path, "..") {
			return cloudruntime.ObservedState{}, fmt.Errorf("chemin de fichier invalide: %q", f.Path)
		}
		mode := os.FileMode(f.Mode)
		if mode == 0 {
			if f.Secret {
				mode = 0o600
			} else {
				mode = 0o644
			}
		}
		if f.Secret {
			mode = 0o600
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
	uid, gid := parseUserSpec(spec.User, d.owner.UID, d.owner.GID)
	args, err := d.buildPodmanArgs(spec, resDir, dataDir, envFile, hostPorts, uid, gid)
	if err != nil {
		return cloudruntime.ObservedState{}, err
	}
	scriptPath := filepath.Join(resDir, "run.sh")
	script := "#!/bin/sh\nexec " + shellQuote(d.cfg.RuntimeBin)
	for _, arg := range args {
		script += " " + shellQuote(arg)
	}
	script += "\n"
	if err := writeFileMode(scriptPath, []byte(script), 0o700); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := os.Chown(scriptPath, d.owner.UID, d.owner.GID); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	unitPath := filepath.Join(d.cfg.SystemdDir, "minicloud-"+spec.ResourceUID+".service")
	unit := fmt.Sprintf(`[Unit]
Description=Mini Cloud container %s (%s)
After=network.target

[Service]
ExecStart=/bin/sh %s
Slice=minicloud.slice
Restart=always
KillMode=mixed

[Install]
WantedBy=multi-user.target
`, spec.Name, spec.ResourceUID, scriptPath)
	if err := os.MkdirAll(d.cfg.SystemdDir, 0o755); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := writeFileMode(unitPath, []byte(unit), 0o644); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	meta := resourceMeta{UID: spec.ResourceUID, Name: spec.Name, Image: spec.Image, Unit: unitPath, Ports: hostPorts, ContainerName: "minicloud-" + spec.ResourceUID}
	metaRaw, _ := json.MarshalIndent(meta, "", "  ")
	if err := writeFileMode(filepath.Join(resDir, "resource.json"), metaRaw, 0o600); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if _, err := d.cfg.Runner.Run(ctx, "systemctl", "daemon-reload"); err != nil {
		return cloudruntime.ObservedState{}, fmt.Errorf("systemctl daemon-reload: %w", err)
	}
	unitName := filepath.Base(unitPath)
	activeOut, _ := d.cfg.Runner.Run(ctx, "systemctl", "is-active", unitName)
	if strings.TrimSpace(string(activeOut)) == "active" {
		if _, err := d.cfg.Runner.Run(ctx, "systemctl", "restart", unitName); err != nil {
			return cloudruntime.ObservedState{}, fmt.Errorf("systemctl restart: %w", err)
		}
	} else if _, err := d.cfg.Runner.Run(ctx, "systemctl", "enable", "--now", unitName); err != nil {
		return cloudruntime.ObservedState{}, fmt.Errorf("systemctl enable: %w", err)
	}
	return cloudruntime.ObservedState{Running: true, HostPorts: hostPorts, Unit: unitPath}, nil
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
		meta.ContainerName = "minicloud-" + uid
	}
	return meta, resDir, nil
}

func (d *Driver) Observe(ctx context.Context, resourceUID string) (cloudruntime.ObservedState, error) {
	meta, _, err := d.loadMeta(resourceUID)
	if errors.Is(err, os.ErrNotExist) {
		return cloudruntime.ObservedState{Running: false}, nil
	}
	if err != nil {
		return cloudruntime.ObservedState{}, err
	}
	out, _ := d.cfg.Runner.Run(ctx, "systemctl", "is-active", filepath.Base(meta.Unit))
	active := strings.TrimSpace(string(out)) == "active"
	return cloudruntime.ObservedState{Running: active, HostPorts: meta.Ports, Unit: meta.Unit}, nil
}

func (d *Driver) Delete(ctx context.Context, resourceUID string) error {
	meta, resDir, err := d.loadMeta(resourceUID)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if meta.Unit != "" {
		_, _ = d.cfg.Runner.Run(ctx, "systemctl", "disable", "--now", filepath.Base(meta.Unit))
		if err := os.Remove(meta.Unit); err != nil && !os.IsNotExist(err) {
			return err
		}
		_, _ = d.cfg.Runner.Run(ctx, "systemctl", "daemon-reload")
	}
	if meta.ContainerName != "" {
		_, _ = d.cfg.Runner.Run(ctx, "podman", "rm", "-f", meta.ContainerName)
	}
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
	out, err := d.cfg.Runner.Run(ctx, "podman", "logs", "--tail", strconv.Itoa(lines), meta.ContainerName)
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimRight(string(out), "\n"), "\n"), nil
}
