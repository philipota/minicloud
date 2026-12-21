# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 233 files · ~153,366 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2217 nodes · 6492 edges · 105 communities (67 shown, 38 thin omitted)
- Extraction: 87% EXTRACTED · 13% INFERRED · 0% AMBIGUOUS · INFERRED: 855 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `b8d6c6bf`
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
- Resource
- TestPortal
- TestGraphifyProject
- web/src/routes/+layout.svelte
- identity/+page.svelte
- _MockOidc
- Client
- NewUID
- time.Time
- argparse
- .Apply
- Bootstrap
- github.com/graphql-go/graphql.ResolveParams
- TestHostConfig
- TestSecurity
- MockGitHub
- TestQuadletmanAndApps
- TestRepoHygiene
- portal/src/routes/+page.svelte
- cert_bootstrap.sh
- portal/package.json
- bootstrap.go
- arp-homelab.sh
- backup.sh
- silo_init.sh
- step_ca_init.sh
- Store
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
- TestProjectSkills
- tsconfig.json
- Service
- +layout.ts
- portal/internal/server/server_test.go
- TestHashAndTokensAndServicePrincipal
- New
- render.py
- testing.T
- server/session.go
- requireAPIAdminContext
- Resource
- status.py
- SessionStore
- Server
- github.com/philipota/arp-homelab/cloud
- net/http.Client
- Server
- portal_agent.py
- Allowlist
- .Run
- .architectureData
- portal/tsconfig.json
- New
- TestUnpackLayerExtractsAndRejectsTraversal
- apiEnvelopeError
- TestArchifyArchitecture
- portal/src/routes/+layout.svelte
- portal/src/routes/+layout.ts
- cookieWriter
- cookieWriter
- gqlIdentity

## God Nodes (most connected - your core abstractions)
1. `Store` - 82 edges
2. `Server` - 76 edges
3. `Server` - 67 edges
4. `build_env()` - 58 edges
5. `writeJSON()` - 42 edges
6. `writeErr()` - 38 edges
7. `render_template()` - 37 edges
8. `Resource` - 34 edges
9. `NewUID()` - 28 edges
10. `Client` - 23 edges

## Surprising Connections (you probably didn't know these)
- `New()` --calls--> `buildPortalCSP()`  [INFERRED]
  cloud/internal/server/server.go → cloud/internal/server/portal.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → portal/internal/server/server.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/lldapproxy/proxy_test.go → portal/internal/server/server.go
- `New()` --calls--> `newDirectoryClient()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/directory.go
- `New()` --calls--> `buildCSP()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/frontend.go

## Import Cycles
- None detected.

## Communities (105 total, 38 thin omitted)

### Community 0 - "Server"
Cohesion: 0.08
Nodes (32): Principal, HashSecret(), NewServicePrincipalSecret(), ValidateScope(), ValidName(), Authorize(), hasPermission(), InheritedScopes() (+24 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.06
Nodes (15): Agent, AgentError, build_agent(), make_handler(), _authorized(), _body_json(), do_GET(), do_POST() (+7 more)

### Community 2 - "installer.py"
Cohesion: 0.14
Nodes (22): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+14 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - ".Ensure"
Cohesion: 0.08
Nodes (21): mustWrite(), New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverPortStabilityAndDistinctResources(), writeFileMode() (+13 more)

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.11
Nodes (26): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+18 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.11
Nodes (10): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+2 more)

### Community 7 - "main"
Cohesion: 0.12
Nodes (20): Config, Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy() (+12 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "test_runtime_artemis_authelia_oidc.py"
Cohesion: 0.11
Nodes (17): authelia_password_hash(), _b64_authelia(), main(), parse_args(), TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run() (+9 more)

### Community 11 - "pathlib"
Cohesion: 0.10
Nodes (4): TestBackup, TestNotify, TestPrekProject, TestRestore

### Community 12 - "huma.go"
Cohesion: 0.08
Nodes (19): apiCodeForStatus(), newHumaError(), apiContextKey, architectureOutput, directoryGroupsOutput, directoryUsersOutput, getServiceInput, getServiceOutput (+11 more)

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
Nodes (14): build_env(), render_template(), generate_secrets(), contains_secret(), main(), parse_args(), verify_repo(), TestRenderAndSecrets (+6 more)

### Community 18 - "testing.T"
Cohesion: 0.27
Nodes (19): TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo(), mustDoClient(), newTestPortal() (+11 more)

### Community 19 - "Load"
Cohesion: 0.31
Nodes (10): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+2 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchNode, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "Store"
Cohesion: 0.11
Nodes (38): Logger, Options, Result, Registry, NewLogger(), TestAuditRedactionAndFilter(), setup(), initStateDB() (+30 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.07
Nodes (37): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+29 more)

### Community 26 - "os"
Cohesion: 0.10
Nodes (16): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+8 more)

### Community 27 - "Server"
Cohesion: 0.25
Nodes (5): New(), TestRoutesProxyByHostAndRemove(), Config, route, Server

### Community 29 - "Resource"
Cohesion: 0.15
Nodes (7): redact(), CanonicalResourceID(), TestResourceStoreLifecycleAndStaleGeneration(), Provider, Service, fakePreparer, RegistryPreparer

### Community 30 - "TestPortal"
Cohesion: 0.07
Nodes (3): render_env_example(), TestPortal, TestSilo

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
Nodes (24): NewClient(), resourcePath(), configureProvider(), Provider(), TestProviderSchemaAndClientLifecycle(), applyResourceState(), importPassthrough(), metaOf() (+16 more)

### Community 36 - "NewUID"
Cohesion: 0.17
Nodes (14): NewUID(), TestIdentityTokensSettingsSecrets(), openTest(), TestOrgHierarchyTenantScoped(), mkRes(), mustUID(), seedOrg(), TestOperationsLocksAndAudit() (+6 more)

### Community 37 - "time.Time"
Cohesion: 0.18
Nodes (9): scanToken(), scanOperation(), scanResource(), parseTS(), AuditEvent, Condition, ResourceLock, Tenant (+1 more)

### Community 38 - "argparse"
Cohesion: 0.11
Nodes (12): apply_host_config(), main(), parse_args(), planned_actions(), build_archive(), main(), sha256(), should_include() (+4 more)

### Community 39 - ".Apply"
Cohesion: 0.20
Nodes (16): oidcFlowClaims, schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults() (+8 more)

### Community 40 - "Bootstrap"
Cohesion: 0.28
Nodes (8): main(), usage(), Create(), isBackedUpFile(), readPassphrase(), Restore(), safeJoin(), TestBackupAndRestoreFullAndSelective()

### Community 41 - "github.com/graphql-go/graphql.ResolveParams"
Cohesion: 0.21
Nodes (5): gqlBool(), gqlInt(), gqlService(), gqlString(), Server

### Community 47 - "portal/src/routes/+page.svelte"
Cohesion: 0.05
Nodes (61): actionResource(), api(), assignments, audit, bearer, busy, catalog, clientId (+53 more)

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 50 - "portal/package.json"
Cohesion: 0.08
Nodes (32): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+24 more)

### Community 51 - "bootstrap.go"
Cohesion: 0.07
Nodes (23): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, RoleDefinition, decodeJSONBody(), etag() (+15 more)

### Community 56 - "Store"
Cohesion: 0.15
Nodes (6): scanAssignments(), scanPrincipal(), Principal, RoleAssignment, Setting, Store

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

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "Service"
Cohesion: 0.31
Nodes (3): TestSecretsCryptoAndIsolation(), Secret, Service

### Community 76 - "portal/internal/server/server_test.go"
Cohesion: 0.18
Nodes (5): newFakeAgent(), newMockOIDC(), fakeAgent, mockCode, mockOIDC

### Community 77 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.18
Nodes (10): Authenticator, Chain, TokenService, TestHashAndTokensAndServicePrincipal(), VerifySecret(), AuthenticateServicePrincipal(), bearerToken(), hashToken() (+2 more)

### Community 78 - "New"
Cohesion: 0.20
Nodes (8): NewSessionStore(), newDirectoryClient(), newHTTPClient(), newStatusProvider(), directoryClient, statusProvider, StatusResult, statusSnapshot

### Community 79 - "render.py"
Cohesion: 0.22
Nodes (7): copy_tree(), load_env_file(), load_secrets_dir(), render_file(), render_tree(), main(), parse_args()

### Community 80 - "testing.T"
Cohesion: 0.09
Nodes (25): TestCanonicalResourceID(), TestNewUIDFormatAndUniqueness(), TestValidateScope(), TestValidName(), TestResourceJSONContract(), post(), TestFoundationEndToEnd(), TestPortalOIDCLoginSessionCSRFAndAPI() (+17 more)

### Community 81 - "server/session.go"
Cohesion: 0.17
Nodes (10): pkcePair(), csrfMatches(), newOIDCStateStore(), newSessionStore(), randomToken(), oidcFlowState, oidcStateStore, Session (+2 more)

### Community 82 - "requireAPIAdminContext"
Cohesion: 0.28
Nodes (5): apiRequestFromContext(), apiSessionFromContext(), newAPIError(), requireAPIAdminContext(), emptyInput

### Community 83 - "Resource"
Cohesion: 0.13
Nodes (16): Plan, ResourceType, jsonDiff(), password(), rtFor(), Operation, Resource, ResourceStatus (+8 more)

### Community 84 - "status.py"
Cohesion: 0.10
Nodes (6): collect_status(), main(), _run(), make_env_file(), TestInstallIntegration, TestStatus

### Community 85 - "SessionStore"
Cohesion: 0.31
Nodes (5): SessionStore, WebSession, pkce(), randomB64(), sessionHash()

### Community 88 - "net/http.Client"
Cohesion: 0.15
Nodes (10): oidcFlow, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups(), NewOIDCVerifier() (+2 more)

### Community 89 - "Server"
Cohesion: 0.44
Nodes (3): Server, session, jwtExpiry()

### Community 90 - "portal_agent.py"
Cohesion: 0.29
Nodes (5): expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer

### Community 91 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

### Community 93 - ".architectureData"
Cohesion: 0.33
Nodes (4): UnitStatus, healthPresentation(), unitPresentation(), listUnitsOutput

### Community 94 - "portal/tsconfig.json"
Cohesion: 0.29
Nodes (6): compilerOptions, paths, contentMappers, extends, include, $app/tsconfig

### Community 96 - "New"
Cohesion: 0.22
Nodes (5): New(), buildCSP(), loadErrorTemplate(), loadIndexHTML(), New()

### Community 97 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.67
Nodes (3): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile()

### Community 98 - "apiEnvelopeError"
Cohesion: 0.33
Nodes (3): apiEnvelopeError, apiErrorBody, apiErrorEnvelope

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 630 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **38 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `github.com/graphql-go/graphql.ResolveParams` to `Server`, `portal/internal/catalog/catalog.go`, `main`, `huma.go`, `Client`, `Load`, `Client`, `bootstrap.go`, `New`, `server/session.go`, `requireAPIAdminContext`, `net/http.Client`, `.architectureData`, `New`, `gqlIdentity`?**
  _High betweenness centrality (0.013) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `github.com/philipota/arp-homelab/portal`, `$app/tsconfig` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.08001768346595933 - nodes in this community are weakly interconnected._
- **Why does `build_env()` connect `build_env` to `_Mqtt5`, `test_runtime_artemis_authelia_oidc.py`, `pathlib`, `os`, `TestPortal`, `argparse`, `subprocess`, `render.py`, `status.py`?**
  _High betweenness centrality (0.009) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.06079664570230608 - nodes in this community are weakly interconnected._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.13636363636363635 - nodes in this community are weakly interconnected._
- **Should `ci.yml` be split into smaller, more focused modules?**
  _Cohesion score 0.043478260869565216 - nodes in this community are weakly interconnected._