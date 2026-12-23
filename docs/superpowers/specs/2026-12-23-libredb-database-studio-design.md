# MiniCloud Database Studio (LibreDB) — design d'intégration

Date : 2026-12-23
Statut : implémentée — mise à jour : MiniCloud déploie désormais le Studio et sa
base de gouvernance comme ressources managées `dbstudio/studio` + `sql/postgresql`
(le déploiement externe autonome reste optionnel).

## 1. Intention

Permettre à un utilisateur MiniCloud autorisé de voir automatiquement, dans un
IDE SQL web, toutes les bases de données auxquelles il a un droit de lecture,
sans recevoir de credentials de base de données dans le navigateur et sans
configuration manuelle de connexion.

Décisions déjà prises avec l'utilisateur :

- le composant **LibreDB Studio est fourni et exploité comme composant
  plateforme externe** ; MiniCloud ne déploie pas le conteneur Studio ni son
  PostgreSQL de gouvernance ;
- **TiDB n'est pas une base client** : il est uniquement utilisable comme base
  de travail externe du control plane MiniCloud (`--database tidb-external`). DB
  Studio ne projette pas TiDB et aucun type de ressource client `sql/tidb`
  n'existe.

## 2. Objectifs

- Afficher dans LibreDB Studio uniquement les connexions aux bases pour
  lesquelles l'utilisateur possède un droit de lecture MiniCloud actif.
- Réutiliser le modèle d'autorisation MiniCloud (RBAC, portées tenant / projet /
  groupe de ressources / ressource, groupes, rôles personnalisés) et non un
  système de rôles parallèle.
- Garder les credentials DB côté serveur uniquement : LibreDB les ouvre via un
  credential scellé, jamais envoyé au navigateur.
- Garantir une lecture seule réelle côté base (utilisateur DB read-only dédié)
  et une révocation rapide des accès et des sessions.
- Auditer les requêtes exécutées dans MiniCloud avec une capture expurgée et
  sans fuite de valeurs, résultats ou secrets.
- Supporter PostgreSQL et MariaDB/MySQL (protocole MySQL/MariaDB) pour les
  ressources client.
- Fonctionner avec les modes de base MiniCloud SQLite, MariaDB et PostgreSQL
  (TiDB reste réservé à la base de travail externe du control plane) : la
  gouvernance LibreDB utilise un PostgreSQL 15+ externe dédié.

## 3. Non-objectifs

- Pas d'écriture SQL, pas de DDL, pas de migrations ni de maintenance depuis
  cette intégration en phase 1.
- Pas de pgAdmin, pas d'hébergement automatique de Studio par `cloudd`.
- Pas d'agent IA, pas de MCP, pas de LLM dans cette intégration.
- Pas de connexions personnelles ou arbitraires dans LibreDB
  (`ALLOW_CUSTOM_CONNECTIONS=false`).
- Pas de chiffrement applicatif des colonnes ni de masquage métier dans Studio ;
  la sécurité repose sur les droits DB et le périmètre de connexion.
- Pas de mode multi-tenant dans un même processus Studio : LibreDB n'a qu'un
  seul `OIDC_ISSUER`, donc un Studio par tenant.

## 4. Contraintes et limites de LibreDB Studio

- Mode gouvernance v1 : `GOVERNANCE_SOURCE=postgres`, contrat de schéma
  `bridge` (PostgreSQL 15+), vues `security_barrier`, `LISTEN/NOTIFY`,
  heartbeat et `query_events_v1`.
- OIDC uniquement en gouvernance ; `sub` OIDC est la clé des grants et doit
  correspondre exactement au sujet émis par MiniCloud Identity.
- Credentials scellés `lsb1` : HPKE RFC 9180 X25519 + HKDF-SHA256 +
  AES-256-GCM, AAD JCS liée à `(connection_id, engine, definition, kid, level)`.
  Seule la clé privée du Studio ouvre les enveloppes ; la plateforme ne garde
  que la clé publique.
- LibreDB n'a que deux rôles internes (`admin`, `user`) ; les droits sur les
  connexions viennent exclusivement de `bridge.grants_v1` en gouvernance.
- Le mode gouvernance exige OIDC, désactive les connexions personnalisées, les
  seeds, les samples, le launch sign-in, le mot de passe local, l'agent et MCP.
- Une instance Studio ne sert qu'un issuer OIDC : un Studio et un schéma de
  gouvernance par tenant.
- TiDB n'est pas une base client de DB Studio : il reste réservé à la base de
  travail externe du control plane MiniCloud (`--database tidb-external`) et
  n'est ni exposé comme ressource client ni projeté dans la gouvernance Studio.
- LibreDB est une application Node/Next.js ; MiniCloud garde son propre runtime
  sans Node, et pointe vers l'URL externe de Studio.

## 5. Approches considérées

### A. Gouvernance LibreDB + contrôle MiniCloud (retenue)

MiniCloud publie les connexions, grants, réglages, révocations et canaris dans
le schéma de gouvernance PostgreSQL ; LibreDB lit ce snapshot, s'authentifie
via l'OIDC MiniCloud, ouvre les connexions avec les credentials scellés et
renvoie les événements de requête.

Avantages : liste automatique par utilisateur, révocation immédiate, zéro
credential DB dans le navigateur, isolation des sessions par utilisateur,
audit structuré, correspondance directe avec le RBAC MiniCloud.
Coûts : PostgreSQL 15+ externe, implémentation du contrat `bridge` v1 et du
scellement `lsb1`, un Studio par tenant.

### B. Seed file généré + OIDC standard (écartée)

Plus simple à déployer, mais la visibilité est portée par des rôles OIDC et un
fichier de seed rechargé périodiquement ; les grants par utilisateur MiniCloud
ne s'expriment pas proprement, les sessions ne sont pas isolées par utilisateur
et la révocation/audit sont moins complets.

### C. Embed `@libredb/studio` dans le portail (écartée)

Imposerait React 19 et un runtime Node en production, des callbacks serveur à
réimplémenter, la gestion de Monaco et la perte des fonctions natives de
Studio. Contradictoire avec l'architecture SvelteKit statique + Go de MiniCloud.

## 6. Architecture cible

```text
Navigateur
  │ 1. OIDC Authorization Code + PKCE
  ▼
LibreDB Studio externe (https://db.<tenant>.<domaine>)
  │ 2. OIDC issuer MiniCloud Identity du tenant
  │ 3. lecture snapshot + écriture heartbeat/query_events
  ▼
PostgreSQL de gouvernance externe (rôle libredb_platform / libredb_studio)
  ▲
  │ 4. projection des connexions/grants + scellement lsb1 + canaris + lecture audit
MiniCloud control plane
  ├─ RBAC et store MiniCloud
  ├─ providers SQL (utilisateur read-only par connexion)
  └─ internal/dbstudio (projection, lsb1, publisher, config tenant)
```

### 6.1 Composants

- **LibreDB Studio externe** : conteneur épinglé fourni par l'opérateur, sur le
  réseau interne des bases, exposé uniquement via l'ingress MiniCloud à
  `https://db.<tenant>.<internalDomain>` (ou URL configurée par tenant).
- **PostgreSQL de gouvernance externe** : PostgreSQL 15+, schéma par tenant
  (par défaut `bridge` si un cluster par tenant, sinon `bridge_<slug>`). Rôles
  `libredb_platform` et `libredb_studio` séparés. Le stockage interne du Studio
  utilise un schéma/base dédié (`STORAGE_PROVIDER=postgres`) avec une clé de
  chiffrement distincte.
- **MiniCloud `internal/dbstudio`** :
  - calcule la projection à partir du store MiniCloud ;
  - provisionne/rotationne les utilisateurs DB read-only via les providers SQL ;
  - scelle les credentials `lsb1` avec la clé publique du Studio ;
  - publie les tables du schéma `bridge` dans une transaction et notifie
    `libredb_bridge` ;
  - publie les canaris et réglages runtime ;
  - lit le heartbeat, les canaris et les événements de requête.
- **Surfaces MiniCloud** : entrée dans `GET /api/v1/platform/services`,
  configuration/statut par tenant, liste de connexions autorisées sans secret,
  lien d'ouverture vers Studio, CLI et API d'audit.

### 6.2 Configuration externe

MiniCloud ne fournit pas de DSN public de gouvernance par API. Le DSN
(`libredb_platform`) vient d'un fichier de secret ou d'une variable
d'environnement côté serveur (`MINICLOUD_DBSTUDIO_GOVERNANCE_DSN_FILE`), et le
DSN Studio (`libredb_studio`, stockage) reste dans la configuration du composant
externe. Par tenant, MiniCloud stocke uniquement des métadonnées non secrètes :
URL publique Studio, identifiant d'instance Studio, nom de schéma, `kid`/clé
publique de scellement, état de configuration. Le client secret OIDC du client
Studio est stocké chiffré par MiniCloud.

### 6.3 Réseau et TLS

- Studio tourne sur le même réseau interne que les bases ou en `hostNetwork`
  local pour joindre les endpoints publiés sur `127.0.0.1` par le runtime
  local ; en k3s, il utilise les noms de Service internes.
- Les connexions DB utilisent l'adresse interne et TLS vérifié avec la CA
  interne (`ssl.mode=verify-full` ou `verify-ca` + `ssl.caCert`).
- Aucun port PostgreSQL/MariaDB (ni TiDB du control plane) n'est publié à
  l'extérieur du runtime MiniCloud.

## 7. Autorisation et modèle de grants

### 7.1 Actions RBAC

Ajouter deux actions :

| Action | Portée | Rôle |
| --- | --- | --- |
| `shared/dbstudio/use` | tenant | Accès au service plateforme DB Studio |
| `databases/read` | ressource (héritée projet/groupe/tenant) | Lecture des données d'une ressource SQL |

Attribution par défaut proposée : `owner`, `contributor`, `operator` pour les
deux actions ; `reader` ne reçoit pas `databases/read` automatiquement (un rôle
personnalisé peut l'accorder). Une future action `databases/write` pourra être
ajoutée plus tard, avec un `write_secret` séparé.

### 7.2 Calcul d'un grant

Un utilisateur reçoit une connexion si :

1. il est un principal `user` actif du tenant (jamais un service principal ni
   une identité managée) ;
2. il possède `shared/dbstudio/use` au scope tenant ;
3. il possède `databases/read` sur la ressource SQL, calculé exactement comme
   `Server.allowed` (assignations directes + groupes effectifs + rôles
   personnalisés + héritage des portées) ;
4. la ressource est un provider SQL supporté, avec une adresse/port/DB
   exploitables.

Les sujets publiés dans `grants_v1` sont `principal.Subject` (fallback
`principal.UID`), identiques au `sub` des ID tokens OIDC MiniCloud.

### 7.3 Ressources et moteurs

| Type MiniCloud | Moteur LibreDB | Base de connexion |
| --- | --- | --- |
| `sql/postgresql`, `db/postgresql` | `postgres` | une connexion par base déclarée |
| `sql/mariadb`, `sql/mysql` | `mysql` | une connexion par base déclarée |

Chaque connexion a un ID stable déterministe `mc-<hash>` (≤ 64 caractères,
`[a-z0-9-]`), un nom lisible `projet/groupe/ressource/base (moteur)`, un groupe
`projet / groupe`, et un environnement déduit d'un tag autorisé ou `other`.

### 7.4 Utilisateur DB read-only

MiniCloud provisionne un utilisateur DB dédié par connexion (ou par ressource
et base), nommé `mc_ro_<hash>` :

- PostgreSQL : `LOGIN`, `ALTER ROLE ... SET default_transaction_read_only = on`,
  `GRANT CONNECT` sur la base, `USAGE` sur les schémas applicatifs, `SELECT`
  sur les tables et privilèges par défaut ; aucun droit d'écriture/DDL.
- MariaDB : `GRANT SELECT, SHOW VIEW ON <base>.*` uniquement, aucun privilège
  global.
- Mot de passe aléatoire, non stocké en clair par MiniCloud après scellement,
  jamais affiché/loggué/audité.
- Cycle de vie : création au premier accès lecture, rotation avec nouvelle
  clé/password, suppression quand la ressource ou la dernière connexion est
  supprimée. Le reconcileur SQL ne doit jamais supprimer un utilisateur
  plateforme hors spec.

### 7.5 Credentials scellés

Implémenter `lsb1` en Go avec `crypto/hpke` (Go 1.27), JCS RFC 8785 pour
`definition`, AAD liée à `(connection_id, engine, definition, kid, level)` et
tests contre les vecteurs `lsb1-vectors.json` de la version LibreDB épinglée.
La clé privée Studio est un fichier keyring `0400` (uid 1001), monté en lecture
seule ; MiniCloud ne stocke que la clé publique et les enveloppes scellées.

## 8. Gouvernance et synchronisation

- Vendoriser les fichiers de conformité LibreDB (`GOVERNANCE.md`,
  `contract-v1.json`, `lsb1-vectors.json`) avec le hash de la version épinglée.
- Migrations SQL versionnées créant le schéma `bridge` : tables sous-jacentes,
  vues `security_barrier`, triggers `NOTIFY libredb_bridge`, fonction
  `trim_query_events`, rôles et grants conformes au manifeste.
- `Publisher.Apply` fait un upsert transactionnel des connexions, grants,
  réglages, révocations et canaris, puis notifie les kinds concernés. Un
  advisory lock PostgreSQL ou le leader MiniCloud évite les publications
  concurrentes.
- Synchronisation déclenchée par le contrôleur (intervalle par défaut 30 s) et
  à la demande (`POST .../dbstudio/resync`, après mutations critiques).
- Réglages publiés par défaut : `ai.enabled=false`, `agent.enabled=false`,
  `mcp.enabled=false`, `query.timeoutMs=30000` ou `60000`,
  `provider.poolMaxPerUser=3`, `queryLog.statementCapture=redacted`,
  `queryLog.onSinkFailure=refuse`.
- Révocation : suppression d'un grant ≠ suppression de session OIDC ; sur
  désactivation/suppression d'utilisateur, publier `session_revocations_v1`
  avec `revoked_before` courant. Studio ferme les providers de l'utilisateur au
  prochain snapshot et refuse ses requêtes.
- Santé : suivre `studio_instances_v1` (heartbeat, `listener_state`, `sink`,
  `canary`). Un canari non `ok` ou un snapshot trop ancien met le service en
  `Degraded` et déclenche une alerte/audit ; ne pas présenter une liste vide
  comme si l'utilisateur n'avait aucun droit.
- Audit : lire `query_events_v1` avec le rôle `libredb_platform`, exposer les
  événements expurgés aux surfaces MiniCloud et projeter un événement d'audit
  léger (sans valeurs ni SQL complet) dans l'audit MiniCloud.

## 9. Identité OIDC

- Client OAuth géré `minicloud-dbstudio` par tenant : confidentiel, PKCE S256,
  redirect URI `https://db.<tenant>.<domaine>/api/auth/oidc/callback`,
  post-logout `/login`, scopes `openid profile email`.
- MiniCloud Identity doit émettre un claim `roles` exploitable par LibreDB :
  rôle `user` par défaut pour tout utilisateur actif du client, rôle `admin`
  pour les administrateurs (mapping groupe ou assignation), sans casser les
  rôles applicatifs existants.
- Variables Studio attendues : `NEXT_PUBLIC_AUTH_PROVIDER=oidc`,
  `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`,
  `OIDC_PUBLIC_URL`, `OIDC_ROLE_CLAIM=roles`, `OIDC_ADMIN_ROLES=admin`,
  `OIDC_USER_ROLES=user`, `OIDC_PROMPT=omit`, `OIDC_AUTO_REDIRECT=true`,
  `AUTH_SESSION_TTL_SECONDS=900` (recommandé), `AUTH_COOKIE_SECURE=true`.
- En gouvernance, `ADMIN_PASSWORD`, `USER_PASSWORD`, `LAUNCH_TOKEN_SECRET`,
  `SEED_CONFIG_PATH`, `SEED_DISCOVERY_PATH`, `ALLOW_CUSTOM_CONNECTIONS=true`,
  `LLM_*`/agent/MCP doivent être absents ou désactivés ; les contrôles de boot
  LibreDB refusent la configuration sinon.

## 10. Surfaces fonctionnelles

- `GET /api/v1/platform/services` : ajouter `dbstudio` (catégorie Données,
  endpoint `https://db.{tenant}.{internalDomain}` ou URL configurée).
- API tenant :
  - `GET/PUT /api/v1/tenants/{tenant}/dbstudio/config` (métadonnées non
    secrètes, permission `settings/read|manage`) ;
  - `GET /api/v1/tenants/{tenant}/dbstudio/connections` (liste autorisée pour
    l'utilisateur courant, sans secret) ;
  - `GET /api/v1/tenants/{tenant}/dbstudio/status` (gouvernance, heartbeat,
    canary, dernier resync) ;
  - `GET /api/v1/tenants/{tenant}/dbstudio/activity` (événements expurgés,
    `audit/read`) ;
  - `POST /api/v1/tenants/{tenant}/dbstudio/resync` (`settings/manage`).
- Portail : carte « MiniCloud Database Studio » dans `/platform/services` avec
  statut, bouton « Ouvrir DB Studio » et configuration ; pas de secret dans le
  DOM.
- CLI : `minicloud platform dbstudio status|config|connections|resync` ;
  éventuellement commande d'aide `keygen`/format de keyring.
- Documentation/OpenAPI/matrices admin mises à jour.

## 11. Sécurité, exploitation et limites

- Aucun credential DB ne transite par le navigateur ; en gouvernance LibreDB
  ne reçoit que des connexions `managed` scellées et interdiction des connexions
  personnalisées.
- La lecture seule est imposée deux fois : grant `read` + utilisateur DB
  read-only et transaction PostgreSQL read-only.
- En cas d'indisponibilité de la gouvernance, Studio renvoie `503` plutôt
  qu'une liste vide ; `onSinkFailure=refuse` évite de laisser passer des
  requêtes qui ne seraient pas auditées.
- Le keyring et les backups du PostgreSQL de gouvernance sont sensibles : le
  keyring privé ne quitte pas le Studio ; l'escrow des anciennes clés est requis
  pendant la rétention des backups.
- Rotation de clé : ajouter nouvelle clé au keyring, vérifier le canari, publier
  les nouvelles enveloppes (le controle plane peut générer un nouveau mot de
  passe DB et le sceller), retirer l'ancienne clé.
- Un Studio par tenant ; seuls PostgreSQL et MariaDB sont exposés comme bases
  client (TiDB reste réservé au control plane) ; les requêtes `SELECT` peuvent
  rester coûteuses (timeout, pool par utilisateur, supervision DB) et les
  fonctions `SECURITY DEFINER` doivent être prises en compte dans le hardening
  DB.
- PostgreSQL 15+ externe obligatoire ; versions LibreDB épinglées et
  compatibilité contrat vérifiée à chaque mise à jour.

## 12. Critères d'acceptation

1. Un utilisateur avec `shared/dbstudio/use` et `databases/read` sur une base
   voit automatiquement la connexion dans Studio après son login OIDC, sans
   saisir de host/user/password.
2. Un utilisateur sans `databases/read` (ou avec droit retiré) ne voit pas la
   connexion et ne peut pas ouvrir l'ID de connexion ; ses sessions Studio sont
   fermées/revoquées au rechargement.
3. Une requête SELECT fonctionne via TLS interne ; INSERT/UPDATE/DDL sont
   refusés par la base et par le credential read-only.
4. Aucun secret DB n'apparaît dans le navigateur, l'API, les logs ou l'audit.
5. Les événements de requêtes sont visibles dans les surfaces MiniCloud avec
   capture `redacted`, et aucune valeur/resultat/credential n'est enregistré.
6. Un canari `lsb1` valide est requis ; le service est signalé dégradé sinon.
7. Le contrat `bridge` v1 passe une vérification de conformité sur PostgreSQL
   15+, y compris `NOTIFY`, heartbeat et `trim_query_events`.
