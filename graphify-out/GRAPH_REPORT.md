# Graph Report - arp-homelab  (2026-12-22)

## Corpus Check
- 255 files · ~173,478 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 60 file(s) not represented in the graph (top: .example 20, .container 19, (none) 9)

## Summary
- 2439 nodes · 7487 edges · 104 communities (69 shown, 35 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 1059 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `33250eb2`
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
- Portal.svelte
- _Mqtt5
- secrets_init.py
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
- argparse
- provider-opentofu/resources.go
- web/src/routes/+layout.svelte
- identity/+page.svelte
- _MockOidc
- Client
- Server
- time.Time
- api
- .Apply
- setURL
- .Run
- TestHostConfig
- TestSecurity
- MockGitHub
- TestSilo
- Service
- .PlanUpdate
- cert_bootstrap.sh
- portal/package.json
- bootstrap.go
- arp-homelab.sh
- backup.sh
- silo_init.sh
- step_ca_init.sh
- refreshResourceCollections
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
- .test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth
- tsconfig.json
- graphql.go
- +layout.ts
- mockOIDC
- Create
- Store
- statusProvider
- testing.T
- server/session.go
- SessionStore
- config.go
- status.py
- graphql.go
- directoryClient
- github.com/philipota/arp-homelab/cloud
- TestInstallIntegration
- .test_real_authelia_auth_code_pkce_totp_token_authenticates_artemis_mqtt
- TestQuadletmanAndApps
- apiEnvelopeError
- RoleAssignment
- TestGraphifyProject
- portal/tsconfig.json
- TestUnpackLayerExtractsAndRejectsTraversal
- TestArchifyArchitecture
- TestRepoHygiene
- TestProjectSkills
- portal/src/routes/+layout.svelte
- portal/src/routes/+layout.ts
- TestPrekProject
- .architectureData

## God Nodes (most connected - your core abstractions)
1. `Store` - 106 edges
2. `Server` - 89 edges
3. `Server` - 76 edges
4. `Resource` - 63 edges
5. `build_env()` - 58 edges
6. `writeJSON()` - 57 edges
7. `writeErr()` - 54 edges
8. `render_template()` - 37 edges
9. `NewUID()` - 35 edges
10. `api()` - 33 edges

## Surprising Connections (you probably didn't know these)
- `TestTenantResourcesSearchByUUIDNameTypeAndDetailActivity()` --calls--> `newEnv()`  [INFERRED]
  cloud/internal/server/resource_search_test.go → cloud/internal/server/server_test.go
- `New()` --calls--> `buildPortalCSP()`  [INFERRED]
  cloud/internal/server/server.go → cloud/internal/server/portal.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → portal/internal/server/server.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/lldapproxy/proxy_test.go → portal/internal/server/server.go
- `New()` --calls--> `newDirectoryClient()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/directory.go

## Import Cycles
- None detected.

## Communities (104 total, 35 thin omitted)

### Community 0 - "Server"
Cohesion: 0.10
Nodes (28): Principal, VerifyManagedIdentityKey(), ValidateScope(), ValidName(), Authorize(), AuthorizeWithRoles(), hasPermission(), InheritedScopes() (+20 more)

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
Cohesion: 0.06
Nodes (26): mustWrite(), New(), ociCommand(), sortedEnv(), TestDriverBackupRestoreDataDir(), TestDriverEnsureObserveDeleteIsolation(), TestDriverMountsFilesAndSecretFiles(), TestDriverPortStabilityAndDistinctResources() (+18 more)

### Community 5 - "portal/internal/catalog/catalog.go"
Cohesion: 0.11
Nodes (26): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+18 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.11
Nodes (10): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+2 more)

### Community 7 - "Server"
Cohesion: 0.05
Nodes (34): New(), TestRoutesProxyByHostAndRemove(), Config, cookieWriter, Server, session, Config, route (+26 more)

### Community 8 - "Portal.svelte"
Cohesion: 0.02
Nodes (69): activeResource, activityLoading, allGroups, assignments, audit, bearer, busy, catalog (+61 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.07
Nodes (13): TestRuntimeArtemisCluster, cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker() (+5 more)

### Community 10 - "secrets_init.py"
Cohesion: 0.12
Nodes (7): authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), TestRenderAndSecrets, TestRuntimeAutheliaConfig

### Community 11 - "pathlib"
Cohesion: 0.10
Nodes (5): TestBackup, TestNotify, TestRestore, _totp(), _totp()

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
Cohesion: 0.05
Nodes (15): build_env(), copy_tree(), load_env_file(), load_secrets_dir(), render_env_example(), render_file(), render_template(), render_tree() (+7 more)

### Community 18 - "testing.T"
Cohesion: 0.24
Nodes (21): newDirectoryClient(), newFakeLLDAP(), TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo() (+13 more)

### Community 19 - "requireAPIAdminContext"
Cohesion: 0.28
Nodes (5): apiRequestFromContext(), apiSessionFromContext(), newAPIError(), requireAPIAdminContext(), emptyInput

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (46): actionBusy, actionError, ActionKind, activeState, activeTab, canReload, canRestart, canStart (+38 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.06
Nodes (35): ArchEdge, ArchitectureData, edgeTouches(), neighborIds(), edges, startPolling(), onVisibility(), tick() (+27 more)

### Community 22 - "NewUID"
Cohesion: 0.10
Nodes (48): Logger, Options, Result, Plan, Registry, ResourceType, main(), NewLogger() (+40 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.06
Nodes (39): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+31 more)

### Community 26 - "os"
Cohesion: 0.10
Nodes (16): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+8 more)

### Community 27 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.16
Nodes (12): Authenticator, Chain, TokenService, TestHashAndTokensAndServicePrincipal(), HashSecret(), VerifySecret(), AuthenticateServicePrincipal(), bearerToken() (+4 more)

### Community 28 - "validate.py"
Cohesion: 0.13
Nodes (5): contains_secret(), main(), parse_args(), verify_repo(), TestEndToEnd

### Community 29 - "Resource"
Cohesion: 0.10
Nodes (18): redact(), specString(), password(), zoneDomain(), matchesResourceQuery(), scanOperation(), scanResource(), testProvider (+10 more)

### Community 30 - "argparse"
Cohesion: 0.15
Nodes (8): apply_host_config(), main(), parse_args(), planned_actions(), atomic_write_bundle(), main(), merge_roots(), split_pem_blocks()

### Community 31 - "provider-opentofu/resources.go"
Cohesion: 0.16
Nodes (15): configureProvider(), Provider(), applyResourceState(), importPassthrough(), metaOf(), putGeneric(), resourceGeneric(), resourceGroupPrincipal() (+7 more)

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
Cohesion: 0.10
Nodes (14): NewClient(), resourcePath(), TestProviderSchemaAndClientLifecycle(), APIError, Client, Group, Operation, Project (+6 more)

### Community 36 - "Server"
Cohesion: 0.16
Nodes (4): contentTypeFor(), isBlockedStatic(), isSPARoute(), Server

### Community 37 - "time.Time"
Cohesion: 0.13
Nodes (19): CanonicalResourceID(), NewUID(), TestCanonicalResourceID(), TestContainerAppSecretsEnvAndFileMounts(), TestKeyVaultUpdatePropagatesToContainerApp(), openTest(), TestOrgHierarchyTenantScoped(), mkRes() (+11 more)

### Community 38 - "api"
Cohesion: 0.14
Nodes (23): addGroupMember(), api(), createAssignment(), createCustomRole(), createGroup(), createPrincipalGroup(), createProject(), createSP() (+15 more)

### Community 39 - ".Apply"
Cohesion: 0.09
Nodes (26): oidcFlow, oidcFlowClaims, OIDCIdentity, OIDCManager, OIDCVerifier, newOIDCHTTPClient(), NewOIDCManager(), parseGroups() (+18 more)

### Community 40 - "setURL"
Cohesion: 0.15
Nodes (18): applyLocation(), clearResourceSearch(), handleResourceSearchInput(), handleTypeSearchInput(), loadResourceActivity(), loadResourceDetail(), loadResourceSearch(), loadTypeResources() (+10 more)

### Community 41 - ".Run"
Cohesion: 0.11
Nodes (11): jsonUnmarshal(), New(), normalizeName(), TestDNSServerServesAZoneRecords(), autonomy, Engine, Report, Handler (+3 more)

### Community 46 - "Service"
Cohesion: 0.23
Nodes (5): TestSecretsCryptoAndIsolation(), Secret, keyVaultProvider, Service, testEnv

### Community 47 - ".PlanUpdate"
Cohesion: 0.26
Nodes (4): jsonDiff(), acceptProvider, fakeProvider, UpdateDecision

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 50 - "portal/package.json"
Cohesion: 0.08
Nodes (32): devDependencies, svelte@5.63.0, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5 (+24 more)

### Community 51 - "bootstrap.go"
Cohesion: 0.07
Nodes (20): AgentError, oidcClaims, tlsConfig, Manifest, bootConfig, containerAppSpec, containerProbesSpec, containerSecretSpec (+12 more)

### Community 56 - "refreshResourceCollections"
Cohesion: 0.23
Nodes (12): actionResource(), addDNSRecord(), createResource(), deleteResource(), enableIdentity(), refreshResourceCollections(), resourcePath(), revealSecret() (+4 more)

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

### Community 71 - "subprocess"
Cohesion: 0.11
Nodes (15): make_env(), TestCutover, _ready(), _ready(), _ready(), _ready(), _ready(), _cert_serial() (+7 more)

### Community 72 - ".test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth"
Cohesion: 0.36
Nodes (6): _free_port(), TestRuntimeSSO, authorize(), curl(), make_cert(), run()

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, $app/tsconfig, #lib

### Community 74 - "graphql.go"
Cohesion: 0.25
Nodes (4): gqlBool(), gqlInt(), gqlService(), gqlString()

### Community 76 - "mockOIDC"
Cohesion: 0.33
Nodes (3): newMockOIDC(), mockCode, mockOIDC

### Community 77 - "Create"
Cohesion: 0.21
Nodes (10): main(), usage(), setup(), Create(), initStateDB(), isBackedUpFile(), readPassphrase(), Restore() (+2 more)

### Community 78 - "Store"
Cohesion: 0.09
Nodes (15): scanPrincipal(), TestIdentityTokensSettingsSecrets(), mustUID(), TestOperationsLocksAndAudit(), isUnique(), nowUTC(), ts(), AuditEvent (+7 more)

### Community 79 - "statusProvider"
Cohesion: 0.43
Nodes (5): newHTTPClient(), newStatusProvider(), statusProvider, StatusResult, statusSnapshot

### Community 80 - "testing.T"
Cohesion: 0.08
Nodes (30): TestNewUIDFormatAndUniqueness(), TestValidateScope(), TestValidName(), TestResourceJSONContract(), post(), TestOperationLifecycleAndIdempotency(), TestProvidersCatalogSpecsSecretsAndPlan(), TestServiceVerticalsCatalogAndDNS() (+22 more)

### Community 81 - "server/session.go"
Cohesion: 0.12
Nodes (15): New(), buildCSP(), loadErrorTemplate(), loadIndexHTML(), pkcePair(), New(), csrfMatches(), newOIDCStateStore() (+7 more)

### Community 82 - "SessionStore"
Cohesion: 0.27
Nodes (7): SessionStore, WebSession, NewManagedIdentityKey(), pkce(), NewSessionStore(), randomB64(), sessionHash()

### Community 83 - "config.go"
Cohesion: 0.31
Nodes (10): Config, getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile(), TestLoadFromFiles() (+2 more)

### Community 84 - "status.py"
Cohesion: 0.19
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 85 - "graphql.go"
Cohesion: 0.14
Nodes (8): gqlIdentity(), gqlUser(), graphQLOperationType(), graphQLQueryDepth(), graphQLSelectionDepth(), writeGraphQLError(), writeJSON(), graphQLRequest

### Community 86 - "directoryClient"
Cohesion: 0.29
Nodes (3): newFakeAgent(), directoryClient, fakeAgent

### Community 89 - ".test_real_authelia_auth_code_pkce_totp_token_authenticates_artemis_mqtt"
Cohesion: 0.38
Nodes (5): TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run(), _free_port()

### Community 91 - "apiEnvelopeError"
Cohesion: 0.33
Nodes (3): apiEnvelopeError, apiErrorBody, apiErrorEnvelope

### Community 94 - "portal/tsconfig.json"
Cohesion: 0.29
Nodes (6): compilerOptions, paths, contentMappers, extends, include, $app/tsconfig

### Community 96 - "TestUnpackLayerExtractsAndRejectsTraversal"
Cohesion: 0.67
Nodes (3): TestUnpackLayerExtractsAndRejectsTraversal(), UnpackTar(), tarWithFile()

### Community 103 - ".architectureData"
Cohesion: 0.29
Nodes (4): UnitStatus, healthPresentation(), unitPresentation(), listUnitsOutput

## Knowledge Gaps
- **5 isolated node(s):** `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/cloud/provider-opentofu`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 680 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **35 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `Server`, `portal/internal/catalog/catalog.go`, `Server`, `huma.go`, `Client`, `requireAPIAdminContext`, `Client`, `.Apply`, `bootstrap.go`, `graphql.go`, `statusProvider`, `server/session.go`, `config.go`, `graphql.go`, `directoryClient`, `.architectureData`?**
  _High betweenness centrality (0.018) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`, `github.com/philipota/arp-homelab/cloud` to the rest of the system?**
  _5 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.10303413400758533 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `Server` to `Server`, `NewUID`, `Server`, `.Apply`, `bootstrap.go`, `SessionStore`, `directoryClient`?**
  _High betweenness centrality (0.016) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.053410893707033315 - nodes in this community are weakly interconnected._
- **Why does `TestIdentityData` connect `TestIdentityData` to `pathlib`?**
  _High betweenness centrality (0.009) - this node is a cross-community bridge._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10520487264673312 - nodes in this community are weakly interconnected._