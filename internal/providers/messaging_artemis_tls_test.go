package providers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
)

func TestMessagingBrokerDeclarativeArtemisMQTTTLSAndWebSocketOutputs(t *testing.T) {
	_, rsvc, sec, rt, st := setup(t)
	ctx := context.Background()
	tens, _ := st.ListTenants(ctx)
	ten := tens[0]
	projs, _ := st.ListProjects(ctx, ten.UID)
	proj := projs[0]
	grps, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := grps[0]

	vaultUID, _ := domain.NewUID()
	userRef := "secret://" + vaultUID + "/mqtt-app-password"
	if _, err := sec.Put(ctx, ten.UID, vaultUID, userRef, []byte("mqtt-app-secret")); err != nil {
		t.Fatal(err)
	}
	vault := domain.Resource{
		UID: vaultUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "security", "keyvault", "secrets"),
		Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`),
		SecretRefs: map[string]string{"mqtt-app-password": userRef},
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}

	spec, _ := json.Marshal(map[string]any{
		"storageGb": 10, "vault": "secrets", "tls": true,
		"exposure": "public", "host": "mqtt.example.test", "consoleHost": "broker.example.test",
		"users":     []map[string]any{{"name": "app", "passwordSecret": "mqtt-app-password", "permissions": "readwrite"}},
		"clients":   []map[string]any{{"name": "device", "permissions": "readwrite"}},
		"addresses": []map[string]any{{"name": "events", "permissions": "pubsub"}},
		"queues":    []map[string]any{{"name": "jobs", "permissions": "read"}},
		"topics":    []string{"audit"},
	})
	uid, _ := domain.NewUID()
	r := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "messaging", "broker", "broker"),
		Name: "broker", Provider: "messaging", Type: "broker", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small", Spec: spec,
	}
	provRaw, ok := rsvc.Provider("messaging", "broker")
	if !ok {
		t.Fatal("messaging/broker provider absent")
	}
	status, outputs, refs, err := provRaw.Apply(ctx, domain.Operation{UID: "op-mqtt-tls-" + uid}, r)
	if err != nil {
		t.Fatalf("declarative Artemis apply failed: %v", err)
	}
	if status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("status=%+v", status)
	}
	if len(rt.specs) != 1 {
		t.Fatalf("runtime specs=%d", len(rt.specs))
	}
	svc := rt.specs[0]
	ports := map[string]bool{}
	for _, p := range svc.Ports {
		if p.NoTLS {
			t.Fatalf("plaintext Artemis port must not be published: %+v", svc.Ports)
		}
		ports[p.Name] = true
	}
	if !ports["mqtt"] || !ports["console"] || len(svc.Ports) != 2 {
		t.Fatalf("ports=%+v", svc.Ports)
	}
	for _, p := range svc.Ports {
		if p.Name == "console" && p.ContainerPort != 8161 {
			t.Fatalf("console port must be Artemis 8161: %+v", p)
		}
	}
	files := map[string]string{}
	for _, f := range svc.Files {
		files[f.Path] = f.Content
		if f.Secret {
			t.Fatalf("Artemis users file must be a projected binding, not a file secret: %+v", f)
		}
	}
	foundUsers := false
	for _, b := range svc.SecretBindings {
		if b.Name == "artemis-users" && b.Path == "artemis-users.properties" && b.Mode == 0o600 {
			foundUsers = true
		}
	}
	if !foundUsers {
		t.Fatalf("artemis-users binding missing: %+v", svc.SecretBindings)
	}
	usersRaw, err := sec.Reveal(ctx, ten.UID, refs["artemis-users"])
	if err != nil {
		t.Fatalf("reveal artemis-users: %v", err)
	}
	users := string(usersRaw)
	if !strings.Contains(users, "admin = ") || !strings.Contains(users, "app = mqtt-app-secret") || !strings.Contains(users, "device = ") {
		t.Fatalf("users config=%q", users)
	}
	roles := files["/tmp/artemis-roles.properties"]
	for _, name := range []string{"admin", "app", "device"} {
		if !strings.Contains(roles, name) {
			t.Fatalf("roles config missing %q: %q", name, roles)
		}
	}
	if svc.Env["ARTEMIS_CONSOLE_ORIGIN"] != "https://broker.example.test" {
		t.Fatalf("console origin env=%q", svc.Env["ARTEMIS_CONSOLE_ORIGIN"])
	}
	ssoPage := files["/tmp/artemis-sso.html"]
	if !strings.Contains(ssoPage, "/shared-services/broker/sso/ticket") || !strings.Contains(ssoPage, "/console/auth/login") || strings.Contains(ssoPage, "localStorage") {
		t.Fatalf("broker SSO bootstrap page unexpected: %q", ssoPage)
	}
	script := files["/tmp/artemis-start.sh"]
	for _, want := range []string{"--nio", "/run/minicloud/secrets/artemis-users.properties", "etc/artemis-users.properties", "web/sso/index.html", "url=\"sso\"", "jolokia-access.xml", "<ignore-scheme/>", "ARTEMIS_CONSOLE_ORIGIN", "exec ./bin/artemis run"} {
		if !strings.Contains(script, want) {
			t.Fatalf("startup script missing %q:\n%s", want, script)
		}
	}
	addresses := files["/tmp/artemis-addresses.xml"]
	for _, want := range []string{`<address name="events">`, `<address name="jobs">`, `<queue name="jobs"`, `<address name="audit">`, `<multicast/>`} {
		if !strings.Contains(addresses, want) {
			t.Fatalf("addresses config missing %q:\n%s", want, addresses)
		}
	}
	if outputs["mqttTlsUrl"] != "mqtts://mqtt.example.test:8883" {
		t.Fatalf("mqttTlsUrl=%v outputs=%v", outputs["mqttTlsUrl"], outputs)
	}
	if outputs["mqttWebSocketTlsUrl"] != "wss://mqtt.example.test/mqtt" {
		t.Fatalf("mqttWebSocketTlsUrl=%v outputs=%v", outputs["mqttWebSocketTlsUrl"], outputs)
	}
	if outputs["consolePort"] == nil {
		t.Fatalf("console port missing: %v", outputs)
	}
	if outputs["consoleUrl"] != "https://broker.example.test/console" {
		t.Fatalf("consoleUrl=%v outputs=%v", outputs["consoleUrl"], outputs)
	}
	if outputs["mqttPort"] == nil || outputs["mqttWsPort"] == nil || outputs["mqttStreamPort"] == nil {
		t.Fatalf("mqtt ports missing: %v", outputs)
	}
	if outputs["mqttPort"] != outputs["mqttWsPort"] || outputs["mqttPort"] != outputs["mqttStreamPort"] {
		t.Fatalf("MQTT stream/TLS/WebSocket must share the internal TLS sidecar port: %v", outputs)
	}
	if refs["client-device"] == "" || refs["password"] == "" {
		t.Fatalf("missing managed secret refs: %v", refs)
	}
	rawOut, _ := json.Marshal(outputs)
	if strings.Contains(string(rawOut), "mqtt-app-secret") {
		t.Fatalf("secret leaked in outputs: %s", rawOut)
	}
}

func TestArtemisConsoleURLRequiresConsoleHost(t *testing.T) {
	sp := &simpleProvider{}
	configureArtemisRuntime(sp)
	r := domain.Resource{Spec: json.RawMessage(`{"storageGb":10,"exposure":"public","host":"mqtt.example.test"}`)}
	outputs := sp.portOutputFn(r, map[string]int{"mqtt": 20010, "console": 20011})
	if _, ok := outputs["consoleUrl"]; ok {
		t.Fatalf("consoleUrl must not be advertised without consoleHost: %v", outputs)
	}
	if outputs["mqttTlsUrl"] != "mqtts://mqtt.example.test:8883" ||
		outputs["mqttWebSocketTlsUrl"] != "wss://mqtt.example.test/mqtt" {
		t.Fatalf("mqtt outputs=%v", outputs)
	}
}
