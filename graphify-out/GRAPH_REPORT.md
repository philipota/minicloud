# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 102 files · ~81,058 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 57 file(s) not represented in the graph (top: .example 20, .container 19, (none) 6)
- WARNING: 57 of 206 files seen (28%) have no supported extractor and are missing from this graph entirely. It may look complete while representing only part of the codebase.

## Summary
- 1020 nodes · 2479 edges · 73 communities (34 shown, 39 thin omitted)
- Extraction: 90% EXTRACTED · 10% INFERRED · 0% AMBIGUOUS · INFERRED: 239 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `c3d20aac`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Server
- portal_agent.py
- installer.py
- ci.yml
- testing.T
- Store
- cert_renew.py
- Server
- _Mqtt5
- test_runtime_artemis.py
- pathlib
- secrets_init.py
- subprocess
- config.go
- build_env
- TestApplications
- TestIdentityData
- server_test.go
- server.go
- render.py
- pages.go
- TestOwnership
- hooks
- bootstrap.py
- TestFoundation
- os
- _WebSocketStream
- validate.py
- MockGitHub
- client.go
- TestGraphifyProject
- app.js
- lldapproxy/proxy.go
- _MockOidc
- TestSilo
- status.py
- TestRuntimePKI
- TestPrekProject
- TestInstallIntegration
- TestSSO
- .test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth
- TestHostConfig
- TestSecurity
- main.go
- TestQuadletmanAndApps
- TestRepoHygiene
- TestRuntimeCaddy
- cert_bootstrap.sh
- TestArchifyArchitecture
- arp-homelab.sh
- backup.sh
- silo_init.sh
- step_ca_init.sh
- TestRuntimePodman
- tempfile
- quadletman/install.sh
- install.sh
- install-release.sh
- build_portal.sh
- notify_failure.sh
- restore.sh
- scan-secrets.sh
- github.com/philipota/arp-homelab/portal
- oidc.go
- TestPortal
- hawtioproxy/proxy.go
- make_env
- TestProjectSkills

## God Nodes (most connected - your core abstractions)
1. `build_env()` - 58 edges
2. `Server` - 56 edges
3. `render_template()` - 37 edges
4. `TestIdentityData` - 18 edges
5. `Store` - 17 edges
6. `TestApplications` - 17 edges
7. `_Mqtt5` - 17 edges
8. `TestSSO` - 16 edges
9. `Session` - 14 edges
10. `Server` - 14 edges

## Surprising Connections (you probably didn't know these)
- `TestLoadFromFiles()` --calls--> `Load()`  [INFERRED]
  portal/internal/config/config_test.go → portal/internal/config/config.go
- `TestLoadRequiresIssuerAndSecrets()` --calls--> `Load()`  [INFERRED]
  portal/internal/config/config_test.go → portal/internal/config/config.go
- `New()` --calls--> `newOIDCStateStore()`  [INFERRED]
  portal/internal/server/server.go → portal/internal/server/session.go
- `newTestPortal()` --calls--> `New()`  [INFERRED]
  portal/internal/server/server_test.go → portal/internal/server/server.go
- `TestLoadConfigDefaultsAndValidation()` --calls--> `LoadConfig()`  [INFERRED]
  portal/internal/lldapproxy/proxy_test.go → portal/internal/lldapproxy/proxy.go

## Import Cycles
- None detected.

## Communities (73 total, 39 thin omitted)

### Community 0 - "Server"
Cohesion: 0.08
Nodes (27): ActionResult, Client, LogsResult, UnitStatus, jwtExpiry(), pkcePair(), healthPresentation(), unitPresentation() (+19 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.06
Nodes (20): Agent, AgentError, build_agent(), expand_tilde(), main(), make_handler(), _authorized(), _body_json() (+12 more)

### Community 2 - "installer.py"
Cohesion: 0.11
Nodes (26): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+18 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (42): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+34 more)

### Community 4 - "testing.T"
Cohesion: 0.12
Nodes (21): newTestServer(), TestProxyCachesHawtioLoginAndInterceptsAuthRoutes(), TestProxyHealthAndConfig(), TestProxyRequiresAutheliaHeadersAndAdminGroup(), mustDo(), mustDoClient(), newFakeAgent(), newMockOIDC() (+13 more)

### Community 5 - "Store"
Cohesion: 0.16
Nodes (17): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+9 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.10
Nodes (10): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+2 more)

### Community 7 - "Server"
Cohesion: 0.14
Nodes (8): Config, cookieWriter, Server, session, cookieWriter, Server, session, New()

### Community 9 - "_Mqtt5"
Cohesion: 0.15
Nodes (10): cross_node(), _Mqtt5, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia(), make_jwt() (+2 more)

### Community 11 - "pathlib"
Cohesion: 0.12
Nodes (3): TestBackup, TestNotify, TestRestore

### Community 12 - "secrets_init.py"
Cohesion: 0.15
Nodes (7): authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), TestRenderAndSecrets, TestRuntimeAutheliaConfig

### Community 13 - "subprocess"
Cohesion: 0.28
Nodes (9): _ready(), _ready(), _ready(), _ready(), _ready(), _images_ready(), _podman_ready(), _ready() (+1 more)

### Community 14 - "config.go"
Cohesion: 0.25
Nodes (13): Config, New(), getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile() (+5 more)

### Community 15 - "build_env"
Cohesion: 0.11
Nodes (9): build_env(), render_template(), TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run(), TestRuntimeArtemisCluster, _free_port() (+1 more)

### Community 18 - "server_test.go"
Cohesion: 0.18
Nodes (8): TestLoadFromFiles(), TestLoadRequiresIssuerAndSecrets(), fakeJWT(), newTestServer(), TestLoadConfigDefaultsAndValidation(), TestProxyHealthAndLogoutInterception(), TestProxyInjectsAdminSessionAndCachesLogin(), TestProxyRequiresAutheliaHeadersAndAdminGroup()

### Community 19 - "server.go"
Cohesion: 0.17
Nodes (5): etag(), parseIfMatch(), apiErrorBody, apiErrorEnvelope, statusRecorder

### Community 20 - "render.py"
Cohesion: 0.20
Nodes (6): copy_tree(), load_env_file(), load_secrets_dir(), render_env_example(), render_file(), render_tree()

### Community 21 - "pages.go"
Cohesion: 0.31
Nodes (9): archEdgeGeometry(), buildArchitecture(), layerRank(), ArchEdge, archEdgeSpec, ArchitectureData, ArchLayer, ArchNode (+1 more)

### Community 22 - "TestOwnership"
Cohesion: 0.16
Nodes (5): env_key(), inject_userns(), resolve_userns(), _run_text(), TestOwnership

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "bootstrap.py"
Cohesion: 0.17
Nodes (7): apply_host_config(), main(), parse_args(), planned_actions(), main(), parse_args(), main()

### Community 26 - "os"
Cohesion: 0.15
Nodes (11): main(), parse_args(), collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services() (+3 more)

### Community 28 - "validate.py"
Cohesion: 0.13
Nodes (5): contains_secret(), main(), parse_args(), verify_repo(), TestEndToEnd

### Community 30 - "client.go"
Cohesion: 0.31
Nodes (5): AgentError, CPUInfo, DiskInfo, MemoryInfo, SystemInfo

### Community 32 - "app.js"
Cohesion: 0.29
Nodes (7): applyHealth(), applySystem(), applyUnits(), humanBytes(), refreshArchLeds(), setProgress(), unitClass()

### Community 33 - "lldapproxy/proxy.go"
Cohesion: 0.52
Nodes (6): Config, ensurePort(), envOr(), LoadConfig(), New(), parseBool()

### Community 34 - "_MockOidc"
Cohesion: 0.18
Nodes (3): _free_port(), _MockOidc, TestRuntimeSilo

### Community 36 - "status.py"
Cohesion: 0.23
Nodes (4): collect_status(), main(), _run(), TestStatus

### Community 37 - "TestRuntimePKI"
Cohesion: 0.31
Nodes (3): _cert_serial(), _p12_serial(), TestRuntimePKI

### Community 41 - ".test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth"
Cohesion: 0.36
Nodes (6): _free_port(), TestRuntimeSSO, authorize(), curl(), make_cert(), run()

### Community 44 - "main.go"
Cohesion: 0.29
Nodes (6): artemisProxyHealthcheck(), envMap(), healthcheck(), lldapProxyHealthcheck(), main(), runArtemisProxy()

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

### Community 57 - "tempfile"
Cohesion: 0.33
Nodes (3): atomic_write_bundle(), merge_roots(), split_pem_blocks()

### Community 70 - "hawtioproxy/proxy.go"
Cohesion: 0.53
Nodes (4): ensurePort(), envOr(), LoadConfig(), parseBool()

## Knowledge Gaps
- **1 isolated node(s):** `github.com/philipota/arp-homelab/portal`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 319 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **39 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `build_env()` connect `build_env` to `_Mqtt5`, `test_runtime_artemis.py`, `pathlib`, `secrets_init.py`, `subprocess`, `render.py`, `TestOwnership`, `bootstrap.py`, `os`, `validate.py`, `TestSilo`, `status.py`, `TestInstallIntegration`, `TestSSO`, `.test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth`, `TestRuntimeCaddy`, `TestPortal`?**
  _High betweenness centrality (0.043) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal` to the rest of the system?**
  _1 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.07828947368421052 - nodes in this community are weakly interconnected._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.055288461538461536 - nodes in this community are weakly interconnected._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10569105691056911 - nodes in this community are weakly interconnected._
- **Should `ci.yml` be split into smaller, more focused modules?**
  _Cohesion score 0.044444444444444446 - nodes in this community are weakly interconnected._
- **Should `testing.T` be split into smaller, more focused modules?**
  _Cohesion score 0.12280701754385964 - nodes in this community are weakly interconnected._