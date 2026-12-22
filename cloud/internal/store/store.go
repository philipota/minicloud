package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"modernc.org/sqlite"

	"github.com/philipota/arp-homelab/cloud/internal/store/ent"
)

var ErrNotFound = errors.New("not found")
var ErrConflict = errors.New("conflict")
var ErrStaleGeneration = errors.New("stale generation")
var ErrCycle = errors.New("group cycle")

type Store struct {
	client *ent.Client
	sqlDB  *sql.DB
}

func sqliteDSNWithPragmas(dsn string) string {
	separator := "?"
	if strings.Contains(dsn, "?") {
		separator = "&"
	}
	return dsn + separator + "_foreign_keys=on&_busy_timeout=5000&_journal_mode=WAL"
}

func Open(dsn string) (*Store, error) {
	db, err := sql.Open("sqlite", sqliteDSNWithPragmas(dsn))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	driver := entsql.OpenDB(dialect.SQLite, db)
	return &Store{client: ent.NewClient(ent.Driver(driver)), sqlDB: db}, nil
}

func (s *Store) Close() error { return s.client.Close() }

func (s *Store) Migrate(ctx context.Context) error {
	if err := s.client.Schema.Create(ctx); err != nil {
		return err
	}
	return s.backfillLocalUserGroups(ctx)
}

func (s *Store) SnapshotTo(ctx context.Context, dest string) error {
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

func entIsNotFound(err error) bool { return ent.IsNotFound(err) }

func mapConstraint(err error) error {
	if err == nil {
		return nil
	}
	if ent.IsConstraintError(err) {
		return ErrConflict
	}
	return err
}
