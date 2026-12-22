# MiniCloud Homelab and Documentation Completion Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make the homelab example fully declarative in two OpenTofu layers and update product documentation to remove all manual-configuration claims.

**Architecture:** `examples/homelab/bootstrap` manages host installation/setup via `minicloud_host_*`; `examples/homelab/platform` declares every tenant/service/identity/network/backup element via the API provider, discovering credentials from the host file. Docs explain the two-stage flow and real host prerequisites only.

**Tech Stack:** OpenTofu/HCL, provider `minicloud/minicloud`, existing CI/docs tooling.

**Spec:** `docs/superpowers/specs/2026-12-22-minicloud-full-opentofu-infrastructure-design.md`

## Global Constraints

- HCL must be valid, formatted, and contain no secrets; sensitive variables only.
- No manual post-install application configuration steps in docs/examples.
- Keep no commercial cloud provider names in public docs/UI.
- Preserve existing `cloudctl` alias and non-homelab examples/README.
- Do not add `npm test` to portal.

## Review Focus

- `tofu fmt -check`/`tofu validate` pass for both layers when provider is available.
- Bootstrap→platform handoff works with host credentials discovery and no manual secret copy.
- All former manual steps are represented in HCL (users, groups, DNS records, Notify channel, Forgejo admin/OIDC, SQL users/databases, S3 buckets, Web files, backups, settings).
- Markdown links remain valid; docs contain no stale `cloud/`, `homelab/`, or manual-configuration claims.
- CI local, security scans, and graphify update remain green.

---

### Task 1: Homelab bootstrap layer

**Files:**
- Create: `examples/homelab/bootstrap/versions.tf`, `variables.tf`, `main.tf`, `outputs.tf`, `terraform.tfvars.example`, `README.md`
- Modify: `examples/homelab/README.md`, `examples/README.md`, `Makefile`, `scripts/ci_local.sh`

**Interfaces:**
- Provider `minicloud` configured with `host` block (`transport`, address/user/key/known_hosts variables or local default), plus `minicloud_host_installation` and `minicloud_host_setup` resources.
- Outputs: `api_endpoint`, `tenant`, `tenant_uid`, `owner_principal_uid`, `client_id`, `client_secret` (sensitive), `credentials_file`, `public_hostnames`.
- Variables for version/archive, prefix/state-dir, public URL/domain, DNS/ingress/ACME/public-IP, database/runtime options.

- [ ] **Step 1: Write HCL and README; add format validation to Makefile/ci_local only if paths exist.**
- [ ] **Step 2: Validate** if `tofu` present: `cd examples/homelab/bootstrap && tofu fmt -check -diff`; syntax validated by `tofu validate` in CI when provider installed; otherwise run HCL formatter check via existing tooling or `tofu` absent skip.
- [ ] **Step 3: Commit** `git add examples/homelab/bootstrap examples/homelab/README.md examples/README.md Makefile scripts/ci_local.sh && git commit -m "feat(homelab): add OpenTofu host bootstrap layer"`.

### Task 2: Homelab platform layer fully declarative

**Files:**
- Move: `examples/homelab/main.tf`, `variables.tf`, `outputs.tf`, `versions.tf`, `terraform.tfvars.example` → `examples/homelab/platform/` (renamed/extended)
- Create: `examples/homelab/platform/README.md`
- Modify: `examples/homelab/README.md`

**Interfaces:**
- Platform provider configured with `host` discovery block (or explicit API vars in examples docs) and `tenant`.
- Declares:
  - subscription/project/resource groups;
  - SQL PostgreSQL with `databases`/`users` (secrets via KeyVault);
  - S3 with `buckets`;
  - KeyVault, DNS zone + `minicloud_dns_record` records;
  - Git/Forgejo with image var, admin/OIDC spec using KeyVault refs;
  - Drive, Notify resource + `minicloud_notify_channel`, Messaging with users/queues/topics, VPN with peers, Web static with `files`;
  - `minicloud_user` for an admin/user, groups, `minicloud_group_member`, roles/assignments, OIDC application/role/mapping;
  - KeyVault secrets, `minicloud_resource_backup` backup(s), `minicloud_setting` useful sections (autonomy/backup or quotas);
  - variables for domain, tenant, user passwords, images/versions.

- [ ] **Step 1: Write resource blocks and variables; ensure no manual step remains.**
- [ ] **Step 2: Validate HCL formatting** `cd examples/homelab/platform && tofu fmt -check -diff`; run `tofu validate` if provider mirror available or in acceptance env.
- [ ] **Step 3: Add Go test/static check** that scans example HCL for forbidden legacy paths/manual markers (`hors HCL`, `podman exec`, `minicloud vault` manual provisioning hints) and asserts expected resources are present; run `go test ./internal/lifecycle`? Put static test in `provider-opentofu/acceptance_test.go` or scripts? Add `internal/server`? Better add `scripts/check-homelab.sh`? Use Go test `provider-opentofu/example_test.go` reading relative files.
- [ ] **Step 4: Commit** `git add examples/homelab/platform examples/homelab/README.md provider-opentofu/example_test.go && git commit -m "feat(homelab): declare full platform stack in OpenTofu"`.

### Task 3: Documentation refresh

**Files:**
- Modify: `README.md`, `docs/README.md`, `docs/usage.md`, `docs/administration.md`, `docs/architecture.md`, `docs/examples/homelab.md`, `AGENTS.md` if paths change
- Update any markdown links; remove obsolete `homelab/` root references and old limitations.

**Interfaces:**
- Document provider resource catalog table (all new resources), provider host/API config, two-layer workflow, credentials discovery, sensitive state, imports, backups retention/destroy semantics, mutability/ForceNew host attributes, strict validation/legacy read behavior, service config matrix.
- `docs/examples/homelab.md` step-by-step: host prerequisites (Linux/systemd/Podman), configure SSH/local host, `tofu apply` bootstrap, `tofu apply` platform, verify, update/rollback, backups, destroy.
- Remove §8 manual configuration limitation; keep real limits (ACME public, mono-node runtime, state protection).
- Mention `cloudctl` alias unchanged.

- [ ] **Step 1: Edit docs in French; run markdown link checker script (embedded Python snippet) and grep for `hors HCL`, `configuration initiale manuelle`, `docs/minicloud`, `cloud/`, `homelab/` stale paths.**
- [ ] **Step 2: Run** `python3` link check and `rg` checks; expected zero broken links/stale references.
- [ ] **Step 3: Commit** `git add README.md docs && git commit -m "docs: document fully declarative OpenTofu infrastructure"`.

### Task 4: Final verification and Graphify

**Files:**
- Update generated `graphify-out/` via graphify; no manual edits.

- [ ] **Step 1: Run** `TMPDIR=/var/tmp TMPDIR=/var/tmp TMP=/var/tmp TEMP=/var/tmp PATH=/tmp/opencode/tools/node-v22.20.0-linux-x64/bin:/home/app/.local/share/uv/tools/prek/bin:$PATH ./scripts/ci_local.sh`.
- [ ] **Step 2: Run** provider tests with acceptance when `tofu` present: `cd provider-opentofu && go test ./... -v`.
- [ ] **Step 3: Run** security checks used previously (Semgrep, Gitleaks, Trivy, actionlint) and `graphify update .`.
- [ ] **Step 4: Commit** `git add -A && git commit -m "chore: refresh graph and verification artifacts"`.
