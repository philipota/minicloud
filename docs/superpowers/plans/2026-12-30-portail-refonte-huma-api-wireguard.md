# Refonte du portail, Huma/OpenAPI et WireGuard — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Réorganiser le portail MiniCloud en 5 sections claires et responsives, migrer la surface `/api/v1` vers Huma v2 pour générer OpenAPI 3.1 et la documentation `/api/docs` depuis les types Go, et rendre le fichier WireGuard importable sur Fedora/GNOME.

**Architecture:** Le backend reste en `net/http` ; une instance Huma v2 avec l'adaptateur `humago` est montée sur le `http.ServeMux` existant et remplace progressivement le registre maison `routeMux`/`openAPIPaths`. Le portail reste en Svelte 5/SvelteKit avec son système de tokens CSS, réorganisé en 5 sections, onglets contextuels et une fiche service dédiée.

**Tech Stack:** Go 1.27, `net/http`, `github.com/danielgtaylor/huma/v2` + `humago`, Swagger UI auto-hébergé, Svelte 5/SvelteKit 3, CSS tokens, Node 22.

**Spec:** `docs/superpowers/specs/2026-12-30-portail-refonte-huma-api-design.md`

## Global Constraints

- Backend : Huma v2 (`github.com/danielgtaylor/huma/v2`) + adaptateur `humago` uniquement ; **pas de Gin, Chi ou Echo**.
- OpenAPI 3.1 et JSON Schemas générés depuis les routes/opérations et types Go ; **aucune annotation Swagger, aucun YAML/JSON OpenAPI maintenu à la main**.
- Toutes les routes `/api/v1` apparaissent dans l'OpenAPI, y compris les exports Terraform `text/plain`.
- Les contrats fixes sont typés ; les champs réellement libres (`json.RawMessage`, `map[string]any`, `spec`/`outputs`, payloads credentials/coffre) ont un schéma générique honnête, sans invention ni réécriture métier.
- Compatibilité wire obligatoire : chemins, méthodes, codes HTTP, formes JSON, enveloppe d'erreur `{"error":{"code","message","fields","requestId"}}`, ETag/If-Match, auth Bearer/cookie et CSRF inchangés.
- `/api/docs` est une page séparée sur le même domaine, publique, avec sélecteur de version (`v1` seulement aujourd'hui), Sans CDN externe, compatible CSP `script-src 'self'`.
- Portail : conserver le thème sombre et les tokens CSS existants (pas de migration Tailwind dans cette passe), Svelte 5 runes, 5 sections principales, responsive 375 px, accessibilité clavier/focus.
- Ne pas committer `.env`, `terraform.tfvars`, `AGENTS.md`, `.opencode/agents/`, les secrets, ni les fichiers d'outillage agent installés localement.
- Conserver et intégrer les modifications non commitées en cours (télémétrie VPN, `ServiceAccessPanel`, nom WireGuard) sans les écraser.

## Review Focus

1. **Compatibilité API** : une route migrée doit garder exactement son statut, son JSON, son enveloppe d'erreur, sa validation stricte et son CSRF ; un client existant ne doit pas voir de régression.
2. **Routes catch-all et alias** : les motifs `{rest...}`, `{path...}`, KeyVault, stockage blob, messaging, DNS et gateways doivent continuer à matcher toutes les méthodes et URLs.
3. **Exports non-JSON** : les exports Terraform doivent garder `text/plain`, `Content-Disposition` et leurs paramètres dans l'OpenAPI.
4. **Mobile/accessibilité portail** : aucun débordement horizontal à 375 px, actions accessibles, onglets et tiroirs utilisables au clavier.
5. **WireGuard Fedora** : le nom téléchargé doit rester un nom d'interface valide (`<= 15` caractères avant `.conf`) et l'import `nmcli` doit réussir ; le suffixe navigateur `(1)` doit être signalé dans l'aide.

---

### Task 0: Débloquer les commits sans affaiblir le scan secrets

**Files:**
- Modify: `scripts/scan-secrets.sh`
- Modify: `docs/usage.md` (si la règle d'exclusion est documentée)

**Interfaces:**
- Produces: `scan-secrets.sh` ignore les dossiers d'outillage agent non-produit `.agents/` et `.opencode/skills/` (exemples de skills), tout en continuant à scanner le code produit, les configs, les scripts, `docs/` restant déjà exclu par la règle existante.

- [ ] **Step 1: Vérifier le faux positif actuel**

Run: `./scripts/scan-secrets.sh .`
Expected: FAIL avec des faux positifs dans `.opencode/skills/impeccable/scripts/live-browser.js` et `.agents/skills/svelte-*` ; aucun fichier produit concerné.

- [ ] **Step 2: Ajouter les exclusions ciblées**

Dans `EXCLUDES` de `scripts/scan-secrets.sh`, ajouter `--exclude-dir=.agents` et `--exclude-dir=.opencode`. Ne pas exclure `portal/`, `internal/`, `cmd/`, `provider-opentofu/`, `scripts/` ni `examples/`.

- [ ] **Step 3: Vérifier et committer**

Run: `./scripts/scan-secrets.sh .`
Expected: `Scan anti-secrets: OK`.
```bash
git add scripts/scan-secrets.sh
git commit -m "chore(security): exclure les exemples d'outils agent du scan secrets"
```

---

### Task 1: Correctif WireGuard importable et aide Fedora

**Files:**
- Modify: `portal/src/lib/wireguard.ts`
- Modify: `portal/src/lib/wireguard.test.mjs`
- Modify: `portal/src/lib/screens/VpnScreen.svelte`
- Modify: `portal/src/lib/screens/PlatformServicesScreen.svelte` (jusqu'au découpage Task 16)

**Interfaces:**
- Consumes: `wireGuardConfigFilename(peer, tenantName)`, `validateWireGuardConfig(raw)`.
- Produces: nom `mc-<8 hex>.conf` déterministe et texte d'aide d'import partagé dans les vues VPN.

- [ ] **Step 1: Écrire le test de nom importable**

Dans `portal/src/lib/wireguard.test.mjs`, remplacer/ajouter :

```js
test("WireGuard filename is a NetworkManager-compatible interface name", () => {
  const name = wireGuardConfigFilename({ id: "peer-1", name: "Mon tél. / perso" }, "homelab");
  assert.equal(name, wireGuardConfigFilename({ id: "peer-1", name: "Mon tél. / perso" }, "homelab"));
  assert.match(name, /^mc-[0-9a-f]{8}\.conf$/);
  assert.ok(name.length - ".conf".length <= 15);
  assert.notEqual(name, wireGuardConfigFilename({ id: "peer-2" }, "homelab"));
});
```

- [ ] **Step 2: Lancer le test pour vérifier l'état**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test`
Expected: PASS si le correctif déjà présent dans l'arbre est conservé ; sinon FAIL sur le nom long.

- [ ] **Step 3: Vérifier/implémenter `wireGuardConfigFilename`**

Dans `portal/src/lib/wireguard.ts`, conserver le hash FNV-1a sur `tenant + "\0" + peer.id` et retourner `mc-${hash.toString(16).padStart(8, "0")}.conf`. Ne jamais réintroduire le nom lisible long.

- [ ] **Step 4: Ajouter l'aide d'import dans les vues VPN**

Dans le panneau de configuration WireGuard, afficher :

> Fedora/GNOME : Paramètres → Réseau → VPN → Importer depuis un fichier, ou `sudo nmcli connection import type wireguard file ~/Downloads/mc-xxxxxxxx.conf`. Le nom doit rester court avant `.conf` ; si le navigateur ajoute `(1)`, renommez le fichier.

- [ ] **Step 5: Vérifier et committer**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test && npm run check && npm run build`
Expected: 0 échec, 0 erreur.
```bash
git add portal/src/lib/wireguard.ts portal/src/lib/wireguard.test.mjs portal/src/lib/screens/VpnScreen.svelte portal/src/lib/screens/PlatformServicesScreen.svelte
git commit -m "fix(vpn): nom WireGuard importable par NetworkManager"
```

---

### Task 2: Socle Huma et pont de migration OpenAPI

**Files:**
- Modify: `go.mod`, `go.sum`
- Modify: `internal/server/server.go`
- Create: `internal/server/huma_api.go`
- Create: `internal/server/huma_auth.go`
- Create: `internal/server/huma_errors.go`
- Create: `internal/server/huma_versions.go`
- Create: `internal/server/huma_foundation_test.go`

**Interfaces:**
- Produces: `type apiVersionSpec struct { Version, OpenAPIPath string }`, `var supportedAPIVersions = []apiVersionSpec{{Version: "v1", OpenAPIPath: "/api/v1/openapi"}}`, `func (s *Server) initHumaAPIs()`, `func (s *Server) humaV1() huma.API`, `func registerHumaOperation[I, O any](api huma.API, op huma.Operation, handler func(context.Context, *I) (*O, error))`, `func (s *Server) principalFromContext(ctx context.Context) (auth.Principal, bool)`.
- Consumes: `s.mux` (`*routeMux` temporaire), `s.auth`/`s.principal`, `internal/version.Version`.

- [ ] **Step 1: Ajouter Huma et écrire les tests de fondation**

Ajouter `github.com/danielgtaylor/huma/v2@v2.41.0` (et `go mod tidy`) puis les tests dans `internal/server/huma_foundation_test.go` :
- `TestHumaOpenAPIExposesV1VersionAndSecurityScheme` : `GET /api/v1/openapi.json` contient `openapi: "3.1.0"`, `info.version == version.Version`, `components.securitySchemes.bearerAuth` et `cookieAuth`.
- `TestHumaErrorEnvelopePreserved` : une requête non authentifiée sur une route Huma renvoie l'enveloppe `{"error":{"code":"unauthenticated","message":"authentification requise",...}}`.
- `TestHumaAuthMiddlewareSupportsBearerAndCookieCSRF` : Bearer accepté ; mutation cookie sans `X-CSRF-Token` -> 403 `csrf_failed`.

- [ ] **Step 2: Lancer les tests pour vérifier l'échec**

Run: `go test ./internal/server -run 'TestHuma' -count=1`
Expected: FAIL (fonctions/types inexistants).

- [ ] **Step 3: Créer `huma_versions.go` et `huma_api.go`**

Configurer `huma.DefaultConfig("MiniCloud API", version.Version)` avec `OpenAPIPath: "/api/v1/openapi"` (activé en fin de migration ; pont temporaire via `handleOpenAPI`), `DocsPath: ""`, `SchemasPath: "/api/v1/schemas"`, schémas `bearerAuth` (`http`/`bearer`) et `cookieAuth` (`apiKey`/cookie `minicloud_session`), et `humago.New(s.mux.ServeMux, cfg)`. Utiliser `huma.Register` uniquement via `registerHumaOperation` qui ajoute la sécurité/sécurité conditionnelle. Aucune annotation.

- [ ] **Step 4: Créer `huma_auth.go` et `huma_errors.go`**

Extraire `func (s *Server) authenticateRequest(r *http.Request) (auth.Principal, error)` depuis `s.auth` et l'utiliser dans un middleware Huma `s.humaAuthMiddleware(ctx huma.Context, next func(huma.Context))` qui injecte le principal avec `huma.WithValue(ctx, principalKey, p)`. Le middleware refuse les mutations cookie sans CSRF comme `s.auth`. Pour les erreurs, installer un `huma.Transformer` qui convertit `*huma.ErrorModel` en enveloppe `apiErrorEnvelope` avec `code` dérivé du statut et `fields` depuis les détails Huma, en conservant `requestId` du header/contexte.

- [ ] **Step 5: Brancher le pont temporaire**

Dans `handleOpenAPI`, fusionner `s.humaV1().OpenAPI()` avec `s.openAPIPaths()` (legacy `routeMux`) afin que les tests existants passent pendant la migration. Ne pas encore supprimer `routeMux` ni `extra`.

- [ ] **Step 6: Vérifier et committer**

Run: `go test ./internal/server -run 'TestHuma|TestOpenAPIMethodsReflectRegisteredRoutes' -count=1 && go vet ./internal/server`
Expected: PASS.
```bash
git add go.mod go.sum internal/server/server.go internal/server/huma_*.go internal/server/huma_foundation_test.go
git commit -m "feat(api): socle Huma v2 et pont OpenAPI"
```

---

### Task 3: Page `/api/docs` auto-hébergée et sélecteur de version

**Files:**
- Create: `internal/server/api_docs.go`
- Create: `internal/server/swaggerui/embed.go`
- Create: `internal/server/swaggerui/swagger-ui.css`, `swagger-ui-bundle.js` (vendorisés depuis `swagger-ui-dist@5.34.0`, licence incluse)
- Create: `internal/server/api_docs_test.go`
- Modify: `internal/server/server.go` (routes `/api/docs`, `/api/docs/v1`, assets)

**Interfaces:**
- Produces: `func (s *Server) handleAPIDocs(w http.ResponseWriter, r *http.Request)`, `func (s *Server) handleAPIDocsVersions(w http.ResponseWriter, r *http.Request)` ; versions lues depuis `supportedAPIVersions`.
- Consumes: `s.humaV1().OpenAPI()`, `apiVersionSpec`.

- [ ] **Step 1: Écrire les tests**

`TestAPIDocsServesSelfHostedSwaggerUI` : `GET /api/docs` -> 200 HTML avec `swagger-ui-bundle.js` servi localement, aucun `https://unpkg.com`, aucun script externe, CSP `script-src 'self'`.
`TestAPIDocsVersionSelectorListsV1Only` : `GET /api/docs/versions` -> `{"items":[{"version":"v1","url":"/api/v1/openapi.json"}]}`.
`TestAPIDocsTryItOutUsesBearerAndCSRFNote` : HTML/config contient `persistAuthorization`, `tryItOutEnabled` et la mention `X-CSRF-Token`.

- [ ] **Step 2: Vérifier l'échec**

Run: `go test ./internal/server -run 'TestAPIDocs' -count=1`
Expected: FAIL (404 / handler absent).

- [ ] **Step 3: Implémenter la page et les assets embarqués**

Vendoriser `swagger-ui-dist@5.34.0` (`npm pack swagger-ui-dist@5.34.0`, copier `swagger-ui.css`, `swagger-ui-bundle.js` et `LICENSE`) dans `internal/server/swaggerui/`, puis servir `/api/docs` avec un HTML Swagger UI local, un sélecteur alimenté par `/api/docs/versions`, l'URL de spec par défaut `/api/v1/openapi.json`, `persistAuthorization: true`, `tryItOutEnabled: true`. Servir les assets sous `/api/docs/assets/*` avec `Cache-Control` immutable. Ne pas utiliser le renderer Huma par défaut (CDN unpkg).

- [ ] **Step 4: Brancher les routes avant `GET /`**

Dans `routes()` enregistrer `GET /api/docs`, `GET /api/docs/versions`, `GET /api/docs/assets/{file}`. Vérifier que `/api/docs` reste accessible sans authentification et que `handlePortal` ne l'intercepte pas.

- [ ] **Step 5: Vérifier et committer**

Run: `go test ./internal/server -run 'TestAPIDocs|TestSecurity' -count=1`
Expected: PASS.
```bash
git add internal/server/api_docs.go internal/server/api_docs_test.go internal/server/swaggerui internal/server/server.go
git commit -m "feat(api): documentation Swagger UI auto-hébergée par version"
```

---

### Task 4: Migration Huma — auth, compte, MFA, settings, santé, PKI

**Files:**
- Modify: `internal/server/server.go`, `internal/server/handlers.go`, `internal/server/account_handlers.go`, `internal/server/mfa_handlers.go`, `internal/server/health_metrics.go`, `internal/server/pki_status.go`
- Create: `internal/server/huma_auth_handlers.go` (types Input/Output et enregistrements)
- Modify/Create tests: `internal/server/huma_auth_handlers_test.go`, `internal/server/server_test.go`

**Interfaces:**
- Produces: types `loginInput/Output`, `meOutput`, `meSecurityOutput`, `passwordChangeInput`, `passkey*`, `mfa*`, `settings*`, `healthOutput`, `pkiStatusOutput` ; opérations Huma enregistrées via `registerHumaOperation`.
- Consumes: Task 2 `humaV1`, auth middleware, `registerHumaOperation`.

- [ ] **Step 1: Écrire les tests de contrat**

`TestHumaAuthAndAccountRoutesDocumentedAndCompatible` vérifie : `/api/v1/auth/token`, `/api/v1/setup`, `/api/v1/me`, `/api/v1/me/security`, `/api/v1/me/password`, `/api/v1/me/passkeys*`, `/api/v1/me/mfa*`, `/api/v1/settings*`, `/api/v1/health`, `/api/v1/pki/status` présents dans `/api/v1/openapi.json` avec méthodes et schémas ; les réponses JSON et l'enveloppe d'erreur restent identiques.

- [ ] **Step 2: Vérifier l'échec du test**

Run: `go test ./internal/server -run TestHumaAuthAndAccountRoutesDocumentedAndCompatible -count=1`
Expected: FAIL (routes encore legacy/pas de schémas).

- [ ] **Step 3: Migrer les handlers et retirer les anciennes inscriptions**

Convertir les handlers en opérations Huma en gardant la logique métier ; remplacer dans `s.routes()` les `s.mux.HandleFunc(... s.auth(...))` par `registerHumaOperation(...)` et les routes publiques par l'enregistrement public. Utiliser `huma.WithValue` pour le principal et les helpers d'erreur pour `writeErr`.

- [ ] **Step 4: Tester et committer**

Run: `go test ./internal/server -run 'TestHumaAuthAndAccount|TestAccount|TestMFA|TestSettings|TestHealth|TestPKI' -count=1`
Expected: PASS.
```bash
git add internal/server/server.go internal/server/handlers.go internal/server/account_handlers.go internal/server/mfa_handlers.go internal/server/health_metrics.go internal/server/pki_status.go internal/server/huma_auth_handlers*.go internal/server/*_test.go
git commit -m "refactor(api): migrer auth, compte et santé vers Huma"
```

---

### Task 5: Migration Huma — organisation, identité, applications, rôles, identités managées

**Files:**
- Modify: `internal/server/server.go`, `internal/server/subscription_handlers.go`, `internal/server/directory_handlers.go`, `internal/server/identity_handlers.go`, `internal/server/app_role_handlers.go`, `internal/server/group_role_handlers.go`, `internal/server/managed_identity_handlers.go`
- Create: `internal/server/huma_org_identity_handlers.go`, `internal/server/huma_org_identity_handlers_test.go`

**Interfaces:**
- Produces: Input/Output typés pour tenants/subscriptions/projects/resourceGroups, directory users, principals, managed/userAssignedIdentities, applications/roles/roleMappings, groups/members, roles/roleAssignments, servicePrincipals.

- [ ] **Step 1: Écrire les tests de contrat**

`TestHumaOrgIdentityRoutesDocumentedAndCompatible` vérifie toutes les routes `/api/v1/tenants/{tenant}/...` de ces domaines dans l'OpenAPI, les codes 201/204/409 et les schémas ; conserver les tests existants `directory_test.go`, `oauth_flow_test.go`, `app_roles_test.go`, `group_role_test.go`, `managed_identity_ext_test.go`.

- [ ] **Step 2: Vérifier l'échec**

Run: `go test ./internal/server -run TestHumaOrgIdentityRoutesDocumentedAndCompatible -count=1`
Expected: FAIL.

- [ ] **Step 3: Migrer les routes**

Retirer les inscriptions `s.mux.HandleFunc` correspondantes dans `s.routes()`, définir les types Go (`json` tags identiques aux champs existants), et enregistrer les opérations Huma avec sécurité auth/cookie. Conserver les noms de champs, scopes et validations `domain.ValidName` etc.

- [ ] **Step 4: Tester et committer**

Run: `go test ./internal/server -run 'TestHumaOrgIdentity|TestDirectory|TestOAuth|TestAppRoles|TestGroupRole|TestManagedIdentity|TestTenant' -count=1`
Expected: PASS.
```bash
git add internal/server/server.go internal/server/subscription_handlers.go internal/server/directory_handlers.go internal/server/identity_handlers.go internal/server/app_role_handlers.go internal/server/group_role_handlers.go internal/server/managed_identity_handlers.go internal/server/huma_org_identity_handlers*.go internal/server/*_test.go
git commit -m "refactor(api): migrer organisation et identité vers Huma"
```

---

### Task 6: Migration Huma — ressources, architecture, Terraform, locks, actions, secrets, credentials, Notify

**Files:**
- Modify: `internal/server/server.go`, `internal/server/handlers.go`, `internal/server/architecture_handlers.go`, `internal/server/credentials_handlers.go`, `internal/server/notify_handlers.go`, `internal/server/blob_handlers.go` (uniquement ce qui concerne les routes ressources)
- Create: `internal/server/huma_resource_handlers.go`, `internal/server/huma_resource_handlers_test.go`

**Interfaces:**
- Produces: types Input/Output pour catalog/services/catalog type, resources, architecture, Terraform, locks, actions/backups/secrets/credentials, notify messages, identity de ressource.
- Produces: format Huma `text/plain` pour les exports Terraform avec header `Content-Disposition`.

- [ ] **Step 1: Écrire les tests**

`TestHumaResourceRoutesDocumentedAndCompatible` couvre les routes ressources et `TestHumaTerraformExportKeepsContentTypeAndDisposition` vérifie 200, `Content-Type: text/plain`, `Content-Disposition` et paramètres documentés. `TestHumaJSONRawMessageFieldsUseGenericSchema` vérifie que `spec`/`outputs` restent `type: object` / schéma générique sans champs inventés.

- [ ] **Step 2: Vérifier l'échec**

Run: `go test ./internal/server -run 'TestHumaResource|TestHumaTerraform' -count=1`
Expected: FAIL.

- [ ] **Step 3: Migrer les handlers**

Déplacer les handlers de ressources/credentials/notify vers des opérations Huma typées ; configurer un format Huma `text/plain` (ou `huma.StreamResponse`/`Body []byte` avec header de sortie) pour les quatre exports Terraform. Conserver l'enveloppe d'erreur, `If-Match`, LRO 202 et les formes de `outputs`/`secretRefs`.

- [ ] **Step 4: Tester et committer**

Run: `go test ./internal/server -run 'TestHumaResource|TestHumaTerraform|TestResource|TestArchitecture|TestCredential|TestNotify' -count=1`
Expected: PASS.
```bash
git add internal/server/server.go internal/server/handlers.go internal/server/architecture_handlers.go internal/server/credentials_handlers.go internal/server/notify_handlers.go internal/server/huma_resource_handlers*.go internal/server/*_test.go
git commit -m "refactor(api): migrer ressources et exports Terraform vers Huma"
```

---

### Task 7: Migration Huma — services partagés, VPN, Meet, Chat, DB Studio, jobs

**Files:**
- Modify: `internal/server/server.go`, `internal/server/shared_services_admin.go`, `internal/server/shared_vpn.go`, `internal/server/shared_meet.go`, `internal/server/dbstudio_handlers.go`, `internal/server/jobs_handlers.go`, handlers `shared_*` associés
- Create: `internal/server/huma_shared_handlers.go`, `internal/server/huma_shared_handlers_test.go`

**Interfaces:**
- Produces: types Input/Output pour `/shared-services/*`, `/shared-services/vpn/*`, `/shared-services/meet/meetings*`, chat credential, DB Studio, jobs/job run, platform services config/resync.

- [ ] **Step 1: Écrire les tests**

`TestHumaSharedServicesRoutesDocumentedAndCompatible` vérifie toutes les routes des services partagés, comptes, jetons, notifications inbox, VPN peers/config, Meet, DB Studio, jobs et config/resync dans l'OpenAPI ; conserver les tests existants `shared_*_test.go`, `dbstudio_handlers_test.go`, `jobs_test.go`.

- [ ] **Step 2: Vérifier l'échec**

Run: `go test ./internal/server -run TestHumaSharedServicesRoutesDocumentedAndCompatible -count=1`
Expected: FAIL.

- [ ] **Step 3: Migrer les routes**

Convertir les handlers en opérations Huma ; garder les secrets uniquement dans les outputs uniquement à la création/récupération autorisée et ne jamais les faire apparaître dans les erreurs/schémas d'exemple. Conserver les alias `config/{peer}` et `accounts/resync`/`reconcile`.

- [ ] **Step 4: Tester et committer**

Run: `go test ./internal/server -run 'TestHumaShared|TestShared|TestDBStudio|TestJobs' -count=1`
Expected: PASS.
```bash
git add internal/server/server.go internal/server/shared_*.go internal/server/dbstudio_handlers.go internal/server/jobs_handlers.go internal/server/huma_shared_handlers*.go internal/server/*_test.go
git commit -m "refactor(api): migrer services partagés et jobs vers Huma"
```

---

### Task 8: Migration Huma — KeyVault, Coffre, Transit et compatibilité wildcard

**Files:**
- Modify: `internal/server/server.go`, `internal/server/keyvault_handlers.go`, `internal/server/transit_handlers.go`, `internal/server/vault_handlers.go` (ou handler vault existant), `internal/server/compat_middleware.go`
- Create: `internal/server/huma_vault_handlers.go`, `internal/server/huma_vault_handlers_test.go`

**Interfaces:**
- Produces: opérations Huma pour vault sets/reveal/rotate/versions, transit keys/encrypt/decrypt/rewrap, et alias compat `/api/v1/keyvault/{vault}/{rest...}` / `/api/v1/vault/{vault}/{rest...}`.

- [ ] **Step 1: Écrire les tests**

`TestHumaVaultRoutesDocumentedAndCompatible` vérifie les chemins KeyVault/Transit/Vault sets et les méthodes wildcard ; `TestHumaKeyVaultWildcardStillRoutesAllMethods` envoie GET/PUT/PATCH/DELETE sur `/api/v1/keyvault/demo/secrets/name` et vérifie le routage attendu.

- [ ] **Step 2: Vérifier l'échec**

Run: `go test ./internal/server -run 'TestHumaVault|TestHumaKeyVault' -count=1`
Expected: FAIL.

- [ ] **Step 3: Migrer**

Utiliser les motifs Huma/OpenAPI compatibles pour les catch-all et enregistrer les méthodes réellement supportées ; conserver les schémas génériques pour les valeurs de secrets et les réponses sensibles sans exemples de secrets.

- [ ] **Step 4: Tester et committer**

Run: `go test ./internal/server -run 'TestHumaVault|TestKeyVault|TestVault|TestTransit' -count=1`
Expected: PASS.
```bash
git add internal/server/server.go internal/server/keyvault_handlers.go internal/server/transit_handlers.go internal/server/vault*.go internal/server/compat_middleware.go internal/server/huma_vault_handlers*.go internal/server/*_test.go
git commit -m "refactor(api): migrer coffre, KeyVault et Transit vers Huma"
```

---

### Task 9: Migration Huma — stockage, messagerie, DNS, gateways, MQTT, observabilité

**Files:**
- Modify: `internal/server/server.go`, `internal/server/blob_handlers.go`, `internal/server/messaging_handlers.go`, `internal/server/messaging_auth_handlers.go`, `internal/server/dns_management_handlers.go`, `internal/server/gateway_handlers.go`, `internal/server/health_metrics.go`, `internal/server/token_gateway_handlers.go`
- Create: `internal/server/huma_dataplane_handlers.go`, `internal/server/huma_dataplane_handlers_test.go`

**Interfaces:**
- Produces: opérations Huma pour blob/storage wildcards, messaging/DNS génériques, gateways, MQTT endpoints/authorize, SQL/cache/messaging token, health/details/history, metrics hors OpenAPI documenté.

- [ ] **Step 1: Écrire les tests**

`TestHumaDataPlaneRoutesDocumentedAndCompatible` vérifie toutes les routes `/api/v1/messaging/*`, `/api/v1/dns/zones/*`, `/api/v1/storage/*`, `/api/v1/blob/*`, `/api/v1/gateways*`, `/api/v1/mqtt/*`, `/api/v1/sql/token`, `/api/v1/cache/token`, `/api/v1/health/details`, `/api/v1/health/history`. Tester les wildcards et les réponses 503/401/403 existantes.

- [ ] **Step 2: Vérifier l'échec**

Run: `go test ./internal/server -run TestHumaDataPlaneRoutesDocumentedAndCompatible -count=1`
Expected: FAIL.

- [ ] **Step 3: Migrer**

Enregistrer les opérations Huma avec types de corps/requête génériques lorsque le payload est dynamique ; préserver les réponses streaming binaires et les headers de compatibilité. Ne pas mettre `/metrics` dans l'OpenAPI public (route infra non `/api/v1`).

- [ ] **Step 4: Tester et committer**

Run: `go test ./internal/server -run 'TestHumaDataPlane|TestMessaging|TestDNS|TestGateway|TestBlob|TestTokenGateway|TestHealth' -count=1`
Expected: PASS.
```bash
git add internal/server/server.go internal/server/blob_handlers.go internal/server/messaging_handlers.go internal/server/messaging_auth_handlers.go internal/server/dns_management_handlers.go internal/server/gateway_handlers.go internal/server/health_metrics.go internal/server/token_gateway_handlers.go internal/server/huma_dataplane_handlers*.go internal/server/*_test.go
git commit -m "refactor(api): migrer stockage, messagerie, DNS et gateways vers Huma"
```

---

### Task 10: Finaliser Huma et supprimer le pont legacy

**Files:**
- Modify: `internal/server/server.go`, `internal/server/huma_api.go`, `internal/server/api_docs.go`
- Delete/Modify: `internal/server/openapi_methods_test.go` (adapter aux assertions Huma), `internal/server/server_test.go`
- Modify: `docs/usage.md`, `docs/examples/api-clients.md` si mention de l'OpenAPI change

**Interfaces:**
- Produces: Huma comme unique source de `/api/v1/openapi.json`/`.yaml` ; suppression de `routeMux.openAPIRouteMethods`, `openAPIPaths`, `extra`, `handleOpenAPI` et du pont merge.

- [ ] **Step 1: Écrire le test exhaustif**

`TestHumaOpenAPICoversEveryRegisteredAPIRoute` parcourt les opérations Huma enregistrées (`s.humaV1().OpenAPI().Paths`) et vérifie qu'aucune route `/api/v1` legacy ne subsiste hors Huma ; vérifier aussi `/api/v1/openapi.json` 200, `openapi 3.1.0`, `info.version`, schémas et sécurité. `TestAPIDocsVersionSelectorMatchesVersions` vérifie que la liste des versions correspond à `supportedAPIVersions`.

- [ ] **Step 2: Vérifier l'échec avant nettoyage**

Run: `go test ./internal/server -run 'TestHumaOpenAPICoversEveryRegisteredAPIRoute|TestAPIDocsVersion' -count=1`
Expected: FAIL tant que le pont legacy existe ou que des routes manquent.

- [ ] **Step 3: Supprimer le legacy et activer la spec Huma complète**

Retirer `routeMux`/`openAPIPaths`/`handleOpenAPI`/`extra` ; supprimer l'ancienne route `GET /api/v1/openapi.json` en double si Huma la fournit déjà. Informer `api_docs.go` que `/api/v1/openapi.json` et `.yaml` sont servis par Huma. Mettre à jour les tests de compatibilité et la documentation de découverte API.

- [ ] **Step 4: Vérifier toute la suite Go**

Run: `go test ./... && go vet ./...`
Expected: PASS.
```bash
git add internal/server/server.go internal/server/huma_api.go internal/server/api_docs.go internal/server/openapi_methods_test.go internal/server/server_test.go docs/
git commit -m "refactor(api): finaliser Huma comme source unique OpenAPI"
```

---

### Task 11: Design system portail — tokens et composants partagés

**Files:**
- Modify: `portal/src/app.css`
- Create/modify: `portal/src/lib/components/PageHeader.svelte`, `SectionTabs.svelte`, `StatusTag.svelte`, `ServiceCard.svelte`, `LoadingState.svelte`
- Modify: `ScreenHeader.svelte`, `Tabs.svelte`, `EmptyState.svelte`, `ErrorState.svelte`, `DataTable.svelte`
- Create tests: `portal/src/lib/uiSystem.test.mjs`

**Interfaces:**
- Produces: composants Svelte 5 runes `PageHeader({ eyebrow, title, description, actions })`, `SectionTabs({ tabs, active, onselect })`, `StatusTag({ status, label })`, `ServiceCard({ service, access, target, onopen })`, tokens CSS de couleur/espacement/rayon/focus.

- [ ] **Step 1: Écrire les tests**

`portal/src/lib/uiSystem.test.mjs` vérifie la présence des tokens de statut/espacement/rayon et des composants ; vérifie que `PageHeader` rend un seul `h1`, que `SectionTabs` a `role="tablist"`/`aria-selected`, que `StatusTag` ajoute un libellé texte et pas seulement une couleur. `svelte-ui-review` scan ne doit plus avoir d'erreur `color-literal`/`focus-hidden`/`svelte4-syntax` dans les fichiers touchés.

- [ ] **Step 2: Vérifier l'échec**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test && npm run check`
Expected: FAIL (composants/tokens manquants).

- [ ] **Step 3: Implémenter les tokens et composants**

Définir dans `:root` les tokens manquants (`--status-ok-*`, `--status-warn-*`, `--status-danger-*`, `--space-*`, `--radius-*`, `--focus-ring`), remplacer les couleurs/espacements codés en dur dans `app.css` et les composants partagés ; garder le thème sombre, `:focus-visible`, `prefers-reduced-motion`, `aria-live` pour notices. Supprimer les usages `style="..."` de couleur dans les composants partagés.

- [ ] **Step 4: Vérifier et committer**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test && npm run check && npm run build`
Expected: PASS, 0 warning.
```bash
git add portal/src/app.css portal/src/lib/components portal/src/lib/uiSystem.test.mjs
git commit -m "refactor(portal): tokens et composants UI partagés"
```

---

### Task 12: Shell portail, navigation 5 sections et routes

**Files:**
- Modify: `portal/src/lib/components/Sidebar.svelte`, `Topbar.svelte`
- Modify: `portal/src/lib/Portal.svelte`, `portal/src/lib/portalRoutes.ts`
- Create: `portal/src/lib/components/SectionNav.svelte` (onglets de section si nécessaire)
- Modify: `portal/src/lib/portalRouting.test.mjs`, `portalAudit.test.mjs`, `portalVpnPagination.test.mjs`

**Interfaces:**
- Produces: `RouteName` ajoute `"platformService"` (`/platform/services/:id`) ; `sectionForRoute` renvoie uniquement `overview|resources|organization|identity|platform` ; `routeTitle`/`routeToPath` gèrent la fiche service et les redirections `?service=vpn` -> `/platform/services/vpn`.
- Produces: Sidebar 5 entrées, Topbar sans titre dupliqué (fil d'Ariane de section, souscription, recherche, compte).

- [ ] **Step 1: Écrire les tests de navigation**

Mettre à jour `portalRouting.test.mjs` et `portalAudit.test.mjs` : 5 entrées principales, `/vpn`/`/vault`/`/platform/messaging-dns`/`activity`/`settings` rattachés à Plateforme, `?service=ntfy` redirigé vers `/platform/services/ntfy`, `/account` reste accessible via menu compte, anciennes URLs conservées. `portalVpnPagination.test.mjs` vérifie que VPN reste rendu et accessible depuis Services.

- [ ] **Step 2: Vérifier l'échec**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test`
Expected: FAIL sur les anciennes assertions 17 entrées / routes.

- [ ] **Step 3: Implémenter le shell**

Sidebar : exactement 5 sections principales, sous-navigation contextuelle via `SectionTabs`/onglets de section dans les écrans. Topbar : fil d'Ariane (`section › écran`), sélecteur souscription, recherche globale, menu compte avec `Mon compte & sécurité` et lien `Documentation API` (`/api/docs`). `Portal.svelte` route vers `PlatformServiceScreen` (ou l'écran dédié créé Task 16) ; surbrillance active avec `aria-current`. Le tiroir mobile se ferme avec `Escape`, piège le focus et le restitue au bouton menu ; ajouter ce test dans `portalRouting.test.mjs`.

- [ ] **Step 4: Vérifier et committer**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test && npm run check && npm run build`
Expected: PASS.
```bash
git add portal/src/lib/components/Sidebar.svelte portal/src/lib/components/Topbar.svelte portal/src/lib/components/SectionNav.svelte portal/src/lib/Portal.svelte portal/src/lib/portalRoutes.ts portal/src/lib/*routing*.test.mjs portal/src/lib/portalAudit.test.mjs portal/src/lib/portalVpnPagination.test.mjs
git commit -m "refactor(portal): navigation en 5 sections et fiche service routee"
```

---

### Task 13: Accueil orienté triage et accès aux services

**Files:**
- Modify: `portal/src/lib/screens/OverviewScreen.svelte`
- Modify: `portal/src/lib/components/ServiceAccessPanel.svelte`, `portal/src/lib/components/ServiceCard.svelte`
- Modify: `portal/src/lib/serviceAccess.ts`, `portal/src/lib/serviceAccess.test.mjs`
- Modify: `portal/src/lib/portalApi.test.mjs`

**Interfaces:**
- Produces: synthèse Accueil (ressources totales/succès/attention, opérations en échec, raccourcis services autorisés) ; `ServiceAccessPanel` utilise `ServiceCard` et masque les services non autorisés sans droit.

- [ ] **Step 1: Écrire les tests**

`portalApi.test.mjs` vérifie les marqueurs Accueil : « À traiter », « Ressources », « Services », compteurs, lien `/api/docs` ; test serviceAccess vérifie qu'un service sans accès affiche « Permission requise » et qu'un service autorisé ntfy pointe vers le SSO.

- [ ] **Step 2: Vérifier l'échec**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test`
Expected: FAIL (marqueurs/UI manquants).

- [ ] **Step 3: Implémenter l'Accueil**

Remplacer le contenu actuel par : en-tête unique PageHeader, cartes de synthèse issues des données réelles (`app.tenantResources`, `app.operations`), bloc « À traiter » si opérations échouées, grille de services accessibles avec actions Ouvrir/SSO, panneaux ressources récentes et opérations récentes en cartes/tableaux responsives. Ne pas inventer de métriques.

- [ ] **Step 4: Vérifier et committer**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test && npm run check && npm run build`
Expected: PASS.
```bash
git add portal/src/lib/screens/OverviewScreen.svelte portal/src/lib/components/ServiceAccessPanel.svelte portal/src/lib/components/ServiceCard.svelte portal/src/lib/serviceAccess.ts portal/src/lib/serviceAccess.test.mjs portal/src/lib/portalApi.test.mjs
git commit -m "feat(portal): accueil orienté triage et accès services"
```

---

### Task 14: Ressources et détail ressource responsives

**Files:**
- Modify: `portal/src/lib/screens/ResourcesScreen.svelte`, `ResourceDetailScreen.svelte`, `ArchitectureScreen.svelte`, `portal/src/lib/Portal.svelte`
- Create/Modify: `portal/src/lib/components/ResponsiveTable.svelte` (ou cartes de lignes)
- Modify: `portal/src/lib/portalResourceSearch.test.mjs`, `portalApi.test.mjs`

**Interfaces:**
- Produces: filtres ressources URL-addressables (`q`, `type`) conservés ; lignes transformées en cartes sous 720 px ; `ResourceDetailScreen` en-tête unique + onglets accessibles avec état d'URL (`tab`).

- [ ] **Step 1: Écrire les tests**

Ajouter tests : parse/routeToPath conservent `q` et `type` ; `ResourcesScreen` ne contient plus d'attribut `style="max-width...` codé en dur pour la recherche ; `ResourceDetailScreen` utilise `PageHeader`/`SectionTabs` et ne répète pas le titre ; `ServiceAccessPanel` reste présent pour les ressources mappées (`ntfy`, `gotify`, `eurooffice` -> drive, etc.).

- [ ] **Step 2: Vérifier l'échec**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test`
Expected: FAIL.

- [ ] **Step 3: Implémenter**

Refondre l'explorateur (barre de filtres claire, compteur, Réinitialiser, EmptyState distinct « aucune ressource » vs « aucun résultat »), tableau responsive en cartes via CSS, détail ressource avec fil d'Ariane corrigé (`Ressources / nom`), onglets harmonisés et états chargement/erreur.

- [ ] **Step 4: Vérifier et committer**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test && npm run check && npm run build`
Expected: PASS.
```bash
git add portal/src/lib/screens/ResourcesScreen.svelte portal/src/lib/screens/ResourceDetailScreen.svelte portal/src/lib/components/ResponsiveTable.svelte portal/src/lib/Portal.svelte portal/src/lib/*test.mjs
git commit -m "feat(portal): ressources et détail responsives"
```

---

### Task 15: Organisation et Identité & accès en onglets de section

**Files:**
- Modify: `portal/src/lib/screens/OrganizationSubscriptionsScreen.svelte`, `OrganizationProjectsScreen.svelte`, `OrganizationProjectScreen.svelte`, `IdentityUsersScreen.svelte`, `IdentityGroupsScreen.svelte`, `IdentityApplicationsScreen.svelte`, `IdentityApplicationScreen.svelte`, `IdentityRolesScreen.svelte`, `IdentityManagedIdentitiesScreen.svelte`
- Create: `portal/src/lib/components/SectionTabs.svelte` usages
- Modify: `portal/src/lib/portalAudit.test.mjs`, `portalApi.test.mjs`

**Interfaces:**
- Consumes: `PageHeader`, `SectionTabs`, `StatusTag`, tables responsives.
- Produces: chaque écran de section affiche la même barre d'onglets (Organisation : Souscriptions/Projets ; Identité : Utilisateurs/Groupes/Applications/Rôles/Identités managées).

- [ ] **Step 1: Écrire les tests**

`portalAudit.test.mjs` vérifie que les écrans Organisation et Identité utilisent `SectionTabs` et `PageHeader`, que les routes restent inchangées, que les actions destructives restent derrière confirmation.

- [ ] **Step 2: Vérifier l'échec**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test`
Expected: FAIL.

- [ ] **Step 3: Implémenter**

Remplacer les en-têtes et tables par les composants partagés ; garder les formulaires/tiroirs existants fonctionnellement identiques ; ajouter les onglets de section sans dupliquer la navigation latérale.

- [ ] **Step 4: Vérifier et committer**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test && npm run check && npm run build`
Expected: PASS.
```bash
git add portal/src/lib/screens/Organization*.svelte portal/src/lib/screens/Identity*.svelte portal/src/lib/portalAudit.test.mjs portal/src/lib/portalApi.test.mjs
git commit -m "feat(portal): onglets de section organisation et identité"
```

---

### Task 16: Services hub et fiche service dédiée (découpage du monolithe)

**Files:**
- Modify: `portal/src/lib/screens/PlatformServicesScreen.svelte` (devient hub + configuration plateforme)
- Create: `portal/src/lib/screens/PlatformServiceDetailScreen.svelte`
- Create: `portal/src/lib/components/service-detail/SharedAccountsPanel.svelte`, `SharedServiceConfigPanel.svelte`, `NotifyServicePanel.svelte`, `ChatServicePanel.svelte`, `MeetServicePanel.svelte`, `DriveServicePanel.svelte`, `VpnServicePanel.svelte`, `DbStudioPanel.svelte`, `GitServicePanel.svelte`, `WireGuardConfigPanel.svelte`
- Modify: `portal/src/lib/Portal.svelte`, `portalRoutes.ts`, tests `portalApi.test.mjs`, `portalVpnPagination.test.mjs`, `portalAudit.test.mjs`

**Interfaces:**
- Produces: `PlatformServiceDetailScreen({ ctrl })` lit `app.route.service` ; `ServiceCard` hub vers `/platform/services/:id` ; panneaux extraits partagent `ServiceAccessPanel` et `WireGuardConfigPanel`.
- Consumes: Tasks 11-13 composants et routes.

- [ ] **Step 1: Écrire les tests**

`portalApi.test.mjs` vérifie que `PlatformServicesScreen` ne contient plus les blocs monolithiques chat/meet/notify/vpn/dbstudio et que `PlatformServiceDetailScreen` contient les panneaux par service ; `portalVpnPagination.test.mjs` vérifie que VPN est accessible via `/platform/services/vpn` et `/vpn`, que `Télécharger .conf`/QR/aide Fedora restent présents.

- [ ] **Step 2: Vérifier l'échec**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test`
Expected: FAIL.

- [ ] **Step 3: Extraire les panneaux et implémenter le hub**

Hub : catégories, cartes service (nom, description, accès, endpoint, bouton Ouvrir/SSO/Configurer), recherche/filtre simple, état vide. Détail : `PageHeader` service avec retour, endpoints copiables, `ServiceAccessPanel`, `SharedAccountsPanel`, `SharedServiceConfigPanel`, panneaux spécifiques affichés selon `selected.id`. Conserver strictement les actions et garde-fous de secrets existants.

- [ ] **Step 4: Vérifier et committer**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test && npm run check && npm run build`
Expected: PASS.
```bash
git add portal/src/lib/screens/PlatformServicesScreen.svelte portal/src/lib/screens/PlatformServiceDetailScreen.svelte portal/src/lib/components/service-detail portal/src/lib/Portal.svelte portal/src/lib/portalRoutes.ts portal/src/lib/*test.mjs
git commit -m "refactor(portal): hub services et fiches service dédiées"
```

---

### Task 17: Finitions écrans Plateforme — VPN, Coffre, Messagerie/DNS, Activité, Réglages, Compte

**Files:**
- Modify: `portal/src/lib/screens/VpnScreen.svelte`, `VaultScreen.svelte`, `MessagingDNSScreen.svelte`, `PlatformActivityScreen.svelte`, `PlatformSettingsScreen.svelte`, `AccountScreen.svelte`
- Modify: `portal/src/lib/components/VpnPeerList.svelte`
- Modify: tests `portalApi.test.mjs`, `portalVpnPagination.test.mjs`

**Interfaces:**
- Consumes: `PageHeader`, `SectionTabs`, `StatusTag`, `WireGuardConfigPanel`, tokens.
- Produces: VPN intègre l'aide Fedora et un layout mobile en cartes ; Messagerie & DNS séparés en onglets ; Coffre/Compte avec cartes et libellés clarifiés.

- [ ] **Step 1: Écrire les tests**

Vérifier les marqueurs : onglets Messagerie/DNS ; note technique repliée ; VPN contient `Importer depuis un fichier` et `mc-` ; VaultScreen utilise `PageHeader` ; AccountScreen QR TOTP/codes de secours/passkeys conservés.

- [ ] **Step 2: Vérifier l'échec**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test`
Expected: FAIL.

- [ ] **Step 3: Implémenter les finitions**

Remplacer les en-têtes/tableaux ; déplacer les avertissements techniques Messagerie/DNS dans `<details>` ; conserver tous les champs, actions, états de secrets et messages MFA/Passkeys. Vérifier `prefers-reduced-motion` et cibles 44 px.

- [ ] **Step 4: Vérifier le rendu mobile et desktop**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test && npm run check && npm run build`
Puis via Playwright MCP sur l'app locale/live : parcourir Accueil, Services, fiche VPN, Ressources, Identité, Messagerie & DNS, Coffre, Compte, `/api/docs` à 375 px et 1440 px ; corriger tout débordement horizontal ou chevauchement avant commit.

- [ ] **Step 5: Committer**

```bash
git add portal/src/lib/screens/VpnScreen.svelte portal/src/lib/screens/VaultScreen.svelte portal/src/lib/screens/MessagingDNSScreen.svelte portal/src/lib/screens/PlatformActivityScreen.svelte portal/src/lib/screens/PlatformSettingsScreen.svelte portal/src/lib/screens/AccountScreen.svelte portal/src/lib/components/VpnPeerList.svelte portal/src/lib/*test.mjs
git commit -m "feat(portal): finitions Plateforme, VPN et compte"
```

---

### Task 18: Lien Documentation API dans le portail et fermeture UX

**Files:**
- Modify: `portal/src/lib/components/Sidebar.svelte`, `Topbar.svelte`, `Portal.svelte`, `OverviewScreen.svelte`, `PlatformServicesScreen.svelte`
- Modify tests `portalAudit.test.mjs`, `portalApi.test.mjs`

**Interfaces:**
- Produces: lien `Documentation API` vers `/api/docs` (ouvrir nouvel onglet) dans menu compte et section Plateforme ; plus aucun titre dupliqué ; tous les écrans ont un état chargement/erreur/vide.

- [ ] **Step 1: Écrire les tests**

Vérifier le lien `/api/docs` dans Topbar/Sidebar ou Services, `target="_blank" rel="noopener noreferrer"`, et absence de `ScreenHeader` répété dans `Topbar` (un seul `h1` par écran).

- [ ] **Step 2: Vérifier l'échec**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test`
Expected: FAIL.

- [ ] **Step 3: Implémenter**

Ajouter le lien, nettoyer les derniers doublons d'en-têtes et styles inline, compléter les états manquants.

- [ ] **Step 4: Vérifier et committer**

Run: `cd portal && PATH=/home/app/.local/bin:$PATH npm test && npm run check && npm run build && node ../.agents/skills/svelte-ui-review/scripts/scan.mjs src`
Expected: tests/check/build PASS ; scan sans erreur `color-literal`/`focus-hidden`/`svelte4-syntax`.
```bash
git add portal/src/lib/components/Sidebar.svelte portal/src/lib/components/Topbar.svelte portal/src/lib/Portal.svelte portal/src/lib/screens/OverviewScreen.svelte portal/src/lib/screens/PlatformServicesScreen.svelte portal/src/lib/*test.mjs
git commit -m "feat(portal): lien documentation API et finitions navigation"
```

---

### Task 19: Documentation, graphe, vérification complète et livraison homelab

**Files:**
- Modify: `docs/usage.md`, `docs/operations/shared-services.md`, `docs/examples/api-clients.md`, `README.md` si nécessaire
- Modify: `graphify-out/` via `graphify update .`
- Create/Modify: `scripts/e2e-platform.py` (tests live docs API + WireGuard filename), `/tmp/opencode` scripts de validation sans commit

**Interfaces:**
- Consumes: tous les livrables précédents.

- [ ] **Step 1: Mettre à jour la documentation**

Documenter `/api/docs`, `/api/v1/openapi.json|yaml`, le sélecteur de version, l'absence de Gin/annotations, le correctif WireGuard et les noms d'import Fedora. Ne documenter aucun secret.

- [ ] **Step 2: Mettre à jour le graphe et lancer la CI locale**

Run: `graphify update . && ./scripts/ci_local.sh`
Expected: PASS, `scan-secrets` vert. Si les exemples des skills d'outillage déclenchent encore le scan, traiter le faux positif par allowlist ciblée ou exclusion des fichiers d'outillage sans modifier leur contenu.
```bash
git add docs/ portal/ internal/ go.mod go.sum scripts/e2e-platform.py graphify-out/
git commit -m "docs: documenter portail, Huma et import WireGuard"
```

- [ ] **Step 3: Construire et tester tout le dépôt**

Run: `go test ./... && go vet ./... && (cd provider-opentofu && go test ./... && go vet ./...) && (cd portal && PATH=/home/app/.local/bin:$PATH npm test && npm run check && npm run build)`
Expected: tout PASS.

- [ ] **Step 4: Publier et déployer**

Créer la release suivante (`minicloud-vX.Y.Z`), attendre la CI GitHub verte, déployer le homelab via `scripts/deploy.sh` (selon la procédure existante) et vérifier les services redéployés.

- [ ] **Step 5: Valider en réel et nettoyer**

- `curl` sur `/api/docs` et `/api/v1/openapi.json` : 200, OpenAPI 3.1, aucune URL externe dans le HTML docs.
- Navigateur : parcours des écrans clés desktop/mobile, aucune erreur console/CSP.
- WireGuard : créer un pair de test, télécharger via le portail, vérifier le nom `mc-xxxxxxxx.conf` sans afficher la clé privée, importer avec `nmcli connection import type wireguard file ...` (ou vérifier l'erreur de privilèges uniquement si non root), supprimer le pair et le compte de test.
- Vérifier absence de comptes/artefacts de test et `graphify update .` final.
