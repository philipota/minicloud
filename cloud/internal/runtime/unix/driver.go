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
	Preparer   ImagePreparer
}

type Driver struct {
	cfg   Config
	owner account.Owner
	ports *PortAllocator
}

type resourceMeta struct {
	UID    string         `json:"uid"`
	Name   string         `json:"name"`
	Image  string         `json:"image"`
	Unit   string         `json:"unit"`
	Ports  map[string]int `json:"ports"`
	RootFS string         `json:"rootfs"`
}

var uidRE = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

func New(cfg Config) (*Driver, error) {
	if strings.TrimSpace(cfg.StateDir) == "" {
		return nil, errors.New("state dir required")
	}
	if cfg.RuntimeBin == "" {
		cfg.RuntimeBin = "crun"
	}
	if cfg.Runner == nil {
		cfg.Runner = OSRunner{}
	}
	if cfg.Preparer == nil {
		cfg.Preparer = RegistryPreparer{}
	}
	if cfg.SystemdDir == "" {
		cfg.SystemdDir = "/etc/systemd/system"
	}
	owner, err := account.Resolve(cfg.OwnerUser, cfg.OwnerGroup)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(cfg.StateDir, "resources"), 0o700); err != nil {
		return nil, err
	}
	return &Driver{cfg: cfg, owner: owner, ports: NewPortAllocator(filepath.Join(cfg.StateDir, "ports.json"))}, nil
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

func ociCommand(spec cloudruntime.ServiceSpec) []string {
	if len(spec.Command) > 0 {
		args := append([]string{spec.Command[0]}, spec.Command[1:]...)
		args = append(args, spec.Args...)
		return args
	}
	if len(spec.Args) > 0 {
		return spec.Args
	}
	return []string{"/bin/sh"}
}

func (d *Driver) Ensure(ctx context.Context, spec cloudruntime.ServiceSpec) (cloudruntime.ObservedState, error) {
	resDir, err := d.resourceDir(spec.ResourceUID)
	if err != nil {
		return cloudruntime.ObservedState{}, err
	}
	bundle := filepath.Join(resDir, "bundle")
	rootfs := filepath.Join(resDir, "rootfs")
	secretDir := filepath.Join(resDir, "secrets")
	dataDir := filepath.Join(resDir, "data")
	for _, dir := range []string{resDir, bundle, secretDir, dataDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	}
	// Les fichiers créés par les conteneurs appartiennent au compte
	// configuré. resDir doit rester traversable par ce compte ; le rootfs
	// reste root-owned (lecture seule pour le processus conteneur).
	for _, dir := range []string{resDir, secretDir, dataDir} {
		if err := os.Chown(dir, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	}
	if _, err := os.Stat(rootfs); os.IsNotExist(err) {
		if err := d.cfg.Preparer.Prepare(ctx, spec.Image, rootfs); err != nil {
			return cloudruntime.ObservedState{}, fmt.Errorf("préparation image: %w", err)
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
	filesDir := filepath.Join(resDir, "files")
	_ = os.RemoveAll(filesDir)
	if len(spec.Files) > 0 {
		if err := os.MkdirAll(filesDir, 0o700); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chown(filesDir, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
	}
	mounts := []map[string]any{}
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
		src := filepath.Join(filesDir, fmt.Sprintf("%d", i))
		if err := writeFileMode(src, []byte(f.Content), mode); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := os.Chown(src, d.owner.UID, d.owner.GID); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		mounts = append(mounts, map[string]any{"destination": f.Path, "type": "bind", "source": src, "options": []string{"rbind", "ro"}})
	}
	for _, v := range spec.Volumes {
		src := filepath.Join(dataDir, v.Name)
		if err := os.MkdirAll(src, 0o700); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		if err := account.EnsureOwned(src, d.owner); err != nil {
			return cloudruntime.ObservedState{}, err
		}
		mounts = append(mounts, map[string]any{"destination": v.ContainerPath, "type": "bind", "source": src, "options": []string{"rbind", "rw"}})
	}
	uid, gid := d.owner.UID, d.owner.GID
	if spec.User != "" {
		parts := strings.SplitN(spec.User, ":", 2)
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
	}
	cwd := spec.WorkingDir
	if cwd == "" {
		cwd = "/"
	}
	namespaces := []map[string]string{{"type": "pid"}, {"type": "ipc"}, {"type": "uts"}, {"type": "mount"}}
	if !spec.HostNetwork {
		namespaces = append(namespaces, map[string]string{"type": "network"})
	}
	caps := append([]string{}, spec.Capabilities...)
	if caps == nil {
		caps = []string{}
	}
	config := map[string]any{
		"ociVersion": "1.0.2",
		"process": map[string]any{
			"terminal": false, "user": map[string]any{"uid": uid, "gid": gid},
			"args": ociCommand(spec), "env": sortedEnv(spec.Env, spec.SecretEnv), "cwd": cwd,
			"capabilities": map[string]any{"bounding": caps, "effective": caps, "inheritable": caps, "permitted": caps, "ambient": caps},
		},
		"root":     map[string]any{"path": "rootfs", "readonly": false},
		"hostname": spec.Name,
		"mounts": append([]map[string]any{
			{"destination": "/proc", "type": "proc", "source": "proc"},
			{"destination": "/dev", "type": "tmpfs", "source": "tmpfs", "options": []string{"nosuid", "strictatime", "mode=755"}},
		}, mounts...),
		"linux": map[string]any{
			"namespaces":  namespaces,
			"resources":   map[string]any{"memory": map[string]any{"limit": spec.MemoryMB * 1024 * 1024}, "cpu": map[string]any{"quota": int64(spec.CPUMillicores) * 1000, "period": 100000}},
			"cgroupsPath": "minicloud/" + spec.ResourceUID,
		},
	}
	cfgRaw, _ := json.MarshalIndent(config, "", "  ")
	cfgPath := filepath.Join(bundle, "config.json")
	if err := writeFileMode(cfgPath, cfgRaw, 0o600); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	unitPath := filepath.Join(d.cfg.SystemdDir, "minicloud-"+spec.ResourceUID+".service")
	unit := fmt.Sprintf(`[Unit]
Description=Mini Cloud resource %s (%s)
After=network.target

[Service]
ExecStart=%s run --bundle %s %s
Slice=minicloud.slice
Restart=always
KillMode=mixed

[Install]
WantedBy=multi-user.target
`, spec.Name, spec.ResourceUID, d.cfg.RuntimeBin, bundle, spec.ResourceUID)
	if err := os.MkdirAll(d.cfg.SystemdDir, 0o755); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	if err := writeFileMode(unitPath, []byte(unit), 0o644); err != nil {
		return cloudruntime.ObservedState{}, err
	}
	meta := resourceMeta{UID: spec.ResourceUID, Name: spec.Name, Image: spec.Image, Unit: unitPath, Ports: hostPorts, RootFS: rootfs}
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
	return cloudruntime.ObservedState{Running: true, HostPorts: hostPorts, Unit: unitPath, RootFS: rootfs}, nil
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
	return meta, resDir, nil
}

func (d *Driver) Observe(ctx context.Context, resourceUID string) (cloudruntime.ObservedState, error) {
	meta, resDir, err := d.loadMeta(resourceUID)
	if errors.Is(err, os.ErrNotExist) {
		return cloudruntime.ObservedState{Running: false}, nil
	}
	if err != nil {
		return cloudruntime.ObservedState{}, err
	}
	out, _ := d.cfg.Runner.Run(ctx, "systemctl", "is-active", filepath.Base(meta.Unit))
	active := strings.TrimSpace(string(out)) == "active"
	return cloudruntime.ObservedState{Running: active, HostPorts: meta.Ports, Unit: meta.Unit, RootFS: filepath.Join(resDir, "rootfs")}, nil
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
	out, err := d.cfg.Runner.Run(ctx, "journalctl", "-u", filepath.Base(meta.Unit), "-n", fmt.Sprint(lines), "--no-pager", "-o", "short-iso")
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(string(out))
	if text == "" {
		return []string{}, nil
	}
	return strings.Split(text, "\n"), nil
}
