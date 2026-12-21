package dnsserver

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/philipota/arp-homelab/cloud/internal/domain"
	"github.com/philipota/arp-homelab/cloud/internal/store"
)

func TestDNSServerServesAZoneRecords(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open("file:" + dir + "/s.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	_ = st.Migrate(ctx)
	ten, _ := domain.NewUID()
	proj, _ := domain.NewUID()
	grp, _ := domain.NewUID()
	_ = st.CreateTenant(ctx, domain.Tenant{UID: ten, Name: "acme"})
	_ = st.CreateProject(ctx, domain.Project{UID: proj, TenantUID: ten, Name: "prod"})
	_ = st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: grp, ProjectUID: proj, Name: "data"})
	uid, _ := domain.NewUID()
	res := domain.Resource{UID: uid, ID: "acme/prod/data/network/dns-zone/example", Name: "example", Provider: "network", Type: "dns-zone", APIVersion: "v1", Tenant: "acme", TenantUID: ten, Project: "prod", ProjectUID: proj, ResourceGroup: "data", GroupUID: grp, Location: "local", Plan: "standard", Spec: json.RawMessage(`{"domain":"example.test"}`), Outputs: map[string]any{"zone": "example.test", "nameServers": []any{"ns1.minicloud.local", "ns2.minicloud.local"}, "records": map[string]any{"www/A": map[string]any{"name": "www", "type": "A", "value": "192.0.2.10", "ttl": float64(60)}}}}
	if err := st.CreateResource(ctx, res); err != nil {
		t.Fatal(err)
	}
	h := New(st)
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &dns.Server{PacketConn: pc, Handler: h}
	go func() { _ = srv.ActivateAndServe() }()
	defer srv.Shutdown()
	addr := pc.LocalAddr().String()
	client := &dns.Client{Timeout: 2 * time.Second}
	m := new(dns.Msg)
	m.SetQuestion("www.example.test.", dns.TypeA)
	resp, _, err := client.Exchange(m, addr)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Answer) != 1 || resp.Answer[0].String() != "www.example.test.\t60\tIN\tA\t192.0.2.10" {
		t.Fatalf("answer=%v", resp.Answer)
	}
	m = new(dns.Msg)
	m.SetQuestion("example.test.", dns.TypeNS)
	resp, _, err = client.Exchange(m, addr)
	if err != nil || len(resp.Answer) != 2 {
		t.Fatalf("ns=%v err=%v", resp.Answer, err)
	}
	m = new(dns.Msg)
	m.SetQuestion("missing.example.test.", dns.TypeA)
	resp, _, err = client.Exchange(m, addr)
	if err != nil || resp.Rcode != dns.RcodeSuccess || len(resp.Answer) != 0 {
		t.Fatalf("missing=%v err=%v", resp, err)
	}
}
