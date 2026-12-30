package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// WithAdvisoryLock runs fn while holding an exclusive lock that serialises
// master-key rotation across instances:
//
//   - PostgreSQL acquires a session-level pg_advisory_lock on a dedicated
//     connection and releases it afterwards.
//   - MySQL acquires a named GET_LOCK and releases it with RELEASE_LOCK.
//   - SQLite wraps fn in a single BEGIN IMMEDIATE write transaction. SQLite's
//     single-writer model serialises writers across processes (the DSN sets
//     _txlock=immediate and _busy_timeout so a competing writer waits instead of
//     failing), while WAL keeps concurrent readers (Reveal) unblocked during the
//     rotation.
//
// fn receives a SecretRotator bound to the same connection: the store's client
// for PostgreSQL/MySQL, or the open transaction for SQLite.
func (s *Store) WithAdvisoryLock(ctx context.Context, key int64, fn func(ctx context.Context, rot SecretRotator) error) error {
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
		return fn(ctx, &secretRotator{client: s.client.Secret})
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
		return fn(ctx, &secretRotator{client: s.client.Secret})
	default: // sqlite
		tx, err := s.client.Tx(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if err := fn(ctx, &secretRotator{client: tx.Secret}); err != nil {
			return err
		}
		return tx.Commit()
	}
}
