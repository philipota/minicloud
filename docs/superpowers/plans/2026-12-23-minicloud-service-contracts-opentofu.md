# MiniCloud Declarative Service Contracts Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make every managed service contract expose validated images/versions and typed, idempotent provisioning of all infrastructure elements (accounts, databases, buckets, queues, VPN peers, static Web files).

**Architecture:** Extend catalog JSON schemas and add a typed service reconciler layer in Go providers, using KeyVault secret references and an internal runtime Exec capability for supported backend administration. No arbitrary user shell or commands in HCL; all fields are typed and validated.

**Tech Stack:** Go 1.27, JSON Schema validation (`santhosh-tekuri/jsonschema`), existing SQL drivers, S3-compatible API client, runtime local Podman driver, Terraform provider catalog.

**Spec:** `docs/superpowers/specs/2026-12-22-minicloud-full-opentofu-infrastructure-design.md`

## Global Constraints

- No secret values in resource `spec` or logs; KeyVault references only.
- No arbitrary shell/command fields in HCL; internal Exec uses argv arrays and secret-safe transport.
- Images/versions remain compatible with existing defaults; existing resources stay readable.
- All reconciliations idempotent and observable; provider `Read`/`Observe` detects drift.
- Existing API catalog hides backend names/versions in public output.

## Review Focus

- Rotating a referenced KeyVault secret must reconcile dependent services and never print the secret.
- Removing a database/bucket/file from HCL must delete/clean it without touching unrelated data.
- Forgejo admin/OIDC provisioning must be idempotent across restarts and fail if referenced secrets are missing.
- Strict spec validation must not break reading or destroying resources created before schema completion.
- S3/SQL/VPN reconcilers must handle partially created resources and retries safely.

---

### Task 1: Complete catalog schemas and enable strict spec validation

**Files:**
- Modify: `internal/providers/catalog.go`, `internal/providers/service_metadata.go`, `internal/resources/service.go`, `internal/server/resource_handlers.go`
- Create: `internal/resources/spec_validation.go`, `internal/resources/spec_validation_test.go`
- Tests: extend `internal/providers/conformance_test.go`, `internal/server/resource_api_test.go`

**Interfaces:**
- `func ValidateSpec(rt catalog.ResourceType, spec json.RawMessage) error` compiles `SpecSchema` via `jsonschema/v5` (cached by provider/kind) and validates JSON object.
- All managed service schemas declare `image`, `version`, `exposure`, `host`, `storageGb`, `tls`, and their typed config properties (`admin`, `oidc`, `databases`, `users`, `buckets`, `files`, `peers`, `addresses`, `queues`, `topics`, `clients`) with `additionalProperties: false`.
- Validation runs on `Resources.Create`/`Update`; `Read`/`Delete` do not validate stored legacy specs.

- [ ] **Step 1: Write failing tests**: valid current homelab specs pass; unknown property rejected with field error; existing resource with unknown legacy property can still be read and deleted, update rejected.
- [ ] **Step 2: Run** `go test ./internal/resources ./internal/server -run TestSpecValidation -v`; expected FAIL.
- [ ] **Step 3: Expand schemas and implement validation.**
- [ ] **Step 4: Run** `go test ./internal/providers ./internal/resources ./internal/server`; expected PASS.
- [ ] **Step 5: Commit** `git add internal && git commit -m "feat(contracts): validate resource specs against catalog schemas"`.

### Task 2: Internal runtime Exec and artifact operations

**Files:**
- Modify: `internal/runtime/runtime.go`, `internal/runtime/local/driver.go`, `internal/runtime/local/driver_test.go`, `internal/providers/common.go`, `internal/providers/providers_test.go`

**Interfaces:**
- Optional runtime interface:
```go
type Execer interface {
	Exec(ctx context.Context, resourceUID string, command []string, env map[string]string, stdin []byte) ([]byte, error)
}
```
- Local driver implements by resolving `minicloud-<uid>` container name and running `podman exec -i <name> -- <command...>` via `Runner`, injecting env/secrets via `--env`/stdin; never shell. Tests fake Runner asserts argv and no secret in argv.
- `simpleProvider` helper `execInResource(ctx, r, cmd, env, stdin)` returns friendly error if runtime lacks Execer.

- [ ] **Step 1: Write failing tests** `TestDriverExecArgvAndStdin`, `TestSimpleProviderExecErrorWithoutExecer`.
- [ ] **Step 2: Run** `go test ./internal/runtime/local ./internal/providers -run Test.*Exec -v`; expected FAIL.
- [ ] **Step 3: Implement runtime Exec and helper.**
- [ ] **Step 4: Run tests**; expected PASS.
- [ ] **Step 5: Commit** `git add internal && git commit -m "feat(runtime): add internal admin exec capability"`.

### Task 3: Image/version overrides and KeyVault secret references for managed services

**Files:**
- Modify: `internal/providers/common.go`, `internal/providers/catalog.go`, `internal/resources/service.go`, `internal/providers/providers_test.go`, `internal/resources/service_test.go`

**Interfaces:**
- `simpleProvider.Apply` resolves image from `spec.image` if set, else default; `spec.version` validated non-empty and forces replacement via `PlanUpdate` already for version.
- Common spec supports `vault` (KeyVault resource name) and `secrets` list `{name, env, path, mode}` same shape as Container App; resolved server-side via `secrets.Service`; never stored as plaintext in outputs.
- `resources.Service.reconcileVaultDependents` extends to any resource whose spec has `vault`/`secrets` referencing rotated secret and triggers `rotate-secret`/reconcile for that resource type.

- [ ] **Step 1: Write failing tests** for `spec.image` override, version replacement, secret env/file injection, rotation triggers re-apply of dependent simple service.
- [ ] **Step 2: Run** `go test ./internal/providers ./internal/resources -run 'Test(ImageOverride|SimpleServiceSecret|VaultDependent)' -v`; expected FAIL.
- [ ] **Step 3: Implement image resolution, secret resolution and dependent reconciliation.**
- [ ] **Step 4: Run affected tests**; expected PASS.
- [ ] **Step 5: Commit** `git add internal && git commit -m "feat(providers): support image overrides and vault-backed service secrets"`.

### Task 4: Declarative Forgejo admin and OIDC configuration

**Files:**
- Create: `internal/providers/git.go`, `internal/providers/git_test.go`
- Modify: `internal/providers/catalog.go`, `internal/providers/contracts.go`

**Interfaces:**
- `type gitProvider struct { *simpleProvider }` registered for `dev/git`.
- Spec blocks:
```json
{
  "admin": {"username": "root", "email": "root@example.test", "passwordSecret": "forgejo-admin-password"},
  "oidc": {"name": "minicloud", "issuer": "https://cloud.example.test/identity/acme/v1", "clientId": "...", "clientSecretSecret": "forgejo-client-secret", "scopes": ["openid","profile","email","groups"]}
}
```
- Runtime Exec calls official Forgejo CLI (`forgejo admin user create` / password update; `forgejo admin auth add-oauth`/update) with secret passed via stdin/env temp file where supported; idempotent and `Observe` checks Forgejo `/api/v1/version`/CLI listing? Use CLI idempotent checks.
- Errors clearly identify missing KeyVault/secret.

- [ ] **Step 1: Write failing tests** with fake runtime Exec + KeyVault secret fixtures: creates admin once, does not recreate on repeat, updates changed email/password, configures OIDC source, missing secret fails without leaking value.
- [ ] **Step 2: Run** `go test ./internal/providers -run TestGitProvider -v`; expected FAIL.
- [ ] **Step 3: Implement git provider wrapper and registration.**
- [ ] **Step 4: Run tests**; expected PASS.
- [ ] **Step 5: Commit** `git add internal/providers && git commit -m "feat(git): declare Forgejo admin and OIDC configuration"`.

### Task 5: Declarative SQL databases/users/grants

**Files:**
- Create: `internal/providers/sql.go`, `internal/providers/sql_test.go`
- Modify: `internal/providers/catalog.go`, `internal/providers/contracts.go`

**Interfaces:**
- `sqlAdmin` interface: `EnsureDatabase`, `DeleteDatabase`, `EnsureUser`, `DeleteUser`, `Grant` with fake for tests; PostgreSQL (`pgx`) and MySQL (`go-sql-driver/mysql`) implementations connect to container host port using admin/generated secret, reconcile `spec.databases` (`name`) and `spec.users` (`name`, `databases`, `privileges`, `passwordSecret`/generated).
- Wraps `simpleProvider`; Apply starts service then reconciles; `Observe` checks desired databases/users; `rotate-secret` reconciles users.
- Spec validation ensures names match safe identifier regex.

- [ ] **Step 1: Write failing tests** for Postgres/MySQL spec parsing, fake admin apply/reconcile/removal, idempotency, password secret generation.
- [ ] **Step 2: Run** `go test ./internal/providers -run TestSQLProvider -v`; expected FAIL.
- [ ] **Step 3: Implement SQL admin adapters and provider wrapper.**
- [ ] **Step 4: Run tests**; expected PASS.
- [ ] **Step 5: Commit** `git add internal/providers go.mod go.sum && git commit -m "feat(sql): provision databases and users declaratively"`.

### Task 6: Declarative S3 buckets

**Files:**
- Create: `internal/providers/storage.go`, `internal/providers/storage_test.go`
- Modify: `internal/providers/catalog.go`, `go.mod`, `go.sum`

**Interfaces:**
- `bucketAdmin` interface `EnsureBucket(ctx, name, versioning)`, `DeleteBucket`, `ListBuckets`; MinIO/S3 adapter using `github.com/minio/minio-go/v7` with generated access key/secret from resource secretRefs/ports.
- Wraps `simpleProvider` for `storage/s3`; `spec.buckets` list of `{name, versioning}`. Apply creates missing, deletes removed; idempotent. `Observe` lists buckets.

- [ ] **Step 1: Write failing tests** with fake bucket admin: create/update/remove, idempotence, invalid bucket name validation.
- [ ] **Step 2: Run** `go test ./internal/providers -run TestS3Provider -v`; expected FAIL.
- [ ] **Step 3: Implement adapter/wrapper.**
- [ ] **Step 4: Run tests**; expected PASS.
- [ ] **Step 5: Commit** `git add internal/providers go.mod go.sum && git commit -m "feat(storage): provision S3 buckets declaratively"`.

### Task 7: Declarative Drive, Messaging, VPN and Web/Container App files

**Files:**
- Create: `internal/providers/drive.go`, `internal/providers/messaging.go`, `internal/providers/vpn.go`, `internal/providers/web.go`, `internal/providers/service_config_test.go`
- Modify: `internal/providers/catalog.go`, `internal/providers/common.go`, `internal/providers/containerapp.go`, `internal/providers/contracts.go`

**Interfaces:**
- Backend admin interfaces with fakes: `driveAdmin` (ensure/delete initial admin account & OIDC config, quota/name), `messagingAdmin` (users/clients, addresses/queues/topics, permissions), `vpnAdmin` (server config, peers with generated keys). Implementations use official backend HTTP/CLI via runtime Exec or API clients; no user-supplied commands.
- Spec fields typed as in design §5: `drive` config, `users`/`clients`/`addresses`/`queues`/`topics`, `peers`, `files` map.
- `web/static` maps `spec.files` relative paths to `runtime.FileMount{Path:"/usr/share/nginx/html/"+rel, Content:...}`; Container App maps non-secret `spec.files` similarly; removal updates mounts and `Ensure`.

- [ ] **Step 1: Write failing tests** for each provider wrapper with fake admin/runtime: apply creates desired objects, repeat is no-op, removing entries removes them, secrets are not leaked; Web/Container file mounts include exact paths/content and removed files disappear from unit.
- [ ] **Step 2: Run** `go test ./internal/providers -run 'Test(Drive|Messaging|VPN|WebFiles|ContainerAppFiles)' -v`; expected FAIL.
- [ ] **Step 3: Implement wrappers/admin adapters and file mounts.**
- [ ] **Step 4: Run tests**; expected PASS.
- [ ] **Step 5: Commit** `git add internal/providers && git commit -m "feat(providers): declaratively configure drive, messaging, VPN and static files"`.

### Task 9: Conformance and provider schema coverage

**Files:**
- Modify: `internal/providers/conformance_test.go`, `internal/providers/providers_test.go`, `provider-opentofu/provider_test.go`

**Interfaces:**
- Add contract tests for each new service capability using fake runtime/admin; assert catalog SpecSchema includes all fields and public metadata still hides backends; assert old default specs still apply.

- [ ] **Step 1: Add tests** and run `go test ./internal/providers ./provider-opentofu/...`; expected PASS after fixes.
- [ ] **Step 2: Commit** `git add internal/providers provider-opentofu && git commit -m "test(contracts): cover declarative service capabilities"`.
