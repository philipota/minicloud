package database

import (
	"context"
	"database/sql/driver"
	"errors"
	"io"
	"log"
	"net"
	"strings"
	"syscall"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/philipota/minicloud/internal/store"
)

// IsTransientDatabaseError reports whether a connection/ping error is likely to
// resolve once the database server finishes starting. Configuration and
// authentication errors return false so callers fail fast instead of looping.
func IsTransientDatabaseError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		code := pgErr.Code
		return strings.HasPrefix(code, "08") || code == "57P01" || code == "57P02" || code == "57P03" || code == "53300"
	}
	var myErr *mysql.MySQLError
	if errors.As(err, &myErr) {
		switch myErr.Number {
		case 1040, 1053, 1152, 1158, 1159, 1160, 1161, 1927, 2006, 2013:
			return true
		default:
			return false
		}
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return true
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return true
	}
	for _, target := range []error{
		io.EOF, io.ErrUnexpectedEOF, driver.ErrBadConn,
		syscall.ECONNREFUSED, syscall.ECONNRESET, syscall.ECONNABORTED,
		syscall.EPIPE, syscall.ETIMEDOUT, syscall.EHOSTUNREACH, syscall.ENETUNREACH,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// WaitForStoreReady blocks until the database answers a ping. It is used by
// the control-plane startup before migrations/server initialization so every
// deployment topology (managed local container, external PostgreSQL/MariaDB/
// TiDB, systemd user/system, container/k3s) waits on actual readiness instead
// of relying on a fixed startup delay.
func WaitForStoreReady(ctx context.Context, st *store.Store) error {
	if st == nil {
		return errors.New("store unavailable")
	}
	return waitForPing(ctx, st.Ping, log.Printf)
}

func waitForPing(ctx context.Context, ping func(context.Context) error, logf func(string, ...any)) error {
	delay := 100 * time.Millisecond
	const maxDelay = 2 * time.Second
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := ping(ctx)
		if err == nil {
			if attempt > 0 && logf != nil {
				logf("base de données prête après %d tentative(s)", attempt+1)
			}
			return nil
		}
		if !IsTransientDatabaseError(err) {
			return err
		}
		if logf != nil && attempt%5 == 0 {
			logf("base de données en cours de démarrage, attente de disponibilité: %v", err)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		if delay < maxDelay {
			delay *= 2
			if delay > maxDelay {
				delay = maxDelay
			}
		}
	}
}
