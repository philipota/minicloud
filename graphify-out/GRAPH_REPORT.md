# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 377 files · ~281,760 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 61 file(s) not represented in the graph (top: .example 21, .container 19, (none) 9)

## Summary
- 3474 nodes · 11592 edges · 146 communities (103 shown, 43 thin omitted)
- Extraction: 83% EXTRACTED · 17% INFERRED · 0% AMBIGUOUS · INFERRED: 1951 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `8c24a016`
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
- Server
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
- Open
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
- config/config.go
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
- Icon.svelte
- TestRuntimePKI
- TestHashAndTokensAndServicePrincipal
- tsconfig.json
- Server
- +layout.ts
- directoryClient
- ResourceDetailScreen.svelte
- Export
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
- AuditEvent
- newTestServer
- architecture.go
- ArchitectureScreen.svelte
- TestRepoHygiene
- Session
- mustWrite
- DataTable.svelte
- ErrorState.svelte
- net/http.Request
- Server
- .allowed
- filter.ts
- .vaultRequest
- Handler
- New
- testWriter
- TestMFATOTPEnrollmentLoginReplayPasswordInvalidationAndReset
- .record
- svelte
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

## Communities (146 total, 43 thin omitted)

### Community 0 - ".routes"
Cohesion: 0.13
Nodes (4): ValidName(), itoa(), writeErr(), writeJSON()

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
Cohesion: 0.12
Nodes (13): renderIdentityLogin(), contentTypeFor(), isBlockedStatic(), isSPARoute(), graphQLOperationType(), writeGraphQLError(), decodeJSONBody(), readLimitedBody() (+5 more)

### Community 5 - "Store"
Cohesion: 0.17
Nodes (17): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+9 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.06
Nodes (18): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+10 more)

### Community 7 - "Server"
Cohesion: 0.05
Nodes (35): commandRunner, Config, cookieWriter, Server, session, fakeRunner, OSRunner, Runner (+27 more)

### Community 8 - "Portal.svelte"
Cohesion: 0.09
Nodes (20): { title, description = "Écran en cours de migration." }, { active = "overview", open = false, onnavigate, onclose }, items, actions, api, app, base(), confirmState (+12 more)

### Community 10 - "ScreenHeader.svelte"
Cohesion: 0.06
Nodes (25): { open = false, title = "", onclose, children }, panel, { title = "Aucun élément", description = "", children }, { eyebrow = "", title, description = "", actionLabel = "", onaction, actionDisabled = false, children }, actions, app, canManage, createOpen (+17 more)

### Community 11 - "pathlib"
Cohesion: 0.08
Nodes (7): TestArchifyArchitecture, TestBackup, make_env(), TestCutover, TestNotify, TestPrekProject, TestRestore

### Community 12 - "huma.go"
Cohesion: 0.07
Nodes (20): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, architectureOutput, directoryGroupsOutput, directoryUsersOutput, getServiceInput (+12 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.05
Nodes (50): UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  }, status, unitIcon (+42 more)

### Community 14 - "Client"
Cohesion: 0.13
Nodes (12): ActionResult, Client, CPUInfo, DiskInfo, LogsResult, MemoryInfo, SystemInfo, UnitStatus (+4 more)

### Community 15 - "build_env"
Cohesion: 0.04
Nodes (16): build_env(), render_template(), authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), make_env_file() (+8 more)

### Community 18 - "testing.T"
Cohesion: 0.26
Nodes (20): newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo(), mustDoClient() (+12 more)

### Community 19 - "context.Context"
Cohesion: 0.05
Nodes (31): setup(), TestHashAndTokensAndServicePrincipal(), AuthenticateServicePrincipal(), NewTokenService(), TestAppRolesAndMappingsCRUD(), TestDirectoryBlocks(), TestEffectiveGroupsNestedClaimsAndCycles(), TestIdentityTokensSettingsSecrets() (+23 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchNode, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "Open"
Cohesion: 0.11
Nodes (39): Registry, main(), NewLogger(), TestAuditRedactionAndFilter(), Create(), initStateDB(), isBackedUpFile(), readPassphrase() (+31 more)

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
Cohesion: 0.17
Nodes (6): NewUID(), TestBackfillLocalUserGroupsMigratesLegacyGroups(), TestUpdateUserProfileAndDeletePrincipalCleanup(), scanPrincipal(), ManagedIdentity, Principal

### Community 28 - "validate.py"
Cohesion: 0.13
Nodes (5): contains_secret(), main(), parse_args(), verify_repo(), TestEndToEnd

### Community 29 - "Resource"
Cohesion: 0.06
Nodes (36): Logger, Plan, ResourceType, redact(), key(), specString(), jsonDiff(), password() (+28 more)

### Community 30 - "portal_agent.py"
Cohesion: 0.10
Nodes (9): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer, FakeRunner, TestPortalAgent (+1 more)

### Community 31 - ".Install"
Cohesion: 0.06
Nodes (74): cliLifecycleManager(), defaultGitHubRepo(), lifecycleFlags(), printJSON(), printStatus(), runSystemLifecycle(), lifecycleWriteArchive(), TestSystemInstallStatusUpdateRollbackProviderCLI() (+66 more)

### Community 32 - "errorMessage"
Cohesion: 0.18
Nodes (11): goto(), choose(), error, filtered, inputEl, loading, onkeydown(), { open = false, onclose } (+3 more)

### Community 33 - "api.ts"
Cohesion: 0.06
Nodes (43): ActionResult, ApiError, APIErrorEnvelope, apiFetch(), apiJSON(), ApiJSONOptions, ArchitectureData, ArchLayer (+35 more)

### Community 34 - "config/config.go"
Cohesion: 0.31
Nodes (10): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+2 more)

### Community 35 - "Client"
Cohesion: 0.07
Nodes (22): NewClient(), resourcePath(), mustJSONRes(), TestProviderExtendedResourcesSchemaAndClient(), configureProvider(), TestProviderSchemaAndClientLifecycle(), APIError, Application (+14 more)

### Community 36 - "Server"
Cohesion: 0.17
Nodes (13): New(), newRoute(), normalizeHost(), TestRoutesProxyByHostAndRemove(), TestUpdateRoutesCertRetryAndRemoval(), TestUpdateRoutesDiffAndProxy(), outputPort(), RoutesFromStore() (+5 more)

### Community 37 - "sync.Mutex"
Cohesion: 0.08
Nodes (21): identityRecorded, identityServer, mfaRecorded, vaultRecorded, newIdentityTestServer(), TestIdentityCommandsRequestBodiesAndRedaction(), newMFACLITestServer(), TestIdentityMFACommands() (+13 more)

### Community 38 - "OIDCManager"
Cohesion: 0.15
Nodes (9): oidcFlow, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups(), NewOIDCVerifier() (+1 more)

### Community 39 - "encoding/json.RawMessage"
Cohesion: 0.20
Nodes (16): oidcFlowClaims, schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults() (+8 more)

### Community 40 - ".test_artemis_mqtt5_qos2_tls_wss_console_auth_and_app_owned_data"
Cohesion: 0.22
Nodes (6): TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia(), make_jwt()

### Community 41 - "time.Time"
Cohesion: 0.11
Nodes (14): ConsumeRecoveryHash(), GenerateRecoveryCodes(), HashRecoveryCode(), normalizeRecoveryCode(), TestRecoveryCodesAreOneUseHashes(), VerifyTOTP(), secretRef(), Condition (+6 more)

### Community 45 - "render.py"
Cohesion: 0.09
Nodes (9): copy_tree(), load_env_file(), load_secrets_dir(), render_env_example(), render_file(), render_tree(), main(), parse_args() (+1 more)

### Community 46 - "provider-opentofu/resources.go"
Cohesion: 0.15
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
Nodes (42): AgentError, oidcClaims, tlsConfig, Manifest, applyServiceMetadata(), architectureDependencies(), architectureEffectiveExposure(), architectureEndpointProtocol() (+34 more)

### Community 56 - "ResourceCreateScreen.svelte"
Cohesion: 0.11
Nodes (15): actions, app, canWrite, createdUid, { ctrl }, group, groups, name (+7 more)

### Community 57 - "routes/+page.svelte"
Cohesion: 0.08
Nodes (26): StatusSnapshot, SystemInfo, { className = "h-4 w-full" }, startPolling(), onVisibility(), tick(), allClear, attention (+18 more)

### Community 68 - "VaultSet"
Cohesion: 0.19
Nodes (13): scanVaultSet(), deriveSetKey(), keyFingerprint(), mustUID(), normalizeEntries(), nowUTC(), setAAD(), validateName() (+5 more)

### Community 69 - "account/+page.svelte"
Cohesion: 0.07
Nodes (36): getMe(), logout(), handleLogout(), initials, loggingOut, { me, onclose }, { onmenu, onsearch }, title (+28 more)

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

### Community 72 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.15
Nodes (10): Authenticator, Chain, TokenService, bearerToken(), hashToken(), principalFromToken(), scanToken(), scanOperation() (+2 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "Server"
Cohesion: 0.10
Nodes (13): gqlBool(), gqlIdentity(), gqlInt(), gqlService(), gqlString(), gqlUser(), apiRequestFromContext(), apiSessionFromContext() (+5 more)

### Community 76 - "directoryClient"
Cohesion: 0.29
Nodes (5): directoryClient, DirectoryGroup, DirectoryGroupRef, DirectoryMember, DirectoryUser

### Community 77 - "ResourceDetailScreen.svelte"
Cohesion: 0.10
Nodes (16): actionError, actionName, actionOpen, actionParams, actions, app, canAction, canDelete (+8 more)

### Community 78 - "Export"
Cohesion: 0.22
Nodes (5): scanAssignments(), Export(), hclString(), label(), RoleDefinition

### Community 79 - "Provider"
Cohesion: 0.23
Nodes (13): mustProvider(), TestServiceCatalogHidesBackendsAndGroupsVersions(), NewNotifyProvider(), BrokerBackend, DNSBackend, DriveBackend, GitBackend, NotifyBackend (+5 more)

### Community 80 - "testing.T"
Cohesion: 0.07
Nodes (62): NewRandomToken(), PKCEChallenge(), CanonicalResourceID(), TestCanonicalResourceID(), TestNewUIDFormatAndUniqueness(), TestValidateScope(), TestValidGroupName(), TestValidName() (+54 more)

### Community 81 - "PortalApi"
Cohesion: 0.16
Nodes (3): ApiError, PortalApi, PortalApiOptions

### Community 82 - "IdentityApplicationScreen.svelte"
Cohesion: 0.12
Nodes (12): accessKind, accessOpen, actions, app, canManage, client, { ctrl }, groupOptions (+4 more)

### Community 83 - "Env"
Cohesion: 0.06
Nodes (101): APIClient, APIError, cliTestServer, commandRun, Config, Env, Globals, Profile (+93 more)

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
Cohesion: 0.07
Nodes (28): New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverMountsFilesAndSecretFiles(), TestDriverPortStabilityAndDistinctResources(), TestUnpackLayerExtractsAndRejectsTraversal() (+20 more)

### Community 98 - "_Mqtt5"
Cohesion: 0.18
Nodes (9): TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run(), TestRuntimeArtemisCluster, cross_node(), _Mqtt5, _utf8() (+1 more)

### Community 102 - "newACMEConfig"
Cohesion: 0.17
Nodes (6): newACMEConfig(), TestACMESetupInitializesIssuer(), certmagicRuntime, certManager, Config, fakeCertManager

### Community 103 - "subprocess"
Cohesion: 0.17
Nodes (13): _ready(), _totp(), _ready(), _free_port(), _ready(), _ready(), _ready(), _images_ready() (+5 more)

### Community 104 - "newTestService"
Cohesion: 0.50
Nodes (4): NewService(), newTestService(), TestVaultAADBindingTenantIsolationAndValidation(), TestVaultSetCRUDRevealHistoryAndRotation()

### Community 105 - "clientToSvg"
Cohesion: 0.40
Nodes (6): clientToSvg(), onPointerDown(), onPointerMove(), onWheel(), zoomAt(), zoomCenter()

### Community 106 - "PlatformSettingsScreen.svelte"
Cohesion: 0.12
Nodes (11): actions, advancedError, advancedJson, app, canManage, { ctrl }, draft, meta (+3 more)

### Community 108 - "Bootstrap"
Cohesion: 0.13
Nodes (13): Config, Options, Result, Bootstrap(), dirs(), LoadConfig(), TestBootstrapAndFirstRunSetup(), TestBootstrapExposesIngressDNSConfig() (+5 more)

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
Cohesion: 0.15
Nodes (8): authorizationCode, IdentityProvider, keyIDFor(), LoadOrCreateSigningKey(), NewIdentityProvider(), NewManagedIdentityKey(), pkce(), randomB64()

### Community 126 - "newTestServer"
Cohesion: 0.33
Nodes (6): fakeJWT(), newTestServer(), TestProxyHealthAndLogoutInterception(), TestProxyInjectsAdminSessionAndCachesLogin(), TestProxyRequiresAutheliaHeadersAndAdminGroup(), TestProxyRestrictsSourceToInternalTLSGateway()

### Community 127 - "architecture.go"
Cohesion: 0.16
Nodes (11): archEdgeGeometry(), buildArchitecture(), layerRank(), healthPresentation(), unitPresentation(), ArchEdge, archEdgeSpec, ArchitectureData (+3 more)

### Community 128 - "ArchitectureScreen.svelte"
Cohesion: 0.40
Nodes (4): actions, app, { ctrl }, selectedNode

### Community 130 - "Session"
Cohesion: 0.24
Nodes (7): newOIDCStateStore(), randomToken(), oidcFlowState, oidcStateStore, Session, sessionStore, User

### Community 137 - "net/http.Request"
Cohesion: 0.09
Nodes (19): HasAllScopes(), IsKnownScope(), NormalizeScopes(), ScopeAllowed(), ScopeLabel(), splitScope(), VerifySecret(), HashOpaqueToken() (+11 more)

### Community 141 - ".allowed"
Cohesion: 0.11
Nodes (16): ScopeAllowsAction(), ValidateScope(), Authorize(), AuthorizeWithRoles(), hasPermission(), InheritedScopes(), PermissionForAction(), scopeMatches() (+8 more)

### Community 143 - "filter.ts"
Cohesion: 0.21
Nodes (11): vitest@5.1.2, Service, ServiceDetail, filterAndSortServices(), priority(), ServiceFilterState, serviceSearchText(), ServiceStatusFilter (+3 more)

### Community 144 - ".vaultRequest"
Cohesion: 0.36
Nodes (3): expectedVaultVersion(), setVaultETag(), writeVaultError()

### Community 145 - "Handler"
Cohesion: 0.43
Nodes (3): jsonUnmarshal(), normalizeName(), Handler

### Community 146 - "New"
Cohesion: 0.12
Nodes (17): SessionStore, WebSession, NewSessionStore(), sessionHash(), New(), newDirectoryClient(), buildCSP(), loadErrorTemplate() (+9 more)

### Community 151 - "TestMFATOTPEnrollmentLoginReplayPasswordInvalidationAndReset"
Cohesion: 0.29
Nodes (7): GenerateTOTPSecret(), hotp(), TestTOTPRFC6238AndAntiReplayStep(), TOTPCodeAt(), TOTPURI(), TestTOTPEnrollmentVerifyRecoveryRotateAndDisable(), totpCodeForTest()

### Community 152 - ".record"
Cohesion: 0.13
Nodes (11): Principal, VerifyManagedIdentityKey(), HashSecret(), NewServicePrincipalSecret(), ValidGroupName(), validAppRole(), validMappingGroup(), writeMFAError() (+3 more)

### Community 155 - "svelte"
Cohesion: 0.17
Nodes (6): { open = false, title = "Confirmer", message = "", confirmLabel = "Supprimer", onconfirm, oncancel }, panel, MeResponse, { message, title = "Indisponible", onretry }, error, status

### Community 157 - "Topbar.svelte"
Cohesion: 0.40
Nodes (3): menuOpen, { title, query = "", tenantName = "", subscriptions = [], subscriptionUid = "", me, onsearch, onsubscription, onlogout, onmenu }, value

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 958 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **43 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `net/http.Request` to `.routes`, `net/http.ResponseWriter`, `Open`, `NewUID`, `Resource`, `sync.Mutex`, `OIDCManager`, `time.Time`, `go_pkg_strings`, `Server`, `Bootstrap`, `IdentityProvider`, `Server`, `.allowed`, `.vaultRequest`, `New`, `.record`?**
  _High betweenness centrality (0.017) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `.routes` be split into smaller, more focused modules?**
  _Cohesion score 0.12598770851624233 - nodes in this community are weakly interconnected._
- **Why does `Resource` connect `Resource` to `context.Context`, `sync.Mutex`, `encoding/json.RawMessage`, `time.Time`, `go_pkg_strings`, `Server`, `.allowed`, `Handler`?**
  _High betweenness centrality (0.009) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0990990990990991 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `Server` to `net/http.ResponseWriter`, `Store`, `Server`, `huma.go`, `Client`, `config/config.go`, `OIDCManager`, `go_pkg_strings`, `directoryClient`, `architecture.go`, `Session`, `New`?**
  _High betweenness centrality (0.008) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10520487264673312 - nodes in this community are weakly interconnected._