# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 251 files · ~166,766 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2354 nodes · 7216 edges · 101 communities (65 shown, 36 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 1023 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `7b98457e`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Server
- portal_agent.py
- installer.py
- ci.yml
- .Ensure
- portal/internal/catalog/catalog.go
- cert_renew.py
- Server
- provider-opentofu/resources.go
- _Mqtt5
- test_runtime_artemis_authelia_oidc.py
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
- TestHashAndTokensAndServicePrincipal
- validate.py
- Resource
- render.py
- portal_agent.py
- web/src/routes/+layout.svelte
- identity/+page.svelte
- _MockOidc
- Client
- Server
- Engine
- api
- .Apply
- Registry
- scanOperation
- TestHostConfig
- TestSecurity
- MockGitHub
- TestPortal
- net/http.Client
- portal/src/routes/+page.svelte
- cert_bootstrap.sh
- portal/package.json
- bootstrap.go
- arp-homelab.sh
- backup.sh
- silo_init.sh
- step_ca_init.sh
- SystemInfo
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
- subprocess
- actionResource
- tsconfig.json
- .humaGetService
- +layout.ts
- mockOIDC
- Create
- Store
- .humaStatus
- newTestServer
- server/session.go
- SessionStore
- time.Duration
- status.py
- config.go
- directoryClient
- github.com/philipota/arp-homelab/cloud
- TestInstallIntegration
- architectureOutput
- TestQuadletmanAndApps
- apiEnvelopeError
- TestGraphifyProject
- portal/tsconfig.json
- TestUnpackLayerExtractsAndRejectsTraversal
- TestRepoHygiene
- TestProjectSkills
- portal/src/routes/+layout.svelte
- portal/src/routes/+layout.ts
- refreshAll

## God Nodes (most connected - your core abstractions)
1. `Store` - 104 edges
2. `Server` - 85 edges
3. `Server` - 76 edges
4. `build_env()` - 58 edges
5. `writeJSON()` - 54 edges
6. `Resource` - 53 edges
7. `writeErr()` - 52 edges
8. `render_template()` - 37 edges
9. `NewUID()` - 33 edges
10. `Operation` - 31 edges

## Surprising Connections (you probably didn't know these)
- `New()` --calls--> `buildCSP()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/frontend.go
- `New()` --calls--> `loadIndexHTML()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/frontend.go
- `TestValidateScope()` --calls--> `ValidateScope()`  [INFERRED]
  cloud/internal/domain/id_test.go → cloud/internal/domain/id.go
- `TestValidName()` --calls--> `ValidName()`  [INFERRED]
  cloud/internal/domain/id_test.go → cloud/internal/domain/id.go
- `TestPortalRouteServesHTMLAndKeepsAPIJSON404()` --calls--> `newEnv()`  [INFERRED]
  cloud/internal/server/portal_test.go → cloud/internal/server/server_test.go

## Import Cycles
- None detected.

## Communities (101 total, 36 thin omitted)

### Community 0 - "Server"
Cohesion: 0.05
Nodes (43): Principal, VerifyManagedIdentityKey(), ValidateScope(), ValidName(), Authorize(), AuthorizeWithRoles(), hasPermission(), InheritedScopes() (+35 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.10
Nodes (11): Agent, AgentError, make_handler(), _authorized(), _body_json(), do_GET(), do_POST(), _error() (+3 more)

### Community 2 - "installer.py"
Cohesion: 0.11
Nodes (26): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+18 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - ".Ensure"
Cohesion: 0.10
Nodes (20): New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverPortStabilityAndDistinctResources(), NewPortAllocator(), fakeRuntime (+12 more)

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.08
Nodes (30): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+22 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "Server"
Cohesion: 0.09
Nodes (24): Config, cookieWriter, Server, session, Config, cookieWriter, artemisProxyHealthcheck(), envMap() (+16 more)

### Community 8 - "provider-opentofu/resources.go"
Cohesion: 0.18
Nodes (14): Provider(), applyResourceState(), importPassthrough(), metaOf(), putGeneric(), resourceGeneric(), resourceGroupPrincipal(), resourceProject() (+6 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "test_runtime_artemis_authelia_oidc.py"
Cohesion: 0.11
Nodes (18): authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert() (+10 more)

### Community 11 - "pathlib"
Cohesion: 0.09
Nodes (5): TestArchifyArchitecture, TestBackup, TestNotify, TestPrekProject, TestRestore

### Community 12 - "huma.go"
Cohesion: 0.11
Nodes (13): apiCodeForStatus(), newHumaError(), apiContextKey, directoryGroupsOutput, directoryUsersOutput, IdentityDirectoryInfo, identityOutput, IdentityProviderInfo (+5 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.07
Nodes (34): SystemInfo, UnitList, formatBytes(), formatDateTime(), formatUptime(), healthClass(), healthLabel(), healthLabels (+26 more)

### Community 14 - "Client"
Cohesion: 0.20
Nodes (8): ActionResult, Client, LogsResult, UnitStatus, New(), listUnitsOutput, unitActionOutput, unitLogsOutput

### Community 15 - "build_env"
Cohesion: 0.06
Nodes (9): build_env(), render_template(), TestRenderAndSecrets, TestRuntimeArtemisCluster, TestRuntimeAutheliaConfig, TestRuntimeCaddy, TestRuntimeQuadlet, _client_block() (+1 more)

### Community 18 - "testing.T"
Cohesion: 0.15
Nodes (32): TestValidateScope(), TestValidName(), TestResourceJSONContract(), TestOperationLifecycleAndIdempotency(), TestPortalRouteServesHTMLAndKeepsAPIJSON404(), TestVersionIsNonEmpty(), newTestServer(), TestProxyCachesHawtioLoginAndInterceptsAuthRoutes() (+24 more)

### Community 19 - "requireAPIAdminContext"
Cohesion: 0.28
Nodes (5): apiRequestFromContext(), apiSessionFromContext(), newAPIError(), requireAPIAdminContext(), emptyInput

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.06
Nodes (35): ArchEdge, ArchitectureData, edgeTouches(), neighborIds(), edges, startPolling(), onVisibility(), tick() (+27 more)

### Community 22 - "NewUID"
Cohesion: 0.06
Nodes (63): Logger, Options, Result, main(), NewLogger(), TestAuditRedactionAndFilter(), setup(), NewTokenService() (+55 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.06
Nodes (39): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+31 more)

### Community 26 - "os"
Cohesion: 0.08
Nodes (20): apply_host_config(), main(), parse_args(), planned_actions(), main(), parse_args(), collect_quadlet_sources(), install_quadlets() (+12 more)

### Community 27 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.19
Nodes (10): Authenticator, Chain, TokenService, TestHashAndTokensAndServicePrincipal(), HashSecret(), VerifySecret(), AuthenticateServicePrincipal(), bearerToken() (+2 more)

### Community 29 - "Resource"
Cohesion: 0.09
Nodes (18): redact(), jsonDiff(), zoneDomain(), TestResourceStoreLifecycleAndStaleGeneration(), testProvider, Operation, Resource, ResourceStatus (+10 more)

### Community 30 - "render.py"
Cohesion: 0.14
Nodes (11): copy_tree(), load_env_file(), load_secrets_dir(), render_file(), render_tree(), main(), parse_args(), contains_secret() (+3 more)

### Community 31 - "portal_agent.py"
Cohesion: 0.10
Nodes (9): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer, FakeRunner, TestPortalAgent (+1 more)

### Community 32 - "web/src/routes/+layout.svelte"
Cohesion: 0.08
Nodes (25): { onmenu, onsearch }, title, choose(), error, filtered, inputEl, loading, onkeydown() (+17 more)

### Community 33 - "identity/+page.svelte"
Cohesion: 0.07
Nodes (28): apiFetch(), DirectoryGroup, DirectoryListResponse, DirectoryUser, errorMessage(), IdentityResponse, unauthorizedHandler(), { message, title = "Indisponible", onretry } (+20 more)

### Community 34 - "_MockOidc"
Cohesion: 0.18
Nodes (3): _free_port(), _MockOidc, TestRuntimeSilo

### Community 35 - "Client"
Cohesion: 0.08
Nodes (18): NewClient(), resourcePath(), configureProvider(), TestProviderSchemaAndClientLifecycle(), APIError, Client, Group, Operation (+10 more)

### Community 36 - "Server"
Cohesion: 0.23
Nodes (6): route, Server, session, remoteIP(), Allowlist, cacheEntry

### Community 37 - "Engine"
Cohesion: 0.16
Nodes (6): autonomy, Engine, Report, ReconcileReport, fakeRunner, OSRunner

### Community 38 - "api"
Cohesion: 0.14
Nodes (22): addGroupMember(), api(), createAssignment(), createCustomRole(), createGroup(), createPrincipalGroup(), createProject(), createResource() (+14 more)

### Community 39 - ".Apply"
Cohesion: 0.15
Nodes (18): oidcFlowClaims, OIDCIdentity, parseGroups(), schema(), compile(), decodeMap(), defaultsObj(), Definitions() (+10 more)

### Community 40 - "Registry"
Cohesion: 0.36
Nodes (5): Plan, Registry, ResourceType, key(), rtFor()

### Community 41 - "scanOperation"
Cohesion: 0.14
Nodes (8): jsonUnmarshal(), normalizeName(), scanToken(), scanOperation(), scanResource(), Handler, Token, rowScanner

### Community 45 - "TestPortal"
Cohesion: 0.07
Nodes (3): render_env_example(), TestPortal, TestSilo

### Community 46 - "net/http.Client"
Cohesion: 0.24
Nodes (6): OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), NewOIDCVerifier(), oidcManager

### Community 47 - "portal/src/routes/+page.svelte"
Cohesion: 0.04
Nodes (43): assignments, audit, bearer, busy, catalog, clientId, clientSecret, createdSecret (+35 more)

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 50 - "portal/package.json"
Cohesion: 0.08
Nodes (32): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+24 more)

### Community 51 - "bootstrap.go"
Cohesion: 0.07
Nodes (22): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, buildCSP(), contentTypeFor(), isBlockedStatic() (+14 more)

### Community 56 - "SystemInfo"
Cohesion: 0.40
Nodes (5): CPUInfo, DiskInfo, MemoryInfo, SystemInfo, systemOutput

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

### Community 71 - "subprocess"
Cohesion: 0.11
Nodes (15): make_env(), TestCutover, _ready(), _ready(), _ready(), _ready(), _ready(), _cert_serial() (+7 more)

### Community 72 - "actionResource"
Cohesion: 0.25
Nodes (8): actionResource(), enableIdentity(), putDNSRecord(), putVaultSecret(), resourcePath(), revealSecret(), rotateSecret(), rotateVaultSecret()

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - ".humaGetService"
Cohesion: 0.40
Nodes (4): etag(), getServiceInput, getServiceOutput, serviceDetailBody

### Community 76 - "mockOIDC"
Cohesion: 0.18
Nodes (5): newFakeAgent(), newMockOIDC(), fakeAgent, mockCode, mockOIDC

### Community 77 - "Create"
Cohesion: 0.20
Nodes (10): main(), usage(), Create(), isBackedUpFile(), readPassphrase(), Restore(), safeJoin(), mustWrite() (+2 more)

### Community 78 - "Store"
Cohesion: 0.07
Nodes (29): CanonicalResourceID(), TestCanonicalResourceID(), scanAssignments(), scanPrincipal(), TestIdentityTokensSettingsSecrets(), TestOrgHierarchyTenantScoped(), mkRes(), mustUID() (+21 more)

### Community 80 - "newTestServer"
Cohesion: 0.40
Nodes (5): fakeJWT(), newTestServer(), TestProxyHealthAndLogoutInterception(), TestProxyInjectsAdminSessionAndCachesLogin(), TestProxyRequiresAutheliaHeadersAndAdminGroup()

### Community 81 - "server/session.go"
Cohesion: 0.16
Nodes (12): oidcFlow, Condition, ResourceLock, jwtExpiry(), pkcePair(), newOIDCStateStore(), randomToken(), oidcFlowState (+4 more)

### Community 82 - "SessionStore"
Cohesion: 0.27
Nodes (6): SessionStore, WebSession, NewManagedIdentityKey(), pkce(), randomB64(), sessionHash()

### Community 83 - "time.Duration"
Cohesion: 0.21
Nodes (11): NewSessionStore(), newDirectoryClient(), loadErrorTemplate(), newHTTPClient(), newOIDCManager(), New(), newSessionStore(), newStatusProvider() (+3 more)

### Community 84 - "status.py"
Cohesion: 0.20
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 85 - "config.go"
Cohesion: 0.31
Nodes (10): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+2 more)

### Community 91 - "apiEnvelopeError"
Cohesion: 0.33
Nodes (3): apiEnvelopeError, apiErrorBody, apiErrorEnvelope

### Community 94 - "portal/tsconfig.json"
Cohesion: 0.29
Nodes (6): compilerOptions, paths, contentMappers, extends, include, $app/tsconfig

### Community 97 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.67
Nodes (3): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile()

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 643 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **36 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `portal/internal/catalog/catalog.go`, `Server`, `huma.go`, `Client`, `requireAPIAdminContext`, `net/http.Client`, `bootstrap.go`, `.humaGetService`, `.humaStatus`, `server/session.go`, `time.Duration`, `config.go`, `directoryClient`?**
  _High betweenness centrality (0.016) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.05107427869858809 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `Server` to `NewUID`, `net/http.Client`, `bootstrap.go`, `mockOIDC`, `SessionStore`?**
  _High betweenness centrality (0.012) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0990990990990991 - nodes in this community are weakly interconnected._
- **Why does `Resource` connect `Resource` to `Server`, `NewUID`, `Engine`, `.Apply`, `scanOperation`, `bootstrap.go`, `Store`, `server/session.go`?**
  _High betweenness centrality (0.009) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10569105691056911 - nodes in this community are weakly interconnected._