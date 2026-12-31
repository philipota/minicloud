package providers

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/philipota/minicloud/internal/domain"
)

type fakeDriveState struct {
	drives      map[string]int
	admins      map[string]string
	oidcs       map[string]string
	ensureCalls int
	deleteCalls int
}

type fakeDriveAdmin struct {
	state *fakeDriveState
}

func (f *fakeDriveAdmin) EnsureDrive(ctx context.Context, name string, quotaGB int) error {
	f.state.ensureCalls++
	f.state.drives[name] = quotaGB
	return nil
}

func (f *fakeDriveAdmin) EnsureAdmin(ctx context.Context, admin gitAdminSpec, password string) error {
	f.state.ensureCalls++
	f.state.admins[admin.Username] = password
	return nil
}

func (f *fakeDriveAdmin) DeleteAdmin(ctx context.Context, username string) error {
	f.state.deleteCalls++
	delete(f.state.admins, username)
	return nil
}

func (f *fakeDriveAdmin) EnsureOIDC(ctx context.Context, oidc gitOIDCSpec, secret string) error {
	f.state.ensureCalls++
	f.state.oidcs[oidc.Name] = secret
	return nil
}

func (f *fakeDriveAdmin) DeleteOIDC(ctx context.Context, name string) error {
	f.state.deleteCalls++
	delete(f.state.oidcs, name)
	return nil
}

func sortedStringKeys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedMapStringKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (f *fakeDriveAdmin) ListDrives(ctx context.Context) ([]string, error) {
	return sortedStringKeys(f.state.drives), nil
}
func (f *fakeDriveAdmin) ListAdmins(ctx context.Context) ([]string, error) {
	return sortedMapStringKeys(f.state.admins), nil
}
func (f *fakeDriveAdmin) ListOIDC(ctx context.Context) ([]string, error) {
	return sortedMapStringKeys(f.state.oidcs), nil
}

func TestDriveProviderApplyReconcileAndRemoval(t *testing.T) {
	_, rsvc, sec, rt, st := setup(t)
	ctx := context.Background()
	tens, _ := st.ListTenants(ctx)
	ten := tens[0]
	projs, _ := st.ListProjects(ctx, ten.UID)
	proj := projs[0]
	grps, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := grps[0]
	vaultUID, _ := domain.NewUID()
	adminRef := "secret://" + vaultUID + "/drive-admin-password"
	oidcRef := "secret://" + vaultUID + "/drive-oidc-secret"
	if _, err := sec.Put(ctx, ten.UID, vaultUID, adminRef, []byte("drive-admin-secret")); err != nil {
		t.Fatal(err)
	}
	if _, err := sec.Put(ctx, ten.UID, vaultUID, oidcRef, []byte("drive-oidc-secret-value")); err != nil {
		t.Fatal(err)
	}
	vault := domain.Resource{
		UID: vaultUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "security", "keyvault", "secrets"),
		Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`),
		SecretRefs: map[string]string{"drive-admin-password": adminRef, "drive-oidc-secret": oidcRef},
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	provRaw, _ := rsvc.Provider("storage", "drive")
	driveProv, ok := provRaw.(*driveProvider)
	if !ok {
		t.Fatalf("storage/drive provider=%T, want *driveProvider", provRaw)
	}
	state := &fakeDriveState{drives: map[string]int{}, admins: map[string]string{}, oidcs: map[string]string{}}
	driveProv.adminFactory = func(ctx context.Context, p *simpleProvider, r domain.Resource, outputs map[string]any) (driveAdmin, error) {
		return &fakeDriveAdmin{state: state}, nil
	}
	uid, _ := domain.NewUID()
	spec := map[string]any{
		"storageGb": 20, "vault": "secrets",
		"drive": map[string]any{"name": "team-drive", "quotaGb": 15},
		"admin": map[string]any{"username": "root", "email": "root@example.test", "passwordSecret": "drive-admin-password"},
		"oidc":  map[string]any{"name": "minicloud", "issuer": "https://cloud.example.test/identity/acme/v1", "clientId": "portal", "clientSecretSecret": "drive-oidc-secret", "scopes": []string{"openid", "email"}},
	}
	rawSpec, _ := json.Marshal(spec)
	r := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "storage", "drive", "drive"),
		Name: "drive", Provider: "storage", Type: "drive", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small", Spec: rawSpec,
	}
	status, out, refs, err := driveProv.Apply(ctx, domain.Operation{UID: "op-drive-1"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("drive apply status=%+v err=%v", status, err)
	}
	if state.drives["team-drive"] != 15 || state.admins["root"] != "drive-admin-secret" || state.oidcs["minicloud"] != "drive-oidc-secret-value" {
		t.Fatalf("drive state=%+v", state)
	}
	foundOverlay := false
	if len(rt.specs) > 0 {
		for _, f := range rt.specs[len(rt.specs)-1].Files {
			if f.Path == "/app/environment/environment.yaml" && strings.Contains(f.Content, "autoCreatePermissions") && strings.Contains(f.Content, "personal_space") && strings.Contains(f.Content, "webdav_access") {
				foundOverlay = true
			}
		}
	}
	if !foundOverlay {
		t.Fatalf("drive OIDC permission overlay missing: %+v", rt.specs)
	}
	rawOut, _ := json.Marshal(out)
	if strings.Contains(string(rawOut), "drive-admin-secret") || strings.Contains(string(rawOut), "drive-oidc-secret-value") {
		t.Fatalf("drive secret leaked in outputs: %s", rawOut)
	}
	callsAfterFirst := state.ensureCalls
	r.Outputs, r.SecretRefs = out, refs
	_, out2, refs2, err := driveProv.Apply(ctx, domain.Operation{UID: "op-drive-2"}, r)
	if err != nil {
		t.Fatalf("repeat drive apply: %v", err)
	}
	if state.ensureCalls != callsAfterFirst || state.deleteCalls != 0 {
		t.Fatalf("repeat not no-op ensure=%d delete=%d", state.ensureCalls, state.deleteCalls)
	}
	if status, err := driveProv.Observe(ctx, r); err != nil || status.Health != "Healthy" {
		t.Fatalf("drive observe healthy status=%+v err=%v", status, err)
	}
	savedAdmin := state.admins["root"]
	delete(state.admins, "root")
	if status, err := driveProv.Observe(ctx, r); err != nil || status.Health != "Degraded" {
		t.Fatalf("drive observe drift status=%+v err=%v", status, err)
	}
	state.admins["root"] = savedAdmin
	// Removing admin and OIDC deletes only the previously managed ones.
	r.Outputs, r.SecretRefs = out2, refs2
	r.Spec = json.RawMessage(`{"storageGb":20,"vault":"secrets","drive":{"name":"team-drive","quotaGb":15}}`)
	if _, _, _, err := driveProv.Apply(ctx, domain.Operation{UID: "op-drive-3"}, r); err != nil {
		t.Fatalf("removal drive apply: %v", err)
	}
	if len(state.admins) != 0 || len(state.oidcs) != 0 || state.deleteCalls != 2 {
		t.Fatalf("removed drive config state=%+v", state)
	}
}

type fakeMessagingState struct {
	users, clients  map[string]string
	addresses       map[string]string
	queues          map[string]string
	topics          map[string]string
	consoleUsers    map[string]string
	consoleDisabled map[string]bool
	consoleErr      error
	ensureCalls     int
	deleteCalls     int
}

type fakeMessagingAdmin struct{ state *fakeMessagingState }

func (f *fakeMessagingAdmin) EnsureUser(ctx context.Context, user messagingPrincipalDecl, password string) error {
	f.state.ensureCalls++
	f.state.users[user.Name] = password
	return nil
}
func (f *fakeMessagingAdmin) DeleteUser(ctx context.Context, name string) error {
	f.state.deleteCalls++
	delete(f.state.users, name)
	return nil
}
func (f *fakeMessagingAdmin) EnsureClient(ctx context.Context, c messagingPrincipalDecl, password string) error {
	f.state.ensureCalls++
	f.state.clients[c.Name] = password
	return nil
}
func (f *fakeMessagingAdmin) DeleteClient(ctx context.Context, name string) error {
	f.state.deleteCalls++
	delete(f.state.clients, name)
	return nil
}
func permissionsString(raw json.RawMessage) string { return strings.TrimSpace(string(raw)) }
func (f *fakeMessagingAdmin) EnsureAddress(ctx context.Context, d messagingDestinationDecl) error {
	f.state.ensureCalls++
	f.state.addresses[d.Name] = permissionsString(d.Permissions)
	return nil
}
func (f *fakeMessagingAdmin) DeleteAddress(ctx context.Context, name string) error {
	f.state.deleteCalls++
	delete(f.state.addresses, name)
	return nil
}
func (f *fakeMessagingAdmin) EnsureQueue(ctx context.Context, d messagingDestinationDecl) error {
	f.state.ensureCalls++
	f.state.queues[d.Name] = permissionsString(d.Permissions)
	return nil
}
func (f *fakeMessagingAdmin) DeleteQueue(ctx context.Context, name string) error {
	f.state.deleteCalls++
	delete(f.state.queues, name)
	return nil
}
func (f *fakeMessagingAdmin) EnsureTopic(ctx context.Context, d messagingDestinationDecl) error {
	f.state.ensureCalls++
	f.state.topics[d.Name] = permissionsString(d.Permissions)
	return nil
}
func (f *fakeMessagingAdmin) DeleteTopic(ctx context.Context, name string) error {
	f.state.deleteCalls++
	delete(f.state.topics, name)
	return nil
}
func (f *fakeMessagingAdmin) ListUsers(ctx context.Context) ([]string, error) {
	return sortedMapStringKeys(f.state.users), nil
}
func (f *fakeMessagingAdmin) ListClients(ctx context.Context) ([]string, error) {
	return sortedMapStringKeys(f.state.clients), nil
}
func (f *fakeMessagingAdmin) ListAddresses(ctx context.Context) ([]string, error) {
	return sortedMapStringKeys(f.state.addresses), nil
}
func (f *fakeMessagingAdmin) ListQueues(ctx context.Context) ([]string, error) {
	return sortedMapStringKeys(f.state.queues), nil
}
func (f *fakeMessagingAdmin) ListTopics(ctx context.Context) ([]string, error) {
	return sortedMapStringKeys(f.state.topics), nil
}
func (f *fakeMessagingAdmin) EnsureConsoleUser(ctx context.Context, username, password string) error {
	if f.state.consoleErr != nil {
		return f.state.consoleErr
	}
	f.state.ensureCalls++
	if f.state.consoleUsers == nil {
		f.state.consoleUsers = map[string]string{}
	}
	if f.state.consoleDisabled == nil {
		f.state.consoleDisabled = map[string]bool{}
	}
	f.state.consoleUsers[username] = password
	delete(f.state.consoleDisabled, username)
	return nil
}
func (f *fakeMessagingAdmin) DisableConsoleUser(ctx context.Context, username string) error {
	if f.state.consoleErr != nil {
		return f.state.consoleErr
	}
	f.state.deleteCalls++
	if f.state.consoleDisabled == nil {
		f.state.consoleDisabled = map[string]bool{}
	}
	f.state.consoleDisabled[username] = true
	return nil
}
func (f *fakeMessagingAdmin) DeleteConsoleUser(ctx context.Context, username string) error {
	if f.state.consoleErr != nil {
		return f.state.consoleErr
	}
	f.state.deleteCalls++
	delete(f.state.consoleUsers, username)
	delete(f.state.consoleDisabled, username)
	return nil
}

func TestMessagingProviderUsersQueuesTopicsAndRemoval(t *testing.T) {
	_, rsvc, sec, _, st := setup(t)
	ctx := context.Background()
	tens, _ := st.ListTenants(ctx)
	ten := tens[0]
	projs, _ := st.ListProjects(ctx, ten.UID)
	proj := projs[0]
	grps, _ := st.ListResourceGroups(ctx, proj.UID)
	grp := grps[0]
	vaultUID, _ := domain.NewUID()
	userRef := "secret://" + vaultUID + "/mq-user-password"
	if _, err := sec.Put(ctx, ten.UID, vaultUID, userRef, []byte("mq-user-secret")); err != nil {
		t.Fatal(err)
	}
	vault := domain.Resource{
		UID: vaultUID, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "security", "keyvault", "secrets"),
		Name: "secrets", Provider: "security", Type: "keyvault", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "standard", Spec: json.RawMessage(`{"tier":"standard"}`),
		SecretRefs: map[string]string{"mq-user-password": userRef},
	}
	if err := st.CreateResource(ctx, vault); err != nil {
		t.Fatal(err)
	}
	provRaw, _ := rsvc.Provider("messaging", "broker")
	msgProv, ok := provRaw.(*messagingProvider)
	if !ok {
		t.Fatalf("messaging/broker provider=%T, want *messagingProvider", provRaw)
	}
	state := &fakeMessagingState{
		users: map[string]string{}, clients: map[string]string{},
		addresses: map[string]string{}, queues: map[string]string{"unrelated": ""}, topics: map[string]string{},
	}
	msgProv.adminFactory = func(ctx context.Context, p *simpleProvider, r domain.Resource, outputs map[string]any) (messagingAdmin, error) {
		return &fakeMessagingAdmin{state: state}, nil
	}
	uid, _ := domain.NewUID()
	spec := map[string]any{
		"storageGb": 10, "vault": "secrets",
		"users":     []map[string]any{{"name": "app", "passwordSecret": "mq-user-password"}},
		"clients":   []map[string]any{{"name": "device", "permissions": "readwrite"}},
		"addresses": []map[string]any{{"name": "events", "permissions": []string{"publish"}}},
		"queues":    []map[string]any{{"name": "jobs", "permissions": "read"}},
		"topics":    []string{"orders"},
	}
	rawSpec, _ := json.Marshal(spec)
	r := domain.Resource{
		UID: uid, ID: domain.CanonicalResourceID(ten.Name, proj.Name, grp.Name, "messaging", "broker", "broker"),
		Name: "broker", Provider: "messaging", Type: "broker", APIVersion: "v1",
		Tenant: ten.Name, TenantUID: ten.UID, Project: proj.Name, ProjectUID: proj.UID, ResourceGroup: grp.Name, GroupUID: grp.UID,
		Location: "local", Plan: "small", Spec: rawSpec,
	}
	status, out, refs, err := msgProv.Apply(ctx, domain.Operation{UID: "op-msg-1"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("messaging apply status=%+v err=%v", status, err)
	}
	_, hasAddress := state.addresses["events"]
	_, hasQueue := state.queues["jobs"]
	_, hasTopic := state.topics["orders"]
	if state.users["app"] != "mq-user-secret" || state.clients["device"] == "" || !hasAddress || !hasQueue || !hasTopic {
		t.Fatalf("messaging state=%+v", state)
	}
	if refs["client-device"] == "" {
		t.Fatalf("generated messaging client secret ref missing: %v", refs)
	}
	rawOut, _ := json.Marshal(out)
	if strings.Contains(string(rawOut), "mq-user-secret") || strings.Contains(string(rawOut), state.clients["device"]) {
		t.Fatalf("messaging secret leaked in outputs: %s", rawOut)
	}
	firstCalls := state.ensureCalls
	r.Outputs, r.SecretRefs = out, refs
	_, out2, refs2, err := msgProv.Apply(ctx, domain.Operation{UID: "op-msg-2"}, r)
	if err != nil {
		t.Fatalf("repeat messaging apply: %v", err)
	}
	if state.ensureCalls != firstCalls || state.deleteCalls != 0 {
		t.Fatalf("repeat messaging not no-op ensure=%d delete=%d", state.ensureCalls, state.deleteCalls)
	}
	if status, err := msgProv.Observe(ctx, r); err != nil || status.Health != "Healthy" {
		t.Fatalf("messaging observe healthy status=%+v err=%v", status, err)
	}
	savedQueue := state.queues["jobs"]
	delete(state.queues, "jobs")
	if status, err := msgProv.Observe(ctx, r); err != nil || status.Health != "Degraded" {
		t.Fatalf("messaging observe drift status=%+v err=%v", status, err)
	}
	state.queues["jobs"] = savedQueue
	// Remove client, address and queue; unrelated queue stays.
	r.Outputs, r.SecretRefs = out2, refs2
	r.Spec = json.RawMessage(`{"storageGb":10,"vault":"secrets","users":[{"name":"app","passwordSecret":"mq-user-password"}],"topics":["orders"]}`)
	if _, _, _, err := msgProv.Apply(ctx, domain.Operation{UID: "op-msg-3"}, r); err != nil {
		t.Fatalf("removal messaging apply: %v", err)
	}
	if len(state.clients) != 0 || len(state.addresses) != 0 || len(state.queues) != 1 || state.queues["unrelated"] != "" {
		t.Fatalf("removed messaging state=%+v", state)
	}
	if state.deleteCalls != 3 {
		t.Fatalf("messaging delete calls=%d", state.deleteCalls)
	}
}

type fakeVPNPeer struct {
	Addresses  []string
	Enabled    bool
	PublicKey  string
	PrivateKey string
}
type fakeVPNState struct {
	server      vpnServerDecl
	peers       map[string]fakeVPNPeer
	ensureCalls int
	deleteCalls int
}
type fakeVPNAdmin struct{ state *fakeVPNState }

func (f *fakeVPNAdmin) EnsureServer(ctx context.Context, server vpnServerDecl) error {
	f.state.ensureCalls++
	f.state.server = server
	return nil
}
func (f *fakeVPNAdmin) EnsurePeer(ctx context.Context, peer vpnPeerDecl) (vpnPeerKeys, error) {
	f.state.ensureCalls++
	key := vpnPeerKeys{PublicKey: "pub-" + peer.Name, PrivateKey: "priv-" + peer.Name}
	f.state.peers[peer.Name] = fakeVPNPeer{Addresses: peer.Addresses, Enabled: peer.Enabled, PublicKey: key.PublicKey, PrivateKey: key.PrivateKey}
	return key, nil
}
func (f *fakeVPNAdmin) DeletePeer(ctx context.Context, name string) error {
	f.state.deleteCalls++
	delete(f.state.peers, name)
	return nil
}
func (f *fakeVPNAdmin) ListPeers(ctx context.Context) ([]string, error) {
	out := make([]string, 0, len(f.state.peers))
	for name := range f.state.peers {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

func TestVPNProviderServerPeersKeysAndRemoval(t *testing.T) {
	_, rsvc, sec, _, _ := setup(t)
	provRaw, _ := rsvc.Provider("network", "vpn")
	vpnProv, ok := provRaw.(*vpnProvider)
	if !ok {
		t.Fatalf("network/vpn provider=%T, want *vpnProvider", provRaw)
	}
	state := &fakeVPNState{peers: map[string]fakeVPNPeer{}}
	vpnProv.adminFactory = func(ctx context.Context, p *simpleProvider, r domain.Resource, outputs map[string]any) (vpnAdmin, error) {
		return &fakeVPNAdmin{state: state}, nil
	}
	ctx := context.Background()
	r := domain.Resource{
		UID: "uid-vpn-1", Name: "vpn", Provider: "network", Type: "vpn", TenantUID: "t1", Plan: "small",
		Spec: json.RawMessage(`{"storageGb":1,"server":{"port":51820,"network":"10.8.0.0/24","dns":["1.1.1.1"]},"peers":[{"name":"laptop","addresses":["10.8.0.2"],"enabled":true},{"name":"phone","addresses":["10.8.0.3"],"enabled":false}]}`),
	}
	status, out, refs, err := vpnProv.Apply(ctx, domain.Operation{UID: "op-vpn-1"}, r)
	if err != nil || status.ProvisioningState != domain.ProvisioningSucceeded {
		t.Fatalf("vpn apply status=%+v err=%v", status, err)
	}
	if state.server.Port != 51820 || state.server.Network != "10.8.0.0/24" || len(state.server.DNS) != 1 || len(state.peers) != 2 {
		t.Fatalf("vpn state=%+v", state)
	}
	privRef := refs["vpn-peer-laptop-private-key"]
	if privRef == "" {
		t.Fatalf("vpn private key ref missing: %v", refs)
	}
	priv, err := sec.Reveal(ctx, "t1", privRef)
	if err != nil || string(priv) != "priv-laptop" {
		t.Fatalf("vpn private key reveal err=%v value=%q", err, priv)
	}
	rawOut, _ := json.Marshal(out)
	if strings.Contains(string(rawOut), "priv-laptop") || strings.Contains(string(rawOut), "pub-laptop") {
		t.Fatalf("vpn keys leaked in outputs: %s", rawOut)
	}
	firstCalls := state.ensureCalls
	r.Outputs, r.SecretRefs = out, refs
	_, out2, refs2, err := vpnProv.Apply(ctx, domain.Operation{UID: "op-vpn-2"}, r)
	if err != nil {
		t.Fatalf("repeat vpn apply: %v", err)
	}
	if state.ensureCalls != firstCalls || state.deleteCalls != 0 {
		t.Fatalf("repeat vpn not no-op ensure=%d delete=%d", state.ensureCalls, state.deleteCalls)
	}
	if status, err := vpnProv.Observe(ctx, r); err != nil || status.Health != "Healthy" {
		t.Fatalf("vpn observe healthy status=%+v err=%v", status, err)
	}
	savedLaptop := state.peers["laptop"]
	delete(state.peers, "laptop")
	if status, err := vpnProv.Observe(ctx, r); err != nil || status.Health != "Degraded" {
		t.Fatalf("vpn observe drift status=%+v err=%v", status, err)
	}
	state.peers["laptop"] = savedLaptop
	// Remove phone peer; laptop keys remain.
	r.Outputs, r.SecretRefs = out2, refs2
	r.Spec = json.RawMessage(`{"storageGb":1,"server":{"port":51820,"network":"10.8.0.0/24","dns":["1.1.1.1"]},"peers":[{"name":"laptop","addresses":["10.8.0.2"],"enabled":true}]}`)
	_, _, refs3, err := vpnProv.Apply(ctx, domain.Operation{UID: "op-vpn-3"}, r)
	if err != nil {
		t.Fatalf("removal vpn apply: %v", err)
	}
	if _, exists := state.peers["phone"]; exists || state.deleteCalls != 1 {
		t.Fatalf("removed vpn peer state=%+v", state)
	}
	if refs3["vpn-peer-phone-private-key"] != "" || refs3["vpn-peer-laptop-private-key"] == "" {
		t.Fatalf("vpn removal refs=%v", refs3)
	}
}

func TestWebFilesProviderMapsMounts(t *testing.T) {
	_, rsvc, _, rt, _ := setup(t)
	prov, _ := rsvc.Provider("web", "static")
	ctx := context.Background()
	r := domain.Resource{
		UID: "uid-web-1", Name: "site", Provider: "web", Type: "static", TenantUID: "t1", Plan: "small",
		Spec: json.RawMessage(`{"storageGb":1,"files":{"index.html":"<h1>hi</h1>","assets/app.js":{"content":"console.log('x')","mode":420}}}`),
	}
	if _, _, _, err := prov.Apply(ctx, domain.Operation{UID: "op-web-1"}, r); err != nil {
		t.Fatalf("web apply: %v", err)
	}
	mounts := map[string]string{}
	modes := map[string]uint32{}
	for _, f := range rt.specs[len(rt.specs)-1].Files {
		if f.Secret {
			t.Fatalf("web file marked secret: %+v", f)
		}
		mounts[f.Path] = f.Content
		modes[f.Path] = f.Mode
	}
	if mounts["/usr/share/caddy/index.html"] != "<h1>hi</h1>" || mounts["/usr/share/caddy/assets/app.js"] != "console.log('x')" || modes["/usr/share/caddy/assets/app.js"] != 420 {
		t.Fatalf("web mounts=%v modes=%v", mounts, modes)
	}
	r.Spec = json.RawMessage(`{"storageGb":1,"files":{"assets/app.js":{"content":"console.log('x')","mode":420}}}`)
	if _, _, _, err := prov.Apply(ctx, domain.Operation{UID: "op-web-2"}, r); err != nil {
		t.Fatalf("web update apply: %v", err)
	}
	last := rt.specs[len(rt.specs)-1].Files
	if len(last) != 1 || last[0].Path != "/usr/share/caddy/assets/app.js" {
		t.Fatalf("web files after removal=%+v", last)
	}
	r.Spec = json.RawMessage(`{"storageGb":1,"files":{"../evil.txt":"bad"}}`)
	if _, _, _, err := prov.Apply(ctx, domain.Operation{UID: "op-web-bad"}, r); err == nil {
		t.Fatal("web traversal file path accepted")
	}
}

func TestContainerAppFilesProviderMapsMounts(t *testing.T) {
	_, rsvc, _, rt, _ := setup(t)
	prov, _ := rsvc.Provider("compute", "container-app")
	ctx := context.Background()
	r := domain.Resource{
		UID: "uid-app-1", Name: "portal", Provider: "compute", Type: "container-app", TenantUID: "t1", Plan: "small",
		Spec: json.RawMessage(`{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","files":{"config/app.conf":{"content":"x=1","mode":420},"index.html":"hello"}}`),
	}
	if _, _, _, err := prov.Apply(ctx, domain.Operation{UID: "op-app-1"}, r); err != nil {
		t.Fatalf("container app files apply: %v", err)
	}
	files := rt.specs[len(rt.specs)-1].Files
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	if len(files) != 2 || files[0].Path != "/config/app.conf" || files[0].Content != "x=1" || files[0].Mode != 420 || files[0].Secret || files[1].Path != "/index.html" || files[1].Content != "hello" {
		t.Fatalf("container app files=%+v", files)
	}
	r.Spec = json.RawMessage(`{"image":"docker.io/library/nginx:1.29@sha256:1881968aff6f7cdcc4b888c00a11f4ce241ad7ec957e0cb4a9e19e93a3ff87ea","files":{"config/app.conf":{"content":"x=1","mode":420}}}`)
	if _, _, _, err := prov.Apply(ctx, domain.Operation{UID: "op-app-2"}, r); err != nil {
		t.Fatalf("container app files update: %v", err)
	}
	files = rt.specs[len(rt.specs)-1].Files
	if len(files) != 1 || files[0].Path != "/config/app.conf" {
		t.Fatalf("container app files after removal=%+v", files)
	}
}
