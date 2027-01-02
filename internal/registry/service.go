package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/images"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

const (
	PlatformResourceUID = "platform-registry"
	ContainerPort       = 5000
)

type ServiceConfig struct {
	Runtime        cloudruntime.Runtime
	StateDir       string
	Image          string
	PlatformURL    string
	InternalDomain string
}

type Deployment struct {
	ResourceUID string    `json:"resourceUid"`
	HostPort    int       `json:"hostPort"`
	Realm       string    `json:"realm"`
	Service     string    `json:"service"`
	Endpoint    string    `json:"endpoint,omitempty"`
	BaseURL     string    `json:"baseUrl,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt,omitempty"`
}

// EndpointHost returns the canonical hostname clients use in OCI image
// references (registry.<platformHost>). Empty means legacy deployment state.
func (d Deployment) EndpointHost() string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(d.Endpoint)), ".")
}

// EndpointFromPlatformURL derives the canonical registry hostname from the
// platform public URL: https://minicloud.example -> registry.minicloud.example.
func EndpointFromPlatformURL(platformURL string) string {
	raw := strings.TrimSpace(platformURL)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(u.Hostname())), ".")
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || net.ParseIP(host) != nil {
		return ""
	}
	return "registry." + host
}

// PlatformEmbeddedEnabled reports whether the bootstrap should deploy the
// embedded platform registry pod. Production hosts enable it explicitly with
// MINICLOUD_REGISTRY_EMBEDDED=1 so existing deployments/tests are unchanged.
func PlatformEmbeddedEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("MINICLOUD_REGISTRY_EMBEDDED"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// Service manages the platform-native OCI distribution registry pod using the
// existing local runtime. Network/TLS is provided by the standard runtime sidecar.
type Service struct {
	cfg ServiceConfig
}

func NewService(cfg ServiceConfig) (*Service, error) {
	if cfg.Runtime == nil {
		return nil, errors.New("registry: runtime requis")
	}
	if strings.TrimSpace(cfg.StateDir) == "" {
		return nil, errors.New("registry: state dir requis")
	}
	if strings.TrimSpace(cfg.Image) == "" {
		cfg.Image = images.Registry3
	}
	if err := cloudruntime.ValidateImageRef(cfg.Image); err != nil {
		return nil, fmt.Errorf("registry: %w", err)
	}
	if strings.TrimSpace(cfg.PlatformURL) == "" {
		cfg.PlatformURL = "https://minicloud"
	}
	if strings.TrimSpace(cfg.InternalDomain) == "" {
		cfg.InternalDomain = "home.lab"
	}
	return &Service{cfg: cfg}, nil
}

func (s *Service) Realm() string {
	return strings.TrimRight(strings.TrimSpace(s.cfg.PlatformURL), "/") + "/api/v1/registry/token"
}

func (s *Service) ServiceName() string {
	return "registry." + strings.TrimSpace(s.cfg.InternalDomain)
}

func (s *Service) configYAML() string {
	return fmt.Sprintf(`version: 0.1
log:
  level: info
storage:
  filesystem:
    rootdirectory: /var/lib/registry
  delete:
    enabled: true
http:
  addr: :%d
  relativeurls: true
  headers:
    X-Content-Type-Options: [nosniff]
auth:
  token:
    realm: %s
    service: %s
    issuer: minicloud
    rootcertbundle: /etc/distribution/token-signer.crt
`, ContainerPort, s.Realm(), s.ServiceName())
}

func (s *Service) Ensure(ctx context.Context) (Deployment, error) {
	signer, err := LoadOrCreateSigner(filepath.Join(s.cfg.StateDir, "registry"))
	if err != nil {
		return Deployment{}, err
	}
	spec := cloudruntime.ServiceSpec{
		ResourceUID:            PlatformResourceUID,
		Name:                   "registry",
		Tenant:                 "platform",
		ServiceType:            "platform",
		Service:                "registry",
		Instance:               "registry",
		Image:                  s.cfg.Image,
		DisableIdentitySidecar: true,
		Ports:                  []cloudruntime.Port{{Name: "http", ContainerPort: ContainerPort, Protocol: "tcp"}},
		Volumes:                []cloudruntime.Volume{{Name: "data", ContainerPath: "/var/lib/registry"}},
		Files: []cloudruntime.FileMount{
			{Path: "/etc/distribution/config.yml", Content: s.configYAML(), Mode: 0o644},
			{Path: "/etc/distribution/token-signer.crt", Content: string(signer.CertPEM), Mode: 0o644},
		},
		CPUMillicores: 100,
		MemoryMB:      128,
	}
	obs, err := s.cfg.Runtime.Ensure(ctx, spec)
	if err != nil {
		return Deployment{}, err
	}
	hostPort := obs.HostPorts["http"]
	if hostPort <= 0 {
		return Deployment{}, errors.New("registry: port hôte indisponible")
	}
	deployment := Deployment{
		ResourceUID: PlatformResourceUID,
		HostPort:    hostPort,
		Realm:       s.Realm(),
		Service:     s.ServiceName(),
		Endpoint:    EndpointFromPlatformURL(s.cfg.PlatformURL),
		BaseURL:     fmt.Sprintf("https://127.0.0.1:%d", hostPort),
		UpdatedAt:   time.Now().UTC(),
	}
	if err := writeDeployment(s.cfg.StateDir, deployment); err != nil {
		return Deployment{}, err
	}
	return deployment, nil
}

func deploymentStatePath(stateDir string) string {
	return filepath.Join(strings.TrimSpace(stateDir), "platform-registry.json")
}

func writeDeployment(stateDir string, deployment Deployment) error {
	raw, err := json.MarshalIndent(deployment, "", "  ")
	if err != nil {
		return err
	}
	path := deploymentStatePath(stateDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// LoadDeployment reads the persisted endpoint of the embedded registry pod.
func LoadDeployment(stateDir string) (Deployment, error) {
	raw, err := os.ReadFile(deploymentStatePath(stateDir))
	if err != nil {
		return Deployment{}, err
	}
	var deployment Deployment
	if err := json.Unmarshal(raw, &deployment); err != nil {
		return Deployment{}, err
	}
	if strings.TrimSpace(deployment.BaseURL) == "" || strings.TrimSpace(deployment.Service) == "" {
		return Deployment{}, errors.New("registry: déploiement incomplet")
	}
	return deployment, nil
}

func (s *Service) Observe(ctx context.Context) (bool, error) {
	obs, err := s.cfg.Runtime.Observe(ctx, PlatformResourceUID)
	if err != nil {
		return false, err
	}
	return obs.Running, nil
}
