# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 100 files · ~74,314 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 57 file(s) not represented in the graph (top: .example 20, .container 19, (none) 6)
- WARNING: 57 of 200 files seen (28%) have no supported extractor and are missing from this graph entirely. It may look complete while representing only part of the codebase.

## Summary
- 996 nodes · 2451 edges · 64 communities (29 shown, 35 thin omitted)
- Extraction: 90% EXTRACTED · 10% INFERRED · 0% AMBIGUOUS · INFERRED: 239 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `c084070f`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Server
- portal_agent.py
- installer.py
- ci.yml
- server_test.go
- Store
- cert_renew.py
- install_quadlets.py
- Server
- _Mqtt5
- test_runtime_artemis.py
- pathlib
- secrets_init.py
- subprocess
- os
- build_env
- TestApplications
- TestIdentityData
- _WebSocketStream
- MockGitHub
- argparse
- main.go
- resolve_userns
- TestSSO
- bootstrap.py
- TestFoundation
- test_ownership.py
- package_release.py
- .test_real_authelia_auth_code_pkce_totp_token_authenticates_artemis_mqtt
- validate.py
- render_env_example
- TestGraphifyProject
- app.js
- .test_status_collects_services_and_missing_secrets
- _MockOidc
- TestSilo
- TestInstallIntegration
- TestRuntimePKI
- TestPortal
- .test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth
- TestHostConfig
- TestSecurity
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
- quadletman/install.sh
- install.sh
- install-release.sh
- build_portal.sh
- notify_failure.sh
- restore.sh
- scan-secrets.sh
- github.com/philipota/arp-homelab/portal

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
- `newTestPortal()` --calls--> `New()`  [INFERRED]
  portal/internal/server/server_test.go → portal/internal/server/server.go
- `newTestServer()` --calls--> `New()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → portal/internal/hawtioproxy/proxy.go
- `TestProxyHealthAndConfig()` --calls--> `LoadConfig()`  [INFERRED]
  portal/internal/hawtioproxy/proxy_test.go → portal/internal/hawtioproxy/proxy.go
- `PageData` --references--> `SystemInfo`  [EXTRACTED]
  portal/internal/server/pages.go → portal/internal/agent/client.go
- `PageData` --references--> `ArchitectureData`  [EXTRACTED]
  portal/internal/server/pages.go → portal/internal/server/architecture.go

## Import Cycles
- None detected.

## Communities (64 total, 35 thin omitted)

### Community 0 - "Server"
Cohesion: 0.07
Nodes (32): Client, UnitStatus, New(), jwtExpiry(), newHTTPClient(), newOIDCManager(), pkcePair(), healthPresentation() (+24 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.06
Nodes (20): Agent, AgentError, build_agent(), expand_tilde(), main(), make_handler(), _authorized(), _body_json() (+12 more)

### Community 2 - "installer.py"
Cohesion: 0.15
Nodes (21): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+13 more)

### Community 3 - "ci.yml"
Cohesion: 0.05
Nodes (40): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+32 more)

### Community 4 - "server_test.go"
Cohesion: 0.11
Nodes (26): newTestServer(), TestProxyCachesHawtioLoginAndInterceptsAuthRoutes(), TestProxyHealthAndConfig(), TestProxyRequiresAutheliaHeadersAndAdminGroup(), New(), fakeJWT(), newTestServer(), TestProxyHealthAndLogoutInterception() (+18 more)

### Community 5 - "Store"
Cohesion: 0.16
Nodes (17): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+9 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.10
Nodes (10): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+2 more)

### Community 7 - "install_quadlets.py"
Cohesion: 0.27
Nodes (7): collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services(), inject_userns()

### Community 8 - "Server"
Cohesion: 0.14
Nodes (8): Config, cookieWriter, Server, session, cookieWriter, Server, session, New()

### Community 9 - "_Mqtt5"
Cohesion: 0.13
Nodes (11): TestRuntimeArtemisCluster, cross_node(), _Mqtt5, TestRuntimeArtemis, b64u(), exchange(), exec_broker(), jolokia() (+3 more)

### Community 10 - "test_runtime_artemis.py"
Cohesion: 0.25
Nodes (3): _totp(), _free_port(), _totp()

### Community 11 - "pathlib"
Cohesion: 0.12
Nodes (3): TestBackup, TestNotify, TestRestore

### Community 12 - "secrets_init.py"
Cohesion: 0.16
Nodes (6): authelia_password_hash(), _b64_authelia(), generate_secrets(), main(), parse_args(), TestRenderAndSecrets

### Community 13 - "subprocess"
Cohesion: 0.19
Nodes (12): copy_tree(), make_env(), TestCutover, _ready(), _ready(), _ready(), _ready(), _ready() (+4 more)

### Community 14 - "os"
Cohesion: 0.18
Nodes (6): collect_status(), main(), _run(), atomic_write_bundle(), merge_roots(), split_pem_blocks()

### Community 15 - "build_env"
Cohesion: 0.17
Nodes (4): build_env(), render_template(), TestRuntimeAutheliaConfig, TestRuntimeQuadlet

### Community 20 - "argparse"
Cohesion: 0.22
Nodes (7): load_env_file(), load_secrets_dir(), render_file(), render_tree(), main(), parse_args(), main()

### Community 21 - "main.go"
Cohesion: 0.05
Nodes (48): ActionResult, AgentError, CPUInfo, DiskInfo, LogsResult, MemoryInfo, SystemInfo, Config (+40 more)

### Community 22 - "resolve_userns"
Cohesion: 0.28
Nodes (3): env_key(), resolve_userns(), _run_text()

### Community 24 - "bootstrap.py"
Cohesion: 0.22
Nodes (6): apply_host_config(), main(), parse_args(), planned_actions(), main(), parse_args()

### Community 26 - "test_ownership.py"
Cohesion: 0.27
Nodes (4): check_data_ownership(), data_mount_relpaths(), ensure_data_dirs(), TestOwnership

### Community 27 - "package_release.py"
Cohesion: 0.27
Nodes (5): build_archive(), main(), sha256(), should_include(), TestRelease

### Community 28 - ".test_real_authelia_auth_code_pkce_totp_token_authenticates_artemis_mqtt"
Cohesion: 0.47
Nodes (4): TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run()

### Community 29 - "validate.py"
Cohesion: 0.13
Nodes (5): contains_secret(), main(), parse_args(), verify_repo(), TestEndToEnd

### Community 32 - "app.js"
Cohesion: 0.29
Nodes (7): applyHealth(), applySystem(), applyUnits(), humanBytes(), refreshArchLeds(), setProgress(), unitClass()

### Community 34 - "_MockOidc"
Cohesion: 0.18
Nodes (3): _free_port(), _MockOidc, TestRuntimeSilo

### Community 37 - "TestRuntimePKI"
Cohesion: 0.31
Nodes (3): _cert_serial(), _p12_serial(), TestRuntimePKI

### Community 41 - ".test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth"
Cohesion: 0.36
Nodes (6): _free_port(), TestRuntimeSSO, authorize(), curl(), make_cert(), run()

### Community 48 - "cert_bootstrap.sh"
Cohesion: 0.83
Nodes (3): expand_tilde(), issue_if_missing(), cert_bootstrap.sh script

## Knowledge Gaps
- **1 isolated node(s):** `github.com/philipota/arp-homelab/portal`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 304 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **35 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `build_env()` connect `build_env` to `install_quadlets.py`, `_Mqtt5`, `test_runtime_artemis.py`, `pathlib`, `secrets_init.py`, `subprocess`, `os`, `argparse`, `TestSSO`, `bootstrap.py`, `test_ownership.py`, `.test_real_authelia_auth_code_pkce_totp_token_authenticates_artemis_mqtt`, `validate.py`, `render_env_example`, `.test_status_collects_services_and_missing_secrets`, `TestSilo`, `TestInstallIntegration`, `TestPortal`, `.test_one_authelia_login_sso_across_public_subdomains_oidc_and_forward_auth`, `TestRuntimeCaddy`?**
  _High betweenness centrality (0.045) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal` to the rest of the system?**
  _1 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.06625891946992865 - nodes in this community are weakly interconnected._
- **Why does `TestIdentityData` connect `TestIdentityData` to `pathlib`?**
  _High betweenness centrality (0.021) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.055288461538461536 - nodes in this community are weakly interconnected._
- **Should `ci.yml` be split into smaller, more focused modules?**
  _Cohesion score 0.046511627906976744 - nodes in this community are weakly interconnected._
- **Should `server_test.go` be split into smaller, more focused modules?**
  _Cohesion score 0.10638297872340426 - nodes in this community are weakly interconnected._