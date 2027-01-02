package edge

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

type testStore struct {
	st         *store.Store
	tenantUIDs map[string]string
}

func newEdgeTestStore(t *testing.T) *testStore {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open("file:" + t.TempDir() + "/edge.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return &testStore{st: st, tenantUIDs: map[string]string{}}
}

func (ts *testStore) addTenant(t *testing.T, name string) (tenant, project, group string) {
	t.Helper()
	ctx := context.Background()
	tenant, project, group = "t-"+name, "p-"+name, "g-"+name
	if err := ts.st.CreateTenant(ctx, domain.Tenant{UID: tenant, Name: name}); err != nil {
		t.Fatal(err)
	}
	if err := ts.st.CreateProject(ctx, domain.Project{UID: project, TenantUID: tenant, Name: "prod"}); err != nil {
		t.Fatal(err)
	}
	if err := ts.st.CreateResourceGroup(ctx, domain.ResourceGroup{UID: group, ProjectUID: project, Name: "apps"}); err != nil {
		t.Fatal(err)
	}
	ts.tenantUIDs[name] = tenant
	return tenant, project, group
}

func (ts *testStore) addResource(t *testing.T, tenantName, uid, provider, kind, name, spec string, outputs map[string]any) {
	t.Helper()
	tenant := ts.tenantUIDs[tenantName]
	res := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(tenant, "prod", "apps", provider, kind, name),
		Name: name, Provider: provider, Type: kind, APIVersion: "v1",
		Tenant: tenantName, TenantUID: tenant, Project: "prod", ProjectUID: "p-" + tenantName,
		ResourceGroup: "apps", GroupUID: "g-" + tenantName, Location: "local", Plan: "small",
		Spec: json.RawMessage(spec), Outputs: outputs,
	}
	if err := ts.st.CreateResource(context.Background(), res); err != nil {
		t.Fatal(err)
	}
}

func testDesiredOptions() DesiredOptions {
	return DesiredOptions{
		PublicURL:            "https://minicloud.example.test",
		InternalDomain:       "home.lab",
		InternalUpstreamHost: "127.0.0.1",
		InternalUpstreamPort: 18080,
		ACMEEmail:            "admin@example.test",
		TrustedProxies:       []string{"10.0.0.0/8"},
		PlatformAdminEmail:   "admin@example.test",
	}
}

func TestDesiredFromStoreProtectsAllTenantPublicHostsViaInternalIngress(t *testing.T) {
	ts := newEdgeTestStore(t)
	ts.addTenant(t, "acme")
	ts.addResource(t, "acme", "zone-acme", "network", "dns-zone", "acme-zone", `{"domain":"acme.example"}`, map[string]any{"zone": "acme.example"})
	ts.addResource(t, "acme", "app-acme", "compute", "container-app", "web", `{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","exposure":"public","host":"app.acme.example"}`, map[string]any{"host": "127.0.0.1", "port": float64(20001), "internalHost": "web.acme.home.lab", "internalPort": float64(20001)})
	ts.addResource(t, "acme", "private-acme", "compute", "container-app", "db", `{"image":"docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57","exposure":"private"}`, map[string]any{"host": "127.0.0.1", "port": float64(20002)})
	ts.addResource(t, "acme", "static-acme", "web", "static", "site", `{"storageGb":1,"exposure":"public","host":"www.acme.example"}`, map[string]any{"host": "127.0.0.1", "port": float64(20003)})

	desired, err := DesiredFromStore(context.Background(), ts.st, testDesiredOptions())
	if err != nil {
		t.Fatal(err)
	}
	byHost := map[string]EdgeRoute{}
	for _, r := range desired.Routes {
		byHost[r.Host] = r
	}
	if len(byHost) != 9 {
		t.Fatalf("routes=%+v want platform + shared hosts (incl. registry) + Snikket groups/share + 2 tenants", desired.Routes)
	}
	platform, ok := byHost["minicloud.example.test"]
	if !ok || !platform.Platform || platform.Profile != "browser" {
		t.Fatalf("platform route=%+v", platform)
	}
	for _, sharedHost := range []string{"chat.minicloud.example.test", "meet.minicloud.example.test", "vpn.minicloud.example.test", "registry.minicloud.example.test"} {
		route, ok := byHost[sharedHost]
		if !ok || !route.Platform || route.Kind != "platform-shared" || route.UpstreamHost != "127.0.0.1" || route.UpstreamPort != 18080 {
			t.Fatalf("shared platform route %s=%+v", sharedHost, route)
		}
		if sharedHost == "chat.minicloud.example.test" {
			if route.Profile != "streaming" || !route.Policy.WebSocket || route.Policy.UpstreamTimeoutSeconds != 3600 {
				t.Fatalf("chat route must use realtime/websocket streaming profile: %+v", route)
			}
		} else if sharedHost == "registry.minicloud.example.test" {
			if route.Profile != "registry" || route.Policy.MaxUploadMB < 1024 || route.Policy.BodyInspection != "off" {
				t.Fatalf("registry route must use large-upload registry profile without WAF body blocking: %+v", route)
			}
		} else if route.Profile != "browser" {
			t.Fatalf("shared platform route %s profile=%q want browser", sharedHost, route.Profile)
		}
	}
	for _, host := range []string{"app.acme.example", "www.acme.example"} {
		r, ok := byHost[host]
		if !ok {
			t.Fatalf("missing route for %s in %+v", host, desired.Routes)
		}
		if r.TenantUID != "t-acme" || r.Kind != "tenant-resource" {
			t.Fatalf("route %s isolation metadata=%+v", host, r)
		}
		if r.UpstreamHost != "127.0.0.1" || r.UpstreamPort != 18080 || r.UpstreamScheme != "https" {
			t.Fatalf("route %s must target internal ingress, got %s://%s:%d", host, r.UpstreamScheme, r.UpstreamHost, r.UpstreamPort)
		}
		if !r.Policy.TLSForced || !r.Policy.WAFEnabled || r.Policy.RequestsPerMinute <= 0 {
			t.Fatalf("route %s security floor not enforced: %+v", host, r.Policy)
		}
	}
	if byHost["app.acme.example"].Profile != "browser" {
		t.Fatalf("container app profile=%q", byHost["app.acme.example"].Profile)
	}
	if byHost["www.acme.example"].Profile != "static" {
		t.Fatalf("static profile=%q", byHost["www.acme.example"].Profile)
	}
	if byHost["app.acme.example"].RateLimit.Name == byHost["www.acme.example"].RateLimit.Name {
		t.Fatalf("rate limit buckets must be host/tenant scoped: %+v", byHost["app.acme.example"].RateLimit)
	}
	if len(platform.Policy.BypassPaths) == 0 || !containsString(platform.Policy.BypassPaths, "/api") || !containsString(platform.Policy.BypassPaths, "/identity") {
		t.Fatalf("platform bypass paths=%v", platform.Policy.BypassPaths)
	}
	if desired.RealIPHeader != "X-Forwarded-For" || !containsString(desired.TrustedProxies, "10.0.0.0/8") {
		t.Fatalf("trust chain config=%+v", desired)
	}
	if len(desired.AutobanExempt) < 2 || !containsString(desired.AutobanExempt, "127.0.0.1/32") || !containsString(desired.AutobanExempt, "::1/128") {
		t.Fatalf("autoban exempt must protect internal Corvus IPs: %v", desired.AutobanExempt)
	}
	if desired.Revision == "" {
		t.Fatal("desired revision must be deterministic non-empty fingerprint")
	}
}

func TestDesiredFromStoreRejectsDuplicateHostAcrossTenants(t *testing.T) {
	ts := newEdgeTestStore(t)
	for _, name := range []string{"acme", "globex"} {
		ts.addTenant(t, name)
		ts.addResource(t, name, "zone-"+name, "network", "dns-zone", "zone", `{"domain":"shared.example"}`, map[string]any{"zone": "shared.example"})
		ts.addResource(t, name, "app-"+name, "compute", "container-app", "web", `{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","exposure":"public","host":"same.shared.example"}`, map[string]any{"host": "127.0.0.1", "port": float64(20001)})
	}
	_, err := DesiredFromStore(context.Background(), ts.st, testDesiredOptions())
	if err == nil || !strings.Contains(err.Error(), "same.shared.example") {
		t.Fatalf("duplicate host err=%v", err)
	}
}

func TestDesiredFromStoreEnforcesDomainOwnershipAndPlatformReservation(t *testing.T) {
	ts := newEdgeTestStore(t)
	ts.addTenant(t, "acme")
	ts.addTenant(t, "globex")
	ts.addResource(t, "acme", "zone-acme", "network", "dns-zone", "zone", `{"domain":"acme.example"}`, map[string]any{"zone": "acme.example"})
	ts.addResource(t, "globex", "zone-globex", "network", "dns-zone", "zone", `{"domain":"globex.example"}`, map[string]any{"zone": "globex.example"})
	ts.addResource(t, "acme", "app-acme", "compute", "container-app", "web", `{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","exposure":"public","host":"evil.globex.example"}`, map[string]any{"host": "127.0.0.1", "port": float64(20001)})

	if _, err := DesiredFromStore(context.Background(), ts.st, testDesiredOptions()); err == nil || !strings.Contains(err.Error(), "domaine") {
		t.Fatalf("cross-tenant domain ownership err=%v", err)
	}

	tsInternal := newEdgeTestStore(t)
	tsInternal.addTenant(t, "acme")
	tsInternal.addResource(t, "acme", "zone-internal", "network", "dns-zone", "zone", `{"domain":"home.lab"}`, map[string]any{"zone": "home.lab"})
	tsInternal.addResource(t, "acme", "app-internal", "compute", "container-app", "web", `{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","exposure":"public","host":"app.home.lab"}`, map[string]any{"host": "127.0.0.1", "port": float64(20001)})
	if _, err := DesiredFromStore(context.Background(), tsInternal.st, testDesiredOptions()); err == nil || !strings.Contains(err.Error(), "plateforme") {
		t.Fatalf("internal platform domain reservation err=%v", err)
	}

	for _, host := range []string{"minicloud.example.test", "evil.minicloud.example.test"} {
		ts2 := newEdgeTestStore(t)
		ts2.addTenant(t, "acme")
		ts2.addResource(t, "acme", "zone-acme", "network", "dns-zone", "zone", `{"domain":"example.test"}`, map[string]any{"zone": "example.test"})
		ts2.addResource(t, "acme", "app-acme", "compute", "container-app", "web", `{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","exposure":"public","host":"`+host+`"}`, map[string]any{"host": "127.0.0.1", "port": float64(20001)})
		if _, err := DesiredFromStore(context.Background(), ts2.st, testDesiredOptions()); err == nil || !strings.Contains(err.Error(), "plateforme") {
			t.Fatalf("platform host/suffix reservation for %s err=%v", host, err)
		}
	}

	// A host covered by zones from two different tenants is ambiguous and rejected.
	ts3 := newEdgeTestStore(t)
	ts3.addTenant(t, "acme")
	ts3.addTenant(t, "globex")
	ts3.addResource(t, "acme", "zone-acme", "network", "dns-zone", "zone", `{"domain":"example.test"}`, map[string]any{"zone": "example.test"})
	ts3.addResource(t, "globex", "zone-globex", "network", "dns-zone", "zone", `{"domain":"example.test"}`, map[string]any{"zone": "example.test"})
	ts3.addResource(t, "acme", "app-acme", "compute", "container-app", "web", `{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","exposure":"public","host":"app.example.test"}`, map[string]any{"host": "127.0.0.1", "port": float64(20001)})
	if _, err := DesiredFromStore(context.Background(), ts3.st, testDesiredOptions()); err == nil || !strings.Contains(err.Error(), "tenants") {
		t.Fatalf("ambiguous multi-tenant domain ownership err=%v", err)
	}
}

func TestDesiredFromStoreAppliesProfilesAndSecureTenantOverrides(t *testing.T) {
	ts := newEdgeTestStore(t)
	ts.addTenant(t, "acme")
	ts.addResource(t, "acme", "zone-acme", "network", "dns-zone", "zone", `{"domain":"acme.example"}`, map[string]any{"zone": "acme.example"})
	ts.addResource(t, "acme", "api-acme", "compute", "container-app", "api", `{"image":"api:1","exposure":"public","host":"api.acme.example","edge":{"profile":"api","rateLimitPerMinute":1200,"exceptions":[{"category":"sqli","path":"/search"}]}}`, map[string]any{"host": "127.0.0.1", "port": float64(20001)})
	ts.addResource(t, "acme", "upload-acme", "compute", "container-app", "upload", `{"image":"upload:1","exposure":"public","host":"upload.acme.example","edge":{"profile":"upload"}}`, map[string]any{"host": "127.0.0.1", "port": float64(20002)})
	ts.addResource(t, "acme", "stream-acme", "compute", "container-app", "stream", `{"image":"stream:1","exposure":"public","host":"stream.acme.example","edge":{"profile":"streaming"}}`, map[string]any{"host": "127.0.0.1", "port": float64(20003)})

	desired, err := DesiredFromStore(context.Background(), ts.st, testDesiredOptions())
	if err != nil {
		t.Fatal(err)
	}
	byHost := map[string]EdgeRoute{}
	for _, r := range desired.Routes {
		byHost[r.Host] = r
	}
	api := byHost["api.acme.example"]
	if api.Profile != "api" || api.Policy.RequestsPerMinute != 1200 || api.Policy.UnderAttack != "off" || api.Policy.BodyInspection != "log" {
		t.Fatalf("api policy=%+v", api.Policy)
	}
	if len(api.Policy.ExploitExempt) != 1 || api.Policy.ExploitExempt[0].Category != "sqli" || api.Policy.ExploitExempt[0].Path != "/search" {
		t.Fatalf("api exploit exemptions=%+v", api.Policy.ExploitExempt)
	}
	upload := byHost["upload.acme.example"]
	if upload.Profile != "upload" || upload.Policy.MaxUploadMB <= 256 || !upload.Policy.WAFEnabled || !containsString(upload.Policy.BodyOversizePass, "/upload") {
		t.Fatalf("upload policy=%+v", upload.Policy)
	}
	stream := byHost["stream.acme.example"]
	if stream.Profile != "streaming" || !stream.Policy.WebSocket || stream.Policy.UpstreamTimeoutSeconds < 3600 || stream.Policy.UnderAttack != "off" {
		t.Fatalf("streaming policy=%+v", stream.Policy)
	}

	// Tenant overrides cannot disable WAF/TLS/rate limits or lower below floor.
	for _, badSpec := range []string{
		`{"image":"x","exposure":"public","host":"bad.acme.example","edge":{"profile":"unknown"}}`,
		`{"image":"x","exposure":"public","host":"bad.acme.example","edge":{"profile":"browser","rateLimitPerMinute":1}}`,
		`{"image":"x","exposure":"public","host":"bad.acme.example","edge":{"profile":"browser","exceptions":[{"category":"ratelimit","path":"/"}]}}`,
		`{"image":"x","exposure":"public","host":"bad.acme.example","edge":{"profile":"browser","exceptions":[{"category":"sqli","path":"/../etc"}]}}`,
		`{"image":"x","exposure":"public","host":"bad.acme.example","edge":{"profile":"browser","exceptions":[{"category":"sqli","path":"/search","skipTls":true}]}}`,
		`{"image":"x","exposure":"public","host":"bad.acme.example","edge":{"profile":"browser","exceptions":[{"category":"sqli"}]}}`,
		`{"image":"x","exposure":"public","host":"bad.acme.example","edge":{"profile":"browser","exceptions":[{"category":"sqli","path":"/search%2f.."}]}}`,
	} {
		tsBad := newEdgeTestStore(t)
		tsBad.addTenant(t, "acme")
		tsBad.addResource(t, "acme", "zone-acme", "network", "dns-zone", "zone", `{"domain":"acme.example"}`, map[string]any{"zone": "acme.example"})
		tsBad.addResource(t, "acme", "bad-acme", "compute", "container-app", "web", badSpec, map[string]any{"host": "127.0.0.1", "port": float64(20001)})
		if _, err := DesiredFromStore(context.Background(), tsBad.st, testDesiredOptions()); err == nil {
			t.Fatalf("invalid edge override accepted: %s", badSpec)
		}
	}
}

func TestDesiredFromStoreGeneratesPlatformBypassExceptionsAndSkipsUnprovisionedHosts(t *testing.T) {
	ts := newEdgeTestStore(t)
	ts.addTenant(t, "acme")
	ts.addResource(t, "acme", "zone-acme", "network", "dns-zone", "zone", `{"domain":"acme.example"}`, map[string]any{"zone": "acme.example"})
	ts.addResource(t, "acme", "pending-acme", "compute", "container-app", "pending", `{"image":"x","exposure":"public","host":"pending.acme.example"}`, map[string]any{"host": "127.0.0.1"})

	desired, err := DesiredFromStore(context.Background(), ts.st, testDesiredOptions())
	if err != nil {
		t.Fatal(err)
	}
	hosts := map[string]bool{}
	for _, r := range desired.Routes {
		hosts[r.Host] = true
	}
	if hosts["pending.acme.example"] {
		t.Fatalf("unprovisioned public resource should not be routed: %+v", desired.Routes)
	}
	if len(desired.Exceptions) == 0 {
		t.Fatal("expected generated platform bypass exceptions")
	}
	paths := map[string]bool{}
	for _, ex := range desired.Exceptions {
		if ex.Host == "minicloud.example.test" && ex.TenantUID == "" && len(ex.Skips) > 0 {
			paths[ex.Path] = true
		}
	}
	for _, want := range []string{"/api", "/identity", "/auth", "/healthz", "/metrics", "/.well-known"} {
		if !paths[want] {
			t.Fatalf("missing platform bypass exception for %s: %+v", want, desired.Exceptions)
		}
	}
}

func TestDesiredFromStoreRejectsNonInternalUpstream(t *testing.T) {
	ts := newEdgeTestStore(t)
	ts.addTenant(t, "acme")
	opts := testDesiredOptions()
	opts.InternalUpstreamHost = "203.0.113.10"
	if _, err := DesiredFromStore(context.Background(), ts.st, opts); err == nil {
		t.Fatal("edge upstream must be internal/loopback")
	}
	opts = testDesiredOptions()
	opts.InternalUpstreamHost = "localhost"
	opts.InternalUpstreamPort = 0
	if _, err := DesiredFromStore(context.Background(), ts.st, opts); err == nil {
		t.Fatal("invalid upstream must be rejected")
	}
	if ip := net.ParseIP(testDesiredOptions().InternalUpstreamHost); ip == nil || !ip.IsLoopback() {
		t.Fatal("test helper should use loopback")
	}
}

func TestDesiredFromStoreAddsMessagingMQTTTLSStreamAndStreamingProfile(t *testing.T) {
	ts := newEdgeTestStore(t)
	ts.addTenant(t, "acme")
	ts.addResource(t, "acme", "zone-acme", "network", "dns-zone", "zone", `{"domain":"acme.example"}`, map[string]any{"zone": "acme.example"})
	ts.addResource(t, "acme", "broker-acme", "messaging", "broker", "broker",
		`{"exposure":"public","host":"mqtt.acme.example","consoleHost":"broker.acme.example","tls":true}`,
		map[string]any{
			"host": "127.0.0.1", "port": float64(20010),
			"internalHost": "broker.prod.acme.home.lab", "internalPort": float64(20010),
			"mqttPort": float64(20010), "mqttWsPort": float64(20010), "mqttStreamPort": float64(20010),
			"consolePort": float64(20011),
		})
	opts := testDesiredOptions()
	opts.InternalUpstreamHost = "169.254.1.2"
	desired, err := DesiredFromStore(context.Background(), ts.st, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(desired.Streams) != 1 {
		t.Fatalf("streams=%+v", desired.Streams)
	}
	stream := desired.Streams[0]
	if stream.Host != "mqtt.acme.example" || stream.TenantUID != "t-acme" || stream.ResourceUID != "broker-acme" {
		t.Fatalf("stream metadata=%+v", stream)
	}
	if stream.IncomingPort != DefaultCorvusMQTTTLSContainerPort || stream.ForwardHost != "169.254.1.2" || stream.ForwardPort != 20010 || !stream.TLS {
		t.Fatalf("stream target=%+v", stream)
	}
	if stream.BackendHost != "169.254.1.2" || stream.BackendPort != 20010 || stream.BackendServerName != "broker.prod.acme.home.lab" {
		t.Fatalf("stream internal TLS backend=%+v", stream)
	}
	route := EdgeRoute{}
	for _, r := range desired.Routes {
		if r.Host == "mqtt.acme.example" {
			route = r
		}
	}
	if route.Profile != "streaming" || !route.Policy.WebSocket {
		t.Fatalf("route=%+v", route)
	}
	consoleRoute := EdgeRoute{}
	for _, r := range desired.Routes {
		if r.Host == "broker.acme.example" {
			consoleRoute = r
		}
	}
	if consoleRoute.Host == "" || consoleRoute.Profile != "streaming" || !consoleRoute.Policy.TLSForced {
		t.Fatalf("dedicated broker console route=%+v routes=%+v", consoleRoute, desired.Routes)
	}
}

func TestDesiredFromStoreRoutesBrokerConsoleWithTLS(t *testing.T) {
	ts := newEdgeTestStore(t)
	ts.addTenant(t, "acme")
	ts.addResource(t, "acme", "zone-acme", "network", "dns-zone", "zone", `{"domain":"acme.example"}`, map[string]any{"zone": "acme.example"})
	ts.addResource(t, "acme", "broker-acme", "messaging", "broker", "broker",
		`{"exposure":"public","host":"broker.acme.example","tls":true}`,
		map[string]any{
			"host": "127.0.0.1", "port": float64(20010),
			"internalHost": "broker.prod.acme.home.lab", "internalPort": float64(20010),
			"mqttPort": float64(20010), "mqttStreamPort": float64(20010),
			"consolePort": float64(20011),
		})

	desired, err := DesiredFromStore(context.Background(), ts.st, testDesiredOptions())
	if err != nil {
		t.Fatal(err)
	}
	var route *EdgeRoute
	for i := range desired.Routes {
		if desired.Routes[i].Host == "broker.acme.example" {
			route = &desired.Routes[i]
		}
	}
	if route == nil {
		t.Fatalf("broker console route missing: %+v", desired.Routes)
	}
	if !route.Policy.TLSForced || route.Profile != "streaming" || !route.Policy.WebSocket {
		t.Fatalf("broker console route must be TLS-forced with streaming profile: %+v", route)
	}
	if route.UpstreamHost == "" || route.UpstreamPort <= 0 || route.UpstreamScheme != "https" {
		t.Fatalf("broker console route upstream must be the internal ingress over TLS: %+v", route)
	}
}

func TestDesiredFromStorePublishesChatTURNSTLSStreamOn5349(t *testing.T) {
	ts := newEdgeTestStore(t)
	ts.addTenant(t, "acme")
	opts := testDesiredOptions()
	opts.InternalUpstreamHost = "169.254.1.2"
	opts.ChatC2SForwardPort = 18093
	opts.ChatBridgePort = DefaultCorvusXMPPBridgePort
	opts.ChatTURNForwardPort = 18095
	desired, err := DesiredFromStore(context.Background(), ts.st, opts)
	if err != nil {
		t.Fatal(err)
	}
	var turnStream *EdgeStream
	for i := range desired.Streams {
		if desired.Streams[i].IncomingPort == DefaultCorvusTURNSTLSContainerPort {
			turnStream = &desired.Streams[i]
		}
	}
	if turnStream == nil || turnStream.Host != "chat.minicloud.example.test" || !turnStream.TLS ||
		turnStream.ForwardHost != "169.254.1.2" || turnStream.ForwardPort != 18095 || turnStream.BackendHost != "" {
		t.Fatalf("chat TURN stream=%+v streams=%+v", turnStream, desired.Streams)
	}
}

func TestDesiredFromStorePublishesChatDirectTLSStreamOn5223(t *testing.T) {
	ts := newEdgeTestStore(t)
	ts.addTenant(t, "acme")
	opts := testDesiredOptions()
	opts.InternalUpstreamHost = "169.254.1.2"
	opts.ChatC2SForwardPort = 18093
	opts.StreamBridgeHost = "minicloud-platform-edge-corvus-pod"
	opts.ChatBridgePort = DefaultCorvusXMPPBridgePort
	desired, err := DesiredFromStore(context.Background(), ts.st, opts)
	if err != nil {
		t.Fatal(err)
	}
	var chatStream *EdgeStream
	for i := range desired.Streams {
		if desired.Streams[i].Host == "chat.minicloud.example.test" {
			chatStream = &desired.Streams[i]
		}
	}
	if chatStream == nil {
		t.Fatalf("chat direct TLS stream missing: %+v", desired.Streams)
	}
	if chatStream.IncomingPort != 5223 {
		t.Fatalf("chat stream incoming port must be 5223: %+v", *chatStream)
	}
	if chatStream.ForwardHost != "minicloud-platform-edge-corvus-pod" || chatStream.ForwardPort != DefaultCorvusXMPPBridgePort ||
		!chatStream.TLS || chatStream.BackendHost != "169.254.1.2" || chatStream.BackendPort != 18093 ||
		chatStream.BackendServerName != "chat.minicloud.example.test" {
		t.Fatalf("chat stream=%+v", *chatStream)
	}
	for _, host := range []string{"groups.chat.minicloud.example.test", "share.chat.minicloud.example.test"} {
		found := false
		for _, r := range desired.Routes {
			if r.Host != host {
				continue
			}
			found = true
			if !r.Platform || r.Kind != "platform-shared" || r.ACMEEmail == "" {
				t.Fatalf("Snikket host route %s=%+v", host, r)
			}
		}
		if !found {
			t.Fatalf("missing Snikket route for %s: %+v", host, desired.Routes)
		}
	}
	var route *EdgeRoute
	for i := range desired.Routes {
		if desired.Routes[i].Host == "chat.minicloud.example.test" {
			route = &desired.Routes[i]
		}
	}
	if route == nil || route.Profile != "streaming" || !route.Policy.WebSocket {
		t.Fatalf("chat route=%+v", route)
	}
	// Minicloud raw passthrough mode keeps its fixed stream set and does not
	// advertise a Corvus-terminated 5223 stream.
	opts.TLSProvider = TLSTerminationMinicloud
	opts.ChatC2SForwardPort = 18093
	minicloud, err := DesiredFromStore(context.Background(), ts.st, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, stream := range minicloud.Streams {
		if stream.IncomingPort == DefaultCorvusXMPPTLSContainerPort {
			t.Fatalf("minicloud passthrough mode unexpectedly added chat 5223 stream: %+v", stream)
		}
	}
}

func TestDesiredFromStoreCorvusMQTTStreamUsesSamePodBridge(t *testing.T) {
	ts := newEdgeTestStore(t)
	ts.addTenant(t, "acme")
	ts.addResource(t, "acme", "zone-acme", "network", "dns-zone", "zone", `{"domain":"acme.example"}`, map[string]any{"zone": "acme.example"})
	ts.addResource(t, "acme", "broker-acme", "messaging", "broker", "broker",
		`{"exposure":"public","host":"mqtt.acme.example","tls":true}`,
		map[string]any{
			"host": "127.0.0.1", "port": float64(20010),
			"internalHost": "broker.prod.acme.home.lab", "internalPort": float64(20010),
			"mqttPort": float64(20010), "mqttStreamPort": float64(20010),
		})
	opts := testDesiredOptions()
	opts.InternalUpstreamHost = "169.254.1.2"
	opts.StreamBridgeHost = "minicloud-platform-edge-corvus-pod"
	opts.StreamBridgePort = DefaultCorvusMQTTBridgePort
	desired, err := DesiredFromStore(context.Background(), ts.st, opts)
	if err != nil {
		t.Fatal(err)
	}
	if desired.TLSProvider != TLSTerminationCorvus || desired.InternalUpstream.Scheme != "https" {
		t.Fatalf("desired=%+v", desired)
	}
	if len(desired.Streams) != 1 {
		t.Fatalf("streams=%+v", desired.Streams)
	}
	stream := desired.Streams[0]
	if stream.ForwardHost != "minicloud-platform-edge-corvus-pod" || stream.ForwardPort != DefaultCorvusMQTTBridgePort || !stream.TLS {
		t.Fatalf("stream must forward to same-pod bridge: %+v", stream)
	}
	if stream.BackendHost != "169.254.1.2" || stream.BackendPort != 20010 || stream.BackendServerName != "broker.prod.acme.home.lab" {
		t.Fatalf("bridge backend must be internal TLS sidecar: %+v", stream)
	}
}

func TestDesiredFromStoreMinicloudTerminationUsesFixedPassthroughStreams(t *testing.T) {
	ts := newEdgeTestStore(t)
	ts.addTenant(t, "acme")
	opts := testDesiredOptions()
	opts.InternalUpstreamHost = "169.254.1.2"
	opts.TLSProvider = TLSTerminationMinicloud
	opts.PublicIngressHTTPPort = 18080
	opts.PublicIngressHTTPSPort = 18081
	opts.PublicMQTTTLSListenPort = 18082
	desired, err := DesiredFromStore(context.Background(), ts.st, opts)
	if err != nil {
		t.Fatal(err)
	}
	if desired.TLSProvider != TLSTerminationMinicloud || len(desired.Streams) != 3 {
		t.Fatalf("desired=%+v streams=%+v", desired, desired.Streams)
	}
	byPort := map[int]EdgeStream{}
	for _, stream := range desired.Streams {
		byPort[stream.IncomingPort] = stream
		if stream.TLS {
			t.Fatalf("minicloud passthrough stream must not terminate TLS in Corvus: %+v", stream)
		}
		if stream.ForwardHost != "169.254.1.2" {
			t.Fatalf("stream forward host=%q", stream.ForwardHost)
		}
	}
	if byPort[DefaultCorvusPassthroughHTTPPort].ForwardPort != 18080 ||
		byPort[DefaultCorvusPassthroughHTTPSPort].ForwardPort != 18081 ||
		byPort[DefaultCorvusMQTTTLSContainerPort].ForwardPort != 18082 {
		t.Fatalf("passthrough streams=%+v", byPort)
	}
}

func containsString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
