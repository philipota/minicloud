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
