# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 215 files · ~143,576 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 59 file(s) not represented in the graph (top: .example 20, .container 19, (none) 8)

## Summary
- 2028 nodes · 5959 edges · 99 communities (58 shown, 41 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 833 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `504ae779`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Server
- portal_agent.py
- installer.py
- ci.yml
- .Ensure
- Store
- cert_renew.py
- main
- argparse
- _Mqtt5
- subprocess
- pathlib
- huma.go
- routes/+page.svelte
- config.go
- build_env
- TestApplications
- TestIdentityData
- testing.T
- statusProvider
- [id]/+page.svelte
- architecture/+page.svelte
- Store
- hooks
- package.json
- TestFoundation
- os
- architecture.go
- validate.py
- Resource
- TestSilo
- TestGraphifyProject
- CommandPalette.svelte
- identity/+page.svelte
- _MockOidc
- Client
- context.Context
- parseTS
- TestPrekProject
- .Apply
- render_tree
- TestHashAndTokensAndServicePrincipal
- TestHostConfig
- TestSecurity
- MockGitHub
- TestQuadletmanAndApps
- TestRepoHygiene
- Client
- cert_bootstrap.sh
- TestArchifyArchitecture
- bootstrap.go
- arp-homelab.sh
- backup.sh
- silo_init.sh
- step_ca_init.sh
- time.Time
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
- TestProjectSkills
- tsconfig.json
- requireAPIAdminContext
- +layout.ts
- New
- NewUID
- Server
- TestInstallIntegration
- Server
- Server
- .registerHumaOperations
- simpleProvider
- Service
- github.com/graphql-go/graphql.ResolveParams
- .humaUnitAction
- github.com/philipota/arp-homelab/cloud
- Allowlist
- .Handler
- RoleAssignment
- LoadConfig
- .Run
- cookieWriter
- cookieWriter
- .humaUnitLogs
- apiEnvelopeError
- ValidationError
- github.com/philipota/arp-homelab/cloud/provider-opentofu

## God Nodes (most connected - your core abstractions)
1. `Server` - 129 edges
2. `Store` - 80 edges
3. `build_env()` - 58 edges
4. `writeJSON()` - 41 edges
5. `render_template()` - 37 edges
6. `writeErr()` - 35 edges
7. `Resource` - 32 edges
8. `NewUID()` - 26 edges
9. `Client` - 23 edges
10. `nowUTC()` - 23 edges

## Surprising Connections (you probably didn't know these)
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → cloud/internal/server/server.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/lldapproxy/proxy_test.go → cloud/internal/server/server.go
- `gqlIdentity()` --references--> `Server`  [EXTRACTED]
  portal/internal/server/graphql.go → cloud/internal/server/server.go
- `New()` --references--> `Server`  [EXTRACTED]
  portal/internal/server/server.go → cloud/internal/server/server.go
- `Server` --references--> `Client`  [EXTRACTED]
  cloud/internal/server/server.go → portal/internal/agent/client.go

## Import Cycles
- None detected.

## Communities (99 total, 41 thin omitted)

### Community 0 - "Server"
Cohesion: 0.07
Nodes (33): Authenticator, Chain, Principal, bearerToken(), ValidateScope(), ValidName(), Authorize(), hasPermission() (+25 more)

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
Cohesion: 0.10
Nodes (18): New(), ociCommand(), sortedEnv(), TestDriverEnsureObserveDeleteIsolation(), TestDriverPortStabilityAndDistinctResources(), writeFileMode(), NewPortAllocator(), fakeRuntime (+10 more)

### Community 5 - "Store"
Cohesion: 0.23
Nodes (16): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, cloneService() (+8 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "main"
Cohesion: 0.19
Nodes (13): Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy(), ensurePort() (+5 more)

### Community 8 - "argparse"
Cohesion: 0.07
Nodes (18): apply_host_config(), main(), parse_args(), planned_actions(), build_agent(), expand_tilde(), main(), make_server() (+10 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "subprocess"
Cohesion: 0.11
Nodes (18): authelia_password_hash(), _b64_authelia(), main(), parse_args(), TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run() (+10 more)

### Community 11 - "pathlib"
Cohesion: 0.09
Nodes (5): TestBackup, make_env(), TestCutover, TestNotify, TestRestore

### Community 12 - "huma.go"
Cohesion: 0.09
Nodes (17): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, architectureOutput, directoryGroupsOutput, getServiceInput, getServiceOutput (+9 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.06
Nodes (46): SystemInfo, UnitList, UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  } (+38 more)

### Community 14 - "config.go"
Cohesion: 0.31
Nodes (10): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+2 more)

### Community 15 - "build_env"
Cohesion: 0.05
Nodes (10): build_env(), render_template(), generate_secrets(), TestPortal, TestRenderAndSecrets, TestRuntimeAutheliaConfig, TestRuntimeCaddy, TestRuntimeQuadlet (+2 more)

### Community 18 - "testing.T"
Cohesion: 0.07
Nodes (53): TestCanonicalResourceID(), TestValidateScope(), TestValidName(), TestResourceJSONContract(), post(), TestFoundationEndToEnd(), TestOperationLifecycleAndIdempotency(), TestUnpackLayerExtractsAndRejectsTraversal() (+45 more)

### Community 19 - "statusProvider"
Cohesion: 0.15
Nodes (9): OIDCVerifier, NewOIDCVerifier(), newHTTPClient(), newOIDCManager(), newStatusProvider(), oidcManager, statusProvider, StatusResult (+1 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (52): apiFetch(), errorMessage(), unauthorizedHandler(), load(), load(), actionBusy, actionError, ActionKind (+44 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchitectureData, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "Store"
Cohesion: 0.15
Nodes (30): Logger, TokenService, NewLogger(), TestAuditRedactionAndFilter(), setup(), NewTokenService(), OpenServer(), NewRegistry() (+22 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.07
Nodes (35): devDependencies, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5, @tailwindcss/vite@4.3.5 (+27 more)

### Community 26 - "os"
Cohesion: 0.10
Nodes (16): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+8 more)

### Community 27 - "architecture.go"
Cohesion: 0.24
Nodes (9): archEdgeGeometry(), buildArchitecture(), layerRank(), ArchEdge, archEdgeSpec, ArchitectureData, ArchLayer, ArchNode (+1 more)

### Community 29 - "Resource"
Cohesion: 0.10
Nodes (14): redact(), jsonDiff(), password(), scanOperation(), Operation, Resource, ResourceLock, ResourceStatus (+6 more)

### Community 32 - "CommandPalette.svelte"
Cohesion: 0.20
Nodes (10): choose(), error, filtered, inputEl, loading, onkeydown(), { open = false, onclose }, query (+2 more)

### Community 33 - "identity/+page.svelte"
Cohesion: 0.07
Nodes (25): svelte@5.63.0, DirectoryGroup, DirectoryListResponse, DirectoryUser, IdentityResponse, MeResponse, { message, title = "Indisponible", onretry }, { className = "h-4 w-full" } (+17 more)

### Community 34 - "_MockOidc"
Cohesion: 0.18
Nodes (3): _free_port(), _MockOidc, TestRuntimeSilo

### Community 35 - "Client"
Cohesion: 0.07
Nodes (25): NewClient(), resourcePath(), configureProvider(), Provider(), TestProviderSchemaAndClientLifecycle(), applyResourceState(), importPassthrough(), metaOf() (+17 more)

### Community 36 - "context.Context"
Cohesion: 0.18
Nodes (11): TestIdentityTokensSettingsSecrets(), openTest(), TestOrgHierarchyTenantScoped(), mustUID(), seedOrg(), TestOperationsLocksAndAudit(), TestResourceStoreLifecycleAndStaleGeneration(), TestTwoTenantsSameResourceNamesAndScopedList() (+3 more)

### Community 37 - "parseTS"
Cohesion: 0.24
Nodes (5): CanonicalResourceID(), mkRes(), parseTS(), Project, Tenant

### Community 39 - ".Apply"
Cohesion: 0.20
Nodes (15): compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults(), schemaObj(), stripSecrets() (+7 more)

### Community 40 - "render_tree"
Cohesion: 0.15
Nodes (8): copy_tree(), load_env_file(), load_secrets_dir(), render_env_example(), render_file(), render_tree(), main(), parse_args()

### Community 41 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.23
Nodes (6): scanPrincipal(), scanToken(), scanResource(), Principal, Token, rowScanner

### Community 47 - "Client"
Cohesion: 0.20
Nodes (8): Client, CPUInfo, DiskInfo, MemoryInfo, SystemInfo, UnitStatus, listUnitsOutput, systemOutput

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 51 - "bootstrap.go"
Cohesion: 0.07
Nodes (27): AgentError, oidcClaims, tlsConfig, bootConfig, Options, Result, main(), Bootstrap() (+19 more)

### Community 56 - "time.Time"
Cohesion: 0.21
Nodes (9): Condition, pkcePair(), newOIDCStateStore(), randomToken(), oidcFlowState, oidcStateStore, Session, sessionStore (+1 more)

### Community 57 - "services/+page.svelte"
Cohesion: 0.08
Nodes (29): startPolling(), onVisibility(), tick(), attentionCount, catalogError, categories, category, filtered (+21 more)

### Community 68 - "api.ts"
Cohesion: 0.07
Nodes (30): vitest@5.1.2, ActionResult, ApiError, APIErrorEnvelope, apiJSON(), ApiJSONOptions, ArchLayer, ArchNode (+22 more)

### Community 69 - "account/+page.svelte"
Cohesion: 0.07
Nodes (36): getMe(), logout(), handleLogout(), initials, loggingOut, { me, onclose }, { onmenu, onsearch }, title (+28 more)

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
Cohesion: 0.13
Nodes (13): _ready(), _ready(), _ready(), _ready(), _ready(), _cert_serial(), _images_ready(), _p12_serial() (+5 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, #lib, $app/tsconfig

### Community 74 - "requireAPIAdminContext"
Cohesion: 0.23
Nodes (4): apiRequestFromContext(), requireAPIAdminContext(), directoryClient, directoryUsersOutput

### Community 76 - "New"
Cohesion: 0.20
Nodes (9): New(), buildCSP(), contentTypeFor(), isBlockedStatic(), isSPARoute(), loadErrorTemplate(), loadIndexHTML(), New() (+1 more)

### Community 77 - "NewUID"
Cohesion: 0.23
Nodes (10): TestHashAndTokensAndServicePrincipal(), HashSecret(), VerifySecret(), AuthenticateServicePrincipal(), hashToken(), NewServicePrincipalSecret(), NewUID(), TestNewUIDFormatAndUniqueness() (+2 more)

### Community 78 - "Server"
Cohesion: 0.25
Nodes (5): New(), TestRoutesProxyByHostAndRemove(), Config, route, Server

### Community 81 - "Server"
Cohesion: 0.44
Nodes (3): Server, session, jwtExpiry()

### Community 82 - ".registerHumaOperations"
Cohesion: 0.22
Nodes (5): gqlIdentity(), gqlUser(), apiSessionFromContext(), newAPIError(), emptyInput

### Community 83 - "simpleProvider"
Cohesion: 0.21
Nodes (10): Plan, Registry, ResourceType, key(), RegisterAll(), schema(), rtFor(), simpleProvider (+2 more)

### Community 84 - "Service"
Cohesion: 0.33
Nodes (3): TestSecretsCryptoAndIsolation(), Secret, Service

### Community 85 - "github.com/graphql-go/graphql.ResolveParams"
Cohesion: 0.32
Nodes (4): gqlBool(), gqlInt(), gqlService(), gqlString()

### Community 86 - ".humaUnitAction"
Cohesion: 0.50
Nodes (3): ActionResult, unitActionInput, unitActionOutput

### Community 88 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

### Community 91 - "LoadConfig"
Cohesion: 0.40
Nodes (5): Config, ensurePort(), envOr(), LoadConfig(), parseBool()

### Community 95 - ".humaUnitLogs"
Cohesion: 0.50
Nodes (3): LogsResult, unitLogsInput, unitLogsOutput

## Knowledge Gaps
- **4 isolated node(s):** `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 583 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **41 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `Store`, `main`, `huma.go`, `config.go`, `statusProvider`, `Store`, `Client`, `bootstrap.go`, `time.Time`, `requireAPIAdminContext`, `New`, `.registerHumaOperations`, `github.com/graphql-go/graphql.ResolveParams`, `.humaUnitAction`, `.Handler`, `.humaUnitLogs`?**
  _High betweenness centrality (0.044) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `github.com/philipota/arp-homelab/portal`, `$app/tsconfig` to the rest of the system?**
  _4 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.07225396825396825 - nodes in this community are weakly interconnected._
- **Why does `build_env()` connect `build_env` to `argparse`, `_Mqtt5`, `subprocess`, `pathlib`, `os`, `TestSilo`, `render_tree`, `subprocess`, `TestInstallIntegration`?**
  _High betweenness centrality (0.009) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0602322206095791 - nodes in this community are weakly interconnected._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10520487264673312 - nodes in this community are weakly interconnected._
- **Should `ci.yml` be split into smaller, more focused modules?**
  _Cohesion score 0.043478260869565216 - nodes in this community are weakly interconnected._