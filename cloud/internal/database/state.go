package database

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/philipota/arp-homelab/cloud/internal/store"
)

type stateBootstrapConfig struct {
	DatabaseMode    string `json:"databaseMode"`
	DatabaseDSNFile string `json:"databaseDsnFile"`
	AppUser         string `json:"appUser"`
	AppGroup        string `json:"appGroup"`
	RuntimeBackend  string `json:"runtimeBackend"`
}

// StateAppOwner retourne le compte propriétaire configuré dans bootstrap.json.
func StateAppOwner(stateDir string) (userName, groupName string) {
	raw, err := os.ReadFile(filepath.Join(stateDir, "bootstrap.json"))
	if err != nil {
		return "", ""
	}
	var cfg stateBootstrapConfig
	if json.Unmarshal(raw, &cfg) != nil {
		return "", ""
	}
	return strings.TrimSpace(cfg.AppUser), strings.TrimSpace(cfg.AppGroup)
}

// StateRuntimeBackend retourne le backend d'exécution persisté dans bootstrap.json.
func StateRuntimeBackend(stateDir string) string {
	raw, err := os.ReadFile(filepath.Join(stateDir, "bootstrap.json"))
	if err != nil {
		return ""
	}
	var cfg stateBootstrapConfig
	if json.Unmarshal(raw, &cfg) != nil {
		return ""
	}
	return strings.TrimSpace(cfg.RuntimeBackend)
}

// StateConfig retourne le mode et le fichier DSN configurés dans un state-dir.
func StateConfig(stateDir string) (ParsedMode, string, error) {
	raw, err := os.ReadFile(filepath.Join(stateDir, "bootstrap.json"))
	if err != nil {
		if os.IsNotExist(err) {
			parsed, perr := Parse(ModeSQLite)
			return parsed, "", perr
		}
		return ParsedMode{}, "", err
	}
	var cfg stateBootstrapConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return ParsedMode{}, "", err
	}
	parsed, err := Parse(cfg.DatabaseMode)
	if err != nil {
		return ParsedMode{}, "", err
	}
	dsnFile := strings.TrimSpace(cfg.DatabaseDSNFile)
	if parsed.Info.Driver == "sqlite" {
		return parsed, "", nil
	}
	if dsnFile == "" {
		dsnFile = DSNPath(stateDir)
	} else if !filepath.IsAbs(dsnFile) {
		dsnFile = filepath.Join(stateDir, dsnFile)
	}
	return parsed, dsnFile, nil
}

func StateDSN(stateDir, dsnFile string) (string, error) {
	if env := strings.TrimSpace(os.Getenv("MINICLOUD_DATABASE_URL")); env != "" {
		return env, nil
	}
	if dsnFile == "" {
		dsnFile = DSNPath(stateDir)
	}
	raw, err := os.ReadFile(dsnFile)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(raw)), nil
}

// OpenStateStore ouvre et migre la base d'un state-dir selon bootstrap.json.
func OpenStateStore(ctx context.Context, stateDir string) (*store.Store, ParsedMode, error) {
	parsed, dsnFile, err := StateConfig(stateDir)
	if err != nil {
		return nil, parsed, err
	}
	if parsed.Info.Driver == "sqlite" {
		st, err := store.Open("file:" + filepath.Join(stateDir, "state.db"))
		if err != nil {
			return nil, parsed, err
		}
		if err := st.Migrate(ctx); err != nil {
			_ = st.Close()
			return nil, parsed, err
		}
		return st, parsed, nil
	}
	dsn, err := StateDSN(stateDir, dsnFile)
	if err != nil || strings.TrimSpace(dsn) == "" {
		if err == nil {
			err = errors.New("DSN vide")
		}
		return nil, parsed, fmt.Errorf("base %s: %w", parsed.Requested, err)
	}
	st, err := store.OpenConfig(store.Config{Driver: parsed.Info.Driver, DSN: dsn})
	if err != nil {
		return nil, parsed, err
	}
	if err := st.Ping(ctx); err != nil {
		_ = st.Close()
		return nil, parsed, err
	}
	if err := st.Migrate(ctx); err != nil {
		_ = st.Close()
		return nil, parsed, err
	}
	return st, parsed, nil
}
