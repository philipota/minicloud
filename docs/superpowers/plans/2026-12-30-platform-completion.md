# MiniCloud Platform Completion — 2026-12-30

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Rendre le portail rapide et complet (VPN visible), fournir Chat XMPP et Meet Jitsi réellement utilisables, fédérer Notify/Gotify/ntfy avec MiniCloud Identity, et intégrer Euro-Office + Draw.io dans Drive.

**Architecture:** Cinq lots indépendants développés dans des worktrees isolés, fusionnés puis déployés ensemble via une release MiniCloud et un `deploy.sh` homelab. Les backends Chat/Meet suivent le modèle `vpnbackend` (pods embarqués gérés par `minicloudd` avec shims Go, secrets KeyVault, TLS CA interne), Gotify utilise OIDC natif et ntfy un adaptateur de comptes/ACL/jetons, Euro-Office et Draw.io sont exposés par des hôtes publics dédiés consommés par Sync-in.

**Tech Stack:** Go 1.27, SvelteKit/Svelte 5, OpenTofu, Podman rootless/systemd user, PostgreSQL managé, Sync-in 2.7.1, Gotify 3.2.0, ntfy 2.14.0, Snikket server + portail Snikket, Jitsi (web/prosody/jicofo/jvb), Euro-Office Document Server, draw.io, OIDC MiniCloud Identity.

**Spec:** `docs/superpowers/specs/2026-12-30-platform-completion-design.md` (synthèse des analyses et décisions ci-dessous).

## Global Constraints

- Ne jamais lire ni afficher de mot de passe, jeton ou secret dans les sorties, logs, docs ou commits.
- Ne rien committer de sensible (`.env`, `terraform.tfvars`, `AGENTS.md`, `.opencode/agents/`, fichiers de credentials).
- Préserver la rétrocompatibilité des API/CLI/provider OpenTofu (champs `items`/`runs` existants, comportement sans paramètres de pagination).
- Ne pas modifier destructivement les données existantes de Drive (`/app/data`, `volumes/db`), ni l'admin Gotify `minicloud`, ni les comptes ntfy `homelab`/jeton service.
- Chaque lot est développé dans ses worktrees `wt-*` / `hl-*`, testé, commité sur sa branche, puis fusionné dans `main`.
- Vérification finale: `go test ./...`, `go vet ./...`, provider OpenTofu, portail `npm test && npm run check && npm run build`, déploiement, harnais E2E étendu avec nettoyage complet.

## Review Focus

- **Sécurité des jetons** : aucun mot de passe/jeton retourné dans les listes, erreurs, logs ou audit ; secrets par utilisateur chiffrés et supprimés à la suppression du compte.
- **Isolation tenant/utilisateur** : un utilisateur ne voit ni ne révoque les jetons/pairs/notifications d'un autre ; service principal exclu des routes self-service non prévues.
- **Compatibilité API** : les clients sans pagination reçoivent le comportement legacy ; les séries paginées n'ont ni doublon ni saut.
- **Intégrité Drive** : l'ajout des éditeurs ne recrée pas la ressource Drive et conserve volumes/données.
- **Connectivité réelle** : Chat/Meet répondent sur leurs URLs publiques (WebSocket/BOSH/JVB UDP 10000), Euro-Office/Draw.io chargent dans Sync-in sans erreur CSP/certificat, les callbacks Euro-Office sauvegardent réellement.

---

## Lot 1 — Portail performant, pagination et VPN visible

**Branche:** `feat/portal-perf-vpn` (`/tmp/opencode/wt-portal`)

**Files:**
- Modify: `portal/src/lib/Portal.svelte`, `portal/src/lib/portalApi.ts`, `portal/src/lib/portalRoutes.ts`, `portal/src/lib/components/Sidebar.svelte`, `portal/src/lib/screens/*`
- Create: `portal/src/lib/components/Pagination.svelte`, `portal/src/lib/screens/VpnScreen.svelte` (ou équivalent)
- Modify: `internal/server/handlers.go`, `resource_search_handlers.go`, `local_users.go`, `directory_handlers.go`, `group_role_handlers.go`, `oauth_client_handlers.go`, `jobs_handlers.go`, `shared_service_accounts.go`, `shared_meet.go`, `server.go`
- Create: `internal/server/pagination.go` + tests

**Interfaces:**
- Pagination opt-in: `limit` (1..200), `cursor`/`offset` ; réponse legacy sans paramètres ; avec paramètres ajouter `page: {limit, total, hasMore, nextCursor}`.
- Route portail `/vpn` + entrée sidebar ; compatibilité `/platform/services?service=vpn`.

- [ ] Implémenter helper de pagination Go et variantes store (operations, audit, resources, activity, directory, groups, applications, roleAssignments, managedIdentities, jobs runs, shared accounts/meetings).
- [ ] Réduire le coût RBAC par requête (contexte d'autorisation chargé une fois) et supprimer les N+1 critiques.
- [ ] Portail : bootstrap minimal, chargements parallèles, cache/déduplication, lazy par route, debounce recherche, pagination/load-more sur listes.
- [ ] Route/écran VPN dédié, sidebar visible, message clair pour service principal, lien depuis PlatformServicesScreen.
- [ ] Tests Go + portail (node dans `/tmp/opencode/node22/bin`), build.

## Lot 2 — Drive : Euro-Office + Draw.io

**Branches:** `feat/drive-editors` (`/tmp/opencode/wt-drive-editors`, `/tmp/opencode/hl-drive-editors`)

**Files:**
- Modify: `internal/images/images.go`, `internal/providers/drive.go`, `catalog.go`, `common.go` (si nécessaire), `containerapp.go` ou nouveau `office.go` provider + tests
- Modify homelab: `platform/main.tf`, `platform/variables.tf`, `platform/terraform.tfvars.example`, docs

**Interfaces:**
- `driveSpec.Editors` JSON: `{eurooffice:{externalServer,secretSecret,verifySSL},drawio:{externalServer}}`.
- Env Sync-in: `SYNCIN_SERVER_PUBLICURL`, `SYNCIN_APPLICATIONS_FILES_EDITORS_{EUROOFFICE,DRAWIO}_*`.
- Providers: Euro-Office Document Server (root/caps/volumes/plan 2CPU/4GB) et Draw.io conteneur non-root port 8080.

- [ ] Ajouter images épinglées + provider/extension runtime nécessaire.
- [ ] Injecter config éditeurs, secret JWT Euro-Office via KeyVault, publicURL, hash config, validation.
- [ ] Déclarations Terraform resources Euro-Office/Draw.io, secret JWT, DNS, quotas, bloc `editors` du Drive en update in-place.
- [ ] Tests Go + validation Terraform ; prévoir E2E CSP/settings/édition réelle après déploiement.

## Lot 3 — Fédération Notify natif / Gotify / ntfy

**Branches:** `feat/notify-federation` (`/tmp/opencode/wt-notify-federation`, `/tmp/opencode/hl-notify-federation`)

**Files:**
- Modify: `internal/domain/model.go`, `internal/rbac/rbac.go`, `internal/server/{platform_services,shared_access,shared_services_admin,notify_handlers,server}.go`, `internal/providers/notify.go`, `internal/sharedservices/{runtime,env,adapters}.go`, `internal/bootstrap/*`, `provider-opentofu/resource_platform_surfaces.go`
- Create: `internal/sharedservices/{gotify,ntfy}.go` + gestion jetons + endpoints self-service + tests
- Modify homelab: `platform/main.tf` (application OIDC gotify, secrets, env Gotify OIDC, admin ntfy, ACL, shared services, rôle `shared/notify/use`)

**Interfaces:**
- Services partagés `gotify`, `ntfy` avec comptes auto-provisionnés et endpoints `/shared-services/{service}/me`, `/tokens` (list/create/rotate/revoke).
- Gotify : OIDC natif + mapping `admins` → admin ; ntfy : comptes locaux, topic personnel, ACL, jetons personnels.
- Notify natif : canaux sanitisés, destinataire/audience, inbox/filtrage.

- [ ] Activer OIDC Gotify + application/keyvault/env + provisioning/roles.
- [ ] Adapter ntfy + admin credentials Terraform/KeyVault + lifecycle comptes/ACL/tokens.
- [ ] API self-service jetons/accès, RBAC/audit/isolation/non-fuite.
- [ ] Notify natif identitaire + redaction des sorties + inbox.
- [ ] Tests Go/provider ; prévoir UI portail et E2E après merge.

## Lot 4 — Chat XMPP

**Branches:** `feat/chat-embedded` (`/tmp/opencode/wt-chat`, `/tmp/opencode/hl-chat`)

**Files:**
- Modify: `internal/sharedservices/chat.go`, `env.go`, `runtime.go`, `internal/bootstrap/shared_*.go`, `cmd/minicloud-sidecar/main.go`, `cmd/minicloudd/main.go`, `internal/ingress/*`, `internal/edge/*`, `internal/runtime/{runtime,local,validate}.go` si requis
- Create: `internal/chatbackend/*` (shim, stockage, manager pod embarqué, tests)
- Modify homelab: config env/flags/docs

**Interfaces:**
- Contrat backend `/api/v1/accounts/{id}` + disable/delete/health + provisioning via API Snikket (invitation compte + `/register_api/register`, `/admin_api/users`, reset invite) + endpoint credential.
- API MiniCloud `POST /api/v1/tenants/{tenant}/shared-services/chat/credential` (retour unique JID/mot de passe/serveur/port 5223/TLS direct/URL portail/WebSocket), JID canonique.
- Web public via `https://chat.minicloud.ar-philipot.fr` (portail Snikket + `groups.chat...`/`share.chat...`), routes ingress/edge et ACME réelles.
- **Serveur Snikket** : pod embarqué `snikket/snikket-server` + `snikket/snikket-web-portal`, certificat interne monté pour Prosody, volumes `/snikket`, secrets KeyVault, API interne 5280.
- **App Android Snikket** : TLS direct c2s public port 5223 via Corvus stream + certificat ACME chat, DNS SRV `_xmpps-client._tcp` -> `0 1 5223 chat.minicloud.ar-philipot.fr`, NAT TCP 5223, auth XMPP réelle (SASL) et test de connexion client.

- [ ] Corriger JID/externalId + support credential dans l'adaptateur (inclure champs Android Snikket / portail).
- [ ] Implémenter shim état + pod Snikket server/portail embarqué, gestion secrets/ports/fichiers/certificats.
- [ ] Bootstrap/env/injection runtime + sidecar subcommand + route ingress/Corvus (chat/groups/share) + stream TLS 5223 + DNS SRV/OVH + portail API/audit.
- [ ] Tests Go ; prévoir tests XMPP réels (provision compte, portail web + Snikket Android TLS direct 5223) + UI portail et déploiement.

## Lot 5 — Meet Jitsi

**Branches:** `feat/meet-embedded` (`/tmp/opencode/wt-meet`, `/tmp/opencode/hl-meet`)

**Files:**
- Modify: `internal/sharedservices/meet.go`, `env.go`, `runtime.go`, `internal/server/shared_meet.go`, `internal/bootstrap/shared_*.go`, `cmd/minicloud-sidecar/main.go`, `cmd/minicloudd/main.go`, `internal/ingress/*`, `internal/edge/*`, runtime local si requis
- Create: `internal/meetbackend/*` (shim, politique salles/révocation persistante, manager pod Jitsi, module Prosody Lua, tests)
- Modify homelab: config/env/docs + NAT UDP 10000

**Interfaces:**
- Contrat Meet `/api/v1/accounts/...`, `/api/v1/rooms/{room}/policy|revoke`, health + endpoints internes Prosody.
- JWT HS256 partagé, salle modérateur/invité, lobby/mot de passe/quota/expiration/révocation ; route publique `https://meet.minicloud.ar-philipot.fr`.

- [ ] Implémenter shim persistant + pod Jitsi multi-sidecars/volumes/secrets + port UDP 10000.
- [ ] Politique salle (lobby/mot de passe/quota/expiration/révocation) et JWT/Prosody module.
- [ ] Bootstrap/injection/CA/limites, route ingress/Corvus, gestion réglages persistés.
- [ ] Tests Go ; prévoir tests réels navigateur/JVB et déploiement.

## Intégration finale

- [ ] Fusionner les 5 branches dans `main` (arp-homelab + homelab) et résoudre les éventuels conflits (runtime/bootstrap/edge/Terraform).
- [ ] Ajouter les surfaces portail Chat/Meet/Gotify/ntfy et notifications si non incluses, puis étendre `homelab/scripts/e2e-platform.py` avec tests profonds et nettoyage.
- [ ] CI locale/Go/portail/provider, graphify update, release MiniCloud, déploiement, vérifications live, nettoyage des comptes de test.
