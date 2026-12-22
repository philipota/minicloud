# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 355 files · ~266,840 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 61 file(s) not represented in the graph (top: .example 21, .container 19, (none) 9)

## Summary
- 3306 nodes · 10769 edges · 151 communities (102 shown, 49 thin omitted)
- Extraction: 83% EXTRACTED · 17% INFERRED · 0% AMBIGUOUS · INFERRED: 1791 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `9e6497ba`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- net/http.Request
- portal_agent.py
- installer.py
- ci.yml
- net/http.ResponseWriter
- Store
- cert_renew.py
- main
- Portal.svelte
- _WebSocketStream
- ScreenHeader.svelte
- pathlib
- huma.go
- routes/+page.svelte
- Client
- build_env
- TestApplications
- TestIdentityData
- testing.T
- context.Context
- [id]/+page.svelte
- architecture/+page.svelte
- NewUID
- hooks
- package.json
- TestFoundation
- os
- NewUID
- validate.py
- Resource
- portal_agent.py
- .Install
- errorMessage
- api.ts
- TestInstallIntegration
- Client
- Server
- sync.Mutex
- OIDCManager
- encoding/json.RawMessage
- requireAPIAdminContext
- time.Time
- TestHostConfig
- TestSecurity
- MockGitHub
- TestSilo
- provider-opentofu/resources.go
- Architecture.svelte
- cert_bootstrap.sh
- portal/package.json
- bootstrap.go
- arp-homelab.sh
- backup.sh
- silo_init.sh
- step_ca_init.sh
- ResourceCreateScreen.svelte
- routes/+page.svelte
- quadletman/install.sh
- install.sh
- install-release.sh
- build_portal.sh
- notify_failure.sh
- restore.sh
- scan-secrets.sh
- github.com/philipota/arp-homelab/portal
- runtime.go
- account/+page.svelte
- identity/+page.svelte
- TestRuntimePKI
- TestHashAndTokensAndServicePrincipal
- tsconfig.json
- graphql.go
- +layout.ts
- directoryClient
- ResourceDetailScreen.svelte
- RoutesFromStore
- Provider
- testing.T
- PortalApi
- IdentityApplicationScreen.svelte
- Env
- status.py
- IdentityManagedIdentitiesScreen.svelte
- MiniCloudAuthClient
- github.com/philipota/arp-homelab/cloud
- .handleGraphQL
- TestQuadletmanAndApps
- IdentityRolesScreen.svelte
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
- newACMEConfig
- test_runtime_artemis_authelia_oidc.py
- architecture.go
- clientToSvg
- PlatformSettingsScreen.svelte
- buildLayout
- Bootstrap
- _MockOidc
- endpointBadgeWidth
- buildEdgeLayouts
- clearSelection
- onNodeKeydown
- steps
- portalTypes.ts
- IdentityUsersScreen.svelte
- IdentityGroupsScreen.svelte
- PlatformActivityScreen.svelte
- ResourcesScreen.svelte
- Registry
- OrganizationProjectsScreen.svelte
- OverviewScreen.svelte
- PlatformServicesScreen.svelte
- .Put
- New
- newTestServer
- .architectureData
- ArchitectureScreen.svelte
- TestRepoHygiene
- server/session.go
- architectureEndpoints
- TestArchifyArchitecture
- TestPrekProject
- TestRuntimePodman
- DataTable.svelte
- ErrorState.svelte
- TestUnpackLayerExtractsAndRejectsTraversal
- .Exchange
- .Run
- New
- SessionStore
- Handler
- config/config.go
- testWriter
- Server
- Server
- Engine
- Allowlist
- ref_svelte
- cookieWriter

## God Nodes (most connected - your core abstractions)
1. `Store` - 148 edges
2. `Server` - 146 edges
3. `writeJSON()` - 91 edges
4. `writeErr()` - 88 edges
5. `Server` - 76 edges
6. `Resource` - 72 edges
7. `build_env()` - 58 edges
8. `Env` - 49 edges
9. `NewUID()` - 44 edges
10. `Client` - 43 edges

## Surprising Connections (you probably didn't know these)
- `ConfigPath()` --calls--> `getenv()`  [INFERRED]
  cloud/internal/cli/config.go → portal/internal/config/config.go
- `Service` --references--> `ResourceType`  [EXTRACTED]
  portal/internal/catalog/catalog.go → cloud/internal/catalog/catalog.go
- `choose()` --calls--> `goto()`  [INFERRED]
  portal/web/src/lib/components/CommandPalette.svelte → cloud/portal/src/lib/components/Sidebar.svelte
- `pkcePair()` --calls--> `randomToken()`  [INFERRED]
  portal/internal/server/oidc.go → cloud/internal/cli/login.go
- `Run()` --calls--> `versionString()`  [INFERRED]
  cloud/internal/cli/app.go → cloud/internal/cli/system.go

## Import Cycles
- None detected.

## Communities (151 total, 49 thin omitted)

### Community 0 - "net/http.Request"
Cohesion: 0.06
Nodes (58): Principal, HasAllScopes(), IsKnownScope(), NewRandomToken(), NormalizeScopes(), ScopeAllowed(), ScopeAllowsAction(), ScopeLabel() (+50 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.10
Nodes (11): Agent, AgentError, make_handler(), _authorized(), _body_json(), do_GET(), do_POST(), _error() (+3 more)

### Community 2 - "installer.py"
Cohesion: 0.11
Nodes (26): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+18 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - "net/http.ResponseWriter"
Cohesion: 0.14
Nodes (6): contentTypeFor(), isBlockedStatic(), isSPARoute(), Server, writeAPIError(), writeAPIErrorFields()

### Community 5 - "Store"
Cohesion: 0.13
Nodes (21): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+13 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "main"
Cohesion: 0.12
Nodes (21): Config, Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy() (+13 more)

### Community 8 - "Portal.svelte"
Cohesion: 0.07
Nodes (23): { title, description = "Écran en cours de migration." }, { active = "overview", open = false, onnavigate, onclose }, items, menuOpen, { title, query = "", tenantName = "", subscriptions = [], subscriptionUid = "", me, onsearch, onsubscription, onlogout, onmenu }, value, actions, api (+15 more)

### Community 10 - "ScreenHeader.svelte"
Cohesion: 0.06
Nodes (25): { open = false, title = "", onclose, children }, panel, { title = "Aucun élément", description = "", children }, { eyebrow = "", title, description = "", actionLabel = "", onaction, actionDisabled = false, children }, actions, app, canManage, createOpen (+17 more)

### Community 11 - "pathlib"
Cohesion: 0.08
Nodes (15): copy_tree(), TestBackup, make_env(), TestCutover, TestNotify, TestRestore, _ready(), _ready() (+7 more)

### Community 12 - "huma.go"
Cohesion: 0.07
Nodes (20): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, architectureOutput, directoryGroupsOutput, directoryUsersOutput, getServiceInput (+12 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.05
Nodes (51): UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  }, status, unitIcon (+43 more)

### Community 14 - "Client"
Cohesion: 0.15
Nodes (10): ActionResult, Client, CPUInfo, DiskInfo, LogsResult, MemoryInfo, SystemInfo, systemOutput (+2 more)

### Community 15 - "build_env"
Cohesion: 0.04
Nodes (15): build_env(), load_env_file(), load_secrets_dir(), render_file(), render_template(), render_tree(), main(), parse_args() (+7 more)

### Community 18 - "testing.T"
Cohesion: 0.23
Nodes (22): newDirectoryClient(), newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), newHTTPClient() (+14 more)

### Community 19 - "context.Context"
Cohesion: 0.08
Nodes (19): TestAppRolesAndMappingsCRUD(), TestBackfillLocalUserGroupsMigratesLegacyGroups(), TestDirectoryBlocks(), TestEffectiveGroupsNestedClaimsAndCycles(), TestUpdateUserProfileAndDeletePrincipalCleanup(), scanPrincipal(), TestIdentityTokensSettingsSecrets(), boolInt() (+11 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchNode, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "NewUID"
Cohesion: 0.18
Nodes (24): main(), NewLogger(), OpenController(), OpenServer(), NewRegistry(), TestEngineAutoProcessesOpsHealsDriftAndBacksUp(), NewManager(), setup() (+16 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.07
Nodes (37): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+29 more)

### Community 26 - "os"
Cohesion: 0.08
Nodes (20): apply_host_config(), main(), parse_args(), planned_actions(), main(), parse_args(), collect_quadlet_sources(), install_quadlets() (+12 more)

### Community 27 - "NewUID"
Cohesion: 0.13
Nodes (11): redact(), TestAuditRedactionAndFilter(), setup(), initStateDB(), NewUID(), openTest(), TestOrgHierarchyTenantScoped(), mustUID() (+3 more)

### Community 28 - "validate.py"
Cohesion: 0.12
Nodes (5): contains_secret(), main(), parse_args(), verify_repo(), TestEndToEnd

### Community 29 - "Resource"
Cohesion: 0.08
Nodes (23): key(), specString(), jsonDiff(), password(), zoneDomain(), notifyMaps(), notifyOutputs(), matchesResourceQuery() (+15 more)

### Community 30 - "portal_agent.py"
Cohesion: 0.10
Nodes (9): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer, FakeRunner, TestPortalAgent (+1 more)

### Community 31 - ".Install"
Cohesion: 0.06
Nodes (74): cliLifecycleManager(), defaultGitHubRepo(), lifecycleFlags(), printJSON(), printStatus(), runSystemLifecycle(), lifecycleWriteArchive(), TestSystemInstallStatusUpdateRollbackProviderCLI() (+66 more)

### Community 32 - "errorMessage"
Cohesion: 0.11
Nodes (20): goto(), apiFetch(), errorMessage(), MeResponse, unauthorizedHandler(), choose(), error, filtered (+12 more)

### Community 33 - "api.ts"
Cohesion: 0.07
Nodes (30): vitest@5.1.2, ActionResult, ApiError, APIErrorEnvelope, apiJSON(), ApiJSONOptions, ArchitectureData, ArchLayer (+22 more)

### Community 35 - "Client"
Cohesion: 0.07
Nodes (21): NewClient(), resourcePath(), mustJSONRes(), TestProviderExtendedResourcesSchemaAndClient(), TestProviderSchemaAndClientLifecycle(), APIError, Application, ApplicationCreated (+13 more)

### Community 36 - "Server"
Cohesion: 0.29
Nodes (7): New(), newRoute(), TestRoutesProxyByHostAndRemove(), TestUpdateRoutesCertRetryAndRemoval(), TestUpdateRoutesDiffAndProxy(), route, Server

### Community 37 - "sync.Mutex"
Cohesion: 0.12
Nodes (18): cliTestServer, identityRecorded, identityServer, recordedRequest, reviewCLIServer, cliEnvForServer(), newCLITestServer(), TestCoreCommandsRequestMappingAndOutput() (+10 more)

### Community 38 - "OIDCManager"
Cohesion: 0.15
Nodes (9): oidcFlow, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), pkce(), NewOIDCVerifier(), newOIDCManager() (+1 more)

### Community 39 - "encoding/json.RawMessage"
Cohesion: 0.23
Nodes (15): oidcFlowClaims, compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults(), schemaObj() (+7 more)

### Community 40 - "requireAPIAdminContext"
Cohesion: 0.21
Nodes (7): gqlIdentity(), gqlUser(), apiRequestFromContext(), apiSessionFromContext(), newAPIError(), requireAPIAdminContext(), emptyInput

### Community 41 - "time.Time"
Cohesion: 0.07
Nodes (20): scanAssignments(), scanToken(), scanOAuthClient(), scanOperation(), scanResource(), mkRes(), parseTS(), Export() (+12 more)

### Community 46 - "provider-opentofu/resources.go"
Cohesion: 0.14
Nodes (23): configureProvider(), Provider(), applyResourceState(), dataSourceTenant(), importApplicationRoleMappingState(), importApplicationRoleState(), resourceApplication(), resourceApplicationRole() (+15 more)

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
Cohesion: 0.05
Nodes (36): AgentError, oidcClaims, tlsConfig, Manifest, architectureDependencies(), architectureNodeID(), platformServices(), GitHubRelease (+28 more)

### Community 56 - "ResourceCreateScreen.svelte"
Cohesion: 0.11
Nodes (15): actions, app, canWrite, createdUid, { ctrl }, group, groups, name (+7 more)

### Community 57 - "routes/+page.svelte"
Cohesion: 0.07
Nodes (28): StatusSnapshot, SystemInfo, {
    label,
    value,
    note,
    percent,
    icon = "activity",
  }, meterTone, pct, startPolling(), onVisibility(), tick() (+20 more)

### Community 68 - "runtime.go"
Cohesion: 0.16
Nodes (8): fakeRuntime, BackupManager, FileMount, ObservedState, Port, Runtime, ServiceSpec, Volume

### Community 69 - "account/+page.svelte"
Cohesion: 0.07
Nodes (36): getMe(), logout(), handleLogout(), initials, loggingOut, { me, onclose }, { onmenu, onsearch }, title (+28 more)

### Community 70 - "identity/+page.svelte"
Cohesion: 0.06
Nodes (27): DirectoryGroup, DirectoryListResponse, DirectoryUser, IdentityResponse, dialogEl, {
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
  }, { message, title = "Indisponible", onretry } (+19 more)

### Community 71 - "TestRuntimePKI"
Cohesion: 0.27
Nodes (3): _cert_serial(), _p12_serial(), TestRuntimePKI

### Community 72 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.17
Nodes (11): Authenticator, Chain, TokenService, TestHashAndTokensAndServicePrincipal(), VerifySecret(), AuthenticateServicePrincipal(), bearerToken(), hashToken() (+3 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "graphql.go"
Cohesion: 0.22
Nodes (4): gqlBool(), gqlInt(), gqlService(), gqlString()

### Community 77 - "ResourceDetailScreen.svelte"
Cohesion: 0.10
Nodes (16): actionError, actionName, actionOpen, actionParams, actions, app, canAction, canDelete (+8 more)

### Community 78 - "RoutesFromStore"
Cohesion: 0.33
Nodes (6): normalizeHost(), outputPort(), RoutesFromStore(), SyncLoop(), SyncOnce(), TestRoutesFromStoreOnlyPublicHostResourcesWithPorts()

### Community 79 - "Provider"
Cohesion: 0.23
Nodes (13): mustProvider(), TestServiceCatalogHidesBackendsAndGroupsVersions(), NewNotifyProvider(), BrokerBackend, DNSBackend, DriveBackend, GitBackend, NotifyBackend (+5 more)

### Community 80 - "testing.T"
Cohesion: 0.08
Nodes (50): PKCEChallenge(), CanonicalResourceID(), TestCanonicalResourceID(), TestNewUIDFormatAndUniqueness(), TestValidateScope(), TestValidGroupName(), TestValidName(), TestResourceJSONContract() (+42 more)

### Community 81 - "PortalApi"
Cohesion: 0.18
Nodes (3): ApiError, PortalApi, PortalApiOptions

### Community 82 - "IdentityApplicationScreen.svelte"
Cohesion: 0.12
Nodes (12): accessKind, accessOpen, actions, app, canManage, client, { ctrl }, groupOptions (+4 more)

### Community 83 - "Env"
Cohesion: 0.06
Nodes (95): APIClient, APIError, commandRun, Config, Env, Globals, Profile, stringListFlag (+87 more)

### Community 84 - "status.py"
Cohesion: 0.20
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 85 - "IdentityManagedIdentitiesScreen.svelte"
Cohesion: 0.12
Nodes (12): accessKind, accessOpen, actions, app, assignRole, canManage, { ctrl }, groupUid (+4 more)

### Community 86 - "MiniCloudAuthClient"
Cohesion: 0.22
Nodes (6): base64Url(), createPkcePair(), MiniCloudAuthClient, MiniCloudAuthConfig, MiniCloudDiscovery, MiniCloudTokens

### Community 88 - ".handleGraphQL"
Cohesion: 0.29
Nodes (5): graphQLOperationType(), graphQLQueryDepth(), graphQLSelectionDepth(), writeGraphQLError(), writeJSON()

### Community 90 - "IdentityRolesScreen.svelte"
Cohesion: 0.12
Nodes (11): actions, app, assign, assignOpen, canManage, { ctrl }, roleDraft, roleOpen (+3 more)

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
Cohesion: 0.10
Nodes (19): mustWrite(), New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverMountsFilesAndSecretFiles(), TestDriverPortStabilityAndDistinctResources() (+11 more)

### Community 98 - "_Mqtt5"
Cohesion: 0.10
Nodes (16): TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run(), TestRuntimeArtemisCluster, cross_node(), _free_port(), _Mqtt5 (+8 more)

### Community 102 - "newACMEConfig"
Cohesion: 0.17
Nodes (6): newACMEConfig(), TestACMESetupInitializesIssuer(), certmagicRuntime, certManager, Config, fakeCertManager

### Community 103 - "test_runtime_artemis_authelia_oidc.py"
Cohesion: 0.12
Nodes (14): render_env_example(), authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), _totp(), _free_port() (+6 more)

### Community 104 - "architecture.go"
Cohesion: 0.23
Nodes (9): archEdgeGeometry(), buildArchitecture(), layerRank(), ArchEdge, archEdgeSpec, ArchitectureData, ArchLayer, ArchNode (+1 more)

### Community 105 - "clientToSvg"
Cohesion: 0.40
Nodes (6): clientToSvg(), onPointerDown(), onPointerMove(), onWheel(), zoomAt(), zoomCenter()

### Community 106 - "PlatformSettingsScreen.svelte"
Cohesion: 0.12
Nodes (11): actions, advancedError, advancedJson, app, canManage, { ctrl }, draft, meta (+3 more)

### Community 108 - "Bootstrap"
Cohesion: 0.18
Nodes (10): Config, Options, Result, Bootstrap(), dirs(), LoadConfig(), TestBootstrapAndFirstRunSetup(), TestBootstrapExposesIngressDNSConfig() (+2 more)

### Community 109 - "_MockOidc"
Cohesion: 0.18
Nodes (3): _free_port(), _MockOidc, TestRuntimeSilo

### Community 110 - "endpointBadgeWidth"
Cohesion: 0.33
Nodes (7): endpointBadgeText(), endpointBadgeWidth(), endpointBadgeX(), endpointCenterX(), endpointCount(), endpointSummary(), hasEndpointVisibility()

### Community 114 - "steps"
Cohesion: 0.07
Nodes (29): GH_TOKEN, version, jobs, release, name, on, push, workflow_dispatch (+21 more)

### Community 115 - "portalTypes.ts"
Cohesion: 0.14
Nodes (13): Application, AppRole, AppRoleMapping, Group, ManagedIdentity, PlatformService, PrincipalSummary, Project (+5 more)

### Community 116 - "IdentityUsersScreen.svelte"
Cohesion: 0.13
Nodes (9): actions, app, canManage, createOpen, { ctrl }, editUser, newUser, resetPassword (+1 more)

### Community 117 - "IdentityGroupsScreen.svelte"
Cohesion: 0.14
Nodes (9): actions, app, canManage, createOpen, { ctrl }, newGroup, principalToAdd, selectedGroup (+1 more)

### Community 118 - "PlatformActivityScreen.svelte"
Cohesion: 0.17
Nodes (10): { tabs, active, onselect }, actions, app, audit, canAction, { ctrl }, filter, operations (+2 more)

### Community 119 - "ResourcesScreen.svelte"
Cohesion: 0.18
Nodes (7): actions, app, canWrite, { ctrl }, query, rows, types

### Community 120 - "Registry"
Cohesion: 0.22
Nodes (15): Logger, Plan, Registry, ResourceType, RegisterAll(), schema(), caPlan(), applyServiceMetadata() (+7 more)

### Community 121 - "OrganizationProjectsScreen.svelte"
Cohesion: 0.20
Nodes (6): actions, app, canManage, createOpen, { ctrl }, newName

### Community 122 - "OverviewScreen.svelte"
Cohesion: 0.20
Nodes (7): actions, app, canWrite, { ctrl }, failedOps, recentOps, recentResources

### Community 123 - "PlatformServicesScreen.svelte"
Cohesion: 0.22
Nodes (7): actions, app, categories, { ctrl }, selected, selectedEndpoint, selectedId

### Community 125 - "New"
Cohesion: 0.29
Nodes (5): New(), buildCSP(), loadErrorTemplate(), loadIndexHTML(), New()

### Community 126 - "newTestServer"
Cohesion: 0.33
Nodes (6): fakeJWT(), newTestServer(), TestProxyHealthAndLogoutInterception(), TestProxyInjectsAdminSessionAndCachesLogin(), TestProxyRequiresAutheliaHeadersAndAdminGroup(), TestProxyRestrictsSourceToInternalTLSGateway()

### Community 127 - ".architectureData"
Cohesion: 0.33
Nodes (4): UnitStatus, healthPresentation(), unitPresentation(), listUnitsOutput

### Community 128 - "ArchitectureScreen.svelte"
Cohesion: 0.40
Nodes (4): actions, app, { ctrl }, selectedNode

### Community 130 - "server/session.go"
Cohesion: 0.19
Nodes (8): csrfMatches(), newOIDCStateStore(), randomToken(), oidcFlowState, oidcStateStore, Session, sessionStore, User

### Community 131 - "architectureEndpoints"
Cohesion: 0.33
Nodes (7): architectureEffectiveExposure(), architectureEndpointProtocol(), architectureEndpoints(), architecturePort(), architectureRelativePath(), architectureSpecMap(), TestArchitecturePublicEndpointUsesSpecHost()

### Community 137 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.67
Nodes (3): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile()

### Community 139 - ".Run"
Cohesion: 0.21
Nodes (6): commandRunner, fakeRunner, OSRunner, Runner, fakeRunner, OSRunner

### Community 140 - "New"
Cohesion: 0.18
Nodes (10): keyIDFor(), LoadOrCreateSigningKey(), NewIdentityProvider(), NewSessionStore(), buildPortalCSP(), New(), newMockOIDC(), Config (+2 more)

### Community 144 - "SessionStore"
Cohesion: 0.52
Nodes (3): SessionStore, WebSession, sessionHash()

### Community 145 - "Handler"
Cohesion: 0.20
Nodes (8): TestDynamicPublicHostResolution(), jsonUnmarshal(), New(), NewWithOptions(), normalizeName(), TestDNSServerServesAZoneRecords(), Handler, Options

### Community 146 - "config/config.go"
Cohesion: 0.15
Nodes (13): authorizationCode, IdentityProvider, Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration() (+5 more)

### Community 148 - "Server"
Cohesion: 0.32
Nodes (3): cookieWriter, Server, session

### Community 150 - "Server"
Cohesion: 0.38
Nodes (3): Server, session, jwtExpiry()

### Community 152 - "Engine"
Cohesion: 0.33
Nodes (5): New(), autonomy, Engine, Report, ReconcileReport

### Community 154 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 929 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **49 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `net/http.Request` to `net/http.ResponseWriter`, `NewUID`, `Client`, `sync.Mutex`, `OIDCManager`, `time.Time`, `bootstrap.go`, `Bootstrap`, `Registry`, `New`, `SessionStore`, `config/config.go`?**
  _High betweenness centrality (0.017) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `net/http.Request` be split into smaller, more focused modules?**
  _Cohesion score 0.05794343113930743 - nodes in this community are weakly interconnected._
- **Why does `Resource` connect `Resource` to `net/http.Request`, `context.Context`, `NewUID`, `encoding/json.RawMessage`, `time.Time`, `bootstrap.go`, `architectureEndpoints`, `Handler`, `Engine`?**
  _High betweenness centrality (0.010) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0990990990990991 - nodes in this community are weakly interconnected._
- **Why does `vitest` connect `api.ts` to `routes/+page.svelte`, `architecture/+page.svelte`, `package.json`?**
  _High betweenness centrality (0.008) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10569105691056911 - nodes in this community are weakly interconnected._