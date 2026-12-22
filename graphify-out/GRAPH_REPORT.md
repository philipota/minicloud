# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 258 files · ~179,142 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2504 nodes · 7604 edges · 114 communities (72 shown, 42 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 1067 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `879ddcc0`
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
- Server
- Portal.svelte
- _Mqtt5
- test_runtime_artemis.py
- pathlib
- huma.go
- routes/+page.svelte
- Client
- build_env
- TestApplications
- TestIdentityData
- testing.T
- requireAPIAdminContext
- [id]/+page.svelte
- architecture/+page.svelte
- NewUID
- hooks
- package.json
- TestFoundation
- os
- Service
- validate.py
- Resource
- portal_agent.py
- provider-opentofu/resources.go
- web/src/routes/+layout.svelte
- identity/+page.svelte
- _MockOidc
- Client
- Server
- time.Time
- api
- .Apply
- setURL
- .Run
- TestHostConfig
- TestSecurity
- MockGitHub
- TestSilo
- Service
- Architecture.svelte
- cert_bootstrap.sh
- portal/package.json
- bootstrap.go
- arp-homelab.sh
- backup.sh
- silo_init.sh
- step_ca_init.sh
- refreshResourceCollections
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
- render.py
- tsconfig.json
- graphql.go
- +layout.ts
- mockOIDC
- net/http.Client
- Store
- New
- testing.T
- server/session.go
- SessionStore
- config.go
- status.py
- architecture.go
- directoryClient
- github.com/philipota/arp-homelab/cloud
- TestInstallIntegration
- Server
- main
- apiEnvelopeError
- RoleAssignment
- TestGraphifyProject
- portal/tsconfig.json
- Bootstrap
- fakeRuntime
- TestRepoHygiene
- TestProjectSkills
- portal/src/routes/+layout.svelte
- portal/src/routes/+layout.ts
- Server
- .architectureData
- validate.py
- clientToSvg
- Allowlist
- buildLayout
- LoadConfig
- cookieWriter
- cookieWriter
- buildEdgeLayouts
- clearSelection
- onNodeKeydown

## God Nodes (most connected - your core abstractions)
1. `Store` - 106 edges
2. `Server` - 90 edges
3. `Server` - 76 edges
4. `Resource` - 64 edges
5. `writeJSON()` - 58 edges
6. `build_env()` - 58 edges
7. `writeErr()` - 55 edges
8. `render_template()` - 37 edges
9. `NewUID()` - 36 edges
10. `api()` - 34 edges

## Surprising Connections (you probably didn't know these)
- `New()` --calls--> `buildPortalCSP()`  [INFERRED]
  cloud/internal/server/server.go → cloud/internal/server/portal.go
- `newEnv()` --calls--> `New()`  [INFERRED]
  cloud/internal/server/server_test.go → cloud/internal/server/server.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → portal/internal/server/server.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/lldapproxy/proxy_test.go → portal/internal/server/server.go
- `New()` --calls--> `newDirectoryClient()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/directory.go

## Import Cycles
- None detected.

## Communities (114 total, 42 thin omitted)

### Community 0 - "Server"
Cohesion: 0.08
Nodes (39): Authenticator, Chain, Principal, VerifyManagedIdentityKey(), HashSecret(), bearerToken(), NewServicePrincipalSecret(), ValidateScope() (+31 more)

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
Cohesion: 0.08
Nodes (25): New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverMountsFilesAndSecretFiles(), TestDriverPortStabilityAndDistinctResources(), TestUnpackLayerExtractsAndRejectsTraversal() (+17 more)

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.14
Nodes (20): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+12 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "Server"
Cohesion: 0.23
Nodes (5): New(), TestRoutesProxyByHostAndRemove(), Config, route, Server

### Community 8 - "Portal.svelte"
Cohesion: 0.02
Nodes (72): activeResource, activityLoading, allGroups, architecture, architectureLoading, architectureSelectedId, assignments, audit (+64 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "test_runtime_artemis.py"
Cohesion: 0.11
Nodes (18): authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert() (+10 more)

### Community 11 - "pathlib"
Cohesion: 0.09
Nodes (5): TestArchifyArchitecture, TestBackup, TestNotify, TestPrekProject, TestRestore

### Community 12 - "huma.go"
Cohesion: 0.07
Nodes (20): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, architectureOutput, directoryGroupsOutput, directoryUsersOutput, getServiceInput (+12 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.07
Nodes (34): SystemInfo, UnitList, formatBytes(), formatDateTime(), formatUptime(), healthClass(), healthLabel(), healthLabels (+26 more)

### Community 14 - "Client"
Cohesion: 0.15
Nodes (10): ActionResult, Client, CPUInfo, DiskInfo, LogsResult, MemoryInfo, SystemInfo, systemOutput (+2 more)

### Community 15 - "build_env"
Cohesion: 0.05
Nodes (10): build_env(), render_template(), TestPortal, TestRenderAndSecrets, TestRuntimeArtemisCluster, TestRuntimeAutheliaConfig, TestRuntimeCaddy, TestRuntimeQuadlet (+2 more)

### Community 18 - "testing.T"
Cohesion: 0.22
Nodes (19): TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo(), mustDoClient(), newTestPortal() (+11 more)

### Community 19 - "requireAPIAdminContext"
Cohesion: 0.28
Nodes (5): apiRequestFromContext(), apiSessionFromContext(), newAPIError(), requireAPIAdminContext(), emptyInput

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.06
Nodes (35): ArchEdge, ArchitectureData, edgeTouches(), neighborIds(), edges, startPolling(), onVisibility(), tick() (+27 more)

### Community 22 - "NewUID"
Cohesion: 0.14
Nodes (36): main(), NewLogger(), TestAuditRedactionAndFilter(), setup(), NewTokenService(), initStateDB(), OpenController(), OpenServer() (+28 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.06
Nodes (39): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+31 more)

### Community 26 - "os"
Cohesion: 0.09
Nodes (16): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+8 more)

### Community 27 - "Service"
Cohesion: 0.11
Nodes (16): Logger, Plan, Registry, ResourceType, redact(), key(), caPlan(), rtFor() (+8 more)

### Community 29 - "Resource"
Cohesion: 0.09
Nodes (22): specString(), jsonDiff(), password(), zoneDomain(), matchesResourceQuery(), testProvider, Operation, Resource (+14 more)

### Community 30 - "portal_agent.py"
Cohesion: 0.15
Nodes (10): apply_host_config(), main(), parse_args(), planned_actions(), build_agent(), expand_tilde(), main(), make_server() (+2 more)

### Community 31 - "provider-opentofu/resources.go"
Cohesion: 0.16
Nodes (15): configureProvider(), Provider(), applyResourceState(), importPassthrough(), metaOf(), putGeneric(), resourceGeneric(), resourceGroupPrincipal() (+7 more)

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
Cohesion: 0.10
Nodes (14): NewClient(), resourcePath(), TestProviderSchemaAndClientLifecycle(), APIError, Client, Group, Operation, Project (+6 more)

### Community 36 - "Server"
Cohesion: 0.23
Nodes (3): contentTypeFor(), isBlockedStatic(), isSPARoute()

### Community 37 - "time.Time"
Cohesion: 0.10
Nodes (19): scanToken(), scanOperation(), openTest(), TestOrgHierarchyTenantScoped(), scanResource(), seedOrg(), TestResourceStoreLifecycleAndStaleGeneration(), TestTwoTenantsSameResourceNamesAndScopedList() (+11 more)

### Community 38 - "api"
Cohesion: 0.14
Nodes (24): addGroupMember(), api(), createAssignment(), createCustomRole(), createGroup(), createPrincipalGroup(), createProject(), createResource() (+16 more)

### Community 39 - ".Apply"
Cohesion: 0.20
Nodes (16): oidcFlowClaims, schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults() (+8 more)

### Community 40 - "setURL"
Cohesion: 0.14
Nodes (20): applyLocation(), clearResourceSearch(), handleResourceSearchInput(), handleTypeSearchInput(), loadArchitecture(), loadResourceActivity(), loadResourceDetail(), loadResourceSearch() (+12 more)

### Community 41 - ".Run"
Cohesion: 0.13
Nodes (6): jsonUnmarshal(), normalizeName(), autonomy, Engine, Handler, OSRunner

### Community 47 - "Architecture.svelte"
Cohesion: 0.06
Nodes (21): activeEdgeIds, ArchEdge, ArchGraph, ArchNode, dragStart, {
    graph = null,
    loading = false,
    selectedId = "",
    onSelect,
    onOpenResource,
    onOpenType,
    onOpenGroup,
    onRefresh,
  }, neighborIds, projectFilter (+13 more)

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 50 - "portal/package.json"
Cohesion: 0.08
Nodes (32): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+24 more)

### Community 51 - "bootstrap.go"
Cohesion: 0.06
Nodes (35): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, main(), usage(), Create() (+27 more)

### Community 56 - "refreshResourceCollections"
Cohesion: 0.24
Nodes (11): actionResource(), addDNSRecord(), deleteResource(), enableIdentity(), refreshResourceCollections(), resourcePath(), revealSecret(), rotateSecret() (+3 more)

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

### Community 72 - "render.py"
Cohesion: 0.15
Nodes (8): copy_tree(), load_env_file(), load_secrets_dir(), render_env_example(), render_file(), render_tree(), main(), parse_args()

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "graphql.go"
Cohesion: 0.17
Nodes (7): gqlBool(), gqlIdentity(), gqlInt(), gqlService(), gqlString(), gqlUser(), Server

### Community 76 - "mockOIDC"
Cohesion: 0.22
Nodes (5): newFakeAgent(), newMockOIDC(), fakeAgent, mockCode, mockOIDC

### Community 77 - "net/http.Client"
Cohesion: 0.17
Nodes (9): oidcFlow, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups(), NewOIDCVerifier() (+1 more)

### Community 78 - "Store"
Cohesion: 0.09
Nodes (19): TokenService, TestHashAndTokensAndServicePrincipal(), VerifySecret(), AuthenticateServicePrincipal(), hashToken(), scanPrincipal(), TestIdentityTokensSettingsSecrets(), mustUID() (+11 more)

### Community 79 - "New"
Cohesion: 0.16
Nodes (9): NewSessionStore(), New(), buildCSP(), loadErrorTemplate(), loadIndexHTML(), newHTTPClient(), newOIDCManager(), New() (+1 more)

### Community 80 - "testing.T"
Cohesion: 0.09
Nodes (32): TestNewUIDFormatAndUniqueness(), TestValidateScope(), TestValidName(), TestResourceJSONContract(), TestOperationLifecycleAndIdempotency(), TestTenantArchitectureGraphRelationshipsAndRBAC(), TestFirstClassGroupsAndCustomRoles(), TestManagedSystemIdentityLifecycleAndToken() (+24 more)

### Community 81 - "server/session.go"
Cohesion: 0.17
Nodes (10): pkcePair(), csrfMatches(), newOIDCStateStore(), newSessionStore(), randomToken(), oidcFlowState, oidcStateStore, Session (+2 more)

### Community 82 - "SessionStore"
Cohesion: 0.27
Nodes (6): SessionStore, WebSession, NewManagedIdentityKey(), pkce(), randomB64(), sessionHash()

### Community 83 - "config.go"
Cohesion: 0.31
Nodes (10): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+2 more)

### Community 84 - "status.py"
Cohesion: 0.20
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 85 - "architecture.go"
Cohesion: 0.23
Nodes (9): archEdgeGeometry(), buildArchitecture(), layerRank(), ArchEdge, archEdgeSpec, ArchitectureData, ArchLayer, ArchNode (+1 more)

### Community 86 - "directoryClient"
Cohesion: 0.25
Nodes (6): newDirectoryClient(), directoryClient, DirectoryGroup, DirectoryGroupRef, DirectoryMember, DirectoryUser

### Community 89 - "Server"
Cohesion: 0.32
Nodes (5): Config, Server, session, jwtExpiry(), New()

### Community 90 - "main"
Cohesion: 0.21
Nodes (12): Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy(), ensurePort() (+4 more)

### Community 91 - "apiEnvelopeError"
Cohesion: 0.33
Nodes (3): apiEnvelopeError, apiErrorBody, apiErrorEnvelope

### Community 94 - "portal/tsconfig.json"
Cohesion: 0.29
Nodes (6): compilerOptions, paths, contentMappers, extends, include, $app/tsconfig

### Community 96 - "Bootstrap"
Cohesion: 0.24
Nodes (7): Options, Result, Bootstrap(), dirs(), TestBootstrapAndFirstRunSetup(), post(), TestFoundationEndToEnd()

### Community 103 - ".architectureData"
Cohesion: 0.33
Nodes (4): UnitStatus, healthPresentation(), unitPresentation(), listUnitsOutput

### Community 104 - "validate.py"
Cohesion: 0.36
Nodes (4): contains_secret(), main(), parse_args(), verify_repo()

### Community 105 - "clientToSvg"
Cohesion: 0.40
Nodes (6): clientToSvg(), onPointerDown(), onPointerMove(), onWheel(), zoomAt(), zoomCenter()

### Community 106 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

### Community 108 - "LoadConfig"
Cohesion: 0.50
Nodes (4): ensurePort(), envOr(), LoadConfig(), parseBool()

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 719 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **42 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `graphql.go` to `Server`, `portal/internal/catalog/catalog.go`, `huma.go`, `Client`, `requireAPIAdminContext`, `Client`, `Server`, `bootstrap.go`, `net/http.Client`, `New`, `server/session.go`, `config.go`, `directoryClient`, `Server`, `.architectureData`?**
  _High betweenness centrality (0.015) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.07992135091371733 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `Server` to `NewUID`, `Service`, `bootstrap.go`, `graphql.go`, `mockOIDC`, `net/http.Client`, `SessionStore`, `Bootstrap`?**
  _High betweenness centrality (0.013) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0602322206095791 - nodes in this community are weakly interconnected._
- **Why does `Resource` connect `Resource` to `Server`, `NewUID`, `Service`, `time.Time`, `.Apply`, `.Run`, `bootstrap.go`, `Store`?**
  _High betweenness centrality (0.012) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10569105691056911 - nodes in this community are weakly interconnected._