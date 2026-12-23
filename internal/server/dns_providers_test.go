package server

import (
	"strings"
	"testing"
)

func TestDNSProvidersCatalogListsMultipleProviders(t *testing.T) {
	e := newEnv(t)
	st, body, _ := e.do("GET", "/api/v1/dns/providers", e.ownerToken, nil, nil)
	if st != 200 {
		t.Fatalf("dns providers=%d %v", st, body)
	}
	raw := mustJSON(body)
	for _, want := range []string{"cloudflare", "hetzner", "desec", "digitalocean", "rfc2136", "dyndns2", "duckdns", "dynv6", "ovh-dynhost"} {
		if !strings.Contains(raw, `"id":"`+want+`"`) {
			t.Fatalf("catalog missing %s: %s", want, raw)
		}
	}
}
