package lifecycle

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (m *Manager) Update(ctx context.Context, opts InstallOptions) (Status, error) {
	prefix := defaultPrefix(opts.Prefix)
	cfg, err := LoadInstallConfig(prefix)
	if err != nil {
		return Status{}, fmt.Errorf("MiniCloud n'est pas installé dans %s: %w", prefix, err)
	}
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
	version := fetched.Version
	if version == "" {
		version = strings.TrimPrefix(opts.Version, "v")
	}
	if opts.DryRun {
		return Status{Prefix: prefix, Current: oldCurrent, Previous: oldPrevious, Config: cfg}, nil
	}
	if version == oldCurrent {
		return Status{}, fmt.Errorf("la version %s est déjà installée", version)
	}
	serviceActive := !cfg.NoSystemd && !opts.NoStart
	// Stop the running service before taking a consistent state snapshot.
	if serviceActive {
		m.stopService(ctx, cfg)
	}
	snapshot, err := SnapshotState(ctx, cfg.StateDir, oldCurrent, version)
	if err != nil {
		if serviceActive {
			_ = m.startService(ctx, cfg, false)
		}
		return Status{}, err
	}
	installedVersion, err := installReleaseTree(prefix, fetched.Path, version)
	if err != nil {
		if serviceActive {
			_ = m.startService(ctx, cfg, false)
		}
		return Status{}, err
	}
	if err := setLink(prefix, "previous", oldCurrent); err != nil {
		return Status{}, err
	}
	if err := setLink(prefix, "current", installedVersion); err != nil {
		return Status{}, err
	}
	cfg.Version = installedVersion
	cfg.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := SaveInstallConfig(cfg); err != nil {
		return Status{}, err
	}
	if !cfg.NoSystemd {
		if _, err := WriteSystemdUnit(cfg.SystemdDir, prefix, cfg.StateDir); err != nil {
			return Status{}, err
		}
	}
	// Start the candidate and verify it.
	var startErr error
	if serviceActive {
		startErr = m.startService(ctx, cfg, false)
		if startErr == nil {
			startErr = m.checkHealth(ctx, cfg.Listen)
		}
	}
	if startErr != nil {
		// Automatic rollback: stop candidate, restore links/state/config, restart previous.
		m.stopService(ctx, cfg)
		_ = setLink(prefix, "current", oldCurrent)
		if oldPrevious != "" {
			_ = setLink(prefix, "previous", oldPrevious)
		} else {
			_ = os.Remove(linkPath(prefix, "previous"))
		}
		restoreErr := RestoreSnapshot(cfg.StateDir, snapshot)
		cfg.Version = oldCurrent
		_ = SaveInstallConfig(cfg)
		if _, werr := WriteSystemdUnit(cfg.SystemdDir, prefix, cfg.StateDir); werr != nil && restoreErr == nil {
			restoreErr = werr
		}
		if serviceActive {
			_ = m.startService(ctx, cfg, false)
		}
		if restoreErr != nil {
			return Status{}, fmt.Errorf("mise à jour échouée (%v) et rollback incomplet: %w", startErr, restoreErr)
		}
		return Status{}, fmt.Errorf("mise à jour échouée, rollback automatique effectué: %w", startErr)
	}
	m.pruneSnapshots(cfg.StateDir, 5)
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
	var safetySnapshot string
	if opts.RestoreState {
		snapshot, err = LatestSnapshot(cfg.StateDir)
		if err != nil {
			return Status{}, err
		}
		// Keep a last-chance snapshot of current state before overwriting it.
		if safetySnapshot, err = SnapshotState(ctx, cfg.StateDir, cur, "rollback-"+prev); err != nil {
			return Status{}, err
		}
	}
	serviceActive := !cfg.NoSystemd && !opts.NoStart
	if serviceActive {
		m.stopService(ctx, cfg)
	}
	if err := setLink(prefix, "current", prev); err != nil {
		return Status{}, err
	}
	if err := setLink(prefix, "previous", cur); err != nil {
		return Status{}, err
	}
	cfg.Version = prev
	cfg.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := SaveInstallConfig(cfg); err != nil {
		return Status{}, err
	}
	var startErr error
	if opts.RestoreState {
		startErr = RestoreSnapshot(cfg.StateDir, snapshot)
	}
	if startErr == nil && !cfg.NoSystemd {
		if _, err := WriteSystemdUnit(cfg.SystemdDir, prefix, cfg.StateDir); err != nil {
			startErr = err
		}
	}
	if startErr == nil && serviceActive {
		startErr = m.startService(ctx, cfg, false)
		if startErr == nil {
			startErr = m.checkHealth(ctx, cfg.Listen)
		}
	}
	if startErr != nil {
		m.stopService(ctx, cfg)
		_ = setLink(prefix, "current", cur)
		_ = setLink(prefix, "previous", prev)
		cfg.Version = cur
		_ = SaveInstallConfig(cfg)
		if opts.RestoreState && safetySnapshot != "" {
			_ = RestoreSnapshot(cfg.StateDir, safetySnapshot)
		}
		if serviceActive {
			_ = m.startService(ctx, cfg, false)
		}
		return Status{}, fmt.Errorf("rollback échoué, état précédent conservé: %w", startErr)
	}
	return m.Status(ctx, prefix)
}

var _ = filepath.Base
