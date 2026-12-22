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

	cloudruntime "github.com/philipota/arp-homelab/cloud/internal/runtime"
	"github.com/philipota/arp-homelab/cloud/internal/runtime/unix"
	"github.com/philipota/arp-homelab/cloud/internal/store"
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
	SystemdDir  string
	RuntimeBin  string
	OwnerUser   string
	OwnerGroup  string
	Runner      unix.Runner
	Preparer    unix.ImagePreparer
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

func ManagedDSN(engine string, port int, appPassword string) string {
	if engine == "postgresql" {
		u := &url.URL{Scheme: "postgres", User: url.UserPassword("minicloud", appPassword), Host: "127.0.0.1:" + strconv.Itoa(port), Path: "/minicloud"}
		q := u.Query()
		q.Set("sslmode", "disable")
		u.RawQuery = q.Encode()
		return u.String()
	}
	return fmt.Sprintf("minicloud:%s@tcp(127.0.0.1:%d)/minicloud?parseTime=true&loc=UTC", appPassword, port)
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
	return ManagedDSN(st.Engine, st.Port, creds.App), nil
}

// BuildManagedSpec construit la spec OCI/systemd du service de base local.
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
		spec.Command = []string{"/usr/local/bin/docker-entrypoint.sh"}
		spec.Args = []string{"postgres", "-p", strconv.Itoa(port), "-c", "listen_addresses=127.0.0.1"}
		spec.Env = map[string]string{"POSTGRES_USER": "minicloud", "POSTGRES_DB": "minicloud"}
		spec.SecretEnv = map[string]string{"POSTGRES_PASSWORD": creds.App}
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
// runtime OCI/systemd de MiniCloud et retourne le DSN du control plane.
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
	driver, err := unix.New(unix.Config{
		StateDir: opts.StateDir, SystemdDir: opts.SystemdDir, RuntimeBin: opts.RuntimeBin,
		OwnerUser: opts.OwnerUser, OwnerGroup: opts.OwnerGroup,
		Runner: opts.Runner, Preparer: opts.Preparer,
	})
	if err != nil {
		return "", err
	}
	if _, err := driver.Ensure(ctx, spec); err != nil {
		return "", fmt.Errorf("démarrage base managée %s: %w", parsed.Info.Engine, err)
	}
	dsn := ManagedDSN(parsed.Info.Engine, state.Port, creds.App)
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
	driver, err := unix.New(unix.Config{
		StateDir: opts.StateDir, SystemdDir: opts.SystemdDir, RuntimeBin: opts.RuntimeBin,
		OwnerUser: opts.OwnerUser, OwnerGroup: opts.OwnerGroup,
		Runner: opts.Runner, Preparer: opts.Preparer,
	})
	if err != nil {
		return err
	}
	if err := driver.Delete(ctx, state.UID); err != nil {
		return err
	}
	_ = os.Remove(ConfigPath(opts.StateDir))
	_ = os.Remove(credentialsPath(opts.StateDir))
	return nil
}

// ObserveManaged indique si le service de base managée est actif.
func ObserveManaged(ctx context.Context, opts RuntimeOptions, rawMode string) (bool, error) {
	state, err := LoadManagedState(opts.StateDir)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	driver, err := unix.New(unix.Config{
		StateDir: opts.StateDir, SystemdDir: opts.SystemdDir, RuntimeBin: opts.RuntimeBin,
		OwnerUser: opts.OwnerUser, OwnerGroup: opts.OwnerGroup,
		Runner: opts.Runner, Preparer: opts.Preparer,
	})
	if err != nil {
		return false, err
	}
	obs, err := driver.Observe(ctx, state.UID)
	if err != nil {
		return false, err
	}
	return obs.Running, nil
}
