package edge

import (
	"strings"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

const (
	// DefaultCorvusImage is pinned to the 1.12.2 release tag and its
	// multiplatform OCI index digest (published 2026-12-23).
	DefaultCorvusImageRepository = "ghcr.io/corvus-gateway/gateway"
	DefaultCorvusImageTag        = "1.12.2"
	DefaultCorvusImageDigest     = "sha256:84d97daad8759dbeca34e343d501f727b20b6ed4c04cbe830720389c8a347550"
	DefaultCorvusImage           = DefaultCorvusImageRepository + ":" + DefaultCorvusImageTag + "@" + DefaultCorvusImageDigest
	CorvusResourceUID            = "platform-edge-corvus"
	CorvusAdminListen            = "127.0.0.1:9443"
	CorvusHealthListen           = "127.0.0.1:9200"
)

func DefaultCorvusImagePinned(image string) bool {
	image = strings.TrimSpace(image)
	if image == "" || strings.HasPrefix(image, "-") {
		return false
	}
	at := strings.LastIndex(image, "@")
	if at <= 0 || strings.Contains(image[:at], "@") {
		return false
	}
	digest := strings.TrimSpace(image[at+1:])
	if len(digest) != len("sha256:")+64 || !strings.HasPrefix(digest, "sha256:") {
		return false
	}
	for _, r := range digest[len("sha256:"):] {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

type CorvusRuntimeConfig struct {
	SetupToken    string
	Image         string
	CPUMillicores int
	MemoryMB      int
}

// CorvusContainerSpec returns the hardened platform workload definition for
// the public Corvus gateway. It uses host networking so it can bind public
// 80/443 itself while its admin/health listeners stay on loopback and the
// internal MiniCloud ingress remains on loopback. User and VolumeOwner are
// intentionally left empty so rootful Podman runs Corvus and owns /data with
// the configured application account (app, 1001 by default). A rootful
// --uidmap user namespace would lose CAP_NET_BIND_SERVICE on the host network
// namespace, and rootful keep-id is not supported, so projecting the process to
// the application account directly is the only hardening-compatible option.
func CorvusContainerSpec(cfg CorvusRuntimeConfig) cloudruntime.ServiceSpec {
	image := strings.TrimSpace(cfg.Image)
	if image == "" {
		image = DefaultCorvusImage
	}
	cpu := cfg.CPUMillicores
	if cpu <= 0 {
		cpu = 500
	}
	mem := cfg.MemoryMB
	if mem <= 0 {
		mem = 512
	}
	return cloudruntime.ServiceSpec{
		ResourceUID:            CorvusResourceUID,
		Name:                   "MiniCloud Edge Corvus",
		Image:                  image,
		HostNetwork:            true,
		NativeTLS:              true,
		Capabilities:           []string{"CAP_NET_BIND_SERVICE"},
		ReadOnlyRootFS:         true,
		NoNewPrivileges:        true,
		DisableIdentitySidecar: true,
		Tmpfs:                  []string{"/tmp:size=256m,mode=1777,noexec,nosuid,nodev"},
		CPUMillicores:          cpu,
		MemoryMB:               mem,
		Ports: []cloudruntime.Port{
			{Name: "http", ContainerPort: 80, HostPort: 80, Protocol: "tcp", BindAddress: "0.0.0.0"},
			{Name: "https", ContainerPort: 443, HostPort: 443, Protocol: "tcp", BindAddress: "0.0.0.0"},
			{Name: "https-udp", ContainerPort: 443, HostPort: 443, Protocol: "udp", BindAddress: "0.0.0.0"},
			{Name: "admin", ContainerPort: 9443, HostPort: 9443, Protocol: "tcp", BindAddress: "127.0.0.1"},
		},
		Volumes: []cloudruntime.Volume{{Name: "data", ContainerPath: "/data"}},
		Files: []cloudruntime.FileMount{{
			Path: "/tmp/corvus_setup_token", Content: cfg.SetupToken, Mode: 0o600, Secret: true,
		}},
		Env: map[string]string{
			"CORVUS_SETUP_TOKEN_FILE": "/tmp/corvus_setup_token",
			"CORVUS_ADMIN_LISTEN":     CorvusAdminListen,
			"CORVUS_HEALTH_LISTEN":    CorvusHealthListen,
			"CORVUS_ADMIN_HOSTS":      "localhost,127.0.0.1",
			"CORVUS_UPDATE_CHECK":     "false",
		},
	}
}
