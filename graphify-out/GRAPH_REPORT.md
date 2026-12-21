# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 198 files · ~134,220 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 59 file(s) not represented in the graph (top: .example 20, .container 19, (none) 8)

## Summary
- 1858 nodes · 5385 edges · 88 communities (52 shown, 36 thin omitted)
- Extraction: 87% EXTRACTED · 13% INFERRED · 0% AMBIGUOUS · INFERRED: 714 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `dbc8a918`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Server
- portal_agent.py
- installer.py
- ci.yml
- mustDo
- Store
- cert_renew.py
- Server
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
- render.py
- TestHashAndTokensAndServicePrincipal
- TestHostConfig
- TestSecurity
- MockGitHub
- TestQuadletmanAndApps
- TestRepoHygiene
- TestCertRotation
- cert_bootstrap.sh
- TestArchifyArchitecture
- bootstrap.go
- arp-homelab.sh
- backup.sh
- silo_init.sh
- step_ca_init.sh
- portal/internal/server/server_test.go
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
- Service
- +layout.ts
- portal_agent.py
- .registerHumaOperations
- Client
- trust_bundle.py
- AgentError
- oidcManager
- Server
- ResourceType
- .UpsertUserBySubject
- directoryClient
- .humaUnitLogs
- github.com/philipota/arp-homelab/cloud

## God Nodes (most connected - your core abstractions)
1. `Server` - 121 edges
2. `Store` - 76 edges
3. `build_env()` - 58 edges
4. `render_template()` - 37 edges
5. `writeJSON()` - 33 edges
6. `writeErr()` - 27 edges
7. `newEnv()` - 26 edges
8. `NewUID()` - 24 edges
9. `Resource` - 24 edges
10. `ts()` - 23 edges

## Surprising Connections (you probably didn't know these)
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → cloud/internal/server/server.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/lldapproxy/proxy_test.go → cloud/internal/server/server.go
- `newTestPortal()` --calls--> `New()`  [INFERRED]
  portal/internal/server/server_test.go → cloud/internal/server/server.go
- `gqlIdentity()` --references--> `Server`  [EXTRACTED]
  portal/internal/server/graphql.go → cloud/internal/server/server.go
- `New()` --references--> `Server`  [EXTRACTED]
  portal/internal/server/server.go → cloud/internal/server/server.go

## Import Cycles
- None detected.

## Communities (88 total, 36 thin omitted)

### Community 0 - "Server"
Cohesion: 0.06
Nodes (42): Principal, HashSecret(), NewServicePrincipalSecret(), ValidateScope(), ValidName(), Authorize(), hasPermission(), InheritedScopes() (+34 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.06
Nodes (14): Agent, AgentError, make_handler(), _authorized(), _body_json(), do_GET(), do_POST(), _error() (+6 more)

### Community 2 - "installer.py"
Cohesion: 0.11
Nodes (26): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+18 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (43): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+35 more)

### Community 4 - "mustDo"
Cohesion: 0.24
Nodes (19): TestHumaIdentityAndDirectoryEndpoints(), doGraphQL(), TestGraphQLUnifiedAPIAndActionsOnBothAPIs(), TestHumaGeneratesOpenAPIAndServesSwaggerUI(), TestHumaValidationUsesPortalErrorEnvelope(), mustDo(), mustDoClient(), newTestPortal() (+11 more)

### Community 5 - "Store"
Cohesion: 0.16
Nodes (17): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+9 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.11
Nodes (13): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+5 more)

### Community 7 - "Server"
Cohesion: 0.06
Nodes (32): main(), TestBootstrapAndFirstRunSetup(), Config, cookieWriter, Server, session, Config, cookieWriter (+24 more)

### Community 8 - "argparse"
Cohesion: 0.13
Nodes (10): apply_host_config(), main(), parse_args(), planned_actions(), main(), parse_args(), contains_secret(), main() (+2 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.08
Nodes (12): cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+4 more)

### Community 10 - "subprocess"
Cohesion: 0.14
Nodes (12): authelia_password_hash(), _b64_authelia(), main(), parse_args(), _totp(), _free_port(), TestRuntimeSSO, authorize() (+4 more)

### Community 11 - "pathlib"
Cohesion: 0.12
Nodes (3): TestBackup, TestNotify, TestRestore

### Community 12 - "huma.go"
Cohesion: 0.07
Nodes (19): apiCodeForStatus(), newHumaError(), etag(), apiContextKey, apiEnvelopeError, architectureOutput, directoryGroupsOutput, directoryUsersOutput (+11 more)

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
Nodes (10): build_env(), render_template(), generate_secrets(), TestRenderAndSecrets, TestRuntimeArtemisCluster, TestRuntimeAutheliaConfig, TestRuntimeCaddy, TestRuntimeQuadlet (+2 more)

### Community 18 - "testing.T"
Cohesion: 0.09
Nodes (24): TestCanonicalResourceID(), TestNewUIDFormatAndUniqueness(), TestValidateScope(), TestValidName(), TestResourceJSONContract(), post(), TestFoundationEndToEnd(), TestOperationLifecycleAndIdempotency() (+16 more)

### Community 19 - "New"
Cohesion: 0.16
Nodes (14): Config, New(), parseDuration(), newDirectoryClient(), buildCSP(), loadErrorTemplate(), loadIndexHTML(), newHTTPClient() (+6 more)

### Community 20 - "[id]/+page.svelte"
Cohesion: 0.05
Nodes (52): apiFetch(), errorMessage(), unauthorizedHandler(), load(), load(), actionBusy, actionError, ActionKind (+44 more)

### Community 21 - "architecture/+page.svelte"
Cohesion: 0.07
Nodes (32): ArchEdge, ArchitectureData, edgeTouches(), neighborIds(), edges, activeEdges, activeView, applyTransform() (+24 more)

### Community 22 - "Store"
Cohesion: 0.15
Nodes (33): Logger, TokenService, Options, Result, Registry, main(), NewLogger(), TestAuditRedactionAndFilter() (+25 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "package.json"
Cohesion: 0.07
Nodes (35): devDependencies, svelte-check@4.8.1, @sveltejs/adapter-static@4.0.1, @sveltejs/kit@3.5.3, @sveltejs/ts-content-mapper@^0.2.1, @sveltejs/vite-plugin-svelte@7.3.3, tailwindcss@4.3.5, @tailwindcss/vite@4.3.5 (+27 more)

### Community 26 - "os"
Cohesion: 0.07
Nodes (18): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+10 more)

### Community 27 - "architecture.go"
Cohesion: 0.24
Nodes (11): archEdgeGeometry(), buildArchitecture(), layerRank(), healthPresentation(), unitPresentation(), ArchEdge, archEdgeSpec, ArchitectureData (+3 more)

### Community 29 - "Resource"
Cohesion: 0.13
Nodes (12): redact(), CanonicalResourceID(), scanOperation(), scanResource(), TestResourceStoreLifecycleAndStaleGeneration(), Operation, Resource, ResourceStatus (+4 more)

### Community 32 - "CommandPalette.svelte"
Cohesion: 0.20
Nodes (10): choose(), error, filtered, inputEl, loading, onkeydown(), { open = false, onclose }, query (+2 more)

### Community 33 - "identity/+page.svelte"
Cohesion: 0.07
Nodes (25): svelte@5.63.0, DirectoryGroup, DirectoryListResponse, DirectoryUser, IdentityResponse, MeResponse, { message, title = "Indisponible", onretry }, { className = "h-4 w-full" } (+17 more)

### Community 34 - "_MockOidc"
Cohesion: 0.18
Nodes (3): _free_port(), _MockOidc, TestRuntimeSilo

### Community 36 - "context.Context"
Cohesion: 0.16
Nodes (9): scanAssignments(), TestIdentityTokensSettingsSecrets(), mustUID(), TestOperationsLocksAndAudit(), isUnique(), nowUTC(), ts(), AuditEvent (+1 more)

### Community 37 - "time.Time"
Cohesion: 0.18
Nodes (12): NewUID(), TestResourceLifecycleLocksReplaceAndStale(), TestOrgHierarchyTenantScoped(), mkRes(), seedOrg(), TestTwoTenantsSameResourceNamesAndScopedList(), parseTS(), Condition (+4 more)

### Community 39 - ".Apply"
Cohesion: 0.23
Nodes (15): compile(), decodeMap(), defaultsObj(), Definitions(), Find(), mergeDefaults(), schemaObj(), stripSecrets() (+7 more)

### Community 40 - "render.py"
Cohesion: 0.16
Nodes (10): copy_tree(), load_env_file(), load_secrets_dir(), render_env_example(), render_file(), render_tree(), TestRuntimeArtemisAutheliaOidc, curl_api() (+2 more)

### Community 41 - "TestHashAndTokensAndServicePrincipal"
Cohesion: 0.19
Nodes (9): Authenticator, Chain, TestHashAndTokensAndServicePrincipal(), VerifySecret(), AuthenticateServicePrincipal(), bearerToken(), hashToken(), scanToken() (+1 more)

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 51 - "bootstrap.go"
Cohesion: 0.08
Nodes (20): oidcClaims, tlsConfig, bootConfig, RoleDefinition, graphQLQueryDepth(), graphQLSelectionDepth(), apiErrorBody, apiErrorEnvelope (+12 more)

### Community 56 - "portal/internal/server/server_test.go"
Cohesion: 0.18
Nodes (5): newFakeAgent(), newMockOIDC(), fakeAgent, mockCode, mockOIDC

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
Cohesion: 0.11
Nodes (16): make_env(), TestCutover, _ready(), _ready(), _free_port(), _ready(), _ready(), _ready() (+8 more)

### Community 73 - "tsconfig.json"
Cohesion: 0.22
Nodes (8): compilerOptions, paths, contentMappers, exclude, extends, include, #lib, $app/tsconfig

### Community 74 - "Service"
Cohesion: 0.26
Nodes (4): TestSecretsCryptoAndIsolation(), Secret, Service, testEnv

### Community 76 - "portal_agent.py"
Cohesion: 0.28
Nodes (6): build_agent(), expand_tilde(), main(), make_server(), socket_path(), UnixHTTPServer

### Community 77 - ".registerHumaOperations"
Cohesion: 0.24
Nodes (4): gqlIdentity(), gqlUser(), newAPIError(), emptyInput

### Community 78 - "Client"
Cohesion: 0.15
Nodes (11): ActionResult, Client, CPUInfo, DiskInfo, MemoryInfo, SystemInfo, UnitStatus, listUnitsOutput (+3 more)

### Community 79 - "trust_bundle.py"
Cohesion: 0.29
Nodes (4): atomic_write_bundle(), main(), merge_roots(), split_pem_blocks()

### Community 81 - "oidcManager"
Cohesion: 0.22
Nodes (4): OIDCVerifier, NewOIDCVerifier(), newOIDCManager(), oidcManager

### Community 82 - "Server"
Cohesion: 0.20
Nodes (7): gqlBool(), gqlInt(), gqlService(), gqlString(), apiRequestFromContext(), apiSessionFromContext(), requireAPIAdminContext()

### Community 83 - "ResourceType"
Cohesion: 0.31
Nodes (4): Plan, ResourceType, key(), rtFor()

### Community 86 - ".humaUnitLogs"
Cohesion: 0.50
Nodes (3): LogsResult, unitLogsInput, unitLogsOutput

## Knowledge Gaps
- **3 isolated node(s):** `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/portal`, `$app/tsconfig`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 570 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **36 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `Store`, `Server`, `huma.go`, `New`, `Store`, `architecture.go`, `bootstrap.go`, `.registerHumaOperations`, `Client`, `oidcManager`, `Server`, `directoryClient`, `.humaUnitLogs`?**
  _High betweenness centrality (0.035) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/cloud`, `github.com/philipota/arp-homelab/portal`, `$app/tsconfig` to the rest of the system?**
  _3 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.06449193850768654 - nodes in this community are weakly interconnected._
- **Why does `build_env()` connect `build_env` to `cert_renew.py`, `argparse`, `_Mqtt5`, `subprocess`, `pathlib`, `os`, `TestSilo`, `TestPortal`, `render.py`, `subprocess`?**
  _High betweenness centrality (0.014) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.0602322206095791 - nodes in this community are weakly interconnected._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10520487264673312 - nodes in this community are weakly interconnected._
- **Should `ci.yml` be split into smaller, more focused modules?**
  _Cohesion score 0.043478260869565216 - nodes in this community are weakly interconnected._