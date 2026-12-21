# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 244 files · ~160,838 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2301 nodes · 6922 edges · 106 communities (70 shown, 36 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 971 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `8fd1c81f`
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
- os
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
- Operation
- validate.py
- Resource
- render.py
- argparse
- web/src/routes/+layout.svelte
- identity/+page.svelte
- _MockOidc
- Client
- NewUID
- time.Time
- api
- .Apply
- fakeRuntime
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
- architecture.go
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
- Registry
- +layout.ts
- portal/internal/server/server_test.go
- Create
- context.Context
- Service
- testing.T
- server/session.go
- requireAPIAdminContext
- validate.py
- status.py
- SessionStore
- directoryClient
- github.com/philipota/arp-homelab/cloud
- net/http.Client
- .test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth
- portal_agent.py
- apiEnvelopeError
- statusProvider
- TestGraphifyProject
- portal/tsconfig.json
- TestInstallIntegration
- TestUnpackLayerExtractsAndRejectsTraversal
- TestRepoHygiene
- TestProjectSkills
- portal/src/routes/+layout.svelte
- portal/src/routes/+layout.ts
- Server
- refreshAll
- TestArchifyArchitecture
- TestPrekProject

## God Nodes (most connected - your core abstractions)
1. `Store` - 100 edges
2. `Server` - 80 edges
3. `Server` - 76 edges
4. `build_env()` - 58 edges
5. `writeJSON()` - 54 edges
6. `writeErr()` - 50 edges
7. `Resource` - 46 edges
8. `render_template()` - 37 edges
9. `NewUID()` - 32 edges
10. `Operation` - 28 edges

## Surprising Connections (you probably didn't know these)
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → cloud/internal/dnsserver/server.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/lldapproxy/proxy_test.go → cloud/internal/dnsserver/server.go
- `newTestPortal()` --calls--> `New()`  [INFERRED]
  portal/internal/server/server_test.go → cloud/internal/dnsserver/server.go
- `TestManagedSystemIdentityLifecycleAndToken()` --calls--> `newEnv()`  [INFERRED]
  cloud/internal/server/identity_test.go → cloud/internal/server/server_test.go
- `TestPortalOIDCLoginSessionCSRFAndAPI()` --calls--> `newEnv()`  [INFERRED]
  cloud/internal/server/oidc_test.go → cloud/internal/server/server_test.go

## Import Cycles
- None detected.

## Communities (106 total, 36 thin omitted)

### Community 0 - "Server"
Cohesion: 0.07
Nodes (40): Authenticator, Chain, Principal, VerifyManagedIdentityKey(), HashSecret(), bearerToken(), NewServicePrincipalSecret(), TestValidateScope() (+32 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.06
Nodes (16): Agent, AgentError, make_handler(), _authorized(), _body_json(), do_GET(), do_POST(), _error() (+8 more)

### Community 2 - "installer.py"
Cohesion: 0.14
Nodes (22): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+14 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - ".Ensure"
Cohesion: 0.10
Nodes (17): mustWrite(), New(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverPortStabilityAndDistinctResources(), writeFileMode(), NewPortAllocator() (+9 more)

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.17
Nodes (17): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+9 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.11
Nodes (10): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+2 more)

### Community 7 - "Server"
Cohesion: 0.05
Nodes (34): TestBootstrapAndFirstRunSetup(), New(), TestRoutesProxyByHostAndRemove(), Config, cookieWriter, Server, session, Config (+26 more)

### Community 8 - "os"
Cohesion: 0.09
Nodes (12): apply_host_config(), main(), parse_args(), planned_actions(), main(), parse_args(), check_data_ownership(), data_mount_relpaths() (+4 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "test_runtime_artemis_authelia_oidc.py"
Cohesion: 0.11
Nodes (19): authelia_password_hash(), _b64_authelia(), _ready(), TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run(), _totp() (+11 more)

### Community 11 - "pathlib"
Cohesion: 0.10
Nodes (5): TestBackup, make_env(), TestCutover, TestNotify, TestRestore

### Community 12 - "huma.go"
Cohesion: 0.08
Nodes (19): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, directoryGroupsOutput, directoryUsersOutput, getServiceInput, getServiceOutput (+11 more)

### Community 13 - "routes/+page.svelte"
Cohesion: 0.06
Nodes (46): StatusSnapshot, SystemInfo, UnitStatus, internalURL, openLabel, openURL, publicURL, {
    service,
    health,
    unit,
    unitsAvailable = true,
  } (+38 more)

### Community 14 - "Client"
Cohesion: 0.14
Nodes (11): ActionResult, Client, CPUInfo, DiskInfo, LogsResult, MemoryInfo, SystemInfo, New() (+3 more)

### Community 15 - "build_env"
Cohesion: 0.05
Nodes (9): build_env(), render_template(), TestPortal, TestRuntimeArtemisCluster, TestRuntimeAutheliaConfig, TestRuntimeCaddy, TestRuntimeQuadlet, _client_block() (+1 more)

### Community 18 - "testing.T"
Cohesion: 0.24
Nodes (21): newDirectoryClient(), newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo() (+13 more)

### Community 19 - "Load"
Cohesion: 0.16
Nodes (17): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+9 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchNode, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "Store"
Cohesion: 0.12
Nodes (39): Logger, TokenService, main(), NewLogger(), TestAuditRedactionAndFilter(), setup(), NewTokenService(), initStateDB() (+31 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.07
Nodes (37): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+29 more)

### Community 26 - "os"
Cohesion: 0.16
Nodes (10): collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services(), env_key(), inject_userns() (+2 more)

### Community 27 - "Operation"
Cohesion: 0.24
Nodes (6): redact(), scanOperation(), Operation, Manager, ParamActioner, Service

### Community 29 - "Resource"
Cohesion: 0.10
Nodes (16): jsonUnmarshal(), normalizeName(), jsonDiff(), password(), zoneDomain(), Condition, Resource, ResourceStatus (+8 more)

### Community 30 - "render.py"
Cohesion: 0.10
Nodes (7): copy_tree(), load_env_file(), load_secrets_dir(), render_env_example(), render_file(), render_tree(), TestSilo

### Community 31 - "argparse"
Cohesion: 0.11
Nodes (12): build_archive(), main(), sha256(), should_include(), main(), parse_args(), main(), parse_args() (+4 more)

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
Cohesion: 0.16
Nodes (11): TestIdentityTokensSettingsSecrets(), openTest(), TestOrgHierarchyTenantScoped(), mustUID(), seedOrg(), TestOperationsLocksAndAudit(), TestResourceStoreLifecycleAndStaleGeneration(), TestTwoTenantsSameResourceNamesAndScopedList() (+3 more)

### Community 37 - "time.Time"
Cohesion: 0.13
Nodes (12): CanonicalResourceID(), scanToken(), scanResource(), mkRes(), parseTS(), AuditEvent, Project, ResourceGroup (+4 more)

### Community 38 - "api"
Cohesion: 0.14
Nodes (22): addGroupMember(), api(), createAssignment(), createCustomRole(), createGroup(), createPrincipalGroup(), createProject(), createResource() (+14 more)

### Community 39 - ".Apply"
Cohesion: 0.20
Nodes (16): oidcFlowClaims, schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults() (+8 more)

### Community 40 - "fakeRuntime"
Cohesion: 0.15
Nodes (8): ociCommand(), fakeRuntime, BackupManager, ObservedState, Port, Runtime, ServiceSpec, Volume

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
Nodes (22): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, Options, Result, main() (+14 more)

### Community 56 - "architecture.go"
Cohesion: 0.23
Nodes (9): archEdgeGeometry(), buildArchitecture(), layerRank(), ArchEdge, archEdgeSpec, ArchitectureData, ArchLayer, ArchNode (+1 more)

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

### Community 74 - "Registry"
Cohesion: 0.24
Nodes (7): Plan, Registry, ResourceType, key(), RegisterAll(), specString(), rtFor()

### Community 76 - "portal/internal/server/server_test.go"
Cohesion: 0.19
Nodes (5): newFakeAgent(), newMockOIDC(), fakeAgent, mockCode, mockOIDC

### Community 77 - "Create"
Cohesion: 0.33
Nodes (6): Create(), isBackedUpFile(), readPassphrase(), Restore(), safeJoin(), TestBackupAndRestoreFullAndSelective()

### Community 78 - "context.Context"
Cohesion: 0.10
Nodes (13): TestHashAndTokensAndServicePrincipal(), VerifySecret(), AuthenticateServicePrincipal(), hashToken(), scanAssignments(), scanPrincipal(), ManagedIdentity, Principal (+5 more)

### Community 79 - "Service"
Cohesion: 0.28
Nodes (3): Secret, keyVaultProvider, Service

### Community 80 - "testing.T"
Cohesion: 0.09
Nodes (26): TestCanonicalResourceID(), TestNewUIDFormatAndUniqueness(), TestValidName(), TestResourceJSONContract(), post(), TestFoundationEndToEnd(), TestManagedSystemIdentityLifecycleAndToken(), TestPortalOIDCLoginSessionCSRFAndAPI() (+18 more)

### Community 81 - "server/session.go"
Cohesion: 0.17
Nodes (10): pkcePair(), csrfMatches(), newOIDCStateStore(), newSessionStore(), randomToken(), oidcFlowState, oidcStateStore, Session (+2 more)

### Community 82 - "requireAPIAdminContext"
Cohesion: 0.28
Nodes (5): apiRequestFromContext(), newAPIError(), requireAPIAdminContext(), architectureOutput, emptyInput

### Community 83 - "validate.py"
Cohesion: 0.36
Nodes (4): contains_secret(), main(), parse_args(), verify_repo()

### Community 84 - "status.py"
Cohesion: 0.19
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 85 - "SessionStore"
Cohesion: 0.24
Nodes (7): SessionStore, WebSession, NewManagedIdentityKey(), pkce(), NewSessionStore(), randomB64(), sessionHash()

### Community 86 - "directoryClient"
Cohesion: 0.29
Nodes (5): directoryClient, DirectoryGroup, DirectoryGroupRef, DirectoryMember, DirectoryUser

### Community 88 - "net/http.Client"
Cohesion: 0.14
Nodes (9): oidcFlow, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups(), NewOIDCVerifier() (+1 more)

### Community 89 - ".test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth"
Cohesion: 0.36
Nodes (6): _free_port(), TestRuntimeSSO, authorize(), curl(), make_cert(), run()

### Community 90 - "portal_agent.py"
Cohesion: 0.31
Nodes (4): build_agent(), expand_tilde(), main(), socket_path()

### Community 91 - "apiEnvelopeError"
Cohesion: 0.33
Nodes (3): apiEnvelopeError, apiErrorBody, apiErrorEnvelope

### Community 92 - "statusProvider"
Cohesion: 0.70
Nodes (3): statusProvider, StatusResult, statusSnapshot

### Community 94 - "portal/tsconfig.json"
Cohesion: 0.29
Nodes (6): compilerOptions, paths, contentMappers, extends, include, $app/tsconfig

### Community 97 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.67
Nodes (3): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile()

### Community 104 - "Server"
Cohesion: 0.15
Nodes (8): gqlBool(), gqlIdentity(), gqlInt(), gqlService(), gqlString(), gqlUser(), apiSessionFromContext(), Server

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 637 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **36 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `Server`, `portal/internal/catalog/catalog.go`, `Server`, `huma.go`, `Client`, `Load`, `Client`, `.apiAuthMiddleware`, `.architectureData`, `bootstrap.go`, `server/session.go`, `requireAPIAdminContext`, `directoryClient`, `net/http.Client`, `statusProvider`?**
  _High betweenness centrality (0.015) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/portal`, `$app/tsconfig` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.07021276595744681 - nodes in this community are weakly interconnected._
- **Why does `build_env()` connect `build_env` to `os`, `_Mqtt5`, `test_runtime_artemis_authelia_oidc.py`, `pathlib`, `os`, `render.py`, `argparse`, `TestRuntimePKI`, `validate.py`, `status.py`, `.test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth`, `TestInstallIntegration`?**
  _High betweenness centrality (0.012) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.05858585858585859 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `Server` to `Server`, `Store`, `bootstrap.go`, `SessionStore`, `net/http.Client`, `Server`?**
  _High betweenness centrality (0.010) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.13636363636363635 - nodes in this community are weakly interconnected._