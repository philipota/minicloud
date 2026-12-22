# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 258 files · ~183,045 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2529 nodes · 7655 edges · 126 communities (79 shown, 47 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 1065 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `95423630`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Server
- portal_agent.py
- installer.py
- ci.yml
- New
- portal/internal/catalog/catalog.go
- cert_renew.py
- Server
- Portal.svelte
- _Mqtt5
- .test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth
- pathlib
- huma.go
- routes/+page.svelte
- Client
- build_env
- TestApplications
- TestIdentityData
- testing.T
- requireAPIAdminContext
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
- portal_agent.py
- TestHashAndTokensAndServicePrincipal
- web/src/routes/+layout.svelte
- identity/+page.svelte
- _MockOidc
- Client
- Server
- time.Time
- api
- .Apply
- setURL
- .Run
- TestHostConfig
- TestSecurity
- MockGitHub
- TestPortal
- provider-opentofu/resources.go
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
- TestHashAndTokensAndServicePrincipal
- tsconfig.json
- graphql.go
- +layout.ts
- sync.Mutex
- architecture.go
- Store
- Server
- testing.T
- server/session.go
- main
- ResourceType
- argparse
- applyLocation
- directoryClient
- github.com/philipota/arp-homelab/cloud
- TestInstallIntegration
- TestQuadletmanAndApps
- TestUnpackLayerExtractsAndRejectsTraversal
- apiEnvelopeError
- buildCloudProjects
- TestGraphifyProject
- portal/tsconfig.json
- iconKind
- fakeRuntime
- TestRepoHygiene
- TestProjectSkills
- portal/src/routes/+layout.svelte
- portal/src/routes/+layout.ts
- Service
- .architectureData
- validate.py
- clientToSvg
- .Run
- buildLayout
- New
- Server
- endpointBadgeWidth
- buildEdgeLayouts
- clearSelection
- onNodeKeydown
- Bootstrap
- Allowlist
- scanAssignments
- graphQLSelectionDepth
- LoadConfig
- gqlIdentity
- TestArchifyArchitecture
- make_env
- TestPrekProject
- cookieWriter
- cookieWriter
- TestRuntimePodman

## God Nodes (most connected - your core abstractions)
1. `Store` - 106 edges
2. `Server` - 90 edges
3. `Server` - 76 edges
4. `Resource` - 67 edges
5. `build_env()` - 58 edges
6. `writeJSON()` - 57 edges
7. `writeErr()` - 55 edges
8. `render_template()` - 37 edges
9. `NewUID()` - 36 edges
10. `api()` - 34 edges

## Surprising Connections (you probably didn't know these)
- `TestValidateScope()` --calls--> `ValidateScope()`  [INFERRED]
  cloud/internal/domain/id_test.go → cloud/internal/domain/id.go
- `TestValidName()` --calls--> `ValidName()`  [INFERRED]
  cloud/internal/domain/id_test.go → cloud/internal/domain/id.go
- `newTestPortal()` --calls--> `New()`  [INFERRED]
  portal/internal/server/server_test.go → portal/internal/server/server.go
- `TestAuditRedactionAndFilter()` --calls--> `NewLogger()`  [INFERRED]
  cloud/internal/audit/audit_test.go → cloud/internal/audit/audit.go
- `TestHashAndTokensAndServicePrincipal()` --calls--> `NewTokenService()`  [INFERRED]
  cloud/internal/auth/auth_test.go → cloud/internal/auth/tokens.go

## Import Cycles
- None detected.

## Communities (126 total, 47 thin omitted)

### Community 0 - "Server"
Cohesion: 0.10
Nodes (32): Principal, VerifyManagedIdentityKey(), HashSecret(), NewServicePrincipalSecret(), ValidateScope(), ValidName(), Authorize(), AuthorizeWithRoles() (+24 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.06
Nodes (14): Agent, AgentError, make_handler(), _authorized(), _body_json(), do_GET(), do_POST(), _error() (+6 more)

### Community 2 - "installer.py"
Cohesion: 0.11
Nodes (26): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+18 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - "New"
Cohesion: 0.27
Nodes (7): New(), TestDriverEnsureObserveDeleteIsolation(), TestDriverMountsFilesAndSecretFiles(), TestDriverPortStabilityAndDistinctResources(), NewPortAllocator(), PortAllocator, portState

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.05
Nodes (50): oidcFlow, OIDCIdentity, OIDCManager, OIDCVerifier, SessionStore, WebSession, File, ListFilter (+42 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "Server"
Cohesion: 0.19
Nodes (5): New(), TestRoutesProxyByHostAndRemove(), Config, route, Server

### Community 8 - "Portal.svelte"
Cohesion: 0.02
Nodes (73): activeResource, activityLoading, allGroups, architecture, architectureLoading, architectureMode, architectureSelectedId, assignments (+65 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - ".test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth"
Cohesion: 0.36
Nodes (6): _free_port(), TestRuntimeSSO, authorize(), curl(), make_cert(), run()

### Community 11 - "pathlib"
Cohesion: 0.09
Nodes (16): copy_tree(), TestBackup, TestNotify, TestRestore, _ready(), _totp(), _ready(), _free_port() (+8 more)

### Community 12 - "huma.go"
Cohesion: 0.07
Nodes (20): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, architectureOutput, directoryGroupsOutput, directoryUsersOutput, getServiceInput (+12 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.06
Nodes (46): StatusSnapshot, SystemInfo, UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  } (+38 more)

### Community 14 - "Client"
Cohesion: 0.15
Nodes (10): ActionResult, Client, CPUInfo, DiskInfo, LogsResult, MemoryInfo, SystemInfo, systemOutput (+2 more)

### Community 15 - "build_env"
Cohesion: 0.06
Nodes (14): build_env(), render_template(), authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), TestRenderAndSecrets (+6 more)

### Community 18 - "testing.T"
Cohesion: 0.24
Nodes (21): newDirectoryClient(), newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo() (+13 more)

### Community 19 - "requireAPIAdminContext"
Cohesion: 0.28
Nodes (5): apiRequestFromContext(), apiSessionFromContext(), newAPIError(), requireAPIAdminContext(), emptyInput

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchNode, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "NewUID"
Cohesion: 0.17
Nodes (32): Logger, Registry, main(), NewLogger(), OpenController(), OpenServer(), TestBootstrapAndFirstRunSetup(), NewRegistry() (+24 more)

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
Cohesion: 0.19
Nodes (3): redact(), scanOperation(), TestResourceStoreLifecycleAndStaleGeneration()

### Community 29 - "Resource"
Cohesion: 0.11
Nodes (19): specString(), jsonDiff(), password(), zoneDomain(), testProvider, Operation, Resource, ResourceStatus (+11 more)

### Community 30 - "portal_agent.py"
Cohesion: 0.30
Nodes (6): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer

### Community 31 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.13
Nodes (14): main(), usage(), TestAuditRedactionAndFilter(), setup(), Create(), initStateDB(), isBackedUpFile(), readPassphrase() (+6 more)

### Community 32 - "web/src/routes/+layout.svelte"
Cohesion: 0.08
Nodes (25): { onmenu, onsearch }, title, choose(), error, filtered, inputEl, loading, onkeydown() (+17 more)

### Community 33 - "identity/+page.svelte"
Cohesion: 0.05
Nodes (45): ActionResult, ApiError, APIErrorEnvelope, apiFetch(), apiJSON(), ApiJSONOptions, ArchitectureData, ArchLayer (+37 more)

### Community 34 - "_MockOidc"
Cohesion: 0.18
Nodes (3): _free_port(), _MockOidc, TestRuntimeSilo

### Community 35 - "Client"
Cohesion: 0.11
Nodes (14): NewClient(), resourcePath(), TestProviderSchemaAndClientLifecycle(), APIError, Client, Group, Operation, Project (+6 more)

### Community 36 - "Server"
Cohesion: 0.13
Nodes (10): contentTypeFor(), isBlockedStatic(), isSPARoute(), graphQLOperationType(), writeGraphQLError(), Server, writeAPIError(), writeAPIErrorFields() (+2 more)

### Community 37 - "time.Time"
Cohesion: 0.14
Nodes (16): NewUID(), openTest(), TestOrgHierarchyTenantScoped(), mkRes(), seedOrg(), TestTwoTenantsSameResourceNamesAndScopedList(), parseTS(), Export() (+8 more)

### Community 38 - "api"
Cohesion: 0.14
Nodes (26): addGroupMember(), api(), createAssignment(), createCustomRole(), createGroup(), createPrincipalGroup(), createProject(), createResource() (+18 more)

### Community 39 - ".Apply"
Cohesion: 0.20
Nodes (16): oidcFlowClaims, schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults() (+8 more)

### Community 40 - "setURL"
Cohesion: 0.22
Nodes (13): architecturePath(), clearResourceSearch(), handleResourceSearchInput(), loadResourceSearch(), navigate(), openResourceList(), openShell(), openViewResourcesForCurrentGroup() (+5 more)

### Community 41 - ".Run"
Cohesion: 0.20
Nodes (5): jsonUnmarshal(), New(), normalizeName(), TestDNSServerServesAZoneRecords(), Handler

### Community 45 - "TestPortal"
Cohesion: 0.06
Nodes (7): render_env_example(), TestPortal, TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run(), TestSilo

### Community 46 - "provider-opentofu/resources.go"
Cohesion: 0.16
Nodes (15): configureProvider(), Provider(), applyResourceState(), importPassthrough(), metaOf(), putGeneric(), resourceGeneric(), resourceGroupPrincipal() (+7 more)

### Community 47 - "Architecture.svelte"
Cohesion: 0.06
Nodes (23): activeEdgeIds, ArchEdge, ArchEndpoint, ArchGraph, ArchNode, cloudRegion, dragStart, {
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
  } (+15 more)

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 50 - "portal/package.json"
Cohesion: 0.08
Nodes (32): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+24 more)

### Community 51 - "bootstrap.go"
Cohesion: 0.06
Nodes (30): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, architectureEffectiveExposure(), architectureEndpointProtocol(), architectureEndpoints() (+22 more)

### Community 56 - "refreshResourceCollections"
Cohesion: 0.28
Nodes (9): actionResource(), addDNSRecord(), enableIdentity(), refreshResourceCollections(), resourcePath(), revealSecret(), rotateSecret(), rotateVaultSecretValue() (+1 more)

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

### Community 72 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.15
Nodes (12): Authenticator, Chain, TokenService, TestHashAndTokensAndServicePrincipal(), VerifySecret(), AuthenticateServicePrincipal(), bearerToken(), hashToken() (+4 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "graphql.go"
Cohesion: 0.22
Nodes (4): gqlBool(), gqlInt(), gqlService(), gqlString()

### Community 76 - "sync.Mutex"
Cohesion: 0.15
Nodes (7): autonomy, Engine, newFakeAgent(), newMockOIDC(), fakeAgent, mockCode, mockOIDC

### Community 77 - "architecture.go"
Cohesion: 0.23
Nodes (9): archEdgeGeometry(), buildArchitecture(), layerRank(), ArchEdge, archEdgeSpec, ArchitectureData, ArchLayer, ArchNode (+1 more)

### Community 78 - "Store"
Cohesion: 0.10
Nodes (12): scanPrincipal(), TestIdentityTokensSettingsSecrets(), mustUID(), TestOperationsLocksAndAudit(), isUnique(), nowUTC(), ts(), ManagedIdentity (+4 more)

### Community 79 - "Server"
Cohesion: 0.32
Nodes (5): Config, Server, session, jwtExpiry(), New()

### Community 80 - "testing.T"
Cohesion: 0.07
Nodes (39): NewTokenService(), CanonicalResourceID(), TestCanonicalResourceID(), TestNewUIDFormatAndUniqueness(), TestValidateScope(), TestValidName(), TestResourceJSONContract(), TestOperationLifecycleAndIdempotency() (+31 more)

### Community 81 - "server/session.go"
Cohesion: 0.21
Nodes (8): pkcePair(), newOIDCStateStore(), randomToken(), oidcFlowState, oidcStateStore, Session, sessionStore, User

### Community 82 - "main"
Cohesion: 0.21
Nodes (12): Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy(), ensurePort() (+4 more)

### Community 83 - "ResourceType"
Cohesion: 0.29
Nodes (5): Plan, ResourceType, key(), caPlan(), rtFor()

### Community 84 - "argparse"
Cohesion: 0.08
Nodes (14): apply_host_config(), main(), parse_args(), planned_actions(), load_env_file(), load_secrets_dir(), render_file(), render_tree() (+6 more)

### Community 85 - "applyLocation"
Cohesion: 0.22
Nodes (9): applyLocation(), handleTypeSearchInput(), loadArchitecture(), loadResourceActivity(), loadResourceDetail(), loadTypeResources(), openResource(), openType() (+1 more)

### Community 86 - "directoryClient"
Cohesion: 0.29
Nodes (5): directoryClient, DirectoryGroup, DirectoryGroupRef, DirectoryMember, DirectoryUser

### Community 90 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.40
Nodes (4): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile(), RegistryPreparer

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
Nodes (13): ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), fakeRuntime, BackupManager, FileMount, ObservedState, Port (+5 more)

### Community 102 - "Service"
Cohesion: 0.35
Nodes (3): TestSecretsCryptoAndIsolation(), Secret, Service

### Community 103 - ".architectureData"
Cohesion: 0.33
Nodes (4): UnitStatus, healthPresentation(), unitPresentation(), listUnitsOutput

### Community 104 - "validate.py"
Cohesion: 0.36
Nodes (4): contains_secret(), main(), parse_args(), verify_repo()

### Community 105 - "clientToSvg"
Cohesion: 0.40
Nodes (6): clientToSvg(), onPointerDown(), onPointerMove(), onWheel(), zoomAt(), zoomCenter()

### Community 106 - ".Run"
Cohesion: 0.18
Nodes (6): Config, fakePreparer, fakeRunner, ImagePreparer, OSRunner, Runner

### Community 108 - "New"
Cohesion: 0.20
Nodes (5): New(), buildCSP(), loadErrorTemplate(), loadIndexHTML(), New()

### Community 110 - "endpointBadgeWidth"
Cohesion: 0.33
Nodes (7): endpointBadgeText(), endpointBadgeWidth(), endpointBadgeX(), endpointCenterX(), endpointCount(), endpointSummary(), hasEndpointVisibility()

### Community 114 - "Bootstrap"
Cohesion: 0.33
Nodes (6): Options, Result, Bootstrap(), dirs(), post(), TestFoundationEndToEnd()

### Community 115 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

### Community 118 - "LoadConfig"
Cohesion: 0.50
Nodes (4): ensurePort(), envOr(), LoadConfig(), parseBool()

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 722 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **47 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `portal/internal/catalog/catalog.go`, `huma.go`, `Client`, `requireAPIAdminContext`, `bootstrap.go`, `graphql.go`, `Server`, `server/session.go`, `directoryClient`, `.architectureData`, `New`, `gqlIdentity`?**
  _High betweenness centrality (0.017) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.09820089955022489 - nodes in this community are weakly interconnected._
- **Why does `build_env()` connect `build_env` to `_Mqtt5`, `.test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth`, `pathlib`, `os`, `TestPortal`, `TestRuntimePKI`, `argparse`, `TestInstallIntegration`, `validate.py`?**
  _High betweenness centrality (0.013) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0602322206095791 - nodes in this community are weakly interconnected._
- **Why does `TestIdentityData` connect `TestIdentityData` to `pathlib`?**
  _High betweenness centrality (0.007) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10520487264673312 - nodes in this community are weakly interconnected._