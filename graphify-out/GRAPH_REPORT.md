# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 258 files · ~181,473 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2514 nodes · 7619 edges · 109 communities (71 shown, 38 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 1065 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `44be947a`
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
- TestHashAndTokensAndServicePrincipal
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
- time.Time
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
- filter.ts
- account/+page.svelte
- Icon.svelte
- subprocess
- render.py
- tsconfig.json
- graphql.go
- +layout.ts
- newTestServer
- net/http.Client
- Store
- time.Duration
- testing.T
- server/session.go
- SessionStore
- config.go
- status.py
- applyLocation
- directoryClient
- github.com/philipota/arp-homelab/cloud
- TestInstallIntegration
- TestQuadletmanAndApps
- TestUnpackLayerExtractsAndRejectsTraversal
- apiEnvelopeError
- buildCloudProjects
- TestGraphifyProject
- portal/tsconfig.json
- iconKind
- fakeRuntime
- TestRepoHygiene
- TestProjectSkills
- portal/src/routes/+layout.svelte
- portal/src/routes/+layout.ts
- .architectureData
- validate.py
- clientToSvg
- buildLayout
- buildEdgeLayouts
- clearSelection
- onNodeKeydown

## God Nodes (most connected - your core abstractions)
1. `Store` - 106 edges
2. `Server` - 90 edges
3. `Server` - 76 edges
4. `Resource` - 64 edges
5. `build_env()` - 58 edges
6. `writeJSON()` - 57 edges
7. `writeErr()` - 55 edges
8. `render_template()` - 37 edges
9. `NewUID()` - 36 edges
10. `api()` - 34 edges

## Surprising Connections (you probably didn't know these)
- `New()` --calls--> `buildCSP()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/frontend.go
- `New()` --calls--> `loadIndexHTML()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/frontend.go
- `TestTenantArchitectureGraphRelationshipsAndRBAC()` --calls--> `newEnv()`  [INFERRED]
  cloud/internal/server/architecture_test.go → cloud/internal/server/server_test.go
- `TestValidateScope()` --calls--> `ValidateScope()`  [INFERRED]
  cloud/internal/domain/id_test.go → cloud/internal/domain/id.go
- `TestValidName()` --calls--> `ValidName()`  [INFERRED]
  cloud/internal/domain/id_test.go → cloud/internal/domain/id.go

## Import Cycles
- None detected.

## Communities (109 total, 38 thin omitted)

### Community 0 - "Server"
Cohesion: 0.08
Nodes (31): Principal, VerifyManagedIdentityKey(), ValidateScope(), ValidName(), Authorize(), AuthorizeWithRoles(), hasPermission(), InheritedScopes() (+23 more)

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
Cohesion: 0.09
Nodes (24): mustWrite(), New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverMountsFilesAndSecretFiles(), TestDriverPortStabilityAndDistinctResources() (+16 more)

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.11
Nodes (26): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+18 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "Server"
Cohesion: 0.05
Nodes (35): New(), TestRoutesProxyByHostAndRemove(), Config, cookieWriter, Server, session, Config, route (+27 more)

### Community 8 - "Portal.svelte"
Cohesion: 0.02
Nodes (73): activeResource, activityLoading, allGroups, architecture, architectureLoading, architectureMode, architectureSelectedId, assignments (+65 more)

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
Cohesion: 0.06
Nodes (46): StatusSnapshot, SystemInfo, UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  } (+38 more)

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
Cohesion: 0.35
Nodes (4): apiRequestFromContext(), newAPIError(), requireAPIAdminContext(), emptyInput

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchNode, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "NewUID"
Cohesion: 0.09
Nodes (50): Logger, Authenticator, Chain, TokenService, Options, Result, Registry, ResourceType (+42 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.07
Nodes (37): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+29 more)

### Community 26 - "os"
Cohesion: 0.09
Nodes (16): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+8 more)

### Community 27 - "Service"
Cohesion: 0.15
Nodes (6): redact(), TestResourceStoreLifecycleAndStaleGeneration(), Operation, Actioner, Provider, Service

### Community 29 - "Resource"
Cohesion: 0.09
Nodes (22): Plan, specString(), jsonDiff(), password(), caPlan(), zoneDomain(), TestSecretsCryptoAndIsolation(), matchesResourceQuery() (+14 more)

### Community 30 - "portal_agent.py"
Cohesion: 0.15
Nodes (10): apply_host_config(), main(), parse_args(), planned_actions(), build_agent(), expand_tilde(), main(), make_server() (+2 more)

### Community 31 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.12
Nodes (17): main(), usage(), setup(), TestHashAndTokensAndServicePrincipal(), HashSecret(), VerifySecret(), AuthenticateServicePrincipal(), hashToken() (+9 more)

### Community 32 - "web/src/routes/+layout.svelte"
Cohesion: 0.08
Nodes (25): { onmenu, onsearch }, title, choose(), error, filtered, inputEl, loading, onkeydown() (+17 more)

### Community 33 - "identity/+page.svelte"
Cohesion: 0.05
Nodes (45): ActionResult, ApiError, APIErrorEnvelope, apiFetch(), apiJSON(), ApiJSONOptions, ArchitectureData, ArchLayer (+37 more)

### Community 34 - "_MockOidc"
Cohesion: 0.18
Nodes (3): _free_port(), _MockOidc, TestRuntimeSilo

### Community 35 - "Client"
Cohesion: 0.06
Nodes (29): NewClient(), resourcePath(), configureProvider(), Provider(), TestProviderSchemaAndClientLifecycle(), applyResourceState(), importPassthrough(), metaOf() (+21 more)

### Community 36 - "Server"
Cohesion: 0.18
Nodes (4): gqlIdentity(), gqlUser(), apiSessionFromContext(), Server

### Community 37 - "time.Time"
Cohesion: 0.11
Nodes (19): CanonicalResourceID(), TestCanonicalResourceID(), scanToken(), scanOperation(), openTest(), TestOrgHierarchyTenantScoped(), scanResource(), mkRes() (+11 more)

### Community 38 - "api"
Cohesion: 0.14
Nodes (26): addGroupMember(), api(), createAssignment(), createCustomRole(), createGroup(), createPrincipalGroup(), createProject(), createResource() (+18 more)

### Community 39 - ".Apply"
Cohesion: 0.20
Nodes (16): oidcFlowClaims, schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults() (+8 more)

### Community 40 - "setURL"
Cohesion: 0.22
Nodes (13): architecturePath(), clearResourceSearch(), handleResourceSearchInput(), loadResourceSearch(), navigate(), openResourceList(), openShell(), openViewResourcesForCurrentGroup() (+5 more)

### Community 41 - ".Run"
Cohesion: 0.17
Nodes (4): jsonUnmarshal(), normalizeName(), Handler, OSRunner

### Community 46 - "time.Time"
Cohesion: 0.23
Nodes (6): autonomy, Engine, Report, AuditEvent, Condition, ReconcileReport

### Community 47 - "Architecture.svelte"
Cohesion: 0.06
Nodes (22): activeEdgeIds, ArchEdge, ArchGraph, ArchNode, cloudRegion, dragStart, {
    graph = null,
    loading = false,
    selectedId = "",
    mode = "logical",
    onModeChange,
    onSelect,
    onOpenResource,
    onOpenType,
    onOpenGroup,
    onRefresh,
  }, neighborIds (+14 more)

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 50 - "portal/package.json"
Cohesion: 0.08
Nodes (32): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+24 more)

### Community 51 - "bootstrap.go"
Cohesion: 0.06
Nodes (34): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, architectureDependencies(), architectureNodeID(), buildCSP() (+26 more)

### Community 56 - "refreshResourceCollections"
Cohesion: 0.28
Nodes (9): actionResource(), addDNSRecord(), enableIdentity(), refreshResourceCollections(), resourcePath(), revealSecret(), rotateSecret(), rotateVaultSecretValue() (+1 more)

### Community 57 - "services/+page.svelte"
Cohesion: 0.07
Nodes (30): { className = "h-4 w-full" }, startPolling(), onVisibility(), tick(), attentionCount, catalogError, categories, category (+22 more)

### Community 68 - "filter.ts"
Cohesion: 0.21
Nodes (11): vitest@5.1.2, Service, ServiceDetail, filterAndSortServices(), priority(), ServiceFilterState, serviceSearchText(), ServiceStatusFilter (+3 more)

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
Cohesion: 0.24
Nodes (4): gqlBool(), gqlInt(), gqlService(), gqlString()

### Community 76 - "newTestServer"
Cohesion: 0.16
Nodes (9): fakeJWT(), newTestServer(), TestProxyHealthAndLogoutInterception(), TestProxyInjectsAdminSessionAndCachesLogin(), TestProxyRequiresAutheliaHeadersAndAdminGroup(), newFakeLLDAP(), newMockOIDC(), mockCode (+1 more)

### Community 77 - "net/http.Client"
Cohesion: 0.17
Nodes (9): oidcFlow, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups(), NewOIDCVerifier() (+1 more)

### Community 78 - "Store"
Cohesion: 0.09
Nodes (17): bearerToken(), scanAssignments(), scanPrincipal(), TestIdentityTokensSettingsSecrets(), mustUID(), TestOperationsLocksAndAudit(), isUnique(), nowUTC() (+9 more)

### Community 79 - "time.Duration"
Cohesion: 0.27
Nodes (8): NewSessionStore(), newDirectoryClient(), newHTTPClient(), newOIDCManager(), newStatusProvider(), statusProvider, StatusResult, statusSnapshot

### Community 80 - "testing.T"
Cohesion: 0.09
Nodes (26): TestNewUIDFormatAndUniqueness(), TestValidateScope(), TestValidName(), TestResourceJSONContract(), post(), TestOperationLifecycleAndIdempotency(), TestProvidersCatalogSpecsSecretsAndPlan(), TestServiceVerticalsCatalogAndDNS() (+18 more)

### Community 81 - "server/session.go"
Cohesion: 0.13
Nodes (13): New(), loadErrorTemplate(), pkcePair(), New(), csrfMatches(), newOIDCStateStore(), newSessionStore(), randomToken() (+5 more)

### Community 82 - "SessionStore"
Cohesion: 0.27
Nodes (6): SessionStore, WebSession, NewManagedIdentityKey(), pkce(), randomB64(), sessionHash()

### Community 83 - "config.go"
Cohesion: 0.31
Nodes (10): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+2 more)

### Community 84 - "status.py"
Cohesion: 0.20
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 85 - "applyLocation"
Cohesion: 0.22
Nodes (9): applyLocation(), handleTypeSearchInput(), loadArchitecture(), loadResourceActivity(), loadResourceDetail(), loadTypeResources(), openResource(), openType() (+1 more)

### Community 86 - "directoryClient"
Cohesion: 0.29
Nodes (3): newFakeAgent(), directoryClient, fakeAgent

### Community 90 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.67
Nodes (3): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile()

### Community 91 - "apiEnvelopeError"
Cohesion: 0.33
Nodes (3): apiEnvelopeError, apiErrorBody, apiErrorEnvelope

### Community 92 - "buildCloudProjects"
Cohesion: 0.50
Nodes (4): buildCloudProjects(), cloudFlow, cloudProjects, resourceZone()

### Community 94 - "portal/tsconfig.json"
Cohesion: 0.29
Nodes (6): compilerOptions, paths, contentMappers, extends, include, $app/tsconfig

### Community 97 - "fakeRuntime"
Cohesion: 0.18
Nodes (4): fakeRuntime, BackupManager, ObservedState, Runtime

### Community 103 - ".architectureData"
Cohesion: 0.33
Nodes (4): UnitStatus, healthPresentation(), unitPresentation(), listUnitsOutput

### Community 104 - "validate.py"
Cohesion: 0.36
Nodes (4): contains_secret(), main(), parse_args(), verify_repo()

### Community 105 - "clientToSvg"
Cohesion: 0.40
Nodes (6): clientToSvg(), onPointerDown(), onPointerMove(), onWheel(), zoomAt(), zoomCenter()

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 721 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **38 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `Server`, `portal/internal/catalog/catalog.go`, `Server`, `huma.go`, `Client`, `requireAPIAdminContext`, `Client`, `bootstrap.go`, `graphql.go`, `net/http.Client`, `time.Duration`, `server/session.go`, `config.go`, `directoryClient`, `.architectureData`?**
  _High betweenness centrality (0.015) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.08092868988391376 - nodes in this community are weakly interconnected._
- **Why does `build_env()` connect `build_env` to `_Mqtt5`, `test_runtime_artemis.py`, `pathlib`, `os`, `portal_agent.py`, `TestSilo`, `subprocess`, `render.py`, `status.py`, `TestInstallIntegration`, `validate.py`?**
  _High betweenness centrality (0.010) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0602322206095791 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `Server` to `Server`, `NewUID`, `Server`, `bootstrap.go`, `net/http.Client`, `SessionStore`, `directoryClient`?**
  _High betweenness centrality (0.009) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10569105691056911 - nodes in this community are weakly interconnected._