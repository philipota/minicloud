package dnsserver

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"

	"github.com/miekg/dns"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

type testWriter struct{ msg *dns.Msg }

func (w *testWriter) LocalAddr() net.Addr {
	return &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 53}
}
func (w *testWriter) RemoteAddr() net.Addr {
	return &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 12345}
}
func (w *testWriter) WriteMsg(m *dns.Msg) error { w.msg = m; return nil }
func (w *testWriter) Write([]byte) (int, error) { return 0, nil }
func (w *testWriter) Close() error              { return nil }
func (w *testWriter) TsigStatus() error         { return nil }
func (w *testWriter) TsigTimersOnly(bool)       {}
func (w *testWriter) Hijack()                   {}

func TestDynamicPublicHostResolution(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("file:" + t.TempDir() + "/s.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	ten, proj, grp := "t1", "p1", "g1"
	_ = st.CreateTenant(ctx, domain.Tenant{UID: ten, Name: "acme"})
	_ = st.CreateProject(ctx, domain.Project{UID: proj, TenantUID: ten, Name: "prod"})
	_ = st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: grp, ProjectUID: proj, Name: "apps"})
	zone := domain.Resource{UID: "zone1", ID: "acme/prod/apps/network/dns-zone/example", Name: "example", Provider: "network", Type: "dns-zone", APIVersion: "v1", Tenant: "acme", TenantUID: ten, Project: "prod", ProjectUID: proj, ResourceGroup: "apps", GroupUID: grp, Location: "local", Plan: "standard", Spec: json.RawMessage(`{"domain":"example.test"}`), Outputs: map[string]any{"zone": "example.test", "records": map[string]any{}}}
	if err := st.CreateResource(ctx, zone); err != nil {
		t.Fatal(err)
	}
	app := domain.Resource{UID: "u1", ID: "acme/prod/apps/compute/container-app/portal", Name: "portal", Provider: "compute", Type: "container-app", APIVersion: "v1", Tenant: "acme", TenantUID: ten, Project: "prod", ProjectUID: proj, ResourceGroup: "apps", GroupUID: grp, Location: "local", Plan: "small", Spec: json.RawMessage(`{"image":"nginx","exposure":"public","host":"portal.example.test"}`), Outputs: map[string]any{"host": "127.0.0.1", "port": 8080}}
	if err := st.CreateResource(ctx, app); err != nil {
		t.Fatal(err)
	}
	h := NewWithOptions(st, Options{PublicIP: "203.0.113.20"})
	m := new(dns.Msg)
	m.SetQuestion("portal.example.test.", dns.TypeA)
	w := &testWriter{}
	h.ServeDNS(w, m)
	if w.msg == nil || len(w.msg.Answer) != 1 || w.msg.Answer[0].String() != "portal.example.test.\t300\tIN\tA\t203.0.113.20" {
		t.Fatalf("answer=%v", w.msg)
	}
	m2 := new(dns.Msg)
	m2.SetQuestion("unknown.example.test.", dns.TypeA)
	w2 := &testWriter{}
	h.ServeDNS(w2, m2)
	if w2.msg == nil || len(w2.msg.Answer) != 0 {
		t.Fatalf("unknown answer=%v", w2.msg)
	}
}

func TestSetPublicIPUpdatesDynamicAnswer(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("file:" + t.TempDir() + "/s.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	_ = st.CreateTenant(ctx, domain.Tenant{UID: "t1", Name: "acme"})
	_ = st.CreateProject(ctx, domain.Project{UID: "p1", TenantUID: "t1", Name: "prod"})
	_ = st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: "g1", ProjectUID: "p1", Name: "apps"})
	zone := domain.Resource{UID: "zone1", ID: "acme/prod/apps/network/dns-zone/example", Name: "example", Provider: "network", Type: "dns-zone", APIVersion: "v1", Tenant: "acme", TenantUID: "t1", Project: "prod", ProjectUID: "p1", ResourceGroup: "apps", GroupUID: "g1", Location: "local", Plan: "standard", Spec: json.RawMessage(`{"domain":"example.test"}`), Outputs: map[string]any{"zone": "example.test", "records": map[string]any{}}}
	_ = st.CreateResource(ctx, zone)
	app := domain.Resource{UID: "u1", ID: "acme/prod/apps/compute/container-app/portal", Name: "portal", Provider: "compute", Type: "container-app", APIVersion: "v1", Tenant: "acme", TenantUID: "t1", Project: "prod", ProjectUID: "p1", ResourceGroup: "apps", GroupUID: "g1", Location: "local", Plan: "small", Spec: json.RawMessage(`{"image":"nginx","exposure":"public","host":"portal.example.test"}`), Outputs: map[string]any{"host": "127.0.0.1", "port": 8080}}
	_ = st.CreateResource(ctx, app)
	h := New(st)
	h.SetPublicIP(net.ParseIP("203.0.113.20"))
	m := new(dns.Msg)
	m.SetQuestion("portal.example.test.", dns.TypeA)
	w := &testWriter{}
	h.ServeDNS(w, m)
	if w.msg == nil || len(w.msg.Answer) != 1 || !strings.Contains(w.msg.Answer[0].String(), "203.0.113.20") {
		t.Fatalf("initial answer=%v", w.msg)
	}
	h.SetPublicIP(net.ParseIP("203.0.113.99"))
	m.SetQuestion("portal.example.test.", dns.TypeA)
	w = &testWriter{}
	h.ServeDNS(w, m)
	if w.msg == nil || len(w.msg.Answer) != 1 || !strings.Contains(w.msg.Answer[0].String(), "203.0.113.99") {
		t.Fatalf("updated answer=%v", w.msg)
	}
}
