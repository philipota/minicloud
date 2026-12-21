# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 141 files · ~94,958 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 58 file(s) not represented in the graph (top: .example 20, .container 19, (none) 7)
- WARNING: 58 of 244 files seen (24%) have no supported extractor and are missing from this graph entirely. It may look complete while representing only part of the codebase.

## Summary
- 1363 nodes · 3061 edges · 77 communities (40 shown, 37 thin omitted)
- Extraction: 92% EXTRACTED · 8% INFERRED · 0% AMBIGUOUS · INFERRED: 230 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `23ebafa9`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Server
- portal_agent.py
- installer.py
- ci.yml
- testing.T
- Store
- cert_renew.py
- Server
- _Mqtt5
- subprocess
- pathlib
- secrets_init.py
- routes/+page.svelte
- config.go
- build_env
- TestApplications
- TestIdentityData
- lldapproxy/proxy_test.go
- client.go
- [id]/+page.svelte
- architecture/+page.svelte
- argparse
- hooks
- package.json
- TestFoundation
- os
- architecture.go
- validate.py
- package_release.py
- TestSilo
- TestGraphifyProject
- +layout.svelte
- lldapproxy/proxy.go
- _MockOidc
- TestPortal
- status.py
- TestRuntimePKI
- TestPrekProject
- TestInstallIntegration
- TestSSO
- .test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth
- TestHostConfig
- TestSecurity
- main.go
- TestQuadletmanAndApps
- TestRepoHygiene
- TestRuntimeCaddy
- cert_bootstrap.sh
- TestArchifyArchitecture
- server.go
- arp-homelab.sh
- backup.sh
- silo_init.sh
- step_ca_init.sh
- TestRuntimePodman
- services/+page.svelte
- quadletman/install.sh
- install.sh
- install-release.sh
- build_portal.sh
- notify_failure.sh
- restore.sh
- scan-secrets.sh
- github.com/philipota/arp-homelab/portal
- api.ts
- account/+page.svelte
- Icon.svelte
- make_env
- TestProjectSkills
- tsconfig.json
- oidc.go
- +layout.ts
- validate.py

## God Nodes (most connected - your core abstractions)
1. `build_env()` - 58 edges
2. `Server` - 53 edges
3. `render_template()` - 37 edges
4. `TestIdentityData` - 18 edges
5. `Store` - 17 edges
6. `TestApplications` - 17 edges
7. `_Mqtt5` - 17 edges
8. `New()` - 17 edges
9. `errorMessage()` - 16 edges
10. `TestSSO` - 16 edges

## Surprising Connections (you probably didn't know these)
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → portal/internal/hawtioproxy/proxy.go
- `TestProxyHealthAndConfig()` --calls--> `LoadConfig()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → portal/internal/hawtioproxy/proxy.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/lldapproxy/proxy_test.go → portal/internal/lldapproxy/proxy.go
- `TestLoadConfigDefaultsAndValidation()` --calls--> `LoadConfig()`  [INFERRED]
  portal/internal/lldapproxy/proxy_test.go → portal/internal/lldapproxy/proxy.go
- `New()` --calls--> `buildCSP()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/frontend.go

## Import Cycles
- None detected.

## Communities (77 total, 37 thin omitted)

### Community 0 - "Server"
Cohesion: 0.08
Nodes (24): ActionResult, Client, LogsResult, UnitStatus, contentTypeFor(), isBlockedStatic(), isSPARoute(), pkcePair() (+16 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.05
Nodes (20): Agent, AgentError, build_agent(), expand_tilde(), main(), make_handler(), _authorized(), _body_json() (+12 more)

### Community 2 - "installer.py"
Cohesion: 0.14
Nodes (22): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+14 more)

### Community 3 - "ci.yml"
Cohesion: 0.07
Nodes (26): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+18 more)

### Community 4 - "testing.T"
Cohesion: 0.14
Nodes (23): fakeJWT(), newTestServer(), TestProxyHealthAndLogoutInterception(), TestProxyInjectsAdminSessionAndCachesLogin(), TestProxyRequiresAutheliaHeadersAndAdminGroup(), mustDo(), mustDoClient(), newFakeAgent() (+15 more)

### Community 5 - "Store"
Cohesion: 0.11
Nodes (23): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+15 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.10
Nodes (10): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+2 more)

### Community 7 - "Server"
Cohesion: 0.13
Nodes (8): cookieWriter, Server, session, Config, cookieWriter, Server, session, New()

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "subprocess"
Cohesion: 0.18
Nodes (7): TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run(), _totp(), _free_port(), _totp()

### Community 11 - "pathlib"
Cohesion: 0.11
Nodes (12): TestBackup, TestNotify, TestRestore, _ready(), _ready(), _ready(), _ready(), _ready() (+4 more)

### Community 12 - "secrets_init.py"
Cohesion: 0.16
Nodes (6): authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), TestRenderAndSecrets

### Community 13 - "routes/+page.svelte"
Cohesion: 0.06
Nodes (44): UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  }, status, unitIcon (+36 more)

### Community 14 - "config.go"
Cohesion: 0.30
Nodes (9): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+1 more)

### Community 15 - "build_env"
Cohesion: 0.08
Nodes (13): build_env(), copy_tree(), load_env_file(), load_secrets_dir(), render_env_example(), render_file(), render_template(), render_tree() (+5 more)

### Community 18 - "lldapproxy/proxy_test.go"
Cohesion: 0.27
Nodes (5): newTestServer(), TestProxyCachesHawtioLoginAndInterceptsAuthRoutes(), TestProxyHealthAndConfig(), TestProxyRequiresAutheliaHeadersAndAdminGroup(), TestLoadConfigDefaultsAndValidation()

### Community 19 - "client.go"
Cohesion: 0.15
Nodes (11): AgentError, CPUInfo, DiskInfo, MemoryInfo, SystemInfo, New(), buildCSP(), loadErrorTemplate() (+3 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (47): errorMessage(), actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart (+39 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (31): ArchEdge, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform(), arch (+23 more)

### Community 22 - "argparse"
Cohesion: 0.15
Nodes (8): apply_host_config(), main(), parse_args(), planned_actions(), atomic_write_bundle(), main(), merge_roots(), split_pem_blocks()

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.07
Nodes (35): devDependencies, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5, @tailwindcss/vite@4.3.5 (+27 more)

### Community 26 - "os"
Cohesion: 0.10
Nodes (16): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+8 more)

### Community 27 - "architecture.go"
Cohesion: 0.22
Nodes (9): archEdgeGeometry(), buildArchitecture(), layerRank(), ArchEdge, archEdgeSpec, ArchitectureData, ArchLayer, ArchNode (+1 more)

### Community 29 - "package_release.py"
Cohesion: 0.06
Nodes (23): GH_TOKEN, jobs, release, name, on, push, permissions, contents (+15 more)

### Community 32 - "+layout.svelte"
Cohesion: 0.07
Nodes (27): svelte@5.63.0, { onmenu, onsearch }, title, choose(), error, filtered, inputEl, loading (+19 more)

### Community 33 - "lldapproxy/proxy.go"
Cohesion: 0.53
Nodes (4): ensurePort(), envOr(), LoadConfig(), parseBool()

### Community 34 - "_MockOidc"
Cohesion: 0.18
Nodes (3): _free_port(), _MockOidc, TestRuntimeSilo

### Community 36 - "status.py"
Cohesion: 0.18
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 37 - "TestRuntimePKI"
Cohesion: 0.31
Nodes (3): _cert_serial(), _p12_serial(), TestRuntimePKI

### Community 41 - ".test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth"
Cohesion: 0.36
Nodes (6): _free_port(), TestRuntimeSSO, authorize(), curl(), make_cert(), run()

### Community 44 - "main.go"
Cohesion: 0.22
Nodes (12): Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy(), ensurePort() (+4 more)

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 57 - "services/+page.svelte"
Cohesion: 0.07
Nodes (30): { className = "h-4 w-full" }, startPolling(), onVisibility(), tick(), attentionCount, catalogError, categories, category (+22 more)

### Community 68 - "api.ts"
Cohesion: 0.07
Nodes (33): vitest@5.1.2, ActionResult, ApiError, APIErrorEnvelope, apiFetch(), apiJSON(), ApiJSONOptions, ArchitectureData (+25 more)

### Community 69 - "account/+page.svelte"
Cohesion: 0.12
Nodes (22): getMe(), logout(), MeResponse, handleLogout(), initials, loggingOut, { me, onclose }, clearSession() (+14 more)

### Community 70 - "Icon.svelte"
Cohesion: 0.11
Nodes (12): dialogEl, {
    open = false,
    title,
    message,
    warning,
    confirmLabel = "Confirmer",
    cancelLabel = "Annuler",
    tone = "primary",
    busy = false,
    error,
    onconfirm,
    oncancel,
  }, {
    icon = "info",
    title,
    message,
    actionLabel,
    onaction,
  }, { message, title = "Indisponible", onretry }, icons, { name, size = 18, label }, {
    label,
    value,
    note,
    percent,
    icon = "activity",
  }, meterTone (+4 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, #lib, $app/tsconfig

### Community 74 - "oidc.go"
Cohesion: 0.16
Nodes (7): newHTTPClient(), newOIDCManager(), newSessionStore(), newStatusProvider(), groupList, oidcClaims, oidcManager

### Community 76 - "validate.py"
Cohesion: 0.36
Nodes (4): contains_secret(), main(), parse_args(), verify_repo()

## Knowledge Gaps
- **2 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 510 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **37 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `build_env()` connect `build_env` to `_Mqtt5`, `subprocess`, `pathlib`, `secrets_init.py`, `argparse`, `os`, `TestSilo`, `TestPortal`, `status.py`, `TestSSO`, `.test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth`, `TestRuntimeCaddy`, `validate.py`?**
  _High betweenness centrality (0.018) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig` to the rest of the system?**
  _2 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.07706374085684431 - nodes in this community are weakly interconnected._
- **Why does `ci_local.sh script` connect `package_release.py` to `ci.yml`?**
  _High betweenness centrality (0.014) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.053410893707033315 - nodes in this community are weakly interconnected._
- **Why does `svelte` connect `+layout.svelte` to `routes/+page.svelte`, `[id]/+page.svelte`, `architecture/+page.svelte`, `package.json`, `services/+page.svelte`?**
  _High betweenness centrality (0.012) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.13636363636363635 - nodes in this community are weakly interconnected._