package edge

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/ingress"
)

// TestCorvusLiveIntegration exercises CorvusAdapter against a real Corvus
// container. It is opt-in because it needs a running Corvus admin endpoint
// plus a fresh instance (setup_required=true) and container-reachable host
// port mapping. Example:
//
//	MINICLOUD_EDGE_LIVE_CORVUS_URL=https://127.0.0.1:19443 \
//	MINICLOUD_EDGE_LIVE_PUBLIC_PORT=18080 \
//	MINICLOUD_EDGE_LIVE_UPSTREAM_HOST=169.254.1.2 \
//	MINICLOUD_EDGE_LIVE_INGRESS=1 \
//	MINICLOUD_EDGE_LIVE_BACKEND_PORT=28080 \
//	go test ./internal/edge -run TestCorvusLiveIntegration -v
func TestCorvusLiveIntegration(t *testing.T) {
	adminURL := strings.TrimSpace(os.Getenv("MINICLOUD_EDGE_LIVE_CORVUS_URL"))
	if adminURL == "" {
		t.Skip("set MINICLOUD_EDGE_LIVE_CORVUS_URL to run live Corvus container integration")
	}
	publicPort := strings.TrimSpace(os.Getenv("MINICLOUD_EDGE_LIVE_PUBLIC_PORT"))
	if publicPort == "" {
		publicPort = "18080"
	}
	upstreamHost := strings.TrimSpace(os.Getenv("MINICLOUD_EDGE_LIVE_UPSTREAM_HOST"))
	if upstreamHost == "" {
		upstreamHost = "127.0.0.1"
	}

	var mu sync.Mutex
	var lastHeaders http.Header
	var lastPath string
	backendPortNum := 0
	externalBackend := strings.TrimSpace(os.Getenv("MINICLOUD_EDGE_LIVE_BACKEND_PORT"))
	if externalBackend != "" {
		backendPortNum = outputPort(externalBackend)
		if backendPortNum <= 0 || backendPortNum > 65535 {
			t.Fatalf("invalid MINICLOUD_EDGE_LIVE_BACKEND_PORT=%q", externalBackend)
		}
	} else {
		backendListener, err := net.Listen("tcp", "0.0.0.0:0")
		if err != nil {
			t.Fatal(err)
		}
		backend := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			lastHeaders = r.Header.Clone()
			lastPath = r.URL.RequestURI()
			mu.Unlock()
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "backend-ok:"+r.URL.Path)
		}))
		backend.Listener = backendListener
		backend.Start()
		defer backend.Close()
		_, backendPort, err := net.SplitHostPort(backendListener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		backendPortNum = outputPort(backendPort)
	}
	upstreamPort := backendPortNum
	useIngress := os.Getenv("MINICLOUD_EDGE_LIVE_INGRESS") == "1"
	if useIngress {
		ing := ingress.New()
		if err := ing.ConfigureTrustedProxies([]string{"127.0.0.1/32", "169.254.1.2/32", "10.88.0.0/16"}); err != nil {
			t.Fatal(err)
		}
		backendTarget := net.JoinHostPort("127.0.0.1", strconv.Itoa(backendPortNum))
		for _, host := range []string{"edge-live-waf.example.test", "edge-live-rate.example.test"} {
			if err := ing.AddRoute(host, backendTarget); err != nil {
				t.Fatal(err)
			}
		}
		ingressLn, err := net.Listen("tcp", "0.0.0.0:0")
		if err != nil {
			t.Fatal(err)
		}
		_, ingressPortText, _ := net.SplitHostPort(ingressLn.Addr().String())
		upstreamPort = outputPort(ingressPortText)
		ingressSrv := &http.Server{Handler: ing.Handler(), ReadHeaderTimeout: 5 * time.Second}
		go func() { _ = ingressSrv.Serve(ingressLn) }()
		defer ingressSrv.Close()
	}
	t.Logf("live backend %s:%d upstream=%s:%d ingress=%v, Corvus admin %s, public port %s", upstreamHost, backendPortNum, upstreamHost, upstreamPort, useIngress, adminURL, publicPort)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	sec := newTestSecretService(t)
	setupToken := strings.TrimSpace(os.Getenv("MINICLOUD_EDGE_LIVE_SETUP_TOKEN"))
	if setupToken == "" {
		setupToken = "setup-token-edge-test-0123456789"
	}
	if _, err := sec.Put(ctx, "", "edge/corvus", SecretRefCorvusSetupToken, []byte(setupToken)); err != nil {
		t.Fatalf("seed live setup token: %v", err)
	}
	adapter, err := NewCorvusAdapter(CorvusConfig{BaseURL: adminURL, AdminEmail: "edge@example.test", SecretStore: sec})
	if err != nil {
		t.Fatal(err)
	}
	boot, err := adapter.Bootstrap(ctx)
	if err != nil {
		t.Fatalf("live bootstrap: %v", err)
	}
	if !boot.Created || !boot.APITokenStored || !boot.TokenVerified {
		t.Fatalf("live bootstrap result=%+v", boot)
	}
	boot2, err := adapter.Bootstrap(ctx)
	if err != nil {
		t.Fatalf("live second bootstrap: %v", err)
	}
	if boot2.Created || !boot2.TokenVerified {
		t.Fatalf("live second bootstrap result=%+v", boot2)
	}

	wafHost := "edge-live-waf.example.test"
	rateHost := "edge-live-rate.example.test"
	desired := EdgeDesired{
		Revision:         "live-rev-1",
		RealIPHeader:     "X-Forwarded-For",
		TrustedProxies:   []string{},
		AutobanExempt:    []string{"127.0.0.1/32", "::1/128"},
		InternalUpstream: EdgeUpstream{Scheme: "http", Host: upstreamHost, Port: upstreamPort},
		Routes: []EdgeRoute{
			{
				Host: wafHost, TenantUID: "t-live", ResourceUID: "r-live-waf", Kind: "tenant-resource", Profile: "api",
				Policy: EdgePolicy{Profile: "api", TLSForced: false, WAFEnabled: true, RequestsPerMinute: 6000, Burst: 600,
					MaxConnections: 100, MaxUploadMB: 64, BodyInspection: "block", UnderAttack: "off", SecurityHeaders: "basic",
					UpstreamTimeoutSeconds: 60, WebSocket: true, BypassPaths: []string{"/api"}},
				RateLimit:      EdgeRateLimit{Name: "mc-edge-live-waf", RequestsPerMinute: 6000, Burst: 600, MaxConnections: 100, Host: wafHost, TenantUID: "t-live"},
				UpstreamScheme: "http", UpstreamHost: upstreamHost, UpstreamPort: upstreamPort,
			},
			{
				Host: rateHost, TenantUID: "t-live", ResourceUID: "r-live-rate", Kind: "tenant-resource", Profile: "api",
				Policy: EdgePolicy{Profile: "api", TLSForced: false, WAFEnabled: true, RequestsPerMinute: 30, Burst: 0,
					MaxConnections: 100, MaxUploadMB: 64, BodyInspection: "log", UnderAttack: "off", SecurityHeaders: "off",
					UpstreamTimeoutSeconds: 60, WebSocket: false},
				RateLimit:      EdgeRateLimit{Name: "mc-edge-live-rate", RequestsPerMinute: 30, Burst: 0, MaxConnections: 100, Host: rateHost, TenantUID: "t-live"},
				UpstreamScheme: "http", UpstreamHost: upstreamHost, UpstreamPort: upstreamPort,
			},
		},
		Exceptions: []EdgeException{
			{Name: "mc-edge-bypass-live-api", Reason: "live API bypass", Host: wafHost, TenantUID: "t-live", Path: "/api", Skips: []string{"under_attack", "challenge", "body"}},
		},
	}
	syncRes, err := adapter.Sync(ctx, desired)
	if err != nil {
		t.Fatalf("live sync: %v", err)
	}
	if syncRes.Routes != 2 || syncRes.RateLimits != 2 || syncRes.Exceptions != 1 || syncRes.DeploymentID == 0 {
		t.Fatalf("live sync result=%+v", syncRes)
	}
	idempotent, err := adapter.Sync(ctx, desired)
	if err != nil {
		t.Fatalf("live idempotent sync: %v", err)
	}
	if idempotent.DeploymentID != syncRes.DeploymentID {
		if token, terr := adapter.bearer(ctx); terr == nil {
			auth := corvusAuth{Bearer: token}
			var hs, rls, exs []map[string]any
			var net map[string]any
			var ab map[string]any
			_, _ = adapter.doJSON(ctx, http.MethodGet, "/api/proxy-hosts", nil, auth, &hs)
			_, _ = adapter.doJSON(ctx, http.MethodGet, "/api/rate-limits", nil, auth, &rls)
			_, _ = adapter.doJSON(ctx, http.MethodGet, "/api/security-exceptions", nil, auth, &exs)
			_ = adapter.sessionRequestJSON(ctx, http.MethodGet, "/api/settings/network", nil, &net)
			_, _ = adapter.doJSON(ctx, http.MethodGet, "/api/settings/autoban", nil, auth, &ab)
			var audit []map[string]any
			_, _ = adapter.doJSON(ctx, http.MethodGet, "/api/audit?limit=30", nil, auth, &audit)
			raw, _ := json.Marshal(map[string]any{"hosts": hs, "rate_limits": rls, "exceptions": exs, "network": net, "autoban": ab, "audit": audit})
			t.Logf("LIVE STATE AFTER IDEMPOTENT SYNC: %s", raw)
		}
		t.Fatalf("idempotent live sync created deployment %d -> %d", syncRes.DeploymentID, idempotent.DeploymentID)
	}

	client := &http.Client{Timeout: 15 * time.Second}
	doRequest := func(host, method, path, body string) (*http.Response, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, "http://127.0.0.1:"+publicPort+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("live request %s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp, string(raw)
	}

	resp, body := doRequest(wafHost, http.MethodGet, "/hello?x=1", "")
	if resp.StatusCode != 200 || body != "backend-ok:/hello" {
		t.Fatalf("live proxy status=%d body=%q", resp.StatusCode, body)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("live security headers missing: %v", resp.Header)
	}
	mu.Lock()
	gotPath := lastPath
	gotHeaders := lastHeaders
	mu.Unlock()
	if gotPath != "" {
		if gotPath != "/hello?x=1" || gotHeaders.Get("X-Forwarded-For") == "" {
			t.Fatalf("live backend saw path=%q headers=%v", gotPath, gotHeaders)
		}
		if gotHeaders.Get("X-Request-ID") == "" {
			t.Fatalf("live Corvus did not propagate X-Request-ID: %v", gotHeaders)
		}
	} else {
		// External container backend echoes headers in its response.
		if resp.Header.Get("X-Echo-Request-ID") == "" {
			t.Fatalf("live external backend did not receive X-Request-ID: %v", resp.Header)
		}
		if resp.Header.Get("X-Echo-Forwarded-For") == "" {
			t.Fatalf("live external backend did not receive X-Forwarded-For: %v", resp.Header)
		}
	}

	// WAF exploit-path blocking must refuse dotfile probing.
	resp, body = doRequest(wafHost, http.MethodGet, "/.env", "")
	if resp.StatusCode != 403 {
		t.Fatalf("live WAF dotfile status=%d body=%q want 403", resp.StatusCode, body)
	}
	// Scoped /api bypass still works for normal API calls.
	resp, body = doRequest(wafHost, http.MethodPost, "/api/echo", `{"hello":"world"}`)
	if resp.StatusCode != 200 || body != "backend-ok:/api/echo" {
		t.Fatalf("live API bypass status=%d body=%q", resp.StatusCode, body)
	}

	// Per-host rate limit must return 429 without affecting the other host.
	seeRateLimit := false
	for i := 0; i < 20; i++ {
		resp, _ = doRequest(rateHost, http.MethodGet, "/rate", "")
		if resp.StatusCode == http.StatusTooManyRequests {
			seeRateLimit = true
			break
		}
	}
	if !seeRateLimit {
		t.Fatal("live Corvus rate limit never returned 429")
	}
	resp, body = doRequest(wafHost, http.MethodGet, "/still-ok", "")
	if resp.StatusCode != 200 || body != "backend-ok:/still-ok" {
		t.Fatalf("rate limit on one host affected another: status=%d body=%q", resp.StatusCode, body)
	}

	health, err := adapter.Health(ctx)
	if err != nil {
		t.Fatalf("live health: %v", err)
	}
	if !health.Available || health.SetupRequired || health.Version == "" || health.ConfigVersion == "" {
		raw, _ := json.Marshal(health)
		t.Fatalf("live health unexpected: %s", raw)
	}
	if health.GatewayUp == nil || !*health.GatewayUp || health.RedisUp == nil || !*health.RedisUp {
		t.Fatalf("live health components=%+v", health)
	}
	// Invalid desired config must fail and automatically roll back to the active baseline.
	invalid := desired
	invalid.Revision = "live-rev-invalid"
	invalid.Routes = append([]EdgeRoute(nil), desired.Routes...)
	invalid.Routes[0].Host = "bad host"
	invalidResult, err := adapter.Sync(ctx, invalid)
	if err == nil || !invalidResult.RollbackUsed || invalidResult.RollbackTarget != syncRes.DeploymentID {
		t.Fatalf("live invalid config not rolled back: result=%+v err=%v", invalidResult, err)
	}
	if err := adapter.Rollback(ctx, syncRes.DeploymentID); err != nil {
		t.Fatalf("live rollback to deployment %d: %v", syncRes.DeploymentID, err)
	}
	backup, err := adapter.Backup(ctx)
	if err != nil {
		t.Fatalf("live backup: %v", err)
	}
	if len(backup) < 2 || backup[0] != 0x1f || backup[1] != 0x8b {
		t.Fatalf("live backup is not gzip tar.gz (len=%d)", len(backup))
	}
	gz, err := gzip.NewReader(bytes.NewReader(backup))
	if err != nil {
		t.Fatalf("live backup gzip: %v", err)
	}
	tr := tar.NewReader(gz)
	foundManifest := false
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("live backup tar: %v", err)
		}
		if hdr.Name == "manifest.json" {
			raw, _ := io.ReadAll(tr)
			if !bytes.Contains(raw, []byte("format")) || !bytes.Contains(raw, []byte("files")) {
				t.Fatalf("live backup manifest unexpected: %s", raw)
			}
			foundManifest = true
		}
	}
	if !foundManifest {
		t.Fatal("live backup missing manifest.json")
	}
	if err := validateCorvusBackupArchive(backup); err != nil {
		t.Fatalf("live backup rejected by production validator: %v", err)
	}
	if err := adapter.Restore(ctx, backup); err != nil {
		t.Fatalf("live restore upload/confirm: %v", err)
	}
	t.Logf("live Corvus OK: route=%s rate=%s deployment=%d version=%s bans=%d backupBytes=%d ingress=%v", wafHost, rateHost, syncRes.DeploymentID, health.Version, health.Bans, len(backup), useIngress)
}
