package lifecycle

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/database"
)

func restoreReleaseLinks(prefix, current, previous string) error {
	var firstErr error
	if current != "" {
		if err := setLink(prefix, "current", current); err != nil {
			firstErr = err
		}
	} else {
		_ = os.Remove(linkPath(prefix, "current"))
	}
	if previous != "" {
		if err := setLink(prefix, "previous", previous); err != nil && firstErr == nil {
			firstErr = err
		}
	} else {
		_ = os.Remove(linkPath(prefix, "previous"))
	}
	return firstErr
}

func restoreUnitFile(unitPath string, raw []byte, readErr error) error {
	if readErr == nil {
		if err := os.WriteFile(unitPath, raw, 0o644); err != nil {
			return err
		}
		return nil
	}
	if _, statErr := os.Stat(unitPath); statErr == nil {
		if err := os.Remove(unitPath); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func (m *Manager) Update(ctx context.Context, opts InstallOptions) (Status, error) {
	prefix := defaultPrefix(opts.Prefix)
	existing, err := LoadInstallConfig(prefix)
	if err != nil {
		return Status{}, fmt.Errorf("MiniCloud n'est pas installé dans %s: %w", prefix, err)
	}
	oldParsed, _ := database.Parse(existing.DatabaseMode)
	newCfg := opts.configFrom(&existing)
	newParsed, parseErr := database.Parse(newCfg.DatabaseMode)
	if parseErr == nil && oldParsed.Requested != newParsed.Requested {
		// A database engine migration (sqlite -> managed PostgreSQL/MariaDB)
		// needs the logical export/import transaction implemented by Install.
		return m.Install(ctx, opts)
	}
	oldCfg := existing
	cfg := newCfg
	oldBootstrapRaw, oldBootstrapErr := os.ReadFile(filepath.Join(cfg.StateDir, "bootstrap.json"))
	oldCurrent, _ := currentVersionLink(prefix, "current")
	if oldCurrent == "" {
		oldCurrent = cfg.Version
	}
	oldPrevious, _ := currentVersionLink(prefix, "previous")
	fetched, err := ResolveArchive(ctx, m.httpClient(), opts.Archive, opts.SHA256, opts.GitHubRepo, opts.Version)
	if err != nil {
		return Status{}, err
	}
	if fetched.Cleanup != nil {
		defer fetched.Cleanup()
	}
	version, err := archiveVersion(fetched, opts.Version)
	if err != nil {
		return Status{}, err
	}
	if opts.DryRun {
		cfg.Version = oldCurrent
		return Status{Prefix: prefix, Current: oldCurrent, Previous: oldPrevious, Config: cfg, HealthURL: HealthURL(cfg.Listen)}, nil
	}
	if version == oldCurrent {
		return Status{}, fmt.Errorf("la version %s est déjà installée", version)
	}
	serviceActive := !cfg.NoSystemd && !opts.NoStart
	unitPath := filepath.Join(cfg.SystemdDir, "minicloudd.service")
	oldUnitRaw, oldUnitErr := os.ReadFile(unitPath)
	if serviceActive {
		m.stopService(ctx, cfg)
	}
	snapshot, err := SnapshotState(ctx, cfg.StateDir, oldCurrent, version)
	if err != nil {
		if serviceActive {
			if startErr := m.startService(ctx, oldCfg, false); startErr != nil {
				return Status{}, fmt.Errorf("snapshot: %w; redémarrage: %v", err, startErr)
			}
			if healthErr := m.checkHealthStartup(ctx, oldCfg.Listen); healthErr != nil {
				return Status{}, fmt.Errorf("snapshot: %w; healthcheck: %v", err, healthErr)
			}
		}
		return Status{}, err
	}
	rollback := func(cause error) error {
		if serviceActive {
			m.stopService(ctx, cfg)
		}
		var problems []string
		if err := restoreReleaseLinks(prefix, oldCurrent, oldPrevious); err != nil {
			problems = append(problems, "liens: "+err.Error())
		}
		if err := SaveInstallConfig(oldCfg); err != nil {
			problems = append(problems, "install.json: "+err.Error())
		}
		bootstrapPath := filepath.Join(oldCfg.StateDir, "bootstrap.json")
		if oldBootstrapErr == nil {
			if err := os.WriteFile(bootstrapPath, oldBootstrapRaw, 0o600); err != nil {
				problems = append(problems, "bootstrap.json: "+err.Error())
			}
		} else if !os.IsNotExist(oldBootstrapErr) {
			problems = append(problems, "bootstrap.json: "+oldBootstrapErr.Error())
		}
		if err := restoreUnitFile(unitPath, oldUnitRaw, oldUnitErr); err != nil {
			problems = append(problems, "unité: "+err.Error())
		}
		if !database.IsExternalMode(cfg.DatabaseMode) {
			if database.IsManagedLocalMode(cfg.DatabaseMode) && !cfg.NoSystemd {
				if ropts, rerr := m.managedRuntimeOptions(cfg); rerr != nil {
					problems = append(problems, "base managée: "+rerr.Error())
				} else if _, err := database.EnsureManaged(ctx, ropts, cfg.DatabaseMode); err != nil {
					problems = append(problems, "base managée: "+err.Error())
				}
			}
			if err := RestoreSnapshot(cfg.StateDir, snapshot); err != nil {
				problems = append(problems, "état: "+err.Error())
			}
		}
		if serviceActive {
			if err := m.startService(ctx, oldCfg, false); err != nil {
				problems = append(problems, "redémarrage: "+err.Error())
			} else if err := m.checkHealthStartup(ctx, oldCfg.Listen); err != nil {
				problems = append(problems, "healthcheck: "+err.Error())
			}
		}
		if len(problems) > 0 {
			return fmt.Errorf("mise à jour échouée (%v) et rollback incomplet: %s", cause, strings.Join(problems, "; "))
		}
		return fmt.Errorf("mise à jour échouée, rollback automatique effectué: %w", cause)
	}
	installedVersion, err := installReleaseTree(prefix, fetched.Path, version)
	if err != nil {
		return Status{}, rollback(err)
	}
	if err := setLink(prefix, "previous", oldCurrent); err != nil {
		return Status{}, rollback(err)
	}
	if err := setLink(prefix, "current", installedVersion); err != nil {
		return Status{}, rollback(err)
	}
	cfg.Version = installedVersion
	cfg.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	dsnOverride, err := m.prepareDatabase(ctx, cfg, opts)
	if err != nil {
		return Status{}, rollback(err)
	}
	if _, err := m.bootstrapState(ctx, cfg, dsnOverride); err != nil {
		return Status{}, rollback(err)
	}
	if err := SaveInstallConfig(cfg); err != nil {
		return Status{}, rollback(err)
	}
	if !cfg.NoSystemd {
		if _, err := WriteSystemdUnitFor(cfg.SystemdDir, prefix, cfg.StateDir, cfg.DatabaseMode, cfg.Rootless); err != nil {
			return Status{}, rollback(err)
		}
	}
	if serviceActive {
		if err := m.startService(ctx, cfg, false); err != nil {
			return Status{}, rollback(err)
		}
		if err := m.checkHealthStartup(ctx, cfg.Listen); err != nil {
			return Status{}, rollback(err)
		}
	}
	m.pruneSnapshots(cfg.StateDir, 5)
	pruneReleaseDirs(prefix)
	return m.Status(ctx, prefix)
}

func (m *Manager) pruneSnapshots(stateDir string, keep int) {
	list := ListSnapshots(stateDir)
	if keep <= 0 || len(list) <= keep {
		return
	}
	for _, path := range list[keep:] {
		_ = os.Remove(path)
	}
}

func (m *Manager) Rollback(ctx context.Context, opts InstallOptions) (Status, error) {
	prefix := defaultPrefix(opts.Prefix)
	cfg, err := LoadInstallConfig(prefix)
	if err != nil {
		return Status{}, err
	}
	cur, err := currentVersionLink(prefix, "current")
	if err != nil {
		return Status{}, err
	}
	prev, err := currentVersionLink(prefix, "previous")
	if err != nil || prev == "" {
		return Status{}, fmt.Errorf("aucune release précédente à restaurer")
	}
	if opts.RestoreState && !opts.Yes {
		return Status{}, fmt.Errorf("--yes requis pour restaurer l'état avec le rollback")
	}
	var snapshot string
	if opts.RestoreState {
		snapshot, err = LatestSnapshotFor(cfg.StateDir, prev, cur)
		if err != nil {
			return Status{}, err
		}
	}
	serviceActive := !cfg.NoSystemd && !opts.NoStart
	oldCfg := cfg
	unitPath := filepath.Join(cfg.SystemdDir, "minicloudd.service")
	oldUnitRaw, oldUnitErr := os.ReadFile(unitPath)
	if serviceActive {
		m.stopService(ctx, cfg)
	}
	var safetySnapshot string
	if opts.RestoreState {
		safetySnapshot, err = SnapshotSafety(ctx, cfg.StateDir, cur, "rollback-"+prev)
		if err != nil {
			if serviceActive {
				if startErr := m.startService(ctx, oldCfg, false); startErr != nil {
					return Status{}, fmt.Errorf("snapshot de sécurité: %w; redémarrage: %v", err, startErr)
				}
			}
			return Status{}, err
		}
	}
	rollbackErr := func(cause error) error {
		if serviceActive {
			m.stopService(ctx, cfg)
		}
		var problems []string
		if err := restoreReleaseLinks(prefix, cur, prev); err != nil {
			problems = append(problems, "liens: "+err.Error())
		}
		if err := SaveInstallConfig(oldCfg); err != nil {
			problems = append(problems, "install.json: "+err.Error())
		}
		if err := restoreUnitFile(unitPath, oldUnitRaw, oldUnitErr); err != nil {
			problems = append(problems, "unité: "+err.Error())
		}
		if opts.RestoreState && safetySnapshot != "" {
			if err := RestoreSnapshot(cfg.StateDir, safetySnapshot); err != nil {
				problems = append(problems, "état: "+err.Error())
			}
		}
		if serviceActive {
			if err := m.startService(ctx, oldCfg, false); err != nil {
				problems = append(problems, "redémarrage: "+err.Error())
			} else if err := m.checkHealthStartup(ctx, oldCfg.Listen); err != nil {
				problems = append(problems, "healthcheck: "+err.Error())
			}
		}
		if len(problems) > 0 {
			return fmt.Errorf("rollback échoué (%v) et état précédent incomplet: %s", cause, strings.Join(problems, "; "))
		}
		return fmt.Errorf("rollback échoué, état précédent conservé: %w", cause)
	}
	if err := setLink(prefix, "current", prev); err != nil {
		return Status{}, rollbackErr(err)
	}
	if err := setLink(prefix, "previous", cur); err != nil {
		return Status{}, rollbackErr(err)
	}
	cfg.Version = prev
	cfg.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := SaveInstallConfig(cfg); err != nil {
		return Status{}, rollbackErr(err)
	}
	if opts.RestoreState {
		if database.IsManagedLocalMode(cfg.DatabaseMode) && !cfg.NoSystemd {
			ropts, err := m.managedRuntimeOptions(cfg)
			if err != nil {
				return Status{}, rollbackErr(err)
			}
			if _, err := database.EnsureManaged(ctx, ropts, cfg.DatabaseMode); err != nil {
				return Status{}, rollbackErr(err)
			}
		}
		if err := RestoreSnapshot(cfg.StateDir, snapshot); err != nil {
			return Status{}, rollbackErr(err)
		}
	}
	if !cfg.NoSystemd {
		if _, err := WriteSystemdUnitFor(cfg.SystemdDir, prefix, cfg.StateDir, cfg.DatabaseMode, cfg.Rootless); err != nil {
			return Status{}, rollbackErr(err)
		}
	}
	if serviceActive {
		if err := m.startService(ctx, cfg, false); err != nil {
			return Status{}, rollbackErr(err)
		}
		if err := m.checkHealthStartup(ctx, cfg.Listen); err != nil {
			return Status{}, rollbackErr(err)
		}
	}
	pruneReleaseDirs(prefix)
	return m.Status(ctx, prefix)
}
