package backends

import (
	"fmt"
	"os"
	"strings"

	"github.com/philipota/minicloud/internal/account"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/runtime/k3s"
	"github.com/philipota/minicloud/internal/runtime/local"
)

const (
	LocalSystemdPodman = "local-systemd-podman"
	K3s                = "k3s"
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
	KubectlBin     string
	Kubeconfig     string
	K3sNamespace   string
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
	switch name {
	case LocalSystemdPodman, K3s:
		return name, nil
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
			OwnerUser: opts.AppUser, OwnerGroup: opts.AppGroup, Runner: opts.Runner, InternalDomain: opts.InternalDomain,
		})
	case K3s:
		owner, err := account.Resolve(opts.AppUser, opts.AppGroup)
		if err != nil {
			return nil, err
		}
		runner := opts.Runner
		if runner == nil {
			runner = local.OSRunner{}
		}
		namespace := strings.TrimSpace(opts.K3sNamespace)
		if namespace == "" {
			namespace = strings.TrimSpace(os.Getenv("MINICLOUD_K3S_NAMESPACE"))
		}
		kubectlBin := strings.TrimSpace(opts.KubectlBin)
		if kubectlBin == "" {
			kubectlBin = strings.TrimSpace(os.Getenv("MINICLOUD_KUBECTL_BIN"))
		}
		if kubectlBin == "" {
			kubectlBin = "kubectl"
		}
		kubeconfig := strings.TrimSpace(opts.Kubeconfig)
		if kubeconfig == "" {
			kubeconfig = strings.TrimSpace(os.Getenv("KUBECONFIG"))
		}
		return k3s.New(k3s.Config{
			StateDir: opts.StateDir, Namespace: namespace, KubectlBin: kubectlBin, Kubeconfig: kubeconfig,
			OwnerUID: owner.UID, OwnerGID: owner.GID, InternalDomain: opts.InternalDomain, Runner: runner,
		})
	default:
		return nil, fmt.Errorf("backend d'exécution non implémenté: %s", name)
	}
}
