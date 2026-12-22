# MiniCloud — distribution unifiée, séparation homelab et documentation

Date : 2026-12-22
Statut : à approuver

## Intention et pourquoi

MiniCloud est aujourd'hui un produit Go (`cloud/`) avec un portail SvelteKit
embarqué, un CLI unifié `minicloud` et un provider OpenTofu. Trois problèmes
empêchent un usage simple et une transmission propre :

1. Le code OpenTofu spécifique au homelab est encore mélangé au produit dans
   `cloud/blueprints/homelab/`, alors qu'il doit être un projet séparé servant
   à la fois à l'utilisateur et d'exemple officiel.
2. L'installation, la mise à jour et le rollback de MiniCloud ne sont pas gérés
   par `minicloud` : les scripts de release/installation existants concernent
   l'ancienne plateforme (Python/Podman/Quadlet). `cloudd` ignore même l'adresse
   d'écoute enregistrée dans `bootstrap.json`.
3. Il manque une documentation d'administration, d'utilisation et
   d'implémentation du homelab, avec des captures fraîches intégrées.

La direction validée est : **cœur MiniCloud 100 % natif**, sans Authelia, sans
LLDAP et sans portail legacy dans le homelab ; **code produit et outillage en
Go pur** ; le portail SvelteKit déjà validé reste compilé et embarqué sans
runtime Node, et le homelab reste un projet HCL OpenTofu séparé.

Les dépôts `java-db-sealed-sets` et `webapp-template` (ce dernier n'est pas
accessible publiquement) sont des **références de design et d'algorithmique**.
Aucun code Java, Node ou Python de ces projets n'est intégré, compilé ou déployé
par MiniCloud. Les idées de `java-db-sealed-sets` (secret sets chiffrés liés à
l'identité, versions de clés, rotation, audit) inspirent uniquement l'évolution
future du KeyVault natif Go, sans dépendance externe.

## Objectifs

- Séparer physiquement le produit MiniCloud et le projet homelab :
  - `cloud/` : produit MiniCloud uniquement (control plane, CLI, portail,
    SDK, provider OpenTofu, tests, docs produit) ;
  - `homelab/` à la racine : projet OpenTofu spécifique au homelab, exemple de
    référence pour les utilisateurs ;
  - `docs/minicloud/` : documentation complète d'administration, d'utilisation
    et d'implémentation du homelab ;
  - l'ancienne plateforme racine (Python/Podman/Quadlet) est clairement
    identifiée comme legacy dans le README, non utilisée ni documentée comme
    produit MiniCloud ; elle n'est pas supprimée sans demande explicite.
- Rendre le homelab 100 % natif MiniCloud :
  - retirer Authelia, LLDAP et le portail legacy du blueprint ;
  - utiliser MiniCloud Identity, le portail intégré, les groupes, rôles,
    attributions RBAC, applications OIDC et secrets KeyVault ;
  - conserver les capacités du homelab via les ressources MiniCloud (SQL, S3,
    KeyVault, DNS, Notify, EventBroker/MQTT, Forgejo/Git, Drive, VPN, Web
    statique, Vaultwarden/Container Apps selon les contrats natifs) ;
  - aucune application Java/Node/Python n'est ajoutée au homelab ou au produit.
- Ajouter au CLI unifié l'installation, la mise à jour, le rollback et le
  statut de MiniCloud, entièrement en Go :
  - releases versionnées et checksumées ;
  - répertoires `releases/<version>` + liens `current`/`previous` ;
  - unité systemd gérée ;
  - sauvegarde d'état avant mise à jour ;
  - healthcheck `/healthz` et rollback automatique en cas d'échec ;
  - commande d'installation du provider OpenTofu ;
  - correction de `cloudd` pour respecter l'adresse d'écoute configurée.
- Documenter et illustrer :
  - guide d'administration (installation, update, rollback, état, sécurité,
    identité, RBAC, sauvegardes/restauration, diagnostic) ;
  - guide d'utilisation (premiers pas, portail, CLI, API, provider OpenTofu) ;
  - guide d'implémentation du homelab (prérequis, déploiement, applications,
    identité, exploitation, suppression, limites) ;
  - captures d'écran réelles du portail et du CLI, intégrées dans les docs.

## Non-objectifs et anti-objectifs

- Ne pas introduire Java, Maven, Quarkus, Node ou Python dans le runtime, le CLI
  ou l'installateur MiniCloud. Pas de nouveau script Python d'installation.
- Ne pas intégrer ni déployer `java-db-sealed-sets` ou `webapp-template` comme
  applications du homelab ; ce sont des références de conception.
- Ne pas conserver Authelia/LLDAP/portail legacy comme dépendances du homelab.
- Ne pas supprimer/migrer massivement l'ancienne plateforme racine sans accord
  explicite ; elle reste un héritage clairement étiqueté.
- Ne pas exposer de noms de fournisseurs cloud commerciaux ou de détails de
  composants externes dans les contrats publics, le CLI, le portail ou les docs
  utilisateur.
- Ne pas casser les contrats d'API/CLI existants sans compatibilité testée.
- Ne pas prétendre que le blueprint homelab est prêt pour la production si
  certaines images nécessitent encore une configuration manuelle : les limites
  sont documentées honnêtement.

## Contraintes

- Go pour tout le code produit, CLI, provider, installateur/metteur à jour,
  packaging release, client GitHub Releases et tests associés.
- Portail SvelteKit/Svelte 5/TypeScript/Tailwind existant conservé, compilé en
  assets statiques embarqués dans `cloudd` ; aucun runtime Node en production.
- Homelab en HCL OpenTofu uniquement, séparé de `cloud/`.
- Secrets : aucune valeur dans Git, les réponses d'erreur, les logs ou les
  captures ; fichiers d'état `0600`, répertoires `0700`.
- SQLite WAL et migrations additives ; un rollback de binaire ne doit pas
  corrompre l'état (snapshot avant update, restauration automatique en cas
  d'échec de mise à jour).
- `minicloud system install|update|rollback` doit être testable sans root ni
  systemd réel (répertoires temporaires et runner systemd injectable/flags
  `--no-systemd`, `--no-start`, `--dry-run`).
- Toutes les opérations cloud passent par `/api/v1` ; aucun composant externe
  n'est manipulé directement.
- Graphify et le scan anti-secrets doivent rester verts ; captures à refaire
  après modifications visuelles.

## Approches considérées

### Séparation du dépôt

1. **Projet `homelab/` à la racine + `cloud/` produit pur (retenu)** :
   séparation nette, le homelab devient l'exemple officiel, les docs produit
   ne contiennent plus de blueprint utilisateur.
2. `cloud/examples/homelab/` : toujours mélangé au module produit et brouille
   la frontière ; rejeté.
3. Déplacer tout le legacy dans `legacy/` immédiatement : trop risqué pour les
   scripts/tests historiques ; le legacy reste en place, clairement marqué.

### Identité du homelab

1. **MiniCloud Identity natif, sans Authelia/LLDAP (retenu)** : cœur 100 %
   MiniCloud, groupes/rôles/applications gérés par l'API MiniCloud.
2. Conserver Authelia/LLDAP : rejeté par l'utilisateur.

### Installation/mise à jour

1. **Sous-commandes Go `minicloud system install|update|rollback|status`
   consommant des archives de release vérifiées (retenu)** : cohérent avec le
   CLI unifié existant, testable, sans Python.
2. Réutiliser `scripts/installer.py` : rejeté, Python et cible l'ancienne
   plateforme.
3. Installation manuelle documentée : rejetée, demande trop d'étapes et pas de
   rollback sûr.

## Architecture retenue

### 1. Organisation du dépôt et documentation

```text
cloud/                     # produit MiniCloud uniquement
  cmd/{minicloud,cloudd,cloudctl}/
  internal/...
  provider-opentofu/       # provider OpenTofu Go
  portal/                  # SvelteKit embarqué
  SDK Go/TS
  README.md                # présentation produit + liens docs/minicloud
homelab/                   # projet OpenTofu spécifique homelab (exemple officiel)
  versions.tf
  variables.tf
  main.tf
  outputs.tf
  templates/ ou fichiers HCL éventuels
  terraform.tfvars.example
  README.md
docs/minicloud/
  README.md / index
  administration.md
  usage.md
  homelab.md
  cli.md (référence CLI si nécessaire)
docs/screenshots/minicloud-*.png  # portail + CLI, référencées par les docs
```

- `cloud/blueprints/homelab/` est supprimé après déplacement/adaptation dans
  `homelab/` ; les références obsolètes dans `cloud/README.md` sont corrigées.
- Le README racine devient une carte claire : MiniCloud (`cloud/` + docs),
  homelab (`homelab/`), ancienne plateforme legacy (dossiers historiques).
- Les docs legacy restent disponibles mais ne sont pas présentées comme la
  documentation MiniCloud.
- Captures : rafraîchir les captures existantes après changements visuels et
  ajouter au minimum une capture CLI (`minicloud system --help`/`status`) et
  les captures des écrans utilisés dans les guides (accueil, ressources,
  architecture, identités, applications/rôles, identités managées, services,
  réglages, activité, mobile, écran de connexion).

### 2. Homelab OpenTofu

- Le projet `homelab/` est autonome :
  - `versions.tf` : contrainte OpenTofu et source/version du provider
    `minicloud/minicloud` ;
  - `variables.tf` : endpoint, token sensible, tenant, domaine, images/tags,
    activation éventuelle de services ;
  - `main.tf` : projet `homelab`, resource groups, ressources MiniCloud ;
  - `outputs.tf` : UIDs, URLs/endpoints utiles ;
  - `terraform.tfvars.example` et README pas-à-pas.
- Services / périmètre cible :
  - **identité** : MiniCloud Identity, groupes `admins`/`users`, rôle
    `homelab-reader`, attributions RBAC ; applications OIDC enregistrées via
    provider/CLI ; plus de conteneurs Authelia/LLDAP/portail legacy ;
  - **données** : SQL PostgreSQL, S3, KeyVault, DNS interne ;
  - **applications/services** : Git, Drive, Notify natif, EventBroker/MQTT,
    VPN, Web statique, Vaultwarden/Container Apps, avec secrets KeyVault
    référencés et variables documentées ;
  - pas d'application Java `java-db-sealed-sets` ni de template Node dans le
    homelab.
- Le provider OpenTofu est complété en Go si nécessaire pour que l'exemple
  démontre réellement MiniCloud Identity :
  - `minicloud_application` (nom, public/confidentiel, redirect URIs, scopes,
    trusted ; `client_id` et `client_secret` sensibles en sortie) ;
  - `minicloud_application_role` et `minicloud_application_role_mapping`
    (groupe → rôle applicatif) ;
  - éventuellement `minicloud_group_member` si utile aux exemples.
  - Les secrets restent documentés comme sensibles dans le state ; la rotation
    se fait via le CLI/API.
- README homelab : prérequis, installation MiniCloud + provider, création du
  tenant/admin, variables, `tofu init/plan/apply`, vérifications, mise à jour,
  sauvegarde, destruction, limites connues, et pointeurs vers
  `docs/minicloud/homelab.md`.

### 3. Releases et cycle de vie MiniCloud (Go pur)

#### Format de release

- Archive `minicloud-<version>-<os>-<arch>.tar.gz` contenant :
  - `bin/minicloud`
  - `bin/cloudd`
  - `bin/terraform-provider-minicloud`
  - `README.md` / `VERSION`
- Fichier `SHA256SUMS` à côté de l'archive.
- Version injectée au build via `-ldflags -X .../internal/version.Version=<v>`
  (`version.Version` devient une variable, plus une constante).
- Commande Go `minicloud release build --version VERSION --output DIR [--os linux] [--arch amd64]`
  (ou cible Makefile appelant `go build` + archive en Go) : construit les
  binaires et l'archive/checksums sans Python. Le provider peut aussi être
  construit depuis `cloud/provider-opentofu`.

#### Installation et emplacement

- Préfixe par défaut `/opt/minicloud` :
  - `releases/<version>/bin/{minicloud,cloudd,terraform-provider-minicloud}`
  - liens `current` et `previous`
  - `install.json` (mode `0600`) : version courante, préfixe, `stateDir`,
    `listen`, `publicUrl`, `systemdDir`, mode systemd.
- État par défaut `/var/lib/minicloud` ; jamais supprimé par update/rollback.
- Unité systemd `/etc/systemd/system/minicloud.service` :
  `ExecStart=<prefix>/current/bin/cloudd --state-dir <stateDir>`,
  `Restart=always`, `After=network.target`, `WantedBy=multi-user.target`.
- `cloudd` lit `bootstrap.json` (adresse `listenAddr`, `publicUrl`, `stateDir`,
  `dnsListen`, configuration ingress/TLS/ACME) et accepte les overrides d'env
  documentés ; il n'écrit plus `127.0.0.1:8443` en dur. Le port réellement
  utilisé est celui de la configuration.
- Bootstrap idempotent : `minicloud system install` initialise l'état si absent
  (master key, DB migrée, `bootstrap.json`, `setup.token`) et imprime les
  informations de setup une fois ; il ne détruit jamais un état existant.

#### Commandes

- `minicloud system install`
  - options : `--archive PATH|URL`, `--github-repo owner/repo`, `--version latest|TAG`,
    `--sha256 HEX` (optionnel), `--prefix DIR`, `--state-dir DIR`,
    `--listen ADDR`, `--public-url URL`, `--admin-email EMAIL`,
    `--systemd-dir DIR`, `--dns-listen ADDR`, `--ingress-http ADDR`,
    `--ingress-https ADDR`, `--acme-email EMAIL`, `--tls-cert FILE`,
    `--tls-key FILE`, `--public-ip IP`, `--no-systemd`, `--no-start`,
    `--dry-run`.
  - vérifie le SHA-256, extrait dans un répertoire temporaire puis bascule
    atomiquement dans `releases/<version>` ; refuse une archive invalide ou
    chemins relatifs dangereux ; crée/maj `current`/`previous` ; installe
    l'unité et démarre ; healthcheck `/healthz` ; en cas d'échec, restaure
    `previous`/`current` et signale l'erreur.
- `minicloud system update`
  - lit `install.json`, récupère une nouvelle release (archive locale, URL ou
    GitHub Releases), vérifie le SHA-256 ;
  - arrête le service si nécessaire, crée un snapshot SQLite avant migration
    dans `<state-dir>/backups/pre-update-<timestamp>-<from>-to-<to>.db`,
    installe la nouvelle release, bascule `current`, redémarre, vérifie
    `/healthz` ;
  - en cas d'échec : arrête, rebascule la release précédente, restaure le
    snapshot si une migration a eu lieu, redémarre et vérifie `/healthz`.
- `minicloud system rollback [--restore-state]`
  - échange `current` et `previous`, met à jour `install.json`, redémarre et
    vérifie `/healthz` ;
  - `--restore-state` restaure le dernier snapshot pré-update associé (avec
    confirmation/`--yes` en non interactif) ; sans l'option, les données
    restent en place. Si le redémarrage échoue, revient à la release initiale.
- `minicloud system status [--json]`
  - affiche versions courante/précédente, chemin d'état, mode systemd, état
    service (si disponible), résultat `/healthz`, backups disponibles.
- `minicloud system provider install [--to DIR] [--from-version VERSION]`
  - installe `terraform-provider-minicloud` dans le miroir de fichiers OpenTofu
    (`<to>/registry.opentofu.org/minicloud/minicloud/<version>/<os>_<arch>/`)
    et imprime la configuration `provider_installation` à utiliser ; par
    défaut sous `~/.local/share/opentofu/plugins` ou chemin indiqué par
    l'utilisateur, sans root.
- Compatibilité : `minicloud system bootstrap|backup|restore` et le shim
  `cloudctl` restent opérationnels. `cloudctl backup|restore` continue de
  fonctionner ; la documentation recommande `minicloud system install|...`.

#### Sécurité et tests lifecycle

- Téléchargements HTTPS uniquement (ou archives locales), vérification SHA-256
  obligatoire pour toute release distante ; aucun secret dans la sortie.
- Extraction d'archive protégée contre traversée (`..`, chemins absolus,
  symlinks sortants) et fichiers d'état `0600`.
- Runner système injectable pour les tests ; flags `--no-systemd`, `--no-start`,
  `--dry-run`, `--prefix`/`--state-dir`/`--systemd-dir` temporaires.
- Tests Go : packaging release + checksums, installation, upgrade + rollback,
  rollback automatique sur healthcheck en échec, snapshot/restauration d'état,
  refus d'archive falsifiée/invalide, lecture de config `cloudd`, provider
  install, CLI login/resources/identity inchangés.

### 4. Documentation et captures

- `docs/minicloud/administration.md` :
  - prérequis, installation via `minicloud system install`, initialisation
    MiniCloud (bootstrap/setup/token), service systemd, mise à jour/rollback,
    sauvegarde/restauration, état/health/status, upgrades du provider ;
  - identité locale/fédérée, groupes, rôles, attributions, applications OIDC
    et rôles applicatifs, identités managées, secrets KeyVault, audit,
    sauvegardes/restauration, sécurité et dépannage.
- `docs/minicloud/usage.md` :
  - premiers pas portail, navigation 5 espaces, création de ressources,
    architecture, organisation, identité, réglages, activité ;
  - CLI : login profils, commandes principales, sorties JSON/table/TSV,
    exemples de scripts, API REST/OpenAPI, SDK Go/TypeScript, provider
    OpenTofu (installation, exemple minimal).
- `docs/minicloud/homelab.md` :
  - séparation produit/homelab, ce qui est natif MiniCloud (Identity, portail,
    KeyVault, DNS, Notify, etc.), ce qui reste des applications déployées par
    MiniCloud ;
  - déroulé complet : installer MiniCloud, bootstrap, token/service principal,
    installer le provider, `tofu init/plan/apply`, vérifier portail/identité,
    gérer secrets/applications, mettre à jour, sauvegarder, détruire ;
  - limites connues et ce qui n'est plus déployé (Authelia, LLDAP, portail
    legacy, applications Java/Node).
- `homelab/README.md` : version courte opérationnelle renvoyant vers le guide.
- `cloud/README.md` : présentation produit concise, liens vers docs, référence
  au homelab comme exemple, suppression des références au blueprint intégré.
- Root `README.md` : carte du dépôt (MiniCloud, homelab, legacy), commandes
  principales.
- Captures : portail MiniCloud rafraîchi après modifications, plus captures CLI
  documentaires (`minicloud system --help`, `minicloud system status`, sorties
  CLI table/json) générées dans un format lisible et intégrées dans les guides.

## Décisions issues de la revue de conception

### Ingress TLS/ACME, routes automatiques et DNS (Option A retenue)

MiniCloud prend en charge l'exposition publique de bout en bout, sans reverse
proxy externe obligatoire :

- `bootstrap.json` et `minicloud system install` acceptent la configuration
  d'exposition : `--ingress-http ADDR`, `--ingress-https ADDR`,
  `--acme-email EMAIL`, éventuellement `--tls-cert FILE`/`--tls-key FILE`
  (certificat statique), `--dns-listen ADDR` et `--public-ip IP`.
- `cloudd` utilise réellement l'adresse `listenAddr` de `bootstrap.json` (plus
  de `127.0.0.1:8443` codé en dur), démarre le serveur DNS partagé si
  `dnsListen` est configuré et démarre le serveur `internal/ingress` si les
  listeners ingress sont configurés.
- `internal/ingress` gère les routes dynamiques : `UpdateRoutes` remplace
  atomiquement les routes par hôte, active certmagic/ACME pour les nouveaux
  hôtes (ou utilise le certificat statique), expose HTTP-01 et redirige HTTP
  vers HTTPS lorsque ACME est actif.
- Un synchroniseur de routes dans `cloudd` parcourt périodiquement les
  ressources MiniCloud :
  - une ressource avec `spec.exposure = "public"`, `spec.host` (FQDN valide) et
    des sorties `host`/`port` obtient une route `hôte -> host:port` ;
  - les Container Apps utilisent `spec.host` pour leur nom public ; les
    endpoints d'architecture utilisent ce `spec.host` pour l'URL publique ;
  - les routes supprimées ou devenues privées sont retirées.
- Le serveur DNS (`internal/dnsserver`) continue de servir les zones et
  enregistrements explicites ; il répond aussi dynamiquement en A/AAAA pour
  les `spec.host` publics des ressources qui appartiennent à une zone gérée,
  avec l'adresse `publicIP` configurée. Les enregistrements explicites restent
  prioritaires.
- Sans configuration ingress/DNS, `cloudd` reste un serveur HTTP simple
  utilisable derrière un reverse proxy ; la documentation indique clairement
  les prérequis DNS/ports 80/443 pour ACME.
- Des tests unitaires/intégration couvrent : lecture de la config par
  `cloudd`, routage/suppression dynamique, résolution DNS explicite et
  dynamique, synchronisation des routes depuis le store, et configuration
  ingress/DNS par `bootstrap`.

### Releases, tags et dépôt de publication

- Les releases MiniCloud utilisent des tags dédiés `minicloud-v<version>`
  pour ne pas entrer en collision avec les releases `v*` de l'ancienne
  plateforme.
- Assets : `minicloud-<version>-linux-<arch>.tar.gz` et
  `minicloud-SHA256SUMS`.
- Un workflow dédié construit le portail (build-time), exécute les tests, puis
  appelle `go run ./cmd/minicloud release build --version ...` pour publier
  l'archive et les checksums.
- `minicloud system install/update` accepte :
  - `--archive PATH|URL` (+ `--sha256` optionnel pour une archive locale) ;
  - `--github-repo owner/repo` (ou variable `MINICLOUD_GITHUB_REPO`, défaut
    `philipota/arp-homelab`) et `--version latest|<version>` ; la résolution
    `latest` filtre les releases sur le préfixe `minicloud-v` et vérifie
    obligatoirement `minicloud-SHA256SUMS`.
- Les releases locales/archives restent utilisables hors ligne ; sans source
  fournie et sans dépôt configurable, la commande échoue avec un message clair.

### Privilèges et homelab

- `minicloud.service` tourne en **root** : le runtime Unix écrit les unités
  systemd des ressources et lance les conteneurs `crun`/`runc`. L'installation
  nécessite root pour `/opt/minicloud`, `/var/lib/minicloud` et
  `/etc/systemd/system` ; les répertoires d'état et secrets restent `0700`/`0600`.
- Le homelab est un projet **greenfield** dans `homelab/` : pas de migration
  automatique depuis l'ancienne plateforme ; le guide donne les notes
  d'adoption/import (`tofu import`) et la stratégie de migration des données
  (sauvegardes/dumps).
- Le provider OpenTofu ajoute en Go les ressources nécessaires au homelab :
  `minicloud_vault_secret` (valeur sensible, actions `put-secret`,
  `rotate-secret`, `delete-secret`), `minicloud_application`,
  `minicloud_application_role`, `minicloud_application_role_mapping`.
  Les secrets déclarés dans Terraform sont documentés comme sensibles dans le
  state ; la rotation reste possible via CLI/API.

## Tests et vérification attendus

- `go test ./...` et `go vet ./...` dans `cloud/`.
- Tests provider OpenTofu (`tofu`) et acceptance.
- `npm run check` et `npm run build` du portail ; aucune erreur/avertissement.
- Tests CLI lifecycle (release, install, update, rollback, status, provider
  install, cloudd config) avec répertoires temporaires et faux runner systemd.
- Tests homelab : `tofu fmt -check`, `tofu validate` si provider disponible,
  et vérification de la séparation (`cloud/blueprints/homelab` absent).
- Playwright : parcours portail desktop/mobile, absence d'erreurs console/CSP,
  captures finales vérifiées visuellement.
- `scripts/scan-secrets.sh .` vert ; `graphify update .`.
- Vérification manuelle des guides : commandes copiables, liens vers captures,
  aucune référence à Authelia/LLDAP/legacy comme dépendance MiniCloud, aucun
  nom de fournisseur cloud commercial.

## Décisions par défaut

- Le homelab déploie les applications via les types de ressources MiniCloud
  existants ; les composants externes restent cachés derrière les contrats
  MiniCloud et remplaçables.
- Les apps OIDC du homelab sont enregistrées via le provider/CLI MiniCloud
  (pas de fichier externe Authelia).
- Les références externes (`java-db-sealed-sets`, `webapp-template`) restent
  hors dépôt et hors runtime ; seules leurs idées de conception sont reprises.
- L'ancienne plateforme racine est marquée legacy, pas supprimée dans ce lot.
- Le portail SvelteKit embarqué et le HCL OpenTofu restent les deux exceptions
  déjà actées à la règle « Go pur » (frontend compilé sans runtime Node, IaC HCL).
