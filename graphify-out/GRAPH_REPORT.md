# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 334 files · ~241,890 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 3080 nodes · 9866 edges · 139 communities (92 shown, 47 thin omitted)
- Extraction: 84% EXTRACTED · 16% INFERRED · 0% AMBIGUOUS · INFERRED: 1605 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `c8ff6f0f`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- net/http.Request
- portal_agent.py
- installer.py
- ci.yml
- Server
- portal/internal/catalog/catalog.go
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
- NewUID
- hooks
- package.json
- TestFoundation
- os
- Service
- validate.py
- Operation
- test_runtime_artemis.py
- Resource
- CommandPalette.svelte
- identity/+page.svelte
- TestInstallIntegration
- Client
- .Handler
- sync.Mutex
- OIDCManager
- encoding/json.RawMessage
- requireAPIAdminContext
- OAuthClient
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
- .Apply
- account/+page.svelte
- Icon.svelte
- TestRuntimePKI
- TestHashAndTokensAndServicePrincipal
- tsconfig.json
- graphql.go
- +layout.ts
- directoryClient
- ResourceDetailScreen.svelte
- time.Time
- Provider
- testing.T
- PortalApi
- IdentityApplicationScreen.svelte
- Env
- argparse
- IdentityManagedIdentitiesScreen.svelte
- MiniCloudAuthClient
- github.com/philipota/arp-homelab/cloud
- graphql.go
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
- Service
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
- .architectureData
- portalTypes.ts
- IdentityUsersScreen.svelte
- IdentityGroupsScreen.svelte
- PlatformActivityScreen.svelte
- ResourcesScreen.svelte
- runtime.go
- OrganizationProjectsScreen.svelte
- OverviewScreen.svelte
- PlatformServicesScreen.svelte
- TestPortalAgent
- New
- testing.T
- OrganizationProjectScreen.svelte
- ArchitectureScreen.svelte
- TestRepoHygiene
- Session
- Create
- TestArchifyArchitecture
- TestPrekProject
- TestRuntimePodman
- DataTable.svelte
- ErrorState.svelte
- mockOIDC
- TestUnpackLayerExtractsAndRejectsTraversal

## God Nodes (most connected - your core abstractions)
1. `Server` - 146 edges
2. `Store` - 143 edges
3. `writeJSON()` - 91 edges
4. `writeErr()` - 88 edges
5. `Server` - 76 edges
6. `Resource` - 72 edges
7. `build_env()` - 58 edges
8. `NewUID()` - 44 edges
9. `ts()` - 43 edges
10. `Env` - 42 edges

## Surprising Connections (you probably didn't know these)
- `ConfigPath()` --calls--> `getenv()`  [INFERRED]
  cloud/internal/cli/config.go → portal/internal/config/config.go
- `pkcePair()` --calls--> `randomToken()`  [INFERRED]
  portal/internal/server/oidc.go → cloud/internal/cli/login.go
- `gqlService()` --references--> `Service`  [EXTRACTED]
  portal/internal/server/graphql.go → cloud/internal/catalog/catalog.go
- `choose()` --calls--> `goto()`  [INFERRED]
  portal/web/src/lib/components/CommandPalette.svelte → cloud/portal/src/lib/components/Sidebar.svelte
- `Run()` --calls--> `versionString()`  [INFERRED]
  cloud/internal/cli/app.go → cloud/internal/cli/system.go

## Import Cycles
- None detected.

## Communities (139 total, 47 thin omitted)

### Community 0 - "net/http.Request"
Cohesion: 0.06
Nodes (59): Principal, HasAllScopes(), IsKnownScope(), NormalizeScopes(), ScopeAllowed(), ScopeAllowsAction(), ScopeLabel(), splitScope() (+51 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.10
Nodes (11): Agent, AgentError, make_handler(), _authorized(), _body_json(), do_GET(), do_POST(), _error() (+3 more)

### Community 2 - "installer.py"
Cohesion: 0.10
Nodes (26): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+18 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - "Server"
Cohesion: 0.17
Nodes (6): randomToken(), contentTypeFor(), isBlockedStatic(), isSPARoute(), pkcePair(), Server

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.05
Nodes (48): authorizationCode, IdentityProvider, SessionStore, WebSession, File, ListFilter, SeedFile, Service (+40 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "Server"
Cohesion: 0.05
Nodes (37): New(), TestRoutesProxyByHostAndRemove(), Config, cookieWriter, Server, session, Config, route (+29 more)

### Community 8 - "Portal.svelte"
Cohesion: 0.08
Nodes (21): { title, description = "Écran en cours de migration." }, menuOpen, { title, query = "", tenantName = "", subscriptions = [], subscriptionUid = "", me, onsearch, onsubscription, onlogout, onmenu }, value, actions, api, app, base() (+13 more)

### Community 10 - "ScreenHeader.svelte"
Cohesion: 0.08
Nodes (18): { open = false, title = "Confirmer", message = "", confirmLabel = "Supprimer", onconfirm, oncancel }, panel, { open = false, title = "", onclose, children }, panel, { title = "Aucun élément", description = "", children }, { eyebrow = "", title, description = "", actionLabel = "", onaction, actionDisabled = false, children }, actions, app (+10 more)

### Community 11 - "pathlib"
Cohesion: 0.08
Nodes (15): copy_tree(), TestBackup, make_env(), TestCutover, TestNotify, TestRestore, _ready(), _ready() (+7 more)

### Community 12 - "huma.go"
Cohesion: 0.07
Nodes (20): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, architectureOutput, directoryGroupsOutput, directoryUsersOutput, getServiceInput (+12 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.05
Nodes (49): SystemInfo, UnitList, UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  } (+41 more)

### Community 14 - "Client"
Cohesion: 0.15
Nodes (10): ActionResult, Client, CPUInfo, DiskInfo, LogsResult, MemoryInfo, SystemInfo, systemOutput (+2 more)

### Community 15 - "build_env"
Cohesion: 0.05
Nodes (12): build_env(), render_env_example(), render_template(), TestPortal, curl_api(), make_cert(), run(), TestRuntimeAutheliaConfig (+4 more)

### Community 18 - "testing.T"
Cohesion: 0.26
Nodes (20): newDirectoryClient(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo(), mustDoClient() (+12 more)

### Community 19 - "context.Context"
Cohesion: 0.08
Nodes (18): AuthenticateServicePrincipal(), TestAppRolesAndMappingsCRUD(), TestBackfillLocalUserGroupsMigratesLegacyGroups(), TestDirectoryBlocks(), TestEffectiveGroupsNestedClaimsAndCycles(), TestUpdateUserProfileAndDeletePrincipalCleanup(), scanPrincipal(), TestIdentityTokensSettingsSecrets() (+10 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchitectureData, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "NewUID"
Cohesion: 0.12
Nodes (36): Options, Result, main(), NewLogger(), TestAuditRedactionAndFilter(), setup(), NewTokenService(), initStateDB() (+28 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.06
Nodes (39): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+31 more)

### Community 26 - "os"
Cohesion: 0.10
Nodes (16): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+8 more)

### Community 27 - "Service"
Cohesion: 0.09
Nodes (17): Logger, Registry, ResourceType, redact(), key(), rtFor(), mustUID(), TestOperationsLocksAndAudit() (+9 more)

### Community 28 - "validate.py"
Cohesion: 0.12
Nodes (5): contains_secret(), main(), parse_args(), verify_repo(), TestEndToEnd

### Community 29 - "Operation"
Cohesion: 0.16
Nodes (12): zoneDomain(), notifyMaps(), notifyOutputs(), testProvider, Condition, Operation, ResourceStatus, dnsZoneProvider (+4 more)

### Community 30 - "test_runtime_artemis.py"
Cohesion: 0.09
Nodes (17): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer, FakeRunner, TestRuntimeArtemisAutheliaOidc (+9 more)

### Community 31 - "Resource"
Cohesion: 0.17
Nodes (13): specString(), jsonDiff(), architectureEffectiveExposure(), architectureEndpointProtocol(), architectureEndpoints(), architecturePort(), architectureRelativePath(), architectureSpecMap() (+5 more)

### Community 32 - "CommandPalette.svelte"
Cohesion: 0.14
Nodes (13): { active = "overview", open = false, onnavigate, onclose }, goto(), items, choose(), error, filtered, inputEl, loading (+5 more)

### Community 33 - "identity/+page.svelte"
Cohesion: 0.05
Nodes (46): ActionResult, ApiError, APIErrorEnvelope, apiFetch(), apiJSON(), ApiJSONOptions, ArchLayer, ArchNode (+38 more)

### Community 35 - "Client"
Cohesion: 0.06
Nodes (29): NewClient(), resourcePath(), configureProvider(), Provider(), TestProviderSchemaAndClientLifecycle(), applyResourceState(), importPassthrough(), metaOf() (+21 more)

### Community 37 - "sync.Mutex"
Cohesion: 0.12
Nodes (18): cliTestServer, identityRecorded, identityServer, recordedRequest, reviewCLIServer, cliEnvForServer(), newCLITestServer(), TestCoreCommandsRequestMappingAndOutput() (+10 more)

### Community 38 - "OIDCManager"
Cohesion: 0.18
Nodes (8): oidcFlow, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), NewOIDCVerifier(), newOIDCManager(), oidcManager

### Community 39 - "encoding/json.RawMessage"
Cohesion: 0.16
Nodes (18): oidcFlowClaims, OIDCIdentity, parseGroups(), compile(), decodeMap(), defaultsObj(), Definitions(), Find() (+10 more)

### Community 40 - "requireAPIAdminContext"
Cohesion: 0.28
Nodes (5): apiRequestFromContext(), apiSessionFromContext(), newAPIError(), requireAPIAdminContext(), emptyInput

### Community 41 - "OAuthClient"
Cohesion: 0.13
Nodes (9): jsonUnmarshal(), normalizeName(), scanToken(), scanOAuthClient(), scanOperation(), scanResource(), Handler, OAuthClient (+1 more)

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
Cohesion: 0.06
Nodes (33): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, applyServiceMetadata(), platformServices(), containerAppSpec (+25 more)

### Community 56 - "ResourceCreateScreen.svelte"
Cohesion: 0.11
Nodes (15): actions, app, canWrite, createdUid, { ctrl }, group, groups, name (+7 more)

### Community 57 - "services/+page.svelte"
Cohesion: 0.07
Nodes (36): Service, ServiceDetail, filterAndSortServices(), priority(), ServiceFilterState, serviceSearchText(), ServiceStatusFilter, statusOf() (+28 more)

### Community 68 - ".Apply"
Cohesion: 0.26
Nodes (4): caPlan(), containerAppProvider, Observer, ObservedState

### Community 69 - "account/+page.svelte"
Cohesion: 0.07
Nodes (36): getMe(), logout(), handleLogout(), initials, loggingOut, { me, onclose }, { onmenu, onsearch }, title (+28 more)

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

### Community 72 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.18
Nodes (9): Authenticator, Chain, TokenService, TestHashAndTokensAndServicePrincipal(), VerifySecret(), bearerToken(), hashToken(), principalFromToken() (+1 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "graphql.go"
Cohesion: 0.22
Nodes (4): gqlBool(), gqlInt(), gqlService(), gqlString()

### Community 77 - "ResourceDetailScreen.svelte"
Cohesion: 0.10
Nodes (16): actionError, actionName, actionOpen, actionParams, actions, app, canAction, canDelete (+8 more)

### Community 78 - "time.Time"
Cohesion: 0.09
Nodes (22): CanonicalResourceID(), NewUID(), TestCanonicalResourceID(), TestContainerAppSecretsEnvAndFileMounts(), TestKeyVaultUpdatePropagatesToContainerApp(), TestProvidersCatalogSpecsSecretsAndPlan(), TestServiceVerticalsCatalogAndDNS(), TestResourceLifecycleLocksReplaceAndStale() (+14 more)

### Community 79 - "Provider"
Cohesion: 0.23
Nodes (13): mustProvider(), TestServiceCatalogHidesBackendsAndGroupsVersions(), NewNotifyProvider(), BrokerBackend, DNSBackend, DriveBackend, GitBackend, NotifyBackend (+5 more)

### Community 80 - "testing.T"
Cohesion: 0.13
Nodes (27): NewRandomToken(), PKCEChallenge(), hasStringClaim(), TestAppRolesMappingsClaimsAndBuiltinCLIClient(), TestTenantArchitectureGraphRelationshipsAndRBAC(), TestDirectoryCRUDManagedIdentityMembershipAndRBAC(), TestFirstClassGroupsAndCustomRoles(), TestManagedSystemIdentityLifecycleAndToken() (+19 more)

### Community 81 - "PortalApi"
Cohesion: 0.18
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

### Community 88 - "graphql.go"
Cohesion: 0.16
Nodes (6): gqlIdentity(), gqlUser(), graphQLOperationType(), graphQLQueryDepth(), graphQLSelectionDepth(), graphQLRequest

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
Cohesion: 0.11
Nodes (17): mustWrite(), New(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverMountsFilesAndSecretFiles(), TestDriverPortStabilityAndDistinctResources(), writeFileMode() (+9 more)

### Community 98 - "_Mqtt5"
Cohesion: 0.28
Nodes (5): TestRuntimeArtemisCluster, cross_node(), _Mqtt5, _utf8(), _varint()

### Community 103 - "generate_secrets"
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

### Community 120 - "runtime.go"
Cohesion: 0.13
Nodes (11): Plan, password(), ociCommand(), fakeRuntime, simpleProvider, BackupManager, FileMount, Port (+3 more)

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
Cohesion: 0.17
Nodes (9): New(), buildCSP(), loadErrorTemplate(), loadIndexHTML(), New(), newOIDCStateStore(), randomToken(), oidcFlowState (+1 more)

### Community 126 - "testing.T"
Cohesion: 0.08
Nodes (31): TestOutputJSONTableTSV(), TestNewUIDFormatAndUniqueness(), TestValidateScope(), TestValidGroupName(), TestValidName(), TestResourceJSONContract(), post(), TestFoundationEndToEnd() (+23 more)

### Community 127 - "OrganizationProjectScreen.svelte"
Cohesion: 0.17
Nodes (9): actions, app, canDelete, canWrite, createOpen, { ctrl }, groups, newName (+1 more)

### Community 128 - "ArchitectureScreen.svelte"
Cohesion: 0.40
Nodes (4): actions, app, { ctrl }, selectedNode

### Community 130 - "Session"
Cohesion: 0.30
Nodes (4): csrfMatches(), Session, sessionStore, User

### Community 131 - "Create"
Cohesion: 0.33
Nodes (6): Create(), isBackedUpFile(), readPassphrase(), Restore(), safeJoin(), TestBackupAndRestoreFullAndSelective()

### Community 137 - "mockOIDC"
Cohesion: 0.40
Nodes (4): cloneValues(), newMockOIDC(), mockCode, mockOIDC

### Community 138 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.67
Nodes (3): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile()

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 907 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **47 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `net/http.Request` to `Server`, `portal/internal/catalog/catalog.go`, `context.Context`, `NewUID`, `Service`, `.Handler`, `sync.Mutex`, `OIDCManager`, `bootstrap.go`, `time.Time`?**
  _High betweenness centrality (0.018) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `net/http.Request` be split into smaller, more focused modules?**
  _Cohesion score 0.05522388059701493 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `Server` to `net/http.Request`, `portal/internal/catalog/catalog.go`, `Server`, `huma.go`, `Client`, `Client`, `OIDCManager`, `requireAPIAdminContext`, `bootstrap.go`, `graphql.go`, `directoryClient`, `graphql.go`, `.architectureData`, `New`, `Session`?**
  _High betweenness centrality (0.010) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0990990990990991 - nodes in this community are weakly interconnected._
- **Why does `Store` connect `context.Context` to `NewUID`, `Service`, `encoding/json.RawMessage`, `OAuthClient`, `RoleAssignment`, `bootstrap.go`, `.Apply`, `TestHashAndTokensAndServicePrincipal`, `time.Time`, `testing.T`, `Service`, `Create`?**
  _High betweenness centrality (0.009) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.1014799154334038 - nodes in this community are weakly interconnected._