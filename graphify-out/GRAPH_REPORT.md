# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 209 files · ~139,675 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 59 file(s) not represented in the graph (top: .example 20, .container 19, (none) 8)

## Summary
- 1955 nodes · 5729 edges · 98 communities (55 shown, 43 thin omitted)
- Extraction: 87% EXTRACTED · 13% INFERRED · 0% AMBIGUOUS · INFERRED: 770 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `79ba213a`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- net/http.Request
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
- New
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
- TestPortal
- context.Context
- time.Time
- TestPrekProject
- .Apply
- render_tree
- TestHashAndTokensAndServicePrincipal
- TestHostConfig
- TestSecurity
- MockGitHub
- TestQuadletmanAndApps
- TestRepoHygiene
- go_pkg_context
- cert_bootstrap.sh
- TestArchifyArchitecture
- go_pkg_strings
- arp-homelab.sh
- backup.sh
- silo_init.sh
- step_ca_init.sh
- session.go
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
- TestProjectSkills
- tsconfig.json
- bootstrap.go
- +layout.ts
- frontend.go
- rbac.go
- Server
- TestInstallIntegration
- Server
- Server
- Server
- simpleProvider
- .handleGraphQL
- Principal
- auth/oidc.go
- github.com/philipota/arp-homelab/cloud
- Allowlist
- .Handler
- RoleAssignment
- LoadConfig
- .Run
- cookieWriter
- cookieWriter
- statusRecorder
- TestRuntimePodman

## God Nodes (most connected - your core abstractions)
1. `Server` - 123 edges
2. `Store` - 77 edges
3. `build_env()` - 58 edges
4. `render_template()` - 37 edges
5. `writeJSON()` - 35 edges
6. `Resource` - 32 edges
7. `writeErr()` - 29 edges
8. `NewUID()` - 26 edges
9. `nowUTC()` - 23 edges
10. `ts()` - 23 edges

## Surprising Connections (you probably didn't know these)
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → cloud/internal/server/server.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/lldapproxy/proxy_test.go → cloud/internal/server/server.go
- `newTestPortal()` --calls--> `New()`  [INFERRED]
  portal/internal/server/server_test.go → cloud/internal/server/server.go
- `New()` --references--> `Server`  [EXTRACTED]
  portal/internal/server/server.go → cloud/internal/server/server.go
- `Server` --references--> `Store`  [EXTRACTED]
  cloud/internal/server/server.go → portal/internal/catalog/catalog.go

## Import Cycles
- None detected.

## Communities (98 total, 43 thin omitted)

### Community 0 - "net/http.Request"
Cohesion: 0.23
Nodes (7): ValidName(), itoa(), decodeJSON(), writeErr(), writeJSON(), decodeJSONBody(), readLimitedBody()

### Community 1 - "portal_agent.py"
Cohesion: 0.05
Nodes (20): Agent, AgentError, build_agent(), expand_tilde(), main(), make_handler(), _authorized(), _body_json() (+12 more)

### Community 2 - "installer.py"
Cohesion: 0.11
Nodes (26): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+18 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - ".Ensure"
Cohesion: 0.08
Nodes (22): New(), ociCommand(), sortedEnv(), TestDriverEnsureObserveDeleteIsolation(), TestDriverPortStabilityAndDistinctResources(), TestUnpackLayerExtractsAndRejectsTraversal(), writeFileMode(), UnpackTar() (+14 more)

### Community 5 - "Store"
Cohesion: 0.12
Nodes (23): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+15 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.11
Nodes (10): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+2 more)

### Community 7 - "main"
Cohesion: 0.15
Nodes (16): Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy(), ensurePort() (+8 more)

### Community 8 - "argparse"
Cohesion: 0.07
Nodes (16): apply_host_config(), main(), parse_args(), planned_actions(), collect_status(), main(), _run(), atomic_write_bundle() (+8 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "subprocess"
Cohesion: 0.13
Nodes (13): authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), _totp(), _free_port(), TestRuntimeSSO (+5 more)

### Community 11 - "pathlib"
Cohesion: 0.08
Nodes (16): copy_tree(), TestBackup, make_env(), TestCutover, TestNotify, TestRestore, _ready(), _ready() (+8 more)

### Community 12 - "huma.go"
Cohesion: 0.09
Nodes (16): AgentError, CPUInfo, DiskInfo, MemoryInfo, SystemInfo, apiCodeForStatus(), newHumaError(), apiContextKey (+8 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.06
Nodes (46): SystemInfo, UnitList, UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  } (+38 more)

### Community 14 - "config.go"
Cohesion: 0.36
Nodes (8): getenv(), Load(), loadSecret(), parseBool(), readSecretFile(), TestLoadFromFiles(), TestLoadLLDAPDirectoryConfig(), TestLoadRequiresIssuerAndSecrets()

### Community 15 - "build_env"
Cohesion: 0.06
Nodes (9): build_env(), render_template(), TestRenderAndSecrets, TestRuntimeArtemisCluster, TestRuntimeAutheliaConfig, TestRuntimeCaddy, TestRuntimeQuadlet, _client_block() (+1 more)

### Community 18 - "testing.T"
Cohesion: 0.05
Nodes (56): OIDCVerifier, NewOIDCVerifier(), TestCanonicalResourceID(), TestNewUIDFormatAndUniqueness(), TestValidName(), TestResourceJSONContract(), post(), TestFoundationEndToEnd() (+48 more)

### Community 19 - "New"
Cohesion: 0.12
Nodes (15): Config, New(), parseDuration(), loadErrorTemplate(), newHTTPClient(), healthPresentation(), unitPresentation(), New() (+7 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (52): apiFetch(), errorMessage(), unauthorizedHandler(), load(), load(), actionBusy, actionError, ActionKind (+44 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchitectureData, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "Store"
Cohesion: 0.14
Nodes (29): Logger, TokenService, NewLogger(), TestAuditRedactionAndFilter(), setup(), NewTokenService(), OpenServer(), NewRegistry() (+21 more)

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
Cohesion: 0.14
Nodes (13): redact(), CanonicalResourceID(), jsonDiff(), password(), Operation, Resource, ResourceStatus, Actioner (+5 more)

### Community 32 - "CommandPalette.svelte"
Cohesion: 0.20
Nodes (10): choose(), error, filtered, inputEl, loading, onkeydown(), { open = false, onclose }, query (+2 more)

### Community 33 - "identity/+page.svelte"
Cohesion: 0.07
Nodes (25): svelte@5.63.0, DirectoryGroup, DirectoryListResponse, DirectoryUser, IdentityResponse, MeResponse, { message, title = "Indisponible", onretry }, { className = "h-4 w-full" } (+17 more)

### Community 34 - "_MockOidc"
Cohesion: 0.18
Nodes (3): _free_port(), _MockOidc, TestRuntimeSilo

### Community 35 - "TestPortal"
Cohesion: 0.09
Nodes (6): render_env_example(), TestPortal, TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run()

### Community 36 - "context.Context"
Cohesion: 0.16
Nodes (7): TestIdentityTokensSettingsSecrets(), TestResourceStoreLifecycleAndStaleGeneration(), isUnique(), nowUTC(), ts(), Secret, Setting

### Community 37 - "time.Time"
Cohesion: 0.12
Nodes (17): NewUID(), TestProvidersCatalogSpecsSecretsAndPlan(), TestResourceLifecycleLocksReplaceAndStale(), openTest(), TestOrgHierarchyTenantScoped(), mkRes(), mustUID(), seedOrg() (+9 more)

### Community 39 - ".Apply"
Cohesion: 0.24
Nodes (14): compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults(), schemaObj(), stripSecrets() (+6 more)

### Community 40 - "render_tree"
Cohesion: 0.25
Nodes (6): load_env_file(), load_secrets_dir(), render_file(), render_tree(), main(), parse_args()

### Community 41 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.13
Nodes (13): TestHashAndTokensAndServicePrincipal(), HashSecret(), VerifySecret(), AuthenticateServicePrincipal(), hashToken(), NewServicePrincipalSecret(), scanPrincipal(), scanToken() (+5 more)

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 51 - "go_pkg_strings"
Cohesion: 0.10
Nodes (11): graphQLOperationType(), graphQLQueryDepth(), graphQLSelectionDepth(), parseIfMatch(), graphQLRequest, groupList, lldapGroup, lldapGroupMember (+3 more)

### Community 56 - "session.go"
Cohesion: 0.12
Nodes (9): pkcePair(), csrfMatches(), newOIDCStateStore(), randomToken(), oidcFlowState, oidcStateStore, Session, sessionStore (+1 more)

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

### Community 71 - "TestRuntimePKI"
Cohesion: 0.27
Nodes (3): _cert_serial(), _p12_serial(), TestRuntimePKI

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, #lib, $app/tsconfig

### Community 74 - "bootstrap.go"
Cohesion: 0.16
Nodes (6): bootConfig, Options, Result, main(), Bootstrap(), dirs()

### Community 76 - "frontend.go"
Cohesion: 0.13
Nodes (5): buildCSP(), contentTypeFor(), isBlockedStatic(), isSPARoute(), loadIndexHTML()

### Community 77 - "rbac.go"
Cohesion: 0.27
Nodes (12): TestValidateScope(), ValidateScope(), Authorize(), hasPermission(), InheritedScopes(), PermissionForAction(), scopeMatches(), TestAuthorizeMatrixAndInheritance() (+4 more)

### Community 78 - "Server"
Cohesion: 0.25
Nodes (5): New(), TestRoutesProxyByHostAndRemove(), Config, route, Server

### Community 81 - "Server"
Cohesion: 0.44
Nodes (3): Server, session, jwtExpiry()

### Community 82 - "Server"
Cohesion: 0.07
Nodes (24): ActionResult, Client, LogsResult, UnitStatus, gqlBool(), gqlIdentity(), gqlInt(), gqlService() (+16 more)

### Community 83 - "simpleProvider"
Cohesion: 0.17
Nodes (11): Plan, Registry, ResourceType, key(), RegisterAll(), schema(), rtFor(), simpleProvider (+3 more)

### Community 84 - ".handleGraphQL"
Cohesion: 0.25
Nodes (4): writeGraphQLError(), writeAPIError(), writeAPIErrorFields(), writeJSON()

### Community 85 - "Principal"
Cohesion: 0.36
Nodes (4): Authenticator, Chain, Principal, bearerToken()

### Community 88 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

### Community 91 - "LoadConfig"
Cohesion: 0.40
Nodes (5): Config, ensurePort(), envOr(), LoadConfig(), parseBool()

## Knowledge Gaps
- **3 isolated node(s):** `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 573 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **43 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `net/http.Request`, `Store`, `main`, `testing.T`, `New`, `Store`, `go_pkg_context`, `go_pkg_strings`, `session.go`, `rbac.go`, `.handleGraphQL`, `.Handler`, `.auth`?**
  _High betweenness centrality (0.044) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/portal`, `$app/tsconfig` to the rest of the system?**
  _3 weakly-connected nodes found - possible missing edges._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.053410893707033315 - nodes in this community are weakly interconnected._
- **Why does `build_env()` connect `build_env` to `argparse`, `_Mqtt5`, `subprocess`, `pathlib`, `os`, `TestSilo`, `TestPortal`, `render_tree`, `TestRuntimePKI`, `TestInstallIntegration`?**
  _High betweenness centrality (0.009) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10520487264673312 - nodes in this community are weakly interconnected._
- **Why does `TestApplications` connect `TestApplications` to `pathlib`?**
  _High betweenness centrality (0.009) - this node is a cross-community bridge._
- **Should `ci.yml` be split into smaller, more focused modules?**
  _Cohesion score 0.043478260869565216 - nodes in this community are weakly interconnected._