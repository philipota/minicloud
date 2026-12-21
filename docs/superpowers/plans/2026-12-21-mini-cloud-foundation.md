# Mini Cloud Foundation Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the Phase 1 Go foundation of the generic mini-cloud control plane: domain model, SQLite state, settings, identity/service principals, RBAC, secrets, audit, operations, catalog/resource service with a fake provider, generic REST/OpenAPI API, and `cloudctl bootstrap`.

**Architecture:** A single Go module under `cloud/` containing `cloudd` (API + embedded portal placeholder + controller entrypoint), `cloudctl` (bootstrap/CLI), and internal packages. SQLite (pure Go, WAL) is the local source of truth; settings are versioned, schema-validated and audited; all clients use the same generic REST API and RBAC. Service providers/runtime and portal are implemented in later plans behind interfaces defined here.

**Tech Stack:** Go 1.27, Huma v2 (`github.com/danielgtaylor/huma/v2 v2.41.0`, `humago`), pure-Go SQLite (`modernc.org/sqlite`), JSON Schema (`github.com/santhosh-tekuri/jsonschema/v6`), go-oidc v3, `golang.org/x/oauth2`, `golang.org/x/crypto` (argon2), UUIDv7 IDs (`github.com/google/uuid`).

**Spec:** `docs/superpowers/specs/2026-12-21-mini-cloud-design.md`

## Global Constraints

- All internal tooling is Go; no Python/Node at runtime. Portal is a later SvelteKit static bundle embedded in Go.
- Module path: `github.com/philipota/arp-homelab/cloud`; project root `cloud/`.
- Go 1.27; tests run with `cd cloud && go test ./...`.
- No external daemon required for control plane: SQLite WAL + embedded migrations (`go:embed`), single-node Unix layout.
- State layout: `/var/lib/miniazure/{state.db,secrets.key,resources/,backups/}` with state/master key `0600`, dirs `0700`; paths configurable only for bootstrap/tests.
- API base `/api/v1`, OpenAPI 3.1, error envelope `{"error":{"code","message","fields","requestId"}}`, ETag/If-Match optimistic concurrency, async mutations return `202` + `Location: /api/v1/operations/{id}`.
- Everything functional is configurable via API/portal; no feature config file after bootstrap.
- Generic API: no tool/provider-specific endpoints or fields; all clients use same routes/RBAC/audit.
- Secret values are write-only: never in list/get responses, logs, operations or audit; reveal requires `secrets/reveal` and is audited without value.
- Tenant-scoped canonical paths; opaque immutable typed UUIDv7 IDs; names unique only within parent.
- Built-in roles: `owner`, `contributor`, `operator`, `reader`; scopes: `tenant`, `project`, `resource_group`, `resource`; deny by default.
- Settings sections: `identity`, `tls`, `ingress`, `backup`, `retention`, `quotas`, `notifications`, `security`, `runtime`.
- No secret material in Git; `scripts/scan-secrets.sh .` must pass.

## Review Focus

- Two tenants use the same project/resource-group/resource names; a principal must never read or mutate the other tenant's data, and canonical IDs/paths must remain tenant-scoped.
- A desired-state update arrives while an operation is running; stale operations must not overwrite newer desired state or status, and the latest generation must be reconciled/queued.
- A `CanNotDelete` lock blocks resource deletion and a `ReadOnly` lock blocks updates; lock removal itself requires the right permission and is audited.
- A secret value created via settings/resource secret API never appears in list/get/operation/audit responses; reveal without permission fails 403, authorized reveal returns the value and writes an audit entry without it.
- Stale `If-Match` and replayed `Idempotency-Key` mutations return conflict/replay semantics rather than applying the mutation twice.

---

## Roadmap (separate plans)

- **This plan** — Phase 1 foundation (`cloud/`).
- Next plans: `mini-cloud-runtime-providers`, `mini-cloud-portal`, `mini-cloud-opentofu`, `mini-cloud-ops-bootstrap`.

---

### Task 1: Go module, binaries and test harness

**Files:**
- Create: `cloud/go.mod`, `cloud/cmd/cloudd/main.go`, `cloud/cmd/cloudctl/main.go`
- Create: `cloud/internal/version/version.go`, `cloud/internal/version/version_test.go`
- Create: `cloud/.gitignore` (ignore `dist/`, `*.db`, `*.key`)

**Interfaces:**
- Consumes: none.
- Produces: module `github.com/philipota/arp-homelab/cloud`; `version.Version = "0.1.0-dev"`; `cloudd --version` and `cloudctl --version` print version and exit 0.

- [ ] **Step 1: Write the failing version test**

```go
// cloud/internal/version/version_test.go
package version

import "testing"

func TestVersionIsNonEmpty(t *testing.T) {
	if Version == "" {
		t.Fatal("Version must be set")
	}
}
```

- [ ] **Step 2: Create module and run test to verify failure**

```bash
cd cloud && go test ./internal/version
```
Expected: FAIL (package/files missing).

- [ ] **Step 3: Create `go.mod`, version package and command stubs**

`go.mod` module `github.com/philipota/arp-homelab/cloud`, `go 1.27`. Add dependencies as tasks need them; initially stdlib only. `cmd/cloudd/main.go` and `cmd/cloudctl/main.go` handle `--version` and otherwise exit 2 with `"not implemented"` (later tasks replace behavior).

- [ ] **Step 4: Run tests and build commands**

```bash
cd cloud && go test ./... && go build ./cmd/cloudd ./cmd/cloudctl
```
Expected: PASS, both binaries build.

- [ ] **Step 5: Commit**

```bash
git add cloud && git commit -m "chore(cloud): scaffold Go module and binaries"
```

---

### Task 2: Domain entities, IDs, canonical paths and state

**Files:**
- Create: `cloud/internal/domain/id.go`, `cloud/internal/domain/model.go`, `cloud/internal/domain/id_test.go`, `cloud/internal/domain/model_test.go`

**Interfaces:**
- Consumes: none.
- Produces:
```go
type ScopeType string // "tenant", "project", "resource_group", "resource"
const ScopeTenant ScopeType = "tenant" // etc.
type UID string
func NewUID(prefix string) (string, error) // prefix + "_" + canonical UUIDv7 (RFC 9562)
func ValidName(s string) bool // ^[a-z0-9][a-z0-9-]{1,62}$ (lowercase, 2..63, no trailing '-')
func CanonicalResourceID(tenant, project, group, provider, typ, name string) string // "t/p/g/provider/type/name"
type Tenant struct{ UID, Name string; CreatedAt, UpdatedAt time.Time }
type Project struct{ UID, TenantUID, Name string; ... }
type ResourceGroup struct{ UID, ProjectUID, Name string; ... }
type Resource struct {
 UID string `json:"uid"`; ID string `json:"id"`; Name string `json:"name"`;
 Provider string `json:"provider"`; Type string `json:"type"`; APIVersion string `json:"apiVersion"`;
 Tenant, Project, ResourceGroup, Location, Plan string; Tags map[string]string `json:"tags"`;
 Spec json.RawMessage `json:"spec"`; Generation int64 `json:"generation"`;
 Status ResourceStatus `json:"status"`; Outputs map[string]any `json:"outputs"`;
 SecretRefs map[string]string `json:"secretRefs"`; ETag string `json:"etag"`;
 CreatedAt, UpdatedAt time.Time `json:"createdAt","updatedAt"`
}
type ResourceStatus struct{ ProvisioningState string; ObservedGeneration int64; Conditions []Condition; Health string; Usage map[string]float64 }
type Condition struct{ Type, Status, Reason, Message string; LastTransition time.Time }
const (ProvisioningPending = "Pending"; ProvisioningCreating = "Creating"; ProvisioningSucceeded = "Succeeded"; ProvisioningUpdating = "Updating"; ProvisioningDeleting = "Deleting"; ProvisioningFailed = "Failed"; ProvisioningCanceled = "Canceled")
type Operation struct{ UID string; TargetUID, TargetKind, TargetID string; Kind string; Status string; TargetGeneration int64; Progress int; Error string; Actor string; RequestID string; IdempotencyKey string; StartedAt, FinishedAt *time.Time }
const (OpPending="Pending"; OpRunning="Running"; OpSucceeded="Succeeded"; OpFailed="Failed"; OpCanceled="Canceled")
type ResourceLock struct{ UID, ScopeType, ScopeUID, Name, Kind string } // Kind: CanNotDelete, ReadOnly
type RoleDefinition struct{ Name string; Permissions []string; BuiltIn bool }
type RoleAssignment struct{ UID, PrincipalUID, Role, ScopeType, ScopeUID string }
type Principal struct{ UID, Kind, TenantUID, Subject, Email, Name string; Groups []string; SecretHash string; Disabled bool } // Kind: user|group|service_principal
type Token struct{ UID, PrincipalUID, TokenHash string; ExpiresAt time.Time; RevokedAt *time.Time; LastUsedAt *time.Time }
type AuditEvent struct{ UID, TenantUID, ActorUID, Action, TargetUID, TargetKind, Result, RequestID, SourceIP string; Details map[string]any; CreatedAt time.Time }
type Setting struct{ Section string; Version int64; Value json.RawMessage; UpdatedBy string; UpdatedAt time.Time }
type Secret struct{ UID, TenantUID, Ref, ScopeUID string; Version int; Ciphertext []byte; Nonce []byte; CreatedAt time.Time }
```
- `domain.ValidateScope(scopeType string, uid string) error` checks known types.

- [ ] **Step 1: Write failing ID/name/canonical-path tests**

Tests assert: `NewUID("tnt")` has prefix `tnt_` and length 30, two calls differ; `ValidName` accepts `prod`, `db-1`; rejects `Prod`, `-x`, `a`, trailing `-`, `a/b`; `CanonicalResourceID("acme","prod","data","db","postgresql","orders") == "acme/prod/data/db/postgresql/orders"`; resource JSON marshals `uid`/`apiVersion`/`secretRefs` and never contains a `Secrets` field.

- [ ] **Step 2: Run tests (FAIL), implement domain package, rerun (PASS)**

```bash
cd cloud && go test ./internal/domain -v
```

- [ ] **Step 3: Commit**

```bash
git add cloud/internal/domain && git commit -m "feat(cloud): add domain model and canonical identifiers"
```

---

### Task 3: SQLite store infrastructure and organization hierarchy

**Files:**
- Create: `cloud/internal/store/store.go`, `cloud/internal/store/migrations.go`, `cloud/internal/store/migrations/0001_org.sql`, `cloud/internal/store/org.go`, `cloud/internal/store/org_test.go`

**Interfaces:**
- Consumes: `domain.Tenant`, `domain.Project`, `domain.ResourceGroup`, `domain.NewUID`, `domain.ValidName`.
- Produces:
```go
func Open(dsn string) (*Store, error) // sqlite modernc, PRAGMA foreign_keys=ON, journal_mode=WAL, busy_timeout
func (s *Store) Migrate(ctx context.Context) error // applies embedded migrations idempotently (schema_migrations table)
func (s *Store) Close() error
func (s *Store) CreateTenant(ctx context.Context, t domain.Tenant) error
func (s *Store) GetTenant(ctx context.Context, ref string) (domain.Tenant, error) // ref = uid or name
func (s *Store) ListTenants(ctx context.Context) ([]domain.Tenant, error)
func (s *Store) CreateProject(ctx context.Context, p domain.Project) error
func (s *Store) GetProject(ctx context.Context, tenantUID, ref string) (domain.Project, error)
func (s *Store) ListProjects(ctx context.Context, tenantUID string) ([]domain.Project, error)
func (s *Store) CreateResourceGroup(ctx context.Context, g domain.ResourceGroup) error
func (s *Store) GetResourceGroup(ctx context.Context, projectUID, ref string) (domain.ResourceGroup, error)
func (s *Store) ListResourceGroups(ctx context.Context, projectUID string) ([]domain.ResourceGroup, error)
var ErrNotFound = errors.New("not found"); var ErrConflict = errors.New("conflict")
```
- Schema: tenants, projects, resource_groups; unique `(tenant_uid,name)` for projects, `(project_uid,name)` for resource groups; FK cascade; timestamps UTC RFC3339.

- [ ] **Step 1: Write failing store tests**

Tests use `Open("file:"+t.TempDir()+"/state.db")`; assert migrate twice succeeds; create two tenants both with project `prod` succeeds; duplicate name in same tenant returns `ErrConflict`; unknown parent/FK fails; `GetProject` by UID and name; cross-tenant lookup with wrong tenant UID returns `ErrNotFound`; closed/foreign-key settings enabled (`PRAGMA foreign_keys` returns 1).

- [ ] **Step 2: Run tests (FAIL), implement migrations/store/org methods, rerun (PASS)**

```bash
cd cloud && go get modernc.org/sqlite && go test ./internal/store -v
```

- [ ] **Step 3: Commit**

```bash
git add cloud/go.mod cloud/go.sum cloud/internal/store && git commit -m "feat(cloud): add SQLite store and organization hierarchy"
```

---

### Task 4: Store for resources, operations, locks and audit

**Files:**
- Create: `cloud/internal/store/migrations/0002_resources.sql`, `cloud/internal/store/resources.go`, `cloud/internal/store/operations.go`, `cloud/internal/store/audit.go`, `cloud/internal/store/resources_test.go`

**Interfaces:**
- Consumes: store from Task 3, `domain.Resource`, `domain.Operation`, `domain.ResourceLock`, `domain.AuditEvent`.
- Produces:
```go
func (s *Store) CreateResource(ctx context.Context, r domain.Resource) error
func (s *Store) GetResource(ctx context.Context, uid string) (domain.Resource, error)
func (s *Store) GetResourceByPath(ctx context.Context, tenant, project, group, provider, typ, name string) (domain.Resource, error)
func (s *Store) ListResources(ctx context.Context, tenantUID, projectUID, groupUID string) ([]domain.Resource, error)
func (s *Store) UpdateResourceDesired(ctx context.Context, uid string, spec json.RawMessage, plan string, tags map[string]string, expectGeneration int64) (domain.Resource, error)
func (s *Store) UpdateResourceObserved(ctx context.Context, uid string, generation int64, status domain.ResourceStatus, outputs map[string]any, secretRefs map[string]string) (domain.Resource, error) // no-op if generation < current; error if stale? returns ErrStaleGeneration
func (s *Store) DeleteResource(ctx context.Context, uid string) error
func (s *Store) CreateOperation(ctx context.Context, op domain.Operation) error
func (s *Store) GetOperation(ctx context.Context, uid string) (domain.Operation, error)
func (s *Store) ListOperations(ctx context.Context, projectUID string) ([]domain.Operation, error)
func (s *Store) UpdateOperationStatus(ctx context.Context, uid, status string, progress int, errText string) error
func (s *Store) CreateLock(ctx context.Context, l domain.ResourceLock) error
func (s *Store) ListLocksFor(ctx context.Context, scopeType, scopeUID string) ([]domain.ResourceLock, error)
func (s *Store) DeleteLock(ctx context.Context, scopeType, scopeUID, name string) error
func (s *Store) AppendAudit(ctx context.Context, e domain.AuditEvent) error
func (s *Store) ListAudit(ctx context.Context, tenantUID, projectUID string, limit int) ([]domain.AuditEvent, error)
var ErrStaleGeneration = errors.New("stale generation")
```
- Schema stores spec/outputs/secret_refs/tags as JSON, state columns, unique canonical path `(tenant_uid, project_uid, resource_group_uid, provider, type, name)`, namespace/resource dir path reserved in `runtime_ref`, audit append-only table, locks unique `(scope_type,scope_uid,name)`.

- [ ] **Step 1: Write failing tests**

Assert: resource unique path per tenant (same names in two tenants allowed); `UpdateResourceDesired` increments generation and ETag; `UpdateResourceObserved` with old generation returns `ErrStaleGeneration` and does not alter status; operation CRUD/status transitions; lock uniqueness/delete; `ListResources` scoped by project/group returns only tenant's rows; audit append/list order and tenant filter; audit JSON never contains a field named `secret`.

- [ ] **Step 2: Run tests (FAIL), implement, rerun (PASS)**

```bash
cd cloud && go test ./internal/store -v
```

- [ ] **Step 3: Commit**

```bash
git add cloud/internal/store && git commit -m "feat(cloud): add resource, operation, lock and audit persistence"
```

---

### Task 5: Store for identity, RBAC, settings and secrets

**Files:**
- Create: `cloud/internal/store/migrations/0003_identity_settings.sql`, `cloud/internal/store/identity.go`, `cloud/internal/store/settings.go`, `cloud/internal/store/secrets.go`, `cloud/internal/store/identity_test.go`

**Interfaces:**
- Consumes: store from Tasks 3–4, `domain.Principal`, `domain.Token`, `domain.RoleAssignment`, `domain.Setting`, `domain.Secret`.
- Produces:
```go
func (s *Store) UpsertUserBySubject(ctx context.Context, tenantUID, subject, email, name string, groups []string) (domain.Principal, error)
func (s *Store) GetPrincipal(ctx context.Context, uid string) (domain.Principal, error)
func (s *Store) GetPrincipalBySubject(ctx context.Context, tenantUID, subject string) (domain.Principal, error)
func (s *Store) ListPrincipals(ctx context.Context, tenantUID string) ([]domain.Principal, error)
func (s *Store) CreateServicePrincipal(ctx context.Context, p domain.Principal) error
func (s *Store) UpdatePrincipalSecretHash(ctx context.Context, uid, hash string) error
func (s *Store) ListRoleAssignmentsFor(ctx context.Context, principalUID string) ([]domain.RoleAssignment, error)
func (s *Store) ListRoleAssignments(ctx context.Context, tenantUID string) ([]domain.RoleAssignment, error)
func (s *Store) CreateRoleAssignment(ctx context.Context, a domain.RoleAssignment) error
func (s *Store) DeleteRoleAssignment(ctx context.Context, uid string) error
func (s *Store) CreateToken(ctx context.Context, t domain.Token) error
func (s *Store) GetTokenByHash(ctx context.Context, hash string) (domain.Token, error)
func (s *Store) RevokeToken(ctx context.Context, uid string) error
func (s *Store) TouchToken(ctx context.Context, uid string) error
func (s *Store) GetSetting(ctx context.Context, section string) (domain.Setting, error)
func (s *Store) SavedSetting(ctx context.Context, st domain.Setting) error
func (s *Store) CreateSecret(ctx context.Context, sec domain.Secret) error
func (s *Store) GetSecret(ctx context.Context, ref string) (domain.Secret, error)
func (s *Store) RotateSecret(ctx context.Context, ref string, ciphertext, nonce []byte) (domain.Secret, error)
```
- Uniqueness: principals `(tenant_uid, kind, subject)` where subject non-empty; service principal `(tenant_uid, name)`; role assignments unique `(principal_uid, role, scope_type, scope_uid)`; secrets unique `(tenant_uid, ref)`.

- [ ] **Step 1: Write failing tests**

Tests assert user upsert idempotent by subject, service principal duplicate conflict, role assignment uniqueness/delete, token lookup/revoke/touch, setting save/get with version increment, secret create/get/rotate increments version and stores ciphertext bytes unchanged.

- [ ] **Step 2: Run tests (FAIL), implement, rerun (PASS)**

```bash
cd cloud && go test ./internal/store -v
```

- [ ] **Step 3: Commit**

```bash
git add cloud/internal/store && git commit -m "feat(cloud): add identity, RBAC, settings and secrets persistence"
```

---

### Task 6: RBAC engine

**Files:**
- Create: `cloud/internal/rbac/rbac.go`, `cloud/internal/rbac/rbac_test.go`

**Interfaces:**
- Consumes: `domain.RoleAssignment`, `domain.ScopeType`, principal/groups.
- Produces:
```go
type Action string
const (ActionResourcesRead Action = "resources/read"; ActionResourcesWrite = "resources/write"; ActionResourcesDelete = "resources/delete"; ActionResourcesAction = "resources/action"; ActionSecretsReveal = "secrets/reveal"; ActionLocksManage = "locks/manage"; ActionRBACManage = "rbac/manage"; ActionAuditRead = "audit/read"; ActionProjectsManage = "projects/manage"; ActionServicePrincipalsManage = "serviceprincipals/manage"; ActionQuotasRead = "quotas/read"; ActionSettingsRead = "settings/read"; ActionSettingsManage = "settings/manage"; ActionProvidersManage = "providers/manage"; ActionBackupsManage = "backups/manage")
type Scope struct{ Type domain.ScopeType; TenantUID, ProjectUID, ResourceGroupUID, ResourceUID string }
var BuiltInRoles map[string][]Action // owner: all; contributor: resources read/write/delete/action, secrets/reveal, locks/manage, audit/read, quotas/read, settings/read; operator: resources read/action, quotas/read, settings/read, backups/manage; reader: resources read, quotas/read, settings/read, audit/read
func Authorize(assignments []domain.RoleAssignment, groups []string, action Action, target Scope) bool
func InheritedScopes(target Scope) []Scope // resource -> resource_group -> project -> tenant, child first
func ValidRole(role string) bool
func PermissionForAction(action Action) bool // true if known action
```

- [ ] **Step 1: Write failing matrix tests**

Tests: owner can all actions at tenant; reader cannot write/delete/reveal/settings-manage; assignment at tenant grants on descendant project/resource; assignment at project does NOT grant on sibling project or tenant; operator can action/backups but not write; group assignment (`principal_uid` matching group name via `groups`) honored; unknown role denied; all actions enumerated in `AllActions`.

- [ ] **Step 2: Run tests (FAIL), implement, rerun (PASS)**

```bash
cd cloud && go test ./internal/rbac -v
```

- [ ] **Step 3: Commit**

```bash
git add cloud/internal/rbac && git commit -m "feat(cloud): add hierarchical RBAC engine"
```

---

### Task 7: Secrets crypto service

**Files:**
- Create: `cloud/internal/secrets/secrets.go`, `cloud/internal/secrets/secrets_test.go`

**Interfaces:**
- Consumes: store secret methods from Task 5.
- Produces:
```go
type Service struct { store *store.Store; key [32]byte }
func LoadOrCreateKey(path string) ([]byte, error) // 32 random bytes (crypto/rand), atomic write 0600, reject world-readable
func NewService(st *store.Store, masterKey []byte) (*Service, error) // key must be 32 bytes
func (s *Service) Put(ctx context.Context, tenantUID, scopeUID, ref string, plaintext []byte) (domain.Secret, error)
func (s *Service) Reveal(ctx context.Context, tenantUID, ref string) ([]byte, error)
func (s *Service) Rotate(ctx context.Context, tenantUID, ref string, plaintext []byte) (domain.Secret, error)
```
- AES-256-GCM with random 12-byte nonce; ref format `secret://<scope>/<name>` or plain relative name; store only ciphertext+nonce; reveal authenticates and rejects wrong tenant; no plaintext logging.

- [ ] **Step 1: Write failing tests**

Tests: key file created `0600`, existing key reused, wrong length rejected; Put/Reveal round-trip; wrong tenant reveal fails; ciphertext changes on Rotate and Reveal returns new value; tampered ciphertext fails authentication; `fmt.Sprint(service)`/errors never contain plaintext.

- [ ] **Step 2: Run tests (FAIL), implement, rerun (PASS)**

```bash
cd cloud && go test ./internal/secrets -v
```

- [ ] **Step 3: Commit**

```bash
git add cloud/internal/secrets && git commit -m "feat(cloud): add AES-GCM secret storage service"
```

---

### Task 8: Settings service with schema validation, dry-run and versioning

**Files:**
- Create: `cloud/internal/settings/service.go`, `cloud/internal/settings/schemas.go`, `cloud/internal/settings/service_test.go`

**Interfaces:**
- Consumes: `store.Store` settings methods, secrets service (for write-only secret fields? v1 store settings values in JSON with secret fields rejected from normal get; settings secrets via `__secret` references not inline), JSON Schema library.
- Produces:
```go
type Section string
const (SectionIdentity Section = "identity"; SectionTLS = "tls"; SectionIngress = "ingress"; SectionBackup = "backup"; SectionRetention = "retention"; SectionQuotas = "quotas"; SectionNotifications = "notifications"; SectionSecurity = "security"; SectionRuntime = "runtime")
type Definition struct{ Name Section; Title string; Schema json.RawMessage; Defaults json.RawMessage; SecretFields map[string]bool }
func Definitions() []Definition // all 9 sections with JSON Schema + defaults
func (s *Service) Schema() map[string]any
func (s *Service) Get(ctx context.Context, section Section) (domain.Setting, error) // returns defaults version 0 if unset, strips secret fields from value? secret fields write-only
func (s *Service) Plan(ctx context.Context, section Section, raw json.RawMessage) (PlanResult, error) // validates schema, merges defaults, returns diff + wouldChange bool
func (s *Service) Apply(ctx context.Context, section Section, raw json.RawMessage, expectVersion int64, actor string) (domain.Setting, error) // conflict on stale version; validates; stores; version++; audit caller responsibility
type PlanResult struct{ Valid bool; Errors []string; Value json.RawMessage; Changed bool }
var ErrUnknownSection = errors.New("unknown section"); var ErrVersionConflict = errors.New("version conflict"); var ErrSecretWriteOnly = errors.New("secret field is write-only")
```
- Secret fields: paths marked write-only in schema (`x-secret: true`) are never returned by Get; writes merge/replace but response omits value (`"***"` or omitted); tests ensure no value leak. (Keep v1 simple: secret fields accepted in Apply and stored in settings JSON encrypted? To avoid plaintext, reject inline secret fields unless provided via `secrets` service? Simpler: settings `identity` includes OIDC client_secret as write-only; Service uses `secrets.Service` to store secret and saves only `secretRef` in settings JSON. Define `SecretFields` map keyed JSON path; tests verify Get omits secret and DB JSON contains only `secret://` ref, never plaintext.)

- [ ] **Step 1: Write failing tests**

Tests: all 9 sections have schema+defaults; unknown section error; Get unset returns default version 0; Apply validates JSON/missing required/unknown fields; Apply version mismatch -> ErrVersionConflict; Plan does not persist and reports Changed; Apply secret field stores ref not plaintext, Get omits secret; values round-trip; malformed schema input rejected.

- [ ] **Step 2: Run tests (FAIL), implement schemas/service, rerun (PASS)**

```bash
cd cloud && go get github.com/santhosh-tekuri/jsonschema/v6 && go test ./internal/settings -v
```

- [ ] **Step 3: Commit**

```bash
git add cloud/go.mod cloud/go.sum cloud/internal/settings && git commit -m "feat(cloud): add versioned schema-validated settings service"
```

---

### Task 9: Audit and operations services

**Files:**
- Create: `cloud/internal/audit/audit.go`, `cloud/internal/audit/audit_test.go`, `cloud/internal/operations/manager.go`, `cloud/internal/operations/manager_test.go`

**Interfaces:**
- Consumes: store audit/operation methods.
- Produces:
```go
// audit
type Logger struct{ store *store.Store }
func NewLogger(st *store.Store) *Logger
func (l *Logger) Record(ctx context.Context, e domain.AuditEvent) error // fills UID/createdAt; rejects/strips keys containing "secret" or "password" recursively before persist
func (l *Logger) List(ctx context.Context, tenantUID, projectUID string, limit int) ([]domain.AuditEvent, error)
// operations
type Manager struct{ store *store.Store; audit *audit.Logger }
func NewManager(st *store.Store, al *audit.Logger) *Manager
func (m *Manager) Create(ctx context.Context, op domain.Operation) (domain.Operation, bool, error) // bool created=false when IdempotencyKey replay returns existing op for same actor/target/kind
func (m *Manager) Get(ctx context.Context, uid string) (domain.Operation, error)
func (m *Manager) Transition(ctx context.Context, uid, status string, progress int, errText string) error
func (m *Manager) List(ctx context.Context, projectUID string) ([]domain.Operation, error)
```
- Idempotency: unique `(actor, target_uid, kind, idempotency_key)` when key non-empty; replay with same key returns existing op; different key creates new.
- Audit sanitization recursively removes/replaces values of keys matching case-insensitive `secret|password|token|private_key|credential` with `"[redacted]"`; tests assert.

- [ ] **Step 1: Write failing tests**

Audit tests: record fills UID/time, list tenant filter, nested secret keys redacted, no plaintext in JSON; operations tests: create pending, idempotent replay returns same UID created=false, different key new op, transition to running/succeeded/failed, invalid transition rejected, list by project, audit recorded on create/transition.

- [ ] **Step 2: Run tests (FAIL), implement, rerun (PASS)**

```bash
cd cloud && go test ./internal/audit ./internal/operations -v
```

- [ ] **Step 3: Commit**

```bash
git add cloud/internal/audit cloud/internal/operations && git commit -m "feat(cloud): add sanitized audit log and operation manager"
```

---

### Task 10: Auth: service principals, tokens and bearer authentication

**Files:**
- Create: `cloud/internal/auth/password.go`, `cloud/internal/auth/tokens.go`, `cloud/internal/auth/oidc.go`, `cloud/internal/auth/auth.go`, `cloud/internal/auth/auth_test.go`

**Interfaces:**
- Consumes: store identity/role methods, `domain.Principal`, `domain.Token`, `rbac.Authorize`.
- Produces:
```go
type Principal struct { UID, TenantUID, Kind, Subject, Email, Name string; Groups []string }
type Authenticator interface { Authenticate(ctx context.Context, r *http.Request) (Principal, error) }
var ErrUnauthenticated = errors.New("unauthenticated")
func HashSecret(secret string) (string, error) // argon2id PHC string
func VerifySecret(encoded, secret string) bool
func NewTokenService(st *store.Store) *TokenService // Generate(principalUID, ttl) (raw string, token domain.Token, err); Authenticate(ctx, raw) (Principal, error) updates LastUsedAt; Revoke(uid)
func NewOIDCVerifier(ctx context.Context, issuer, clientID, caFile string) (*OIDCVerifier, error) // discovers; AuthenticateBearer validates JWT and maps claims sub/email/name/groups
type Chain struct{ ... } // tries OIDC bearer then opaque token; used by API middleware
```
- Service principal creation helper `auth.NewServicePrincipalSecret() (clientID, clientSecret, hash string, err error)` where clientID = UID `sp_...`, secret 32 random bytes base64url, hash argon2id; token `POST /api/v1/auth/token` authenticates clientID/secret and returns opaque bearer token with TTL (default 1h, configurable via settings later).

- [ ] **Step 1: Write failing tests**

Tests: hash/verify correct and wrong secret; token generate/authenticate updates last-used, revoked/expired rejected; chain rejects missing/invalid bearer; fake OIDC verifier via interface/test server validates issuer; service principal auth path; bearer headers case-insensitive `Bearer`.

- [ ] **Step 2: Run tests (FAIL), implement, rerun (PASS)**

```bash
cd cloud && go get github.com/coreos/go-oidc/v3@v3.22.0 golang.org/x/oauth2@v0.38.0 golang.org/x/crypto && go test ./internal/auth -v
```

- [ ] **Step 3: Commit**

```bash
git add cloud/go.mod cloud/go.sum cloud/internal/auth && git commit -m "feat(cloud): add service principal tokens and OIDC bearer authentication"
```

---

### Task 11: Catalog registry, quota admission and generic resource service

**Files:**
- Create: `cloud/internal/catalog/catalog.go`, `cloud/internal/quota/quota.go`, `cloud/internal/resources/service.go`, `cloud/internal/resources/service_test.go`, `cloud/internal/catalog/catalog_test.go`, `cloud/internal/quota/quota_test.go`

**Interfaces:**
- Consumes: store resources/operations/locks/audit, `operations.Manager`, `audit.Logger`, `rbac`.
- Produces:
```go
// catalog
type ResourceType struct {
 Provider, Kind, Name string; Versions []string; SpecSchema json.RawMessage;
 Plans []Plan; OutputsSchema json.RawMessage; SecretNames []string; Actions []string; UpdatePolicy map[string]string // field -> inPlace|restart|replace; default replace
}
type Plan struct{ Name string; CPUMillicores, MemoryMB, StorageGB int; Description string }
type Registry struct{ ... }
func NewRegistry() *Registry
func (r *Registry) Register(rt ResourceType) error
func (r *Registry) List() []ResourceType
func (r *Registry) Get(provider, kind string) (ResourceType, error)
// quota
type Service struct{ store *store.Store }
func (s *Service) CheckResource(ctx context.Context, projectUID, provider, kind, plan string, rt catalog.ResourceType) error // counts resources + sum declared plan CPU/RAM/storage against settings quotas/limits; returns ErrQuotaExceeded with details
// resources
type Provider interface { PlanUpdate(current, desired domain.Resource) (UpdateDecision, error); Apply(ctx context.Context, op domain.Operation, r domain.Resource) (domain.ResourceStatus, map[string]any, map[string]string, error) }
type UpdateDecision struct{ InPlace bool; Restart bool; Replace bool; Reason string }
type Service struct{ store *store.Store; catalog *catalog.Registry; ops *operations.Manager; audit *audit.Logger; providers map[string]Provider; quota *quota.Service }
func NewService(...) *Service
func (s *Service) RegisterProvider(provider, kind string, p Provider)
func (s *Service) Create(ctx context.Context, actor, tenant, project, group string, desired domain.Resource, idempotencyKey string) (domain.Resource, domain.Operation, error)
func (s *Service) Plan(ctx context.Context, current, desired domain.Resource) (UpdateDecision, error)
func (s *Service) Update(ctx context.Context, actor string, current, desired domain.Resource, replace bool, idempotencyKey string) (domain.Resource, domain.Operation, error)
func (s *Service) Delete(ctx context.Context, actor string, r domain.Resource, idempotencyKey string) (domain.Operation, error)
func (s *Service) RunOperation(ctx context.Context, opUID string) error // lease/claim, call provider.Apply, update observed only matching generation, complete/fail op, audit
```
- Locks: `ReadOnly` on resource/group/project/tenant blocks update/delete (unless lock being removed with permission); `CanNotDelete` blocks delete; API checks lock scope inheritance.
- Update policies: provider PlanUpdate or ResourceType.UpdatePolicy; if replace required and `replace=false`, return `ErrReplacementRequired` with reason; stale `expectGeneration`/ETag return `ErrPreconditionFailed`; create/update generates op with target generation; `Audit` on every mutation/plan? plan no; create/update/delete/failed.
- Fake provider in tests (`providers/fake`) uses a map in memory and can simulate failures; store secret refs; tests cover:
  - create resource tenant-scoped path, ETag, operation, RunOperation sets status Succeeded/observed generation, outputs/secretRefs;
  - duplicate path conflict; cross-tenant isolation (Get/Delete by wrong tenant fails);
  - update increments generation; replace required rejected unless replace=true;
  - stale UpdateResourceObserved ignored when newer generation desired; operation target generation mismatch no status overwrite;
  - locks: CanNotDelete blocks delete; ReadOnly blocks update; removing lock requires locks/manage;
  - quota exceeded; update reduces plan within quota; quota counted per project;
  - idempotency replay returns same operation;
  - provider failure marks op Failed/Degraded and audits.
- Quota defaults read from settings `quotas` (defaults: maxResources 100, maxCPUMillicores 4000, maxMemoryMB 8192, maxStorageGB 500 unless settings override); plan values used.

- [ ] **Step 1: Write failing tests for catalog/quota/resources (above assertions)**
- [ ] **Step 2: Implement catalog, quota, resource service with fake provider; run**

```bash
cd cloud && go test ./internal/catalog ./internal/quota ./internal/resources -v
```

- [ ] **Step 3: Commit**

```bash
git add cloud/internal/catalog cloud/internal/quota cloud/internal/resources && git commit -m "feat(cloud): add catalog, quotas and generic resource lifecycle service"
```

---

### Task 12: HTTP API foundation with Huma/OpenAPI and organization/settings endpoints

**Files:**
- Create: `cloud/internal/server/server.go`, `cloud/internal/server/errors.go`, `cloud/internal/server/org_handlers.go`, `cloud/internal/server/settings_handlers.go`, `cloud/internal/server/server_test.go`

**Interfaces:**
- Consumes: store, settings, audit, auth, rbac, resources, operations, catalog, quota, secrets.
- Produces:
```go
type Config struct { ListenAddr, StateDir string; PublicURL string }
type Deps struct { Store *store.Store; Settings *settings.Service; Audit *audit.Logger; Auth auth.Authenticator; RBAC ...; Resources *resources.Service; Ops *operations.Manager; Settings... }
func New(cfg Config, deps Deps) (*Server, error)
func (s *Server) Handler() http.Handler // Huma v2 on http.ServeMux; security headers; OpenAPI at /api/v1/openapi.json|yaml; /healthz
```
- Middleware: authenticate bearer (`Authorization: Bearer ...`) OR portal session later (Phase 1 bearer only; `/api/v1/me` requires auth); inject principal; permission helper returning envelope errors; request ID header/field; error envelope via `huma.NewError` like existing portal; default CSRF not applicable to bearer API; portal session/CSRF added in portal phase.
- Routes (Phase 1): `GET /healthz`, `GET /api/v1/me`, `GET/POST /api/v1/tenants` (bootstrap only? tenant creation by platform Owner; initial tenant created by bootstrap service), `GET/POST /api/v1/tenants/{tenant}/projects`, `GET/PATCH/DELETE .../projects/{project}`, same resourceGroups, `GET /api/v1/settings`, `GET/PUT/PATCH /api/v1/settings/{section}`, `POST /api/v1/settings/{section}/plan`, `GET /api/v1/catalog`, `GET /api/v1/providers/{provider}/types/{type}`, `GET /api/v1/operations/{id}`, `GET/POST/DELETE .../roleAssignments`, `GET /api/v1/roles`, `GET/POST/DELETE .../servicePrincipals`, `POST /api/v1/auth/token` (public route with client credentials), `POST .../secrets/{secret}/reveal`.
- Ensure tenant resolution: tenant name/path lookup; project/RG names; wrong tenant returns 404/403; audit records admin mutations; settings Apply audited; permission map per route; settings read/manage; projects manage; RBAC manage service principals.
- Tests using `httptest.NewServer` with temp DB and token auth: health public; unauthenticated `/me` 401 envelope; bootstrap/first principal; org CRUD; cross-tenant access denied; settings Get/Put ETag conflict/Plan/Apply secret write-only; role assignment + RBAC enforcement (reader cannot POST project, owner can); service principal create returns secret once and token exchange works; OpenAPI contains expected paths and error envelope; audit list contains actions without secret.

- [ ] **Step 1: Write failing HTTP tests (key scenarios above)**
- [ ] **Step 2: Implement server/config/errors/handlers; run `go test ./internal/server -v`**
- [ ] **Step 3: Commit**

```bash
git add cloud/internal/server && git commit -m "feat(cloud): add Huma API foundation and organization/settings endpoints"
```

---

### Task 13: HTTP API for generic resources, operations, locks and secrets

**Files:**
- Create: `cloud/internal/server/resource_handlers.go`, `cloud/internal/server/lock_handlers.go`, `cloud/internal/server/identity_handlers.go`, `cloud/internal/server/resource_api_test.go`
- Modify: `cloud/internal/server/server.go` (register operations)

**Interfaces:**
- Consumes: Task 11 resource service, Task 12 server/middleware, catalog/quota/locks/secrets.
- Produces routes:
  - `PUT/GET/PATCH/DELETE /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}` (PUT 202+Location, PATCH, DELETE 202)
  - `POST .../plan` (dry-run decision, quota, replacement)
  - `POST .../actions/{action}`, `GET .../logs` (generic response from provider later; Phase 1 returns 501/operation), `POST .../secrets/{secret}/reveal`, `POST .../secrets/{secret}/rotate`
  - `PUT/DELETE .../locks/{name}`, `GET .../locks`
  - list resources, operations, audit
  - resource creation/update sets ETag envelope/headers; 409 on stale If-Match or replacement required; 202 async operation; permissions: read/write/delete/action/reveal/locks.
- Tests:
  - create fake resource via PUT -> 202, operation poll -> Succeeded, GET shows outputs/secretRefs; update with If-Match stale -> 409; update replace required -> 409 unless `?replace=true`; delete with CanNotDelete lock -> 423/409 (choose 409 code `locked`) and succeeds after lock delete; ReadOnly lock blocks patch; cross-tenant resource path returns 404/403; reader cannot write/delete/reveal; operator can action/backups; reveal authorized returns secret and audit entry lacks secret value; generic error envelope and OpenAPI includes paths; two tenants same resource names isolated.

- [ ] **Step 1: Write failing API tests (scenarios above)**
- [ ] **Step 2: Implement handlers; run `go test ./internal/server -v`**
- [ ] **Step 3: Commit**

```bash
git add cloud/internal/server && git commit -m "feat(cloud): add resource, lock, operation and secret API endpoints"
```

---

### Task 14: `cloudctl bootstrap` and local state bootstrap service

**Files:**
- Create: `cloud/internal/bootstrap/bootstrap.go`, `cloud/internal/bootstrap/bootstrap_test.go`, `cloud/internal/bootstrap/systemd.go`
- Modify: `cloud/cmd/cloudctl/main.go`, `cloud/cmd/cloudd/main.go`

**Interfaces:**
- Consumes: store, secrets key, settings service, auth/identity, audit.
- Produces:
```go
type Options struct { StateDir, ListenAddr, PublicURL, AdminEmail string; Systemd bool }
type Result struct { StateDir string; SetupToken string; ListenAddr string; SystemdUnitPath string }
func Bootstrap(ctx context.Context, opts Options) (Result, error)
func (s *Server) FirstRun(ctx context.Context, setupToken string, req FirstRunRequest) (FirstRunResponse, error) // creates initial tenant, Owner principal, project? tenant only; returns service principal secret once? first-run token generated local and printed by cloudctl; exchange via POST /api/v1/setup with token to create admin/service principal; after that setup disabled
```
- `cloudctl bootstrap` creates dirs (`0700`), master key file (`0600`), opens/migrates `state.db`, writes minimal `bootstrap.json` (`listen`, `state_dir`, `public_url` only) or passes flags, installs `deploy/miniazure.service` template if `Systemd` (file only, no systemctl unless explicitly requested), prints setup URL/token. `cloudd` reads bootstrap config + env overrides; `POST /api/v1/setup` accepts setup token only until initialized and creates first tenant/admin service principal or user according to request; setup token single-use/expiry and logged; after initialized endpoint 404/403.
- Tests: bootstrap temp dir permissions/state/key creation/idempotent? (existing DB preserved); setup token exchange creates tenant + owner role assignment, second exchange fails; API requires auth afterward; service principal token works; no plaintext secret in logs/state; bootstrap config file only boot fields.

- [ ] **Step 1: Write failing bootstrap/setup tests**
- [ ] **Step 2: Implement `bootstrap` package, CLI subcommands (`bootstrap`, `version`, `status` reading state), first-run API endpoint; run tests**
- [ ] **Step 3: Commit**

```bash
git add cloud/cmd cloud/internal/bootstrap cloud/internal/server cloud/deploy && git commit -m "feat(cloud): add cloudctl bootstrap and first-run setup"
```

---

### Task 15: Phase 1 end-to-end integration and documentation

**Files:**
- Create: `cloud/internal/integration/foundation_test.go`
- Create: `cloud/README.md`
- Modify: root `Makefile`/`scripts/ci_local.sh` if needed to run cloud tests when Go present
- Test: `cloud/internal/integration/foundation_test.go`

**Interfaces:**
- Consumes: all Phase 1 packages.
- Produces: executable reference scenario and docs.

- [ ] **Step 1: Write integration test** using temp state dir: `bootstrap.Bootstrap`, start `server.New` + httptest, first-run setup, create project/RG, register fake provider resource, PUT resource -> 202 operation -> poll Succeeded, update plan dry-run, lock blocks delete, service principal token + role binding reader cannot mutate, secret reveal audited without value, settings Apply identity secret field not leaked, OpenAPI JSON contains routes.
- [ ] **Step 2: Run `cd cloud && go test ./...` and `go vet ./...`; fix until PASS.**
- [ ] **Step 3: Write `cloud/README.md`** (overview, layout, bootstrap dev command, API auth, tests) and update root CI/Makefile to run `cloud` Go tests if `cloud/go.mod` exists; ensure `scripts/scan-secrets.sh .` and prek pass.
- [ ] **Step 4: Commit**

```bash
git add cloud Makefile scripts/ci_local.sh && git commit -m "test(cloud): add foundation integration test and docs"
```

---

## Self-review notes

- Spec coverage Phase 1: domain/Azure concepts (T2–T5), RBAC/identity/service principals (T5–T6, T9–T10), generic settings API/portal backend foundation (T8, T12), secrets/audit/operations/resources/catalog/quota/fake provider (T7, T9, T11), API/OpenAPI (T12–T13), bootstrap (T14), integration/CI (T15). Runtime OCI/ingress/providers/portal/OpenTofu are separate plans per roadmap.
- Review Focus tests are pinned: tenant isolation (T3/T4/T11/T12/T13/T15), locks (T11/T13/T15), stale generations (T4/T11), secrets non-leakage (T7/T8/T9/T13/T15), ETag/idempotency (T9/T11/T12/T13).
- Type consistency: `domain.*` names used across T2–T15; provider interface defined in T11 and used in T12–T15; auth `Principal` defined T10 and used by server; settings sections/roles/actions lists shared constants.
