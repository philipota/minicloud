# MiniCloud — infrastructure entièrement déclarative en OpenTofu

Date : 2026-12-22
Statut : à approuver

## Intention et pourquoi

Aujourd'hui, OpenTofu ne couvre qu'une partie de MiniCloud : le provider gère
les projets, groupes de ressources, ressources génériques, groupes, rôles,
service principals, applications OIDC, rôles applicatifs et secrets KeyVault.
Le reste de l'infrastructure — installation et cycle de vie de la plateforme,
comptes locaux et appartenances, DNS, notifications, verrous, identités
managées, sauvegardes, réglages versionnés, coffre natif, transit et
configuration initiale des services managés — reste hors HCL ou dépend de
commandes manuelles.

Cette séparation n'est pas acceptable : **toute l'infrastructure doit pouvoir
être décrite et réconciliée par OpenTofu**, y compris l'amorçage de l'hôte
MiniCloud, sans bricolage (pas de scripts shell injectés depuis HCL, pas de
`podman exec` arbitraire, pas de `null_resource`/provisioners, pas d'étapes
manuelles obligatoires après l'installation du provider).

## Objectifs

- Faire du provider `minicloud/minicloud` l'interface déclarative complète de
  MiniCloud :
  - ressources typées avec `Create`/`Read`/`Update`/`Delete`/`Import` ;
  - lecture de l'état réel et détection de dérive ;
  - attributs sensibles marqués `sensitive`, secrets jamais dans les logs ;
  - validation côté provider et côté serveur.
- Couvrir l'hôte MiniCloud :
  - installation d'une release versionnée, mise à jour transactionnelle,
    rollback, options systemd et options d'exposition (`listen`, DNS, ingress,
    ACME/TLS, IP publique, base de données, runtime) ;
  - amorçage initial du tenant et du service principal propriétaire ;
  - sauvegardes hôte (dépôt content-addressed, snapshots, restauration).
- Couvrir toute l'API MiniCloud :
  - organisation : souscriptions, projets, groupes de ressources ;
  - ressources : verrous, identités managées, sauvegardes et restaurations,
    secrets générés ;
  - identité : utilisateurs locaux, groupes, membres, rôles, attributions,
    applications OIDC et rôles applicatifs/mappings ;
  - services : DNS (enregistrements), Notify (canaux), images/versions et
    totalité des éléments de configuration/provisionnement des services
    managés (comptes, bases, buckets, files/topics, peers VPN, contenu Web),
    de façon typée et réconciliée ;
  - plateforme : réglages versionnés, coffre natif et clés transit.
- Rendre `examples/homelab/` entièrement déclaratif, en deux couches
  OpenTofu documentées (amorçage de l'hôte puis plateforme), sans étape
  manuelle de configuration applicative.
- Mettre à jour la documentation produit et l'exemple pour supprimer les
  limitations « configuration initiale hors HCL ».

## Non-objectifs et anti-objectifs

- Ne pas gérer l'installation du système d'exploitation ni des paquets
  systemd/Podman eux-mêmes : le provider vérifie leur présence et renvoie une
  erreur claire s'ils manquent. La machine Linux avec systemd et Podman reste
  un prérequis d'hébergement.
- Ne pas gérer les données produites à l'exécution par les applications
  (lignes SQL créées par une app, commits/issues, messages publiés, événements
  MQTT consommés). En revanche, tous les objets d'infrastructure et de
  provisionnement des services — bases et comptes SQL, buckets, comptes
  d'administration, files/topics MQTT, peers VPN, fichiers d'un site Web
  statique, routes DNS, canaux, secrets, sauvegardes — sont déclaratifs.
- Ne pas exposer d'actions génériques arbitraires (`exec`, commandes shell,
  scripts utilisateur) dans le HCL.
- Ne pas utiliser de provisioners OpenTofu, de `null_resource`, de scripts
  bash générés ou d'appels CLI demandés à l'utilisateur comme substitut de
  ressources provider.
- Ne pas casser les contrats d'API/CLI existants : les ajouts sont additifs et
  les alias historiques restent résolus.
- Ne pas exposer de noms de fournisseurs cloud commerciaux ni de détails de
  backends internes dans les contrats publics, le CLI, le portail ou les docs
  utilisateur.
- Ne pas ajouter de tests frontend inexistants (`portal` n'a pas de script
  `npm test`).
- Ne pas transformer MiniCloud en orchestrateur multi-nœuds : le runtime
  `local-systemd-podman` reste mono-nœud.

## Contraintes

- Go pour tout le code produit, provider, opérations hôte, API et tests.
- Portail SvelteKit conservé sans changement fonctionnel obligatoire ; pas de
  runtime Node en production.
- Aucune valeur secrète dans Git, les logs, les erreurs, les captures ou les
  sorties non sensibles. Les secrets générés restent dans le state OpenTofu
  (sensible) et dans les stockages chiffrés MiniCloud.
- SQLite WAL et schémas Ent/migrations additifs ; pas de SQL brut applicatif.
- Toutes les opérations sur une instance distante passent par l'API MiniCloud
  ou par le transport hôte officiel du provider (local ou SSH) ; aucun
  composant externe n'est manipulé directement par l'utilisateur.
- Compatibilité des commandes CLI existantes (`minicloud system install`,
  `update`, `rollback`, `status`, `provider install`, backups, etc.).
- Graphify, `scripts/ci_local.sh`, prek, Semgrep, Gitleaks, Trivy et
  `actionlint` doivent rester verts.

## Approches considérées

### Provider unique avec transports hôte et API (retenu)

Un seul binaire `terraform-provider-minicloud` expose deux familles de
ressources via deux configurations optionnelles : un transport hôte
(`local` ou `ssh`) pour les ressources `minicloud_host_*`, et le transport API
existant pour les ressources MiniCloud. Le cycle de vie hôte réutilise le
même moteur Go que `minicloud system ...` derrière une abstraction de
transport ; le CLI et le provider partagent le comportement et les tests.

Avantages : un seul provider à installer et publier, une expérience unique,
compatibilité totale avec le provider actuel. Inconvénient : le schéma du
provider contient deux modes, avec une validation claire des ressources selon
le mode configuré.

### Deux providers séparés (`minicloud` et `minicloudhost`)

Séparation conceptuelle plus nette, mais double packaging, double installation
du miroir OpenTofu et complexité de release/CI. Rejeté pour l'instant : le
transport hôte est un détail de configuration du même produit.

### Provisioners / scripts / CLI dans HCL

Rejeter : ce serait du bricolage, sans état ni idempotence, avec des secrets
dans les scripts et des dérives impossibles à détecter.

### Actions génériques pour tout

Un unique `minicloud_resource_action` aurait couvert les actions existantes
mais sans `Read`/`Delete`/`Import` propres, sans objet serveur durable pour
les sauvegardes et sans typed contract pour la configuration initiale des
services. Rejeté : les capacités récurrentes deviennent des ressources
typées ; seules les opérations ponctuelles irréversibles (restauration) sont
représentées par une ressource one-shot explicite.

### Configuration initiale des services par variables d'environnement ou shell

Rejeter : les contrats de service doivent exposer des champs typés et validés,
et les backends les reconcilier via leurs interfaces officielles, sans
commandes arbitraires fournies par l'utilisateur.

## Architecture retenue

### 1. Modèle du provider

Le provider `minicloud/minicloud` accepte :

- **Configuration API** (inchangée, tous les champs deviennent optionnels si
  un transport hôte est utilisé) : `endpoint`, `token`, `client_id`,
  `client_secret`, `tenant`.
- **Configuration hôte** : bloc `host` avec
  - `transport = "local" | "ssh"` ;
  - pour `ssh` : `address`, `user`, `private_key_file` ou agent SSH,
    `known_hosts_file` obligatoire (vérification stricte de la clé d'hôte,
    pas de mode « ignorer la vérification »), `port` optionnel ;
  - répertoires par défaut (`prefix`, `state_dir`, `systemd_dir`) surchargeables
    par ressource.
- **Découverte des credentials de plateforme** : si la configuration API est
  absente mais qu'un transport hôte est configuré, le provider lit le fichier
  `provider-credentials.json` (`0600`) généré par `minicloud_host_setup` dans
  le `state_dir` de l'hôte et utilise l'endpoint loopback via le transport
  (ou l'endpoint public configuré). Les credentials restent ainsi sur l'hôte
  et ne sont pas recopiés manuellement dans des variables.

Le provider valide à la configuration qu'au moins un transport est utilisable
et que chaque ressource dispose du transport requis ; une ressource API sans
credentials échoue avec un message explicite au plan, pas une panne obscure.

### 2. Transport hôte et moteur partagé

Introduire un contrat Go `host.Transport` couvrant :

- exécution de commandes par argv (jamais par shell interpolé) ;
- lecture/écriture atomique de fichiers avec modes et propriétaire ;
- création/suppression de liens symboliques, répertoires, fichiers ;
- existence/lecture de statuts systemd ;
- ouverture d'une connexion TCP vers un port loopback de l'hôte (pour appeler
  l'API locale via tunnel SSH ou directement en local) ;
- transfert de fichiers locaux vers l'hôte si nécessaire (archives, fichiers de
  passphrase temporaires `0600` supprimés après usage).

Deux implémentations : `local` (système de fichiers et `os/exec` locaux) et
`ssh` (`golang.org/x/crypto/ssh` + SFTP, clé/agent, `known_hosts` strict).
Le provider ne réimplémente pas le cycle de vie : il valide l'archive de
release, la transfère sur l'hôte, extrait le binaire officiel `minicloud` puis
l'exécute avec des arguments contrôlés via le transport (`system
install/update/rollback/status`, `backup-repo ...`). Le CLI et le provider
exécutent donc exactement le même moteur Go, sur l'hôte cible. Les tests du
provider utilisent un transport fake ; le transport local est testé de bout en
bout dans des préfixes temporaires.

Le transport hôte ne doit exposer que les opérations nécessaires aux
ressources `minicloud_host_*` ; il n'existe pas de ressource permettant
d'exécuter une commande arbitraire.

### 3. Ressources hôte (`minicloud_host_*`)

#### `minicloud_host_installation`

Gère une installation MiniCloud sur l'hôte cible :

- entrées : `prefix` (`/opt/minicloud`), `state_dir` (`/var/lib/minicloud`),
  `version`, source de release (`archive` URL ou chemin lisible sur l'hôte,
  `sha256`, `github_repo` + `version`), `listen`, `public_url`,
  `systemd` (bool, défaut `true`), `systemd_dir`, `dns_listen`,
  `ingress_http`, `ingress_https`, `acme_email`, `tls_cert_file`,
  `tls_key_file`, `public_ip`, `database_mode`, `database_dsn_file`,
  `app_user`, `app_group`, `runtime_backend`, `service_state`
  (`running` ou `stopped`), `remove_state_on_destroy` (défaut `false`) ;
- création : installe la release, initialise l'état si absent (clé maître, DB,
  `bootstrap.json`, `setup.token`), installe/active l'unité systemd et vérifie
  `/healthz` ; échoue proprement sans laisser de service partiel ;
- mise à jour : utilise le cycle de vie transactionnel existant (snapshot,
  bascule atomique, healthcheck, rollback automatique en cas d'échec) ; un
  changement d'options réécrit la configuration et redémarre avec rollback ;
- lecture : relit `install.json`, la configuration et l'état systemd réels ;
- suppression : arrête/désactive l'unité et retire les liens/unité/prefix de
  release ; conserve le `state_dir` par défaut, et ne le supprime que si
  `remove_state_on_destroy = true` ;
- import : par préfixe d'installation.

#### `minicloud_host_setup`

Gère le premier amorçage :

- entrées : `prefix` (ou référence à l'installation), `tenant`,
  `admin_subject`, `admin_email`, `admin_groups` optionnel ;
- création : lit le `setup.token` de l'hôte, appelle `POST /api/v1/setup` via
  le transport, écrit `provider-credentials.json` (`0600`) sur l'hôte ;
- sorties : `tenant_uid`, `owner_principal_uid`, `client_id`,
  `client_secret` (sensible), `endpoint`, `credentials_file` ;
- lecture : vérifie l'authentification et l'existence du tenant ; si le state
  est perdu et que le fichier de credentials existe, l'import est possible
  (le secret n'est jamais récupérable s'il a été supprimé) ;
- suppression : ne supprime pas le tenant ni les données par défaut
  (opération destructrice hors de portée d'un simple `destroy`), retire
  seulement la ressource du state ; le nettoyage complet de l'hôte passe par
  `minicloud_host_installation` avec `remove_state_on_destroy`.

#### `minicloud_host_backup_repo`, `minicloud_host_backup_snapshot`,
`minicloud_host_restore`

- `minicloud_host_backup_repo` initialise/valide un dépôt content-addressed sur
  l'hôte, gère la politique de rétention (`keep_last`, `keep_daily`,
  `keep_weekly`, `keep_monthly`) et le dry-run de prune ; la passphrase est un
  attribut sensible ou un fichier hôte, jamais écrite en clair dans les logs ;
- `minicloud_host_backup_snapshot` crée un snapshot à la demande ou lors d'un
  changement de `triggers`, expose `snapshot_id`, et peut cibler une ressource ;
- `minicloud_host_restore` est une ressource one-shot explicite (`triggers`,
  `snapshot`, `resource_uid` optionnel) qui exécute une restauration et
  expose le résultat ; sa suppression ne fait rien.

Les opérations appellent le binaire MiniCloud installé sur l'hôte avec des
arguments contrôlés par le provider (pas de shell), en passant les
passphrases via fichiers temporaires `0600` supprimés après usage.

#### Workflow d'amorçage

L'amorçage se fait en deux couches OpenTofu, documentées et fournies dans
l'exemple :

1. **couche bootstrap** : provider configuré avec le transport hôte ;
   `minicloud_host_installation` + `minicloud_host_setup` ;
2. **couche plateforme** : provider configuré avec `host` (découverte de
   `provider-credentials.json`) ou les credentials explicites issus de la
   couche bootstrap ; elle gère toutes les ressources MiniCloud.

Cette séparation est nécessaire car la configuration d'un provider Terraform
ne peut pas dépendre d'attributs de ressources créées dans le même plan. Elle
reste 100 % OpenTofu : aucune commande manuelle n'est requise entre les deux
couches au-delà de `tofu apply`.

### 4. Couverture complète de l'API plateforme

Toutes les ressources ci-dessous ont un schéma typé, un `Read` qui interroge
l'API, un `Delete` qui appelle l'API, un import documenté et des attributs
sensibles lorsque nécessaire.

#### Organisation et ressources

- `minicloud_subscription` : nom, plan ; création/lecture/suppression.
- `minicloud_project` : ajout du champ `subscription` optionnel.
- `minicloud_resource_group` : inchangé, validation/import complétés.
- `minicloud_resource` : ressource générique existante, avec validation du
  `spec` par le schéma du catalogue et support des attributs de configuration
  des services (voir § 5) ; import par coordonnées ou UID.
- `minicloud_resource_lock` : verrou `CanNotDelete`/`ReadOnly` sur un groupe de
  ressources ou une ressource ; nécessite d'ajouter les endpoints de lecture /
  liste et le support du scope ressource côté API. Le delete est idempotent.
- `minicloud_resource_identity` : active/désactive l'identité managée d'une
  ressource, expose `principal_id`, `client_id` et `token_endpoint` (endpoint
  local du sidecar MSI dans le pod). Aucun secret utilisateur (`identity_key`)
  n'est émis ni conservé dans le state : le control plane fournit un sidecar
  par pod et des jetons courts via assertion de certificat (voir
  `2026-12-23-minicloud-pki-tls-dns-msi.md`).
- `minicloud_resource_backup` : sauvegarde d'une ressource adossée à des objets
  serveur durables (identifiant, date, chemin/artefact, taille/empreinte),
  avec `triggers` pour déclencher une nouvelle sauvegarde, lecture et
  suppression de l'artefact via l'API. Le serveur ajoute les endpoints de
  liste/lecture/suppression des sauvegardes et une table Ent/migration
  correspondante ; l'action `backup` existante crée aussi un objet durable.
- `minicloud_resource_restore` : ressource one-shot de restauration d'une
  sauvegarde (`resource`, `backup_id`, `triggers`), exposant l'état de
  l'opération ; suppression sans effet.

#### Identité et accès

- `minicloud_user` : utilisateur local (nom, email, `password` sensible,
  `disabled`, groupes optionnels), création via l'API annuaire, mise à jour du
  profil/couplage mot de passe, suppression ; import par UID et gestion propre
  de l'impossibilité de relire un mot de passe.
- `minicloud_group_member` : appartenance d'un principal à un groupe ;
  ajout/lecture/suppression idempotents.
- `minicloud_role`, `minicloud_role_assignment`, `minicloud_service_principal`,
  `minicloud_group` : existants, avec imports et attributs alignés.
- `minicloud_application` : support d'`Update` en place via un endpoint PATCH
  (nom, redirect URIs, scopes, trusted/public) au lieu de ForceNew ; ajout d'un
  mécanisme de rotation sensible (`rotation_token` ou attribut équivalent qui
  appelle `rotate-secret` et met à jour `client_secret`).
- `minicloud_application_role`, `minicloud_application_role_mapping` :
  existants, import complété.

#### Services réseau et notifications

- `minicloud_dns_record` : zone, nom, type (`A`, `AAAA`, `CNAME`, `TXT`,
  `MX`, `NS`, `SRV`), valeur, TTL ; `Create`/`Update` appellent
  `put-record`, `Read` lit les enregistrements de la zone, `Delete` appelle
  `delete-record` ; import par `zone/name/type`.
- `minicloud_notify_channel` : ressource Notify, nom, type, cible ; `Read` lit
  `outputs.channels`, `Delete` appelle `delete-channel` ; import par
  ressource/nom.
- Les messages Notify ne sont pas une infrastructure désirée : publier un
  message reste une opération CLI/API explicite (pas de ressource Terraform
  qui créerait des messages dupliqués à chaque apply).

#### Secrets, coffre et transit

- `minicloud_vault_secret` : existant.
- `minicloud_vault_set` : coffre natif (`vault/sets`) avec entrées sensibles,
  contrôle de version optimiste et rotation ; `Read` ne relit jamais les
  valeurs, `Delete` appelle l'API.
- `minicloud_transit_key` : création/lecture/suppression de clé, type,
  `derived`, `convergent`, `min_encryption_version`, `rotation_token`
  déclenchant `rotate`.
- Data sources : `minicloud_tenant`, `minicloud_resource` (sorties et refs non
  secrètes), `minicloud_resource_secret` (révélation sensible d'un secret
  nommé), `minicloud_catalog`/type si utile, `minicloud_host_status`.

#### Réglages plateforme

- `minicloud_setting` : par section (`identity`, `tls`, `ingress`, `backup`,
  `retention`, `quotas`, `notifications`, `security`, `runtime`, `autonomy`),
  valeur JSON validée par l'API, version optimiste (`If-Match`). Les champs
  secrets restent en écriture seule et ne sont jamais relus. Ajout d'un
  endpoint de réinitialisation (`DELETE /settings/{section}`) ou d'un
  comportement de destruction explicite pour revenir aux défauts sans laisser
  de réglage orphelin.

#### Ajouts API serveur nécessaires

- Validation des `spec` de ressources contre le JSON Schema du catalogue
  (`additionalProperties: false`) avant création/mise à jour.
- Endpoints de lecture/liste des verrous et support du scope ressource.
- Endpoints CRUD des sauvegardes de ressources + persistance durable.
- PATCH application et rotation de secret (rotation déjà existante).
- Réinitialisation d'une section de réglages.
- GET utilisateur unitaire si nécessaire aux imports/Read fiables.
- Métadonnées de credentials/bootstrap écrites en `0600` dans le `state_dir`
  par `minicloud_host_setup` et lues par le provider.

### 5. Configuration déclarative des services managés

Le contrat public de chaque service déclare dans son `SpecSchema` les champs
supportés et validés. Les services existants gagnent au minimum :

- `version` / `image` : version de service contractuelle ou image explicite
  selon le contrat, sans casser les images par défaut épinglées ;
- `exposure`, `host`, `storageGb` : déjà utilisés par l'ingress/architecture,
  désormais documentés dans le schéma et validés ;
- des blocs typés de configuration initiale et de cycle de vie.

Le provider interne de chaque service réconcilie ces champs de façon
idempotente et détectable (`Observe`) via les interfaces officielles du
backend. Il n'expose aucune commande shell arbitraire venant de HCL. Si un
backend a besoin d'une interaction interne (par exemple une commande
d'administration officielle dans le conteneur), elle est implémentée dans le
code Go du provider derrière un contrat runtime `Exec` optionnel, avec
arguments typés, secrets fournis par Podman secrets/stdin et tests dédiés.

Tous les éléments d'infrastructure et de provisionnement des services sont
déclaratifs dans les contrats. Le contenu produit à l'exécution par les
applications (issues, commits, lignes métier, messages publiés) reste hors
HCL ; tout ce qui se provisionne — images, comptes, bases, buckets, files,
peers, fichiers statiques, routes, sauvegardes — est couvert.

Matrice minimale à couvrir dans ce lot :

- **Git/Forgejo (`dev/git`)** :
  - image/version ;
  - compte administrateur initial (nom, email, mot de passe référencé dans un
    KeyVault, jamais dans la spec en clair) ;
  - source d'authentification OIDC MiniCloud (nom, issuer, client id, secret
    référencé dans KeyVault, scopes) ;
  - comptes/organisations déclarés si nécessaires au homelab, via le contrat
    Git et l'API Forgejo ; la création/mise à jour est idempotente et vérifiée
    par lecture de l'état backend ;
- **SQL (`sql/postgresql`, `sql/mysql`)** :
  - image/version, stockage, exposition ;
  - bases initiales (`spec.databases` : nom, propriétaire, encodage/collation
    selon moteur) et comptes applicatifs (`spec.users` : nom, base(s), rôle,
    mot de passe référencé KeyVault ou généré et exposé via secretRefs) ;
  - réconciliation idempotente via l'interface d'administration du backend ;
- **S3 (`storage/s3`)** :
  - image/version ;
  - buckets initiaux (`spec.buckets` : nom, versioning, quota si supporté),
    créés/supprimés via l'API compatible S3/MinIO depuis le provider Go ;
  - credentials générés exposés via secrets refs/data source ;
- **Drive (`storage/drive`)** :
  - image/version, stockage, exposition ;
  - configuration initiale du service (compte administrateur/OIDC MiniCloud,
    quota/stockage, nom du drive) typée et réconciliée ;
  - les fichiers/dossiers utilisateurs restent des données d'exécution ;
- **Messaging (`messaging/broker`, `messaging/eventbroker`)** :
  - image/version, stockage, TLS/exposition ;
  - comptes (`spec.users`/`spec.clients`), files/topics/queues et permissions
    (`spec.addresses`/`spec.queues`/`spec.topics`) typés, avec secrets
    référencés/générés et réconciliation idempotente ;
- **VPN (`network/vpn`)** :
  - image/version, exposition/host ;
  - configuration serveur (port, réseau, DNS) et peers (`spec.peers` : nom,
    adresses, enabled) ; clés générées et exposées en attributs sensibles,
    réconciliées via l'API/backend VPN ;
- **Web (`web/static`)** :
  - image/version, exposition/host ;
  - contenu statique déclaré (`spec.files` : chemin relatif → contenu ou
    source locale/URL) réconcilié dans le volume du site, avec suppression des
    fichiers retirés du HCL ; c'est un artefact d'infrastructure, pas une
    donnée d'exécution ;
- **Container Apps (`compute/container-app`)** :
  - image, port, command/args, env, workingDir, user, vault/secrets, probes,
    stockage, exposition/host déjà supportés : les compléter par les fichiers
    de configuration non secrets (`spec.files`) si nécessaire et valider le
    schéma ;
- **KeyVault (`security/keyvault`)** : secrets via `minicloud_vault_secret`
  et actions existantes ;
- **DNS (`network/dns-zone`)** : zone + `minicloud_dns_record` ;
- **Notify (`notify/notify`)** : canaux via `minicloud_notify_channel` ; les
  messages publiés sont des données d'exécution ;
- **Sauvegardes** : les actions existantes `backup`/`restore` deviennent des
  objets API durables exposés par `minicloud_resource_backup` et
  `minicloud_resource_restore` ; la politique automatique reste dans la
  section `autonomy`/`backup` des réglages, elle aussi gérable par
  `minicloud_setting`.

Chaque service qui gère des secrets dans sa configuration initiale utilise
des références KeyVault (`vault` + nom du secret), jamais une valeur secrète
en clair dans `spec`. La lecture de la valeur se fait côté serveur/provider ;
OpenTofu ne stocke que la référence et, si le secret est lui-même un
`minicloud_vault_secret`, sa valeur sensible dans le state. Une rotation du
secret KeyVault déclenche la réconciliation des ressources dépendantes
(Forgejo et autres services) via le mécanisme existant étendu.

### 6. Exemple homelab entièrement déclaratif

Réorganiser l'exemple en deux couches OpenTofu documentées :

- `examples/homelab/bootstrap/` : installation MiniCloud sur l'hôte (transport
  `local` ou `ssh`), setup du tenant et du service principal ;
- `examples/homelab/platform/` : toutes les ressources du homelab :
  souscription/projet/groupes, ressources SQL/S3/KeyVault/DNS/Git/Drive/
  Notify/Messaging/VPN/Web, utilisateurs locaux et groupes/membres, rôles et
  attributions, applications OIDC et rôles/mappings, secrets KeyVault,
  enregistrements DNS, canal Notify, configuration initiale Forgejo (admin +
  OIDC), images/versions paramétrées par variables, sauvegardes déclarées et
  réglages utiles.

Le guide expliquera l'amorçage en deux `tofu apply` successifs (couche
bootstrap puis plateforme), sans étape manuelle de configuration applicative.
Les seuls prérequis externes resteront l'hôte Linux avec systemd/Podman, un
accès SSH/root pour l'amorçage et la délégation DNS/ports publics si ACME est
utilisé.

### 7. Documentation

- `README.md`, `docs/usage.md`, `docs/architecture.md`,
  `docs/administration.md` et `docs/examples/homelab.md` documentent la
  couverture complète du provider, l'amorçage hôte et les limites réelles
  (système d'exploitation/hébergement, ACME public, mono-nœud).
- Supprimer les mentions « configuration initiale manuelle hors HCL » et les
  affirmations fausses sur les images paramétrables.
- Documenter les attributs sensibles, la protection du state, l'import, le
  cycle de vie hôte et les deux couches OpenTofu.
- Mettre à jour captures/schémas uniquement si l'interface ou le CLI change
  visuellement ; ne pas régénérer de captures sans nécessité.

## Décisions issues de la revue de conception

- **Périmètre des services** : tous les éléments d'infrastructure et de
  provisionnement des services sont déclaratifs (matrice § 5), sans champ
  « configuration initiale manuelle ». Seules les données produites à
  l'exécution restent hors HCL.
- **Privilèges transport hôte** : `local` exige un processus provider
  root-capable ; `ssh` exige un utilisateur distant root. Pas de `sudo`
  implicite ni d'escalade interactive ; le provider vérifie les permissions et
  échoue clairement.
- **`systemd = false`** : mode fichiers/tests uniquement, sans supervision de
  processus ; `service_state = "running"` est refusé sans systemd. En
  production, systemd est requis ; les tests de cycle de vie utilisent des
  préfixes temporaires et `--no-start` équivalent.
- **Handoff bootstrap → plateforme** : chemin par défaut `host` +
  `provider-credentials.json` (`0600`) écrit par `minicloud_host_setup` et lu
  par le provider via le transport hôte (endpoint loopback dialé à travers le
  transport). Aucune copie manuelle de credentials. Les credentials explicites
  restent supportés pour les usages avancés.
- **Secrets Forgejo** : références KeyVault par nom ; rotation propagée par
  réconciliation des dépendants. Les valeurs ne sont jamais dans `spec` ni en
  clair hors state sensible.
- **Mutabilité de l'hôte** : `version`, options d'écoute/exposition/DNS/ACME/
  TLS/IP et `service_state` sont modifiables en place avec redémarrage
  transactionnel et rollback ; `prefix`, `state_dir`, `database_mode`,
  `database_dsn_file` et `runtime_backend` sont `ForceNew`/non migrés
  automatiquement.
- **Cycle de vie des sauvegardes hôte** : la suppression d'un snapshot ou d'un
  dépôt conserve les artefacts sur disque par défaut ; `delete_on_destroy` /
  `remove_on_destroy` permettent une suppression explicite. Les garanties de
  rétention restent gérées par la politique du dépôt.
- **Validation des specs** : les schémas du catalogue sont complétés pour tous
  les champs existants puis la validation JSON Schema stricte s'applique à la
  création/mise à jour ; les ressources existantes restent lisibles et
  supprimables (pas de rejet au Read), et une mise à jour avec un champ legacy
  inconnu renvoie une erreur explicite invitant à nettoyer la spec.

## Décisions et appels laissés au builder

- Les noms exacts de certains champs provider (`host` schema, attributs
  `triggers`, `rotation_token`, `remove_state_on_destroy`,
  `delete_on_destroy`) peuvent être ajustés pour suivre les conventions
  Terraform SDK v2, sans changer les garanties ci-dessus.
- Le format exact de `provider-credentials.json` est interne au produit
  (`0600`), versionné pour compatibilité future.
- Le découpage en tâches d'implémentation (transport hôte, lifecycle,
  ressources hôte, serveur API, provider plateforme, services managés,
  exemple/docs) appartient au plan suivant.
- Les tests d'acceptance OpenTofu couvriront au minimum : bootstrap local sans
  systemd dans des répertoires temporaires, setup, apply/drift/destroy de la
  plateforme, ressources DNS/Notify/utilisateurs/applications, sauvegardes et
  configuration Forgejo avec un runtime fake. Un smoke réel systemd/Podman
  reste conditionnel à l'environnement.
- Le portail n'a pas besoin de changement fonctionnel dans ce lot ; les
  nouveaux endpoints API et le catalogue validé doivent rester compatibles
  avec ses vues existantes.
