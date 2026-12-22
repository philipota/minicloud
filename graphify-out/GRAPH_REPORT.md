# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 269 files · ~191,033 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2604 nodes · 8028 edges · 112 communities (75 shown, 37 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 1157 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `f592a606`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Server
- portal_agent.py
- installer.py
- ci.yml
- graphql.go
- portal/internal/catalog/catalog.go
- cert_renew.py
- Server
- Portal.svelte
- _Mqtt5
- portal_agent.py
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
- Service
- hooks
- package.json
- TestFoundation
- os
- Service
- validate.py
- Resource
- subprocess
- Create
- web/src/routes/+layout.svelte
- identity/+page.svelte
- _MockOidc
- Client
- OIDCManager
- time.Time
- api
- .Apply
- setURL
- .Run
- TestHostConfig
- TestSecurity
- MockGitHub
- TestPortal
- architecture_handlers.go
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
- TestRuntimePKI
- NewUID
- tsconfig.json
- graphql.go
- +layout.ts
- portal/internal/server/server_test.go
- status.py
- context.Context
- Provider
- testing.T
- Session
- auth/session.go
- .test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth
- argparse
- applyLocation
- statusProvider
- github.com/philipota/arp-homelab/cloud
- TestBackupAndRestoreFullAndSelective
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
- Service
- .architectureData
- clientToSvg
- buildLayout
- New
- endpointBadgeWidth
- buildEdgeLayouts
- clearSelection
- onNodeKeydown
- TestRuntimePodman

## God Nodes (most connected - your core abstractions)
1. `Store` - 113 edges
2. `Server` - 103 edges
3. `Server` - 76 edges
4. `Resource` - 72 edges
5. `writeJSON()` - 67 edges
6. `writeErr()` - 65 edges
7. `build_env()` - 58 edges
8. `NewUID()` - 41 edges
9. `api()` - 37 edges
10. `render_template()` - 37 edges

## Surprising Connections (you probably didn't know these)
- `gqlService()` --references--> `Service`  [EXTRACTED]
  portal/internal/server/graphql.go → cloud/internal/catalog/catalog.go
- `File` --references--> `Service`  [EXTRACTED]
  portal/internal/catalog/catalog.go → cloud/internal/catalog/catalog.go
- `cloneService()` --references--> `Service`  [EXTRACTED]
  portal/internal/catalog/catalog.go → cloud/internal/catalog/catalog.go
- `serviceEqual()` --references--> `Service`  [EXTRACTED]
  portal/internal/catalog/catalog.go → cloud/internal/catalog/catalog.go
- `New()` --calls--> `buildPortalCSP()`  [INFERRED]
  cloud/internal/server/server.go → cloud/internal/server/portal.go

## Import Cycles
- None detected.

## Communities (112 total, 37 thin omitted)

### Community 0 - "Server"
Cohesion: 0.06
Nodes (41): Authenticator, Chain, Principal, VerifyManagedIdentityKey(), bearerToken(), ValidateScope(), ValidName(), Authorize() (+33 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.06
Nodes (14): Agent, AgentError, make_handler(), _authorized(), _body_json(), do_GET(), do_POST(), _error() (+6 more)

### Community 2 - "installer.py"
Cohesion: 0.11
Nodes (26): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+18 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - "graphql.go"
Cohesion: 0.16
Nodes (6): gqlIdentity(), gqlUser(), graphQLOperationType(), graphQLQueryDepth(), graphQLSelectionDepth(), graphQLRequest

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.10
Nodes (26): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+18 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "Server"
Cohesion: 0.06
Nodes (29): New(), TestRoutesProxyByHostAndRemove(), Config, cookieWriter, Server, session, Config, route (+21 more)

### Community 8 - "Portal.svelte"
Cohesion: 0.02
Nodes (78): activeResource, activityLoading, allGroups, architecture, architectureLoading, architectureMode, architectureSelectedId, assignments (+70 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "portal_agent.py"
Cohesion: 0.28
Nodes (6): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer

### Community 11 - "pathlib"
Cohesion: 0.08
Nodes (5): TestArchifyArchitecture, TestBackup, TestNotify, TestPrekProject, TestRestore

### Community 12 - "huma.go"
Cohesion: 0.08
Nodes (19): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, directoryGroupsOutput, directoryUsersOutput, getServiceInput, getServiceOutput (+11 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.07
Nodes (34): SystemInfo, UnitList, formatBytes(), formatDateTime(), formatUptime(), healthClass(), healthLabel(), healthLabels (+26 more)

### Community 14 - "Client"
Cohesion: 0.15
Nodes (10): ActionResult, Client, CPUInfo, DiskInfo, LogsResult, MemoryInfo, SystemInfo, systemOutput (+2 more)

### Community 15 - "build_env"
Cohesion: 0.06
Nodes (9): build_env(), render_template(), TestRenderAndSecrets, TestRuntimeArtemisCluster, TestRuntimeAutheliaConfig, TestRuntimeCaddy, TestRuntimeQuadlet, _client_block() (+1 more)

### Community 18 - "testing.T"
Cohesion: 0.28
Nodes (19): newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo(), mustDoClient() (+11 more)

### Community 19 - "requireAPIAdminContext"
Cohesion: 0.24
Nodes (6): apiRequestFromContext(), apiSessionFromContext(), newAPIError(), requireAPIAdminContext(), architectureOutput, emptyInput

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.06
Nodes (35): ArchEdge, ArchitectureData, edgeTouches(), neighborIds(), edges, startPolling(), onVisibility(), tick() (+27 more)

### Community 22 - "Service"
Cohesion: 0.08
Nodes (49): Logger, Options, Result, Plan, Registry, ResourceType, main(), NewLogger() (+41 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.06
Nodes (39): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+31 more)

### Community 26 - "os"
Cohesion: 0.07
Nodes (18): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+10 more)

### Community 27 - "Service"
Cohesion: 0.12
Nodes (8): redact(), scanToken(), scanOperation(), scanResource(), TestResourceStoreLifecycleAndStaleGeneration(), Report, ReconcileReport, rowScanner

### Community 28 - "validate.py"
Cohesion: 0.12
Nodes (5): contains_secret(), main(), parse_args(), verify_repo(), TestEndToEnd

### Community 29 - "Resource"
Cohesion: 0.10
Nodes (22): specString(), jsonDiff(), password(), zoneDomain(), notifyMaps(), notifyOutputs(), matchesResourceQuery(), testProvider (+14 more)

### Community 30 - "subprocess"
Cohesion: 0.11
Nodes (19): authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), make_env(), TestCutover, _ready() (+11 more)

### Community 31 - "Create"
Cohesion: 0.29
Nodes (7): main(), usage(), Create(), isBackedUpFile(), readPassphrase(), Restore(), safeJoin()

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
Cohesion: 0.06
Nodes (29): NewClient(), resourcePath(), configureProvider(), Provider(), TestProviderSchemaAndClientLifecycle(), applyResourceState(), importPassthrough(), metaOf() (+21 more)

### Community 36 - "OIDCManager"
Cohesion: 0.12
Nodes (11): oidcFlow, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups(), pkce() (+3 more)

### Community 37 - "time.Time"
Cohesion: 0.29
Nodes (4): autonomy, Engine, AuditEvent, Condition

### Community 38 - "api"
Cohesion: 0.13
Nodes (27): addGroupMember(), api(), createAssignment(), createCustomRole(), createGroup(), createPrincipalGroup(), createProject(), createResource() (+19 more)

### Community 39 - ".Apply"
Cohesion: 0.20
Nodes (16): oidcFlowClaims, schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults() (+8 more)

### Community 40 - "setURL"
Cohesion: 0.17
Nodes (16): architecturePath(), clearResourceSearch(), createSubscription(), handleResourceSearchInput(), loadResourceSearch(), navigate(), openResourceList(), openShell() (+8 more)

### Community 41 - ".Run"
Cohesion: 0.14
Nodes (7): jsonUnmarshal(), New(), normalizeName(), TestDNSServerServesAZoneRecords(), Handler, fakeRunner, OSRunner

### Community 45 - "TestPortal"
Cohesion: 0.06
Nodes (7): render_env_example(), TestPortal, TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run(), TestSilo

### Community 46 - "architecture_handlers.go"
Cohesion: 0.27
Nodes (13): architectureDependencies(), architectureEffectiveExposure(), architectureEndpointProtocol(), architectureEndpoints(), architectureNodeID(), architecturePort(), architectureRelativePath(), architectureSpecMap() (+5 more)

### Community 47 - "Architecture.svelte"
Cohesion: 0.05
Nodes (24): activeEdgeIds, ArchEdge, ArchEndpoint, ArchGraph, ArchNode, cloudRegion, dragStart, {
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
  } (+16 more)

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 50 - "portal/package.json"
Cohesion: 0.08
Nodes (32): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+24 more)

### Community 51 - "bootstrap.go"
Cohesion: 0.07
Nodes (27): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, platformServices(), ensurePort(), envOr() (+19 more)

### Community 56 - "refreshResourceCollections"
Cohesion: 0.24
Nodes (10): actionResource(), addDNSRecord(), enableIdentity(), publishNotify(), refreshResourceCollections(), resourcePath(), revealSecret(), rotateSecret() (+2 more)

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

### Community 71 - "TestRuntimePKI"
Cohesion: 0.27
Nodes (3): _cert_serial(), _p12_serial(), TestRuntimePKI

### Community 72 - "NewUID"
Cohesion: 0.15
Nodes (17): TokenService, TestHashAndTokensAndServicePrincipal(), HashSecret(), VerifySecret(), AuthenticateServicePrincipal(), hashToken(), NewServicePrincipalSecret(), CanonicalResourceID() (+9 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "graphql.go"
Cohesion: 0.17
Nodes (5): gqlBool(), gqlInt(), gqlService(), gqlString(), Server

### Community 76 - "portal/internal/server/server_test.go"
Cohesion: 0.13
Nodes (7): newFakeAgent(), newMockOIDC(), directoryClient, fakeAgent, mockCode, mockOIDC, testPortal

### Community 77 - "status.py"
Cohesion: 0.20
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 78 - "context.Context"
Cohesion: 0.07
Nodes (27): scanAssignments(), scanPrincipal(), TestIdentityTokensSettingsSecrets(), openTest(), TestOrgHierarchyTenantScoped(), mustUID(), seedOrg(), TestOperationsLocksAndAudit() (+19 more)

### Community 79 - "Provider"
Cohesion: 0.23
Nodes (13): mustProvider(), TestServiceCatalogHidesBackendsAndGroupsVersions(), NewNotifyProvider(), BrokerBackend, DNSBackend, DriveBackend, GitBackend, NotifyBackend (+5 more)

### Community 80 - "testing.T"
Cohesion: 0.09
Nodes (37): TestValidateScope(), TestValidName(), TestResourceJSONContract(), mustUID(), TestBackendConformanceVaultDNSNotify(), TestRuntimeBackendContractsStillWork(), TestTenantArchitectureGraphRelationshipsAndRBAC(), TestFirstClassGroupsAndCustomRoles() (+29 more)

### Community 81 - "Session"
Cohesion: 0.50
Nodes (3): Session, sessionStore, User

### Community 82 - "auth/session.go"
Cohesion: 0.35
Nodes (6): SessionStore, WebSession, NewManagedIdentityKey(), NewSessionStore(), randomB64(), sessionHash()

### Community 83 - ".test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth"
Cohesion: 0.36
Nodes (6): _free_port(), TestRuntimeSSO, authorize(), curl(), make_cert(), run()

### Community 84 - "argparse"
Cohesion: 0.13
Nodes (11): apply_host_config(), main(), parse_args(), planned_actions(), copy_tree(), load_env_file(), load_secrets_dir(), render_file() (+3 more)

### Community 85 - "applyLocation"
Cohesion: 0.22
Nodes (9): applyLocation(), handleTypeSearchInput(), loadArchitecture(), loadResourceActivity(), loadResourceDetail(), loadTypeResources(), openResource(), openType() (+1 more)

### Community 86 - "statusProvider"
Cohesion: 0.70
Nodes (3): statusProvider, StatusResult, statusSnapshot

### Community 88 - "TestBackupAndRestoreFullAndSelective"
Cohesion: 0.50
Nodes (3): mustWrite(), TestBackupAndRestoreFullAndSelective(), writeFileMode()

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
Cohesion: 0.07
Nodes (25): New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverMountsFilesAndSecretFiles(), TestDriverPortStabilityAndDistinctResources(), NewPortAllocator() (+17 more)

### Community 103 - ".architectureData"
Cohesion: 0.33
Nodes (4): UnitStatus, healthPresentation(), unitPresentation(), listUnitsOutput

### Community 105 - "clientToSvg"
Cohesion: 0.40
Nodes (6): clientToSvg(), onPointerDown(), onPointerMove(), onWheel(), zoomAt(), zoomCenter()

### Community 108 - "New"
Cohesion: 0.12
Nodes (22): Config, New(), getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile() (+14 more)

### Community 110 - "endpointBadgeWidth"
Cohesion: 0.33
Nodes (7): endpointBadgeText(), endpointBadgeWidth(), endpointBadgeX(), endpointCenterX(), endpointCount(), endpointSummary(), hasEndpointVisibility()

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 730 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **37 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `graphql.go` to `Server`, `graphql.go`, `portal/internal/catalog/catalog.go`, `Server`, `huma.go`, `Client`, `requireAPIAdminContext`, `Client`, `OIDCManager`, `bootstrap.go`, `portal/internal/server/server_test.go`, `Session`, `statusProvider`, `.architectureData`, `New`?**
  _High betweenness centrality (0.019) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.06298246879734506 - nodes in this community are weakly interconnected._
- **Why does `Resource` connect `Resource` to `Server`, `Service`, `Service`, `time.Time`, `.Apply`, `.Run`, `architecture_handlers.go`, `bootstrap.go`, `NewUID`, `context.Context`?**
  _High betweenness centrality (0.014) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0602322206095791 - nodes in this community are weakly interconnected._
- **Why does `Store` connect `context.Context` to `Service`, `Service`, `Resource`, `Create`, `time.Time`, `.Apply`, `.Run`, `bootstrap.go`, `NewUID`, `testing.T`, `Service`?**
  _High betweenness centrality (0.011) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10569105691056911 - nodes in this community are weakly interconnected._