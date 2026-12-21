# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 218 files · ~146,043 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 59 file(s) not represented in the graph (top: .example 20, .container 19, (none) 8)

## Summary
- 2050 nodes · 6037 edges · 90 communities (52 shown, 38 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 839 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `2829c009`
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
- argparse
- _Mqtt5
- subprocess
- pathlib
- huma.go
- routes/+page.svelte
- Client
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
- cert_bootstrap.sh
- TestArchifyArchitecture
- bootstrap.go
- arp-homelab.sh
- backup.sh
- silo_init.sh
- step_ca_init.sh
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
- directoryClient
- +layout.ts
- TestHashAndTokensAndServicePrincipal
- Server
- TestInstallIntegration
- Server
- Server
- requireAPIAdminContext
- Service
- status.py
- .test_real_authelia_auth_code_pkce_totp_token_authenticates_artemis_mqtt
- github.com/philipota/arp-homelab/cloud
- Allowlist
- .Handler
- .Run
- cookieWriter
- cookieWriter
- github.com/philipota/arp-homelab/cloud/provider-opentofu

## God Nodes (most connected - your core abstractions)
1. `Server` - 129 edges
2. `Store` - 81 edges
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
- `Server` --references--> `Config`  [EXTRACTED]
  cloud/internal/server/server.go → portal/internal/config/config.go
- `Server` --references--> `directoryClient`  [EXTRACTED]
  cloud/internal/server/server.go → portal/internal/server/directory.go
- `Server` --references--> `statusProvider`  [EXTRACTED]
  cloud/internal/server/server.go → portal/internal/server/status.go

## Import Cycles
- None detected.

## Communities (90 total, 38 thin omitted)

### Community 0 - "Server"
Cohesion: 0.07
Nodes (40): Principal, TestValidateScope(), ValidateScope(), ValidName(), Authorize(), hasPermission(), InheritedScopes(), PermissionForAction() (+32 more)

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
Nodes (21): mustWrite(), New(), ociCommand(), sortedEnv(), writeFileMode(), NewPortAllocator(), fakeRuntime, BackupManager (+13 more)

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.19
Nodes (17): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+9 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.11
Nodes (10): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+2 more)

### Community 7 - "main"
Cohesion: 0.12
Nodes (20): Config, Config, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy() (+12 more)

### Community 8 - "argparse"
Cohesion: 0.12
Nodes (13): apply_host_config(), main(), parse_args(), planned_actions(), build_archive(), main(), sha256(), should_include() (+5 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "subprocess"
Cohesion: 0.11
Nodes (16): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer, authelia_password_hash(), _b64_authelia() (+8 more)

### Community 11 - "pathlib"
Cohesion: 0.06
Nodes (20): atomic_write_bundle(), merge_roots(), split_pem_blocks(), TestBackup, make_env(), TestCutover, TestNotify, TestRestore (+12 more)

### Community 12 - "huma.go"
Cohesion: 0.07
Nodes (21): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, apiEnvelopeError, architectureOutput, directoryGroupsOutput, directoryUsersOutput (+13 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.06
Nodes (46): SystemInfo, UnitList, UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  } (+38 more)

### Community 14 - "Client"
Cohesion: 0.13
Nodes (13): ActionResult, Client, CPUInfo, DiskInfo, LogsResult, MemoryInfo, SystemInfo, UnitStatus (+5 more)

### Community 15 - "build_env"
Cohesion: 0.04
Nodes (19): build_env(), copy_tree(), load_env_file(), load_secrets_dir(), render_env_example(), render_file(), render_template(), render_tree() (+11 more)

### Community 18 - "testing.T"
Cohesion: 0.06
Nodes (56): OIDCVerifier, NewOIDCVerifier(), TestNewUIDFormatAndUniqueness(), TestValidName(), TestResourceJSONContract(), post(), TestFoundationEndToEnd(), TestDriverBackupRestoreDataDir() (+48 more)

### Community 19 - "statusProvider"
Cohesion: 0.18
Nodes (11): Config, buildCSP(), loadErrorTemplate(), loadIndexHTML(), newHTTPClient(), New(), newSessionStore(), newStatusProvider() (+3 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (52): apiFetch(), errorMessage(), unauthorizedHandler(), load(), load(), actionBusy, actionError, ActionKind (+44 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchitectureData, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "Store"
Cohesion: 0.13
Nodes (34): Logger, Options, Result, Registry, NewLogger(), TestAuditRedactionAndFilter(), NewTokenService(), Bootstrap() (+26 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.07
Nodes (35): devDependencies, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5, @tailwindcss/vite@4.3.5 (+27 more)

### Community 26 - "os"
Cohesion: 0.09
Nodes (17): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+9 more)

### Community 27 - "architecture.go"
Cohesion: 0.24
Nodes (11): archEdgeGeometry(), buildArchitecture(), layerRank(), healthPresentation(), unitPresentation(), ArchEdge, archEdgeSpec, ArchitectureData (+3 more)

### Community 29 - "Resource"
Cohesion: 0.14
Nodes (13): redact(), jsonDiff(), scanOperation(), scanResource(), TestResourceStoreLifecycleAndStaleGeneration(), Condition, Operation, Resource (+5 more)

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
Cohesion: 0.13
Nodes (12): scanAssignments(), TestIdentityTokensSettingsSecrets(), mustUID(), TestOperationsLocksAndAudit(), isUnique(), nowUTC(), ts(), ResourceLock (+4 more)

### Community 37 - "time.Time"
Cohesion: 0.14
Nodes (15): CanonicalResourceID(), NewUID(), TestCanonicalResourceID(), TestProvidersCatalogSpecsSecretsAndPlan(), TestResourceLifecycleLocksReplaceAndStale(), openTest(), TestOrgHierarchyTenantScoped(), mkRes() (+7 more)

### Community 39 - ".Apply"
Cohesion: 0.22
Nodes (15): schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults(), schemaObj() (+7 more)

### Community 40 - "Bootstrap"
Cohesion: 0.21
Nodes (9): main(), usage(), Create(), initStateDB(), isBackedUpFile(), readPassphrase(), Restore(), safeJoin() (+1 more)

### Community 41 - "github.com/graphql-go/graphql.ResolveParams"
Cohesion: 0.24
Nodes (4): gqlBool(), gqlInt(), gqlService(), gqlString()

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 51 - "bootstrap.go"
Cohesion: 0.06
Nodes (31): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, RoleDefinition, getenv(), Load() (+23 more)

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

### Community 77 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.12
Nodes (16): Authenticator, Chain, TokenService, setup(), TestHashAndTokensAndServicePrincipal(), HashSecret(), VerifySecret(), AuthenticateServicePrincipal() (+8 more)

### Community 78 - "Server"
Cohesion: 0.25
Nodes (5): New(), TestRoutesProxyByHostAndRemove(), Config, route, Server

### Community 81 - "Server"
Cohesion: 0.44
Nodes (3): Server, session, jwtExpiry()

### Community 82 - "requireAPIAdminContext"
Cohesion: 0.21
Nodes (7): gqlIdentity(), gqlUser(), apiRequestFromContext(), apiSessionFromContext(), newAPIError(), requireAPIAdminContext(), emptyInput

### Community 83 - "Service"
Cohesion: 0.18
Nodes (8): Plan, ResourceType, password(), rtFor(), TestSecretsCryptoAndIsolation(), simpleProvider, Service, testEnv

### Community 84 - "status.py"
Cohesion: 0.19
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 86 - ".test_real_authelia_auth_code_pkce_totp_token_authenticates_artemis_mqtt"
Cohesion: 0.47
Nodes (4): TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run()

### Community 88 - "Allowlist"
Cohesion: 0.53
Nodes (3): remoteIP(), Allowlist, cacheEntry

### Community 92 - ".Run"
Cohesion: 0.33
Nodes (3): fakeRunner, OSRunner, Runner

## Knowledge Gaps
- **4 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 582 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **38 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `portal/internal/catalog/catalog.go`, `main`, `huma.go`, `Client`, `testing.T`, `statusProvider`, `Store`, `architecture.go`, `github.com/graphql-go/graphql.ResolveParams`, `bootstrap.go`, `directoryClient`, `requireAPIAdminContext`, `.Handler`?**
  _High betweenness centrality (0.036) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _4 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.06754568586629656 - nodes in this community are weakly interconnected._
- **Why does `build_env()` connect `build_env` to `argparse`, `_Mqtt5`, `subprocess`, `pathlib`, `os`, `TestSilo`, `TestRuntimePKI`, `TestInstallIntegration`, `status.py`, `.test_real_authelia_auth_code_pkce_totp_token_authenticates_artemis_mqtt`?**
  _High betweenness centrality (0.010) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0602322206095791 - nodes in this community are weakly interconnected._
- **Why does `svelte` connect `identity/+page.svelte` to `routes/+page.svelte`, `[id]/+page.svelte`, `architecture/+page.svelte`, `package.json`, `services/+page.svelte`, `account/+page.svelte`?**
  _High betweenness centrality (0.010) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.13636363636363635 - nodes in this community are weakly interconnected._