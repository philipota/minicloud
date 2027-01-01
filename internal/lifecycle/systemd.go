package lifecycle

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/philipota/minicloud/internal/database"
)

func RenderSystemdUnit(prefix, stateDir string) string {
	return RenderSystemdUnitWithDatabase(prefix, stateDir, "")
}

func RenderSystemdUnitWithDatabase(prefix, stateDir, databaseMode string) string {
	return RenderSystemdUnitFor(prefix, stateDir, databaseMode, false)
}

// RenderSystemdUnitFor renders the control-plane unit. Rootless installs use
// the user systemd manager (WantedBy=default.target); the service is kept
// alive without an interactive login by loginctl enable-linger.
func RenderSystemdUnitFor(prefix, stateDir, databaseMode string, rootless bool) string {
	bin := filepath.Join(prefix, "current", "bin", "minicloudd")
	deps := "After=network.target\n"
	if unit := database.ManagedUnitForMode(databaseMode); unit != "" {
		deps = "After=network.target " + unit + "\nRequires=" + unit + "\n"
	}
	target := "multi-user.target"
	if rootless {
		target = "default.target"
	}
	return fmt.Sprintf(`[Unit]
Description=MiniCloud control plane
%sStartLimitIntervalSec=0

[Service]
ExecStart=%s --state-dir %s
Restart=always
RestartSec=5s
KillMode=mixed

[Install]
WantedBy=%s
`, deps, bin, stateDir, target)
}

func WriteSystemdUnit(dir, prefix, stateDir string) (string, error) {
	return WriteSystemdUnitWithDatabase(dir, prefix, stateDir, "")
}

func WriteSystemdUnitWithDatabase(dir, prefix, stateDir, databaseMode string) (string, error) {
	return WriteSystemdUnitFor(dir, prefix, stateDir, databaseMode, false)
}

func WriteSystemdUnitFor(dir, prefix, stateDir, databaseMode string, rootless bool) (string, error) {
	if dir == "" {
		if rootless {
			base, err := os.UserConfigDir()
			if err != nil {
				return "", err
			}
			dir = filepath.Join(base, "systemd", "user")
		} else {
			dir = "/etc/systemd/system"
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "minicloudd.service")
	if err := os.WriteFile(path, []byte(RenderSystemdUnitFor(prefix, stateDir, databaseMode, rootless)), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

func systemctl(ctx context.Context, runner Runner, args ...string) error {
	return systemctlMode(ctx, runner, false, args...)
}

func systemctlMode(ctx context.Context, runner Runner, rootless bool, args ...string) error {
	if runner == nil {
		runner = OSRunner{}
	}
	if rootless {
		args = append([]string{"--user"}, args...)
	}
	out, err := runner.Run(ctx, "systemctl", args...)
	if err != nil {
		return fmt.Errorf("systemctl %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// enableLinger keeps the user systemd manager and all its services running
// without an interactive login session. For a non-root install it enables
// linger for the current application account (self-service); root installs
// remain system units and do not call it.
func enableLinger(ctx context.Context, runner Runner, user string) error {
	if runner == nil {
		runner = OSRunner{}
	}
	user = strings.TrimSpace(user)
	if user == "" {
		user = strings.TrimSpace(os.Getenv("USER"))
	}
	if user == "" {
		return fmt.Errorf("loginctl enable-linger: compte utilisateur inconnu")
	}
	out, err := runner.Run(ctx, "loginctl", "enable-linger", user)
	if err != nil {
		return fmt.Errorf("systemd rootless: loginctl enable-linger %s: %w: %s", user, err, strings.TrimSpace(string(out)))
	}
	return nil
}

var _ = exec.Command
