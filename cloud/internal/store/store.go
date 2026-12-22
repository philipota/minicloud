package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")
var ErrConflict = errors.New("conflict")
var ErrStaleGeneration = errors.New("stale generation")
var ErrCycle = errors.New("group cycle")

type Store struct {
	db *sql.DB
}

//go:embed migrations/*.sql
var migrationFS embed.FS

func sqliteDSNWithPragmas(dsn string) string {
	separator := "?"
	if strings.Contains(dsn, "?") {
		separator = "&"
	}
	// Connection-scoped state must be set for every physical connection, not
	// only the first one borrowed from database/sql.
	return dsn + separator + "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
}

func Open(dsn string) (*Store, error) {
	db, err := sql.Open("sqlite", sqliteDSNWithPragmas(dsn))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (name TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return err
	}
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		var exists int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM schema_migrations WHERE name = ?`, entry.Name()).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			continue
		}
		raw, err := migrationFS.ReadFile("migrations/" + entry.Name())
		if err != nil {
			return err
		}
		applyMigration := func() error {
			tx, err := s.db.BeginTx(ctx, nil)
			if err != nil {
				return err
			}
			defer func() { _ = tx.Rollback() }()
			for _, stmt := range strings.Split(string(raw), ";") {
				if strings.TrimSpace(stmt) == "" {
					continue
				}
				if _, err := tx.ExecContext(ctx, stmt); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(name, applied_at) VALUES (?, ?)`, entry.Name(), ts(time.Now())); err != nil {
				return err
			}
			return tx.Commit()
		}
		if err := applyMigration(); err != nil {
			return fmt.Errorf("migration %s: %w", entry.Name(), err)
		}
	}
	if err := s.backfillLocalUserGroups(ctx); err != nil {
		return fmt.Errorf("backfill local user groups: %w", err)
	}
	return nil
}

func ts(t time.Time) string      { return t.UTC().Format(time.RFC3339Nano) }
func parseTS(v string) time.Time { t, _ := time.Parse(time.RFC3339Nano, v); return t }
func nowUTC() time.Time          { return time.Now().UTC() }
func isUnique(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") || strings.Contains(msg, "constraint failed")
}

func (s *Store) SnapshotTo(ctx context.Context, dest string) error {
	if _, err := s.db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		return err
	}
	escaped := strings.ReplaceAll(dest, "'", "''")
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO '`+escaped+`'`); err != nil {
		return err
	}
	return os.Chmod(dest, 0o600)
}
