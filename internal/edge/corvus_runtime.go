package edge

import (
	"strings"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

const (
	// DefaultCorvusImage is pinned to the audited 1.12.2 release line.
	DefaultCorvusImage = "ghcr.io/corvus-gateway/gateway:1.12.2"
	CorvusResourceUID  = "platform-edge-corvus"
	CorvusAdminListen  = "127.0.0.1:9443"
	CorvusHealthListen = "127.0.0.1:9200"
)

func DefaultCorvusImagePinned(image string) bool {
	image = strings.TrimSpace(image)
	if image == "" || strings.Contains(image, "@sha256:") {
		return strings.Contains(image, "@sha256:") && !strings.HasSuffix(image, "@sha256:")
	}
	slash := strings.LastIndex(image, "/")
	colon := strings.LastIndex(image, ":")
	if colon <= slash {
		return false
	}
	tag := strings.TrimSpace(image[colon+1:])
	return tag != "" && !strings.EqualFold(tag, "latest")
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
// internal MiniCloud ingress remains on loopback.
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
		User:                   "10001:10001",
		Capabilities:           []string{"CAP_NET_BIND_SERVICE"},
		VolumeOwner:            "10001:10001",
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
