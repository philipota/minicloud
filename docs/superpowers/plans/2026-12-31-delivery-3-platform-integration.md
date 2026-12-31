# Livraison 3 — Accès par groupes, interfaces de service, Meet natif, KeyVault unifié, docs Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** livrer les correctifs et évolutions de la Livraison 3 : bouton Meet fiable, connexions automatiques et Git privé, RBAC par groupes et rôles applicatifs, modération lobby Meet native, interfaces simples Chat/Broker avec guides clients, copie/QR, KeyVault réellement unifié et documentation/schémas.

**Architecture:** le backend ajoute l'application des permissions OIDC, les endpoints de modération lobby Meet et un dépôt KeyVault unifié avec façade de compatibilité `/vault/sets` et API Azure KeyVault. Le portail ajoute des panneaux de service simples, des composants `CopyValue`/`QrButton`, un écran KeyVault unique et corrige le thème du plan logique. Le homelab déclare les groupes/rôles et vérifie les parcours réels en E2E.

**Tech Stack:** Go 1.27, OpenTofu provider, Svelte 5/SvelteKit, Prosody/Jitsi embedded Meet, SQLite/PostgreSQL store, ActiveMQ Artemis, Forgejo, Sync-in, MkDocs Material.

**Spec:** `docs/superpowers/specs/2026-12-31-delivery-3-platform-integration-design.md`

## Global Constraints

- Deux dépôts : `philipota/minicloud` (code/contrats/docs génériques/plans) et homelab (configuration de déploiement, tfvars locaux, E2E). Ne jamais committer `.env`, `terraform.tfvars`, secrets, locks non suivis.
- Aucun secret dans URLs, logs, audit, listes, réponses non autorisées ou QR par défaut.
- Compatibilité API : conserver `/api/v1/keyvault/...`, `/api/v1/tenants/{tenant}/vault/sets...`, contrats Meet/Notify/Broker, `secret://` refs.
- Toute nouvelle action utilisateur est autorisée côté serveur (jamais uniquement masquée côté UI).
- Tests réels obligatoires : navigateur/E2E pour boutons et lobby Meet, OIDC direct refusé sans permission, Git anonyme refusé, migration KeyVault, thème clair/sombre.

## Review Focus

- Un bouton de route cliqué alors qu'on est déjà sur la cible ne doit pas être un no-op silencieux.
- Une URL OIDC directe doit être refusée quand la permission du groupe a été retirée, sans casser le compte admin global.
- Un invité Meet ne doit jamais pouvoir s'auto-admettre ni admettre un autre invité ; le créateur ne doit jamais être bloqué par son propre lobby.
- Un dépôt/organisation/utilisateur Forgejo existant public doit devenir privé après migration, et aucune page anonyme ne doit fuiter.
- Une lecture KeyVault ne doit jamais exposer de valeur dans les listes/audit, et un conflit de migration ne doit jamais écraser silencieusement une valeur.

---

### Task 0: Préparer la base et le correctif Jolokia

**Files:**
- Modify: `internal/providers/messaging_artemis_runtime.go`, `internal/providers/messaging_artemis_tls_test.go` (déjà en PR #41)
- Test: E2E `user.message_broker`

**Interfaces:**
- Produces: policy Jolokia accepte `https://<consoleHost>` et `https://<consoleHost>/`, `ARTEMIS_CONSOLE_ORIGIN` env, page SSO Artemis.

- [ ] Fusionner/publier PR #41 et vérifier que la console Artemis affiche Status/Queues dans un navigateur.
- [ ] Ajouter un check E2E existant (déjà dans `user.message_broker`) comme prérequis de déploiement.

### Task 1: Corriger le bouton Ouvrir MiniCloud Meet

**Files:**
- Modify: `portal/src/lib/Portal.svelte`, `portal/src/lib/serviceAccess.ts`, `portal/src/lib/screens/PlatformServicesScreen.svelte`, `portal/src/lib/components/ServiceAccessPanel.svelte`
- Test: `portal/src/lib/serviceAccess.test.mjs`, nouveau test de comportement/route, E2E `portal.meet_route`

**Interfaces:**
- Produces: helper `navigateServiceTarget(actions, target, currentPath?)` ou logique équivalente qui navigue et, si la cible est la route courante, scroll/focus la section Réunions ; `serviceAccessTarget({id:"meet"})` reste `{kind:"route", route:"/platform/services?service=meet"}`.

- [ ] Écrire un test navigateur/routes vérifiant le clic depuis `/platform/services` (URL `?service=meet`, panneau Réunions visible) et depuis `/platform/services?service=meet` (focus/scroll sur Réunions, pas de no-op).
- [ ] Implémenter le helper et l'utiliser dans les boutons de route ; ajouter un `id`/ancre sur le panneau Réunions et un reset scroll au changement de route si nécessaire.
- [ ] Vérifier en navigateur clair/sombre et mobile ; lancer E2E `portal.meet_route`.

### Task 2: Permissions OIDC et SSO automatique Drive/Git/Gotify

**Files:**
- Modify: `internal/domain/model.go` (champ application `requiredPermission`), `internal/store/*` migrations si nécessaire, `internal/server/identity_provider_handlers.go`, `internal/server/oidc_handlers.go`, `internal/server/app_role_handlers.go`, `internal/server/shared_*` (relais SSO), `provider-opentofu/` schéma application, homelab `platform/main.tf`
- Test: `internal/server/identity*_test.go`, `internal/server/*shared*_test.go`, `portal/src/lib/serviceAccess.test.mjs`, E2E `oidc.*`, `user.*`

**Interfaces:**
- Produces: application OIDC peut déclarer `requiredPermission` (ex. `shared/drive/use`, `shared/git/use`, `shared/notify/use`) ; `/identity/{tenant}/v1/authorize` vérifie la permission pour les principaux `user` (et laisse passer admins/owner), renvoie `access_denied` sinon.
- Produces: routes `GET /api/v1/tenants/{tenant}/shared-services/{drive|git}/sso` qui contrôlent la permission et redirigent vers l'entrée OIDC native ; `serviceAccessTarget` pointe Drive/Git vers ces routes, Chat/ntfy/Broker conservent leurs relais.

- [ ] Ajouter le champ + migration + validation/provider et tests d'autorisation (permission présente → code, absente → refus, admin global → OK, application sans exigence → inchangée).
- [ ] Ajouter les relais SSO Drive/Git et mettre à jour `serviceAccessTarget` + tests portail ; vérifier le flux OIDC automatique via curl/E2E sans clic manuel.
- [ ] Mettre à jour les apps homelab avec les `requiredPermission` correspondantes.

### Task 3: Groupes, rôles plateforme et rôles applicatifs

**Files:**
- Modify: `internal/server/app_role_handlers.go`, `internal/server/identity_provider_handlers.go`, `internal/server/shared_broker.go`, `internal/server/shared_chat.go`, `portal/src/lib/Portal.svelte` (affichage admin), homelab `platform/main.tf`
- Test: tests serveur rôles/mappings, tests portail admin links, E2E droits standard/admin

**Interfaces:**
- Produces: helper serveur `effectiveApplicationRoles(ctx, tenantUID, clientID, principal)` et `hasApplicationRole` réutilisé dans les claims OIDC et les liens/actions admin.
- Produces: matrice homelab : `admins` → `owner` + `admin` dans toutes les apps ; `users` sans `shared/*` ; groupes par service → rôles/permissions précis ; `homelab-user` admin global.
- Produces: permission broker `broker-admin`/rôle applicatif broker `admin` distinct de `user` ; bouton console Artemis seulement admin ; bouton Snikket admin seulement admin.

- [ ] Tests : groupe sans rôle → aucun service, URL OIDC refusée ; groupe service → service autorisé + rôle émis ; admin global → tout ; bouton admin absent pour user standard et 403 serveur sur l'action admin.
- [ ] Implémenter helper rôles + gating UI/API ; migrer la matrice homelab avec groupes dédiés (`chat-users`, `meet-users`, `drive-users`, `git-users`, `notify-users`, `vpn-users`, `dbstudio-users`, `broker-users` ou rôles composites) et le compte admin global.
- [ ] Mettre à jour les tests E2E de droits pour créer au moins un utilisateur sans accès et un utilisateur avec un service ciblé.

### Task 4: Git entièrement privé et migration de l'existant

**Files:**
- Modify: `internal/providers/catalog.go` (env Forgejo), `internal/providers/git.go` (réconciliation visibilité), `internal/providers/git_test.go`, homelab config/docs
- Test: tests provider + E2E `public.forgejo`, `rights.forgejo*`, migration existing

**Interfaces:**
- Produces: env `FORGEJO__service__REQUIRE_SIGNIN_VIEW=true`, `FORGEJO__explore__REQUIRE_SIGNIN_VIEW=true`, `FORGEJO__repository__DEFAULT_PRIVATE=private`, `FORGEJO__repository__FORCE_PRIVATE=true`, `FORGEJO__service__DEFAULT_USER_VISIBILITY=private`, `FORGEJO__service__DEFAULT_ORG_VISIBILITY=private` ; réconciliation idempotente des dépôts/orgs/users existants en privé.

- [ ] Écrire tests provider (valeurs env, réconciliation idempotente, rapport sans secrets) et E2E anonymes (toutes pages → login/redirection ; aucun dépôt/organisation visible).
- [ ] Implémenter la migration des entités existantes lors d'Apply/reconcile ; vérifier dépôt créé privé par défaut et dépôt existant passé privé.
- [ ] Mettre à jour docs homelab et tests E2E.

### Task 5: Réunions expirées et modération lobby Meet native

**Files:**
- Modify: `internal/meetbackend/backend.go`, `internal/meetbackend/platform.go`, `internal/meetbackend/prosody/mod_minicloud_rooms.lua`, `internal/server/shared_meet.go`, `portal/src/lib/components/service-detail/MeetServicePanel.svelte`, `portal/src/lib/Portal.svelte`
- Create: module/API lobby interne + tests Lua/Go ; endpoints `/api/v1/tenants/{tenant}/shared-services/meet/meetings/{uid}/lobby` (GET), `/lobby/{requestId}/approve`, `/lobby/{requestId}/deny`.
- Test: harness Prosody, tests serveur RBAC/propriétaire, tests portail horloge/expiration, E2E live lobby.

**Interfaces:**
- Produces: `MeetingLobbyAdapter` optionnel : `ListLobby(ctx, room)`, `ApproveLobby(ctx, room, requestID)`, `DenyLobby(ctx, room, requestID)` ; capacité `lobbyModeration`.
- Produces: API filtre les réunions expirées par défaut ; le propriétaire de réunion est modérateur et n'apparaît jamais dans ses propres demandes ; lui seul (ou admin explicitement autorisé) peut lister/approuver/refuser.

- [ ] Spike Prosody/Jitsi `persistent_lobby` : mécanisme exact d'approbation/refus ; écrire harness Lua prouvant invité en attente, approbation, refus, auto-admission impossible, propriétaire jamais bloqué.
- [ ] Implémenter l'API interne Prosody et l'adaptateur backend + endpoints serveur avec contrôles 401/403/404 et audit sans secret.
- [ ] Implémenter l'UI Meet : liste en attente avec Admettre/Refuser, rafraîchissement, état indisponible + repli lien modérateur ; timer d'expiration qui efface les liens/cartes.
- [ ] Implémenter le filtrage API + purge/marquage des réunions expirées.
- [ ] Tests serveur + portail + E2E réel : créer réunion lobby avec utilisateur A, faire rejoindre B, vérifier attente, 403 de B/C, A accepte/refuse, B entre, A n'a pas eu à s'accepter ; révocation/expiration.

### Task 6: Interfaces simples Chat/Broker, copie/QR et guides d'utilisation

**Files:**
- Modify: `portal/src/lib/components/service-detail/ChatServicePanel.svelte`, `MessageBrokerPanel.svelte`, `NotifyServicePanel.svelte`, `VpnScreen.svelte`, `MeetServicePanel.svelte`, `portal/src/lib/Portal.svelte`, `portal/src/lib/serviceAccess.ts`, `portal/src/app.css`
- Create: `portal/src/lib/components/CopyValue.svelte`, `QrButton.svelte` (ou équivalents), `portal/src/lib/serviceGuides.ts` (contenus d'aide par service)
- Test: tests portail composants/accessibilité/copie/QR ; E2E interfaces simples et liens admin.

**Interfaces:**
- Produces: `CopyValue` (valeur, libellé, secret optionnel) et `QrButton` (valeur, libellé, avertissement secret optionnel) ; `serviceGuide(serviceId, context)`.
- Produces: panneau Broker simple (endpoints, compte, mot de passe, résumé, guide MQTT) ; lien Administration Artemis réservé admin. Panneau Chat simple (JID, mot de passe, endpoints, guide Snikket Android/desktop/web) ; lien Administration Snikket réservé admin.

- [ ] Écrire tests de composants/portail (copie fallback, feedback, aria, QR URL autorisé, QR secret non exposé par défaut, guide par service).
- [ ] Implémenter composants + remplacer les affichages/copies existants ; intégrer guides et panneaux Chat/Broker ; gating admin.
- [ ] Compléter tests E2E (utilisateur standard ne voit pas les boutons admin, admin les voit ; copie/QR présents).

### Task 7: KeyVault unifié — backend, migration, API compatible

**Files:**
- Modify: `internal/keyvault/*`, `internal/secrets/secrets.go`, `internal/vault/vault.go`, `internal/server/vault_handlers.go`, `internal/server/compat_middleware.go`, `internal/server/server.go`, `internal/providers/keyvault.go`, `internal/projection/*`, `internal/secretsync/*`, store migrations
- Create: modèle KeyVault unifié (vaults, secrets/keys/certs versionnés, platform vaults), façade `/vault/sets` vers KeyVault, migration idempotente + rapport conflits, tests de compatibilité Azure.
- Test: tests unitaires/intégration KeyVault, migration, compatibilité refs `secret://`, API Azure, projection secrets, E2E.

**Interfaces:**
- Produces: `keyvault.Repository`/service unique pour vaults plateforme et ressources ; API `/api/v1/keyvault/{vault}/secrets|keys|certificates` inchangée ; `/api/v1/tenants/{tenant}/vault/sets` conservé comme alias sur KeyVaults.
- Produces: migration `migrateVaultSetsToKeyVault` idempotente, conflits retournés sans valeurs ; refs `secret://<vault>/<name>` résolues via façade ; métadonnées/versions/audit/RBAC unifiés.

- [ ] Écrire tests de compatibilité API Azure + alias `/vault/sets` + refs `secret://` + conflits + projection avant implémentation.
- [ ] Implémenter le dépôt/modèle unifié et la migration ; brancher `secrets.Service`/projection/KeyVault provider ; conserver compatibilité.
- [ ] Vérifier chiffrement/versions/rotation/audit/RBAC et absence de secrets dans listes/logs.
- [ ] Test de restauration/sauvegarde et idempotence de migration.

### Task 8: Écran Coffres & clés unifié

**Files:**
- Modify: `portal/src/lib/screens/VaultScreen.svelte`, `portal/src/lib/screens/ResourceDetailScreen.svelte`, `portal/src/lib/Portal.svelte`, `portal/src/lib/components/Sidebar.svelte` (libellé), `portal/src/lib/portalRoutes.ts`
- Test: tests portail (tous les vaults listés, rôles/actions, aucune valeur en liste), E2E KeyVault plateforme+ressource.

**Interfaces:**
- Produces: écran unique listant tous les KeyVaults (type `platform`/`resource`, compteurs, version, source), détail avec onglets Secrets/Clés/Certificats/Historique/Accès ; actions via API KeyVault ; toutes les valeurs passent par `SecretReveal`/`CopyValue`.

- [ ] Concevoir/implémenter l'écran à partir des contrats réels (pas de métriques inventées) et états loading/empty/error/forbidden.
- [ ] Tests portail + vérification navigateur clair/sombre/mobile.
- [ ] Mettre à jour les textes/liens (Coffre → Coffres & clés) et docs.

### Task 9: Plan logique en thème clair, docs, schémas et captures

**Files:**
- Modify: `portal/src/app.css` (tokens `--arch-*` clair/sombre), `portal/src/lib/Architecture.svelte` si classes inline, tests UI ; `docs/**`, `docs/assets/diagrams/*`, `mkdocs.yml`, captures.
- Test: test thème clair/sombre (contraste/tokens), `npm test`, `npm run check`, `mkdocs build --strict`.

**Interfaces:**
- Produces: diagrammes Mermaid/SVG des patrons (architecture/flux, identité & groupes/rôles, comptes partagés, KeyVault/projection, intégration par service) dans les pages MkDocs ; variable/tokens de thème pour le SVG plan logique.

- [ ] Remplacer les couleurs codées en dur de `.arch-*` par des tokens sémantiques et tester visuellement le plan logique clair/sombre.
- [ ] Rédiger/mettre à jour les pages docs et schémas (ops/dev) ; build strict.
- [ ] Mettre à jour captures impactées + nouvelles (sans refaire les inchangées).

### Task 10: Homelab, E2E final et documentation d'exploitation

**Files:**
- Modify: homelab `platform/main.tf`, `scripts/e2e-platform.py`, docs homelab ; produit `docs/operations/*`, `docs/reference/*`, `docs/guide-produit-homelab.md`.
- Test: E2E complet 49+ checks + nouveaux checks ; scénarios clair/sombre navigateur.

- [ ] Mettre à jour la matrice IAM homelab (admin global + groupes par service), les apps OIDC `requiredPermission`, Forgejo privé, réseau/docs.
- [ ] Ajouter checks E2E : Meet click/détail, auto-SSO Drive/Git, Git anonyme + migration privé, permissions groupes/refus OIDC direct, lobby natif (propriétaire/accept/refuse/403/auto-admission), réunions expirées, Chat/Broker panneaux+admin gating, KeyVault unifié, copie/QR, thème plan logique.
- [ ] Exécuter release, déploiement homelab, E2E complet et validation navigateur ; corriger jusqu'à 0 échec.

## Self-review

- Couverture spec : chaque section (1–9) est mappée Task 0–10 ; les décisions Git privé, lobby natif, KeyVault réel, RBAC groupes, interfaces simples, copie/QR, docs et thème sont couvertes.
- Types/contrats : `requiredPermission`, `MeetingLobbyAdapter`, `CopyValue`/`QrButton`, dépôt KeyVault unifié et alias `/vault/sets` sont nommés avant usage par les tâches suivantes.
- Points de vigilance : dépendance lobby Prosody et migration KeyVault sont traitées en tests/spikes dédiés ; pas de tâche Tink dans ce plan (voir plan séparé).
