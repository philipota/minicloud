package ddns

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/miekg/dns"
)

type memoryProvider struct {
	mu      sync.Mutex
	records map[string]Record
	next    int
}

func newMemoryProvider() *memoryProvider { return &memoryProvider{records: map[string]Record{}} }
func (m *memoryProvider) ListRecords(ctx context.Context, zone, rtype, name string) ([]Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Record{}
	for _, r := range m.records {
		if rtype != "" && r.Type != strings.ToUpper(rtype) {
			continue
		}
		if name != "" && r.Name != fqdn(name) {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}
func (m *memoryProvider) CreateRecord(ctx context.Context, zone string, rec Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.next++
	rec.ID = fmt.Sprintf("r%d", m.next)
	rec.Name = fqdn(rec.Name)
	rec.Type = strings.ToUpper(rec.Type)
	m.records[rec.ID] = rec
	return nil
}
func (m *memoryProvider) UpdateRecord(ctx context.Context, zone, id string, rec Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.records[id]; !ok {
		return fmt.Errorf("missing record %s", id)
	}
	rec.ID = id
	rec.Name = fqdn(rec.Name)
	rec.Type = strings.ToUpper(rec.Type)
	m.records[id] = rec
	return nil
}
func (m *memoryProvider) DeleteRecord(ctx context.Context, zone, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.records, id)
	return nil
}

func TestRecordProviderAdaptersUpdateAddressAndDNS01(t *testing.T) {
	p := newMemoryProvider()
	ctx := context.Background()
	updater := &RecordUpdater{Provider: p, Zone: "example.test"}
	if err := updater.Update(ctx, "www.example.test", net.ParseIP("203.0.113.10")); err != nil {
		t.Fatal(err)
	}
	records, _ := p.ListRecords(ctx, "example.test", "A", "www.example.test")
	if len(records) != 1 || records[0].Content != "203.0.113.10" {
		t.Fatalf("records=%v", records)
	}
	// Updating to a new IP updates in place and leaves one A record.
	if err := updater.Update(ctx, "www.example.test", net.ParseIP("203.0.113.11")); err != nil {
		t.Fatal(err)
	}
	records, _ = p.ListRecords(ctx, "example.test", "A", "www.example.test")
	if len(records) != 1 || records[0].Content != "203.0.113.11" {
		t.Fatalf("updated records=%v", records)
	}
	// DNS-01 preserves concurrent TXT records for the same name.
	adapter := &DNS01Adapter{Provider: p, Zone: "example.test"}
	name := "_acme-challenge.app.example.test"
	if err := adapter.PresentDNS01(ctx, name, "token-a"); err != nil {
		t.Fatal(err)
	}
	if err := adapter.PresentDNS01(ctx, name, "token-b"); err != nil {
		t.Fatal(err)
	}
	txt, _ := p.ListRecords(ctx, "example.test", "TXT", name)
	if len(txt) != 2 {
		t.Fatalf("txt=%v", txt)
	}
	if err := adapter.CleanUpDNS01(ctx, name, "token-a"); err != nil {
		t.Fatal(err)
	}
	txt, _ = p.ListRecords(ctx, "example.test", "TXT", name)
	if len(txt) != 1 || txt[0].Content != "token-b" {
		t.Fatalf("txt after cleanup=%v", txt)
	}
}

func TestCloudflareProviderRecordsAndDDNS(t *testing.T) {
	var mu sync.Mutex
	records := []map[string]any{}
	next := 1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer cf-token" {
			http.Error(w, "auth", 401)
			return
		}
		switch {
		case r.URL.Path == "/zones" && r.Method == http.MethodGet:
			if r.URL.Query().Get("name") != "example.test" {
				t.Errorf("zone query=%s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []map[string]any{{"id": "z1"}}})
		case r.URL.Path == "/zones/z1/dns_records" && r.Method == http.MethodGet:
			list := []map[string]any{}
			for _, rec := range records {
				if typ := r.URL.Query().Get("type"); typ != "" && typ != rec["type"] {
					continue
				}
				if name := r.URL.Query().Get("name"); name != "" && name != rec["name"] {
					continue
				}
				list = append(list, rec)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": list, "result_info": map[string]any{"page": 1, "total_pages": 1}})
		case r.URL.Path == "/zones/z1/dns_records" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			body["id"] = fmt.Sprintf("rec-%d", next)
			next++
			records = append(records, body)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": body})
		case strings.HasPrefix(r.URL.Path, "/zones/z1/dns_records/") && r.Method == http.MethodPut:
			id := strings.TrimPrefix(r.URL.Path, "/zones/z1/dns_records/")
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			for i := range records {
				if records[i]["id"] == id {
					body["id"] = id
					records[i] = body
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": body})
		case strings.HasPrefix(r.URL.Path, "/zones/z1/dns_records/") && r.Method == http.MethodDelete:
			id := strings.TrimPrefix(r.URL.Path, "/zones/z1/dns_records/")
			out := records[:0]
			for _, rec := range records {
				if rec["id"] != id {
					out = append(out, rec)
				}
			}
			records = out
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		default:
			t.Errorf("unexpected cloudflare %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	cfg := ProviderConfig{Name: "cf", Provider: "cloudflare", Zone: "example.test", Endpoint: srv.URL, Options: map[string]string{}, Secrets: map[string]string{"apiToken": "cf-token"}}
	updater, err := BuildUpdater(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := updater.Update(context.Background(), "www.example.test", net.ParseIP("203.0.113.5")); err != nil {
		t.Fatal(err)
	}
	if err := updater.Update(context.Background(), "www.example.test", net.ParseIP("203.0.113.6")); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if len(records) != 1 || records[0]["content"] != "203.0.113.6" {
		t.Fatalf("records=%v", records)
	}
	mu.Unlock()
	adapter, err := BuildDNS01Provider(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.PresentDNS01(context.Background(), "_acme-challenge.example.test", "txt-value"); err != nil {
		t.Fatal(err)
	}
	if err := adapter.CleanUpDNS01(context.Background(), "_acme-challenge.example.test", "txt-value"); err != nil {
		t.Fatal(err)
	}
}

func TestHetznerAndDigitalOceanProviders(t *testing.T) {
	// Hetzner mock
	var hmu sync.Mutex
	hrecs := []map[string]any{}
	hid := 1
	hsrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hmu.Lock()
		defer hmu.Unlock()
		if r.Header.Get("Auth-API-Token") != "ht-token" {
			http.Error(w, "auth", 401)
			return
		}
		switch {
		case r.URL.Path == "/zones":
			_ = json.NewEncoder(w).Encode(map[string]any{"zones": []map[string]any{{"id": "hz"}}})
		case r.URL.Path == "/records" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"records": hrecs})
		case r.URL.Path == "/records" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			body["id"] = fmt.Sprintf("hr-%d", hid)
			hid++
			hrecs = append(hrecs, body)
			_ = json.NewEncoder(w).Encode(body)
		case strings.HasPrefix(r.URL.Path, "/records/") && r.Method == http.MethodPut:
			id := strings.TrimPrefix(r.URL.Path, "/records/")
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			for i := range hrecs {
				if hrecs[i]["id"] == id {
					body["id"] = id
					hrecs[i] = body
				}
			}
			_ = json.NewEncoder(w).Encode(body)
		case strings.HasPrefix(r.URL.Path, "/records/") && r.Method == http.MethodDelete:
			id := strings.TrimPrefix(r.URL.Path, "/records/")
			out := hrecs[:0]
			for _, rec := range hrecs {
				if rec["id"] != id {
					out = append(out, rec)
				}
			}
			hrecs = out
			w.WriteHeader(200)
		default:
			t.Errorf("unexpected hetzner %s %s", r.Method, r.URL.Path)
		}
	}))
	defer hsrv.Close()
	hcfg := ProviderConfig{Name: "hz", Provider: "hetzner", Zone: "example.test", Endpoint: hsrv.URL, Options: map[string]string{}, Secrets: map[string]string{"apiToken": "ht-token"}}
	hup, err := BuildUpdater(hcfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := hup.Update(context.Background(), "app.example.test", net.ParseIP("203.0.113.7")); err != nil {
		t.Fatal(err)
	}
	if err := hup.Update(context.Background(), "app.example.test", net.ParseIP("203.0.113.8")); err != nil {
		t.Fatal(err)
	}
	hmu.Lock()
	if len(hrecs) != 1 || hrecs[0]["value"] != "203.0.113.8" || hrecs[0]["name"] != "app" {
		t.Fatalf("hetzner records=%v", hrecs)
	}
	hmu.Unlock()

	// DigitalOcean mock
	var dmu sync.Mutex
	drecs := []map[string]any{}
	did := 1
	dsrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dmu.Lock()
		defer dmu.Unlock()
		if r.Header.Get("Authorization") != "Bearer do-token" {
			http.Error(w, "auth", 401)
			return
		}
		switch {
		case r.URL.Path == "/domains/example.test/records" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"domain_records": drecs, "links": map[string]any{"pages": map[string]any{"next": ""}}})
		case r.URL.Path == "/domains/example.test/records" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			body["id"] = did
			did++
			drecs = append(drecs, body)
			_ = json.NewEncoder(w).Encode(body)
		case strings.HasPrefix(r.URL.Path, "/domains/example.test/records/") && r.Method == http.MethodPut:
			id := strings.TrimPrefix(r.URL.Path, "/domains/example.test/records/")
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			for i := range drecs {
				if fmt.Sprint(drecs[i]["id"]) == id {
					body["id"] = drecs[i]["id"]
					drecs[i] = body
				}
			}
			_ = json.NewEncoder(w).Encode(body)
		case strings.HasPrefix(r.URL.Path, "/domains/example.test/records/") && r.Method == http.MethodDelete:
			id := strings.TrimPrefix(r.URL.Path, "/domains/example.test/records/")
			out := drecs[:0]
			for _, rec := range drecs {
				if fmt.Sprint(rec["id"]) != id {
					out = append(out, rec)
				}
			}
			drecs = out
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected digitalocean %s %s", r.Method, r.URL.Path)
		}
	}))
	defer dsrv.Close()
	dcfg := ProviderConfig{Name: "do", Provider: "digitalocean", Zone: "example.test", Endpoint: dsrv.URL, Options: map[string]string{}, Secrets: map[string]string{"token": "do-token"}}
	dup, err := BuildUpdater(dcfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := dup.Update(context.Background(), "db.example.test", net.ParseIP("203.0.113.9")); err != nil {
		t.Fatal(err)
	}
	if err := dup.Update(context.Background(), "db.example.test", net.ParseIP("203.0.113.10")); err != nil {
		t.Fatal(err)
	}
	dmu.Lock()
	if len(drecs) != 1 || drecs[0]["data"] != "203.0.113.10" || drecs[0]["name"] != "db" {
		t.Fatalf("do records=%v", drecs)
	}
	dmu.Unlock()
}

func TestDeSECProviderRRsets(t *testing.T) {
	var mu sync.Mutex
	sets := map[string]map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Token ds-token" {
			http.Error(w, "auth", 401)
			return
		}
		base := "/domains/example.test/rrsets/"
		if r.URL.Path == base && r.Method == http.MethodGet {
			list := []map[string]any{}
			for _, v := range sets {
				list = append(list, v)
			}
			_ = json.NewEncoder(w).Encode(list)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, base)
		switch r.Method {
		case http.MethodPut:
			key = strings.TrimSuffix(key, "/")
			parts := strings.Split(key, "/")
			var body struct {
				TTL     int      `json:"ttl"`
				Records []string `json:"records"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			sub := ""
			if len(parts) == 2 {
				sub = parts[0]
			}
			rtype := parts[len(parts)-1]
			sets[key] = map[string]any{"subname": sub, "type": rtype, "ttl": body.TTL, "records": body.Records}
			w.WriteHeader(200)
		case http.MethodDelete:
			delete(sets, strings.TrimSuffix(key, "/"))
			w.WriteHeader(204)
		}
	}))
	defer srv.Close()
	cfg := ProviderConfig{Name: "desec", Provider: "desec", Zone: "example.test", Endpoint: srv.URL, Options: map[string]string{}, Secrets: map[string]string{"token": "ds-token"}}
	up, err := BuildUpdater(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := up.Update(context.Background(), "host.example.test", net.ParseIP("203.0.113.20")); err != nil {
		t.Fatal(err)
	}
	if err := up.Update(context.Background(), "host.example.test", net.ParseIP("203.0.113.21")); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	rrset := sets["host/A"]
	if rrset == nil || fmt.Sprint(rrset["records"]) != "[203.0.113.21]" {
		t.Fatalf("sets=%v", sets)
	}
	mu.Unlock()
	adapter, _ := BuildDNS01Provider(cfg)
	if err := adapter.PresentDNS01(context.Background(), "_acme-challenge.example.test", "v1"); err != nil {
		t.Fatal(err)
	}
	if err := adapter.CleanUpDNS01(context.Background(), "_acme-challenge.example.test", "v1"); err != nil {
		t.Fatal(err)
	}
}

func TestDynDNS2PresetsAndGeneric(t *testing.T) {
	var gotPath, gotQuery, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		u, p, ok := r.BasicAuth()
		if ok {
			gotAuth = u + ":" + p
		}
		switch r.URL.Path {
		case "/duck":
			_, _ = w.Write([]byte("OK"))
		case "/dynv6":
			_, _ = w.Write([]byte("addresses updated"))
		case "/nic":
			_, _ = w.Write([]byte("good 203.0.113.50"))
		case "/bad":
			_, _ = w.Write([]byte("badauth"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ctx := context.Background()

	duck, err := BuildUpdater(ProviderConfig{Name: "duck", Provider: "duckdns", Endpoint: srv.URL + "/duck", Hostname: "home.duckdns.org", Secrets: map[string]string{"token": "duck-secret"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := duck.Update(ctx, "home.duckdns.org", net.ParseIP("203.0.113.50")); err != nil {
		t.Fatal(err)
	}
	duckQuery, _ := url.ParseQuery(gotQuery)
	if gotPath != "/duck" || duckQuery.Get("domains") != "home" || duckQuery.Get("ip") != "203.0.113.50" || duckQuery.Get("token") != "duck-secret" {
		t.Fatalf("duck query=%s", gotQuery)
	}
	if err := duck.Update(ctx, "home.duckdns.org", net.ParseIP("2001:db8::1")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotQuery, "ipv6=2001%3Adb8%3A%3A1") {
		t.Fatalf("duck ipv6 query=%s", gotQuery)
	}

	dynv6, err := BuildUpdater(ProviderConfig{Name: "v6", Provider: "dynv6", Endpoint: srv.URL + "/dynv6", Hostname: "home.dynv6.net", Secrets: map[string]string{"token": "v6-token"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := dynv6.Update(ctx, "home.dynv6.net", net.ParseIP("203.0.113.51")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotQuery, "hostname=home.dynv6.net") || !strings.Contains(gotQuery, "ipv4=203.0.113.51") {
		t.Fatalf("dynv6 query=%s", gotQuery)
	}

	gotAuth = ""
	noip, err := BuildUpdater(ProviderConfig{Name: "noip", Provider: "noip", Endpoint: srv.URL + "/nic", Hostname: "home.example.test", Options: map[string]string{"username": "user"}, Secrets: map[string]string{"password": "pw"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := noip.Update(ctx, "home.example.test", net.ParseIP("203.0.113.52")); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "user:pw" || !strings.Contains(gotQuery, "hostname=home.example.test") || !strings.Contains(gotQuery, "myip=203.0.113.52") {
		t.Fatalf("noip auth=%q query=%q", gotAuth, gotQuery)
	}
	// OVH DynHost compatibility through generic DynDNS2.
	ovh, err := BuildUpdater(ProviderConfig{Name: "ovh", Provider: "ovh-dynhost", Endpoint: srv.URL + "/nic", Hostname: "home.example.test", Options: map[string]string{"username": "user"}, Secrets: map[string]string{"password": "pw"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := ovh.Update(ctx, "home.example.test", net.ParseIP("203.0.113.53")); err != nil {
		t.Fatal(err)
	}
	_, err = BuildUpdater(ProviderConfig{Name: "bad", Provider: "dyndns2", Endpoint: srv.URL + "/bad", Hostname: "home.example.test"})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRFC2136ProviderWithTSIGServer(t *testing.T) {
	keyName := "dyndns.example.test."
	secret := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	var mu sync.Mutex
	records := map[string]string{} // name|type|content -> ttl
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	handler := dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		mu.Lock()
		defer mu.Unlock()
		resp := new(dns.Msg)
		resp.SetReply(r)
		if r.Opcode == dns.OpcodeUpdate {
			for _, rr := range r.Ns {
				name := fqdn(rr.Header().Name)
				typ := dns.TypeToString[rr.Header().Rrtype]
				content := ""
				switch v := rr.(type) {
				case *dns.A:
					content = v.A.String()
				case *dns.AAAA:
					content = v.AAAA.String()
				case *dns.TXT:
					content = strings.Join(v.Txt, "")
				}
				key := name + "|" + typ + "|" + content
				if rr.Header().Class == dns.ClassNONE || rr.Header().Class == dns.ClassANY {
					if content != "" {
						delete(records, key)
					} else {
						for k := range records {
							parts := strings.SplitN(k, "|", 3)
							if parts[0] == name && parts[1] == typ {
								delete(records, k)
							}
						}
					}
				} else {
					records[key] = ""
				}
			}
		} else if len(r.Question) > 0 && r.Question[0].Qtype == dns.TypeA {
			q := fqdn(r.Question[0].Name)
			for k := range records {
				parts := strings.SplitN(k, "|", 3)
				if parts[0] == q && parts[1] == "A" {
					rr, _ := dns.NewRR(q + " 60 IN A " + parts[2])
					resp.Answer = append(resp.Answer, rr)
				}
			}
		} else if len(r.Question) > 0 && r.Question[0].Qtype == dns.TypeTXT {
			q := fqdn(r.Question[0].Name)
			for k := range records {
				parts := strings.SplitN(k, "|", 3)
				if parts[0] == q && parts[1] == "TXT" {
					rr, _ := dns.NewRR(q + ` 60 IN TXT "` + parts[2] + `"`)
					resp.Answer = append(resp.Answer, rr)
				}
			}
		}
		if tsig := r.IsTsig(); tsig != nil {
			resp.SetTsig(tsig.Hdr.Name, tsig.Algorithm, 300, time.Now().Unix())
		}
		_ = w.WriteMsg(resp)
	})
	srv := &dns.Server{Listener: ln, Net: "tcp", Handler: handler, TsigSecret: map[string]string{keyName: secret}, MsgAcceptFunc: func(dns.Header) dns.MsgAcceptAction { return dns.MsgAccept }}
	go func() { _ = srv.ActivateAndServe() }()
	defer srv.Shutdown()
	time.Sleep(50 * time.Millisecond)
	cfg := ProviderConfig{Name: "rfc", Provider: "rfc2136", Zone: "example.test", Options: map[string]string{"server": ln.Addr().String(), "keyName": keyName, "algorithm": "hmac-sha256"}, Secrets: map[string]string{"secret": secret}}
	updater, err := BuildUpdater(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := updater.Update(ctx, "host.example.test", net.ParseIP("203.0.113.30")); err != nil {
		t.Fatal(err)
	}
	if err := updater.Update(ctx, "host.example.test", net.ParseIP("203.0.113.31")); err != nil {
		t.Fatal(err)
	}
	recProv, err := BuildRecordProvider(cfg)
	if err != nil {
		t.Fatal(err)
	}
	list, err := recProv.ListRecords(ctx, "example.test", "A", "host.example.test")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Content != "203.0.113.31" {
		t.Fatalf("rfc2136 list=%v", list)
	}
	adapter, _ := BuildDNS01Provider(cfg)
	if err := adapter.PresentDNS01(ctx, "_acme-challenge.example.test", "rfc-token"); err != nil {
		t.Fatal(err)
	}
	txt, _ := recProv.ListRecords(ctx, "example.test", "TXT", "_acme-challenge.example.test")
	if len(txt) != 1 || txt[0].Content != "rfc-token" {
		t.Fatalf("rfc2136 txt=%v", txt)
	}
	if err := adapter.CleanUpDNS01(ctx, "_acme-challenge.example.test", "rfc-token"); err != nil {
		t.Fatal(err)
	}
	txt, _ = recProv.ListRecords(ctx, "example.test", "TXT", "_acme-challenge.example.test")
	if len(txt) != 0 {
		t.Fatalf("rfc2136 txt after cleanup=%v", txt)
	}
	_ = strconv.Itoa
}
