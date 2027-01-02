package lifecycle

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/bootstrap"
	"github.com/philipota/minicloud/internal/database"
	"github.com/philipota/minicloud/internal/edge"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/runtime/backends"
)

type InstallOptions struct {
	Prefix                      string
	StateDir                    string
	Listen                      string
	PublicURL                   string
	AdminEmail                  string
	SystemdDir                  string
	DNSListen                   string
	IngressHTTPListen           string
	IngressHTTPSListen          string
	ACMEEmail                   string
	TLSCertFile                 string
	TLSKeyFile                  string
	PublicIP                    string
	InternalDomain              string
	PublicIPResolvers           []string
	DDNSIntervalSeconds         int
	OVHDynHostEndpoint          string
	OVHDynHostHostname          string
	OVHDynHostLogin             string
	OVHDynHostPasswordFile      string
	OVHAPIEndpoint              string
	OVHAPIZone                  string
	OVHAPISubDomain             string
	OVHAPIApplicationKey        string
	OVHAPIApplicationSecretFile string
	OVHAPIConsumerKeyFile       string
	DNSProvidersFile            string
	Archive                     string
	SHA256                      string
	GitHubRepo                  string
	Version                     string
	NoSystemd                   bool
	Rootless                    bool
	NoStart                     bool
	DryRun                      bool
	Update                      bool
	RestoreState                bool
	Yes                         bool
	DatabaseMode                string
	DatabaseDSN                 string
	DatabaseDSNFile             string
	AppUser                     string
	AppGroup                    string
	NoEdge                      bool
	EdgeImage                   string
	EdgeHTTPPort                int
	EdgeHTTPSPort               int
	EdgeMQTTTLSPort             int
	TLSTermination              string
	AllowPlatformDomainOverlap  bool
	EdgeTrustedProxies          []string
	EdgeAdminEmail              string
}

type Manager struct {
	Runner         Runner
	HTTP           *http.Client
	HealthCheck    func(ctx context.Context, listen string) error
	EdgeReadyCheck func(ctx context.Context, stateDir string) error
	Now            func() time.Time
	Out            io.Writer
	HealthTries    int
	HealthDelay    time.Duration
}

func NewManager() *Manager {
	return &Manager{Runner: OSRunner{}, HTTP: defaultHTTP(), Out: io.Discard, Now: time.Now}
}

func (m *Manager) runner() Runner {
	if m != nil && m.Runner != nil {
		return m.Runner
	}
	return OSRunner{}
}

func (m *Manager) httpClient() *http.Client {
	if m != nil && m.HTTP != nil {
		return m.HTTP
	}
	return defaultHTTP()
}

func (m *Manager) checkHealth(ctx context.Context, listen string) error {
	return m.checkHealthWithDefault(ctx, listen, 20)
}

// checkHealthStartup allows enough time for minicloudd startup to reconfigure
// or redeploy embedded shared-service pods (Chat/Meet/VPN) before its health
// endpoint listens. Used by transactional updates, not for quick Status probes.
func (m *Manager) checkHealthStartup(ctx context.Context, listen string) error {
	return m.checkHealthWithDefault(ctx, listen, 240)
}

func (m *Manager) checkHealthWithDefault(ctx context.Context, listen string, defaultTries int) error {
	if m != nil && m.HealthCheck != nil {
		return m.HealthCheck(ctx, listen)
	}
	tries := defaultTries
	delay := 250 * time.Millisecond
	if m != nil && m.HealthTries > 0 {
		tries = m.HealthTries
	}
	if m != nil && m.HealthDelay > 0 {
		delay = m.HealthDelay
	}
	return CheckHealth(ctx, m.httpClient(), listen, tries, delay)
}

func defaultPrefix(prefix string) string {
	if strings.TrimSpace(prefix) == "" {
		if os.Geteuid() != 0 {
			if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
				return filepath.Join(home, ".local", "opt", "minicloud")
			}
		}
		return "/opt/minicloud"
	}
	return filepath.Clean(prefix)
}

func linkPath(prefix, name string) string { return filepath.Join(prefix, name) }

func currentVersionLink(prefix, name string) (string, error) {
	target, err := os.Readlink(linkPath(prefix, name))
	if err != nil {
		return "", err
	}
	return filepath.Base(strings.TrimRight(target, "/")), nil
}

func setLink(prefix, name, version string) error {
	if err := os.MkdirAll(prefix, 0o755); err != nil {
		return err
	}
	link := linkPath(prefix, name)
	tmp := link + ".tmp"
	_ = os.Remove(tmp)
	if version == "" {
		_ = os.Remove(link)
		return nil
	}
	if err := os.Symlink(filepath.Join("releases", version), tmp); err != nil {
		return err
	}
	return os.Rename(tmp, link)
}

func validVersion(version string) bool { return versionRE.MatchString(version) }

func installReleaseTree(prefix, archivePath, requestedVersion string) (string, error) {
	if err := os.MkdirAll(filepath.Join(prefix, "releases"), 0o755); err != nil {
		return "", err
	}
	staging, err := os.MkdirTemp(filepath.Join(prefix, "releases"), ".staging-*")
	if err != nil {
		return "", err
	}
	keepStaging := false
	defer func() {
		if !keepStaging {
			_ = os.RemoveAll(staging)
		}
	}()
	version, err := ExtractArchive(archivePath, staging)
	if err != nil {
		return "", err
	}
	if requestedVersion != "" && !strings.EqualFold(requestedVersion, "latest") {
		req := strings.TrimPrefix(requestedVersion, "v")
		if req != version {
			return "", fmt.Errorf("version de l'archive %s différente de %s", version, req)
		}
	}
	dest := filepath.Join(prefix, "releases", version)
	if _, err := os.Stat(dest); err == nil {
		old := dest + ".old-" + fmt.Sprintf("%d", time.Now().UnixNano())
		if err := os.Rename(dest, old); err != nil {
			return "", err
		}
		if err := os.Rename(staging, dest); err != nil {
			_ = os.Rename(old, dest)
			return "", err
		}
		_ = os.RemoveAll(old)
	} else {
		if err := os.Rename(staging, dest); err != nil {
			return "", err
		}
	}
	keepStaging = true
	return version, nil
}

func (opts InstallOptions) configFrom(existing *InstallConfig) InstallConfig {
	cfg := InstallConfig{}
	if existing != nil {
		cfg = *existing
	}
	cfg.Prefix = defaultPrefix(firstNonEmpty(opts.Prefix, cfg.Prefix))
	cfg.Rootless = cfg.Rootless || opts.Rootless || os.Geteuid() != 0
	defaultStateDir := "/var/lib/minicloud"
	if cfg.Rootless {
		if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
			defaultStateDir = filepath.Join(home, ".local", "share", "minicloud")
		}
	}
	cfg.StateDir = firstNonEmpty(opts.StateDir, cfg.StateDir, defaultStateDir)
	cfg.Listen = firstNonEmpty(opts.Listen, cfg.Listen, "127.0.0.1:8443")
	cfg.PublicURL = firstNonEmpty(opts.PublicURL, cfg.PublicURL, "https://localhost")
	cfg.AdminEmail = firstNonEmpty(opts.AdminEmail, cfg.AdminEmail)
	if strings.TrimSpace(cfg.SystemdDir) == "" && strings.TrimSpace(opts.SystemdDir) == "" {
		if cfg.Rootless {
			if base, err := os.UserConfigDir(); err == nil {
				cfg.SystemdDir = filepath.Join(base, "systemd", "user")
			}
		}
	}
	cfg.SystemdDir = firstNonEmpty(opts.SystemdDir, cfg.SystemdDir, "/etc/systemd/system")
	cfg.DNSListen = firstNonEmpty(opts.DNSListen, cfg.DNSListen)
	cfg.IngressHTTPListen = firstNonEmpty(opts.IngressHTTPListen, cfg.IngressHTTPListen)
	cfg.IngressHTTPSListen = firstNonEmpty(opts.IngressHTTPSListen, cfg.IngressHTTPSListen)
	// New installs, updates and legacy-config migrations activate the edge
	// automatically. --no-edge is an explicit per-operation opt-out and restores
	// the pre-edge public ingress listeners.
	previousEdge := existing != nil && existing.EdgeEnabled
	rawHTTP := firstNonEmpty(opts.IngressHTTPListen, cfg.IngressHTTPListen)
	rawHTTPS := firstNonEmpty(opts.IngressHTTPSListen, cfg.IngressHTTPSListen)
	cfg.EdgeEnabled = !opts.NoEdge
	cfg.EdgeImage = firstNonEmpty(opts.EdgeImage, cfg.EdgeImage, edge.DefaultCorvusImage)
	if opts.EdgeHTTPPort > 0 {
		cfg.EdgeHTTPPort = opts.EdgeHTTPPort
	}
	if opts.EdgeHTTPSPort > 0 {
		cfg.EdgeHTTPSPort = opts.EdgeHTTPSPort
	}
	if cfg.EdgeHTTPPort == 0 {
		cfg.EdgeHTTPPort = edge.DefaultCorvusHTTPPort
	}
	if cfg.EdgeHTTPSPort == 0 {
		cfg.EdgeHTTPSPort = edge.DefaultCorvusHTTPSPort
	}
	if opts.EdgeMQTTTLSPort > 0 {
		cfg.EdgeMQTTTLSPort = opts.EdgeMQTTTLSPort
	}
	if cfg.EdgeMQTTTLSPort == 0 {
		cfg.EdgeMQTTTLSPort = edge.DefaultCorvusMQTTTLSHostPort
	}
	if strings.TrimSpace(opts.TLSTermination) != "" {
		cfg.TLSTermination = strings.TrimSpace(opts.TLSTermination)
	}
	if strings.TrimSpace(cfg.TLSTermination) == "" {
		cfg.TLSTermination = edge.TLSTerminationCorvus
	}
	if opts.AllowPlatformDomainOverlap {
		cfg.AllowPlatformDomainOverlap = true
	}
	if len(opts.EdgeTrustedProxies) > 0 {
		cfg.EdgeTrustedProxies = append([]string(nil), opts.EdgeTrustedProxies...)
	}
	cfg.EdgeAdminEmail = firstNonEmpty(opts.EdgeAdminEmail, cfg.EdgeAdminEmail, edge.DefaultEdgeAdminEmail)
	if cfg.EdgeEnabled {
		if existing == nil || !previousEdge {
			prevHTTP := rawHTTP
			if prevHTTP == "" || edge.IsInternalIngressListen(prevHTTP) {
				prevHTTP = "0.0.0.0:80"
			}
			prevHTTPS := rawHTTPS
			if prevHTTPS == "" || edge.IsInternalIngressListen(prevHTTPS) || isLoopbackHTTPSListen(prevHTTPS) {
				prevHTTPS = "0.0.0.0:443"
			}
			cfg.EdgePreviousIngressHTTPListen = prevHTTP
			cfg.EdgePreviousIngressHTTPSListen = prevHTTPS
		}
		if httpListen, httpsListen, ierr := edge.NormalizeEdgeIngress(cfg.TLSTermination, rawHTTP, rawHTTPS); ierr == nil {
			cfg.IngressHTTPListen = httpListen
			cfg.IngressHTTPSListen = httpsListen
		}
		cfg.ACMEEmail = edge.NormalizeACMEEmail(cfg.ACMEEmail, cfg.AdminEmail, cfg.EdgeAdminEmail)
	} else if previousEdge {
		cfg.IngressHTTPListen = firstNonEmpty(opts.IngressHTTPListen, existing.EdgePreviousIngressHTTPListen, "0.0.0.0:80")
		cfg.IngressHTTPSListen = firstNonEmpty(opts.IngressHTTPSListen, existing.EdgePreviousIngressHTTPSListen, "0.0.0.0:443")
	} else {
		cfg.IngressHTTPListen = rawHTTP
		cfg.IngressHTTPSListen = rawHTTPS
	}
	cfg.ACMEEmail = firstNonEmpty(opts.ACMEEmail, cfg.ACMEEmail)
	cfg.TLSCertFile = firstNonEmpty(opts.TLSCertFile, cfg.TLSCertFile)
	cfg.TLSKeyFile = firstNonEmpty(opts.TLSKeyFile, cfg.TLSKeyFile)
	cfg.PublicIP = firstNonEmpty(opts.PublicIP, cfg.PublicIP)
	cfg.InternalDomain = firstNonEmpty(opts.InternalDomain, cfg.InternalDomain)
	if len(opts.PublicIPResolvers) > 0 {
		cfg.PublicIPResolvers = append([]string{}, opts.PublicIPResolvers...)
	}
	if opts.DDNSIntervalSeconds > 0 {
		cfg.DDNSIntervalSeconds = opts.DDNSIntervalSeconds
	}
	cfg.OVHDynHostEndpoint = firstNonEmpty(opts.OVHDynHostEndpoint, cfg.OVHDynHostEndpoint)
	cfg.OVHDynHostHostname = firstNonEmpty(opts.OVHDynHostHostname, cfg.OVHDynHostHostname)
	cfg.OVHDynHostLogin = firstNonEmpty(opts.OVHDynHostLogin, cfg.OVHDynHostLogin)
	cfg.OVHDynHostPasswordFile = firstNonEmpty(opts.OVHDynHostPasswordFile, cfg.OVHDynHostPasswordFile)
	cfg.OVHAPIEndpoint = firstNonEmpty(opts.OVHAPIEndpoint, cfg.OVHAPIEndpoint)
	cfg.OVHAPIZone = firstNonEmpty(opts.OVHAPIZone, cfg.OVHAPIZone)
	cfg.OVHAPISubDomain = firstNonEmpty(opts.OVHAPISubDomain, cfg.OVHAPISubDomain)
	cfg.OVHAPIApplicationKey = firstNonEmpty(opts.OVHAPIApplicationKey, cfg.OVHAPIApplicationKey)
	cfg.OVHAPIApplicationSecretFile = firstNonEmpty(opts.OVHAPIApplicationSecretFile, cfg.OVHAPIApplicationSecretFile)
	cfg.OVHAPIConsumerKeyFile = firstNonEmpty(opts.OVHAPIConsumerKeyFile, cfg.OVHAPIConsumerKeyFile)
	cfg.DNSProvidersFile = firstNonEmpty(opts.DNSProvidersFile, cfg.DNSProvidersFile)
	cfg.AppUser = firstNonEmpty(opts.AppUser, cfg.AppUser, os.Getenv("MINICLOUD_APP_USER"), "app")
	cfg.AppGroup = firstNonEmpty(opts.AppGroup, cfg.AppGroup, os.Getenv("MINICLOUD_APP_GROUP"))
	cfg.DatabaseMode = firstNonEmpty(opts.DatabaseMode, cfg.DatabaseMode, database.ModeSQLite)
	if strings.TrimSpace(cfg.DatabaseMode) != database.ModeSQLite && strings.TrimSpace(cfg.DatabaseDSNFile) == "" {
		cfg.DatabaseDSNFile = filepath.Base(database.DSNPath(cfg.StateDir))
	}
	if opts.NoSystemd {
		cfg.NoSystemd = true
	}
	return cfg
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func isLoopbackHTTPSListen(listen string) bool {
	host, port, err := net.SplitHostPort(strings.TrimSpace(listen))
	if err != nil || port == "" {
		return false
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	return ip != nil && ip.IsLoopback()
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// installedSidecarPath returns the stable sidecar path of the current release.
// When system install runs from a staged minicloudctl (for example through the
// OpenTofu provider), os.Executable() points at the temporary staging
// directory which is removed after apply; generated systemd units must
// reference a stable installed binary instead.
func installedSidecarPath(cfg InstallConfig) string {
	sidecar := filepath.Join(cfg.Prefix, "current", "bin", "minicloud-sidecar")
	if st, err := os.Stat(sidecar); err != nil || st.IsDir() {
		return ""
	}
	return sidecar
}

func (m *Manager) runtimeFor(cfg InstallConfig) (cloudruntime.Runtime, error) {
	return backends.Open(backends.Options{
		StateDir: cfg.StateDir, AppUser: cfg.AppUser, AppGroup: cfg.AppGroup,
		SystemdDir: cfg.SystemdDir, Runner: m.runner(), InternalDomain: cfg.InternalDomain,
		SidecarBin: installedSidecarPath(cfg),
	})
}

func (m *Manager) managedRuntimeOptions(cfg InstallConfig) (database.RuntimeOptions, error) {
	rt, err := m.runtimeFor(cfg)
	if err != nil {
		return database.RuntimeOptions{}, err
	}
	return database.RuntimeOptions{StateDir: cfg.StateDir, Runtime: rt}, nil
}

func (m *Manager) prepareDatabase(ctx context.Context, cfg InstallConfig, opts InstallOptions) (string, error) {
	parsed, err := database.Parse(cfg.DatabaseMode)
	if err != nil {
		return "", err
	}
	if parsed.Info.Driver == "sqlite" {
		return "", nil
	}
	if parsed.Info.Managed {
		if cfg.NoSystemd {
			return "", fmt.Errorf("le mode %s nécessite systemd pour gérer la base locale", parsed.Requested)
		}
		ropts, err := m.managedRuntimeOptions(cfg)
		if err != nil {
			return "", err
		}
		return database.EnsureManaged(ctx, ropts, parsed.Requested)
	}
	dsn := strings.TrimSpace(opts.DatabaseDSN)
	if dsn == "" && strings.TrimSpace(opts.DatabaseDSNFile) != "" {
		raw, err := os.ReadFile(opts.DatabaseDSNFile)
		if err != nil {
			return "", err
		}
		dsn = strings.TrimSpace(string(raw))
	}
	if dsn == "" {
		if env := strings.TrimSpace(os.Getenv("MINICLOUD_DATABASE_URL")); env != "" {
			dsn = env
		}
	}
	if dsn == "" && cfg.DatabaseDSNFile != "" {
		dsnPath := cfg.DatabaseDSNFile
		if !filepath.IsAbs(dsnPath) {
			dsnPath = filepath.Join(cfg.StateDir, dsnPath)
		}
		if raw, err := os.ReadFile(dsnPath); err == nil {
			dsn = strings.TrimSpace(string(raw))
		}
	}
	if dsn == "" {
		return "", fmt.Errorf("le mode %s nécessite un DSN (--database-dsn-file ou MINICLOUD_DATABASE_URL)", parsed.Requested)
	}
	if err := database.WriteDSN(database.DSNPath(cfg.StateDir), dsn); err != nil {
		return "", err
	}
	return dsn, nil
}

func (m *Manager) bootstrapState(ctx context.Context, cfg InstallConfig, dsnOverride string) (bootstrap.Result, error) {
	return bootstrap.Bootstrap(ctx, bootstrap.Options{
		StateDir: cfg.StateDir, ListenAddr: cfg.Listen, PublicURL: cfg.PublicURL, AdminEmail: cfg.AdminEmail, Systemd: false,
		DNSListen: cfg.DNSListen, IngressHTTPListen: cfg.IngressHTTPListen, IngressHTTPSListen: cfg.IngressHTTPSListen,
		ACMEEmail: cfg.ACMEEmail, TLSCertFile: cfg.TLSCertFile, TLSKeyFile: cfg.TLSKeyFile, PublicIP: cfg.PublicIP,
		InternalDomain: cfg.InternalDomain, PublicIPResolvers: cfg.PublicIPResolvers, DDNSIntervalSeconds: cfg.DDNSIntervalSeconds,
		OVHDynHostEndpoint: cfg.OVHDynHostEndpoint, OVHDynHostHostname: cfg.OVHDynHostHostname,
		OVHDynHostLogin: cfg.OVHDynHostLogin, OVHDynHostPasswordFile: cfg.OVHDynHostPasswordFile,
		OVHAPIEndpoint: cfg.OVHAPIEndpoint, OVHAPIZone: cfg.OVHAPIZone, OVHAPISubDomain: cfg.OVHAPISubDomain,
		OVHAPIApplicationKey: cfg.OVHAPIApplicationKey, OVHAPIApplicationSecretFile: cfg.OVHAPIApplicationSecretFile,
		OVHAPIConsumerKeyFile: cfg.OVHAPIConsumerKeyFile, DNSProvidersFile: cfg.DNSProvidersFile,
		DatabaseMode: cfg.DatabaseMode, DatabaseDSN: dsnOverride,
		AppUser: cfg.AppUser, AppGroup: cfg.AppGroup,
		EdgeEnabled: cfg.EdgeEnabled, EdgeImage: cfg.EdgeImage,
		EdgeHTTPPort: cfg.EdgeHTTPPort, EdgeHTTPSPort: cfg.EdgeHTTPSPort,
		EdgeMQTTTLSPort: cfg.EdgeMQTTTLSPort, TLSTermination: cfg.TLSTermination,
		AllowPlatformDomainOverlap: cfg.AllowPlatformDomainOverlap,
		EdgeTrustedProxies:         append([]string(nil), cfg.EdgeTrustedProxies...), EdgeAdminEmail: cfg.EdgeAdminEmail,
	})
}

func (m *Manager) startService(ctx context.Context, cfg InstallConfig, noStart bool) error {
	if cfg.NoSystemd {
		return nil
	}
	if cfg.Rootless {
		if err := enableLinger(ctx, m.runner(), cfg.AppUser); err != nil {
			return err
		}
	}
	if err := systemctlMode(ctx, m.runner(), cfg.Rootless, "daemon-reload"); err != nil {
		return err
	}
	if err := systemctlMode(ctx, m.runner(), cfg.Rootless, "enable", "minicloudd.service"); err != nil {
		return err
	}
	if noStart {
		return nil
	}
	return systemctlMode(ctx, m.runner(), cfg.Rootless, "restart", "minicloudd.service")
}

func (m *Manager) stopService(ctx context.Context, cfg InstallConfig) {
	if cfg.NoSystemd {
		return
	}
	_ = systemctlMode(ctx, m.runner(), cfg.Rootless, "stop", "minicloudd.service")
}

func (m *Manager) Install(ctx context.Context, opts InstallOptions) (Status, error) {
	var existing *InstallConfig
	prefix := defaultPrefix(opts.Prefix)
	if cfg, err := LoadInstallConfig(prefix); err == nil {
		existing = &cfg
	}
	cfg := opts.configFrom(existing)
	if opts.Rootless && os.Geteuid() == 0 {
		return Status{}, fmt.Errorf("mode rootless: exécuter minicloudctl sans root en tant que compte applicatif (linger activé automatiquement)")
	}
	parsedCfg, err := database.Parse(cfg.DatabaseMode)
	if err != nil {
		return Status{}, err
	}
	modeChanged := false
	oldMode := ""
	if existing != nil {
		oldParsed, perr := database.Parse(existing.DatabaseMode)
		if perr != nil {
			return Status{}, perr
		}
		oldMode = oldParsed.Requested
		if oldParsed.Requested != parsedCfg.Requested {
			if oldParsed.Info.Driver != "sqlite" || parsedCfg.Info.Driver == "sqlite" {
				return Status{}, fmt.Errorf("changement de mode de base non supporté: %s -> %s (seule la migration depuis sqlite est prise en charge)", oldParsed.Requested, parsedCfg.Requested)
			}
			modeChanged = true
		}
	}
	prefix = cfg.Prefix
	fetched, err := ResolveArchive(ctx, m.httpClient(), opts.Archive, opts.SHA256, opts.GitHubRepo, opts.Version)
	if err != nil {
		return Status{}, err
	}
	if fetched.Cleanup != nil {
		defer fetched.Cleanup()
	}
	if opts.DryRun {
		version := fetched.Version
		if version == "" || strings.EqualFold(version, "latest") {
			if peeked, peekErr := PeekArchiveVersion(fetched.Path); peekErr == nil {
				version = peeked
			} else if version == "" {
				version = strings.TrimPrefix(opts.Version, "v")
			}
		}
		cfg.Version = version
		return Status{Prefix: prefix, Current: version, Config: cfg, HealthURL: HealthURL(cfg.Listen)}, nil
	}
	oldCurrent, _ := currentVersionLink(prefix, "current")
	oldPrevious, _ := currentVersionLink(prefix, "previous")
	_, stateDirStatErr := os.Stat(cfg.StateDir)
	stateDirExisted := stateDirStatErr == nil
	stateExisted := fileExists(filepath.Join(cfg.StateDir, "state.db")) || fileExists(filepath.Join(cfg.StateDir, "bootstrap.json"))
	keyExisted := fileExists(filepath.Join(cfg.StateDir, "secrets.key"))
	tokenExisted := fileExists(filepath.Join(cfg.StateDir, "setup.token"))
	dsnExisted := fileExists(filepath.Join(cfg.StateDir, "database.dsn"))
	credExisted := fileExists(filepath.Join(cfg.StateDir, "database.credentials.json"))
	dbConfigExisted := fileExists(filepath.Join(cfg.StateDir, "database.json"))
	installRaw, installErr := os.ReadFile(filepath.Join(prefix, "install.json"))
	bootstrapRaw, bootstrapErr := os.ReadFile(filepath.Join(cfg.StateDir, "bootstrap.json"))
	unitPath := filepath.Join(cfg.SystemdDir, "minicloudd.service")
	unitRaw, unitErr := os.ReadFile(unitPath)
	cleanupEdgeOnRollback := cfg.EdgeEnabled && !cfg.NoSystemd && (existing == nil || !existing.EdgeEnabled)
	var migrationSnapshot, migrationSQLiteBackup string
	rollback := func() {
		m.stopService(ctx, cfg)
		if (existing == nil || (modeChanged && !database.IsManagedLocalMode(oldMode))) && database.ManagedUnitForMode(cfg.DatabaseMode) != "" {
			if ropts, rerr := m.managedRuntimeOptions(cfg); rerr == nil {
				_ = database.RemoveManaged(ctx, ropts, cfg.DatabaseMode)
			}
		}
		if cleanupEdgeOnRollback {
			if rt, rerr := m.runtimeFor(cfg); rerr == nil {
				_ = rt.Delete(ctx, edge.CorvusResourceUID)
			}
		}
		if existing == nil && !cfg.NoSystemd && unitErr != nil {
			_ = systemctlMode(ctx, m.runner(), cfg.Rootless, "disable", "minicloudd.service")
		}
		if oldCurrent != "" {
			_ = setLink(prefix, "current", oldCurrent)
		} else {
			_ = os.Remove(linkPath(prefix, "current"))
		}
		if oldPrevious != "" {
			_ = setLink(prefix, "previous", oldPrevious)
		} else {
			_ = os.Remove(linkPath(prefix, "previous"))
		}
		if installErr == nil {
			_ = os.WriteFile(filepath.Join(prefix, "install.json"), installRaw, 0o600)
		} else {
			_ = os.Remove(filepath.Join(prefix, "install.json"))
		}
		if !stateDirExisted {
			_ = os.RemoveAll(cfg.StateDir)
		} else {
			if bootstrapErr == nil {
				_ = os.WriteFile(filepath.Join(cfg.StateDir, "bootstrap.json"), bootstrapRaw, 0o600)
			} else {
				_ = os.Remove(filepath.Join(cfg.StateDir, "bootstrap.json"))
			}
			if !stateExisted {
				for _, suffix := range []string{"", "-wal", "-shm"} {
					_ = os.Remove(filepath.Join(cfg.StateDir, "state.db"+suffix))
				}
			}
			if !keyExisted {
				_ = os.Remove(filepath.Join(cfg.StateDir, "secrets.key"))
			}
			if !tokenExisted {
				_ = os.Remove(filepath.Join(cfg.StateDir, "setup.token"))
			}
			if !dsnExisted {
				_ = os.Remove(filepath.Join(cfg.StateDir, "database.dsn"))
			}
			if !credExisted {
				_ = os.Remove(filepath.Join(cfg.StateDir, "database.credentials.json"))
			}
			if !dbConfigExisted {
				_ = os.Remove(filepath.Join(cfg.StateDir, "database.json"))
			}
		}
		_ = restoreUnitFile(unitPath, unitRaw, unitErr)
		if existing != nil && !existing.NoSystemd && !opts.NoStart {
			_ = m.startService(ctx, *existing, false)
		}
	}
	if modeChanged {
		if existing != nil && !existing.NoSystemd && !opts.NoStart {
			m.stopService(ctx, *existing)
		}
		migrationSnapshot, migrationSQLiteBackup, err = exportStateMigration(ctx, cfg.StateDir, oldMode, parsedCfg.Requested)
		if err != nil {
			rollback()
			return Status{}, err
		}
	}
	version, err := installReleaseTree(prefix, fetched.Path, fetched.Version)
	if err != nil {
		if modeChanged {
			rollback()
		}
		return Status{}, err
	}
	cfg.Version = version
	cfg.InstalledAt = time.Now().UTC().Format(time.RFC3339)
	if existing != nil && existing.InstalledAt != "" {
		cfg.InstalledAt = existing.InstalledAt
		cfg.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if oldCurrent != "" && oldCurrent != version {
		_ = setLink(prefix, "previous", oldCurrent)
	}
	if err := setLink(prefix, "current", version); err != nil {
		rollback()
		return Status{}, err
	}
	dsnOverride, err := m.prepareDatabase(ctx, cfg, opts)
	if err != nil {
		rollback()
		return Status{}, err
	}
	bootRes, err := m.bootstrapState(ctx, cfg, dsnOverride)
	if err != nil {
		rollback()
		return Status{}, err
	}
	if migrationSnapshot != "" {
		if err := importStateMigration(ctx, cfg.StateDir, migrationSnapshot); err != nil {
			rollback()
			return Status{}, err
		}
	}
	if err := SaveInstallConfig(cfg); err != nil {
		rollback()
		return Status{}, err
	}
	if !cfg.NoSystemd {
		if _, err := WriteSystemdUnitFor(cfg.SystemdDir, prefix, cfg.StateDir, cfg.DatabaseMode, cfg.Rootless); err != nil {
			rollback()
			return Status{}, err
		}
		if cfg.EdgeEnabled && !opts.NoStart {
			if existing != nil && !cfg.NoSystemd {
				m.stopService(ctx, cfg)
			}
			if err := markEdgeStarting(ctx, cfg.StateDir); err != nil {
				rollback()
				return Status{}, err
			}
		}
		if err := m.startService(ctx, cfg, opts.NoStart); err != nil {
			rollback()
			return Status{}, err
		}
		if !opts.NoStart {
			if err := m.checkHealth(ctx, cfg.Listen); err != nil {
				rollback()
				return Status{}, err
			}
			if cfg.EdgeEnabled {
				edgeCheck := m.EdgeReadyCheck
				if edgeCheck == nil && m.HealthCheck == nil {
					edgeCheck = defaultEdgeReadyCheck
				}
				if edgeCheck != nil {
					if err := edgeCheck(ctx, cfg.StateDir); err != nil {
						rollback()
						return Status{}, fmt.Errorf("edge non prête: %w", err)
					}
				}
			}
		}
	}
	if modeChanged && migrationSQLiteBackup != "" {
		archiveOldSQLiteState(cfg.StateDir)
	}
	pruneReleaseDirs(prefix)
	st, err := m.Status(ctx, prefix)
	if err != nil {
		return Status{}, err
	}
	if !stateExisted {
		st.SetupToken = bootRes.SetupToken
	}
	return st, nil
}

func (m *Manager) Status(ctx context.Context, prefix string) (Status, error) {
	prefix = defaultPrefix(prefix)
	cfg, err := LoadInstallConfig(prefix)
	if err != nil {
		return Status{}, err
	}
	cur, _ := currentVersionLink(prefix, "current")
	prev, _ := currentVersionLink(prefix, "previous")
	st := Status{Prefix: prefix, Current: cur, Previous: prev, Config: cfg, HealthURL: HealthURL(cfg.Listen), Backups: ListSnapshots(cfg.StateDir)}
	if database.IsManagedLocalMode(cfg.DatabaseMode) && !cfg.NoSystemd {
		if ropts, rerr := m.managedRuntimeOptions(cfg); rerr == nil {
			if running, err := database.ObserveManaged(ctx, ropts, cfg.DatabaseMode); err == nil {
				if running {
					st.DatabaseState = "running"
				} else {
					st.DatabaseState = "stopped"
				}
			}
		}
	}
	if !cfg.NoSystemd {
		args := []string{"is-active", "minicloudd.service"}
		if cfg.Rootless {
			args = append([]string{"--user"}, args...)
		}
		if raw, err := m.runner().Run(ctx, "systemctl", args...); err == nil {
			st.ServiceState = strings.TrimSpace(string(raw))
		} else {
			st.ServiceState = "inactive"
		}
		healthy := m.checkHealth(ctx, cfg.Listen) == nil
		st.Healthy = &healthy
	}
	return st, nil
}

func (m *Manager) ProviderInstall(ctx context.Context, prefix, fromVersion, to, tfrc string) (string, error) {
	prefix = defaultPrefix(prefix)
	version := strings.TrimPrefix(strings.TrimSpace(fromVersion), "v")
	if version == "" {
		var err error
		version, err = currentVersionLink(prefix, "current")
		if err != nil {
			cfg, cfgErr := LoadInstallConfig(prefix)
			if cfgErr != nil {
				return "", fmt.Errorf("release courante introuvable: %w", err)
			}
			version = cfg.Version
		}
	}
	if !validVersion(version) {
		return "", fmt.Errorf("version de release invalide: %q", version)
	}
	src := filepath.Join(prefix, "releases", version, "bin", "terraform-provider-minicloud")
	if _, err := os.Stat(src); err != nil {
		return "", fmt.Errorf("provider absent de la release %s: %w", version, err)
	}
	if strings.TrimSpace(to) == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		to = filepath.Join(home, ".local", "share", "opentofu", "plugins")
	}
	osName, arch := runtimeGOOS(), runtimeGOARCH()
	dir := filepath.Join(to, "registry.opentofu.org", "minicloud", "minicloud", version, osName+"_"+arch)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dest := filepath.Join(dir, "terraform-provider-minicloud_v"+version)
	data, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(dest, data, 0o755); err != nil {
		return "", err
	}
	if strings.TrimSpace(tfrc) != "" {
		if err := os.MkdirAll(filepath.Dir(tfrc), 0o755); err != nil {
			return "", err
		}
		conf := fmt.Sprintf("provider_installation {\n  filesystem_mirror {\n    path = %q\n    include = [\"registry.opentofu.org/minicloud/minicloud\"]\n  }\n  direct {\n    exclude = [\"registry.opentofu.org/minicloud/minicloud\"]\n  }\n}\n", to)
		if err := os.WriteFile(tfrc, []byte(conf), 0o644); err != nil {
			return "", err
		}
	}
	keep := []string{version}
	for _, link := range []string{"current", "previous"} {
		if v, err := currentVersionLink(prefix, link); err == nil && strings.TrimSpace(v) != "" {
			keep = append(keep, v)
		}
	}
	pruneProviderVersions(to, keep...)
	return dest, nil
}
