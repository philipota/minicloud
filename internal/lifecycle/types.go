package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type Runner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

type OSRunner struct{}

func (OSRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

type InstallConfig struct {
	Prefix                         string   `json:"prefix"`
	StateDir                       string   `json:"stateDir"`
	Listen                         string   `json:"listen"`
	PublicURL                      string   `json:"publicUrl"`
	SystemdDir                     string   `json:"systemdDir"`
	AdminEmail                     string   `json:"adminEmail,omitempty"`
	NoSystemd                      bool     `json:"noSystemd,omitempty"`
	Rootless                       bool     `json:"rootless,omitempty"`
	DNSListen                      string   `json:"dnsListen,omitempty"`
	IngressHTTPListen              string   `json:"ingressHttpListen,omitempty"`
	IngressHTTPSListen             string   `json:"ingressHttpsListen,omitempty"`
	ACMEEmail                      string   `json:"acmeEmail,omitempty"`
	TLSCertFile                    string   `json:"tlsCertFile,omitempty"`
	TLSKeyFile                     string   `json:"tlsKeyFile,omitempty"`
	PublicIP                       string   `json:"publicIp,omitempty"`
	InternalDomain                 string   `json:"internalDomain,omitempty"`
	PublicIPResolvers              []string `json:"publicIpResolvers,omitempty"`
	DDNSIntervalSeconds            int      `json:"ddnsIntervalSeconds,omitempty"`
	OVHDynHostEndpoint             string   `json:"ovhDynHostEndpoint,omitempty"`
	OVHDynHostHostname             string   `json:"ovhDynHostHostname,omitempty"`
	OVHDynHostLogin                string   `json:"ovhDynHostLogin,omitempty"`
	OVHDynHostPasswordFile         string   `json:"ovhDynHostPasswordFile,omitempty"`
	OVHAPIEndpoint                 string   `json:"ovhApiEndpoint,omitempty"`
	OVHAPIZone                     string   `json:"ovhApiZone,omitempty"`
	OVHAPISubDomain                string   `json:"ovhApiSubDomain,omitempty"`
	OVHAPIApplicationKey           string   `json:"ovhApiApplicationKey,omitempty"`
	OVHAPIApplicationSecretFile    string   `json:"ovhApiApplicationSecretFile,omitempty"`
	OVHAPIConsumerKeyFile          string   `json:"ovhApiConsumerKeyFile,omitempty"`
	DNSProvidersFile               string   `json:"dnsProvidersFile,omitempty"`
	DatabaseMode                   string   `json:"databaseMode,omitempty"`
	DatabaseDSNFile                string   `json:"databaseDsnFile,omitempty"`
	AppUser                        string   `json:"appUser,omitempty"`
	AppGroup                       string   `json:"appGroup,omitempty"`
	EdgeEnabled                    bool     `json:"edgeEnabled,omitempty"`
	EdgeImage                      string   `json:"edgeImage,omitempty"`
	EdgeHTTPPort                   int      `json:"edgeHttpPort,omitempty"`
	EdgeHTTPSPort                  int      `json:"edgeHttpsPort,omitempty"`
	EdgeMQTTTLSPort                int      `json:"edgeMqttTlsPort,omitempty"`
	TLSTermination                 string   `json:"tlsTermination,omitempty"`
	AllowPlatformDomainOverlap     bool     `json:"allowPlatformDomainOverlap,omitempty"`
	EdgeTrustedProxies             []string `json:"edgeTrustedProxies,omitempty"`
	EdgeAdminEmail                 string   `json:"edgeAdminEmail,omitempty"`
	EdgePreviousIngressHTTPListen  string   `json:"edgePreviousIngressHttpListen,omitempty"`
	EdgePreviousIngressHTTPSListen string   `json:"edgePreviousIngressHttpsListen,omitempty"`
	Version                        string   `json:"version"`
	InstalledAt                    string   `json:"installedAt,omitempty"`
	UpdatedAt                      string   `json:"updatedAt,omitempty"`
}

type Status struct {
	Prefix        string        `json:"prefix"`
	Current       string        `json:"current,omitempty"`
	Previous      string        `json:"previous,omitempty"`
	Config        InstallConfig `json:"config"`
	ServiceState  string        `json:"serviceState,omitempty"`
	DatabaseState string        `json:"databaseState,omitempty"`
	Healthy       *bool         `json:"healthy,omitempty"`
	HealthURL     string        `json:"healthUrl,omitempty"`
	Backups       []string      `json:"backups,omitempty"`
	SetupToken    string        `json:"setupToken,omitempty"`
}

func LoadInstallConfig(prefix string) (InstallConfig, error) {
	raw, err := os.ReadFile(filepath.Join(prefix, "install.json"))
	if err != nil {
		return InstallConfig{}, err
	}
	var cfg InstallConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return InstallConfig{}, err
	}
	if cfg.Prefix == "" {
		cfg.Prefix = prefix
	}
	return cfg, nil
}

func SaveInstallConfig(cfg InstallConfig) error {
	if cfg.Prefix == "" {
		return errors.New("prefix requis")
	}
	if err := os.MkdirAll(cfg.Prefix, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(cfg.Prefix, "install.json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func nowStamp() string { return time.Now().UTC().Format("20060102T150405Z") }
