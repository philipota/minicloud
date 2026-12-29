package backends

import (
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/runtime/local"
)

const (
	LocalSystemdPodman = "local-systemd-podman"
	DefaultName        = LocalSystemdPodman
)

type Options struct {
	StateDir       string
	AppUser        string
	AppGroup       string
	SystemdDir     string
	RuntimeBin     string
	SidecarBin     string
	InternalDomain string
	Runner         local.Runner
}

func Open(opts Options) (cloudruntime.Runtime, error) {
	return local.New(local.Config{
		StateDir: opts.StateDir, SystemdDir: opts.SystemdDir, RuntimeBin: opts.RuntimeBin,
		SidecarBin: opts.SidecarBin,
		OwnerUser:  opts.AppUser, OwnerGroup: opts.AppGroup, Runner: opts.Runner, InternalDomain: opts.InternalDomain,
	})
}
