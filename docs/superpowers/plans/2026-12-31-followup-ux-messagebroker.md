# Follow-up UX, Endpoints and Message Broker Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Livrer le mode clair, l'uniformisation des accès/URLs, le correctif Meet, le renommage complet de MiniCloud Drive vers `drive.<domain>`, les DNS VPN, le correctif `/api/docs`, l'exposition de la console Artemis « MiniCloud Message Broker » avec comptes par utilisateur, puis la documentation/captures et la validation complète.

**Architecture :** Le portail Svelte conserve ses composants mais gagne des tokens de thème sémantiques et un libellé d'accès centralisé dans `serviceAccess.ts`. Les changements serveur restent dans les registres de services plateforme, le provider `messaging/broker` et les adaptateurs `sharedservices`. Le renommage Drive touche le produit, le homelab et les tests/E2E sans compatibilité `files`. Le Message Broker reste adossé à la ressource `messaging/broker` du tenant ; la console Artemis est exposée par l'edge et les comptes console réutilisent le cycle de vie des comptes partagés avec mot de passe chiffré et révélation/rotation portail. La migration Tink-go est explicitement hors périmètre (Livraison 2).

**Tech Stack :** Go 1.27, Huma v2/OpenAPI 3.1, Svelte 5/SvelteKit, Vitest/node:test, OpenTofu, ActiveMQ Artemis 2.57.0, Corvus edge, MkDocs Material/GitHub Pages.

**Spec:** `docs/superpowers/specs/2026-12-31-followup-ux-messagebroker-design.md`

## Global Constraints

- Ne jamais afficher, journaliser, committer, retourner dans une erreur ou stocker dans l'audit une valeur secrète ; les tests utilisent des valeurs synthétiques.
- Aucun QR code Snikket dans cette livraison.
- Pas de migration Tink-go dans cette livraison.
- Préserver les URLs publiques, contrats API/CLI/OpenTofu et la navigation sombre existante, sauf le renommage Drive explicitement décidé (`files` → `drive`, recréation propre, pas de volume ni redirection `files`).
- Le thème par défaut reste `dark` ; le mode clair doit supporter `dark`, `light`, `auto` et persister le choix localement.
- Libellés d'action : `Ouvrir MiniCloud <service>` ; Gotify/ntfy : `Ouvrir MiniCloud Notify Gotify` et `Ouvrir MiniCloud Notify Ntfy` ; broker : `Ouvrir MiniCloud Message Broker`.
- Le Message Broker n'est pas auto-provisionné : sans ressource `messaging/broker` dans le tenant, le service est indisponible.
- Console Artemis avec login Artemis propre (pas de SSO MiniCloud dans cette livraison) et comptes par utilisateur provisionnés automatiquement avec mot de passe affiché via `SecretReveal` et rotation portail.
- DNS VPN exacts : `1.1.1.3, 1.0.0.3, 94.140.14.15, 94.140.15.16`.
- Doc/captures : refaire les captures impactées + les nouvelles, pas les captures inchangées ; `mkdocs build --strict` doit passer.
- Ne pas committer `.env`, `terraform.tfvars`, `AGENTS.md`, `.opencode/agents/`, `.agents/`, `opencode.json`, `skills-lock.json` ou les lock files non suivis.
- Chaque tâche exécute ses tests ciblés avant commit ; la validation finale exécute `./scripts/ci_local.sh`, les tests/check/build portail, `mkdocs build --strict`, `graphify update .` et l'E2E homelab après déploiement.

## Review Focus

- Un utilisateur non autorisé ne doit pas voir de secret dans l'interface claire (contrastes/couleurs ne doivent pas masquer `SecretReveal` ou exposer un mot de passe broker par défaut).
- Le bouton « Ouvrir MiniCloud Meet » doit toujours ouvrir un écran permettant de créer/rejoindre une réunion existante, jamais une salle inconnue affichant « réunion introuvable ou expirée ».
- Le renommage Drive ne doit laisser aucune route/DNS/OIDC/texte `files` actif ; un ancien hôte `files.<domain>` ne doit plus être annoncé comme endpoint Drive.
- La console Message Broker ne doit être accessible que via l'edge/TLS et les comptes Artemis provisionnés/révocables ; aucun mot de passe Artemis ne doit apparaître dans les logs, l'audit, les specs ou les réponses non autorisées.
- Le thème clair doit rester lisible sur tous les écrans (tokens sémantiques, focus, statuts, graphiques/QR) et ne jamais provoquer de flash sombre/clair au chargement.

---

### Task 1: Moteur de thème clair/sombre/auto

**Files:**
- Modify: `portal/src/app.css`
- Modify: `portal/src/app.html`
- Create: `portal/static/theme-init.js`
- Create: `portal/src/lib/theme.ts`
- Create: `portal/src/lib/theme.test.mjs`
- Modify: `portal/src/lib/components/Topbar.svelte`
- Modify: `portal/src/lib/Portal.svelte`
- Modify: `portal/src/lib/uiSystem.test.mjs`

**Interfaces:**
- Produces dans `theme.ts`:
  - `export type ThemePreference = "dark" | "light" | "auto";`
  - `export function normalizeThemePreference(value: unknown): ThemePreference;` (défaut `dark`)
  - `export function resolveTheme(pref: ThemePreference, systemPrefersDark: boolean): "dark" | "light";`
  - `export function applyThemePreference(pref: ThemePreference, opts?: { document?: Document; matchMedia?: (query: string) => MediaQueryList; storage?: Storage }): "dark" | "light";`
  - `export function initThemePreference(document?: Document): ThemePreference;`
- `Topbar.svelte` consomme `themePreference: ThemePreference` et `onThemeChange: (pref: ThemePreference) => void`; rend un `<select aria-label="Thème">` avec options `Sombre`, `Clair`, `Auto`.

- [ ] **Step 1: Écrire les tests de thème**

Dans `theme.test.mjs`, tester : absence de préférence → `dark`; préférence stockée `light` → `light`; `auto` avec `prefers-color-scheme: dark` → `dark`, avec light → `light`; valeur invalide → `dark`; `applyThemePreference` met `document.documentElement.dataset.theme` à `dark`/`light` et écrit la préférence dans le storage (clé `minicloud.theme`).

- [ ] **Step 2: Lancer le test pour voir l'échec**

Run: `cd portal && node --test src/lib/theme.test.mjs`
Expected: FAIL (module absent).

- [ ] **Step 3: Implémenter les tokens et le thème**

Dans `app.css`, conserver `:root` comme palette sombre par défaut, ajouter `:root[data-theme="light"]` avec palette claire complète (bg/surface/surface-2/border/text/muted/accent/statuts/danger/ok/warn/overlay/log/field, contrastes AA), et passer les couleurs codées en dur des composants critiques en variables. Dans `theme-init.js`, appliquer `data-theme` avant le rendu depuis `localStorage["minicloud.theme"]` et `prefers-color-scheme` sans logique de secret. Dans `theme.ts`, implémenter les fonctions ci-dessus. Brancher `Portal.svelte`/`Topbar.svelte` pour persister et basculer à chaud, et mettre à jour les tests UI existants pour le nouveau contrôle.

- [ ] **Step 4: Vérifier**

Run: `cd portal && node --test src/lib/theme.test.mjs src/lib/uiSystem.test.mjs && npm run check && npm run build`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add portal/src portal/static/theme-init.js
git commit -m "feat(portal): add dark/light/auto theme support"
```

---

### Task 2: Uniformiser les boutons d'accès

**Files:**
- Modify: `portal/src/lib/serviceAccess.ts`
- Modify: `portal/src/lib/serviceAccess.test.mjs`
- Modify: `portal/src/lib/components/service-detail/ChatServicePanel.svelte`
- Modify: `portal/src/lib/uiSystem.test.mjs`

**Interfaces:**
- Produces dans `serviceAccess.ts`:
  - `export const SHARED_SERVICE_SHORT_LABELS` avec noms publics exacts (`gotify: "MiniCloud Notify Gotify"`, `ntfy: "MiniCloud Notify Ntfy"`, etc., et `broker: "MiniCloud Message Broker"` à venir).
  - `export function serviceAccessLabel(serviceId: string): string` retournant `Ouvrir ${nom public}`.
  - `serviceAccessTarget(...)` retourne `label: serviceAccessLabel(id)` pour tout lien/route disponible et un label `... indisponible` en `kind: "none"`.

- [ ] **Step 1: Ajouter les tests de libellés**

Tester exactement : `chat` → `Ouvrir MiniCloud Chat`, `meet` → `Ouvrir MiniCloud Meet`, `drive` → `Ouvrir MiniCloud Drive`, `vpn` → `Ouvrir MiniCloud VPN`, `git` → `Ouvrir MiniCloud Git`, `gotify` → `Ouvrir MiniCloud Notify Gotify`, `ntfy` → `Ouvrir MiniCloud Notify Ntfy`, `dbstudio` → `Ouvrir MiniCloud Database Studio`. Vérifier qu'aucun libellé principal ne contient `(SSO)` ni ne commence par `SSO `.

- [ ] **Step 2: Vérifier l'échec**

Run: `cd portal && node --test src/lib/serviceAccess.test.mjs src/lib/uiSystem.test.mjs`
Expected: FAIL sur les libellés.

- [ ] **Step 3: Implémenter**

Centraliser les noms/libellés dans `serviceAccess.ts`, mettre à jour `serviceAccessTarget` et `ChatServicePanel.svelte` (bouton principal `Ouvrir MiniCloud Chat`, conserver les actions secondaires de copie/gestion). Adapter les tests UI qui assertaient `(SSO)`.

- [ ] **Step 4: Vérifier**

Run: `cd portal && node --test src/lib/serviceAccess.test.mjs src/lib/uiSystem.test.mjs && npm run check && npm run build`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add portal/src/lib/serviceAccess.ts portal/src/lib/serviceAccess.test.mjs portal/src/lib/components/service-detail/ChatServicePanel.svelte portal/src/lib/uiSystem.test.mjs
git commit -m "feat(portal): unify service access button labels"
```

---

### Task 3: Corriger le bouton « Ouvrir MiniCloud Meet »

**Files:**
- Modify: `portal/src/lib/serviceAccess.ts`
- Modify: `portal/src/lib/serviceAccess.test.mjs`
- Modify: `portal/src/lib/uiSystem.test.mjs`

**Interfaces:**
- `serviceAccessTarget({id:"meet", ...}, app)` returns `{ kind: "route", route: "/platform/services?service=meet", label: "Ouvrir MiniCloud Meet" }` (jamais un lien brut vers la racine Meet).

- [ ] **Step 1: Ajouter le test de régression**

Asserter que `serviceAccessTarget({id:"meet", endpoints:["https://meet.example.test"]}, {tenant:{name:"acme"}})` renvoie `kind: "route"`, `route: "/platform/services?service=meet"`, `label: "Ouvrir MiniCloud Meet"` et jamais `https://meet.../` comme bouton principal.

- [ ] **Step 2: Vérifier l'échec**

Run: `cd portal && node --test src/lib/serviceAccess.test.mjs`
Expected: FAIL (renvoie actuellement un lien endpoint).

- [ ] **Step 3: Implémenter la route**

Ajouter le cas `id === "meet"` dans `serviceAccessTarget` avant le fallback endpoint ; conserver l'accès aux liens invité/modérateur dans `MeetServicePanel`. Vérifier que les boutons de `ServiceAccessPanel`, `PlatformServicesScreen` et `PlatformServiceDetailScreen` routent correctement une cible `route`.

- [ ] **Step 4: Vérifier**

Run: `cd portal && node --test src/lib/serviceAccess.test.mjs src/lib/uiSystem.test.mjs && npm run check && npm run build`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add portal/src/lib/serviceAccess.ts portal/src/lib/serviceAccess.test.mjs portal/src/lib/uiSystem.test.mjs
git commit -m "fix(portal): route MiniCloud Meet access to meetings screen"
```

---

### Task 4: Supprimer le doublon « v1 » de `/api/docs`

**Files:**
- Modify: `internal/server/api_docs.go`
- Modify: `internal/server/huma_docs_test.go`

**Interfaces:**
- `/api/docs` rend le sélecteur de version une seule fois ; `/api/docs/versions` reste inchangé.

- [ ] **Step 1: Ajouter le test de non-doublon**

Dans `TestAPIDocsServesSelfHostedSwaggerUIAndVersionSelector`, asserter que le HTML contient exactement une occurrence de `option value="v1"` (ou `>v1</option>`) et que le script `docs.js` n'ajoute pas une seconde option à partir de `data-versions`.

- [ ] **Step 2: Vérifier l'échec**

Run: `go test ./internal/server -run TestAPIDocsServesSelfHostedSwaggerUIAndVersionSelector -v`
Expected: FAIL (deux occurrences).

- [ ] **Step 3: Implémenter**

Soit conserver les `<option>` rendus côté serveur et supprimer la boucle `createElement("option")` dans `apiDocsScript`, soit retirer le rendu serveur et laisser JS générer les options ; choisir une seule source et conserver `data-version`/`data-spec-url`/`data-versions` compatibles avec les tests et le changement de version.

- [ ] **Step 4: Vérifier**

Run: `go test ./internal/server -run 'TestAPIDocs|TestHuma' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/server/api_docs.go internal/server/huma_docs_test.go
git commit -m "fix(api): remove duplicate API version option in docs"
```

---

### Task 5: DNS VPN par défaut et configuration

**Files:**
- Modify: `internal/sharedservices/vpn.go`
- Modify: `internal/sharedservices/vpn_test.go`
- Modify: `internal/sharedservices/env_test.go`
- Modify: `docs/operations/shared-services.md`

**Interfaces:**
- `var DefaultVPNDNS = []string{"1.1.1.3", "1.0.0.3", "94.140.14.15", "94.140.15.16"}`
- `NewVPNAdapter(cfg VPNConfig)` utilise une copie de `DefaultVPNDNS` quand `cfg.DNS` est vide ; `normalizeDNS` accepte les 4 entrées et `buildWireGuardConfig` rend la ligne `DNS = 1.1.1.3, 1.0.0.3, 94.140.14.15, 94.140.15.16`.

- [ ] **Step 1: Ajouter les tests**

Tester `NewVPNAdapter` avec `DNS` vide → la config contient exactement la ligne DNS attendue ; tester `normalizeDNS(DefaultVPNDNS)` et un override explicite ; mettre à jour les tests qui supposaient une config DNS vide (si présents).

- [ ] **Step 2: Vérifier l'échec**

Run: `go test ./internal/sharedservices -run 'VPN|DNS|Env' -v`
Expected: FAIL.

- [ ] **Step 3: Implémenter**

Ajouter `DefaultVPNDNS`, l'utiliser dans `NewVPNAdapter` si `len(cfg.DNS)==0` (copie défensive), mettre à jour la documentation `docs/operations/shared-services.md` (liste exacte + obligation pour les pairs existants de retélécharger leur configuration).

- [ ] **Step 4: Vérifier**

Run: `go test ./internal/sharedservices -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/sharedservices/vpn.go internal/sharedservices/vpn_test.go internal/sharedservices/env_test.go docs/operations/shared-services.md
git commit -m "feat(vpn): use filtering DNS defaults for WireGuard peers"
```

---

### Task 6: Renommage complet MiniCloud Drive `files` → `drive`

**Files:**
- Modify: `portal/src/lib/components/service-detail/DriveServicePanel.svelte`
- Modify: `portal/src/lib/serviceAccess.test.mjs`
- Modify: `internal/server/platform_services_urls_test.go`
- Modify: `docs/reference/services-homelab-inventory.md`
- Modify (homelab repo): `/home/app/github/homelab/platform/main.tf`, `/home/app/github/homelab/platform/outputs.tf`, `/home/app/github/homelab/scripts/e2e-platform.py`

**Interfaces:**
- Aucun host/endpoint/OIDC/DNS/Terraform/texte actif ne doit plus utiliser `files.<domain>` ; l'identifiant public reste `drive` et le host devient `drive.<domain>`.
- Homelab : suppression de l'ancien enregistrement DNS `files`, ajout `drive` ; ressource `storage/drive` nommée `drive` avec `host = "drive.${local.tenant_domain}"`, `drive.name = "drive"` ; redirection OIDC Drive `https://drive.${local.tenant_domain}/api/auth/oidc/callback` ; outputs `drive`, `drive_url` en `drive.<domain>` ; E2E `DRIVE`/`drive` à la place de `FILES`/`files`.

- [ ] **Step 1: Écrire les assertions/tests de renommage**

Dans `platform_services_urls_test.go`, utiliser une ressource `storage/drive` avec host `drive.acme.example.test` et asserter l'endpoint `https://drive.acme.example.test`; dans `serviceAccess.test.mjs`, remplacer les fixtures `files` par `drive` et asserter le host `drive`. Ajouter dans le homelab un test/self-test E2E (ou assertion de chaîne) vérifiant l'absence de `FILES`/`files.<domain>` dans `e2e-platform.py`.

- [ ] **Step 2: Vérifier l'échec / l'état actuel**

Run: `go test ./internal/server -run TestPlatformDedicatedDriveAndGitResourcesProvideEndpoints -v && cd portal && node --test src/lib/serviceAccess.test.mjs`
Expected: révéler les références `files` restantes (ou échouer après ajout des assertions).

- [ ] **Step 3: Implémenter le renommage**

Mettre à jour `DriveServicePanel.svelte` (texte `endpoint drive.*`), les fixtures/tests produit, et les fichiers homelab listés ci-dessus. Ne pas ajouter de redirection `files` → `drive` ni de conservation de volume ; supprimer l'ancien DNS `files` et recréer la ressource `drive` (recréation propre validée). Mettre à jour `docs/reference/services-homelab-inventory.md`.

- [ ] **Step 4: Vérifier**

Run: `go test ./internal/server -run 'TestPlatformDedicatedDriveAndGitResourcesProvideEndpoints|TestPlatformSharedServices' -v && cd portal && node --test src/lib/serviceAccess.test.mjs`
Expected: PASS. Dans le homelab : `python3 scripts/e2e-platform.py --self-test` si disponible et `tofu validate` dans `platform/`/`bootstrap/`.

- [ ] **Step 5: Commit**

```bash
git add portal/src/lib/components/service-detail/DriveServicePanel.svelte portal/src/lib/serviceAccess.test.mjs internal/server/platform_services_urls_test.go docs/reference/services-homelab-inventory.md
git commit -m "refactor(drive): rename MiniCloud Drive endpoints from files to drive"
# homelab repo (separate commit, no push):
# git add platform/main.tf platform/outputs.tf scripts/e2e-platform.py
# git commit -m "refactor(drive): expose MiniCloud Drive on drive.<domain>"
```

---

### Task 7: Service plateforme MiniCloud Message Broker et exposition console Artemis

**Files:**
- Modify: `internal/server/platform_services.go`
- Modify: `internal/server/platform_services_urls_test.go`
- Modify: `internal/server/shared_services_test.go`
- Modify: `internal/sharedservices/adapters.go` (`ServiceBroker = "broker"`)
- Modify: `portal/src/lib/serviceAccess.ts`, `portal/src/lib/serviceAccess.test.mjs`
- Modify: `internal/providers/messaging_artemis_runtime.go`
- Modify: `internal/providers/messaging.go`
- Modify: `internal/providers/catalog.go`
- Modify: `internal/providers/messaging_artemis_tls_test.go`
- Modify: `internal/edge/desired.go`, `internal/edge/desired_test.go` si le routage console exige une route dédiée.

**Interfaces:**
- `platformServices()` expose `{ID:"broker", Name:"MiniCloud Message Broker", Category:"Communication", Description:"...", Scope:"platform", Shared:true, AlwaysOn:false, Capabilities:["broker","mqtt5","amqp","web-console"], Endpoints:["https://broker.{tenantUid}.{internalDomain}"]}`.
- `platformSharedURLServiceIDs` inclut `broker`; `SHARED_SERVICE_ORDER` inclut `broker`; libellé bouton `Ouvrir MiniCloud Message Broker`.
- `resolvedPlatformServices` résout `broker` uniquement si une ressource `messaging/broker` existe dans le tenant ; endpoint public `https://broker.<host-public>` (ou `https://broker.<tenantUid>.<internalDomain>` fallback) ; sans ressource broker -> endpoint non résolu/indisponible (`available:false` ou cible `kind:"none"`).
- Le provider `messaging/broker` expose le port console Artemis 8161 et met à jour `consoleUrl`/`consolePort` dans outputs sans exposer de secret ; l'edge/ingress route `broker.<domain>` vers ce port avec TLS ; aucun bind public direct sans TLS.

- [ ] **Step 1: Ajouter les tests service/console**

Tests serveur : `GET /api/v1/platform/services` contient `broker` nommé `MiniCloud Message Broker` ; avec une ressource `messaging/broker`, endpoint résolu `https://broker...` source `resource` ; sans ressource, indisponible/non résolu. Tests provider/runtime : le spec broker inclut le port console (container 8161) et `consoleUrl`; test edge/desired qu'une route console est générée vers le port management/console avec TLS. Test portail : `serviceAccessTarget({id:"broker"})` → label `Ouvrir MiniCloud Message Broker`, lien endpoint, `kind:"none"` si aucun endpoint résolu.

- [ ] **Step 2: Vérifier l'échec**

Run: `go test ./internal/server ./internal/providers ./internal/edge -run 'PlatformService|MessageBroker|BrokerConsole|Console' -v && cd portal && node --test src/lib/serviceAccess.test.mjs`
Expected: FAIL.

- [ ] **Step 3: Implémenter**

Ajouter le service broker et sa résolution resource-backed ; ajouter le port console et les outputs/provider/edge ; vérifier qu'aucun secret n'est ajouté aux outputs ou logs. Ajouter l'ordre/label/lien portail. Adapter les tests existants qui énumèrent les services (plateforme partagée / accès).

- [ ] **Step 4: Vérifier**

Run: `go test ./internal/server ./internal/providers ./internal/edge ./internal/sharedservices -v && cd portal && node --test src/lib/serviceAccess.test.mjs src/lib/uiSystem.test.mjs && npm run check && npm run build`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/server internal/sharedservices/adapters.go internal/providers internal/edge portal/src/lib/serviceAccess.ts portal/src/lib/serviceAccess.test.mjs
git commit -m "feat(messaging): expose MiniCloud Message Broker service and Artemis console"
```

---

### Task 8: Comptes Artemis par utilisateur, révélation et rotation

**Files:**
- Create: `internal/sharedservices/broker.go`
- Create: `internal/sharedservices/broker_test.go`
- Modify: `internal/sharedservices/runtime.go` (`RuntimeConfig`/env wiring)
- Modify: `internal/domain/model.go` (`DefaultSharedServiceIDs` add `broker`)
- Modify: `internal/rbac/rbac.go` (action/role `shared/broker/use` ou `shared/messaging/use`)
- Modify: `internal/server/shared_access.go`
- Modify: `internal/server/shared_service_accounts.go`
- Modify: `internal/server/server.go` (routes `GET/POST /api/v1/tenants/{tenant}/shared-services/broker/credentials|application-password` ou réutiliser le mécanisme `application-password` + `me`/reveal selon le modèle Chat/Meet)
- Modify: `internal/providers/messaging.go` / `messaging_artemis.go` (interface admin comptes console, création/mise à jour/suppression/réinitialisation mot de passe)
- Modify: `internal/bootstrap/shared_vpn.go` / `bootstrap.go` (wiring adapter broker vers la ressource `messaging/broker`)
- Modify: `internal/server/shared_services_test.go` / create `broker_accounts_test.go`
- Modify: `portal/src/lib/components/service-detail/` (panneau Message Broker) + `Portal.svelte` actions + tests portail.

**Interfaces:**
- `const ServiceBroker = "broker"` ; `BrokerConfig` accepte un `BrokerAccountBackend` (implémenté via `resources.Service`/provider messaging ou façade serveur) avec :
  - `EnsureAccount(ctx, tenantUID, principalUID, username, password string) error`
  - `DisableAccount(ctx, tenantUID, principalUID string) error`
  - `DeleteAccount(ctx, tenantUID, principalUID string) error`
  - `ResetPassword(ctx, tenantUID, principalUID, password string) error`
- `BrokerAdapter` implémente `sharedservices.Adapter` et `ServiceID() == ServiceBroker` ; `Ensure` provisionne un compte Artemis console par utilisateur actif (nom d'utilisateur déterministe, jamais de secret dans les logs), `Disable/Delete` le désactive/supprime, `Update` synchronise.
- Le mot de passe console est généré par le contrôleur, chiffré dans KeyVault (secret par utilisateur/tenant), affiché uniquement via un endpoint de révélation autorisé (`SecretReveal` côté portail) et rotatable par action portail (`POST .../shared-services/broker/application-password` ou route dédiée) ; aucun mot de passe dans les réponses de liste.
- Sans ressource `messaging/broker` dans le tenant, aucune création de compte et l'accès portail renvoie un état indisponible clair.

- [ ] **Step 1: Écrire les tests**

Tester : création d'un compte broker pour un utilisateur actif (backend fake appelé, mot de passe non loggé/non listé), désactivation/suppression sur cycle de vie utilisateur, rotation mot de passe (ancien invalidé, nouveau révélé une seule fois via endpoint autorisé), tenant sans broker → refus/indisponible, RBAC `shared/.../use`, et absence de secret dans audit/listes/erreurs. Tests portail : panneau Message Broker affiche le bouton `Ouvrir MiniCloud Message Broker`, permet révéler/masquer et rotation avec `SecretReveal`.

- [ ] **Step 2: Vérifier l'échec**

Run: `go test ./internal/sharedservices ./internal/server ./internal/providers ./internal/domain ./internal/rbac -run 'Broker|SharedAccount|MessageBroker' -v && cd portal && node --test src/lib/*.test.mjs`
Expected: FAIL.

- [ ] **Step 3: Implémenter**

Ajouter l'adaptateur/backend broker, le provider admin comptes, le câblage bootstrap/runtime, le RBAC/access, les routes de révélation/rotation, les tests et le panneau portail. Utiliser les primitives existantes de secrets/credentials et suivre le modèle Chat/Meet (backfill/lifecycle/resync). Ne jamais exposer le mot de passe dans un GET de liste.

- [ ] **Step 4: Vérifier**

Run: `go test ./internal/sharedservices ./internal/server ./internal/providers ./internal/bootstrap ./internal/domain ./internal/rbac -v && cd portal && npm test && npm run check && npm run build`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/sharedservices internal/server internal/providers internal/bootstrap internal/domain internal/rbac portal/src
git commit -m "feat(messaging): provision per-user Artemis console accounts with reveal and rotation"
```

---

### Task 9: Homelab Message Broker, DNS/edge et E2E

**Files (homelab repo):**
- Modify: `/home/app/github/homelab/platform/main.tf` (resource broker : `consoleHost`/endpoint `broker.<domain>`, éventuelle configuration edge/TLS, DNS record `broker`, OIDC si nécessaire)
- Modify: `/home/app/github/homelab/platform/outputs.tf` (output broker URL)
- Modify: `/home/app/github/homelab/scripts/e2e-platform.py` (checks : service platform broker présent, bouton/endpoint broker, console accessible en TLS, création/révocation compte Artemis, absence de secrets logs, DNS VPN mise à jour, Drive `drive.<domain>`, bouton Meet, doc API non doublon si testable)
- Modify: `docs/reference/services-homelab-inventory.md` (si partagé avec le produit, sinon docs produit)
- Modify (ops locale) `/home/app/.config/minicloud/minicloudd.env` : `MINICLOUD_VPN_DNS=1.1.1.3,1.0.0.3,94.140.14.15,94.140.15.16` (ou variable équivalente) — ne pas committer.

**Interfaces:**
- La ressource `messaging/broker` du homelab expose la console sur `broker.<domain>` et l'E2E vérifie le parcours sans secret en clair.

- [ ] **Step 1: Ajouter les assertions E2E**

Ajouter des checks homelab : `platform.services` contient `broker` nommé `MiniCloud Message Broker`; endpoint résolu `https://broker.<domain>`; accès console HTTP/TLS répond sans 5xx; compte broker révélé/roté (valeur synthétique/nettoyée) sans fuite dans logs/audit; Drive accessible sur `drive.<domain>` et absent de `files.<domain>`; VPN DNS reflété dans la config peer si exposé; bouton Meet ciblé écran réunions.

- [ ] **Step 2: Mettre à jour la config homelab**

Modifier `main.tf`/`outputs.tf` pour le broker (console host/DNS/edge) et vérifier `tofu validate`/format. Mettre à jour `e2e-platform.py` et la doc inventaire. Mettre à jour l'env local VPN DNS.

- [ ] **Step 3: Vérifier statiquement**

Run: `cd /home/app/github/homelab && python3 scripts/e2e-platform.py --self-test` (si supporté) et `tofu validate` dans `platform/` et `bootstrap/`.
Expected: PASS (les checks live seront exécutés après release/déploiement).

- [ ] **Step 4: Commit homelab séparé (sans push)**

```bash
# dans /home/app/github/homelab
git add platform/main.tf platform/outputs.tf scripts/e2e-platform.py
git commit -m "feat(broker): expose MiniCloud Message Broker and verify follow-up UX"
```

---

### Task 10: Documentation, schémas, OpenAPI et MkDocs

**Files:**
- Modify: `docs/operations/shared-services.md`, `docs/architecture.md`, `docs/architecture-msi.md` (si identités/console), `docs/administration.md`, `docs/reference/services-homelab-inventory.md`, `docs/guide-produit-homelab.md`, `docs/compatibility/cloud-sdk-matrix.md`, `docs/compatibility/msal-cloud-identity.md`, `docs/README.md`
- Modify: `mkdocs.yml` (nav si nouvelle page)
- Modify: diagrammes SVG/Mermaid concernés dans `docs/assets/diagrams/` et docs architecture
- Vérifier/générer OpenAPI via les types Go (`/api/v1/openapi.json`/`.yaml` + tests Huma)

**Interfaces:**
- Documentation couvre : thème clair, boutons, Meet, Drive `drive.*`, VPN DNS exacts, `/api/docs`, Message Broker/Artemis + comptes par utilisateur, absence de QR/Tink.
- Les références `files.<domain>` sont remplacées par `drive.<domain>` (sans conserver d'ancien alias actif) ; les schémas OpenAPI reflètent les nouveaux endpoints/champs sans casser les schémas existants.

- [ ] **Step 1: Mettre à jour les textes/schémas/docs**

Remplacer les références obsolètes, ajouter sections/commandes/URLs et mettre à jour les diagrammes. Ajouter/adapter un test de doc (si existant) vérifiant Drive `drive.*`, absence de `files.*` dans les pages d'exploitation, et présence des nouvelles notions.

- [ ] **Step 2: Vérifier OpenAPI et MkDocs**

Run: `go test ./internal/server -run 'TestHuma|TestOpenAPI|TestCompatibility' -v && mkdocs build --strict`
Expected: PASS.

- [ ] **Step 3: Commit**

```bash
git add docs mkdocs.yml
git commit -m "docs: document follow-up UX, drive rename and Message Broker"
```

---

### Task 11: Captures d'écran, thème clair et vérification visuelle

**Files:**
- Modify/Créer: `docs/screenshots/*.png` (captures impactées + nouvelles : thème clair/sombre, Drive `drive.*`, Message Broker, doc API corrigée, boutons/services)
- Modify: `docs/guide-produit-homelab.md` / `docs/examples/homelab.md` si références de captures changent

**Interfaces:**
- Les captures sont générées dans un environnement sans données personnelles/secrets, avec des données synthétiques ; les captures inchangées sont conservées.

- [ ] **Step 1: Démarrer le portail local / environnement de capture**

Utiliser le build portail et les données de démonstration/seed appropriées ; ne capturer aucun secret réel.

- [ ] **Step 2: Capturer les écrans impactés dans les deux thèmes**

Capturer au minimum : accueil/overview (sombre + clair), services plateforme (dont boutons `Ouvrir MiniCloud ...` et Message Broker), Chat/Meet/Drive, doc API corrigée, écran réglages/activité si impacté. Vérifier visuellement le rendu mobile et l'absence d'erreurs console.

- [ ] **Step 3: Vérifier les références et le build docs**

Run: `mkdocs build --strict` et vérifier que chaque nouvelle image est référencée dans la doc.
Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add docs/screenshots docs/guide-produit-homelab.md docs/examples/homelab.md
git commit -m "docs(screenshots): refresh impacted screenshots and add theme/broker captures"
```

---

### Task 12: Validation finale, graphe et préparation release/E2E

**Files:**
- Modify: `graphify-out/*` (généré)
- Vérifier: `scripts/e2e-platform.py` (homelab), docs/captures, build/portal.

**Interfaces:**
- Aucun changement fonctionnel ; validation complète avant merge/release.

- [ ] **Step 1: Lancer la CI complète**

Run: `./scripts/ci_local.sh`
Expected: exit 0 (Go test/vet, provider-opentofu, portail npm test/check/build, scan anti-secrets, hooks, tofu fmt).

- [ ] **Step 2: Lancer les builds/docs et graphe**

Run: `cd portal && npm test && npm run check && npm run build && cd .. && mkdocs build --strict && graphify update .`
Expected: PASS sans erreur, aucune fuite de secret.

- [ ] **Step 3: Vérifier les chaînes interdites/renommages**

Run: `grep -R "files\.\\|Ouvrir .*SSO\\|SSO Gotify\\|SSO ntfy" -n portal/src internal docs` (adapter les faux positifs légitimes) et vérifier qu'aucun secret/donnée de test non synthétique n'est présent.
Expected: seules les références historiques explicitement conservées dans les plans/specs ou tests de compatibilité justifiée restent.

- [ ] **Step 4: Commit final**

```bash
git add graphify-out
git commit -m "chore(graph): update knowledge graph for follow-up delivery"
```

---

## Validation live après release/déploiement

Après merge/release et déploiement homelab :
- exécuter `python3 /home/app/github/homelab/scripts/e2e-platform.py` ;
- vérifier en navigateur : thème clair/sombre/auto sans flash, boutons uniformisés, bouton Meet ouvrant l'écran des réunions, Drive sur `drive.<domain>` sans `files`, `/api/docs` avec un seul `v1`, console MiniCloud Message Broker accessible et compte Artemis révélé/roté, VPN DNS dans une nouvelle config peer ;
- vérifier l'absence de secret dans logs/audit et nettoyer les artefacts de test.
