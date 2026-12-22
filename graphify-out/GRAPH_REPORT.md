# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 252 files · ~168,467 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2369 nodes · 7307 edges · 110 communities (70 shown, 40 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 1037 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `838b7517`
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
- Operation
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
- TestSilo
- net/http.Client
- portal/src/routes/+page.svelte
- cert_bootstrap.sh
- portal/package.json
- bootstrap.go
- arp-homelab.sh
- backup.sh
- silo_init.sh
- step_ca_init.sh
- Server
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
- subprocess
- actionResource
- tsconfig.json
- graphql.go
- +layout.ts
- mockOIDC
- Create
- Store
- Bootstrap
- testing.T
- server/session.go
- SessionStore
- time.Duration
- status.py
- config.go
- directoryClient
- github.com/philipota/arp-homelab/cloud
- TestInstallIntegration
- Server
- TestQuadletmanAndApps
- apiEnvelopeError
- .handleGraphQL
- TestGraphifyProject
- portal/tsconfig.json
- Server
- TestUnpackLayerExtractsAndRejectsTraversal
- TestRepoHygiene
- TestProjectSkills
- portal/src/routes/+layout.svelte
- portal/src/routes/+layout.ts
- validate.py
- .architectureData
- Allowlist
- refreshAll
- RoleAssignment
- LoadConfig
- cookieWriter
- cookieWriter

## God Nodes (most connected - your core abstractions)
1. `Store` - 106 edges
2. `Server` - 85 edges
3. `Server` - 76 edges
4. `Resource` - 59 edges
5. `build_env()` - 58 edges
6. `writeJSON()` - 54 edges
7. `writeErr()` - 52 edges
8. `render_template()` - 37 edges
9. `NewUID()` - 34 edges
10. `Operation` - 33 edges

## Surprising Connections (you probably didn't know these)
- `New()` --calls--> `buildPortalCSP()`  [INFERRED]
  cloud/internal/server/server.go → cloud/internal/server/portal.go
- `TestBootstrapAndFirstRunSetup()` --calls--> `OpenServer()`  [INFERRED]
  cloud/internal/bootstrap/bootstrap_test.go → cloud/internal/bootstrap/bootstrap.go
- `RegisterAll()` --calls--> `schema()`  [INFERRED]
  cloud/internal/providers/catalog.go → cloud/internal/providers/common.go
- `TestValidateScope()` --calls--> `ValidateScope()`  [INFERRED]
  cloud/internal/domain/id_test.go → cloud/internal/domain/id.go
- `TestValidName()` --calls--> `ValidName()`  [INFERRED]
  cloud/internal/domain/id_test.go → cloud/internal/domain/id.go

## Import Cycles
- None detected.

## Communities (110 total, 40 thin omitted)

### Community 0 - "Server"
Cohesion: 0.10
Nodes (27): Authenticator, Chain, Principal, VerifyManagedIdentityKey(), bearerToken(), ValidateScope(), ValidName(), Authorize() (+19 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.06
Nodes (14): Agent, AgentError, make_handler(), _authorized(), _body_json(), do_GET(), do_POST(), _error() (+6 more)

### Community 2 - "installer.py"
Cohesion: 0.11
Nodes (26): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+18 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - ".Ensure"
Cohesion: 0.07
Nodes (25): mustWrite(), New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverMountsFilesAndSecretFiles(), TestDriverPortStabilityAndDistinctResources() (+17 more)

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.11
Nodes (26): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+18 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "main"
Cohesion: 0.21
Nodes (12): Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy(), ensurePort() (+4 more)

### Community 8 - "Operation"
Cohesion: 0.16
Nodes (11): Logger, redact(), scanOperation(), Deps, Operation, Manager, Service, Actioner (+3 more)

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
Cohesion: 0.05
Nodes (10): build_env(), render_template(), TestPortal, TestRenderAndSecrets, TestRuntimeArtemisCluster, TestRuntimeAutheliaConfig, TestRuntimeCaddy, TestRuntimeQuadlet (+2 more)

### Community 18 - "testing.T"
Cohesion: 0.27
Nodes (20): newDirectoryClient(), newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo() (+12 more)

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
Cohesion: 0.13
Nodes (39): main(), NewLogger(), TestAuditRedactionAndFilter(), setup(), NewTokenService(), initStateDB(), OpenController(), OpenServer() (+31 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.07
Nodes (37): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+29 more)

### Community 26 - "os"
Cohesion: 0.09
Nodes (16): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+8 more)

### Community 27 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.27
Nodes (8): TokenService, TestHashAndTokensAndServicePrincipal(), HashSecret(), VerifySecret(), AuthenticateServicePrincipal(), hashToken(), NewServicePrincipalSecret(), Token

### Community 29 - "Resource"
Cohesion: 0.10
Nodes (18): specString(), jsonDiff(), password(), zoneDomain(), testProvider, Resource, ResourceStatus, acceptProvider (+10 more)

### Community 30 - "render.py"
Cohesion: 0.15
Nodes (8): copy_tree(), load_env_file(), load_secrets_dir(), render_env_example(), render_file(), render_tree(), main(), parse_args()

### Community 31 - "portal_agent.py"
Cohesion: 0.15
Nodes (10): apply_host_config(), main(), parse_args(), planned_actions(), build_agent(), expand_tilde(), main(), make_server() (+2 more)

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
Nodes (29): NewClient(), resourcePath(), configureProvider(), Provider(), TestProviderSchemaAndClientLifecycle(), applyResourceState(), importPassthrough(), metaOf() (+21 more)

### Community 36 - "Server"
Cohesion: 0.32
Nodes (5): Config, Server, session, jwtExpiry(), New()

### Community 37 - "Engine"
Cohesion: 0.15
Nodes (8): autonomy, Engine, Report, AuditEvent, Condition, ReconcileReport, fakeRunner, OSRunner

### Community 38 - "api"
Cohesion: 0.14
Nodes (22): addGroupMember(), api(), createAssignment(), createCustomRole(), createGroup(), createPrincipalGroup(), createProject(), createResource() (+14 more)

### Community 39 - ".Apply"
Cohesion: 0.20
Nodes (16): oidcFlowClaims, schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults() (+8 more)

### Community 40 - "Registry"
Cohesion: 0.32
Nodes (6): Plan, Registry, ResourceType, key(), caPlan(), rtFor()

### Community 41 - "scanOperation"
Cohesion: 0.14
Nodes (7): jsonUnmarshal(), normalizeName(), scanToken(), scanResource(), TestResourceStoreLifecycleAndStaleGeneration(), Handler, rowScanner

### Community 46 - "net/http.Client"
Cohesion: 0.17
Nodes (9): oidcFlow, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups(), NewOIDCVerifier() (+1 more)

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
Nodes (22): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, buildPortalCSP(), portalContentType(), containerAppSpec (+14 more)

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

### Community 71 - "subprocess"
Cohesion: 0.11
Nodes (15): make_env(), TestCutover, _ready(), _ready(), _ready(), _ready(), _ready(), _cert_serial() (+7 more)

### Community 72 - "actionResource"
Cohesion: 0.25
Nodes (8): actionResource(), enableIdentity(), putDNSRecord(), putVaultSecret(), resourcePath(), revealSecret(), rotateSecret(), rotateVaultSecret()

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "graphql.go"
Cohesion: 0.14
Nodes (7): gqlBool(), gqlIdentity(), gqlInt(), gqlService(), gqlString(), gqlUser(), graphQLRequest

### Community 76 - "mockOIDC"
Cohesion: 0.16
Nodes (6): newFakeAgent(), newMockOIDC(), fakeAgent, mockCode, mockOIDC, testPortal

### Community 77 - "Create"
Cohesion: 0.33
Nodes (6): Create(), isBackedUpFile(), readPassphrase(), Restore(), safeJoin(), TestBackupAndRestoreFullAndSelective()

### Community 78 - "Store"
Cohesion: 0.08
Nodes (27): scanPrincipal(), TestIdentityTokensSettingsSecrets(), openTest(), TestOrgHierarchyTenantScoped(), mkRes(), mustUID(), seedOrg(), TestOperationsLocksAndAudit() (+19 more)

### Community 79 - "Bootstrap"
Cohesion: 0.20
Nodes (9): Options, Result, main(), usage(), Bootstrap(), dirs(), TestBootstrapAndFirstRunSetup(), post() (+1 more)

### Community 80 - "testing.T"
Cohesion: 0.09
Nodes (26): TestNewUIDFormatAndUniqueness(), TestValidateScope(), TestValidName(), TestResourceJSONContract(), TestOperationLifecycleAndIdempotency(), TestManagedSystemIdentityLifecycleAndToken(), TestPortalRouteServesHTMLAndKeepsAPIJSON404(), TestResourceAPIAsyncLocksAndSecrets() (+18 more)

### Community 81 - "server/session.go"
Cohesion: 0.18
Nodes (9): pkcePair(), csrfMatches(), newOIDCStateStore(), randomToken(), oidcFlowState, oidcStateStore, Session, sessionStore (+1 more)

### Community 82 - "SessionStore"
Cohesion: 0.27
Nodes (6): SessionStore, WebSession, NewManagedIdentityKey(), pkce(), randomB64(), sessionHash()

### Community 83 - "time.Duration"
Cohesion: 0.12
Nodes (16): NewSessionStore(), New(), buildCSP(), contentTypeFor(), isBlockedStatic(), isSPARoute(), loadErrorTemplate(), loadIndexHTML() (+8 more)

### Community 84 - "status.py"
Cohesion: 0.20
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 85 - "config.go"
Cohesion: 0.31
Nodes (10): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+2 more)

### Community 89 - "Server"
Cohesion: 0.23
Nodes (5): New(), TestRoutesProxyByHostAndRemove(), Config, route, Server

### Community 91 - "apiEnvelopeError"
Cohesion: 0.33
Nodes (3): apiEnvelopeError, apiErrorBody, apiErrorEnvelope

### Community 92 - ".handleGraphQL"
Cohesion: 0.25
Nodes (6): graphQLOperationType(), graphQLQueryDepth(), graphQLSelectionDepth(), writeGraphQLError(), writeAPIErrorFields(), writeJSON()

### Community 94 - "portal/tsconfig.json"
Cohesion: 0.29
Nodes (6): compilerOptions, paths, contentMappers, extends, include, $app/tsconfig

### Community 97 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.25
Nodes (5): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile(), fakePreparer, RegistryPreparer

### Community 102 - "validate.py"
Cohesion: 0.36
Nodes (4): contains_secret(), main(), parse_args(), verify_repo()

### Community 103 - ".architectureData"
Cohesion: 0.33
Nodes (4): UnitStatus, healthPresentation(), unitPresentation(), listUnitsOutput

### Community 104 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

### Community 107 - "LoadConfig"
Cohesion: 0.50
Nodes (4): ensurePort(), envOr(), LoadConfig(), parseBool()

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 642 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **40 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `portal/internal/catalog/catalog.go`, `huma.go`, `Client`, `requireAPIAdminContext`, `Server`, `net/http.Client`, `bootstrap.go`, `graphql.go`, `server/session.go`, `time.Duration`, `config.go`, `directoryClient`, `.handleGraphQL`, `.architectureData`?**
  _High betweenness centrality (0.024) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.1030859049207673 - nodes in this community are weakly interconnected._
- **Why does `build_env()` connect `build_env` to `_Mqtt5`, `test_runtime_artemis_authelia_oidc.py`, `pathlib`, `os`, `render.py`, `portal_agent.py`, `TestSilo`, `subprocess`, `status.py`, `TestInstallIntegration`, `validate.py`?**
  _High betweenness centrality (0.021) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0602322206095791 - nodes in this community are weakly interconnected._
- **Why does `Resource` connect `Resource` to `Server`, `Operation`, `Engine`, `.Apply`, `scanOperation`, `bootstrap.go`, `Store`?**
  _High betweenness centrality (0.012) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10569105691056911 - nodes in this community are weakly interconnected._