# MiniCloud Host OpenTofu Support Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add first-class `minicloud_host_*` OpenTofu resources using a local/SSH host transport, covering installation, update/rollback, setup, and host backups.

**Architecture:** A shared `internal/host` transport executes the official `minicloud` binary on the target host with controlled argv, manages files securely, and dials loopback. The provider exposes a `host` configuration block; host resources delegate lifecycle operations to the official CLI instead of duplicating them.

**Tech Stack:** Go 1.27, `golang.org/x/crypto/ssh`, `github.com/pkg/sftp`, Terraform Plugin SDK v2.

**Spec:** `docs/superpowers/specs/2026-12-22-minicloud-full-opentofu-infrastructure-design.md`

## Global Constraints

- No shell interpolation, provisioners, `null_resource`, or user-supplied commands in HCL.
- Host transport `local`/`ssh` requires root-capable access; fail clearly without `sudo`.
- `systemd = false` is files/tests mode only; `service_state = "running"` is rejected without systemd.
- Credentials file is `provider-credentials.json`, mode `0600`, on the host.
- Secrets never appear in logs, errors, state attributes that are not marked sensitive, or process argv when avoidable.
- Existing CLI commands and behavior remain compatible.

## Review Focus

- SSH host key mismatch or missing `known_hosts` must fail before any mutation.
- Failed install/update/reconfigure must leave the previous release, config, unit, and service healthy.
- `remove_state_on_destroy = false` must preserve state; backup destroy must preserve artifacts unless explicit opt-in.
- A partially consumed setup token or pre-existing credentials must not leak or overwrite secrets.
- Local temp files for passphrases and archives must be removed on every success/error path.

---

### Task 1: Host transport contract and local implementation

**Files:**
- Create: `internal/host/transport.go`, `internal/host/local.go`, `internal/host/local_test.go`

**Interfaces:**
- Produces:
```go
package host

type Transport interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
	ReadFile(ctx context.Context, path string) ([]byte, error)
	WriteFile(ctx context.Context, path string, data []byte, mode fs.FileMode) error
	Remove(ctx context.Context, path string) error
	RemoveAll(ctx context.Context, path string) error
	MkdirAll(ctx context.Context, path string, mode fs.FileMode) error
	Readlink(ctx context.Context, path string) (string, error)
	Symlink(ctx context.Context, target, link string) error
	Rename(ctx context.Context, oldPath, newPath string) error
	Exists(ctx context.Context, path string) (bool, error)
	Dial(ctx context.Context, network, address string) (net.Conn, error)
	Close() error
}
func NewLocal() *Local
```
- `Local.Run` uses `exec.CommandContext` (argv only). `WriteFile` writes temp+chmod+rename.

- [ ] **Step 1: Write failing tests** in `local_test.go`: `TestLocalRunArgv`, `TestLocalWriteFileModeAndAtomicRename`, `TestLocalSymlinkReadlinkRemove`, `TestLocalExistsMissing`.
- [ ] **Step 2: Run tests to verify they fail** `go test ./internal/host -run TestLocal -v`.
- [ ] **Step 3: Implement `internal/host/transport.go` and `local.go`.**
- [ ] **Step 4: Run tests** `go test ./internal/host -v`; expected PASS.
- [ ] **Step 5: Commit** `git add internal/host && git commit -m "feat(host): add local host transport"`.

### Task 2: Strict SSH transport

**Files:**
- Create: `internal/host/ssh.go`, `internal/host/ssh_test.go`
- Modify: `go.mod`, `go.sum`

**Interfaces:**
- Consumes: `host.Transport`.
- Produces:
```go
type SSHConfig struct {
	Address string
	Port int // default 22
	User string
	PrivateKeyFile string
	PrivateKey string // sensitive, optional
	KnownHostsFile string
	Timeout time.Duration
}
func NewSSH(cfg SSHConfig) (*SSH, error)
```
- Uses `golang.org/x/crypto/ssh/knownhosts` and SFTP (`github.com/pkg/sftp`) for file operations. Agent auth via `SSH_AUTH_SOCK` when no key is provided.

- [ ] **Step 1: Write failing tests** in `ssh_test.go`: `TestSSHRejectsBadKnownHosts`, `TestSSHRejectsMissingKnownHosts`, `TestSSHRunUsesArgvWithoutShell`, `TestSSHWriteFileMode0600`. Use an in-process SSH server and `sftp.NewServer` for SFTP tests.
- [ ] **Step 2: Run tests to verify they fail** `go test ./internal/host -run TestSSH -v`.
- [ ] **Step 3: Implement `ssh.go`.** Never disable host key verification; validate config before dialing.
- [ ] **Step 4: Run tests** `go test ./internal/host -v`; expected PASS.
- [ ] **Step 5: Commit** `git add internal/host go.mod go.sum && git commit -m "feat(host): add strict SSH transport"`.

### Task 3: CLI JSON outputs and reconfigure support

**Files:**
- Modify: `internal/cli/system_repo.go`, `internal/cli/system_repo_test.go`, `internal/cli/system_lifecycle.go`, `internal/cli/system_lifecycle_test.go`, `internal/lifecycle/install.go`, `internal/lifecycle/lifecycle_test.go`

**Interfaces:**
- `minicloud system backup-repo init|snapshot|restore ... --json` prints a single JSON object (`{path}` or `{snapshotId, files, size}` or `{restored:true,snapshotId}`).
- `minicloud system install` already merges options into existing config; add test proving safe reconfigure of listen/public-url/ingress options with rollback on healthcheck failure. Add `minicloud system status --prefix DIR --json` already exists; ensure it includes `setupTokenAvailable`? Not required; host setup reads token file via transport.

- [ ] **Step 1: Write failing tests**: `TestBackupRepoInitSnapshotRestoreJSON`, `TestReconfigureOptionsRollbackOnHealthFailure`.
- [ ] **Step 2: Run tests to verify they fail** `go test ./internal/cli ./internal/lifecycle -run 'TestBackupRepo.*JSON|TestReconfigure' -v`.
- [ ] **Step 3: Implement JSON flags and reconfigure rollback behavior in lifecycle.**
- [ ] **Step 4: Run tests** `go test ./internal/cli ./internal/lifecycle`; expected PASS.
- [ ] **Step 5: Commit** `git add internal/cli internal/lifecycle && git commit -m "feat(cli): expose json host lifecycle results"`.

### Task 4: Provider host configuration and credentials discovery

**Files:**
- Modify: `provider-opentofu/main.go`, `provider-opentofu/provider.go`, `provider-opentofu/provider_test.go`
- Create: `provider-opentofu/meta.go`, `provider-opentofu/host_config.go`, `provider-opentofu/host_config_test.go`

**Interfaces:**
- Provider schema: `endpoint` becomes Optional; add nested block `host` with attributes `transport` (`local|ssh`), `address`, `port`, `user`, `private_key_file`, `private_key` (sensitive), `known_hosts_file`, `prefix` default `/opt/minicloud`, `state_dir` default `/var/lib/minicloud`, `systemd_dir` default `/etc/systemd/system`.
- `providerMeta` contains `client *Client`, `tenant string`, `host host.Transport`, `hostPrefix`, `hostStateDir`, `hostSystemdDir string`.
- If API credentials are absent and `host` is configured, configure reads `<state_dir>/provider-credentials.json` through the transport and creates an API client whose `http.Transport.DialContext` uses `host.Dial` with endpoint from the file. Invalid/missing creds fail at configure with a clear error.
- `configureProvider` allows host-only configuration (no endpoint/credentials).

- [ ] **Step 1: Write failing tests** in `host_config_test.go`: `TestConfigureHostOnly`, `TestConfigureDiscoversHostCredentials`, `TestConfigureRejectsMissingTransport`.
- [ ] **Step 2: Run tests to verify they fail** `cd provider-opentofu && go test ./... -run TestConfigure -v`.
- [ ] **Step 3: Implement schema/meta/credential file reader.** Credential file struct `{endpoint, tenant, tenantUid, ownerPrincipalUid, clientId, clientSecret}`.
- [ ] **Step 4: Run tests** `cd provider-opentofu && go test ./...`; expected PASS.
- [ ] **Step 5: Commit** `git add provider-opentofu && git commit -m "feat(provider): add host transport and credentials discovery"`.

### Task 5: `minicloud_host_installation` resource

**Files:**
- Create: `provider-opentofu/resource_host_installation.go`, `provider-opentofu/resource_host_installation_test.go`
- Modify: `provider-opentofu/main.go`, `provider-opentofu/host_config.go` if helpers needed

**Interfaces:**
- Resource `minicloud_host_installation` attributes: `prefix`, `state_dir`, `systemd_dir`, `version`, `archive` (URL/local path/empty), `sha256`, `github_repo`, `listen`, `public_url`, `systemd`, `dns_listen`, `ingress_http`, `ingress_https`, `acme_email`, `tls_cert_file`, `tls_key_file`, `public_ip`, `database_mode`, `database_dsn_file`, `app_user`, `app_group`, `runtime_backend`, `service_state` (`running|stopped`, default `running`), `remove_state_on_destroy` (default false), computed `current_version`, `previous_version`, `healthy`, `api_endpoint`.
- ForceNew: `prefix`, `state_dir`, `database_mode`, `database_dsn_file`, `runtime_backend`.
- Create/Update: resolve archive locally (`lifecycle.ResolveArchive`), validate/peek version, upload archive and `bin/minicloud` to host temp dir via transport, run `minicloud system install` with controlled flags; for version update prefer `system update`; for config-only update run `system install`/reconfigure with same archive; parse JSON status. Delete: stop/disable service and remove release links/unit/prefix; remove state dir only when requested.
- Read: run `<prefix>/current/bin/minicloud system status --prefix <prefix> --json`; map to state; if missing clear ID.

- [ ] **Step 1: Write failing tests** using fake transport: `TestHostInstallationCreateRunsOfficialCLI`, `TestHostInstallationUpdateUsesTransactionalUpdate`, `TestHostInstallationRejectsRunningWithoutSystemd`, `TestHostInstallationDestroyPreservesStateByDefault`, plus local integration `TestHostInstallationLocalTempPrefixNoSystemd` applying an archive built by `lifecycle.WriteArchive` with fake runner? For local integration use `--no-systemd` and status read; no real service.
- [ ] **Step 2: Run tests to verify they fail** `cd provider-opentofu && go test ./... -run TestHostInstallation -v`.
- [ ] **Step 3: Implement resource callbacks, upload helper, status parsing, delete semantics.**
- [ ] **Step 4: Run tests** `cd provider-opentofu && go test ./...`; expected PASS.
- [ ] **Step 5: Commit** `git add provider-opentofu && git commit -m "feat(provider): manage MiniCloud host installation"`.

### Task 6: `minicloud_host_setup` resource

**Files:**
- Create: `provider-opentofu/resource_host_setup.go`, `provider-opentofu/resource_host_setup_test.go`

**Interfaces:**
- Attributes: `prefix` (default provider host prefix), `state_dir` (optional; read from install.json), `tenant`, `admin_subject`, `admin_email`, `admin_groups` optional list; computed `tenant_uid`, `owner_principal_uid`, `client_id`, `client_secret` (sensitive), `endpoint`, `credentials_file`.
- Create reads `<state_dir>/setup.token`, dials host `listen` via transport, POSTs `/api/v1/setup`, writes `provider-credentials.json` `0600`, sets outputs. Read authenticates with stored creds and verifies tenant; if credentials file exists and state empty, support import by reading file. Delete: state-only no-op preserving tenant/data/credentials; clear ID.
- Reject setup if token missing and credentials file absent/invalid with clear error.

- [ ] **Step 1: Write failing tests** with fake transport + httptest server over local transport: `TestHostSetupCreatesTenantAndCredentialsFile`, `TestHostSetupImportReadsCredentialsFile`, `TestHostSetupMissingTokenFails`, `TestHostSetupDeletePreservesTenant`.
- [ ] **Step 2: Run tests to verify they fail** `cd provider-opentofu && go test ./... -run TestHostSetup -v`.
- [ ] **Step 3: Implement resource.**
- [ ] **Step 4: Run tests** `cd provider-opentofu && go test ./...`; expected PASS.
- [ ] **Step 5: Commit** `git add provider-opentofu && git commit -m "feat(provider): bootstrap tenant and credentials over host transport"`.

### Task 7: Host backup resources

**Files:**
- Create: `provider-opentofu/resource_host_backup.go`, `provider-opentofu/resource_host_backup_test.go`

**Interfaces:**
- `minicloud_host_backup_repo`: attrs `path`, `passphrase` (sensitive; or `passphrase_file` on host), optional retention `keep_last`, `keep_daily`, `keep_weekly`, `keep_monthly`, `remove_on_destroy` (default false); Create runs installed `minicloud system backup-repo init --repo ... --passphrase-file <temp> --json`; Update runs prune with retention when set and verifies via `check --json`; Read runs `check --json`; Delete no-op unless `remove_on_destroy`.
- `minicloud_host_backup_snapshot`: attrs `repo`, `passphrase`, `state_dir`, `resource_uid` optional, `triggers` map, computed `snapshot_id`, `files`, `size`; Create runs `snapshot --json`; Read verifies via `list --json`; Delete preserves snapshot unless `delete_on_destroy` (default false).
- `minicloud_host_restore`: attrs `repo`, `passphrase`, `snapshot_id`, `state_dir`, `resource_uid`, `triggers`; Create runs `restore --json`, Read keeps completed marker in state, Delete no-op.
- Passphrase temp file written via transport mode `0600`, removed with `defer`.

- [ ] **Step 1: Write failing tests** with fake transport recording argv and returning JSON fixtures: `TestHostBackupRepoCreateAndPrune`, `TestHostBackupSnapshotCreateAndRetainOnDestroy`, `TestHostRestoreRunsOncePerTrigger`, `TestHostBackupCleansTempPassphrase`.
- [ ] **Step 2: Run tests to verify they fail** `cd provider-opentofu && go test ./... -run TestHost -v`.
- [ ] **Step 3: Implement resources and JSON command helpers.**
- [ ] **Step 4: Run tests** `cd provider-opentofu && go test ./...`; expected PASS.
- [ ] **Step 5: Commit** `git add provider-opentofu && git commit -m "feat(provider): manage host backup repository and restore"`.

### Task 8: Provider acceptance coverage for bootstrap

**Files:**
- Modify: `provider-opentofu/acceptance_test.go`
- Create: `provider-opentofu/acceptance_host_test.go`

**Interfaces:**
- Env-gated OpenTofu acceptance (`tofu` present) applying `minicloud_host_installation` + `minicloud_host_setup` against a temp prefix/state on localhost without systemd? For host setup need API server; use fake `minicloud` binary script? No shell bricolage in tests; use actual Go test binary? Simpler add unit-level provider configure/apply/destroy test using fake transport in task tests and extend `acceptance_test.go` only for schema validation of new resources. Add `TestProviderHostResourcesSchema` requiring schema internal validate and host block.
- [ ] **Step 1–5:** add schema test and fake-transport lifecycle test; run `cd provider-opentofu && go test ./...` and root `go test ./internal/host ./internal/cli ./internal/lifecycle`; commit `test(provider): cover host resources`.
