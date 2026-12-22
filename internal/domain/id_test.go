package domain

import (
	"testing"

	"github.com/google/uuid"
)

func TestNewUIDFormatAndUniqueness(t *testing.T) {
	a, err := NewUID()
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewUID()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := uuid.Parse(a)
	if err != nil || parsed.Version() != 7 || len(a) != 36 {
		t.Fatalf("uid %q is not a pure UUIDv7: %v version=%v", a, err, parsed.Version())
	}
	if a == b {
		t.Fatal("uids must differ")
	}
}

func TestValidName(t *testing.T) {
	for _, ok := range []string{"prod", "db-1", "my-cloud"} {
		if !ValidName(ok) {
			t.Fatalf("expected valid %q", ok)
		}
	}
	for _, bad := range []string{"Prod", "-x", "a", "ab-", "a/b", "", "ab cd"} {
		if ValidName(bad) {
			t.Fatalf("expected invalid %q", bad)
		}
	}
}

func TestCanonicalResourceID(t *testing.T) {
	got := CanonicalResourceID("acme", "prod", "data", "db", "postgresql", "orders")
	if got != "acme/prod/data/db/postgresql/orders" {
		t.Fatalf("got %q", got)
	}
}

func TestValidateScope(t *testing.T) {
	if err := ValidateScope(ScopeResource, "abc"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateScope("unknown", "abc"); err == nil {
		t.Fatal("expected error")
	}
	if err := ValidateScope(ScopeTenant, ""); err == nil {
		t.Fatal("expected error")
	}
}

func TestValidGroupName(t *testing.T) {
	for _, ok := range []string{"admins", "Platform Admins", "Team_A", "ops@prod", "a"} {
		if !ValidGroupName(ok) {
			t.Fatalf("expected valid group name %q", ok)
		}
	}
	long := "a"
	for len(long) < 129 {
		long += "b"
	}
	for _, bad := range []string{"", " devs", "devs ", "a/b", long} {
		if ValidGroupName(bad) {
			t.Fatalf("expected invalid group name %q", bad)
		}
	}
}
