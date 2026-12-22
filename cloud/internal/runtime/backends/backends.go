package backends

import (
	"fmt"
	"os"
	"strings"

	cloudruntime "github.com/philipota/arp-homelab/cloud/internal/runtime"
	"github.com/philipota/arp-homelab/cloud/internal/runtime/local"
)

const (
	LocalSystemdPodman = "local-systemd-podman"
	K3s                = "k3s"
	DefaultName        = LocalSystemdPodman
)

type Options struct {
	Name       string
	StateDir   string
	AppUser    string
	AppGroup   string
	SystemdDir string
	RuntimeBin string
	Runner     local.Runner
}

func ResolveName(explicit, persisted string) string {
	for _, candidate := range []string{explicit, os.Getenv("MINICLOUD_RUNTIME_BACKEND"), persisted} {
		if v := strings.TrimSpace(candidate); v != "" {
			return v
		}
	}
	return DefaultName
}

func ValidateName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = DefaultName
	}
	switch name {
	case LocalSystemdPodman:
		return name, nil
	case K3s:
		return "", fmt.Errorf("backend d'exécution k3s non implémenté")
	default:
		return "", fmt.Errorf("backend d'exécution inconnu: %q (valeurs admises: %s, %s)", name, LocalSystemdPodman, K3s)
	}
}

func Resolve(explicit, persisted string) (string, error) {
	name := ResolveName(explicit, persisted)
	if p := strings.TrimSpace(persisted); p != "" && name != p {
		return "", fmt.Errorf("changement de backend d'exécution non supporté: %s -> %s", p, name)
	}
	return ValidateName(name)
}

func Open(opts Options) (cloudruntime.Runtime, error) {
	name, err := ValidateName(opts.Name)
	if err != nil {
		return nil, err
	}
	switch name {
	case LocalSystemdPodman:
		return local.New(local.Config{
			StateDir: opts.StateDir, SystemdDir: opts.SystemdDir, RuntimeBin: opts.RuntimeBin,
			OwnerUser: opts.AppUser, OwnerGroup: opts.AppGroup, Runner: opts.Runner,
		})
	default:
		return nil, fmt.Errorf("backend d'exécution non implémenté: %s", name)
	}
}
