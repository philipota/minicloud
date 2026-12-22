# MiniCloud Platform API and Provider Coverage Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Cover the complete MiniCloud platform API with typed OpenTofu resources, imports, Read/drift, and durable backup objects.

**Architecture:** Add missing server endpoints and Ent models first, then extend the OpenTofu client and add typed provider resources. Existing resources keep compatibility; new resources wrap real CRUD endpoints rather than generic actions where state must be read/deleted.

**Tech Stack:** Go 1.27, Ent, Terraform Plugin SDK v2, OpenTofu acceptance tests.

**Spec:** `docs/superpowers/specs/2026-12-22-minicloud-full-opentofu-infrastructure-design.md`

## Global Constraints

- No raw SQL in application code; use Ent/store helpers and additive migrations.
- Provider resources must implement Create/Read/Update/Delete/Import and mark secrets `Sensitive`.
- Keep API/CLI compatibility and RBAC/audit checks; new endpoints are additive.
- No secret values in resource outputs unless explicitly sensitive and necessary.
- Existing `provider-opentofu` tests and root Go tests remain green.

## Review Focus

- A deleted backing object must cause Terraform drift (`Read` clears ID) and recreate on next apply.
- Sensitive values (passwords, identity keys, secret set entries) never leak in non-sensitive attributes or errors.
- Lock deletes are idempotent and locks on resources block writes/deletes.
- Backup delete removes/retains artifacts according to documented semantics and does not delete arbitrary paths.
- Settings and vault updates use optimistic version (`If-Match`) and handle stale state cleanly.

---

### Task 1: Server API gaps (users, applications, locks, settings)

**Files:**
- Modify: `internal/server/server.go`, `internal/server/local_users.go`, `internal/server/oauth_client_handlers.go`, `internal/server/resource_handlers.go`, `internal/server/handlers.go`
- Tests: `internal/server/directory_test.go`, `internal/server/app_roles_test.go`, `internal/server/resource_api_test.go`, `internal/server/server_test.go`

**Interfaces:**
- `GET /api/v1/tenants/{tenant}/directory/users/{uid}` returns `localUserView` (404/403 as usual).
- `PATCH /api/v1/tenants/{tenant}/applications/{clientId}` updates `name`, `redirectUris`, `scopes`, `trusted`, `public` (validate same as create; public false→true keeps/secret behavior documented; public true→false generates secret and returns it once in `clientSecret`).
- `GET /api/v1/tenants/{tenant}/projects/{project}/resourceGroups/{group}/locks` and `GET .../locks/{name}` return/list `domain.ResourceLock`; `PUT/DELETE .../resources/{uid}/locks/{name}` manage resource-scope locks (scope type `resource`, scope UID resource UID); existing group lock path remains.
- `DELETE /api/v1/settings/{section}` with optional `If-Match` resets section to defaults (version increments; audit recorded).

- [ ] **Step 1: Write failing handler tests** for each endpoint, including stale If-Match on settings reset, resource-scope lock enforcement in `resources.Service`, and PATCH application secret transition.
- [ ] **Step 2: Run** `go test ./internal/server ./internal/resources -run 'Test(Directory|ApplicationPatch|Lock|SettingsReset)' -v`; expected FAIL.
- [ ] **Step 3: Implement store/server handlers and routes; update OpenAPI path list.**
- [ ] **Step 4: Run tests** `go test ./internal/server ./internal/resources ./internal/store`; expected PASS.
- [ ] **Step 5: Commit** `git add internal && git commit -m "feat(api): complete directory, application, lock and settings management"`.

### Task 2: Durable resource backups API and runtime operations

**Files:**
- Create: `internal/store/ent/schema/resourcebackup.go`, `internal/store/resource_backups.go`, `internal/store/resource_backups_test.go`
- Modify: `internal/domain/resource.go` (or new `resource_backup.go`), `internal/store/store.go`, `internal/runtime/runtime.go`, `internal/runtime/local/backup.go`, `internal/runtime/local/driver_test.go`, `internal/resources/service.go`, `internal/resources/service_test.go`, `internal/providers/common.go`, `internal/providers/containerapp.go`, `internal/providers/providers_test.go`, `internal/server/resource_handlers.go`, `internal/server/server.go`
- Regenerate Ent code: `go generate ./internal/store/ent`

**Interfaces:**
- `domain.ResourceBackup{UID, TenantUID, ProjectUID, ResourceUID, OperationUID, Path, SizeBytes, CreatedAt}`.
- Store: `CreateResourceBackup`, `GetResourceBackup`, `ListResourceBackups(resourceUID)`, `DeleteResourceBackup`, `GetResourceBackupByOperation`.
- Runtime optional interface:
```go
type BackupManager interface {
	Backup(ctx context.Context, resourceUID string) (string, error)
	Restore(ctx context.Context, resourceUID string) error
}
type BackupArtifactManager interface {
	DeleteBackup(ctx context.Context, resourceUID, path string) error
	RestoreBackup(ctx context.Context, resourceUID, path string) error
}
```
- Local driver implements by checking path under `<stateDir>/backups/<uid>/` before remove/restore.
- Provider params: `restore` action accepts optional `backupPath`; `delete-backup` action calls `DeleteBackup`. `resources.Service.ActionWithParams` after successful `backup` action inserts a `ResourceBackup` row keyed by operation UID (path = `outputs["lastBackup"].(string)`, size via stat/transport error tolerated).
- Endpoints: `POST .../providers/{provider}/{type}/{name}/backups` returns `{backup, operation}`; `GET .../backups` returns items; `GET .../backups/{backupUid}`; `DELETE .../backups/{backupUid}` deletes artifact via service/provider then row; 404 if missing.

- [ ] **Step 1: Write failing tests** for Ent store CRUD and server backup endpoints (create/list/get/delete, delete rejects path outside backup dir via fake runtime), restore by backup ID.
- [ ] **Step 2: Run** `go test ./internal/store ./internal/resources ./internal/server ./internal/providers -run 'Test(ResourceBackup|BackupEndpoints|BackupArtifact)' -v`; expected FAIL.
- [ ] **Step 3: Implement schema, migrations, runtime, service, provider and endpoints.**
- [ ] **Step 4: Run full affected tests**; expected PASS.
- [ ] **Step 5: Commit** `git add internal && git commit -m "feat(backups): make resource backups durable and addressable"`.

### Task 3: Provider client methods and import helpers

**Files:**
- Modify: `provider-opentofu/client.go`
- Create: `provider-opentofu/client_extended.go`, `provider-opentofu/client_extended_test.go`

**Interfaces (exact client methods):**
- `ListTenants`, existing.
- `CreateSubscription(ctx, tenant, name, plan) (Subscription, error)`, `GetSubscription`, `ListSubscriptions`, `DeleteSubscription`.
- `CreateProjectInSubscription(ctx, tenant, sub, name)`.
- `CreateLock(ctx, tenant, project, group, name, kind, resourceUID) (ResourceLock, error)`, `GetLock`, `ListLocks`, `DeleteLock`.
- `EnableManagedIdentity`, `GetManagedIdentity`, `DeleteManagedIdentity`.
- `ListUsers`, `GetUser`, `CreateUser`, `UpdateUser`, `SetUserPassword`, `DeleteUser`.
- `AddGroupMember`, `ListGroupMembers`, `RemoveGroupMember`.
- `UpdateApplication`, `RotateApplicationSecret`.
- `ResourceActionOperation`, `ListResourceBackups`, `GetResourceBackup`, `CreateResourceBackup`, `DeleteResourceBackup`, `RevealSecret`.
- `CreateVaultSet`, `GetVaultSet`, `UpdateVaultSet`, `RevealVaultSet`, `RotateVaultSet`, `DeleteVaultSet`.
- `CreateTransitKey`, `GetTransitKey`, `RotateTransitKey`, `DeleteTransitKey`.
- `GetSetting`, `PutSetting`, `ResetSetting`.
- `GetResourceUID` lookup by tenant coordinates via list if needed.

- [ ] **Step 1: Write failing httptest client tests** for one method per group verifying method/path/body/ETag/If-Match and error mapping.
- [ ] **Step 2: Run** `cd provider-opentofu && go test ./... -run TestClientExtended -v`; expected FAIL.
- [ ] **Step 3: Implement isolated client methods in `client_extended.go`; reuse `do`.**
- [ ] **Step 4: Run tests**; expected PASS.
- [ ] **Step 5: Commit** `git add provider-opentofu && git commit -m "feat(provider): extend MiniCloud API client"`.

### Task 4: Organization and resource resources/data sources

**Files:**
- Create: `provider-opentofu/resource_subscription.go`, `provider-opentofu/resource_lock.go`, `provider-opentofu/resource_identity.go`, `provider-opentofu/data_sources.go`, `provider-opentofu/resource_platform_test.go`
- Modify: `provider-opentofu/main.go`, `provider-opentofu/resources.go` (project subscription field)

**Interfaces:**
- `minicloud_subscription` (`name` ForceNew, `plan` optional updatable? API lacks update: ForceNew/plan optional; import by name/uid).
- `minicloud_project` add optional `subscription` ForceNew, default default; client create uses subscription endpoint.
- `minicloud_resource_lock`: `project`, `resource_group`, optional resource coordinates (`provider_type`, `type`, `resource_name`), `name`, `kind`; import `project/group/name[/provider/type/resourceName]`.
- `minicloud_resource_identity`: `tenant`, `project`, `resource_group`, `provider_type`, `type`, `name`; outputs `principal_id`, `client_id`, `identity_key` (sensitive). Import by coordinate path; Delete calls DELETE identity (idempotent).
- Data sources: `minicloud_resource` (lookup coordinates/uid, returns `uid`, `etag`, `spec`, `outputs`, `secret_refs`, status), `minicloud_resource_secret` (`...`, `secret`, returns `value` sensitive), `minicloud_catalog` (list types) optional.

- [ ] **Step 1: Write failing schema/callback tests** with httptest mock; include drift (404 clears ID), import parsing, sensitive flags.
- [ ] **Step 2: Run** `cd provider-opentofu && go test ./... -run Test(Subscription|Lock|ResourceIdentity|DataSource) -v`; expected FAIL.
- [ ] **Step 3: Implement resources and data sources; register in `main.go`.**
- [ ] **Step 4: Run tests**; expected PASS.
- [ ] **Step 5: Commit** `git add provider-opentofu && git commit -m "feat(provider): manage subscriptions, locks, managed identities and resource data"`.

### Task 5: Identity resources

**Files:**
- Create: `provider-opentofu/resource_user.go`, `provider-opentofu/resource_group_member.go`, `provider-opentofu/resource_identity_extra_test.go`
- Modify: `provider-opentofu/resources_identity.go` (application Update/rotation), `provider-opentofu/main.go`

**Interfaces:**
- `minicloud_user`: `tenant` optional, `name`, `email`, `password` sensitive, `disabled` default false, computed `uid`; imports by UID; update profile and password only when changed; Read clears ID on 404; never sets password from Read.
- `minicloud_group_member`: `tenant` optional, `group_uid` (or resolved group name), `principal_uid`; ForceNew; Read lists members; Delete removes idempotently; import `group/principal`.
- `minicloud_application`: remove ForceNew on updatable fields (`name`, `redirect_uris`, `scopes`, `trusted`, `public`), add `rotation_token` optional string that triggers rotate-secret when changed; keep `client_secret` sensitive.

- [ ] **Step 1: Write failing tests** for user create/update/password/delete/import, group membership, application PATCH and rotation.
- [ ] **Step 2: Run** `cd provider-opentofu && go test ./... -run Test(User|GroupMember|ApplicationUpdate) -v`; expected FAIL.
- [ ] **Step 3: Implement resources and update application resource.**
- [ ] **Step 4: Run tests**; expected PASS.
- [ ] **Step 5: Commit** `git add provider-opentofu && git commit -m "feat(provider): manage local users, group memberships and applications"`.

### Task 6: DNS and Notify resources

**Files:**
- Create: `provider-opentofu/resource_dns_record.go`, `provider-opentofu/resource_notify_channel.go`, `provider-opentofu/resource_services_test.go`

**Interfaces:**
- `minicloud_dns_record`: `project`, `resource_group`, `zone` (resource name), `name`, `type`, `value`, `ttl` default 300; Read fetches zone resource and looks up records key `strings.ToLower(name)+"/"+TYPE`; Create/Update action `put-record`; Delete action `delete-record` idempotent; import `zone/name/type` with project/group from provider? Support import format `project/group/zone/name/type`.
- `minicloud_notify_channel`: `project`, `resource_group`, resource `name`, channel `name`, `type`, `target`; Read reads `outputs.channels[name]`; Create/Update `put-channel`; Delete `delete-channel` idempotent; import `project/group/resource/channel`.

- [ ] **Step 1: Write failing tests** for create/read drift/update/delete/import using resource action mock.
- [ ] **Step 2: Run** `cd provider-opentofu && go test ./... -run Test(DNSRecord|NotifyChannel) -v`; expected FAIL.
- [ ] **Step 3: Implement resources.**
- [ ] **Step 4: Run tests**; expected PASS.
- [ ] **Step 5: Commit** `git add provider-opentofu && git commit -m "feat(provider): manage DNS records and Notify channels"`.

### Task 7: Vault sets, Transit keys and Settings resources

**Files:**
- Create: `provider-opentofu/resource_vault_set.go`, `provider-opentofu/resource_transit_key.go`, `provider-opentofu/resource_setting.go`, `provider-opentofu/resource_platform_secrets_test.go`

**Interfaces:**
- `minicloud_vault_set`: `name`, `entries` map(string) sensitive, computed `uid`, `version`, `key_version`; Create/Read (metadata only)/Update with If-Match/Delete; `rotation_token` optional triggers rotate.
- `minicloud_transit_key`: `name`, `type` default `aes256-gcm96`, `derived`, `convergent`, `min_encryption_version`, computed `latest_version`; optional `rotation_token` triggers rotate; Delete idempotent.
- `minicloud_setting`: `section` ForceNew, `value` JSON string validated server-side, computed `version`; Read gets setting (secrets omitted); Update Put with If-Match; Delete resets defaults.

- [ ] **Step 1: Write failing tests** for CRUD, version conflict handling (`ErrConflict` maps to error with state refresh guidance), sensitive entry handling, settings secret omission.
- [ ] **Step 2: Run** `cd provider-opentofu && go test ./... -run Test(VaultSet|TransitKey|Setting) -v`; expected FAIL.
- [ ] **Step 3: Implement resources.**
- [ ] **Step 4: Run tests**; expected PASS.
- [ ] **Step 5: Commit** `git add provider-opentofu && git commit -m "feat(provider): manage vault sets, transit keys and settings"`.

### Task 8: Resource backup/restore provider resources and acceptance

**Files:**
- Create: `provider-opentofu/resource_backup.go`, `provider-opentofu/resource_backup_test.go`
- Modify: `provider-opentofu/acceptance_test.go`

**Interfaces:**
- `minicloud_resource_backup`: coordinates + `triggers` map, computed `backup_uid`, `path`, `size_bytes`, `created_at`; Create calls create backup endpoint and waits operation; Read gets backup UID (404 clears ID); Update with triggers ForceNew; Delete deletes backup unless `retain_on_destroy` (default false? spec says API delete artifact; default false = delete; document).
- `minicloud_resource_restore`: coordinates + `backup_uid` (or `snapshot` latest), `triggers`; Create calls restore action; Read verifies resource exists (no drift on operation success); Delete no-op. One-shot trigger change ForceNew.
- Extend `acceptance_test.go` minimal HCL to include a user, group member, DNS record if provider test server fake? Acceptance server has custom provider only; add separate provider acceptance with real bootstrap server? Keep existing; add schema tests for all resources and an OpenTofu acceptance using actual in-process server with test providers? Use existing `acceptance_test.go` infrastructure and register extra fake providers? At least ensure `Provider().InternalValidate()` and schema names.

- [ ] **Step 1: Write failing tests** for backup create/delete/retain and restore actions.
- [ ] **Step 2: Run** `cd provider-opentofu && go test ./... -run TestResourceBackup -v`; expected FAIL.
- [ ] **Step 3: Implement resources; register.**
- [ ] **Step 4: Run tests**; expected PASS.
- [ ] **Step 5: Commit** `git add provider-opentofu && git commit -m "feat(provider): manage resource backups and restores"`.
