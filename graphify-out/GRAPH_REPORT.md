# Graph Report - arp-homelab  (2026-12-21)

## Corpus Check
- 101 files · ~74,606 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 57 file(s) not represented in the graph (top: .example 20, .container 19, (none) 6)
- WARNING: 57 of 201 files seen (28%) have no supported extractor and are missing from this graph entirely. It may look complete while representing only part of the codebase.

## Summary
- 1015 nodes · 2471 edges · 64 communities (31 shown, 33 thin omitted)
- Extraction: 90% EXTRACTED · 10% INFERRED · 0% AMBIGUOUS · INFERRED: 239 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `2593df1c`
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
- main.go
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
- argparse
- pages.go
- TestOwnership
- hooks
- bootstrap.py
- TestFoundation
- test_ownership.py
- generate_secrets
- TestEndToEnd
- validate.py
- client.go
- TestGraphifyProject
- app.js
- lldapproxy/proxy.go
- _MockOidc
- render_env_example
- status.py
- TestRuntimePKI
- TestPrekProject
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
- `TestLoadFromFiles()` --calls--> `Load()`  [INFERRED]
  portal/internal/config/config_test.go → portal/internal/config/config.go
- `TestLoadRequiresIssuerAndSecrets()` --calls--> `Load()`  [INFERRED]
  portal/internal/config/config_test.go → portal/internal/config/config.go
- `PageData` --references--> `SystemInfo`  [EXTRACTED]
  portal/internal/server/pages.go → portal/internal/agent/client.go
- `PageData` --references--> `ArchitectureData`  [EXTRACTED]
  portal/internal/server/pages.go → portal/internal/server/architecture.go

## Import Cycles
- None detected.

## Communities (64 total, 33 thin omitted)

### Community 0 - "Server"
Cohesion: 0.08
Nodes (26): ActionResult, Client, LogsResult, UnitStatus, jwtExpiry(), pkcePair(), healthPresentation(), unitPresentation() (+18 more)

### Community 1 - "portal_agent.py"
Cohesion: 0.06
Nodes (17): Agent, AgentError, build_agent(), expand_tilde(), make_handler(), _authorized(), _body_json(), do_GET() (+9 more)

### Community 2 - "installer.py"
Cohesion: 0.07
Nodes (28): api_base_url(), checksum_for(), current_release(), download_file(), get_release(), github_api_json(), install_latest(), install_release_archive() (+20 more)

### Community 3 - "ci.yml"
Cohesion: 0.04
Nodes (42): runs-on, steps, timeout-minutes, concurrency, cancel-in-progress, group, jobs, ci (+34 more)

### Community 4 - "server_test.go"
Cohesion: 0.06
Nodes (44): Config, cookieWriter, Server, session, cookieWriter, Server, session, artemisProxyHealthcheck() (+36 more)

### Community 5 - "Store"
Cohesion: 0.16
Nodes (17): File, ListFilter, SeedFile, Service, ServiceInput, ServicePatch, Store, ValidationError (+9 more)

### Community 6 - "cert_renew.py"
Cohesion: 0.08
Nodes (14): atomic_write_pair(), cert_expiry_timestamps(), cert_path(), main(), needs_renewal(), parse_args(), rebuild_artemis_keystore(), reload_service() (+6 more)

### Community 7 - "install_quadlets.py"
Cohesion: 0.19
Nodes (10): collect_quadlet_sources(), install_quadlets(), main(), ordered_unit_services(), parse_args(), start_installed_services(), env_key(), inject_userns() (+2 more)

### Community 9 - "_Mqtt5"
Cohesion: 0.07
Nodes (13): TestRuntimeArtemisCluster, cross_node(), _Mqtt5, _Stream, TestRuntimeArtemis, b64u(), exchange(), exec_broker() (+5 more)

### Community 10 - "test_runtime_artemis.py"
Cohesion: 0.16
Nodes (5): main(), make_server(), UnixHTTPServer, _free_port(), _ready()

### Community 11 - "pathlib"
Cohesion: 0.13
Nodes (4): copy_tree(), TestBackup, TestNotify, TestRestore

### Community 12 - "secrets_init.py"
Cohesion: 0.24
Nodes (7): authelia_password_hash(), _b64_authelia(), main(), parse_args(), _totp(), _ready(), _totp()

### Community 13 - "subprocess"
Cohesion: 0.19
Nodes (9): make_env(), TestCutover, _ready(), _ready(), _ready(), _ready(), _images_ready(), _podman_ready() (+1 more)

### Community 14 - "config.go"
Cohesion: 0.16
Nodes (15): Config, New(), getenv(), Load(), loadSecret(), parseBool(), parseDuration(), readSecretFile() (+7 more)

### Community 15 - "build_env"
Cohesion: 0.07
Nodes (7): build_env(), render_template(), TestPortal, TestRuntimeAutheliaConfig, TestRuntimeQuadlet, _client_block(), TestSSO

### Community 19 - "server.go"
Cohesion: 0.19
Nodes (5): etag(), parseIfMatch(), apiErrorBody, apiErrorEnvelope, statusRecorder

### Community 20 - "argparse"
Cohesion: 0.25
Nodes (5): load_env_file(), load_secrets_dir(), render_tree(), main(), parse_args()

### Community 21 - "pages.go"
Cohesion: 0.17
Nodes (9): archEdgeGeometry(), buildArchitecture(), layerRank(), ArchEdge, archEdgeSpec, ArchitectureData, ArchLayer, ArchNode (+1 more)

### Community 23 - "hooks"
Cohesion: 0.14
Nodes (13): default_install_hook_types, default_stages, always_run, entry, id, language, name, pass_filenames (+5 more)

### Community 24 - "bootstrap.py"
Cohesion: 0.33
Nodes (4): apply_host_config(), main(), parse_args(), planned_actions()

### Community 26 - "test_ownership.py"
Cohesion: 0.31
Nodes (5): main(), parse_args(), check_data_ownership(), data_mount_relpaths(), ensure_data_dirs()

### Community 29 - "validate.py"
Cohesion: 0.27
Nodes (4): contains_secret(), main(), parse_args(), verify_repo()

### Community 30 - "client.go"
Cohesion: 0.31
Nodes (5): AgentError, CPUInfo, DiskInfo, MemoryInfo, SystemInfo

### Community 32 - "app.js"
Cohesion: 0.29
Nodes (7): applyHealth(), applySystem(), applyUnits(), humanBytes(), refreshArchLeds(), setProgress(), unitClass()

### Community 33 - "lldapproxy/proxy.go"
Cohesion: 0.39
Nodes (6): Config, ensurePort(), envOr(), LoadConfig(), parseBool(), TestLoadConfigDefaultsAndValidation()

### Community 34 - "_MockOidc"
Cohesion: 0.18
Nodes (3): _free_port(), _MockOidc, TestRuntimeSilo

### Community 35 - "render_env_example"
Cohesion: 0.10
Nodes (7): render_env_example(), render_file(), TestRuntimeArtemisAutheliaOidc, curl_api(), make_cert(), run(), TestSilo

### Community 36 - "status.py"
Cohesion: 0.11
Nodes (6): collect_status(), main(), _run(), make_env_file(), TestInstallIntegration, TestStatus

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
  These have ≤1 connection - possible missing edges. (Counts symbols only; 318 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **33 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `TestApplications` connect `TestApplications` to `pathlib`?**
  _High betweenness centrality (0.039) - this node is a cross-community bridge._
- **What connects `github.com/philipota/arp-homelab/portal` to the rest of the system?**
  _1 weakly-connected nodes found - possible missing edges._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.07973124300111982 - nodes in this community are weakly interconnected._
- **Why does `Server` connect `Server` to `server_test.go`, `Store`, `config.go`, `server.go`?**
  _High betweenness centrality (0.023) - this node is a cross-community bridge._
- **Should `portal_agent.py` be split into smaller, more focused modules?**
  _Cohesion score 0.05701754385964912 - nodes in this community are weakly interconnected._
- **Should `installer.py` be split into smaller, more focused modules?**
  _Cohesion score 0.07017543859649122 - nodes in this community are weakly interconnected._
- **Should `ci.yml` be split into smaller, more focused modules?**
  _Cohesion score 0.044444444444444446 - nodes in this community are weakly interconnected._