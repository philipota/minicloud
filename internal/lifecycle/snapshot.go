package lifecycle

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/philipota/minicloud/internal/database"
	"github.com/philipota/minicloud/internal/store"
)

func SnapshotDir(stateDir string) string { return filepath.Join(stateDir, "backups") }

func SafetySnapshotDir(stateDir string) string { return filepath.Join(SnapshotDir(stateDir), "safety") }

func writeSnapshot(ctx context.Context, stateDir, dir, name string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	parsed, _, err := database.StateConfig(stateDir)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(dir, name)
	if parsed.Info.Driver == "sqlite" {
		dbPath := filepath.Join(stateDir, "state.db")
		if _, err := os.Stat(dbPath); err != nil {
			return "", fmt.Errorf("base d'état absente: %w", err)
		}
		st, err := store.Open("file:" + dbPath)
		if err != nil {
			return "", err
		}
		defer st.Close()
		if err := st.SnapshotTo(ctx, dest); err != nil {
			return "", err
		}
		return dest, nil
	}
	st, _, err := database.OpenStateStore(ctx, stateDir)
	if err != nil {
		return "", err
	}
	defer st.Close()
	if err := st.ExportLogicalFile(ctx, dest); err != nil {
		return "", err
	}
	return dest, nil
}

func snapshotExt(stateDir string) string {
	parsed, _, err := database.StateConfig(stateDir)
	if err == nil && parsed.Info.Driver != "sqlite" {
		return ".json"
	}
	return ".db"
}

func SnapshotState(ctx context.Context, stateDir, fromVersion, toVersion string) (string, error) {
	name := fmt.Sprintf("pre-update-%s-%s-to-%s%s", time.Now().UTC().Format("20060102T150405.000000000Z"), safeVersion(fromVersion), safeVersion(toVersion), snapshotExt(stateDir))
	return writeSnapshot(ctx, stateDir, SnapshotDir(stateDir), name)
}

func SnapshotSafety(ctx context.Context, stateDir, fromVersion, reason string) (string, error) {
	name := fmt.Sprintf("safety-%s-%s-%s%s", time.Now().UTC().Format("20060102T150405.000000000Z"), safeVersion(fromVersion), safeVersion(reason), snapshotExt(stateDir))
	return writeSnapshot(ctx, stateDir, SafetySnapshotDir(stateDir), name)
}

func safeVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "unknown"
	}
	var b strings.Builder
	for _, r := range v {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func RestoreSnapshot(stateDir, snapshotPath string) error {
	if _, err := os.Stat(snapshotPath); err != nil {
		return err
	}
	if strings.HasSuffix(snapshotPath, ".json") {
		st, _, err := database.OpenStateStore(context.Background(), stateDir)
		if err != nil {
			return err
		}
		importErr := st.ImportLogicalFile(context.Background(), snapshotPath)
		_ = st.Close()
		return importErr
	}
	tmp := filepath.Join(stateDir, "state.db.restore")
	src, err := os.Open(snapshotPath)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.CreateTemp(stateDir, ".state.db.restore-*")
	if err != nil {
		return err
	}
	tmp = dst.Name()
	defer func() { _ = os.Remove(tmp) }()
	if err := dst.Chmod(0o600); err != nil {
		_ = dst.Close()
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return err
	}
	if err := dst.Sync(); err != nil {
		_ = dst.Close()
		return err
	}
	if err := dst.Close(); err != nil {
		return err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.Remove(filepath.Join(stateDir, "state.db"+suffix))
	}
	return os.Rename(tmp, filepath.Join(stateDir, "state.db"))
}

func ListSnapshots(stateDir string) []string {
	entries, err := os.ReadDir(SnapshotDir(stateDir))
	if err != nil {
		return nil
	}
	out := []string{}
	for _, e := range entries {
		if !e.IsDir() && (strings.HasSuffix(e.Name(), ".db") || strings.HasSuffix(e.Name(), ".json")) {
			out = append(out, filepath.Join(SnapshotDir(stateDir), e.Name()))
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}

func LatestSnapshot(stateDir string) (string, error) {
	list := ListSnapshots(stateDir)
	if len(list) == 0 {
		return "", fmt.Errorf("aucun snapshot d'état disponible")
	}
	return list[0], nil
}

func LatestSnapshotFor(stateDir, fromVersion, toVersion string) (string, error) {
	suffix := fmt.Sprintf("-%s-to-%s", safeVersion(fromVersion), safeVersion(toVersion))
	for _, path := range ListSnapshots(stateDir) {
		base := filepath.Base(path)
		if strings.HasPrefix(base, "pre-update-") && (strings.HasSuffix(base, suffix+".db") || strings.HasSuffix(base, suffix+".json")) {
			return path, nil
		}
	}
	return "", fmt.Errorf("aucun snapshot pré-update pour %s → %s", fromVersion, toVersion)
}
