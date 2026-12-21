# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 241 files · ~158,484 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2278 nodes · 6805 edges · 110 communities (69 shown, 41 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 965 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `80c517f0`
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
- TestGraphifyProject
- web/src/routes/+layout.svelte
- identity/+page.svelte
- _MockOidc
- Client
- NewUID
- Store
- api
- .Apply
- time.Time
- New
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
- api.ts
- account/+page.svelte
- Icon.svelte
- TestRuntimePKI
- resourcePath
- tsconfig.json
- Service
- +layout.ts
- mockOIDC
- loadGroup
- New
- render.py
- testing.T
- Session
- requireAPIAdminContext
- .PlanUpdate
- status.py
- SessionStore
- Server
- github.com/philipota/arp-homelab/cloud
- net/http.Client
- Server
- portal_agent.py
- Allowlist
- .Run
- .handleFrontend
- portal/tsconfig.json
- TestInstallIntegration
- TestUnpackLayerExtractsAndRejectsTraversal
- apiEnvelopeError
- directoryClient
- portal/src/routes/+layout.svelte
- portal/src/routes/+layout.ts
- cookieWriter
- cookieWriter
- Server
- loadProject
- graphQLSelectionDepth
- TestArchifyArchitecture
- TestPrekProject
- TestRuntimePodman

## God Nodes (most connected - your core abstractions)
1. `Store` - 97 edges
2. `Server` - 80 edges
3. `Server` - 76 edges
4. `build_env()` - 58 edges
5. `writeJSON()` - 54 edges
6. `writeErr()` - 50 edges
7. `Resource` - 39 edges
8. `render_template()` - 37 edges
9. `NewUID()` - 30 edges
10. `api()` - 27 edges

## Surprising Connections (you probably didn't know these)
- `New()` --calls--> `buildPortalCSP()`  [INFERRED]
  cloud/internal/server/server.go → cloud/internal/server/portal.go
- `scanToken()` --calls--> `parseTS()`  [INFERRED]
  cloud/internal/store/identity.go → cloud/internal/store/store.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → portal/internal/server/server.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/lldapproxy/proxy_test.go → portal/internal/server/server.go
- `New()` --calls--> `newDirectoryClient()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/directory.go

## Import Cycles
- None detected.

## Communities (110 total, 41 thin omitted)

### Community 0 - "Server"
Cohesion: 0.09
Nodes (40): Authenticator, Chain, Principal, TestHashAndTokensAndServicePrincipal(), VerifyManagedIdentityKey(), HashSecret(), VerifySecret(), AuthenticateServicePrincipal() (+32 more)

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
Nodes (23): New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverPortStabilityAndDistinctResources(), NewPortAllocator(), fakeRuntime (+15 more)

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.11
Nodes (26): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+18 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "main"
Cohesion: 0.13
Nodes (19): Config, Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy() (+11 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.07
Nodes (13): TestRuntimeArtemisCluster, cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker() (+5 more)

### Community 10 - "test_runtime_artemis_authelia_oidc.py"
Cohesion: 0.11
Nodes (17): authelia_password_hash(), _b64_authelia(), main(), parse_args(), TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run() (+9 more)

### Community 11 - "pathlib"
Cohesion: 0.09
Nodes (14): TestBackup, make_env(), TestCutover, TestNotify, TestRestore, _ready(), _ready(), _ready() (+6 more)

### Community 12 - "huma.go"
Cohesion: 0.07
Nodes (20): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, architectureOutput, directoryGroupsOutput, directoryUsersOutput, getServiceInput (+12 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.07
Nodes (34): SystemInfo, UnitList, formatBytes(), formatDateTime(), formatUptime(), healthClass(), healthLabel(), healthLabels (+26 more)

### Community 14 - "Client"
Cohesion: 0.15
Nodes (10): ActionResult, Client, CPUInfo, DiskInfo, LogsResult, MemoryInfo, SystemInfo, systemOutput (+2 more)

### Community 15 - "build_env"
Cohesion: 0.04
Nodes (11): build_env(), render_env_example(), render_template(), generate_secrets(), TestPortal, TestRenderAndSecrets, TestRuntimeAutheliaConfig, TestRuntimeCaddy (+3 more)

### Community 18 - "testing.T"
Cohesion: 0.24
Nodes (21): newDirectoryClient(), newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo() (+13 more)

### Community 19 - "Load"
Cohesion: 0.31
Nodes (10): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+2 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.06
Nodes (35): ArchEdge, ArchitectureData, edgeTouches(), neighborIds(), edges, startPolling(), onVisibility(), tick() (+27 more)

### Community 22 - "Store"
Cohesion: 0.10
Nodes (42): Logger, TokenService, Registry, NewLogger(), TestAuditRedactionAndFilter(), setup(), NewTokenService(), Create() (+34 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.06
Nodes (39): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+31 more)

### Community 26 - "os"
Cohesion: 0.11
Nodes (15): main(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services(), check_data_ownership() (+7 more)

### Community 27 - "Server"
Cohesion: 0.25
Nodes (5): New(), TestRoutesProxyByHostAndRemove(), Config, route, Server

### Community 29 - "context.Context"
Cohesion: 0.14
Nodes (12): redact(), scanOperation(), scanResource(), TestResourceStoreLifecycleAndStaleGeneration(), Operation, Resource, ResourceStatus, keyVaultProvider (+4 more)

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
Cohesion: 0.07
Nodes (25): NewClient(), resourcePath(), configureProvider(), Provider(), TestProviderSchemaAndClientLifecycle(), applyResourceState(), importPassthrough(), metaOf() (+17 more)

### Community 36 - "NewUID"
Cohesion: 0.15
Nodes (10): TestIdentityTokensSettingsSecrets(), openTest(), TestOrgHierarchyTenantScoped(), mustUID(), seedOrg(), TestOperationsLocksAndAudit(), TestTwoTenantsSameResourceNamesAndScopedList(), isUnique() (+2 more)

### Community 37 - "Store"
Cohesion: 0.11
Nodes (7): scanPrincipal(), parseTS(), ManagedIdentity, Principal, RoleDefinition, Setting, Store

### Community 38 - "api"
Cohesion: 0.15
Nodes (13): addGroupMember(), api(), createAssignment(), createCustomRole(), createPrincipalGroup(), createSP(), deleteAssignment(), deleteCustomRole() (+5 more)

### Community 39 - ".Apply"
Cohesion: 0.20
Nodes (16): oidcFlowClaims, schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults() (+8 more)

### Community 40 - "time.Time"
Cohesion: 0.23
Nodes (7): scanToken(), AuditEvent, Condition, ResourceLock, Token, oidcFlowState, oidcStateStore

### Community 41 - "New"
Cohesion: 0.20
Nodes (6): New(), buildCSP(), loadErrorTemplate(), loadIndexHTML(), New(), newOIDCStateStore()

### Community 45 - "TestQuadletmanAndApps"
Cohesion: 0.13
Nodes (3): TestQuadletmanAndApps, TestRepoHygiene, TestProjectSkills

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
Nodes (23): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, main(), usage(), readPassphrase() (+15 more)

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

### Community 72 - "resourcePath"
Cohesion: 0.33
Nodes (7): createResource(), deleteResource(), enableIdentity(), resourcePath(), revealSecret(), rotateSecret(), runOp()

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "Service"
Cohesion: 0.15
Nodes (8): Plan, ResourceType, key(), password(), rtFor(), Secret, simpleProvider, Service

### Community 76 - "mockOIDC"
Cohesion: 0.20
Nodes (5): newFakeAgent(), newMockOIDC(), fakeAgent, mockCode, mockOIDC

### Community 77 - "loadGroup"
Cohesion: 0.33
Nodes (6): actionResource(), createGroup(), deleteGroup(), loadGroup(), putVaultSecret(), rotateVaultSecret()

### Community 78 - "New"
Cohesion: 0.31
Nodes (7): NewSessionStore(), newHTTPClient(), newSessionStore(), newStatusProvider(), statusProvider, StatusResult, statusSnapshot

### Community 79 - "render.py"
Cohesion: 0.09
Nodes (16): apply_host_config(), main(), parse_args(), planned_actions(), parse_args(), copy_tree(), load_env_file(), load_secrets_dir() (+8 more)

### Community 80 - "testing.T"
Cohesion: 0.07
Nodes (32): Options, Result, mustWrite(), TestBackupAndRestoreFullAndSelective(), Bootstrap(), dirs(), TestBootstrapAndFirstRunSetup(), CanonicalResourceID() (+24 more)

### Community 81 - "Session"
Cohesion: 0.20
Nodes (6): gqlIdentity(), gqlUser(), csrfMatches(), Session, sessionStore, User

### Community 82 - "requireAPIAdminContext"
Cohesion: 0.28
Nodes (5): apiRequestFromContext(), apiSessionFromContext(), newAPIError(), requireAPIAdminContext(), emptyInput

### Community 83 - ".PlanUpdate"
Cohesion: 0.31
Nodes (4): jsonDiff(), acceptProvider, fakeProvider, UpdateDecision

### Community 84 - "status.py"
Cohesion: 0.19
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 85 - "SessionStore"
Cohesion: 0.27
Nodes (6): SessionStore, WebSession, NewManagedIdentityKey(), pkce(), randomB64(), sessionHash()

### Community 88 - "net/http.Client"
Cohesion: 0.14
Nodes (10): oidcFlow, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups(), NewOIDCVerifier() (+2 more)

### Community 89 - "Server"
Cohesion: 0.44
Nodes (3): Server, session, jwtExpiry()

### Community 90 - "portal_agent.py"
Cohesion: 0.28
Nodes (6): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer

### Community 91 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

### Community 93 - ".handleFrontend"
Cohesion: 0.12
Nodes (10): contentTypeFor(), isBlockedStatic(), isSPARoute(), graphQLOperationType(), writeGraphQLError(), pkcePair(), writeAPIError(), writeAPIErrorFields() (+2 more)

### Community 94 - "portal/tsconfig.json"
Cohesion: 0.29
Nodes (6): compilerOptions, paths, contentMappers, extends, include, $app/tsconfig

### Community 97 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.67
Nodes (3): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile()

### Community 98 - "apiEnvelopeError"
Cohesion: 0.33
Nodes (3): apiEnvelopeError, apiErrorBody, apiErrorEnvelope

### Community 104 - "Server"
Cohesion: 0.18
Nodes (5): gqlBool(), gqlInt(), gqlService(), gqlString(), Server

### Community 105 - "loadProject"
Cohesion: 0.40
Nodes (5): createProject(), deleteProject(), loadProject(), login(), refreshAll()

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 635 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **41 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `portal/internal/catalog/catalog.go`, `main`, `huma.go`, `Client`, `Load`, `time.Time`, `New`, `.architectureData`, `bootstrap.go`, `New`, `Session`, `requireAPIAdminContext`, `net/http.Client`, `.handleFrontend`, `directoryClient`?**
  _High betweenness centrality (0.019) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.08677685950413223 - nodes in this community are weakly interconnected._
- **Why does `build_env()` connect `build_env` to `_Mqtt5`, `test_runtime_artemis_authelia_oidc.py`, `pathlib`, `os`, `TestSilo`, `TestRuntimePKI`, `render.py`, `status.py`, `TestInstallIntegration`?**
  _High betweenness centrality (0.013) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0602322206095791 - nodes in this community are weakly interconnected._
- **Why does `TestSSO` connect `build_env` to `pathlib`?**
  _High betweenness centrality (0.013) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10569105691056911 - nodes in this community are weakly interconnected._