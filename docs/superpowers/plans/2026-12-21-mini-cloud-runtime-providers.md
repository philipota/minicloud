# Mini Cloud Runtime & Providers Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add the Phase 2 execution layer of the mini-cloud: a Unix/OCI runtime driver, real service providers for PostgreSQL, Redis, MQTT and S3, and wire them into the control plane bootstrap.

**Architecture:** `internal/runtime` defines the driver contract. `internal/runtime/unix` materializes each managed resource as an OCI bundle + persistent systemd unit + secret files under the state directory, using `crun`/`runc`, with pluggable image preparation and command runner. `internal/providers` implements the four catalog providers and registers them with the existing generic resource service.

**Tech Stack:** Go 1.27, OCI runtime `crun`/`runc`, systemd units, go-containerregistry for OCI image layers, existing SQLite control plane and AES-GCM secrets.

**Spec:** `docs/superpowers/specs/2026-12-21-mini-cloud-design.md`

## Global Constraints

- All internal tooling in Go; no Python/Node at runtime.
- Secrets never written to unit files/logs; secret env/config files mode `0600`; directories `0700`.
- Reuse `domain`, `secrets`, `resources`, `catalog` interfaces from Phase 1; UUIDv7 identifiers only.
- Tests use fakes for systemd/OCI execution; real host execution is invoked only when resources are reconciled.

## Review Focus

- A resource with a secret env var must not leak it in systemd unit, metadata, audit or output files; secret files/config are `0600`.
- Two resources requesting the same container port get distinct host ports across driver calls and after re-open.
- Re-applying a resource preserves existing secret refs instead of regenerating credentials; changing storage/version triggers replacement planning.
- Delete/ensure is idempotent; deleting a missing unit does not fail the operation.
- Unit/config paths remain inside the configured state dir or systemd dir (no path traversal from resource names/UIDs).

---

### Task 1: Runtime contract and Unix OCI driver

**Files:**
- Create: `cloud/internal/runtime/runtime.go`, `cloud/internal/runtime/unix/driver.go`, `cloud/internal/runtime/unix/ports.go`, `cloud/internal/runtime/unix/image.go`, `cloud/internal/runtime/unix/driver_test.go`

**Interfaces:**
- `runtime.ServiceSpec{ResourceUID, Name, Image string, Command, Args []string, Env, SecretEnv map[string]string, Ports []Port, Volumes []Volume, CPUMillicores, MemoryMB int}`, `runtime.Port{Name string, ContainerPort, HostPort int, Protocol string}`, `runtime.ObservedState{Running bool, HostPorts map[string]int, Unit string, RootFS string, Message string}`, `runtime.Runtime` with `Ensure/Observe/Delete/Logs`.
- `unix.Config{StateDir, SystemdDir, RuntimeBin string, Runner Runner, Preparer ImagePreparer}`, `unix.New(cfg) (*Driver, error)`, `unix.OSRunner`, `unix.PortAllocator`, `unix.ImagePreparer` using `go-containerregistry` for `docker.io` images.
- Tests: fake runner/preparer; `Ensure` creates bundle/config (0600), unit file outside secrets, secret files 0600, unique ports; `Observe` returns unit state; `Delete` idempotent; `UnpackLayer` rejects traversal and extracts files.

- [ ] **Step 1: Write failing driver tests**, Step 2 implement, Step 3 run `go test ./internal/runtime/...`, Step 4 commit.

### Task 2: Service providers (PostgreSQL, Redis, MQTT, S3)

**Files:**
- Create: `cloud/internal/providers/{common.go,postgresql.go,redis.go,mqtt.go,s3.go,catalog.go,providers_test.go}`

**Interfaces:**
- Reuse `resources.Provider` (`PlanUpdate`, `Apply`) and `runtime.Runtime`; `providers.RegisterAll(cat *catalog.Registry, rt runtime.Runtime, sec *secrets.Service) map[string]func() resources.Provider` or `providers.New(rt, sec)` returning providers registered into resource service + catalog.
- Each provider: default image/command+args/ports/volumes; secrets generated once via `secrets.Service` and refs `secret://<resourceUID>/<name>`; outputs host/port/credentials metadata; `PlanUpdate` returns Replace for storage/version changes, InPlace/Restart for plan changes; catalog `ResourceType` with schemas, plans, secret names, actions, updatePolicy.
- Tests: fake runtime; providers create/reuse secrets, return outputs with allocated ports, plan update decisions; registry contains `db/postgresql`, `db/redis`, `messaging/mqtt`, `storage/s3`.

- [ ] **Step 1: Write failing provider tests**, Step 2 implement, Step 3 run `go test ./internal/providers`, Step 4 commit.

### Task 3: Wire runtime/providers into bootstrap and document

**Files:**
- Modify: `cloud/internal/bootstrap/bootstrap.go`, `cloud/README.md`
- Test: `cloud/internal/bootstrap/bootstrap_test.go` (extend) or integration test

- [ ] **Step 1: Add test that `OpenServer` exposes catalog with the four resource types and a resource created via API uses the real provider wiring (fake runtime not required; no reconcile run).**
- [ ] **Step 2: Wire `unix.New` and `providers` registration in `OpenServer`; ensure driver creation errors propagate and state dir permissions remain `0700`.**
- [ ] **Step 3: Run `cd cloud && go test ./...`, update README, commit.**

## Self-review notes

Runtime/providers are dependency-injected so unit tests stay hermetic; real `crun`/image pulls happen only during reconciliation on a Linux host. Ingress/TLS and portal/OpenTofu remain next plans.
