package dbstudio

import (
	"strings"
	"testing"
)

func TestMigrationSQLContractV1(t *testing.T) {
	sql, err := MigrationSQL("bridge")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"CREATE SCHEMA IF NOT EXISTS \"bridge\"",
		"\"bridge\".connections_v1",
		"\"bridge\".grants_v1",
		"\"bridge\".settings_v1",
		"\"bridge\".session_revocations_v1",
		"\"bridge\".seal_canary_v1",
		"\"bridge\".query_events_v1",
		"\"bridge\".studio_instances_v1",
		"\"bridge\".trim_query_events",
		"CREATE TRIGGER connection_notify",
		"CREATE TRIGGER grant_notify",
		"SECURITY DEFINER",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("migration SQL missing %q", want)
		}
	}
	if _, err := MigrationSQL("Bad-Schema"); err == nil {
		t.Fatal("expected invalid schema rejection")
	}
}
