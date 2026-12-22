package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"modernc.org/sqlite"

	"github.com/philipota/arp-homelab/cloud/internal/store/ent"
)

var ErrNotFound = errors.New("not found")
var ErrConflict = errors.New("conflict")
var ErrStaleGeneration = errors.New("stale generation")
var ErrCycle = errors.New("group cycle")
var ErrSnapshotUnsupported = errors.New("snapshot sqlite uniquement")

type Config struct {
	Driver       string
	DSN          string
	MaxOpenConns int
	MaxIdleConns int
}

type Store struct {
	client  *ent.Client
	sqlDB   *sql.DB
	driver  string
	dialect string
}

func sqliteDSNWithPragmas(dsn string) string {
	separator := "?"
	if strings.Contains(dsn, "?") {
		separator = "&"
	}
	return dsn + separator + "_foreign_keys=on&_busy_timeout=10000&_journal_mode=WAL&_txlock=immediate"
}

func normalizeMySQLDSN(dsn string) (string, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return "", fmt.Errorf("DSN MySQL/TiDB invalide: %w", err)
	}
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	return cfg.FormatDSN(), nil
}

// Open ouvre la base historique SQLite locale.
func Open(dsn string) (*Store, error) {
	return OpenConfig(Config{Driver: "sqlite", DSN: dsn})
}

// OpenConfig ouvre une base SQLite, PostgreSQL, MariaDB/MySQL ou TiDB.
func OpenConfig(cfg Config) (*Store, error) {
	driver := strings.ToLower(strings.TrimSpace(cfg.Driver))
	if driver == "" {
		driver = "sqlite"
	}
	var entDialect string
	var sqlDriver string
	var dsn string
	switch driver {
	case "sqlite", "sqlite3":
		driver = "sqlite"
		entDialect = dialect.SQLite
		sqlDriver = "sqlite"
		dsn = sqliteDSNWithPragmas(cfg.DSN)
	case "postgresql", "postgres", "pgx":
		driver = "postgresql"
		entDialect = dialect.Postgres
		sqlDriver = "pgx"
		dsn = cfg.DSN
	case "mariadb", "mysql", "tidb":
		if driver == "mariadb" || driver == "tidb" {
			driver = "mysql"
		}
		entDialect = dialect.MySQL
		sqlDriver = "mysql"
		normalized, err := normalizeMySQLDSN(cfg.DSN)
		if err != nil {
			return nil, err
		}
		dsn = normalized
	default:
		return nil, fmt.Errorf("driver de base non supporté: %q", cfg.Driver)
	}
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("DSN requis")
	}
	db, err := sql.Open(sqlDriver, dsn)
	if err != nil {
		return nil, err
	}
	if driver == "sqlite" {
		maxOpen := cfg.MaxOpenConns
		if maxOpen <= 0 {
			maxOpen = 1
		}
		maxIdle := cfg.MaxIdleConns
		if maxIdle <= 0 {
			maxIdle = maxOpen
		}
		db.SetMaxOpenConns(maxOpen)
		db.SetMaxIdleConns(maxIdle)
	} else {
		maxOpen := cfg.MaxOpenConns
		if maxOpen <= 0 {
			maxOpen = 20
		}
		maxIdle := cfg.MaxIdleConns
		if maxIdle <= 0 {
			maxIdle = 5
		}
		db.SetMaxOpenConns(maxOpen)
		db.SetMaxIdleConns(maxIdle)
		db.SetConnMaxLifetime(30 * time.Minute)
		db.SetConnMaxIdleTime(5 * time.Minute)
	}
	driverAdapter := entsql.OpenDB(entDialect, db)
	return &Store{
		client:  ent.NewClient(ent.Driver(driverAdapter)),
		sqlDB:   db,
		driver:  driver,
		dialect: entDialect,
	}, nil
}

func (s *Store) Driver() string {
	if s == nil {
		return ""
	}
	return s.driver
}

func (s *Store) Dialect() string {
	if s == nil {
		return ""
	}
	return s.dialect
}

func (s *Store) Ping(ctx context.Context) error {
	if s == nil || s.sqlDB == nil {
		return errors.New("store fermé")
	}
	return s.sqlDB.PingContext(ctx)
}

func (s *Store) Close() error { return s.client.Close() }

func (s *Store) Migrate(ctx context.Context) error {
	if err := s.client.Schema.Create(ctx); err != nil {
		return err
	}
	return s.backfillLocalUserGroups(ctx)
}

func (s *Store) SnapshotTo(ctx context.Context, dest string) error {
	if s.driver != "sqlite" {
		return ErrSnapshotUnsupported
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	conn, err := s.sqlDB.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	err = conn.Raw(func(driverConn any) error {
		backuper, ok := driverConn.(interface {
			NewBackup(string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.New("sauvegarde SQLite en ligne indisponible")
		}
		backup, err := backuper.NewBackup(dest)
		if err != nil {
			return err
		}
		finished := false
		defer func() {
			if !finished {
				_ = backup.Finish()
			}
		}()
		for {
			more, err := backup.Step(-1)
			if err != nil {
				return err
			}
			if !more {
				break
			}
		}
		dstConn, err := backup.Commit()
		finished = true
		if err != nil {
			return err
		}
		if dstConn != nil {
			_ = dstConn.Close()
		}
		return nil
	})
	if err != nil {
		return err
	}
	return os.Chmod(dest, 0o600)
}

func mapNotFound(err error) error {
	if err == nil {
		return nil
	}
	if ent.IsNotFound(err) {
		return ErrNotFound
	}
	return err
}

func nowUTC() time.Time { return time.Now().UTC() }

func entIsNotFound(err error) bool        { return ent.IsNotFound(err) }
func entIsConstraintError(err error) bool { return ent.IsConstraintError(err) }

func mapConstraint(err error) error {
	if err == nil {
		return nil
	}
	if ent.IsConstraintError(err) {
		return ErrConflict
	}
	return err
}
