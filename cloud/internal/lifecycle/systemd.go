package lifecycle

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/philipota/arp-homelab/cloud/internal/database"
)

func RenderSystemdUnit(prefix, stateDir string) string {
	return RenderSystemdUnitWithDatabase(prefix, stateDir, "")
}

func RenderSystemdUnitWithDatabase(prefix, stateDir, databaseMode string) string {
	bin := filepath.Join(prefix, "current", "bin", "cloudd")
	deps := "After=network.target\n"
	if unit := database.ManagedUnitForMode(databaseMode); unit != "" {
		deps = "After=network.target " + unit + "\nRequires=" + unit + "\n"
	}
	return fmt.Sprintf(`[Unit]
Description=MiniCloud control plane
%s
[Service]
ExecStart=%s --state-dir %s
Restart=always
KillMode=mixed

[Install]
WantedBy=multi-user.target
`, deps, bin, stateDir)
}

func WriteSystemdUnit(dir, prefix, stateDir string) (string, error) {
	return WriteSystemdUnitWithDatabase(dir, prefix, stateDir, "")
}

func WriteSystemdUnitWithDatabase(dir, prefix, stateDir, databaseMode string) (string, error) {
	if dir == "" {
		dir = "/etc/systemd/system"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "minicloud.service")
	if err := os.WriteFile(path, []byte(RenderSystemdUnitWithDatabase(prefix, stateDir, databaseMode)), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

func systemctl(ctx context.Context, runner Runner, args ...string) error {
	if runner == nil {
		runner = OSRunner{}
	}
	out, err := runner.Run(ctx, "systemctl", args...)
	if err != nil {
		return fmt.Errorf("systemctl %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

var _ = exec.Command
