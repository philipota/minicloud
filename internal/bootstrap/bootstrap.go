package bootstrap

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/account"
	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/controller"
	"github.com/philipota/minicloud/internal/database"
	"github.com/philipota/minicloud/internal/dbstudio"
	"github.com/philipota/minicloud/internal/ddns"
	"github.com/philipota/minicloud/internal/edge"
	"github.com/philipota/minicloud/internal/jobs"
	"github.com/philipota/minicloud/internal/mfa"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/pki"
	"github.com/philipota/minicloud/internal/providers"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/resources"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/runtime/backends"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/server"
	"github.com/philipota/minicloud/internal/settings"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/transit"
	"github.com/philipota/minicloud/internal/vault"
)

type Options struct {
	StateDir, ListenAddr, PublicURL, AdminEmail      string
	Systemd                                          bool
	DNSListen, IngressHTTPListen, IngressHTTPSListen string
	ACMEEmail, TLSCertFile, TLSKeyFile, PublicIP     string
	InternalDomain                                   string
	PublicIPResolvers                                []string
	DDNSIntervalSeconds                              int
	OVHDynHostEndpoint                               string
	OVHDynHostHostname                               string
	OVHDynHostLogin                                  string
	OVHDynHostPasswordFile                           string
	OVHAPIEndpoint                                   string
	OVHAPIZone                                       string
	OVHAPISubDomain                                  string
	OVHAPIApplicationKey                             string
	OVHAPIApplicationSecretFile                      string
	OVHAPIConsumerKeyFile                            string
	DNSProviders                                     []ddns.ProviderConfig
	DNSProvidersFile                                 string
	DatabaseMode                                     string
	DatabaseDSN                                      string
	DatabaseDSNFile                                  string
	AppUser                                          string
	AppGroup                                         string
	EdgeEnabled                                      bool
	EdgeImage                                        string
	EdgeHTTPPort                                     int
	EdgeHTTPSPort                                    int
	EdgeMQTTTLSPort                                  int
	TLSTermination                                   string
	AllowPlatformDomainOverlap                       bool
	EdgeTrustedProxies                               []string
	EdgeAdminEmail                                   string
}
type Result struct {
	StateDir, SetupToken, ListenAddr, PublicURL, SystemdUnitPath string
	DatabaseMode                                                 string
}
type Config struct {
	ListenAddr                  string                `json:"listenAddr"`
	StateDir                    string                `json:"stateDir"`
	PublicURL                   string                `json:"publicUrl"`
	AdminEmail                  string                `json:"adminEmail,omitempty"`
	DNSListen                   string                `json:"dnsListen,omitempty"`
	IngressHTTPListen           string                `json:"ingressHttpListen,omitempty"`
	IngressHTTPSListen          string                `json:"ingressHttpsListen,omitempty"`
	ACMEEmail                   string                `json:"acmeEmail,omitempty"`
	TLSCertFile                 string                `json:"tlsCertFile,omitempty"`
	TLSKeyFile                  string                `json:"tlsKeyFile,omitempty"`
	PublicIP                    string                `json:"publicIp,omitempty"`
	InternalDomain              string                `json:"internalDomain,omitempty"`
	PublicIPResolvers           []string              `json:"publicIpResolvers,omitempty"`
	DDNSIntervalSeconds         int                   `json:"ddnsIntervalSeconds,omitempty"`
	OVHDynHostEndpoint          string                `json:"ovhDynHostEndpoint,omitempty"`
	OVHDynHostHostname          string                `json:"ovhDynHostHostname,omitempty"`
	OVHDynHostLogin             string                `json:"ovhDynHostLogin,omitempty"`
	OVHDynHostPasswordFile      string                `json:"ovhDynHostPasswordFile,omitempty"`
	OVHAPIEndpoint              string                `json:"ovhApiEndpoint,omitempty"`
	OVHAPIZone                  string                `json:"ovhApiZone,omitempty"`
	OVHAPISubDomain             string                `json:"ovhApiSubDomain,omitempty"`
	OVHAPIApplicationKey        string                `json:"ovhApiApplicationKey,omitempty"`
	OVHAPIApplicationSecretFile string                `json:"ovhApiApplicationSecretFile,omitempty"`
	OVHAPIConsumerKeyFile       string                `json:"ovhApiConsumerKeyFile,omitempty"`
	DNSProviders                []ddns.ProviderConfig `json:"dnsProviders,omitempty"`
	DNSProvidersFile            string                `json:"dnsProvidersFile,omitempty"`
	DatabaseMode                string                `json:"databaseMode,omitempty"`
	DatabaseDSNFile             string                `json:"databaseDsnFile,omitempty"`
	AppUser                     string                `json:"appUser,omitempty"`
	AppGroup                    string                `json:"appGroup,omitempty"`
	EdgeEnabled                 bool                  `json:"edgeEnabled,omitempty"`
	EdgeImage                   string                `json:"edgeImage,omitempty"`
	EdgeHTTPPort                int                   `json:"edgeHttpPort,omitempty"`
	EdgeHTTPSPort               int                   `json:"edgeHttpsPort,omitempty"`
	EdgeMQTTTLSPort             int                   `json:"edgeMqttTlsPort,omitempty"`
	TLSTermination              string                `json:"tlsTermination,omitempty"`
	AllowPlatformDomainOverlap  bool                  `json:"allowPlatformDomainOverlap,omitempty"`
	EdgeTrustedProxies          []string              `json:"edgeTrustedProxies,omitempty"`
	EdgeAdminEmail              string                `json:"edgeAdminEmail,omitempty"`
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
	if strings.TrimSpace(cfg.DatabaseMode) == "" {
		cfg.DatabaseMode = database.ModeSQLite
	}
	if strings.TrimSpace(cfg.AppUser) == "" {
		if envUser := strings.TrimSpace(os.Getenv("MINICLOUD_APP_USER")); envUser != "" {
			cfg.AppUser = envUser
		} else if cur, err := account.Current(); err == nil {
			cfg.AppUser = cur.User
			if stringFieldEmpty(cfg.AppGroup) {
				cfg.AppGroup = cur.Group
			}
		}
	}
	if strings.TrimSpace(cfg.AppGroup) == "" {
		cfg.AppGroup = strings.TrimSpace(os.Getenv("MINICLOUD_APP_GROUP"))
	}
	if strings.TrimSpace(cfg.InternalDomain) == "" {
		cfg.InternalDomain = strings.TrimSpace(os.Getenv("MINICLOUD_INTERNAL_DOMAIN"))
	}
	if strings.TrimSpace(cfg.InternalDomain) == "" {
		cfg.InternalDomain = "home.lab"
	}
	if len(cfg.PublicIPResolvers) == 0 {
		if raw := strings.TrimSpace(os.Getenv("MINICLOUD_PUBLIC_IP_RESOLVERS")); raw != "" {
			for _, part := range strings.Split(raw, ",") {
				if v := strings.TrimSpace(part); v != "" {
					cfg.PublicIPResolvers = append(cfg.PublicIPResolvers, v)
				}
			}
		}
	}
	if cfg.DDNSIntervalSeconds <= 0 {
		cfg.DDNSIntervalSeconds = 120
	}
	if strings.TrimSpace(cfg.DNSProvidersFile) == "" {
		cfg.DNSProvidersFile = strings.TrimSpace(os.Getenv("MINICLOUD_DNS_PROVIDERS_FILE"))
	}
	normalizeEdgeConfig(&cfg, cfg.AdminEmail)
	return cfg, nil
}

func normalizeEdgeConfig(cfg *Config, adminEmail string) {
	if cfg == nil || !cfg.EdgeEnabled {
		return
	}
	mode, err := edge.NormalizeTLSTermination(cfg.TLSTermination)
	if err != nil {
		// Invalid values are rejected later by Bootstrap/NewManager; keep the
		// old value so callers can report a precise error.
		mode = strings.TrimSpace(cfg.TLSTermination)
	} else {
		cfg.TLSTermination = mode
	}
	if mode == edge.TLSTerminationCorvus || mode == edge.TLSTerminationMinicloud {
		rawHTTP, rawHTTPS := cfg.IngressHTTPListen, cfg.IngressHTTPSListen
		if httpListen, httpsListen, ierr := edge.NormalizeEdgeIngress(mode, rawHTTP, rawHTTPS); ierr == nil {
			cfg.IngressHTTPListen = httpListen
			cfg.IngressHTTPSListen = httpsListen
		}
	}
	if strings.TrimSpace(cfg.EdgeImage) == "" {
		cfg.EdgeImage = edge.DefaultCorvusImage
	}
	if strings.TrimSpace(cfg.EdgeAdminEmail) == "" {
		cfg.EdgeAdminEmail = edge.DefaultEdgeAdminEmail
	}
	if cfg.EdgeHTTPPort == 0 {
		cfg.EdgeHTTPPort = edge.DefaultCorvusHTTPPort
	}
	if cfg.EdgeHTTPSPort == 0 {
		cfg.EdgeHTTPSPort = edge.DefaultCorvusHTTPSPort
	}
	if cfg.EdgeMQTTTLSPort == 0 {
		cfg.EdgeMQTTTLSPort = edge.DefaultCorvusMQTTTLSHostPort
	}
	cfg.ACMEEmail = edge.NormalizeACMEEmail(cfg.ACMEEmail, adminEmail, cfg.EdgeAdminEmail)
	var proxies []string
	for _, proxy := range cfg.EdgeTrustedProxies {
		if v := strings.TrimSpace(proxy); v != "" {
			proxies = append(proxies, v)
		}
	}
	cfg.EdgeTrustedProxies = proxies
}

func stringFieldEmpty(v string) bool { return strings.TrimSpace(v) == "" }

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func dirs(stateDir string) error { return os.MkdirAll(filepath.Join(stateDir, "resources"), 0o700) }

func masterKeyPath(stateDir string) string {
	if p := strings.TrimSpace(os.Getenv("MINICLOUD_MASTER_KEY_FILE")); p != "" {
		return p
	}
	return filepath.Join(stateDir, "secrets.key")
}

func loadOrCreateMasterKey(stateDir string) ([]byte, error) {
	return secrets.LoadOrCreateKey(masterKeyPath(stateDir))
}

func resolveDSN(stateDir, override, dsnFile string) (string, error) {
	return resolveDSNWithResolver(stateDir, override, dsnFile, nil)
}

// resolveDSNWithResolver resolves the control-plane database DSN. The DSN may
// be supplied directly, through `MINICLOUD_DATABASE_URL`, through a
// `_FILE` path (`MINICLOUD_DATABASE_URL_FILE` or the dsnFile argument), or as
// an explicit secret:// KeyVault reference resolved through resolve. A
// secret:// value without a resolver fails closed. The resolved DSN is never
// written to bootstrap.json and never included in errors beyond the reference
// itself being omitted.
func resolveDSNWithResolver(stateDir, override, dsnFile string, resolve func(string) (string, error)) (string, error) {
	dsn := strings.TrimSpace(override)
	if dsn == "" {
		if env := strings.TrimSpace(os.Getenv("MINICLOUD_DATABASE_URL")); env != "" {
			dsn = env
		}
	}
	if dsn == "" {
		if envFile := strings.TrimSpace(os.Getenv("MINICLOUD_DATABASE_URL_FILE")); envFile != "" {
			raw, err := os.ReadFile(envFile)
			if err != nil {
				return "", err
			}
			dsn = strings.TrimSpace(string(raw))
		}
	}
	if dsn == "" {
		path := strings.TrimSpace(dsnFile)
		if path == "" {
			path = database.DSNPath(stateDir)
		} else if !filepath.IsAbs(path) {
			path = filepath.Join(stateDir, path)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		dsn = strings.TrimSpace(string(raw))
	}
	if strings.HasPrefix(dsn, "secret://") {
		if resolve == nil {
			return "", errors.New("résolution KeyVault du DSN indisponible")
		}
		resolved, err := resolve(dsn)
		if err != nil {
			return "", err
		}
		dsn = strings.TrimSpace(resolved)
	}
	return dsn, nil
}

func openControlStore(ctx context.Context, stateDir, modeRaw, dsnOverride, dsnFile string) (*store.Store, database.ParsedMode, error) {
	parsed, err := database.Parse(modeRaw)
	if err != nil {
		return nil, parsed, err
	}
	if parsed.Info.Driver == "sqlite" {
		dsn := strings.TrimSpace(dsnOverride)
		if dsn == "" {
			dsn = "file:" + filepath.Join(stateDir, "state.db")
		}
		st, err := store.Open(dsn)
		if err != nil {
			return nil, parsed, err
		}
		if err := st.Migrate(ctx); err != nil {
			_ = st.Close()
			return nil, parsed, err
		}
		return st, parsed, nil
	}
	dsn, err := resolveDSN(stateDir, dsnOverride, dsnFile)
	if err != nil || dsn == "" {
		if err == nil {
			err = errors.New("DSN vide")
		}
		return nil, parsed, fmt.Errorf("base %s: %w", parsed.Requested, err)
	}
	st, err := store.OpenConfig(store.Config{Driver: parsed.Info.Driver, DSN: dsn})
	if err != nil {
		return nil, parsed, err
	}
	// Wait on real database readiness (ping) before migrating/serving. This
	// works for managed containers, external PostgreSQL/MariaDB/TiDB and every
	// systemd/container topology without a fixed startup delay.
	if err := database.WaitForStoreReady(ctx, st); err != nil {
		_ = st.Close()
		return nil, parsed, fmt.Errorf("connexion base %s: %w", parsed.Requested, err)
	}
	if err := st.Migrate(ctx); err != nil {
		_ = st.Close()
		return nil, parsed, err
	}
	return st, parsed, nil
}

func loadOrCreateSigningKey(ctx context.Context, st *store.Store, masterKey []byte, stateDir string) (*rsa.PrivateKey, error) {
	path := filepath.Join(stateDir, "identity_signing_key.pem")
	if st != nil {
		cipher, nonce, err := st.GetControlKey(ctx, "identity-signing-key")
		if err == nil {
			// The signing key is already sealed in the database; remove any
			// stale plaintext copy left over from a previous bootstrap.
			_ = os.Remove(path)
			raw, err := secrets.Open(masterKey, cipher, nonce)
			if err != nil {
				return nil, fmt.Errorf("clé de signature: %w", err)
			}
			return auth.ParseSigningKeyPEM(raw)
		}
		if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	key, err := auth.LoadOrCreateSigningKey(path)
	if err != nil {
		return nil, err
	}
	if st != nil {
		cipher, nonce, err := secrets.Seal(masterKey, auth.EncodeSigningKeyPEM(key))
		if err != nil {
			return nil, err
		}
		if err := st.PutControlKeyIfAbsent(ctx, "identity-signing-key", cipher, nonce); err != nil {
			return nil, err
		}
		cipher, nonce, err = st.GetControlKey(ctx, "identity-signing-key")
		if err != nil {
			return nil, err
		}
		raw, err := secrets.Open(masterKey, cipher, nonce)
		if err != nil {
			return nil, err
		}
		key, err = auth.ParseSigningKeyPEM(raw)
		if err != nil {
			return nil, err
		}
		// The DB seal is confirmed; the plaintext bootstrap key is no longer
		// needed and is removed from disk.
		_ = os.Remove(path)
	}
	return key, nil
}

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
	parsed, err := database.Parse(opts.DatabaseMode)
	if err != nil {
		return Result{}, err
	}
	if err := dirs(opts.StateDir); err != nil {
		return Result{}, err
	}
	if err := os.Chmod(opts.StateDir, 0o700); err != nil {
		return Result{}, err
	}
	owner, err := account.Resolve(firstNonEmptyString(opts.AppUser, os.Getenv("MINICLOUD_APP_USER")), firstNonEmptyString(opts.AppGroup, os.Getenv("MINICLOUD_APP_GROUP")))
	if err != nil {
		return Result{}, fmt.Errorf("compte propriétaire des conteneurs: %w", err)
	}
	masterKey, err := loadOrCreateMasterKey(opts.StateDir)
	if err != nil {
		return Result{}, err
	}
	dsnOverride := strings.TrimSpace(opts.DatabaseDSN)
	dsnFile := strings.TrimSpace(opts.DatabaseDSNFile)
	configDSNFile := ""
	configDSNRel := ""
	if parsed.Info.Driver != "sqlite" {
		if dsnOverride == "" && dsnFile != "" {
			raw, readErr := os.ReadFile(dsnFile)
			if readErr != nil {
				return Result{}, fmt.Errorf("lecture DSN %s: %w", dsnFile, readErr)
			}
			dsnOverride = strings.TrimSpace(string(raw))
		}
		dsn, resolveErr := resolveDSN(opts.StateDir, dsnOverride, "")
		if resolveErr != nil || dsn == "" {
			if parsed.Info.Managed {
				return Result{}, fmt.Errorf("mode %s managé localement: utiliser minicloud system install (ou fournir un DSN explicite)", parsed.Requested)
			}
			return Result{}, fmt.Errorf("mode %s: DSN requis (fichier ou MINICLOUD_DATABASE_URL)", parsed.Requested)
		}
		configDSNFile = database.DSNPath(opts.StateDir)
		configDSNRel = filepath.Base(configDSNFile)
		if err := database.WriteDSN(configDSNFile, dsn); err != nil {
			return Result{}, err
		}
		dsnOverride = dsn
	}
	st, _, err := openControlStore(ctx, opts.StateDir, opts.DatabaseMode, dsnOverride, configDSNFile)
	if err != nil {
		return Result{}, err
	}
	defer st.Close()
	if _, err := loadOrCreateSigningKey(ctx, st, masterKey, opts.StateDir); err != nil {
		return Result{}, err
	}
	cfg := Config{
		ListenAddr: opts.ListenAddr, StateDir: opts.StateDir, PublicURL: opts.PublicURL, AdminEmail: opts.AdminEmail,
		DNSListen: opts.DNSListen, IngressHTTPListen: opts.IngressHTTPListen, IngressHTTPSListen: opts.IngressHTTPSListen,
		ACMEEmail: opts.ACMEEmail, TLSCertFile: opts.TLSCertFile, TLSKeyFile: opts.TLSKeyFile, PublicIP: opts.PublicIP,
		InternalDomain: opts.InternalDomain, PublicIPResolvers: opts.PublicIPResolvers, DDNSIntervalSeconds: opts.DDNSIntervalSeconds,
		OVHDynHostEndpoint: opts.OVHDynHostEndpoint, OVHDynHostHostname: opts.OVHDynHostHostname,
		OVHDynHostLogin: opts.OVHDynHostLogin, OVHDynHostPasswordFile: opts.OVHDynHostPasswordFile,
		OVHAPIEndpoint: opts.OVHAPIEndpoint, OVHAPIZone: opts.OVHAPIZone, OVHAPISubDomain: opts.OVHAPISubDomain,
		OVHAPIApplicationKey: opts.OVHAPIApplicationKey, OVHAPIApplicationSecretFile: opts.OVHAPIApplicationSecretFile,
		OVHAPIConsumerKeyFile: opts.OVHAPIConsumerKeyFile, DNSProvidersFile: opts.DNSProvidersFile,
		DatabaseMode: parsed.Requested, DatabaseDSNFile: configDSNRel,
		AppUser: owner.User, AppGroup: owner.Group,
		EdgeEnabled: opts.EdgeEnabled, EdgeImage: opts.EdgeImage,
		EdgeHTTPPort: opts.EdgeHTTPPort, EdgeHTTPSPort: opts.EdgeHTTPSPort,
		EdgeMQTTTLSPort: opts.EdgeMQTTTLSPort, TLSTermination: opts.TLSTermination,
		AllowPlatformDomainOverlap: opts.AllowPlatformDomainOverlap,
		EdgeTrustedProxies:         append([]string(nil), opts.EdgeTrustedProxies...), EdgeAdminEmail: opts.EdgeAdminEmail,
	}
	normalizeEdgeConfig(&cfg, opts.AdminEmail)
	if cfg.EdgeEnabled && !edge.DefaultCorvusImagePinned(cfg.EdgeImage) {
		return Result{}, fmt.Errorf("image edge non épinglée: %q", cfg.EdgeImage)
	}
	if cfg.EdgeEnabled {
		if _, err := edge.NormalizeTLSTermination(cfg.TLSTermination); err != nil {
			return Result{}, err
		}
		if _, _, err := edge.NormalizeEdgeIngress(cfg.TLSTermination, opts.IngressHTTPListen, opts.IngressHTTPSListen); err != nil {
			return Result{}, err
		}
		if cfg.EdgeHTTPPort < 1024 || cfg.EdgeHTTPPort > 65535 || cfg.EdgeHTTPSPort < 1024 || cfg.EdgeHTTPSPort > 65535 || cfg.EdgeMQTTTLSPort < 1024 || cfg.EdgeMQTTTLSPort > 65535 ||
			cfg.EdgeHTTPPort == cfg.EdgeHTTPSPort || cfg.EdgeMQTTTLSPort == cfg.EdgeHTTPPort || cfg.EdgeMQTTTLSPort == cfg.EdgeHTTPSPort {
			return Result{}, fmt.Errorf("ports edge invalides: http=%d https=%d mqtt-tls=%d (ports >= 1024 distincts requis)", cfg.EdgeHTTPPort, cfg.EdgeHTTPSPort, cfg.EdgeMQTTTLSPort)
		}
	}
	raw, _ := json.MarshalIndent(cfg, "", "  ")
	if err := os.WriteFile(filepath.Join(opts.StateDir, "bootstrap.json"), raw, 0o600); err != nil {
		return Result{}, err
	}
	tokenPath := filepath.Join(opts.StateDir, "setup.token")
	tokenRaw, tokenErr := os.ReadFile(tokenPath)
	if tokenErr != nil && !os.IsNotExist(tokenErr) {
		return Result{}, tokenErr
	}
	hasAny, err := st.HasAnySetupToken(ctx)
	if err != nil {
		return Result{}, err
	}
	setupToken := strings.TrimSpace(string(tokenRaw))
	if !hasAny {
		if tokenErr != nil {
			buf := make([]byte, 32)
			if _, err := rand.Read(buf); err != nil {
				return Result{}, err
			}
			candidate := base64.RawURLEncoding.EncodeToString(buf)
			f, openErr := os.OpenFile(tokenPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
			if openErr == nil {
				_, writeErr := f.WriteString(candidate)
				closeErr := f.Close()
				if writeErr != nil {
					return Result{}, writeErr
				}
				if closeErr != nil {
					return Result{}, closeErr
				}
				setupToken = candidate
			} else if os.IsExist(openErr) {
				raw, readErr := os.ReadFile(tokenPath)
				if readErr != nil {
					return Result{}, readErr
				}
				setupToken = strings.TrimSpace(string(raw))
				if setupToken == "" {
					return Result{}, errors.New("setup.token vide")
				}
			} else {
				return Result{}, openErr
			}
		}
		if err := st.EnsureSetupToken(ctx, setupToken, time.Now().UTC()); err != nil {
			return Result{}, err
		}
		if _, active, matches, statusErr := st.SetupTokenStatus(ctx, setupToken); statusErr != nil {
			return Result{}, statusErr
		} else if !active || !matches {
			setupToken = ""
		}
	} else {
		_, active, matches, statusErr := st.SetupTokenStatus(ctx, setupToken)
		if statusErr != nil {
			return Result{}, statusErr
		}
		if !active || !matches {
			setupToken = ""
		}
	}
	res := Result{StateDir: opts.StateDir, SetupToken: setupToken, ListenAddr: opts.ListenAddr, PublicURL: opts.PublicURL, DatabaseMode: parsed.Requested}
	if opts.Systemd {
		path := "/etc/systemd/system/minicloudd.service"
		content := fmt.Sprintf("[Unit]\nDescription=MiniCloud control plane\nAfter=network.target\nStartLimitIntervalSec=0\n[Service]\nExecStart=/usr/local/bin/minicloudd --state-dir %s\nRestart=always\nKillMode=mixed\n[Install]\nWantedBy=multi-user.target\n", opts.StateDir)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return Result{}, err
		}
		res.SystemdUnitPath = path
	}
	return res, nil
}

func OpenServer(ctx context.Context, stateDir string) (*server.Server, error) {
	return OpenServerWithPKI(ctx, stateDir, nil)
}

// OpenServerWithPKI opens the control-plane API server using an existing PKI
// manager so the API and ingress share one CA lifecycle.
func OpenServerWithPKI(ctx context.Context, stateDir string, pkiMgr *pki.Manager) (*server.Server, error) {
	cfg, err := LoadConfig(stateDir)
	if err != nil {
		return nil, err
	}
	tokenRaw, err := os.ReadFile(filepath.Join(stateDir, "setup.token"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	key, err := loadOrCreateMasterKey(stateDir)
	if err != nil {
		return nil, err
	}
	st, _, err := openControlStore(ctx, stateDir, cfg.DatabaseMode, "", cfg.DatabaseDSNFile)
	if err != nil {
		return nil, err
	}
	if tenants, err := st.ListTenants(ctx); err == nil {
		for _, t := range tenants {
			_, _ = st.EnsureDefaultSubscription(ctx, t.UID)
			_, _ = st.EnsurePortalClient(ctx, t.UID)
			_, _ = st.EnsureCLIClient(ctx, t.UID)
			_, _ = st.EnsureGitClient(ctx, t.UID)
			_, _ = st.EnsureMeetClient(ctx, t.UID, strings.TrimRight(cfg.PublicURL, "/")+"/auth/meet/callback")
		}
	}
	signingKey, err := loadOrCreateSigningKey(ctx, st, key, stateDir)
	if err != nil {
		_ = st.Close()
		return nil, err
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
	rtDriver, err := backends.Open(backends.Options{
		StateDir: stateDir, AppUser: cfg.AppUser, AppGroup: cfg.AppGroup,
		SystemdDir: os.Getenv("MINICLOUD_SYSTEMD_DIR"), InternalDomain: cfg.InternalDomain,
	})
	if err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("runtime local-systemd-podman: %w", err)
	}
	q := quota.NewService(st)
	rsvc := resources.NewService(st, cat, ops, al, q)
	rsvc.SetSecretsService(secSvc)
	if cfg.EdgeEnabled {
		rsvc.EnableEdgePolicy(edge.PublicHost(cfg.PublicURL), cfg.InternalDomain)
		rsvc.AllowPlatformDomainOverlap(cfg.AllowPlatformDomainOverlap)
	}
	if err := providers.RegisterAll(cat, rsvc, rtDriver, secSvc, st, stateDir); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("providers: %w", err)
	}
	embeddedRegistry, err := ensureEmbeddedRegistry(ctx, stateDir, rtDriver, cfg.PublicURL, cfg.InternalDomain)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	sharedRuntime, err := openSharedServicesRuntimeWithStoreAndConfig(ctx, stateDir, rtDriver, secSvc, st, rsvc, cfg.PublicURL, cfg.PublicIP)
	if err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("sharedservices: %w", err)
	}
	pipelinesMgr, err := openPipelinesSaaSManager(sharedRuntime, rtDriver, secSvc, stateDir)
	if err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("pipelines: %w", err)
	}
	sched := jobs.NewScheduler(st, al)
	if err := sched.Register(jobs.NewSharedDirectoryHandler(st, sharedRuntime, secSvc)); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("jobs: %w", err)
	}
	if err := sched.Register(controller.NewPaasDirectoryHandler(st, rsvc)); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("jobs: %w", err)
	}
	if err := sched.Register(controller.NewWorkloadReleaseHandler(st, rsvc)); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("jobs: %w", err)
	}
	var pipelinesSaaSManager jobs.PipelinesSaaSManager
	if pipelinesMgr != nil {
		pipelinesSaaSManager = pipelinesMgr
	}
	if err := sched.Register(jobs.NewPipelinesSaaSHandler(pipelinesSaaSManager, setSvc)); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("jobs: %w", err)
	}
	if err := sched.Register(jobs.NewImageGCHandler(st, &jobs.PodmanImageReclaimer{}, 5)); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("jobs: %w", err)
	}
	var registryReclaimer jobs.RegistryReclaimer
	if r := registryGCReclaimer(stateDir, embeddedRegistry); r != nil {
		registryReclaimer = r
	}
	if err := sched.Register(jobs.NewRegistryGCHandler(st, registryReclaimer, 10)); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("jobs: %w", err)
	}
	if err := sched.Register(jobs.NewJobHistoryCleanupHandler(st, 30*24*time.Hour)); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("jobs: %w", err)
	}
	if cfg.EdgeEnabled {
		edgeManager, err := edge.NewManager(edge.ManagerConfig{
			Store: st, Secrets: secSvc, Runtime: rtDriver, Audit: al,
			PublicURL: cfg.PublicURL, AdminEmail: cfg.EdgeAdminEmail, ACMEEmail: cfg.ACMEEmail,
			Image: cfg.EdgeImage, InternalDomain: cfg.InternalDomain,
			InternalIngressListen: cfg.IngressHTTPSListen, PublicIngressHTTPListen: cfg.IngressHTTPListen,
			PublicMQTTTLSListen: edge.DefaultPublicMQTTTLSListen,
			TLSProvider:         cfg.TLSTermination, HTTPPort: cfg.EdgeHTTPPort, HTTPSPort: cfg.EdgeHTTPSPort, MQTTTLSPort: cfg.EdgeMQTTTLSPort,
			ChatC2SPublicPort: edge.DefaultCorvusXMPPTLSHostPort, ChatC2SForwardPort: sharedChatC2SForwardPort(sharedRuntime),
			ChatBridgePort: edge.DefaultCorvusXMPPBridgePort, ChatTURNForwardPort: sharedChatTURNForwardPort(sharedRuntime),
			TrustedProxies: cfg.EdgeTrustedProxies, StateDir: stateDir,
		})
		if err != nil {
			_ = st.Close()
			return nil, fmt.Errorf("edge: %w", err)
		}
		for _, h := range []jobs.Handler{edge.NewBootstrapJob(edgeManager), edge.NewSyncJob(edgeManager), edge.NewHealthJob(edgeManager), edge.NewBackupJob(edgeManager)} {
			if err := sched.Register(h); err != nil {
				_ = st.Close()
				return nil, fmt.Errorf("jobs: %w", err)
			}
		}
	}
	tokSvc := auth.NewTokenService(st)
	owner, ownerErr := account.Resolve(cfg.AppUser, cfg.AppGroup)
	if ownerErr != nil {
		_ = st.Close()
		return nil, fmt.Errorf("compte propriétaire des conteneurs: %w", ownerErr)
	}
	// The local systemd/Podman driver restarts a resource unit after a secret
	// rotation is confirmed projected; expose it as the Restarter capability so
	// the server rotation scheduler can drive it.
	var restarter cloudruntime.Restarter
	if r, ok := rtDriver.(cloudruntime.Restarter); ok {
		restarter = r
	}
	return server.New(server.Config{ListenAddr: cfg.ListenAddr, StateDir: stateDir, PublicURL: cfg.PublicURL, InternalDomain: cfg.InternalDomain, CAFile: os.Getenv("MINICLOUD_CA_FILE"), AppUID: owner.UID, AppGID: owner.GID}, server.Deps{Store: st, Settings: setSvc, Secrets: secSvc, Vault: vaultSvc, Transit: transitSvc, MFA: mfaSvc, Audit: al, Auth: &auth.Chain{Tokens: tokSvc}, Tokens: tokSvc, Catalog: cat, Quota: q, Ops: ops, Resources: rsvc, Jobs: sched, SharedServices: sharedRuntime, PipelinesSaaS: pipelinesMgr, Runtime: restarter, SetupToken: strings.TrimSpace(string(tokenRaw)), SigningKey: signingKey, PKI: pkiMgr})
}

// OpenController builds the background auto-administration engine over the
// shared control-plane database.
func OpenController(ctx context.Context, stateDir string) (*controller.Engine, error) {
	cfg, err := LoadConfig(stateDir)
	if err != nil {
		return nil, err
	}
	key, err := loadOrCreateMasterKey(stateDir)
	if err != nil {
		return nil, err
	}
	st, _, err := openControlStore(ctx, stateDir, cfg.DatabaseMode, "", cfg.DatabaseDSNFile)
	if err != nil {
		return nil, err
	}
	secSvc, _ := secrets.NewService(st, key)
	setSvc := settings.NewService(st, secSvc)
	al := audit.NewLogger(st)
	ops := operations.NewManager(st, al)
	cat := catalog.NewRegistry()
	rtDriver, err := backends.Open(backends.Options{
		StateDir: stateDir, AppUser: cfg.AppUser, AppGroup: cfg.AppGroup,
		SystemdDir: os.Getenv("MINICLOUD_SYSTEMD_DIR"), InternalDomain: cfg.InternalDomain,
	})
	if err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("runtime local-systemd-podman: %w", err)
	}
	q := quota.NewService(st)
	rsvc := resources.NewService(st, cat, ops, al, q)
	rsvc.SetSecretsService(secSvc)
	if cfg.EdgeEnabled {
		rsvc.EnableEdgePolicy(edge.PublicHost(cfg.PublicURL), cfg.InternalDomain)
		rsvc.AllowPlatformDomainOverlap(cfg.AllowPlatformDomainOverlap)
	}
	if err := providers.RegisterAll(cat, rsvc, rtDriver, secSvc, st, stateDir); err != nil {
		_ = st.Close()
		return nil, err
	}
	embeddedRegistry, err := ensureEmbeddedRegistry(ctx, stateDir, rtDriver, cfg.PublicURL, cfg.InternalDomain)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	sharedRuntime, err := openSharedServicesRuntimeWithStoreAndConfig(ctx, stateDir, rtDriver, secSvc, st, rsvc, cfg.PublicURL, cfg.PublicIP)
	if err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("sharedservices: %w", err)
	}
	pipelinesMgr, err := openPipelinesSaaSManager(sharedRuntime, rtDriver, secSvc, stateDir)
	if err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("pipelines: %w", err)
	}
	sched := jobs.NewScheduler(st, al)
	if err := sched.Register(jobs.NewSharedDirectoryHandler(st, sharedRuntime, secSvc)); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("jobs: %w", err)
	}
	if err := sched.Register(controller.NewPaasDirectoryHandler(st, rsvc)); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("jobs: %w", err)
	}
	if err := sched.Register(controller.NewWorkloadReleaseHandler(st, rsvc)); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("jobs: %w", err)
	}
	var pipelinesSaaSManager jobs.PipelinesSaaSManager
	if pipelinesMgr != nil {
		pipelinesSaaSManager = pipelinesMgr
	}
	if err := sched.Register(jobs.NewPipelinesSaaSHandler(pipelinesSaaSManager, setSvc)); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("jobs: %w", err)
	}
	if err := sched.Register(jobs.NewImageGCHandler(st, &jobs.PodmanImageReclaimer{}, 5)); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("jobs: %w", err)
	}
	var registryReclaimer jobs.RegistryReclaimer
	if r := registryGCReclaimer(stateDir, embeddedRegistry); r != nil {
		registryReclaimer = r
	}
	if err := sched.Register(jobs.NewRegistryGCHandler(st, registryReclaimer, 10)); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("jobs: %w", err)
	}
	if err := sched.Register(jobs.NewJobHistoryCleanupHandler(st, 30*24*time.Hour)); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("jobs: %w", err)
	}
	if cfg.EdgeEnabled {
		edgeManager, err := edge.NewManager(edge.ManagerConfig{
			Store: st, Secrets: secSvc, Runtime: rtDriver, Audit: al,
			PublicURL: cfg.PublicURL, AdminEmail: cfg.EdgeAdminEmail, ACMEEmail: cfg.ACMEEmail,
			Image: cfg.EdgeImage, InternalDomain: cfg.InternalDomain,
			InternalIngressListen: cfg.IngressHTTPSListen, PublicIngressHTTPListen: cfg.IngressHTTPListen,
			PublicMQTTTLSListen: edge.DefaultPublicMQTTTLSListen,
			TLSProvider:         cfg.TLSTermination, HTTPPort: cfg.EdgeHTTPPort, HTTPSPort: cfg.EdgeHTTPSPort, MQTTTLSPort: cfg.EdgeMQTTTLSPort,
			ChatC2SPublicPort: edge.DefaultCorvusXMPPTLSHostPort, ChatC2SForwardPort: sharedChatC2SForwardPort(sharedRuntime),
			ChatBridgePort: edge.DefaultCorvusXMPPBridgePort, ChatTURNForwardPort: sharedChatTURNForwardPort(sharedRuntime),
			TrustedProxies: cfg.EdgeTrustedProxies, StateDir: stateDir,
		})
		if err != nil {
			_ = st.Close()
			return nil, fmt.Errorf("edge: %w", err)
		}
		for _, h := range []jobs.Handler{edge.NewBootstrapJob(edgeManager), edge.NewSyncJob(edgeManager), edge.NewHealthJob(edgeManager), edge.NewBackupJob(edgeManager)} {
			if err := sched.Register(h); err != nil {
				_ = st.Close()
				return nil, fmt.Errorf("jobs: %w", err)
			}
		}
	}
	return controller.New(controller.Deps{Store: st, Settings: setSvc, Audit: al, Ops: ops, Resources: rsvc, Catalog: cat, Secrets: secSvc, DBStudio: dbstudio.NewReconciler(st, rsvc, secSvc), Jobs: sched}), nil
}
