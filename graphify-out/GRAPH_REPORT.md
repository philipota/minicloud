# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 401 files · ~319,398 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 61 file(s) not represented in the graph (top: .example 21, .container 19, (none) 9)

## Summary
- 3780 nodes · 12900 edges · 157 communities (113 shown, 44 thin omitted)
- Extraction: 83% EXTRACTED · 17% INFERRED · 0% AMBIGUOUS · INFERRED: 2199 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `9b0e36cf`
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
- routes/+page.svelte
- Client
- build_env
- TestApplications
- TestIdentityData
- testing.T
- OAuthClient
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
- volume.go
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
- identity/+page.svelte
- Provider
- testing.T
- PortalApi
- IdentityApplicationScreen.svelte
- Env
- New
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
- subprocess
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
- architecture_handlers.go
- configcrypt.go
- TestFoundation
- Allowlist
- DataTable.svelte
- ErrorState.svelte
- TestUnpackLayerExtractsAndRejectsTraversal
- .vaultRequest
- .handleRoleCreate
- .test_artemis_mqtt5_qos2_tls_wss_console_auth_and_app_owned_data
- RoutesFromStore
- .test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth
- commands_storage_test.go
- mockOIDC
- CanonicalResourceID
- New
- testWriter
- newTransitTest
- ref_svelte
- TestRuntimePKI
- newMFATest
- cookieWriter
- RoleAssignment
- Principal
- .record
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

## Communities (157 total, 44 thin omitted)

### Community 0 - ".routes"
Cohesion: 0.10
Nodes (12): VerifyManagedIdentityKey(), HashSecret(), NewServicePrincipalSecret(), ValidGroupName(), ValidName(), validAppRole(), validMappingGroup(), validateRedirectURI() (+4 more)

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
Cohesion: 0.13
Nodes (9): renderIdentityLogin(), portalContentType(), writeGraphQLError(), writeAPIError(), writeAPIErrorFields(), writeJSON(), csrfMatches(), identityLoginData (+1 more)

### Community 5 - "Store"
Cohesion: 0.17
Nodes (17): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+9 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.06
Nodes (18): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+10 more)

### Community 7 - ".Run"
Cohesion: 0.12
Nodes (11): TestDynamicPublicHostResolution(), jsonUnmarshal(), New(), NewWithOptions(), normalizeName(), TestDNSServerServesAZoneRecords(), Handler, Options (+3 more)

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
Nodes (29): ActionResult, LogsResult, apiCodeForStatus(), apiRequestFromContext(), apiSessionFromContext(), newAPIError(), newHumaError(), requireAPIAdminContext() (+21 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.07
Nodes (28): StatusSnapshot, SystemInfo, {
    label,
    value,
    note,
    percent,
    icon = "activity",
  }, meterTone, pct, startPolling(), onVisibility(), tick() (+20 more)

### Community 14 - "Client"
Cohesion: 0.15
Nodes (9): Client, CPUInfo, DiskInfo, MemoryInfo, SystemInfo, UnitStatus, New(), listUnitsOutput (+1 more)

### Community 15 - "build_env"
Cohesion: 0.04
Nodes (16): build_env(), render_template(), authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), make_env_file() (+8 more)

### Community 18 - "testing.T"
Cohesion: 0.24
Nodes (21): newDirectoryClient(), newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo() (+13 more)

### Community 19 - "OAuthClient"
Cohesion: 0.22
Nodes (8): TokenService, hashToken(), principalFromToken(), scanToken(), scanOAuthClient(), OAuthClient, Token, rowScanner

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchNode, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "NewUID"
Cohesion: 0.09
Nodes (45): Logger, Registry, main(), NewLogger(), TestAuditRedactionAndFilter(), setup(), NewTokenService(), OpenController() (+37 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.07
Nodes (37): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+29 more)

### Community 25 - "TransitKey"
Cohesion: 0.09
Nodes (27): scanTransitKey(), aeadForKeyType(), deriveEncryptionMaterial(), deriveWrapKey(), keyFingerprint(), keyFingerprintFromSealed(), keySize(), newKeyMaterial() (+19 more)

### Community 26 - "os"
Cohesion: 0.08
Nodes (20): apply_host_config(), main(), parse_args(), planned_actions(), main(), parse_args(), collect_quadlet_sources(), install_quadlets() (+12 more)

### Community 27 - "graphql.go"
Cohesion: 0.16
Nodes (6): gqlIdentity(), gqlUser(), graphQLOperationType(), graphQLQueryDepth(), graphQLSelectionDepth(), graphQLRequest

### Community 28 - "validate.py"
Cohesion: 0.13
Nodes (5): contains_secret(), main(), parse_args(), verify_repo(), TestEndToEnd

### Community 29 - "Resource"
Cohesion: 0.08
Nodes (24): redact(), specString(), jsonDiff(), zoneDomain(), notifyMaps(), notifyOutputs(), matchesResourceQuery(), scanOperation() (+16 more)

### Community 30 - "portal_agent.py"
Cohesion: 0.10
Nodes (9): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer, FakeRunner, TestPortalAgent (+1 more)

### Community 31 - ".Install"
Cohesion: 0.06
Nodes (78): commandRunner, cliLifecycleManager(), defaultGitHubRepo(), lifecycleFlags(), printJSON(), printStatus(), runSystemLifecycle(), lifecycleWriteArchive() (+70 more)

### Community 32 - "errorMessage"
Cohesion: 0.11
Nodes (20): goto(), apiFetch(), errorMessage(), MeResponse, unauthorizedHandler(), choose(), error, filtered (+12 more)

### Community 33 - "api.ts"
Cohesion: 0.07
Nodes (30): vitest@5.1.2, ActionResult, ApiError, APIErrorEnvelope, apiJSON(), ApiJSONOptions, ArchitectureData, ArchLayer (+22 more)

### Community 34 - "Server"
Cohesion: 0.30
Nodes (5): Config, Server, session, jwtExpiry(), New()

### Community 35 - "Client"
Cohesion: 0.07
Nodes (21): NewClient(), resourcePath(), mustJSONRes(), TestProviderExtendedResourcesSchemaAndClient(), TestProviderSchemaAndClientLifecycle(), APIError, Application, ApplicationCreated (+13 more)

### Community 36 - "Server"
Cohesion: 0.29
Nodes (7): New(), newRoute(), TestRoutesProxyByHostAndRemove(), TestUpdateRoutesCertRetryAndRemoval(), TestUpdateRoutesDiffAndProxy(), route, Server

### Community 37 - "sync.Mutex"
Cohesion: 0.09
Nodes (26): cliTestServer, identityRecorded, identityServer, mfaRecorded, recordedRequest, reviewCLIServer, transitRecorded, vaultRecorded (+18 more)

### Community 38 - "pq.go"
Cohesion: 0.09
Nodes (50): readPQAssociatedData(), readPQInput(), runPQ(), writePQOutput(), writeLocalJSON(), aeadForCipher(), associatedDataDigest(), chunkAAD() (+42 more)

### Community 39 - "encoding/json.RawMessage"
Cohesion: 0.10
Nodes (27): oidcFlow, oidcFlowClaims, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups() (+19 more)

### Community 40 - "volume.go"
Cohesion: 0.13
Nodes (36): runStorage(), atomicWrite(), Check(), countObjectFiles(), deriveKey(), ExportPath(), GC(), InitVolume() (+28 more)

### Community 41 - "time.Time"
Cohesion: 0.09
Nodes (18): ConsumeRecoveryHash(), GenerateRecoveryCodes(), HashRecoveryCode(), normalizeRecoveryCode(), TestRecoveryCodesAreOneUseHashes(), VerifyTOTP(), secretRef(), password() (+10 more)

### Community 45 - "render.py"
Cohesion: 0.09
Nodes (9): copy_tree(), load_env_file(), load_secrets_dir(), render_env_example(), render_file(), render_tree(), main(), parse_args() (+1 more)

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
Cohesion: 0.06
Nodes (27): AgentError, oidcClaims, tlsConfig, Manifest, applyServiceMetadata(), platformServices(), ensurePort(), envOr() (+19 more)

### Community 56 - "ResourceCreateScreen.svelte"
Cohesion: 0.11
Nodes (15): actions, app, canWrite, createdUid, { ctrl }, group, groups, name (+7 more)

### Community 57 - "routes/+page.svelte"
Cohesion: 0.05
Nodes (51): UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  }, status, unitIcon (+43 more)

### Community 68 - "VaultSet"
Cohesion: 0.13
Nodes (17): scanVaultSet(), deriveSetKey(), keyFingerprint(), mustUID(), NewService(), normalizeEntries(), nowUTC(), setAAD() (+9 more)

### Community 69 - "account/+page.svelte"
Cohesion: 0.07
Nodes (36): getMe(), logout(), handleLogout(), initials, loggingOut, { me, onclose }, { onmenu, onsearch }, title (+28 more)

### Community 70 - "main"
Cohesion: 0.21
Nodes (12): Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy(), ensurePort() (+4 more)

### Community 71 - "Server"
Cohesion: 0.08
Nodes (16): HasAllScopes(), IsKnownScope(), NormalizeScopes(), ScopeAllowed(), ScopeLabel(), splitScope(), VerifySecret(), HashOpaqueToken() (+8 more)

### Community 72 - "Store"
Cohesion: 0.04
Nodes (36): TestHashAndTokensAndServicePrincipal(), AuthenticateServicePrincipal(), NewUID(), TestAppRolesAndMappingsCRUD(), TestBackfillLocalUserGroupsMigratesLegacyGroups(), TestDirectoryBlocks(), TestEffectiveGroupsNestedClaimsAndCycles(), TestUpdateUserProfileAndDeletePrincipalCleanup() (+28 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "Server"
Cohesion: 0.21
Nodes (5): gqlBool(), gqlInt(), gqlService(), gqlString(), Server

### Community 77 - "ResourceDetailScreen.svelte"
Cohesion: 0.10
Nodes (16): actionError, actionName, actionOpen, actionParams, actions, app, canAction, canDelete (+8 more)

### Community 78 - "identity/+page.svelte"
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
Nodes (99): APIClient, APIError, commandRun, Config, Env, Globals, Profile, stringListFlag (+91 more)

### Community 84 - "New"
Cohesion: 0.15
Nodes (7): buildCSP(), contentTypeFor(), isBlockedStatic(), isSPARoute(), loadErrorTemplate(), loadIndexHTML(), New()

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
Cohesion: 0.06
Nodes (31): Plan, ResourceType, caPlan(), rtFor(), New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir() (+23 more)

### Community 98 - "_Mqtt5"
Cohesion: 0.18
Nodes (9): TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run(), TestRuntimeArtemisCluster, cross_node(), _Mqtt5, _utf8() (+1 more)

### Community 102 - "newACMEConfig"
Cohesion: 0.17
Nodes (6): newACMEConfig(), TestACMESetupInitializesIssuer(), certmagicRuntime, certManager, Config, fakeCertManager

### Community 103 - "subprocess"
Cohesion: 0.17
Nodes (13): _ready(), _totp(), _ready(), _free_port(), _ready(), _ready(), _ready(), _images_ready() (+5 more)

### Community 104 - "Bootstrap"
Cohesion: 0.12
Nodes (15): Config, Options, Result, Bootstrap(), dirs(), LoadConfig(), TestBootstrapAndFirstRunSetup(), TestBootstrapExposesIngressDNSConfig() (+7 more)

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
Cohesion: 0.09
Nodes (46): PruneOptions, PruneReport, repo, RepoConfig, Snapshot, SnapshotFile, SnapshotSummary, stateSource (+38 more)

### Community 126 - "newTestServer"
Cohesion: 0.17
Nodes (11): newTestServer(), TestProxyCachesHawtioLoginAndInterceptsAuthRoutes(), TestProxyRequiresAutheliaHeadersAndAdminGroup(), TestProxyRestrictsSourceToInternalTLSGateway(), fakeJWT(), newTestServer(), TestProxyHealthAndLogoutInterception(), TestProxyInjectsAdminSessionAndCachesLogin() (+3 more)

### Community 127 - "architecture.go"
Cohesion: 0.24
Nodes (11): archEdgeGeometry(), buildArchitecture(), layerRank(), healthPresentation(), unitPresentation(), ArchEdge, archEdgeSpec, ArchitectureData (+3 more)

### Community 128 - "ArchitectureScreen.svelte"
Cohesion: 0.40
Nodes (4): actions, app, { ctrl }, selectedNode

### Community 130 - "server/session.go"
Cohesion: 0.24
Nodes (7): newOIDCStateStore(), randomToken(), oidcFlowState, oidcStateStore, Session, sessionStore, User

### Community 131 - "architecture_handlers.go"
Cohesion: 0.25
Nodes (14): architectureDependencies(), architectureEffectiveExposure(), architectureEndpointProtocol(), architectureEndpoints(), architectureNodeID(), architecturePort(), architectureRelativePath(), architectureSpecMap() (+6 more)

### Community 132 - "configcrypt.go"
Cohesion: 0.12
Nodes (39): decodeMetaLine(), Decrypt(), decryptDataKey(), decryptDotenv(), decryptJSON(), decryptJSONValue(), decryptYAML(), detectEncryptedFormat() (+31 more)

### Community 134 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

### Community 137 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.67
Nodes (3): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile()

### Community 138 - ".vaultRequest"
Cohesion: 0.36
Nodes (3): expectedVaultVersion(), setVaultETag(), writeVaultError()

### Community 139 - ".handleRoleCreate"
Cohesion: 0.14
Nodes (14): ScopeAllowsAction(), ValidateScope(), Authorize(), AuthorizeWithRoles(), hasPermission(), InheritedScopes(), PermissionForAction(), scopeMatches() (+6 more)

### Community 140 - ".test_artemis_mqtt5_qos2_tls_wss_console_auth_and_app_owned_data"
Cohesion: 0.22
Nodes (6): TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia(), make_jwt()

### Community 141 - "RoutesFromStore"
Cohesion: 0.33
Nodes (6): normalizeHost(), outputPort(), RoutesFromStore(), SyncLoop(), SyncOnce(), TestRoutesFromStoreOnlyPublicHostResourcesWithPorts()

### Community 142 - ".test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth"
Cohesion: 0.36
Nodes (6): _free_port(), TestRuntimeSSO, authorize(), curl(), make_cert(), run()

### Community 143 - "commands_storage_test.go"
Cohesion: 0.60
Nodes (5): TestPQCLIWorkflow(), runCLITest(), TestConfigCryptoCommandsEndToEnd(), TestStorageCommandsEndToEnd(), writeCLITestFile()

### Community 144 - "mockOIDC"
Cohesion: 0.40
Nodes (4): cloneValues(), newMockOIDC(), mockCode, mockOIDC

### Community 145 - "CanonicalResourceID"
Cohesion: 0.50
Nodes (4): CanonicalResourceID(), TestCanonicalResourceID(), TestContainerAppSecretsEnvAndFileMounts(), TestKeyVaultUpdatePropagatesToContainerApp()

### Community 146 - "New"
Cohesion: 0.17
Nodes (16): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+8 more)

### Community 148 - "newTransitTest"
Cohesion: 0.33
Nodes (5): NewService(), newTransitTest(), TestTransitDerivedAndConvergentEncryption(), TestTransitInvalidInputsAndVersionConflict(), TestTransitKeyLifecycleEncryptDecryptAADAndRotation()

### Community 150 - "TestRuntimePKI"
Cohesion: 0.27
Nodes (3): _cert_serial(), _p12_serial(), TestRuntimePKI

### Community 151 - "newMFATest"
Cohesion: 0.25
Nodes (8): GenerateTOTPSecret(), hotp(), TestTOTPRFC6238AndAntiReplayStep(), TOTPCodeAt(), TOTPURI(), TestMFARateLimiterBlocksBruteForceAndResets(), TestTOTPEnrollmentVerifyRecoveryRotateAndDisable(), totpCodeForTest()

### Community 153 - "RoleAssignment"
Cohesion: 0.47
Nodes (3): scanAssignments(), RoleAssignment, managedIdentityView

### Community 154 - "Principal"
Cohesion: 0.14
Nodes (11): Authenticator, Chain, Principal, bearerToken(), itoa(), formClientCredentials(), serverBearerToken(), writeMFAError() (+3 more)

### Community 157 - ".record"
Cohesion: 0.32
Nodes (3): decodeBase64Field(), setTransitETag(), writeTransitError()

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 964 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **44 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `.routes`, `net/http.Request`, `NewUID`, `sync.Mutex`, `encoding/json.RawMessage`, `time.Time`, `go_pkg_strings`, `Store`, `Server`, `Bootstrap`, `.resolveOrg`, `IdentityProvider`, `.vaultRequest`, `.handleRoleCreate`, `Principal`, `.record`?**
  _High betweenness centrality (0.019) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `.routes` be split into smaller, more focused modules?**
  _Cohesion score 0.10269650028686174 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `Server` to `net/http.Request`, `Store`, `huma.go`, `Client`, `TransitKey`, `graphql.go`, `Server`, `Client`, `encoding/json.RawMessage`, `go_pkg_strings`, `New`, `architecture.go`, `server/session.go`, `New`?**
  _High betweenness centrality (0.008) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0990990990990991 - nodes in this community are weakly interconnected._
- **Why does `Store` connect `Store` to `.Run`, `OAuthClient`, `NewUID`, `TransitKey`, `Resource`, `encoding/json.RawMessage`, `time.Time`, `go_pkg_strings`, `VaultSet`, `testing.T`, `RoutesFromStore`, `newTransitTest`, `RoleAssignment`?**
  _High betweenness centrality (0.008) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10520487264673312 - nodes in this community are weakly interconnected._