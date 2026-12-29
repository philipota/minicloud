package ddns

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestResolverStaticAndHTTP(t *testing.T) {
	static := &Resolver{Static: net.ParseIP("203.0.113.10")}
	ip, err := static.PublicIP(context.Background())
	if err != nil || ip.String() != "203.0.113.10" {
		t.Fatalf("ip=%v err=%v", ip, err)
	}
	if _, err := (&Resolver{Static: net.ParseIP("127.0.0.1")}).PublicIP(context.Background()); err == nil {
		t.Fatal("loopback accepted as public IP")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			_, _ = w.Write([]byte("not-an-ip"))
			return
		}
		_, _ = w.Write([]byte("198.51.100.7\n"))
	}))
	defer srv.Close()
	r := &Resolver{URLs: []string{srv.URL + "/bad", srv.URL + "/good"}}
	ip, err = r.PublicIP(context.Background())
	if err != nil || ip.String() != "198.51.100.7" {
		t.Fatalf("http ip=%v err=%v", ip, err)
	}
	if _, err := (&Resolver{URLs: []string{"http://example.test/ip"}}).PublicIP(context.Background()); err == nil {
		t.Fatal("non-loopback HTTP accepted")
	}
}

func TestOVHDynHostProtocol(t *testing.T) {
	var gotUser, gotPass, gotHost, gotIP, rawQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser, gotPass, _ = r.BasicAuth()
		gotHost = r.URL.Query().Get("hostname")
		gotIP = r.URL.Query().Get("myip")
		rawQuery = r.URL.RawQuery
		_, _ = w.Write([]byte("good 203.0.113.5"))
	}))
	defer srv.Close()
	client := &OVHDynHost{Endpoint: srv.URL, Login: "dyn-user", Password: "s3cret-pass"}
	if err := client.Update(context.Background(), "home.example.test", net.ParseIP("203.0.113.5")); err != nil {
		t.Fatal(err)
	}
	if gotUser != "dyn-user" || gotPass != "s3cret-pass" || gotHost != "home.example.test" || gotIP != "203.0.113.5" || strings.Contains(rawQuery, "s3cret") {
		t.Fatalf("request user=%q pass=%q host=%q ip=%q query=%q", gotUser, gotPass, gotHost, gotIP, rawQuery)
	}
	// nochg is success; badauth is an error without leaking credentials.
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("nochg 203.0.113.5")) })
	if err := client.Update(context.Background(), "home.example.test", net.ParseIP("203.0.113.5")); err != nil {
		t.Fatalf("nochg treated as error: %v", err)
	}
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("badauth")) })
	if err := client.Update(context.Background(), "home.example.test", net.ParseIP("203.0.113.5")); err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("badauth err=%v", err)
	}
	if err := (&OVHDynHost{Endpoint: "http://example.test/update", Login: "a", Password: "b"}).Update(context.Background(), "h.example", net.ParseIP("203.0.113.5")); err == nil {
		t.Fatal("plain HTTP endpoint accepted")
	}
}

func TestOVHAPIUpdatesRecordWithSignature(t *testing.T) {
	var mu sync.Mutex
	calls := []string{}
	created := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		app := r.Header.Get("X-Ovh-Application")
		ck := r.Header.Get("X-Ovh-Consumer")
		ts := r.Header.Get("X-Ovh-Timestamp")
		sig := r.Header.Get("X-Ovh-Signature")
		body := ""
		if r.Body != nil {
			buf := make([]byte, 4096)
			n, _ := r.Body.Read(buf)
			body = string(buf[:n])
		}
		api := &OVHAPI{ApplicationSecret: "app-secret", ConsumerKey: "consumer-key"}
		// recompute with known timestamp value
		var tsInt int64
		_, _ = fmtSscan(ts, &tsInt)
		want := api.sign(r.Method, "http://"+r.Host+r.URL.RequestURI(), body, tsInt)
		if app != "app-key" || ck != "consumer-key" || sig != want {
			t.Errorf("bad signing headers app=%q ck=%q sig=%q want=%q", app, ck, sig, want)
		}
		switch {
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/record"):
			if !created {
				_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 42, "target": "198.51.100.1", "ttl": 300, "subDomain": "www", "fieldType": "A"}})
			} else {
				_ = json.NewEncoder(w).Encode([]map[string]any{})
			}
		case r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/record/42"):
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 42})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/record"):
			created = true
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 43})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/refresh"):
			_, _ = w.Write([]byte("null"))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()
	fixed := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	api := &OVHAPI{
		Endpoint: srv.URL, ApplicationKey: "app-key", ApplicationSecret: "app-secret", ConsumerKey: "consumer-key",
		Zone: "example.test", SubDomain: "www", FieldType: "A", Now: func() time.Time { return fixed },
	}
	if err := api.Update(context.Background(), "www.example.test", net.ParseIP("203.0.113.9")); err != nil {
		t.Fatal(err)
	}
	// Existing record update: GET, PUT, refresh.
	if len(calls) != 3 || !strings.HasPrefix(calls[1], "PUT ") || !strings.HasSuffix(calls[2], "/refresh") {
		t.Fatalf("calls=%v", calls)
	}
	// Creation path when no record exists: set created false? reset by replacing handler state.
	mu.Lock()
	created = true // GET returns empty now
	calls = nil
	mu.Unlock()
	if err := api.Update(context.Background(), "www.example.test", net.ParseIP("203.0.113.10")); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 3 || !strings.HasPrefix(calls[1], "POST ") || !strings.HasSuffix(calls[1], "/record") {
		t.Fatalf("create calls=%v", calls)
	}
}

func fmtSscan(s string, dst *int64) (int, error) {
	var n int64
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, nil
		}
		n = n*10 + int64(c-'0')
	}
	*dst = n
	return 1, nil
}

type recordingUpdater struct {
	hosts []string
	ips   []string
	fail  error
}

func (r *recordingUpdater) Update(ctx context.Context, hostname string, ip net.IP) error {
	if r.fail != nil {
		return r.fail
	}
	r.hosts = append(r.hosts, hostname)
	r.ips = append(r.ips, ip.String())
	return nil
}

func TestServicePublishesChangesAndPersistsState(t *testing.T) {
	dir := t.TempDir()
	up := &recordingUpdater{}
	var gotIP net.IP
	svc := &Service{
		Resolver: &Resolver{Static: net.ParseIP("203.0.113.20")},
		Targets:  []Target{{Updater: up, Hostname: "home.example.test"}},
		OnIP:     func(ip net.IP) { gotIP = ip },
		StateDir: dir,
	}
	ip, changed, err := svc.CheckOnce(context.Background(), false)
	if err != nil || !changed || ip.String() != "203.0.113.20" || gotIP.String() != "203.0.113.20" {
		t.Fatalf("first ip=%v changed=%v got=%v err=%v", ip, changed, gotIP, err)
	}
	if len(up.ips) != 1 || up.ips[0] != "203.0.113.20" || up.hosts[0] != "home.example.test" {
		t.Fatalf("updater calls=%+v", up)
	}
	// Same IP: local DNS still receives it but provider is not called again.
	_, changed, err = svc.CheckOnce(context.Background(), false)
	if err != nil || changed || len(up.ips) != 1 {
		t.Fatalf("second changed=%v ips=%v err=%v", changed, up.ips, err)
	}
	st, err := os.Stat(filepath.Join(dir, "ddns.json"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("state mode=%v err=%v", st, err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "ddns.json"))
	if strings.Contains(string(raw), "s3cret") || !strings.Contains(string(raw), "203.0.113.20") {
		t.Fatalf("state=%s", raw)
	}
	// A fresh service loads persisted last IP and does not re-call provider.
	up2 := &recordingUpdater{}
	svc2 := &Service{Resolver: &Resolver{Static: net.ParseIP("203.0.113.20")}, Targets: []Target{{Updater: up2, Hostname: "home.example.test"}}, StateDir: dir}
	if _, changed, err := svc2.CheckOnce(context.Background(), false); err != nil || changed || len(up2.ips) != 0 {
		t.Fatalf("persisted changed=%v ips=%v err=%v", changed, up2.ips, err)
	}
	// New IP triggers update.
	up3 := &recordingUpdater{}
	svc3 := &Service{Resolver: &Resolver{Static: net.ParseIP("203.0.113.21")}, Targets: []Target{{Updater: up3, Hostname: "home.example.test"}}, StateDir: dir}
	if _, changed, err := svc3.CheckOnce(context.Background(), false); err != nil || !changed || len(up3.ips) != 1 || up3.ips[0] != "203.0.113.21" {
		t.Fatalf("new ip changed=%v ips=%v err=%v", changed, up3.ips, err)
	}
	// Failed provider update does not persist new IP.
	bad := t.TempDir()
	failing := &recordingUpdater{fail: os.ErrInvalid}
	svc4 := &Service{Resolver: &Resolver{Static: net.ParseIP("203.0.113.30")}, Targets: []Target{{Updater: failing, Hostname: "home.example.test"}}, StateDir: bad}
	if _, changed, err := svc4.CheckOnce(context.Background(), false); err == nil || changed {
		t.Fatalf("failed update changed=%v err=%v", changed, err)
	}
	if _, err := os.Stat(filepath.Join(bad, "ddns.json")); !os.IsNotExist(err) {
		t.Fatalf("state persisted after failed update: %v", err)
	}
}

func TestOVHAPIListRecordsFetchesRecordIDs(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		switch r.URL.Path {
		case "/domain/zone/example.test/record":
			if r.URL.Query().Get("fieldType") != "A" || r.URL.Query().Get("subDomain") != "vpn.minicloud" {
				t.Errorf("unexpected query: %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode([]int64{7, 9})
		case "/domain/zone/example.test/record/7":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 7, "target": "198.51.100.7", "ttl": 60, "subDomain": "vpn.minicloud", "fieldType": "A"})
		case "/domain/zone/example.test/record/9":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 9, "target": "198.51.100.9", "ttl": 60, "subDomain": "vpn.minicloud", "fieldType": "A"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	api := &OVHAPI{
		Endpoint: srv.URL, ApplicationKey: "app-key", ApplicationSecret: "app-secret", ConsumerKey: "consumer-key",
		Zone: "example.test",
	}
	records, err := api.ListRecords(context.Background(), "example.test", "A", "vpn.minicloud.example.test")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0].Content != "198.51.100.7" || records[1].ID != "9" {
		t.Fatalf("records=%+v", records)
	}
	if len(paths) != 3 || paths[0] != "GET /domain/zone/example.test/record" {
		t.Fatalf("paths=%v", paths)
	}
}
