# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 273 files · ~195,646 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2657 nodes · 8296 edges · 109 communities (69 shown, 40 thin omitted)
- Extraction: 85% EXTRACTED · 15% INFERRED · 0% AMBIGUOUS · INFERRED: 1216 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `fd6568d2`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Server
- portal_agent.py
- installer.py
- ci.yml
- Server
- portal/internal/catalog/catalog.go
- cert_renew.py
- Server
- Portal.svelte
- _Mqtt5
- context.Context
- pathlib
- huma.go
- routes/+page.svelte
- Client
- build_env
- TestApplications
- TestIdentityData
- testing.T
- newTestServer
- [id]/+page.svelte
- architecture/+page.svelte
- setup
- hooks
- package.json
- TestFoundation
- os
- Operation
- validate.py
- Resource
- test_runtime_artemis.py
- Create
- web/src/routes/+layout.svelte
- identity/+page.svelte
- TestInstallIntegration
- Client
- Bootstrap
- time.Time
- api
- .Apply
- setURL
- .Run
- TestHostConfig
- TestSecurity
- MockGitHub
- TestPortal
- RoleAssignment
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
- api.ts
- account/+page.svelte
- Icon.svelte
- TestRuntimePKI
- TestResourceStoreLifecycleAndStaleGeneration
- tsconfig.json
- graphql.go
- +layout.ts
- directoryClient
- NewIdentityProvider
- context.Context
- Provider
- testing.T
- time.Time
- IdentityProvider
- TestArchifyArchitecture
- argparse
- applyLocation
- TestPrekProject
- github.com/philipota/arp-homelab/cloud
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
- clientToSvg
- buildLayout
- New
- endpointBadgeWidth
- buildEdgeLayouts
- clearSelection
- onNodeKeydown

## God Nodes (most connected - your core abstractions)
1. `Server` - 121 edges
2. `Store` - 114 edges
3. `Server` - 76 edges
4. `writeJSON()` - 74 edges
5. `Resource` - 72 edges
6. `writeErr()` - 71 edges
7. `build_env()` - 58 edges
8. `NewUID()` - 41 edges
9. `api()` - 39 edges
10. `render_template()` - 37 edges

## Surprising Connections (you probably didn't know these)
- `gqlService()` --references--> `Service`  [EXTRACTED]
  portal/internal/server/graphql.go → cloud/internal/catalog/catalog.go
- `New()` --calls--> `buildPortalCSP()`  [INFERRED]
  cloud/internal/server/server.go → cloud/internal/server/portal.go
- `File` --references--> `Service`  [EXTRACTED]
  portal/internal/catalog/catalog.go → cloud/internal/catalog/catalog.go
- `cloneService()` --references--> `Service`  [EXTRACTED]
  portal/internal/catalog/catalog.go → cloud/internal/catalog/catalog.go
- `serviceEqual()` --references--> `Service`  [EXTRACTED]
  portal/internal/catalog/catalog.go → cloud/internal/catalog/catalog.go

## Import Cycles
- None detected.

## Communities (109 total, 40 thin omitted)

### Community 0 - "Server"
Cohesion: 0.07
Nodes (46): Authenticator, Chain, Principal, TestHashAndTokensAndServicePrincipal(), VerifyManagedIdentityKey(), HashSecret(), VerifySecret(), AuthenticateServicePrincipal() (+38 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.06
Nodes (14): Agent, AgentError, make_handler(), _authorized(), _body_json(), do_GET(), do_POST(), _error() (+6 more)

### Community 2 - "installer.py"
Cohesion: 0.11
Nodes (26): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+18 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - "Server"
Cohesion: 0.13
Nodes (8): contentTypeFor(), isBlockedStatic(), isSPARoute(), graphQLOperationType(), writeGraphQLError(), Server, writeJSON(), csrfMatches()

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.11
Nodes (26): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+18 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "Server"
Cohesion: 0.05
Nodes (36): New(), TestRoutesProxyByHostAndRemove(), Config, cookieWriter, Server, session, Config, route (+28 more)

### Community 8 - "Portal.svelte"
Cohesion: 0.02
Nodes (80): activeResource, activityLoading, allGroups, architecture, architectureLoading, architectureMode, architectureSelectedId, assignments (+72 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "context.Context"
Cohesion: 0.10
Nodes (10): scanPrincipal(), Export(), hclString(), label(), ManagedIdentity, Principal, RoleDefinition, BackupManager (+2 more)

### Community 11 - "pathlib"
Cohesion: 0.08
Nodes (14): TestBackup, make_env(), TestCutover, TestNotify, TestRestore, _ready(), _ready(), _ready() (+6 more)

### Community 12 - "huma.go"
Cohesion: 0.07
Nodes (29): ActionResult, LogsResult, apiCodeForStatus(), apiRequestFromContext(), apiSessionFromContext(), newAPIError(), newHumaError(), requireAPIAdminContext() (+21 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.07
Nodes (34): SystemInfo, UnitList, formatBytes(), formatDateTime(), formatUptime(), healthClass(), healthLabel(), healthLabels (+26 more)

### Community 14 - "Client"
Cohesion: 0.13
Nodes (10): Client, CPUInfo, DiskInfo, MemoryInfo, SystemInfo, UnitStatus, healthPresentation(), unitPresentation() (+2 more)

### Community 15 - "build_env"
Cohesion: 0.05
Nodes (20): build_env(), render_template(), authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), TestRenderAndSecrets (+12 more)

### Community 18 - "testing.T"
Cohesion: 0.17
Nodes (26): newDirectoryClient(), newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo() (+18 more)

### Community 19 - "newTestServer"
Cohesion: 0.15
Nodes (12): newTestServer(), TestProxyCachesHawtioLoginAndInterceptsAuthRoutes(), TestProxyHealthAndConfig(), TestProxyRequiresAutheliaHeadersAndAdminGroup(), TestProxyRestrictsSourceToInternalTLSGateway(), fakeJWT(), newTestServer(), TestProxyHealthAndLogoutInterception() (+4 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.06
Nodes (35): ArchEdge, ArchitectureData, edgeTouches(), neighborIds(), edges, startPolling(), onVisibility(), tick() (+27 more)

### Community 22 - "setup"
Cohesion: 0.19
Nodes (27): main(), NewLogger(), TestAuditRedactionAndFilter(), setup(), initStateDB(), OpenController(), OpenServer(), NewRegistry() (+19 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.06
Nodes (39): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+31 more)

### Community 26 - "os"
Cohesion: 0.08
Nodes (20): apply_host_config(), main(), parse_args(), planned_actions(), main(), parse_args(), collect_quadlet_sources(), install_quadlets() (+12 more)

### Community 27 - "Operation"
Cohesion: 0.11
Nodes (17): Logger, Registry, ResourceType, redact(), key(), RegisterAll(), schema(), applyServiceMetadata() (+9 more)

### Community 28 - "validate.py"
Cohesion: 0.12
Nodes (5): contains_secret(), main(), parse_args(), verify_repo(), TestEndToEnd

### Community 29 - "Resource"
Cohesion: 0.10
Nodes (18): specString(), jsonDiff(), zoneDomain(), notifyMaps(), notifyOutputs(), matchesResourceQuery(), testProvider, Resource (+10 more)

### Community 30 - "test_runtime_artemis.py"
Cohesion: 0.11
Nodes (11): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer, _totp(), _free_port() (+3 more)

### Community 31 - "Create"
Cohesion: 0.20
Nodes (10): main(), usage(), Create(), isBackedUpFile(), readPassphrase(), Restore(), safeJoin(), mustWrite() (+2 more)

### Community 32 - "web/src/routes/+layout.svelte"
Cohesion: 0.08
Nodes (25): { onmenu, onsearch }, title, choose(), error, filtered, inputEl, loading, onkeydown() (+17 more)

### Community 33 - "identity/+page.svelte"
Cohesion: 0.07
Nodes (28): apiFetch(), DirectoryGroup, DirectoryListResponse, DirectoryUser, errorMessage(), IdentityResponse, unauthorizedHandler(), { message, title = "Indisponible", onretry } (+20 more)

### Community 35 - "Client"
Cohesion: 0.06
Nodes (29): NewClient(), resourcePath(), configureProvider(), Provider(), TestProviderSchemaAndClientLifecycle(), applyResourceState(), importPassthrough(), metaOf() (+21 more)

### Community 36 - "Bootstrap"
Cohesion: 0.24
Nodes (7): Options, Result, Bootstrap(), dirs(), TestBootstrapAndFirstRunSetup(), post(), TestFoundationEndToEnd()

### Community 38 - "api"
Cohesion: 0.12
Nodes (29): addGroupMember(), api(), createAssignment(), createCustomRole(), createGroup(), createLocalUser(), createPrincipalGroup(), createProject() (+21 more)

### Community 39 - ".Apply"
Cohesion: 0.10
Nodes (24): oidcFlow, oidcFlowClaims, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups() (+16 more)

### Community 40 - "setURL"
Cohesion: 0.17
Nodes (16): architecturePath(), clearResourceSearch(), createSubscription(), handleResourceSearchInput(), loadResourceSearch(), navigate(), openResourceList(), openShell() (+8 more)

### Community 41 - ".Run"
Cohesion: 0.25
Nodes (3): jsonUnmarshal(), normalizeName(), Handler

### Community 45 - "TestPortal"
Cohesion: 0.06
Nodes (9): render_env_example(), TestPortal, _free_port(), TestRuntimeSSO, authorize(), curl(), make_cert(), run() (+1 more)

### Community 46 - "RoleAssignment"
Cohesion: 0.47
Nodes (3): scopeMatches(), scanAssignments(), RoleAssignment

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
Nodes (40): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, ScopeAllowed(), splitScope(), architectureEffectiveExposure() (+32 more)

### Community 56 - "refreshResourceCollections"
Cohesion: 0.24
Nodes (10): actionResource(), addDNSRecord(), enableIdentity(), publishNotify(), refreshResourceCollections(), resourcePath(), revealSecret(), rotateSecret() (+2 more)

### Community 57 - "services/+page.svelte"
Cohesion: 0.06
Nodes (38): UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  }, status, unitIcon (+30 more)

### Community 68 - "api.ts"
Cohesion: 0.08
Nodes (28): ActionResult, ApiError, APIErrorEnvelope, apiJSON(), ApiJSONOptions, ArchLayer, ArchNode, CPUInfo (+20 more)

### Community 69 - "account/+page.svelte"
Cohesion: 0.12
Nodes (22): getMe(), logout(), MeResponse, handleLogout(), initials, loggingOut, { me, onclose }, clearSession() (+14 more)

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

### Community 72 - "TestResourceStoreLifecycleAndStaleGeneration"
Cohesion: 0.17
Nodes (7): TokenService, hashToken(), scanToken(), scanResource(), TestResourceStoreLifecycleAndStaleGeneration(), Token, rowScanner

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "graphql.go"
Cohesion: 0.11
Nodes (9): gqlBool(), gqlIdentity(), gqlInt(), gqlService(), gqlString(), gqlUser(), graphQLQueryDepth(), graphQLSelectionDepth() (+1 more)

### Community 77 - "NewIdentityProvider"
Cohesion: 0.40
Nodes (3): keyIDFor(), LoadOrCreateSigningKey(), NewIdentityProvider()

### Community 78 - "context.Context"
Cohesion: 0.10
Nodes (18): TestIdentityTokensSettingsSecrets(), openTest(), TestOrgHierarchyTenantScoped(), mustUID(), seedOrg(), TestOperationsLocksAndAudit(), TestTwoTenantsSameResourceNamesAndScopedList(), isUnique() (+10 more)

### Community 79 - "Provider"
Cohesion: 0.35
Nodes (10): BrokerBackend, DNSBackend, DriveBackend, GitBackend, NotifyBackend, ObjectStoreBackend, SQLBackend, VaultBackend (+2 more)

### Community 80 - "testing.T"
Cohesion: 0.09
Nodes (43): NewRandomToken(), NewTokenService(), CanonicalResourceID(), NewUID(), TestCanonicalResourceID(), TestNewUIDFormatAndUniqueness(), TestValidateScope(), TestValidName() (+35 more)

### Community 81 - "time.Time"
Cohesion: 0.18
Nodes (10): Condition, pkcePair(), newOIDCStateStore(), randomToken(), builtinFlow, oidcFlowState, oidcStateStore, Session (+2 more)

### Community 82 - "IdentityProvider"
Cohesion: 0.15
Nodes (10): authorizationCode, IdentityProvider, SessionStore, WebSession, PKCEChallenge(), NewManagedIdentityKey(), pkce(), NewSessionStore() (+2 more)

### Community 84 - "argparse"
Cohesion: 0.11
Nodes (11): copy_tree(), load_env_file(), load_secrets_dir(), render_file(), render_tree(), main(), parse_args(), collect_status() (+3 more)

### Community 85 - "applyLocation"
Cohesion: 0.22
Nodes (9): applyLocation(), handleTypeSearchInput(), loadArchitecture(), loadResourceActivity(), loadResourceDetail(), loadTypeResources(), openResource(), openType() (+1 more)

### Community 90 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.67
Nodes (3): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile()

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
Nodes (21): New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverMountsFilesAndSecretFiles(), TestDriverPortStabilityAndDistinctResources(), NewPortAllocator() (+13 more)

### Community 102 - "Service"
Cohesion: 0.20
Nodes (6): Plan, password(), caPlan(), Secret, simpleProvider, Service

### Community 105 - "clientToSvg"
Cohesion: 0.40
Nodes (6): clientToSvg(), onPointerDown(), onPointerMove(), onWheel(), zoomAt(), zoomCenter()

### Community 108 - "New"
Cohesion: 0.11
Nodes (22): Config, New(), getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile() (+14 more)

### Community 110 - "endpointBadgeWidth"
Cohesion: 0.33
Nodes (7): endpointBadgeText(), endpointBadgeWidth(), endpointBadgeX(), endpointCenterX(), endpointCount(), endpointSummary(), hasEndpointVisibility()

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 735 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **40 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `Server`, `testing.T`, `setup`, `Operation`, `Bootstrap`, `.Apply`, `bootstrap.go`, `time.Time`, `IdentityProvider`?**
  _High betweenness centrality (0.014) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.06696230598669622 - nodes in this community are weakly interconnected._
- **Why does `Resource` connect `Resource` to `Server`, `Operation`, `time.Time`, `.Apply`, `.Run`, `bootstrap.go`, `TestResourceStoreLifecycleAndStaleGeneration`, `context.Context`, `testing.T`, `time.Time`, `Service`?**
  _High betweenness centrality (0.014) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0602322206095791 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `Server` to `Server`, `portal/internal/catalog/catalog.go`, `Server`, `huma.go`, `Client`, `Client`, `.Apply`, `bootstrap.go`, `graphql.go`, `directoryClient`, `time.Time`, `New`?**
  _High betweenness centrality (0.012) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10520487264673312 - nodes in this community are weakly interconnected._