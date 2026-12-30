package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// WithAdvisoryLock runs fn while holding an exclusive advisory lock keyed by
// key. PostgreSQL uses pg_advisory_lock on a dedicated connection, MySQL uses
// GET_LOCK/RELEASE_LOCK, and SQLite relies on its single-writer transaction
// semantics (enforced by WAL and the busy timeout in the DSN).
func (s *Store) WithAdvisoryLock(ctx context.Context, key int64, fn func(ctx context.Context) error) error {
	switch s.driver {
	case "postgresql":
		conn, err := s.sqlDB.Conn(ctx)
		if err != nil {
			return err
		}
		defer conn.Close()
		if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", key); err != nil {
			return err
		}
		defer func() {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", key)
		}()
		return fn(ctx)
	case "mysql":
		conn, err := s.sqlDB.Conn(ctx)
		if err != nil {
			return err
		}
		defer conn.Close()
		name := fmt.Sprintf("minicloud.lock.%d", key)
		var got sql.NullInt64
		if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(?, 30)", name).Scan(&got); err != nil {
			return err
		}
		if !got.Valid || got.Int64 != 1 {
			return errors.New("advisory lock timeout")
		}
		defer func() {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), "SELECT RELEASE_LOCK(?)", name)
		}()
		return fn(ctx)
	default:
		return fn(ctx)
	}
}
