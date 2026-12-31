# MiniCloud

Control plane générique en Go pour un mini-cloud homelab : tenants, projets,
resource groups, ressources génériques, opérations asynchrones, RBAC
hiérarchique, secrets AES-GCM, réglages versionnés/validés, audit, API REST/OpenAPI,
portail embarqué, DNS/ingress TLS/ACME et cycle de vie install/update/rollback.

Documentation complète : [docs/](README.md)
([administration](administration.md),
[utilisation](usage.md),
[exemple homelab](examples/homelab.md)).

## État actuel

- Module Go : `github.com/philipota/minicloud`
- État local Unix : base du control plane au choix à l'installation via
  `--database` (`sqlite` multi-processus local, `mariadb`/`postgresql` managés
  localement, `mariadb-external`/`postgresql-external`/`tidb-external` pour la
  HA) ; accès via l'ORM typé **Ent** avec schémas Go et migration
  `Schema.Create` ; `secrets.key`, `bootstrap.json`, `setup.token`,
  `database.dsn`/`database.json` (`0600`), répertoires `resources/` (legacy /
  base de contrôle locale) et `pods/<type>/<tenant>/<service>-<instance>-<uid-court>/`
  (permissions `0700`/`0600`). Sessions, flux OIDC/IdP/MFA, rate limits et
  bail de leader sont persistés en base pour le multi-processus local.
- API : `/healthz`, `/api/v1/openapi.json`, `/api/v1/setup`, `/api/v1/auth/token`,
  `/api/v1/me`, `/api/v1/settings`, `/api/v1/services`,
  `/api/v1/platform/services`, `/api/v1/catalog`, `/api/v1/notify/{uid}/messages`,
  `/api/v1/tenants/.../subscriptions`, `/api/v1/tenants/.../projects`,
  resource groups, ressources génériques, locks, secrets/reveal, opérations,
  RBAC, service principals, audit.
- Runtime conteneur **Podman** pour tous les conteneurs (workloads et bases
  managées locales) : chaque charge est un **Podman pod** lisible
  `minicloud-<type>-<tenant>-<service>-<instance>-<uid-court>-pod`
  (le nom historique `minicloud-<uid>-pod` reste utilisé pour les specs sans
  métadonnées de déploiement), lancé par une unité systemd générée par MiniCloud, avec le conteneur
  applicatif, un conteneur jumeau **sidecar MSI** et un **sidecar TLS**
  partageant le namespace réseau du pod, et des **Podman secrets** natifs
  (`--secret`). Le sidecar TLS possède les ports publiés et termine TLS avec
  une feuille de la CA interne ; aucun port de sidecar n'est publié. Le moteur
  est modulaire via le contrat `internal/runtime` ; le seul backend
  d'exécution supporté est `local-systemd-podman`. La base de travail locale du
  control plane est gérée par le backend ; les bases externes restent de
  simples DSN hors gestion. Le mode k3s n'est pas supporté et fait l'objet
  d'un [brouillon exploratoire](drafts/k3s-multinode.md). Providers réels
  `db/postgresql`, `db/redis`, `messaging/mqtt`, `storage/s3` (alias legacy masqués) et les contrats canoniques `cache/valkey`, `cache/memcached`, `storage/object`, `messaging/broker` câblés dans le
  control plane.
- Provider OpenTofu (`provider-opentofu`) : source `minicloud_tenant`,
  ressources `minicloud_project`, `minicloud_resource_group`,
  `minicloud_resource` (générique), `minicloud_group`, `minicloud_role`,
  `minicloud_role_assignment`, `minicloud_service_principal`,
  `minicloud_vault_secret` (valeur sensible, rotation/suppression via actions
  KeyVault), `minicloud_application`, `minicloud_application_role` et
  `minicloud_application_role_mapping` ; authentification token ou service
  principal (`client_id`/`client_secret`).
- **Portail SvelteKit** embarqué (`portal`) : console cloud, ressources,
  marketplace, réglages, RBAC, audit, actions et connexion service principal ou
  **OIDC navigateur** (`/auth/login`, `/auth/callback`, session HttpOnly,
  CSRF sur les mutations, `/auth/logout`). L'OIDC se configure via
  `PUT /api/v1/settings/identity` (`issuer`, `clientId`, `clientSecret`).
  L'explorateur de ressources (`/resources`) liste les composants par type
  (`/types/{provider}/{kind}`), ouvre une page dédiée par composant
  (`/resources/{uid}`) avec onglets Vue d'ensemble, Sorties & secrets,
  Configuration et Activité, et permet de rechercher par nom, UUID, type,
  projet, groupe ou tag via `GET /api/v1/tenants/{tenantUid}/resources?q=...&type=...`
  (détail `GET /api/v1/tenants/{tenantUid}/resources/{uid}` et activité
  `.../resources/{uid}/activity`, filtrés par RBAC).
  La page **Architecture** (`/architecture`) propose deux modes :
  **Plan logique**, schéma SVG interactif de tout le tenant (cadres par projet
  et resource group, composants colorés par santé, dépendances explicites
  Container App → KeyVault, recherche nom/UUID/type/tag, filtre projet,
  zoom/glisser, inspecteur latéral avec sorties, tags et connexions, deep link
  `?select=...` et accès direct à la fiche composant) ; le **Plan logique**
  utilise des tokens sémantiques `--arch-*` avec contraste clair/sombre vérifié
  par tests de thème ; et **Vue cloud** (`?view=cloud`), représentation type cloud avec flux Internet →
  Ingress TLS → Applications & Edge → Données & Services, cadres Région /
  VPC-VNet par projet, sous-réseaux public/privé déduits du champ `exposure`
  des ressources (fallback par type), icônes de services, cartes cliquables et
  chips de dépendances. Le graphe est fourni par
  `GET /api/v1/tenants/{tenantUid}/architecture` (nœuds tenant/projet/groupe/
  ressource avec `location`, `exposure` et `endpoints`, arêtes `contains` et
  `secret`, filtrés par RBAC). Chaque ressource expose ses **endpoints publics
  et privés** normalisés (`name`, `address`, `protocol`, `visibility`, `tls`,
  `source`), dérivés des sorties réelles (`host`/`port`, `vaultUri`, `zone`,
  URLs) et de `spec.exposure` : badges `PUBLIC` / `PRIVÉ` dans les nœuds du
  plan logique, chips dans les cartes de la vue cloud, détail dans
  l’inspecteur et compteurs dans le résumé ; une ressource publique avec
  `host`/`port` expose les deux jambes (publique TLS et privée interne).
- **MFA TOTP et sessions durcies** : enrôlement TOTP par utilisateur local
  (`/api/v1/me/mfa`), secret TOTP chiffré séparément du hash de mot de passe,
  codes de récupération à usage unique hachés et sans expiration, vérification
  anti-rejeu par pas de temps, défi MFA en deux étapes sur MiniCloud Identity,
  rotation de `security_stamp` à la réinitialisation du mot de passe / MFA /
  désactivation pour invalider les sessions web, réinitialisation MFA par un
  administrateur (`directory/users/{uid}/mfa/reset`) et CLI
  `minicloudctl identity mfa status|setup|confirm|disable|recovery|reset`.
- **Groupes et rôles de première classe** : groupes persistés (`POST/GET/DELETE
  /tenants/{tenantUid}/groups`, membres), rôles personnalisés (`POST/GET/DELETE
  /api/v1/roles` avec permissions validées), héritage par appartenance de groupe
  et mapping des claims OIDC `groups` vers les groupes locaux.
- **Container App** (`compute/container-app`) : image, port, command/args,
  variables d'environnement, workingDir/user, volumes `/data`, sondes HTTP pour
  la réconciliation, actions restart/backup/restore/rotate-secret, secrets
  **KeyVault** montés en variables d'environnement (`env`) ou projetés en
  fichiers (`path`, `mode`) via `spec.vault` + `spec.secrets`, sans jamais
  exposer la valeur dans les sorties. Les secrets **fichiers** sont livrés par
  le sidecar `secret-sync` dans le volume partagé `/run/minicloud/secrets`
  (écriture atomique, rotation sans redémarrage en `file-reload`) ; les secrets
  **env-only** restent des Podman secrets `type=env` avec restart conteneur/pod
  à la rotation (voir [secret-projection.md](operations/secret-projection.md)).
  Une mise à jour/rotation d'un secret KeyVault réconcilie automatiquement les
  Container Apps du projet qui référencent ce secret et, pour les bindings
  `container-restart`/env-only, redémarre leur unité systemd active après
  confirmation de la projection.
- **Managed System Identity (façon Cloud)** : `PUT/GET/DELETE .../identity`
  attache une identité système à une ressource (principal `managed_identity`,
  `principalId`, `clientId`, `tenantId`), **sans aucun secret utilisateur ni
  `identity_key`**. Un sidecar MSI par pod reçoit un certificat client ECDSA
  P-256 émis par la PKI interne (monté uniquement dans le sidecar), obtient un
  jeton JWT RS256 court (5 min) auprès de `POST /identity/{tenantUid}/v1/token`
  par assertion ES256, et expose l'API IMDS compatible sur
  `127.0.0.1:42690` dans le pod. Les identités **user-assigned** et les
  **credentials fédérés** OIDC sont supportés. Comme sur Azure, une ressource/
  pod peut porter son identité système et plusieurs identités user-assigned
  simultanément ; le sidecar expose toutes les identités attachées et les
  sélectionne par `client_id`/`object_id`/`msi_res_id` (sans sélecteur :
  identité système si activée, sinon l'unique identité user-assigned si elle
  est seule ; sinon sélecteur requis). Les jetons sont enregistrés hachés dans le magasin
  de jetons pour révocation/introspection immédiates ; les permissions
  sensibles (`rbac/manage`, `providers/manage`, `serviceprincipals/manage`,
  `settings/manage`, `backups/manage`, `secrets/reveal`, `resources/delete`,
  `locks/manage`) sont refusées pour une identité managée ; les usages
  workload `vault/*` et `credentials/issue` restent possibles via un rôle
  personnalisé scopé. Le conteneur applicatif
  dispose des variables du sidecar (`IDENTITY_ENDPOINT`, `IDENTITY_HEADER`,
  `MSI_ENDPOINT`, `MSI_SECRET`, plus `AZURE_POD_IDENTITY_AUTHORITY_HOST`
  attendue par MSAL pour le fallback IMDS/VM) ; les exemples et la
  configuration MSAL utilisent des variables neutres (`MINICLOUD_CLIENT_ID`,
  etc.) ; l'identité est assignable aux rôles RBAC et supprimée avec la
  ressource (jetons refusés immédiatement).
- **PKI interne, TLS et ACME** : CA racine et intermédiaire ECDSA P-384
  (SHA-384, 5 ans/1 an) et feuilles ECDSA P-256 (SHA-256, 90 jours) stockées
  sous `<state-dir>/pki` (`0600` pour les clés), rotation automatique avec
  chevauchement dans le trust bundle, monté dans chaque conteneur avec les
  variables de confiance (`SSL_CERT_FILE`, `PGSSLROOTCERT`, etc.). L'ingress
  sert les routes internes (`internalDomain`, défaut `home.lab`) avec des
  certificats de la CA interne et les routes publiques avec Let's Encrypt via
  certmagic (HTTP-01/TLS-ALPN-01, optionnel). PostgreSQL du control plane et
  ressources `sql/postgresql` utilisent TLS (`ssl=on`, `hostssl` uniquement,
  `sslmode=verify-full`). Détail et limites explicites :
  `docs/superpowers/specs/2026-12-23-minicloud-pki-tls-dns-msi.md`. Voir aussi le
  [schéma d'architecture MSI](architecture-msi.md) (pod, conteneur technique,
  bundles, séquence d'échange).
- **Tenant & Souscription** : hiérarchie multi-niveau
  `Tenant → Souscription → Projet → Resource group → Ressource`. Une
  souscription `default` est créée automatiquement (et backfillée pour les
  installations existantes) afin de rester compatible avec les routes
  historiques. API `GET/POST /api/v1/tenants/{tenantUid}/subscriptions`,
  `GET/DELETE .../subscriptions/{subscription}`,
  `GET/POST .../subscriptions/{subscription}/projects` ; les projets et
  ressources portent `subscription` / `subscriptionUid`. Les endpoints
  `/resources` et `/architecture` acceptent `?subscription=` ; le portail
  propose un sélecteur Tenant › Souscription, une page **Projets & groupes**
  avec gestion des souscriptions et une vue d'ensemble scopée.
- **Identité de tenant stable** : `Tenant.UID` (UUIDv7) est l'identifiant public
  canonique utilisé dans les URLs générées (issuer OIDC `/identity/{tenantUid}/v1`,
  API `/api/v1/tenants/{tenantUid}`, URLs SaaS scopées tenant, DB Studio, IDs de
  ressources). `Tenant.Name` est un simple nom d'affichage mutable ;
  `PATCH /api/v1/tenants/{tenantUid}` (`{"name":"..."}`) le renomme sans modifier
  l'issuer OIDC, les tokens, les certificats, les DNS ni les URLs générées.
- **MiniCloud Identity (point d'entrée central)** : fournisseur OIDC intégré par
  tenant, avec découverte `GET /identity/{tenantUid}/v1/.well-known/openid-configuration`,
  `GET /identity/{tenantUid}/v1/jwks`, `GET/POST /identity/{tenantUid}/v1/authorize`
  (page de connexion MiniCloud Identity, SSO par session, consentement),
  `POST /identity/{tenantUid}/v1/token` (`authorization_code` + PKCE,
  `refresh_token` rotatif avec `offline_access` et `client_credentials` pour
  les service principals), `GET/POST /identity/{tenantUid}/v1/userinfo`,
  `POST /identity/{tenantUid}/v1/revoke`, `POST /identity/{tenantUid}/v1/introspect`
  et `GET /identity/{tenantUid}/v1/logout`. Les jetons d'identité sont signés
  RS256 avec une clé persistée en `0600` dans le répertoire d'état. Les
  utilisateurs locaux se gèrent via `GET/POST
  /api/v1/tenants/{tenantUid}/directory/users` et
  `POST .../directory/users/{uid}/password` ; le portail utilise ce service
  d'identité par défaut (`/auth/login`) et conserve la fédération OIDC externe
  lorsqu'elle est configurée dans `settings/identity`.
- **Applications clientes & scopes délégués** : registre d'applications
  (`GET/POST /api/v1/tenants/{tenantUid}/applications`,
  `GET/DELETE .../applications/{clientId}`, `POST .../{clientId}/secret`) avec
  client public (PKCE) ou confidentiel, redirect URIs déclarées, scopes
  autorisés, consentement utilisateur persistant, rotation de secret, refresh
  tokens rotatifs, révocation et introspection. Les scopes standards
  (`openid`, `profile`, `email`, `groups`, `offline_access`) et les scopes API
  délégués (`api://minicloud/resources.read`, `api://minicloud/all`,
  `api://minicloud/.default`, …) sont vérifiés en plus du RBAC MiniCloud.
- **SDK d'authentification** : client Go `sdk/go/minicloudauth`
  (découverte, PKCE, échange de code, refresh, client credentials, userinfo,
  révocation, introspection) et client TypeScript
  `portal/src/lib/minicloudAuth.ts`.
- **Plateforme commune vs souscription** : `GET /api/v1/platform/services`
  expose les services communs purement MiniCloud, partagés et hors
  souscription (Control Plane, Identity OIDC/RBAC, Ingress TLS partagé,
  KeyVault/DNS/Notify partagés). `GET /api/v1/services` et le Marketplace
  exposent uniquement les services de la souscription (`scope: subscription`).
  Le portail ajoute la page **Services MiniCloud** qui sépare explicitement les
  deux périmètres. Le vocabulaire produit reste neutre : aucun nom de
  fournisseur cloud commercial n'est utilisé dans l'interface, l'API ou la
  documentation MiniCloud.
- **Socle d'intégration et jobs persistants (vague 0)** : contrats génériques
  `internal/integration` (`ServiceIntegration` SaaS/PaaS/natif, capacités
  `oidc`, `directory-sync`, `roles`, `credentials`, `policy`, `probe`, `backup`,
  `reconcile`, `break-glass` ; adaptateurs `DirectoryApplier`,
  `DirectoryObserver`, `ProbeAdapter` ; `Registry` et `integration.Controller`
  (rôle conceptuel ServiceController) sans logique spécifique à un backend) et
  planificateur persistant `internal/jobs`
  adossé aux modèles Ent `JobDefinition`/`JobRun` (tables
  `job_definitions`/`job_runs` ; curseurs, lots, retries avec backoff
  exponentiel plafonné à 15 min, déclenchement manuel mis en file, erreurs
  expurgées y compris clés JSON entre guillemets, reprise des runs `running`/
  `queued` bloqués après crash ou perte de lease, désactivation des définitions
  orphelines (scope/handler disparu), rafraîchissement des défauts d'intervalle/
  lot sans perdre l'état runtime, audit anti-spam `jobs.run` sur transitions/
  échecs et `jobs.run.manual` au déclenchement). Les définitions et runs
  portent `tenant_uid` (`tenantUid` additif dans l'API) ; l'API jobs filtre et
  déclenche uniquement dans le tenant de l'appelant (`404` hors tenant). Le
  contrôleur exécute un tick du scheduler (`Jobs.RunOnce`) et le bootstrap
  enregistre les handlers `directory-sync-shared` (un scope par tenant et par
  service `tenant:<tenantUid>/service:<service>`, intervalle 30 s, lot 500) qui
  backfill et projette les comptes des services partagés vers les adaptateurs
  configurés, avec backoff et isolation des échecs par scope, et
  `job-history-cleanup` (purge des runs terminés selon la rétention). Le cycle de vie
  des comptes partagés est asynchrone : les mutations utilisateur écrivent
  l'état désiré sans appel synchrone à l'adaptateur, et les suppressions
  laissent un tombstone `Deleted` jusqu'à confirmation backend. Surfaces :
  `GET /api/v1/jobs`, `POST /api/v1/jobs/{name}/run`, CLI
  `minicloudctl platform jobs list|run`, panneau portail **Jobs récurrents**.
  Ce socle reste générique : aucune
  logique d'intégration ou d'annuaire spécifique à Git n'est ajoutée ici ; le
  design et le plan de référence pour la vague Git SaaS/PaaS sont
  ([spec](superpowers/specs/2026-12-27-platform-integration-jobs-design.md),
  [plan](superpowers/plans/2026-12-27-platform-integration-jobs-foundation.md),
  [page architecture avec schémas](architecture-integration.md)).
- **Schémas ops/dev** : la page [Patrons d'intégration et schémas ops/dev](architecture-patterns.md) regroupe les diagrammes Mermaid de l'architecture/flux de requête, identité/groupes/rôles/OIDC, comptes partagés/`directory-sync`, KeyVault/projection et intégration par service.
- **Contrats de service MiniCloud** : le catalogue public expose des services
  versionnés (`service`, `serviceVersion`, `description`, `capabilities`) et
  masque les backends internes/images (`Backend`, `BackendVersion`, `Hidden`
  ne sont jamais sérialisés). `GET /api/v1/services` regroupe les services par
  version (`2026.1`), tandis que `GET /api/v1/catalog` ne renvoie que les
  variantes canoniques visibles. Les anciens types (`db/postgresql`,
  `messaging/artemis`, `messaging/eventbroker`, `messaging/mqtt`,
  `notify/gotify`) restent résolus comme alias cachés pour compatibilité.
- **Verticales de service** : MiniCloud SQL (`sql/postgresql`, `sql/mariadb`),
  MiniCloud Cache (`cache/valkey`, `cache/memcached`), MiniCloud Object Storage (`storage/object`), MiniCloud Messaging (`messaging/broker`, backend
  ActiveMQ Artemis), MiniCloud Drive (`storage/drive`, backend Sync-in, host public
  `drive.<domain>` sans ancien alias `files`),
  MiniCloud Git (`dev/git`, backend Forgejo), MiniCloud Container App
  (`compute/container-app`), MiniDNS (`network/dns-zone`, natif sans
  conteneur, enregistrements A/AAAA/CNAME/TXT/MX/NS/SRV) ; serveur DNS
  autoritaire Go activable via `MINICLOUD_DNS_ADDR` (`:53` par défaut si défini)
  qui sert les zones/enregistrements stockés dans le control plane, en UDP et
  TCP. L'IP publique peut être statique ou résolue dynamiquement, mise à jour
  dans le DNS local sans redémarrage et publiée vers OVH DynHost ou l'API OVH
  (`internal/ddns`, état `<state-dir>/ddns.json`). Le moteur DNS/DDNS est
  multi-providers : interface `RecordProvider` façon Lexicon, OVH/Cloudflare/
  Hetzner/deSEC/DigitalOcean/RFC2136 TSIG pour les enregistrements et ACME
  DNS-01, DynDNS2 générique + DuckDNS/Dynv6/Dynu/No-IP/FreeDNS/OVH DynHost pour
  les mises à jour d'IP, catalogue `GET /api/v1/dns/providers`. Les backends éprouvés
  SQL/S3/Messaging/Drive/Git restent derrière les contrats de service, couverts
  par les tests de conformité (`providers/contracts.go`,
  `providers/conformance_test.go`).
- **MiniCloud Meet natif** (`shared/meet/create`) : service plateforme Jitsi
  embarqué (Prosody/Jicofo/JVB/web). Le créateur d'une réunion est modérateur
  propriétaire : il rejoint la salle directement sans s'accepter lui-même et
  dispose dans le portail de la file de lobby native (`GET .../lobby`,
  `POST .../lobby/{requestId}/approve|deny`) ; un autre utilisateur reçoit
  `403`, un invité ne peut jamais s'auto-admettre. Un adaptateur externe sans
  capacité lobby affiche « modération native indisponible » et le lien
  modérateur de repli. La liste est limitée aux réunions propres et actives
  pour `shared/meet/create` seul, tenant-wide avec `settings/read` ou
  `settings/manage` ; les réunions expirées sont exclues par défaut de la
  liste (`?includeExpired=true` réservé à `settings/manage`), purgées par un
  nettoyage idempotent (`POST .../meet/meetings/cleanup` et maintenance) et
  masquées côté portail dès `expiresAt`.
- **MiniCloud Chat & Git privé** : le bouton **Ouvrir MiniCloud Chat** ouvre
  le panneau simple MiniCloud (état, JID, endpoints web/WebSocket/BOSH, mot de
  passe applicatif à usage unique, copie/QR et guide clients), avec un lien
  **Ouvrir le portail Snikket** pour le compte web et un lien **Administration
  Snikket** (arrivée directe sur `/admin/`) autorisé côté serveur uniquement
  pour `shared/chat/admin`, le rôle applicatif admin Chat ou un admin tenant. Git/Forgejo est entièrement privé par défaut
  (`REQUIRE_SIGNIN_VIEW=true`, `DEFAULT_PRIVATE=private`,
  `FORCE_PRIVATE=true`, visibilité privée des utilisateurs/organisations,
  création d'organisation restreinte) ; à chaque `Apply` avec `spec.admin`,
  les dépôts/organisations/utilisateurs existants sont passés en privé de
  façon idempotente avec un rapport `gitPrivacyReport` en compteurs seulement.
- **MiniCloud Message Broker** (`shared/broker/use`) : service plateforme
  `broker` exposant la console web ActiveMQ Artemis sur `broker.<domain>`
  (`https://broker.<host-public-url>`, résolu depuis la ressource
  `messaging/broker` du tenant ; `spec.consoleHost` (distinct, validé à
  l'admission et globalement unique) expose l'hôte console séparé du host MQTT
  `spec.host`). Aucun provisioning automatique : sans ressource
  `messaging/broker` exploitable, le service est `available: false` et les
  opérations de révélation/rotation répondent `503`. Des comptes console
  Artemis sont auto-provisionnés par utilisateur actif (cycle de vie
  `directory-sync-shared`, comptes par utilisateur comme Chat/Meet/Drive),
  avec mot de passe chiffré AES-GCM (`secret://shared-services/broker/accounts/...`),
  révélé à la demande et rotatable via `SecretReveal`, sans jamais apparaître
  dans les listes, l'audit, les logs ou les erreurs. Les opérations par compte
  sont sérialisées et les erreurs backend sont expurgées. Le panneau simple
  expose les endpoints MQTT/WSS/AMQP publiés par la ressource, un résumé
  files/topics/adresses, copie/QR et guide client ; le bouton **Ouvrir
  MiniCloud Message Broker** ouvre ce panneau simple pour tous, tandis que le
  lien **Administration Artemis** et le SSO console à ticket court sont
  réservés aux admins (`shared/broker/admin`, rôle applicatif admin Broker ou
  `owner`). Les jetons
  de service principal n'ont pas accès à ces comptes personnels.
- **MiniCloud Database Studio** (`shared/dbstudio/use` + `databases/read`) :
  service déployé par MiniCloud via la ressource managée `dbstudio/studio`
  (LibreDB Studio 2.5.0) et une base PostgreSQL de gouvernance `sql/postgresql`
  (`dbstudio_db` dans le homelab). Le provider provisionne rôles, schéma
  `bridge`, clé `lsb1`, client OIDC et configuration tenant ; MiniCloud projette
  les bases PostgreSQL/MariaDB autorisées, scelle les credentials read-only
  dédiés, révoque les accès et sessions et expose API/CLI/portail + audit.
  Exploitation dans [operations/libredb-studio.md](operations/libredb-studio.md).
- **MiniCloud Notify natif** (`notify/notify`, sans conteneur) : canaux et
  messages gérés par le control plane (stockés dans les outputs de la
  ressource), actions `put-channel`, `delete-channel`, `publish`,
  `clear-messages`, API `GET/POST /api/v1/notify/{uid}/messages` avec RBAC et
  audit. Les canaux `ntfy` sont livrés en HTTP vers un backend ntfy (titre,
  message, jeton optionnel `tokenSecret` résolu depuis le KeyVault, exposé
  côté OpenTofu par `minicloud_notify_channel.token_secret`). Les canaux
  `gotify` publient en JSON vers `/message` avec l'en-tête `X-Gotify-Key` :
  si `tokenSecret` n'existe pas encore, MiniCloud crée ou régénère
  l'application Gotify via l'API admin (`adminUser` + `adminSecret` KeyVault,
  action `bootstrap-gotify`), stocke le jeton chiffré dans les secrets de la
  ressource Notify puis réessaie en cas de jeton révoqué. Les canaux `webhook`
  restent stockés sans livraison sortante. L'ancien alias `notify/gotify`
  résout vers ce même backend natif.
- **MiniCloud KeyVault** (`security/keyvault`, backend natif sans conteneur) :
  coffre chiffré **canonique** (enveloppes Tink AEAD AES-256-GCM avec keyset
  protégé par la clé maître, compatibilité de lecture AES-GCM legacy ; source
  de vérité unique partagée par le data plane HTTP et les actions provider),
  actions `put-secret`/`rotate-secret`
  (nom + valeur), secrets versionnés consultables via `secrets/{nom}/reveal`,
  `vaultUri`/`secretCount`. Le contrat `VaultBackend` est testé par la suite
  de conformité et peut recevoir un backend alternatif (ex. OpenBao) sans
  changer les ressources utilisateur. Les secrets fichiers des workloads sont
  projetés par le sidecar `secret-sync` ; les secrets env-only restent des
  Podman secrets `type=env` (voir [secret-projection.md](operations/secret-projection.md)).
- **Sauvegardes/restauration** : `minicloudctl system bootstrap|backup|restore`
  (archive age chiffrée, restauration complète ou sélective), dépôt
  content-addressed natif
  `minicloudctl system backup-repo init|snapshot|list|restore|check|prune`
  (chunks chiffrés age X25519, déduplication, identifiants d'objets
  HMAC-SHA256 clé-dérivée via Tink au format historique pour ne pas exposer
  les SHA-256 des contenus clairs, snapshots
  vérifiables, rétention keep-last/daily/weekly/monthly) et actions provider
  `backup`/`restore`.
- **Coffres & clés (KeyVault unifié)** (`/api/v1/keyvault/{vault}/...`,
  inventaire `/api/v1/tenants/{tenantUid}/keyvault/vaults`, alias compatible
  `/api/v1/tenants/{tenantUid}/vault/sets`, espace portail **Coffres & clés**
  `/vault`) : dépôt canonique unique pour les coffres plateforme, les ressources
  `security/keyvault` et les coffres internes `secret://`. Secrets, clés et
  certificats sont versionnés et chiffrés via Tink AEAD AES-256-GCM (keyset
  `secrets` persisté chiffré, clé maître MiniCloud, AAD liée au
  coffre/version), les lignes legacy AES-GCM restant lisibles pendant la
  migration progressive (`minicloudctl security migrate-crypto`), avec
  contrôle de version optimiste, rotation (`keyVersion`),
  historique métadonnées, audit sans valeurs et permissions RBAC dédiées
  (`vault/read`, `vault/write`, `vault/reveal`, portée ressource/tenant). Le
  portail liste tous les coffres visibles et expose les onglets Secrets, Clés,
  Certificats, Historique et Accès ; aucune valeur n'est listée, seules les
  révélations autorisées passent par `SecretReveal`. CLI :
  `minicloudctl vault list|create|show|update|reveal|rotate|history|delete`.
- **Stockage virtuel chiffré** (`minicloudctl storage`) : volumes virtuels Go purs
  avec chemins virtuels POSIX, chunks AES-256-GCM dérivés HKDF-SHA3-256,
  identifiants de chunks HMAC, index chiffré, déduplication, synchronisation
  de répertoire (`sync --delete`), export, `check`, `gc` et rotation de mot de
  passe. Aucun secret stocké n'a de date d'expiration.
- **Chiffrement de configuration** (`minicloudctl config encrypt|decrypt|rotate`) :
  chiffrement par champs JSON, valeurs dotenv et scalaires YAML avec marqueurs
  `ENC[MC1,...]` au format wire historique, primitive Tink AEAD AES-256-GCM,
  clé de données 256 bits chiffrée age scrypt, AAD liée au chemin de chaque
  champ et rotation de mot de passe.
- **Transit chiffré natif** (`/api/v1/tenants/{tenantUid}/transit/...`, inspiré
  des algorithmes OpenBao) : clés nommées versionnées (`aes128-gcm96`,
  `aes256-gcm96`, `chacha20-poly1305`) stockées en keysets Tink chiffrés par
  clé/version (`mc-tkey:v2:`), ciphertext préfixé `mc:v<version>:` avec
  marqueur Tink interne et lecture des anciens ciphertexts, AAD liée à la
  clé/version (contexte lié pour les clés dérivées), chiffrement convergent
  AES-SIV déterministe pour les nouvelles écritures (anciens nonces HMAC
  lisibles), rotation de version, `minEncryptionVersion`, `rewrap`, RBAC dédié
  (`transit/read|write|encrypt|decrypt`) et audit sans charge utile. CLI :
  `minicloudctl transit keys create|list|get|rotate|delete` et
  `minicloudctl transit encrypt|decrypt|rewrap`.
- **Enveloppe post-quantique native** (`minicloudctl pq`) : identité hybride
  X25519 + ML-KEM-768 + ML-DSA-65 (Go standard `crypto/mlkem`, `crypto/mldsa`),
  chiffrement de fichiers par chunks ChaCha20-Poly1305/AES-256-GCM, enveloppe
  multi-destinataires anonyme inspirée d'age, clé de fichier encapsulée par KEM
  hybride avec transcript/combinateur, en-tête authentifié HMAC, AAD liée à
  l'enveloppe et padding par blocs (inspiré Signal/SimpleX/Threema). CLI :
  `minicloudctl pq keygen|seal|open|inspect|sign|verify`. Clés et signatures sans
  expiration.
- **CLI unifié `minicloudctl`** : binaire canonique Go (`go build ./cmd/minicloudctl`)
  pour l'API cloud et les opérations locales. `minicloudctl login --server URL
  --tenant NAME` ouvre un flux OIDC PKCE (client public intégré
  `minicloud-cli`), `--service-principal --client-id ID` utilise
  `client_credentials`. Les profils sont stockés dans
  `$MINICLOUD_CONFIG` / `$XDG_CONFIG_HOME/minicloud/config.json` / `~/.config/minicloud/config.json`
  (répertoire `0700`, fichier `0600`), avec rafraîchissement automatique des
  jetons. Sorties `--output json|table|tsv` (défaut JSON). Domaines couverts :
  `resource`, `resource-group`, `project`, `subscription`, `identity`
  (`user`, `group`, `application`, `role`, `role-assignment`,
  `service-principal`, `managed-identity`), `terraform`, `notify`, `platform`,
  `catalog`, `settings`, `audit`, `operations`, `role`. Le CLI ne parle qu'à
  l'API MiniCloud et jamais directement à un composant externe.
- **Rôles applicatifs OIDC** : une application déclare ses rôles
  (`/api/v1/tenants/{tenantUid}/applications/{clientId}/roles`) et mappe des noms
  de groupes locaux ou issus de claims OIDC vers ces rôles
  (`.../roleMappings`). Les rôles résolus sont émis dans le claim `roles` de
  l'ID token, userinfo et l'introspection. Une application peut déclarer
  `requiredPermission` (permission RBAC, par exemple `shared/drive/use`,
  `shared/git/use`, `shared/notify/use`) : `/identity/{tenantUid}/v1/authorize`
  refuse alors `access_denied` pour un utilisateur qui ne la possède plus, ce
  qui coupe aussi l'URL directe ; les admins/`owner` continuent de passer. Le
  modèle recommandé est `admins` → rôle plateforme `owner` + rôle applicatif
  `admin` sur chaque app, et des groupes de service portant les permissions et
  rôles non-admin ; `users` n'a aucun accès partagé par défaut. Exemple CLI :

```bash
minicloudctl identity application role add <clientId> admin --description "Administrateur"
minicloudctl identity application mapping add <clientId> --group admins --role admin
minicloudctl identity group members add <groupUid> --principal <managedIdentityPrincipalId>
minicloudctl identity role-assignment create --principal <managedIdentityPrincipalId> --role reader --scope-type tenant --scope-uid <tenantUid>
```

- **Annuaire MiniCloud** : CRUD utilisateurs/groupes par API
  (`/api/v1/tenants/{tenantUid}/directory/users`, `/groups`,
  `/directory/principals`, `/managedIdentities`) ; les identités managées sont
  des principals de premier plan (membres de groupes, attributions RBAC
  directes). La suppression d'un utilisateur fédéré enregistre un blocage
  `directory_blocks` qui refuse son prochain login OIDC jusqu'à recréation
  avec le même email ; aucun client LDAP/LLDAP n'est utilisé.
- **Exemple homelab séparé en deux couches** : `examples/homelab/bootstrap/`
  (installation hôte, setup tenant et credentials `provider-credentials.json`)
  puis `examples/homelab/platform/` (tout le tenant déclaré via le provider,
  découverte automatique des credentials ; voir
  [`docs/examples/homelab.md`](examples/homelab.md)).
- **Contrats de services déclaratifs** : le provider OpenTofu couvre
  l'organisation, l'identité, les secrets, les réglages, les sauvegardes et
  les configurations initiales typées des services (SQL bases/comptes, buckets
  S3, Forgejo admin/OIDC, Drive, Messaging, peers VPN, fichiers Web/Container
  App) avec validation JSON Schema stricte en création/mise à jour, lecture
  tolérante des ressources héritées, références KeyVault uniquement et rotation
  réconciliant les dépendants. Les opérations internes d'administration passent
  par une capacité runtime `Exec` à argv typé, jamais par un shell fourni en HCL.
- **Copie, QR et guides** : composants `CopyValue` et `QrButton` (copie avec
  fallback et effacement du presse-papiers pour les secrets, QR pour URLs/liens
  publics sans QR de mot de passe/jeton par défaut, confirmation explicite pour
  un secret) et guides `ServiceGuide` par service (Chat/XMPP, Broker
  MQTT/WSS/AMQP, Meet, VPN/WireGuard, Drive, Git, Notify, DBStudio), repris
  dans les panneaux de service.
- **Captures portail** : `docs/screenshots/minicloud-*.png`.
- **Export Terraform/OpenTofu** : `GET /api/v1/tenants/{tenantUid}/terraform`,
  `.../projects/{project}/terraform`, `.../resourceGroups/{group}/terraform` et
  `.../providers/{provider}/{type}/{name}/terraform` génèrent un fichier HCL
  complet (projets, resource groups, ressources, rôles, groupes, SP, assignments)
  sans aucun secret ; boutons d'export dans le portail.
- **Auto-administration** : contrôleur de fond `internal/controller` lancé
  par `minicloudd` : traitement automatique des opérations en attente, détection de
  dérive/santé et auto-réparation (`ReconcileAll`), sauvegardes automatiques
  périodiques ; purge des opérations terminées au-delà de la rétention ;
  réglages par section `autonomy` (`reconcileIntervalSeconds`,
  `autoHeal`, `autoBackup`, `backupIntervalHours`, `operationRetentionDays`)
  via API/portail ; exécute aussi le planificateur de jobs persistants
  (`jobs.RunOnce`).
- **Ingress/TLS** : reverse proxy Go avec **certmagic** (ACME Let's Encrypt,
  renouvellement automatique, stockage persistant `certmagic/`, challenges
  HTTP-01/TLS-ALPN-01, ajout dynamique des hostnames publics via `ManageAsync`).
- **Captures/E2E visuels** : captures du portail dans `docs/screenshots/minicloud-*.png`,
  présentées et expliquées dans le [guide complet en images](guide-produit-homelab.md)
  (accueil `minicloud-overview.png`, explorateur `minicloud-resources.png`,
  fiche `minicloud-resource.png`, fiches SQL/KeyVault, actions et identité,
  architecture logique/cloud `minicloud-architecture*.png`, organisation
  `minicloud-organization.png`, identité (utilisateurs, groupes, applications,
  rôles & mappings `minicloud-identity-application-roles.png`, rôles,
  identités managées), services et services partagés
  `minicloud-platform-*.png`, messagerie & DNS
  `minicloud-platform-messaging-dns.png`, catalogue complet
  `minicloud-catalog-*.png`, coffre `minicloud-vault.png`, réglages
  `minicloud-settings*.png`, activité `minicloud-activity.png`, connexion
  MiniCloud Identity `minicloud-identity-login.png`, mobile
  `minicloud-mobile.png`) ; parcours Playwright vérifié sans erreur console
  ni débordement, y compris redirections des anciennes URLs et navigation
  arrière.
- **Tests d'acceptance OpenTofu** : `provider-opentofu/acceptance_test.go`
  exécute un vrai binaire `tofu` (`apply`, `plan` sans drift, `destroy`) contre
  le control plane si `tofu` est dans le `PATH`, sinon le test est ignoré.

## Installation, releases et cycle de vie

```bash
# Construire une release (portail déjà construit dans portal/build)
go build -o /tmp/minicloudctl ./cmd/minicloudctl
/tmp/minicloudctl release build --version 0.1.0 --output dist --source-dir .
/tmp/minicloudctl system install --archive dist/minicloud-0.1.0-linux-amd64.tar.gz \
  --state-dir /var/lib/minicloud --listen 127.0.0.1:8443 --public-url https://cloud.example.test
/tmp/minicloudctl system status --json
/tmp/minicloudctl system update --archive dist/minicloud-0.2.0-linux-amd64.tar.gz
/tmp/minicloudctl system rollback --restore-state --yes
/tmp/minicloudctl system provider install --tfrc ~/.config/opentofu/minicloud.tfrc
```

Options utiles : `--dns-listen`, `--ingress-http`, `--ingress-https`,
`--acme-email`, `--tls-cert`, `--tls-key`, `--public-ip`, `--no-systemd`,
`--no-start`, `--dry-run`. Les releases GitHub utilisent le tag
`minicloud-v<version>` et le workflow
`.github/workflows/minicloud-release.yml` (assets
`minicloud-<version>-linux-<arch>.tar.gz` + `minicloud-SHA256SUMS`).

`minicloudd` lit `bootstrap.json` (`listenAddr`, `publicUrl`, `dnsListen`,
listeners ingress, ACME/TLS, `publicIp`) et démarre API + contrôleur + DNS
autoritaire + ingress dynamique selon la configuration.

## Développement

```bash
go test ./...
go run ./cmd/minicloudctl system bootstrap --state-dir /tmp/minicloud-dev --listen 127.0.0.1:8443
go run ./cmd/minicloudd --state-dir /tmp/minicloud-dev
```

Sauvegarde/restauration chiffrée (age) via le CLI unifié :

```bash
minicloudctl system backup --state-dir /tmp/minicloud-dev --output /tmp/state.age --passphrase-file /tmp/backup.pass
minicloudctl system restore --archive /tmp/state.age --state-dir /tmp/restored --passphrase-file /tmp/backup.pass
minicloudctl system restore --archive /tmp/state.age --state-dir /tmp/restored --passphrase-file /tmp/backup.pass --resource <uid>

# Dépôt content-addressed natif (dédupliqué, chiffré, snapshots vérifiables)
minicloudctl system backup-repo init --repo /tmp/backup-repo --passphrase-file /tmp/backup.pass
minicloudctl system backup-repo snapshot --repo /tmp/backup-repo --state-dir /tmp/minicloud-dev --passphrase-file /tmp/backup.pass
minicloudctl system backup-repo list --repo /tmp/backup-repo --passphrase-file /tmp/backup.pass --json
minicloudctl system backup-repo check --repo /tmp/backup-repo --passphrase-file /tmp/backup.pass
minicloudctl system backup-repo restore --repo /tmp/backup-repo --snapshot latest --state-dir /tmp/restored --passphrase-file /tmp/backup.pass
minicloudctl system backup-repo prune --repo /tmp/backup-repo --passphrase-file /tmp/backup.pass --keep-last 7 --keep-daily 7 --keep-weekly 4 --keep-monthly 6 --dry-run

# Stockage virtuel chiffré
minicloudctl storage init --volume /tmp/virtual-volume --passphrase-file /tmp/backup.pass
minicloudctl storage sync --volume /tmp/virtual-volume --source ./config --path /etc --passphrase-file /tmp/backup.pass
minicloudctl storage list --volume /tmp/virtual-volume --passphrase-file /tmp/backup.pass --json
minicloudctl storage export --volume /tmp/virtual-volume --path /etc --output /tmp/export --passphrase-file /tmp/backup.pass
minicloudctl storage check --volume /tmp/virtual-volume --passphrase-file /tmp/backup.pass

# Transit chiffré (clés versionnées, chiffrement/déchiffrement applicatif)
minicloudctl transit keys create orders --derived
minicloudctl transit keys list --output table
minicloudctl transit encrypt orders --plaintext-file /tmp/secret.bin --context tenant-a --associated-data orders
minicloudctl transit decrypt orders --ciphertext 'mc:v1:...' --context tenant-a --associated-data orders --raw
minicloudctl transit keys rotate orders --version 1
minicloudctl transit rewrap orders --ciphertext 'mc:v1:...' --context tenant-a --associated-data orders

# Enveloppe post-quantique multi-destinataires et signatures ML-DSA
minicloudctl pq keygen --private-key /tmp/alice.priv.json --public-key /tmp/alice.pub.json
minicloudctl pq seal --recipient /tmp/alice.pub.json --input ./secret.bin --output /tmp/secret.mcenv --associated-data config-v1
minicloudctl pq open --identity /tmp/alice.priv.json --input /tmp/secret.mcenv --output /tmp/secret.out --associated-data config-v1
minicloudctl pq inspect --file /tmp/secret.mcenv
minicloudctl pq sign --identity /tmp/alice.priv.json --input ./artifact --signature /tmp/artifact.sig
minicloudctl pq verify --public-key /tmp/alice.pub.json --input ./artifact --signature /tmp/artifact.sig

# Chiffrement de configuration par champs
minicloudctl config encrypt --file config.json --output config.enc.json --passphrase-file /tmp/backup.pass
minicloudctl config decrypt --file config.enc.json --output config.dec.json --passphrase-file /tmp/backup.pass
minicloudctl config rotate --file config.enc.json --output config.rot.json --passphrase-file /tmp/backup.pass --new-passphrase-file /tmp/new.pass
```

Le bootstrap affiche un `setupToken` à échanger une seule fois via
`POST /api/v1/setup` avec `tenant`, `adminSubject`, `adminEmail`. La réponse
contient un service principal `owner` (secret affiché une fois) utilisable
via `POST /api/v1/auth/token` comme bearer pour l'API.
