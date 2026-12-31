# Services partagés MiniCloud

> Schémas Mermaid des patrons d'intégration par service, de l'identité et des
> comptes partagés : [Patrons d'intégration et schémas ops/dev](../architecture-patterns.md).

Les services partagés sont activés au niveau plateforme et accessibles aux utilisateurs
des tenants sans déployer une ressource par souscription. Les droits effectifs sont
exposés par :

```http
GET /api/v1/tenants/{tenantUid}/shared-services/access
```

avec les booléens `canUse` (`chat`, `drive`, `git`, `gotify`, `ntfy`, `dbstudio`,
`broker`), `canCreate` (`meet`), `canConnect` et `canManageOwn` (`vpn`). Le
portail et la CLI (`minicloudctl platform access`) affichent ces droits.

## Configuration, statut et resynchronisation

Routes d'administration (permission `settings/read` pour lire, `settings/manage` pour
modifier/resynchroniser, audit `shared.services.config.update` / `shared.services.resync`) :

- `GET|PUT|DELETE /api/v1/tenants/{tenantUid}/shared-services/config`
- `GET|PUT|DELETE /api/v1/tenants/{tenantUid}/shared-services/{service}/config`
  (`service` ∈ `chat`, `meet`, `drive`, `vpn`, `git`, `gotify`, `ntfy`, `broker`)
- `POST /api/v1/tenants/{tenantUid}/shared-services/{service}/accounts/resync`
  (alias enregistrés : `.../accounts/reconcile`, `.../resync`, `.../reconcile`)
- `POST /api/v1/tenants/{tenantUid}/shared-services/resync` (tous les services)
- `GET|PUT /api/v1/platform/services/{service}` et
  `POST /api/v1/platform/services/{service}/resync`

La configuration est persistée dans la section versionnée `shared-services` avec
`ETag`/`If-Match` (conflit `409` sur version obsolète). Les clés sensibles (`secret`,
`password`, `token`, `private*`, `credential`, `apikey`, `jwt`, etc.) sont refusées en
`422` et jamais renvoyées ni auditées. Champs courants : `enabled`, `autoProvision`,
`lobby` (booléen), `maxParticipants`, `defaultQuota`, `quota`, `endpoint` ; les champs
inconnus non sensibles sont conservés.

### URLs des services partagés

Le mapping automatique dérive l'URL publique par défaut du host de `PublicURL`
(`public_url` de l'hôte) en préfixant le service :

- `https://<service>.<host-public-url>` — exemple `https://chat.minicloud.ar-philipot.fr` ;
- `endpointSource = "platform"` lorsque cette URL est utilisée.

Si l'URL historique scopée tenant est disponible (`MINICLOUD_INTERNAL_DOMAIN` ou
`internal_domain`), elle est exposée en alternative :

- `https://<service>.<tenantUid>.<internalDomain>` — exemple `https://chat.<tenantUid>.ar-philipot.fr` ;
- `alternativeEndpoints` contient les URLs non principales, sans doublon.

Le champ `endpoint` de la configuration d'un service (`chat`, `meet`, `drive`, `vpn`)
permet de fournir une URL personnalisée. Elle doit être une URL `http(s)` sans
identifiants, requête ni fragment, et devient l'URL principale
(`endpointSource = "custom"`) sans supprimer le mapping automatique : les URLs
automatique et scopée tenant restent dans `alternativeEndpoints`. Sans `PublicURL`
exploitable (absent, loopback ou IP), le fallback est l'URL scopée tenant
(`endpointSource = "tenant"`).

Les réponses `GET /api/v1/platform/services`, `GET|PUT /api/v1/platform/services/{service}`
exposent `endpoints`, `alternativeEndpoints`, `autoEndpoint`, `tenantEndpoint` et
`endpointSource`. Pour MiniCloud Meet,
les `joinUrl` suivent le même ordre : `endpoint` personnalisé, puis URL plateforme
automatique, puis fallback existant (`MINICLOUD_MEET_JOIN_BASE_URL`, `PublicURL` de
l'adaptateur ou domaine tenant).

Surfaces :

- CLI : `minicloudctl platform config list|get|set --service ...` et
  `minicloudctl platform resync [--service ...|all]`.
- Portail : **Plateforme → Services MiniCloud**, panneau **Configuration persistée**
  (édition enabled/autoProvision/maxParticipants/defaultQuota/endpoint, resync du
  service ou de tous les services).
- Terraform : ressource `minicloud_shared_service` (lecture/écriture de la config),
  ressource `minicloud_shared_service_resync` (action de resynchronisation),
  data source `minicloud_shared_service_configs`.

Limites honnêtes :

- `DELETE /shared-services/config` et `DELETE /shared-services/{service}/config`
  réinitialisent la configuration aux valeurs par défaut (reset audité
  `shared.services.config.delete`, avec `ETag`/`If-Match`) ; il n'y a pas de
  suppression physique de la section `shared-services`. La CLI, le portail et
  Terraform n'exposent pas explicitement ce reset ; détruire la ressource Terraform
  `minicloud_shared_service` ne retire que l'état local.
- Toutes les routes de resynchronisation et leurs alias (`accounts/resync`,
  `accounts/reconcile`, `resync`, `reconcile`, `POST /shared-services/resync`) sont
  enregistrées dans `server.go` et présentes dans `/api/v1/openapi.json`.
- La resynchronisation n'exécute un travail réel que si un adaptateur runtime est
  injecté/configure (`MINICLOUD_*_BACKEND_URL` ou `AttachSharedServicesRuntime`) ; sinon
  elle renvoie `status: not_configured` sans échouer. La projection continue
  des comptes est assurée en arrière-plan par le job `directory-sync-shared`
  (voir section dédiée).
- Les comptes exposés par `GET /shared-services/{service}/accounts` restent en lecture
  seule : aucune route de création/mise à jour/désactivation manuelle n'existe ; le
  cycle de vie suit les utilisateurs de façon asynchrone (état désiré + job
  `directory-sync-shared`) et la resynchronisation réconcilie les comptes
  existants.

## Comptes automatiques (Chat, Meet, Drive, VPN, Git, Notify fédéré, Message Broker)

- Endpoint : `GET /api/v1/tenants/{tenantUid}/shared-services/{service}/accounts`
  (`service` ∈ `chat`, `meet`, `drive`, `vpn`, `git`, `gotify`, `ntfy`, `broker`).
- La liste est en lecture seule et ne contient jamais de secret ni de clé privée.
- Permission : `settings/read` pour lister le registre ; les droits d'usage par service
  restent contrôlés par les actions `shared/*`.
- CLI : `minicloudctl platform shared-accounts [--service chat|meet|drive|vpn]`.
- Terraform : data sources `minicloud_shared_service_accounts` et
  `minicloud_shared_service_access`.


## Notify fédéré (Gotify et ntfy) et jetons personnels

Les services partagés `gotify` et `ntfy` projettent les comptes utilisateurs du
registre vers les backends de notification. Gotify utilise OIDC natif
(`GOTIFY_OIDC_*`, claim `uid` = UID principal MiniCloud, groupe admin `admins`,
lien par nom d'utilisateur). L'application OIDC Gotify peut déclarer
`requiredPermission = "shared/notify/use"` pour que l'URL directe soit refusée
après retrait du droit ; ntfy reste autorisé par permission RBAC + ticket SSO
courtaud et ses admins restent réservés au groupe `admins`. L'application OIDC Gotify autorise à la fois le
callback web `https://gotify.<domaine>/auth/oidc/callback` et le callback natif
Android `gotify://oidc/callback` (schéma custom strictement whitelisté côté
MiniCloud Identity). ntfy 2.14 n'a pas d'OIDC natif : MiniCloud fournit
un SSO centralisé via la session du portail (`GET .../shared-services/ntfy/sso`)
qui réutilise/crée un jeton web caché pour le compte ntfy fédéré, puis redirige
vers `https://ntfy.<domaine>/sso#user=…&ticket=…&topic=…` (fragment court à
usage unique, sans jeton longue durée). La page de bootstrap servie par la
passerelle Caddy du pod ntfy échange ce ticket via
`POST /api/v1/tenants/{tenant}/shared-services/ntfy/sso/ticket` (CORS contrôlé,
`Cache-Control: no-store`), stocke le jeton obtenu dans le localStorage/IndexedDB
du webapp puis relaie le reste vers ntfy ; le webapp ntfy a `enable_login=true`
et les comptes gardent l'ACL `deny-all` + topic personnel déterministe.
Les comptes administrateurs de service (`minicloud` pour Gotify,
`minicloud-admin` et `homelab` pour ntfy) ne sont jamais modifiés ni supprimés.

Configuration runtime (variables d'environnement, secrets jamais journalisés) :

- `MINICLOUD_GOTIFY_BACKEND_URL`, `MINICLOUD_GOTIFY_ADMIN_USER`,
  `MINICLOUD_GOTIFY_ADMIN_PASSWORD`/`_FILE` ou
  `MINICLOUD_GOTIFY_ADMIN_PASSWORD_SECRET` (nom KeyVault ou `secret://...`),
  `MINICLOUD_GOTIFY_PUBLIC_URL` ;
- `MINICLOUD_NTFY_BACKEND_URL`, `MINICLOUD_NTFY_ADMIN_USER`,
  `MINICLOUD_NTFY_ADMIN_PASSWORD`/`_FILE` ou
  `MINICLOUD_NTFY_ADMIN_PASSWORD_SECRET`, `MINICLOUD_NTFY_PUBLIC_URL`.

API self-service (authentification utilisateur + permission `shared/notify/use`,
isolation stricte par utilisateur, audit sans secret) :

- `GET /api/v1/tenants/{tenantUid}/shared-services/{gotify|ntfy}/me` : compte
  fédéré ; Gotify expose `ssoSupported=true` et `ssoUrl`
  (`/auth/oidc/login?name=MiniCloud`, paramètre `name` requis par Gotify v3),
  ntfy expose `ssoSupported=true`, `ssoUrl` (bootstrap SSO MiniCloud),
  `personalTopic` et `acl` ;
- `GET /api/v1/tenants/{tenantUid}/shared-services/ntfy/sso` : redirection SSO
  centralisée vers le webapp ntfy (`/sso#user=…&ticket=…&topic=…`,
  `Cache-Control: no-store`), sans exposer le jeton dans l'audit ni dans les
  listes de métadonnées ;
- `POST /api/v1/tenants/{tenantUid}/shared-services/ntfy/sso/ticket`
  (`{"ticket":"..."}`) : échange un ticket opaque à usage unique (60 s) contre
  le jeton web ntfy, une seule fois, sans authentification supplémentaire
  (le ticket est le secret), avec CORS `Access-Control-Allow-Origin: *` et
  `Cache-Control: no-store` ;
- `GET /api/v1/tenants/{tenantUid}/shared-services/{gotify|ntfy}/tokens` :
  métadonnées uniquement, jamais le secret ;
- `POST .../tokens` (`{"label":"..."}` optionnel) et
  `POST .../tokens/{id}/rotate` : le jeton en clair est renvoyé une seule fois ;
- `POST /api/v1/tenants/{tenantUid}/shared-services/{ntfy|gotify}/application-password`
  (alias générique de `POST .../shared-services/{service}/application-password`,
  également accepté pour `chat`) : génère un mot de passe aléatoire, l'applique
  au compte local de l'utilisateur sur l'instance du service et le renvoie une
  seule fois (`Cache-Control: no-store`, jamais relu par `GET`, jamais journalisé
  ni audité en clair) pour les applications natives sans OIDC (par exemple ntfy
  Android). Une nouvelle génération remplace immédiatement l'ancien mot de passe ;
- `DELETE .../tokens/{id}` : révocation idempotente côté backend.

Les secrets (jetons personnels et mots de passe applicatifs) ne sont affichés
qu'une seule fois dans le portail : ils vivent uniquement dans l'état mémoire de
la session, sont effacés au changement de route, au changement de périmètre et à
la déconnexion, et ne sont jamais mis en cache ni relus depuis l'API.

Les états de compte (mot de passe local aléatoire utilisé pour appeler les API
utilisateur et métadonnées/jetons) sont chiffrés AES-GCM via `secrets.Service`
sous des références déterministes
`secret://shared-services/{service}/accounts/{tenantUid}/{principalUid}`.

## Cycle de vie asynchrone, tombstones et job `directory-sync-shared`

Les mutations utilisateur (création, mise à jour, désactivation, suppression,
groupes, rôles) persistent l'état désiré dans le registre
`SharedServiceAccount` et rendent la main immédiatement : aucune mutation
utilisateur n'appelle synchroneusement un adaptateur de service partagé depuis
un handler HTTP. Les routes d'administration explicites de resynchronisation
(`POST .../shared-services/{service}/accounts/resync`, alias, et
`POST .../shared-services/resync`) restent en revanche synchrones : elles
appellent `rt.Sync` par compte puis `ReconcileService` pendant la requête et
attendent le résultat avant de répondre. La projection continue vers les
backends est assurée par le planificateur de jobs persistants (`internal/jobs`,
modèles Ent `JobDefinition`/`JobRun`, tables `job_definitions`/`job_runs`) qui
enregistre le handler `directory-sync-shared` :

- un scope isolé par couple tenant/service
  (`tenant:<tenantUid>/service:<chat|meet|drive|vpn>`) avec métadonnées
  `TenantUID`/`InstanceUID`, intervalle par défaut 30 s et lot de 500 comptes
  avec curseur rotatif ; un échec sur un service ou un tenant ne fait reculer
  que le backoff de son propre scope ;
- avant chaque passe, les comptes manquants du tenant/service sont backfillés
  de façon idempotente (`BackfillSharedServiceAccountsFor`, utilisé aussi par
  le backfill global `BackfillSharedServiceAccounts`) ;
- chaque compte est résolu avec son profil (`Name`, `Email`) et ses groupes
  effectifs (`EffectiveGroups` : groupes explicites, claims et groupes
  imbriqués) ; le champ `roles` est transmis comme tableau et alimenté depuis
  les mappings groupe → rôle applicatif pour Git/Forgejo (`read`/`write`/`admin`)
  et Chat (`prosody:admin` pour `shared/chat/admin`, le rôle applicatif admin
  Chat ou un admin tenant) ; les autres services s'appuient sur les permissions
  RBAC et le contrôleur MiniCloud. Ces champs transitoires ne sont jamais
  sérialisés dans l'API des comptes et aucun `passwordHash`, secret ou clé
  privée n'est exposé ;
- un service sans adaptateur configuré est ignoré (`skipped`) : son compte
  reste enregistré, aucune erreur n'est émise et les ticks successifs répétés
  n'ajoutent pas d'audit ; les routes de resynchronisation existantes
  continuent de répondre `status: not_configured` sans échouer ;
- un échec par compte est isolé et agrégé dans une erreur expurgée ; le run
  passe en `failed`, le curseur conserve la progression partielle (au moins un
  compte `succeeded` ou `skipped`) et le scheduler réessaie avec un backoff
  exponentiel borné à 15 min ; une panne d'un scope ne bloque pas les autres ;
- l'exécution est au moins une fois et idempotente ; le scheduler audite
  `jobs.run` de façon anti-spam : un run planifié réussi n'est audité que lors
  d'une transition de statut de la définition (par exemple premier succès
  `pending → succeeded`, reprise `failed → succeeded`) et chaque échec est
  audité ; les ticks planifiés réussis ou entièrement `skipped` répétés
  n'ajoutent aucun événement. Le déclenchement manuel est audité au moment de
  la mise en file (`jobs.run.manual`) et un run manuel en échec ajoute un
  audit `jobs.run` (pas de doublon `jobs.run` pour un run manuel réussi). Un
  run manuel met à jour le curseur, le statut et les compteurs de sa définition
  sans déplacer `nextRunAt` ; en cas d'échec partiel, la progression partielle
  du curseur est conservée. Tous les audits sont expurgés de tout secret.

### Tombstones de suppression

- La suppression d'un utilisateur retire immédiatement ses jetons, refresh
  tokens, attributions de rôles, appartenances aux groupes et son principal
  MiniCloud (l'accès MiniCloud est donc révoqué immédiatement), et marque ses
  lignes `SharedServiceAccount` en statut `Deleted` dans la même transaction.
- Le tombstone reste masqué des surfaces de lecture (`GET .../accounts` filtre
  `Deleted`) mais reste visible du réconciliateur asynchrone
  (`ListSharedServiceAccountsAll`).
- `directory-sync-shared` appelle l'opération `Delete` de l'adaptateur ; la
  ligne n'est purgée qu'après confirmation du backend. Si le backend est
  indisponible, le tombstone est conservé et rejoué aux ticks suivants avec
  retry/backoff (chaque échec est audité, pas les ticks réussis répétés) ; les
  mises à jour ordinaires d'un principal ne ressuscitent jamais un tombstone.
- Aucun contenu ni donnée applicative (dépôts, fichiers, réunions) n'est
  supprimé par le scheduler ; seule la suppression du compte backend est
  demandée.
- Limite actuelle : il n'existe pas encore d'état persisté dédié
  `pendingRevocation` avec échéance/SLA de 30 s distinct des tombstones
  `Deleted` ; la révocation immédiate de l'accès MiniCloud et le retry
  asynchrone de la suppression backend sont couverts par le flux ci-dessus.

### API, CLI et portail des jobs

- `GET /api/v1/jobs` (`settings/read`, scope tenant) renvoie uniquement les
  définitions et runs possédés par le tenant de l'appelant : définitions
  persistées (`jobName`, `tenantUid` additif, `scopeKey`, `enabled`,
  `intervalSeconds`, `cursor`, `status`, `lastError`, `failureCount`,
  `nextRunAt`, `lastRunAt`, `lastSucceededAt`) et les 50 derniers runs (`uid`,
  `jobName`, `tenantUid` additif, `scopeKey`, `trigger`, `status`, compteurs
  `processed`/`succeeded`/`failed`/`skipped`, `error`, horodatages), avec
  erreurs expurgées à la lecture. Les définitions `platform` sans
  `tenant_uid` restent internes et ne sont pas exposées à cette route.
- `POST /api/v1/jobs/{name}/run` (`settings/manage`, scope tenant) accepte un
  corps optionnel `{"scopeKey":"platform"}` (défaut `platform` pour les jobs
  génériques ; les scopes du job `directory-sync-shared` sont de la forme
  `tenant:<tenantUid>/service:<service>`) et met un run en file (`202 Accepted`,
  `trigger: "manual"`, `status: "queued"`, `tenantUid` additif) ; le run est
  exécuté par le contrôleur au tick suivant, jamais en concurrence avec un run
  du même scope. Un job/scope inexistant ou appartenant à un autre tenant
  répond `404` ; un job désactivé ou orphelin répond `409` ; `400` si le corps
  est invalide ; le déclenchement est audité une seule fois par le scheduler
  (`jobs.run.manual`) sans secret. Si le scheduler n'est pas monté, les routes
  répondent `503`.
- Fiabilité du scheduler : au début de chaque tick (sous lease leader), les
  runs `running` bloqués depuis plus de 10 min sont marqués `failed`
  (expurgé, `finishedAt` renseigné, audit `jobs.run`) et les runs `queued`
  de plus de 1 h sont expirés de la même façon ; ils deviennent ensuite
  purgeables par `PurgeJobRuns` ; le handler récurrent `job-history-cleanup`
  (scope `platform`, intervalle 6 h, rétention 30 jours) exécute cette purge.
  Une définition dont le handler est retiré ou
  dont le scope n'est plus retourné par `Scopes` est désactivée avec
  `status: "orphaned"` au lieu d'échouer/auditer à chaque tick, puis réactivée
  si le scope revient ; une erreur transitoire de `Scopes` saute simplement le
  tick sans exécuter la définition ni l'orpheliner. `EnsureJobDefinition`
  rafraîchit `interval_seconds`/`batch_size`/`tenant_uid` des définitions
  existantes sans écraser curseur, compteurs, horodatages ni état runtime.
- CLI : `minicloudctl platform jobs list [--output table|json]` et
  `minicloudctl platform jobs run --name <job> [--scope <scope>]`.
- Portail : **Plateforme → Services MiniCloud → Jobs récurrents** affiche
  job, portée, statut, intervalle, prochaine exécution et dernière erreur, avec
  rafraîchissement et bouton **Lancer**.
- Le socle est générique (SaaS/PaaS/natif) et ne contient pas encore les vagues
  d'intégration métier (Git SaaS/PaaS, credentials non-OIDC, services natifs) ;
  la spec et le plan `2026-12-27-platform-integration-jobs-*` servent de
  référence pour ces vagues. Le contrôleur conserve par ailleurs le rapport de
  compatibilité `sharedServices` de son cycle d'autonomie en plus du scheduler.

## MiniCloud Chat

- Backend interne : **stack officielle Snikket** (`snikket-server`,
  `snikket-web-portal`, `snikket-web-proxy`, images `stable` épinglées par digest
  dans `internal/images/images.go`) derrière l'adaptateur JSON/HTTP injectable
  (`MINICLOUD_CHAT_*` ou mode embarqué).
- Permissions RBAC : `shared/chat/use` pour l'interface simple et le SSO ;
  `shared/chat/admin` (ou rôle applicatif `admin` sur `minicloud-chat`, ou admin
  tenant) pour l'administration Snikket. Les jetons service principal et
  identités managées sont refusés pour les actions admin.
- Administrable via l'API des comptes partagés, la CLI, le portail (écran Services
  MiniCloud) et Terraform (data sources comptes/accès).
- Interface simple et endpoints utilisateur :
  - `GET /api/v1/tenants/{tenantUid}/shared-services/chat/me` (utilisateur actif
    + `shared/chat/use`) renvoie l'état du compte, le JID, le domaine/serveur, le
    port client TLS direct et les URLs portail/web/WebSocket/BOSH, sans mot de
    passe et sans rotation de credential ;
  - `POST .../shared-services/chat/application-password` (alias générique
    `application-password`) génère un mot de passe applicatif aléatoire, l'applique
    au compte Snikket et le renvoie une seule fois (`Cache-Control: no-store`)
    pour les clients XMPP sans OIDC ;
  - `GET .../shared-services/chat/sso` ouvre le portail web Snikket via SSO court
    (bouton secondaire **Ouvrir le portail Snikket** dans le panneau simple) ;
  - `GET .../shared-services/chat/admin` (admin Chat uniquement, `403` sinon sans
    appel backend, audit `shared.chat.admin`, `no-store`/`no-referrer`) redirige
    vers la passerelle `https://chat.<domaine>/minicloud-admin?code=…` qui
    consomme le lien SSO à usage unique et ouvre directement `/admin/` avec le
    rôle `prosody:admin`, sans exposer le secret admin. Le portail n'affiche le
    lien **Administration Snikket** que si le serveur le confirme
    (`canAdmin`/`adminUrl` dans `/shared-services/access` et `chatAdmin` dans
    `/api/v1/me`).
- Le bouton **Ouvrir MiniCloud Chat** ouvre le panneau simple MiniCloud
  (`/platform/services?service=chat`), comme Meet et Message Broker. Le panneau
  expose l'état, le JID, les points de connexion, le mot de passe via
  `SecretReveal`, la copie/QR (jamais de QR pour le mot de passe), un guide
  « Comment l'utiliser / me connecter » (Snikket Android, desktop XMPP, web),
  le bouton **Ouvrir le portail Snikket** et le lien **Administration Snikket**
  réservé aux admins.
- JID canonique : l'identifiant externe opaque (`tenant:subject@chat.minicloud`)
  est distinct du JID XMPP `<localpart>-<hash>@chat.minicloud.ar-philipot.fr`
  (`internal/chatjid`), stable et isolé par tenant ; le suffixe hache le tenant
  et le sujet complet pour éviter toute collision après normalisation du
  localpart et ne peut jamais égaler l'admin interne `minicloud-admin`.
- Endpoint credential (utilisateur actif + `shared/chat/use`, audit sans secret) :
  `POST /api/v1/tenants/{tenantUid}/shared-services/chat/credential` renvoie une
  seule fois `jid`, `username`, `localpart`, `domain`, `server`, `clientPort`
  (`5223`), `directTls: true`, `password`, `portalUrl`,
  `websocketUrl` (`wss://chat.<domaine>/xmpp-websocket`), `boshUrl`
  (`https://chat.<domaine>/http-bind`) et `webUrl`. Chaque appel effectue une
  rotation officielle du mot de passe (invitation reset Snikket) et invalide
  immédiatement l'ancien ; aucun mot de passe n'est journalisé, audité ou
  persisté par MiniCloud.
- Mode backend embarqué : `MINICLOUD_CHAT_EMBEDDED=true` déploie le pod
  `minicloud-saas-global-chat-backend-<uid-court>-pod` :
  - conteneur applicatif `minicloud-sidecar chat-backend` (image Snikket server
    pour disposer de `prosodyctl` lors du bootstrap de l'admin interne) ; état
    métadonnées 0600 dans `/snikket/minicloud/state.json` (aucun secret) ;
  - sidecar officiel `snikket` (Prosody Snikket, TLS direct natif 5223 avec
    certificat CA interne MiniCloud monté dans
    `/snikket/letsencrypt/live/<domaine>/`, MUC `groups.<domaine>`, upload
    `share.<domaine>`, TURN désactivé) ;
  - sidecar officiel `portal` (portail web Snikket sur `127.0.0.1:5765`) ;
  - sidecar officiel `proxy` (nginx Snikket routant portail, `/http-bind`,
    `/xmpp-websocket`, `/admin_api`, `/upload`, `/invites_api`, `.well-known`
    sur le port pod 8080, exposé en TLS CA interne sur `127.0.0.1:18092`) ;
  - ports loopback : API TLS `127.0.0.1:18094`, web TLS `127.0.0.1:18092`,
    listener c2s TLS natif Snikket `127.0.0.1:18093` (`NoTLS`, consommé par le
    bridge TLS CA MiniCloud de Corvus pour le stream public 5223) ; 5222/5269 ne
    sont jamais publiés ;
  - secrets KeyVault : `secret://platform/chat/backend-token`,
    `secret://platform/chat/portal-secret-key`,
    `secret://platform/chat/snikket-admin-password`,
    `secret://platform/chat/sso-token`. Le module Prosody interne
    `mod_minicloud_portal_sso.lua` expose uniquement sur la boucle locale
    interne (`127.0.0.1:5280/minicloud_sso/login`, protégé par ce jeton) la
    création d'un code OAuth2 à usage unique pour le portail web Snikket. Le
    contrôle plane expose `GET
    /api/v1/tenants/{tenantUid}/shared-services/chat/sso` (utilisateur actif +
    `shared/chat/use`, `Cache-Control: no-store`) qui redirige vers ce lien de
    connexion ; le compte XMPP/SCRAM et le credential Android restent inchangés.
    L'admin interne Snikket
    (`minicloud-admin`) est bootstrapé via le flux officiel `prosodyctl shell
    invite create_account --admin` + `register_api/register` puis OAuth2 ;
  - provisioning des comptes : le shim appelle l'API admin locale 5280
    (`POST /admin_api/invites/account` avec rôles/groupes, puis
    `POST /register_api/register` ; `PATCH /admin_api/users/{localpart}` pour
    activation/désactivation ; `DELETE` pour suppression ; `POST
    /admin_api/invites/reset` + register pour rotation). Rôle
    `prosody:registered` par défaut, `prosody:admin` si les attributions RBAC
    effectives accordent `rbac/manage`, `settings/manage` ou `shared/chat/admin`,
    ou si le rôle applicatif `admin` de `minicloud-chat` est mappé au groupe de
    l'utilisateur ; un simple groupe nommé `admins` sans attribution RBAC ni
    mapping applicatif ne suffit pas. Les groupes Snikket sont synchronisés
    via `/admin_api/groups` ; en cas d'échec de liste/création/ajout/retrait,
    l'erreur remonte et les IDs synchronisés ne sont enregistrés qu'après succès
    complet pour être rejoués.
- Variables : `MINICLOUD_CHAT_EMBEDDED`, `MINICLOUD_CHAT_RESOURCE_UID`,
  `MINICLOUD_CHAT_DOMAIN` (défaut `chat.minicloud.ar-philipot.fr`),
  `MINICLOUD_CHAT_PUBLIC_URL`, `MINICLOUD_CHAT_PORTAL_URL`,
  `MINICLOUD_CHAT_ADMIN_EMAIL`, et en mode externe `MINICLOUD_CHAT_BACKEND_URL`,
  `MINICLOUD_CHAT_BEARER_TOKEN`, `MINICLOUD_CHAT_CA_PEM`/`MINICLOUD_CHAT_CA_FILE`.
- Web : portail officiel Snikket à `https://chat.minicloud.ar-philipot.fr/` ;
  BOSH `/http-bind` et WebSocket `/xmpp-websocket` servis par Prosody Snikket
  (vérifiés) ; hôtes `groups.chat.<domaine>` et `share.chat.<domaine>` déclarés
  avec routes ingress/Corvus et certificats ACME dédiés.
- Snikket Android : JID complet + mot de passe applicatif ; découverte via SRV
  XEP-0368 `_xmpps-client._tcp.chat.<domaine>` → `0 1 5223 chat.<domaine>.`
  (sinon configuration manuelle : serveur `chat.minicloud.ar-philipot.fr`, port
  `5223`, TLS direct activé ; 5222/STARTTLS non exposé). Corvus termine le TLS
  public ACME sur 5223 puis ré-émet un TLS CA MiniCloud vérifié vers le listener
  natif Snikket via son bridge intra-pod. Le mode `tls_termination=corvus` est
  requis pour ce stream. Comme cette double terminaison TLS rend le channel
  binding `tls-exporter` incohérent (le client et Prosody ne voient pas la même
  session TLS), Prosody n'annonce pas `SCRAM-SHA-1-PLUS` : les clients
  choisissent `SCRAM-SHA-1` sur le flux TLS vérifié.
- Limites : un seul nœud Prosody Snikket, pas de fédération S2S publique
  exposée, TURN Snikket désactivé, pas de HA.

## MiniCloud Meet

- Backend interne : Jitsi Meet (Prosy, Jicofo, JVB, web) derrière un adaptateur
  injectable ou `MINICLOUD_MEET_*`.
- Permission RBAC : `shared/meet/create` pour créer et, sans `settings/read` ni
  `settings/manage`, pour lister uniquement ses propres réunions actives ;
  `settings/read` ou `settings/manage` donne la liste tenant-wide ; le propriétaire
  ou `settings/read` peut consulter le détail, le propriétaire ou
  `settings/manage` peut révoquer.
- Endpoints :
  - `POST /api/v1/tenants/{tenantUid}/shared-services/meet/meetings` (titre, lobby,
    mot de passe optionnel, durée 5 à 480 min, participants max selon configuration)
  - `GET /api/v1/tenants/{tenantUid}/shared-services/meet/meetings` : sans
    `settings/read`/`settings/manage`, un utilisateur `shared/meet/create` ne voit
    que ses propres réunions actives ; avec `settings/read` ou `settings/manage`,
    liste tenant-wide. Exclut par défaut les réunions expirées ;
    `?includeExpired=true|1|yes` les retourne uniquement aux appelants
    `settings/manage` (`settings/manage` suffit ; `403` sinon, y compris pour un
    simple `shared/meet/create` ou `settings/read`).
  - `GET /api/v1/tenants/{tenantUid}/shared-services/meet/meetings/{uid}` (détail sans
    mot de passe ni JWT modérateur)
  - `PATCH /api/v1/tenants/{tenantUid}/shared-services/meet/meetings/{uid}` : modifie
    titre, lobby, expiration (5 à 480 min) et mot de passe (chaîne vide pour effacer) ;
    réservé aux utilisateurs actifs propriétaires ou disposant de `settings/manage` ;
    audit `shared.meet.meeting.update` sans secret.
  - `DELETE /api/v1/tenants/{tenantUid}/shared-services/meet/meetings/{uid}` (alias
    `POST .../{uid}/revoke`) : révoque la salle via l'adaptateur si configuré et
    persiste un tombstone chiffré pour masquer la réunion après redémarrage.
  - `GET /api/v1/tenants/{tenantUid}/shared-services/meet/meetings/{uid}/lobby` :
    liste des invités en attente dans le lobby natif (propriétaire ou
    `settings/manage` uniquement ; `403` pour les autres utilisateurs et les
    invités ; `200` avec `available: false`, `lobbyModeration: false` et
    `reason: "lobby_moderation_unavailable"` si l'adaptateur n'a pas la
    capacité lobby) ;
  - `POST .../meet/meetings/{uid}/lobby/{requestId}/approve` et
    `POST .../lobby/{requestId}/deny` : admission/refus d'un invité par le
    modérateur propriétaire ou `settings/manage` (`404` demande/salle inconnue,
    `503 lobby_moderation_unavailable` sans capacité, audit
    `shared.meet.lobby.approve|deny` sans nom d'invité ni secret) ;
  - `POST .../meet/meetings/cleanup` (`settings/manage`) : purge idempotente des
    réunions expirées, également exécutée par la maintenance serveur.
- La création renvoie le lien invité ; lorsque l'adaptateur Meet est configuré, la
  réponse contient aussi le JWT/lien modérateur et la limite de participants. Ces
  secrets ne sont jamais listés par `GET .../meetings` ni par le détail.
- **Contrainte importante** : création, détail et révocation exigent un principal de
  type **utilisateur** (`p.Kind=user`). Un jeton de service principal (par exemple
  Terraform configuré en `client_credentials` sans jeton utilisateur) reçoit `403`.
  La ressource Terraform `minicloud_meet_meeting` fonctionne donc avec un jeton
  utilisateur.
- Configuration serveur : adaptateur injecté ou variables `MINICLOUD_MEET_BACKEND_URL`,
  `MINICLOUD_MEET_BEARER_TOKEN`, `MINICLOUD_MEET_CA_FILE`/`MINICLOUD_MEET_CA_PEM`,
  `MINICLOUD_MEET_JWT_SECRET`, `MINICLOUD_MEET_DOMAIN`, `MINICLOUD_MEET_PUBLIC_URL`,
  `MINICLOUD_MEET_JOIN_BASE_URL`, `MINICLOUD_MEET_MAX_PARTICIPANTS`,
  `MINICLOUD_MEET_DEFAULT_MAX_PARTICIPANTS` (défaut 100), `MINICLOUD_MEET_AUDIENCE`,
  `MINICLOUD_MEET_ISSUER`, `MINICLOUD_MEET_DEFAULT_DURATION_MINUTES`,
  `MINICLOUD_MEET_MAX_DURATION_MINUTES`, `MINICLOUD_INTERNAL_DOMAIN`. Le transport
  accepte un bundle CA interne via `MINICLOUD_MEET_CA_FILE` ou `MINICLOUD_MEET_CA_PEM`.
  Les réglages persistés `maxParticipants` et `lobby` de la configuration
  `shared-services` du tenant sont appliqués par défaut à la création (la requête
  explicite reste prioritaire dans la limite du quota configuré). La limite par
  défaut de l'adaptateur est **100 participants** (`MINICLOUD_MEET_MAX_PARTICIPANTS`
  peut la relever jusqu'à 1000 dans `minicloudd.env`, avant de modifier la
  configuration persistée). `maxParticipants` est validé à l'enregistrement de la
  configuration et à la création/mise à jour des réunions contre la limite réelle
  de l'adaptateur ; une valeur supérieure est refusée en `422` avec une erreur
  explicite. Le module Terraform homelab plafonne donc `meet_max_participants` à 100.
- Mode backend embarqué (recommandé pour le homelab) :
  `MINICLOUD_MEET_EMBEDDED=true` déploie l'ensemble Jitsi comme un pod MiniCloud
  standard multi-sidecars nommé
  `minicloud-saas-global-meet-backend-<uid-court>-pod` (unité
  `minicloud-saas-global-meet-backend-<uid-court>.service`) :
  - conteneur applicatif `minicloud-sidecar meet-backend` (backend Go, volume
    `/data`, état `meet-state.json` en `0600`, API interne `127.0.0.1:18090`
    publiée sur `127.0.0.1:18091` via le sidecar TLS CA MiniCloud) ;
  - sidecars Jitsi épinglés par digest :
    `docker.io/jitsi/prosody:prosody-13.0.6@sha256:8a136ac93d037239241dfc9862403be326d34362557d6ccd3656bd59f9a58b28`,
    `docker.io/jitsi/jicofo:jicofo-1.0-1184-1@sha256:fc6e6c35a69e3d2b0d0c50fcccad3d9ad706ffd60a692670d758e0b94390bcb5`,
    `docker.io/jitsi/jvb:jvb-2.3-297-gcdc92a16b-1@sha256:aff69b924c4ba8eb24c842fce927dceaf058422e7a82149c39c8e7c78f3015ce`,
    `docker.io/jitsi/web:web-1.0.9300-1@sha256:55da49bca20725a6d28e370d3b0fca7cb13845760ae439d5d1644ef6cfa31323` ;
  - port web Jitsi `8000` publié uniquement sur `127.0.0.1:18084` et routé par
    l'ingress pour `https://meet.<host-public-url>` à la place du portail ;
  - port UDP `10000` publié directement (`NoTLS`, `0.0.0.0`) pour le JVB ; la box
    doit rediriger `10000/udp` vers l'hôte et le pare-feu l'autoriser. Renseigner
    `MINICLOUD_MEET_JVB_ADVERTISE_IPS` (ou `MINICLOUD_PUBLIC_IP`/`public_ip` configuré)
    avec l'IP publique pour les candidats ICE ; sinon STUN est utilisé ;
  - volumes configurables par sidecar (`/config` Jitsi, `/var/lib/prosody`) et
    tmpfs `/run`/`/tmp` ; secrets générés/réutilisés dans le coffre plateforme :
    JWT Jitsi, jeton API backend, jeton interne Prosody, mots de passe Jicofo et JVB
    (`secret://platform/meet/*`). L'UUID est persisté dans
    `<state-dir>/platform-meet.json` (ou fourni par `MINICLOUD_MEET_RESOURCE_UID`).
  - Le module Prosody `mod_minicloud_rooms.lua` est embarqué et monté dans
    `/prosody-plugins-custom` : il accorde l'affiliation modérateur aux JWT
    `context.user.moderator`, interdit toute auto-promotion invité et interroge le
    backend toutes les 2 s pour détruire les salles révoquées/expirées et appliquer
    les mises à jour de mot de passe/quota/lobby/expiration. Il synchronise aussi
    le lobby natif (`persistent_lobby`) avec le backend interne
    (`/internal/jitsi/lobby/sync`) : rapport des invités en attente en excluant
    toujours les modérateurs/propriétaires, puis application des actions
    `approve` (affiliation `member` + invitation MUC) ou `deny` (retrait du lobby,
    jamais d'affiliation) ; un invité ne peut ni s'auto-admettre ni admettre un
    autre invité. La durée de réservation
    renvoyée par `/internal/jitsi/conference` est volontairement longue (10 ans)
    pour que `mod_reservations` ne détruise jamais une salle active avant
    l'expiration autoritative ; `mod_minicloud_rooms` applique `expiresAt` en direct,
    y compris après extension/raccourcissement via `PATCH`, et conserve un repli
    local sur la dernière expiration connue si le backend est momentanément
    injoignable. Les salles expirées/révoquées sont détruites et leur nom reste
    bloqué (rejoin refusé). Le module Jitsi `reservations` applique lobby, mot de
    passe, quota participants à la création de salle via
    `/internal/jitsi/conference`. Les JWT HS256 sont signés/vérifiés par MiniCloud
    (`aud=jitsi`, `iss=minicloud`, `room`, `context.user.moderator`).
  - Invités/lobby : `ENABLE_GUESTS=1` active le VirtualHost standard
    `guest.meet.jitsi` (`jitsi-anonymous`) et `anonymousdomain` côté web Jitsi ;
    `JWT_ALLOW_EMPTY=false` interdit les sessions sans jeton sur le domaine
    principal, tandis que le module Prosody `reservations` est chargé sur le
    VirtualHost invité avec `reservations_api_prefix` pour que toute création de
    salle passe par le backend (une salle inconnue est refusée). Le module
    `token_verification` avec `token_verification_require_token_for_moderation =
    true` empêche un invité de modifier la salle ou de s'auto-promouvoir. Les
    invités sans JWT restent dans le lobby tant qu'un modérateur ne les admet
    pas.
  - OIDC/Jitsi : l'application OIDC gérée `minicloud-meet` (publique, PKCE S256,
    `trusted=true`) alimente l'adaptateur MiniCloud `GET /auth/meet` →
    `POST/GET /auth/meet/callback` ; `webEnv["TOKEN_AUTH_URL"]` pointe vers
    `https://<plateforme>/auth/meet?state={state}`. L'adaptateur réutilise la
    session MiniCloud (`prompt=none`), n'émet de JWT modérateur que pour une
    réunion existante détenue par l'utilisateur (jamais pour une salle inconnue)
    et renvoie les visiteurs non connectés sur le lien invité sans jeton.
  - Le backend conforme expose le contrat Meet (`/api/v1/health`,
    `/api/v1/accounts/{externalID}`, `/api/v1/accounts/{externalID}/disable`,
    `/api/v1/rooms/{room}/policy`, `/api/v1/rooms/{room}/revoke`) et les endpoints
    internes Prosody (`/internal/jitsi/conference`, `/internal/jitsi/rooms/check`)
    protégés par un jeton distinct obligatoire (`MEET_BACKEND_TOKEN` et
    `MEET_INTERNAL_TOKEN` non vides et différents ; le backend refuse de démarrer
    sinon). Les comptes, politiques et révocations sont
    persistés en `0600` ; une révocation survit au redémarrage et refuse toute
    nouvelle salle/JWT pour la salle concernée.
- Surfaces : CLI `minicloudctl platform meet list|create|show|delete [--yes]`, portail
  **Plateforme → Services MiniCloud → MiniCloud Meet** (liste, détail, édition
  titre/lobby/expiration/mot de passe, révocation confirmée, file de lobby
  propriétaire avec **Admettre**/**Refuser**, rafraîchissement manuel et polling,
  masquage automatique des cartes/liens à `expiresAt`, lien modérateur et lien
  invité copiables, QR invité uniquement, guide « Comment l'utiliser / me
  connecter »), Terraform ressource `minicloud_meet_meeting` et data source
  `minicloud_meet_meetings` (sans mot de passe).
- Limites : `PATCH /meet/meetings/{uid}` existe côté API et dans l'OpenAPI avec
  l'alias `POST .../{uid}/revoke` ; le portail expose l'édition, mais la CLI et
  Terraform n'exposent pas encore la mise à jour d'une réunion ; création, PATCH
  et révocation exigent un jeton utilisateur (`403` pour un service principal) ;
  le JWT/lien modérateur n'est renvoyé qu'à la création (jamais dans les listes ni
  le détail) et reste copiable comme secret ; en l'absence de capacité lobby
  native, le panneau affiche un état honnête et propose le lien modérateur Jitsi
  de repli ; homelab : une instance JVB, pas de HA multi-nœuds, pas
  d'enregistrement/transcription par défaut, UDP/10000 ou TURN/TCP 443. Une salle déjà active voit une modification de lobby
  appliquée après recréation de la salle (mot de passe/quota/expiration — extension
  comme raccourcissement — sont mis à jour à chaud, la révocation et l'expiration
  détruisent la salle sous ~2 s). La révocation par JTI individuel n'est pas exposée
  par l'API Meet (la révocation de salle couvre tous ses jetons) ; l'expiration des
  JWT reste imposée par Jitsi et le contrôle salle.

## MiniCloud Git

- Service partagé `git` (SaaS soft multi-tenant via un pont Forgejo externe),
  adaptateur `GitAdapter` sur le contrat HTTP standard (`PUT`/disable/`DELETE`/
  health), variables `MINICLOUD_GIT_BACKEND_URL`, `MINICLOUD_GIT_BEARER_TOKEN`,
  `MINICLOUD_GIT_CA_PEM`.
- Permission RBAC : `shared/git/use` (`canUse`) ; l'application OIDC peut
  déclarer `requiredPermission = "shared/git/use"` pour refuser aussi l'URL
  directe. Le bouton **Ouvrir MiniCloud Git** passe par le relais serveur
  `GET /api/v1/tenants/{tenantUid}/shared-services/git/sso` (session +
  permission, redirection `no-store`/`no-referrer` vers l'entrée OIDC native
  `/user/oauth2/minicloud`, `503 shared_service_unavailable` sans endpoint).
- Application OIDC gérée `minicloud-git` par tenant avec rôles par défaut
  `read`, `write`, `admin` ; les mappings groupe → rôle existants alimentent le
  champ `roles` des comptes synchronisés et les claims OIDC.
- URL : `https://git.<host-public-url>` (auto), alternative
  `https://git.<tenantUid>.<internalDomain>`, endpoint personnalisé prioritaire.
- **Forgejo entièrement privé** : le provider applique par défaut
  `REQUIRE_SIGNIN_VIEW=true` (service et explore), `LANDING_PAGE=login`,
  `DEFAULT_PRIVATE=private`, `FORCE_PRIVATE=true`,
  `DEFAULT_USER_VISIBILITY=private`, `DEFAULT_ORG_VISIBILITY=private`,
  `DEFAULT_ALLOW_CREATE_ORGANIZATION=false` et
  `DISABLE_REGULAR_ORG_CREATION=true`. `/` redirige vers `/user/login` et
  aucune page anonyme (`/explore`, `/users`, `/orgs`, dépôts) n'est visible
  sans connexion. À chaque `Apply`
  avec `spec.admin`, une réconciliation idempotente passe les dépôts,
  organisations et utilisateurs existants en privé via l'API admin Forgejo
  (avec retry/backoff sur erreurs transitoires, échec immédiat sur 4xx, erreurs
  expurgées) et publie un rapport `gitPrivacyReport` en compteurs uniquement
  (aucun nom, email ou secret). Sans `spec.admin`, la migration ne peut pas
  s'exécuter : configurez le compte admin.
- Le mode PaaS `dev/git` reste disponible (Forgejo dédié) ; le job
  `directory-sync-paas` synchronise comptes/groupes/rôles via l'API admin
  Forgejo du provider (scope par tenant). Les deux modes coexistent.

## MiniCloud Drive

- Backend interne : Sync-in (adaptateur injectable ou `MINICLOUD_DRIVE_*`).
- Permission RBAC : `shared/drive/use` ; l'application OIDC peut déclarer
  `requiredPermission = "shared/drive/use"` pour refuser aussi l'URL directe.
- Le bouton **Ouvrir MiniCloud Drive** passe par le relais serveur
  `GET /api/v1/tenants/{tenantUid}/shared-services/drive/sso` (session +
  permission, redirection `no-store`/`no-referrer` vers l'entrée OIDC native
  `/api/auth/oidc/login`, `503 shared_service_unavailable` sans endpoint) ; la
  session portail existante émet le code et revient connectée.
- Les ressources `storage/drive` restent disponibles pour les drives dédiés.
- Le service et les ressources publiques utilisent l'identifiant et l'hôte
  `drive` (`https://drive.<host-public-url>`, `drive.<domain>`) : aucun ancien
  alias d'hôte `files` n'est conservé. Le panneau expose copie/QR et un guide
  de connexion (web/WebDAV/clients).

## MiniCloud Message Broker (Console Artemis)

Le service plateforme `broker` est nommé **MiniCloud Message Broker** dans le
portail et l'API (`GET /api/v1/platform/services`). Il expose la console web
ActiveMQ Artemis adossée à la ressource `messaging/broker` du tenant, sans
provisionnement automatique de ressource ni de courtier :

- **Endpoint console** : `https://broker.<host-public-url>` par défaut, résolu
  depuis la ressource `messaging/broker` du tenant (`endpointSource = "resource"`).
  Le champ `spec.consoleHost` expose la console sur un hôte dédié
  (`consoleHost = "broker.<domain>"`) tandis que `spec.host` reste dédié au
  MQTT TLS (`mqtts://<host>:8883`) et au MQTT over WebSocket TLS
  (`wss://<host>/mqtt`). Les règles edge/ingress sont générées pour les deux
  hôtes. `consoleHost` doit être un hôte distinct de `host`, possédé par le
  tenant et non réservé à la plateforme (contrôles d'admission identiques à
  `host`, y compris unicité globale contre les `host` et `consoleHost` des
  autres ressources). Sans `consoleHost`, `spec.host` reste sur le port MQTT
  (le MQTT/WSS existant continue de fonctionner) et la console n'est pas
  publiée publiquement : `consoleUrl` n'est pas émis et le service reste sans
  endpoint résolu.
- **Disponibilité** : le service n'est disponible que si le tenant possède une
  ressource `messaging/broker` exploitable (`provisioningState = Succeeded`).
  Les ressources absentes, en attente, en suppression ou en échec ne sont pas
  considérées ; une ressource ambiguë est refusée. Sans ressource exploitable,
  `GET .../broker/me` renvoie `200` avec `available: false` et
  `status: "Unavailable"`, tandis que la révélation et la rotation renvoient
  `503 shared_service_unavailable`. Aucun compte console n'est créé dans ce cas.
- **Comptes par utilisateur** : comme Chat/Meet/Drive, un compte console
  Artemis est auto-provisionné par utilisateur MiniCloud actif (username
  déterministe `mc-<hash>`, isolé par tenant) via `directory-sync-shared`, avec
  désactivation/suppression synchronisées. Le compte est réservé aux principaux
  `user` actifs disposant de `shared/broker/use` (rôles intégrés
  `owner`/`contributor`/`operator` ou rôle personnalisé).
- **API self-service** (jamais de mot de passe dans `me` ni dans `accounts`) :
  - `GET /api/v1/tenants/{tenantUid}/shared-services/broker/me` : `username`,
    `status`, `available`, `hasPassword`, endpoints console/MQTT TLS/MQTT over
    WebSocket TLS/AMQP (`consoleUrl`, `mqttUrl`, `mqttWebSocketUrl`, `amqpUrl`
    lorsqu'ils sont publiés par la ressource), `summary` des files/topics/adresses
    (noms dédupliqués, sans utilisateurs/clients/secrets), `canAdmin`,
    `brokerAdmin` et `adminUrl` uniquement pour les admins ;
  - `GET /api/v1/tenants/{tenantUid}/shared-services/broker/credential` :
    révèle le mot de passe courant du compte utilisateur (`Cache-Control:
    no-store`, audit `shared.broker.credential.reveal`). Le mot de passe stocké
    reste révélable à la demande jusqu'à une rotation explicite ;
  - `POST /api/v1/tenants/{tenantUid}/shared-services/broker/application-password`
    (alias du générique `POST .../shared-services/{service}/application-password`) :
    génère un nouveau mot de passe aléatoire, l'applique immédiatement au
    compte Artemis et l'invalide pour l'ancien mot de passe (`Cache-Control:
    no-store`, audit `shared.broker.credential.rotate`) ;
  - `GET .../shared-services/broker/accounts` : registre en lecture seule sans
    champ ni valeur de mot de passe, réservé aux admins Broker ;
  - `GET /api/v1/tenants/{tenantUid}/shared-services/broker/sso` : réservé aux
    admins Broker (`shared/broker/admin`, rôle applicatif `admin` sur
    `minicloud-broker`, `owner` ; `403` pour un simple `shared/broker/use`),
    redirige la session MiniCloud authentifiée vers la page de bootstrap du
    courtier (`https://broker.<domain>/sso#user=…&ticket=…`,
    `Cache-Control: no-store`) avec un ticket opaque à usage unique (60 s),
    sans mot de passe dans l'URL ;
  - `POST /api/v1/tenants/{tenantUid}/shared-services/broker/sso/ticket`
    (`{"ticket":"..."}`) : échange le ticket une seule fois contre les
    identifiants du compte console Artemis (`Cache-Control: no-store`, CORS
    `Access-Control-Allow-Origin: *`), puis la page de bootstrap soumet le
    formulaire de connexion Artemis en même origine et ouvre `/console/` déjà
    authentifié.
- **Sécurité** : le mot de passe est chiffré AES-GCM dans le coffre sous
  `secret://shared-services/broker/accounts/{tenantUid}/{principalUid}/password`,
  jamais journalisé, audité en clair, persisté dans `sessionStorage` ni exposé
  dans les listes. Les opérations de révélation/rotation et de synchronisation
  d'un même compte sont sérialisées par verrou par compte. La rotation persiste
  la nouvelle valeur avant la mutation Artemis et rétablit l'ancienne valeur
  stockée si le backend échoue ; les erreurs provider/backend sont expurgées.
  Les jetons de service principal ne peuvent pas gérer de compte console
  personnel (`403`).
- **Portail** : le bouton **Ouvrir MiniCloud Message Broker** ouvre comme Meet
  et Chat le panneau simple MiniCloud dans `/platform/services?service=broker` :
  état du compte, nom d'utilisateur, endpoints MQTT/WSS/AMQP publiés, résumé
  files/topics/adresses, copie/QR, guide « Comment l'utiliser / me connecter »
  (clients MQTT Android/desktop, `mosquitto_pub/sub`), révélation/rotation via
  `SecretReveal` et effacement au changement de route/tenant/déconnexion. Le
  bouton **Administration Artemis** (SSO court vers la console, page `sso.html`
  servie par le courtier) est le seul lien vers la console Artemis et n'est
  rendu et autorisé que pour les admins ; un utilisateur `user` ne voit que
  l'interface simple et ses instructions de connexion.
- **Runtime (gestion Artemis)** : les comptes console sont créés/réinitialisés et
  supprimés via l'API de gestion du courtier exposée en loopback dans le
  conteneur (Jolokia HTTP `127.0.0.1:8161`, opérations `addUser`/`removeUser`),
  ce qui met à jour à la fois le magasin de sécurité en mémoire et les fichiers
  `artemis-users.properties`/`artemis-roles.properties` sans lancer de JVM CLI
  dans le conteneur limité en CPU. Le mot de passe est transmis par
  variable d'environnement/stdin, validé JSON-safe, jamais placé dans l'argv du
  processus hôte, jamais journalisé ni renvoyé dans les erreurs. Un verrou
  `flock` dans le conteneur sérialise les mutations ; la synchronisation est
  idempotente et ne réécrit rien quand le compte correspond déjà. Après un
  redémarrage du courtier, le job `directory-sync-shared` recrée les comptes
  des utilisateurs actifs avec leur mot de passe chiffré. Exemple homelab :
  ressource `broker` publique avec
  `exposure = "public"`, `host = "mqtt.<domain>"`,
  `consoleHost = "broker.<domain>"`, et enregistrements DNS `mqtt` et
  `broker`.

## MiniCloud VPN self-service

- Service partagé WireGuard ; permission RBAC : `shared/vpn/connect`.
- Routes (montées dans `server.go` et présentes dans `/api/v1/openapi.json` pour les
  chemins principaux) :
  - `GET /api/v1/tenants/{tenantUid}/shared-services/vpn/peers` : liste des pairs de
    l'utilisateur courant, sans clé privée ni configuration, avec télémétrie
    WireGuard en lecture seule (`active`, `status`, `latestHandshakeAt`,
    `lastHandshakeAgeSeconds`, `remoteEndpoint`, totaux et débits montant/descendant
    `uploadBytes`/`downloadBytes`/`uploadRateBps`/`downloadRateBps`, et `pingMs`
    optionnel) ;
  - `POST /api/v1/tenants/{tenantUid}/shared-services/vpn/peers` : crée un pair, génère
    une clé pré-partagée WireGuard (`PresharedKey` dans le `.conf` et `preshared-key`
    côté serveur) et renvoie `config` + `privateKey` une seule fois ;
  - `GET /api/v1/tenants/{tenantUid}/shared-services/vpn/peers/{peer}/config` (alias
    `GET .../shared-services/vpn/config/{peer}`) : renvoie la configuration du pair
    depuis le cache mémoire ou le secret chiffré persisté ;
  - `DELETE /api/v1/tenants/{tenantUid}/shared-services/vpn/peers/{peer}` : révoque le
    pair.
- Chaque utilisateur ne voit, ne configure et ne révoque que ses propres pairs ; un
  pair d'un autre utilisateur répond `404`. La configuration et la clé privée ne
  figurent jamais dans l'audit, les logs ou les listes. La configuration est chiffrée
  dans le coffre de secrets (`SecretRef`) et mise en cache mémoire ; si le secret est
  absent ou illisible, `GET .../config` répond `404 config_unavailable`.
- Configuration serveur : adaptateur injecté ou `MINICLOUD_VPN_BACKEND_URL`,
  `MINICLOUD_VPN_ENDPOINT`, `MINICLOUD_VPN_SERVER_PUBLIC_KEY`, `MINICLOUD_VPN_DNS`,
  `MINICLOUD_VPN_ALLOWED_IPS`, `MINICLOUD_VPN_MAX_PEERS`,
  `MINICLOUD_VPN_KEEPALIVE` et `MINICLOUD_VPN_BEARER_TOKEN`. Sans configuration, les
  routes peers répondent `503 shared_service_unavailable`.
- DNS VPN par défaut : `1.1.1.3, 1.0.0.3, 94.140.14.15, 94.140.15.16` (ordre exact,
  résolveurs filtrants). Quand `MINICLOUD_VPN_DNS` (ou `DNS` de `VPNConfig`) est vide,
  l'adaptateur utilise cette liste dans la ligne `DNS = ...` des nouvelles
  configurations WireGuard ; une valeur explicite la remplace intégralement.
  Le changement ne s'applique qu'aux configurations générées lors de la création
  d'un pair : la configuration persistée d'un pair existant (relue par
  `GET .../shared-services/vpn/peers/{peer}/config`) conserve les anciens DNS.
  Pour appliquer ces DNS à un pair existant, il faut le révoquer puis le recréer
  (ou modifier manuellement la ligne `DNS` de son fichier `.conf`) et réimporter
  la configuration dans le client WireGuard.
- Mode backend embarqué (recommandé pour une installation complète) :
  `MINICLOUD_VPN_EMBEDDED=true` déploie le backend comme un pod MiniCloud
  standard géré par le runtime local, aux noms lisibles par l'ops :
  unité `minicloud-saas-global-vpn-backend-<uid-court>.service`, pod
  `minicloud-saas-global-vpn-backend-<uid-court>-pod`, conteneur applicatif
  `minicloud-saas-global-vpn-backend-<uid-court>` lancé par
  `minicloud-sidecar vpn-backend`, sidecars MSI `...-msi` et TLS `...-tls`, et
  volumes sous
  `<state-dir>/pods/saas/global/vpn-backend-<uid-court>/volumes/data`.
  L'UUID est généré et persisté dans `<state-dir>/platform-vpn.json` (ou fourni
  par `MINICLOUD_VPN_RESOURCE_UID`). Le port UDP 51820 est publié directement
  (`NoTLS`) et l'API interne n'écoute que sur `127.0.0.1:18090` en TLS CA
  MiniCloud via le sidecar TLS ; le jeton Bearer est généré et stocké chiffré
  dans le coffre de secrets de la plateforme. `MINICLOUD_VPN_ENDPOINT`,
  `MINICLOUD_VPN_SERVER_PUBLIC_KEY`, `MINICLOUD_VPN_ALLOWED_IPS`,
  `MINICLOUD_VPN_MAX_PEERS` et `MINICLOUD_VPN_KEEPALIVE` restent requis ;
  `MINICLOUD_VPN_DNS` est optionnel et vaut par défaut
  `1.1.1.3, 1.0.0.3, 94.140.14.15, 94.140.15.16`. En cas de changement d'UUID,
  l'ancien pod est supprimé via le runtime ; un pod inchangé déjà actif n'est
  pas redéployé. Le mode externe `MINICLOUD_VPN_BACKEND_URL` reste compatible
  lorsque `MINICLOUD_VPN_EMBEDDED` n'est pas activé.
- Backend conforme inclus dans `minicloud-sidecar vpn-backend` (contrat REST
  `/api/v1/health`, `/api/v1/accounts/{externalID}`, `/api/v1/tenants/{tenant}/principals/{principal}/peers`) :
  il authentifie les appels par jeton Bearer (`VPN_BACKEND_TOKEN` ou
  `VPN_BACKEND_TOKEN_FILE`), persiste les pairs uniquement par clé publique dans un
  état 0600, applique les pairs et les règles NAT/forwarding via `ip`, `wg` et
  `iptables` (ou `iptables-nft` avec `VPN_WG_IPTABLES`). Variables : `VPN_BACKEND_LISTEN`,
  `VPN_DATA_DIR`, `VPN_WG_INTERFACE`, `VPN_WG_LISTEN_PORT`, `VPN_WG_ADDRESS`,
  `VPN_WG_PRIVATE_KEY_FILE`, `VPN_WG_EGRESS_INTERFACE`, `VPN_WG_NAT`. Il ne reçoit ni
  ne stocke jamais les clés privées des clients ; les pairs expirés sont révoqués
  automatiquement. Le service doit écouter sur la boucle locale (`127.0.0.1` ou un pont
  interne) et le port UDP WireGuard seul doit être publié.
- Surfaces : CLI `minicloudctl platform vpn status`, `platform vpn peers
  list|create|config|revoke`, `platform shared-accounts --service vpn`, portail
  **Plateforme → Services MiniCloud → MiniCloud VPN** et écran **VPN** (état,
  pairs, activité/handshake, endpoint, latence ICMP optionnelle, totaux et débits
  montant/descendant actualisés toutes les 5 s, configuration avec clé pré-partagée,
  QR code et téléchargement `.conf` au nom court importable `mc-xxxxxxxx.conf`,
  aide d'import Fedora/GNOME/`nmcli`, révocation), Terraform `minicloud_vpn_peer`
  et data source `minicloud_vpn_peers`.

## Secrets hôtes et projection

Les secrets des backends partagés (Gotify/ntfy/Chat/Meet/VPN/Git/Message Broker) ne sont jamais
écrits dans `bootstrap.json`, les logs ni l'audit. Les valeurs d'hôte statiques
(S3/Blob `MINICLOUD_S3_*`, DDNS/OVH, DSN base) acceptent un fichier `_FILE`
(`0600`) et/ou une référence KeyVault explicite (`*_SECRET` ou
`secret://...`). Les secrets **fichiers** des pods embarqués sont projetés par
le sidecar `secret-sync` sous `/run/minicloud/secrets/<chemin relatif>` et ne
sont pas des Podman secrets `type=mount` ; les composants **env-only**
conservent les Podman secrets `type=env` avec restart conteneur/pod à la
rotation. Voir [secret-projection.md](secret-projection.md) pour la migration,
la rotation et les politiques de redémarrage.

## Permissions et administration

Actions RBAC spécifiques au scope tenant :

- `shared/chat/use` et `shared/chat/admin`
- `shared/meet/create`
- `shared/drive/use`
- `shared/vpn/connect`
- `shared/git/use`
- `shared/notify/use`
- `shared/dbstudio/use` (+ `databases/read` par ressource)
- `shared/broker/use` et `shared/broker/admin`

Modèle recommandé : **les groupes sont la seule unité d'affectation**. Le
groupe `admins` reçoit le rôle intégré `owner` (toutes les permissions, y
compris les actions `*/admin`, et les liens d'administration) et un mapping
rôle applicatif `admin` sur chaque application intégrée ; le compte
d'administration global reste admin de la plateforme et des applications. Le
groupe `users` ne reçoit **aucune** permission `shared/*` ni rôle applicatif par
défaut. Créez des groupes de service (`chat-users`, `meet-users`, `drive-users`,
`git-users`, `notify-users`, `vpn-users`, `dbstudio-users`, `broker-users`) avec
un rôle personnalisé portant uniquement la permission du service et, pour les
applications OIDC, le mapping vers le rôle applicatif non-admin. Les rôles
intégrés `contributor`/`operator` conservent les permissions `shared/*` d'usage
pour compatibilité, mais les actions `*/admin` ne sont accordées qu'à `owner` ou
via un rôle personnalisé/mapping explicite.

Les applications OIDC peuvent déclarer `requiredPermission` pour appliquer le
droit aussi sur l'URL directe (`/identity/{tenant}/v1/authorize` →
`access_denied`), et les liens **Administration Snikket**/**Administration
Artemis** sont contrôlés côté serveur (`canAdmin`, `adminUrl`, `chatAdmin`,
`brokerAdmin`). Voir les schémas
[identité/groupes/rôles](../architecture-patterns.md).

Vérifications utiles :

```bash
go test ./internal/server -run 'TestShared'
go test ./internal/integration -run 'TestAdminSurface|TestBootstrap|TestDatabaseCredential'
curl -fsS -H "Authorization: Bearer $TOKEN" \
  https://cloud.example/api/v1/tenants/acme/shared-services/access
curl -fsS -H "Authorization: Bearer $TOKEN" \
  https://cloud.example/api/v1/tenants/acme/shared-services/config
curl -fsS -H "Authorization: Bearer $TOKEN" \
  https://cloud.example/api/v1/tenants/acme/shared-services/vpn/peers
```
