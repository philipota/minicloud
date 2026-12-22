# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 264 files · ~186,947 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2569 nodes · 7825 edges · 115 communities (75 shown, 40 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 1097 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `c098f219`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Server
- portal_agent.py
- installer.py
- ci.yml
- os
- portal/internal/catalog/catalog.go
- cert_renew.py
- Server
- Portal.svelte
- _Mqtt5
- newEnv
- pathlib
- huma.go
- routes/+page.svelte
- context.Context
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
- test_runtime_artemis.py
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
- filter.ts
- account/+page.svelte
- Icon.svelte
- TestRuntimePKI
- NewUID
- tsconfig.json
- graphql.go
- +layout.ts
- mockOIDC
- status.py
- Store
- Provider
- testing.T
- Session
- config.go
- Registry
- argparse
- applyLocation
- directoryClient
- github.com/philipota/arp-homelab/cloud
- TestInstallIntegration
- TestQuadletmanAndApps
- SystemInfo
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
- Bootstrap
- TestArchifyArchitecture
- TestPrekProject
- TestRuntimePodman

## God Nodes (most connected - your core abstractions)
1. `Store` - 106 edges
2. `Server` - 94 edges
3. `Server` - 76 edges
4. `Resource` - 72 edges
5. `writeJSON()` - 60 edges
6. `build_env()` - 58 edges
7. `writeErr()` - 57 edges
8. `NewUID()` - 38 edges
9. `render_template()` - 37 edges
10. `Operation` - 35 edges

## Surprising Connections (you probably didn't know these)
- `listServicesOutput` --references--> `Service`  [EXTRACTED]
  portal/internal/server/huma.go → cloud/internal/catalog/catalog.go
- `gqlService()` --references--> `Service`  [EXTRACTED]
  portal/internal/server/graphql.go → cloud/internal/catalog/catalog.go
- `serviceDetailBody` --embeds--> `Service`  [EXTRACTED]
  portal/internal/server/huma.go → cloud/internal/catalog/catalog.go
- `File` --references--> `Service`  [EXTRACTED]
  portal/internal/catalog/catalog.go → cloud/internal/catalog/catalog.go
- `cloneService()` --references--> `Service`  [EXTRACTED]
  portal/internal/catalog/catalog.go → cloud/internal/catalog/catalog.go

## Import Cycles
- None detected.

## Communities (115 total, 40 thin omitted)

### Community 0 - "Server"
Cohesion: 0.07
Nodes (38): Principal, VerifyManagedIdentityKey(), ValidateScope(), ValidName(), Authorize(), AuthorizeWithRoles(), hasPermission(), InheritedScopes() (+30 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.06
Nodes (14): Agent, AgentError, make_handler(), _authorized(), _body_json(), do_GET(), do_POST(), _error() (+6 more)

### Community 2 - "installer.py"
Cohesion: 0.14
Nodes (22): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+14 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - "os"
Cohesion: 0.10
Nodes (12): main(), parse_args(), load_env_file(), load_secrets_dir(), render_file(), render_tree(), check_data_ownership(), data_mount_relpaths() (+4 more)

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.11
Nodes (26): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+18 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "Server"
Cohesion: 0.06
Nodes (29): New(), TestRoutesProxyByHostAndRemove(), Config, cookieWriter, Server, session, Config, route (+21 more)

### Community 8 - "Portal.svelte"
Cohesion: 0.02
Nodes (74): activeResource, activityLoading, allGroups, architecture, architectureLoading, architectureMode, architectureSelectedId, assignments (+66 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "newEnv"
Cohesion: 0.16
Nodes (17): NewTokenService(), NewNotifyProvider(), TestTenantArchitectureGraphRelationshipsAndRBAC(), TestFirstClassGroupsAndCustomRoles(), TestManagedSystemIdentityLifecycleAndToken(), containsAll(), TestNativeNotifyAPIContract(), TestServicesEndpointExposesContractsWithoutBackends() (+9 more)

### Community 11 - "pathlib"
Cohesion: 0.08
Nodes (15): copy_tree(), TestBackup, make_env(), TestCutover, TestNotify, TestRestore, _ready(), _ready() (+7 more)

### Community 12 - "huma.go"
Cohesion: 0.06
Nodes (24): ActionResult, LogsResult, apiCodeForStatus(), newHumaError(), etag(), apiContextKey, architectureOutput, directoryGroupsOutput (+16 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.06
Nodes (46): StatusSnapshot, SystemInfo, UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  } (+38 more)

### Community 14 - "context.Context"
Cohesion: 0.11
Nodes (7): Client, autonomy, Engine, Report, RoleDefinition, ReconcileReport, OSRunner

### Community 15 - "build_env"
Cohesion: 0.06
Nodes (12): build_env(), render_template(), contains_secret(), main(), parse_args(), verify_repo(), TestRuntimeArtemisCluster, TestRuntimeAutheliaConfig (+4 more)

### Community 18 - "testing.T"
Cohesion: 0.19
Nodes (22): newDirectoryClient(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo(), mustDoClient() (+14 more)

### Community 19 - "requireAPIAdminContext"
Cohesion: 0.28
Nodes (5): apiRequestFromContext(), apiSessionFromContext(), newAPIError(), requireAPIAdminContext(), emptyInput

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchNode, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "NewUID"
Cohesion: 0.25
Nodes (22): main(), NewLogger(), OpenController(), OpenServer(), NewRegistry(), New(), TestEngineAutoProcessesOpsHealsDriftAndBacksUp(), NewManager() (+14 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.07
Nodes (37): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+29 more)

### Community 26 - "os"
Cohesion: 0.16
Nodes (10): collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services(), env_key(), inject_userns() (+2 more)

### Community 27 - "Service"
Cohesion: 0.12
Nodes (13): Logger, redact(), rtFor(), scanToken(), scanOperation(), scanResource(), TestResourceStoreLifecycleAndStaleGeneration(), Deps (+5 more)

### Community 29 - "Resource"
Cohesion: 0.10
Nodes (20): specString(), jsonDiff(), zoneDomain(), notifyMaps(), notifyOutputs(), matchesResourceQuery(), testProvider, Operation (+12 more)

### Community 30 - "test_runtime_artemis.py"
Cohesion: 0.11
Nodes (17): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer, authelia_password_hash(), _b64_authelia() (+9 more)

### Community 31 - "Create"
Cohesion: 0.28
Nodes (8): main(), usage(), Create(), isBackedUpFile(), readPassphrase(), Restore(), safeJoin(), TestBackupAndRestoreFullAndSelective()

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

### Community 36 - "OIDCManager"
Cohesion: 0.15
Nodes (8): oidcFlow, OIDCIdentity, OIDCManager, newOIDCHTTPClient(), NewOIDCManager(), parseGroups(), pkce(), oidcManager

### Community 37 - "time.Time"
Cohesion: 0.12
Nodes (13): mkRes(), parseTS(), Export(), hclString(), label(), AuditEvent, Condition, ManagedIdentity (+5 more)

### Community 38 - "api"
Cohesion: 0.14
Nodes (24): addGroupMember(), api(), createAssignment(), createCustomRole(), createGroup(), createPrincipalGroup(), createProject(), createResource() (+16 more)

### Community 39 - ".Apply"
Cohesion: 0.20
Nodes (16): oidcFlowClaims, schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults() (+8 more)

### Community 40 - "setURL"
Cohesion: 0.22
Nodes (13): architecturePath(), clearResourceSearch(), handleResourceSearchInput(), loadResourceSearch(), navigate(), openResourceList(), openShell(), openViewResourcesForCurrentGroup() (+5 more)

### Community 41 - ".Run"
Cohesion: 0.22
Nodes (5): jsonUnmarshal(), New(), normalizeName(), TestDNSServerServesAZoneRecords(), Handler

### Community 45 - "TestPortal"
Cohesion: 0.06
Nodes (9): render_env_example(), TestPortal, _free_port(), TestRuntimeSSO, authorize(), curl(), make_cert(), run() (+1 more)

### Community 46 - "architecture_handlers.go"
Cohesion: 0.27
Nodes (13): architectureDependencies(), architectureEffectiveExposure(), architectureEndpointProtocol(), architectureEndpoints(), architectureNodeID(), architecturePort(), architectureRelativePath(), architectureSpecMap() (+5 more)

### Community 47 - "Architecture.svelte"
Cohesion: 0.06
Nodes (23): activeEdgeIds, ArchEdge, ArchEndpoint, ArchGraph, ArchNode, cloudRegion, dragStart, {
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
  } (+15 more)

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 50 - "portal/package.json"
Cohesion: 0.08
Nodes (32): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+24 more)

### Community 51 - "bootstrap.go"
Cohesion: 0.07
Nodes (23): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, ensurePort(), envOr(), LoadConfig() (+15 more)

### Community 56 - "refreshResourceCollections"
Cohesion: 0.21
Nodes (12): actionResource(), addDNSRecord(), deleteResource(), enableIdentity(), publishNotify(), refreshResourceCollections(), resourcePath(), revealSecret() (+4 more)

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

### Community 71 - "TestRuntimePKI"
Cohesion: 0.27
Nodes (3): _cert_serial(), _p12_serial(), TestRuntimePKI

### Community 72 - "NewUID"
Cohesion: 0.10
Nodes (22): Authenticator, Chain, OIDCVerifier, TokenService, TestAuditRedactionAndFilter(), setup(), TestHashAndTokensAndServicePrincipal(), NewOIDCVerifier() (+14 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "graphql.go"
Cohesion: 0.17
Nodes (5): gqlBool(), gqlInt(), gqlService(), gqlString(), Server

### Community 76 - "mockOIDC"
Cohesion: 0.29
Nodes (4): newFakeLLDAP(), newMockOIDC(), mockCode, mockOIDC

### Community 77 - "status.py"
Cohesion: 0.18
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 78 - "Store"
Cohesion: 0.12
Nodes (10): scanPrincipal(), TestIdentityTokensSettingsSecrets(), isUnique(), nowUTC(), ts(), Principal, Secret, Setting (+2 more)

### Community 79 - "Provider"
Cohesion: 0.35
Nodes (10): BrokerBackend, DNSBackend, DriveBackend, GitBackend, NotifyBackend, ObjectStoreBackend, SQLBackend, VaultBackend (+2 more)

### Community 80 - "testing.T"
Cohesion: 0.08
Nodes (31): CanonicalResourceID(), TestCanonicalResourceID(), TestNewUIDFormatAndUniqueness(), TestValidateScope(), TestValidName(), TestResourceJSONContract(), TestOperationLifecycleAndIdempotency(), mustProvider() (+23 more)

### Community 81 - "Session"
Cohesion: 0.18
Nodes (7): gqlIdentity(), gqlUser(), csrfMatches(), newSessionStore(), Session, sessionStore, User

### Community 82 - "config.go"
Cohesion: 0.31
Nodes (10): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+2 more)

### Community 83 - "Registry"
Cohesion: 0.24
Nodes (6): Registry, ResourceType, key(), RegisterAll(), applyServiceMetadata(), serviceMetadata

### Community 84 - "argparse"
Cohesion: 0.14
Nodes (10): apply_host_config(), main(), parse_args(), planned_actions(), build_archive(), main(), sha256(), should_include() (+2 more)

### Community 85 - "applyLocation"
Cohesion: 0.22
Nodes (9): applyLocation(), handleTypeSearchInput(), loadArchitecture(), loadResourceActivity(), loadResourceDetail(), loadTypeResources(), openResource(), openType() (+1 more)

### Community 86 - "directoryClient"
Cohesion: 0.29
Nodes (5): directoryClient, DirectoryGroup, DirectoryGroupRef, DirectoryMember, DirectoryUser

### Community 90 - "SystemInfo"
Cohesion: 0.33
Nodes (5): CPUInfo, DiskInfo, MemoryInfo, SystemInfo, systemOutput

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
Cohesion: 0.06
Nodes (31): mustWrite(), New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverMountsFilesAndSecretFiles(), TestDriverPortStabilityAndDistinctResources() (+23 more)

### Community 102 - "Service"
Cohesion: 0.23
Nodes (6): Plan, password(), caPlan(), TestSecretsCryptoAndIsolation(), simpleProvider, Service

### Community 103 - ".architectureData"
Cohesion: 0.33
Nodes (4): UnitStatus, healthPresentation(), unitPresentation(), listUnitsOutput

### Community 105 - "clientToSvg"
Cohesion: 0.40
Nodes (6): clientToSvg(), onPointerDown(), onPointerMove(), onWheel(), zoomAt(), zoomCenter()

### Community 108 - "New"
Cohesion: 0.10
Nodes (20): SessionStore, WebSession, NewManagedIdentityKey(), NewSessionStore(), randomB64(), sessionHash(), New(), buildCSP() (+12 more)

### Community 110 - "endpointBadgeWidth"
Cohesion: 0.33
Nodes (7): endpointBadgeText(), endpointBadgeWidth(), endpointBadgeX(), endpointCenterX(), endpointCount(), endpointSummary(), hasEndpointVisibility()

### Community 114 - "Bootstrap"
Cohesion: 0.24
Nodes (7): Options, Result, Bootstrap(), dirs(), TestBootstrapAndFirstRunSetup(), post(), TestFoundationEndToEnd()

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 725 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **40 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `graphql.go` to `Server`, `portal/internal/catalog/catalog.go`, `Server`, `huma.go`, `context.Context`, `requireAPIAdminContext`, `Client`, `OIDCManager`, `bootstrap.go`, `Session`, `config.go`, `directoryClient`, `SystemInfo`, `.architectureData`, `New`?**
  _High betweenness centrality (0.018) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.07115278543849972 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `Server` to `NewUID`, `Service`, `OIDCManager`, `bootstrap.go`, `graphql.go`, `New`, `Bootstrap`?**
  _High betweenness centrality (0.013) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0602322206095791 - nodes in this community are weakly interconnected._
- **Why does `Resource` connect `Resource` to `Server`, `context.Context`, `Service`, `time.Time`, `.Apply`, `.Run`, `architecture_handlers.go`, `bootstrap.go`, `Store`, `Service`?**
  _High betweenness centrality (0.009) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.13636363636363635 - nodes in this community are weakly interconnected._