package database

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"syscall"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestIsTransientDatabaseError(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"pg-starting-up", &pgconn.PgError{Code: "57P03", Message: "the database system is starting up"}, true},
		{"pg-connection-exception", &pgconn.PgError{Code: "08006"}, true},
		{"pg-shutdown", &pgconn.PgError{Code: "57P01"}, true},
		{"pg-too-many-connections", &pgconn.PgError{Code: "53300"}, true},
		{"pg-auth-failure", &pgconn.PgError{Code: "28P01"}, false},
		{"pg-missing-database", &pgconn.PgError{Code: "3D000"}, false},
		{"mysql-shutdown", &mysql.MySQLError{Number: 1053}, true},
		{"mysql-too-many-connections", &mysql.MySQLError{Number: 1040}, true},
		{"mysql-access-denied", &mysql.MySQLError{Number: 1045}, false},
		{"mysql-unknown-db", &mysql.MySQLError{Number: 1049}, false},
		{"net-refused", refused, true},
		{"net-eof", io.EOF, true},
		{"context-canceled", context.Canceled, false},
		{"x509-config-error", errors.New("x509: certificate signed by unknown authority"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsTransientDatabaseError(tc.err); got != tc.want {
				t.Fatalf("IsTransientDatabaseError(%v)=%v want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestWaitStoreReadyPollsConditionUntilSuccess(t *testing.T) {
	ctx := context.Background()
	calls := 0
	err := waitForPing(ctx, func(context.Context) error {
		calls++
		if calls < 3 {
			return &pgconn.PgError{Code: "57P03", Message: "the database system is starting up"}
		}
		return nil
	}, nil)
	if err != nil {
		t.Fatalf("waitForPing err=%v", err)
	}
	if calls != 3 {
		t.Fatalf("ping calls=%d want 3", calls)
	}
}

func TestWaitStoreReadyFailsFastOnPermanentError(t *testing.T) {
	ctx := context.Background()
	calls := 0
	err := waitForPing(ctx, func(context.Context) error {
		calls++
		return &pgconn.PgError{Code: "28P01", Message: "password authentication failed"}
	}, nil)
	if err == nil {
		t.Fatal("permanent auth error was ignored")
	}
	if calls != 1 {
		t.Fatalf("ping calls=%d want 1", calls)
	}
}

func TestWaitStoreReadyStopsWhenContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	err := waitForPing(ctx, func(context.Context) error {
		calls++
		cancel()
		return &pgconn.PgError{Code: "57P03"}
	}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("waitForPing err=%v want context.Canceled", err)
	}
	if calls != 1 {
		t.Fatalf("ping calls=%d want 1", calls)
	}
}
