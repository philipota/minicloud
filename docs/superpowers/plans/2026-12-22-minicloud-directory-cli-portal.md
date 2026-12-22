# Annuaire MiniCloud, rôles applicatifs, CLI `minicloud` et portail épuré — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Livrer un annuaire MiniCloud complet (utilisateurs, groupes, identités managées, rôles applicatifs mappés sur groupes), un CLI Go `minicloud` et un portail réorganisé en 5 espaces épurés, le tout API-first et sans manipulation LDAP.

**Architecture:** Le backend Go/SQLite ajoute migration, store, handlers et résolution des groupes effectifs/rôles applicatifs ; le CLI `cloud/cmd/minicloud` consomme l'API REST via `cloud/sdk/go/minicloudauth` et des profils locaux `0600` ; le portail SvelteKit conserve son SPA embarqué mais extrait des écrans et un shell à 5 entrées.

**Tech Stack:** Go 1.27, SQLite (modernc), SvelteKit 3.5 / Svelte 5 / TypeScript 7 / Tailwind 4, Vite 8, Playwright (outils locaux `/tmp/opencode/tools`), OpenTofu provider existant.

**Spec:** `docs/superpowers/specs/2026-12-22-minicloud-directory-cli-portal-design.md`

## Global Constraints

- La spec est la source de vérité : `docs/superpowers/specs/2026-12-22-minicloud-directory-cli-portal-design.md`.
- Aucun client LDAP/LLDAP, aucun secret de bind, aucune synchronisation LDAP dans MiniCloud. Les groupes OIDC fédérés sont lus via les claims (`principals.groups`), les groupes locaux via `group_members`.
- Aucun nom de fournisseur cloud commercial dans le code, l'UI, les docs, les tests ou les captures.
- Aucun secret dans Git, les logs, stdout/stderr du CLI, les réponses d'erreur ou les captures ; `scripts/scan-secrets.sh .` doit passer.
- Backend Go source de vérité ; une seule migration SQLite `0008_directory_app_roles.sql` ; les tests existants doivent continuer à passer.
- CLI Go sans nouvelle dépendance externe ; réutiliser `cloud/sdk/go/minicloudauth` ; profil config `0700` répertoire / `0600` fichier ; nom du binaire canonique `minicloud`.
- CLI unifié : `minicloud` porte aussi les opérations locales `system bootstrap|backup|restore` ; `cloudctl` reste un shim de compatibilité qui délègue au même code, sans duplication.
- API unifiée et composants externes cachés : toute opération cloud passe par `/api/v1` ; aucun nom/endpoint/identifiant de composant externe ou de backend n'apparaît dans les contrats publics, le CLI, le portail ou les sorties de ressources ; les adaptateurs externes restent remplaçables par une implémentation interne derrière les contrats MiniCloud.
- Portail : pas de runtime Node en production, pas de CDN/police externe, CSP inchangée ; textes UI en français ; les 5 entrées de navigation sont exactement `Accueil`, `Ressources`, `Organisation`, `Identité & accès`, `Plateforme`.
- Chaque écran respecte `interface-epuree` : une action principale, états chargement/vide/erreur/succès, mobile 360–390 px, navigation clavier, confirmation destructive nommant la cible.
- Commandes de vérification de base : `cd cloud && go test ./... && go vet ./...`, `cd cloud/provider-opentofu && PATH=/tmp/opencode/tools/tofu-bin:$PATH go test ./...`, `cd cloud/portal && PATH=/tmp/opencode/tools/node-v22.20.0-linux-x64/bin:$PATH npm run check && npm run build`, `./scripts/scan-secrets.sh .`, `graphify update .`.

## Review Focus

- Groupes imbriqués/cycles : ajouter un groupe à un descendant ou un groupe à lui-même doit être refusé (422) sans boucle infinie ; les groupes effectifs d'un utilisateur doivent inclure les groupes parents transitifs et les claims OIDC, dédupliqués et triés.
- Nettoyage des suppressions : supprimer un utilisateur, un groupe ou une identité managée doit nettoyer memberships, jetons, refresh tokens et attributions sans casser les autres groupes/attributions ; l'auto-suppression de l'appelant est refusée (409).
- Roles applicatifs : retirer un groupe ou un mapping doit retirer le rôle au prochain jeton (ID token, refresh, userinfo, introspection) ; mapper vers un rôle inexistant ou un nom de rôle invalide doit être refusé (422), doublon 409.
- CLI : fichier de config `0600`, aucun jeton/client secret imprimé (sauf secret d'application affiché une seule fois à la création demandée), refresh automatique avant expiration et message clair si le refresh échoue, `--yes` obligatoire en mode non interactif pour toute suppression.
- Portail : les rôles non-owner ne voient pas les actions de mutation interdites, les panneaux gèrent focus/Escape/restauration, aucune page ne déborde horizontalement en mobile, les anciennes URLs redirigent, et aucune capture ou texte ne contient de nom de fournisseur cloud commercial.

---

### Task 1: Migration 0008, modèles et store des rôles applicatifs

**Files:**
- Create: `cloud/internal/store/migrations/0008_directory_app_roles.sql`
- Modify: `cloud/internal/domain/model.go`
- Modify: `cloud/internal/store/oauth.go`
- Test: `cloud/internal/store/app_roles_test.go`

**Interfaces:**
- Consumes: `EnsurePortalClient`, `CreateOAuthClient` et helpers `rowScanner`, `ts`, `parseTS`, `nowUTC`, `isUnique`, `openTest`, `seedOrg` existants.
- Produces (migration `0008`) : tables `oauth_app_roles`, `oauth_app_role_mappings`, `directory_blocks`, index `group_members_principal`, index `directory_blocks_email`.
  - `domain.AppRole { Role string `json:"role"`; Description string `json:"description"` }`
  - `domain.AppRoleMapping { Group string `json:"group"`; Role string `json:"role"` }`
  - `(*Store).CreateAppRole(ctx context.Context, tenantUID, clientID, role, description string) error`
  - `(*Store).ListAppRoles(ctx context.Context, tenantUID, clientID string) ([]domain.AppRole, error)`
  - `(*Store).DeleteAppRole(ctx context.Context, tenantUID, clientID, role string) error`
  - `(*Store).CreateAppRoleMapping(ctx context.Context, tenantUID, clientID, group, role string) error`
  - `(*Store).ListAppRoleMappings(ctx context.Context, tenantUID, clientID string) ([]domain.AppRoleMapping, error)`
  - `(*Store).DeleteAppRoleMapping(ctx context.Context, tenantUID, clientID, group, role string) error`
  - `(*Store).AppRolesForGroups(ctx context.Context, tenantUID, clientID string, groups []string) ([]string, error)`

- [ ] **Step 1: Write the failing test** `TestAppRolesAndMappingsCRUD` in `cloud/internal/store/app_roles_test.go` : créer un tenant/client OAuth via `EnsurePortalClient`, créer `admin` avec description, vérifier doublon `ErrConflict`, lister, créer mapping `admins -> admin`, vérifier doublon `ErrConflict`, mapper vers `ghost` retourne `ErrNotFound`, `AppRolesForGroups(ctx, ten.UID, clientID, []string{"devs", "admins"})` retourne `[]string{"admin"}`, supprimer le rôle supprime le mapping en cascade et `ListAppRoleMappings` est vide.
- [ ] **Step 2: Run test to verify it fails**

```bash
cd cloud && go test ./internal/store -run TestAppRolesAndMappingsCRUD -v
```

Expected: FAIL (tables/méthodes absentes).

- [ ] **Step 3: Implement migration, models and methods**
  - Migration avec les deux tables et clés étrangères de la spec, plus
    `CREATE INDEX group_members_principal ON group_members(principal_uid);`.
  - `CreateAppRoleMapping` vérifie l'existence du rôle dans `oauth_app_roles` et retourne `ErrNotFound` sinon ; `DeleteAppRoleMapping` retourne `ErrNotFound` si 0 ligne.
  - `AppRolesForGroups` déduplique et trie les rôles ; accepte une liste de groupes vide et retourne `[]string{}`.
- [ ] **Step 4: Run test to verify it passes**

```bash
cd cloud && go test ./internal/store -run TestAppRolesAndMappingsCRUD -v
```

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add cloud/internal/store/migrations/0008_directory_app_roles.sql cloud/internal/domain/model.go cloud/internal/store/oauth.go cloud/internal/store/app_roles_test.go
git commit -m "feat(directory): store application roles and group mappings"
```

---

### Task 2: Groupes effectifs, imbrication/cycles et opérations annuaire bas niveau

**Files:**
- Modify: `cloud/internal/store/identity.go`, `cloud/internal/store/store.go`, `cloud/internal/auth/tokens.go`, `cloud/internal/domain/id.go`, `cloud/internal/domain/id_test.go`
- Create: `cloud/internal/store/directory_test.go`

**Interfaces:**
- Consumes: `CreateGroup`, `AddGroupMember`, `RemoveGroupMember`, `ListGroupsForPrincipal`, `UpsertUserBySubject`, `DeletePrincipal`, `TokenService`.
- Produces:
  - `var ErrCycle = errors.New("group cycle")` dans `cloud/internal/store/store.go`.
  - `func ValidGroupName(s string) bool` dans `cloud/internal/domain/id.go` : nom trimé, 1–128 caractères, commence par lettre/chiffre puis lettres/chiffres/`._ @-`, casse conservée.
  - `(*Store).EffectiveGroups(ctx context.Context, tenantUID, principalUID string) ([]string, error)` : groupes claims + groupes locaux directs/parents transitifs, triés/dédupliqués ; protection cycle par `UNION` récursif ou BFS `visited`.
  - `(*Store).UpdateUserProfile(ctx context.Context, uid, name, email string, disabled bool) error` (ne touche jamais `subject`).
  - `(*Store).FindUserByEmail(ctx context.Context, tenantUID, email string) (domain.Principal, error)` (recherche `kind='user'`, email insensible à la casse, `ErrNotFound` sinon).
  - `(*Store).SyncFederatedUserGroups(ctx context.Context, tenantUID, subject string, groups []string) (domain.Principal, error)` : met à jour uniquement `principals.groups` d'un utilisateur existant, retourne `ErrNotFound` s'il n'existe pas.
  - `(*Store).BlockFederatedUser(ctx context.Context, tenantUID, subject, email string) error`
  - `(*Store).IsUserBlocked(ctx context.Context, tenantUID, subject, email string) (bool, error)` (match `subject` exact ou `lower(email)`)
  - `(*Store).UnblockUserByEmail(ctx context.Context, tenantUID, email string) error`
  - `AddGroupMember` retourne `ErrCycle` pour auto-appartenance ou cycle (CTE récursive sur les descendants du groupe candidat) et `ErrNotFound` pour membre/groupe inconnu.
  - `DeletePrincipal` supprime aussi `oauth_refresh_tokens` du principal dans la même transaction.
  - `backfillLocalUserGroups(ctx)` appelé par `Store.Migrate` après `0008` : migre les noms de `principals.groups` des utilisateurs locaux (`secret_hash <> ''`) vers groupes locaux + `group_members`, puis vide `principals.groups` pour ceux-ci (idempotent).
  - `auth.TokenService.Authenticate` et `auth.AuthenticateServicePrincipal` remplissent `Principal.Groups` avec `EffectiveGroups` (union claims + locaux) avant retour.

- [ ] **Step 1: Write the failing tests** :
  - `cloud/internal/domain/id_test.go` : `TestValidGroupName` accepte `"admins"`, `"Platform Admins"`, `"Team_A"`, `"ops@prod"` et refuse `""`, `" devs"`, `"devs "`, `"a/b"`, une chaîne de 129 caractères.
  - `cloud/internal/store/directory_test.go` :
    - `TestEffectiveGroupsNestedClaimsAndCycles` : créer groupes `devs`, `plateforme`, `admins` ; user avec claim `admins` ; ajouter `user -> devs`, `devs -> plateforme` ; `EffectiveGroups(user)` == `[]string{"admins","devs","plateforme"}` ; `AddGroupMember(devs, plateforme)` retourne `ErrCycle` ; `AddGroupMember(devs, devs)` retourne `ErrCycle`.
    - `TestUpdateUserProfileAndDeletePrincipalCleanup` : mettre à jour nom/email/disabled, vérifier que `subject` inchangé et `FindUserByEmail` retrouve l'utilisateur ; créer token + refresh token pour le principal ; supprimer principal ; vérifier tokens/refresh/role assignments/group_members absents.
    - `TestBackfillLocalUserGroupsMigratesLegacyGroups` : insérer un user local avec `groups='["admins"]'` via SQL/SQLite ou `UpsertUserBySubject` puis appeler le backfill (ou réouvrir/migrer sur DB préparée) ; vérifier groupe local `admins` créé, membership présent et `principals.groups` vidé pour ce user local, inchangé pour un user fédéré.
    - `TestDirectoryBlocks` : `BlockFederatedUser` puis `IsUserBlocked` vrai par subject et par email (casse différente) ; `UnblockUserByEmail` rend `IsUserBlocked` faux.
- [ ] **Step 2: Run tests to verify they fail**

```bash
cd cloud && go test ./internal/domain ./internal/store -run 'TestValidGroupName|TestEffectiveGroupsNestedClaimsAndCycles|TestUpdateUserProfileAndDeletePrincipalCleanup|TestBackfillLocalUserGroupsMigratesLegacyGroups|TestDirectoryBlocks' -v
```

Expected: FAIL (fonctions absentes).

- [ ] **Step 3: Implement store, domain and auth changes**
  - `EffectiveGroups` récupère `principals.groups` du principal puis parcourt les groupes locaux vers le haut (`group_members.principal_uid = uid` récursif), ajoute les noms de groupes du tenant, trie et déduplique.
  - `UpdateUserProfile` met à jour `name,email,disabled,updated_at` uniquement.
  - Implémenter `BlockFederatedUser`, `IsUserBlocked`, `UnblockUserByEmail` sur `directory_blocks` (email normalisé en minuscules, timestamp UTC).
  - `DeletePrincipal` ajoute `DELETE FROM oauth_refresh_tokens WHERE principal_uid=?` avant `principals`.
  - `Store.Migrate` appelle le backfill après application des migrations ; utiliser `json.Unmarshal` et `ValidGroupName`, ignorer les noms invalides historiques sans échouer la migration.
  - Dans `auth/tokens.go`, charger les groupes effectifs après `GetPrincipal` et remplacer `p.Groups` si succès ; exposer le même enrichissement pour `AuthenticateServicePrincipal`.
- [ ] **Step 4: Run tests to verify they pass**

```bash
cd cloud && go test ./internal/domain ./internal/store ./internal/auth -v
```

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add cloud/internal/store/identity.go cloud/internal/store/store.go cloud/internal/auth/tokens.go cloud/internal/domain/id.go cloud/internal/domain/id_test.go cloud/internal/store/directory_test.go
git commit -m "feat(directory): resolve effective groups and nested memberships"
```

---

### Task 3: API annuaire complète, identités managées et validation RBAC

**Files:**
- Modify: `cloud/internal/server/local_users.go`, `cloud/internal/server/group_role_handlers.go`, `cloud/internal/server/handlers.go`, `cloud/internal/server/server.go`, `cloud/internal/server/platform_services.go`
- Create: `cloud/internal/server/directory_handlers.go`, `cloud/internal/server/directory_test.go`

**Interfaces:**
- Consumes: méthodes du Task 2, handlers existants `handlePrincipalGroupsList`, `handleGroupMemberAdd`, `handleRoleAssignCreate`, `allowed`, `s.record`.
- Produces :
  - `UserView` JSON : `{uid,tenantUid,kind,subject,name,email,authSource,groups,localGroups,disabled,hasPassword}` ; `authSource` = `local` si `hasPassword`, sinon `federated`.
  - `GET /api/v1/tenants/{tenant}/directory/principals` → `{items: [{uid,kind,name,email?,description?}]}`.
  - `PATCH /api/v1/tenants/{tenant}/directory/users/{uid}` body `{name?,email?,disabled?}` → 200 `UserView` ; email normalisé, unicité vérifiée sur les autres utilisateurs (`FindUserByEmail`), `subject` jamais modifié.
  - `DELETE /api/v1/tenants/{tenant}/directory/users/{uid}` → 204, 409 si cible = appelant ; si `user.SecretHash == ""` (fédéré) appelle `BlockFederatedUser(tenant, subject, email)` avant `DeletePrincipal` ; un utilisateur local n'est pas bloqué.
  - `POST /api/v1/tenants/{tenant}/directory/users` : noms `groups` validés par `domain.ValidGroupName`, inconnus créés automatiquement puis memberships ajoutés ; appelle `UnblockUserByEmail` pour lever un blocage correspondant à l'email.
  - `POST /api/v1/tenants/{tenant}/groups` : nom validé par `domain.ValidGroupName` (groupes locaux larges).
  - `GET /api/v1/tenants/{tenant}/managedIdentities` → `{items: ManagedIdentityView[]}` ; `ManagedIdentityView` = `{principalId,tenantId,resourceUid,resourceName,clientId,name,groups,roleAssignments}`.
  - `POST /api/v1/tenants/{tenant}/groups/{uid}/members` mappe `store.ErrCycle` → 422 `validation_error`.
  - `server.allowed` utilise `Store.EffectiveGroups` pour résoudre les attributions par nom de groupe (y compris groupes imbriqués), sans régression sur les claims.
  - `POST /api/v1/tenants/{tenant}/roleAssignments` valide l'existence et l'appartenance au tenant du principal ciblé (tout kind), et l'existence/appartenance du scope (tenant = tenant courant, projet, groupe de ressources, ressource du tenant) → 422 sinon.

- [ ] **Step 1: Write the failing integration test** `TestDirectoryCRUDManagedIdentityMembershipAndRBAC` dans `cloud/internal/server/directory_test.go` :
  - créer user avec `groups:["admins"]` sans créer le groupe au préalable → 201, groupe `admins` auto-créé, `localGroups` contient `admins`, `authSource=="local"` ;
  - créer un groupe `"Platform Admins"` → 201, `"bad/group"` → 422 ;
  - `PATCH` nom/email/disabled → 200, `subject` inchangé ; `PATCH` vers email existant → 409 ; `DELETE` de soi-même (`owner` token) → 409 ; `DELETE` de l'utilisateur → 204 ;
  - créer un utilisateur fédéré (sans mot de passe via store/API), le supprimer via API puis vérifier `IsUserBlocked` vrai ; recréer un utilisateur local avec le même email via API → 201 et blocage levé (`IsUserBlocked` faux) ;
  - `GET /directory/principals` contient user/groupe/service principal/identité managée ; reader obtient 403 sur `POST/DELETE` ;
  - créer un projet/groupe de ressources/ressource via `e.do("PUT", resourcePath, ...)` avec `testProvider`, activer `PUT .../identity` pour obtenir `principalId` et `identityKey` ; `GET /managedIdentities` contient l'identité ; l'ajouter au groupe `admins` → 201 ; ajouter un cycle de groupes → 422 ;
  - attribuer `reader` directement à l'identité managée → 201 ; obtenir un jeton via `POST /api/v1/identity/token` `{resourceUid,key}` puis `GET /api/v1/catalog` → 200 ; retirer l'attribution → 403 ;
  - attribuer un rôle à un `principalUid` inexistant → 422 ; attribuer avec un scope projet inexistant → 422 ; supprimer un groupe supprime ses attributions.
- [ ] **Step 2: Run test to verify it fails**

```bash
cd cloud && go test ./internal/server -run TestDirectoryCRUDManagedIdentityMembershipAndRBAC -v
```

Expected: FAIL (routes/champs manquants).

- [ ] **Step 3: Implement handlers and routes**
  - `local_users.go` : vue enrichie `authSource`, création auto-groupes via helper `ensureLocalGroup(ctx, tenantUID, name)` validant `ValidGroupName` + `UnblockUserByEmail`, `PATCH` (email unique via `FindUserByEmail`, subject stable, disabled), `DELETE` (blocage si `user.SecretHash == ""` avant suppression), audit `directory.users.update`, `directory.users.delete`, `directory.groups.autocreate`.
  - `directory_handlers.go` : `handleDirectoryPrincipalsList`, `handleManagedIdentitiesList` (joindre `Store.GetResource` pour `resourceName`, `EffectiveGroups`, `ListRoleAssignmentsFor`).
  - `group_role_handlers.go` : `GroupView` garde `members` ; ajouter `source` (`local`/`mixed` si un principal du tenant porte le même nom dans `groups`), `POST /groups` utilise `ValidGroupName`, mapper `ErrCycle` → 422, audit `groups.member.add/remove`.
  - `handlers.go` : valider le principal de `handleRoleAssignCreate` via `GetPrincipal` (même tenant) et le scope selon son type via `GetProject`, `GetResourceGroup`/store org, `GetResource` ; 422 sinon.
  - `server.go` : ajouter les routes, mettre à jour `handleOpenAPI`, remplacer la résolution directe des groupes par `EffectiveGroups` dans `allowed`.
  - `platform_services.go` : capacités identity `directory-crud`, `managed-identity-groups`, `group-role-mapping` (les autres ajoutées au Task 4).
- [ ] **Step 4: Run tests to verify they pass**

```bash
cd cloud && go test ./internal/server ./internal/store -v
```

Expected: PASS (tous les tests existants inclus).

- [ ] **Step 5: Commit**

```bash
git add cloud/internal/server cloud/internal/store
git commit -m "feat(directory): add complete directory API and managed identity access"
```

---

### Task 4: API rôles/mappings d'application, claims `roles` et client OIDC `minicloud-cli`

**Files:**
- Create: `cloud/internal/server/app_role_handlers.go`, `cloud/internal/server/app_roles_test.go`
- Modify: `cloud/internal/store/oauth.go`, `cloud/internal/server/oauth_client_handlers.go`, `cloud/internal/server/identity_provider_handlers.go`, `cloud/internal/server/oidc_handlers.go`, `cloud/internal/server/identity_handlers.go` (si nécessaire), `cloud/internal/server/server.go`, `cloud/internal/server/platform_services.go`, `cloud/internal/bootstrap/bootstrap.go`, `cloud/internal/auth/idp.go`

**Interfaces:**
- Consumes: store Task 1, `EffectiveGroups` Task 2, handlers OAuth existants `handleIdentityToken`, `handleIdentityUserinfo`, `handleIdentityIntrospect`, `handleIdentityAuthorize`.
- Produces :
  - Routes sous `/api/v1/tenants/{tenant}/applications/{clientId}` : `GET/POST roles`, `DELETE roles/{role}`, `GET/POST roleMappings`, `DELETE roleMappings/{group}/{role}` ; validation rôle `^[A-Za-z][A-Za-z0-9._-]{0,63}$`, groupe trimé non vide ≤128 ; lecture `settings/read`, écriture `rbac/manage`.
  - `(*Server).appRolesFor(ctx context.Context, tenantUID, clientID, principalUID string) ([]string, error)`.
  - `auth.IdentityProvider.SignIDToken(issuer, clientID string, principal Principal, nonce string, roles []string, ttl time.Duration) (string, error)` (ajout du claim `roles` seulement si non vide).
  - `EnsureCLIClient(ctx, tenantUID)` dans `store/oauth.go` : client id `minicloud-cli`, nom `MiniCloud CLI`, public, trusted, redirect `http://127.0.0.1:53682/callback`, scopes `openid profile email groups offline_access api://minicloud/all api://minicloud/.default` ; supprimable impossible (409) ; assuré par bootstrap, `handleApplicationsList`, `handleApplicationGet`, `lookupOAuthClient`.

- [ ] **Step 1: Write the failing integration test** `TestAppRolesMappingsClaimsAndBuiltinCLIClient` dans `cloud/internal/server/app_roles_test.go` :
  - créer une application confidentielle et des rôles `admin`/`reader` ; tester rôle invalide `bad role` → 422, doublon → 409, mapping vers rôle inexistant → 422, mapping `admins -> admin` → 201 ; reader obtient 403 en écriture ;
  - créer un utilisateur local dans le groupe `admins`, obtenir un code authorization_code + PKCE (aider avec un helper local de test réutilisant `auth.NewRandomToken`/`auth.PKCEChallenge`), échanger : décoder l'ID token (helper `jwtPayload`), vérifier `claims["roles"] == ["admin"]` et `groups` contient `admins` ; appeler userinfo/introspect et vérifier `roles`/`groups` ;
  - supprimer le mapping ou retirer l'utilisateur du groupe, utiliser le refresh token : le nouvel ID token ne contient plus `roles` (ou rôle retiré) ;
  - `GET /applications` contient `minicloud-cli`, `DELETE` dessus → 409, authorize avec redirect loopback CLI → 200 page de connexion/SSO ;
  - contrat public : les réponses `GET /directory/users`, `GET /groups`, `GET /managedIdentities`, `GET /applications` et scopes/mappings ne contiennent aucun champ/détail de composant externe (`ldap`, `lldap`, nom de fournisseur OIDC, `backend`, `image`, URL amont) ; les champs restent les concepts MiniCloud (`authSource` générique, `groups`, `roles`, `clientId`, `scopes`) ;
  - utilisateur existant désactivé (`disabled=true`) : le callback OIDC fédéré simulé refuse la connexion (403) et ne réactive pas l'utilisateur ; un login fédéré réussi resynchronise uniquement les groupes claims sans écraser nom/email édités localement (via `SyncFederatedUserGroups`) ; un utilisateur fédéré supprimé est bloqué : le callback OIDC avec son subject retourne 403 jusqu'à recréation d'un utilisateur avec le même email.
- [ ] **Step 2: Run test to verify it fails**

```bash
cd cloud && go test ./internal/server -run TestAppRolesMappingsClaimsAndBuiltinCLIClient -v
```

Expected: FAIL.

- [ ] **Step 3: Implement handlers, token resolution and built-in client**
  - `app_role_handlers.go` : CRUD + audit `applications.roles.*`, `applications.roleMappings.*` ; renvoyer les codes 201/204/409/422 attendus.
  - `server.go` : routes, OpenAPI, `appRolesFor` ; `allowed` inchangé au-delà du Task 3.
  - `identity_provider_handlers.go` : à l'échange de code et au refresh, calculer groupes effectifs du principal, appeler `appRolesFor`, mettre à jour `Principal.Groups`, signer l'ID token avec les rôles ; userinfo ajoute `groups`/`roles` si non vides ; introspection (access token et refresh token) ajoute `groups`/`roles` si non vides.
  - `oidc_handlers.go` : dans le callback externe, résoudre le tenant (utilisateur existant ou premier tenant), vérifier `IsUserBlocked(tenant, subject, email)` → 403 avant tout provisioning ; si un utilisateur existe par `subject` ou à défaut par email, vérifier `Disabled` → 403 puis `SyncFederatedUserGroups` (n'écrase pas nom/email) ; sinon créer via `UpsertUserBySubject` seulement pour un nouvel utilisateur non bloqué.
  - `auth/idp.go` : nouvelle signature `SignIDToken` et payload `roles` conditionnel.
  - `store/oauth.go` : `EnsureCLIClient` ; protéger `minicloud-cli` dans `DeleteOAuthClient` ; `bootstrap` assure les deux clients pour chaque tenant ; `platform_services.go` ajoute capacités `app-roles`, `group-role-mapping` et endpoints applications.
- [ ] **Step 4: Run tests to verify they pass**

```bash
cd cloud && go test ./internal/server ./internal/store ./internal/auth -v
```

Expected: PASS (tous tests existants + nouveaux).

- [ ] **Step 5: Commit**

```bash
git add cloud/internal/server cloud/internal/store/oauth.go cloud/internal/bootstrap/bootstrap.go cloud/internal/auth/idp.go
git commit -m "feat(identity): issue application roles from group mappings and add CLI client"
```

---

### Task 5: Socle CLI `minicloud` — config, sorties, parsing et commande version

**Files:**
- Create: `cloud/cmd/minicloud/main.go`
- Create: `cloud/internal/cli/config.go`, `cloud/internal/cli/output.go`, `cloud/internal/cli/app.go`, `cloud/internal/cli/system.go`
- Create: `cloud/internal/cli/config_test.go`, `cloud/internal/cli/output_test.go`, `cloud/internal/cli/system_test.go`
- Modify: `cloud/cmd/cloudctl/main.go` (shim vers `cli.RunSystem`)
- Modify: `cloud/README.md` (section CLI à compléter au Task 8)

**Interfaces:**
- Consumes: `github.com/philipota/arp-homelab/cloud/internal/version`, `internal/bootstrap`, `internal/backup`.
- Produces:
  - `type Env struct { Stdin io.Reader; Stdout, Stderr io.Writer; HTTPClient *http.Client; OpenBrowser func(string) error; Getenv func(string) string; Now func() time.Time; ListenAddr string; RedirectURI string; ConfigPath string }`
  - `func Run(args []string, env Env) int` et `main()` qui appelle `os.Exit(cli.Run(os.Args[1:], cli.DefaultEnv()))`.
  - `func RunSystem(args []string, env Env) int` : implémente `bootstrap|backup|restore` avec les packages internes ; `cloud/cmd/cloudctl/main.go` délègue à `cli.RunSystem(os.Args[1:], cli.DefaultEnv())` ; `minicloud system <cmd>` appelle la même fonction.
  - `type Profile struct { Server, Tenant, Subscription, ClientID, ClientSecret, AccessToken, RefreshToken, AuthMethod string; ExpiresAt time.Time }`
  - `type Config struct { CurrentProfile string; Profiles map[string]Profile }`
  - `func ConfigPath(getenv func(string) string) string`, `func LoadConfig(path string) (Config, error)`, `func SaveConfig(path string, cfg Config) error`.
  - `type Table struct { Columns []string; Rows [][]string }`, `func WriteOutput(w io.Writer, format string, value any, table *Table) error`.
  - `func ExtractGlobals(args []string) (globals Globals, rest []string, err error)` avec `Globals{Profile, Tenant, Subscription, Output string}` ; flags globaux `--profile`, `--tenant`, `--subscription`, `--output/-o`.

- [ ] **Step 1: Write failing tests** :
  - `TestConfigSavePermissionsAndResolution` : `SaveConfig` crée répertoire `0700`/fichier `0600` (vérifier `os.Stat`), `LoadConfig` relit, profil courant résolu, config absente retourne config vide sans erreur.
  - `TestOutputJSONTableTSV` : `WriteOutput` dans un `bytes.Buffer` pour `json` contient `"uid": "u1"` indenté ; `table` aligne colonnes ; `tsv` contient `"UID\tNAME\nu1\tAlice\n"`.
  - `TestGlobalFlagsAndVersion` : `ExtractGlobals([]string{"resource","list","--output","table","--profile","dev"})` retourne `Output=table`, `Profile=dev`, `rest=["resource","list"]` ; `Run([]string{"version"}, env)` écrit `version.Version` et retourne 0 ; commande inconnue écrit usage sur stderr et retourne 2.
  - `TestSystemCommandsExposedInUnifiedCLI` : `Run([]string{"system","--help"}, env)` liste `bootstrap`, `backup`, `restore` et retourne 0 ; `Run([]string{"system","bootstrap","--state-dir",dir,"--listen","127.0.0.1:0","--public-url","http://127.0.0.1:8443"}, env)` crée l'état bootstrap (`setup.token`/DB) et retourne 0 ; `RunSystem([]string{"--version"}, env)` écrit `version.Version` ; les args inconnus retournent 2 ; le code de `cloud/cmd/cloudctl` n'a plus de logique bootstrap/backup/restore dupliquée.
- [ ] **Step 2: Run tests to verify they fail**

```bash
cd cloud && go test ./internal/cli -v
```

Expected: FAIL (package absent).

- [ ] **Step 3: Implement scaffold and unified system commands**
  - `config.go` : résolution `MINICLOUD_CONFIG` (via `Getenv`), `XDG_CONFIG_HOME`, `HOME` ; écriture atomique via fichier temporaire dans le répertoire puis `Chmod(0600)`/`Rename` ; jamais de log de contenu.
  - `output.go` : `encoding/json` indenté ; `text/tabwriter` pour table ; tsv avec en-tête ; format inconnu retourne erreur.
  - `app.go` : `DefaultEnv`, arbre de commandes simple (helpers `command`/`leaf`), help/usage, dispatch, `version`, `system` (délègue à `RunSystem`), code de sortie 2 pour usage, 1 pour erreur d'exécution, 0 succès.
  - `system.go` : reprendre exactement les implémentations existantes de `cloud/cmd/cloudctl/main.go` (`bootstrap`, `backup`, `restore`, `--version`), en écrivant sur `env.Stdout`/`env.Stderr` ; `cloud/cmd/cloudctl/main.go` devient uniquement `os.Exit(cli.RunSystem(os.Args[1:], cli.DefaultEnv()))`.
  - Sortie bootstrap/restauration : conserver le JSON indenté/les messages actuels ; aucune logique métier dupliquée entre les deux binaires.
- [ ] **Step 4: Run tests to verify they pass**

```bash
cd cloud && go test ./internal/cli -v && go test ./internal/bootstrap ./internal/backup
```

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add cloud/cmd/minicloud cloud/cmd/cloudctl cloud/internal/cli
git commit -m "feat(cli): unify minicloud cloud and system commands"
```

---

### Task 6: CLI authentification, profils et client API avec refresh

**Files:**
- Create: `cloud/internal/cli/login.go`, `cloud/internal/cli/client.go`
- Create: `cloud/internal/cli/login_test.go`, `cloud/internal/cli/client_test.go`
- Modify: `cloud/internal/cli/app.go` (commandes `login`, `logout`)

**Interfaces:**
- Consumes: Task 5 config/output/Run/Env ; `cloud/sdk/go/minicloudauth` (`New`, `PKCE`, `AuthCodeURL`, `Exchange`, `Refresh`, `ClientCredentials`, `UserInfo`).
- Produces:
  - `runLogin(ctx context.Context, env *Env, globals Globals, args []string) error` : flags `--server`, `--tenant`, `--profile`, `--no-browser`, `--service-principal`, `--client-id`, `--client-secret` (ou `MINICLOUD_CLIENT_SECRET`) ; callback local sur `env.ListenAddr` (défaut `127.0.0.1:53682`) et `env.RedirectURI` (défaut `http://127.0.0.1:53682/callback`).
  - `type APIClient struct { Server, Tenant, Subscription, Token string; HTTP *http.Client; ConfigPath, ProfileName string; Config *Config }`
  - `func NewAPIClient(env *Env, globals Globals) (*APIClient, error)`
  - `func (c *APIClient) Do(ctx context.Context, method, path string, body any, out any) error` ; `func (c *APIClient) EnsureToken(ctx context.Context) error` ; `type APIError struct { Status int; Code, Message string }` avec `Error() string` sans secret.
  - `runLogout(env *Env, globals Globals, args []string) error`.

- [ ] **Step 1: Write failing tests** :
  - `TestServicePrincipalLoginRefreshAndAPIError` : serveur httptest simulant `POST /identity/acme/v1/token` (`client_credentials` puis `refresh_token`) et `GET /api/v1/me` ; `Run(["login","--service-principal","--server",ts.URL,"--tenant","acme","--client-id","cid","--client-secret","csecret","--profile","p1"], env)` écrit config `0600`, `Profile.AuthMethod=="service_principal"`, stdout ne contient ni `csecret` ni le jeton ; une requête API avec `ExpiresAt` passé déclenche `refresh_token` et sauvegarde le nouveau jeton ; une erreur API 403 est retournée avec `Status=403`/message et sans jeton dans le texte.
  - `TestLoopbackLoginFlowAndLogout` : serveur fake `/identity/acme/v1/.well-known/openid-configuration`, `/token`, `/api/v1/me` ; `Env.OpenBrowser` récupère l'URL d'autorisation et fait une requête GET sur le callback local avec `code=code-1&state=<state>` ; vérifier `Profile.AuthMethod=="pkce"`, `RefreshToken` stocké, `Logout` supprime le profil.
- [ ] **Step 2: Run tests to verify they fail**

```bash
cd cloud && go test ./internal/cli -run 'TestServicePrincipalLoginRefreshAndAPIError|TestLoopbackLoginFlowAndLogout' -v
```

Expected: FAIL.

- [ ] **Step 3: Implement login/client**
  - Login PKCE : créer `minicloudauth.New` avec issuer `server + "/identity/" + url.PathEscape(tenant) + "/v1"`, `ClientID: "minicloud-cli"`, `RedirectURI` ; générer state/nonce aléatoires base64url ; lancer `http.Server` sur `ListenAddr` avec handler `/callback` (valider `state`, écrire page HTML courte « Connexion terminée », envoyer résultat sur channel, timeout 5 min) ; construire `AuthCodeURL` ; appeler `OpenBrowser` (ou imprimer URL si `--no-browser`) ; échanger ; appeler `/api/v1/me` avec Bearer ; sauvegarder profil. Mode service principal : `ClientCredentials(ctx, []string{"api://minicloud/all"})`, sauvegarder `ClientID`/`ClientSecret` et profil ; ne jamais écrire le secret dans stdout/stderr.
  - Client API : charger config, résoudre profil courant/flag, surcharger server/tenant/subscription via globals ; `EnsureToken` si `accessToken` vide/expirant (<60s) : refresh via SDK `Refresh` si `refreshToken`, sinon service principal `ClientCredentials` avec le secret stocké, sinon erreur `minicloud login requis` ; sauvegarder après refresh ; requêtes JSON avec `Authorization: Bearer`, `Content-Type: application/json`, lecture enveloppe d'erreur `{error:{code,message}}` → `APIError` ; `Do` décode `out` si non nil.
- [ ] **Step 4: Run tests to verify they pass**

```bash
cd cloud && go test ./internal/cli -v
```

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add cloud/internal/cli
git commit -m "feat(cli): add minicloud login, profiles and API token refresh"
```

---

### Task 7: CLI commandes ressources, organisation et plateforme

**Files:**
- Create: `cloud/internal/cli/commands_core.go`, `cloud/internal/cli/commands_core_test.go`
- Modify: `cloud/internal/cli/app.go` (enregistrer les commandes)

**Interfaces:**
- Consumes: `APIClient.Do`, `WriteOutput`, `Table`, globals `--tenant`, `--subscription`.
- Produces les commandes (flags exacts) :
  - `subscription list`, `subscription create --name N`, `subscription delete <ref> --yes`
  - `project list`, `project create --name N [--subscription S]`, `project delete <name> --yes`
  - `resource-group list --project P`, `resource-group create --project P --name N`, `resource-group delete --project P --name N --yes`
  - `resource list [--project P] [--group G] [--type T] [--query Q]`, `resource show <uid>`, `resource create --project P --group G --provider P --type T --name N [--plan small] [--spec JSON|@file]`, `resource delete <uid> --yes`, `resource action <uid> <action> [--params JSON]`, `resource secret reveal <uid> <secret>`, `resource secret rotate <uid> <secret>`, `resource lock set --project P --group G --name N --kind CanNotDelete|ReadOnly`, `resource lock delete --project P --group G --name N`, `resource identity show|enable|delete` (coordonnées projet/groupe/provider/type/name), `terraform export --scope tenant|project|group|resource [coordonnées] [--output-file FILE]`
  - `notify message list --resource <uid>`, `notify message publish --resource <uid> --message M [--title T] [--channel C]`
  - `platform service list`, `catalog list`, `settings list`, `settings get <section>`, `settings set <section> --file FILE`, `settings plan <section> --file FILE`, `audit list --project P`, `operations list --project P`, `operations show <id>`, `operations run <id>`
  - `role list`, `role create --name N --permissions a,b`, `role delete <name> --yes`
  - Les commandes ciblant une ressource par UID (`delete`, `action`, `secret`, `identity`) appellent `GET /api/v1/tenants/{tenant}/resources/{uid}` pour récupérer `project`, `resourceGroup`, `provider`, `type`, `name` puis construisent le chemin qualifié existant.
  - Suppression : si `--yes` absent et `stdin` non-TTY/ou flag absent, retourner erreur explicite `--yes requis` sans appel HTTP. Dans les tests, `Env.Stdin` est un `bytes.Reader` donc non interactif.
  - Tables : colonnes stables par commande (ex. `resource list` : `UID`, `NAME`, `TYPE`, `STATE` ; `project list` : `UID`, `NAME`, `SUBSCRIPTION` ; `subscription list` : `UID`, `NAME`, `STATE` ; `notify message list` : `INDEX`, `TITLE`, `MESSAGE`, `CREATEDAT`).
  - `resource secret reveal` imprime la valeur du secret (sortie explicite demandée) et rien d'autre ; les erreurs/autres commandes n'impriment jamais de secret.

- [ ] **Step 1: Write failing tests** :
  - `TestCoreCommandsRequestMappingAndOutput` : serveur httptest enregistre method/path/query/body et renvoie des JSON fixtures ; tester au moins `subscription list`, `project create --name prod --subscription sub1`, `resource list --project prod --query api`, `resource create` résout le chemin `PUT /api/v1/tenants/acme/projects/{project}/resourceGroups/{group}/providers/{provider}/{type}/{name}` avec `plan`/`spec`, `resource delete` résout d'abord le GET ressource puis DELETE du chemin qualifié, `settings get identity`, `role create`, et `resource delete` sans `--yes` n'appelle aucun endpoint et retourne exit 1 ; tester `--output table` et `--output tsv` sur `subscription list`.
  - `TestExtendedCoreCommands` : `resource secret reveal` appelle `POST .../secrets/{secret}/reveal` et imprime la valeur ; `resource lock set` met `PUT .../locks/{name}` body `{kind}` ; `notify message publish` poste `{title,message,channel}` sur `/api/v1/notify/{uid}/messages` ; `terraform export --scope tenant` appelle `GET /api/v1/tenants/acme/terraform` et écrit le HCL ; `settings plan` poste sur `/api/v1/settings/{section}/plan`.
- [ ] **Step 2: Run tests to verify they fail**

```bash
cd cloud && go test ./internal/cli -run 'TestCoreCommandsRequestMappingAndOutput|TestExtendedCoreCommands' -v
```

Expected: FAIL.

- [ ] **Step 3: Implement commands**
  - Utiliser `flag.NewFlagSet` par commande ; `--spec` accepte `@file` (lecture fichier) ou JSON inline ; `--params` idem pour actions ; construire les chemins avec `url.PathEscape` pour noms/UID segmentés ; query `url.Values` ; `settings set` lit le JSON fichier et appelle `PUT /api/v1/settings/{section}` avec `If-Match` fourni par `GET` précédent (ou flag `--version`) ; `settings plan` poste le fichier JSON ; audit/operations utilisent `/api/v1/tenants/{tenant}/projects/{project}/audit|operations` ; operations run `POST /api/v1/operations/{id}/run`.
  - Helper `resolveResourceCoords(ctx, uid) (project, group, provider, typ, name string, err error)` via `GET /api/v1/tenants/{tenant}/resources/{uid}`.
  - Locks/secrets/identity utilisent les coordonnées qualifiées et les endpoints existants ; Terraform choisit le chemin selon `--scope` et écrit le corps texte brut ou dans `--output-file` ; Notify utilise `/api/v1/notify/{uid}/messages` ; `secret reveal` écrit uniquement la valeur du champ `value` sur stdout.
- [ ] **Step 4: Run tests to verify they pass**

```bash
cd cloud && go test ./internal/cli -run 'TestCoreCommandsRequestMappingAndOutput|TestExtendedCoreCommands' -v
```

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add cloud/internal/cli
git commit -m "feat(cli): add resource, organisation and platform commands"
```

---

### Task 8: CLI commandes identité, applications et rôles + documentation CLI

**Files:**
- Create: `cloud/internal/cli/commands_identity.go`, `cloud/internal/cli/commands_identity_test.go`
- Modify: `cloud/internal/cli/app.go`
- Modify: `cloud/README.md` (section CLI `minicloud`, auth/profils, exemples)

**Interfaces:**
- Consumes: endpoints Task 3/4 + existants.
- Produces commandes :
  - `identity user list`, `identity user create --name N --email E --password-stdin|--password VALUE [--groups a,b]`, `identity user update <uid> [--name N] [--email E] [--disabled=true|false]`, `identity user delete <uid> --yes`, `identity user password <uid> --password-stdin`
  - `identity principal list`
  - `identity group list`, `identity group create --name N`, `identity group delete <uid> --yes`, `identity group members list <groupUid>`, `identity group members add <groupUid> --principal UID`, `identity group members remove <groupUid> <principalUid>`
  - `identity application list`, `identity application show <clientId>`, `identity application create --name N --redirect-uri URI [--redirect-uri URI...] [--scopes a,b] [--public] [--trusted]`, `identity application delete <clientId> --yes`, `identity application rotate-secret <clientId>`
  - `identity application role list <clientId>`, `... role add <clientId> <role> [--description D]`, `... role delete <clientId> <role>`
  - `identity application mapping list <clientId>`, `... mapping add <clientId> --group G --role R`, `... mapping delete <clientId> --group G --role R`
  - `identity service-principal list|create --name N|delete <uid> --yes`
  - `identity managed-identity list`
  - `identity role-assignment list`, `identity role-assignment create --principal UID --role R --scope-type T --scope-uid UID`, `identity role-assignment delete <uid> --yes`
- `identity user create --password-stdin` lit une ligne du stdin (trim `\r\n`) ; `--password` est accepté mais documenté comme déconseillé dans l'historique shell. Les secrets créés une seule fois (application create `clientSecret`, SP create `clientSecret`) sont affichés comme la réponse API ; tous les autres champs sensibles ne sont jamais imprimés.

- [ ] **Step 1: Write failing tests** `TestIdentityCommandsRequestBodiesAndRedaction` :
  - serveur httptest enregistre les requêtes ; tester `identity user create` avec `--password-stdin`, body contient `password` et `groups`, réponse ne fuit pas dans les logs de test ; `identity user update` PATCH ; `identity user delete` refusé sans `--yes` ;
  - `identity group members add` body `{"principalUid":"..."}` ; `identity managed-identity list` appelle `GET /managedIdentities` ;
  - `identity application role add` POST body `{"role":"admin","description":"..."}` ; `identity application mapping add` POST `{"group":"admins","role":"admin"}` ; `mapping delete` appelle le bon path URL-encodé ; `rotate-secret` affiche le secret une fois ;
  - vérifier exit code 1 sur erreur API et absence du mot de passe/jeton dans stdout/stderr.
- [ ] **Step 2: Run test to verify it fails**

```bash
cd cloud && go test ./internal/cli -run TestIdentityCommandsRequestBodiesAndRedaction -v
```

Expected: FAIL.

- [ ] **Step 3: Implement identity commands and README**
  - flags/liaisons exactes ; tableaux stables (`user list`: `UID`,`NAME`,`EMAIL`,`GROUPS`,`TYPE` ; `group list`: `UID`,`NAME`,`MEMBERS` ; applications: `CLIENTID`,`NAME`,`TYPE` ; roles: `ROLE`,`DESCRIPTION` ; mappings: `GROUP`,`ROLE` ; managed identities: `PRINCIPALID`,`RESOURCE`,`NAME`).
  - README : build `go build ./cmd/minicloud`, `minicloud login --server ... --tenant ...`, mode service principal, exemples mapping `group -> role`, profils/config `0600`, sorties, opérations locales `minicloud system bootstrap|backup|restore` et mention que `cloudctl` est un alias de compatibilité ; rappeler que le CLI ne parle qu'à l'API MiniCloud et jamais à un composant externe.
- [ ] **Step 4: Run tests to verify they pass**

```bash
cd cloud && go test ./internal/cli -v && go vet ./internal/cli
```

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add cloud/internal/cli cloud/README.md
git commit -m "feat(cli): add identity, application role and mapping commands"
```

---

### Task 9: Portail — shell épuré, 5 entrées, routeur, API client et composants partagés

**Files:**
- Create: `cloud/portal/src/lib/portalApi.ts`, `cloud/portal/src/lib/portalTypes.ts`, `cloud/portal/src/lib/portalRoutes.ts`
- Create: `cloud/portal/src/lib/components/Sidebar.svelte`, `Topbar.svelte`, `ScreenHeader.svelte`, `Drawer.svelte`, `ConfirmDialog.svelte`, `DataTable.svelte`, `EmptyState.svelte`, `ErrorState.svelte`, `Tabs.svelte`
- Modify: `cloud/portal/src/lib/Portal.svelte` (shell/auth/contexte/routeur seulement)
- Modify: `cloud/portal/src/app.css` (tokens plats, accent unique, grille 8px, mobile)

**Interfaces:**
- Consumes: API `/api/v1/*`, auth login/service principal, CSRF `X-CSRF-Token`, session cookie.
- Produces:
  - `portalRoutes.ts` : `type Route` avec `{name, params}` pour les écrans de la spec ; `parseLocation(pathname, search): Route` ; `routeToPath(route): string` ; `legacyRedirect(pathname, search): string | null` pour `/architecture`, `/projects`, `/catalog`, `/platform`, `/settings`, `/identity`, `/activity`.
  - `portalApi.ts` : `class PortalApi { get<T>(path); post<T>(path, body?); put<T>(path, body?); patch<T>(path, body?); del(path) }` avec injection `fetchImpl`, bearer, CSRF, enveloppe `ApiError {status, code, message}`.
  - Shell : sidebar exactement 5 boutons (labels de la spec), topbar titre + recherche globale + menu compte compact (tenant, souscription, déconnexion) ; redirects legacy via `history.replaceState`/routeur ; suppression des actions secondaires du topline vers menu contextuel.
  - `Drawer.svelte` props `{open, title, onclose, children}` : `role="dialog"`, `aria-modal="true"`, focus initial, piège Tab, Escape, restauration focus.
  - `DataTable.svelte` props `{columns: string[], rows}` pour listes 4 colonnes max ; `Tabs.svelte` accessible `role="tablist"`.

- [ ] **Step 1: Verify baseline failure state** : noter que les routes `/identity` etc. existent encore et que le shell a 9 entrées ; `npm run check` passe avant refactor (baseline).
- [ ] **Step 2: Implement shell and shared components** :
  - réécrire `app.css` en tokens plats (supprimer `radial-gradient`, `linear-gradient`, ombres décoratives ; accent unique ; `--space-*` multiples de 8 px ; focus-visible ; breakpoint mobile sidebar en drawer/bouton menu ; boutons min 44px mobile).
  - `Portal.svelte` garde : état auth/login, `me`, `tenant`, `subscription`, `tenantResources`, `platformServices`, `projects`, chargement contexte, `refreshAll`, `logout`, gestion `notice/error` ; délègue le rendu des écrans à des slots/composants selon `Route`.
  - `Sidebar.svelte` : 5 entrées + état actif `aria-current="page"` ; `Topbar.svelte` : titre, recherche, menu compte ; menus contextuels accessibles.
  - Login : carte plate sans dégradé, un seul bouton principal `Se connecter avec MiniCloud Identity`, service principal replié derrière « Connexion service principal » (repli `<details>` ou toggle), erreurs inline.
- [ ] **Step 3: Verify build/typecheck** :

```bash
cd cloud/portal && PATH=/tmp/opencode/tools/node-v22.20.0-linux-x64/bin:$PATH npm run check && npm run build
```

Expected: 0 erreur, 0 avertissement ; les composants d'écran référencés par `Portal.svelte` compilent (créer des écrans placeholder minimaux si nécessaire avant les Tasks 10–12).

- [ ] **Step 4: Commit**

```bash
git add cloud/portal/src
git commit -m "refactor(portal): add flat shell, five-entry navigation and shared UI primitives"
```

---

### Task 10: Portail — écrans Accueil, Ressources et Organisation

**Files:**
- Create: `cloud/portal/src/lib/screens/OverviewScreen.svelte`, `ResourcesScreen.svelte`, `ResourceCreateScreen.svelte`, `ResourceDetailScreen.svelte`, `ArchitectureScreen.svelte`, `OrganizationSubscriptionsScreen.svelte`, `OrganizationProjectsScreen.svelte`, `OrganizationProjectScreen.svelte`
- Modify: `cloud/portal/src/lib/Portal.svelte` (brancher état/actions existants sur les nouveaux écrans, réutiliser `Architecture.svelte`)
- Modify: `cloud/portal/src/app.css` (styles spécifiques minimaux)

**Interfaces:**
- Consumes: `portalApi`, routes Task 9, endpoints existants (`/tenants/{t}/resources`, `/projects`, `/resourceGroups`, `/architecture`, `/catalog`, `/operations`, `/audit`).
- Produces les écrans de la spec :
  - Accueil : 4 blocs max (périmètre actif, ressources récentes, opérations récentes, erreurs/échecs à traiter), action principale `Créer une ressource` vers `/resources/new` ; liens lignes vers fiche/activité.
  - Explorateur : recherche + filtre type/état, tableau 4 colonnes (nom, type, état, groupe), action principale `Créer une ressource` ; lignes ouvrent `/resources/:uid` ; état vide avec CTA ; filtres avancés repliés.
  - Créer : sélection type/catalogue, formulaire nom/plan/essentiel, options avancées (`spec` JSON) repliées, action unique `Créer la ressource`, état busy/succès avec lien fiche, erreurs 422.
  - Fiche ressource : en-tête nom/type/état, onglets `Vue d'ensemble`, `Actions`, `Secrets`, `Accès & identité`, `Activité` ; action principale `Exécuter une action` (drawer ou section) ; actions secondaires dans menu ; secrets révélés à la demande ; identité managée affichée avec principalId/clientId/clé bootstrap une fois ; suppression avec confirmation.
  - Architecture : réutiliser `Architecture.svelte` dans l'écran, inspecteur compact, action principale `Ouvrir la ressource sélectionnée`, bascule logique/cloud.
  - Souscriptions/Projets/Projet : listes 3–4 colonnes, création en drawer ou formulaire court, suppression confirmée ; projet affiche groupes de ressources et lien vers explorateur filtré.
- Conserver les fonctionnalités existantes (recherche, actions, secrets, rotation, locks/identité, terraform téléchargement depuis menu secondaire) sans ajouter de faux contrôles.

- [ ] **Step 1: Implement screens by moving existing logic out of `Portal.svelte`** ; chaque écran gère loading/empty/error/success et mobile ; pas de dégradé/carte imbriquée.
- [ ] **Step 2: Verify typecheck/build** :

```bash
cd cloud/portal && PATH=/tmp/opencode/tools/node-v22.20.0-linux-x64/bin:$PATH npm run check && npm run build
```

Expected: 0 erreur/avertissement.

- [ ] **Step 3: Browser smoke check (desktop/mobile) via script Playwright local** : se connecter en service principal, visiter `/`, `/resources`, `/resources/new`, une fiche ressource, `/resources/architecture`, `/organization/projects` ; vérifier absence d'erreurs console/page, absence de débordement horizontal, titres et actions visibles, redirection de `/architecture` vers `/resources/architecture`. Corriger tout écart avant commit.
- [ ] **Step 4: Commit**

```bash
git add cloud/portal/src
git commit -m "refactor(portal): split resource and organization screens"
```

---

### Task 11: Portail — écrans Identité & accès (utilisateurs, groupes, applications, rôles, identités managées)

**Files:**
- Create: `cloud/portal/src/lib/screens/IdentityUsersScreen.svelte`, `IdentityGroupsScreen.svelte`, `IdentityApplicationsScreen.svelte`, `IdentityApplicationScreen.svelte`, `IdentityRolesScreen.svelte`, `IdentityManagedIdentitiesScreen.svelte`
- Modify: `cloud/portal/src/lib/Portal.svelte` (branchement des routes et actions), `cloud/portal/src/lib/portalTypes.ts`
- Modify: `cloud/portal/src/app.css`

**Interfaces:**
- Consumes: API directory Task 3, API app roles/mappings Task 4, API existantes applications/servicePrincipals/roleAssignments/roles/groups.
- Produces :
  - Utilisateurs : liste nom/email, groupes, type local/fédéré ; action principale `Créer un utilisateur` (Drawer nom/email/mot de passe/groupes) ; panneau utilisateur avec groupes, modification nom/email/disabled, réinitialisation mot de passe, suppression confirmée (409 si soi-même affiché proprement) ; création/édition via les nouveaux endpoints.
  - Groupes : liste nom/nombre de membres/source ; action principale `Créer un groupe` ; panneau groupe : membres (nom/kind), ajout via sélecteur `GET /directory/principals` incluant utilisateurs, groupes, service principals et **identités managées**, retrait, suppression confirmée (erreur 422 cycle affichée).
  - Applications : liste nom/type/redirects/scopes ; action principale `Enregistrer une application` (Drawer public/confidentiel, redirect URIs, scopes) ; panneau application : configuration repliable (clientId, redirects, scopes, rotation secret, suppression), section `Rôles & groupes` avec rôles applicatifs (ajout/suppression) et mappings `groupe → rôle` (ajout/suppression) ; action principale unique `Ajouter un rôle ou un mapping` ouvrant un Drawer avec choix rôle/mapping.
  - Rôles & attributions : onglets `Attributions` (bénéficiaire, rôle, portée ; action principale `Attribuer un rôle` Drawer avec sélecteur principal tous kinds et scope) et `Rôles` (liste, création de rôle personnalisé, suppression), suppression d'attribution dans menu de ligne avec confirmation.
  - Identités managées : liste ressource/nom/groupes/attributions directes ; action principale `Ajouter un accès` (Drawer choix groupe ou rôle RBAC) ; l'ajout à un groupe utilise l'endpoint members, l'attribution RBAC l'endpoint roleAssignments.
  - Toutes les mutations désactivées pour les utilisateurs sans permission (l'API renvoie 403 ; ne pas afficher d'actions destructives actives pour un reader ; afficher erreur API).
- [ ] **Step 1: Implement screens/drawers with accessible labels and states** ; chaque écran garde ≤7 blocs, listes courtes, pas de formulaires empilés hors Drawer.
- [ ] **Step 2: Verify typecheck/build** :

```bash
cd cloud/portal && PATH=/tmp/opencode/tools/node-v22.20.0-linux-x64/bin:$PATH npm run check && npm run build
```

Expected: 0 erreur/avertissement.

- [ ] **Step 3: Browser verification** : se connecter owner ; créer un utilisateur (groupe auto), un groupe, ajouter une identité managée au groupe, créer un rôle applicatif et un mapping groupe→rôle via l'UI, attribuer un rôle direct à l'identité managée, supprimer un mapping ; vérifier `/identity` redirige `/identity/users`, panneaux focus/Escape, mobile sans overflow, lecteur ne voit pas d'action réussie en écriture (403 géré). Corriger avant commit.
- [ ] **Step 4: Commit**

```bash
git add cloud/portal/src
git commit -m "refactor(portal): split identity screens and expose application role mappings"
```

---

### Task 12: Portail — écrans Plateforme, réglages typés et templates Identity

**Files:**
- Create: `cloud/portal/src/lib/screens/PlatformServicesScreen.svelte`, `PlatformSettingsScreen.svelte`, `PlatformActivityScreen.svelte`
- Modify: `cloud/portal/src/lib/Portal.svelte`, `cloud/portal/src/app.css`, `cloud/portal/src/lib/portalTypes.ts`
- Modify: `cloud/internal/server/identity_provider_handlers.go` (styles des templates login/consentement : surfaces plates, accent unique, pas de dégradé)

**Interfaces:**
- Consumes: `/api/v1/platform/services`, `/api/v1/settings`, `/api/v1/settings/{section}` (ETag + PUT), `/api/v1/tenants/{t}/projects/{p}/operations|audit`, `/api/v1/operations/{id}/run`.
- Produces :
  - Services : liste compacte par catégorie (nom, description courte, endpoints principaux), inspecteur/extension pour liste complète, action principale `Copier l'endpoint sélectionné` ; feedback copié.
  - Réglages : liste des sections à gauche, formulaire à droite généré depuis `schema.properties`/`secretFields` de `GET /settings` (string, integer, boolean, secret vide en écriture seule), action principale `Enregistrer les modifications` avec `If-Match` ETag ; bloc `JSON avancé` replié pour édition brute ; messages conflit 409/erreur.
  - Activité : sélecteur de projet (projets de la souscription active), onglets Opérations/Audit, filtres simples, lignes ouvrant ressource ou drawer détail ; action principale `Relancer l'opération en échec` uniquement si une opération en échec est sélectionnée.
  - Templates Go login/consentement : retirer les gradients/ombres, conserver lisibilité/accessibilité/mobile, un seul bouton principal, bouton secondaire discret.
- [ ] **Step 1: Implement screens and template style** ; conserver les routes `/platform`/`/settings`/`/activity` redirigées par Task 9.
- [ ] **Step 2: Verify typecheck/build/go tests** :

```bash
cd cloud/portal && PATH=/tmp/opencode/tools/node-v22.20.0-linux-x64/bin:$PATH npm run check && npm run build
cd /home/app/github/arp-homelab/cloud && go test ./internal/server -run 'TestMiniCloudIdentity|TestOAuth' -v
```

Expected: PASS.

- [ ] **Step 3: Browser verification** : `/platform/services` copie endpoint, `/platform/settings` charge/édite une section sans exposer de secret, `/platform/activity` bascule opérations/audit, page de connexion/consentement Identity sans gradient et lisible en mobile, clavier/focus OK. Corriger avant commit.
- [ ] **Step 4: Commit**

```bash
git add cloud/portal/src cloud/internal/server/identity_provider_handlers.go
git commit -m "refactor(portal): simplify platform screens and identity login templates"
```

---

### Task 13: Documentation, captures, Graphify et vérification finale

**Files:**
- Modify: `cloud/README.md`, éventuellement `docs/` référencant le portail/CLI ; `docs/screenshots/minicloud-*.png`
- Modify/generated: `graphify-out/*` via `graphify update .`

**Interfaces:**
- Consumes: tout le travail Tasks 1–12.
- Produces : documentation API/CLI/portail à jour, captures finales, vérification complète et commit final.

- [ ] **Step 1: Update documentation** : README cloud (API annuaire, identités managées, rôles applicatifs/mapping, CLI unifié `minicloud` incluant `system bootstrap|backup|restore` et shim `cloudctl`, navigation 5 espaces + redirections, captures, contrats de service et composants externes cachés) ; vérifier absence de noms de fournisseurs cloud commerciaux ou de détails de backends externes dans les textes utilisateur ; mettre à jour la liste des captures référencées (supprimer ou remplacer les références obsolètes).
- [ ] **Step 2: Refresh screenshots** via serveur `cloudd`/environnement de test et Playwright : seeder tenant, utilisateur local, groupes, application avec rôles/mapping, identité managée, ressources, souscription ; capturer desktop 1440×1000 et mobile 390×844 au minimum :
  `minicloud-overview.png`, `minicloud-resources.png`, `minicloud-resource.png`, `minicloud-architecture.png`, `minicloud-organization.png`, `minicloud-identity-users.png`, `minicloud-identity-groups.png`, `minicloud-identity-applications.png`, `minicloud-identity-application-roles.png`, `minicloud-identity-roles.png`, `minicloud-identity-managed-identities.png`, `minicloud-platform-services.png`, `minicloud-settings.png`, `minicloud-activity.png`, `minicloud-identity-login.png`, `minicloud-mobile.png` (adapter les scripts locaux `/tmp/opencode/tools/shot/` ou créer un script jetable hors dépôt). Vérifier chaque image visuellement (aucun texte tronqué/undefined/NaN, pas de débordement, aucun nom interdit) et vérifier dans le navigateur l'absence d'erreurs console/CSP/HTTP inattendues.
- [ ] **Step 3: Run full verification** :

```bash
cd /home/app/github/arp-homelab/cloud && gofmt -w internal sdk cmd && go test ./... && go vet ./...
cd /home/app/github/arp-homelab/cloud/provider-opentofu && PATH=/tmp/opencode/tools/tofu-bin:$PATH go test ./... && go vet ./...
cd /home/app/github/arp-homelab/cloud/portal && PATH=/tmp/opencode/tools/node-v22.20.0-linux-x64/bin:$PATH npm run check && npm run build
cd /home/app/github/arp-homelab && ./scripts/scan-secrets.sh . && graphify update .
```

Expected: toutes les commandes réussissent ; `git status --short` ne contient aucun fichier généré indésirable/secret.

- [ ] **Step 4: Verify unified CLI/API and hidden external components** :
  - `go run ./cmd/minicloud system --help` et `go run ./cmd/cloudctl --version` fonctionnent ; aucun code métier bootstrap/backup/restore ne reste hors de `cloud/internal/cli/system.go` (vérifier `cloud/cmd/cloudctl/main.go`).
  - `go test ./internal/providers -v` (contrats/conformance) passe ; les tests serveur Task 4 vérifient l'absence de détails de composants externes dans les réponses publiques ; `rg` ciblé sur les réponses/fixtures/docs utilisateur ne trouve pas de nom de backend externe ajouté.
  - `git diff --check` propre ; `graphify update .` exécuté.

- [ ] **Step 5: Commit**

```bash
git add cloud docs/screenshots cloud/README.md graphify-out
git commit -m "docs(minicloud): refresh CLI, directory docs, screenshots and graph"
```

---

## Self-Review notes

- Couverture spec : annuaire CRUD/groupes/principaux/identités managées → Tasks 2–3 ; rôles applicatifs/mappings/claims → Tasks 1, 4 ; CLI config/auth/commandes/sorties → Tasks 5–8 ; portail 5 espaces + tous les écrans + templates → Tasks 9–12 ; docs/captures/graphe/vérifications → Task 13.
- Les interfaces nommées dans les tâches ultérieures (`EffectiveGroups`, `UpdateUserProfile`, `ErrCycle`, `EnsureCLIClient`, `SignIDToken(...roles...)`, `APIClient.Do`, `WriteOutput`, `Drawer`, `parseLocation`) sont définies dans les tâches qui les produisent.
- Les cinq points de Review Focus ont chacun un test ou une vérification dédiée : cycles/groupes effectifs (Task 2), nettoyage/auto-suppression (Tasks 2–3), fraîcheur des rôles (Task 4), sécurité config/CLI (Tasks 5–8), permissions/UX/mobile/anciennes URLs (Tasks 9–12).
- Les tâches sont ordonnées par dépendances : backend (1–4), CLI (5–8), portail (9–12), livraison (13). Chaque tâche se termine par un commit testable.
