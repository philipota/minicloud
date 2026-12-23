# MiniCloud Database Studio (LibreDB) Integration Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Integrate externally hosted LibreDB Studio in governance mode so each authorized MiniCloud user automatically sees read-only SQL databases they may read, with sealed server-side credentials, MiniCloud RBAC, revocation and redacted query audit.

**Architecture:** MiniCloud's `internal/dbstudio` projects resources + RBAC into a PostgreSQL 15+ governance schema (`bridge` contract v1), seals read-only DB credentials with `lsb1`, publishes grants/canaries/settings/revocations and reads Studio heartbeat/query events. An operator-provided LibreDB Studio container authenticates via MiniCloud Identity OIDC, reads the snapshot and connects only from the server with read-only DB users.

**Tech Stack:** Go 1.27 (`crypto/hpke`, `pgx/v5`), existing Ent store, MiniCloud Identity OIDC, PostgreSQL 15+ governance database, LibreDB Studio pinned release (MIT), SvelteKit portal, existing CLI.

**Spec:** `docs/superpowers/specs/2026-12-23-libredb-database-studio-design.md`

## Global Constraints

- LibreDB Studio is **external / operator-exploited**; MiniCloud never starts or manages the Studio container or its PostgreSQL in this plan.
- TiDB is **not** a client database: it is only usable as the MiniCloud control-plane working database (`--database tidb-external`). DB Studio projects only PostgreSQL and MariaDB/MySQL clients.
- Phase 1 is read-only: publish only `read_secret`, no `write_secret`; never grant DB write.
- No DB credential, sealed envelope private key, or password may enter the browser, API responses, logs, audit details, or fixtures with real values.
- All identifiers/values written to `bridge` must pass the vendored `contract-v1.json` allowlists; contract files are pinned and hashed.
- OIDC `sub` for grants is MiniCloud `principal.Subject` (or `principal.UID` when empty), matching `SignIDToken`.
- One Studio instance and one governance schema per tenant in multi-tenant deployments.
- New Go code must be formatted, pass `go test ./...`, `go vet ./...`, `./scripts/scan-secrets.sh .`, and `graphify update .`.

## Review Focus

- A user with a project/group/resource-scoped `databases/read` assignment sees only the matching DB connections; a tenant-wide `reader` without `databases/read` sees none; a service principal or disabled user never appears in grants.
- A resource removed, database renamed, permission revoked, or user disabled: stale connection/grants are deleted in one snapshot, query access is denied, and a session revocation is published on user disable/delete.
- Sealed credential rotation or key change: old credentials cannot open the new binding, canary mismatch is reported, and Studio sessions are closed on credential change.
- A read-only DB user cannot INSERT/UPDATE/DELETE/DDL; a PostgreSQL/MySQL user name or host fails validation safely (no SQL injection or host injection).
- Governance outage / stale snapshot / canary failure: MiniCloud status is `Degraded` and no empty or un-scoped connection list is presented as authoritative.

---

### Task 1: Add RBAC actions for DB Studio and database reads

**Files:**
- Modify: `internal/rbac/rbac.go`
- Test: `internal/rbac/rbac_test.go` (or existing RBAC test file; search `internal/rbac/*_test.go`)

**Interfaces:**
- Produces:
  - `ActionSharedDBStudioUse Action = "shared/dbstudio/use"`
  - `ActionDatabasesRead Action = "databases/read"`
  - both in `AllActions`; included in `BuiltInRoles["owner"]`, `["contributor"]`, `["operator"]`; not in `["reader"]`.

- [ ] **Step 1: Write failing RBAC test**

```go
func TestDBStudioActionsAndScopeInheritance(t *testing.T) {
    if !PermissionForAction(ActionSharedDBStudioUse) || !PermissionForAction(ActionDatabasesRead) {
        t.Fatal("new DB Studio actions missing from AllActions")
    }
    for name, role := range BuiltInRoles {
        hasUse := slices.Contains(role, ActionSharedDBStudioUse)
        hasRead := slices.Contains(role, ActionDatabasesRead)
        if (name == "owner" || name == "contributor" || name == "operator") && (!hasUse || !hasRead) {
            t.Fatalf("%s should have DB Studio use and database read", name)
        }
        if name == "reader" && (hasUse || hasRead) {
            t.Fatal("reader must not receive database data access by default")
        }
    }
    scope := rbac.Scope{Type: domain.ScopeResource, TenantUID: "t", ProjectUID: "p", ResourceGroupUID: "g", ResourceUID: "r"}
    assignments := []domain.RoleAssignment{{UID: "ra", PrincipalUID: "u", Role: "db-reader", ScopeType: "project", ScopeUID: "p", TenantUID: "t"}}
    custom := map[string][]rbac.Action{"db-reader": {ActionDatabasesRead}}
    if !rbac.AuthorizeWithRoles(assignments, nil, ActionDatabasesRead, scope, custom) {
        t.Fatal("project-scoped databases/read must inherit to resource target")
    }
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/rbac -run TestDBStudioActionsAndScopeInheritance -count=1`
Expected: FAIL (undefined actions / missing roles).

- [ ] **Step 3: Implement actions and built-in role membership**

In `internal/rbac/rbac.go` add the two constants, `AllActions`, and role lists as above. Do not add them to `reader`.

- [ ] **Step 4: Run test and commit**

Run: `gofmt -w internal/rbac/rbac.go internal/rbac/*_test.go && go test ./internal/rbac -count=1`
Expected: PASS.

```bash
git add internal/rbac/rbac.go internal/rbac/rbac_test.go
git commit -m "feat(rbac): add database studio access and read permissions"
```

---

### Task 2: Add a managed OIDC client for LibreDB with default user/admin roles

**Files:**
- Modify: `internal/store/ent/schema/oauthclient.go` (and regenerate `internal/store/ent/...` if codegen is available; otherwise follow existing generated pattern in repo)
- Modify: `internal/domain/model.go` (`OAuthClient` add `DefaultRole string`)
- Modify: `internal/store/oauth.go` (client CRUD + `EnsureDBStudioClient` + `AppRolesForGroups`)
- Modify: `internal/server/identity_provider_handlers.go` (`appRolesFor` merges default role; token issuance unchanged otherwise)
- Modify: `internal/server/dbstudio_oidc.go` (new helpers if needed)
- Test: `internal/store/oauth_test.go` or new `internal/store/dbstudio_client_test.go`; `internal/server/identity_provider_handlers_test.go` or existing OIDC tests

**Interfaces:**
- Produces: `func (s *Store) EnsureDBStudioClient(ctx context.Context, tenantUID, clientSecretHash string, redirectURI string) (domain.OAuthClient, error)` — client ID `minicloud-dbstudio`, confidential (`Public: false`), scopes `["openid","profile","email"]`, `DefaultRole: "user"`, trusted false, redirect URI exact.
- Produces: `func (s *Store) AppRolesForGroups(ctx context.Context, tenantUID, clientID string, groups []string) ([]string, error)` returns mapped app roles plus the client's `DefaultRole` for active user sessions; `appRolesFor` in server uses it.
- Ensure `admin` mapping for the group mapped to admin role is configurable via standard app role mapping (`admins -> admin`), while `DefaultRole=user` covers every active user.

- [ ] **Step 1: Write failing store/OIDC tests**
  - Test `EnsureDBStudioClient` is idempotent, returns same client ID, keeps secret hash update semantics.
  - Test ID token for a client with default role `user` contains `roles:["user"]` for a non-mapped user and `roles` includes `admin` when group mapping grants `admin`.
  - Test disabled user remains refused and no token claim is minted for them.

- [ ] **Step 2: Run failing tests**

Run: `go test ./internal/store ./internal/server -run 'TestDBStudioClient|TestOIDCDefaultRole' -count=1`
Expected: FAIL.

- [ ] **Step 3: Implement client field, store helper and token claim merge**
  - Extend `OAuthClient` domain/ent/schema with `DefaultRole` (max 64, optional).
  - `EnsureDBStudioClient` mirrors `EnsurePortalClient`/`EnsureCLIClient` patterns; never store plaintext secret, only hash. In server bootstrap/setup or lazy create, create/ensure the client when DB Studio is configured for a tenant? Provide explicit `EnsureDBStudioClient` called by setup/tenant provisioning task.
  - In `appRolesFor`/token minting, append `DefaultRole` if non-empty, dedupe roles; preserve existing app roles behavior.
  - Keep `roles` omitted for service principals without app roles.

- [ ] **Step 4: Run tests, gofmt, commit**

Run: `gofmt -w internal/domain/model.go internal/store/oauth.go internal/store/ent/schema/oauthclient.go internal/server/app_role_handlers.go && go test ./internal/store ./internal/server -run 'TestDBStudio|TestOIDC|TestAppRole' -count=1`
Expected: PASS.

```bash
git add internal/domain/model.go internal/store/oauth.go internal/store/ent internal/server/app_role_handlers.go internal/server/*_test.go
git commit -m "feat(identity): support managed LibreDB OIDC client roles"
```

---

### Task 3: Provision read-only database users through SQL providers

**Files:**
- Create: `internal/providers/readonly_admin.go`
- Modify: `internal/providers/sql.go` (implement capability on `sqlProvider` / admin adapters)
- Modify: `internal/providers/sql_test.go` or new `internal/providers/readonly_admin_test.go`
- Modify: `internal/credentials/apply.go` only if a shared SQL admin seam is needed; do not change existing credentials API semantics.
- Test: `internal/providers/readonly_admin_test.go`, existing `internal/providers/sql_test.go`

**Interfaces:**
- Produces:
```go
type ReadOnlyDatabaseAdmin interface {
    EnsureReadOnlyUser(ctx context.Context, resource domain.Resource, username, password string, databases []string) error
    RevokeReadOnlyUser(ctx context.Context, resource domain.Resource, username string) error
}
```
- Implement on `sqlProvider` (PostgreSQL, MariaDB/MySQL client resources only; TiDB is reserved for the MiniCloud control plane) with realistic safety:
  - validate username with existing `sqlIdentRE` / credential username rules; deterministic user name generated by caller (`mc_ro_<16hex>` <= 32 chars);
  - PostgreSQL: `CREATE/ALTER ROLE ... LOGIN PASSWORD ...`, `ALTER ROLE ... SET default_transaction_read_only = on`, `GRANT CONNECT ON DATABASE`, `GRANT USAGE ON SCHEMA public`, `GRANT SELECT ON ALL TABLES IN SCHEMA public`, `ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES`; do not grant `CREATE`/write; handle role/database existence idempotently.
  - MariaDB/MySQL: `CREATE USER IF NOT EXISTS`/`ALTER USER`, `GRANT SELECT, SHOW VIEW ON \`db\`.* TO 'user'@'%'`; no global grants.
  - Never include password in errors (reuse redaction helpers).
- Provider resolve: opens admin connection using existing `CredentialDatabaseAdmin` pattern/factory and resource outputs/secretRefs.

- [ ] **Step 1: Write failing provider tests with fake admin factory**
  - Verify SQL statements/grant behavior for fake Postgres/MariaDB admin (or reuse fake sqlAdmin adding methods); verify idempotence, read-only grants, refusal of invalid DB/user names, and password redaction.
  - Verify `reconcileSQL` does not delete a platform read-only user not listed in spec `sqlManagedUsers`.

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./internal/providers -run 'TestReadOnlyDatabaseAdmin|TestReconcileKeepsPlatformReadOnlyUser' -count=1`
Expected: FAIL.

- [ ] **Step 3: Implement capability and admin SQL**
  - Add methods to admin interfaces/implementations in `sql.go` or a new file with focused helpers; do not expose secrets.
  - Add provider type assertion helper `readOnlyAdminForResource(ctx, resource)` for controller/dbstudio use.

- [ ] **Step 4: Verify and commit**

Run: `gofmt -w internal/providers/readonly_admin.go internal/providers/sql.go internal/providers/*_test.go && go test ./internal/providers ./internal/credentials -count=1`
Expected: PASS.

```bash
git add internal/providers/readonly_admin.go internal/providers/sql.go internal/providers/*_test.go
git commit -m "feat(providers): provision read-only SQL users for DB Studio"
```

---

### Task 4: Create `internal/dbstudio` projection of resources and RBAC grants

**Files:**
- Create: `internal/dbstudio/types.go`
- Create: `internal/dbstudio/projection.go`
- Test: `internal/dbstudio/projection_test.go`

**Interfaces:**
```go
type ConnectionSpec struct {
    ID, Name, Engine, Group, Environment string
    Definition map[string]any
    ResourceUID, ResourceName, Project, ResourceGroup, Database string
}
type GrantSpec struct { Subject, ConnectionID, Level string; GrantedAt time.Time; ExpiresAt *time.Time }
type Projection struct { Connections []ConnectionSpec; Grants []GrantSpec }
type ProjectionOptions struct { Now func() time.Time; InternalDomain string; DefaultEnvironment string }
func BuildProjection(ctx context.Context, st *store.Store, tenant domain.Tenant, opts ProjectionOptions) (Projection, error)
```
- Includes helper `func EffectiveSubject(p domain.Principal) string` (`Subject` fallback `UID`), `func ConnectionID(resourceUID, database string) string` (`mc-<16hex>` from sha256), `func SupportedSQLEngine(resource domain.Resource) (string, bool)` (`postgresql`/`postgres` -> `postgres`; `mariadb`/`mysql` -> `mysql`; `tidb` is explicitly refused).
- Lists projects/groups/resources; selects `sql/postgresql`, `db/postgresql`, `sql/mariadb`, `sql/mysql`, derives database names from `spec.databases[].name` or `outputs.sqlManagedDatabases`; one connection per database; skip resources without valid host/port/database and expose skip diagnostics in returned result? Add `Skipped []ProjectionSkip` to `Projection` or separate diagnostics.
- Computes grants by iterating active tenant user principals (`kind=user`, not disabled), effective groups, role assignments, custom roles, and checking `shared/dbstudio/use` at tenant scope and `databases/read` at resource scope using the same `rbac.AuthorizeWithRoles` logic as server. Do not include service principals or managed identities.
- `Definition` includes only contract-allowed keys for engine (`host`, `port`, `database`, `ssl.mode`, `ssl.rejectUnauthorized`, `ssl.caCert` as applicable); use internal host/port from resource outputs when available (fallback plan: require `internalHost`/`internalPort` or configured network host; never use `127.0.0.1` unless configured for local Studio).
- `Name`/`Group` deterministic: `project/group/name/database`, group `project / group`; environment from tag `environment` if allowed else `other`.

- [ ] **Step 1: Write failing projection tests**
  Cover:
  - tenant reader has `resources/read` only => no grants; user with custom `db-reader` role (`databases/read`) => grant; disabled user => no grant; service principal => no grant;
  - project/group/resource-scoped assignments inherit correctly;
  - MariaDB/MySQL mapping yields `engine: "mysql"`, PostgreSQL yields `postgres`, TiDB is refused (control-plane only);
  - multi-database resource yields multiple connections with stable IDs;
  - skipped resource diagnostics contain no secrets.

- [ ] **Step 2: Run failing tests**

Run: `go test ./internal/dbstudio -run TestBuildProjection -count=1`
Expected: FAIL (package/types missing).

- [ ] **Step 3: Implement types and projection**

Keep pure projection code independent of PostgreSQL. Add tests with in-memory/MiniCloud store setup helpers (`store.Open("file:...")`) as in existing tests.

- [ ] **Step 4: Verify and commit**

Run: `gofmt -w internal/dbstudio/*.go internal/dbstudio/*_test.go && go test ./internal/dbstudio -count=1`
Expected: PASS.

```bash
git add internal/dbstudio/types.go internal/dbstudio/projection.go internal/dbstudio/projection_test.go
git commit -m "feat(dbstudio): project SQL resources and MiniCloud RBAC grants"
```

---

### Task 5: Vendor LibreDB governance contract and implement `lsb1` sealer

**Files:**
- Create: `internal/dbstudio/contract/` (`GOVERNANCE.md`, `contract-v1.json`, `lsb1-vectors.json`, `VERSION` with pinned LibreDB version + SHA-256 manifest)
- Create: `internal/dbstudio/contract_migrations.go` (embedded SQL or generated DDL)
- Create: `internal/dbstudio/lsb1.go`
- Create: `internal/dbstudio/keyring.go`
- Test: `internal/dbstudio/lsb1_test.go`, `internal/dbstudio/contract_test.go`

**Interfaces:**
```go
type SealBinding struct { ConnectionID, Level, Engine string; Definition map[string]any }
func CanonicalDefinitionJCS(definition map[string]any) ([]byte, error)
func BindingAAD(binding SealBinding) ([]byte, error)
func SealCredential(publicKey []byte, binding SealBinding, credential map[string]string) (string, error)
func OpenCredential(privateKey []byte, binding SealBinding, envelope string) (map[string]string, error)
func GenerateKeyPair() (kid string, publicKey, privateKey []byte, err error)
func LoadKeyring(path string) (*Keyring, error) // version 1, 1..16 raw 32-byte X25519 keys
```
- Use Go standard `crypto/hpke` with DHKEM(X25519,HKDF-SHA256), HKDF-SHA256, AES-256-GCM, info `libredb/bridge/secret/v1`; implement/import RFC 8785 JCS canonicalizer and test against vector `definitionJcs`/`aadHex`.
- `GenerateKeyPair` produces unpadded base64url raw 32-byte private/public + kid (lowercase hex of first 8 bytes SHA-256 of raw public key).
- Keyring JSON `{ "version": 1, "keys": ["...base64url..."] }`; reject invalid lengths/duplicate kid.

- [ ] **Step 1: Fetch/pin contract files from an exact LibreDB release and record hashes**
  Put the three contract files under `internal/dbstudio/contract/`; add a `VERSION` note with the release tag/container image tag. Do not include secrets.

- [ ] **Step 2: Write failing vector tests**
  - Load all 23 vectors from `lsb1-vectors.json`; for each positive vector with fixed `ephemeralPrivateKey`, expose an internal test-only deterministic seal path (or helper `sealWithEphemeralForTest`) and assert exact envelope/kid/JCS/AAD byte-for-byte; assert negative vectors return documented error code.
  - Test `CanonicalDefinitionJCS` handles strings/numbers/bools/null/arrays/objects ordered per RFC 8785 and matches vector values.
  - Test keyring rejects bad JSON, short keys, >16 keys, duplicate kid.

- [ ] **Step 3: Run failing tests**

Run: `go test ./internal/dbstudio -run 'TestLSB1|TestJCS|TestKeyring' -count=1`
Expected: FAIL.

- [ ] **Step 4: Implement sealer/keyring and contract DDL**
  - Implement `lsb1.go`/`keyring.go`.
  - Add a conformance test (`contract_test.go`) that parses `contract-v1.json` and verifies our migration SQL exposes objects/columns/grants/statements when a test Postgres DSN is provided (skip with clear message when `MINICLOUD_TEST_GOVERNANCE_DSN` is unset; document env in test). At minimum verify generated DDL covers all manifest objects and no missing object names.

- [ ] **Step 5: Verify and commit**

Run: `gofmt -w internal/dbstudio/*.go internal/dbstudio/*_test.go && go test ./internal/dbstudio -count=1`
Expected: PASS (contract integration test may skip without DSN, must report skip reason).

```bash
git add internal/dbstudio/contract internal/dbstudio/contract_migrations.go internal/dbstudio/lsb1.go internal/dbstudio/keyring.go internal/dbstudio/*_test.go
git commit -m "feat(dbstudio): add LibreDB governance contract and lsb1 sealer"
```

---

### Task 6: Implement governance publisher, tenant config and status/read models

**Files:**
- Create: `internal/dbstudio/store.go` (Postgres pool, advisory lock, migration runner)
- Create: `internal/dbstudio/publisher.go`
- Create: `internal/dbstudio/status.go`
- Modify: `internal/store/ent/schema/` + new store methods for tenant DB Studio config (or use a new `dbstudio` tenant table; no secrets except public key/schema/URL/instance id)
- Test: `internal/dbstudio/publisher_test.go` (Postgres integration gated by `MINICLOUD_TEST_GOVERNANCE_DSN`; unit tests for config/status parsing)

**Interfaces:**
```go
type Config struct { DSN string; Schema string; StudioURL string; InstanceID string; PublicKey []byte; KID string; Now func() time.Time }
type Publisher struct { /* pool, schema, public key, clock */ }
func OpenPublisher(ctx context.Context, cfg Config) (*Publisher, error)
func (p *Publisher) Migrate(ctx context.Context) error
func (p *Publisher) Apply(ctx context.Context, tenantUID string, projection Projection) error
func (p *Publisher) PublishSettings(ctx context.Context, settings map[string]any) error
func (p *Publisher) PublishCanary(ctx context.Context) error
func (p *Publisher) RevokeSessions(ctx context.Context, subjects []string, at time.Time) error
func (p *Publisher) Status(ctx context.Context, tenantUID string) (Status, error)
func (p *Publisher) ListQueryEvents(ctx context.Context, tenantUID string, filter QueryEventFilter) ([]QueryEvent, error)
```
- `Apply` upserts connections/grants in one `REPEATABLE READ`/transaction, deletes stale rows, writes `updated_at`, and triggers `NOTIFY libredb_bridge` per contract (use trigger or explicit `pg_notify`; contract requires statement-level triggers on source tables). Uses `pg_advisory_xact_lock` or leader to serialize.
- Credentials: publisher receives read credentials from a callback/interface (`CredentialSource`) that ensures read-only DB users and returns plaintext only long enough to seal; never persists plaintext; stores only `lsb1` envelope in `read_secret`; `write_secret` NULL.
- Publish default settings: `ai.enabled=false`, `agent.enabled=false`, `mcp.enabled=false`, `query.timeoutMs=60000`, `provider.poolMaxPerUser=3`, `queryLog.statementCapture=redacted`, `queryLog.onSinkFailure=refuse`.
- `Status` reads `bridge.contract`, `studio_instances_v1`, canary; maps missing/stale/degraded/canary-not-ok states without leaking secrets.
- Tenant config persistence: add minimal fields `tenant_uid`, `studio_url`, `governance_schema`, `instance_id`, `sealer_kid`, `sealer_public_key`, `enabled`, `updated_at`; never store Studio client secret here (store encrypted in secrets store).

- [ ] **Step 1: Write failing publisher/unit tests**
  - Unit test status derivation (ok/degraded/unavailable, canary failure, stale heartbeat).
  - Gated Postgres integration test: migrate schema, publish 2 connections/grants, assert views return rows, duplicate apply is idempotent, removed grant disappears, `NOTIFY` observed (LISTEN test), canary published, revocation row published.
  - Verify no plaintext password appears in stored DB rows/logs.

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./internal/dbstudio -run 'TestPublisher|TestStatus|TestTenantConfig' -count=1`
Expected: FAIL (without DSN unit tests fail; integration skips if no DSN).

- [ ] **Step 3: Implement pool/migrations/publisher/config store**
  Use existing `pgx/v5` dependency. Keep schema identifier validation (`^[a-z_][a-z0-9_]{0,62}$`). Make `Apply` call `SealCredential` for read credentials; ensure AAD binding matches stored connection id/engine/definition/level `read`.

- [ ] **Step 4: Verify and commit**

Run: `gofmt -w internal/dbstudio/*.go internal/store/dbstudio*.go && go test ./internal/dbstudio -count=1`
Expected: PASS/skips documented.

```bash
git add internal/dbstudio internal/store internal/server
git commit -m "feat(dbstudio): publish governance connections, grants, canaries and status"
```

---

### Task 7: Wire controller synchronization and revocation lifecycle

**Files:**
- Create: `internal/dbstudio/reconciler.go`
- Modify: `internal/controller/engine.go` (or controller plugin hook file) to call reconciler on interval and hooks after user/resource/role mutations if available
- Modify: `internal/server/` mutation handlers or services to trigger asynchronous sync for critical changes (user disable/delete, role assignment changes, resource delete)
- Test: `internal/dbstudio/reconciler_test.go`, controller tests

**Interfaces:**
- `func NewReconciler(...) *Reconciler`
- `func (r *Reconciler) SyncTenant(ctx context.Context, tenantUID string) error` — builds projection, ensures read-only users/passwords, seals credentials, applies publisher, publishes revocations for disabled/deleted users; periodic run with `reconcileIntervalSeconds` setting lower bound.
- `func (r *Reconciler) OnUserDisabled(ctx, tenantUID, principalUID string) error` etc. (thin wrappers calling sync + revocation).
- Reconcile read-only user lifecycle: create/rotate password when connection appears/credential key changes; drop `mc_ro_<hash>` when connection/resource gone. Treat unreachable DB as skip/degraded with diagnostic, do not fail whole tenant projection if one DB is down? Publish available connections and record skip reason; never publish unsealed plaintext.

- [ ] **Step 1: Write failing tests**
  - Fake/publisher test: resource added → connection + read-only user ensured; resource removed → connection deleted and DB user revoked; user disabled → grant removed + revocation row; second sync idempotent; DB error records degraded status without leaking secrets.
  - Controller test confirms SyncTenant called on loop/tick under leader/lease.

- [ ] **Step 2: Implement, verify, commit**

Run: `gofmt -w internal/dbstudio internal/controller && go test ./internal/dbstudio ./internal/controller -count=1`
Expected: PASS.

```bash
git add internal/dbstudio internal/controller internal/server
git commit -m "feat(dbstudio): reconcile tenant grants, credentials and revocations"
```

---

### Task 8: Expose DB Studio APIs, platform service entry and portal/CLI surfaces

**Files:**
- Create/modify: `internal/server/dbstudio_handlers.go`
- Modify: `internal/server/server.go` (register routes under `/api/v1/tenants/{tenant}/dbstudio/...`)
- Modify: `internal/server/platform_services.go` (add `dbstudio` entry: category Données, capabilities postgresql/mariadb/read-only/governance/oidc/audit, endpoint template `https://db.{tenant}.{internalDomain}`)
- Modify: `internal/server/shared_access.go` or add dbstudio access in platform service API (do not add to `DefaultSharedServiceIDs` unless accounts are actually needed; Studio accounts come from OIDC)
- Modify: `portal/src/lib/screens/PlatformServicesScreen.svelte` (card/status/open button for dbstudio; no secrets)
- Create/modify: `internal/cli/commands_dbstudio.go` (or existing platform commands file) with `minicloud platform dbstudio status|connections|config|resync`
- Test: `internal/server/dbstudio_handlers_test.go`, `internal/cli/*_test.go`, `portal/src/lib/portalApi.test.mjs`/build check

**Interfaces:**
- Routes and permissions:
  - `GET /api/v1/tenants/{tenant}/dbstudio/config` (`settings/read`)
  - `PUT /api/v1/tenants/{tenant}/dbstudio/config` (`settings/manage`, validate URL/schema/instance id; never accept secrets)
  - `GET .../dbstudio/connections` (`shared/dbstudio/use`; returns only safe connection metadata for caller based on grants/projection; no definitions containing secrets, no envelopes)
  - `GET .../dbstudio/status` (`settings/read`; governance freshness, heartbeat, canary, skipped summary)
  - `GET .../dbstudio/activity` (`audit/read`; redacted query event view paginated, no bind values/results)
  - `POST .../dbstudio/resync` (`settings/manage`; triggers `Reconciler.SyncTenant`, audit `dbstudio.resync`)
- `platformServices()` includes `dbstudio`; portal displays link configured URL (escaped; no open redirect) and status.
- CLI output JSON/table; no secrets; `connections` filters to current user and returns nothing unauthorized.

- [ ] **Step 1: Write failing API/permission/leak tests**
  - Reader without dbstudio action gets 403; user with action gets only granted connections; service principal cannot call connections as user; config PUT rejects invalid URL/schema/secret keys; status/activity contain no credentials/envelopes; OpenAPI path test and admin matrix component check.
- [ ] **Step 2: Run failing tests**

Run: `go test ./internal/server -run 'TestDBStudio' -count=1`
Expected: FAIL.

- [ ] **Step 3: Implement handlers, routes, platform service and portal/CLI**
  - Register routes idempotently; ensure server OpenAPI `/api/v1/openapi.json` includes them if generated manually.
  - In portal, extend `PlatformServicesScreen.svelte` to render DB Studio service; open external URL from config; avoid putting any secret in `app` state.
  - Add CLI commands and tests.
- [ ] **Step 4: Verify, update portal check/build, commit**

Run: `gofmt -w internal/server internal/cli && go test ./internal/server ./internal/cli -count=1 && (cd portal && npm run check && npm run build)`
Expected: PASS.

```bash
git add internal/server internal/cli portal/src/lib/screens/PlatformServicesScreen.svelte portal/src/lib/portalApi.test.mjs
git commit -m "feat(dbstudio): expose platform service API, portal link and CLI"
```

---

### Task 9: External LibreDB deployment contract, config rendering and operations docs

**Files:**
- Create: `examples/libredb-studio/README.md`
- Create: `examples/libredb-studio/docker-compose.yml` (PostgreSQL 15+ governance/storage + pinned LibreDB Studio placeholder image, no secrets, env file comments)
- Create: `examples/libredb-studio/studio.env.example` (placeholders only, no real secret)
- Create/modify: `internal/cli/commands_dbstudio.go` (optional `keygen`/`print-env` command using `lsb1.GenerateKeyPair`; never print private key by default? print keyring path guidance)
- Create: `docs/operations/libredb-studio.md` (architecture, prerequisites, env variables, keyring/chmod/permissions, OIDC setup, network/TLS, governance schema migration, backup/escrow/key rotation, version pin/upgrade, limits)
- Modify: `docs/README.md`, `docs/architecture.md`, `docs/operations/shared-services.md` or relevant docs links; update `docs/reference/admin-surface-matrix.md` if required by tests.
- Test: `./scripts/scan-secrets.sh .`, docs link checker (existing integration tests).

- [ ] **Step 1: Draft reference files and docs from the design**
  Include exact Studio env list from the spec (`NEXT_PUBLIC_AUTH_PROVIDER=oidc`, OIDC, governance, storage, `GOVERNANCE_ALLOWED_ENGINES=postgres,mysql`, `GOVERNANCE_PRIVATE_KEYS_FILE`, `AUTH_COOKIE_SECURE=true`, `ALLOW_CUSTOM_CONNECTIONS=false`, disabled samples/agent/MCP/LLM). Note that `ADMIN_PASSWORD`/`USER_PASSWORD`/`LAUNCH_TOKEN_SECRET` must be unset in governance mode.
- [ ] **Step 2: Document security/runbook**
  Keyring file mode `0400` uid `1001`, public key/kid registration, canary check, backup governance DB and keyring escrow, key rotation, contract upgrade/version pin, revocation/audit semantics, DB network placement.
- [ ] **Step 3: Verify docs and commit**

Run: `./scripts/scan-secrets.sh . && go test ./internal/integration -run 'TestAdminSurface|TestFinalConvergence' -count=1`
Expected: PASS.

```bash
git add examples/libredb-studio docs internal/cli/commands_dbstudio.go
git commit -m "docs(dbstudio): document external LibreDB deployment and operations"
```

---

### Task 10: End-to-end verification and hardening tests

**Files:**
- Add: `internal/dbstudio/e2e_test.go` (gated by `MINICLOUD_TEST_GOVERNANCE_DSN` and/or external Studio URL)
- Add/Modify: `scripts/` smoke script only if needed (e.g. `scripts/dbstudio-smoke.sh` with env-gated container compose; no secret literal)
- Modify: tests for query audit projection, canary/health, key rotation, OpenAPI/matrix docs.

- [ ] **Step 1: Add contract conformance test against real PostgreSQL 15+**
  Use vendored `contract-v1.json` statements: create schema/roles, run migrations, assert `bridge` objects/columns/grants per manifest, run snapshot statements as `libredb_studio` (SELECT grant) and ensure forbidden actions fail; run heartbeat/query event insert and `NOTIFY` listener test; test `trim_query_events`.
- [ ] **Step 2: Add end-to-end governance smoke**
  Start external Studio container (test environment only, pinned image) + Postgres; configure MiniCloud OIDC client; create one Postgres and one MariaDB resource; publish projection; login via test OIDC flow (or browser Playwright) and assert auto connection list, SELECT success, write denied, grant revocation closes session/list, query event captured redacted.
  If external container unavailable in the test environment, skip with explicit reason and document manual smoke command.
- [ ] **Step 3: Run full verification**

Run:
```bash
./scripts/scan-secrets.sh .
go test ./... && go vet ./...
(cd provider-opentofu && go test ./... && go vet ./...)
(cd portal && npm run check && npm run build)
./scripts/ci_local.sh
graphify update .
```
Expected: all PASS; verify no secrets in logs/artifacts; visually verify portal status/open link and LibreDB SSO flow if Studio available.

- [ ] **Step 4: Commit**

```bash
git add internal/dbstudio internal/integration docs scripts
git commit -m "test(dbstudio): verify governance contract and read-only end-to-end flow"
```
