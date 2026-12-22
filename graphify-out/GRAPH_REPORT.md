# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 381 files · ~288,707 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 61 file(s) not represented in the graph (top: .example 21, .container 19, (none) 9)

## Summary
- 3528 nodes · 11814 edges · 151 communities (104 shown, 47 thin omitted)
- Extraction: 83% EXTRACTED · 17% INFERRED · 0% AMBIGUOUS · INFERRED: 1999 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `dae8ca43`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- .routes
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
- TestFoundation
- os
- .Record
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
- OIDCManager
- encoding/json.RawMessage
- .test_artemis_mqtt5_qos2_tls_wss_console_auth_and_app_owned_data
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
- OrganizationProjectScreen.svelte
- TestHashAndTokensAndServicePrincipal
- tsconfig.json
- Server
- +layout.ts
- Server
- ResourceDetailScreen.svelte
- fakeRuntime
- Provider
- testing.T
- PortalApi
- IdentityApplicationScreen.svelte
- Env
- .test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth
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
- subprocess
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
- TestInstallIntegration
- newTestServer
- architecture.go
- ArchitectureScreen.svelte
- TestRepoHygiene
- Session
- repo
- TestSilo
- mockOIDC
- Allowlist
- DataTable.svelte
- ErrorState.svelte
- net/http.Request
- LoadConfig
- TestArchifyArchitecture
- Server
- .allowed
- TestPrekProject
- filter.ts
- net/http.ResponseWriter
- Handler
- New
- testWriter
- cookieWriter
- TestMFATOTPEnrollmentLoginReplayPasswordInvalidationAndReset
- Topbar.svelte

## God Nodes (most connected - your core abstractions)
1. `Server` - 174 edges
2. `Store` - 164 edges
3. `writeJSON()` - 104 edges
4. `writeErr()` - 100 edges
5. `Server` - 76 edges
6. `Resource` - 72 edges
7. `build_env()` - 58 edges
8. `Env` - 52 edges
9. `ts()` - 47 edges
10. `NewUID()` - 46 edges

## Surprising Connections (you probably didn't know these)
- `ConfigPath()` --calls--> `getenv()`  [INFERRED]
  cloud/internal/cli/config.go → portal/internal/config/config.go
- `Service` --references--> `ResourceType`  [EXTRACTED]
  portal/internal/catalog/catalog.go → cloud/internal/catalog/catalog.go
- `New()` --calls--> `buildPortalCSP()`  [INFERRED]
  cloud/internal/server/server.go → cloud/internal/server/portal.go
- `choose()` --calls--> `goto()`  [INFERRED]
  portal/web/src/lib/components/CommandPalette.svelte → cloud/portal/src/lib/components/Sidebar.svelte
- `pkcePair()` --calls--> `randomToken()`  [INFERRED]
  portal/internal/server/oidc.go → cloud/internal/cli/login.go

## Import Cycles
- None detected.

## Communities (151 total, 47 thin omitted)

### Community 0 - ".routes"
Cohesion: 0.11
Nodes (14): VerifyManagedIdentityKey(), HashSecret(), NewServicePrincipalSecret(), ValidGroupName(), ValidName(), ValidRole(), validAppRole(), validMappingGroup() (+6 more)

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
Cohesion: 0.13
Nodes (6): itoa(), contentTypeFor(), isBlockedStatic(), isSPARoute(), parseIfMatch(), csrfMatches()

### Community 5 - "Store"
Cohesion: 0.17
Nodes (17): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+9 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.11
Nodes (10): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+2 more)

### Community 7 - ".Run"
Cohesion: 0.18
Nodes (7): commandRunner, fakeRunner, OSRunner, Runner, fakeRunner, OSRunner, Runner

### Community 8 - "Portal.svelte"
Cohesion: 0.09
Nodes (20): { title, description = "Écran en cours de migration." }, { active = "overview", open = false, onnavigate, onclose }, items, actions, api, app, base(), confirmState (+12 more)

### Community 10 - "ScreenHeader.svelte"
Cohesion: 0.08
Nodes (18): { open = false, title = "Confirmer", message = "", confirmLabel = "Supprimer", onconfirm, oncancel }, panel, { open = false, title = "", onclose, children }, panel, { title = "Aucun élément", description = "", children }, { eyebrow = "", title, description = "", actionLabel = "", onaction, actionDisabled = false, children }, actions, app (+10 more)

### Community 11 - "pathlib"
Cohesion: 0.07
Nodes (9): atomic_write_bundle(), main(), merge_roots(), split_pem_blocks(), TestBackup, make_env(), TestCutover, TestNotify (+1 more)

### Community 12 - "huma.go"
Cohesion: 0.07
Nodes (29): ActionResult, LogsResult, apiCodeForStatus(), apiRequestFromContext(), apiSessionFromContext(), newAPIError(), newHumaError(), requireAPIAdminContext() (+21 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.05
Nodes (50): StatusSnapshot, UnitList, UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  } (+42 more)

### Community 14 - "Client"
Cohesion: 0.17
Nodes (8): Client, CPUInfo, DiskInfo, MemoryInfo, SystemInfo, UnitStatus, listUnitsOutput, systemOutput

### Community 15 - "build_env"
Cohesion: 0.05
Nodes (14): build_env(), render_template(), authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), TestPortal (+6 more)

### Community 18 - "testing.T"
Cohesion: 0.24
Nodes (21): newDirectoryClient(), newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo() (+13 more)

### Community 19 - "context.Context"
Cohesion: 0.05
Nodes (39): AuthenticateServicePrincipal(), SyncLoop(), SyncOnce(), secretRef(), TestAppRolesAndMappingsCRUD(), TestBackfillLocalUserGroupsMigratesLegacyGroups(), TestDirectoryBlocks(), TestEffectiveGroupsNestedClaimsAndCycles() (+31 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchitectureData, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "NewUID"
Cohesion: 0.07
Nodes (59): Logger, Plan, Registry, ResourceType, main(), NewLogger(), TestAuditRedactionAndFilter(), setup() (+51 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.06
Nodes (39): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+31 more)

### Community 26 - "os"
Cohesion: 0.10
Nodes (16): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+8 more)

### Community 27 - ".Record"
Cohesion: 0.11
Nodes (11): redact(), outputPort(), RoutesFromStore(), TestRoutesFromStoreOnlyPublicHostResourcesWithPorts(), scanToken(), scanOperation(), scanResource(), TestResourceStoreLifecycleAndStaleGeneration() (+3 more)

### Community 28 - "validate.py"
Cohesion: 0.12
Nodes (5): contains_secret(), main(), parse_args(), verify_repo(), TestEndToEnd

### Community 29 - "Resource"
Cohesion: 0.09
Nodes (24): specString(), jsonDiff(), password(), zoneDomain(), notifyMaps(), notifyOutputs(), matchesResourceQuery(), testProvider (+16 more)

### Community 30 - "portal_agent.py"
Cohesion: 0.10
Nodes (9): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer, FakeRunner, TestPortalAgent (+1 more)

### Community 31 - ".Install"
Cohesion: 0.06
Nodes (79): Options, Result, Bootstrap(), dirs(), cliLifecycleManager(), defaultGitHubRepo(), lifecycleFlags(), printJSON() (+71 more)

### Community 32 - "errorMessage"
Cohesion: 0.18
Nodes (11): goto(), choose(), error, filtered, inputEl, loading, onkeydown(), { open = false, onclose } (+3 more)

### Community 33 - "api.ts"
Cohesion: 0.05
Nodes (46): ActionResult, ApiError, APIErrorEnvelope, apiFetch(), apiJSON(), ApiJSONOptions, ArchLayer, ArchNode (+38 more)

### Community 34 - "Server"
Cohesion: 0.28
Nodes (5): Config, Server, session, jwtExpiry(), New()

### Community 35 - "Client"
Cohesion: 0.07
Nodes (21): NewClient(), resourcePath(), mustJSONRes(), TestProviderExtendedResourcesSchemaAndClient(), TestProviderSchemaAndClientLifecycle(), APIError, Application, ApplicationCreated (+13 more)

### Community 36 - "Server"
Cohesion: 0.26
Nodes (8): New(), newRoute(), normalizeHost(), TestRoutesProxyByHostAndRemove(), TestUpdateRoutesCertRetryAndRemoval(), TestUpdateRoutesDiffAndProxy(), route, Server

### Community 37 - "sync.Mutex"
Cohesion: 0.10
Nodes (23): cliTestServer, identityRecorded, identityServer, mfaRecorded, recordedRequest, reviewCLIServer, vaultRecorded, cliEnvForServer() (+15 more)

### Community 38 - "OIDCManager"
Cohesion: 0.14
Nodes (10): oidcFlow, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups(), NewOIDCVerifier() (+2 more)

### Community 39 - "encoding/json.RawMessage"
Cohesion: 0.18
Nodes (17): oidcFlowClaims, schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults() (+9 more)

### Community 40 - ".test_artemis_mqtt5_qos2_tls_wss_console_auth_and_app_owned_data"
Cohesion: 0.22
Nodes (6): TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia(), make_jwt()

### Community 41 - "time.Time"
Cohesion: 0.14
Nodes (15): ConsumeRecoveryHash(), GenerateRecoveryCodes(), HashRecoveryCode(), normalizeRecoveryCode(), TestRecoveryCodesAreOneUseHashes(), VerifyTOTP(), headerTime(), autonomy (+7 more)

### Community 45 - "render.py"
Cohesion: 0.07
Nodes (16): apply_host_config(), main(), parse_args(), planned_actions(), copy_tree(), load_env_file(), load_secrets_dir(), render_env_example() (+8 more)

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

### Community 51 - "go_pkg_strings"
Cohesion: 0.05
Nodes (41): AgentError, oidcClaims, tlsConfig, Manifest, architectureEffectiveExposure(), architectureEndpointProtocol(), architectureEndpoints(), architecturePort() (+33 more)

### Community 56 - "ResourceCreateScreen.svelte"
Cohesion: 0.11
Nodes (15): actions, app, canWrite, createdUid, { ctrl }, group, groups, name (+7 more)

### Community 57 - "services/+page.svelte"
Cohesion: 0.08
Nodes (29): startPolling(), onVisibility(), tick(), attentionCount, catalogError, categories, category, filtered (+21 more)

### Community 68 - "VaultSet"
Cohesion: 0.19
Nodes (13): scanVaultSet(), deriveSetKey(), keyFingerprint(), mustUID(), normalizeEntries(), nowUTC(), setAAD(), validateName() (+5 more)

### Community 69 - "account/+page.svelte"
Cohesion: 0.05
Nodes (45): getMe(), logout(), handleLogout(), initials, loggingOut, { me, onclose }, { onmenu, onsearch }, title (+37 more)

### Community 70 - "main"
Cohesion: 0.21
Nodes (12): Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy(), ensurePort() (+4 more)

### Community 71 - "OrganizationProjectScreen.svelte"
Cohesion: 0.17
Nodes (9): actions, app, canDelete, canWrite, createOpen, { ctrl }, groups, newName (+1 more)

### Community 72 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.11
Nodes (9): Authenticator, Chain, TokenService, bearerToken(), hashToken(), principalFromToken(), TestIdentityTokensSettingsSecrets(), Secret (+1 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "Server"
Cohesion: 0.15
Nodes (7): gqlBool(), gqlIdentity(), gqlInt(), gqlService(), gqlString(), gqlUser(), Server

### Community 76 - "Server"
Cohesion: 0.35
Nodes (3): cookieWriter, Server, session

### Community 77 - "ResourceDetailScreen.svelte"
Cohesion: 0.10
Nodes (16): actionError, actionName, actionOpen, actionParams, actions, app, canAction, canDelete (+8 more)

### Community 79 - "Provider"
Cohesion: 0.23
Nodes (13): mustProvider(), TestServiceCatalogHidesBackendsAndGroupsVersions(), NewNotifyProvider(), BrokerBackend, DNSBackend, DriveBackend, GitBackend, NotifyBackend (+5 more)

### Community 80 - "testing.T"
Cohesion: 0.10
Nodes (47): NewRandomToken(), PKCEChallenge(), TestNewUIDFormatAndUniqueness(), TestValidateScope(), TestValidGroupName(), TestValidName(), TestResourceJSONContract(), mustUID() (+39 more)

### Community 81 - "PortalApi"
Cohesion: 0.16
Nodes (3): ApiError, PortalApi, PortalApiOptions

### Community 82 - "IdentityApplicationScreen.svelte"
Cohesion: 0.12
Nodes (12): accessKind, accessOpen, actions, app, canManage, client, { ctrl }, groupOptions (+4 more)

### Community 83 - "Env"
Cohesion: 0.06
Nodes (98): Config, APIClient, APIError, commandRun, Config, Env, Globals, Profile (+90 more)

### Community 84 - ".test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth"
Cohesion: 0.36
Nodes (6): _free_port(), TestRuntimeSSO, authorize(), curl(), make_cert(), run()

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
Cohesion: 0.09
Nodes (23): New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverMountsFilesAndSecretFiles(), TestDriverPortStabilityAndDistinctResources(), TestUnpackLayerExtractsAndRejectsTraversal() (+15 more)

### Community 98 - "_Mqtt5"
Cohesion: 0.18
Nodes (9): TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run(), TestRuntimeArtemisCluster, cross_node(), _Mqtt5, _utf8() (+1 more)

### Community 102 - "newACMEConfig"
Cohesion: 0.17
Nodes (6): newACMEConfig(), TestACMESetupInitializesIssuer(), certmagicRuntime, certManager, Config, fakeCertManager

### Community 103 - "subprocess"
Cohesion: 0.11
Nodes (16): _ready(), _totp(), _ready(), _free_port(), _ready(), _ready(), _ready(), _cert_serial() (+8 more)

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
Cohesion: 0.40
Nodes (3): TestBootstrapAndFirstRunSetup(), post(), TestFoundationEndToEnd()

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
Cohesion: 0.09
Nodes (15): authorizationCode, IdentityProvider, SessionStore, WebSession, keyIDFor(), LoadOrCreateSigningKey(), NewIdentityProvider(), NewManagedIdentityKey() (+7 more)

### Community 126 - "newTestServer"
Cohesion: 0.15
Nodes (12): newTestServer(), TestProxyCachesHawtioLoginAndInterceptsAuthRoutes(), TestProxyHealthAndConfig(), TestProxyRequiresAutheliaHeadersAndAdminGroup(), TestProxyRestrictsSourceToInternalTLSGateway(), fakeJWT(), newTestServer(), TestProxyHealthAndLogoutInterception() (+4 more)

### Community 127 - "architecture.go"
Cohesion: 0.18
Nodes (11): archEdgeGeometry(), buildArchitecture(), layerRank(), healthPresentation(), unitPresentation(), ArchEdge, archEdgeSpec, ArchitectureData (+3 more)

### Community 128 - "ArchitectureScreen.svelte"
Cohesion: 0.40
Nodes (4): actions, app, { ctrl }, selectedNode

### Community 130 - "Session"
Cohesion: 0.24
Nodes (7): newOIDCStateStore(), randomToken(), oidcFlowState, oidcStateStore, Session, sessionStore, User

### Community 131 - "repo"
Cohesion: 0.08
Nodes (46): PruneOptions, PruneReport, repo, RepoConfig, Snapshot, SnapshotFile, SnapshotSummary, stateSource (+38 more)

### Community 133 - "mockOIDC"
Cohesion: 0.40
Nodes (4): cloneValues(), newMockOIDC(), mockCode, mockOIDC

### Community 134 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

### Community 137 - "net/http.Request"
Cohesion: 0.08
Nodes (19): Principal, HasAllScopes(), IsKnownScope(), NormalizeScopes(), ScopeAllowed(), ScopeLabel(), splitScope(), VerifySecret() (+11 more)

### Community 138 - "LoadConfig"
Cohesion: 0.50
Nodes (4): ensurePort(), envOr(), LoadConfig(), parseBool()

### Community 141 - ".allowed"
Cohesion: 0.11
Nodes (15): ScopeAllowsAction(), ValidateScope(), Authorize(), AuthorizeWithRoles(), hasPermission(), InheritedScopes(), PermissionForAction(), scopeMatches() (+7 more)

### Community 143 - "filter.ts"
Cohesion: 0.29
Nodes (9): Service, ServiceDetail, filterAndSortServices(), priority(), ServiceFilterState, serviceSearchText(), ServiceStatusFilter, statusOf() (+1 more)

### Community 144 - "net/http.ResponseWriter"
Cohesion: 0.13
Nodes (13): renderIdentityLogin(), expectedVaultVersion(), setVaultETag(), writeVaultError(), graphQLOperationType(), writeGraphQLError(), decodeJSONBody(), readLimitedBody() (+5 more)

### Community 145 - "Handler"
Cohesion: 0.36
Nodes (3): jsonUnmarshal(), normalizeName(), Handler

### Community 146 - "New"
Cohesion: 0.12
Nodes (21): Config, New(), getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile() (+13 more)

### Community 151 - "TestMFATOTPEnrollmentLoginReplayPasswordInvalidationAndReset"
Cohesion: 0.29
Nodes (7): GenerateTOTPSecret(), hotp(), TestTOTPRFC6238AndAntiReplayStep(), TOTPCodeAt(), TOTPURI(), TestTOTPEnrollmentVerifyRecoveryRotateAndDisable(), totpCodeForTest()

### Community 157 - "Topbar.svelte"
Cohesion: 0.40
Nodes (3): menuOpen, { title, query = "", tenantName = "", subscriptions = [], subscriptionUid = "", me, onsearch, onsubscription, onlogout, onmenu }, value

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 959 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **47 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `net/http.Request` to `.routes`, `net/http.ResponseWriter`, `context.Context`, `NewUID`, `sync.Mutex`, `OIDCManager`, `time.Time`, `go_pkg_strings`, `Server`, `.Handler`, `IdentityProvider`, `Server`, `.allowed`, `net/http.ResponseWriter`?**
  _High betweenness centrality (0.023) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `.routes` be split into smaller, more focused modules?**
  _Cohesion score 0.10980392156862745 - nodes in this community are weakly interconnected._
- **Why does `Store` connect `context.Context` to `NewUID`, `.Record`, `Resource`, `encoding/json.RawMessage`, `time.Time`, `go_pkg_strings`, `VaultSet`, `TestHashAndTokensAndServicePrincipal`, `testing.T`, `newTestService`, `Handler`?**
  _High betweenness centrality (0.014) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0990990990990991 - nodes in this community are weakly interconnected._
- **Why does `build_env()` connect `build_env` to `pathlib`, `TestFoundation`, `os`, `validate.py`, `.test_artemis_mqtt5_qos2_tls_wss_console_auth_and_app_owned_data`, `render.py`, `.test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth`, `_Mqtt5`, `subprocess`, `TestInstallIntegration`, `TestSilo`?**
  _High betweenness centrality (0.007) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10520487264673312 - nodes in this community are weakly interconnected._