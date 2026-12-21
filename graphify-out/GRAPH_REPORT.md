# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 238 files · ~155,533 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2241 nodes · 6626 edges · 108 communities (69 shown, 39 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 906 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `2e5db69a`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Server
- portal_agent.py
- installer.py
- ci.yml
- .Ensure
- portal/internal/catalog/catalog.go
- cert_renew.py
- main
- .Handler
- _Mqtt5
- test_runtime_artemis_authelia_oidc.py
- pathlib
- huma.go
- routes/+page.svelte
- Client
- build_env
- TestApplications
- TestIdentityData
- testing.T
- Load
- [id]/+page.svelte
- architecture/+page.svelte
- Store
- hooks
- package.json
- TestFoundation
- os
- Server
- validate.py
- Resource
- TestSilo
- TestGraphifyProject
- web/src/routes/+layout.svelte
- identity/+page.svelte
- _MockOidc
- Client
- NewUID
- time.Time
- fakeRuntime
- .Apply
- Bootstrap
- Registry
- TestHostConfig
- TestSecurity
- MockGitHub
- TestQuadletmanAndApps
- TestRepoHygiene
- portal/src/routes/+page.svelte
- cert_bootstrap.sh
- portal/package.json
- bootstrap.go
- arp-homelab.sh
- backup.sh
- silo_init.sh
- step_ca_init.sh
- RoleAssignment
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
- Service
- +layout.ts
- mockOIDC
- NewUID
- New
- render.py
- testing.T
- Session
- requireAPIAdminContext
- Resource
- status.py
- SessionStore
- Server
- github.com/philipota/arp-homelab/cloud
- net/http.Client
- Server
- portal_agent.py
- Allowlist
- .Run
- sync.Mutex
- portal/tsconfig.json
- TestInstallIntegration
- TestUnpackLayerExtractsAndRejectsTraversal
- apiEnvelopeError
- directoryClient
- portal/src/routes/+layout.svelte
- portal/src/routes/+layout.ts
- cookieWriter
- cookieWriter
- .humaIdentity
- validate.py
- SystemInfo
- .humaStatus

## God Nodes (most connected - your core abstractions)
1. `Store` - 86 edges
2. `Server` - 76 edges
3. `Server` - 71 edges
4. `build_env()` - 58 edges
5. `writeJSON()` - 46 edges
6. `writeErr()` - 42 edges
7. `Resource` - 39 edges
8. `render_template()` - 37 edges
9. `NewUID()` - 29 edges
10. `Operation` - 26 edges

## Surprising Connections (you probably didn't know these)
- `New()` --calls--> `buildCSP()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/frontend.go
- `New()` --calls--> `loadIndexHTML()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/frontend.go
- `RegisterAll()` --calls--> `schema()`  [INFERRED]
  cloud/internal/providers/catalog.go → cloud/internal/providers/common.go
- `TestManagedSystemIdentityLifecycleAndToken()` --calls--> `newEnv()`  [INFERRED]
  cloud/internal/server/identity_test.go → cloud/internal/server/server_test.go
- `New()` --calls--> `buildPortalCSP()`  [INFERRED]
  cloud/internal/server/server.go → cloud/internal/server/portal.go

## Import Cycles
- None detected.

## Communities (108 total, 39 thin omitted)

### Community 0 - "Server"
Cohesion: 0.05
Nodes (41): Authenticator, Chain, Principal, VerifyManagedIdentityKey(), bearerToken(), TestValidateScope(), ValidateScope(), ValidName() (+33 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.06
Nodes (14): Agent, AgentError, make_handler(), _authorized(), _body_json(), do_GET(), do_POST(), _error() (+6 more)

### Community 2 - "installer.py"
Cohesion: 0.11
Nodes (26): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+18 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - ".Ensure"
Cohesion: 0.11
Nodes (16): mustWrite(), New(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverPortStabilityAndDistinctResources(), writeFileMode(), NewPortAllocator() (+8 more)

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.11
Nodes (26): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+18 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "main"
Cohesion: 0.12
Nodes (20): Config, Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy() (+12 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "test_runtime_artemis_authelia_oidc.py"
Cohesion: 0.11
Nodes (18): authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert() (+10 more)

### Community 11 - "pathlib"
Cohesion: 0.09
Nodes (5): TestArchifyArchitecture, TestBackup, TestNotify, TestPrekProject, TestRestore

### Community 12 - "huma.go"
Cohesion: 0.09
Nodes (17): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, architectureOutput, directoryGroupsOutput, getServiceInput, getServiceOutput (+9 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.07
Nodes (34): SystemInfo, UnitList, formatBytes(), formatDateTime(), formatUptime(), healthClass(), healthLabel(), healthLabels (+26 more)

### Community 14 - "Client"
Cohesion: 0.22
Nodes (7): ActionResult, Client, LogsResult, UnitStatus, listUnitsOutput, unitActionOutput, unitLogsOutput

### Community 15 - "build_env"
Cohesion: 0.05
Nodes (10): build_env(), render_template(), TestPortal, TestRenderAndSecrets, TestRuntimeArtemisCluster, TestRuntimeAutheliaConfig, TestRuntimeCaddy, TestRuntimeQuadlet (+2 more)

### Community 18 - "testing.T"
Cohesion: 0.21
Nodes (20): newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo(), mustDoClient() (+12 more)

### Community 19 - "Load"
Cohesion: 0.31
Nodes (10): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+2 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.06
Nodes (35): ArchEdge, ArchitectureData, edgeTouches(), neighborIds(), edges, startPolling(), onVisibility(), tick() (+27 more)

### Community 22 - "Store"
Cohesion: 0.15
Nodes (33): Logger, NewLogger(), TestAuditRedactionAndFilter(), setup(), NewSessionStore(), NewTokenService(), initStateDB(), OpenServer() (+25 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.06
Nodes (39): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+31 more)

### Community 26 - "os"
Cohesion: 0.09
Nodes (16): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+8 more)

### Community 27 - "Server"
Cohesion: 0.25
Nodes (5): New(), TestRoutesProxyByHostAndRemove(), Config, route, Server

### Community 29 - "Resource"
Cohesion: 0.15
Nodes (3): redact(), TestResourceStoreLifecycleAndStaleGeneration(), BackupManager

### Community 32 - "web/src/routes/+layout.svelte"
Cohesion: 0.08
Nodes (25): { onmenu, onsearch }, title, choose(), error, filtered, inputEl, loading, onkeydown() (+17 more)

### Community 33 - "identity/+page.svelte"
Cohesion: 0.07
Nodes (28): apiFetch(), DirectoryGroup, DirectoryListResponse, DirectoryUser, errorMessage(), IdentityResponse, unauthorizedHandler(), { message, title = "Indisponible", onretry } (+20 more)

### Community 34 - "_MockOidc"
Cohesion: 0.18
Nodes (3): _free_port(), _MockOidc, TestRuntimeSilo

### Community 35 - "Client"
Cohesion: 0.08
Nodes (24): NewClient(), resourcePath(), configureProvider(), Provider(), TestProviderSchemaAndClientLifecycle(), applyResourceState(), importPassthrough(), metaOf() (+16 more)

### Community 36 - "NewUID"
Cohesion: 0.13
Nodes (15): CanonicalResourceID(), TestIdentityTokensSettingsSecrets(), TestOrgHierarchyTenantScoped(), mkRes(), mustUID(), seedOrg(), TestOperationsLocksAndAudit(), TestTwoTenantsSameResourceNamesAndScopedList() (+7 more)

### Community 37 - "time.Time"
Cohesion: 0.15
Nodes (12): scanPrincipal(), scanToken(), scanOperation(), scanResource(), parseTS(), AuditEvent, Condition, ManagedIdentity (+4 more)

### Community 38 - "fakeRuntime"
Cohesion: 0.21
Nodes (7): ociCommand(), fakeRuntime, ObservedState, Port, Runtime, ServiceSpec, Volume

### Community 39 - ".Apply"
Cohesion: 0.20
Nodes (17): oidcFlowClaims, schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults() (+9 more)

### Community 40 - "Bootstrap"
Cohesion: 0.18
Nodes (12): Options, Result, main(), usage(), Create(), isBackedUpFile(), readPassphrase(), Restore() (+4 more)

### Community 41 - "Registry"
Cohesion: 0.32
Nodes (5): Plan, Registry, ResourceType, key(), rtFor()

### Community 47 - "portal/src/routes/+page.svelte"
Cohesion: 0.05
Nodes (62): actionResource(), api(), assignments, audit, bearer, busy, catalog, clientId (+54 more)

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 50 - "portal/package.json"
Cohesion: 0.08
Nodes (32): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+24 more)

### Community 51 - "bootstrap.go"
Cohesion: 0.07
Nodes (22): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, RoleDefinition, buildCSP(), contentTypeFor() (+14 more)

### Community 57 - "services/+page.svelte"
Cohesion: 0.06
Nodes (38): UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  }, status, unitIcon (+30 more)

### Community 68 - "api.ts"
Cohesion: 0.08
Nodes (28): ActionResult, ApiError, APIErrorEnvelope, apiJSON(), ApiJSONOptions, ArchLayer, ArchNode, CPUInfo (+20 more)

### Community 69 - "account/+page.svelte"
Cohesion: 0.12
Nodes (22): getMe(), logout(), MeResponse, handleLogout(), initials, loggingOut, { me, onclose }, clearSession() (+14 more)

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
Cohesion: 0.11
Nodes (15): make_env(), TestCutover, _ready(), _ready(), _ready(), _ready(), _ready(), _cert_serial() (+7 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "Service"
Cohesion: 0.27
Nodes (3): Secret, Service, testEnv

### Community 76 - "mockOIDC"
Cohesion: 0.40
Nodes (3): newMockOIDC(), mockCode, mockOIDC

### Community 77 - "NewUID"
Cohesion: 0.22
Nodes (11): TokenService, TestHashAndTokensAndServicePrincipal(), HashSecret(), VerifySecret(), AuthenticateServicePrincipal(), hashToken(), NewServicePrincipalSecret(), NewUID() (+3 more)

### Community 78 - "New"
Cohesion: 0.21
Nodes (11): New(), newDirectoryClient(), loadErrorTemplate(), newHTTPClient(), newOIDCManager(), New(), newSessionStore(), newStatusProvider() (+3 more)

### Community 79 - "render.py"
Cohesion: 0.15
Nodes (8): copy_tree(), load_env_file(), load_secrets_dir(), render_env_example(), render_file(), render_tree(), main(), parse_args()

### Community 80 - "testing.T"
Cohesion: 0.09
Nodes (24): TestCanonicalResourceID(), TestNewUIDFormatAndUniqueness(), TestValidName(), TestResourceJSONContract(), post(), TestFoundationEndToEnd(), TestOperationLifecycleAndIdempotency(), TestManagedSystemIdentityLifecycleAndToken() (+16 more)

### Community 81 - "Session"
Cohesion: 0.50
Nodes (3): Session, sessionStore, User

### Community 82 - "requireAPIAdminContext"
Cohesion: 0.28
Nodes (5): apiRequestFromContext(), newAPIError(), requireAPIAdminContext(), directoryUsersOutput, emptyInput

### Community 83 - "Resource"
Cohesion: 0.15
Nodes (13): jsonDiff(), password(), Operation, Resource, ResourceStatus, acceptProvider, keyVaultProvider, simpleProvider (+5 more)

### Community 84 - "status.py"
Cohesion: 0.20
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 85 - "SessionStore"
Cohesion: 0.27
Nodes (6): SessionStore, WebSession, NewManagedIdentityKey(), pkce(), randomB64(), sessionHash()

### Community 88 - "net/http.Client"
Cohesion: 0.15
Nodes (9): oidcFlow, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups(), NewOIDCVerifier() (+1 more)

### Community 89 - "Server"
Cohesion: 0.44
Nodes (3): Server, session, jwtExpiry()

### Community 90 - "portal_agent.py"
Cohesion: 0.15
Nodes (10): apply_host_config(), main(), parse_args(), planned_actions(), build_agent(), expand_tilde(), main(), make_server() (+2 more)

### Community 91 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

### Community 92 - ".Run"
Cohesion: 0.33
Nodes (3): fakeRunner, OSRunner, Runner

### Community 93 - "sync.Mutex"
Cohesion: 0.20
Nodes (7): pkcePair(), newFakeAgent(), newOIDCStateStore(), randomToken(), fakeAgent, oidcFlowState, oidcStateStore

### Community 94 - "portal/tsconfig.json"
Cohesion: 0.29
Nodes (6): compilerOptions, paths, contentMappers, extends, include, $app/tsconfig

### Community 97 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.67
Nodes (3): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile()

### Community 98 - "apiEnvelopeError"
Cohesion: 0.33
Nodes (3): apiEnvelopeError, apiErrorBody, apiErrorEnvelope

### Community 99 - "directoryClient"
Cohesion: 0.29
Nodes (5): directoryClient, DirectoryGroup, DirectoryGroupRef, DirectoryMember, DirectoryUser

### Community 104 - ".humaIdentity"
Cohesion: 0.31
Nodes (3): gqlIdentity(), gqlUser(), apiSessionFromContext()

### Community 105 - "validate.py"
Cohesion: 0.36
Nodes (4): contains_secret(), main(), parse_args(), verify_repo()

### Community 106 - "SystemInfo"
Cohesion: 0.40
Nodes (5): CPUInfo, DiskInfo, MemoryInfo, SystemInfo, systemOutput

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 631 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **39 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `portal/internal/catalog/catalog.go`, `main`, `huma.go`, `Client`, `Load`, `bootstrap.go`, `New`, `Session`, `requireAPIAdminContext`, `net/http.Client`, `sync.Mutex`, `directoryClient`, `.humaIdentity`, `.humaStatus`?**
  _High betweenness centrality (0.014) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.05489130434782609 - nodes in this community are weakly interconnected._
- **Why does `build_env()` connect `build_env` to `_Mqtt5`, `test_runtime_artemis_authelia_oidc.py`, `pathlib`, `os`, `TestSilo`, `subprocess`, `render.py`, `status.py`, `portal_agent.py`, `TestInstallIntegration`, `validate.py`?**
  _High betweenness centrality (0.012) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0602322206095791 - nodes in this community are weakly interconnected._
- **Why does `TestApplications` connect `TestApplications` to `pathlib`?**
  _High betweenness centrality (0.011) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10569105691056911 - nodes in this community are weakly interconnected._