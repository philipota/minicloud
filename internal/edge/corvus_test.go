package edge

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/philipota/minicloud/internal/images"
	cloudruntime "github.com/philipota/minicloud/internal/runtime"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/store"
)

func TestCorvusContainerSpecIsHardened(t *testing.T) {
	spec := CorvusContainerSpec(CorvusRuntimeConfig{SetupToken: "setup-token-very-secret"})
	if spec.ResourceUID != "platform-edge-corvus" || spec.Image != DefaultCorvusImage {
		t.Fatalf("identity/image=%q %q", spec.ResourceUID, spec.Image)
	}
	if !DefaultCorvusImagePinned(DefaultCorvusImage) || !strings.Contains(DefaultCorvusImage, "@sha256:") {
		t.Fatalf("default Corvus image must be pinned by tag and digest: %q", DefaultCorvusImage)
	}
	if DefaultCorvusImage != images.CorvusGateway1122 {
		t.Fatalf("default Corvus image drifted from internal/images: %q != %q", DefaultCorvusImage, images.CorvusGateway1122)
	}
	for _, bad := range []string{"", "ghcr.io/corvus-gateway/gateway:1.12.2", "ghcr.io/corvus-gateway/gateway:latest", "ghcr.io/corvus-gateway/gateway@sha256:abc", "ghcr.io/corvus-gateway/gateway@sha512:" + strings.Repeat("a", 64)} {
		if DefaultCorvusImagePinned(bad) {
			t.Fatalf("unpinned/malformed image accepted: %q", bad)
		}
	}
	if spec.HostNetwork || !spec.HostLoopback || !spec.NativeTLS || !spec.ReadOnlyRootFS || !spec.NoNewPrivileges || !spec.DisableIdentitySidecar {
		t.Fatalf("rootless hardening flags missing: %+v", spec)
	}
	if spec.User != "" || spec.VolumeOwner != "" {
		t.Fatalf("Corvus must defer process and volume ownership to the configured app account, got user=%q volumeOwner=%q", spec.User, spec.VolumeOwner)
	}
	if len(spec.Capabilities) != 1 || spec.Capabilities[0] != "CAP_NET_BIND_SERVICE" {
		t.Fatalf("rootless Corvus must receive only pod-local CAP_NET_BIND_SERVICE: %v", spec.Capabilities)
	}
	if len(spec.Tmpfs) != 1 || !strings.HasPrefix(spec.Tmpfs[0], "/tmp:size=256m") || !strings.Contains(spec.Tmpfs[0], "noexec") {
		t.Fatalf("tmpfs=%v", spec.Tmpfs)
	}
	if len(spec.Volumes) != 1 || spec.Volumes[0].Name != "data" || spec.Volumes[0].ContainerPath != "/data" {
		t.Fatalf("volumes=%+v", spec.Volumes)
	}
	if spec.Env["CORVUS_ADMIN_LISTEN"] != CorvusAdminContainerListen || spec.Env["CORVUS_HEALTH_LISTEN"] != CorvusHealthContainerListen {
		t.Fatalf("admin/health must listen on the isolated pod interface: %+v", spec.Env)
	}
	if spec.Env["CORVUS_SETUP_TOKEN_FILE"] != "/run/minicloud/secrets/corvus_setup_token" || spec.Env["CORVUS_SETUP_TOKEN"] != "" {
		t.Fatalf("setup token must only come from the projected secret file: %+v", spec.Env)
	}
	if spec.Env["CORVUS_UPDATE_CHECK"] != "false" {
		t.Fatalf("update check should be off: %+v", spec.Env)
	}
	foundSecret := false
	for _, b := range spec.SecretBindings {
		if b.Path == "corvus_setup_token" {
			foundSecret = true
			if b.Ref != SecretRefCorvusSetupToken || b.Mode != 0o600 || b.Name != "corvus-setup-token" || b.ReloadMode != "container-restart" {
				t.Fatalf("setup token binding=%+v", b)
			}
		}
	}
	if !foundSecret {
		t.Fatalf("missing setup token secret binding: %+v", spec.SecretBindings)
	}
	if len(spec.Files) != 0 {
		t.Fatalf("setup token must be a projected binding, not a file mount: %+v", spec.Files)
	}
	ports := map[string]int{}
	for _, p := range spec.Ports {
		ports[p.Name] = p.HostPort
	}
	if ports["http"] != DefaultCorvusHTTPPort || ports["https"] != DefaultCorvusHTTPSPort || ports["https-udp"] != DefaultCorvusHTTPSPort || ports["admin"] != 9443 || ports["health"] != 9200 || ports["mqtt-tls"] != DefaultCorvusMQTTTLSHostPort {
		t.Fatalf("ports=%+v", spec.Ports)
	}
	binds := map[string]string{}
	for _, p := range spec.Ports {
		binds[p.Name] = p.BindAddress
	}
	if binds["admin"] != "127.0.0.1" || binds["health"] != "127.0.0.1" {
		t.Fatalf("admin/health must only be published on host loopback: %+v", binds)
	}
}

func TestCorvusContainerSpecCorvusBridgeAndPorts(t *testing.T) {
	spec := CorvusContainerSpec(CorvusRuntimeConfig{
		SetupToken: "setup-token", MQTTTLSPort: 9883, XMPPClientPort: 5223,
		MQTTBridge: &CorvusMQTTBridgeConfig{TargetHost: "169.254.1.2", TargetPort: 20011, ServerName: "broker.prod.acme.home.lab"},
	})
	byName := map[string]cloudruntime.Port{}
	for _, p := range spec.Ports {
		byName[p.Name] = p
	}
	if byName["http"].ContainerPort != 80 || byName["https"].ContainerPort != 443 || byName["mqtt-tls"].HostPort != 9883 || byName["mqtt-tls"].ContainerPort != 8883 {
		t.Fatalf("ports=%+v", spec.Ports)
	}
	xmpp, ok := byName["xmpp-client"]
	if !ok || xmpp.ContainerPort != DefaultCorvusXMPPTLSContainerPort || xmpp.HostPort != 5223 || xmpp.Protocol != "tcp" || xmpp.BindAddress != "0.0.0.0" {
		t.Fatalf("xmpp direct TLS port missing/invalid: %+v", spec.Ports)
	}
	if _, ok := byName["https-udp"]; !ok {
		t.Fatalf("Corvus termination mode must publish HTTPS UDP: %+v", spec.Ports)
	}
	if len(spec.TCPTLSBridges) != 1 {
		t.Fatalf("bridges=%+v", spec.TCPTLSBridges)
	}
	bridge := spec.TCPTLSBridges[0]
	if bridge.Name != "mqtt" || bridge.ListenPort != DefaultCorvusMQTTBridgePort || bridge.TargetHost != "169.254.1.2" || bridge.TargetPort != 20011 || bridge.ServerName != "broker.prod.acme.home.lab" {
		t.Fatalf("bridge=%+v", bridge)
	}
	withXMPP := CorvusContainerSpec(CorvusRuntimeConfig{
		SetupToken: "setup-token", XMPPClientPort: 5223,
		XMPPBridge: &CorvusMQTTBridgeConfig{TargetHost: "169.254.1.2", TargetPort: 18093, ServerName: "chat.minicloud.example.test"},
	})
	if len(withXMPP.TCPTLSBridges) != 1 {
		t.Fatalf("xmpp bridges=%+v", withXMPP.TCPTLSBridges)
	}
	xmppBridge := withXMPP.TCPTLSBridges[0]
	if xmppBridge.Name != "xmpp" || xmppBridge.ListenPort != DefaultCorvusXMPPBridgePort ||
		xmppBridge.TargetHost != "169.254.1.2" || xmppBridge.TargetPort != 18093 ||
		xmppBridge.ServerName != "chat.minicloud.example.test" {
		t.Fatalf("xmpp bridge=%+v", xmppBridge)
	}
}

func TestCorvusContainerSpecMinicloudPassthroughMode(t *testing.T) {
	spec := CorvusContainerSpec(CorvusRuntimeConfig{
		SetupToken: "setup-token", TLSProvider: TLSTerminationMinicloud,
		MQTTBridge: &CorvusMQTTBridgeConfig{TargetHost: "169.254.1.2", TargetPort: 20011, ServerName: "broker.prod.acme.home.lab"},
	})
	byName := map[string]cloudruntime.Port{}
	for _, p := range spec.Ports {
		byName[p.Name] = p
	}
	if _, ok := byName["xmpp-client"]; ok {
		t.Fatalf("xmpp client port must not be published unless configured: %+v", spec.Ports)
	}
	if byName["http"].ContainerPort != DefaultCorvusPassthroughHTTPPort || byName["http"].HostPort != DefaultCorvusHTTPPort ||
		byName["https"].ContainerPort != DefaultCorvusPassthroughHTTPSPort || byName["https"].HostPort != DefaultCorvusHTTPSPort ||
		byName["mqtt-tls"].ContainerPort != DefaultCorvusMQTTTLSContainerPort || byName["mqtt-tls"].HostPort != DefaultCorvusMQTTTLSHostPort {
		t.Fatalf("configured ports=%+v", spec.Ports)
	}
	if _, ok := byName["https-udp"]; ok {
		t.Fatalf("minicloud passthrough mode must not publish unused UDP: %+v", spec.Ports)
	}
	if len(spec.TCPTLSBridges) != 0 {
		t.Fatalf("minicloud mode must not start the Corvus re-origination bridge: %+v", spec.TCPTLSBridges)
	}
}

type fakeCorvusState struct {
	mu            sync.Mutex
	setupRequired bool
	setupToken    string
	adminEmail    string
	adminPassword string
	session       string
	apiToken      string
	nextID        int64
	// stateful API resources
	proxyHosts       []map[string]any
	streams          []map[string]any
	certificates     []map[string]any
	rateLimits       []map[string]any
	exceptions       []map[string]any
	exceptionInputs  []map[string]any
	deployments      []map[string]any
	network          map[string]any
	autoban          map[string]any
	failDeploy       bool
	rollbackTarget   int64
	rollbackCalls    []int64
	rollbackStatus   string
	unauthorized     []string
	omitRateLimitID  bool
	tokenCreates     int
	meFail           bool
	deleted          []string
	backupBytes      []byte
	restoreUploaded  []byte
	restoreConfirmed bool
}

func newFakeCorvus(t *testing.T) (*fakeCorvusState, *httptest.Server) {
	t.Helper()
	st := &fakeCorvusState{
		setupRequired: true, session: "session-test", apiToken: "cvs_testtoken123",
		nextID: 1, network: map[string]any{}, autoban: map[string]any{},
		backupBytes: []byte("fake-corvus-archive"),
	}
	srv := httptest.NewServer(http.HandlerFunc(st.serveHTTP))
	t.Cleanup(srv.Close)
	return st, srv
}

func (f *fakeCorvusState) id() int64 {
	f.nextID++
	return f.nextID
}

func (f *fakeCorvusState) serveHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	write := func(code int, v any) {
		if b, ok := v.([]byte); ok {
			w.Header().Set("Content-Type", "application/gzip")
			w.WriteHeader(code)
			_, _ = w.Write(b)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		if s, ok := v.(string); ok {
			_, _ = w.Write([]byte(s))
			return
		}
		_ = json.NewEncoder(w).Encode(v)
	}
	fail := func(code int, kind, msg string) { write(code, map[string]any{"error": kind, "message": msg}) }
	decode := func(dst any) bool {
		if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
			fail(400, "bad_request", "invalid json")
			return false
		}
		return true
	}
	requireBearer := func() bool {
		if r.Header.Get("Authorization") != "Bearer "+f.apiToken {
			f.unauthorized = append(f.unauthorized, r.Method+" "+r.URL.Path)
			fail(401, "unauthorized", "missing or invalid token")
			return false
		}
		return true
	}
	requireSession := func() bool {
		c, err := r.Cookie("corvus_session")
		if err != nil || c.Value != f.session {
			fail(403, "session_required", "session required")
			return false
		}
		if r.Method != http.MethodGet && r.Header.Get("X-Corvus-Request") != "1" {
			fail(403, "csrf", "missing csrf header")
			return false
		}
		return true
	}
	path := r.URL.Path
	switch {
	case r.Method == http.MethodGet && path == "/api/backup":
		if !requireSession() {
			return
		}
		write(200, append([]byte(nil), f.backupBytes...))
	case r.Method == http.MethodPost && path == "/api/backup/restore":
		if !requireSession() {
			return
		}
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			fail(400, "bad_request", "invalid multipart")
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			fail(400, "bad_request", "missing file")
			return
		}
		raw, _ := io.ReadAll(file)
		_ = file.Close()
		f.restoreUploaded = append([]byte(nil), raw...)
		write(200, map[string]any{"state": "uploaded"})
	case r.Method == http.MethodPost && path == "/api/backup/restore/confirm":
		if !requireSession() {
			return
		}
		f.restoreConfirmed = true
		write(200, map[string]any{"state": "pending"})
	case r.Method == http.MethodGet && path == "/api/status":
		write(200, map[string]any{"setup_required": f.setupRequired, "version": "1.12.2"})
	case r.Method == http.MethodPost && path == "/api/setup":
		if r.Header.Get("X-Corvus-Request") != "1" {
			fail(403, "csrf", "missing X-Corvus-Request header")
			return
		}
		var in struct{ Token, Email, Name, Password string }
		if !decode(&in) {
			return
		}
		if !f.setupRequired {
			fail(409, "already_setup", "already setup")
			return
		}
		if f.setupToken != "__accept_posted__" && in.Token != f.setupToken {
			fail(403, "invalid_token", "invalid setup token")
			return
		}
		if f.setupToken == "__accept_posted__" {
			f.setupToken = in.Token
		}
		if len(in.Password) < 10 || len(in.Password) > 72 || !strings.Contains(in.Email, "@") {
			fail(422, "validation", "invalid admin")
			return
		}
		f.setupRequired = false
		f.adminEmail, f.adminPassword = strings.ToLower(strings.TrimSpace(in.Email)), in.Password
		http.SetCookie(w, &http.Cookie{Name: "corvus_session", Value: f.session, Path: "/", HttpOnly: true})
		write(201, map[string]any{"email": f.adminEmail, "role": "admin"})
	case r.Method == http.MethodPost && path == "/api/auth/login":
		if r.Header.Get("X-Corvus-Request") != "1" {
			fail(403, "csrf", "missing X-Corvus-Request header")
			return
		}
		var in struct{ Email, Password string }
		if !decode(&in) {
			return
		}
		if strings.ToLower(strings.TrimSpace(in.Email)) != f.adminEmail || in.Password != f.adminPassword {
			fail(401, "invalid_credentials", "bad credentials")
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "corvus_session", Value: f.session, Path: "/", HttpOnly: true})
		write(200, map[string]any{"email": f.adminEmail, "role": "admin"})
	case r.Method == http.MethodGet && path == "/api/auth/me":
		if f.meFail {
			fail(500, "internal", "temporary verification failure")
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+f.apiToken {
			fail(401, "unauthorized", "bad token")
			return
		}
		write(200, map[string]any{"role": "admin", "name": "minicloud"})
	case r.Method == http.MethodPost && path == "/api/tokens":
		if !requireSession() {
			return
		}
		f.tokenCreates++
		write(201, map[string]any{"id": 1, "token": f.apiToken, "name": "minicloud-edge", "role": "admin"})
	case r.Method == http.MethodGet && path == "/api/proxy-hosts":
		if !requireBearer() {
			return
		}
		write(200, f.proxyHosts)
	case r.Method == http.MethodPost && path == "/api/proxy-hosts":
		if !requireBearer() {
			return
		}
		var in map[string]any
		if !decode(&in) {
			return
		}
		in["id"] = float64(f.id())
		f.proxyHosts = append(f.proxyHosts, in)
		write(201, map[string]any{"proxy_host": in, "version": 1})
	case strings.HasPrefix(path, "/api/proxy-hosts/"):
		if !requireBearer() {
			return
		}
		id := strings.TrimPrefix(path, "/api/proxy-hosts/")
		switch r.Method {
		case http.MethodPut:
			var in map[string]any
			if !decode(&in) {
				return
			}
			for i, h := range f.proxyHosts {
				if fmt.Sprint(int64(h["id"].(float64))) == id {
					in["id"] = h["id"]
					f.proxyHosts[i] = in
					write(200, map[string]any{"proxy_host": in, "version": 2})
					return
				}
			}
			fail(404, "not_found", "host not found")
		case http.MethodDelete:
			f.deleted = append(f.deleted, path)
			for i, h := range f.proxyHosts {
				if fmt.Sprint(int64(h["id"].(float64))) == id {
					f.proxyHosts = append(f.proxyHosts[:i], f.proxyHosts[i+1:]...)
					write(200, map[string]any{"status": "ok"})
					return
				}
			}
			fail(404, "not_found", "host not found")
		}
	case r.Method == http.MethodGet && path == "/api/rate-limits":
		if !requireBearer() {
			return
		}
		write(200, f.rateLimits)
	case r.Method == http.MethodPost && path == "/api/rate-limits":
		if !requireBearer() {
			return
		}
		var in map[string]any
		if !decode(&in) {
			return
		}
		in["id"] = float64(f.id())
		f.rateLimits = append(f.rateLimits, in)
		write(201, map[string]any{"rate_limit": in, "version": 1})
	case strings.HasPrefix(path, "/api/rate-limits/"):
		if !requireBearer() {
			return
		}
		id := strings.TrimPrefix(path, "/api/rate-limits/")
		switch r.Method {
		case http.MethodPut:
			var in map[string]any
			if !decode(&in) {
				return
			}
			for i, rl := range f.rateLimits {
				if fmt.Sprint(int64(rl["id"].(float64))) == id {
					in["id"] = rl["id"]
					f.rateLimits[i] = in
					write(200, map[string]any{"rate_limit": in, "version": 2})
					return
				}
			}
			fail(404, "not_found", "rate limit not found")
		case http.MethodDelete:
			f.deleted = append(f.deleted, path)
			for i, rl := range f.rateLimits {
				if fmt.Sprint(int64(rl["id"].(float64))) == id {
					f.rateLimits = append(f.rateLimits[:i], f.rateLimits[i+1:]...)
					write(200, map[string]any{"version": 2})
					return
				}
			}
			fail(404, "not_found", "rate limit not found")
		}
	case r.Method == http.MethodGet && path == "/api/security-exceptions":
		if !requireBearer() {
			return
		}
		write(200, f.exceptions)
	case r.Method == http.MethodPost && path == "/api/security-exceptions":
		if !requireBearer() {
			return
		}
		var in map[string]any
		if !decode(&in) {
			return
		}
		copiedInput := map[string]any{}
		for k, v := range in {
			copiedInput[k] = v
		}
		f.exceptionInputs = append(f.exceptionInputs, copiedInput)
		ex := map[string]any{"id": float64(f.id())}
		for k, v := range in {
			ex[k] = v
		}
		// Corvus returns confirm as write-only and omits it from stored/listed views.
		delete(ex, "confirm")
		f.exceptions = append(f.exceptions, ex)
		write(201, map[string]any{"exception": ex, "version": 1})
	case strings.HasPrefix(path, "/api/security-exceptions/"):
		if !requireBearer() {
			return
		}
		id := strings.TrimPrefix(path, "/api/security-exceptions/")
		switch r.Method {
		case http.MethodPut:
			var in map[string]any
			if !decode(&in) {
				return
			}
			for i, ex := range f.exceptions {
				if fmt.Sprint(int64(ex["id"].(float64))) == id {
					in["id"] = ex["id"]
					f.exceptions[i] = in
					write(200, map[string]any{"exception": in, "version": 2})
					return
				}
			}
			fail(404, "not_found", "exception not found")
		case http.MethodDelete:
			f.deleted = append(f.deleted, path)
			for i, ex := range f.exceptions {
				if fmt.Sprint(int64(ex["id"].(float64))) == id {
					f.exceptions = append(f.exceptions[:i], f.exceptions[i+1:]...)
					write(200, map[string]any{"version": 2})
					return
				}
			}
			fail(404, "not_found", "exception not found")
		}
	case r.Method == http.MethodPut && path == "/api/settings/network":
		if !requireSession() {
			return
		}
		var in map[string]any
		if !decode(&in) {
			return
		}
		for k, v := range in {
			f.network[k] = v
		}
		write(200, f.network)
	case r.Method == http.MethodGet && path == "/api/settings/network":
		if !requireSession() {
			return
		}
		write(200, f.network)
	case r.Method == http.MethodGet && path == "/api/settings/autoban":
		if !requireBearer() {
			return
		}
		write(200, f.autoban)
	case r.Method == http.MethodPut && path == "/api/settings/autoban":
		if !requireBearer() {
			return
		}
		var in map[string]any
		if !decode(&in) {
			return
		}
		for k, v := range in {
			f.autoban[k] = v
		}
		write(200, f.autoban)
	case r.Method == http.MethodGet && path == "/api/deployments":
		if !requireBearer() {
			return
		}
		write(200, map[string]any{"versions": f.deployments, "dirty": false, "total": len(f.deployments)})
	case r.Method == http.MethodPost && path == "/api/deployments":
		if !requireBearer() {
			return
		}
		if f.failDeploy {
			fail(422, "config_rejected", "generated configuration rejected")
			return
		}
		dep := map[string]any{"id": float64(f.id()), "status": "active", "message": "minicloud-edge-sync"}
		f.deployments = append([]map[string]any{dep}, f.deployments...)
		write(201, dep)
	case strings.HasPrefix(path, "/api/deployments/") && strings.HasSuffix(path, "/rollback"):
		if !requireBearer() {
			return
		}
		parts := strings.Split(strings.TrimPrefix(path, "/api/deployments/"), "/")
		var id int64
		_, _ = fmt.Sscanf(parts[0], "%d", &id)
		f.rollbackTarget = id
		f.rollbackCalls = append(f.rollbackCalls, id)
		status := "active"
		if f.rollbackStatus != "" {
			status = f.rollbackStatus
		}
		dep := map[string]any{"id": float64(f.id()), "status": status, "rollback_of": float64(id)}
		f.deployments = append([]map[string]any{dep}, f.deployments...)
		write(201, dep)
	case r.Method == http.MethodGet && path == "/api/bans":
		if !requireBearer() {
			return
		}
		write(200, []map[string]any{{"id": 1, "ip": "203.0.113.9"}})
	case r.Method == http.MethodGet && path == "/api/upstream-errors":
		if !requireBearer() {
			return
		}
		write(200, []map[string]any{})
	case r.Method == http.MethodGet && path == "/api/certificates":
		if !requireBearer() {
			return
		}
		certs := f.certificates
		if certs == nil {
			certs = []map[string]any{{"id": 1, "status": "valid"}, {"id": 2, "status": "error"}}
		}
		write(200, certs)
	case r.Method == http.MethodGet && path == "/api/streams":
		if !requireBearer() {
			return
		}
		write(200, f.streams)
	case r.Method == http.MethodPost && path == "/api/streams":
		if !requireBearer() {
			return
		}
		var in map[string]any
		if !decode(&in) {
			return
		}
		in["id"] = float64(f.id())
		f.streams = append(f.streams, in)
		write(201, map[string]any{"stream": in, "version": 1})
	case strings.HasPrefix(path, "/api/streams/"):
		if !requireBearer() {
			return
		}
		id := strings.TrimPrefix(path, "/api/streams/")
		switch r.Method {
		case http.MethodPut:
			var in map[string]any
			if !decode(&in) {
				return
			}
			for i, stream := range f.streams {
				if fmt.Sprint(int64(stream["id"].(float64))) == id {
					in["id"] = stream["id"]
					f.streams[i] = in
					write(200, map[string]any{"stream": in, "version": 2})
					return
				}
			}
			fail(404, "not_found", "stream not found")
		case http.MethodDelete:
			f.deleted = append(f.deleted, path)
			for i, stream := range f.streams {
				if fmt.Sprint(int64(stream["id"].(float64))) == id {
					f.streams = append(f.streams[:i], f.streams[i+1:]...)
					write(200, map[string]any{"status": "ok"})
					return
				}
			}
			fail(404, "not_found", "stream not found")
		}
	case r.Method == http.MethodGet && path == "/metrics":
		if !requireBearer() {
			return
		}
		write(200, "# TYPE corvus_gateway_up gauge\ncorvus_gateway_up 1\ncorvus_config_version 4\n")
	case r.Method == http.MethodGet && path == "/api/overview":
		if !requireBearer() {
			return
		}
		write(200, map[string]any{"redis": true})
	default:
		fail(404, "not_found", "unknown endpoint "+r.Method+" "+path)
	}
}

func newTestSecretService(t *testing.T) *secrets.Service {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open("file:" + filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	sec, err := secrets.NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	return sec
}

func TestCorvusAdapterBootstrapStoresSecretsAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	fake, ts := newFakeCorvus(t)
	fake.setupToken = "__accept_posted__"
	sec := newTestSecretService(t)
	adapter, err := NewCorvusAdapter(CorvusConfig{BaseURL: ts.URL, AdminEmail: "edge@example.test", SecretStore: sec})
	if err != nil {
		t.Fatal(err)
	}
	res, err := adapter.Bootstrap(ctx)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if !res.Created || !res.APITokenStored {
		t.Fatalf("bootstrap result=%+v", res)
	}
	apiToken, err := sec.Reveal(ctx, "", SecretRefCorvusAPIToken)
	if err != nil || string(apiToken) != fake.apiToken {
		t.Fatalf("api token stored=%q err=%v", apiToken, err)
	}
	setupToken, err := sec.Reveal(ctx, "", SecretRefCorvusSetupToken)
	if err != nil || len(setupToken) < 12 || string(setupToken) != fake.setupToken {
		t.Fatalf("setup token stored len=%d err=%v", len(setupToken), err)
	}
	adminPassword, err := sec.Reveal(ctx, "", SecretRefCorvusAdminPassword)
	if err != nil || len(adminPassword) < 10 || len(adminPassword) > 72 {
		t.Fatalf("admin password stored len=%d err=%v", len(adminPassword), err)
	}
	if strings.Contains(res.Provider, string(adminPassword)) || strings.Contains(fmt.Sprintf("%+v", res), string(apiToken)) {
		t.Fatalf("bootstrap result leaked a secret: %+v", res)
	}

	// Second bootstrap must verify the stored API token and must not create a new admin/token.
	res2, err := adapter.Bootstrap(ctx)
	if err != nil {
		t.Fatalf("second bootstrap: %v", err)
	}
	if res2.Created || res2.APITokenStored || !res2.TokenVerified {
		t.Fatalf("second bootstrap result=%+v", res2)
	}

	// If the stored API token is lost, bootstrap logs in with the KeyVault admin
	// password and rotates/recreates the automation token without manual action.
	if err := sec.Delete(ctx, "", SecretRefCorvusAPIToken); err != nil {
		t.Fatal(err)
	}
	res3, err := adapter.Bootstrap(ctx)
	if err != nil {
		t.Fatalf("recover bootstrap: %v", err)
	}
	if res3.Created || !res3.APITokenStored {
		t.Fatalf("recover bootstrap result=%+v", res3)
	}
	apiToken, err = sec.Reveal(ctx, "", SecretRefCorvusAPIToken)
	if err != nil || string(apiToken) != fake.apiToken {
		t.Fatalf("recovered api token=%q err=%v", apiToken, err)
	}
	if len(fake.unauthorized) != 0 {
		t.Fatalf("unexpected unauthorized API calls: %v", fake.unauthorized)
	}
}

func TestCorvusAdapterRejectsNonLoopbackAdminBaseURL(t *testing.T) {
	sec := newTestSecretService(t)
	if _, err := NewCorvusAdapter(CorvusConfig{BaseURL: "https://203.0.113.10:9443", SecretStore: sec}); err == nil {
		t.Fatal("public admin URL accepted")
	}
	if _, err := NewCorvusAdapter(CorvusConfig{BaseURL: "http://example.com:9443", SecretStore: sec}); err == nil {
		t.Fatal("non-loopback admin URL accepted")
	}
}

func TestCorvusAdapterSyncAppliesPoliciesExceptionsAndRollsBack(t *testing.T) {
	ctx := context.Background()
	fake, ts := newFakeCorvus(t)
	fake.setupToken = "__accept_posted__"
	fake.nextID = 10
	fake.omitRateLimitID = true
	fake.deployments = []map[string]any{{"id": float64(1), "status": "active"}}
	sec := newTestSecretService(t)
	adapter, err := NewCorvusAdapter(CorvusConfig{BaseURL: ts.URL, AdminEmail: "edge@example.test", SecretStore: sec})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	desired := EdgeDesired{
		Revision: "rev-test-1", RealIPHeader: "X-Forwarded-For",
		TrustedProxies: []string{"10.0.0.0/8"}, AutobanExempt: []string{"127.0.0.1/32", "::1/128"},
		InternalUpstream: EdgeUpstream{Scheme: "http", Host: "127.0.0.1", Port: 18080},
		Routes: []EdgeRoute{
			{
				Host: "minicloud.example.test", Kind: "platform", Platform: true, Profile: "browser",
				Policy: EdgePolicy{Profile: "browser", TLSForced: true, WAFEnabled: true, RequestsPerMinute: 600, Burst: 120,
					MaxConnections: 100, MaxUploadMB: 64, BodyInspection: "block", UnderAttack: "auto", SecurityHeaders: "basic",
					UpstreamTimeoutSeconds: 60, WebSocket: true, BypassPaths: []string{"/api", "/identity"}},
				RateLimit:      EdgeRateLimit{Name: "mc-platform", RequestsPerMinute: 600, Burst: 120, MaxConnections: 100, Host: "minicloud.example.test"},
				UpstreamScheme: "http", UpstreamHost: "127.0.0.1", UpstreamPort: 18080, ACMEEmail: "admin@example.test",
			},
			{
				Host: "app.acme.example", TenantUID: "t-acme", ResourceUID: "r-acme", Kind: "tenant-resource", Profile: "browser",
				Policy: EdgePolicy{Profile: "browser", TLSForced: true, WAFEnabled: true, RequestsPerMinute: 600, Burst: 120,
					MaxConnections: 100, MaxUploadMB: 64, BodyInspection: "block", UnderAttack: "auto", SecurityHeaders: "basic",
					UpstreamTimeoutSeconds: 60, WebSocket: true, BypassPaths: []string{"/api"},
					ExploitExempt: []EdgeExploitExemption{{Category: "sqli", Path: "/search"}}},
				RateLimit:      EdgeRateLimit{Name: "mc-app", RequestsPerMinute: 600, Burst: 120, MaxConnections: 100, Host: "app.acme.example", TenantUID: "t-acme"},
				UpstreamScheme: "http", UpstreamHost: "127.0.0.1", UpstreamPort: 18080, ACMEEmail: "admin@example.test",
			},
		},
		Exceptions: []EdgeException{
			{Name: "mc-bypass-api", Reason: "API bypass", Host: "minicloud.example.test", Path: "/api", Skips: []string{"under_attack", "challenge", "body"}},
			{Name: "mc-bypass-api", Reason: "API bypass", Host: "app.acme.example", TenantUID: "t-acme", Path: "/api", Skips: []string{"under_attack", "challenge", "body"}},
		},
	}
	res, err := adapter.Sync(ctx, desired)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if res.Routes != 2 || res.RateLimits != 2 || res.Exceptions != 2 || res.DeploymentID == 0 || res.RollbackUsed {
		t.Fatalf("sync result=%+v", res)
	}
	if len(fake.rateLimits) != 2 || len(fake.proxyHosts) != 2 || len(fake.exceptions) != 2 {
		t.Fatalf("corvus state rates=%d hosts=%d exceptions=%d", len(fake.rateLimits), len(fake.proxyHosts), len(fake.exceptions))
	}
	hostsByDomain := map[string]map[string]any{}
	for _, h := range fake.proxyHosts {
		domains, _ := h["domains"].([]any)
		if len(domains) != 1 {
			t.Fatalf("host domains=%v", h["domains"])
		}
		hostsByDomain[domains[0].(string)] = h
	}
	for host, h := range hostsByDomain {
		if h["forward_scheme"] != "http" || h["forward_host"] != "127.0.0.1" || h["forward_port"] != float64(18080) {
			t.Fatalf("host %s upstream=%v://%v:%v", host, h["forward_scheme"], h["forward_host"], h["forward_port"])
		}
		if h["ssl_forced"] != true || h["block_exploits"] != true || h["body_inspection"] != "block" || h["under_attack"] != "auto" {
			t.Fatalf("host %s security fields=%v", host, h)
		}
		if ac, _ := h["advanced_config"].(string); !strings.Contains(ac, `more_set_input_headers "X-Request-ID: $request_id";`) {
			t.Fatalf("host %s missing Corvus X-Request-ID propagation advanced_config: %q", host, ac)
		}
		if _, ok := h["body_oversize_pass"].([]any); !ok {
			t.Fatalf("host %s body_oversize_pass must be an empty JSON array, got %#v", host, h["body_oversize_pass"])
		}
		if h["rate_limit_id"] == nil || h["websocket"] != true || h["security_headers"] != "basic" || h["body_max_kb"] == nil {
			t.Fatalf("host %s policy fields missing=%v", host, h)
		}
		notes, _ := h["notes"].(string)
		if !strings.Contains(notes, "managed-by:minicloud") {
			t.Fatalf("host %s not marked as managed: %q", host, notes)
		}
	}
	app := hostsByDomain["app.acme.example"]
	if cr, _ := app["certificate_request"].(map[string]any); cr["email"] != "admin@example.test" {
		t.Fatalf("certificate_request missing/wrong: %v", app["certificate_request"])
	}
	exempt, _ := app["exploit_exempt"].([]any)
	if len(exempt) != 1 {
		t.Fatalf("app exploit_exempt=%v", app["exploit_exempt"])
	}
	if ex, _ := exempt[0].(map[string]any); ex["category"] != "sqli" || ex["path"] != "/search" {
		t.Fatalf("exploit exemption=%v", exempt[0])
	}
	appID := fmt.Sprint(int64(app["id"].(float64)))
	foundAppException := false
	for _, ex := range fake.exceptions {
		hostIDs, _ := ex["host_ids"].([]any)
		if len(hostIDs) != 1 {
			t.Fatalf("exception host_ids=%v", ex["host_ids"])
		}
		if ex["scope"] != "hosts" || ex["path"] == "/__corvus" {
			t.Fatalf("exception scope=%v", ex)
		}
		match, _ := ex["match"].(map[string]any)
		groups, _ := match["groups"].([]any)
		group := groups[0].([]any)
		cond := group[0].(map[string]any)
		if cond["field"] != "http.path_normalized" || cond["operator"] != "under" {
			t.Fatalf("exception condition=%v", cond)
		}
		values, _ := cond["value"].([]any)
		if len(values) != 1 || values[0] != "/api" {
			t.Fatalf("exception values=%v", cond["value"])
		}
		skips, _ := ex["skips"].([]any)
		if len(skips) != 3 {
			t.Fatalf("exception skips=%v", ex["skips"])
		}
		if fmt.Sprint(int64(hostIDs[0].(float64))) == appID {
			foundAppException = true
		}
	}
	if !foundAppException {
		t.Fatal("tenant exception not scoped to tenant host id")
	}
	if len(fake.exceptionInputs) != 2 {
		t.Fatalf("exception inputs=%d", len(fake.exceptionInputs))
	}
	for _, input := range fake.exceptionInputs {
		confirm, _ := input["confirm"].([]any)
		if len(confirm) < 2 {
			t.Fatalf("exception must confirm capacity/body warning classes: %v", input["confirm"])
		}
	}
	proxies, _ := fake.network["trusted_proxies"].([]any)
	if len(proxies) != 1 || proxies[0] != "10.0.0.0/8" || fake.network["real_ip_header"] != "X-Forwarded-For" {
		t.Fatalf("network settings=%v", fake.network)
	}
	exemptIPs, _ := fake.autoban["exempt"].([]any)
	if len(exemptIPs) < 2 || exemptIPs[0] != "127.0.0.1/32" {
		t.Fatalf("autoban settings=%v", fake.autoban)
	}

	// Drift reconciliation is idempotent: a second sync does not duplicate resources
	// and does not create a new deployment when nothing changed.
	deploymentsBefore := len(fake.deployments)
	res2, err := adapter.Sync(ctx, desired)
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if res2.DeploymentID == 0 || len(fake.proxyHosts) != 2 || len(fake.rateLimits) != 2 || len(fake.exceptions) != 2 {
		t.Fatalf("second sync duplicated state: result=%+v hosts=%d rates=%d exceptions=%d", res2, len(fake.proxyHosts), len(fake.rateLimits), len(fake.exceptions))
	}
	if len(fake.deployments) != deploymentsBefore {
		t.Fatalf("idempotent sync created a deployment: before=%d after=%d", deploymentsBefore, len(fake.deployments))
	}

	// An invalid deployment must roll back to the previously active deployment.
	fake.failDeploy = true
	desired.Revision = "rev-test-invalid"
	_, err = adapter.Sync(ctx, desired)
	if err == nil || !strings.Contains(err.Error(), "config_rejected") {
		t.Fatalf("invalid deployment err=%v", err)
	}
	if fake.rollbackTarget == 0 || len(fake.rollbackCalls) == 0 {
		t.Fatalf("automatic rollback not called: target=%d calls=%v", fake.rollbackTarget, fake.rollbackCalls)
	}
	if fake.rollbackTarget != res2.DeploymentID {
		t.Fatalf("rollback target=%d want previous deployment %d", fake.rollbackTarget, res2.DeploymentID)
	}
}

func TestCorvusAdapterSyncReconcilesMQTTTLSStreamWithCertificate(t *testing.T) {
	ctx := context.Background()
	fake, ts := newFakeCorvus(t)
	fake.setupToken = "__accept_posted__"
	fake.nextID = 100
	fake.deployments = []map[string]any{{"id": float64(1), "status": "active"}}
	fake.certificates = []map[string]any{
		{"id": float64(7), "status": "valid", "domains": []any{"mqtt.acme.example"}},
	}
	fake.streams = []map[string]any{
		{"id": float64(50), "incoming_port": float64(2222), "notes": "managed-by:minicloud tenant=old", "forward_host": "127.0.0.1", "forward_port": float64(9999)},
		{"id": float64(51), "incoming_port": float64(2223), "notes": "manual stream", "forward_host": "127.0.0.1", "forward_port": float64(9998)},
	}
	sec := newTestSecretService(t)
	adapter, err := NewCorvusAdapter(CorvusConfig{BaseURL: ts.URL, AdminEmail: "edge@example.test", SecretStore: sec})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	desired := EdgeDesired{
		Revision: "rev-mqtt-1", RealIPHeader: "X-Forwarded-For",
		InternalUpstream: EdgeUpstream{Scheme: "http", Host: "169.254.1.2", Port: 18080},
		Routes: []EdgeRoute{{
			Host: "mqtt.acme.example", TenantUID: "t-acme", ResourceUID: "r-broker", Kind: "tenant-resource", Profile: "streaming",
			Policy: EdgePolicy{Profile: "streaming", TLSForced: true, WAFEnabled: true, RequestsPerMinute: 600, Burst: 120,
				MaxConnections: 100, MaxUploadMB: 64, BodyInspection: "off", UnderAttack: "off", SecurityHeaders: "", UpstreamTimeoutSeconds: 3600, WebSocket: true},
			RateLimit:      EdgeRateLimit{Name: "mc-mqtt", RequestsPerMinute: 600, Burst: 120, MaxConnections: 100, Host: "mqtt.acme.example", TenantUID: "t-acme"},
			UpstreamScheme: "http", UpstreamHost: "169.254.1.2", UpstreamPort: 18080, ACMEEmail: "admin@example.test",
		}},
		Streams: []EdgeStream{{
			Host: "mqtt.acme.example", TenantUID: "t-acme", ResourceUID: "r-broker",
			IncomingPort: DefaultCorvusMQTTTLSContainerPort,
			ForwardHost:  "169.254.1.2", ForwardPort: 20011, TLS: true,
		}},
	}
	if _, err := adapter.Sync(ctx, desired); err != nil {
		t.Fatalf("sync stream: %v", err)
	}
	if len(fake.streams) != 2 {
		t.Fatalf("streams after sync=%+v", fake.streams)
	}
	var managed, manual map[string]any
	for _, stream := range fake.streams {
		notes, _ := stream["notes"].(string)
		if strings.Contains(notes, "managed-by:minicloud") {
			managed = stream
		} else if notes == "manual stream" {
			manual = stream
		}
	}
	if managed == nil || manual == nil {
		t.Fatalf("managed stream missing or manual stream deleted: %+v", fake.streams)
	}
	if managed["incoming_port"] != float64(DefaultCorvusMQTTTLSContainerPort) ||
		managed["forward_host"] != "169.254.1.2" || managed["forward_port"] != float64(20011) ||
		managed["certificate_id"] != float64(7) || managed["tcp_forwarding"] != true ||
		managed["udp_forwarding"] != false || managed["enabled"] != true {
		t.Fatalf("managed stream payload=%+v", managed)
	}
	if _, stale := fake.streams[0]["notes"].(string); stale && strings.Contains(fake.streams[0]["notes"].(string), "tenant=old") {
		t.Fatalf("stale managed stream not deleted: %+v", fake.streams)
	}

	deploymentsBefore := len(fake.deployments)
	if _, err := adapter.Sync(ctx, desired); err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if len(fake.streams) != 2 || len(fake.deployments) != deploymentsBefore {
		t.Fatalf("idempotent sync changed streams=%d deployments=%d->%d", len(fake.streams), deploymentsBefore, len(fake.deployments))
	}

	desired.Revision = "rev-mqtt-2"
	desired.Streams = nil
	if _, err := adapter.Sync(ctx, desired); err != nil {
		t.Fatalf("removal sync: %v", err)
	}
	if len(fake.streams) != 1 || fake.streams[0]["notes"] != "manual stream" {
		t.Fatalf("managed stream not removed cleanly: %+v", fake.streams)
	}
}

func TestCorvusAdapterSyncReconcilesChatDirectTLSStreamOn5223WithChatCertificate(t *testing.T) {
	ctx := context.Background()
	fake, ts := newFakeCorvus(t)
	fake.setupToken = "__accept_posted__"
	fake.nextID = 200
	fake.deployments = []map[string]any{{"id": float64(1), "status": "active"}}
	fake.certificates = []map[string]any{
		{"id": float64(9), "status": "valid", "domains": []any{"chat.minicloud.example.test"}},
	}
	sec := newTestSecretService(t)
	adapter, err := NewCorvusAdapter(CorvusConfig{BaseURL: ts.URL, AdminEmail: "edge@example.test", SecretStore: sec})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	desired := EdgeDesired{
		Revision: "rev-chat-1", RealIPHeader: "X-Forwarded-For",
		InternalUpstream: EdgeUpstream{Scheme: "http", Host: "169.254.1.2", Port: 18080},
		Routes: []EdgeRoute{{
			Host: "chat.minicloud.example.test", Kind: "platform-shared", Platform: true, Profile: "streaming",
			Policy: EdgePolicy{Profile: "streaming", TLSForced: true, WAFEnabled: true, RequestsPerMinute: 600, Burst: 120,
				MaxConnections: 100, MaxUploadMB: 64, BodyInspection: "off", UnderAttack: "off", SecurityHeaders: "", UpstreamTimeoutSeconds: 3600, WebSocket: true},
			RateLimit:      EdgeRateLimit{Name: "mc-chat", RequestsPerMinute: 600, Burst: 120, MaxConnections: 100, Host: "chat.minicloud.example.test"},
			UpstreamScheme: "http", UpstreamHost: "169.254.1.2", UpstreamPort: 18080, ACMEEmail: "admin@example.test",
		}},
		Streams: []EdgeStream{{
			Host: "chat.minicloud.example.test", IncomingPort: DefaultCorvusXMPPTLSContainerPort,
			ForwardHost: "minicloud-platform-edge-corvus-pod", ForwardPort: DefaultCorvusXMPPBridgePort,
			TLS: true, BackendHost: "169.254.1.2", BackendPort: 18093, BackendServerName: "chat.minicloud.example.test",
		}},
	}
	if _, err := adapter.Sync(ctx, desired); err != nil {
		t.Fatalf("sync chat stream: %v", err)
	}
	if len(fake.streams) != 1 {
		t.Fatalf("streams=%+v", fake.streams)
	}
	stream := fake.streams[0]
	if stream["incoming_port"] != float64(DefaultCorvusXMPPTLSContainerPort) ||
		stream["forward_host"] != "minicloud-platform-edge-corvus-pod" || stream["forward_port"] != float64(DefaultCorvusXMPPBridgePort) ||
		stream["certificate_id"] != float64(9) || stream["tcp_forwarding"] != true ||
		stream["udp_forwarding"] != false || stream["enabled"] != true {
		t.Fatalf("chat stream payload=%+v", stream)
	}
	if !strings.Contains(fmt.Sprint(stream["notes"]), "host=chat.minicloud.example.test") {
		t.Fatalf("chat stream notes=%v", stream["notes"])
	}
	// Idempotent second sync does not recreate/deploy.
	deploymentsBefore := len(fake.deployments)
	if _, err := adapter.Sync(ctx, desired); err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if len(fake.streams) != 1 || len(fake.deployments) != deploymentsBefore {
		t.Fatalf("idempotent chat sync changed state: streams=%d deployments=%d->%d", len(fake.streams), deploymentsBefore, len(fake.deployments))
	}
	// Without a valid certificate the stream is deferred, never created with a
	// zero/invalid certificate_id.
	fake.certificates = nil
	desired.Revision = "rev-chat-2"
	fake.streams = nil
	if _, err := adapter.Sync(ctx, desired); err != nil {
		t.Fatalf("sync without cert: %v", err)
	}
	if len(fake.streams) != 0 {
		t.Fatalf("stream created without certificate: %+v", fake.streams)
	}
}

func TestCorvusAdapterSyncUsesVerifiedInternalHTTPSBackend(t *testing.T) {
	ctx := context.Background()
	fake, ts := newFakeCorvus(t)
	fake.setupToken = "__accept_posted__"
	fake.nextID = 300
	fake.deployments = []map[string]any{{"id": float64(1), "status": "active"}}
	sec := newTestSecretService(t)
	adapter, err := NewCorvusAdapter(CorvusConfig{BaseURL: ts.URL, AdminEmail: "edge@example.test", SecretStore: sec})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	caPEM := "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n"
	desired := EdgeDesired{
		Revision: "rev-https-1", RealIPHeader: "X-Forwarded-For",
		TLSProvider: TLSTerminationCorvus, InternalCAPEM: caPEM, InternalIngressHost: "ingress.home.lab",
		InternalUpstream: EdgeUpstream{Scheme: "https", Host: "169.254.1.2", Port: 18081},
		Routes: []EdgeRoute{{
			Host: "app.acme.example", TenantUID: "t-acme", ResourceUID: "r-app", Kind: "tenant-resource", Profile: "browser",
			Policy: EdgePolicy{Profile: "browser", TLSForced: true, WAFEnabled: true, RequestsPerMinute: 600, Burst: 120,
				MaxConnections: 100, MaxUploadMB: 64, BodyInspection: "block", UnderAttack: "auto", SecurityHeaders: "basic", UpstreamTimeoutSeconds: 60, WebSocket: true},
			RateLimit:      EdgeRateLimit{Name: "mc-app", RequestsPerMinute: 600, Burst: 120, Host: "app.acme.example"},
			UpstreamScheme: "https", UpstreamHost: "169.254.1.2", UpstreamPort: 18081, ACMEEmail: "admin@example.test",
		}},
	}
	if _, err := adapter.Sync(ctx, desired); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(fake.proxyHosts) != 1 {
		t.Fatalf("hosts=%+v", fake.proxyHosts)
	}
	host := fake.proxyHosts[0]
	if host["forward_scheme"] != "https" || host["forward_host"] != "169.254.1.2" || host["forward_port"] != float64(18081) {
		t.Fatalf("host upstream=%+v", host)
	}
	bt, _ := host["backend_tls"].(map[string]any)
	if bt["verify"] != true || bt["name"] != "ingress.home.lab" || bt["ca"] != strings.TrimSpace(caPEM) {
		t.Fatalf("backend_tls=%+v", host["backend_tls"])
	}
	// Second sync must stay idempotent with the stored backend_tls response.
	deployments := len(fake.deployments)
	if _, err := adapter.Sync(ctx, desired); err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if len(fake.deployments) != deployments {
		t.Fatalf("idempotent https sync deployed again: %d -> %d", deployments, len(fake.deployments))
	}
}

func TestCorvusAdapterMinicloudModeUsesRawPassthroughStreamsOnly(t *testing.T) {
	ctx := context.Background()
	fake, ts := newFakeCorvus(t)
	fake.setupToken = "__accept_posted__"
	fake.nextID = 400
	fake.deployments = []map[string]any{{"id": float64(1), "status": "active"}}
	fake.proxyHosts = []map[string]any{{
		"id": float64(9), "domains": []any{"old.acme.example"}, "forward_scheme": "http",
		"notes": "managed-by:minicloud tenant=old resource=old profile=browser revision=old",
	}}
	sec := newTestSecretService(t)
	adapter, err := NewCorvusAdapter(CorvusConfig{BaseURL: ts.URL, AdminEmail: "edge@example.test", SecretStore: sec})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	desired := EdgeDesired{
		Revision: "rev-minicloud-1", RealIPHeader: "X-Forwarded-For", TLSProvider: TLSTerminationMinicloud,
		InternalUpstream: EdgeUpstream{Scheme: "https", Host: "169.254.1.2", Port: 18081},
		Routes: []EdgeRoute{{
			Host: "old.acme.example", TenantUID: "t-acme", ResourceUID: "r-old", Kind: "tenant-resource", Profile: "browser",
			Policy: EdgePolicy{Profile: "browser", TLSForced: true, WAFEnabled: true, RequestsPerMinute: 600, Burst: 120},
		}},
		Streams: []EdgeStream{
			{Host: "public-http", IncomingPort: DefaultCorvusPassthroughHTTPPort, ForwardHost: "169.254.1.2", ForwardPort: 18080},
			{Host: "public-https", IncomingPort: DefaultCorvusPassthroughHTTPSPort, ForwardHost: "169.254.1.2", ForwardPort: 18081},
			{Host: "public-mqtt-tls", IncomingPort: DefaultCorvusMQTTTLSContainerPort, ForwardHost: "169.254.1.2", ForwardPort: 18082},
		},
	}
	res, err := adapter.Sync(ctx, desired)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if res.Routes != 0 || len(fake.proxyHosts) != 0 {
		t.Fatalf("minicloud mode must not manage Corvus proxy hosts: res=%+v hosts=%+v", res, fake.proxyHosts)
	}
	if len(fake.streams) != 3 {
		t.Fatalf("streams=%+v", fake.streams)
	}
	for _, stream := range fake.streams {
		if stream["certificate_id"] != nil {
			t.Fatalf("passthrough stream must not terminate TLS with a Corvus certificate: %+v", stream)
		}
		if stream["forward_host"] != "169.254.1.2" || stream["tcp_forwarding"] != true {
			t.Fatalf("passthrough stream payload=%+v", stream)
		}
	}
}

func TestCorvusAdapterSyncSkipsMQTTTLSStreamUntilCertificateIsValid(t *testing.T) {
	ctx := context.Background()
	fake, ts := newFakeCorvus(t)
	fake.setupToken = "__accept_posted__"
	fake.nextID = 200
	fake.deployments = []map[string]any{{"id": float64(1), "status": "active"}}
	fake.certificates = []map[string]any{
		{"id": float64(8), "status": "pending", "domains": []any{"mqtt.acme.example"}},
	}
	sec := newTestSecretService(t)
	adapter, err := NewCorvusAdapter(CorvusConfig{BaseURL: ts.URL, AdminEmail: "edge@example.test", SecretStore: sec})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	desired := EdgeDesired{
		Revision: "rev-mqtt-pending", RealIPHeader: "X-Forwarded-For",
		InternalUpstream: EdgeUpstream{Scheme: "http", Host: "127.0.0.1", Port: 18080},
		Routes: []EdgeRoute{{
			Host: "mqtt.acme.example", Kind: "tenant-resource", Profile: "streaming",
			Policy:         EdgePolicy{Profile: "streaming", TLSForced: true, WAFEnabled: true, RequestsPerMinute: 600, Burst: 120, WebSocket: true},
			RateLimit:      EdgeRateLimit{Name: "mc-mqtt", RequestsPerMinute: 600, Burst: 120, Host: "mqtt.acme.example"},
			UpstreamScheme: "http", UpstreamHost: "127.0.0.1", UpstreamPort: 18080, ACMEEmail: "admin@example.test",
		}},
		Streams: []EdgeStream{{
			Host: "mqtt.acme.example", IncomingPort: DefaultCorvusMQTTTLSContainerPort,
			ForwardHost: "127.0.0.1", ForwardPort: 20011, TLS: true,
		}},
	}
	if _, err := adapter.Sync(ctx, desired); err != nil {
		t.Fatalf("sync with pending cert must not fail: %v", err)
	}
	if len(fake.streams) != 0 {
		t.Fatalf("stream published before valid cert: %+v", fake.streams)
	}
	if len(fake.proxyHosts) != 1 {
		t.Fatalf("proxy host should still be provisioned: %+v", fake.proxyHosts)
	}
}

func TestCorvusAdapterRollbackSelectsActiveBaselineNotFailedLatest(t *testing.T) {
	ctx := context.Background()
	fake, ts := newFakeCorvus(t)
	fake.setupToken = "__accept_posted__"
	fake.nextID = 40
	fake.failDeploy = true
	fake.deployments = []map[string]any{
		{"id": float64(30), "status": "failed"},
		{"id": float64(29), "status": "superseded"},
		{"id": float64(28), "status": "active"},
	}
	sec := newTestSecretService(t)
	adapter, err := NewCorvusAdapter(CorvusConfig{BaseURL: ts.URL, AdminEmail: "edge@example.test", SecretStore: sec})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	desired := EdgeDesired{
		Revision: "rev-baseline", RealIPHeader: "X-Forwarded-For",
		InternalUpstream: EdgeUpstream{Scheme: "http", Host: "127.0.0.1", Port: 18080},
		Routes: []EdgeRoute{{Host: "app.acme.example", Kind: "tenant-resource", Profile: "api",
			Policy:         EdgePolicy{Profile: "api", TLSForced: true, WAFEnabled: true, RequestsPerMinute: 600, Burst: 60, BodyInspection: "log", UnderAttack: "off", SecurityHeaders: "off"},
			RateLimit:      EdgeRateLimit{Name: "mc-edge-baseline", RequestsPerMinute: 600, Burst: 60, Host: "app.acme.example"},
			UpstreamScheme: "http", UpstreamHost: "127.0.0.1", UpstreamPort: 18080}},
	}
	if _, err := adapter.Sync(ctx, desired); err == nil {
		t.Fatal("expected failed deployment")
	}
	if fake.rollbackTarget != 28 {
		t.Fatalf("rollback target=%d want active baseline 28", fake.rollbackTarget)
	}
}

func TestCorvusAdapterRollbackRejectsNonActiveResponse(t *testing.T) {
	ctx := context.Background()
	fake, ts := newFakeCorvus(t)
	fake.setupToken = "__accept_posted__"
	fake.rollbackStatus = "failed"
	sec := newTestSecretService(t)
	adapter, err := NewCorvusAdapter(CorvusConfig{BaseURL: ts.URL, AdminEmail: "edge@example.test", SecretStore: sec})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	if err := adapter.Rollback(ctx, 1); err == nil || !strings.Contains(err.Error(), "rollback") {
		t.Fatalf("non-active rollback response accepted: %v", err)
	}
}

func TestCorvusAdapterBootstrapDoesNotRotateTokenOnTransientVerifyError(t *testing.T) {
	ctx := context.Background()
	fake, ts := newFakeCorvus(t)
	fake.setupToken = "__accept_posted__"
	sec := newTestSecretService(t)
	adapter, err := NewCorvusAdapter(CorvusConfig{BaseURL: ts.URL, AdminEmail: "edge@example.test", SecretStore: sec})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	if fake.tokenCreates != 1 {
		t.Fatalf("initial token creates=%d want 1", fake.tokenCreates)
	}
	fake.meFail = true
	if _, err := adapter.Bootstrap(ctx); err == nil {
		t.Fatal("transient verify failure should be returned")
	}
	if fake.tokenCreates != 1 {
		t.Fatalf("transient verify failure rotated token: creates=%d", fake.tokenCreates)
	}
}

func TestCorvusAdapterBackupRestoreAndTruncationGuard(t *testing.T) {
	ctx := context.Background()
	fake, ts := newFakeCorvus(t)
	fake.setupToken = "__accept_posted__"
	sec := newTestSecretService(t)
	adapter, err := NewCorvusAdapter(CorvusConfig{BaseURL: ts.URL, AdminEmail: "edge@example.test", SecretStore: sec})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	archive, err := adapter.Backup(ctx)
	if err != nil || string(archive) != "fake-corvus-archive" {
		t.Fatalf("backup=%q err=%v", archive, err)
	}
	if err := adapter.Restore(ctx, archive); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if string(fake.restoreUploaded) != string(archive) || !fake.restoreConfirmed {
		t.Fatalf("restore upload=%q confirmed=%v", fake.restoreUploaded, fake.restoreConfirmed)
	}
	// A response above the read cap must fail instead of silently truncating.
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", 64)))
	}))
	defer big.Close()
	truncAdapter, err := NewCorvusAdapter(CorvusConfig{BaseURL: big.URL, AdminEmail: "edge@example.test", SecretStore: sec})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := truncAdapter.doRawLimit(ctx, http.MethodGet, "/", nil, corvusAuth{}, 16); err == nil || !strings.Contains(err.Error(), "volumineuse") {
		t.Fatalf("truncated response accepted: %v", err)
	}
}

func TestCorvusAdapterSyncDeletesManagedExceptionBeforeHost(t *testing.T) {
	ctx := context.Background()
	fake, ts := newFakeCorvus(t)
	fake.setupToken = "__accept_posted__"
	fake.nextID = 60
	fake.deployments = []map[string]any{{"id": float64(1), "status": "active"}}
	fake.proxyHosts = []map[string]any{{
		"id": float64(500), "domains": []any{"stale.acme.example"},
		"notes": "managed-by:minicloud tenant=t-old resource=r-old profile=api revision=old",
	}}
	fake.exceptions = []map[string]any{{
		"id": float64(501), "name": "mc-edge-bypass-old", "reason": "old", "enabled": true, "scope": "hosts",
		"host_ids": []any{float64(500)}, "origin": map[string]any{"kind": "minicloud"},
		"match": map[string]any{"groups": []any{[]any{map[string]any{"field": "http.path_normalized", "operator": "under", "value": []any{"/old"}}}}},
		"skips": []any{"challenge"},
	}}
	sec := newTestSecretService(t)
	adapter, err := NewCorvusAdapter(CorvusConfig{BaseURL: ts.URL, AdminEmail: "edge@example.test", SecretStore: sec})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	desired := EdgeDesired{
		Revision: "rev-cleanup", RealIPHeader: "X-Forwarded-For",
		InternalUpstream: EdgeUpstream{Scheme: "http", Host: "127.0.0.1", Port: 18080},
	}
	if _, err := adapter.Sync(ctx, desired); err != nil {
		t.Fatal(err)
	}
	deleteException := -1
	deleteHost := -1
	for i, path := range fake.deleted {
		if path == "/api/security-exceptions/501" {
			deleteException = i
		}
		if path == "/api/proxy-hosts/500" {
			deleteHost = i
		}
	}
	if deleteException < 0 || deleteHost < 0 || deleteException > deleteHost {
		t.Fatalf("stale deletion order wrong: exception=%d host=%d deleted=%v", deleteException, deleteHost, fake.deleted)
	}
}

func TestCorvusAdapterHealthReportsSetupRequiredAsNotAvailable(t *testing.T) {
	ctx := context.Background()
	_, ts := newFakeCorvus(t)
	sec := newTestSecretService(t)
	adapter, err := NewCorvusAdapter(CorvusConfig{BaseURL: ts.URL, AdminEmail: "edge@example.test", SecretStore: sec})
	if err != nil {
		t.Fatal(err)
	}
	health, err := adapter.Health(ctx)
	if err != nil {
		t.Fatalf("health setup required: %v", err)
	}
	if !health.SetupRequired || health.Available {
		t.Fatalf("setup_required must not report available: %+v", health)
	}
}

func TestCorvusAdapterSyncPreservesUnmanagedManualObjects(t *testing.T) {
	ctx := context.Background()
	fake, ts := newFakeCorvus(t)
	fake.setupToken = "__accept_posted__"
	fake.nextID = 20
	fake.rateLimits = []map[string]any{{"id": float64(99), "name": "mc-manual", "requests_per_minute": float64(10), "burst": float64(1)}}
	fake.exceptions = []map[string]any{{
		"id": float64(98), "name": "mc-manual", "reason": "manual", "enabled": true, "scope": "hosts",
		"host_ids": []any{float64(123)}, "origin": map[string]any{"kind": "manual"},
		"match": map[string]any{"groups": []any{[]any{map[string]any{"field": "http.path_normalized", "operator": "under", "value": []any{"/manual"}}}}},
		"skips": []any{"challenge"},
	}}
	sec := newTestSecretService(t)
	adapter, err := NewCorvusAdapter(CorvusConfig{BaseURL: ts.URL, AdminEmail: "edge@example.test", SecretStore: sec})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	desired := EdgeDesired{
		Revision: "rev-manual", RealIPHeader: "X-Forwarded-For",
		InternalUpstream: EdgeUpstream{Scheme: "http", Host: "127.0.0.1", Port: 18080},
		Routes: []EdgeRoute{{Host: "app.acme.example", TenantUID: "t-acme", Kind: "tenant-resource", Profile: "browser",
			Policy:         EdgePolicy{Profile: "browser", TLSForced: true, WAFEnabled: true, RequestsPerMinute: 600, Burst: 120, MaxConnections: 100, MaxUploadMB: 64, BodyInspection: "block", UnderAttack: "auto", SecurityHeaders: "basic", UpstreamTimeoutSeconds: 60, WebSocket: true},
			RateLimit:      EdgeRateLimit{Name: "mc-edge-managed", RequestsPerMinute: 600, Burst: 120, MaxConnections: 100, Host: "app.acme.example"},
			UpstreamScheme: "http", UpstreamHost: "127.0.0.1", UpstreamPort: 18080, ACMEEmail: "admin@example.test"}},
	}
	if _, err := adapter.Sync(ctx, desired); err != nil {
		t.Fatal(err)
	}
	foundRate := false
	for _, rl := range fake.rateLimits {
		if rl["name"] == "mc-manual" {
			foundRate = true
		}
	}
	if !foundRate {
		t.Fatal("unmanaged mc- rate limit was deleted")
	}
	foundExc := false
	for _, ex := range fake.exceptions {
		if ex["name"] == "mc-manual" {
			foundExc = true
		}
	}
	if !foundExc {
		t.Fatal("unmanaged mc- exception was deleted")
	}
}

func TestCorvusAdapterHealthSummarizesGatewayState(t *testing.T) {
	ctx := context.Background()
	fake, ts := newFakeCorvus(t)
	fake.setupToken = "__accept_posted__"
	sec := newTestSecretService(t)
	adapter, err := NewCorvusAdapter(CorvusConfig{BaseURL: ts.URL, AdminEmail: "edge@example.test", SecretStore: sec})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	health, err := adapter.Health(ctx)
	if err != nil {
		t.Fatalf("health: %v", err)
	}
	if !health.Available || health.SetupRequired || health.Version != "1.12.2" {
		t.Fatalf("health identity=%+v", health)
	}
	if health.GatewayUp == nil || !*health.GatewayUp || health.RedisUp == nil || !*health.RedisUp {
		t.Fatalf("health components=%+v", health)
	}
	if health.Bans != 1 || health.Certificates != 2 || health.CertificateErrors != 1 || health.ConfigVersion != "4" {
		t.Fatalf("health counters=%+v", health)
	}
	if health.Metrics["corvus_config_version"] != "4" {
		t.Fatalf("health metrics=%v", health.Metrics)
	}
}
