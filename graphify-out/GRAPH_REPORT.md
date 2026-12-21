# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 143 files · ~96,562 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 58 file(s) not represented in the graph (top: .example 20, .container 19, (none) 7)
- WARNING: 58 of 246 files seen (24%) have no supported extractor and are missing from this graph entirely. It may look complete while representing only part of the codebase.

## Summary
- 1408 nodes · 3132 edges · 83 communities (48 shown, 35 thin omitted)
- Extraction: 93% EXTRACTED · 7% INFERRED · 0% AMBIGUOUS · INFERRED: 209 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `f191f9ce`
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
- session.go
- _Mqtt5
- subprocess
- pathlib
- huma.go
- routes/+page.svelte
- config.go
- render.py
- TestApplications
- TestIdentityData
- lldapproxy/proxy_test.go
- client.go
- [id]/+page.svelte
- architecture/+page.svelte
- trust_bundle.py
- hooks
- package.json
- TestFoundation
- os
- architecture.go
- validate.py
- hawtioproxy/proxy.go
- TestSilo
- TestGraphifyProject
- +layout.svelte
- +layout.svelte
- _MockOidc
- TestPortal
- status.py
- TestRuntimePKI
- TestPrekProject
- TestInstallIntegration
- build_env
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
- subprocess
- TestProjectSkills
- tsconfig.json
- status.go
- +layout.ts
- server.go
- context.Context
- Client
- os
- .test_real_authelia_auth_code_pkce_totp_token_authenticates_artemis_mqtt
- oidcManager

## God Nodes (most connected - your core abstractions)
1. `build_env()` - 58 edges
2. `Server` - 54 edges
3. `render_template()` - 37 edges
4. `New()` - 19 edges
5. `TestIdentityData` - 18 edges
6. `newTestPortal()` - 17 edges
7. `mustDo()` - 17 edges
8. `_Mqtt5` - 17 edges
9. `Store` - 17 edges
10. `TestApplications` - 17 edges

## Surprising Connections (you probably didn't know these)
- `New()` --calls--> `buildCSP()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/frontend.go
- `New()` --calls--> `loadIndexHTML()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/frontend.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → portal/internal/server/server.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/lldapproxy/proxy_test.go → portal/internal/server/server.go
- `New()` --calls--> `newOIDCManager()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/oidc.go

## Import Cycles
- None detected.

## Communities (83 total, 35 thin omitted)

### Community 0 - "Server"
Cohesion: 0.22
Nodes (4): writeAPIError(), csrfMatches(), Server, Session

### Community 1 - "portal_agent.py"
Cohesion: 0.05
Nodes (20): Agent, AgentError, build_agent(), expand_tilde(), main(), make_handler(), _authorized(), _body_json() (+12 more)

### Community 2 - "installer.py"
Cohesion: 0.07
Nodes (28): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+20 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - "testing.T"
Cohesion: 0.16
Nodes (20): TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo(), mustDoClient(), newFakeAgent(), newMockOIDC(), newTestPortal(), readAll() (+12 more)

### Community 5 - "Store"
Cohesion: 0.18
Nodes (17): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+9 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.10
Nodes (10): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+2 more)

### Community 7 - "Server"
Cohesion: 0.18
Nodes (9): Config, cookieWriter, Server, session, ensurePort(), envOr(), LoadConfig(), New() (+1 more)

### Community 8 - "session.go"
Cohesion: 0.18
Nodes (8): jwtExpiry(), pkcePair(), newOIDCStateStore(), randomToken(), oidcFlowState, oidcStateStore, sessionStore, User

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "subprocess"
Cohesion: 0.21
Nodes (4): authelia_password_hash(), _b64_authelia(), _totp(), _totp()

### Community 11 - "pathlib"
Cohesion: 0.12
Nodes (3): TestBackup, TestNotify, TestRestore

### Community 12 - "huma.go"
Cohesion: 0.11
Nodes (14): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, architectureOutput, getServiceInput, getServiceOutput, listServicesInput (+6 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.06
Nodes (44): UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  }, status, unitIcon (+36 more)

### Community 14 - "config.go"
Cohesion: 0.50
Nodes (7): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile()

### Community 15 - "render.py"
Cohesion: 0.15
Nodes (8): copy_tree(), load_env_file(), load_secrets_dir(), render_env_example(), render_file(), render_tree(), main(), parse_args()

### Community 18 - "lldapproxy/proxy_test.go"
Cohesion: 0.15
Nodes (12): TestLoadFromFiles(), TestLoadRequiresIssuerAndSecrets(), newTestServer(), TestProxyCachesHawtioLoginAndInterceptsAuthRoutes(), TestProxyHealthAndConfig(), TestProxyRequiresAutheliaHeadersAndAdminGroup(), fakeJWT(), newTestServer() (+4 more)

### Community 19 - "client.go"
Cohesion: 0.14
Nodes (9): New(), buildCSP(), contentTypeFor(), isBlockedStatic(), isSPARoute(), loadErrorTemplate(), loadIndexHTML(), New() (+1 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (47): errorMessage(), actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart (+39 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.06
Nodes (34): ArchEdge, edgeTouches(), neighborIds(), edges, startPolling(), onVisibility(), tick(), activeEdges (+26 more)

### Community 22 - "trust_bundle.py"
Cohesion: 0.29
Nodes (4): atomic_write_bundle(), main(), merge_roots(), split_pem_blocks()

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.07
Nodes (37): devDependencies, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5, @tailwindcss/vite@4.3.5 (+29 more)

### Community 26 - "os"
Cohesion: 0.08
Nodes (20): apply_host_config(), main(), parse_args(), planned_actions(), main(), parse_args(), collect_quadlet_sources(), install_quadlets() (+12 more)

### Community 27 - "architecture.go"
Cohesion: 0.17
Nodes (11): archEdgeGeometry(), buildArchitecture(), layerRank(), healthPresentation(), unitPresentation(), ArchEdge, archEdgeSpec, ArchitectureData (+3 more)

### Community 29 - "hawtioproxy/proxy.go"
Cohesion: 0.20
Nodes (10): Config, cookieWriter, Server, session, runArtemisProxy(), ensurePort(), envOr(), LoadConfig() (+2 more)

### Community 32 - "+layout.svelte"
Cohesion: 0.09
Nodes (21): { onmenu, onsearch }, title, choose(), error, filtered, inputEl, loading, onkeydown() (+13 more)

### Community 33 - "+layout.svelte"
Cohesion: 0.12
Nodes (13): svelte@5.63.0, getMe(), MeResponse, { message, title = "Indisponible", onretry }, loadSession(), session, error, status (+5 more)

### Community 34 - "_MockOidc"
Cohesion: 0.18
Nodes (3): _free_port(), _MockOidc, TestRuntimeSilo

### Community 36 - "status.py"
Cohesion: 0.23
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 37 - "TestRuntimePKI"
Cohesion: 0.31
Nodes (3): _cert_serial(), _p12_serial(), TestRuntimePKI

### Community 40 - "build_env"
Cohesion: 0.06
Nodes (10): build_env(), render_template(), generate_secrets(), main(), parse_args(), TestRenderAndSecrets, TestRuntimeAutheliaConfig, TestRuntimeQuadlet (+2 more)

### Community 41 - ".test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth"
Cohesion: 0.36
Nodes (6): _free_port(), TestRuntimeSSO, authorize(), curl(), make_cert(), run()

### Community 44 - "main.go"
Cohesion: 0.15
Nodes (7): artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), groupList, oidcClaims

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 51 - "server.go"
Cohesion: 0.15
Nodes (6): AgentError, CPUInfo, DiskInfo, MemoryInfo, SystemInfo, systemOutput

### Community 57 - "services/+page.svelte"
Cohesion: 0.07
Nodes (36): Service, ServiceDetail, { className = "h-4 w-full" }, filterAndSortServices(), priority(), ServiceFilterState, serviceSearchText(), ServiceStatusFilter (+28 more)

### Community 68 - "api.ts"
Cohesion: 0.10
Nodes (22): ActionResult, ApiError, APIErrorEnvelope, apiFetch(), apiJSON(), ApiJSONOptions, ArchitectureData, ArchLayer (+14 more)

### Community 69 - "account/+page.svelte"
Cohesion: 0.14
Nodes (18): logout(), handleLogout(), initials, loggingOut, { me, onclose }, clearSession(), dismissToast(), pushToast() (+10 more)

### Community 70 - "Icon.svelte"
Cohesion: 0.12
Nodes (11): dialogEl, {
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
  }, icons, { name, size = 18, label }, {
    label,
    value,
    note,
    percent,
    icon = "activity",
  }, meterTone, pct (+3 more)

### Community 71 - "subprocess"
Cohesion: 0.19
Nodes (11): make_env(), TestCutover, _ready(), _ready(), _ready(), _ready(), _ready(), _images_ready() (+3 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, #lib, $app/tsconfig

### Community 74 - "status.go"
Cohesion: 0.38
Nodes (6): newHTTPClient(), newOIDCManager(), newStatusProvider(), statusProvider, StatusResult, statusSnapshot

### Community 76 - "server.go"
Cohesion: 0.14
Nodes (9): decodeJSONBody(), parseIfMatch(), readLimitedBody(), writeAPIErrorFields(), writeJSON(), apiEnvelopeError, apiErrorBody, apiErrorEnvelope (+1 more)

### Community 77 - "context.Context"
Cohesion: 0.30
Nodes (5): apiRequestFromContext(), apiSessionFromContext(), newAPIError(), requireAPIAdminContext(), emptyInput

### Community 78 - "Client"
Cohesion: 0.19
Nodes (7): ActionResult, Client, LogsResult, UnitStatus, listUnitsOutput, unitActionOutput, unitLogsOutput

### Community 79 - "os"
Cohesion: 0.26
Nodes (4): check_data_ownership(), data_mount_relpaths(), ensure_data_dirs(), TestOwnership

### Community 80 - ".test_real_authelia_auth_code_pkce_totp_token_authenticates_artemis_mqtt"
Cohesion: 0.24
Nodes (6): TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run(), TestRuntimeArtemisCluster, _free_port()

## Knowledge Gaps
- **2 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 525 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **35 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `build_env()` connect `build_env` to `_Mqtt5`, `subprocess`, `pathlib`, `render.py`, `os`, `TestSilo`, `TestPortal`, `status.py`, `TestInstallIntegration`, `.test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth`, `TestRuntimeCaddy`, `subprocess`, `os`, `.test_real_authelia_auth_code_pkce_totp_token_authenticates_artemis_mqtt`?**
  _High betweenness centrality (0.029) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig` to the rest of the system?**
  _2 weakly-connected nodes found - possible missing edges._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.053410893707033315 - nodes in this community are weakly interconnected._
- **Why does `_Mqtt5` connect `_Mqtt5` to `subprocess`, `subprocess`, `.test_real_authelia_auth_code_pkce_totp_token_authenticates_artemis_mqtt`?**
  _High betweenness centrality (0.014) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.07017543859649122 - nodes in this community are weakly interconnected._
- **Should `ci.yml` be split into smaller, more focused modules?**
  _Cohesion score 0.043478260869565216 - nodes in this community are weakly interconnected._
- **Should `cert_renew.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10052910052910052 - nodes in this community are weakly interconnected._