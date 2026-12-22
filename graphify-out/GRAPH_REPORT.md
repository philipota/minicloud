# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 355 files · ~264,003 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 61 file(s) not represented in the graph (top: .example 21, .container 19, (none) 9)

## Summary
- 3273 nodes · 10652 edges · 160 communities (107 shown, 53 thin omitted)
- Extraction: 83% EXTRACTED · 17% INFERRED · 0% AMBIGUOUS · INFERRED: 1774 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `2763b422`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Server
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
- Service
- validate.py
- Resource
- test_runtime_artemis.py
- .Install
- web/src/routes/+layout.svelte
- identity/+page.svelte
- TestInstallIntegration
- Client
- Server
- Run
- OIDCManager
- encoding/json.RawMessage
- requireAPIAdminContext
- time.Time
- TestHostConfig
- TestSecurity
- MockGitHub
- TestSilo
- RoleAssignment
- Architecture.svelte
- cert_bootstrap.sh
- portal/package.json
- bootstrap.go
- arp-homelab.sh
- backup.sh
- silo_init.sh
- step_ca_init.sh
- ResourceCreateScreen.svelte
- services/+page.svelte
- quadletman/install.sh
- install.sh
- install-release.sh
- build_portal.sh
- notify_failure.sh
- restore.sh
- scan-secrets.sh
- github.com/philipota/arp-homelab/portal
- net/http.Request
- account/+page.svelte
- Icon.svelte
- TestRuntimePKI
- TestHashAndTokensAndServicePrincipal
- tsconfig.json
- graphql.go
- +layout.ts
- directoryClient
- ResourceDetailScreen.svelte
- seedOrg
- Provider
- testing.T
- PortalApi
- IdentityApplicationScreen.svelte
- Env
- argparse
- IdentityManagedIdentitiesScreen.svelte
- MiniCloudAuthClient
- github.com/philipota/arp-homelab/cloud
- graphQLSelectionDepth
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
- writeErr
- generate_secrets
- architecture.go
- clientToSvg
- PlatformSettingsScreen.svelte
- buildLayout
- .test_artemis_mqtt5_qos2_tls_wss_console_auth_and_app_owned_data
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
- .allowed
- OverviewScreen.svelte
- PlatformServicesScreen.svelte
- TestPortalAgent
- New
- newTestServer
- OrganizationProjectScreen.svelte
- ArchitectureScreen.svelte
- TestRepoHygiene
- server/session.go
- Create
- TestArchifyArchitecture
- TestPrekProject
- TestRuntimePodman
- DataTable.svelte
- ErrorState.svelte
- sync.Mutex
- net/http.Client
- .Run
- New
- NewUID
- filter.ts
- Principal
- SessionStore
- Handler
- config/config.go
- testWriter
- Server
- time.Duration
- Server
- normalizeInput
- Engine
- SystemInfo
- Allowlist
- ref_svelte
- Topbar.svelte
- cookieWriter
- cookieWriter
- TestSettingsSectionsValidationAndSecrets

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
- `New()` --calls--> `buildPortalCSP()`  [INFERRED]
  cloud/internal/server/server.go → cloud/internal/server/portal.go
- `Service` --references--> `ResourceType`  [EXTRACTED]
  portal/internal/catalog/catalog.go → cloud/internal/catalog/catalog.go
- `choose()` --calls--> `goto()`  [INFERRED]
  portal/web/src/lib/components/CommandPalette.svelte → cloud/portal/src/lib/components/Sidebar.svelte
- `pkcePair()` --calls--> `randomToken()`  [INFERRED]
  portal/internal/server/oidc.go → cloud/internal/cli/login.go

## Import Cycles
- None detected.

## Communities (160 total, 53 thin omitted)

### Community 1 - "portal_agent.py"
Cohesion: 0.10
Nodes (11): Agent, AgentError, make_handler(), _authorized(), _body_json(), do_GET(), do_POST(), _error() (+3 more)

### Community 2 - "installer.py"
Cohesion: 0.10
Nodes (26): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+18 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - "net/http.ResponseWriter"
Cohesion: 0.10
Nodes (14): renderIdentityLogin(), contentTypeFor(), isBlockedStatic(), isSPARoute(), graphQLOperationType(), writeGraphQLError(), decodeJSONBody(), readLimitedBody() (+6 more)

### Community 5 - "Store"
Cohesion: 0.24
Nodes (11): File, ListFilter, Service, ServicePatch, Store, cloneService(), NewStore(), serviceEqual() (+3 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "main"
Cohesion: 0.12
Nodes (20): Config, Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy() (+12 more)

### Community 8 - "Portal.svelte"
Cohesion: 0.10
Nodes (18): { title, description = "Écran en cours de migration." }, actions, api, app, base(), confirmState, ctrl, navigatePath() (+10 more)

### Community 10 - "ScreenHeader.svelte"
Cohesion: 0.07
Nodes (22): { open = false, title = "", onclose, children }, panel, { title = "Aucun élément", description = "", children }, { eyebrow = "", title, description = "", actionLabel = "", onaction, actionDisabled = false, children }, actions, app, canManage, createOpen (+14 more)

### Community 11 - "pathlib"
Cohesion: 0.08
Nodes (15): copy_tree(), TestBackup, make_env(), TestCutover, TestNotify, TestRestore, _ready(), _ready() (+7 more)

### Community 12 - "huma.go"
Cohesion: 0.07
Nodes (20): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, architectureOutput, directoryGroupsOutput, directoryUsersOutput, getServiceInput (+12 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.05
Nodes (48): UnitList, UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  }, status (+40 more)

### Community 14 - "Client"
Cohesion: 0.20
Nodes (7): ActionResult, Client, LogsResult, UnitStatus, listUnitsOutput, unitActionOutput, unitLogsOutput

### Community 15 - "build_env"
Cohesion: 0.05
Nodes (12): build_env(), render_env_example(), render_template(), TestPortal, curl_api(), make_cert(), run(), TestRuntimeAutheliaConfig (+4 more)

### Community 18 - "testing.T"
Cohesion: 0.24
Nodes (21): newDirectoryClient(), newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo() (+13 more)

### Community 19 - "context.Context"
Cohesion: 0.08
Nodes (16): TestAppRolesAndMappingsCRUD(), TestBackfillLocalUserGroupsMigratesLegacyGroups(), TestEffectiveGroupsNestedClaimsAndCycles(), TestUpdateUserProfileAndDeletePrincipalCleanup(), scanPrincipal(), TestIdentityTokensSettingsSecrets(), isUnique(), nowUTC() (+8 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (39): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+31 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (33): ArchEdge, ArchitectureData, ArchNode, edgeTouches(), neighborIds(), edges, activeEdges, activeView (+25 more)

### Community 22 - "NewUID"
Cohesion: 0.14
Nodes (34): Options, main(), NewLogger(), TestAuditRedactionAndFilter(), setup(), initStateDB(), Bootstrap(), dirs() (+26 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.07
Nodes (37): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+29 more)

### Community 26 - "os"
Cohesion: 0.10
Nodes (16): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+8 more)

### Community 27 - "Service"
Cohesion: 0.17
Nodes (8): Logger, redact(), key(), TestResourceStoreLifecycleAndStaleGeneration(), Deps, Manager, Service, Deps

### Community 28 - "validate.py"
Cohesion: 0.12
Nodes (5): contains_secret(), main(), parse_args(), verify_repo(), TestEndToEnd

### Community 29 - "Resource"
Cohesion: 0.09
Nodes (23): specString(), jsonDiff(), password(), zoneDomain(), notifyMaps(), notifyOutputs(), matchesResourceQuery(), testProvider (+15 more)

### Community 30 - "test_runtime_artemis.py"
Cohesion: 0.09
Nodes (17): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer, FakeRunner, TestRuntimeArtemisAutheliaOidc (+9 more)

### Community 31 - ".Install"
Cohesion: 0.10
Nodes (36): Result, cliLifecycleManager(), defaultGitHubRepo(), lifecycleFlags(), printJSON(), printStatus(), runSystemLifecycle(), CheckHealth() (+28 more)

### Community 32 - "web/src/routes/+layout.svelte"
Cohesion: 0.07
Nodes (28): { active = "overview", open = false, onnavigate, onclose }, goto(), items, { onmenu, onsearch }, title, choose(), error, filtered (+20 more)

### Community 33 - "identity/+page.svelte"
Cohesion: 0.05
Nodes (42): ActionResult, ApiError, APIErrorEnvelope, apiFetch(), apiJSON(), ApiJSONOptions, ArchLayer, CPUInfo (+34 more)

### Community 35 - "Client"
Cohesion: 0.05
Nodes (42): NewClient(), resourcePath(), mustJSONRes(), TestProviderExtendedResourcesSchemaAndClient(), configureProvider(), Provider(), TestProviderSchemaAndClientLifecycle(), applyResourceState() (+34 more)

### Community 36 - "Server"
Cohesion: 0.16
Nodes (8): New(), newRoute(), normalizeHost(), TestRoutesProxyByHostAndRemove(), TestUpdateRoutesDiffAndProxy(), Config, route, Server

### Community 37 - "Run"
Cohesion: 0.10
Nodes (27): Config, cliTestServer, recordedRequest, reviewCLIServer, LoadConfig(), TestBootstrapExposesIngressDNSConfig(), ExtractGlobals(), Run() (+19 more)

### Community 38 - "OIDCManager"
Cohesion: 0.14
Nodes (10): oidcFlow, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups(), NewOIDCVerifier() (+2 more)

### Community 39 - "encoding/json.RawMessage"
Cohesion: 0.20
Nodes (15): oidcFlowClaims, schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults() (+7 more)

### Community 40 - "requireAPIAdminContext"
Cohesion: 0.35
Nodes (4): apiRequestFromContext(), newAPIError(), requireAPIAdminContext(), emptyInput

### Community 41 - "time.Time"
Cohesion: 0.10
Nodes (15): scanToken(), boolInt(), scanOAuthClient(), scanOperation(), scanResource(), TestOperationsLocksAndAudit(), parseTS(), AuditEvent (+7 more)

### Community 46 - "RoleAssignment"
Cohesion: 0.47
Nodes (3): scanAssignments(), RoleAssignment, managedIdentityView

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
Nodes (42): AgentError, oidcClaims, tlsConfig, Manifest, architectureEffectiveExposure(), architectureEndpointProtocol(), architectureEndpoints(), architecturePort() (+34 more)

### Community 56 - "ResourceCreateScreen.svelte"
Cohesion: 0.11
Nodes (15): actions, app, canWrite, createdUid, { ctrl }, group, groups, name (+7 more)

### Community 57 - "services/+page.svelte"
Cohesion: 0.07
Nodes (27): { className = "h-4 w-full" }, startPolling(), onVisibility(), tick(), attentionCount, catalogError, categories, category (+19 more)

### Community 68 - "net/http.Request"
Cohesion: 0.09
Nodes (18): HasAllScopes(), IsKnownScope(), NormalizeScopes(), ScopeAllowed(), ScopeLabel(), splitScope(), HashOpaqueToken(), containsScope() (+10 more)

### Community 69 - "account/+page.svelte"
Cohesion: 0.10
Nodes (29): errorMessage(), getMe(), logout(), handleLogout(), initials, loggingOut, { me, onclose }, clearSession() (+21 more)

### Community 70 - "Icon.svelte"
Cohesion: 0.09
Nodes (15): MeResponse, dialogEl, {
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
  } (+7 more)

### Community 71 - "TestRuntimePKI"
Cohesion: 0.27
Nodes (3): _cert_serial(), _p12_serial(), TestRuntimePKI

### Community 72 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.21
Nodes (10): Authenticator, Chain, TokenService, TestHashAndTokensAndServicePrincipal(), VerifySecret(), AuthenticateServicePrincipal(), hashToken(), NewTokenService() (+2 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "graphql.go"
Cohesion: 0.15
Nodes (8): gqlBool(), gqlIdentity(), gqlInt(), gqlService(), gqlString(), gqlUser(), apiSessionFromContext(), Server

### Community 77 - "ResourceDetailScreen.svelte"
Cohesion: 0.10
Nodes (16): actionError, actionName, actionOpen, actionParams, actions, app, canAction, canDelete (+8 more)

### Community 78 - "seedOrg"
Cohesion: 0.10
Nodes (15): outputPort(), RoutesFromStore(), SyncLoop(), SyncOnce(), TestDirectoryBlocks(), openTest(), TestOrgHierarchyTenantScoped(), mkRes() (+7 more)

### Community 79 - "Provider"
Cohesion: 0.23
Nodes (13): mustProvider(), TestServiceCatalogHidesBackendsAndGroupsVersions(), NewNotifyProvider(), BrokerBackend, DNSBackend, DriveBackend, GitBackend, NotifyBackend (+5 more)

### Community 80 - "testing.T"
Cohesion: 0.10
Nodes (42): NewRandomToken(), PKCEChallenge(), TestValidateScope(), TestValidGroupName(), TestValidName(), TestResourceJSONContract(), checkNoExternalDetails(), hasStringClaim() (+34 more)

### Community 81 - "PortalApi"
Cohesion: 0.18
Nodes (3): ApiError, PortalApi, PortalApiOptions

### Community 82 - "IdentityApplicationScreen.svelte"
Cohesion: 0.12
Nodes (12): accessKind, accessOpen, actions, app, canManage, client, { ctrl }, groupOptions (+4 more)

### Community 83 - "Env"
Cohesion: 0.07
Nodes (77): APIClient, APIError, commandRun, Config, Env, Globals, Profile, stringListFlag (+69 more)

### Community 84 - "argparse"
Cohesion: 0.08
Nodes (14): apply_host_config(), main(), parse_args(), planned_actions(), load_env_file(), load_secrets_dir(), render_file(), render_tree() (+6 more)

### Community 85 - "IdentityManagedIdentitiesScreen.svelte"
Cohesion: 0.12
Nodes (12): accessKind, accessOpen, actions, app, assignRole, canManage, { ctrl }, groupUid (+4 more)

### Community 86 - "MiniCloudAuthClient"
Cohesion: 0.22
Nodes (6): base64Url(), createPkcePair(), MiniCloudAuthClient, MiniCloudAuthConfig, MiniCloudDiscovery, MiniCloudTokens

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
Cohesion: 0.07
Nodes (28): New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverMountsFilesAndSecretFiles(), TestDriverPortStabilityAndDistinctResources(), TestUnpackLayerExtractsAndRejectsTraversal() (+20 more)

### Community 98 - "_Mqtt5"
Cohesion: 0.28
Nodes (5): TestRuntimeArtemisCluster, cross_node(), _Mqtt5, _utf8(), _varint()

### Community 102 - "writeErr"
Cohesion: 0.11
Nodes (11): VerifyManagedIdentityKey(), HashSecret(), NewServicePrincipalSecret(), ValidGroupName(), ValidName(), validAppRole(), validMappingGroup(), validateRedirectURI() (+3 more)

### Community 103 - "generate_secrets"
Cohesion: 0.14
Nodes (6): authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), TestRenderAndSecrets

### Community 104 - "architecture.go"
Cohesion: 0.18
Nodes (11): archEdgeGeometry(), buildArchitecture(), layerRank(), healthPresentation(), unitPresentation(), ArchEdge, archEdgeSpec, ArchitectureData (+3 more)

### Community 105 - "clientToSvg"
Cohesion: 0.40
Nodes (6): clientToSvg(), onPointerDown(), onPointerMove(), onWheel(), zoomAt(), zoomCenter()

### Community 106 - "PlatformSettingsScreen.svelte"
Cohesion: 0.12
Nodes (11): actions, advancedError, advancedJson, app, canManage, { ctrl }, draft, meta (+3 more)

### Community 108 - ".test_artemis_mqtt5_qos2_tls_wss_console_auth_and_app_owned_data"
Cohesion: 0.22
Nodes (6): TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia(), make_jwt()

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
Cohesion: 0.21
Nodes (8): Plan, Registry, ResourceType, RegisterAll(), caPlan(), applyServiceMetadata(), rtFor(), serviceMetadata

### Community 121 - ".allowed"
Cohesion: 0.11
Nodes (16): ScopeAllowsAction(), ValidateScope(), Authorize(), AuthorizeWithRoles(), hasPermission(), InheritedScopes(), PermissionForAction(), scopeMatches() (+8 more)

### Community 122 - "OverviewScreen.svelte"
Cohesion: 0.20
Nodes (7): actions, app, canWrite, { ctrl }, failedOps, recentOps, recentResources

### Community 123 - "PlatformServicesScreen.svelte"
Cohesion: 0.22
Nodes (7): actions, app, categories, { ctrl }, selected, selectedEndpoint, selectedId

### Community 125 - "New"
Cohesion: 0.20
Nodes (5): New(), buildCSP(), loadErrorTemplate(), loadIndexHTML(), New()

### Community 126 - "newTestServer"
Cohesion: 0.33
Nodes (6): fakeJWT(), newTestServer(), TestProxyHealthAndLogoutInterception(), TestProxyInjectsAdminSessionAndCachesLogin(), TestProxyRequiresAutheliaHeadersAndAdminGroup(), TestProxyRestrictsSourceToInternalTLSGateway()

### Community 127 - "OrganizationProjectScreen.svelte"
Cohesion: 0.17
Nodes (9): actions, app, canDelete, canWrite, createOpen, { ctrl }, groups, newName (+1 more)

### Community 128 - "ArchitectureScreen.svelte"
Cohesion: 0.40
Nodes (4): actions, app, { ctrl }, selectedNode

### Community 130 - "server/session.go"
Cohesion: 0.24
Nodes (7): newOIDCStateStore(), randomToken(), oidcFlowState, oidcStateStore, Session, sessionStore, User

### Community 131 - "Create"
Cohesion: 0.24
Nodes (9): Create(), isBackedUpFile(), readPassphrase(), Restore(), safeJoin(), mustWrite(), TestBackupAndRestoreFullAndSelective(), RunSystem() (+1 more)

### Community 137 - "sync.Mutex"
Cohesion: 0.17
Nodes (9): identityRecorded, identityServer, newFakeOIDC(), newFakeAgent(), newMockOIDC(), fakeAgent, fakeOIDC, mockCode (+1 more)

### Community 138 - "net/http.Client"
Cohesion: 0.17
Nodes (21): lifecycleWriteArchive(), TestSystemInstallStatusUpdateRollbackProviderCLI(), installReleaseTree(), makeRelease(), TestArchiveWriteExtractChecksumAndTraversal(), TestResolveGitHubReleaseLatestFilterAndChecksum(), ArchiveName(), ChecksumFor() (+13 more)

### Community 139 - ".Run"
Cohesion: 0.16
Nodes (8): commandRunner, runReleaseCommand(), BuildRelease(), fakeRunner, OSRunner, Runner, fakeRunner, OSRunner

### Community 140 - "New"
Cohesion: 0.17
Nodes (8): authorizationCode, IdentityProvider, keyIDFor(), LoadOrCreateSigningKey(), NewIdentityProvider(), NewSessionStore(), New(), Config

### Community 141 - "NewUID"
Cohesion: 0.15
Nodes (14): TestDNSServerServesAZoneRecords(), CanonicalResourceID(), NewUID(), TestCanonicalResourceID(), TestNewUIDFormatAndUniqueness(), mustUID(), TestBackendConformanceVaultDNSNotify(), TestRuntimeBackendContractsStillWork() (+6 more)

### Community 142 - "filter.ts"
Cohesion: 0.21
Nodes (11): vitest@5.1.2, Service, ServiceDetail, filterAndSortServices(), priority(), ServiceFilterState, serviceSearchText(), ServiceStatusFilter (+3 more)

### Community 143 - "Principal"
Cohesion: 0.21
Nodes (3): Principal, bearerToken(), itoa()

### Community 144 - "SessionStore"
Cohesion: 0.27
Nodes (6): SessionStore, WebSession, NewManagedIdentityKey(), pkce(), randomB64(), sessionHash()

### Community 145 - "Handler"
Cohesion: 0.25
Nodes (6): jsonUnmarshal(), New(), NewWithOptions(), normalizeName(), Handler, Options

### Community 146 - "config/config.go"
Cohesion: 0.31
Nodes (10): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+2 more)

### Community 149 - "time.Duration"
Cohesion: 0.36
Nodes (6): newHTTPClient(), newSessionStore(), newStatusProvider(), statusProvider, StatusResult, statusSnapshot

### Community 150 - "Server"
Cohesion: 0.44
Nodes (3): Server, session, jwtExpiry()

### Community 151 - "normalizeInput"
Cohesion: 0.29
Nodes (6): SeedFile, ServiceInput, ValidationError, loadSeed(), normalizeInput(), validateURL()

### Community 152 - "Engine"
Cohesion: 0.39
Nodes (4): autonomy, Engine, Report, ReconcileReport

### Community 153 - "SystemInfo"
Cohesion: 0.33
Nodes (5): CPUInfo, DiskInfo, MemoryInfo, SystemInfo, systemOutput

### Community 154 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

### Community 156 - "Topbar.svelte"
Cohesion: 0.40
Nodes (3): menuOpen, { title, query = "", tenantName = "", subscriptions = [], subscriptionUid = "", me, onsearch, onsubscription, onlogout, onmenu }, value

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 932 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **53 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `graphql.go` to `net/http.ResponseWriter`, `Store`, `main`, `huma.go`, `Client`, `Client`, `OIDCManager`, `requireAPIAdminContext`, `bootstrap.go`, `directoryClient`, `architecture.go`, `New`, `server/session.go`, `config/config.go`, `time.Duration`, `SystemInfo`?**
  _High betweenness centrality (0.017) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0990990990990991 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `Server` to `net/http.ResponseWriter`, `context.Context`, `NewUID`, `Service`, `Server`, `OIDCManager`, `time.Time`, `bootstrap.go`, `net/http.Request`, `graphql.go`, `writeErr`, `.allowed`, `sync.Mutex`, `New`, `Principal`, `SessionStore`?**
  _High betweenness centrality (0.011) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.1014799154334038 - nodes in this community are weakly interconnected._
- **Why does `Resource` connect `Resource` to `Server`, `context.Context`, `Service`, `encoding/json.RawMessage`, `time.Time`, `bootstrap.go`, `seedOrg`, `.allowed`, `Handler`, `Engine`?**
  _High betweenness centrality (0.008) - this node is a cross-community bridge._
- **Should `ci.yml` be split into smaller, more focused modules?**
  _Cohesion score 0.043478260869565216 - nodes in this community are weakly interconnected._