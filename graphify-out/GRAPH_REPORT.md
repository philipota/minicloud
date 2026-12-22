# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 401 files · ~319,659 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 61 file(s) not represented in the graph (top: .example 21, .container 19, (none) 9)

## Summary
- 3781 nodes · 12909 edges · 161 communities (116 shown, 45 thin omitted)
- Extraction: 83% EXTRACTED · 17% INFERRED · 0% AMBIGUOUS · INFERRED: 2206 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `96188d8b`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- .routes
- portal_agent.py
- installer.py
- ci.yml
- net/http.Request
- Store
- cert_renew.py
- .Run
- Portal.svelte
- _WebSocketStream
- ScreenHeader.svelte
- pathlib
- huma.go
- services/+page.svelte
- Client
- build_env
- TestApplications
- TestIdentityData
- testing.T
- ts
- [id]/+page.svelte
- architecture/+page.svelte
- NewUID
- hooks
- package.json
- TransitKey
- os
- graphql.go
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
- pq.go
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
- main
- Server
- Store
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
- net/http.Client
- IdentityManagedIdentitiesScreen.svelte
- MiniCloudAuthClient
- github.com/philipota/arp-homelab/cloud
- Topbar.svelte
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
- Bootstrap
- clientToSvg
- PlatformSettingsScreen.svelte
- buildLayout
- .resolveOrg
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
- server/session.go
- types.go
- configcrypt.go
- OrganizationProjectScreen.svelte
- Allowlist
- DataTable.svelte
- ErrorState.svelte
- TestUnpackLayerExtractsAndRejectsTraversal
- TestArchifyArchitecture
- .handleRoleCreate
- TestPrekProject
- .Record
- TestRuntimePodman
- OIDCManager
- decodeJSON
- NewUID
- New
- testWriter
- Registry
- directoryClient
- TestRuntimePKI
- newMFATest
- ListSnapshots
- RoleAssignment
- Principal
- system_lifecycle.go
- Manager
- net/http.ResponseWriter
- newTestService
- .ProviderInstall
- cookieWriter

## God Nodes (most connected - your core abstractions)
1. `Server` - 184 edges
2. `Store` - 174 edges
3. `writeJSON()` - 111 edges
4. `writeErr()` - 106 edges
5. `Server` - 76 edges
6. `Resource` - 72 edges
7. `Env` - 60 edges
8. `build_env()` - 58 edges
9. `ts()` - 49 edges
10. `NewUID()` - 47 edges

## Surprising Connections (you probably didn't know these)
- `ConfigPath()` --calls--> `getenv()`  [INFERRED]
  cloud/internal/cli/config.go → portal/internal/config/config.go
- `Service` --references--> `ResourceType`  [EXTRACTED]
  portal/internal/catalog/catalog.go → cloud/internal/catalog/catalog.go
- `TestProxyHealthAndConfig()` --calls--> `LoadConfig()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → cloud/internal/bootstrap/bootstrap.go
- `TestLoadConfigDefaultsAndValidation()` --calls--> `LoadConfig()`  [INFERRED]
  portal/internal/lldapproxy/proxy_test.go → cloud/internal/bootstrap/bootstrap.go
- `choose()` --calls--> `goto()`  [INFERRED]
  portal/web/src/lib/components/CommandPalette.svelte → cloud/portal/src/lib/components/Sidebar.svelte

## Import Cycles
- None detected.

## Communities (161 total, 45 thin omitted)

### Community 0 - ".routes"
Cohesion: 0.12
Nodes (6): validAppRole(), validMappingGroup(), itoa(), validateRedirectURI(), writeErr(), writeJSON()

### Community 1 - "portal_agent.py"
Cohesion: 0.10
Nodes (11): Agent, AgentError, make_handler(), _authorized(), _body_json(), do_GET(), do_POST(), _error() (+3 more)

### Community 2 - "installer.py"
Cohesion: 0.11
Nodes (26): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+18 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - "net/http.Request"
Cohesion: 0.18
Nodes (5): contentTypeFor(), isBlockedStatic(), isSPARoute(), writeAPIError(), writeAPIErrorFields()

### Community 5 - "Store"
Cohesion: 0.17
Nodes (17): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+9 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - ".Run"
Cohesion: 0.22
Nodes (5): fakeRunner, OSRunner, Runner, fakeRunner, OSRunner

### Community 8 - "Portal.svelte"
Cohesion: 0.09
Nodes (20): { title, description = "Écran en cours de migration." }, { active = "overview", open = false, onnavigate, onclose }, items, actions, api, app, base(), confirmState (+12 more)

### Community 10 - "ScreenHeader.svelte"
Cohesion: 0.08
Nodes (18): { open = false, title = "Confirmer", message = "", confirmLabel = "Supprimer", onconfirm, oncancel }, panel, { open = false, title = "", onclose, children }, panel, { title = "Aucun élément", description = "", children }, { eyebrow = "", title, description = "", actionLabel = "", onaction, actionDisabled = false, children }, actions, app (+10 more)

### Community 11 - "pathlib"
Cohesion: 0.08
Nodes (15): TestBackup, make_env(), TestCutover, TestNotify, TestRestore, _ready(), _ready(), _free_port() (+7 more)

### Community 12 - "huma.go"
Cohesion: 0.07
Nodes (29): ActionResult, LogsResult, apiCodeForStatus(), apiRequestFromContext(), apiSessionFromContext(), newAPIError(), newHumaError(), requireAPIAdminContext() (+21 more)

### Community 13 - "services/+page.svelte"
Cohesion: 0.08
Nodes (29): startPolling(), onVisibility(), tick(), attentionCount, catalogError, categories, category, filtered (+21 more)

### Community 14 - "Client"
Cohesion: 0.17
Nodes (8): Client, CPUInfo, DiskInfo, MemoryInfo, SystemInfo, UnitStatus, listUnitsOutput, systemOutput

### Community 15 - "build_env"
Cohesion: 0.04
Nodes (11): build_env(), render_template(), generate_secrets(), TestFoundation, TestPortal, TestRenderAndSecrets, TestRuntimeAutheliaConfig, TestRuntimeCaddy (+3 more)

### Community 18 - "testing.T"
Cohesion: 0.20
Nodes (23): newDirectoryClient(), newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo() (+15 more)

### Community 19 - "ts"
Cohesion: 0.07
Nodes (20): TestAppRolesAndMappingsCRUD(), TestDirectoryBlocks(), boolInt(), openTest(), TestOrgHierarchyTenantScoped(), mkRes(), mustUID(), seedOrg() (+12 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchitectureData, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "NewUID"
Cohesion: 0.13
Nodes (34): Logger, main(), NewLogger(), TestAuditRedactionAndFilter(), setup(), OpenController(), OpenServer(), NewRegistry() (+26 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.06
Nodes (39): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+31 more)

### Community 25 - "TransitKey"
Cohesion: 0.11
Nodes (22): scanTransitKey(), aeadForKeyType(), deriveEncryptionMaterial(), deriveWrapKey(), keyFingerprint(), keyFingerprintFromSealed(), keySize(), newKeyMaterial() (+14 more)

### Community 26 - "os"
Cohesion: 0.07
Nodes (18): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+10 more)

### Community 27 - "graphql.go"
Cohesion: 0.14
Nodes (8): gqlIdentity(), gqlUser(), graphQLOperationType(), graphQLQueryDepth(), graphQLSelectionDepth(), writeGraphQLError(), writeJSON(), graphQLRequest

### Community 28 - "validate.py"
Cohesion: 0.12
Nodes (5): contains_secret(), main(), parse_args(), verify_repo(), TestEndToEnd

### Community 29 - "Resource"
Cohesion: 0.07
Nodes (30): specString(), jsonDiff(), password(), zoneDomain(), notifyMaps(), notifyOutputs(), architectureEffectiveExposure(), architectureEndpointProtocol() (+22 more)

### Community 30 - "portal_agent.py"
Cohesion: 0.10
Nodes (9): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer, FakeRunner, TestPortalAgent (+1 more)

### Community 31 - ".Install"
Cohesion: 0.20
Nodes (25): currentVersionLink(), defaultPrefix(), fileExists(), firstNonEmpty(), installReleaseTree(), linkPath(), setLink(), makeRelease() (+17 more)

### Community 32 - "errorMessage"
Cohesion: 0.18
Nodes (11): goto(), choose(), error, filtered, inputEl, loading, onkeydown(), { open = false, onclose } (+3 more)

### Community 33 - "api.ts"
Cohesion: 0.05
Nodes (46): ActionResult, ApiError, APIErrorEnvelope, apiFetch(), apiJSON(), ApiJSONOptions, ArchLayer, ArchNode (+38 more)

### Community 34 - "Server"
Cohesion: 0.38
Nodes (3): Server, session, jwtExpiry()

### Community 35 - "Client"
Cohesion: 0.08
Nodes (24): NewClient(), resourcePath(), mustJSONRes(), TestProviderExtendedResourcesSchemaAndClient(), configureProvider(), TestProviderSchemaAndClientLifecycle(), APIError, Application (+16 more)

### Community 36 - "Server"
Cohesion: 0.26
Nodes (8): New(), newRoute(), normalizeHost(), TestRoutesProxyByHostAndRemove(), TestUpdateRoutesCertRetryAndRemoval(), TestUpdateRoutesDiffAndProxy(), route, Server

### Community 37 - "sync.Mutex"
Cohesion: 0.08
Nodes (28): cliTestServer, identityRecorded, identityServer, mfaRecorded, recordedRequest, reviewCLIServer, transitRecorded, vaultRecorded (+20 more)

### Community 38 - "pq.go"
Cohesion: 0.10
Nodes (49): readPQAssociatedData(), readPQInput(), runPQ(), writePQOutput(), aeadForCipher(), associatedDataDigest(), chunkAAD(), envelopeMAC() (+41 more)

### Community 39 - "encoding/json.RawMessage"
Cohesion: 0.18
Nodes (18): oidcFlowClaims, OIDCIdentity, parseGroups(), schema(), compile(), decodeMap(), defaultsObj(), Definitions() (+10 more)

### Community 40 - "filter.ts"
Cohesion: 0.29
Nodes (9): Service, ServiceDetail, filterAndSortServices(), priority(), ServiceFilterState, serviceSearchText(), ServiceStatusFilter, statusOf() (+1 more)

### Community 41 - "time.Time"
Cohesion: 0.09
Nodes (18): ConsumeRecoveryHash(), GenerateRecoveryCodes(), HashRecoveryCode(), normalizeRecoveryCode(), TestRecoveryCodesAreOneUseHashes(), VerifyTOTP(), secretRef(), TestSecretsCryptoAndIsolation() (+10 more)

### Community 45 - "render.py"
Cohesion: 0.08
Nodes (15): apply_host_config(), main(), parse_args(), planned_actions(), copy_tree(), load_env_file(), load_secrets_dir(), render_file() (+7 more)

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
Cohesion: 0.06
Nodes (34): AgentError, oidcClaims, tlsConfig, Manifest, architectureDependencies(), architectureNodeID(), platformServices(), Report (+26 more)

### Community 56 - "ResourceCreateScreen.svelte"
Cohesion: 0.11
Nodes (15): actions, app, canWrite, createdUid, { ctrl }, group, groups, name (+7 more)

### Community 57 - "routes/+page.svelte"
Cohesion: 0.05
Nodes (50): StatusSnapshot, UnitList, UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  } (+42 more)

### Community 68 - "VaultSet"
Cohesion: 0.17
Nodes (12): scanVaultSet(), deriveSetKey(), keyFingerprint(), normalizeEntries(), nowUTC(), setAAD(), validateName(), versionRecord() (+4 more)

### Community 69 - "account/+page.svelte"
Cohesion: 0.05
Nodes (45): getMe(), logout(), handleLogout(), initials, loggingOut, { me, onclose }, { onmenu, onsearch }, title (+37 more)

### Community 70 - "main"
Cohesion: 0.13
Nodes (19): Config, Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy() (+11 more)

### Community 71 - "Server"
Cohesion: 0.08
Nodes (21): HasAllScopes(), IsKnownScope(), NormalizeScopes(), ScopeAllowed(), ScopeLabel(), splitScope(), VerifySecret(), AuthenticateServicePrincipal() (+13 more)

### Community 72 - "Store"
Cohesion: 0.06
Nodes (21): TokenService, hashToken(), principalFromToken(), TestBackfillLocalUserGroupsMigratesLegacyGroups(), TestEffectiveGroupsNestedClaimsAndCycles(), TestUpdateUserProfileAndDeletePrincipalCleanup(), scanPrincipal(), scanToken() (+13 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "Server"
Cohesion: 0.15
Nodes (5): gqlBool(), gqlInt(), gqlService(), gqlString(), Server

### Community 76 - "Server"
Cohesion: 0.32
Nodes (3): cookieWriter, Server, session

### Community 77 - "ResourceDetailScreen.svelte"
Cohesion: 0.10
Nodes (16): actionError, actionName, actionOpen, actionParams, actions, app, canAction, canDelete (+8 more)

### Community 79 - "Provider"
Cohesion: 0.30
Nodes (11): NewNotifyProvider(), BrokerBackend, DNSBackend, DriveBackend, GitBackend, NotifyBackend, ObjectStoreBackend, SQLBackend (+3 more)

### Community 80 - "testing.T"
Cohesion: 0.08
Nodes (57): NewRandomToken(), PKCEChallenge(), NewTokenService(), TestPQCLIWorkflow(), runCLITest(), TestConfigCryptoCommandsEndToEnd(), TestStorageCommandsEndToEnd(), writeCLITestFile() (+49 more)

### Community 81 - "PortalApi"
Cohesion: 0.16
Nodes (3): ApiError, PortalApi, PortalApiOptions

### Community 82 - "IdentityApplicationScreen.svelte"
Cohesion: 0.12
Nodes (12): accessKind, accessOpen, actions, app, canManage, client, { ctrl }, groupOptions (+4 more)

### Community 83 - "Env"
Cohesion: 0.06
Nodes (98): APIClient, APIError, commandRun, Config, Env, Globals, Profile, stringListFlag (+90 more)

### Community 84 - "net/http.Client"
Cohesion: 0.15
Nodes (23): TestArchiveWriteExtractChecksumAndTraversal(), TestResolveGitHubReleaseLatestFilterAndChecksum(), ArchiveName(), BuildRelease(), ChecksumFor(), ChecksumsName(), ExtractArchive(), headerTime() (+15 more)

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
Cohesion: 0.08
Nodes (24): New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverMountsFilesAndSecretFiles(), TestDriverPortStabilityAndDistinctResources(), writeFileMode() (+16 more)

### Community 98 - "_Mqtt5"
Cohesion: 0.13
Nodes (11): TestRuntimeArtemisCluster, cross_node(), _Mqtt5, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+3 more)

### Community 102 - "newACMEConfig"
Cohesion: 0.17
Nodes (6): newACMEConfig(), TestACMESetupInitializesIssuer(), certmagicRuntime, certManager, Config, fakeCertManager

### Community 103 - "test_runtime_artemis_authelia_oidc.py"
Cohesion: 0.11
Nodes (17): render_env_example(), authelia_password_hash(), _b64_authelia(), main(), parse_args(), TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert() (+9 more)

### Community 104 - "Bootstrap"
Cohesion: 0.09
Nodes (19): Config, Options, Result, Bootstrap(), dirs(), LoadConfig(), TestBootstrapAndFirstRunSetup(), TestBootstrapExposesIngressDNSConfig() (+11 more)

### Community 105 - "clientToSvg"
Cohesion: 0.40
Nodes (6): clientToSvg(), onPointerDown(), onPointerMove(), onWheel(), zoomAt(), zoomCenter()

### Community 106 - "PlatformSettingsScreen.svelte"
Cohesion: 0.12
Nodes (11): actions, advancedError, advancedJson, app, canManage, { ctrl }, draft, meta (+3 more)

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
Cohesion: 0.05
Nodes (83): PruneOptions, PruneReport, repo, RepoConfig, Snapshot, SnapshotFile, SnapshotSummary, stateSource (+75 more)

### Community 126 - "newTestServer"
Cohesion: 0.33
Nodes (6): fakeJWT(), newTestServer(), TestProxyHealthAndLogoutInterception(), TestProxyInjectsAdminSessionAndCachesLogin(), TestProxyRequiresAutheliaHeadersAndAdminGroup(), TestProxyRestrictsSourceToInternalTLSGateway()

### Community 127 - "architecture.go"
Cohesion: 0.18
Nodes (11): archEdgeGeometry(), buildArchitecture(), layerRank(), healthPresentation(), unitPresentation(), ArchEdge, archEdgeSpec, ArchitectureData (+3 more)

### Community 128 - "ArchitectureScreen.svelte"
Cohesion: 0.40
Nodes (4): actions, app, { ctrl }, selectedNode

### Community 130 - "server/session.go"
Cohesion: 0.19
Nodes (8): csrfMatches(), newOIDCStateStore(), randomToken(), oidcFlowState, oidcStateStore, Session, sessionStore, User

### Community 131 - "types.go"
Cohesion: 0.21
Nodes (6): lifecycleWriteArchive(), TestSystemInstallStatusUpdateRollbackProviderCLI(), CheckHealth(), HealthURL(), RenderSystemdUnit(), WriteSystemdUnit()

### Community 132 - "configcrypt.go"
Cohesion: 0.12
Nodes (40): decodeMetaLine(), Decrypt(), decryptDataKey(), decryptDotenv(), decryptJSON(), decryptJSONValue(), decryptYAML(), detectEncryptedFormat() (+32 more)

### Community 133 - "OrganizationProjectScreen.svelte"
Cohesion: 0.17
Nodes (9): actions, app, canDelete, canWrite, createOpen, { ctrl }, groups, newName (+1 more)

### Community 134 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

### Community 137 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.67
Nodes (3): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile()

### Community 139 - ".handleRoleCreate"
Cohesion: 0.15
Nodes (9): ScopeAllowsAction(), ValidateScope(), hasPermission(), PermissionForAction(), ValidRole(), resourceRBACScope(), ScopeType, Action (+1 more)

### Community 141 - ".Record"
Cohesion: 0.11
Nodes (11): redact(), jsonUnmarshal(), normalizeName(), outputPort(), RoutesFromStore(), SyncLoop(), SyncOnce(), TestRoutesFromStoreOnlyPublicHostResourcesWithPorts() (+3 more)

### Community 143 - "OIDCManager"
Cohesion: 0.20
Nodes (7): oidcFlow, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), NewOIDCVerifier(), oidcManager

### Community 144 - "decodeJSON"
Cohesion: 0.12
Nodes (8): TestHashAndTokensAndServicePrincipal(), VerifyManagedIdentityKey(), HashSecret(), NewServicePrincipalSecret(), ValidGroupName(), ValidName(), decodeJSON(), localUserView

### Community 145 - "NewUID"
Cohesion: 0.12
Nodes (18): TestDynamicPublicHostResolution(), New(), NewWithOptions(), TestDNSServerServesAZoneRecords(), CanonicalResourceID(), NewUID(), TestCanonicalResourceID(), TestNewUIDFormatAndUniqueness() (+10 more)

### Community 146 - "New"
Cohesion: 0.12
Nodes (22): Config, New(), getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile() (+14 more)

### Community 148 - "Registry"
Cohesion: 0.20
Nodes (8): Plan, Registry, ResourceType, key(), caPlan(), applyServiceMetadata(), rtFor(), serviceMetadata

### Community 150 - "TestRuntimePKI"
Cohesion: 0.27
Nodes (3): _cert_serial(), _p12_serial(), TestRuntimePKI

### Community 151 - "newMFATest"
Cohesion: 0.20
Nodes (10): GenerateTOTPSecret(), hotp(), TestTOTPRFC6238AndAntiReplayStep(), TOTPCodeAt(), TOTPURI(), NewService(), newMFATest(), TestMFARateLimiterBlocksBruteForceAndResets() (+2 more)

### Community 152 - "ListSnapshots"
Cohesion: 0.27
Nodes (9): LatestSnapshot(), LatestSnapshotFor(), ListSnapshots(), SafetySnapshotDir(), safeVersion(), SnapshotDir(), SnapshotSafety(), SnapshotState() (+1 more)

### Community 153 - "RoleAssignment"
Cohesion: 0.27
Nodes (8): Authorize(), AuthorizeWithRoles(), InheritedScopes(), scopeMatches(), TestAuthorizeMatrixAndInheritance(), scanAssignments(), RoleAssignment, managedIdentityView

### Community 154 - "Principal"
Cohesion: 0.21
Nodes (5): Authenticator, Chain, Principal, bearerToken(), writeMFAError()

### Community 155 - "system_lifecycle.go"
Cohesion: 0.39
Nodes (8): commandRunner, cliLifecycleManager(), defaultGitHubRepo(), lifecycleFlags(), printJSON(), printStatus(), runSystemLifecycle(), NewManager()

### Community 156 - "Manager"
Cohesion: 0.39
Nodes (3): systemctl(), InstallConfig, Manager

### Community 157 - "net/http.ResponseWriter"
Cohesion: 0.16
Nodes (11): renderIdentityLogin(), decodeBase64Field(), setTransitETag(), writeTransitError(), expectedVaultVersion(), setVaultETag(), writeVaultError(), decodeJSONBody() (+3 more)

### Community 158 - "newTestService"
Cohesion: 0.50
Nodes (4): NewService(), newTestService(), TestVaultAADBindingTenantIsolationAndValidation(), TestVaultSetCRUDRevealHistoryAndRotation()

### Community 159 - ".ProviderInstall"
Cohesion: 0.50
Nodes (3): validVersion(), runtimeGOARCH(), runtimeGOOS()

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 964 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **45 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `.routes`, `NewUID`, `sync.Mutex`, `time.Time`, `go_pkg_strings`, `Server`, `Bootstrap`, `.resolveOrg`, `IdentityProvider`, `.handleRoleCreate`, `OIDCManager`, `decodeJSON`, `Principal`, `net/http.ResponseWriter`?**
  _High betweenness centrality (0.020) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `.routes` be split into smaller, more focused modules?**
  _Cohesion score 0.12159789288849868 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `Server` to `net/http.Request`, `Store`, `huma.go`, `Client`, `graphql.go`, `go_pkg_strings`, `main`, `architecture.go`, `server/session.go`, `OIDCManager`, `New`, `directoryClient`?**
  _High betweenness centrality (0.017) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0990990990990991 - nodes in this community are weakly interconnected._
- **Why does `Store` connect `Store` to `ts`, `NewUID`, `TransitKey`, `Resource`, `encoding/json.RawMessage`, `time.Time`, `go_pkg_strings`, `VaultSet`, `Server`, `testing.T`, `.Record`, `NewUID`, `newMFATest`, `RoleAssignment`, `newTestService`?**
  _High betweenness centrality (0.010) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10569105691056911 - nodes in this community are weakly interconnected._