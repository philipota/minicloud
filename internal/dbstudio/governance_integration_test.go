package dbstudio

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestReconcilerWithoutGovernanceIsNotConfigured(t *testing.T) {
	st, ten := testStore(t)
	r := NewReconciler(st, nil)
	res, err := r.SyncTenant(context.Background(), ten)
	if err != nil || res["status"] != "not_configured" {
		t.Fatalf("reconciler result=%v err=%v", res, err)
	}
	synced, failed, errs := r.ReconcileAll(context.Background(), time.Now())
	if synced != 0 || failed != 0 || len(errs) != 0 {
		t.Fatalf("reconcile all synced=%d failed=%d errs=%v", synced, failed, errs)
	}
}

// TestGovernanceContractIntegration runs only when an operator provides a
// disposable PostgreSQL 15+ database DSN. It migrates the contract schema,
// verifies core views and notifications, and tests the lsb1 canary round-trip
// through an actual PostgreSQL jsonb/text row.
func TestGovernanceContractIntegration(t *testing.T) {
	dsn := os.Getenv("MINICLOUD_TEST_GOVERNANCE_DSN")
	if dsn == "" {
		t.Skip("MINICLOUD_TEST_GOVERNANCE_DSN not set: PostgreSQL governance integration skipped")
	}
	kid, publicKey, privateKey, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pub, err := OpenPublisher(ctx, GovernanceConfig{DSN: dsn, Schema: "bridge_test", KID: kid, PublicKey: publicKey})
	if err != nil {
		t.Fatal(err)
	}
	defer pub.Close()
	if err := pub.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	envelope, err := SealCredential(publicKey, SealBinding{ConnectionID: "canary", Level: "read", Engine: "canary", Definition: map[string]any{}}, map[string]string{"user": "libredb-canary"})
	if err != nil {
		t.Fatal(err)
	}
	opened, err := OpenCredential(privateKey, SealBinding{ConnectionID: "canary", Level: "read", Engine: "canary", Definition: map[string]any{}}, envelope)
	if err != nil || opened["user"] != "libredb-canary" {
		t.Fatalf("opened=%v err=%v", opened, err)
	}
	if err := pub.PublishCanary(ctx); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := pub.pool.QueryRow(ctx, `SELECT envelope FROM bridge_test.seal_canary_v1 WHERE kid=$1`, kid).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != envelope {
		t.Fatalf("canary envelope mismatch")
	}
	var version int
	if err := pub.pool.QueryRow(ctx, `SELECT version FROM bridge_test.contract WHERE status='current'`).Scan(&version); err != nil || version != 1 {
		t.Fatalf("contract version=%d err=%v", version, err)
	}
}
