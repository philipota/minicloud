# Platform Integration & Jobs Foundation Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the generic ServiceController/IntegrationAdapter contract, persistent asynchronous job scheduler, directory projection foundation (profile, roles, backfill, tombstones, unconfigured-adapter skip) and job status surfaces, without Git-specific behavior.

**Architecture:** Add `internal/integration` for service descriptors and capability contracts, `internal/jobs` for a persistent scheduler with handlers, retries/backoff, manual jobs and audited runs, and new Ent tables for `JobDefinition`/`JobRun`. Extend `sharedservices.Account` and the shared-account registry so directory sync runs asynchronously from jobs with full profiles, effective groups, roles and deletion tombstones. Wire the scheduler into the controller/server via existing bootstrap and expose API/CLI/portal status.

**Tech Stack:** Go 1.27, Ent ORM (`go tool ent generate ./schema`), existing SQLite/MariaDB/PostgreSQL store, existing audit/settings/RBAC, SvelteKit portal, Go CLI/OpenTofu client tests.

**Spec:** `docs/superpowers/specs/2026-12-27-platform-integration-jobs-design.md`

## Global Constraints

- The foundation must not contain Git/Forgejo-specific logic; all adapters are generic capability contracts.
- No secret ever appears in job definitions, job runs, errors, audit events, API responses or tests: sanitize errors with the existing redaction approach before persisting/reporting.
- Existing `chat`, `meet`, `drive`, `vpn` behavior remains compatible; removing synchronous adapter calls must be covered by updated tests.
- Job execution is at-least-once and idempotent; retries are bounded by backoff; failures are isolated by job/scope.
- New Go code must pass `gofmt`, `go test ./...`, `go vet ./...`, `./scripts/scan-secrets.sh .`, and `graphify update .`.
- Do not stage/modify `AGENTS.md` or `.opencode/agents/` unless explicitly requested.

## Review Focus

- An unconfigured shared-service adapter (for example Git without a bridge) must not create failures/audit spam in the controller; its accounts remain registered and resync reports `not_configured`.
- Deleting a tenant user while the backend is down keeps a `Deleted` tombstone that is retried by jobs until backend confirmation, then purged; repositories/content are never deleted by the scheduler.
- A failed job attempt must not lose the cursor or skip other jobs/scopes; manual trigger while a job is running must queue rather than run concurrently.
- Error redaction must cover bearer/token/password/secret fragments across `JobRun.error` and audit details.
- Directory profile resolution must use `EffectiveGroups` (explicit + claim + nested groups) and never expose `passwordHash`/secret fields in accounts API.

---

### Task 1: Add generic integration descriptors and capability contracts

**Files:**
- Create: `internal/integration/model.go`
- Create: `internal/integration/contracts.go`
- Create: `internal/integration/registry.go`
- Test: `internal/integration/model_test.go`
- Test: `internal/integration/registry_test.go`

**Interfaces:**
- Produces:
  - `type Kind string` with `KindSaaS`, `KindPaaS`, `KindNative`
  - `type Capability string` with `CapabilityOIDC`, `CapabilityDirectorySync`, `CapabilityRoles`, `CapabilityCredentials`, `CapabilityPolicy`, `CapabilityProbe`, `CapabilityBackup`, `CapabilityReconcile`, `CapabilityBreakGlass`
  - `ServiceIntegration{ServiceID, InstanceID, TenantUID string; Kind Kind; Capabilities []Capability; Endpoints []string; Config map[string]any; SecretRefs map[string]string}`
  - `func (i ServiceIntegration) Has(c Capability) bool`, `func (i ServiceIntegration) Validate() error`
  - `DirectoryAccount{UID, TenantUID, PrincipalUID, ServiceID, ExternalID, Status, Name, Email string; Groups, Roles []string; Disabled bool; Quota int64}`
  - `DirectoryDesiredState{Integration ServiceIntegration; Accounts []DirectoryAccount}`
  - `DirectoryObservedState{Observed bool; Accounts []DirectoryAccount}`
  - `DirectoryApplyResult{Processed, Succeeded, Failed, Skipped int}`
  - `type DirectoryApplier interface { ApplyDirectory(ctx context.Context, desired DirectoryDesiredState) (DirectoryApplyResult, error) }`
  - `type DirectoryObserver interface { ObserveDirectory(ctx context.Context, integration ServiceIntegration) (DirectoryObservedState, error) }`
  - `type ProbeResult struct { Healthy bool; Message string }`
  - `type ProbeAdapter interface { Probe(ctx context.Context, integration ServiceIntegration) (ProbeResult, error) }`
  - `Registry` with `NewRegistry()`, `Register(binding Binding) error`, `Get(serviceID, instanceID string) (Binding, bool)`, `List() []Binding`; `Binding{Integration ServiceIntegration; Directory DirectoryApplier; Observer DirectoryObserver; Probe ProbeAdapter}`

- [ ] **Step 1: Write failing tests**

`internal/integration/model_test.go`:

```go
func TestServiceIntegrationValidateAndCapabilities(t *testing.T) {
    i := ServiceIntegration{ServiceID: "chat", InstanceID: "shared", Kind: KindSaaS, TenantUID: "t1", Capabilities: []Capability{CapabilityOIDC, CapabilityDirectorySync}}
    if err := i.Validate(); err != nil { t.Fatal(err) }
    if !i.Has(CapabilityOIDC) || i.Has(CapabilityBackup) { t.Fatalf("capabilities=%v", i.Capabilities) }
    bad := ServiceIntegration{ServiceID: "", InstanceID: "shared", Kind: KindSaaS}
    if err := bad.Validate(); err == nil { t.Fatal("empty serviceId accepted") }
    if err := (ServiceIntegration{ServiceID: "x", InstanceID: "i", Kind: "bad"}).Validate(); err == nil { t.Fatal("unknown kind accepted") }
    dup := ServiceIntegration{ServiceID: "x", InstanceID: "i", Kind: KindNative, Capabilities: []Capability{CapabilityOIDC, CapabilityOIDC}}
    if err := dup.Validate(); err == nil { t.Fatal("duplicate capability accepted") }
}
```

`internal/integration/registry_test.go`:

```go
func TestRegistryRejectsDuplicatesAndListsDeterministically(t *testing.T) {
    r := NewRegistry()
    b := Binding{Integration: ServiceIntegration{ServiceID: "s3", InstanceID: "bucket", Kind: KindPaaS}}
    if err := r.Register(b); err != nil { t.Fatal(err) }
    if err := r.Register(b); err == nil { t.Fatal("duplicate binding accepted") }
    if _, ok := r.Get("s3", "bucket"); !ok { t.Fatal("binding not found") }
    r.Register(Binding{Integration: ServiceIntegration{ServiceID: "chat", InstanceID: "shared", Kind: KindSaaS}})
    list := r.List()
    if len(list) != 2 || list[0].Integration.ServiceID != "chat" { t.Fatalf("list=%+v", list) }
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/integration -count=1`
Expected: FAIL (package/functions undefined).

- [ ] **Step 3: Implement model, contracts and registry**

Implement the types above. `Validate()` requires non-empty trimmed `ServiceID`/`InstanceID`, a known `Kind`, and rejects duplicate capabilities; `Registry` stores by `serviceID + "/" + instanceID`, rejects empty/duplicate keys, and `List()` sorts by serviceID then instanceID. `SecretsRefs` values are references only; no validation of secret values.

- [ ] **Step 4: Run test and commit**

Run: `gofmt -w internal/integration && go test ./internal/integration -count=1`
Expected: PASS.

```bash
git add internal/integration
git commit -m "feat(integration): add generic service integration contracts"
```

---

### Task 2: Add persistent JobDefinition and JobRun storage

**Files:**
- Create: `internal/store/ent/schema/jobdefinition.go`
- Create: `internal/store/ent/schema/jobrun.go`
- Modify: `internal/domain/model.go` (add `JobDefinition`, `JobRun`, `JobDefinitionUpdate`)
- Modify: `internal/store/jobs.go` (new)
- Regenerate: `internal/store/ent/...` via `go generate ./internal/store/ent`
- Test: `internal/store/jobs_test.go`

**Interfaces:**
- Produces:
  - `domain.JobDefinition{JobName, ScopeKey, Status, LastError, Cursor string; IntervalSeconds, BatchSize, FailureCount int; Enabled bool; NextRunAt time.Time; LastRunAt, LastSucceededAt *time.Time; CreatedAt, UpdatedAt time.Time}`
  - `domain.JobDefinitionUpdate{NextRunAt time.Time; Cursor, LastStatus, LastError string; FailureCount int; LastRunAt *time.Time; LastSucceededAt *time.Time}`
  - `domain.JobRun{UID, JobName, ScopeKey, Trigger, Status, CursorBefore, CursorAfter, Error string; Processed, Succeeded, Failed, Skipped, Attempt int; StartedAt, FinishedAt *time.Time; CreatedAt, UpdatedAt time.Time}`
  - Store methods:
    - `EnsureJobDefinition(ctx, def domain.JobDefinition) error` (insert if key absent, never overwrite runtime state)
    - `GetJobDefinition(ctx, jobName, scopeKey string) (domain.JobDefinition, error)`
    - `ListJobDefinitions(ctx) ([]domain.JobDefinition, error)`
    - `ListDueJobDefinitions(ctx, now time.Time, limit int) ([]domain.JobDefinition, error)`
    - `UpdateJobDefinition(ctx, jobName, scopeKey string, upd domain.JobDefinitionUpdate) error`
    - `CreateJobRun(ctx, run domain.JobRun) (domain.JobRun, error)`
    - `UpdateJobRun(ctx, run domain.JobRun) error`
    - `GetJobRun(ctx, uid string) (domain.JobRun, error)`
    - `ListQueuedJobRuns(ctx, limit int) ([]domain.JobRun, error)`
    - `ListJobRuns(ctx, jobName, scopeKey string, limit int) ([]domain.JobRun, error)`
    - `PurgeJobRuns(ctx, before time.Time) (int64, error)`

- [ ] **Step 1: Write failing store tests**

`internal/store/jobs_test.go`: open a temp SQLite store (`store.Open("file:"+filepath.Join(t.TempDir(),"state.db"))`, `Migrate`), then test:
- `EnsureJobDefinition` creates once, second call does not reset `NextRunAt`/`Cursor`;
- `ListDueJobDefinitions` returns only enabled definitions with `NextRunAt <= now`, ordered by `NextRunAt` then key, respecting limit;
- `UpdateJobDefinition` persists cursor/backoff/failure count/last success;
- `CreateJobRun` defaults `UID` via `domain.NewUID()` when empty, forces status `queued` when empty, `UpdateJobRun` persists counters/error/times;
- `ListQueuedJobRuns` returns queued runs oldest first; `ListJobRuns` filters by job/scope and limit; `PurgeJobRuns` deletes finished runs older than cutoff and returns count, preserving queued/running runs.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/store -run JobDefinition -count=1`
Expected: FAIL (unknown types/methods).

- [ ] **Step 3: Add Ent schemas and store implementation**

`jobdefinition.go`: table `job_definitions`; fields `job_name` max 64, `scope_key` max 128, `interval_seconds` int default 30, `batch_size` int default 100, `enabled` bool default true, `cursor` string max 512 default `""`, `status` max 32 default `"pending"`, `last_error` max 1024 default `""`, `failure_count` int default 0, `next_run_at` time, `last_run_at`/`last_succeeded_at` optional nillable time, `created_at`, `updated_at`; unique index `job_name, scope_key`; index `enabled, next_run_at`.

`jobrun.go`: table `job_runs`; fields `uid` max 64 unique, `job_name` max 64, `scope_key` max 128, `trigger` max 16, `status` max 16 (default `"queued"`), `attempt` int default 1, `cursor_before`/`cursor_after` max 512 default `""`, counters int default 0, `error` max 1024 default `""`, optional nillable `started_at`/`finished_at`, `created_at`, `updated_at`; indexes `job_name, scope_key, created_at` and `status, created_at`.

Implement `internal/store/jobs.go` using generated ent builders; map `entIsNotFound` to `ErrNotFound`; use `nowUTC()` for timestamps when zero; clamp `limit` default 50 max 500; enforce `job_name/scope_key` non-empty.

- [ ] **Step 4: Run codegen, test and commit**

Run:
```bash
go generate ./internal/store/ent
gofmt -w internal/domain/model.go internal/store/jobs.go internal/store/ent
go test ./internal/store -run 'JobDefinition|JobRun' -count=1
```
Expected: PASS.

```bash
git add internal/domain/model.go internal/store/jobs.go internal/store/ent
git commit -m "feat(store): add persistent background job state"
```

---

### Task 3: Add generic job scheduler with retries, manual queue and sanitized errors

**Files:**
- Create: `internal/jobs/handler.go`
- Create: `internal/jobs/scheduler.go`
- Create: `internal/jobs/redact.go`
- Test: `internal/jobs/scheduler_test.go`

**Interfaces:**
- Produces:
  - `type Scope struct { Key, TenantUID, InstanceUID string }`
  - `type Result struct { Processed, Succeeded, Failed, Skipped int; Cursor string }`
  - `type Handler interface { Name() string; DefaultInterval() time.Duration; DefaultBatchSize() int; Scopes(ctx context.Context) ([]Scope, error); Run(ctx context.Context, scope Scope, cursor string) (Result, error) }`
  - `type Report struct { Definitions int; Due int; Runs int; Succeeded int; Failed int; Errors []string }`
  - `type Scheduler struct { Store *store.Store; Audit *audit.Logger; Now func() time.Time }`
  - `func NewScheduler(st *store.Store, al *audit.Logger) *Scheduler`
  - `func (s *Scheduler) Register(h Handler) error`
  - `func (s *Scheduler) RunOnce(ctx context.Context, now time.Time) (Report, error)`
  - `func (s *Scheduler) Trigger(ctx context.Context, jobName, scopeKey, actor string) (domain.JobRun, error)`
  - `func (s *Scheduler) List(ctx context.Context) ([]domain.JobDefinition, error)` and `ListRuns(ctx, jobName, scopeKey string, limit int) ([]domain.JobRun, error)`

- [ ] **Step 1: Write failing scheduler tests**

Using a real temp SQLite store and fake handler:
- `TestSchedulerSeedsRunsAndAdvancesCursor`: handler Scopes returns `[{Key:"tenant:t1", TenantUID:"t1"}]`; first `RunOnce(now)` creates definition (`NextRunAt=now` initial not due? Define `EnsureJobDefinition` seeds with `NextRunAt = now.Add(-time.Second)` or scheduler treats zero next_run as due) and executes once preserving cursor `c1`; second `RunOnce(now+1s)` with interval 30s does not run; third at `now+31s` runs with cursor `c1`.
- `TestSchedulerFailureBacksOffAndSanitizesError`: handler returns an error containing a deliberately fake bearer token and credential assignment generated in the test (never real credential material); `RunOnce` persists the redacted error and sets `FailureCount=1` and `NextRunAt=now+backoff`; next due attempt failure increments and backoff grows capped at 15m; success resets failure count/cursor.
- `TestSchedulerManualTriggerQueuesAndRuns`: `Trigger` creates queued `JobRun` with `Trigger:"manual"`; `RunOnce` executes queued run even when definition not due; queued run while another run same definition? test status ordering.
- `TestSchedulerScopeIsolationAndLimit`: two scopes, one handler failure does not prevent the other scope from running; `DefaultBatchSize`/store limit respected; `Report` counters correct; audit has no secret.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/jobs -count=1`
Expected: FAIL (package/symbols undefined).

- [ ] **Step 3: Implement scheduler**

`Scheduler.RunOnce`:
1. `now` zero -> `time.Now().UTC()`.
2. For each registered handler sorted by name, call `Scopes(ctx)`; `EnsureJobDefinition` for each scope with `JobName`, `ScopeKey`, `IntervalSeconds` from `DefaultInterval()` (min 5s), `BatchSize` from `DefaultBatchSize()` (default 100), `Enabled:true`, `NextRunAt: now` (a newly inserted definition is due immediately), `Status:"pending"`.
3. Process queued manual runs oldest first: set `running`, `StartedAt`, call handler; missing handler marks failed sanitized.
4. Process due definitions (`ListDueJobDefinitions(now, 32)`): create `JobRun` with `Trigger:"schedule"`, `CursorBefore=def.Cursor`, execute handler; update run and definition:
   - success: `Status:"succeeded"`, cursor from result if non-empty, `NextRunAt = now + interval`, `FailureCount=0`, `LastStatus="succeeded"`, `LastSucceededAt=now`, `LastError=""`;
   - failure: sanitized error, `Status:"failed"`, `FailureCount++`, backoff `= interval * 2^(FailureCount-1)` capped at `15 * time.Minute`, `NextRunAt=now+backoff`, `LastStatus="failed"`.
   - `Result` counters copied into run; `Processed/Succeeded/Failed/Skipped` report totals.
5. `Trigger` validates handler exists and definition exists for job/scope; creates queued run with fresh UID, `CreatedAt=UpdatedAt=now`, `Trigger:"manual"`; returns it.
6. Error sanitizer: implement `jobs.SanitizeError(err error) string` in `internal/jobs/redact.go` (same redaction rules as the shared-services sanitizer, 512-char cap, no duplicated regex block in scheduler); use it for all run/audit errors. Audit `jobs.run.manual` on Trigger and `jobs.run` on terminal success/failure only when status transitions/action occurs; no secrets.

- [ ] **Step 4: Run tests and commit**

Run: `gofmt -w internal/jobs && go test ./internal/jobs -count=1`
Expected: PASS.

```bash
git add internal/jobs
git commit -m "feat(jobs): add persistent scheduler with retries and manual runs"
```

---

### Task 4: Wire the scheduler into controller and bootstrap

**Files:**
- Modify: `internal/controller/controller.go` (Deps add `Jobs *jobs.Scheduler`; Report add `Jobs jobs.Report`; call `RunOnce`)
- Modify: `internal/controller/shared_services.go` (`sanitizeSharedServiceError` delegates to `jobs.SanitizeError` from Task 3; remove duplicate regex block)
- Modify: `internal/bootstrap/bootstrap.go` (construct scheduler for server/controller; expose shared-services runtime builder to controller if needed in Task 7)
- Modify: `internal/server/server.go` (Deps add `Jobs *jobs.Scheduler`; store for API in Task 8)
- Test: `internal/controller/controller_jobs_test.go`

**Interfaces:**
- Produces:
  - `controller.Deps.Jobs *jobs.Scheduler`
  - `controller.Report.Jobs jobs.Report`
  - `server.Deps.Jobs *jobs.Scheduler`

- [ ] **Step 1: Write failing controller test**

`internal/controller/controller_jobs_test.go`:
- Construct engine via existing test setup with a real temp store and a `jobs.Scheduler` containing a fake handler for scope `platform`.
- Call `eng.RunOnce(ctx, fixedNow)` and assert `report.Jobs.Runs == 1`, `report.Jobs.Succeeded == 1`, definition exists and next run advanced.
- Call `eng.RunOnce(ctx, fixedNow.Add(time.Second))` and assert no duplicate run (`report.Jobs.Runs == 0` before interval).
- Also test nil `Deps.Jobs` does not break existing `RunOnce` behavior.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/controller -run TestControllerRunsScheduledJobs -count=1`
Expected: FAIL (Deps/Report fields missing).

- [ ] **Step 3: Implement wiring**

In `controller.Engine.RunOnce`, after shared/DBStudio and before or after resource reconcile, if `e.deps.Jobs != nil` call `report.Jobs, _ = e.deps.Jobs.RunOnce(workCtx, now)` (do not fail whole tick on job errors; report errors). In `bootstrap.OpenServer` and `OpenController`, create `jobs.NewScheduler(st, al)` and pass in Deps. Ensure tests constructing Deps without Jobs continue to compile with nil.

- [ ] **Step 4: Run tests and commit**

Run: `gofmt -w internal/controller/controller.go internal/controller/shared_services.go internal/bootstrap/bootstrap.go internal/server/server.go && go test ./internal/controller ./internal/server -run 'ControllerRuns|Server|Shared' -count=1`
Expected: PASS.

```bash
git add internal/controller/controller.go internal/controller/controller_jobs_test.go internal/controller/shared_services.go internal/bootstrap/bootstrap.go internal/server/server.go
git commit -m "feat(controller): run persistent job scheduler in autonomy loop"
```

---

### Task 5: Enrich shared-service profiles and add roles plumbing/backfill

**Files:**
- Modify: `internal/domain/model.go` (`SharedServiceAccount` add transient fields `Name`, `Email string; Groups, Roles []string` with `json:"-"`)
- Modify: `internal/sharedservices/adapters.go` (`Account` add `Roles []string`; `accountPayload` add `Roles []string`; `AccountFromDomain` copy profile fields)
- Modify: `internal/store/shared_services.go`
- Test: `internal/sharedservices/adapters_test.go`
- Test: `internal/store/shared_services_test.go`

**Interfaces:**
- Produces:
  - `sharedservices.Account` gains `Roles []string`; payload JSON gains `"roles"` (always array, empty slice when nil).
  - `Store.BackfillSharedServiceAccounts(ctx) (int, error)` idempotently creates missing `SharedServiceAccount` rows for every existing `kind=user` principal across all tenants using current `domain.DefaultSharedServiceIDs`; returns number created.
  - `Store.ListSharedServiceAccounts` fills `Name`, `Email`, `Groups` (from `EffectiveGroups`), and leaves `Roles` as stored/empty for now (Git plan will compute app roles per service).

- [ ] **Step 1: Write failing tests**

- `internal/sharedservices/adapters_test.go`: extend existing chat/drive payload assertion to include `roles` array; test `AccountFromDomain` copies transient Name/Email/Groups/Roles into `Account`; test nil Roles encodes as `[]`.
- `internal/store/shared_services_test.go`: create tenant/user, manually delete one shared account row, call `BackfillSharedServiceAccounts`; assert it recreates only missing row, second call creates 0; create explicit group and nested membership via `AddGroupMember`, call `EffectiveGroups`, assert account listing includes effective group names, name/email populated, and no `json` serialization of transient fields (API JSON unchanged).

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/sharedservices ./internal/store -run 'Profile|Roles|Backfill|Effective' -count=1`
Expected: FAIL (fields/functions missing).

- [ ] **Step 3: Implement profile/roles plumbing and backfill**

Copy transient fields in `AccountFromDomain`; `baseAccountPayload` include `Roles` copy (empty non-nil slice). In `store/shared_services.go` add helper `enrichSharedServiceAccount(ctx, row)` using `GetPrincipal` and `EffectiveGroups`; update `ListSharedServiceAccounts` to populate fields; add `BackfillSharedServiceAccounts` using `ListTenants` + `ListPrincipals` or ent principal user query and `syncSharedServiceAccountsForPrincipal`; keep `json:"-"` on transient fields. `internal/domain/model.go` transient fields must not alter API JSON snapshots/tests.

- [ ] **Step 4: Run tests and commit**

Run: `gofmt -w internal/domain/model.go internal/sharedservices/adapters.go internal/store/shared_services.go && go test ./internal/sharedservices ./internal/store -count=1`
Expected: PASS.

```bash
git add internal/domain/model.go internal/sharedservices/adapters.go internal/store/shared_services.go internal/sharedservices/adapters_test.go internal/store/shared_services_test.go
git commit -m "feat(sharedservices): enrich account profiles and add backfill"
```

---

### Task 6: Add deletion tombstones, async user lifecycle and unconfigured-adapter skip

**Files:**
- Modify: `internal/store/identity.go` (`DeletePrincipal` mark shared accounts `Deleted` with tombstone timestamp instead of deleting rows; add `PurgeSharedServiceAccount`)
- Modify: `internal/store/shared_services.go` (`MarkSharedServiceAccountsDeleted`, `DeleteSharedServiceAccount`/purge; `ListSharedServiceAccounts` excludes `Deleted` by default? add `includeDeleted bool` or separate `ListSharedServiceAccountsAll`)
- Modify: `internal/sharedservices/runtime.go` (`ServiceIDs` exists; add `Configured(serviceID string) bool` alias)
- Modify: `internal/controller/shared_services.go` (skip accounts for unconfigured adapters; purge tombstone after successful delete; report `Skipped`)
- Modify: `internal/server/local_users.go` (remove synchronous `syncSharedServiceAccounts` / `deleteSharedServiceAccounts` calls; desired state/tombstone is authoritative; table gets updated via store helpers)
- Modify: `internal/server/shared_services_lifecycle.go` (keep helper for tests? if unused remove or leave but no handler invocation)
- Test: `internal/controller/shared_services_test.go`
- Test: `internal/store/shared_services_test.go`
- Test: `internal/server/shared_services_test.go` / local_users test

**Interfaces:**
- Produces:
  - `sharedservices.Runtime.Configured(serviceID string) bool`
  - `domain.SharedServiceAccount` tombstone uses `Status == "Deleted"`; existing `CreatedAt`/`UpdatedAt` remain.
  - `Store.MarkSharedServiceAccountsDeleted(ctx, tenantUID, principalUID string) error`
  - `Store.PurgeSharedServiceAccount(ctx, uid string) error`
  - `Store.ListSharedServiceAccountsAll(ctx, tenantUID, serviceID string) ([]domain.SharedServiceAccount, error)` (includes `Deleted` and applies the same profile/name/email/effective-groups enrichment as `ListSharedServiceAccounts`); existing `ListSharedServiceAccounts` hides `Deleted` so API/list unchanged.
  - `controller.SharedServicesReport` gains `Skipped int` (additive JSON).

- [ ] **Step 1: Write failing tests**

- Controller test with fake runtime implementing `Configured("chat") bool`; create accounts for `chat` and `not_configured`, call `reconcileSharedServices`; assert only chat synced, not_configured skipped, zero failures/audit events.
- Tombstone test: create user/accounts, call `DeletePrincipal`; assert `ListSharedServiceAccounts` (API) no longer returns rows but `ListSharedServiceAccountsAll` returns status `Deleted`; controller with fake runtime success calls `Sync` for Deleted, then purges row; a failing fake runtime leaves row for retry.
- Server local-user deletion test with runtime adapter configured: creating/updating/deleting user must not call adapter synchronously inside HTTP handler; adapter call count remains zero until controller/job runs; deletion returns 204/expected status.
- Error/audit test ensures repeated ticks do not audit unconfigured skip.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/controller ./internal/store ./internal/server -run 'Shared|Tombstone|Unconfigured|Lifecycle' -count=1`
Expected: FAIL (missing methods/semantics).

- [ ] **Step 3: Implement tombstones, skip and async writes**

- In `store/identity.go` `DeletePrincipal` transaction update shared account rows for principal to status `Deleted` and `UpdatedAt`; do not delete them before backend confirmation.
- In `store/shared_services.go`: `syncSharedServiceAccountsForPrincipal` should not resurrect `Deleted` rows for an existing principal? It queries existing including Deleted; if principal exists active, status Active; deletion uses Mark... after principal deletion; implement explicit `MarkSharedServiceAccountsDeleted` called by `DeletePrincipal` before principal delete (or inside transaction). `ListSharedServiceAccounts` filters `Status != "Deleted"`; `ListSharedServiceAccountsAll` returns all; `PurgeSharedServiceAccount` deletes by uid.
- In `sharedservices/runtime.go` add `Configured(serviceID string) bool { _, ok := r.Adapter(serviceID); return ok }`.
- In controller `reconcileSharedServices`: list via `ListSharedServiceAccountsAll`; skip (`report.Skipped++`) when runtime `Configured` false; for `Deleted` accounts call `rt.Sync` then `PurgeSharedServiceAccount`; for active/disabled call Sync; fail+audit on error as before.
- In server `local_users.go`: remove direct `s.syncSharedServiceAccounts` and `s.deleteSharedServiceAccounts` calls; store functions already update account status; deletion uses `DeletePrincipal` tombstone. Group/role changes don't need direct sync; scheduler recomputes.
- Keep lifecycle helper functions for compatibility tests or delete their calls; ensure no compile errors.

- [ ] **Step 4: Run tests and commit**

Run: `gofmt -w internal/store internal/sharedservices/runtime.go internal/controller/shared_services.go internal/server/local_users.go internal/server/shared_services_lifecycle.go && go test ./internal/store ./internal/sharedservices ./internal/controller ./internal/server -run 'Shared|Tombstone|Unconfigured|Lifecycle|LocalUser' -count=1`
Expected: PASS.

```bash
git add internal/store internal/sharedservices/runtime.go internal/controller/shared_services.go internal/controller/shared_services_test.go internal/server/local_users.go internal/server/shared_services_lifecycle.go internal/server/shared_services_test.go
git commit -m "feat(sharedservices): make account lifecycle async and retryable"
```

---

### Task 7: Register the shared-services directory-sync job handler and backfill

**Files:**
- Create: `internal/sharedservices/env.go` (move/extract `RuntimeFromEnv` used by server and bootstrap)
- Modify: `internal/server/shared_services_lifecycle.go` (delegate env runtime bootstrap to sharedservices/env.go)
- Create: `internal/jobs/shared_directory.go` (handler wrapping `sharedservices.Runtime` + store + profile resolver)
- Modify: `internal/bootstrap/bootstrap.go` (OpenController builds shared runtime and registers handler on scheduler; OpenServer same)
- Test: `internal/jobs/shared_directory_test.go`
- Test: `internal/bootstrap/bootstrap_test.go` (if needed; or controller integration)

**Interfaces:**
- Produces:
  - `sharedservices.EnvRuntimeConfig()`? Exact: `func RuntimeFromEnv() (*Runtime, error)` in `internal/sharedservices/env.go`, reading existing `MINICLOUD_CHAT_*`, `MINICLOUD_DRIVE_*`, `MINICLOUD_MEET_*`, `MINICLOUD_VPN_*` variables; returns `nil, nil` when no adapters configured (same semantics as current server helper).
  - `jobs.NewSharedDirectoryHandler(st *store.Store, rt *sharedservices.Runtime) *SharedDirectoryHandler` implementing `jobs.Handler` with `Name() == "directory-sync-shared"`, interval 30s, batch 500.
  - `SharedDirectoryHandler.Scopes` returns one `Scope{Key:"platform"}` (single platform scope; accounts query across tenants).
  - `SharedDirectoryHandler.Run`:
    1. Calls `sts.BackfillSharedServiceAccounts(ctx)` (idempotent; errors count failed).
    2. Lists all accounts via `ListSharedServiceAccountsAll` across tenants; for each account whose service runtime `Configured` true, calls `rt.Sync(ctx, account)` (deleted => runtime Delete then purge on success); for unconfigured service skip; result counters/cursor.
    3. Error aggregation sanitized; no secrets.

- [ ] **Step 1: Write failing handler tests**

`internal/jobs/shared_directory_test.go` using temp store + fake adapter runtime (implements `sharedservices.Adapter` with counters/error injection) attached via `sharedservices.NewRuntime(RuntimeConfig{Adapters: map[string]Adapter{"chat": fake}})`. Seed tenant/user and delete account row to test backfill; call handler Run; assert:
- missing accounts for `chat`/`meet` etc backfilled;
- configured chat adapter Ensure called with Name/Email/Groups populated;
- unconfigured services skipped with zero failed/audit;
- Deleted tombstone calls Delete and purges row only on success; failure retains row;
- error sanitization no `Bearer`/`password` leak.

Also test `sharedservices.RuntimeFromEnv()` honors existing env vars and returns nil when none (set/unset env in test).

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/jobs -run SharedDirectory -count=1`
Expected: FAIL.

- [ ] **Step 3: Implement env runtime and handler**

Move env wiring from `server/shared_services_lifecycle.go` into `internal/sharedservices/env.go` as `func RuntimeFromEnv() (*Runtime, error)`; server `sharedServicesRuntimeFromEnv()` calls it (keep behavior for tests: if err or no adapters returns nil). In handler, use a helper `resolveProfile` or rely on `store.ListSharedServiceAccountsAll` populating profile fields (implemented Task 5; ensure all-list also enriches). In bootstrap, create runtime once per process `rt, _ := sharedservices.RuntimeFromEnv()`, create scheduler with `jobs.NewScheduler(st, al)`, register handler, pass scheduler to server/controller; if runtime nil handler still registered but skips all adapters (no failures). Add controller integration test: bootstrap-like engine with handler + fake runtime executes job and calls adapter, report Jobs counters.

- [ ] **Step 4: Run tests and commit**

Run: `gofmt -w internal/sharedservices/env.go internal/jobs/shared_directory.go internal/server/shared_services_lifecycle.go internal/bootstrap/bootstrap.go && go test ./internal/jobs ./internal/server ./internal/bootstrap -run 'SharedDirectory|SharedServicesRuntime' -count=1`
Expected: PASS.

```bash
git add internal/sharedservices/env.go internal/jobs/shared_directory.go internal/jobs/shared_directory_test.go internal/server/shared_services_lifecycle.go internal/bootstrap/bootstrap.go
git commit -m "feat(jobs): run shared directory synchronization asynchronously"
```

---

### Task 8: Add the generic ServiceController reconciliation engine

**Files:**
- Create: `internal/integration/controller.go`
- Test: `internal/integration/controller_test.go`

**Interfaces:**
- Produces:
  - `type ReconcileResult struct { Observed, Drifted, Applied bool; Result DirectoryApplyResult; Reason string }`
  - `type Controller struct { Registry *Registry; Now func() time.Time }`
  - `func NewController(reg *Registry) *Controller`
  - `func (c *Controller) ReconcileDirectory(ctx context.Context, integration ServiceIntegration, desired []DirectoryAccount, repair bool) (ReconcileResult, error)`

- [ ] **Step 1: Write failing controller tests**

`internal/integration/controller_test.go` with fake applier/observer:
- Integration declares `CapabilityDirectorySync`; registry has Directory+Observer. Observer returns accounts equal to desired -> `Observed=true, Drifted=false, Applied=false`, applier not called.
- Observer returns different roles/groups -> `Drifted=true`; with `repair=false` applier not called; with `repair=true` applier called and `Applied=true`.
- Registry binding has Directory but no Observer -> `Observed=false, Drifted=false, Applied=true` (idempotent reapply), applier called.
- Integration missing `CapabilityDirectorySync` or no Directory adapter -> error; error never contains secret fields.
- `Now` deterministic clock used if result needs timestamps (if unused, keep field for future use and avoid dead code).

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/integration -run Controller -count=1`
Expected: FAIL (Controller undefined).

- [ ] **Step 3: Implement generic reconciliation**

Validate integration and binding; capability check; if Observer exists compare canonical desired vs observed accounts ordered by `ExternalID`/`UID` including Name, Email, Groups, Roles, Disabled, Status, Quota; drift reason lists field/count differences without secrets. Only call `ApplyDirectory` when repair is true or no Observer can verify state. Do not embed backend-specific branches.

- [ ] **Step 4: Run tests and commit**

Run: `gofmt -w internal/integration && go test ./internal/integration -count=1`
Expected: PASS.

```bash
git add internal/integration/controller.go internal/integration/controller_test.go
git commit -m "feat(integration): add generic service reconciliation controller"
```

---

### Task 9: Expose jobs API, CLI and portal status/trigger

**Files:**
- Create: `internal/server/jobs_handlers.go`
- Modify: `internal/server/server.go` (register routes; Deps already has Jobs)
- Test: `internal/server/jobs_test.go`
- Modify: `internal/cli/commands_core.go` (or create `internal/cli/commands_jobs.go` called from platform dispatch)
- Test: `internal/cli/commands_platform_test.go`
- Modify: `portal/src/lib/Portal.svelte`, `portal/src/lib/screens/PlatformServicesScreen.svelte`
- Test: `portal/src/lib/portalApi.test.mjs` or existing portal test file

**Interfaces:**
- Produces:
  - `GET /api/v1/jobs` (permission `settings/read`, tenant scope) returns `{"items":[{jobName, scopeKey, enabled, intervalSeconds, cursor, status, lastError, failureCount, nextRunAt, lastRunAt, lastSucceededAt}], "runs":[{uid, jobName, scopeKey, trigger, status, counters, error, startedAt, finishedAt, createdAt}]}`; `ListJobDefinitions` + recent runs limited 50; no secret fields.
  - `POST /api/v1/jobs/{name}/run` (permission `settings/manage`, tenant scope) body optional `{"scopeKey":"platform"}`; defaults to `"platform"`; calls `s.deps.Jobs.Trigger`; returns `202` with queued `JobRun` JSON; `404` unknown job/scope; `400` invalid body; audit `jobs.trigger` (expurgé).
  - CLI: `minicloudctl platform jobs list [--output table|json]` and `minicloudctl platform jobs run --name <job> [--scope <scope>]` using API; table columns `JOB, SCOPE, STATUS, INTERVAL, NEXT RUN, LAST RUN`.
  - Portal: `PlatformServicesScreen` loads `/api/v1/jobs`, renders a compact `Jobs récurrents` panel with job name/scope/status/last error and a `Lancer` button calling `POST /api/v1/jobs/{name}/run` with scope; refresh after trigger.

- [ ] **Step 1: Write failing tests**

- Server test: build env/server with scheduler & queued handler; owner GET `/api/v1/jobs` returns definition; reader can GET, reader POST returns 403; owner POST `/api/v1/jobs/{name}/run` returns 202 queued run with `trigger=manual`; unknown job 404; response contains no secret fragments; audit event recorded.
- CLI test with fake HTTP server: `platform jobs list --output table` prints definition row; `platform jobs run --name directory-sync-shared --scope platform` sends POST and prints run UID/status.
- Portal test: add API mock assertion for `/api/v1/jobs` and run action; ensure existing portal check/test passes (`PATH=/tmp/opencode/node/bin:$PATH npm --prefix portal run check && test`).

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/server -run Jobs -count=1 && go test ./internal/cli -run PlatformJobs -count=1`
Expected: FAIL.

- [ ] **Step 3: Implement routes, CLI and portal panel**

Add `RegisterJobRoutes` call in `server.routes` or directly register routes in `server.go`: use `s.auth` handlers with `s.deps.Store` / `s.deps.Jobs`; check tenant scope using `s.principal` and `s.forbid` `settings/read`/`settings/manage` at `Scope{Type: domain.ScopeTenant, TenantUID: p.TenantUID}`. Use JSON helpers `writeJSON`/`writeErr`/`decodeJSON`; never return internal secrets. In CLI add branch in `platform` command before usage error; use existing `writeCommandOutput`/Table style. In portal add state/actions and panel consistent with existing components; handle missing `app.jobs` gracefully.

- [ ] **Step 4: Run tests and commit**

Run: `gofmt -w internal/server internal/cli && go test ./internal/server ./internal/cli -run 'Jobs|PlatformJobs' -count=1 && PATH=/tmp/opencode/node/bin:$PATH npm --prefix portal run check`
Expected: PASS.

```bash
git add internal/server/jobs_handlers.go internal/server/server.go internal/server/jobs_test.go internal/cli/commands_core.go internal/cli/commands_jobs.go internal/cli/commands_platform_test.go portal/src/lib/Portal.svelte portal/src/lib/screens/PlatformServicesScreen.svelte portal/src/lib/portalApi.test.mjs
git commit -m "feat(jobs): expose job status and manual trigger surfaces"
```

---

### Task 10: Documentation, docs validation and final regression pass

**Files:**
- Modify: `docs/architecture.md` (mention ServiceIntegration/jobs foundation, link spec/plan)
- Modify: `docs/operations/shared-services.md` (async account lifecycle, tombstones, directory-sync-shared job, jobs API/CLI)
- Modify: `docs/reference/admin-surface-matrix.md` (jobs endpoints/CLI/portal)
- Modify: `docs/usage.md` (jobs commands)
- Test/verify: all commands below

- [ ] **Step 1: Update active documentation**

Document the generic foundation only (SaaS/PaaS/native model, IntegrationAdapter capabilities, persistent jobs categories/backoff/tombstones/revocation behavior, new jobs endpoints and CLI). Do not mention Git as implemented; reference Git design/plan as upcoming wave. Keep `docs/superpowers/` historical untouched except the already approved specs/plan.

- [ ] **Step 2: Run formatting, unit tests, vet and secret scan**

Run:
```bash
gofmt -w internal cmd provider-opentofu
TMPDIR=/var/tmp/opencode-test-tmp go test -count=1 ./...
TMPDIR=/var/tmp/opencode-test-tmp go vet ./...
(cd provider-opentofu && TMPDIR=/var/tmp/opencode-test-tmp go test -count=1 ./...)
PATH=/tmp/opencode/node/bin:$PATH npm --prefix portal run check && PATH=/tmp/opencode/node/bin:$PATH npm --prefix portal test
./scripts/scan-secrets.sh .
graphify update .
```
Expected: all pass; no unexpected failures.

- [ ] **Step 3: Self-review and commit**

Run `git diff --check`; inspect that no secrets/AGENTS modifications staged; commit code/docs changes (including regenerated graphify files if changed) with:
```bash
git add internal cmd provider-opentofu portal docs graphify-out
git commit -m "docs: document platform integration jobs foundation"
```

## Plan Scope and Follow-up Plans

This plan implements only Wave 0 (generic foundation). Wave 1 Git SaaS/PaaS, Wave 2 Drive/DB Studio, Wave 3 SQL/S3/Messaging/VPN and Wave 4 native/app integrations are separate plans that depend on the interfaces in Tasks 1–3 and the async directory lifecycle in Tasks 5–7. Do not modify Git-specific behavior in this plan.
