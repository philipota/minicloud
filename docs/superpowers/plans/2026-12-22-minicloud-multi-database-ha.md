> **Périmètre mis à jour :** l'ambition HA est **mono-nœud** (redémarrage
> systemd, états partagés multi-processus, sauvegardes/rollbacks). Les modes
> externes restent supportés comme choix de base, sans déploiement multi-nœuds
> de `cloudd` (k3s/Kubernetes et stockage distribué hors scope).

# MiniCloud Multi-Database + HA Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Support SQLite multi-process, managed/external MariaDB and PostgreSQL, external TiDB, and HA-safe shared state in MiniCloud.

**Architecture:** Ent schemas with SQLite/PostgreSQL/MySQL dialects; shared operational state in new Ent entities; leader leases and atomic operation claims; database mode selected at installation; local managed databases provisioned via MiniCloud's OCI/systemd runtime; portable logical export for non-SQLite backups.

**Tech Stack:** Go 1.27, Ent, modernc SQLite, pgx, go-sql-driver/mysql, existing OCI/systemd runtime.

**Spec:** `docs/superpowers/specs/2026-12-22-minicloud-multi-database-ha-design.md`

## Global Constraints

- No raw SQL in application code; use Ent queries/predicates/transactions only.
- Preserve existing public `Store` signatures and existing SQLite behavior.
- Local managed modes must be fully managed by MiniCloud; true multi-host HA is for external clusters.
- No persistent secret receives an imposed expiration time.
- Keep product/CLI/provider in pure Go (portal SvelteKit and HOMELAB HCL exceptions).

## Review Focus

- Two processes sharing SQLite WAL must see the same sessions/flows/leader lease without corruption.
- PostgreSQL/MariaDB/TiDB schema creation must work with MySQL index length constraints.
- A follower `cloudd` must not run the controller or execute the same pending operation twice.
- External DSN must not leak into `bootstrap.json`, logs or install.json.
- A local managed DB failure during install must trigger rollback/cleanup.

---

### Task 1: Multi-dialect Store and schema extensions

**Files:** `cloud/internal/store/*`, `cloud/internal/store/ent/schema/*`, `cloud/internal/database/*`, `cloud/go.mod`

**Produces:** `database.Mode` constants/parser, `store.OpenConfig`, new Ent entities (`WebSession`, `AuthFlow`, `RateLimitBucket`, `LeaderLease`, `SetupToken`, `ControlKey`), operation lease fields, schema MaxLen for MySQL/TiDB indexes, store HA methods.

- [x] Add pgx and MySQL drivers, multi-dialect `OpenConfig` with SQLite pragmas and DSN normalization.
- [x] Add schemas and regenerate Ent; add store tests for multi-dialect config, leases, flows, rate limits, sessions, setup tokens.
- [x] Run `go test ./internal/store ./internal/database` and commit.

### Task 2: Shared HA server/auth state and leader election

**Files:** `cloud/internal/auth/*`, `cloud/internal/server/*`, `cloud/internal/mfa/*`, `cloud/internal/controller/*`, `cloud/internal/operations/*`, `cloud/internal/resources/*`, `cloud/internal/bootstrap/*`, `cloud/cmd/cloudd/main.go`

**Produces:** persistent sessions/OIDC/IdP/MFA flows, store-backed rate limits, shared encrypted signing key, atomic setup, operation claims, controller leader lease.

- [x] Persist sessions/flows/rate limits; add tests proving two server instances share a session and OIDC/builtin flow.
- [x] Add IdP code persistence and MFA CAS; test single-use across instances.
- [x] Add leader lease loop and atomic operation claim; follower must skip.
- [x] Persist signing key encrypted in DB; setup token single-use across nodes.
- [x] Run tests and commit.

### Task 3: Installation modes and managed local databases

**Files:** `cloud/internal/database/*`, `cloud/internal/runtime/*`, `cloud/internal/bootstrap/*`, `cloud/internal/lifecycle/*`, `cloud/internal/cli/*`

**Produces:** `--database sqlite|mariadb|postgresql|mariadb-external|postgresql-external|tidb-external`, DSN file handling, local managed service provisioning/health/cleanup/ordering.

- [x] Add flags/config parsing and validation; external modes require DSN from env/file; secrets stored 0600 only.
- [x] Add managed local DB provisioning via OCI runtime with host loopback networking, fixed internal unit and data volume.
- [x] Integrate install/update/rollback/status; systemd ordering base → cloudd.
- [x] Add tests with fake runtime; external Postgres integration test using `MINICLOUD_TEST_POSTGRES_DSN`.
- [x] Run tests and commit.

### Task 4: Backups, lifecycle snapshots, docs and full verification

**Files:** `cloud/internal/backup/*`, `cloud/internal/lifecycle/snapshot.go`, `docs/minicloud/*`, `cloud/README.md`

- [x] Add Ent portable logical export/import for non-SQLite and route backup/restore/snapshots by mode.
- [x] Update docs for six modes, HA topology, TiDB, local managed limits, shared master key.
- [x] Run full Go/provider/portal/tofu/scan/validate/graphify checks and commit.
