package database

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/philipota/minicloud/internal/images"
)

const (
	ModeSQLite             = "sqlite"
	ModeMariaDB            = "mariadb"
	ModePostgreSQL         = "postgresql"
	ModeMariaDBExternal    = "mariadb-external"
	ModePostgreSQLExternal = "postgresql-external"
	ModeTiDBExternal       = "tidb-external"
)

var ErrInvalidMode = errors.New("mode de base de données invalide")

type ModeInfo struct {
	Mode     string
	Driver   string
	External bool
	Managed  bool
	Engine   string
}

// ParseMode normalise et valide un mode de base du control plane.
func ParseMode(raw string) (ModeInfo, error) {
	mode := strings.ToLower(strings.TrimSpace(raw))
	if mode == "" {
		mode = ModeSQLite
	}
	switch mode {
	case ModeSQLite:
		return ModeInfo{Mode: mode, Driver: "sqlite", Managed: true, Engine: "sqlite"}, nil
	case ModeMariaDB:
		return ModeInfo{Mode: mode, Driver: "mysql", Managed: true, Engine: "mariadb"}, nil
	case ModePostgreSQL:
		return ModeInfo{Mode: mode, Driver: "postgresql", Managed: true, Engine: "postgresql"}, nil
	case ModeMariaDBExternal:
		return ModeInfo{Mode: ModeMariaDBExternal, Driver: "mysql", External: true, Engine: "mariadb"}, nil
	case ModePostgreSQLExternal:
		return ModeInfo{Mode: ModePostgreSQLExternal, Driver: "postgresql", External: true, Engine: "postgresql"}, nil
	case ModeTiDBExternal:
		return ModeInfo{Mode: ModeTiDBExternal, Driver: "mysql", External: true, Engine: "tidb"}, nil
	default:
		return ModeInfo{}, fmt.Errorf("%w: %q", ErrInvalidMode, raw)
	}
}

// ParsedMode conserve le nom de mode demandé (y compris les variantes externes).
type ParsedMode struct {
	Requested string
	Info      ModeInfo
}

func Parse(raw string) (ParsedMode, error) {
	requested := strings.ToLower(strings.TrimSpace(raw))
	if requested == "" {
		requested = ModeSQLite
	}
	info, err := ParseMode(requested)
	if err != nil {
		return ParsedMode{}, err
	}
	return ParsedMode{Requested: requested, Info: info}, nil
}

func AvailableModes() []string {
	return []string{
		ModeSQLite,
		ModeMariaDBExternal,
		ModePostgreSQLExternal,
		ModeTiDBExternal,
		ModeMariaDB,
		ModePostgreSQL,
	}
}

func ValidMode(raw string) bool {
	_, err := Parse(raw)
	return err == nil
}

func DSNPath(stateDir string) string {
	return filepath.Join(stateDir, "database.dsn")
}

func ConfigPath(stateDir string) string {
	return filepath.Join(stateDir, "database.json")
}

// WriteDSN écrit le DSN avec des permissions 0600.
func WriteDSN(path, dsn string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.TrimSpace(dsn)), 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func ReadDSN(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(raw)), nil
}

// Images et ports par défaut des bases managées localement.
func ManagedImage(engine string) string {
	switch engine {
	case "postgresql":
		return images.Postgres17
	case "mariadb":
		return images.MariaDB114
	default:
		return ""
	}
}

func ManagedPort(engine string) int {
	switch engine {
	case "postgresql":
		return 5432
	case "mariadb":
		return 3306
	default:
		return 0
	}
}

func ManagedUID(engine string) string {
	return "control-plane-db-" + engine
}

func ManagedUnitName(engine string) string {
	return "minicloud-" + ManagedUID(engine) + ".service"
}

func IsExternalMode(raw string) bool {
	p, err := Parse(raw)
	return err == nil && p.Info.External
}

func IsManagedLocalMode(raw string) bool {
	p, err := Parse(raw)
	return err == nil && p.Info.Managed && p.Info.Driver != "sqlite"
}
