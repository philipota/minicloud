# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 365 files · ~274,957 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 61 file(s) not represented in the graph (top: .example 21, .container 19, (none) 9)

## Summary
- 3401 nodes · 11187 edges · 154 communities (103 shown, 51 thin omitted)
- Extraction: 83% EXTRACTED · 17% INFERRED · 0% AMBIGUOUS · INFERRED: 1875 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `d5e70c34`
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
- setup
- hooks
- package.json
- TestFoundation
- os
- Service
- validate.py
- Resource
- test_runtime_artemis.py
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
- VaultSet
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
- newACMEConfig
- secrets_init.py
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
- VaultScreen.svelte
- OrganizationProjectsScreen.svelte
- OverviewScreen.svelte
- PlatformServicesScreen.svelte
- IdentityProvider
- New
- newTestServer
- .architectureData
- ArchitectureScreen.svelte
- TestRepoHygiene
- Session
- architecture_handlers.go
- TestArchifyArchitecture
- TestPrekProject
- TestRuntimePodman
- DataTable.svelte
- ErrorState.svelte
- .test_artemis_mqtt5_qos2_tls_wss_console_auth_and_app_owned_data
- time.Duration
- .Run
- New
- TestPortalAgent
- mockOIDC
- ValidationError
- SessionStore
- Handler
- config/config.go
- testWriter
- Server
- cookieWriter
- Server
- Allowlist
- ref_svelte
- cookieWriter

## God Nodes (most connected - your core abstractions)
1. `Store` - 157 edges
2. `Server` - 155 edges
3. `writeJSON()` - 98 edges
4. `writeErr()` - 94 edges
5. `Server` - 76 edges
6. `Resource` - 72 edges
7. `build_env()` - 58 edges
8. `Env` - 51 edges
9. `NewUID()` - 46 edges
10. `ts()` - 45 edges

## Surprising Connections (you probably didn't know these)
- `TestProxyHealthAndConfig()` --calls--> `LoadConfig()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → cloud/internal/bootstrap/bootstrap.go
- `ConfigPath()` --calls--> `getenv()`  [INFERRED]
  cloud/internal/cli/config.go → portal/internal/config/config.go
- `TestLoadConfigDefaultsAndValidation()` --calls--> `LoadConfig()`  [INFERRED]
  portal/internal/lldapproxy/proxy_test.go → cloud/internal/bootstrap/bootstrap.go
- `choose()` --calls--> `goto()`  [INFERRED]
  portal/web/src/lib/components/CommandPalette.svelte → cloud/portal/src/lib/components/Sidebar.svelte
- `Service` --references--> `ResourceType`  [EXTRACTED]
  portal/internal/catalog/catalog.go → cloud/internal/catalog/catalog.go

## Import Cycles
- None detected.

## Communities (154 total, 51 thin omitted)

### Community 0 - "net/http.Request"
Cohesion: 0.06
Nodes (52): Principal, IsKnownScope(), NewRandomToken(), NormalizeScopes(), ScopeAllowed(), splitScope(), VerifyManagedIdentityKey(), HashSecret() (+44 more)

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
Cohesion: 0.12
Nodes (12): randomToken(), contentTypeFor(), isBlockedStatic(), isSPARoute(), graphQLOperationType(), writeGraphQLError(), pkcePair(), Server (+4 more)

### Community 5 - "Store"
Cohesion: 0.18
Nodes (16): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, cloneService() (+8 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "main"
Cohesion: 0.21
Nodes (12): Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy(), ensurePort() (+4 more)

### Community 8 - "Portal.svelte"
Cohesion: 0.07
Nodes (27): { title, description = "Écran en cours de migration." }, { active = "overview", open = false, onnavigate, onclose }, items, menuOpen, { title, query = "", tenantName = "", subscriptions = [], subscriptionUid = "", me, onsearch, onsubscription, onlogout, onmenu }, value, actions, api (+19 more)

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
Cohesion: 0.05
Nodes (12): build_env(), render_env_example(), render_template(), TestPortal, curl_api(), make_cert(), run(), TestRuntimeAutheliaConfig (+4 more)

### Community 18 - "testing.T"
Cohesion: 0.24
Nodes (21): newDirectoryClient(), newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo() (+13 more)

### Community 19 - "context.Context"
Cohesion: 0.06
Nodes (22): AuthenticateServicePrincipal(), TestAppRolesAndMappingsCRUD(), TestBackfillLocalUserGroupsMigratesLegacyGroups(), TestEffectiveGroupsNestedClaimsAndCycles(), TestUpdateUserProfileAndDeletePrincipalCleanup(), scanPrincipal(), TestIdentityTokensSettingsSecrets(), boolInt() (+14 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchNode, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "setup"
Cohesion: 0.09
Nodes (45): Logger, Registry, ResourceType, main(), NewLogger(), TestAuditRedactionAndFilter(), setup(), NewTokenService() (+37 more)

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
Cohesion: 0.12
Nodes (9): redact(), scanToken(), scanOperation(), scanResource(), TestResourceStoreLifecycleAndStaleGeneration(), Report, ReconcileReport, Service (+1 more)

### Community 28 - "validate.py"
Cohesion: 0.12
Nodes (5): contains_secret(), main(), parse_args(), verify_repo(), TestEndToEnd

### Community 29 - "Resource"
Cohesion: 0.09
Nodes (25): Plan, specString(), jsonDiff(), password(), caPlan(), zoneDomain(), notifyMaps(), notifyOutputs() (+17 more)

### Community 30 - "test_runtime_artemis.py"
Cohesion: 0.09
Nodes (17): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer, FakeRunner, TestRuntimeArtemisAutheliaOidc (+9 more)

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
Nodes (8): New(), newRoute(), normalizeHost(), TestRoutesProxyByHostAndRemove(), TestUpdateRoutesCertRetryAndRemoval(), TestUpdateRoutesDiffAndProxy(), route, Server

### Community 37 - "sync.Mutex"
Cohesion: 0.10
Nodes (22): cliTestServer, identityRecorded, identityServer, recordedRequest, reviewCLIServer, vaultRecorded, cliEnvForServer(), newCLITestServer() (+14 more)

### Community 38 - "OIDCManager"
Cohesion: 0.15
Nodes (9): oidcFlow, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups(), NewOIDCVerifier() (+1 more)

### Community 39 - "encoding/json.RawMessage"
Cohesion: 0.20
Nodes (16): oidcFlowClaims, schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults() (+8 more)

### Community 40 - "requireAPIAdminContext"
Cohesion: 0.21
Nodes (7): gqlIdentity(), gqlUser(), apiRequestFromContext(), apiSessionFromContext(), newAPIError(), requireAPIAdminContext(), emptyInput

### Community 41 - "time.Time"
Cohesion: 0.07
Nodes (31): CanonicalResourceID(), NewUID(), TestCanonicalResourceID(), TestContainerAppSecretsEnvAndFileMounts(), TestKeyVaultUpdatePropagatesToContainerApp(), TestProvidersCatalogSpecsSecretsAndPlan(), TestServiceVerticalsCatalogAndDNS(), TestResourceLifecycleLocksReplaceAndStale() (+23 more)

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
Nodes (34): AgentError, oidcClaims, tlsConfig, Manifest, HasAllScopes(), ScopeAllowsAction(), ScopeLabel(), platformServices() (+26 more)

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

### Community 68 - "VaultSet"
Cohesion: 0.15
Nodes (16): scanVaultSet(), deriveSetKey(), keyFingerprint(), NewService(), normalizeEntries(), nowUTC(), setAAD(), newTestService() (+8 more)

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
Cohesion: 0.18
Nodes (9): Authenticator, Chain, TokenService, TestHashAndTokensAndServicePrincipal(), VerifySecret(), bearerToken(), hashToken(), principalFromToken() (+1 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "graphql.go"
Cohesion: 0.22
Nodes (4): gqlBool(), gqlInt(), gqlService(), gqlString()

### Community 76 - "directoryClient"
Cohesion: 0.29
Nodes (5): directoryClient, DirectoryGroup, DirectoryGroupRef, DirectoryMember, DirectoryUser

### Community 77 - "ResourceDetailScreen.svelte"
Cohesion: 0.10
Nodes (16): actionError, actionName, actionOpen, actionParams, actions, app, canAction, canDelete (+8 more)

### Community 78 - "RoutesFromStore"
Cohesion: 0.40
Nodes (5): outputPort(), RoutesFromStore(), SyncLoop(), SyncOnce(), TestRoutesFromStoreOnlyPublicHostResourcesWithPorts()

### Community 79 - "Provider"
Cohesion: 0.23
Nodes (13): mustProvider(), TestServiceCatalogHidesBackendsAndGroupsVersions(), NewNotifyProvider(), BrokerBackend, DNSBackend, DriveBackend, GitBackend, NotifyBackend (+5 more)

### Community 80 - "testing.T"
Cohesion: 0.09
Nodes (48): PKCEChallenge(), TestOutputJSONTableTSV(), TestNewUIDFormatAndUniqueness(), TestValidateScope(), TestValidGroupName(), TestValidName(), TestResourceJSONContract(), mustUID() (+40 more)

### Community 81 - "PortalApi"
Cohesion: 0.17
Nodes (3): ApiError, PortalApi, PortalApiOptions

### Community 82 - "IdentityApplicationScreen.svelte"
Cohesion: 0.12
Nodes (12): accessKind, accessOpen, actions, app, canManage, client, { ctrl }, groupOptions (+4 more)

### Community 83 - "Env"
Cohesion: 0.07
Nodes (85): APIClient, APIError, commandRun, Config, Env, Globals, Profile, stringListFlag (+77 more)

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
Cohesion: 0.06
Nodes (30): mustWrite(), New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverMountsFilesAndSecretFiles(), TestDriverPortStabilityAndDistinctResources() (+22 more)

### Community 98 - "_Mqtt5"
Cohesion: 0.28
Nodes (5): TestRuntimeArtemisCluster, cross_node(), _Mqtt5, _utf8(), _varint()

### Community 102 - "newACMEConfig"
Cohesion: 0.17
Nodes (6): newACMEConfig(), TestACMESetupInitializesIssuer(), certmagicRuntime, certManager, Config, fakeCertManager

### Community 103 - "secrets_init.py"
Cohesion: 0.14
Nodes (6): authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), TestRenderAndSecrets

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
Cohesion: 0.12
Nodes (15): Config, Options, Result, Bootstrap(), dirs(), LoadConfig(), TestBootstrapAndFirstRunSetup(), TestBootstrapExposesIngressDNSConfig() (+7 more)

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

### Community 120 - "VaultScreen.svelte"
Cohesion: 0.08
Nodes (23): actions, app, canReveal, canWrite, createEntries, createName, createOpen, createSet() (+15 more)

### Community 121 - "OrganizationProjectsScreen.svelte"
Cohesion: 0.20
Nodes (6): actions, app, canManage, createOpen, { ctrl }, newName

### Community 122 - "OverviewScreen.svelte"
Cohesion: 0.20
Nodes (7): actions, app, canWrite, { ctrl }, failedOps, recentOps, recentResources

### Community 123 - "PlatformServicesScreen.svelte"
Cohesion: 0.22
Nodes (7): actions, app, categories, { ctrl }, selected, selectedEndpoint, selectedId

### Community 124 - "IdentityProvider"
Cohesion: 0.23
Nodes (5): authorizationCode, IdentityProvider, NewManagedIdentityKey(), pkce(), randomB64()

### Community 125 - "New"
Cohesion: 0.14
Nodes (9): New(), buildCSP(), loadErrorTemplate(), loadIndexHTML(), New(), newOIDCStateStore(), newSessionStore(), oidcFlowState (+1 more)

### Community 126 - "newTestServer"
Cohesion: 0.29
Nodes (7): fakeJWT(), newTestServer(), TestProxyHealthAndLogoutInterception(), TestProxyInjectsAdminSessionAndCachesLogin(), TestProxyRequiresAutheliaHeadersAndAdminGroup(), TestProxyRestrictsSourceToInternalTLSGateway(), New()

### Community 127 - ".architectureData"
Cohesion: 0.33
Nodes (4): UnitStatus, healthPresentation(), unitPresentation(), listUnitsOutput

### Community 128 - "ArchitectureScreen.svelte"
Cohesion: 0.40
Nodes (4): actions, app, { ctrl }, selectedNode

### Community 130 - "Session"
Cohesion: 0.36
Nodes (4): randomToken(), Session, sessionStore, User

### Community 131 - "architecture_handlers.go"
Cohesion: 0.25
Nodes (14): architectureDependencies(), architectureEffectiveExposure(), architectureEndpointProtocol(), architectureEndpoints(), architectureNodeID(), architecturePort(), architectureRelativePath(), architectureSpecMap() (+6 more)

### Community 137 - ".test_artemis_mqtt5_qos2_tls_wss_console_auth_and_app_owned_data"
Cohesion: 0.22
Nodes (6): TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia(), make_jwt()

### Community 138 - "time.Duration"
Cohesion: 0.36
Nodes (6): newHTTPClient(), newOIDCManager(), newStatusProvider(), statusProvider, StatusResult, statusSnapshot

### Community 139 - ".Run"
Cohesion: 0.20
Nodes (6): commandRunner, fakeRunner, OSRunner, Runner, fakeRunner, OSRunner

### Community 140 - "New"
Cohesion: 0.25
Nodes (7): keyIDFor(), LoadOrCreateSigningKey(), NewIdentityProvider(), NewSessionStore(), buildPortalCSP(), New(), Config

### Community 142 - "mockOIDC"
Cohesion: 0.40
Nodes (4): cloneValues(), newMockOIDC(), mockCode, mockOIDC

### Community 144 - "SessionStore"
Cohesion: 0.52
Nodes (3): SessionStore, WebSession, sessionHash()

### Community 145 - "Handler"
Cohesion: 0.22
Nodes (8): TestDynamicPublicHostResolution(), jsonUnmarshal(), New(), NewWithOptions(), normalizeName(), TestDNSServerServesAZoneRecords(), Handler, Options

### Community 146 - "config/config.go"
Cohesion: 0.31
Nodes (10): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+2 more)

### Community 150 - "Server"
Cohesion: 0.28
Nodes (5): Config, Server, session, jwtExpiry(), New()

### Community 154 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 950 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **51 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Store` connect `context.Context` to `setup`, `Service`, `Resource`, `sync.Mutex`, `encoding/json.RawMessage`, `time.Time`, `bootstrap.go`, `VaultSet`, `TestHashAndTokensAndServicePrincipal`, `RoutesFromStore`, `Handler`?**
  _High betweenness centrality (0.009) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `net/http.Request` be split into smaller, more focused modules?**
  _Cohesion score 0.06004204481361842 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `net/http.Request` to `net/http.ResponseWriter`, `context.Context`, `setup`, `sync.Mutex`, `OIDCManager`, `time.Time`, `bootstrap.go`, `Bootstrap`, `IdentityProvider`, `New`, `SessionStore`?**
  _High betweenness centrality (0.009) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0990990990990991 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `net/http.ResponseWriter` to `Store`, `huma.go`, `Client`, `OIDCManager`, `requireAPIAdminContext`, `bootstrap.go`, `graphql.go`, `directoryClient`, `New`, `.architectureData`, `Session`, `time.Duration`, `config/config.go`, `Server`?**
  _High betweenness centrality (0.008) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.1014799154334038 - nodes in this community are weakly interconnected._