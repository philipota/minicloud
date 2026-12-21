# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 228 files · ~149,870 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2170 nodes · 6292 edges · 103 communities (64 shown, 39 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 853 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `b7ab43a9`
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
- argparse
- _WebSocketStream
- subprocess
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
- architecture.go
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
- api.ts
- account/+page.svelte
- Icon.svelte
- TestRuntimePKI
- TestProjectSkills
- tsconfig.json
- directoryClient
- +layout.ts
- portal/internal/server/server_test.go
- TestHashAndTokensAndServicePrincipal
- New
- render.py
- newTestServer
- Session
- requireAPIAdminContext
- Service
- status.py
- .test_artemis_mqtt5_qos2_tls_wss_console_auth_and_app_owned_data
- _Mqtt5
- github.com/philipota/arp-homelab/cloud
- oidcManager
- bootstrap_host.py
- .handleGraphQL
- newTestServer
- .test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth
- .architectureData
- portal/tsconfig.json
- RoleAssignment
- TestUnpackLayerExtractsAndRejectsTraversal
- github.com/philipota/arp-homelab/cloud/provider-opentofu
- ValidationError
- portal/src/routes/+layout.svelte
- portal/src/routes/+layout.ts
- TestRuntimePodman

## God Nodes (most connected - your core abstractions)
1. `Store` - 81 edges
2. `Server` - 76 edges
3. `Server` - 58 edges
4. `build_env()` - 58 edges
5. `writeJSON()` - 42 edges
6. `writeErr()` - 37 edges
7. `render_template()` - 37 edges
8. `Resource` - 32 edges
9. `newEnv()` - 27 edges
10. `NewUID()` - 26 edges

## Surprising Connections (you probably didn't know these)
- `TestHashAndTokensAndServicePrincipal()` --calls--> `HashSecret()`  [INFERRED]
  cloud/internal/auth/auth_test.go → cloud/internal/auth/password.go
- `TestHashAndTokensAndServicePrincipal()` --calls--> `NewServicePrincipalSecret()`  [INFERRED]
  cloud/internal/auth/auth_test.go → cloud/internal/auth/tokens.go
- `TestHashAndTokensAndServicePrincipal()` --calls--> `NewTokenService()`  [INFERRED]
  cloud/internal/auth/auth_test.go → cloud/internal/auth/tokens.go
- `TestBackupAndRestoreFullAndSelective()` --calls--> `initStateDB()`  [INFERRED]
  cloud/internal/backup/backup_test.go → cloud/internal/backup/backup.go
- `TestValidName()` --calls--> `ValidName()`  [INFERRED]
  cloud/internal/domain/id_test.go → cloud/internal/domain/id.go

## Import Cycles
- None detected.

## Communities (103 total, 39 thin omitted)

### Community 0 - "Server"
Cohesion: 0.11
Nodes (30): Authenticator, Chain, Principal, HashSecret(), bearerToken(), NewServicePrincipalSecret(), TestValidateScope(), ValidateScope() (+22 more)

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
Cohesion: 0.07
Nodes (24): mustWrite(), New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverPortStabilityAndDistinctResources(), writeFileMode() (+16 more)

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.20
Nodes (16): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, cloneService() (+8 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.11
Nodes (10): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+2 more)

### Community 7 - "Server"
Cohesion: 0.05
Nodes (33): main(), New(), TestRoutesProxyByHostAndRemove(), Config, cookieWriter, Server, session, Config (+25 more)

### Community 8 - "argparse"
Cohesion: 0.12
Nodes (10): main(), parse_args(), atomic_write_bundle(), main(), merge_roots(), split_pem_blocks(), contains_secret(), main() (+2 more)

### Community 10 - "subprocess"
Cohesion: 0.13
Nodes (17): authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), _ready(), _totp(), _ready() (+9 more)

### Community 11 - "pathlib"
Cohesion: 0.08
Nodes (6): TestArchifyArchitecture, TestBackup, make_env(), TestCutover, TestNotify, TestRestore

### Community 12 - "huma.go"
Cohesion: 0.07
Nodes (21): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, apiEnvelopeError, architectureOutput, directoryGroupsOutput, directoryUsersOutput (+13 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.07
Nodes (34): SystemInfo, UnitList, formatBytes(), formatDateTime(), formatUptime(), healthClass(), healthLabel(), healthLabels (+26 more)

### Community 14 - "Client"
Cohesion: 0.15
Nodes (10): ActionResult, Client, CPUInfo, DiskInfo, LogsResult, MemoryInfo, SystemInfo, systemOutput (+2 more)

### Community 15 - "build_env"
Cohesion: 0.05
Nodes (9): build_env(), render_template(), TestPortal, TestRenderAndSecrets, TestRuntimeAutheliaConfig, TestRuntimeCaddy, TestRuntimeQuadlet, _client_block() (+1 more)

### Community 18 - "testing.T"
Cohesion: 0.25
Nodes (23): TestNewUIDFormatAndUniqueness(), TestValidName(), TestResourceJSONContract(), TestVersionIsNonEmpty(), newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs() (+15 more)

### Community 19 - "Load"
Cohesion: 0.15
Nodes (16): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+8 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.06
Nodes (35): ArchEdge, ArchitectureData, edgeTouches(), neighborIds(), edges, startPolling(), onVisibility(), tick() (+27 more)

### Community 22 - "Store"
Cohesion: 0.12
Nodes (38): Logger, Options, Result, Registry, NewLogger(), TestAuditRedactionAndFilter(), setup(), NewTokenService() (+30 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.06
Nodes (39): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+31 more)

### Community 26 - "os"
Cohesion: 0.10
Nodes (16): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+8 more)

### Community 27 - "architecture.go"
Cohesion: 0.23
Nodes (9): archEdgeGeometry(), buildArchitecture(), layerRank(), ArchEdge, archEdgeSpec, ArchitectureData, ArchLayer, ArchNode (+1 more)

### Community 29 - "Resource"
Cohesion: 0.12
Nodes (14): redact(), key(), jsonDiff(), TestResourceStoreLifecycleAndStaleGeneration(), Operation, Resource, ResourceStatus, Manager (+6 more)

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

### Community 36 - "context.Context"
Cohesion: 0.16
Nodes (11): TestIdentityTokensSettingsSecrets(), TestOrgHierarchyTenantScoped(), seedOrg(), TestTwoTenantsSameResourceNamesAndScopedList(), isUnique(), nowUTC(), ts(), Project (+3 more)

### Community 37 - "time.Time"
Cohesion: 0.13
Nodes (14): CanonicalResourceID(), NewUID(), TestCanonicalResourceID(), TestProvidersCatalogSpecsSecretsAndPlan(), TestResourceLifecycleLocksReplaceAndStale(), mkRes(), mustUID(), TestOperationsLocksAndAudit() (+6 more)

### Community 39 - ".Apply"
Cohesion: 0.24
Nodes (14): compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults(), schemaObj(), stripSecrets() (+6 more)

### Community 40 - "Bootstrap"
Cohesion: 0.28
Nodes (8): main(), usage(), Create(), isBackedUpFile(), readPassphrase(), Restore(), safeJoin(), TestBackupAndRestoreFullAndSelective()

### Community 41 - "github.com/graphql-go/graphql.ResolveParams"
Cohesion: 0.21
Nodes (7): gqlBool(), gqlInt(), gqlService(), gqlString(), apiRequestFromContext(), apiSessionFromContext(), requireAPIAdminContext()

### Community 47 - "portal/src/routes/+page.svelte"
Cohesion: 0.06
Nodes (59): actionResource(), api(), assignments, audit, bearer, busy, catalog, clientId (+51 more)

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 50 - "portal/package.json"
Cohesion: 0.08
Nodes (32): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+24 more)

### Community 51 - "bootstrap.go"
Cohesion: 0.07
Nodes (26): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, portalContentType(), RoleDefinition, ensurePort() (+18 more)

### Community 56 - "Server"
Cohesion: 0.17
Nodes (4): contentTypeFor(), isBlockedStatic(), isSPARoute(), Server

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

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 76 - "portal/internal/server/server_test.go"
Cohesion: 0.17
Nodes (6): newFakeAgent(), newMockOIDC(), fakeAgent, mockCode, mockOIDC, testPortal

### Community 77 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.16
Nodes (12): TokenService, TestHashAndTokensAndServicePrincipal(), VerifySecret(), AuthenticateServicePrincipal(), hashToken(), scanPrincipal(), scanToken(), scanOperation() (+4 more)

### Community 78 - "New"
Cohesion: 0.14
Nodes (11): New(), buildCSP(), loadErrorTemplate(), loadIndexHTML(), pkcePair(), New(), newOIDCStateStore(), newSessionStore() (+3 more)

### Community 79 - "render.py"
Cohesion: 0.20
Nodes (6): copy_tree(), load_env_file(), load_secrets_dir(), render_env_example(), render_file(), render_tree()

### Community 80 - "newTestServer"
Cohesion: 0.17
Nodes (9): TestResourceAPIAsyncLocksAndSecrets(), mustJSON(), TestFoundationAPIOrgSettingsRBACAndTokens(), fakeJWT(), newTestServer(), TestProxyHealthAndLogoutInterception(), TestProxyInjectsAdminSessionAndCachesLogin(), TestProxyRequiresAutheliaHeadersAndAdminGroup() (+1 more)

### Community 81 - "Session"
Cohesion: 0.30
Nodes (4): csrfMatches(), Session, sessionStore, User

### Community 82 - "requireAPIAdminContext"
Cohesion: 0.21
Nodes (4): gqlIdentity(), gqlUser(), newAPIError(), emptyInput

### Community 83 - "Service"
Cohesion: 0.18
Nodes (6): Plan, ResourceType, password(), rtFor(), simpleProvider, Service

### Community 84 - "status.py"
Cohesion: 0.10
Nodes (6): collect_status(), main(), _run(), make_env_file(), TestInstallIntegration, TestStatus

### Community 85 - ".test_artemis_mqtt5_qos2_tls_wss_console_auth_and_app_owned_data"
Cohesion: 0.22
Nodes (6): TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia(), make_jwt()

### Community 86 - "_Mqtt5"
Cohesion: 0.18
Nodes (9): TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run(), TestRuntimeArtemisCluster, cross_node(), _Mqtt5, _utf8() (+1 more)

### Community 88 - "oidcManager"
Cohesion: 0.22
Nodes (4): OIDCVerifier, NewOIDCVerifier(), newOIDCManager(), oidcManager

### Community 89 - "bootstrap_host.py"
Cohesion: 0.33
Nodes (4): apply_host_config(), main(), parse_args(), planned_actions()

### Community 90 - ".handleGraphQL"
Cohesion: 0.29
Nodes (5): graphQLOperationType(), graphQLQueryDepth(), graphQLSelectionDepth(), writeGraphQLError(), writeJSON()

### Community 91 - "newTestServer"
Cohesion: 0.25
Nodes (7): newTestServer(), TestProxyCachesHawtioLoginAndInterceptsAuthRoutes(), TestProxyHealthAndConfig(), TestProxyRequiresAutheliaHeadersAndAdminGroup(), TestProxyRestrictsSourceToInternalTLSGateway(), TestProxyRestrictsSourceToInternalTLSGateway(), New()

### Community 92 - ".test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth"
Cohesion: 0.36
Nodes (6): _free_port(), TestRuntimeSSO, authorize(), curl(), make_cert(), run()

### Community 93 - ".architectureData"
Cohesion: 0.33
Nodes (4): UnitStatus, healthPresentation(), unitPresentation(), listUnitsOutput

### Community 94 - "portal/tsconfig.json"
Cohesion: 0.29
Nodes (6): compilerOptions, paths, contentMappers, extends, include, $app/tsconfig

### Community 97 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.67
Nodes (3): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile()

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/cloud`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 634 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **39 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `Server`, `portal/internal/catalog/catalog.go`, `Server`, `huma.go`, `Client`, `Load`, `Client`, `github.com/graphql-go/graphql.ResolveParams`, `bootstrap.go`, `directoryClient`, `New`, `Session`, `requireAPIAdminContext`, `oidcManager`, `.handleGraphQL`, `.architectureData`?**
  _High betweenness centrality (0.021) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/cloud`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud/provider-opentofu` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.10866910866910867 - nodes in this community are weakly interconnected._
- **Why does `vitest` connect `package.json` to `routes/+page.svelte`, `architecture/+page.svelte`, `api.ts`?**
  _High betweenness centrality (0.010) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.053410893707033315 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `Server` to `Server`, `Store`, `bootstrap.go`, `Server`?**
  _High betweenness centrality (0.009) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10520487264673312 - nodes in this community are weakly interconnected._