# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 244 files · ~161,478 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2302 nodes · 6925 edges · 99 communities (67 shown, 32 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 971 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `f5d569bf`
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
- Server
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
- New
- [id]/+page.svelte
- architecture/+page.svelte
- Store
- hooks
- package.json
- TestFoundation
- os
- TestResourceStoreLifecycleAndStaleGeneration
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
- Server
- New
- TestHostConfig
- TestSecurity
- MockGitHub
- TestSilo
- oidcStateStore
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
- subprocess
- actionResource
- tsconfig.json
- SystemInfo
- +layout.ts
- mockOIDC
- Create
- context.Context
- Service
- testing.T
- Session
- requireAPIAdminContext
- cookieWriter
- status.py
- directoryClient
- github.com/philipota/arp-homelab/cloud
- .test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth
- apiEnvelopeError
- TestGraphifyProject
- portal/tsconfig.json
- TestUnpackLayerExtractsAndRejectsTraversal
- TestRepoHygiene
- TestProjectSkills
- portal/src/routes/+layout.svelte
- portal/src/routes/+layout.ts
- Server
- refreshAll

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
- `newTestPortal()` --calls--> `New()`  [INFERRED]
  portal/internal/server/server_test.go → cloud/internal/dnsserver/server.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → cloud/internal/dnsserver/server.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/lldapproxy/proxy_test.go → cloud/internal/dnsserver/server.go
- `New()` --calls--> `buildPortalCSP()`  [INFERRED]
  cloud/internal/server/server.go → cloud/internal/server/portal.go
- `RegisterAll()` --calls--> `schema()`  [INFERRED]
  cloud/internal/providers/catalog.go → cloud/internal/providers/common.go

## Import Cycles
- None detected.

## Communities (99 total, 32 thin omitted)

### Community 0 - "Server"
Cohesion: 0.08
Nodes (31): Authenticator, Chain, Principal, VerifyManagedIdentityKey(), bearerToken(), TestValidateScope(), ValidateScope(), ValidName() (+23 more)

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
Nodes (25): mustWrite(), New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverPortStabilityAndDistinctResources(), writeFileMode() (+17 more)

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.09
Nodes (29): SessionStore, WebSession, File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch (+21 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.11
Nodes (10): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+2 more)

### Community 7 - "Server"
Cohesion: 0.14
Nodes (15): Config, cookieWriter, Server, session, artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck() (+7 more)

### Community 8 - "Server"
Cohesion: 0.12
Nodes (8): TestBootstrapAndFirstRunSetup(), New(), TestRoutesProxyByHostAndRemove(), Config, route, Server, fakeRunner, OSRunner

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "test_runtime_artemis_authelia_oidc.py"
Cohesion: 0.12
Nodes (12): authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert() (+4 more)

### Community 11 - "pathlib"
Cohesion: 0.07
Nodes (7): TestArchifyArchitecture, TestBackup, TestNotify, TestPrekProject, TestQuadletmanAndApps, TestRestore, _client_block()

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
Cohesion: 0.20
Nodes (7): ActionResult, Client, LogsResult, UnitStatus, listUnitsOutput, unitActionOutput, unitLogsOutput

### Community 15 - "build_env"
Cohesion: 0.05
Nodes (9): build_env(), render_template(), TestPortal, TestRenderAndSecrets, TestRuntimeArtemisCluster, TestRuntimeAutheliaConfig, TestRuntimeCaddy, TestRuntimeQuadlet (+1 more)

### Community 18 - "testing.T"
Cohesion: 0.23
Nodes (21): newDirectoryClient(), newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo() (+13 more)

### Community 19 - "New"
Cohesion: 0.12
Nodes (9): New(), buildCSP(), contentTypeFor(), isBlockedStatic(), isSPARoute(), loadErrorTemplate(), loadIndexHTML(), New() (+1 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchNode, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "Store"
Cohesion: 0.12
Nodes (37): Logger, TokenService, Plan, Registry, ResourceType, NewLogger(), TestAuditRedactionAndFilter(), setup() (+29 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.07
Nodes (37): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+29 more)

### Community 26 - "os"
Cohesion: 0.10
Nodes (16): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+8 more)

### Community 27 - "TestResourceStoreLifecycleAndStaleGeneration"
Cohesion: 0.23
Nodes (5): scanToken(), scanResource(), TestResourceStoreLifecycleAndStaleGeneration(), Token, rowScanner

### Community 28 - "validate.py"
Cohesion: 0.13
Nodes (5): contains_secret(), main(), parse_args(), verify_repo(), TestEndToEnd

### Community 29 - "Resource"
Cohesion: 0.11
Nodes (16): redact(), specString(), jsonDiff(), zoneDomain(), scanOperation(), Operation, Resource, ResourceStatus (+8 more)

### Community 30 - "render.py"
Cohesion: 0.15
Nodes (8): copy_tree(), load_env_file(), load_secrets_dir(), render_env_example(), render_file(), render_tree(), main(), parse_args()

### Community 31 - "argparse"
Cohesion: 0.15
Nodes (8): apply_host_config(), main(), parse_args(), planned_actions(), atomic_write_bundle(), main(), merge_roots(), split_pem_blocks()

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
Cohesion: 0.13
Nodes (17): TestHashAndTokensAndServicePrincipal(), HashSecret(), VerifySecret(), AuthenticateServicePrincipal(), hashToken(), NewServicePrincipalSecret(), NewUID(), TestIdentityTokensSettingsSecrets() (+9 more)

### Community 37 - "time.Time"
Cohesion: 0.16
Nodes (10): CanonicalResourceID(), TestCanonicalResourceID(), mkRes(), parseTS(), AuditEvent, Condition, Project, ResourceGroup (+2 more)

### Community 38 - "api"
Cohesion: 0.14
Nodes (22): addGroupMember(), api(), createAssignment(), createCustomRole(), createGroup(), createPrincipalGroup(), createProject(), createResource() (+14 more)

### Community 39 - ".Apply"
Cohesion: 0.20
Nodes (16): oidcFlowClaims, schema(), compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults() (+8 more)

### Community 40 - "Server"
Cohesion: 0.20
Nodes (8): Config, Server, session, jwtExpiry(), New(), remoteIP(), Allowlist, cacheEntry

### Community 41 - "New"
Cohesion: 0.20
Nodes (6): main(), jsonUnmarshal(), New(), normalizeName(), TestDNSServerServesAZoneRecords(), Handler

### Community 46 - "oidcStateStore"
Cohesion: 0.33
Nodes (5): pkcePair(), newOIDCStateStore(), randomToken(), oidcFlowState, oidcStateStore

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
Cohesion: 0.05
Nodes (48): AgentError, oidcClaims, oidcFlow, OIDCIdentity, OIDCManager, OIDCVerifier, tlsConfig, Manifest (+40 more)

### Community 56 - "architecture.go"
Cohesion: 0.24
Nodes (11): archEdgeGeometry(), buildArchitecture(), layerRank(), healthPresentation(), unitPresentation(), ArchEdge, archEdgeSpec, ArchitectureData (+3 more)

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

### Community 74 - "SystemInfo"
Cohesion: 0.33
Nodes (5): CPUInfo, DiskInfo, MemoryInfo, SystemInfo, systemOutput

### Community 76 - "mockOIDC"
Cohesion: 0.25
Nodes (4): newMockOIDC(), mockCode, mockOIDC, testEnv

### Community 77 - "Create"
Cohesion: 0.18
Nodes (12): Options, Result, main(), usage(), Create(), isBackedUpFile(), readPassphrase(), Restore() (+4 more)

### Community 78 - "context.Context"
Cohesion: 0.12
Nodes (8): scanAssignments(), scanPrincipal(), ManagedIdentity, Principal, RoleAssignment, RoleDefinition, Setting, Store

### Community 79 - "Service"
Cohesion: 0.24
Nodes (4): password(), Secret, simpleProvider, Service

### Community 80 - "testing.T"
Cohesion: 0.08
Nodes (29): TestNewUIDFormatAndUniqueness(), TestValidName(), TestResourceJSONContract(), post(), TestFoundationEndToEnd(), TestOperationLifecycleAndIdempotency(), TestProvidersCatalogSpecsSecretsAndPlan(), TestServiceVerticalsCatalogAndDNS() (+21 more)

### Community 81 - "Session"
Cohesion: 0.27
Nodes (5): gqlIdentity(), gqlUser(), Session, sessionStore, User

### Community 82 - "requireAPIAdminContext"
Cohesion: 0.28
Nodes (5): apiRequestFromContext(), apiSessionFromContext(), newAPIError(), requireAPIAdminContext(), emptyInput

### Community 84 - "status.py"
Cohesion: 0.10
Nodes (6): collect_status(), main(), _run(), make_env_file(), TestInstallIntegration, TestStatus

### Community 86 - "directoryClient"
Cohesion: 0.29
Nodes (3): newFakeAgent(), directoryClient, fakeAgent

### Community 89 - ".test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth"
Cohesion: 0.36
Nodes (6): _free_port(), TestRuntimeSSO, authorize(), curl(), make_cert(), run()

### Community 91 - "apiEnvelopeError"
Cohesion: 0.33
Nodes (3): apiEnvelopeError, apiErrorBody, apiErrorEnvelope

### Community 94 - "portal/tsconfig.json"
Cohesion: 0.29
Nodes (6): compilerOptions, paths, contentMappers, extends, include, $app/tsconfig

### Community 97 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.67
Nodes (3): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile()

### Community 104 - "Server"
Cohesion: 0.17
Nodes (6): gqlBool(), gqlInt(), gqlService(), gqlString(), Server, csrfMatches()

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 638 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **32 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `Server`, `portal/internal/catalog/catalog.go`, `huma.go`, `Client`, `New`, `Client`, `Server`, `oidcStateStore`, `bootstrap.go`, `architecture.go`, `SystemInfo`, `Session`, `requireAPIAdminContext`, `directoryClient`?**
  _High betweenness centrality (0.020) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.07962419260129183 - nodes in this community are weakly interconnected._
- **Why does `build_env()` connect `build_env` to `_Mqtt5`, `test_runtime_artemis_authelia_oidc.py`, `pathlib`, `os`, `validate.py`, `render.py`, `argparse`, `TestSilo`, `subprocess`, `status.py`, `.test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth`?**
  _High betweenness centrality (0.012) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.053410893707033315 - nodes in this community are weakly interconnected._
- **Why does `TestApplications` connect `TestApplications` to `pathlib`?**
  _High betweenness centrality (0.008) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10520487264673312 - nodes in this community are weakly interconnected._