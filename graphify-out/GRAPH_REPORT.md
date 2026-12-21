# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 148 files · ~103,939 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 58 file(s) not represented in the graph (top: .example 20, .container 19, (none) 7)
- WARNING: 58 of 251 files seen (23%) have no supported extractor and are missing from this graph entirely. It may look complete while representing only part of the codebase.

## Summary
- 1499 nodes · 3421 edges · 83 communities (47 shown, 36 thin omitted)
- Extraction: 92% EXTRACTED · 8% INFERRED · 0% AMBIGUOUS · INFERRED: 283 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `fe62dae4`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Server
- portal_agent.py
- installer.py
- ci.yml
- testing.T
- Store
- os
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
- secrets_init.py
- hooks
- package.json
- TestFoundation
- os
- architecture.go
- validate.py
- TestSSO
- TestSilo
- TestGraphifyProject
- CommandPalette.svelte
- docs/+page.svelte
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
- TestCertRotation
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
- .architectureData
- +layout.ts
- statusRecorder
- context.Context
- Client
- os
- client.go
- oidcManager
- Server

## God Nodes (most connected - your core abstractions)
1. `Server` - 76 edges
2. `build_env()` - 58 edges
3. `render_template()` - 37 edges
4. `New()` - 21 edges
5. `mustDo()` - 20 edges
6. `errorMessage()` - 19 edges
7. `newTestPortal()` - 19 edges
8. `TestIdentityData` - 18 edges
9. `apiFetch()` - 17 edges
10. `readAll()` - 17 edges

## Surprising Connections (you probably didn't know these)
- `TestHumaIdentityAndDirectoryEndpoints()` --calls--> `newDirectoryClient()`  [INFERRED]
  portal/internal/server/directory_test.go → portal/internal/server/directory.go
- `TestGraphQLUnifiedAPIAndActionsOnBothAPIs()` --calls--> `newDirectoryClient()`  [INFERRED]
  portal/internal/server/graphql_test.go → portal/internal/server/directory.go
- `New()` --calls--> `buildCSP()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/frontend.go
- `New()` --calls--> `loadIndexHTML()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/frontend.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → portal/internal/server/server.go

## Import Cycles
- None detected.

## Communities (83 total, 36 thin omitted)

### Community 0 - "Server"
Cohesion: 0.15
Nodes (12): contentTypeFor(), isBlockedStatic(), isSPARoute(), graphQLOperationType(), writeGraphQLError(), decodeJSONBody(), parseIfMatch(), readLimitedBody() (+4 more)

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
Nodes (24): newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo(), mustDoClient() (+16 more)

### Community 5 - "Store"
Cohesion: 0.16
Nodes (17): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+9 more)

### Community 6 - "os"
Cohesion: 0.12
Nodes (13): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+5 more)

### Community 7 - "Server"
Cohesion: 0.13
Nodes (9): cookieWriter, Server, session, Config, cookieWriter, Server, session, jwtExpiry() (+1 more)

### Community 8 - "session.go"
Cohesion: 0.23
Nodes (8): pkcePair(), newOIDCStateStore(), randomToken(), oidcFlowState, oidcStateStore, Session, sessionStore, User

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "subprocess"
Cohesion: 0.25
Nodes (3): TestRuntimeArtemisAutheliaOidc, _totp(), _totp()

### Community 11 - "pathlib"
Cohesion: 0.12
Nodes (3): TestBackup, TestNotify, TestRestore

### Community 12 - "huma.go"
Cohesion: 0.07
Nodes (19): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, apiEnvelopeError, architectureOutput, directoryGroupsOutput, directoryUsersOutput (+11 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.06
Nodes (46): StatusSnapshot, SystemInfo, UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  } (+38 more)

### Community 14 - "config.go"
Cohesion: 0.28
Nodes (10): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+2 more)

### Community 15 - "render.py"
Cohesion: 0.15
Nodes (8): copy_tree(), load_env_file(), load_secrets_dir(), render_env_example(), render_file(), render_tree(), main(), parse_args()

### Community 18 - "lldapproxy/proxy_test.go"
Cohesion: 0.18
Nodes (10): newTestServer(), TestProxyCachesHawtioLoginAndInterceptsAuthRoutes(), TestProxyHealthAndConfig(), TestProxyRequiresAutheliaHeadersAndAdminGroup(), fakeJWT(), newTestServer(), TestLoadConfigDefaultsAndValidation(), TestProxyHealthAndLogoutInterception() (+2 more)

### Community 19 - "client.go"
Cohesion: 0.13
Nodes (9): newDirectoryClient(), buildCSP(), loadErrorTemplate(), loadIndexHTML(), newHTTPClient(), newOIDCManager(), New(), newSessionStore() (+1 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.06
Nodes (35): ArchEdge, ArchitectureData, edgeTouches(), neighborIds(), edges, startPolling(), onVisibility(), tick() (+27 more)

### Community 22 - "secrets_init.py"
Cohesion: 0.17
Nodes (7): authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), TestRenderAndSecrets, TestRuntimeAutheliaConfig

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
Cohesion: 0.22
Nodes (9): archEdgeGeometry(), buildArchitecture(), layerRank(), ArchEdge, archEdgeSpec, ArchitectureData, ArchLayer, ArchNode (+1 more)

### Community 32 - "CommandPalette.svelte"
Cohesion: 0.20
Nodes (10): choose(), error, filtered, inputEl, loading, onkeydown(), { open = false, onclose }, query (+2 more)

### Community 33 - "docs/+page.svelte"
Cohesion: 0.22
Nodes (5): svelte@5.63.0, { message, title = "Indisponible", onretry }, error, status, svelte

### Community 34 - "_MockOidc"
Cohesion: 0.18
Nodes (3): _free_port(), _MockOidc, TestRuntimeSilo

### Community 36 - "status.py"
Cohesion: 0.19
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 37 - "TestRuntimePKI"
Cohesion: 0.31
Nodes (3): _cert_serial(), _p12_serial(), TestRuntimePKI

### Community 40 - "build_env"
Cohesion: 0.12
Nodes (8): build_env(), render_template(), curl_api(), make_cert(), run(), TestRuntimeArtemisCluster, _free_port(), TestRuntimeCaddy

### Community 41 - ".test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth"
Cohesion: 0.36
Nodes (6): _free_port(), TestRuntimeSSO, authorize(), curl(), make_cert(), run()

### Community 44 - "main.go"
Cohesion: 0.13
Nodes (14): Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy(), ensurePort() (+6 more)

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 51 - "server.go"
Cohesion: 0.11
Nodes (16): ensurePort(), envOr(), LoadConfig(), parseBool(), apiErrorBody, apiErrorEnvelope, DirectoryGroup, DirectoryGroupRef (+8 more)

### Community 57 - "services/+page.svelte"
Cohesion: 0.07
Nodes (36): Service, ServiceDetail, { className = "h-4 w-full" }, filterAndSortServices(), priority(), ServiceFilterState, serviceSearchText(), ServiceStatusFilter (+28 more)

### Community 68 - "api.ts"
Cohesion: 0.06
Nodes (43): ActionResult, ApiError, APIErrorEnvelope, apiFetch(), apiJSON(), ApiJSONOptions, ArchLayer, ArchNode (+35 more)

### Community 69 - "account/+page.svelte"
Cohesion: 0.07
Nodes (37): getMe(), logout(), MeResponse, handleLogout(), initials, loggingOut, { me, onclose }, { onmenu, onsearch } (+29 more)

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
Cohesion: 0.16
Nodes (12): make_env(), TestCutover, _ready(), _ready(), _ready(), _ready(), _ready(), _images_ready() (+4 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, #lib, $app/tsconfig

### Community 74 - ".architectureData"
Cohesion: 0.21
Nodes (7): healthPresentation(), unitPresentation(), statusInput, statusOutput, statusProvider, StatusResult, statusSnapshot

### Community 77 - "context.Context"
Cohesion: 0.23
Nodes (6): apiRequestFromContext(), apiSessionFromContext(), newAPIError(), requireAPIAdminContext(), directoryClient, emptyInput

### Community 78 - "Client"
Cohesion: 0.18
Nodes (8): ActionResult, Client, LogsResult, UnitStatus, New(), listUnitsOutput, unitActionOutput, unitLogsOutput

### Community 79 - "os"
Cohesion: 0.27
Nodes (4): check_data_ownership(), data_mount_relpaths(), ensure_data_dirs(), TestOwnership

### Community 80 - "client.go"
Cohesion: 0.31
Nodes (6): AgentError, CPUInfo, DiskInfo, MemoryInfo, SystemInfo, systemOutput

### Community 82 - "Server"
Cohesion: 0.14
Nodes (7): gqlBool(), gqlIdentity(), gqlInt(), gqlService(), gqlString(), gqlUser(), Server

## Knowledge Gaps
- **2 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 549 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **36 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `Server`, `Store`, `Server`, `session.go`, `huma.go`, `config.go`, `client.go`, `server.go`, `.architectureData`, `context.Context`, `Client`, `oidcManager`?**
  _High betweenness centrality (0.022) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig` to the rest of the system?**
  _2 weakly-connected nodes found - possible missing edges._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.053410893707033315 - nodes in this community are weakly interconnected._
- **Why does `build_env()` connect `build_env` to `os`, `_Mqtt5`, `subprocess`, `pathlib`, `render.py`, `secrets_init.py`, `os`, `TestSSO`, `TestSilo`, `TestPortal`, `status.py`, `TestInstallIntegration`, `.test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth`, `subprocess`, `os`?**
  _High betweenness centrality (0.017) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.07017543859649122 - nodes in this community are weakly interconnected._
- **Should `ci.yml` be split into smaller, more focused modules?**
  _Cohesion score 0.043478260869565216 - nodes in this community are weakly interconnected._
- **Should `os` be split into smaller, more focused modules?**
  _Cohesion score 0.11612903225806452 - nodes in this community are weakly interconnected._