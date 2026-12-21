# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 242 files · ~160,025 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2287 nodes · 6844 edges · 109 communities (66 shown, 43 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 968 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `a5018b4b`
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
- main
- .Handler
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
- Load
- [id]/+page.svelte
- architecture/+page.svelte
- Store
- hooks
- package.json
- TestFoundation
- os
- Server
- validate.py
- context.Context
- TestSilo
- argparse
- web/src/routes/+layout.svelte
- identity/+page.svelte
- _MockOidc
- Client
- NewUID
- time.Time
- api
- .Apply
- TestHashAndTokensAndServicePrincipal
- TestHostConfig
- TestSecurity
- MockGitHub
- TestQuadletmanAndApps
- .architectureData
- portal/src/routes/+page.svelte
- cert_bootstrap.sh
- portal/package.json
- bootstrap.go
- arp-homelab.sh
- backup.sh
- silo_init.sh
- step_ca_init.sh
- RoleAssignment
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
- actionResource
- tsconfig.json
- Service
- +layout.ts
- mockOIDC
- Bootstrap
- Principal
- render.py
- testing.T
- server/session.go
- requireAPIAdminContext
- validate.py
- status.py
- SessionStore
- Server
- github.com/philipota/arp-homelab/cloud
- net/http.Client
- Server
- portal_agent.py
- Allowlist
- .Run
- SystemInfo
- portal/tsconfig.json
- TestInstallIntegration
- TestUnpackLayerExtractsAndRejectsTraversal
- TestRepoHygiene
- gqlIdentity
- portal/src/routes/+layout.svelte
- portal/src/routes/+layout.ts
- cookieWriter
- cookieWriter
- Server
- refreshAll
- .humaStatus
- TestArchifyArchitecture
- TestPrekProject

## God Nodes (most connected - your core abstractions)
1. `Store` - 97 edges
2. `Server` - 80 edges
3. `Server` - 76 edges
4. `build_env()` - 58 edges
5. `writeJSON()` - 54 edges
6. `writeErr()` - 50 edges
7. `Resource` - 44 edges
8. `render_template()` - 37 edges
9. `NewUID()` - 31 edges
10. `Operation` - 28 edges

## Surprising Connections (you probably didn't know these)
- `New()` --calls--> `buildPortalCSP()`  [INFERRED]
  cloud/internal/server/server.go → cloud/internal/server/portal.go
- `New()` --calls--> `buildCSP()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/frontend.go
- `New()` --calls--> `loadIndexHTML()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/frontend.go
- `RegisterAll()` --calls--> `schema()`  [INFERRED]
  cloud/internal/providers/catalog.go → cloud/internal/providers/common.go
- `setup()` --calls--> `RegisterAll()`  [INFERRED]
  cloud/internal/providers/providers_test.go → cloud/internal/providers/catalog.go

## Import Cycles
- None detected.

## Communities (109 total, 43 thin omitted)

### Community 0 - "Server"
Cohesion: 0.08
Nodes (33): Authenticator, Chain, Principal, VerifyManagedIdentityKey(), bearerToken(), TestValidateScope(), ValidateScope(), ValidName() (+25 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.06
Nodes (14): Agent, AgentError, make_handler(), _authorized(), _body_json(), do_GET(), do_POST(), _error() (+6 more)

### Community 2 - "installer.py"
Cohesion: 0.14
Nodes (22): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+14 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - ".Ensure"
Cohesion: 0.07
Nodes (23): mustWrite(), New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverPortStabilityAndDistinctResources(), writeFileMode() (+15 more)

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.09
Nodes (29): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+21 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "main"
Cohesion: 0.13
Nodes (19): Config, Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy() (+11 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "test_runtime_artemis_authelia_oidc.py"
Cohesion: 0.09
Nodes (19): render_env_example(), authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), TestRuntimeArtemisAutheliaOidc, curl_api() (+11 more)

### Community 11 - "pathlib"
Cohesion: 0.09
Nodes (15): TestBackup, make_env(), TestCutover, TestNotify, TestRestore, _ready(), _ready(), _ready() (+7 more)

### Community 12 - "huma.go"
Cohesion: 0.07
Nodes (19): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, apiEnvelopeError, architectureOutput, directoryGroupsOutput, directoryUsersOutput (+11 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.06
Nodes (46): StatusSnapshot, SystemInfo, UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  } (+38 more)

### Community 14 - "Client"
Cohesion: 0.24
Nodes (6): ActionResult, Client, LogsResult, New(), unitActionOutput, unitLogsOutput

### Community 15 - "build_env"
Cohesion: 0.05
Nodes (10): build_env(), render_template(), TestPortal, TestRenderAndSecrets, TestRuntimeArtemisCluster, TestRuntimeAutheliaConfig, TestRuntimeCaddy, TestRuntimeQuadlet (+2 more)

### Community 18 - "testing.T"
Cohesion: 0.19
Nodes (22): newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo(), mustDoClient() (+14 more)

### Community 19 - "Load"
Cohesion: 0.17
Nodes (17): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+9 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchNode, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "Store"
Cohesion: 0.14
Nodes (32): Logger, NewLogger(), TestAuditRedactionAndFilter(), setup(), NewTokenService(), initStateDB(), OpenServer(), NewRegistry() (+24 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.07
Nodes (37): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+29 more)

### Community 25 - "TestFoundation"
Cohesion: 0.09
Nodes (3): TestFoundation, TestGraphifyProject, TestProjectSkills

### Community 26 - "os"
Cohesion: 0.10
Nodes (16): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+8 more)

### Community 27 - "Server"
Cohesion: 0.25
Nodes (5): New(), TestRoutesProxyByHostAndRemove(), Config, route, Server

### Community 29 - "context.Context"
Cohesion: 0.12
Nodes (15): redact(), jsonDiff(), zoneDomain(), scanOperation(), Operation, Resource, ResourceStatus, acceptProvider (+7 more)

### Community 31 - "argparse"
Cohesion: 0.18
Nodes (8): apply_host_config(), main(), parse_args(), planned_actions(), build_archive(), main(), sha256(), should_include()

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
Cohesion: 0.07
Nodes (25): NewClient(), resourcePath(), configureProvider(), Provider(), TestProviderSchemaAndClientLifecycle(), applyResourceState(), importPassthrough(), metaOf() (+17 more)

### Community 36 - "NewUID"
Cohesion: 0.15
Nodes (14): CanonicalResourceID(), NewUID(), TestIdentityTokensSettingsSecrets(), openTest(), TestOrgHierarchyTenantScoped(), mkRes(), mustUID(), seedOrg() (+6 more)

### Community 37 - "time.Time"
Cohesion: 0.13
Nodes (9): parseTS(), AuditEvent, Condition, ManagedIdentity, Project, ResourceGroup, ResourceLock, Setting (+1 more)

### Community 38 - "api"
Cohesion: 0.14
Nodes (22): addGroupMember(), api(), createAssignment(), createCustomRole(), createGroup(), createPrincipalGroup(), createProject(), createResource() (+14 more)

### Community 39 - ".Apply"
Cohesion: 0.20
Nodes (16): oidcFlowClaims, schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults() (+8 more)

### Community 40 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.18
Nodes (11): TokenService, TestHashAndTokensAndServicePrincipal(), HashSecret(), VerifySecret(), AuthenticateServicePrincipal(), hashToken(), NewServicePrincipalSecret(), scanToken() (+3 more)

### Community 46 - ".architectureData"
Cohesion: 0.33
Nodes (4): UnitStatus, healthPresentation(), unitPresentation(), listUnitsOutput

### Community 47 - "portal/src/routes/+page.svelte"
Cohesion: 0.05
Nodes (43): assignments, audit, bearer, busy, catalog, clientId, clientSecret, createdSecret (+35 more)

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 50 - "portal/package.json"
Cohesion: 0.08
Nodes (32): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+24 more)

### Community 51 - "bootstrap.go"
Cohesion: 0.07
Nodes (29): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, buildPortalCSP(), portalContentType(), buildCSP() (+21 more)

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

### Community 72 - "actionResource"
Cohesion: 0.25
Nodes (8): actionResource(), enableIdentity(), putDNSRecord(), putVaultSecret(), resourcePath(), revealSecret(), rotateSecret(), rotateVaultSecret()

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "Service"
Cohesion: 0.11
Nodes (13): Plan, Registry, ResourceType, key(), RegisterAll(), specString(), password(), rtFor() (+5 more)

### Community 76 - "mockOIDC"
Cohesion: 0.22
Nodes (4): newMockOIDC(), directoryClient, mockCode, mockOIDC

### Community 77 - "Bootstrap"
Cohesion: 0.16
Nodes (13): Options, Result, main(), usage(), Create(), isBackedUpFile(), readPassphrase(), Restore() (+5 more)

### Community 79 - "render.py"
Cohesion: 0.22
Nodes (7): copy_tree(), load_env_file(), load_secrets_dir(), render_file(), render_tree(), main(), parse_args()

### Community 80 - "testing.T"
Cohesion: 0.08
Nodes (30): TestCanonicalResourceID(), TestNewUIDFormatAndUniqueness(), TestValidName(), TestResourceJSONContract(), post(), TestFoundationEndToEnd(), TestOperationLifecycleAndIdempotency(), TestProvidersCatalogSpecsSecretsAndPlan() (+22 more)

### Community 81 - "server/session.go"
Cohesion: 0.20
Nodes (9): pkcePair(), csrfMatches(), newOIDCStateStore(), randomToken(), oidcFlowState, oidcStateStore, Session, sessionStore (+1 more)

### Community 82 - "requireAPIAdminContext"
Cohesion: 0.28
Nodes (5): apiRequestFromContext(), apiSessionFromContext(), newAPIError(), requireAPIAdminContext(), emptyInput

### Community 83 - "validate.py"
Cohesion: 0.36
Nodes (4): contains_secret(), main(), parse_args(), verify_repo()

### Community 84 - "status.py"
Cohesion: 0.19
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 85 - "SessionStore"
Cohesion: 0.24
Nodes (7): SessionStore, WebSession, NewManagedIdentityKey(), pkce(), NewSessionStore(), randomB64(), sessionHash()

### Community 88 - "net/http.Client"
Cohesion: 0.15
Nodes (9): oidcFlow, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups(), NewOIDCVerifier() (+1 more)

### Community 89 - "Server"
Cohesion: 0.44
Nodes (3): Server, session, jwtExpiry()

### Community 90 - "portal_agent.py"
Cohesion: 0.24
Nodes (6): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer

### Community 91 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

### Community 93 - "SystemInfo"
Cohesion: 0.33
Nodes (5): CPUInfo, DiskInfo, MemoryInfo, SystemInfo, systemOutput

### Community 94 - "portal/tsconfig.json"
Cohesion: 0.29
Nodes (6): compilerOptions, paths, contentMappers, extends, include, $app/tsconfig

### Community 97 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.67
Nodes (3): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile()

### Community 104 - "Server"
Cohesion: 0.19
Nodes (5): gqlBool(), gqlInt(), gqlService(), gqlString(), Server

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 635 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **43 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `Server`, `portal/internal/catalog/catalog.go`, `main`, `huma.go`, `Client`, `Load`, `Client`, `.apiAuthMiddleware`, `.architectureData`, `bootstrap.go`, `mockOIDC`, `server/session.go`, `requireAPIAdminContext`, `net/http.Client`, `SystemInfo`, `gqlIdentity`, `.humaStatus`?**
  _High betweenness centrality (0.020) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.07678286625655047 - nodes in this community are weakly interconnected._
- **Why does `New()` connect `Load` to `Server`, `portal/internal/catalog/catalog.go`, `main`, `Client`, `testing.T`, `context.Context`, `.apiAuthMiddleware`, `bootstrap.go`, `testing.T`, `server/session.go`, `Server`?**
  _High betweenness centrality (0.011) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0602322206095791 - nodes in this community are weakly interconnected._
- **Why does `build_env()` connect `build_env` to `_Mqtt5`, `test_runtime_artemis_authelia_oidc.py`, `pathlib`, `os`, `TestSilo`, `argparse`, `TestRuntimePKI`, `render.py`, `validate.py`, `status.py`, `TestInstallIntegration`?**
  _High betweenness centrality (0.008) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.13636363636363635 - nodes in this community are weakly interconnected._