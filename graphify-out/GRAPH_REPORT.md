# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 232 files · ~152,376 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2209 nodes · 6420 edges · 104 communities (65 shown, 39 thin omitted)
- Extraction: 87% EXTRACTED · 13% INFERRED · 0% AMBIGUOUS · INFERRED: 851 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `a7e09a02`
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
- Bootstrap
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
- TestSilo
- TestGraphifyProject
- web/src/routes/+layout.svelte
- identity/+page.svelte
- _MockOidc
- Client
- context.Context
- time.Time
- TestPrekProject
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
- TestInstallIntegration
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
- sync.Mutex
- +layout.ts
- mockOIDC
- TestHashAndTokensAndServicePrincipal
- New
- render.py
- testing.T
- Session
- requireAPIAdminContext
- Service
- portal_agent.py
- SessionStore
- Server
- github.com/philipota/arp-homelab/cloud
- net/http.Client
- Server
- SystemInfo
- Allowlist
- .Run
- .architectureData
- portal/tsconfig.json
- LoadConfig
- TestUnpackLayerExtractsAndRejectsTraversal
- github.com/philipota/arp-homelab/cloud/provider-opentofu
- TestArchifyArchitecture
- portal/src/routes/+layout.svelte
- portal/src/routes/+layout.ts
- cookieWriter
- cookieWriter

## God Nodes (most connected - your core abstractions)
1. `Store` - 82 edges
2. `Server` - 76 edges
3. `Server` - 67 edges
4. `build_env()` - 58 edges
5. `writeJSON()` - 42 edges
6. `writeErr()` - 38 edges
7. `render_template()` - 37 edges
8. `Resource` - 32 edges
9. `NewUID()` - 27 edges
10. `Client` - 23 edges

## Surprising Connections (you probably didn't know these)
- `New()` --calls--> `buildCSP()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/frontend.go
- `New()` --calls--> `loadIndexHTML()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/frontend.go
- `TestBootstrapAndFirstRunSetup()` --calls--> `OpenServer()`  [INFERRED]
  cloud/internal/bootstrap/bootstrap_test.go → cloud/internal/bootstrap/bootstrap.go
- `setup()` --calls--> `RegisterAll()`  [INFERRED]
  cloud/internal/providers/providers_test.go → cloud/internal/providers/catalog.go
- `TestPortalOIDCLoginSessionCSRFAndAPI()` --calls--> `newEnv()`  [INFERRED]
  cloud/internal/server/oidc_test.go → cloud/internal/server/server_test.go

## Import Cycles
- None detected.

## Communities (104 total, 39 thin omitted)

### Community 0 - "Server"
Cohesion: 0.08
Nodes (31): Principal, TestValidateScope(), ValidateScope(), ValidName(), Authorize(), hasPermission(), InheritedScopes(), PermissionForAction() (+23 more)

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
Cohesion: 0.09
Nodes (20): New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverPortStabilityAndDistinctResources(), NewPortAllocator(), fakeRuntime (+12 more)

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.11
Nodes (26): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+18 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "main"
Cohesion: 0.18
Nodes (14): Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy(), ensurePort() (+6 more)

### Community 8 - "Bootstrap"
Cohesion: 0.18
Nodes (10): Options, Result, main(), usage(), main(), Bootstrap(), dirs(), TestBootstrapAndFirstRunSetup() (+2 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "test_runtime_artemis_authelia_oidc.py"
Cohesion: 0.11
Nodes (18): authelia_password_hash(), _b64_authelia(), main(), parse_args(), TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run() (+10 more)

### Community 11 - "pathlib"
Cohesion: 0.09
Nodes (5): TestBackup, make_env(), TestCutover, TestNotify, TestRestore

### Community 12 - "huma.go"
Cohesion: 0.06
Nodes (21): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, apiEnvelopeError, architectureOutput, directoryGroupsOutput, directoryUsersOutput (+13 more)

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
Nodes (10): build_env(), render_template(), generate_secrets(), TestPortal, TestRenderAndSecrets, TestRuntimeAutheliaConfig, TestRuntimeCaddy, TestRuntimeQuadlet (+2 more)

### Community 18 - "testing.T"
Cohesion: 0.22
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
Cohesion: 0.15
Nodes (29): Logger, NewLogger(), TestAuditRedactionAndFilter(), setup(), NewTokenService(), initStateDB(), OpenServer(), NewRegistry() (+21 more)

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
Cohesion: 0.12
Nodes (16): redact(), jsonDiff(), scanOperation(), TestResourceStoreLifecycleAndStaleGeneration(), Condition, Operation, Resource, ResourceStatus (+8 more)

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

### Community 36 - "context.Context"
Cohesion: 0.13
Nodes (12): scanAssignments(), TestIdentityTokensSettingsSecrets(), mustUID(), TestOperationsLocksAndAudit(), isUnique(), nowUTC(), ts(), ResourceLock (+4 more)

### Community 37 - "time.Time"
Cohesion: 0.17
Nodes (11): CanonicalResourceID(), TestCanonicalResourceID(), TestOrgHierarchyTenantScoped(), mkRes(), seedOrg(), TestTwoTenantsSameResourceNamesAndScopedList(), parseTS(), AuditEvent (+3 more)

### Community 39 - ".Apply"
Cohesion: 0.20
Nodes (16): oidcFlowClaims, schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults() (+8 more)

### Community 40 - "Bootstrap"
Cohesion: 0.22
Nodes (8): Create(), isBackedUpFile(), readPassphrase(), Restore(), safeJoin(), mustWrite(), TestBackupAndRestoreFullAndSelective(), writeFileMode()

### Community 41 - "github.com/graphql-go/graphql.ResolveParams"
Cohesion: 0.16
Nodes (6): loadErrorTemplate(), gqlBool(), gqlInt(), gqlService(), gqlString(), Server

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
Nodes (28): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, portalContentType(), RoleDefinition, buildCSP() (+20 more)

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
Cohesion: 0.13
Nodes (13): _ready(), _ready(), _ready(), _ready(), _ready(), _cert_serial(), _images_ready(), _p12_serial() (+5 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "sync.Mutex"
Cohesion: 0.20
Nodes (6): newFakeAgent(), newOIDCStateStore(), directoryClient, fakeAgent, oidcFlowState, oidcStateStore

### Community 76 - "mockOIDC"
Cohesion: 0.40
Nodes (3): newMockOIDC(), mockCode, mockOIDC

### Community 77 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.11
Nodes (18): Authenticator, Chain, TokenService, TestHashAndTokensAndServicePrincipal(), HashSecret(), VerifySecret(), AuthenticateServicePrincipal(), bearerToken() (+10 more)

### Community 78 - "New"
Cohesion: 0.23
Nodes (10): NewSessionStore(), newDirectoryClient(), newHTTPClient(), newOIDCManager(), New(), newSessionStore(), newStatusProvider(), statusProvider (+2 more)

### Community 79 - "render.py"
Cohesion: 0.15
Nodes (8): copy_tree(), load_env_file(), load_secrets_dir(), render_env_example(), render_file(), render_tree(), main(), parse_args()

### Community 80 - "testing.T"
Cohesion: 0.11
Nodes (22): TestNewUIDFormatAndUniqueness(), TestValidName(), TestResourceJSONContract(), TestPortalOIDCLoginSessionCSRFAndAPI(), TestResourceAPIAsyncLocksAndSecrets(), mustJSON(), TestFoundationAPIOrgSettingsRBACAndTokens(), TestVersionIsNonEmpty() (+14 more)

### Community 81 - "Session"
Cohesion: 0.27
Nodes (5): gqlIdentity(), gqlUser(), Session, sessionStore, User

### Community 82 - "requireAPIAdminContext"
Cohesion: 0.28
Nodes (5): apiRequestFromContext(), apiSessionFromContext(), newAPIError(), requireAPIAdminContext(), emptyInput

### Community 83 - "Service"
Cohesion: 0.16
Nodes (10): Plan, Registry, ResourceType, key(), RegisterAll(), password(), rtFor(), TestSecretsCryptoAndIsolation() (+2 more)

### Community 84 - "portal_agent.py"
Cohesion: 0.07
Nodes (18): apply_host_config(), main(), parse_args(), planned_actions(), build_agent(), expand_tilde(), main(), make_server() (+10 more)

### Community 85 - "SessionStore"
Cohesion: 0.31
Nodes (5): SessionStore, WebSession, pkce(), randomB64(), sessionHash()

### Community 88 - "net/http.Client"
Cohesion: 0.17
Nodes (9): oidcFlow, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups(), NewOIDCVerifier() (+1 more)

### Community 89 - "Server"
Cohesion: 0.44
Nodes (3): Server, session, jwtExpiry()

### Community 90 - "SystemInfo"
Cohesion: 0.33
Nodes (5): CPUInfo, DiskInfo, MemoryInfo, SystemInfo, systemOutput

### Community 91 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

### Community 92 - ".Run"
Cohesion: 0.33
Nodes (3): fakeRunner, OSRunner, Runner

### Community 93 - ".architectureData"
Cohesion: 0.33
Nodes (4): UnitStatus, healthPresentation(), unitPresentation(), listUnitsOutput

### Community 94 - "portal/tsconfig.json"
Cohesion: 0.29
Nodes (6): compilerOptions, paths, contentMappers, extends, include, $app/tsconfig

### Community 96 - "LoadConfig"
Cohesion: 0.40
Nodes (5): Config, ensurePort(), envOr(), LoadConfig(), parseBool()

### Community 97 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.67
Nodes (3): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile()

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 630 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **39 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `github.com/graphql-go/graphql.ResolveParams` to `Server`, `portal/internal/catalog/catalog.go`, `main`, `huma.go`, `Client`, `Load`, `Client`, `bootstrap.go`, `sync.Mutex`, `New`, `Session`, `requireAPIAdminContext`, `net/http.Client`, `SystemInfo`, `.architectureData`?**
  _High betweenness centrality (0.017) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/portal`, `$app/tsconfig` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.0801100970592496 - nodes in this community are weakly interconnected._
- **Why does `build_env()` connect `build_env` to `_Mqtt5`, `test_runtime_artemis_authelia_oidc.py`, `pathlib`, `os`, `TestSilo`, `TestInstallIntegration`, `subprocess`, `render.py`, `portal_agent.py`?**
  _High betweenness centrality (0.010) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0602322206095791 - nodes in this community are weakly interconnected._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10520487264673312 - nodes in this community are weakly interconnected._
- **Should `ci.yml` be split into smaller, more focused modules?**
  _Cohesion score 0.043478260869565216 - nodes in this community are weakly interconnected._