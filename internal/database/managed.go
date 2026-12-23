package database

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/pki"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/store"
)

type ManagedState struct {
	Mode      string    `json:"mode"`
	Engine    string    `json:"engine"`
	UID       string    `json:"uid"`
	Port      int       `json:"port"`
	Image     string    `json:"image"`
	CreatedAt time.Time `json:"createdAt"`
}

type managedCredentials struct {
	App  string `json:"app"`
	Root string `json:"root,omitempty"`
}

type RuntimeOptions struct {
	StateDir    string
	Runtime     cloudruntime.Runtime
	WaitTimeout time.Duration
	SkipWait    bool
}

func credentialsPath(stateDir string) string {
	return filepath.Join(stateDir, "database.credentials.json")
}

func LoadManagedState(stateDir string) (ManagedState, error) {
	raw, err := os.ReadFile(ConfigPath(stateDir))
	if err != nil {
		return ManagedState{}, err
	}
	var st ManagedState
	if err := json.Unmarshal(raw, &st); err != nil {
		return ManagedState{}, err
	}
	return st, nil
}

func saveManagedState(stateDir string, st ManagedState) error {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	path := ConfigPath(stateDir)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func randomSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func loadOrCreateCredentials(stateDir, engine string) (managedCredentials, error) {
	path := credentialsPath(stateDir)
	if raw, err := os.ReadFile(path); err == nil {
		var creds managedCredentials
		if err := json.Unmarshal(raw, &creds); err != nil {
			return managedCredentials{}, err
		}
		if creds.App == "" || (engine == "mariadb" && creds.Root == "") {
			return managedCredentials{}, errors.New("identifiants de base managée incomplets")
		}
		return creds, nil
	} else if !os.IsNotExist(err) {
		return managedCredentials{}, err
	}
	app, err := randomSecret()
	if err != nil {
		return managedCredentials{}, err
	}
	creds := managedCredentials{App: app}
	if engine == "mariadb" {
		root, err := randomSecret()
		if err != nil {
			return managedCredentials{}, err
		}
		creds.Root = root
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return managedCredentials{}, err
	}
	raw, _ := json.MarshalIndent(creds, "", "  ")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return managedCredentials{}, err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return managedCredentials{}, err
	}
	if err := os.Rename(tmp, path); err != nil {
		return managedCredentials{}, err
	}
	return creds, nil
}

func freeLoopbackPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

func managedDSN(engine string, port int, appPassword, rootCertPath string) string {
	if engine == "postgresql" {
		u := &url.URL{Scheme: "postgres", User: url.UserPassword("minicloud", appPassword), Host: "127.0.0.1:" + strconv.Itoa(port), Path: "/minicloud"}
		q := u.Query()
		q.Set("sslmode", "verify-full")
		if rootCertPath != "" {
			q.Set("sslrootcert", rootCertPath)
		}
		u.RawQuery = q.Encode()
		return u.String()
	}
	return fmt.Sprintf("minicloud:%s@tcp(127.0.0.1:%d)/minicloud?parseTime=true&loc=UTC", appPassword, port)
}

func ManagedDSN(engine string, port int, appPassword string) string {
	return managedDSN(engine, port, appPassword, "")
}

func ManagedUnitForMode(rawMode string) string {
	parsed, err := Parse(rawMode)
	if err != nil || !parsed.Info.Managed || parsed.Info.Driver == "sqlite" {
		return ""
	}
	return ManagedUnitName(parsed.Info.Engine)
}

func ManagedDSNForState(stateDir string) (string, error) {
	st, err := LoadManagedState(stateDir)
	if err != nil {
		return "", err
	}
	creds, err := loadOrCreateCredentials(stateDir, st.Engine)
	if err != nil {
		return "", err
	}
	rootPath := ""
	if st.Engine == "postgresql" {
		rootPath = filepath.Join(stateDir, "pki", "trust-bundle.pem")
	}
	return managedDSN(st.Engine, st.Port, creds.App, rootPath), nil
}

func postgresTLSFiles(stateDir string) ([]cloudruntime.FileMount, error) {
	pkiMgr, err := pki.NewManager(stateDir)
	if err != nil {
		return nil, err
	}
	if err := pkiMgr.Ensure(); err != nil {
		return nil, err
	}
	req := pki.CertificateRequest{
		CommonName:  "localhost",
		DNSNames:    []string{"localhost"},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		ServerAuth:  true,
	}
	issued, _, files, err := pkiMgr.EnsureLeaf("managed-postgresql", req, time.Time{})
	if err != nil {
		return nil, err
	}
	chain := issued.ChainPEM
	if len(chain) == 0 {
		if raw, rerr := os.ReadFile(files.ChainPath); rerr == nil {
			chain = raw
		}
	}
	fullChain := issued.FullChainPEM
	if len(fullChain) == 0 {
		fullChain = append(append([]byte{}, issued.CertificatePEM...), chain...)
	}
	caRaw, err := pkiMgr.TrustBundlePEM()
	if err != nil {
		return nil, err
	}
	hba := "# MiniCloud managed PostgreSQL: TLS-only TCP connections.\n" +
		"local all all trust\n" +
		"hostssl all all 127.0.0.1/32 scram-sha-256\n" +
		"hostssl all all ::1/128 scram-sha-256\n" +
		"hostnossl all all all reject\n"
	return []cloudruntime.FileMount{
		{Path: "/etc/minicloud/pg/server.crt", Content: string(fullChain), Mode: 0o644},
		{Path: "/etc/minicloud/pg/server.key", Content: string(issued.PrivateKeyPEM), Mode: 0o600, Secret: true},
		{Path: "/etc/minicloud/pg/ca.crt", Content: string(caRaw), Mode: 0o644},
		{Path: "/etc/minicloud/pg/pg_hba.conf", Content: hba, Mode: 0o644},
	}, nil
}

// BuildManagedSpec construit la spec de workload du service de base local.
func BuildManagedSpec(stateDir string, parsed ParsedMode, port int, creds managedCredentials) (cloudruntime.ServiceSpec, error) {
	img := ManagedImage(parsed.Info.Engine)
	if img == "" {
		return cloudruntime.ServiceSpec{}, fmt.Errorf("moteur managé non supporté: %s", parsed.Info.Engine)
	}
	uid := ManagedUID(parsed.Info.Engine)
	spec := cloudruntime.ServiceSpec{
		ResourceUID:   uid,
		Name:          "MiniCloud " + parsed.Info.Engine + " control plane database",
		Image:         img,
		HostNetwork:   true,
		Capabilities:  []string{"CAP_CHOWN", "CAP_SETUID", "CAP_SETGID", "CAP_DAC_OVERRIDE", "CAP_FOWNER"},
		CPUMillicores: 500,
		MemoryMB:      512,
		Ports:         []cloudruntime.Port{{Name: "db", ContainerPort: ManagedPort(parsed.Info.Engine), HostPort: port, Protocol: "tcp"}},
	}
	switch parsed.Info.Engine {
	case "postgresql":
		tlsFiles, err := postgresTLSFiles(stateDir)
		if err != nil {
			return cloudruntime.ServiceSpec{}, err
		}
		spec.Command = []string{"/usr/local/bin/docker-entrypoint.sh"}
		spec.Args = []string{
			"postgres", "-p", strconv.Itoa(port),
			"-c", "listen_addresses=127.0.0.1",
			"-c", "ssl=on",
			"-c", "ssl_cert_file=/etc/minicloud/pg/server.crt",
			"-c", "ssl_key_file=/etc/minicloud/pg/server.key",
			"-c", "ssl_ca_file=/etc/minicloud/pg/ca.crt",
			"-c", "hba_file=/etc/minicloud/pg/pg_hba.conf",
		}
		spec.Env = map[string]string{"POSTGRES_USER": "minicloud", "POSTGRES_DB": "minicloud"}
		spec.SecretEnv = map[string]string{"POSTGRES_PASSWORD": creds.App}
		spec.Files = tlsFiles
		spec.Volumes = []cloudruntime.Volume{{Name: "data", ContainerPath: "/var/lib/postgresql/data"}}
	case "mariadb":
		spec.Command = []string{"/usr/local/bin/docker-entrypoint.sh"}
		spec.Args = []string{"mariadbd", "--port=" + strconv.Itoa(port), "--bind-address=127.0.0.1"}
		spec.Env = map[string]string{"MARIADB_DATABASE": "minicloud", "MARIADB_USER": "minicloud"}
		spec.SecretEnv = map[string]string{"MARIADB_PASSWORD": creds.App, "MARIADB_ROOT_PASSWORD": creds.Root}
		spec.Volumes = []cloudruntime.Volume{{Name: "data", ContainerPath: "/var/lib/mysql"}}
	default:
		return cloudruntime.ServiceSpec{}, fmt.Errorf("moteur managé non supporté: %s", parsed.Info.Engine)
	}
	return spec, nil
}

func waitStoreReady(ctx context.Context, driver, dsn string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		st, err := store.OpenConfig(store.Config{Driver: driver, DSN: dsn, MaxOpenConns: 2, MaxIdleConns: 1})
		if err == nil {
			perr := st.Ping(ctx)
			_ = st.Close()
			if perr == nil {
				return nil
			}
			lastErr = perr
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("base managée non prête: %w", lastErr)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// EnsureManaged provisionne et démarre MariaDB/PostgreSQL localement via le
// runtime d'exécution injecté et retourne le DSN du control plane.
func EnsureManaged(ctx context.Context, opts RuntimeOptions, rawMode string) (string, error) {
	parsed, err := Parse(rawMode)
	if err != nil {
		return "", err
	}
	if !parsed.Info.Managed || parsed.Info.Driver == "sqlite" {
		return "", fmt.Errorf("mode %s non managé localement", rawMode)
	}
	if strings.TrimSpace(opts.StateDir) == "" {
		return "", errors.New("state dir requis pour la base managée")
	}
	if opts.Runtime == nil {
		return "", errors.New("runtime requis pour la base managée")
	}
	state, stateErr := LoadManagedState(opts.StateDir)
	exists := stateErr == nil
	if stateErr != nil && !os.IsNotExist(stateErr) {
		return "", stateErr
	}
	if exists && state.Mode != "" && state.Mode != parsed.Info.Engine {
		return "", fmt.Errorf("base managée déjà configurée en %s (demandé: %s)", state.Mode, parsed.Info.Engine)
	}
	creds, err := loadOrCreateCredentials(opts.StateDir, parsed.Info.Engine)
	if err != nil {
		return "", err
	}
	if !exists || state.Port <= 0 {
		port, perr := freeLoopbackPort()
		if perr != nil {
			return "", perr
		}
		if !exists {
			state = ManagedState{CreatedAt: time.Now().UTC()}
		}
		state.Mode = parsed.Info.Engine
		state.Engine = parsed.Info.Engine
		state.UID = ManagedUID(parsed.Info.Engine)
		state.Port = port
		state.Image = ManagedImage(parsed.Info.Engine)
	} else if state.Mode == "" {
		state.Mode = parsed.Info.Engine
		state.Engine = parsed.Info.Engine
		state.UID = ManagedUID(parsed.Info.Engine)
		state.Image = ManagedImage(parsed.Info.Engine)
	}
	if err := saveManagedState(opts.StateDir, state); err != nil {
		return "", err
	}
	spec, err := BuildManagedSpec(opts.StateDir, parsed, state.Port, creds)
	if err != nil {
		return "", err
	}
	if _, err := opts.Runtime.Ensure(ctx, spec); err != nil {
		return "", fmt.Errorf("démarrage base managée %s: %w", parsed.Info.Engine, err)
	}
	rootPath := ""
	if parsed.Info.Engine == "postgresql" {
		rootPath = filepath.Join(opts.StateDir, "pki", "trust-bundle.pem")
	}
	dsn := managedDSN(parsed.Info.Engine, state.Port, creds.App, rootPath)
	if !opts.SkipWait {
		if err := waitStoreReady(ctx, parsed.Info.Driver, dsn, opts.WaitTimeout); err != nil {
			return "", err
		}
	}
	return dsn, nil
}

func RemoveManaged(ctx context.Context, opts RuntimeOptions, rawMode string) error {
	parsed, err := Parse(rawMode)
	if err != nil {
		return err
	}
	if !parsed.Info.Managed || parsed.Info.Driver == "sqlite" {
		return fmt.Errorf("mode %s non managé localement", rawMode)
	}
	if opts.Runtime == nil {
		return errors.New("runtime requis pour la base managée")
	}
	state, err := LoadManagedState(opts.StateDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if state.Mode != "" && state.Mode != parsed.Info.Engine {
		return fmt.Errorf("service de base managée %s incompatible avec le mode demandé %s", state.Mode, rawMode)
	}
	if err := opts.Runtime.Delete(ctx, state.UID); err != nil {
		return err
	}
	_ = os.Remove(ConfigPath(opts.StateDir))
	_ = os.Remove(credentialsPath(opts.StateDir))
	return nil
}

// ObserveManaged indique si le service de base managée est actif.
func ObserveManaged(ctx context.Context, opts RuntimeOptions, rawMode string) (bool, error) {
	parsed, err := Parse(rawMode)
	if err != nil {
		return false, err
	}
	if !parsed.Info.Managed || parsed.Info.Driver == "sqlite" {
		return false, fmt.Errorf("mode %s non managé localement", rawMode)
	}
	if opts.Runtime == nil {
		return false, errors.New("runtime requis pour la base managée")
	}
	state, err := LoadManagedState(opts.StateDir)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	obs, err := opts.Runtime.Observe(ctx, state.UID)
	if err != nil {
		return false, err
	}
	return obs.Running, nil
}
