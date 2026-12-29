package lifecycle

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/philipota/minicloud/internal/database"
)

func migrationBackupDir(stateDir string) string {
	return filepath.Join(stateDir, "backups", "migrations")
}

// exportStateMigration captures a portable logical snapshot of the current
// control-plane store before switching database engines. For SQLite it also
// keeps a native online snapshot for offline recovery.
func exportStateMigration(ctx context.Context, stateDir, fromMode, toMode string) (jsonPath, sqlitePath string, err error) {
	st, parsed, err := database.OpenStateStore(ctx, stateDir)
	if err != nil {
		return "", "", fmt.Errorf("ouverture base existante %s: %w", fromMode, err)
	}
	defer st.Close()
	dir := migrationBackupDir(stateDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", "", err
	}
	stamp := time.Now().UTC().Format("20060102T150405.000000000Z")
	base := fmt.Sprintf("pre-migration-%s-to-%s-%s", safeVersion(fromMode), safeVersion(toMode), stamp)
	jsonPath = filepath.Join(dir, base+".json")
	if err := st.ExportLogicalFile(ctx, jsonPath); err != nil {
		return "", "", fmt.Errorf("export logique base %s: %w", fromMode, err)
	}
	if parsed.Info.Driver == "sqlite" {
		sqlitePath = filepath.Join(dir, base+".db")
		if err := st.SnapshotTo(ctx, sqlitePath); err != nil {
			return "", "", fmt.Errorf("snapshot SQLite: %w", err)
		}
	}
	return jsonPath, sqlitePath, nil
}

func importStateMigration(ctx context.Context, stateDir, jsonPath string) error {
	st, _, err := database.OpenStateStore(ctx, stateDir)
	if err != nil {
		return fmt.Errorf("ouverture nouvelle base: %w", err)
	}
	defer st.Close()
	if err := st.ImportLogicalFile(ctx, jsonPath); err != nil {
		return fmt.Errorf("import logique: %w", err)
	}
	return nil
}

// archiveOldSQLiteState retires the old SQLite files after a successful
// migration. The portable logical snapshot and native SQLite copy are kept in
// backups/migrations for audit and offline recovery.
func archiveOldSQLiteState(stateDir string) {
	for _, suffix := range []string{"-wal", "-shm", ""} {
		_ = os.Remove(filepath.Join(stateDir, "state.db"+suffix))
	}
}
