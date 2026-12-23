package dbstudio

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/providers"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/store"
)

type fakeLifecycleAdmin struct {
	ensured      []fakeEnsureCall
	revoked      []fakeRevokeCall
	ensureErr    map[string]error
	revokeErr    map[string]error
	lastPassword string
}

type fakeEnsureCall struct {
	resourceUID string
	username    string
	credential  string
	databases   []string
}

type fakeRevokeCall struct {
	resourceUID string
	username    string
}

func (a *fakeLifecycleAdmin) EnsureReadOnlyUser(_ context.Context, r domain.Resource, username, password string, databases []string) error {
	if err := a.ensureErr[r.UID]; err != nil {
		return err
	}
	a.lastPassword = password
	a.ensured = append(a.ensured, fakeEnsureCall{
		resourceUID: r.UID, username: username, credential: password,
		databases: append([]string(nil), databases...),
	})
	return nil
}

func (a *fakeLifecycleAdmin) RevokeReadOnlyUser(_ context.Context, r domain.Resource, username string) error {
	if err := a.revokeErr[r.UID]; err != nil {
		return err
	}
	a.revoked = append(a.revoked, fakeRevokeCall{resourceUID: r.UID, username: username})
	return nil
}

type fakeLifecycleProvider struct {
	admin    *fakeLifecycleAdmin
	adminErr map[string]error
}

func (p *fakeLifecycleProvider) PlanUpdate(domain.Resource, domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}

func (p *fakeLifecycleProvider) Apply(context.Context, domain.Operation, domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	return domain.ResourceStatus{}, nil, nil, nil
}

func (p *fakeLifecycleProvider) ReadOnlyDatabaseAdmin(_ context.Context, r domain.Resource) (providers.ReadOnlyDatabaseAdmin, error) {
	if err := p.adminErr[r.UID]; err != nil {
		return nil, err
	}
	return p.admin, nil
}

type fakeGovernancePublisher struct {
	existing        map[string]ReadCredentialBinding
	grantSubjects   []string
	applied         *Projection
	appliedCreds    map[string]ReadCredential
	settings        map[string]any
	canaryPublished bool
	revokedSubjects []string
	closed          bool
	applyErr        error
}

func (p *fakeGovernancePublisher) ExistingConnections(context.Context) (map[string]ReadCredentialBinding, error) {
	if p.existing == nil {
		return map[string]ReadCredentialBinding{}, nil
	}
	return p.existing, nil
}

func (p *fakeGovernancePublisher) ExistingGrantSubjects(context.Context) ([]string, error) {
	return append([]string(nil), p.grantSubjects...), nil
}

func (p *fakeGovernancePublisher) Apply(_ context.Context, _ string, projection Projection, creds map[string]ReadCredential) error {
	if p.applyErr != nil {
		return p.applyErr
	}
	copied := projection
	p.applied = &copied
	p.appliedCreds = map[string]ReadCredential{}
	for key, value := range creds {
		p.appliedCreds[key] = value
	}
	return nil
}

func (p *fakeGovernancePublisher) PublishSettings(_ context.Context, settings map[string]any) error {
	p.settings = settings
	return nil
}

func (p *fakeGovernancePublisher) PublishCanary(context.Context) error {
	p.canaryPublished = true
	return nil
}

func (p *fakeGovernancePublisher) RevokeSessions(_ context.Context, subjects []string, _ time.Time) error {
	p.revokedSubjects = append(p.revokedSubjects, subjects...)
	return nil
}

func (p *fakeGovernancePublisher) Close() {
	p.closed = true
}

func lifecycleTestEnv(t *testing.T) (*store.Store, domain.Tenant, domain.Project, domain.ResourceGroup, *resources.Service, *fakeLifecycleAdmin, *fakeLifecycleProvider) {
	t.Helper()
	st, ten := testStore(t)
	project := projTestProject(t, st, ten, "prod")
	group := projTestGroup(t, st, project, "data")
	admin := &fakeLifecycleAdmin{ensureErr: map[string]error{}, revokeErr: map[string]error{}}
	prov := &fakeLifecycleProvider{admin: admin, adminErr: map[string]error{}}
	svc := resources.NewService(st, nil, nil, nil, nil)
	svc.RegisterProvider("sql", "postgresql", prov)
	return st, ten, project, group, svc, admin, prov
}

func lifecycleTestResource(t *testing.T, st *store.Store, tenant domain.Tenant, project domain.Project, group domain.ResourceGroup, name, database string) domain.Resource {
	t.Helper()
	outputs := map[string]any{
		"host": "db.internal.test", "internalHost": "db.internal.test",
		"port": "5432", "internalPort": "5432",
	}
	spec := `{}`
	if database != "" {
		spec = fmt.Sprintf(`{"databases":[%q]}`, database)
	}
	return projTestCreateResource(t, st, tenant, project, group, name, "sql", "postgresql", spec, outputs, map[string]string{}, map[string]string{})
}

func lifecycleTestConfig(t *testing.T, st *store.Store, tenant domain.Tenant, enabled bool) TenantConfig {
	t.Helper()
	kid, publicKey, _, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	cfg := TenantConfig{
		Enabled:          enabled,
		StudioURL:        "https://db.acme.home.lab",
		GovernanceSchema: "bridge",
		SealerKID:        kid,
		SealerPublicKey:  base64.RawURLEncoding.EncodeToString(publicKey),
	}
	saved, _, err := SaveTenantConfig(context.Background(), st, tenant.UID, cfg, 0, "tester")
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func lifecycleSetGovernanceDSN(t *testing.T, dsn string) {
	t.Helper()
	t.Setenv("MINICLOUD_DBSTUDIO_GOVERNANCE_DSN", dsn)
	t.Setenv("MINICLOUD_DBSTUDIO_GOVERNANCE_DSN_FILE", "")
}

func TestReconcilerStateRoundTrip(t *testing.T) {
	ctx := context.Background()
	st, ten := testStore(t)
	want := map[string]connectionLifecycleState{
		"mc-1111111111111111": {ResourceUID: "res-1", Database: "app", Username: "mc_ro_1111111111111111"},
		"mc-2222222222222222": {ResourceUID: "res-2", Database: "billing", Username: "mc_ro_2222222222222222"},
	}
	if err := saveReconcilerState(ctx, st, ten.UID, want, 0); err != nil {
		t.Fatal(err)
	}
	raw, err := st.GetSetting(ctx, "dbstudio-state:"+ten.UID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(raw.Value)), "password") {
		t.Fatalf("state must not contain passwords: %s", raw.Value)
	}
	got, version, err := loadReconcilerState(ctx, st, ten.UID)
	if err != nil || version != 1 || !lifecycleStateEqual(got, want) {
		t.Fatalf("got=%v version=%d err=%v", got, version, err)
	}
	if err := saveReconcilerState(ctx, st, ten.UID, map[string]connectionLifecycleState{}, version); err != nil {
		t.Fatal(err)
	}
	cleared, version, err := loadReconcilerState(ctx, st, ten.UID)
	if err != nil || version != 2 || len(cleared) != 0 {
		t.Fatalf("cleared=%v version=%d err=%v", cleared, version, err)
	}
}

func TestComputeStaleReadOnlyUsers(t *testing.T) {
	previous := map[string]connectionLifecycleState{
		"mc-active":  {ResourceUID: "res-active", Database: "app", Username: "mc_ro_active"},
		"mc-deleted": {ResourceUID: "res-deleted", Database: "app", Username: "mc_ro_deleted"},
		"mc-renamed": {ResourceUID: "res-renamed", Database: "app", Username: "mc_ro_old"},
	}
	current := map[string]connectionLifecycleState{
		"mc-active":  {ResourceUID: "res-active", Database: "app", Username: "mc_ro_active"},
		"mc-renamed": {ResourceUID: "res-renamed", Database: "app", Username: "mc_ro_new"},
	}
	stale := computeStaleReadOnlyUsers(previous, current)
	got := make([]string, 0, len(stale))
	for _, item := range stale {
		got = append(got, item.Entry.Username)
	}
	sort.Strings(got)
	want := []string{"mc_ro_deleted", "mc_ro_old"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("stale usernames=%v want=%v", got, want)
	}
	if stale := computeStaleReadOnlyUsers(current, current); len(stale) != 0 {
		t.Fatalf("unchanged state produced stale users: %v", stale)
	}
}

func TestReconcilerSyncRecordsStateCleansStaleAndSkipsUnchanged(t *testing.T) {
	ctx := context.Background()
	lifecycleSetGovernanceDSN(t, "postgres://fake.invalid/db")
	st, ten, project, group, svc, admin, prov := lifecycleTestEnv(t)
	current := lifecycleTestResource(t, st, ten, project, group, "orders", "app")
	staleGood := lifecycleTestResource(t, st, ten, project, group, "old-good", "")
	staleUnavailable := lifecycleTestResource(t, st, ten, project, group, "old-unavailable", "")
	prov.adminErr[staleUnavailable.UID] = errors.New("provider unavailable")
	cfg := lifecycleTestConfig(t, st, ten, true)
	previous := map[string]connectionLifecycleState{
		"mc-old-good":        {ResourceUID: staleGood.UID, Database: "old", Username: "mc_ro_oldgood"},
		"mc-old-unavailable": {ResourceUID: staleUnavailable.UID, Database: "old", Username: "mc_ro_oldunavail"},
		"mc-deleted":         {ResourceUID: "res-deleted", Database: "old", Username: "mc_ro_deleted"},
	}
	if err := saveReconcilerState(ctx, st, ten.UID, previous, 0); err != nil {
		t.Fatal(err)
	}
	pub := &fakeGovernancePublisher{}
	r := NewReconciler(st, svc)
	r.openPublisher = func(context.Context, GovernanceConfig) (governancePublisher, error) { return pub, nil }
	result, err := r.SyncTenant(ctx, ten)
	if err != nil || result["status"] != "Succeeded" {
		t.Fatalf("result=%v err=%v", result, err)
	}
	if pub.applied == nil || len(pub.applied.Connections) != 1 || len(pub.applied.Grants) != 0 {
		t.Fatalf("applied projection=%+v", pub.applied)
	}
	currentConnectionID := ConnectionID(current.UID, "app")
	if _, ok := pub.appliedCreds[currentConnectionID]; !ok {
		t.Fatalf("missing credential for current connection %s", currentConnectionID)
	}
	currentUsername := ReadOnlyUsernameForConnection(currentConnectionID)
	if len(admin.ensured) != 1 || admin.ensured[0].username != currentUsername {
		t.Fatalf("ensured=%+v want username %s", admin.ensured, currentUsername)
	}
	if len(admin.revoked) != 1 || admin.revoked[0].resourceUID != staleGood.UID || admin.revoked[0].username != "mc_ro_oldgood" {
		t.Fatalf("revoked=%+v", admin.revoked)
	}
	state, _, err := loadReconcilerState(ctx, st, ten.UID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := state[currentConnectionID]; !ok {
		t.Fatalf("state missing current connection: %v", state)
	}
	if got := state[currentConnectionID]; got.ResourceUID != current.UID || got.Database != "app" || got.Username != currentUsername {
		t.Fatalf("current state=%+v", got)
	}
	if _, ok := state["mc-old-good"]; ok {
		t.Fatalf("cleaned stale entry retained: %v", state)
	}
	if _, ok := state["mc-deleted"]; ok {
		t.Fatalf("deleted resource entry retained: %v", state)
	}
	if got, ok := state["mc-old-unavailable"]; !ok || got.Username != "mc_ro_oldunavail" {
		t.Fatalf("failed cleanup entry not retained: %v", state)
	}
	rawState, err := st.GetSetting(ctx, "dbstudio-state:"+ten.UID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawState.Value), admin.lastPassword) {
		t.Fatal("reconciler state persisted a password")
	}
	resultJSON, _ := json.Marshal(result)
	if strings.Contains(string(resultJSON), admin.lastPassword) || strings.Contains(string(resultJSON), "postgres://") {
		t.Fatalf("result leaked credential/DSN: %s", resultJSON)
	}

	// Second tick: the publisher returns a binding for the current connection
	// whose raw DefinitionJSON is formatted differently. Because the logical
	// definitions are equal and lifecycle identity is unchanged, no new DB user
	// must be provisioned.
	appliedConn := pub.applied.Connections[0]
	pub.existing = map[string]ReadCredentialBinding{
		currentConnectionID: {
			Engine:         appliedConn.Engine,
			Definition:     appliedConn.Definition,
			DefinitionJSON: `{"port": 5432, "host": "db.internal.test", "database": "app"}`,
			KID:            cfg.SealerKID,
		},
	}
	admin.ensured = nil
	admin.revoked = nil
	result, err = r.SyncTenant(ctx, ten)
	if err != nil || result["status"] != "Succeeded" {
		t.Fatalf("second sync result=%v err=%v", result, err)
	}
	if len(admin.ensured) != 0 {
		t.Fatalf("unchanged connection reprovisioned: %+v", admin.ensured)
	}
	if len(pub.appliedCreds) != 0 {
		t.Fatalf("unchanged connection generated new credentials: %+v", pub.appliedCreds)
	}
}

func TestReconcilerUsernameChangeReprovisionsAndRevokesOldUser(t *testing.T) {
	ctx := context.Background()
	lifecycleSetGovernanceDSN(t, "postgres://fake.invalid/db")
	st, ten, project, group, svc, admin, _ := lifecycleTestEnv(t)
	res := lifecycleTestResource(t, st, ten, project, group, "orders", "app")
	cfg := lifecycleTestConfig(t, st, ten, true)
	projection, err := BuildProjection(ctx, st, ten, ProjectionOptions{DefaultEnvironment: "other"})
	if err != nil || len(projection.Connections) != 1 {
		t.Fatalf("projection=%+v err=%v", projection, err)
	}
	conn := projection.Connections[0]
	pub := &fakeGovernancePublisher{
		existing: map[string]ReadCredentialBinding{
			conn.ID: {
				Engine: conn.Engine, Definition: conn.Definition,
				DefinitionJSON: `{"host":"db.internal.test","port":5432,"database":"app"}`,
				KID:            cfg.SealerKID,
			},
		},
	}
	if err := saveReconcilerState(ctx, st, ten.UID, map[string]connectionLifecycleState{
		conn.ID: {ResourceUID: res.UID, Database: "app", Username: "mc_ro_previous"},
	}, 0); err != nil {
		t.Fatal(err)
	}
	r := NewReconciler(st, svc)
	r.openPublisher = func(context.Context, GovernanceConfig) (governancePublisher, error) { return pub, nil }
	result, err := r.SyncTenant(ctx, ten)
	if err != nil || result["status"] != "Succeeded" {
		t.Fatalf("result=%v err=%v", result, err)
	}
	wantUsername := ReadOnlyUsernameForConnection(conn.ID)
	if len(admin.ensured) != 1 || admin.ensured[0].username != wantUsername {
		t.Fatalf("ensured=%+v want %s", admin.ensured, wantUsername)
	}
	if len(admin.revoked) != 1 || admin.revoked[0].resourceUID != res.UID || admin.revoked[0].username != "mc_ro_previous" {
		t.Fatalf("revoked=%+v", admin.revoked)
	}
	state, _, err := loadReconcilerState(ctx, st, ten.UID)
	if err != nil {
		t.Fatal(err)
	}
	if len(state) != 1 || state[conn.ID].Username != wantUsername {
		t.Fatalf("state=%v", state)
	}
}

func TestReconcilerDisabledClearsGovernanceGrantsAndState(t *testing.T) {
	ctx := context.Background()
	lifecycleSetGovernanceDSN(t, "postgres://fake.invalid/db")
	st, ten, project, group, svc, admin, _ := lifecycleTestEnv(t)
	res := lifecycleTestResource(t, st, ten, project, group, "orders", "app")
	if err := saveReconcilerState(ctx, st, ten.UID, map[string]connectionLifecycleState{
		"mc-legacy": {ResourceUID: res.UID, Database: "app", Username: "mc_ro_legacy"},
	}, 0); err != nil {
		t.Fatal(err)
	}
	lifecycleTestConfig(t, st, ten, false)
	pub := &fakeGovernancePublisher{grantSubjects: []string{"sub-old-1", "sub-old-2"}}
	r := NewReconciler(st, svc)
	r.openPublisher = func(_ context.Context, cfg GovernanceConfig) (governancePublisher, error) {
		if cfg.DSN == "" {
			t.Fatal("expected governance DSN to be passed to publisher opener")
		}
		return pub, nil
	}
	result, err := r.SyncTenant(ctx, ten)
	if err != nil || result["status"] != "disabled" {
		t.Fatalf("result=%v err=%v", result, err)
	}
	if pub.applied == nil || len(pub.applied.Connections) != 0 || len(pub.applied.Grants) != 0 {
		t.Fatalf("disabled apply not empty: %+v", pub.applied)
	}
	if !pub.closed {
		t.Fatal("publisher not closed")
	}
	gotSubjects := strings.Join(pub.revokedSubjects, ",")
	for _, subject := range []string{"sub-old-1", "sub-old-2"} {
		if !strings.Contains(gotSubjects, subject) {
			t.Fatalf("sessions not revoked for %s: %v", subject, pub.revokedSubjects)
		}
	}
	if len(admin.revoked) != 1 || admin.revoked[0].resourceUID != res.UID || admin.revoked[0].username != "mc_ro_legacy" {
		t.Fatalf("revoked=%+v", admin.revoked)
	}
	state, _, err := loadReconcilerState(ctx, st, ten.UID)
	if err != nil || len(state) != 0 {
		t.Fatalf("state not cleared: %v err=%v", state, err)
	}
	// ReconcileAll must not count disabled tenants as synced or failed.
	synced, failed, errs := r.ReconcileAll(ctx, time.Now())
	if synced != 0 || failed != 0 || len(errs) != 0 {
		t.Fatalf("reconcile all synced=%d failed=%d errs=%v", synced, failed, errs)
	}
}

func TestReconcilerDisabledWithoutGovernanceRevokesAndClearsState(t *testing.T) {
	ctx := context.Background()
	lifecycleSetGovernanceDSN(t, "")
	st, ten, project, group, svc, admin, _ := lifecycleTestEnv(t)
	res := lifecycleTestResource(t, st, ten, project, group, "orders", "app")
	if err := saveReconcilerState(ctx, st, ten.UID, map[string]connectionLifecycleState{
		"mc-legacy": {ResourceUID: res.UID, Database: "app", Username: "mc_ro_legacy"},
	}, 0); err != nil {
		t.Fatal(err)
	}
	r := NewReconciler(st, svc)
	r.openPublisher = func(context.Context, GovernanceConfig) (governancePublisher, error) {
		t.Fatal("publisher must not be opened without governance DSN")
		return nil, nil
	}
	result, err := r.SyncTenant(ctx, ten)
	if err != nil || result["status"] != "not_configured" {
		t.Fatalf("result=%v err=%v", result, err)
	}
	if len(admin.revoked) != 1 || admin.revoked[0].username != "mc_ro_legacy" {
		t.Fatalf("revoked=%+v", admin.revoked)
	}
	state, _, err := loadReconcilerState(ctx, st, ten.UID)
	if err != nil || len(state) != 0 {
		t.Fatalf("state not cleared: %v err=%v", state, err)
	}
}

func TestReconcilerDisabledCleanupRetainsFailedEntriesForRetry(t *testing.T) {
	ctx := context.Background()
	lifecycleSetGovernanceDSN(t, "")
	st, ten, project, group, svc, admin, prov := lifecycleTestEnv(t)
	good := lifecycleTestResource(t, st, ten, project, group, "good", "app")
	bad := lifecycleTestResource(t, st, ten, project, group, "bad", "app")
	prov.adminErr[bad.UID] = errors.New("provider unavailable")
	if err := saveReconcilerState(ctx, st, ten.UID, map[string]connectionLifecycleState{
		"mc-good": {ResourceUID: good.UID, Database: "app", Username: "mc_ro_good"},
		"mc-bad":  {ResourceUID: bad.UID, Database: "app", Username: "mc_ro_bad"},
	}, 0); err != nil {
		t.Fatal(err)
	}
	r := NewReconciler(st, svc)
	result, err := r.SyncTenant(ctx, ten)
	if err != nil || result["status"] != "not_configured" {
		t.Fatalf("result=%v err=%v", result, err)
	}
	state, _, err := loadReconcilerState(ctx, st, ten.UID)
	if err != nil {
		t.Fatal(err)
	}
	if len(state) != 1 || state["mc-bad"].Username != "mc_ro_bad" {
		t.Fatalf("expected only failed entry retained, got %v", state)
	}
	delete(prov.adminErr, bad.UID)
	result, err = r.SyncTenant(ctx, ten)
	if err != nil || result["status"] != "not_configured" {
		t.Fatalf("retry result=%v err=%v", result, err)
	}
	state, _, err = loadReconcilerState(ctx, st, ten.UID)
	if err != nil || len(state) != 0 {
		t.Fatalf("state not cleared after retry: %v err=%v", state, err)
	}
	if len(admin.revoked) != 2 {
		t.Fatalf("expected both users revoked, got %+v", admin.revoked)
	}
}

func TestReconcilerDisabledClearsGovernanceEvenWithoutSealerKey(t *testing.T) {
	ctx := context.Background()
	lifecycleSetGovernanceDSN(t, "postgres://fake.invalid/db")
	st, ten, _, _, svc, _, _ := lifecycleTestEnv(t)
	// Disabled config with no sealer key: cleanup must still open governance and
	// apply an empty projection to remove stale grants.
	if _, _, err := SaveTenantConfig(ctx, st, ten.UID, TenantConfig{
		Enabled: false, StudioURL: "https://db.acme.home.lab", GovernanceSchema: "bridge",
	}, 0, "tester"); err != nil {
		t.Fatal(err)
	}
	pub := &fakeGovernancePublisher{grantSubjects: []string{"sub-old"}}
	r := NewReconciler(st, svc)
	r.openPublisher = func(_ context.Context, cfg GovernanceConfig) (governancePublisher, error) {
		if len(cfg.PublicKey) != 32 {
			t.Fatalf("cleanup publisher requires a 32-byte placeholder key, got %d", len(cfg.PublicKey))
		}
		return pub, nil
	}
	result, err := r.SyncTenant(ctx, ten)
	if err != nil || result["status"] != "disabled" {
		t.Fatalf("result=%v err=%v", result, err)
	}
	if pub.applied == nil || len(pub.applied.Connections) != 0 || len(pub.applied.Grants) != 0 {
		t.Fatalf("expected empty projection, got %+v", pub.applied)
	}
	if len(pub.revokedSubjects) != 1 || pub.revokedSubjects[0] != "sub-old" {
		t.Fatalf("revoked subjects=%v", pub.revokedSubjects)
	}
}

func TestReconcilerPersistsProvisionedStateWhenApplyFails(t *testing.T) {
	ctx := context.Background()
	lifecycleSetGovernanceDSN(t, "postgres://fake.invalid/db")
	st, ten, project, group, svc, admin, _ := lifecycleTestEnv(t)
	res := lifecycleTestResource(t, st, ten, project, group, "orders", "app")
	lifecycleTestConfig(t, st, ten, true)
	pub := &fakeGovernancePublisher{applyErr: errors.New("governance unavailable")}
	r := NewReconciler(st, svc)
	r.openPublisher = func(context.Context, GovernanceConfig) (governancePublisher, error) { return pub, nil }
	if _, err := r.SyncTenant(ctx, ten); err == nil {
		t.Fatal("expected governance apply failure")
	}
	if len(admin.ensured) != 1 {
		t.Fatalf("expected read-only user provisioning attempt, got %+v", admin.ensured)
	}
	state, _, err := loadReconcilerState(ctx, st, ten.UID)
	if err != nil {
		t.Fatal(err)
	}
	connID := ConnectionID(res.UID, "app")
	if got, ok := state[connID]; !ok || got.Username != ReadOnlyUsernameForConnection(connID) {
		t.Fatalf("provisioned user state not persisted before apply: %v", state)
	}
}

func TestReconcilerDisabledGovernanceFailureIsReported(t *testing.T) {
	ctx := context.Background()
	lifecycleSetGovernanceDSN(t, "postgres://fake.invalid/db")
	st, ten, _, _, svc, _, _ := lifecycleTestEnv(t)
	lifecycleTestConfig(t, st, ten, false)
	pub := &fakeGovernancePublisher{applyErr: errors.New("governance unavailable")}
	r := NewReconciler(st, svc)
	r.openPublisher = func(context.Context, GovernanceConfig) (governancePublisher, error) { return pub, nil }
	if _, err := r.SyncTenant(ctx, ten); err == nil {
		t.Fatal("expected disabled governance apply failure")
	}
}
