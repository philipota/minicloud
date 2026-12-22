# MiniCloud distribution, homelab séparé et documentation — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Séparer le produit MiniCloud du projet OpenTofu homelab, gérer install/update/rollback/provider en Go pur, brancher ingress/TLS/DNS dans `cloudd`, et livrer documentation + captures complètes.

**Architecture:** `cloud/` reste le produit Go + portail embarqué + provider ; `homelab/` devient le projet OpenTofu séparé et exemple officiel. `minicloud system` gère des releases versionnées/checksumées (`releases/<version>`, `current`/`previous`, systemd, snapshot d'état, healthcheck, rollback), `cloudd` démarre API + DNS + ingress dynamique, et le provider gère aussi secrets KeyVault et applications OIDC.

**Tech Stack:** Go 1.27, SQLite, certmagic, miekg/dns, OpenTofu/HCL, provider Terraform Plugin SDK v2, SvelteKit embarqué (build-time), Playwright pour captures.

**Spec:** `docs/superpowers/specs/2026-12-22-minicloud-homelab-distribution-design.md`

## Global Constraints

- Go pour tout code produit/CLI/installateur/updater/provider/packaging ; aucun runtime Python/Node/Java. Exceptions déjà actées : portail SvelteKit compilé et embarqué sans runtime Node, HCL OpenTofu pour le homelab.
- `java-db-sealed-sets`, `webapp-template` et les autres dépôts sont des références de design/algorithmique uniquement : aucun code intégré ou déployé.
- Cœur homelab 100 % MiniCloud : retirer Authelia, LLDAP et portail legacy ; utiliser MiniCloud Identity/portail, groupes, rôles, attributions, applications, secrets KeyVault.
- L'ancienne plateforme racine (Python/Podman/Quadlet) est legacy : ne pas la supprimer ; la documenter comme telle.
- Option A ingress/TLS/ACME/DNS : `cloudd` lit sa configuration (plus de port codé en dur), sert DNS et ingress dynamique (routes des ressources publiques `spec.host`), ACME ou certificat statique.
- Releases tags `minicloud-v*`, assets `minicloud-<version>-linux-<arch>.tar.gz` + `minicloud-SHA256SUMS`, jamais en collision avec les releases legacy `v*`.
- Service `minicloud.service` en root (runtime systemd/crun), état/secrets `0700`/`0600`, aucun secret dans logs/docs/Git/captures.
- Aucun nom de fournisseur cloud commercial dans le code, l'UI, les docs ou les captures.
- Vérifications : `cd cloud && go test ./... && go vet ./...`, provider `go test ./...` + `tofu`, portail `npm run check && npm run build`, `scripts/scan-secrets.sh .`, `graphify update .`, captures Playwright desktop/mobile.

## Review Focus

- Config `cloudd` : `listenAddr` de `bootstrap.json` respecté ; DNS/ingress démarrés uniquement quand configurés ; aucune route certifiée/fuites de portée ; suppression des routes quand la ressource devient privée ou disparaît ; ACME sans hôte initial reste prêt à émettre pour les routes ajoutées dynamiquement.
- DNS : les enregistrements explicites de zone restent prioritaires ; les `spec.host` publics sont résolus A/AAAA avec `publicIP` ; hôte hors zone géré → NXDOMAIN ; pas de fuite/panique.
- Lifecycle : archive falsifiée/traversal refusée ; install/update idempotents ; snapshot avant update ; rollback automatique si healthcheck échoue ; `current`/`previous` cohérents ; `install.json` `0600` ; aucun secret imprimé ; tests sans root/systemd réel.
- Provider : secrets KeyVault sensibles, mise à jour via rotation, suppression idempotente ; application/rôles/mappings CRUD + import/read ; aucune valeur sensible dans outputs non sensibles.
- Homelab : aucune référence Authelia/LLDAP/portail legacy dans `homelab/` ; `cloud/blueprints/homelab` absent ; HCL valide/formaté ; docs et captures réelles, liens valides.

---

### Task 1: Ingress/TLS/ACME + DNS dynamiques et configuration `cloudd`

**Files:**
- Modify: `cloud/internal/bootstrap/bootstrap.go`, `cloud/cmd/cloudd/main.go`, `cloud/internal/ingress/ingress.go`, `cloud/internal/dnsserver/server.go`, `cloud/internal/server/architecture_handlers.go`
- Create: `cloud/internal/ingress/sync.go`
- Test: `cloud/internal/ingress/sync_test.go` (ou étendre `ingress_test.go`), `cloud/internal/dnsserver/server_test.go`, `cloud/internal/bootstrap/bootstrap_test.go`, `cloud/cmd/cloudd` via tests package? test `bootstrap.LoadConfig`.

**Interfaces:**
- `bootstrap.Config` exporté : `{ListenAddr, StateDir, PublicURL, DNSListen, IngressHTTPListen, IngressHTTPSListen, ACMEEmail, TLSCertFile, TLSKeyFile, PublicIP string}` ; `LoadConfig(stateDir string) (Config, error)`.
- `bootstrap.Options` étendu avec les mêmes champs d'exposition ; `Bootstrap` écrit `bootstrap.json`.
- `bootstrap.OpenServer` / `OpenController` utilisent la config ; `cloudd` lit `LoadConfig` pour `http.Server.Addr` et tous les listeners.
- `ingress.Config` : ajout `ACMEEnabled bool` (ou déduit `len(ACMEHosts)>0 || ACMEEnabled`), `HTTPAddr`, `HTTPSAddr`, `StateDir`, `ACMEEmail`, `CertFile`, `KeyFile`.
- `(*ingress.Server).UpdateRoutes(ctx context.Context, routes map[string]string) error` : diff atomique add/update/remove, validation host/target, ManageAsync ACME pour nouveaux/changés.
- `ingress.RoutesFromStore(ctx context.Context, st *store.Store) (map[string]string, error)` : ressources `spec.exposure=="public"`, `spec.host` FQDN valide, sorties host/port → `host:port`.
- `ingress.SyncLoop(ctx, st, srv, interval)` (ou fonction testable `SyncOnce`).
- `dnsserver.NewWithOptions(st, Options{PublicIP string}) *Handler` ; résolution dynamique A/AAAA des `spec.host` publics dans une zone gérée, après priorité aux records explicites.

- [ ] **Step 1: Tests rouges** : config bootstrap avec flags ingress/dns relue par `LoadConfig` ; `cloudd` test échoue si hardcodé (test `TestClouddUsesConfiguredListen` via helper de config ou test de `LoadConfig` + `http.Server` config) ; `UpdateRoutes` ajoute/supprime/remplace et proxy par Host ; `RoutesFromStore` choisit seulement ressources publiques avec host/port ; DNS explicite prioritaire, dynamique A correct, NXDOMAIN hors zone.
- [ ] **Step 2: Run failing tests** (`cd cloud && go test ./internal/bootstrap ./internal/ingress ./internal/dnsserver ./internal/server -run 'Test.*(LoadConfig|UpdateRoutes|RoutesFromStore|DNS|Architecture)' -v`).
- [ ] **Step 3: Implémenter** config bootstrap + cloudd (listen config, DNS si `DNSListen`, ingress/sync si listeners), ingress config ACME/dynamic routes, DNS options/dynamic, architecture endpoints `spec.host`.
- [ ] **Step 4: Run tests green**, `go vet ./...`.
- [ ] **Step 5: Commit** `feat(ingress): wire dynamic TLS ingress and DNS into cloudd`.

---

### Task 2: Provider OpenTofu — secrets KeyVault et applications/rôles/mappings

**Files:**
- Modify: `cloud/internal/providers/keyvault.go` (action `delete-secret`), `cloud/provider-opentofu/client.go`, `provider.go`, `resources.go`, `main.go`, `provider_test.go`, `acceptance_test.go`
- Test: `cloud/internal/providers/providers_test.go` + provider tests.

**Interfaces:**
- Client méthodes : `PutSecret(ctx, tenant, project, group, vault, name, value string) error` (action `put-secret`/`rotate-secret` via resource action), `DeleteSecret(...)`, `CreateApplication/GetApplication/ListApplications/DeleteApplication`, `CreateApplicationRole/ListApplicationRoles/DeleteApplicationRole`, `CreateApplicationRoleMapping/ListApplicationRoleMappings/DeleteApplicationRoleMapping` (endpoints Task 3/4 existants).
- Provider resources : `minicloud_vault_secret` (project, resource_group, vault, name, value sensible, write-only/rotate; Read vérifie secretRefs, delete via `delete-secret`), `minicloud_application` (name, public, redirect_uris, scopes, trusted, computed client_id/client_secret sensible), `minicloud_application_role` (client_id, role, description), `minicloud_application_role_mapping` (client_id, group, role).
- `minicloud_vault_secret` ne lit jamais la valeur en clair ; seul le state Terraform la porte en sensible ; doc mise en garde.

- [ ] **Step 1: Tests rouges** : `delete-secret` retire le secret et met à jour secretCount ; provider schema enregistre les 4 nouvelles ressources ; tests CRUD fake client/HTTP (application + role + mapping + vault secret put/rotate/delete, sensitive flags).
- [ ] **Step 2: Run failing tests** provider et providers.
- [ ] **Step 3: Implémenter** client/actions/provider/resources, tests acceptance si `tofu`.
- [ ] **Step 4: Run tests + `go vet`**.
- [ ] **Step 5: Commit** `feat(provider): manage vault secrets and OIDC applications`.

---

### Task 3: CLI Go pur — release build, install, status, provider install

**Files:**
- Modify: `cloud/internal/version/version.go` (`var Version`), `cloud/internal/bootstrap/bootstrap.go` (Options étendus Task 1), `cloud/internal/cli/app.go`, `cloud/internal/cli/system.go`, `cloud/internal/cli/config.go` (si besoin)
- Create: `cloud/internal/lifecycle/release.go`, `cloud/internal/lifecycle/install.go`, `cloud/internal/lifecycle/systemd.go`, `cloud/internal/lifecycle/health.go`, `cloud/internal/cli/system_lifecycle.go`
- Tests: `cloud/internal/lifecycle/*_test.go`, `cloud/internal/cli/system_lifecycle_test.go`

**Interfaces:**
- `cli release build --version VERSION --output DIR [--os linux] [--arch amd64]` : build `minicloud`, `cloudd`, `terraform-provider-minicloud` via `go build`/ldflags, archive Go `minicloud-<version>-<os>-<arch>.tar.gz` (members `bin/...`, `VERSION`), `minicloud-SHA256SUMS`.
- `minicloud system install [flags]` : `--archive PATH|URL`, `--sha256`, `--github-repo`, `--version latest|VERSION`, `--prefix`, `--state-dir`, `--listen`, `--public-url`, `--admin-email`, `--systemd-dir`, `--dns-listen`, `--ingress-http`, `--ingress-https`, `--acme-email`, `--tls-cert`, `--tls-key`, `--public-ip`, `--no-systemd`, `--no-start`, `--dry-run`.
- `minicloud system status [--json]` ; `minicloud system provider install [--prefix] [--to DIR] [--tfrc FILE]`.
- `lifecycle.Config` JSON `install.json` `0600` ; layout `releases/<version>/bin`, symlinks `current`/`previous`; système injection `Runner`/`HealthChecker` pour tests ; archive extraction sécurisée ; GitHub release filter tag `minicloud-v*` et assets matching ; checksum obligatoire remote.
- `systemd` unit `minicloud.service` : `ExecStart=<prefix>/current/bin/cloudd --state-dir <stateDir>` ; root documenté ; tests `--no-systemd --no-start` et faux runner.

- [ ] **Step 1: Tests rouges** : packaging archive/checksums ; extraction refus `../`; install local dans temp prefix/state sans systemd (structure + install.json 0600 + symlinks + bootstrap state) ; install via fake GitHub HTTP (release `minicloud-v*` sélectionnée, checksum vérifié, archive corrompue refusée) ; `--dry-run` ne modifie rien ; provider install miroir + tfrc ; `status --json`.
- [ ] **Step 2: Run failing tests** `go test ./internal/lifecycle ./internal/cli -run 'Test.*(Release|Install|Status|ProviderInstall|Archive|GitHub)' -v`.
- [ ] **Step 3: Implémenter** lifecycle Go et commandes CLI/Envs, mise à jour `systemUsage`, `cloudctl` shim inchangé.
- [ ] **Step 4: Run tests green**, `go vet`.
- [ ] **Step 5: Commit** `feat(cli): add Go-native release install and provider setup`.

---

### Task 4: CLI Go pur — update, rollback, snapshots d'état et rollback automatique

**Files:**
- Create: `cloud/internal/lifecycle/update.go`, `cloud/internal/lifecycle/snapshot.go`
- Modify: `cloud/internal/cli/system_lifecycle.go`, `cloud/internal/cli/system.go`
- Tests: `cloud/internal/lifecycle/update_test.go`, `cloud/internal/cli/system_lifecycle_test.go`

**Interfaces:**
- `minicloud system update [same release source flags]` : lit `install.json`, récupère/vérifie release, arrête service, snapshot SQLite `<state-dir>/backups/pre-update-<time>-<from>-to-<to>.db`, installe/bascule, démarre, healthcheck `/healthz` ; échec → arrêt, retour release précédente, restauration snapshot, redémarrage, healthcheck, erreur non nulle.
- `minicloud system rollback [--restore-state] [--yes]` : échange `current`/`previous`, `install.json`, redémarre/healthcheck ; restauration du dernier snapshot uniquement avec `--restore-state` + confirmation/`--yes` ; échec → revenir à l'état précédent.
- `lifecycle` abstractions : `Runner` systemctl, `HealthCheck func(ctx, listen string) error`, `Snapshot`/`Restore` ; base URL santé `http://127.0.0.1:<port>/healthz` dérivée du listen.
- Tests : update vert, update healthcheck rouge → rollback automatique + snapshot restauré, rollback explicite bascule versions, `--restore-state` protégé par confirmation/`--yes`, aucun service/systemd réel.

- [ ] **Step 1: Tests rouges** lifecycle update/rollback avec faux runner + healthcheck scripté + state SQLite temporaire ; CLI flags/erreurs.
- [ ] **Step 2: Run failing tests**.
- [ ] **Step 3: Implémenter** snapshots SQLite, update/rollback, healthcheck retries, gestion symlinks/config.
- [ ] **Step 4: Run all Go tests**, `go vet`.
- [ ] **Step 5: Commit** `feat(cli): add transactional update, rollback and state snapshots`.

---

### Task 5: Séparation `homelab/` et réécriture OpenTofu

**Files:**
- Move: `cloud/blueprints/homelab/` → `homelab/` (supprimer l'ancien dossier)
- Create/Modify: `homelab/versions.tf`, `variables.tf`, `main.tf`, `outputs.tf`, `terraform.tfvars.example`, `README.md`
- Modify: `cloud/README.md`, `README.md` (carte dépôt), références docs/tests obsolètes
- Tests: `homelab` validation (`tofu fmt -check`, `tofu validate` si provider dispo) + test Go/Python repo hygiene si concerné.

**Interfaces:**
- `homelab/main.tf` : projet `homelab`, resource groups `data`/`apps`, SQL PostgreSQL, S3, KeyVault, DNS interne, Notify, EventBroker, Git, Drive, VPN, Web statique, Vaultwarden Container App ; groupes `admins`/`users`, rôle `homelab-reader`, attributions RBAC ; application OIDC d'exemple + rôle + mapping groupe→rôle via provider ; secrets KeyVault déclarés via `minicloud_vault_secret` (variables sensibles) ; Container App exemple utilisant secret KeyVault monté en fichier/env ; aucun Authelia/LLDAP/portail legacy ; aucun code Java/Node.
- `homelab/README.md` : prérequis, install MiniCloud via `minicloud system install`, provider install, variables, `tofu init/plan/apply`, validate, destroy, limites ; liens docs.
- `cloud/README.md` : plus de référence `cloud/blueprints/homelab`, pointe vers `homelab/` et `docs/minicloud/`.
- Root `README.md` : sections claires MiniCloud / homelab / legacy.

- [ ] **Step 1: Move + rewrite files** en veillant à `terraform fmt` et syntaxe valide.
- [ ] **Step 2: Vérifier** `tofu fmt -check`, `tofu validate` (config provider/CLI temporaire), absence de références Authelia/LLDAP/old blueprint.
- [ ] **Step 3: Commit** `refactor(homelab): separate OpenTofu homelab example from MiniCloud`.

---

### Task 6: Documentation complète, captures et screenshots CLI/portail

**Files:**
- Create: `docs/minicloud/README.md`, `administration.md`, `usage.md`, `homelab.md`
- Modify: `cloud/README.md`, `README.md`, `docs/screenshots/minicloud-*.png` (refresh), new CLI screenshots `docs/screenshots/minicloud-cli-*.png`
- Workflow: `.github/workflows/minicloud-release.yml` (tags `minicloud-v*`, build portal + tests + `minicloud release build` + publish assets)

**Interfaces:**
- Docs en français, complètes et copiables : installation/update/rollback/status, DNS/ingress/ACME, setup/token, identité/RBAC/applications/secrets/sauvegardes/diagnostic ; usage portail/CLI/API/provider ; homelab pas-à-pas + migration/limites.
- Captures : portail rafraîchi (17 existantes + besoins éventuels) et captures terminal CLI (`minicloud system --help`, `status`, `release`/`install --dry-run`) intégrées dans les docs ; vérification visuelle + Playwright desktop/mobile sans erreur console/CSP.

- [ ] **Step 1: Rédiger docs et workflow release.**
- [ ] **Step 2: Rebuild portail/cloudd, générer captures portail + CLI**, vérifier visuellement et Playwright.
- [ ] **Step 3: Commit** `docs(minicloud): add administration, usage and homelab guides with screenshots`.

---

### Task 7: Vérification complète, Graphify et revue finale

- [ ] **Step 1:** `cd cloud && go test ./... && go vet ./...`
- [ ] **Step 2:** provider `go test ./...` (+ tofu), portail `npm run check && npm run build`
- [ ] **Step 3:** tests lifecycle/download GitHub simulé, `tofu fmt -check`, `tofu validate` homelab
- [ ] **Step 4:** `./scripts/scan-secrets.sh .`, Playwright final, `graphify update .`
- [ ] **Step 5:** revue finale fraîche, corrections, commit final.
