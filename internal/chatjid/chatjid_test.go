package chatjid

import (
	"strings"
	"testing"
)

func TestCanonicalJIDSeparatesOpaqueExternalIDFromDomain(t *testing.T) {
	jid, err := CanonicalJID("t1:alice@chat.minicloud", "chat.minicloud.ar-philipot.fr")
	if err != nil {
		t.Fatal(err)
	}
	local, domain, ok := strings.Cut(jid, "@")
	if !ok || domain != "chat.minicloud.ar-philipot.fr" {
		t.Fatalf("jid=%q", jid)
	}
	if strings.Contains(local, ":") || strings.Contains(local, "@") || strings.Contains(local, "chat.minicloud") {
		t.Fatalf("canonical localpart leaked opaque external ID: %q", local)
	}
	if !strings.HasPrefix(local, "alice-") {
		t.Fatalf("expected readable localpart, got %q", local)
	}
	again, err := CanonicalJID(" t1:alice@chat.minicloud ", "chat.minicloud.ar-philipot.fr")
	if err != nil || again != jid {
		t.Fatalf("canonical JID not deterministic: %q != %q (%v)", again, jid, err)
	}
	otherTenant, err := CanonicalJID("t2:alice@chat.minicloud", "chat.minicloud.ar-philipot.fr")
	if err != nil || otherTenant == jid {
		t.Fatalf("tenant isolation failed: %q == %q (%v)", otherTenant, jid, err)
	}
}

func TestCanonicalJIDHandlesDefaultDomainAndUnsafeSubjects(t *testing.T) {
	jid, err := CanonicalJID("tenant-1:Alice Smith / ops", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(jid, "@"+DefaultDomain) {
		t.Fatalf("default domain missing: %q", jid)
	}
	local, _, _ := strings.Cut(jid, "@")
	if !strings.HasPrefix(local, "alice-smith-ops-") {
		t.Fatalf("localpart sanitisation=%q", local)
	}
	if _, err := CanonicalJID("", DefaultDomain); err == nil {
		t.Fatal("empty external ID accepted")
	}
	for _, domain := range []string{"bad domain.test", "localhost", "-bad.test", "chat..test", "bad\n.test"} {
		if _, err := NormalizeDomain(domain); err == nil {
			t.Fatalf("invalid domain %q accepted", domain)
		}
	}
}

func TestCanonicalJIDDoesNotCollideAfterLocalpartSanitisation(t *testing.T) {
	pairs := [][2]string{
		{"t1:a+b@example.test", "t1:a-b@example.test"},
		{"t1:alice smith@example.test", "t1:alice-smith@example.test"},
		{"t1:a/b@example.test", "t1:a-b@example.test"},
		{"t1:alice smith", "t1:alice-smith"},
		{"t1:a+b", "t2:a+b"},
	}
	for _, pair := range pairs {
		first, err := CanonicalJID(pair[0], "chat.minicloud.ar-philipot.fr")
		if err != nil {
			t.Fatal(err)
		}
		second, err := CanonicalJID(pair[1], "chat.minicloud.ar-philipot.fr")
		if err != nil {
			t.Fatal(err)
		}
		if first == second {
			t.Fatalf("distinct principals %q and %q collided on %q", pair[0], pair[1], first)
		}
		again, err := CanonicalJID(pair[0], "chat.minicloud.ar-philipot.fr")
		if err != nil || again != first {
			t.Fatalf("canonical JID not stable for %q: %q != %q (%v)", pair[0], again, first, err)
		}
	}
}

func TestCanonicalLocalpartIsProsodySafeAndNeverServiceAdmin(t *testing.T) {
	inputs := []string{
		"t1:minicloud-admin",
		"t1:" + strings.Repeat("A very long subject / with unsafe chars! ", 8),
		"t1:Élise ☃ Smith",
		"t1:...---___",
	}
	for _, input := range inputs {
		local, err := CanonicalLocalpart(input)
		if err != nil {
			t.Fatal(err)
		}
		if local == "" || len(local) > 63 {
			t.Fatalf("invalid localpart length for %q: %q (%d)", input, local, len(local))
		}
		if local == "minicloud-admin" {
			t.Fatalf("external ID %q collided with service admin", input)
		}
		if strings.HasPrefix(local, "-") || strings.HasPrefix(local, ".") || strings.HasPrefix(local, "_") ||
			strings.HasSuffix(local, "-") || strings.HasSuffix(local, ".") || strings.HasSuffix(local, "_") {
			t.Fatalf("localpart has unsafe leading/trailing punctuation: %q", local)
		}
		for _, r := range local {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '.' && r != '_' && r != '-' {
				t.Fatalf("localpart contains invalid character %q: %q", r, local)
			}
		}
	}
}
