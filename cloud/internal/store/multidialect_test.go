package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/philipota/arp-homelab/cloud/internal/domain"
)

func TestNormalizeMySQLDSNAddsParseTimeUTC(t *testing.T) {
	got, err := normalizeMySQLDSN("user:pass@tcp(127.0.0.1:3306)/minicloud")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "parseTime=true") {
		t.Fatalf("dsn normalisé inattendu: %s", got)
	}
}

func TestSQLiteMultiProcessSharedState(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	dsn := "file:" + path
	procA, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer procA.Close()
	procB, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer procB.Close()
	if err := procA.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := procB.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := procA.CreateWebSession(ctx, "session-hash", WebSessionRecord{
		PrincipalPayload: []byte(`{"uid":"u1","tenantUid":"t1","kind":"user"}`),
		CSRFToken:        "csrf", SecurityStamp: "stamp",
		ExpiresAt: now.Add(time.Hour), LastSeen: now, CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := procB.GetWebSession(ctx, "session-hash"); err != nil || got.CSRFToken != "csrf" {
		t.Fatalf("session partagée=%+v err=%v", got, err)
	}
	ok, err := procA.AcquireLease(ctx, "controller", "a", time.Minute, now)
	if err != nil || !ok {
		t.Fatalf("lease A ok=%v err=%v", ok, err)
	}
	ok, err = procB.AcquireLease(ctx, "controller", "b", time.Minute, now)
	if err != nil || ok {
		t.Fatalf("lease B ok=%v err=%v, attendu false", ok, err)
	}
	ok, err = procB.AcquireLease(ctx, "controller", "b", time.Minute, now.Add(2*time.Minute))
	if err != nil || !ok {
		t.Fatalf("lease B après expiration ok=%v err=%v", ok, err)
	}
	if err := procA.PutAuthFlow(ctx, "test-flow", "raw-state", []byte(`{"x":1}`), now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := procA.ConsumeAuthFlow(ctx, "test-flow", "raw-state"); err != nil {
		t.Fatal(err)
	}
	if _, err := procB.ConsumeAuthFlow(ctx, "test-flow", "raw-state"); err != ErrNotFound {
		t.Fatalf("flow consommé deux fois err=%v", err)
	}
	state, err := procA.RecordRateLimitFailure(ctx, "login", "alice", now, time.Minute, 2)
	if err != nil || state.Failures != 1 {
		t.Fatalf("rate state=%+v err=%v", state, err)
	}
	state, err = procB.RecordRateLimitFailure(ctx, "login", "alice", now.Add(time.Second), time.Minute, 2)
	if err != nil || !state.Blocked(now.Add(time.Second)) {
		t.Fatalf("rate blocked=%+v err=%v", state, err)
	}
}

func TestExternalDialectConformance(t *testing.T) {
	cases := []struct {
		name   string
		env    string
		driver string
	}{
		{"postgresql", "MINICLOUD_TEST_POSTGRES_DSN", "postgresql"},
		{"mariadb", "MINICLOUD_TEST_MYSQL_DSN", "mysql"},
		{"tidb", "MINICLOUD_TEST_TIDB_DSN", "mysql"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn := strings.TrimSpace(os.Getenv(tc.env))
			if dsn == "" {
				t.Skipf("%s non défini", tc.env)
			}
			ctx := context.Background()
			st, err := OpenConfig(Config{Driver: tc.driver, DSN: dsn})
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			if err := st.Migrate(ctx); err != nil {
				t.Fatalf("migrate: %v", err)
			}
			suffix, _ := domain.NewUID()
			uid, _ := domain.NewUID()
			if err := st.CreateTenant(ctx, domain.Tenant{UID: uid, Name: "it-" + suffix}); err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			holder := "node-" + suffix
			if ok, err := st.AcquireLease(ctx, "it-lease-"+suffix, holder, time.Minute, now); err != nil || !ok {
				t.Fatalf("lease=%v err=%v", ok, err)
			}
			if err := st.PutAuthFlow(ctx, "it-flow", "key-"+suffix, []byte(`{"ok":true}`), now.Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
			if _, err := st.ConsumeAuthFlow(ctx, "it-flow", "key-"+suffix); err != nil {
				t.Fatal(err)
			}
			if err := st.CreateWebSession(ctx, "it-session-"+suffix, WebSessionRecord{PrincipalPayload: []byte(`{}`), CSRFToken: "c", ExpiresAt: now.Add(time.Hour), LastSeen: now, CreatedAt: now}); err != nil {
				t.Fatal(err)
			}
			if _, err := st.GetWebSession(ctx, "it-session-"+suffix); err != nil {
				t.Fatal(err)
			}
			state, err := st.RecordRateLimitFailure(ctx, "it", "user-"+suffix, now, time.Minute, 2)
			if err != nil || state.Failures != 1 {
				t.Fatalf("rate=%+v err=%v", state, err)
			}
			opUID, _ := domain.NewUID()
			if err := st.CreateOperation(ctx, domain.Operation{UID: opUID, Kind: "Create", Status: domain.OpPending, Actor: "it", CreatedAt: now}); err != nil {
				t.Fatal(err)
			}
			ok, err := st.ClaimOperation(ctx, opUID, "node-"+suffix, time.Minute, now)
			if err != nil || !ok {
				t.Fatalf("claim=%v err=%v", ok, err)
			}
			if ok, _ := st.ClaimOperation(ctx, opUID, "other-"+suffix, time.Minute, now); ok {
				t.Fatal("operation claimed twice")
			}
			backup, err := st.ExportLogical(ctx)
			if err != nil {
				t.Fatalf("export: %v", err)
			}
			if err := st.ImportLogical(ctx, backup); err != nil {
				t.Fatalf("import: %v", err)
			}
			if _, err := st.GetTenant(ctx, uid); err != nil {
				t.Fatalf("tenant after logical import: %v", err)
			}
			dbNow, err := st.DatabaseNow(ctx)
			if err != nil || dbNow.IsZero() {
				t.Fatalf("database now=%v err=%v", dbNow, err)
			}
			op2, _ := domain.NewUID()
			if err := st.CreateOperation(ctx, domain.Operation{UID: op2, Kind: "Create", Status: domain.OpPending, Actor: "it", CreatedAt: now}); err != nil {
				t.Fatal(err)
			}
			if ok, err := st.ClaimOperation(ctx, op2, "dbclock-"+suffix, time.Minute, time.Time{}); err != nil || !ok {
				t.Fatalf("claim with db clock ok=%v err=%v", ok, err)
			}
		})
	}
}
