# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 280 files · ~202,636 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2749 nodes · 8698 edges · 115 communities (76 shown, 39 thin omitted)
- Extraction: 85% EXTRACTED · 15% INFERRED · 0% AMBIGUOUS · INFERRED: 1303 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `c75f970c`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Server
- portal_agent.py
- installer.py
- ci.yml
- Server
- portal/internal/catalog/catalog.go
- cert_renew.py
- Server
- Portal.svelte
- _WebSocketStream
- Principal
- pathlib
- huma.go
- routes/+page.svelte
- Client
- build_env
- TestApplications
- TestIdentityData
- testing.T
- Store
- [id]/+page.svelte
- architecture/+page.svelte
- setup
- hooks
- package.json
- TestFoundation
- os
- context.Context
- validate.py
- Resource
- subprocess
- mustWrite
- web/src/routes/+layout.svelte
- identity/+page.svelte
- TestInstallIntegration
- Client
- Bootstrap
- time.Time
- api
- .Apply
- setURL
- .Run
- TestHostConfig
- TestSecurity
- MockGitHub
- TestSilo
- Export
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
- TokenService
- tsconfig.json
- graphql.go
- +layout.ts
- directoryClient
- New
- time.Time
- Provider
- testing.T
- time.Time
- Service
- Client
- status.py
- applyLocation
- MiniCloudAuthClient
- github.com/philipota/arp-homelab/cloud
- graphql.go
- TestQuadletmanAndApps
- TestUnpackLayerExtractsAndRejectsTraversal
- apiEnvelopeError
- buildCloudProjects
- TestGraphifyProject
- portal/tsconfig.json
- iconKind
- fakeRuntime
- _Mqtt5
- TestProjectSkills
- portal/src/routes/+layout.svelte
- portal/src/routes/+layout.ts
- Service
- generate_secrets
- architecture.go
- clientToSvg
- portal_agent.py
- buildLayout
- .test_artemis_mqtt5_qos2_tls_wss_console_auth_and_app_owned_data
- _MockOidc
- endpointBadgeWidth
- buildEdgeLayouts
- clearSelection
- onNodeKeydown
- .architectureData

## God Nodes (most connected - your core abstractions)
1. `Server` - 132 edges
2. `Store` - 126 edges
3. `writeJSON()` - 81 edges
4. `writeErr()` - 77 edges
5. `Server` - 76 edges
6. `Resource` - 72 edges
7. `build_env()` - 58 edges
8. `api()` - 42 edges
9. `NewUID()` - 42 edges
10. `render_template()` - 37 edges

## Surprising Connections (you probably didn't know these)
- `gqlService()` --references--> `Service`  [EXTRACTED]
  portal/internal/server/graphql.go → cloud/internal/catalog/catalog.go
- `NewRandomToken()` --calls--> `randomB64()`  [INFERRED]
  cloud/internal/auth/idp.go → cloud/internal/auth/session.go
- `PKCEChallenge()` --calls--> `pkce()`  [INFERRED]
  cloud/internal/auth/idp.go → cloud/internal/auth/oidc_flow.go
- `TestHashAndTokensAndServicePrincipal()` --calls--> `NewTokenService()`  [INFERRED]
  cloud/internal/auth/auth_test.go → cloud/internal/auth/tokens.go
- `TestBootstrapAndFirstRunSetup()` --calls--> `OpenServer()`  [INFERRED]
  cloud/internal/bootstrap/bootstrap_test.go → cloud/internal/bootstrap/bootstrap.go

## Import Cycles
- None detected.

## Communities (115 total, 39 thin omitted)

### Community 0 - "Server"
Cohesion: 0.06
Nodes (59): Authenticator, Chain, Principal, TestHashAndTokensAndServicePrincipal(), HasAllScopes(), IsKnownScope(), NewRandomToken(), NormalizeScopes() (+51 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.06
Nodes (14): Agent, AgentError, make_handler(), _authorized(), _body_json(), do_GET(), do_POST(), _error() (+6 more)

### Community 2 - "installer.py"
Cohesion: 0.11
Nodes (26): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+18 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - "Server"
Cohesion: 0.14
Nodes (6): contentTypeFor(), isBlockedStatic(), isSPARoute(), Server, writeAPIError(), writeAPIErrorFields()

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.06
Nodes (41): authorizationCode, IdentityProvider, SessionStore, WebSession, File, ListFilter, SeedFile, Service (+33 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "Server"
Cohesion: 0.05
Nodes (37): New(), TestRoutesProxyByHostAndRemove(), Config, cookieWriter, Server, session, Config, route (+29 more)

### Community 8 - "Portal.svelte"
Cohesion: 0.02
Nodes (83): activeResource, activityLoading, allGroups, applications, architecture, architectureLoading, architectureMode, architectureSelectedId (+75 more)

### Community 10 - "Principal"
Cohesion: 0.19
Nodes (7): scanPrincipal(), scanToken(), scanOAuthClient(), scanResource(), OAuthClient, Principal, rowScanner

### Community 11 - "pathlib"
Cohesion: 0.07
Nodes (6): TestArchifyArchitecture, TestBackup, TestNotify, TestPrekProject, TestRepoHygiene, TestRestore

### Community 12 - "huma.go"
Cohesion: 0.07
Nodes (27): ActionResult, apiCodeForStatus(), apiRequestFromContext(), apiSessionFromContext(), newAPIError(), newHumaError(), requireAPIAdminContext(), etag() (+19 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.06
Nodes (46): StatusSnapshot, SystemInfo, UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  } (+38 more)

### Community 14 - "Client"
Cohesion: 0.18
Nodes (8): Client, CPUInfo, DiskInfo, LogsResult, MemoryInfo, SystemInfo, systemOutput, unitLogsOutput

### Community 15 - "build_env"
Cohesion: 0.04
Nodes (19): build_env(), render_env_example(), render_template(), TestPortal, TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run() (+11 more)

### Community 18 - "testing.T"
Cohesion: 0.23
Nodes (21): newDirectoryClient(), newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo() (+13 more)

### Community 19 - "Store"
Cohesion: 0.15
Nodes (7): TestIdentityTokensSettingsSecrets(), boolInt(), isUnique(), nowUTC(), ts(), Setting, Store

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchNode, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "setup"
Cohesion: 0.12
Nodes (34): main(), usage(), main(), NewLogger(), TestAuditRedactionAndFilter(), setup(), NewTokenService(), Create() (+26 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.07
Nodes (37): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+29 more)

### Community 26 - "os"
Cohesion: 0.08
Nodes (20): apply_host_config(), main(), parse_args(), planned_actions(), main(), parse_args(), collect_quadlet_sources(), install_quadlets() (+12 more)

### Community 27 - "context.Context"
Cohesion: 0.13
Nodes (4): redact(), scanOperation(), TestResourceStoreLifecycleAndStaleGeneration(), Operation

### Community 28 - "validate.py"
Cohesion: 0.08
Nodes (12): copy_tree(), load_env_file(), load_secrets_dir(), render_file(), render_tree(), main(), parse_args(), contains_secret() (+4 more)

### Community 29 - "Resource"
Cohesion: 0.11
Nodes (18): specString(), jsonDiff(), zoneDomain(), notifyMaps(), notifyOutputs(), matchesResourceQuery(), testProvider, Resource (+10 more)

### Community 30 - "subprocess"
Cohesion: 0.12
Nodes (17): authelia_password_hash(), _b64_authelia(), make_env(), TestCutover, _ready(), _totp(), _ready(), _free_port() (+9 more)

### Community 32 - "web/src/routes/+layout.svelte"
Cohesion: 0.08
Nodes (25): { onmenu, onsearch }, title, choose(), error, filtered, inputEl, loading, onkeydown() (+17 more)

### Community 33 - "identity/+page.svelte"
Cohesion: 0.05
Nodes (45): ActionResult, ApiError, APIErrorEnvelope, apiFetch(), apiJSON(), ApiJSONOptions, ArchitectureData, ArchLayer (+37 more)

### Community 35 - "Client"
Cohesion: 0.06
Nodes (29): NewClient(), resourcePath(), configureProvider(), Provider(), TestProviderSchemaAndClientLifecycle(), applyResourceState(), importPassthrough(), metaOf() (+21 more)

### Community 36 - "Bootstrap"
Cohesion: 0.24
Nodes (7): Options, Result, Bootstrap(), dirs(), TestBootstrapAndFirstRunSetup(), post(), TestFoundationEndToEnd()

### Community 37 - "time.Time"
Cohesion: 0.29
Nodes (4): autonomy, Engine, newFakeAgent(), fakeAgent

### Community 38 - "api"
Cohesion: 0.11
Nodes (30): addGroupMember(), api(), createApplication(), createAssignment(), createCustomRole(), createGroup(), createLocalUser(), createPrincipalGroup() (+22 more)

### Community 39 - ".Apply"
Cohesion: 0.10
Nodes (25): oidcFlow, oidcFlowClaims, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups() (+17 more)

### Community 40 - "setURL"
Cohesion: 0.17
Nodes (16): architecturePath(), clearResourceSearch(), createSubscription(), handleResourceSearchInput(), loadResourceSearch(), navigate(), openResourceList(), openShell() (+8 more)

### Community 41 - ".Run"
Cohesion: 0.25
Nodes (3): jsonUnmarshal(), normalizeName(), Handler

### Community 46 - "Export"
Cohesion: 0.20
Nodes (6): scanAssignments(), Export(), hclString(), label(), RoleAssignment, RoleDefinition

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
Cohesion: 0.06
Nodes (40): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, architectureDependencies(), architectureEffectiveExposure(), architectureEndpointProtocol() (+32 more)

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

### Community 72 - "TokenService"
Cohesion: 0.42
Nodes (3): TokenService, hashToken(), Token

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "graphql.go"
Cohesion: 0.22
Nodes (4): gqlBool(), gqlInt(), gqlService(), gqlString()

### Community 77 - "New"
Cohesion: 0.18
Nodes (10): keyIDFor(), LoadOrCreateSigningKey(), NewIdentityProvider(), NewSessionStore(), buildPortalCSP(), New(), newMockOIDC(), Config (+2 more)

### Community 78 - "time.Time"
Cohesion: 0.10
Nodes (18): NewUID(), openTest(), TestOrgHierarchyTenantScoped(), mkRes(), mustUID(), seedOrg(), TestOperationsLocksAndAudit(), TestTwoTenantsSameResourceNamesAndScopedList() (+10 more)

### Community 79 - "Provider"
Cohesion: 0.23
Nodes (13): mustProvider(), TestServiceCatalogHidesBackendsAndGroupsVersions(), NewNotifyProvider(), BrokerBackend, DNSBackend, DriveBackend, GitBackend, NotifyBackend (+5 more)

### Community 80 - "testing.T"
Cohesion: 0.09
Nodes (40): PKCEChallenge(), TestNewUIDFormatAndUniqueness(), TestValidateScope(), TestValidName(), TestResourceJSONContract(), mustUID(), TestBackendConformanceVaultDNSNotify(), TestRuntimeBackendContractsStillWork() (+32 more)

### Community 81 - "time.Time"
Cohesion: 0.12
Nodes (15): New(), buildCSP(), loadErrorTemplate(), loadIndexHTML(), pkcePair(), New(), csrfMatches(), newOIDCStateStore() (+7 more)

### Community 82 - "Service"
Cohesion: 0.12
Nodes (23): Logger, Plan, Registry, ResourceType, key(), CanonicalResourceID(), TestCanonicalResourceID(), RegisterAll() (+15 more)

### Community 83 - "Client"
Cohesion: 0.20
Nodes (9): cloneValues(), decodeTokens(), New(), PKCE(), TestClientDiscoveryAuthorizeExchangeRefreshAndUserInfo(), Client, Config, Discovery (+1 more)

### Community 84 - "status.py"
Cohesion: 0.20
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 85 - "applyLocation"
Cohesion: 0.22
Nodes (9): applyLocation(), handleTypeSearchInput(), loadArchitecture(), loadResourceActivity(), loadResourceDetail(), loadTypeResources(), openResource(), openType() (+1 more)

### Community 86 - "MiniCloudAuthClient"
Cohesion: 0.22
Nodes (6): base64Url(), createPkcePair(), MiniCloudAuthClient, MiniCloudAuthConfig, MiniCloudDiscovery, MiniCloudTokens

### Community 88 - "graphql.go"
Cohesion: 0.15
Nodes (8): gqlIdentity(), gqlUser(), graphQLOperationType(), graphQLQueryDepth(), graphQLSelectionDepth(), writeGraphQLError(), writeJSON(), graphQLRequest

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

### Community 98 - "_Mqtt5"
Cohesion: 0.28
Nodes (5): TestRuntimeArtemisCluster, cross_node(), _Mqtt5, _utf8(), _varint()

### Community 102 - "Service"
Cohesion: 0.21
Nodes (5): password(), Secret, keyVaultProvider, simpleProvider, Service

### Community 103 - "generate_secrets"
Cohesion: 0.16
Nodes (4): generate_secrets(), main(), parse_args(), TestRenderAndSecrets

### Community 104 - "architecture.go"
Cohesion: 0.23
Nodes (9): archEdgeGeometry(), buildArchitecture(), layerRank(), ArchEdge, archEdgeSpec, ArchitectureData, ArchLayer, ArchNode (+1 more)

### Community 105 - "clientToSvg"
Cohesion: 0.40
Nodes (6): clientToSvg(), onPointerDown(), onPointerMove(), onWheel(), zoomAt(), zoomCenter()

### Community 106 - "portal_agent.py"
Cohesion: 0.28
Nodes (6): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer

### Community 108 - ".test_artemis_mqtt5_qos2_tls_wss_console_auth_and_app_owned_data"
Cohesion: 0.22
Nodes (6): TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia(), make_jwt()

### Community 109 - "_MockOidc"
Cohesion: 0.18
Nodes (3): _free_port(), _MockOidc, TestRuntimeSilo

### Community 110 - "endpointBadgeWidth"
Cohesion: 0.33
Nodes (7): endpointBadgeText(), endpointBadgeWidth(), endpointBadgeX(), endpointCenterX(), endpointCount(), endpointSummary(), hasEndpointVisibility()

### Community 114 - ".architectureData"
Cohesion: 0.33
Nodes (4): UnitStatus, healthPresentation(), unitPresentation(), listUnitsOutput

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 742 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **39 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `Server`, `portal/internal/catalog/catalog.go`, `setup`, `Bootstrap`, `time.Time`, `.Apply`, `bootstrap.go`, `New`, `time.Time`, `Service`?**
  _High betweenness centrality (0.017) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.057458186369325294 - nodes in this community are weakly interconnected._
- **Why does `Store` connect `Store` to `Server`, `Principal`, `setup`, `context.Context`, `Resource`, `.Apply`, `.Run`, `Export`, `bootstrap.go`, `TokenService`, `time.Time`, `testing.T`, `Service`, `Service`?**
  _High betweenness centrality (0.013) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0602322206095791 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `Server` to `portal/internal/catalog/catalog.go`, `Server`, `huma.go`, `Client`, `.Apply`, `bootstrap.go`, `graphql.go`, `directoryClient`, `time.Time`, `graphql.go`, `.architectureData`?**
  _High betweenness centrality (0.011) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10569105691056911 - nodes in this community are weakly interconnected._