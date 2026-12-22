# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 397 files · ~309,319 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 61 file(s) not represented in the graph (top: .example 21, .container 19, (none) 9)

## Summary
- 3701 nodes · 12623 edges · 153 communities (106 shown, 47 thin omitted)
- Extraction: 83% EXTRACTED · 17% INFERRED · 0% AMBIGUOUS · INFERRED: 2148 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `b0f8d877`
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
- .Run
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
- TransitKey
- os
- provider-opentofu/client.go
- validate.py
- Resource
- portal_agent.py
- .Install
- errorMessage
- api.ts
- Server
- Client
- Server
- sync.Mutex
- LoadConfig
- encoding/json.RawMessage
- filter.ts
- time.Time
- TestHostConfig
- TestSecurity
- MockGitHub
- render.py
- provider-opentofu/resources.go
- Architecture.svelte
- cert_bootstrap.sh
- portal/package.json
- go_pkg_strings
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
- VaultSet
- account/+page.svelte
- main
- svelte
- TestHashAndTokensAndServicePrincipal
- tsconfig.json
- Server
- +layout.ts
- Server
- ResourceDetailScreen.svelte
- TestSilo
- Provider
- testing.T
- PortalApi
- IdentityApplicationScreen.svelte
- Env
- newTransitTest
- IdentityManagedIdentitiesScreen.svelte
- MiniCloudAuthClient
- github.com/philipota/arp-homelab/cloud
- Topbar.svelte
- TestQuadletmanAndApps
- IdentityRolesScreen.svelte
- portal/internal/server/server.go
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
- newTestService
- clientToSvg
- PlatformSettingsScreen.svelte
- buildLayout
- .Handler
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
- volume.go
- newTestServer
- architecture.go
- ArchitectureScreen.svelte
- TestRepoHygiene
- Session
- repo
- configcrypt.go
- provider-opentofu/main.go
- Allowlist
- DataTable.svelte
- ErrorState.svelte
- TestUnpackLayerExtractsAndRejectsTraversal
- TestArchifyArchitecture
- Icon.svelte
- TestPrekProject
- RoleAssignment
- TestRuntimePodman
- scanResource
- New
- testWriter
- cookieWriter
- directoryClient
- TestRuntimePKI
- TOTPCodeAt
- commands_storage_test.go
- cookieWriter

## God Nodes (most connected - your core abstractions)
1. `Server` - 184 edges
2. `Store` - 174 edges
3. `writeJSON()` - 111 edges
4. `writeErr()` - 106 edges
5. `Server` - 76 edges
6. `Resource` - 72 edges
7. `build_env()` - 58 edges
8. `Env` - 57 edges
9. `ts()` - 49 edges
10. `NewUID()` - 47 edges

## Surprising Connections (you probably didn't know these)
- `ConfigPath()` --calls--> `getenv()`  [INFERRED]
  cloud/internal/cli/config.go → portal/internal/config/config.go
- `TestProxyHealthAndConfig()` --calls--> `LoadConfig()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → cloud/internal/bootstrap/bootstrap.go
- `TestLoadConfigDefaultsAndValidation()` --calls--> `LoadConfig()`  [INFERRED]
  portal/internal/lldapproxy/proxy_test.go → cloud/internal/bootstrap/bootstrap.go
- `Service` --references--> `ResourceType`  [EXTRACTED]
  portal/internal/catalog/catalog.go → cloud/internal/catalog/catalog.go
- `choose()` --calls--> `goto()`  [INFERRED]
  portal/web/src/lib/components/CommandPalette.svelte → cloud/portal/src/lib/components/Sidebar.svelte

## Import Cycles
- None detected.

## Communities (153 total, 47 thin omitted)

### Community 0 - "net/http.Request"
Cohesion: 0.05
Nodes (62): Principal, HasAllScopes(), IsKnownScope(), NormalizeScopes(), ScopeAllowed(), ScopeAllowsAction(), ScopeLabel(), splitScope() (+54 more)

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
Cohesion: 0.15
Nodes (5): graphQLOperationType(), writeGraphQLError(), Server, writeJSON(), csrfMatches()

### Community 5 - "Store"
Cohesion: 0.17
Nodes (17): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+9 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - ".Run"
Cohesion: 0.21
Nodes (6): commandRunner, fakeRunner, OSRunner, Runner, fakeRunner, OSRunner

### Community 8 - "Portal.svelte"
Cohesion: 0.09
Nodes (20): { title, description = "Écran en cours de migration." }, { active = "overview", open = false, onnavigate, onclose }, items, actions, api, app, base(), confirmState (+12 more)

### Community 10 - "ScreenHeader.svelte"
Cohesion: 0.06
Nodes (25): { open = false, title = "", onclose, children }, panel, { title = "Aucun élément", description = "", children }, { eyebrow = "", title, description = "", actionLabel = "", onaction, actionDisabled = false, children }, actions, app, canManage, createOpen (+17 more)

### Community 11 - "pathlib"
Cohesion: 0.08
Nodes (15): TestBackup, make_env(), TestCutover, TestNotify, TestRestore, _ready(), _ready(), _free_port() (+7 more)

### Community 12 - "huma.go"
Cohesion: 0.07
Nodes (29): ActionResult, LogsResult, apiCodeForStatus(), apiRequestFromContext(), apiSessionFromContext(), newAPIError(), newHumaError(), requireAPIAdminContext() (+21 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.08
Nodes (26): StatusSnapshot, SystemInfo, { className = "h-4 w-full" }, startPolling(), onVisibility(), tick(), allClear, attention (+18 more)

### Community 14 - "Client"
Cohesion: 0.15
Nodes (9): Client, CPUInfo, DiskInfo, MemoryInfo, SystemInfo, UnitStatus, New(), listUnitsOutput (+1 more)

### Community 15 - "build_env"
Cohesion: 0.04
Nodes (11): build_env(), render_template(), generate_secrets(), TestFoundation, TestPortal, TestRenderAndSecrets, TestRuntimeAutheliaConfig, TestRuntimeCaddy (+3 more)

### Community 18 - "testing.T"
Cohesion: 0.26
Nodes (20): newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo(), mustDoClient() (+12 more)

### Community 19 - "context.Context"
Cohesion: 0.05
Nodes (37): AuthenticateServicePrincipal(), TestAppRolesAndMappingsCRUD(), TestBackfillLocalUserGroupsMigratesLegacyGroups(), TestDirectoryBlocks(), TestEffectiveGroupsNestedClaimsAndCycles(), TestUpdateUserProfileAndDeletePrincipalCleanup(), scanPrincipal(), TestIdentityTokensSettingsSecrets() (+29 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchNode, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "NewUID"
Cohesion: 0.06
Nodes (56): Logger, Plan, Registry, ResourceType, main(), NewLogger(), redact(), TestAuditRedactionAndFilter() (+48 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.07
Nodes (37): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+29 more)

### Community 25 - "TransitKey"
Cohesion: 0.11
Nodes (22): scanTransitKey(), aeadForKeyType(), deriveEncryptionMaterial(), deriveWrapKey(), keyFingerprint(), keyFingerprintFromSealed(), keySize(), newKeyMaterial() (+14 more)

### Community 26 - "os"
Cohesion: 0.07
Nodes (18): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+10 more)

### Community 27 - "provider-opentofu/client.go"
Cohesion: 0.14
Nodes (14): NewClient(), resourcePath(), mustJSONRes(), TestProviderExtendedResourcesSchemaAndClient(), TestProviderSchemaAndClientLifecycle(), APIError, Application, ApplicationCreated (+6 more)

### Community 28 - "validate.py"
Cohesion: 0.12
Nodes (5): contains_secret(), main(), parse_args(), verify_repo(), TestEndToEnd

### Community 29 - "Resource"
Cohesion: 0.09
Nodes (23): specString(), jsonDiff(), password(), zoneDomain(), notifyMaps(), notifyOutputs(), TestSecretsCryptoAndIsolation(), matchesResourceQuery() (+15 more)

### Community 30 - "portal_agent.py"
Cohesion: 0.10
Nodes (9): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer, FakeRunner, TestPortalAgent (+1 more)

### Community 31 - ".Install"
Cohesion: 0.06
Nodes (76): cliLifecycleManager(), defaultGitHubRepo(), lifecycleFlags(), printJSON(), printStatus(), runSystemLifecycle(), lifecycleWriteArchive(), TestSystemInstallStatusUpdateRollbackProviderCLI() (+68 more)

### Community 32 - "errorMessage"
Cohesion: 0.18
Nodes (11): goto(), choose(), error, filtered, inputEl, loading, onkeydown(), { open = false, onclose } (+3 more)

### Community 33 - "api.ts"
Cohesion: 0.06
Nodes (43): ActionResult, ApiError, APIErrorEnvelope, apiFetch(), apiJSON(), ApiJSONOptions, ArchitectureData, ArchLayer (+35 more)

### Community 34 - "Server"
Cohesion: 0.38
Nodes (3): Server, session, jwtExpiry()

### Community 35 - "Client"
Cohesion: 0.10
Nodes (7): ApplicationRole, ApplicationRoleMapping, Client, Group, ResourceGroup, RoleAssignment, RoleDef

### Community 36 - "Server"
Cohesion: 0.29
Nodes (7): New(), newRoute(), TestRoutesProxyByHostAndRemove(), TestUpdateRoutesCertRetryAndRemoval(), TestUpdateRoutesDiffAndProxy(), route, Server

### Community 37 - "sync.Mutex"
Cohesion: 0.07
Nodes (30): cliTestServer, identityRecorded, identityServer, mfaRecorded, recordedRequest, reviewCLIServer, transitRecorded, vaultRecorded (+22 more)

### Community 38 - "LoadConfig"
Cohesion: 0.14
Nodes (12): Config, LoadConfig(), TestBootstrapExposesIngressDNSConfig(), netListen(), TestLoopbackLoginFlowAndLogout(), tsURL(), newTestServer(), TestProxyCachesHawtioLoginAndInterceptsAuthRoutes() (+4 more)

### Community 39 - "encoding/json.RawMessage"
Cohesion: 0.10
Nodes (25): oidcFlow, oidcFlowClaims, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups() (+17 more)

### Community 40 - "filter.ts"
Cohesion: 0.21
Nodes (11): vitest@5.1.2, Service, ServiceDetail, filterAndSortServices(), priority(), ServiceFilterState, serviceSearchText(), ServiceStatusFilter (+3 more)

### Community 41 - "time.Time"
Cohesion: 0.13
Nodes (13): ConsumeRecoveryHash(), GenerateRecoveryCodes(), HashRecoveryCode(), normalizeRecoveryCode(), TestRecoveryCodesAreOneUseHashes(), VerifyTOTP(), secretRef(), AuditEvent (+5 more)

### Community 45 - "render.py"
Cohesion: 0.08
Nodes (15): apply_host_config(), main(), parse_args(), planned_actions(), copy_tree(), load_env_file(), load_secrets_dir(), render_file() (+7 more)

### Community 46 - "provider-opentofu/resources.go"
Cohesion: 0.17
Nodes (22): Provider(), applyResourceState(), dataSourceTenant(), importApplicationRoleMappingState(), importApplicationRoleState(), resourceApplication(), resourceApplicationRole(), resourceApplicationRoleMapping() (+14 more)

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

### Community 51 - "go_pkg_strings"
Cohesion: 0.05
Nodes (34): AgentError, oidcClaims, tlsConfig, Manifest, architectureEffectiveExposure(), architectureEndpointProtocol(), architectureEndpoints(), architecturePort() (+26 more)

### Community 56 - "ResourceCreateScreen.svelte"
Cohesion: 0.11
Nodes (15): actions, app, canWrite, createdUid, { ctrl }, group, groups, name (+7 more)

### Community 57 - "services/+page.svelte"
Cohesion: 0.05
Nodes (50): UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  }, status, unitIcon (+42 more)

### Community 68 - "VaultSet"
Cohesion: 0.18
Nodes (12): scanVaultSet(), deriveSetKey(), keyFingerprint(), normalizeEntries(), nowUTC(), setAAD(), validateName(), versionRecord() (+4 more)

### Community 69 - "account/+page.svelte"
Cohesion: 0.07
Nodes (36): getMe(), logout(), handleLogout(), initials, loggingOut, { me, onclose }, { onmenu, onsearch }, title (+28 more)

### Community 70 - "main"
Cohesion: 0.13
Nodes (19): Config, Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy() (+11 more)

### Community 71 - "svelte"
Cohesion: 0.17
Nodes (6): { open = false, title = "Confirmer", message = "", confirmLabel = "Supprimer", onconfirm, oncancel }, panel, MeResponse, { message, title = "Indisponible", onretry }, error, status

### Community 72 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.12
Nodes (14): Authenticator, Chain, TokenService, TestHashAndTokensAndServicePrincipal(), bearerToken(), hashToken(), NewTokenService(), principalFromToken() (+6 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "Server"
Cohesion: 0.13
Nodes (7): gqlBool(), gqlInt(), gqlService(), gqlString(), graphQLQueryDepth(), graphQLSelectionDepth(), graphQLRequest

### Community 77 - "ResourceDetailScreen.svelte"
Cohesion: 0.10
Nodes (16): actionError, actionName, actionOpen, actionParams, actions, app, canAction, canDelete (+8 more)

### Community 79 - "Provider"
Cohesion: 0.23
Nodes (13): mustProvider(), TestServiceCatalogHidesBackendsAndGroupsVersions(), NewNotifyProvider(), BrokerBackend, DNSBackend, DriveBackend, GitBackend, NotifyBackend (+5 more)

### Community 80 - "testing.T"
Cohesion: 0.08
Nodes (54): NewRandomToken(), PKCEChallenge(), TestOutputJSONTableTSV(), TestNewUIDFormatAndUniqueness(), TestValidateScope(), TestValidGroupName(), TestValidName(), TestResourceJSONContract() (+46 more)

### Community 81 - "PortalApi"
Cohesion: 0.16
Nodes (3): ApiError, PortalApi, PortalApiOptions

### Community 82 - "IdentityApplicationScreen.svelte"
Cohesion: 0.12
Nodes (12): accessKind, accessOpen, actions, app, canManage, client, { ctrl }, groupOptions (+4 more)

### Community 83 - "Env"
Cohesion: 0.07
Nodes (94): APIClient, APIError, commandRun, Config, Env, Globals, Profile, stringListFlag (+86 more)

### Community 84 - "newTransitTest"
Cohesion: 0.33
Nodes (5): NewService(), newTransitTest(), TestTransitDerivedAndConvergentEncryption(), TestTransitInvalidInputsAndVersionConflict(), TestTransitKeyLifecycleEncryptDecryptAADAndRotation()

### Community 85 - "IdentityManagedIdentitiesScreen.svelte"
Cohesion: 0.12
Nodes (12): accessKind, accessOpen, actions, app, assignRole, canManage, { ctrl }, groupUid (+4 more)

### Community 86 - "MiniCloudAuthClient"
Cohesion: 0.22
Nodes (6): base64Url(), createPkcePair(), MiniCloudAuthClient, MiniCloudAuthConfig, MiniCloudDiscovery, MiniCloudTokens

### Community 88 - "Topbar.svelte"
Cohesion: 0.40
Nodes (3): menuOpen, { title, query = "", tenantName = "", subscriptions = [], subscriptionUid = "", me, onsearch, onsubscription, onlogout, onmenu }, value

### Community 90 - "IdentityRolesScreen.svelte"
Cohesion: 0.12
Nodes (11): actions, app, assign, assignOpen, canManage, { ctrl }, roleDraft, roleOpen (+3 more)

### Community 91 - "portal/internal/server/server.go"
Cohesion: 0.13
Nodes (7): decodeJSONBody(), parseIfMatch(), readLimitedBody(), apiEnvelopeError, apiErrorBody, apiErrorEnvelope, statusRecorder

### Community 92 - "buildCloudProjects"
Cohesion: 0.50
Nodes (4): buildCloudProjects(), cloudFlow, cloudProjects, resourceZone()

### Community 94 - "portal/tsconfig.json"
Cohesion: 0.29
Nodes (6): compilerOptions, paths, contentMappers, extends, include, $app/tsconfig

### Community 97 - "fakeRuntime"
Cohesion: 0.07
Nodes (26): New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverMountsFilesAndSecretFiles(), TestDriverPortStabilityAndDistinctResources(), writeFileMode() (+18 more)

### Community 98 - "_Mqtt5"
Cohesion: 0.13
Nodes (11): TestRuntimeArtemisCluster, cross_node(), _Mqtt5, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+3 more)

### Community 102 - "newACMEConfig"
Cohesion: 0.17
Nodes (6): newACMEConfig(), TestACMESetupInitializesIssuer(), certmagicRuntime, certManager, Config, fakeCertManager

### Community 103 - "test_runtime_artemis_authelia_oidc.py"
Cohesion: 0.11
Nodes (17): render_env_example(), authelia_password_hash(), _b64_authelia(), main(), parse_args(), TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert() (+9 more)

### Community 104 - "newTestService"
Cohesion: 0.50
Nodes (4): NewService(), newTestService(), TestVaultAADBindingTenantIsolationAndValidation(), TestVaultSetCRUDRevealHistoryAndRotation()

### Community 105 - "clientToSvg"
Cohesion: 0.40
Nodes (6): clientToSvg(), onPointerDown(), onPointerMove(), onWheel(), zoomAt(), zoomCenter()

### Community 106 - "PlatformSettingsScreen.svelte"
Cohesion: 0.12
Nodes (11): actions, advancedError, advancedJson, app, canManage, { ctrl }, draft, meta (+3 more)

### Community 108 - ".Handler"
Cohesion: 0.24
Nodes (7): Options, Result, Bootstrap(), dirs(), TestBootstrapAndFirstRunSetup(), post(), TestFoundationEndToEnd()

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
Cohesion: 0.12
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
Cohesion: 0.10
Nodes (15): authorizationCode, IdentityProvider, SessionStore, WebSession, keyIDFor(), LoadOrCreateSigningKey(), NewIdentityProvider(), NewManagedIdentityKey() (+7 more)

### Community 125 - "volume.go"
Cohesion: 0.12
Nodes (37): runStorage(), writeLocalJSON(), atomicWrite(), Check(), countObjectFiles(), deriveKey(), ExportPath(), GC() (+29 more)

### Community 126 - "newTestServer"
Cohesion: 0.33
Nodes (6): fakeJWT(), newTestServer(), TestProxyHealthAndLogoutInterception(), TestProxyInjectsAdminSessionAndCachesLogin(), TestProxyRequiresAutheliaHeadersAndAdminGroup(), TestProxyRestrictsSourceToInternalTLSGateway()

### Community 127 - "architecture.go"
Cohesion: 0.18
Nodes (11): archEdgeGeometry(), buildArchitecture(), layerRank(), healthPresentation(), unitPresentation(), ArchEdge, archEdgeSpec, ArchitectureData (+3 more)

### Community 128 - "ArchitectureScreen.svelte"
Cohesion: 0.40
Nodes (4): actions, app, { ctrl }, selectedNode

### Community 130 - "Session"
Cohesion: 0.16
Nodes (9): gqlIdentity(), gqlUser(), newOIDCStateStore(), randomToken(), oidcFlowState, oidcStateStore, Session, sessionStore (+1 more)

### Community 131 - "repo"
Cohesion: 0.09
Nodes (45): PruneOptions, PruneReport, repo, RepoConfig, Snapshot, SnapshotFile, SnapshotSummary, stateSource (+37 more)

### Community 132 - "configcrypt.go"
Cohesion: 0.14
Nodes (36): readConfigPassFile(), runConfigCrypto(), writeConfigOutput(), decodeMetaLine(), Decrypt(), decryptDataKey(), decryptDotenv(), decryptJSON() (+28 more)

### Community 134 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

### Community 137 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.67
Nodes (3): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile()

### Community 139 - "Icon.svelte"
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

### Community 141 - "RoleAssignment"
Cohesion: 0.47
Nodes (3): scanAssignments(), RoleAssignment, managedIdentityView

### Community 145 - "scanResource"
Cohesion: 0.20
Nodes (8): TestDynamicPublicHostResolution(), jsonUnmarshal(), New(), NewWithOptions(), normalizeName(), TestDNSServerServesAZoneRecords(), Handler, Options

### Community 146 - "New"
Cohesion: 0.10
Nodes (25): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+17 more)

### Community 149 - "directoryClient"
Cohesion: 0.29
Nodes (5): directoryClient, DirectoryGroup, DirectoryGroupRef, DirectoryMember, DirectoryUser

### Community 150 - "TestRuntimePKI"
Cohesion: 0.27
Nodes (3): _cert_serial(), _p12_serial(), TestRuntimePKI

### Community 151 - "TOTPCodeAt"
Cohesion: 0.29
Nodes (7): GenerateTOTPSecret(), hotp(), TestTOTPRFC6238AndAntiReplayStep(), TOTPCodeAt(), TOTPURI(), TestTOTPEnrollmentVerifyRecoveryRotateAndDisable(), totpCodeForTest()

### Community 152 - "commands_storage_test.go"
Cohesion: 0.80
Nodes (4): runCLITest(), TestConfigCryptoCommandsEndToEnd(), TestStorageCommandsEndToEnd(), writeCLITestFile()

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 961 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **47 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `net/http.Request` to `net/http.ResponseWriter`, `context.Context`, `NewUID`, `sync.Mutex`, `encoding/json.RawMessage`, `time.Time`, `go_pkg_strings`, `.Handler`, `IdentityProvider`?**
  _High betweenness centrality (0.014) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `net/http.Request` be split into smaller, more focused modules?**
  _Cohesion score 0.05007153075822604 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `net/http.ResponseWriter` to `net/http.Request`, `Store`, `huma.go`, `Client`, `encoding/json.RawMessage`, `main`, `Server`, `portal/internal/server/server.go`, `architecture.go`, `Session`, `net/http.Header`, `New`, `directoryClient`?**
  _High betweenness centrality (0.011) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0990990990990991 - nodes in this community are weakly interconnected._
- **Why does `Store` connect `context.Context` to `NewUID`, `TransitKey`, `Resource`, `encoding/json.RawMessage`, `time.Time`, `go_pkg_strings`, `VaultSet`, `TestHashAndTokensAndServicePrincipal`, `testing.T`, `newTransitTest`, `newTestService`, `RoleAssignment`, `scanResource`?**
  _High betweenness centrality (0.008) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10569105691056911 - nodes in this community are weakly interconnected._