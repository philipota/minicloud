# Mini Cloud — socle (Phase 1)

Control plane générique en Go pour un mini-cloud générique : tenants, projets,
resource groups, ressources génériques, opérations asynchrones, RBAC
hiérarchique, secrets AES-GCM, réglages versionnés/validés, audit, API REST/OpenAPI
et bootstrap local.

## État actuel (Phase 1)

- Module Go : `github.com/philipota/arp-homelab/cloud`
- État local Unix : `state.db` (SQLite WAL), `secrets.key`, `bootstrap.json`,
  `setup.token`, répertoires `resources/` (permissions `0700`/`0600`).
- API : `/healthz`, `/api/v1/openapi.json`, `/api/v1/setup`, `/api/v1/auth/token`,
  `/api/v1/me`, `/api/v1/settings`, `/api/v1/tenants/.../projects`,
  resource groups, ressources génériques, locks, secrets/reveal, opérations,
  RBAC, service principals, audit.
- Runtime Unix/OCI (`crun`/`runc`), unités systemd persistantes, bundles OCI et
  providers réels `db/postgresql`, `db/redis`, `messaging/mqtt`, `storage/s3`
  sont câblés dans le control plane.
- Provider OpenTofu (`cloud/provider-opentofu`) : ressources `minicloud_project`,
  `minicloud_resource_group`, `minicloud_resource` (générique), `minicloud_role_assignment`
  et `minicloud_service_principal`, authentification token ou service principal.
- **Portail SvelteKit** embarqué (`cloud/portal`) : console cloud, ressources,
  marketplace, réglages, RBAC, audit, actions et connexion service principal ou
  **OIDC navigateur** (`/auth/login`, `/auth/callback`, session HttpOnly,
  CSRF sur les mutations, `/auth/logout`). L'OIDC se configure via
  `PUT /api/v1/settings/identity` (`issuer`, `clientId`, `clientSecret`).
  L'explorateur de ressources (`/resources`) liste les composants par type
  (`/types/{provider}/{kind}`), ouvre une page dédiée par composant
  (`/resources/{uid}`) avec onglets Vue d'ensemble, Sorties & secrets,
  Configuration et Activité, et permet de rechercher par nom, UUID, type,
  projet, groupe ou tag via `GET /api/v1/tenants/{tenant}/resources?q=...&type=...`
  (détail `GET /api/v1/tenants/{tenant}/resources/{uid}` et activité
  `.../resources/{uid}/activity`, filtrés par RBAC).
  La page **Architecture** (`/architecture`) propose deux modes :
  **Plan logique**, schéma SVG interactif de tout le tenant (cadres par projet
  et resource group, composants colorés par santé, dépendances explicites
  Container App → KeyVault, recherche nom/UUID/type/tag, filtre projet,
  zoom/glisser, inspecteur latéral avec sorties, tags et connexions, deep link
  `?select=...` et accès direct à la fiche composant) ; et **Vue cloud
  AWS/Azure** (`?view=cloud`), représentation type cloud avec flux Internet →
  Ingress TLS → Applications & Edge → Données & Services, cadres Région /
  VPC-VNet par projet, sous-réseaux public/privé déduits du champ `exposure`
  des ressources (fallback par type), icônes de services, cartes cliquables et
  chips de dépendances. Le graphe est fourni par
  `GET /api/v1/tenants/{tenant}/architecture` (nœuds tenant/projet/groupe/
  ressource avec `location`, `exposure` et `endpoints`, arêtes `contains` et
  `secret`, filtrés par RBAC). Chaque ressource expose ses **endpoints publics
  et privés** normalisés (`name`, `address`, `protocol`, `visibility`, `tls`,
  `source`), dérivés des sorties réelles (`host`/`port`, `vaultUri`, `zone`,
  URLs) et de `spec.exposure` : badges `PUBLIC` / `PRIVÉ` dans les nœuds du
  plan logique, chips dans les cartes de la vue cloud, détail dans
  l’inspecteur et compteurs dans le résumé ; une ressource publique avec
  `host`/`port` expose les deux jambes (publique TLS et privée interne).
- **Groupes et rôles de première classe** : groupes persistés (`POST/GET/DELETE
  /tenants/{tenant}/groups`, membres), rôles personnalisés (`POST/GET/DELETE
  /api/v1/roles` avec permissions validées), héritage par appartenance de groupe
  et mapping des claims OIDC `groups` vers les groupes locaux.
- **Container App** (`compute/container-app`) : image, port, command/args,
  variables d'environnement, workingDir/user, volumes `/data`, sondes HTTP pour
  la réconciliation, actions restart/backup/restore/rotate-secret, secrets
  **KeyVault** montés en variables d'environnement (`env`) ou en fichiers (`path`,
  `mode`, écrits en `0600` et montés en lecture seule) via
  `spec.vault` + `spec.secrets`, sans jamais exposer la valeur dans les sorties.
  Une mise à jour/rotation d'un secret KeyVault réconcilie automatiquement les
  Container Apps du projet qui référencent ce secret et redémarre leur unité
  systemd active pour charger la nouvelle valeur.
- **Managed System Identity** : `PUT/GET/DELETE .../identity` attache une identité
  système à une ressource (principal `managed_identity`, `principalId`, `clientId`,
  `tenantId`), sans secret utilisateur ; jetons courts via
  `POST /api/v1/identity/token` (`resourceUid` + clé de bootstrap locale émise
  une seule fois), assignable aux rôles RBAC, supprimée avec la ressource.
- **Verticales de service** : MiniCloud SQL (`sql/postgresql`, `sql/mysql`),
  MiniCloud S3 (`storage/s3`), MiniCloud EventBroker (`messaging/eventbroker`,
  NATS JetStream), MiniCloud Drive (`storage/drive`, Sync-in — équivalent
  Google Drive/OneDrive), MiniCloud Container App (`compute/container-app`),
  MiniCloud DNS (`network/dns-zone`, enregistrements A/AAAA/CNAME/TXT/MX/NS/SRV) ;
  serveur DNS autoritaire Go activable via `MINICLOUD_DNS_ADDR` (`:53` par défaut
  si défini) qui sert les zones/enregistrements stockés dans le control plane.
- **MiniCloud KeyVault** (`security/keyvault`, natif sans conteneur) : coffre
  chiffré AES-GCM, actions `put-secret`/`rotate-secret` (nom + valeur), secrets
  versionnés consultables via `secrets/{nom}/reveal`, `vaultUri`/`secretCount`.
- **Sauvegardes/restauration** : `cloudctl backup` / `cloudctl restore` (archive
  age chiffrée, restauration complète ou sélective) et actions provider
  `backup`/`restore`.
- **Blueprint homelab** : `cloud/blueprints/homelab/` (HCL OpenTofu complet
  de référence pour déployer le homelab dans un tenant MiniCloud).
- **Captures portail** : `docs/screenshots/minicloud-*.png`.
- **Export Terraform/OpenTofu** : `GET /api/v1/tenants/{tenant}/terraform`,
  `.../projects/{project}/terraform`, `.../resourceGroups/{group}/terraform` et
  `.../providers/{provider}/{type}/{name}/terraform` génèrent un fichier HCL
  complet (projets, resource groups, ressources, rôles, groupes, SP, assignments)
  sans aucun secret ; boutons d'export dans le portail.
- **Auto-administration** : contrôleur de fond `cloud/internal/controller` lancé
  par `cloudd` : traitement automatique des opérations en attente, détection de
  dérive/santé et auto-réparation (`ReconcileAll`), sauvegardes automatiques
  périodiques ; purge des opérations terminées au-delà de la rétention ;
  réglages par section `autonomy` (`reconcileIntervalSeconds`,
  `autoHeal`, `autoBackup`, `backupIntervalHours`, `operationRetentionDays`)
  via API/portail.
- **Ingress/TLS** : reverse proxy Go avec **certmagic** (ACME Let's Encrypt,
  renouvellement automatique, stockage persistant `certmagic/`, challenges
  HTTP-01/TLS-ALPN-01, ajout dynamique des hostnames publics via `ManageAsync`).
- **Captures/E2E visuels** : captures du portail dans `docs/screenshots/minicloud-*.png`
  (login, vue d'ensemble, explorateur, recherche UUID, type de composant, détail
  composant, secrets, architecture logique, architecture cloud AWS/Azure,
  sélections, projets, marketplace, réglages, identité, activité, mobile) ;
  parcours Playwright vérifié sans erreur console ni débordement, y compris
  deep links (`?select`, `?view=cloud`) et navigation arrière.
- **Tests d'acceptance OpenTofu** : `cloud/provider-opentofu/acceptance_test.go`
  exécute un vrai binaire `tofu` (`apply`, `plan` sans drift, `destroy`) contre
  le control plane si `tofu` est dans le `PATH`, sinon le test est ignoré.

## Développement

```bash
cd cloud
go test ./...
go run ./cmd/cloudctl bootstrap --state-dir /tmp/minicloud-dev --listen 127.0.0.1:8443
go run ./cmd/cloudd --state-dir /tmp/minicloud-dev
```

Sauvegarde/restauration chiffrée (age) :

```bash
cloudctl backup --state-dir /tmp/minicloud-dev --output /tmp/state.age --passphrase-file /tmp/backup.pass
cloudctl restore --archive /tmp/state.age --state-dir /tmp/restored --passphrase-file /tmp/backup.pass
cloudctl restore --archive /tmp/state.age --state-dir /tmp/restored --passphrase-file /tmp/backup.pass --resource <uid>
```

Le bootstrap affiche un `setupToken` à échanger une seule fois via
`POST /api/v1/setup` avec `tenant`, `adminSubject`, `adminEmail`. La réponse
contient un service principal `owner` (secret affiché une fois) utilisable
via `POST /api/v1/auth/token` comme bearer pour l'API.
