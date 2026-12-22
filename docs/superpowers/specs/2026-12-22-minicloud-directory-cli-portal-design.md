# MiniCloud — annuaire unifié, rôles applicatifs, CLI `minicloud` et portail épuré

Date : 2026-12-22
Statut : à approuver

## Intention et pourquoi

MiniCloud dispose maintenant d'un control plane Go, de MiniCloud Identity
(OIDC intégré par tenant), d'un registre d'applications OAuth, de groupes et
d'attributions RBAC, ainsi que d'un portail SvelteKit embarqué. Quatre manques
bloquent un usage quotidien :

1. Il n'existe pas de CLI utilisateur comparable à `az` : `cloudctl` ne sert
   qu'à l'exploitation locale (bootstrap, sauvegarde, restauration).
2. L'administration de l'annuaire est incomplète : les utilisateurs locaux
   peuvent être créés mais pas supprimés ni modifiés, et les groupes locaux
   sont modifiables uniquement par quelques endpoints dispersés.
3. Les identités managées sont déjà des `principals` MiniCloud, mais elles ne
   sont ni visibles dans l'annuaire, ni faciles à ajouter à un groupe ou à
   doter d'un droit RBAC direct.
4. Les interfaces du portail sont surchargées : neuf entrées de navigation,
   des écrans qui empilent plusieurs formulaires et panneaux, et aucun endroit
   clair pour définir les rôles d'une application et leur correspondance avec
   les groupes LDAP/OIDC.

L'objectif est de livrer un socle d'identité cohérent **API-first** :
MiniCloud est la seule interface d'administration, les groupes viennent des
groupes locaux MiniCloud et/ou des claims OIDC des IdP fédérés, et aucune
manipulation directe de LLDAP n'est nécessaire. Le CLI et le portail sont deux
clients de la même API.

## Objectifs

- CRUD complet des utilisateurs et groupes MiniCloud par API :
  créer, lister, modifier, supprimer des utilisateurs ; créer, lister,
  supprimer des groupes ; lister, ajouter et retirer des membres.
- Utilisateurs, groupes, groupes imbriqués, service principals et **identités
  managées** sont des principals de premier plan : une identité managée peut
  être membre d'un groupe et/ou recevoir directement une attribution RBAC.
- Les groupes effectifs d'un principal fusionnent les groupes locaux
  (transitifs) et les groupes issus des claims OIDC ; ils sont utilisés par
  le RBAC, le claim `groups`, userinfo et l'introspection.
- Rôles propres à une application OAuth : l'application déclare ses rôles et
  mappe des noms de groupes vers ces rôles ; les rôles résolus sont émis dans
  l'ID token (`roles`), userinfo et l'introspection.
- CLI Go unique `minicloud` : connexion PKCE ou service principal, profils,
  commandes par domaine, sorties `json|table|tsv`, rafraîchissement des jetons,
  couverture des opérations cloud **et** des opérations d'infrastructure
  locale historiquement portées par `cloudctl` (`system bootstrap|backup|restore`).
- API unifiée : toutes les opérations cloud passent par `/api/v1` avec la même
  authentification, le même RBAC, le même audit et la même enveloppe d'erreur ;
  les composants externes utilisés par un service MiniCloud sont des adaptateurs
  internes cachés derrière le contrat MiniCloud et remplaçables sans changement
  d'API, de CLI ni de portail.
- Portail allégé selon le skill `interface-epuree` : navigation à 5 entrées,
  un écran = une question ou une action, listes puis détail, panneaux latéraux
  pour les actions courtes, états chargement/vide/erreur/succès/mobile/clavier.
- Documentation, tests Go/CLI/portail, captures et graphe mis à jour.

## Non-objectifs et anti-objectifs

- **Aucun client LDAP/LLDAP dans MiniCloud**, aucune synchronisation
  d'annuaire, aucun secret de bind LDAP. Les groupes d'un IdP fédéré restent
  des entrées de claims en lecture seule pour l'appartenance.
- Ne pas remplacer MiniCloud Identity par un IdP externe : la fédération OIDC
  externe reste optionnelle et inchangée dans son principe.
- Ne pas ajouter de runtime Node, de dépendance UI externe/CDN ou de framework
  CLI lourd ; le CLI reste en Go et réutilise le SDK Go existant.
- Ne pas utiliser de nom de fournisseur cloud commercial dans le code, l'UI,
  les docs ou les captures. Les commandes reprennent le vocabulaire MiniCloud
  (`tenant`, `subscription`, `project`, `resource`, `identity`).
- Ne pas casser les contrats d'API existants sans compatibilité testée.
- Ne pas exposer les détails d'un composant externe (nom du fournisseur,
  endpoint amont, identifiants internes, schéma de stockage, technologies)
  dans les contrats publics MiniCloud, la documentation utilisateur, le CLI ou
  le portail. Un composant externe doit rester remplaçable par une
  implémentation interne derrière le même contrat de service.
- Ne pas maintenir deux implémentations CLI divergentes : `minicloud` est le
  CLI canonique ; `cloudctl` ne subsiste que comme alias de compatibilité qui
  délègue au même code que `minicloud system …`.

## Contraintes

- Backend Go, SQLite WAL, migrations SQL versionnées ; schéma existant
  `0007_oauth.sql` comme dernière migration.
- Portail SvelteKit/Svelte 5/TypeScript/Tailwind embarqué dans `cloudd`, build
  statique, CSP stricte, aucune ressource externe.
- Toute mutation API passe par le RBAC et produit un événement d'audit sans
  secret. Les réponses ne contiennent jamais `secret_hash`, jetons bruts ou
  mots de passe.
- Les réponses d'erreur gardent l'enveloppe existante
  `{"error":{"code","message","fields","requestId"}}`.
- Unicité des noms : utilisateurs par `(tenant_uid, kind='user', subject)`,
  groupes par `(tenant_uid, kind='group', name)`, applications par
  `(tenant_uid, name)`.
- Les noms de groupes sont comparés après `TrimSpace`, en respectant la casse
  (comportement actuel des groupes MiniCloud ; les claims OIDC sont conservés
  tels quels).
- Textes UI en français ; pas de secret dans les logs, la config versionnée,
  les réponses d'erreur ou les captures.

## Approches considérées

### Annuaire et groupes

1. **Annuaire natif MiniCloud + claims OIDC en lecture seule (retenu)** :
   MiniCloud stocke utilisateurs, groupes locaux et memberships ; les groupes
   reçus d'un IdP fédéré restent dans `principals.groups` et sont fusionnés
   à la résolution. Aucun client LDAP.
2. **Synchronisation directe LLDAP/LDAP** : rejetée, contraire à la demande
   de ne pas manipuler LLDAP et coûteuse (bind, TLS, cache, conflits).
3. **Groupes purement issus des claims** : rejetée, ne permet pas de créer un
   groupe local ni d'y ajouter une identité managée ou un service principal.

### Rôles d'application

1. **Rôles déclarés par application + mapping `groupe → rôle` (retenu)** :
   l'application contrôle ses rôles ; les groupes locaux ou OIDC sont des
   sources de mapping ; le claim `roles` est calculé à l'émission et au
   rafraîchissement.
2. **RBAC MiniCloud uniquement** : rejeté, ne fournit pas de rôles applicatifs
   dans les jetons OIDC.
3. **Affectation utilisateur par utilisateur** : rejetée, ne répond pas au
   besoin de mapping par groupe LDAP/OIDC et devient ingérable.

### CLI

1. **Un seul binaire `minicloud` regroupant usage cloud et exploitation
   locale (retenu)** : les commandes cloud utilisent l'API REST via les
   profils et `cloud/sdk/go/minicloudauth` ; les opérations locales sont sous
   `minicloud system bootstrap|backup|restore` et réutilisent les packages
   internes existants (`internal/bootstrap`, `internal/backup`). `cloudctl`
   devient un shim de compatibilité qui appelle les mêmes fonctions système.
2. **Deux binaires séparés `cloudctl` et `minicloud`** : rejeté, contraire à
   la demande de CLI unifié et source de duplication.
3. **Scripts shell** : rejetés, pas de typage, pas de profils, sorties
   fragiles.

### Connexion CLI

1. **Client OIDC public intégré `minicloud-cli` + PKCE loopback sur le port
   fixe `http://127.0.0.1:53682/callback` (retenu)** : flux navigateur
   standard déjà supporté par MiniCloud Identity ; le client est créé
   automatiquement par tenant, public et trusted, et protégé contre la
   suppression comme `minicloud-portal`.
2. **Device authorization grant RFC 8628** : utile pour SSH mais ajoute un
   nouveau flux IdP complet ; hors périmètre initial.
3. **Mot de passe local dans le CLI** : rejeté, ne respecte pas OIDC/PKCE.

Le mode service principal reste disponible via
`POST /identity/{tenant}/v1/token` (`client_credentials`).

### Portail

1. **Conserver le SPA et la route catch-all, extraire des composants d'écran
   et réorganiser en 5 domaines (retenu)** : moins de risque de régression
   d'auth/CSP/embed, tout en rendant le code maintenable.
2. **Créer une route SvelteKit par page** : plus propre à terme mais change
   le routage statique, les redirections et les tests existants ; reporté.
3. **Ne découper que la page Identité** : insuffisant au regard de la demande
   « interfaces beaucoup trop chargées ».

### Écrans et révélation progressive

Le portail suit le skill `interface-epuree` :

- 5 entrées de navigation maximum : `Accueil`, `Ressources`, `Organisation`,
  `Identité & accès`, `Plateforme`.
- Chaque écran a une seule action principale ; les options avancées sont
  repliées ; les actions courtes se font dans un panneau latéral ; les
  réglages ont leur propre écran.
- Listes à 3–4 colonnes, détail dans une fiche/panneau ; suppression toujours
  dans un menu ou une confirmation nommant la cible.
- Style : surfaces mates plates, hairlines, accent unique réservé aux actions
  primaires, une police UI système + mono pour identifiants, grille 8 px,
  aucun dégradé, aucune carte imbriquée, aucune icône décorative.

## Architecture retenue

### 1. Modèle d'identité et d'annuaire

Kinds de principals : `user`, `group`, `service_principal`, `managed_identity`.

- `principals.groups` conserve les groupes issus des claims OIDC (ou fournis
  historiquement à la création d'un utilisateur fédéré).
- `group_members` porte les appartenances aux groupes locaux MiniCloud. Un
  membre peut être n'importe quel principal du même tenant, y compris un
  groupe (imbrication autorisée avec détection de cycle).
- Les groupes effectifs d'un principal sont l'union :
  - de ses groupes de claims (`principals.groups`) ;
  - des noms de ses groupes locaux directs et de tous les groupes parents
    transitifs (par exemple `user ∈ devs`, `devs ∈ plateforme` donne
    `devs` et `plateforme`), dédupliqués et triés.
- `Store.EffectiveGroups(ctx, tenantUID, principalUID) ([]string, error)`
  implémente cette résolution avec protection contre les cycles.
- `auth.Principal.Groups` est enrichi avec ces groupes effectifs à
  l'authentification par jeton (jeton opaque, service principal, identité
  managée), afin que le RBAC et les claims utilisent la même vérité.
- Le RBAC résout les attributions :
  - directement sur le principal ;
  - sur les groupes locaux contenant le principal, y compris imbriqués ;
  - sur les groupes par nom (compatibilité historique) via les groupes
    effectifs.
- Les identités managées sont créées via l'identité d'une ressource comme
  aujourd'hui. Elles sont listables, membres de groupes et cibles directes
  d'attributions RBAC.

#### API annuaire

Toutes les routes sont sous `/api/v1/tenants/{tenant}`. Lecture :
`settings/read`. Écriture : `rbac/manage`.

- `GET /directory/users` : `{items: UserView[]}`.
  `UserView = {uid, tenantUid, kind, subject, name, email, authSource, groups,
  localGroups, disabled, hasPassword}` où `groups` est la liste effective,
  `localGroups` les groupes locaux directs et `authSource` vaut `local` si
  `hasPassword` est vrai, sinon `federated`. Le `subject` est la clé stable
  OIDC (`sub`) : il n'est jamais modifié par un changement d'email.
- `POST /directory/users` : `{name, email, password, groups?}`. Le mot de
  passe fait au moins 8 caractères. Les noms de `groups` sont résolus vers des
  groupes locaux ; un groupe local absent est créé automatiquement dans le
  même tenant (audit `directory.groups.autocreate`), puis l'utilisateur y est
  ajouté. Retour 201 `UserView`.
- `PATCH /directory/users/{uid}` : `{name?, email?, disabled?}` ; mise à jour
  partielle. L'email est normalisé en minuscules ; l'unicité est vérifiée
  parmi les utilisateurs du tenant (conflit 409) sans réécrire `subject`.
  `disabled=true` bloque la connexion MiniCloud Identity et la connexion
  OIDC fédérée. Retour 200 `UserView`.
- `DELETE /directory/users/{uid}` : 204 ; refuse 409 l'auto-suppression du
  principal appelant ; pour un utilisateur fédéré (`authSource=federated`),
  enregistre d'abord un blocage `(tenant_uid, subject, email)` dans
  `directory_blocks` puis supprime le principal ; pour un utilisateur local,
  supprime simplement le principal. Supprime dans tous les cas jetons,
  attributions, memberships via les contraintes existantes/le nettoyage
  transactionnel.
- La création d'un utilisateur (`POST /directory/users`) avec un email
  correspondant à un blocage du tenant supprime ce blocage avant de créer le
  compte, ce qui permet de lever explicitement un refus de login fédéré.
- `POST /directory/users/{uid}/password` : inchangé.
- `GET /directory/principals` : `{items: PrincipalSummary[]}` pour les
  sélecteurs (utilisateurs, groupes, service principals, identités
  managées) avec `{uid, kind, name, email?, description?}`. Lecture
  `settings/read`.
- `GET /groups` : `{items: GroupView[]}` avec `members` (comportement actuel
  enrichi des identités managées) et `source` (`local` ou `mixed` si des
  claims du même nom existent).
- `POST /groups` : `{name}` ; 201 groupe. Les noms de groupes locaux sont
  trimés puis validés par `domain.ValidGroupName` (1 à 128 caractères,
  commençant par une lettre ou un chiffre, suivi de lettres/chiffres et de
  `._ @-` ; la casse est conservée) afin de pouvoir reprendre des noms de
  groupes LDAP/OIDC. Les noms de ressources/projets gardent `domain.ValidName`.
- `DELETE /groups/{uid}` : 204 ; supprime le groupe et ses memberships ; les
  attributions ciblant ce groupe sont supprimées ; les mappings d'application
  par nom de groupe ne sont pas supprimés (un groupe OIDC de même nom peut
  toujours exister).
- `GET /groups/{uid}/members` : `{items: Principal[]}`.
- `POST /groups/{uid}/members` : `{principalUid}` ; accepte tout principal
  du même tenant ; 422 si l'ajout crée un cycle de groupes ; 409 si déjà
  membre ; 201.
- `DELETE /groups/{uid}/members/{principalUid}` : 204.
- `GET /managedIdentities` : `{items: ManagedIdentityView[]}` avec
  `{principalId, tenantId, resourceUid, resourceName, clientId, name,
  groups, roleAssignments}`. Lecture `settings/read`.
- `POST /roleAssignments` : valide que le principal existe dans le tenant
  (tout kind), que le rôle est intégré ou personnalisé et que le scope est
  valide **et existe dans le tenant** (scope tenant = tenant courant, projet
  du tenant, groupe de ressources du projet, ressource du tenant) ; 422
  sinon. Permet ainsi une attribution directe à une identité managée ou à un
  groupe.
- Les routes existantes `servicePrincipals`, `roleAssignments`, ressources,
  applications restent compatibles.

#### Migration des groupes locaux existants

Après l'application de `0008`, `Store.Migrate` exécute un backfill idempotent
`backfillLocalUserGroups` : pour chaque utilisateur local
(`kind='user' AND secret_hash <> ''`) dont `principals.groups` contient des
noms de groupes, créer les groupes locaux manquants du tenant, ajouter les
memberships correspondants dans `group_members`, puis vider
`principals.groups` pour cet utilisateur. Les utilisateurs fédérés
(`secret_hash=''`) conservent `principals.groups` comme groupes de claims.

### 2. Rôles applicatifs et mapping groupes

Migration `0008_directory_app_roles.sql` (ou nom voisin) :

```sql
CREATE TABLE oauth_app_roles (
  tenant_uid TEXT NOT NULL,
  client_id TEXT NOT NULL,
  role TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  PRIMARY KEY (tenant_uid, client_id, role),
  FOREIGN KEY (tenant_uid, client_id)
    REFERENCES oauth_clients(tenant_uid, client_id) ON DELETE CASCADE
);
CREATE TABLE oauth_app_role_mappings (
  tenant_uid TEXT NOT NULL,
  client_id TEXT NOT NULL,
  group_name TEXT NOT NULL,
  role TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY (tenant_uid, client_id, group_name, role),
  FOREIGN KEY (tenant_uid, client_id, role)
    REFERENCES oauth_app_roles(tenant_uid, client_id, role) ON DELETE CASCADE
);
CREATE TABLE directory_blocks (
  tenant_uid TEXT NOT NULL REFERENCES tenants(uid) ON DELETE CASCADE,
  subject TEXT NOT NULL,
  email TEXT NOT NULL DEFAULT '',
  blocked_at TEXT NOT NULL,
  PRIMARY KEY (tenant_uid, subject)
);
CREATE INDEX directory_blocks_email ON directory_blocks(tenant_uid, lower(email));
```

`directory_blocks` porte les blocages des utilisateurs fédérés supprimés :
leur prochain login OIDC est refusé (403) sans toucher à l'IdP/LLDAP. La
création d'un utilisateur MiniCloud avec le même email lève le blocage
correspondant. Le callback OIDC fédéré vérifie le blocage avant tout
provisionnement par `subject` ou email normalisé, refuse un utilisateur
`disabled`, resynchronise uniquement les groupes de claims d'un utilisateur
existant (`SyncFederatedUserGroups`) et ne réécrit pas nom/email édités
localement. S'il ne trouve d'abord aucun utilisateur par `subject`, il peut
retrouver un utilisateur existant par email avant de créer un nouveau
principal.

Modèles : `AppRole {role, description}`,
`AppRoleMapping {group, role}`. Validation : `role` conforme à
`^[A-Za-z][A-Za-z0-9._-]{0,63}$`, `group` non vide, trimé, 128 caractères
maximum.

API sous `/api/v1/tenants/{tenant}/applications/{clientId}` :

- `GET /roles` → `{items: AppRole[]}` (lecture `settings/read`).
- `POST /roles` `{role, description?}` → 201 ; 409 si existant ; écriture
  `rbac/manage`.
- `DELETE /roles/{role}` → 204 ; supprime en cascade les mappings de ce rôle.
- `GET /roleMappings` → `{items: AppRoleMapping[]}` (lecture `settings/read`).
- `POST /roleMappings` `{group, role}` → 201 ; 422 si le rôle n'existe pas
  dans l'application ; 409 si le mapping existe.
- `DELETE /roleMappings/{group}/{role}` → 204 ; `group` est décodé depuis
  l'URL.

Résolution à l'émission :

- Pour un échange `authorization_code`, un `refresh_token` et un appel
  userinfo/introspection avec un client OAuth, calculer les groupes effectifs
  du principal, sélectionner les mappings dont `group_name ∈ groupes`, puis
  produire la liste triée et dédupliquée des rôles.
- ID token : ajouter le claim `roles` uniquement si la liste est non vide.
- Userinfo : ajouter `groups` (groupes effectifs) et `roles` (rôles résolus
  pour le `client_id` du jeton) si non vides.
- Introspection : ajouter `groups` et `roles` si non vides ; un refresh token
  introspecté utilise le même calcul que l'access token.
- Une révocation de mapping ou un retrait de groupe prend effet au prochain
  jeton (pas de révocation rétroactive des access tokens existants).

### 3. Contrats de service et composants externes remplaçables

MiniCloud expose **un contrat de service** par capacité produit, indépendant
de l'implémentation qui le fournit :

- L'API REST, les ressources, les actions, les sorties, les erreurs, les
  événements d'audit, le CLI et le portail n'utilisent que le vocabulaire et
  les champs MiniCloud (`service`, `serviceVersion`, `resource`, `action`,
  `outputs`). Les noms/URLs/identifiants d'un composant amont ne sont jamais
  des champs publics.
- Si une capacité s'appuie sur un composant externe (par exemple une
  fédération OIDC/annuaire externe pour les groupes, ou un moteur de stockage
  ou de messagerie), l'intégration vit dans un **adaptateur interne** derrière
  l'interface de contrat MiniCloud (`internal/providers/contracts.go` ou son
  équivalent pour l'identité). Les réglages de l'adaptateur restent des
  paramètres d'administration internes, pas des contrats de ressource.
- Identité : les groupes OIDC fédérés sont un adaptateur de source de groupes
  derrière MiniCloud Identity. L'annuaire, les rôles applicatifs, les mappings
  groupe → rôle, les claims `groups`/`roles`, le CLI et le portail manipulent
  uniquement des groupes et principaux MiniCloud (`local`/`federated` comme
  origine générique, jamais le nom du fournisseur). Remplacer plus tard la
  source de claims par une implémentation interne ne change ni les endpoints
  `/directory/*`, ni les applications, ni les rôles, ni le CLI.
- Les tests de contrat/conformance vérifient qu'aucun détail de backend
  (`Backend`, `BackendVersion`, image, endpoint amont, nom de technologie)
  n'est sérialisé dans les réponses publiques ; les tests de l'API identité
  vérifient qu'aucun champ propre à un IdP/LDAP externe n'apparaît dans les
  utilisateurs, groupes, applications, rôles ou mappings.
- Un service peut être remplacé par une implémentation interne sans modifier
  les clients : le contrat et ses tests de conformance restent la référence,
  seul l'adaptateur enregistré change.

### 4. CLI `minicloud` unifié

Binaire canonique `cloud/cmd/minicloud`, package interne `cloud/internal/cli`,
réutilisant `cloud/sdk/go/minicloudauth` et les packages internes existants
pour les opérations locales. `cloud/cmd/cloudctl` reste un shim de
compatibilité qui appelle la même implémentation système.

#### Opérations d'infrastructure locale

- `minicloud system bootstrap --state-dir DIR [--listen ADDR] [--public-url URL] [--admin-email EMAIL] [--systemd]`
- `minicloud system backup --state-dir DIR --output FILE --passphrase-file FILE`
- `minicloud system restore --archive FILE --state-dir DIR --passphrase-file FILE [--resource UID]`
- `cloudctl bootstrap|backup|restore` conserve sa syntaxe historique mais
  délègue exactement aux mêmes fonctions ; aucune logique dupliquée.
- Ces opérations locales n'exigent pas de profil API (le serveur peut ne pas
  être démarré) ; elles conservent la sortie JSON/texte existante et les
  codes de sortie actuels.
- Toutes les opérations cloud passent par l'API `/api/v1` unifiée ; aucune
  commande CLI n'appelle un composant externe ou une API amont directement.

#### Configuration et authentification

- Chemin : `$MINICLOUD_CONFIG`, sinon
  `$XDG_CONFIG_HOME/minicloud/config.json`, sinon
  `~/.config/minicloud/config.json`. Répertoire `0700`, fichier `0600`.
- Structure : `{currentProfile, profiles: {name: Profile}}`.
  `Profile = {server, tenant, subscription?, clientId, clientSecret?,
  accessToken?, refreshToken?, expiresAt?, authMethod}`.
- `minicloud login --server URL --tenant NAME [--profile NAME]
  [--no-browser]` : PKCE avec le client intégré `minicloud-cli`, redirect
  `http://127.0.0.1:53682/callback`, serveur local éphémère, ouverture du
  navigateur via `xdg-open`/`open` (sinon affichage de l'URL), attente 5 min,
  échange du code, stockage des jetons (access + refresh), appel
  `/api/v1/me` pour confirmer l'identité sans imprimer de jeton.
- `minicloud login --service-principal --server URL --tenant NAME
  --client-id ID [--client-secret SECRET | variable
  MINICLOUD_CLIENT_SECRET] [--profile NAME]` : `client_credentials` sur
  `/identity/{tenant}/v1/token` avec le scope `api://minicloud/all` ; stocke
  `clientId`/`clientSecret` dans le profil `0600` pour permettre les appels
  suivants (la variable d'environnement n'est jamais journalisée).
- `minicloud logout [--profile NAME]` supprime le profil courant/indiqué.
- Les appels API rafraîchissent automatiquement le jeton via
  `refresh_token` s'il expire dans moins de 60 s ; en cas d'échec, message
  clair invitant à `minicloud login`.
- Le client intégré `minicloud-cli` est public, trusted, avec redirect
  `http://127.0.0.1:53682/callback` et scopes `openid profile email groups
  offline_access api://minicloud/all api://minicloud/.default`. Il est créé
  automatiquement par tenant (bootstrap, création de tenant, ou résolution
  paresseuse dans `lookupOAuthClient`) et ne peut pas être supprimé.

#### Commandes

Flags globaux : `--profile`, `--tenant`, `--subscription`, `--output/-o
json|table|tsv` (défaut `json`), `--server` pour surcharger. Les flags
spécifiques suivent la commande. Les suppressions demandent `--yes` en
mode non interactif et confirment sinon.

- `resource list|show|create|delete|action`
- `resource secret reveal|rotate <uid> <secret>` (`reveal` imprime la valeur
  uniquement sur demande explicite, jamais dans les logs/audit ou les erreurs)
- `resource lock set|delete --project P --group G --name N [--kind ...]`
- `resource identity show|enable|delete` (coordonnées projet/groupe/provider/
  type/nom)
- `terraform export --scope tenant|project|group|resource [...]` vers stdout
  ou `--output-file`
- `notify message list --resource <uid>`,
  `notify message publish --resource <uid> --message M [--title T] [--channel C]`
- `resource-group list|create|delete`
- `project list|create|delete`
- `subscription list|create|delete`
- `identity user list|create|update|delete|password`
- `identity group list|create|delete|members list|add|remove`
- `identity application list|show|create|delete|rotate-secret`
- `identity application role list|add|delete`
- `identity application mapping list|add|delete`
- `identity service-principal list|create|delete`
- `identity managed-identity list`
- `identity role list|create|delete`
- `identity role-assignment list|create|delete`
- `identity principal list` (sélecteur unifié)
- `platform service list`, `catalog list`
- `settings list|get|set|plan`, `audit list`, `operations list|show|run`
- `system bootstrap|backup|restore` (opérations locales, sans profil API)
- `version`, `login`, `logout`

Ces commandes couvrent l'ensemble des opérations API exposées par MiniCloud
(identités managées de ressources, secrets, verrous, Notify, export Terraform
inclus) ainsi que les opérations locales héritées de `cloudctl`. Les commandes
qui ciblent une ressource par UID résolvent d'abord ses coordonnées via
`GET /api/v1/tenants/{tenant}/resources/{uid}`.

Le CLI utilise les chemins REST existants ; les noms de tenants/ressources
peuvent être résolus par l'API là où elle le permet déjà (`{tenant}` accepte
nom ou UID). Les sorties `json` sont indentées et stables ; `table` affiche
des en-têtes et colonnes alignées ; `tsv` sépare par tabulation avec une
ligne d'en-tête. Les erreurs API sont écrites sur stderr avec le code HTTP et
le message de l'enveloppe, sans secret ni jeton.

### 5. Portail épuré

#### Navigation et routes

La route catch-all SvelteKit existante reste le point d'entrée ; le routeur
interne mappe les nouvelles URLs et redirige les anciennes :

| Ancienne URL | Nouvelle URL |
|---|---|
| `/architecture` | `/resources/architecture` |
| `/projects` | `/organization/projects` |
| `/catalog` | `/resources/new` |
| `/platform` | `/platform/services` |
| `/settings` | `/platform/settings` |
| `/identity` | `/identity/users` |
| `/activity` | `/platform/activity` |

La barre latérale contient exactement 5 entrées : `Accueil`, `Ressources`,
`Organisation`, `Identité & accès`, `Plateforme`. La barre supérieure contient
le titre, la recherche globale et un menu de compte compact (tenant,
souscription, déconnexion) ; les actions secondaires (Terraform, rafraîchir)
sont dans un menu contextuel.

#### Écrans

| Écran | Route | Question | Action principale | Visible | Caché / déplacé |
|---|---|---|---|---|---|
| Accueil | `/` | Que se passe-t-il et que puis-je faire ? | Créer une ressource | Périmètre actif, ressources récentes, opérations récentes, erreurs à traiter | Statistiques non actionnables supprimées |
| Ressources — explorateur | `/resources` | Quelles ressources existent ? | Créer une ressource | Recherche, filtre type/état, liste 4 colonnes | Filtres avancés repliés ; UID dans la fiche |
| Ressources — créer | `/resources/new` | Quelle ressource créer ? | Créer la ressource | Choix du type, formulaire nom/plan/essentiel | Options avancées repliées, JSON en dernier recours |
| Ressource | `/resources/:uid` | Comment fonctionne cette ressource ? | Exécuter une action | En-tête nom/type/état, onglets Vue d'ensemble, Actions, Secrets, Accès & identité, Activité | UID complet, Terraform, suppression dans menu |
| Architecture | `/resources/architecture` | Comment les ressources sont-elles reliées ? | Ouvrir la ressource sélectionnée | Diagramme logique/cloud, inspecteur compact | Détails complets dans la fiche |
| Souscriptions | `/organization/subscriptions` | Quelles souscriptions existent ? | Créer une souscription | Liste nom/projets/état | Suppression et UID dans panneau de détail |
| Projets | `/organization/projects` | Quels projets existent ? | Créer un projet | Liste nom/groupes/ressources | Détails dans fiche projet |
| Projet | `/organization/projects/:uid` | Comment ce projet est-il organisé ? | Créer un groupe de ressources | Groupes de ressources et compteurs | Suppression dans menu de ligne |
| Utilisateurs | `/identity/users` | Qui peut se connecter ? | Créer un utilisateur | Liste nom/email, groupes, type local/fédéré | Édition, mot de passe, suppression dans panneau |
| Groupes | `/identity/groups` | Qui appartient à quel groupe ? | Créer un groupe | Liste nom, membres, source | Ajout/retrait de membres et suppression dans panneau |
| Applications | `/identity/applications` | Quelles applications utilisent l'identité ? | Enregistrer une application | Liste nom, type, redirects, scopes principaux | Secret, rotation, suppression dans menu |
| Application | `/identity/applications/:clientId` | Comment cette application est-elle autorisée ? | Ajouter un rôle ou un mapping | Rôles applicatifs, mappings groupe → rôle, configuration repliable | Redirect URIs/scopes détaillés, secret, suppression dans configuration/menu |
| Rôles & attributions | `/identity/roles` | Qui possède quel droit ? | Attribuer un rôle | Attributions (bénéficiaire, rôle, portée) et rôles | Création de rôle dans l'onglet Rôles, retrait dans menu de ligne |
| Identités managées | `/identity/managed-identities` | Quels droits a cette identité ? | Ajouter un accès | Liste ressource, nom, groupes, attributions | Panneau Ajouter un accès : groupe ou rôle |
| Services MiniCloud | `/platform/services` | Quels services communs existent ? | Copier l'endpoint sélectionné | Liste par catégorie, endpoints principaux | Détails et liste complète dans l'inspecteur |
| Réglages | `/platform/settings` | Quel réglage modifier ? | Enregistrer les modifications | Sections + formulaire lisible de la section | JSON avancé replié, secrets en écriture seule |
| Activité | `/platform/activity` | Que s'est-il passé ? | Relancer l'opération en échec | Onglets Opérations/Audit, filtres simples | Détails dans panneau latéral |

#### Composants et état

- `Portal.svelte` reste le shell : session, login, détection de route,
  chargement du contexte, notifications. Le rendu des vues est extrait dans
  `cloud/portal/src/lib/screens/` (un composant par écran).
- Composants partagés dans `cloud/portal/src/lib/components/` : `Sidebar`,
  `Topbar`, `ScreenHeader`, `Drawer`, `ConfirmDialog`, `DataTable`,
  `EmptyState`, `ErrorState`, `Tabs`, `Field`/formulaire.
- `cloud/portal/src/lib/portalApi.ts` (ou `api.ts`) centralise fetch, CSRF,
  enveloppe d'erreur, gestion 401 ; les types d'API sont dans
  `portalTypes.ts`.
- Un panneau latéral `Drawer` gère focus initial, piège de focus, `Escape`,
  restauration du focus et fermeture après mutation réussie. Toute
  suppression exige une confirmation nommant la cible.
- Chaque écran implémente : chargement (squelette), vide avec action, erreur
  avec relance, succès, mobile 360–390 px et navigation clavier. Aucun bouton
  ou lien ne mène à une action inexistante.
- Le formulaire de réglages se construit à partir du schéma renvoyé par
  `GET /api/v1/settings` (types string/integer/boolean, `secretFields`,
  defaults) ; un bloc « JSON avancé » replié reste disponible pour les
  valeurs non couvertes.
- Le thème reste sombre et plat (surfaces mates, hairlines, accent unique
  sarcelle pour les actions primaires, police système + mono, grille 8 px,
  aucun dégradé, aucune ombre décorative). Les templates HTML Go de connexion
  et de consentement MiniCloud Identity sont alignés sur ce style.
- Les captures existantes sont régénérées et complétées pour les nouveaux
  écrans clés (accueil, identité onglets, application rôles/mapping,
  ressources, architecture, mobile) ; aucun ancien écran surchargé ne reste
  dans `docs/screenshots/minicloud-*.png`.

### Sécurité, audit et OpenAPI

- Toute création/modification/suppression d'utilisateur, groupe, membre,
  rôle applicatif, mapping, identité managée et attribution RBAC produit un
  événement d'audit (`directory.users.*`, `directory.groups.*`,
  `groups.member.*`, `applications.roles.*`,
  `applications.roleMappings.*`, `roleAssignments.*`), sans secret.
- Les routes en lecture restent protégées par l'authentification et les
  permissions existantes ; les clients OAuth restent soumis aux scopes
  délégués (`allowed`).
- `/api/v1/openapi.json` et la fiche de service plateforme `identity`
  annoncent les nouveaux endpoints/capacités (`app-roles`,
  `group-role-mapping`, `directory-crud`, `managed-identity-groups`,
  `revoke`, `introspect` déjà présents).
- Aucun secret dans le dépôt : `scripts/scan-secrets.sh` doit rester vert
  après ajout du CLI et des tests (fixtures de tests non ressemblant à de
  vrais secrets).

## Tests et vérification attendus

- **Store** : migration 0008, rôles/mappings, effective groups (union claims
  + locaux + imbrication + cycle), suppression d'un groupe, cycle rejeté,
  memberships d'une identité managée.
- **Contrats de service** : vérifier que les réponses publiques et le CLI
  n'exposent aucun détail de composant externe/backend et que les tests de
  conformance des providers restent verts, y compris pour la source de groupes
  OIDC derrière MiniCloud Identity.
- **CLI unifié** : `minicloud system bootstrap|backup|restore` et le shim
  `cloudctl` produisent le même comportement ; aucune commande cloud n'appelle
  un composant externe directement.
- **Serveur Go** : CRUD utilisateurs/groupes/membres/principals/managed
  identities ; ajout d'une identité managée à un groupe et attribution RBAC
  directe puis autorisation effective via jeton ; mapping groupe→rôle et
  claim `roles` dans ID token, userinfo, introspection, y compris après
  retrait du groupe ; suppression d'un utilisateur fédéré → blocage du
  prochain login OIDC (403) et levée du blocage par recréation avec le même
  email ; `disabled` bloque MiniCloud Identity et l'OIDC fédéré ;
  compatibilité des tests existants ; permissions reader/owner ;
  rotation/nettoyage.
- **CLI Go** : parsing des commandes/flags, config 0600, sorties
  json/table/tsv, erreurs API, rafraîchissement de jeton, flux login
  (serveur loopback simulé), liaison aux nouveaux endpoints, absence de
  secret dans stdout/stderr.
- **Portail** : `svelte-check` 0 erreur/avertissement, build, tests de
  logique (routage/redirections, helpers de formulaires/tableaux) si
  pertinents, vérification Playwright desktop/mobile de tous les écrans,
  états vides/erreur, navigation clavier, absence de débordement et de
  noms de fournisseurs cloud commerciaux.
- **Global** : `go test ./...`, `go vet ./...`, tests provider OpenTofu,
  `scripts/scan-secrets.sh`, build portail, `graphify update .`.

## Décisions issues de la revue de conception

- **Subject stable** : modifier l'email d'un utilisateur local met à jour
  `email` mais jamais `subject`/`sub` OIDC ; l'unicité de l'email est vérifiée
  parmi les utilisateurs du tenant.
- **Utilisateurs fédérés** : `PATCH`/`DELETE` s'appliquent aux utilisateurs
  locaux comme fédérés ; `disabled` bloque MiniCloud Identity et la connexion
  OIDC externe ; une connexion fédérée existante ne réécrit plus le nom/l'email
  édités localement et ne resynchronise que les groupes de claims. La
  suppression d'un utilisateur fédéré enregistre un blocage dans
  `directory_blocks` : le prochain login OIDC est refusé (403) sans toucher à
  LLDAP ; recréer un utilisateur avec le même email lève ce blocage.
- **Noms de groupes** : les groupes locaux acceptent les noms larges
  `ValidGroupName` (lettres/chiffres/espaces/`._ @-`, 1–128) pour reprendre les
  noms LDAP/OIDC ; ressources et projets restent sur `ValidName`.
- **Backfill** : les groupes historiques des utilisateurs locaux sont migrés
  vers `group_members` par un backfill idempotent après `0008`.
- **Validation des scopes RBAC** : `POST /roleAssignments` vérifie l'existence
  et l'appartenance au tenant du scope référencé.
- **CLI unifié** : `minicloud` est le seul CLI canonique et couvre toutes les
  opérations API existantes (secrets, verrous, Notify, Terraform, identités
  managées de ressources) ainsi que les opérations locales
  `minicloud system bootstrap|backup|restore` ; `cloudctl` devient un shim de
  compatibilité déléguant au même code.
- **API et services unifiés** : toutes les opérations cloud passent par
  `/api/v1` ; tout composant externe est un adaptateur interne derrière le
  contrat de service MiniCloud et n'apparaît jamais dans les contrats publics
  (API, CLI, portail, sorties de ressources).
- **Interface épurée** : le skill `interface-epuree` fourni par l'utilisateur
  n'est pas présent dans le dépôt ; ses règles sont reprises intégralement
  dans la section « Écrans et révélation progressive » et constituent le
  contrat visuel de la refonte.

## Questions ouvertes / décisions par défaut

- Le port fixe `53682` du callback CLI est une décision par défaut ; si le
  port est occupé, `minicloud login` échoue avec un message explicite.
- Les mappings de rôles d'application référencent les groupes par nom, pas
  par UID : cela permet d'utiliser indifféremment un groupe local MiniCloud
  ou un groupe reçu d'un IdP OIDC.
- `minicloud` stocke les jetons et, en mode service principal, le secret
  client dans le fichier de profil `0600` comme le font les CLI cloud
  usuelles ; la variable d'environnement reste prioritaire et n'est jamais
  affichée.
- La refonte visuelle se limite au portail MiniCloud (`cloud/portal`) et aux
  pages HTML de connexion/consentement de MiniCloud Identity ; le portail
  historique `portal/` et les autres interfaces du homelab ne sont pas
  touchés.
