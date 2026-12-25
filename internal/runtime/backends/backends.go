package backends

import (
	"fmt"
	"os"
	"strings"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/runtime/local"
)

const (
	LocalSystemdPodman = "local-systemd-podman"
	DefaultName        = LocalSystemdPodman
)

type Options struct {
	Name           string
	StateDir       string
	AppUser        string
	AppGroup       string
	SystemdDir     string
	RuntimeBin     string
	InternalDomain string
	Runner         local.Runner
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
	if name != LocalSystemdPodman {
		return "", fmt.Errorf("backend d'exécution non supporté: %q (seul %s est supporté)", name, LocalSystemdPodman)
	}
	return name, nil
}

func Resolve(explicit, persisted string) (string, error) {
	name := ResolveName(explicit, persisted)
	if p := strings.TrimSpace(persisted); p != "" && name != p {
		return "", fmt.Errorf("changement de backend d'exécution non supporté: %s -> %s", p, name)
	}
	return ValidateName(name)
}

func Open(opts Options) (cloudruntime.Runtime, error) {
	if _, err := ValidateName(opts.Name); err != nil {
		return nil, err
	}
	return local.New(local.Config{
		StateDir: opts.StateDir, SystemdDir: opts.SystemdDir, RuntimeBin: opts.RuntimeBin,
		OwnerUser: opts.AppUser, OwnerGroup: opts.AppGroup, Runner: opts.Runner, InternalDomain: opts.InternalDomain,
	})
}
