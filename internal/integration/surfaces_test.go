package integration

import (
	"bytes"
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
	"time"

	"github.com/philipota/minicloud/internal/audit"
	"github.com/philipota/minicloud/internal/auth"
	"github.com/philipota/minicloud/internal/bootstrap"
	"github.com/philipota/minicloud/internal/catalog"
	"github.com/philipota/minicloud/internal/cloudcompat"
	"github.com/philipota/minicloud/internal/credentials"
	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/mfa"
	"github.com/philipota/minicloud/internal/operations"
	"github.com/philipota/minicloud/internal/quota"
	"github.com/philipota/minicloud/internal/resources"
	"github.com/philipota/minicloud/internal/secrets"
	"github.com/philipota/minicloud/internal/server"
	"github.com/philipota/minicloud/internal/settings"
	"github.com/philipota/minicloud/internal/store"
	"github.com/philipota/minicloud/internal/transit"
	"github.com/philipota/minicloud/internal/vault"
)

func surfaceDo(t *testing.T, method, url, token string, body any, headers map[string]string) (int, []byte, http.Header) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, raw, res.Header
}

func decodeJSONMap(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode %q: %v", string(raw), err)
	}
	return out
}

func surfaceWaitOperation(t *testing.T, baseURL, token, uid string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		st, raw, _ := surfaceDoRaw(t, http.MethodGet, baseURL+"/api/v1/operations/"+uid, token, nil)
		if st == http.StatusOK {
			op := decodeJSONMap(t, raw)
			switch op["status"] {
			case "Succeeded", "Failed", "Canceled":
				return op
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("opération %s non terminale: status=%d body=%s", uid, st, string(raw))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// integrationBlobBackend is a minimal injectable ObjectBackend used to prove
// the mounted Cloud Blob REST surface works without a real MinIO deployment.
type integrationBlobBackend struct {
	mu         sync.Mutex
	counter    int
	containers map[string]map[string]any
	blobs      map[string]map[string][]byte
	meta       map[string]map[string]cloudcompat.BlobInfo
	now        time.Time
}

func newIntegrationBlobBackend() *integrationBlobBackend {
	return &integrationBlobBackend{
		containers: map[string]map[string]any{},
		blobs:      map[string]map[string][]byte{},
		meta:       map[string]map[string]cloudcompat.BlobInfo{},
		now:        time.Unix(1700000000, 0).UTC(),
	}
}

func (b *integrationBlobBackend) nextETag() string {
	b.counter++
	return fmt.Sprintf(`"etag%08d"`, b.counter)
}

func (b *integrationBlobBackend) CreateContainer(_ context.Context, name string, metadata map[string]string) (cloudcompat.ContainerInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.containers[name]; ok {
		return cloudcompat.ContainerInfo{}, cloudcompat.ErrContainerExists
	}
	b.containers[name] = map[string]any{}
	b.blobs[name] = map[string][]byte{}
	b.meta[name] = map[string]cloudcompat.BlobInfo{}
	return cloudcompat.ContainerInfo{Name: name, ETag: b.nextETag(), LastModified: b.now, Metadata: metadata}, nil
}

func (b *integrationBlobBackend) DeleteContainer(_ context.Context, name string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.containers[name]; !ok {
		return cloudcompat.ErrContainerNotFound
	}
	if len(b.blobs[name]) > 0 {
		return cloudcompat.ErrContainerNotEmpty
	}
	delete(b.containers, name)
	delete(b.blobs, name)
	delete(b.meta, name)
	return nil
}

func (b *integrationBlobBackend) GetContainer(_ context.Context, name string) (cloudcompat.ContainerInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.containers[name]; !ok {
		return cloudcompat.ContainerInfo{}, cloudcompat.ErrContainerNotFound
	}
	return cloudcompat.ContainerInfo{Name: name, ETag: `"container"`, LastModified: b.now}, nil
}

func (b *integrationBlobBackend) ListContainers(_ context.Context, opts cloudcompat.ListContainersOptions) (cloudcompat.ContainerPage, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	page := cloudcompat.ContainerPage{}
	for name := range b.containers {
		if opts.Prefix != "" && !strings.HasPrefix(name, opts.Prefix) {
			continue
		}
		page.Containers = append(page.Containers, cloudcompat.ContainerInfo{Name: name, ETag: `"container"`, LastModified: b.now})
	}
	return page, nil
}

func (b *integrationBlobBackend) PutBlob(_ context.Context, container, name string, data []byte, opts cloudcompat.PutBlobOptions) (cloudcompat.BlobInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.containers[container]; !ok {
		return cloudcompat.BlobInfo{}, cloudcompat.ErrContainerNotFound
	}
	info := cloudcompat.BlobInfo{
		Container: container, Name: name, Size: int64(len(data)), ETag: b.nextETag(),
		LastModified: b.now, Created: b.now, ContentType: opts.ContentType,
		Metadata: opts.Metadata, Tags: opts.Tags,
	}
	b.blobs[container][name] = append([]byte(nil), data...)
	b.meta[container][name] = info
	return info, nil
}

func (b *integrationBlobBackend) GetBlob(_ context.Context, container, name string, _ cloudcompat.GetBlobOptions) (cloudcompat.BlobResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.containers[container]; !ok {
		return cloudcompat.BlobResult{}, cloudcompat.ErrContainerNotFound
	}
	data, ok := b.blobs[container][name]
	if !ok {
		return cloudcompat.BlobResult{}, cloudcompat.ErrBlobNotFound
	}
	info := b.meta[container][name]
	return cloudcompat.BlobResult{Info: info, Data: append([]byte(nil), data...), TotalSize: int64(len(data))}, nil
}

func (b *integrationBlobBackend) GetBlobProperties(_ context.Context, container, name string) (cloudcompat.BlobInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	info, ok := b.meta[container][name]
	if !ok {
		return cloudcompat.BlobInfo{}, cloudcompat.ErrBlobNotFound
	}
	return info, nil
}

func (b *integrationBlobBackend) SetBlobProperties(_ context.Context, container, name string, opts cloudcompat.SetBlobPropertiesOptions) (cloudcompat.BlobInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	info, ok := b.meta[container][name]
	if !ok {
		return cloudcompat.BlobInfo{}, cloudcompat.ErrBlobNotFound
	}
	if opts.ContentType != nil {
		info.ContentType = *opts.ContentType
	}
	if opts.ReplaceMetadata {
		info.Metadata = opts.Metadata
	}
	if opts.ReplaceTags {
		info.Tags = opts.Tags
	}
	b.meta[container][name] = info
	return info, nil
}

func (b *integrationBlobBackend) DeleteBlob(_ context.Context, container, name string, _ cloudcompat.DeleteBlobOptions) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.blobs[container][name]; !ok {
		return cloudcompat.ErrBlobNotFound
	}
	delete(b.blobs[container], name)
	delete(b.meta[container], name)
	return nil
}

func (b *integrationBlobBackend) ListBlobs(_ context.Context, container string, opts cloudcompat.ListBlobsOptions) (cloudcompat.BlobPage, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.containers[container]; !ok {
		return cloudcompat.BlobPage{}, cloudcompat.ErrContainerNotFound
	}
	page := cloudcompat.BlobPage{}
	for name, info := range b.meta[container] {
		if opts.Prefix != "" && !strings.HasPrefix(name, opts.Prefix) {
			continue
		}
		page.Blobs = append(page.Blobs, info)
	}
	return page, nil
}

func TestBootstrapKeyVaultPersistentAndBlobInjectableBackend(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	res, err := bootstrap.Bootstrap(context.Background(), bootstrap.Options{StateDir: dir, ListenAddr: "127.0.0.1:0", PublicURL: "https://cloud.example"})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := bootstrap.OpenServer(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	status, setup := post(t, ts.URL+"/api/v1/setup", map[string]any{
		"token": res.SetupToken, "tenant": "acme", "adminSubject": "alice", "adminEmail": "alice@example.test",
	}, "")
	if status != 201 {
		t.Fatalf("setup=%d %v", status, setup)
	}
	sp := setup["servicePrincipal"].(map[string]any)
	status, tok := post(t, ts.URL+"/api/v1/auth/token", map[string]string{
		"clientId": sp["clientId"].(string), "clientSecret": sp["clientSecret"].(string),
	}, "")
	if status != 200 {
		t.Fatalf("token=%d %v", status, tok)
	}
	access := tok["access_token"].(string)

	// Persistent Cloud Key Vault data plane behind auth/RBAC.
	const secretValue = "workshop-persistent-secret-9f31"
	st, raw, _ := surfaceDo(t, http.MethodPut, ts.URL+"/api/v1/keyvault/orders/secrets/db-pass?api-version=7.4", access, map[string]any{
		"value": secretValue, "contentType": "text/plain", "tags": map[string]string{"env": "test"},
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("keyvault put=%d body=%s", st, raw)
	}
	st, raw, _ = surfaceDo(t, http.MethodGet, ts.URL+"/api/v1/keyvault/orders/secrets/db-pass?api-version=7.4", access, nil, nil)
	if st != http.StatusOK || decodeJSONMap(t, raw)["value"] != secretValue {
		t.Fatalf("keyvault get=%d body=%s", st, raw)
	}

	// Injectable Cloud Blob backend: container + blob write/read/list through
	// the mounted /api/v1/storage/objects prefix.
	backend := newIntegrationBlobBackend()
	srv.SetBlobBackend(backend)
	st, raw, _ = surfaceDo(t, http.MethodPut, ts.URL+"/api/v1/storage/objects/media?restype=container", access, nil, map[string]string{
		"x-ms-version": "2021-12-02",
	})
	if st != http.StatusCreated {
		t.Fatalf("blob create container=%d body=%s", st, raw)
	}
	const blobBody = "hello-from-injected-blob-backend"
	// PutBlob body is raw bytes, so send it through a dedicated request.
	req, err := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/storage/objects/media/folder/hello.txt", strings.NewReader(blobBody))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("x-ms-version", "2021-12-02")
	req.Header.Set("x-ms-blob-type", "BlockBlob")
	req.Header.Set("Content-Type", "text/plain")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("blob put status=%d", resp.StatusCode)
	}
	st, raw, _ = surfaceDo(t, http.MethodGet, ts.URL+"/api/v1/storage/objects/media/folder/hello.txt", access, nil, map[string]string{"x-ms-version": "2021-12-02"})
	if st != http.StatusOK || string(raw) != blobBody {
		t.Fatalf("blob get=%d body=%q", st, raw)
	}
	st, raw, _ = surfaceDo(t, http.MethodGet, ts.URL+"/api/v1/storage/objects/media?restype=container&comp=list", access, nil, map[string]string{"x-ms-version": "2021-12-02"})
	if st != http.StatusOK || !strings.Contains(string(raw), "folder/hello.txt") {
		t.Fatalf("blob list=%d body=%s", st, raw)
	}

	// Restart the server on the same state dir: Key Vault data persists; the
	// injected blob backend is reattached explicitly for the new instance.
	ts.Close()
	srv.Close()
	srv2, err := bootstrap.OpenServer(context.Background(), dir)
	if err != nil {
		t.Fatalf("reopen server: %v", err)
	}
	ts2 := httptest.NewServer(srv2.Handler())
	t.Cleanup(ts2.Close)
	t.Cleanup(srv2.Close)
	srv2.SetBlobBackend(backend)
	st, raw, _ = surfaceDo(t, http.MethodGet, ts2.URL+"/api/v1/keyvault/orders/secrets/db-pass?api-version=7.4", access, nil, nil)
	if st != http.StatusOK || decodeJSONMap(t, raw)["value"] != secretValue {
		t.Fatalf("keyvault get after restart=%d body=%s", st, raw)
	}
	st, raw, _ = surfaceDo(t, http.MethodGet, ts2.URL+"/api/v1/storage/objects/media/folder/hello.txt", access, nil, map[string]string{"x-ms-version": "2021-12-02"})
	if st != http.StatusOK || string(raw) != blobBody {
		t.Fatalf("blob get after restart=%d body=%q", st, raw)
	}
}

type integrationDBAdmin struct {
	mu      sync.Mutex
	users   map[string]string
	applied int
	revoked int
}

func (a *integrationDBAdmin) ApplyPassword(_ context.Context, username, password string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.applied++
	if a.users == nil {
		a.users = map[string]string{}
	}
	a.users[username] = password
	return nil
}

func (a *integrationDBAdmin) RevokeUser(_ context.Context, username string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.revoked++
	delete(a.users, username)
	return nil
}

func (a *integrationDBAdmin) snapshot() (applied, revoked int, users map[string]string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	users = map[string]string{}
	for k, v := range a.users {
		users[k] = v
	}
	return a.applied, a.revoked, users
}

type integrationDBProvider struct {
	admin *integrationDBAdmin
}

func (p *integrationDBProvider) PlanUpdate(current, desired domain.Resource) (resources.UpdateDecision, error) {
	return resources.UpdateDecision{InPlace: true}, nil
}

func (p *integrationDBProvider) Apply(_ context.Context, _ domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) {
	return domain.ResourceStatus{ProvisioningState: domain.ProvisioningSucceeded, Health: "Healthy"},
		map[string]any{"host": "127.0.0.1", "port": 5432, "username": "app"}, nil, nil
}

func (p *integrationDBProvider) CredentialDatabaseAdmin(context.Context, domain.Resource) (credentials.DatabaseAdmin, error) {
	if p.admin == nil {
		return nil, credentials.ErrDatabaseAdminUnavailable
	}
	return p.admin, nil
}

func TestDatabaseCredentialLeasesWithFakeDBIntegration(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open("file:" + filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	key, err := secrets.LoadOrCreateKey(filepath.Join(dir, "secrets.key"))
	if err != nil {
		t.Fatal(err)
	}
	secSvc, err := secrets.NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	vaultSvc, err := vault.NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	transitSvc, err := transit.NewService(st, key)
	if err != nil {
		t.Fatal(err)
	}
	mfaSvc := mfa.NewService(st, secSvc)
	setSvc := settings.NewService(st, secSvc)
	auditLogger := audit.NewLogger(st)
	ops := operations.NewManager(st, auditLogger)
	cat := catalog.NewRegistry()
	if err := cat.Register(catalog.ResourceType{
		Provider: "db", Kind: "postgresql", Name: "PostgreSQL", Description: "PostgreSQL",
		Service: "sql", ServiceVersion: "v1", Versions: []string{"v1"},
		SpecSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"storageGb":{"type":"integer"}}}`),
		Plans:      []catalog.Plan{{Name: "small", CPUMillicores: 250, MemoryMB: 256, StorageGB: 10}},
	}); err != nil {
		t.Fatal(err)
	}
	admin := &integrationDBAdmin{}
	rsvc := resources.NewService(st, cat, ops, auditLogger, quota.NewService(st))
	rsvc.RegisterProvider("db", "postgresql", &integrationDBProvider{admin: admin})
	tokSvc := auth.NewTokenService(st)
	srv, err := server.New(server.Config{StateDir: dir}, server.Deps{
		Store: st, Settings: setSvc, Secrets: secSvc, Vault: vaultSvc, Transit: transitSvc,
		MFA: mfaSvc, Audit: auditLogger, Auth: &auth.Chain{Tokens: tokSvc}, Tokens: tokSvc,
		Catalog: cat, Quota: quota.NewService(st), Ops: ops, Resources: rsvc,
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	t.Cleanup(srv.Close)

	tenantUID, err := domain.NewUID()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTenant(ctx, domain.Tenant{UID: tenantUID, Name: "acme"}); err != nil {
		t.Fatal(err)
	}
	owner, err := st.UpsertUserBySubject(ctx, tenantUID, "owner", "owner@example.test", "Owner", nil)
	if err != nil {
		t.Fatal(err)
	}
	assignmentUID, err := domain.NewUID()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateRoleAssignment(ctx, domain.RoleAssignment{
		UID: assignmentUID, PrincipalUID: owner.UID, Role: "owner",
		ScopeType: "tenant", ScopeUID: tenantUID, TenantUID: tenantUID,
	}); err != nil {
		t.Fatal(err)
	}
	token, _, err := tokSvc.Generate(ctx, owner.UID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	st2, body, _ := surfaceDoRaw(t, http.MethodPost, ts.URL+"/api/v1/tenants/acme/projects", token, map[string]string{"name": "prod"})
	if st2 != 201 {
		t.Fatalf("project=%d %s", st2, body)
	}
	st2, body, _ = surfaceDoRaw(t, http.MethodPost, ts.URL+"/api/v1/tenants/acme/projects/prod/resourceGroups", token, map[string]string{"name": "data"})
	if st2 != 201 {
		t.Fatalf("group=%d %s", st2, body)
	}
	resPath := "/api/v1/tenants/acme/projects/prod/resourceGroups/data/providers/db/postgresql/orders"
	st2, body, _ = surfaceDoRaw(t, http.MethodPut, ts.URL+resPath, token, map[string]any{"plan": "small", "spec": map[string]any{"storageGb": 10}})
	if st2 != 202 {
		t.Fatalf("resource put=%d %s", st2, body)
	}
	op := decodeJSONMap(t, body)["operation"].(map[string]any)
	st2, body, _ = surfaceDoRaw(t, http.MethodPost, ts.URL+"/api/v1/operations/"+op["uid"].(string)+"/run", token, nil)
	if st2 != http.StatusAccepted {
		t.Fatalf("run operation=%d %s", st2, body)
	}
	if opOut := surfaceWaitOperation(t, ts.URL, token, op["uid"].(string)); opOut["status"] != "Succeeded" {
		t.Fatalf("run operation terminal=%v", opOut)
	}

	st2, raw, _ := surfaceDo(t, http.MethodPost, ts.URL+resPath+"/credentials:issue", token, map[string]any{"user": "app", "ttlSeconds": 600}, nil)
	if st2 != 201 {
		t.Fatalf("issue=%d %s", st2, raw)
	}
	issued := decodeJSONMap(t, raw)
	password, _ := issued["password"].(string)
	lease, _ := issued["lease"].(map[string]any)
	if password == "" || lease == nil || lease["status"] != "active" {
		t.Fatalf("issued=%v", issued)
	}
	leaseUID, _ := lease["uid"].(string)
	applied, _, users := admin.snapshot()
	if applied != 1 || users["app"] != password {
		t.Fatalf("fake DB did not receive password: applied=%d users=%v", applied, users)
	}
	st2, raw, _ = surfaceDo(t, http.MethodGet, ts.URL+resPath+"/credentials", token, nil, nil)
	if st2 != 200 || strings.Contains(string(raw), password) {
		t.Fatalf("list=%d body=%s", st2, raw)
	}
	st2, raw, _ = surfaceDo(t, http.MethodDelete, ts.URL+resPath+"/credentials/"+leaseUID, token, nil, nil)
	if st2 != 204 {
		t.Fatalf("revoke=%d body=%s", st2, raw)
	}
	_, revoked, users := admin.snapshot()
	if revoked != 1 || len(users) != 0 {
		t.Fatalf("fake DB user not revoked: revoked=%d users=%v", revoked, users)
	}
	st2, raw, _ = surfaceDo(t, http.MethodGet, ts.URL+"/api/v1/tenants/acme/projects/prod/audit", token, nil, nil)
	if st2 != 200 || strings.Contains(string(raw), password) {
		t.Fatalf("audit leaked password or failed: %d %s", st2, raw)
	}
}

func surfaceDoRaw(t *testing.T, method, url, token string, body any) (int, []byte, http.Header) {
	t.Helper()
	return surfaceDo(t, method, url, token, body, nil)
}
