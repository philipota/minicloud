package bootstrap

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/philipota/arp-homelab/cloud/internal/audit"
	"github.com/philipota/arp-homelab/cloud/internal/auth"
	"github.com/philipota/arp-homelab/cloud/internal/catalog"
	"github.com/philipota/arp-homelab/cloud/internal/controller"
	"github.com/philipota/arp-homelab/cloud/internal/mfa"
	"github.com/philipota/arp-homelab/cloud/internal/operations"
	"github.com/philipota/arp-homelab/cloud/internal/providers"
	"github.com/philipota/arp-homelab/cloud/internal/quota"
	"github.com/philipota/arp-homelab/cloud/internal/resources"
	cloudruntime "github.com/philipota/arp-homelab/cloud/internal/runtime/unix"
	"github.com/philipota/arp-homelab/cloud/internal/secrets"
	"github.com/philipota/arp-homelab/cloud/internal/server"
	"github.com/philipota/arp-homelab/cloud/internal/settings"
	"github.com/philipota/arp-homelab/cloud/internal/store"
	"github.com/philipota/arp-homelab/cloud/internal/transit"
	"github.com/philipota/arp-homelab/cloud/internal/vault"
)

type Options struct {
	StateDir, ListenAddr, PublicURL, AdminEmail      string
	Systemd                                          bool
	DNSListen, IngressHTTPListen, IngressHTTPSListen string
	ACMEEmail, TLSCertFile, TLSKeyFile, PublicIP     string
}
type Result struct {
	StateDir, SetupToken, ListenAddr, PublicURL, SystemdUnitPath string
}
type Config struct {
	ListenAddr         string `json:"listenAddr"`
	StateDir           string `json:"stateDir"`
	PublicURL          string `json:"publicUrl"`
	DNSListen          string `json:"dnsListen,omitempty"`
	IngressHTTPListen  string `json:"ingressHttpListen,omitempty"`
	IngressHTTPSListen string `json:"ingressHttpsListen,omitempty"`
	ACMEEmail          string `json:"acmeEmail,omitempty"`
	TLSCertFile        string `json:"tlsCertFile,omitempty"`
	TLSKeyFile         string `json:"tlsKeyFile,omitempty"`
	PublicIP           string `json:"publicIp,omitempty"`
}

func LoadConfig(stateDir string) (Config, error) {
	raw, err := os.ReadFile(filepath.Join(stateDir, "bootstrap.json"))
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, err
	}
	if strings.TrimSpace(cfg.ListenAddr) == "" {
		cfg.ListenAddr = "127.0.0.1:8443"
	}
	if strings.TrimSpace(cfg.StateDir) == "" {
		cfg.StateDir = stateDir
	}
	return cfg, nil
}

func dirs(stateDir string) error { return os.MkdirAll(filepath.Join(stateDir, "resources"), 0o700) }

func Bootstrap(ctx context.Context, opts Options) (Result, error) {
	if strings.TrimSpace(opts.StateDir) == "" {
		return Result{}, errors.New("state dir required")
	}
	if opts.ListenAddr == "" {
		opts.ListenAddr = "127.0.0.1:8443"
	}
	if opts.PublicURL == "" {
		opts.PublicURL = "https://localhost"
	}
	if err := dirs(opts.StateDir); err != nil {
		return Result{}, err
	}
	if err := os.Chmod(opts.StateDir, 0o700); err != nil {
		return Result{}, err
	}
	if _, err := secrets.LoadOrCreateKey(filepath.Join(opts.StateDir, "secrets.key")); err != nil {
		return Result{}, err
	}
	st, err := store.Open("file:" + filepath.Join(opts.StateDir, "state.db"))
	if err != nil {
		return Result{}, err
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		return Result{}, err
	}
	cfg := Config{
		ListenAddr: opts.ListenAddr, StateDir: opts.StateDir, PublicURL: opts.PublicURL,
		DNSListen: opts.DNSListen, IngressHTTPListen: opts.IngressHTTPListen, IngressHTTPSListen: opts.IngressHTTPSListen,
		ACMEEmail: opts.ACMEEmail, TLSCertFile: opts.TLSCertFile, TLSKeyFile: opts.TLSKeyFile, PublicIP: opts.PublicIP,
	}
	raw, _ := json.MarshalIndent(cfg, "", "  ")
	if err := os.WriteFile(filepath.Join(opts.StateDir, "bootstrap.json"), raw, 0o600); err != nil {
		return Result{}, err
	}
	tokenPath := filepath.Join(opts.StateDir, "setup.token")
	tokenRaw, err := os.ReadFile(tokenPath)
	if err != nil {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			return Result{}, err
		}
		tokenRaw = []byte(base64.RawURLEncoding.EncodeToString(buf))
		if err := os.WriteFile(tokenPath, tokenRaw, 0o600); err != nil {
			return Result{}, err
		}
	}
	res := Result{StateDir: opts.StateDir, SetupToken: string(tokenRaw), ListenAddr: opts.ListenAddr, PublicURL: opts.PublicURL}
	if opts.Systemd {
		path := "/etc/systemd/system/minicloud.service"
		content := fmt.Sprintf("[Unit]\nDescription=Mini Cloud control plane\nAfter=network.target\n[Service]\nExecStart=/usr/local/bin/cloudd --state-dir %s\nRestart=always\n[Install]\nWantedBy=multi-user.target\n", opts.StateDir)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return Result{}, err
		}
		res.SystemdUnitPath = path
	}
	return res, nil
}

func OpenServer(ctx context.Context, stateDir string) (*server.Server, error) {
	cfg, err := LoadConfig(stateDir)
	if err != nil {
		return nil, err
	}
	tokenRaw, err := os.ReadFile(filepath.Join(stateDir, "setup.token"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	key, err := secrets.LoadOrCreateKey(filepath.Join(stateDir, "secrets.key"))
	if err != nil {
		return nil, err
	}
	st, err := store.Open("file:" + filepath.Join(stateDir, "state.db"))
	if err != nil {
		return nil, err
	}
	if err := st.Migrate(ctx); err != nil {
		_ = st.Close()
		return nil, err
	}
	if tenants, err := st.ListTenants(ctx); err == nil {
		for _, t := range tenants {
			_, _ = st.EnsureDefaultSubscription(ctx, t.UID)
			_, _ = st.EnsurePortalClient(ctx, t.UID)
			_, _ = st.EnsureCLIClient(ctx, t.UID)
		}
	}
	secSvc, _ := secrets.NewService(st, key)
	vaultSvc, err := vault.NewService(st, key)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	transitSvc, err := transit.NewService(st, key)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	mfaSvc := mfa.NewService(st, secSvc)
	setSvc := settings.NewService(st, secSvc)
	al := audit.NewLogger(st)
	ops := operations.NewManager(st, al)
	cat := catalog.NewRegistry()
	systemdDir := os.Getenv("MINICLOUD_SYSTEMD_DIR")
	rtDriver, err := cloudruntime.New(cloudruntime.Config{StateDir: stateDir, SystemdDir: systemdDir})
	if err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("runtime unix: %w", err)
	}
	q := quota.NewService(st)
	rsvc := resources.NewService(st, cat, ops, al, q)
	if err := providers.RegisterAll(cat, rsvc, rtDriver, secSvc, st); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("providers: %w", err)
	}
	tokSvc := auth.NewTokenService(st)
	return server.New(server.Config{ListenAddr: cfg.ListenAddr, StateDir: stateDir, PublicURL: cfg.PublicURL, CAFile: os.Getenv("MINICLOUD_CA_FILE")}, server.Deps{Store: st, Settings: setSvc, Secrets: secSvc, Vault: vaultSvc, Transit: transitSvc, MFA: mfaSvc, Audit: al, Auth: &auth.Chain{Tokens: tokSvc}, Tokens: tokSvc, Catalog: cat, Quota: q, Ops: ops, Resources: rsvc, SetupToken: strings.TrimSpace(string(tokenRaw))})
}

// OpenController builds the background auto-administration engine over the
// same state directory. It is safe to run alongside OpenServer (SQLite WAL).
func OpenController(ctx context.Context, stateDir string) (*controller.Engine, error) {
	key, err := secrets.LoadOrCreateKey(filepath.Join(stateDir, "secrets.key"))
	if err != nil {
		return nil, err
	}
	st, err := store.Open("file:" + filepath.Join(stateDir, "state.db"))
	if err != nil {
		return nil, err
	}
	if err := st.Migrate(ctx); err != nil {
		return nil, err
	}
	secSvc, _ := secrets.NewService(st, key)
	setSvc := settings.NewService(st, secSvc)
	al := audit.NewLogger(st)
	ops := operations.NewManager(st, al)
	cat := catalog.NewRegistry()
	rtDriver, err := cloudruntime.New(cloudruntime.Config{StateDir: stateDir, SystemdDir: os.Getenv("MINICLOUD_SYSTEMD_DIR")})
	if err != nil {
		return nil, err
	}
	q := quota.NewService(st)
	rsvc := resources.NewService(st, cat, ops, al, q)
	if err := providers.RegisterAll(cat, rsvc, rtDriver, secSvc, st); err != nil {
		return nil, err
	}
	return controller.New(controller.Deps{Store: st, Settings: setSvc, Audit: al, Ops: ops, Resources: rsvc, Catalog: cat}), nil
}
