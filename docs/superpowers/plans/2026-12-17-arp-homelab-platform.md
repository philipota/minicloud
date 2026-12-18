# arp-homelab Platform Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the complete declarative platform/infra repository for the Fedora N100 homelab (rootless Podman + Quadlet), covering all third-party layers 0–4 from scratch with no legacy code and no real secrets.

**Architecture:** Pure Quadlet units plus Makefile/Python bootstrap scripts (approach A). Services are individual rootless `.container` units on the `homelab-net` Podman network; Caddy is the only HTTP/HTTPS ingress and reaches services by container name + internal port. Templates render non-secret configuration into `~/.config/arp-homelab/`; bootstrap-generated secrets live outside Git in `~/.config/arp-homelab/secrets/` and Podman secrets. quadletman is deployed as a host service for future external applications.

**Tech Stack:** Podman rootless, Quadlet, systemd user units, Python 3 standard library, Bash, GNU Make, YAML/TOML/JSON configs, Mermaid docs, fedora firewalld/sysctl.

**Spec:** `docs/superpowers/specs/2026-12-17-arp-homelab-platform-design.md` and `docs/architecture.md`

## Global Constraints

- Repository is `/home/app/github/arp-homelab`; no code, scripts, configs, or data from `~/src` or the old cron stack is copied.
- Business applications (kraken, market-checker, paymium, xtb, n8n, etc.) are out of scope for this repository; only the external-app contract/template is documented/prepared.
- No real secret, password, API key, token, private key, or credential string may be committed, printed, logged, or rendered into a tracked file. Placeholders only (`${VAR}`, `<change-me>`, `CHANGE_ME`).
- Never read, list, grep, copy, or modify any `.ssh` directory or secret JSON (`.env`, `*.env`, credentials/secrets/token JSON, `*.pem`, `*.key`, `*.p12`, `*.kdbx`, `~/.aws/credentials`, `~/.netrc`, etc.).
- Every service is rootless Podman + Quadlet under user `app`, attached to `homelab-net`, with `[Install] WantedBy=default.target`. No pods for platform services. Only Caddy (80/443 or configured host ports), DNS (53 LAN/VPN), VPN (51820/udp), SSH (22), and Cockpit (LAN) are exposed on the host.
- `net.ipv4.ip_unprivileged_port_start=53`; `loginctl enable-linger app`; SELinux `:Z` on bind mounts.
- Domains default: `INTERNAL_DOMAIN=home.lab`, `PUBLIC_DOMAIN=ar-philipot.fr`. Public hosts default: `ar-philipot.fr`, `auth`, `vault`, `forgejo`, `gotify`, `sync`, `vpn`. Admin UIs internal/LAN/VPN or behind Authelia.
- Caddy host ports configurable: default `CADDY_HTTP_PORT=8000`, `CADDY_HTTPS_PORT=4430` to match existing box NAT, with `80`/`443` supported.
- **Internal TLS mandatory**: every Caddy upstream to a platform component uses `https://` with a certificate signed by the internal step-ca CA, verified with `tls_trust_pool` and `tls_server_name` (`<service>.<INTERNAL_DOMAIN>`). No `reverse_proxy http://`, no `tls_insecure_skip_verify`, no HTTP fallback. Each service exposes an internal TLS endpoint natively or through a lightweight TLS-terminator sidecar belonging to that service; certificates are issued/renewed via step-ca (ACME/provisioner) and mounted into containers.
- **Automatic certificate rotation (internal and external, including root/intermediate)**: no manual rotation. Caddy auto-renews Let's Encrypt and step-ca ACME certs for its own endpoints. `cert-renewer` (systemd user timer, no cron) checks expiration, renews service certificates via step-ca before threshold (< 1/3 lifetime or < 30 days), writes cert/key atomically (`chmod 600`), and reloads/restarts only the affected service; failures are logged without secrets and optionally notified via Gotify. Never delete a valid cert before successful renewal. Root/intermediate rotation uses overlap (old + new root accepted during transition) and automatically refreshes the shared trust bundle mounted by every component; LAN clients receive the updated bundle through the documented automated ops procedure. No manual certificate rotation for platform components.
- **PostgreSQL TLS mandatory**: PostgreSQL runs `ssl=on` with a step-ca-signed server cert; `pg_hba.conf` allows `hostssl` only. Every PostgreSQL client (Authelia, Forgejo, Vaultwarden, Sync-in, Gotify, ActiveMQ Artemis, vaultwarden-secrets-api, future apps) uses `sslmode=verify-full` and validates against the step-ca root bundle. PostgreSQL certificate renewal triggers an automatic `pg_reload_conf()`/reload.
- **CA trust in every component**: every container/component mounts the shared read-only trust bundle (`/etc/arp-homelab/ca/step-ca-root.crt`) and configures runtime trust (`SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `NODE_EXTRA_CA_CERTS`, `PGSSLROOTCERT`, system trust store, etc.). No `verify=false`, no skipped TLS verification.
- **Cryptographic profile (internal X.509 aligned with Let's Encrypt today)**: step-ca internal PKI matches Let's Encrypt's current ECDSA profile: root **ECDSA P-384 / SHA-384** (5y), intermediate **ECDSA P-384 / SHA-384** (1y), internal leaves (Caddy `*.home.lab`, services, PostgreSQL, sidecars) **ECDSA P-256 / SHA-256** (90d). Let's Encrypt public leaves are ECDSA P-256 (same profile). Private keys PEM PKCS#8 mode 600; SHA-1/MD5/weak curves forbidden. Internal TLS prefers TLS 1.3 (TLS 1.2 minimum) with hybrid ML-KEM (`X25519MLKEM768` or `SecP256r1MLKEM768`) when both peers support it. **Post-quantum migration**: when Let's Encrypt enables PQ/hybrid certificates, step-ca/Caddy switch the internal PKI to the same PQ profile (ML-DSA-87 or hybrid matching LE) via config + automatic rotation, no architecture change, no manual rotation. **SSH stays hybrid PQ now** (independent of LE): OpenSSH >= 10.6, KEX **`mlkem768x25519-sha256` only**, host/user/CA signatures **`ssh-mldsa44-ed25519`** until `ssh-mldsa87-p384` is released.
- **Lifetimes and renew thresholds**: internal leaf 90d renew when < 1/3 remaining or < 30d; intermediate 1y rotate before 1/3; root 5y rotate with overlap and trust bundle overlap; Let's Encrypt handled by Caddy. All chains/keys must be auto-renewed by `cert-renewer`/Caddy; re-run handshake tests when switching to PQ chains.
- Existing legacy stack is not touched or stopped by any script. No old crontab entries are copied or modified.
- Forgejo Runner limits: `MemoryMax=512M`, `CPUQuota=100%`, capacity `1`.
- All shell scripts are idempotent, support `--dry-run` where they mutate the host, and never echo secret values.
- Python scripts use only the standard library; tests use `python3 -m unittest` or plain shell assertions.
- All Mermaid diagrams must remain valid `mermaid` code fences in `docs/architecture.md`.

## Review Focus

- A rendered config or template accidentally containing a real secret or a literal credential default when a variable is unset — must fail validation/render, not pass silently.
- Bootstrap running twice (or after a partial failure) must not overwrite existing secrets, duplicate Podman secrets/network objects, or fail on existing Quadlet files.
- Caddy must never proxy an admin-only service publicly without Authelia/forward_auth, and must never use `http://` upstreams or `tls_insecure_skip_verify`; a certificate signed by another CA, with a wrong SAN, or a fallback to HTTP must fail Caddy validation/connection.
- A certificate near expiry or expired must be renewed automatically by Caddy (ACME) or `cert-renewer` (service certs), loaded by the service without manual restart/cron editing, and a renewal failure must leave the previous valid cert intact and produce a redacted log/notification.
- Any PostgreSQL connection without `hostssl`/`sslmode=verify-full`, or any component missing the step-ca trust bundle mount, must be rejected by validation/tests; a PostgreSQL connection against a non-step-ca cert must fail.
- During root/intermediate rotation, both roots must be accepted in the overlap window, the shared bundle updated atomically, and no component should need a manual restart.
- Any host script or test must not touch legacy containers/scripts/crontab and must not target `.ssh` paths.
- A service accidentally publishing an application port on the host (other than the allowed DNS/VPN/ingress/SSH/Cockpit ports) must be caught by validation.

---

### Task 1: Repository foundation and anti-secret guard

**Files:**
- Create: `.gitignore`
- Create: `.env.example`
- Create: `Makefile`
- Create: `scripts/scan-secrets.sh`
- Create: `tests/__init__.py`
- Test: `tests/test_repo_hygiene.py`

**Interfaces:**
- Consumes: nothing.
- Produces: `make check`; `scripts/scan-secrets.sh [paths...]` exits 0 if clean, 1 on findings without printing matched values; `.env.example` variable names used by later tasks.

- [ ] **Step 1: Write the failing tests** in `tests/test_repo_hygiene.py`: `test_gitignore_covers_secret_files` (asserts `.gitignore` patterns include `secrets/`, `.env`, `*.pem`, `*.key`), `test_env_example_has_no_literal_secret_values` (all sensitive keys end with empty/placeholder), `test_scan_secrets_rejects_fake_token` (write a temp file containing a synthetic pattern `ghp_` + 36 chars built at runtime, run `scripts/scan-secrets.sh <tmp>`, expect exit 1 and output not containing the token), `test_scan_secrets_accepts_placeholder` (temp file `API_KEY=${API_KEY}`, expect exit 0).
- [ ] **Step 2: Run tests to verify failure:** `python3 -m unittest tests.test_repo_hygiene -v` → FAIL because files/scripts do not exist.
- [ ] **Step 3: Implement** `.gitignore`, `.env.example` (all variables from architecture §13, no secret values), `scripts/scan-secrets.sh` (regex families for private keys, `ghp_`, `sk-`, `AKIA`, `xox[baprs]-`, password/secret/token assignments with non-placeholder values, redacting any match), and `Makefile` with `check: scan` target. `scan` must scan tracked and untracked non-ignored files excluding `.git`, `docs/superpowers`, and runtime dirs.
- [ ] **Step 4: Run tests to verify pass:** `python3 -m unittest tests.test_repo_hygiene -v` and `make check` → PASS.
- [ ] **Step 5: Commit:** `git add .gitignore .env.example Makefile scripts/scan-secrets.sh tests && git commit -m "chore: add repo foundation and secret scan"`.

### Task 2: Host prerequisites (sysctl, firewalld, Cockpit, linger)

**Files:**
- Create: `host/sysctl/99-arp-homelab.conf`
- Create: `host/firewalld/arp-homelab.sh`
- Create: `host/cockpit/README.md`
- Create: `host/ssh/99-arp-homelab-pq.conf`
- Create: `scripts/bootstrap_host.py`
- Test: `tests/test_host_config.py`

**Interfaces:**
- Consumes: none.
- Produces: `python3 scripts/bootstrap_host.py [--dry-run]`; `host/firewalld/arp-homelab.sh [--dry-run]`; `host/ssh/99-arp-homelab-pq.conf` with PQC-only OpenSSH profile; constants in `host/sysctl/99-arp-homelab.conf` (`net.ipv4.ip_unprivileged_port_start=53`).

- [ ] **Step 1: Write failing tests** in `tests/test_host_config.py`: `test_sysctl_sets_unprivileged_port_start_53`, `test_firewalld_opens_only_allowed_services` (http/https, dns, cockpit, vpn 51820/udp; no 5432/1883/3000/9090 public application ports), `test_ssh_config_requires_pq_kex_and_hybrid_mldsa_signatures` (assert `KexAlgorithms` is exactly `mlkem768x25519-sha256`, `HostKeyAlgorithms`/`PubkeyAcceptedAlgorithms`/`CASignatureAlgorithms` include `ssh-mldsa44-ed25519` and no legacy classical-only algorithms), `test_bootstrap_host_dry_run_does_not_modify_host` (runs with `--dry-run`, asserts no writes and exit 0, output contains planned actions, never `sudo` executed), `test_bootstrap_host_has_no_legacy_cron_touch` (static scan for `crontab`, `~/src`, portainer, wg-easy legacy paths), `test_bootstrap_never_reads_home_ssh_dir`.
- [ ] **Step 2: Run tests to verify failure:** `python3 -m unittest tests.test_host_config -v` → FAIL.
- [ ] **Step 3: Implement** sysctl file, firewalld script accepting `CADDY_HTTP_PORT`/`CADDY_HTTPS_PORT`/`LAN_CIDR`/`VPN_PORT` with `--dry-run`, Cockpit README (open only LAN, no config copy), `host/ssh/99-arp-homelab-pq.conf` (OpenSSH >= 10.6 PQ hybrid KEX `mlkem768x25519-sha256` and ML-DSA-44/Ed25519 hybrid signatures for host/user/CA; host keys generated in `/etc/ssh` by the host bootstrap, never reading/listing `~/.ssh`), and `bootstrap_host.py` that applies sysctl via `sysctl --system`, installs sshd drop-in, generates host keys in `/etc/ssh` if missing, enables linger, reloads firewalld and sshd, never touches legacy containers/crontab. Print only action descriptions.
- [ ] **Step 4: Run tests to verify pass:** `python3 -m unittest tests.test_host_config -v` → PASS; `python3 scripts/bootstrap_host.py --dry-run` → exit 0.
- [ ] **Step 5: Commit:** `git add host scripts/bootstrap_host.py tests/test_host_config.py && git commit -m "feat: add host prerequisites bootstrap"`.

### Task 3: Config renderer and secrets initializer

**Files:**
- Create: `scripts/lib/__init__.py`
- Create: `scripts/lib/render.py`
- Create: `scripts/render_configs.py`
- Create: `scripts/secrets_init.py`
- Create: `config/README.md`
- Test: `tests/test_render_and_secrets.py`

**Interfaces:**
- Consumes: `.env.example`; `~/.config/arp-homelab/` target layout.
- Produces: `scripts/render_configs.py --source config/ --dest ~/.config/arp-homelab/ [--dry-run]`; `scripts/secrets_init.py [--dry-run]`; secret names manifest `scripts/secret_names.py` or constant list `SECRET_NAMES = [...]` shared by both scripts (e.g. `postgres_admin_password`, `authelia_jwt_secret`, `authelia_storage_encryption_key`, `authelia_oidc_hmac_secret`, `lldap_jwt_secret`, `lldap_admin_password`, `pgadmin_password` excluded, app client secrets, `vaultwarden_admin_token`, `artemis_admin_password`, `crowdsec_bouncer_key`).

- [ ] **Step 1: Write failing tests** in `tests/test_render_and_secrets.py`: `test_render_substitutes_non_secret_variables_only` (temp template containing `${INTERNAL_DOMAIN}` renders, `${SECRET_VALUE}` or unknown var fails with error), `test_render_never_writes_secret_values` (secret names in `SECRET_NAMES` must not be substituted from env), `test_secrets_init_creates_mode_600_files_without_printing_values` (temp HOME; assert files mode 600, stdout/stderr contain no generated value; assert 32/64-byte urlsafe randomness), `test_secrets_init_is_idempotent` (second run preserves existing file content), `test_secrets_init_dry_run_writes_nothing`.
- [ ] **Step 2: Run tests to verify failure:** `python3 -m unittest tests.test_render_and_secrets -v` → FAIL.
- [ ] **Step 3: Implement** `SECRET_NAMES` list, render wrapper for `${VAR}` substitution of non-secret `.env` keys only (reject unresolved placeholders and secret names), template render with mode 0640; `secrets_init.py` creates missing secrets under `${HOMELAB_CONFIG_DIR:-$HOME/.config/arp-homelab}/secrets/<name>` mode 0600 using `secrets.token_urlsafe`, never prints values, optionally creates Podman secrets via `podman secret create --replace` if `--podman` and not dry-run; Makefile targets `render`, `secrets-init`.
- [ ] **Step 4: Run tests to verify pass:** `python3 -m unittest tests.test_render_and_secrets -v` → PASS.
- [ ] **Step 5: Commit:** `git add scripts config/README.md tests/test_render_and_secrets.py Makefile && git commit -m "feat: add config renderer and secrets initializer"`.

### Task 4: Network and Layer 0 — Technitium, step-ca, Caddy

**Files:**
- Create: `quadlet/homelab.network`
- Create: `quadlet/00-dns/technitium.container`
- Create: `quadlet/01-security-pki/step-ca.container`
- Create: `quadlet/02-ingress/caddy.container`
- Create: `config/technitium/technitium.env.example`
- Create: `config/step-ca/step-ca.json.tpl`
- Create: `config/step-ca/root_ca.crt.tpl` (public root export placeholder/reference)
- Create: `config/caddy/Caddyfile.tpl`
- Create: `containers/caddy/Containerfile` (Caddy + CrowdSec bouncer plugin, pinned version)
- Create: `scripts/tls_helpers.py` (extract step-ca root pool for Caddy and service cert paths; no secrets printed)
- Test: `tests/test_foundation.py`

**Interfaces:**
- Consumes: `render_configs.py`, `secrets_init.py`.
- Produces: Quadlet units with container names `technitium`, `step-ca`, `caddy`, network `homelab-net`; Caddy internal port 80/443 and config routes for later services; `Caddyfile.tpl` uses `{$PUBLIC_DOMAIN}`/`{$INTERNAL_DOMAIN}` placeholders; step-ca ACME endpoint consumed by Caddy.

- [ ] **Step 1: Write failing tests** in `tests/test_foundation.py`: `test_network_networkname_homelab_net`, `test_foundation_units_have_image_network_install_and_no_published_ports_except_caddy`, `test_caddy_publishes_configurable_host_ports_only`, `test_caddyfile_has_no_tls_insecure_skip_verify`, `test_caddyfile_has_no_http_upstreams`, `test_caddy_upstreams_use_https_and_step_ca_trust_pool`, `test_caddyfile_contains_internal_acme_and_public_routes_placeholders`, `test_step_ca_config_has_acme_provisioner_and_internal_service_certs`, `test_step_ca_cert_profiles_align_letsencrypt_ecdsa_p384_ca_and_p256_leaves`, `test_caddy_build_and_config_enable_tls13_hybrid_mlkem_and_accept_ecdsa_chains` (no TLS 1.2 internal, no classical-only internal cert profile), `test_technitium_unit_has_selinux_z_and_dns_port_allowed_only_where_expected`, `test_foundation_units_render_with_placeholders_not_secrets`.
- [ ] **Step 2: Run tests to verify failure:** `python3 -m unittest tests.test_foundation -v` → FAIL.
- [ ] **Step 3: Implement** `homelab.network` (`NetworkName=homelab-net`), three `.container` units on `homelab-net` with pinned image refs/tags in variables or clearly marked image tags, `PublishPort=` for Caddy `${CADDY_HTTP_PORT}:80` / `${CADDY_HTTPS_PORT}:443` (or host port default 8000/4430 documented), Technitium `PublishPort=53:53/udp` and `53:53/tcp` (LAN-only via firewalld), step-ca internal only (pinned version, profiles aligned with Let's Encrypt ECDSA: root/intermediate P-384, leaf P-256; PQ profile switch documented for when LE adds PQ); `Containerfile` for Caddy with CrowdSec bouncer (TLS 1.3 + hybrid ML-KEM, ECDSA chains, prepared for PQ profile switch); `step-ca.json.tpl` with ACME/provisioner config for Caddy and service certificates; `Caddyfile.tpl` step-ca root trust pool and HTTPS upstreams (`https://<service>.<INTERNAL_DOMAIN>`) with `tls_server_name`; `tls_helpers.py` exposes root pool path and validates no insecure upstream; templates with placeholders and secret *references* only (`/run/secrets/...` or env vars, no literal values).
- [ ] **Step 4: Run tests to verify pass:** `python3 -m unittest tests.test_foundation -v` → PASS; `make check` → PASS.
- [ ] **Step 5: Commit:** `git add quadlet config containers tests/test_foundation.py && git commit -m "feat: add network and layer 0 foundation services"`.

### Task 4b: Automatic certificate rotation (internal and external)

**Files:**
- Create: `scripts/cert_renew.py`
- Create: `scripts/trust_bundle.py`
- Create: `config/ca/README.md`, `config/ca/trust-bundle.mount.tpl`
- Create: `config/cert-renewer/cert-renewer.yaml.tpl`
- Create: `host/systemd/arp-homelab-cert-renew.service`, `host/systemd/arp-homelab-cert-renew.timer`
- Modify: `quadlet/02-ingress/caddy.container`, `config/caddy/Caddyfile.tpl`, `config/step-ca/step-ca.json.tpl`, `Makefile`
- Test: `tests/test_cert_rotation.py`

**Interfaces:**
- Consumes: Caddy ACME config + step-ca ACME/provisioner + service cert volumes from Tasks 4–7.
- Produces: `python3 scripts/cert_renew.py [--dry-run] [--check-only]`; `python3 scripts/trust_bundle.py [--dry-run]`; systemd timer `arp-homelab-cert-renew.timer` (twice daily + randomized delay); renewal policy `renew_before_ratio=0.33` / `renew_before_days=30`; per-service reload hooks (systemd unit or sidecar reload); PostgreSQL reload hook `pg_reload_conf()`; shared trust bundle at `/etc/arp-homelab/ca/step-ca-root.crt` mounted read-only in every component; redacted logs; optional Gotify notification on failure.

- [ ] **Step 1: Write failing tests** in `tests/test_cert_rotation.py`: `test_caddy_auto_renews_lets_encrypt_and_internal_acme` (no manual cert files for Caddy server certs; ACME config present for both issuers), `test_cert_renew_timer_runs_twice_daily_with_jitter_and_no_cron` (assert timer `OnCalendar`/`RandomizedDelaySec`, no crontab usage), `test_cert_renew_triggers_before_threshold` (mock cert expiry < 1/3 or < 30 days → renew requested; far expiry → skipped), `test_cert_renew_atomic_write_keeps_old_cert_on_failure` (temp cert files, simulated failure leaves previous valid files untouched), `test_cert_renew_reloads_only_affected_service` (mocked systemctl reload hook called for target only), `test_cert_renew_never_prints_private_key_or_token`, `test_cert_renew_handles_ecdsa_certificates_and_atomic_rotation_and_is_ready_for_pq_profile_switch`, `test_postgres_cert_renewal_triggers_reload`, `test_trust_bundle_contains_old_and_new_root_during_overlap_then_switches_atomically`, `test_every_component_mounts_shared_trust_bundle` (scan all Quadlet units/configs), `test_no_component_disables_tls_verification` (no `verify=false`, `sslmode=disable/prefer/require`, `tls_insecure_skip_verify`).
- [ ] **Step 2: Run tests to verify failure:** `python3 -m unittest tests.test_cert_rotation -v` → FAIL.
- [ ] **Step 3: Implement** `cert_renew.py` (reads config/TLS volume manifest, checks `notAfter` via `cryptography`-free parser or `openssl x509 -enddate` only, runs `step ca renew` via helper container/CLI, writes temp files + `os.replace`, chmod 600, calls configured reload hook including PostgreSQL `pg_reload_conf()` via `podman exec`, logs redacted, dry-run/check-only modes), `trust_bundle.py` (manages overlap roots and atomic bundle updates, no secret output), `cert-renewer.yaml.tpl`, systemd user service/timer templates, CA docs/mount template, update Caddy/step-ca templates and Makefile targets. Ensure timer/unit and trust mount are installed by `install_quadlets.py`.
- [ ] **Step 4: Run tests to verify pass:** `python3 -m unittest tests.test_cert_rotation -v` → PASS; `make check` → PASS.
- [ ] **Step 5: Commit:** `git add scripts/cert_renew.py config/cert-renewer host/systemd quadlet/00-dns config/caddy config/step-ca tests/test_cert_rotation.py Makefile && git commit -m "feat: add automatic certificate rotation"`.

### Task 5: Layer 1 (LLDAP, Authelia) and Layer 2 (PostgreSQL, ActiveMQ Artemis)

**Files:**
- Create: `quadlet/05-identity/lldap.container`, `quadlet/05-identity/authelia.container`
- Create: `quadlet/04-data/postgres.container`, `quadlet/06-messaging/artemis.container`
- Create: `config/lldap/lldap.env.example`, `config/authelia/configuration.yml.tpl`, `config/postgres/init-db.sh.tpl`, `config/artemis/artemis.tpl`
- Test: `tests/test_identity_data.py`

**Interfaces:**
- Consumes: `homelab-net`, layer 0 dependencies (`After=step-ca.service`, etc.), renderer/secrets.
- Produces: container names `lldap`, `authelia`, `postgres`, `artemis`; PostgreSQL init script creates dedicated DB/users for Authelia, Forgejo, Vaultwarden, Sync-in, Gotify, ActiveMQ Artemis; Authelia config includes OIDC provider block and LDAP backend to `lldap:3890`; Caddy routes updated later consume these names.

- [ ] **Step 1: Write failing tests** in `tests/test_identity_data.py`: `test_identity_data_units_on_homelab_net_with_boot_ordering` (assert `After=`/`Requires=` for postgres/lldap before authelia etc.), `test_authelia_has_oidc_provider_and_ldap_backend_and_no_insecure_ldap_bind` (LDAPS using step-ca certs; secrets referenced as env/file references), `test_artemis_is_2_9_plus_and_has_definitions_placeholder`, `test_postgres_ssl_enabled_with_step_ca_cert_paths`, `test_postgres_pg_hba_allows_hostssl_only`, `test_all_postgres_clients_use_sslmode_verify_full_and_trust_bundle` (Authelia/ActiveMQ Artemis/Forgejo/Vaultwarden/Sync-in/Gotify/vaultwarden-secrets-api configs/templates), `test_all_layers12_components_mount_shared_step_ca_trust_bundle`, `test_services_expose_internal_tls_endpoints_signed_by_step_ca`, `test_all_internal_cert_profiles_align_letsencrypt_ecdsa` (root/intermediate P-384, leaf P-256; same profile as LE), `test_internal_tls_prefers_tls13_with_hybrid_mlkem_kex` (TLS 1.2 minimum, no insecure configs), `test_pq_migration_toggle_documented_without_manual_rotation`, `test_postgres_uses_ecdsa_p256_leaf_aligned_letsencrypt`, `test_postgres_init_creates_service_users_without_plaintext_passwords` (uses placeholders/secret file references), `test_no_secret_values_in_templates`.
- [ ] **Step 2: Run tests to verify failure:** `python3 -m unittest tests.test_identity_data -v` → FAIL.
- [ ] **Step 3: Implement** four Quadlet units with volumes under `~/.local/share/arp-homelab/<service>` and `:Z`, configs/templates, dependency ordering, OIDC client definitions for later services (placeholders), step-ca-issued cert paths/volumes (`ssl=on` + `hostssl` only for PostgreSQL, LDAPS for LLDAP, HTTPS/TLS-terminator sidecars as needed), trust bundle mount and runtime trust env (`PGSSLROOTCERT`, `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, etc.), internal hostnames `<service>.<INTERNAL_DOMAIN>`. Update Makefile `render` to include these templates.
- [ ] **Step 4: Run tests to verify pass:** `python3 -m unittest tests.test_identity_data -v` → PASS.
- [ ] **Step 5: Commit:** `git add quadlet/05-identity quadlet/04-data config tests/test_identity_data.py Makefile && git commit -m "feat: add identity and data layers"`.

### Task 6: Layer 3 platform applications and Caddy routes

**Files:**
- Create: `quadlet/07-applications/forgejo.container`, `forgejo-runner.container`, `vaultwarden.container`, `vaultwarden-secrets-api.container`, `wg-easy.container`, `sync-in.container`, `gotify.container`, `static-site.container`
- Create: `config/forgejo/app.ini.tpl`, `config/forgejo-runner/config.yml.tpl`, `config/vaultwarden/vaultwarden.env.example`, `config/vaultwarden-secrets-api/config.env.example`, `config/wg-easy/wg-easy.env.example`, `config/sync-in/config.tpl`, `config/gotify/gotify.env.example`, `config/static/index.html`
- Modify: `config/caddy/Caddyfile.tpl`
- Test: `tests/test_applications.py`

**Interfaces:**
- Consumes: PostgreSQL/Authelia names and rendered env; secrets list in `scripts/secrets_init.py` (add missing OIDC client secrets and app tokens).
- Produces: container names and internal ports used by Caddy: `forgejo:3000`, `vaultwarden:80`, `vaultwarden-secrets-api:<port>`, `wg-easy:51821`, `sync-in:3000`, `gotify:80`, `static-site:80`; Caddy routes for public hosts with OIDC/forward_auth and internal admin routes; only `wg-easy` publishes `51820/udp` to host.

- [ ] **Step 1: Write failing tests** in `tests/test_applications.py`: `test_all_applications_units_on_homelab_net_and_no_host_publish_except_wg_easy_vpn`, `test_forgejo_runner_limits` (`MemoryMax=512M`, `CPUQuota=100%`, runner capacity 1), `test_caddy_routes_match_public_hosts_and_protect_admin_uis`, `test_all_applications_caddy_upstreams_are_https_with_step_ca_trust` (no `reverse_proxy http://`, every route uses `https://` + `tls_server_name` + `tls_trust_pool`), `test_each_application_service_has_internal_tls_endpoint` (native TLS or TLS-terminator sidecar with step-ca cert volume; no published app ports), `test_applications_internal_tls_endpoints_use_ecdsa_p256_certs_aligned_letsencrypt_and_tls13_hybrid_kex`, `test_applications_postgres_clients_use_sslmode_verify_full_and_trust_bundle` (Forgejo, Vaultwarden, Sync-in, Gotify, vaultwarden-secrets-api, etc.), `test_all_applications_components_mount_shared_step_ca_trust_bundle`, `test_services_use_oidc_or_forward_auth` (Gotify/ActiveMQ Artemis/Forgejo/Vaultwarden/Sync-in OIDC config references; ntfy absent), `test_static_site_and_secrets_api_configs_have_no_secrets`, `test_wg_easy_has_minimal_capabilities_and_documented_rootless_validation`.
- [ ] **Step 2: Run tests to verify failure:** `python3 -m unittest tests.test_applications -v` → FAIL.
- [ ] **Step 3: Implement** all eight units (plus sidecar TLS-terminator Quadlet units where native TLS unsupported), templates, step-ca cert mounts/renewal references for `*.home.lab` service names, PostgreSQL TLS `sslmode=verify-full` + `PGSSLROOTCERT` for every DB client, shared trust bundle mount/runtime trust settings in all units, `config/static/index.html` placeholder (no real content), Caddy HTTPS routes; add secrets names to initializer; ensure volumes under `~/.local/share/arp-homelab/<service>` with `:Z`.
- [ ] **Step 4: Run tests to verify pass:** `python3 -m unittest tests.test_applications -v` → PASS; `make check` → PASS.
- [ ] **Step 5: Commit:** `git add quadlet/07-applications config tests/test_applications.py scripts Makefile && git commit -m "feat: add layer 3 platform applications"`.

### Task 7: Layer 4 — CrowdSec and Caddy bouncer wiring

**Files:**
- Create: `quadlet/03-security-detection/crowdsec.container`
- Create: `config/crowdsec/config.yaml.tpl`, `config/crowdsec/acquis.yaml.tpl`
- Modify: `config/caddy/Caddyfile.tpl`, `containers/caddy/Containerfile`
- Test: `tests/test_security.py`

**Interfaces:**
- Consumes: Caddy log volume path and bouncer secret; Gotify for optional notifications; container `crowdsec` on `homelab-net`.
- Produces: CrowdSec reads Caddy JSON logs from a shared volume, bouncer configured in Caddyfile with API key from secret reference; Caddy not exposing CrowdSec UI/API publicly.

- [ ] **Step 1: Write failing tests** in `tests/test_security.py`: `test_crowdsec_reads_caddy_logs_volume`, `test_caddy_uses_crowdsec_bouncer_without_public_exposure`, `test_caddy_to_crowdsec_bouncer_uses_https_step_ca`, `test_crowdsec_config_references_secret_not_literal`, `test_caddy_build_includes_crowdsec_plugin_pinned`.
- [ ] **Step 2: Run tests to verify failure:** `python3 -m unittest tests.test_security -v` → FAIL.
- [ ] **Step 3: Implement** CrowdSec unit/config templates/acquisition, shared log volume on Caddy/CrowdSec, HTTPS step-ca internal endpoint for CrowdSec, bouncer module config in Caddyfile using HTTPS + trust pool, Containerfile pinned plugin build.
- [ ] **Step 4: Run tests to verify pass:** `python3 -m unittest tests.test_security -v` → PASS.
- [ ] **Step 5: Commit:** `git add quadlet/03-security-detection config containers tests/test_security.py && git commit -m "feat: add CrowdSec security layer and Caddy bouncer"`.

### Task 8: quadletman host service and external-app contract

**Files:**
- Create: `host/quadletman/README.md`, `host/quadletman/quadletman.env.example`, `host/quadletman/install.sh`
- Create: `docs/external-apps.md`, `apps/README.md`, `apps/_template/app.env.example`
- Modify: `config/caddy/Caddyfile.tpl`, `scripts/bootstrap_host.py`
- Test: `tests/test_quadletman_and_apps.py`

**Interfaces:**
- Consumes: Caddy route + Authelia forward_auth; host install script.
- Produces: quadletman available at internal hostname behind Caddy/Authelia with `QUADLETMAN_SECURE_COOKIES=true`; docs/template define external app contract (image, vars, secrets, volumes, domain, resources, no host publish). No business app included.

- [ ] **Step 1: Write failing tests** in `tests/test_quadletman_and_apps.py`: `test_quadletman_route_requires_auth_and_no_direct_public_exposure`, `test_quadletman_env_has_secure_cookies_and_no_test_auth_user`, `test_external_app_contract_mentions_image_secrets_oidc_no_code`, `test_apps_dir_contains_no_business_app_code_or_secrets`.
- [ ] **Step 2: Run tests to verify failure:** `python3 -m unittest tests.test_quadletman_and_apps -v` → FAIL.
- [ ] **Step 3: Implement** quadletman docs/install (`--dry-run`, pinned version, systemd service, env example placeholders), Caddy internal route behind Authelia, `docs/external-apps.md`, `apps/` template only.
- [ ] **Step 4: Run tests to verify pass:** `python3 -m unittest tests.test_quadletman_and_apps -v` → PASS.
- [ ] **Step 5: Commit:** `git add host/quadletman docs/external-apps.md apps config/caddy tests/test_quadletman_and_apps.py scripts/bootstrap_host.py && git commit -m "feat: add quadletman host integration and external app contract"`.

### Task 9: Install orchestrator, validation, operations docs and end-to-end dry run

**Files:**
- Create: `scripts/install_quadlets.py`
- Create: `scripts/validate.py`
- Create: `README.md`, `docs/operations.md`
- Modify: `Makefile`, `scripts/render_configs.py`, `scripts/secrets_init.py`, `scripts/bootstrap_host.py`
- Test: `tests/test_end_to_end.py`

**Interfaces:**
- Consumes: all scripts and units from Tasks 1–8.
- Produces: `make deploy --dry-run` / `python3 scripts/install_quadlets.py --dry-run`; `make validate`; `make status`/logs wrappers; installs units into `~/.config/containers/systemd/` and runs `systemctl --user daemon-reload`/`enable`/`start` in dependency order only when not dry-run; operations documentation (bootstrap, secrets rotation, root CA distribution, backups note, cutover note, legacy stack untouched).

- [ ] **Step 1: Write failing tests** in `tests/test_end_to_end.py`: `test_dry_run_plan_installs_all_layers_in_order_without_touching_legacy`, `test_dry_run_installs_cert_renew_timer_and_quadlet_units`, `test_validate_rejects_secret_in_rendered_file` (temp), `test_validate_requires_all_quadlets_network_and_install_section`, `test_validate_rejects_any_component_missing_ca_trust_bundle_or_postgres_verify_full`, `test_validate_rejects_manual_cert_rotation_instructions_or_cron`, `test_install_quadlets_is_idempotent_dry_run`, `test_make_check_runs_all_unit_tests`, `test_docs_have_all_required_mermaid_diagrams` (architecture.md contains mermaid blocks for overview, layers, network, OIDC, forward_auth, TLS, post-quantum profile, certificate rotation, PostgreSQL TLS, CrowdSec, secrets, deployment, external apps).
- [ ] **Step 2: Run tests to verify failure:** `python3 -m unittest tests.test_end_to_end -v` → FAIL.
- [ ] **Step 3: Implement** `install_quadlets.py` (dry-run default unless `--apply` or `APPLY=1`; copies templates/units, reloads systemd, starts by layer order, no legacy touch), `validate.py` (scan rendered and repo, check Quadlet required fields, allowed published ports, mermaid presence), README + operations doc, Makefile `validate`, `deploy`, `status`, `logs`.
- [ ] **Step 4: Run tests to verify pass:** `python3 -m unittest discover -s tests -v` → PASS; `make check` → PASS; `python3 scripts/install_quadlets.py --dry-run` → exit 0 and prints plan.
- [ ] **Step 5: Commit:** `git add Makefile README.md docs scripts tests && git commit -m "feat: add deployment orchestrator, validation and operations docs"`.
