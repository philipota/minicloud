package local

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	cloudruntime "github.com/philipota/arp-homelab/cloud/internal/runtime"
)

type unitConfig struct {
	PodmanBin string
	Spec      cloudruntime.ServiceSpec
	Rootless  bool
	SELinux   bool
	UID       int
	GID       int
	HostPorts map[string]int
	EnvFile   string
	FilesDir  string
	DataDir   string
	Secrets   []plannedSecret
}

func systemdArg(value string) (string, error) {
	if strings.ContainsAny(value, "\r\n\x00") {
		return "", fmt.Errorf("valeur systemd invalide: %q", value)
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("caractère de contrôle interdit dans %q", value)
		}
	}
	escaped := strings.ReplaceAll(value, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	escaped = strings.ReplaceAll(escaped, "%", "%%")
	escaped = strings.ReplaceAll(escaped, "$", "$$")
	if value == "" {
		return `""`, nil
	}
	if strings.ContainsAny(value, " \t\"'\\") {
		return `"` + escaped + `"`, nil
	}
	return escaped, nil
}

func sanitizeDescription(value string) string {
	var b strings.Builder
	for _, r := range value {
		if r == '\r' || r == '\n' || r == '\t' || r < 0x20 || r == 0x7f {
			b.WriteByte(' ')
			continue
		}
		if r == '%' {
			b.WriteString("%%")
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "MiniCloud container"
	}
	return out
}

func quoteArgs(args []string) ([]string, error) {
	out := make([]string, 0, len(args))
	for _, arg := range args {
		q, err := systemdArg(arg)
		if err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, nil
}

func renderUnit(cfg unitConfig) (string, error) {
	if err := validateLocalSpec(cfg.Spec); err != nil {
		return "", err
	}
	if strings.TrimSpace(cfg.PodmanBin) == "" {
		return "", fmt.Errorf("binaire podman requis")
	}
	bin, err := systemdArg(cfg.PodmanBin)
	if err != nil {
		return "", err
	}
	uidName := containerName(cfg.Spec.ResourceUID)
	args := []string{
		"run", "--rm", "--replace", "--name", uidName,
		"--label", "minicloud.resource=" + cfg.Spec.ResourceUID,
		"--pull=missing", "--cap-drop=ALL",
	}
	for _, capability := range cfg.Spec.Capabilities {
		args = append(args, "--cap-add", strings.TrimPrefix(strings.TrimSpace(capability), "CAP_"))
	}
	args = append(args, "--user", fmt.Sprintf("%d:%d", cfg.UID, cfg.GID))
	if cfg.Rootless {
		args = append(args, "--userns=keep-id:uid="+strconv.Itoa(cfg.UID)+",gid="+strconv.Itoa(cfg.GID))
	}
	if cfg.Spec.MemoryMB > 0 {
		args = append(args, "--memory", strconv.Itoa(cfg.Spec.MemoryMB)+"m")
	}
	if cfg.Spec.CPUMillicores > 0 {
		args = append(args, "--cpus", strconv.FormatFloat(float64(cfg.Spec.CPUMillicores)/1000, 'f', 3, 64))
	}
	if cfg.Spec.HostNetwork {
		args = append(args, "--network", "host")
	} else {
		for _, p := range cfg.Spec.Ports {
			hostPort := cfg.HostPorts[p.Name]
			if hostPort <= 0 {
				return "", fmt.Errorf("port hôte manquant pour %q", p.Name)
			}
			proto := strings.ToLower(strings.TrimSpace(p.Protocol))
			if proto == "" {
				proto = "tcp"
			}
			args = append(args, "--publish", fmt.Sprintf("127.0.0.1:%d:%d/%s", hostPort, p.ContainerPort, proto))
		}
	}
	if cfg.EnvFile != "" {
		args = append(args, "--env-file", cfg.EnvFile)
	}
	for _, secret := range cfg.Secrets {
		var value string
		switch secret.Kind {
		case "env":
			value = fmt.Sprintf("%s,type=env,target=%s", secret.Name, secret.Target)
		case "file":
			value = fmt.Sprintf("%s,type=mount,target=%s,uid=%d,gid=%d,mode=%04o", secret.Name, secret.Target, cfg.UID, cfg.GID, secret.Mode)
		default:
			return "", fmt.Errorf("type de secret inconnu: %q", secret.Kind)
		}
		args = append(args, "--secret", value)
	}
	if cfg.Spec.WorkingDir != "" {
		args = append(args, "--workdir", cfg.Spec.WorkingDir)
	}
	for i, f := range cfg.Spec.Files {
		if f.Secret {
			continue
		}
		opt := "ro"
		if cfg.SELinux {
			opt += ",Z"
		}
		src := filepath.Join(cfg.FilesDir, strconv.Itoa(i))
		args = append(args, "--volume", src+":"+f.Path+":"+opt)
	}
	for _, v := range cfg.Spec.Volumes {
		opt := "rw"
		if cfg.SELinux {
			opt += ",Z"
		}
		src := filepath.Join(cfg.DataDir, v.Name)
		args = append(args, "--volume", src+":"+v.ContainerPath+":"+opt)
	}
	if len(cfg.Spec.Command) > 0 {
		args = append(args, "--entrypoint", cfg.Spec.Command[0])
	}
	args = append(args, cfg.Spec.Image)
	if len(cfg.Spec.Command) > 0 {
		args = append(args, cfg.Spec.Command[1:]...)
	}
	args = append(args, cfg.Spec.Args...)

	quoted, err := quoteArgs(args)
	if err != nil {
		return "", err
	}
	installTarget := "multi-user.target"
	if cfg.Rootless {
		installTarget = "default.target"
	}
	unit := fmt.Sprintf(`[Unit]
Description=MiniCloud container %s (%s)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s %s
ExecStop=-%s stop --time 10 %s
ExecStopPost=-%s rm -f %s
Restart=always
RestartSec=2s
KillMode=mixed
TimeoutStopSec=30

[Install]
WantedBy=%s
`, sanitizeDescription(cfg.Spec.Name), cfg.Spec.ResourceUID, bin, strings.Join(quoted, " "), bin, uidName, bin, uidName, installTarget)
	return unit, nil
}
