# Utilisation de MiniCloud

Ce guide présente le portail, le CLI `minicloudctl`, l'API et le provider
OpenTofu. Pour l'installation et l'exploitation du serveur, voir
[Administration](administration.md).

## 1. Se connecter avec le CLI

Le binaire `minicloudctl` est le point d'entrée canonique.

```bash
# Flux navigateur OIDC PKCE (client public intégré minicloud-cli)
minicloudctl login --server https://cloud.example.test --tenant acme --profile home

# Service principal (recommandé pour l'automatisation)
export MINICLOUD_CLIENT_SECRET='<clientSecret>'
minicloudctl login --server https://cloud.example.test --tenant acme \
  --service-principal --client-id <clientId> --profile automation

minicloudctl logout --profile home
```

- Les profils vivent dans `$MINICLOUD_CONFIG` ou
  `$XDG_CONFIG_HOME/minicloud/config.json` / `~/.config/minicloud/config.json`
  (répertoire `0700`, fichier `0600`).
- Les jetons sont rafraîchis automatiquement (refresh token rotatif ou
  `client_credentials`).
- Options globales : `--profile`, `--tenant`, `--subscription`, `--server`,
  `--output json|table|tsv` (JSON par défaut).

Exemples de sorties :

```bash
minicloudctl subscription list --output table
minicloudctl project list --output table
minicloudctl resource list --project homelab --output table
minicloudctl identity user list --output table
minicloudctl identity application list --output table
minicloudctl platform service list --output table
```

Le backend d'exécution est toujours `local-systemd-podman`. Le mode k3s reste
un [brouillon non supporté](drafts/k3s-multinode.md).

Captures CLI réelles :

![minicloudctl system --help](screenshots/minicloud-cli-system-help.png)

![minicloudctl system status](screenshots/minicloud-cli-system-status.png)

![minicloudctl system install --dry-run](screenshots/minicloud-cli-install-dry-run.png)

## 2. Portail web

Le portail SvelteKit est compilé et embarqué dans `minicloudd` ; il est servi sur
l'URL publique (`publicUrl`) et utilise MiniCloud Identity (connexion locale,
sessions HttpOnly, CSRF sur les mutations). Le sélecteur **Thème** de la barre
supérieure propose `Sombre`, `Clair` et `Auto` (défaut `Sombre`, préférence
persistée dans `localStorage["minicloud.theme"]`, appliquée avant le rendu sans
flash). Les boutons d'accès aux services sont uniformisés en
`Ouvrir MiniCloud <service>` ; `Ouvrir MiniCloud Meet` ouvre (ou ramène et
focalise) l'écran des réunions `/platform/services?service=meet` et les relais
Drive/Git ouvrent l'application via SSO OIDC automatique. Les panneaux simples
Chat/Broker proposent copie, QR pertinents et guides « Comment l'utiliser / me
connecter » ; les liens **Administration Snikket** et **Administration Artemis**
sont réservés aux admins et autorisés côté serveur. L'écran **Coffres & clés**
unifie tous les KeyVaults ; le plan logique d'architecture suit le thème
clair/sombre.

Sept espaces principaux (la barre latérale en expose sept ; plusieurs écrans
sont accessibles par URL directe ou bouton contextuel) :

1. **Vue d'ensemble** : périmètre actif, santé, ressources, activité récente.
2. **Ressources** : explorateur par type (`/resources`), création
   (`/resources/new`), fiche ressource (`/resources/{uid}`) avec onglets Vue
   d'ensemble, Actions, Secrets, Credentials DB, Accès & identité et Activité,
   et page Architecture (`/resources/architecture`) en mode plan logique ou vue
   cloud.
3. **Organisation** : souscriptions (`/organization/subscriptions`), projets
   et resource groups (`/organization/projects`).
4. **Identité** : utilisateurs, groupes, applications OIDC, rôles
   applicatifs/mappings, rôles & attributions, identités managées.
5. **Coffres & clés** : écran unifié (`/vault`) listant tous les KeyVaults
   (plateforme, ressources et internes) avec type/source, compteurs
   secrets/clés/certificats, version et lien ressource. La fiche coffre expose
   les onglets **Secrets**, **Clés**, **Certificats**, **Historique** et
   **Accès** ; création, révélation, rotation et suppression suivent les
   permissions `vault/read`, `vault/write` et `vault/reveal`. Les valeurs ne
   sont jamais listées : seule la révélation explicite les affiche via
   `SecretReveal`. L'ancien alias `/vault/sets` reste compatible.
6. **Plateforme** : services communs et partagés, panneau **Jobs récurrents**
   (statut, dernière erreur, prochaine exécution, déclenchement manuel),
   réglages versionnés, activité/audit (`/platform/services`,
   `/platform/settings`, `/platform/activity`).
7. **Messagerie & DNS** : management HTTP messagerie et zones/records DNS
   (`/platform/messaging-dns`), avec les limites affichées dans l'écran.

Visite complète avec toutes les captures et le détail des services :
[Guide complet en images](guide-produit-homelab.md).

Galerie :

| Écran | Capture |
| --- | --- |
| Vue d'ensemble | `screenshots/minicloud-overview.png` |
| Explorateur de ressources | `screenshots/minicloud-resources.png` |
| Création de ressource / catalogue | `screenshots/minicloud-resource-create.png`, `screenshots/minicloud-catalog-*.png` |
| Fiche ressource (générique, SQL, KeyVault, actions, identité) | `screenshots/minicloud-resource.png`, `screenshots/minicloud-resource-sql.png`, `screenshots/minicloud-resource-keyvault.png`, `screenshots/minicloud-resource-actions.png`, `screenshots/minicloud-resource-identity.png` |
| Architecture logique / vue cloud | `screenshots/minicloud-architecture.png`, `screenshots/minicloud-architecture-cloud.png` |
| Organisation (souscriptions, projets, projet homelab) | `screenshots/minicloud-subscriptions.png`, `screenshots/minicloud-organization.png`, `screenshots/minicloud-project-homelab.png` |
| Identité (utilisateurs, groupes, applications, rôles & mappings, rôles, identités managées) | `screenshots/minicloud-identity-*.png` |
| Connexion MiniCloud Identity | `screenshots/minicloud-identity-login.png` |
| Services communs, partagés, Message Broker et Database Studio (Chat, Meet, Drive, VPN, Broker, LibreDB) | `screenshots/minicloud-platform-services.png`, `screenshots/minicloud-platform-*.png` |
| Thème clair | `screenshots/minicloud-overview-light.png` |
| Documentation API `/api/docs` | `screenshots/minicloud-api-docs.png` |
| Messagerie & DNS | `screenshots/minicloud-platform-messaging-dns.png` |
| Réglages (`autonomy`, `quotas`) | `screenshots/minicloud-settings.png`, `screenshots/minicloud-settings-autonomy.png`, `screenshots/minicloud-settings-quotas.png` |
| Coffres & clés (capture antérieure) | `screenshots/minicloud-vault.png` |
| Activité | `screenshots/minicloud-activity.png` |
| Mobile | `screenshots/minicloud-mobile.png` |
| Bases de données du control plane (6 modes) | `screenshots/minicloud-database-modes.png` |

## 3. CLI par domaine

### Organisation et ressources

```bash
minicloudctl subscription list|create|delete
minicloudctl project list|create|delete
minicloudctl resource-group list|create|delete
minicloudctl resource list|show|create|delete|action|secret|lock|identity
minicloudctl terraform export --scope tenant|project|group|resource
```

Créer une ressource générique :

```bash
minicloudctl resource create \
  --project homelab --group apps \
  --provider compute --type container-app --name demo \
  --plan small --spec '{"image":"docker.io/library/caddy:2.10-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d","port":80,"exposure":"private"}'
```

### Domaine personnalisé d’un service exposé

Une ressource publique peut déclarer `spec.exposure = "public"` et un
`spec.host` personnalisé (par exemple `app.customer-a.example`). Le nom est
normalisé (minuscules, point final retiré), validé comme nom DNS et doit être
**unique globalement** : un doublon renvoie `409 host_conflict`. Le `spec.host`
doit pointer en DNS vers l’ingress MiniCloud ; pour un domaine public,
l’ingress émet et renouvelle le certificat via Let’s Encrypt/ACME (HTTP-01 ou
TLS-ALPN-01 ; les wildcards nécessiteraient DNS-01). Les domaines internes
restent servis par la CA interne. Les domaines personnalisés étant attachés au
service exposé, l’ingress central reste le point d’entrée mutualisé.

Lancer une action (ex. KeyVault) :

```bash
minicloudctl resource action <vaultUid> put-secret \
  --params '{"name":"demo-api","value":"<valeur>"}'
minicloudctl resource secret rotate <vaultUid> demo-api
minicloudctl resource secret reveal <vaultUid> demo-api
```

`resource secret reveal` nécessite `secrets/reveal` ; toutes les actions sont
auditées. Les valeurs de secrets ne sont jamais incluses dans les sorties de
ressources.

### Coffres & clés unifiés (`minicloudctl vault`)

```bash
minicloudctl vault list --output table
minicloudctl vault create --name "GitHub" \
  --entry username=alice --entry "password=<valeur>"
minicloudctl vault show <uid>
minicloudctl vault update <uid> --name "GitHub Pro" \
  --entry "password=<nouvelle>" --version 1
minicloudctl vault reveal <uid>                  # exige vault/reveal
minicloudctl vault rotate <uid> --version 2
minicloudctl vault history <uid> --output table
minicloudctl vault delete <uid> --version 3 --yes
```

Les coffres plateforme créés via `minicloudctl vault` sont des KeyVaults du
dépôt unifié (secrets versionnés chiffrés via `secrets.Service` en Tink AEAD,
keyset protégé par la clé maître MiniCloud, AAD liée au coffre/version, lecture
legacy, contrôle optimiste `--version`/`If-Match`,
historique de métadonnées). Les valeurs ne sont jamais renvoyées par `list`,
`show`, `create`, `update` ni dans l'audit ; seul `reveal` (permission
`vault/reveal`) les affiche, et le portail passe par `SecretReveal`. `/vault`
(**Coffres & clés**) liste tous les coffres (plateforme, ressources
`security/keyvault`, internes `secret://`) via l'inventaire
`GET /api/v1/tenants/{tenant}/keyvault/vaults` et l'API compatible
`/api/v1/keyvault/{vault}/secrets|keys|certificates` ; `/vault/sets` reste un
alias de compatibilité. Les conflits de migration sont consultables via
`GET .../vault/migration/conflicts` sans valeur.

### Transit chiffré (`minicloudctl transit`)

```bash
minicloudctl transit keys create orders --derived
minicloudctl transit keys list --output table
minicloudctl transit encrypt orders --plaintext-file ./payload.bin --context ctx --associated-data aad
minicloudctl transit decrypt orders --ciphertext 'mc:v1:...' --context ctx --associated-data aad --raw
minicloudctl transit keys rotate orders --version 1
minicloudctl transit rewrap orders --ciphertext 'mc:v1:...' --context ctx --associated-data aad
```

### Enveloppe post-quantique (`minicloudctl pq`)

```bash
minicloudctl pq keygen --private-key alice.priv.json --public-key alice.pub.json
minicloudctl pq seal --recipient alice.pub.json --input data.bin --output data.mcenv --associated-data ctx
minicloudctl pq inspect --file data.mcenv
minicloudctl pq open --identity alice.priv.json --input data.mcenv --output data.out --associated-data ctx
minicloudctl pq sign --identity alice.priv.json --input data.bin --signature data.sig
minicloudctl pq verify --public-key alice.pub.json --input data.bin --signature data.sig
```

Enveloppe multi-destinataires hybride X25519 + ML-KEM-768 (Go standard),
chunks AEAD, padding par blocs et signatures ML-DSA-65 ; `--recipient` est
répétable, `--pad-bucket 0` désactive le padding. Détails dans
[Administration](administration.md#enveloppe-post-quantique-minicloud-pq).

### Identité et RBAC

```bash
# Utilisateurs et mots de passe (préférer --password-stdin)
minicloudctl identity user create --name "Alice" --email alice@example.test \
  --password-stdin --groups admins
minicloudctl identity user password <uid> --password-stdin
minicloudctl identity user update <uid> --disabled true

# Groupes et membres
minicloudctl identity group create --name admins
minicloudctl identity group members add <groupUid> --principal <principalUid>
minicloudctl identity group members remove <groupUid> <principalUid> --yes

# Rôles et attributions
minicloudctl role create --name homelab-reader \
  --permissions resources/read,quotas/read,audit/read
minicloudctl identity role-assignment create \
  --principal <principalUid> --role homelab-reader \
  --scope-type tenant --scope-uid <tenantUid>

# Applications OIDC, rôles et mappings
minicloudctl identity application create --name forgejo \
  --redirect-uri https://git.example.test/user/oauth2/minicloud/callback \
  --scopes openid,profile,email,groups --trusted
minicloudctl identity application role add <clientId> admin \
  --description "Administrateur Forgejo"
minicloudctl identity application mapping add <clientId> \
  --group admins --role admin
```

Le secret client n'est renvoyé qu'à la création ou à la rotation
(`identity application rotate-secret <clientId>`). Les rôles résolus sont
émis dans le claim `roles` de l'ID token, de userinfo et de l'introspection.

### Services, réglages, audit et opérations

```bash
minicloudctl platform service list
minicloudctl platform dbstudio status
minicloudctl platform dbstudio connections
minicloudctl platform dbstudio config get
minicloudctl platform dbstudio config set --enabled --studio-url https://db.homelab.home.lab \
  --sealer-kid 0123456789abcdef --sealer-public-key <base64url-32-bytes>
minicloudctl platform dbstudio client-secret
minicloudctl platform dbstudio resync
minicloudctl platform jobs list --output table
minicloudctl platform jobs run --name directory-sync-shared --scope platform
minicloudctl catalog list
minicloudctl settings list
minicloudctl settings get identity
minicloudctl settings plan identity --file identity.json
minicloudctl settings set identity --file identity.json
minicloudctl audit list --project homelab
minicloudctl operations list --project homelab
minicloudctl operations run <operationUid>
minicloudctl notify message publish --resource <notifyUid> --title "Alerte" --message "Texte"
```

`minicloudctl operations run` déclenche l'opération (`202 Accepted`) puis attend
son statut terminal. Les réglages sont versionnés et validés avant écriture. Le
contrôleur d'auto-administration traite les opérations en attente, détecte les
dérives et peut réconcilier automatiquement les ressources selon la section
`autonomy`.

`minicloudctl platform jobs list` lit `GET /api/v1/jobs`
(`settings/read`) et affiche les définitions persistantes du tenant courant
(colonnes `JOB`, `SCOPE`, `STATUS`, `INTERVAL`, `NEXT RUN`, `LAST RUN` ; la
sortie JSON conserve aussi les 50 derniers runs et le champ additif
`tenantUid`). Les définitions/runs d'un autre tenant ne sont jamais listés ni
déclenchables (`404`). `platform jobs run --name <job> [--scope platform]`
appelle `POST /api/v1/jobs/{name}/run` (`settings/manage`) : le run est créé en
statut `queued` (`202 Accepted`) et exécuté par le contrôleur au tick suivant,
sans exécution concurrente du même scope ; la réponse contient l'UID du run et
un run manuel déjà en cours attend son tour dans la file. Sans scope explicite,
la portée générique est `platform` ; le job `directory-sync-shared` utilise des
scopes par tenant/service (`tenant:<tenantUid>/service:<service>`) à indiquer
via `--scope`. Un job ou un scope inconnu renvoie `404`, un job désactivé ou
orphelin `409`, un corps invalide `400`. Les erreurs persistées et renvoyées sont expurgées (`bearer=[redacted]`,
`password=[redacted]`, clés JSON `{"password":"..."}`, etc.), les runs
`running`/`queued` bloqués sont récupérés/expirés au tick suivant et les
définitions orphelines (handler/scope disparu) sont désactivées
`status=orphaned`. Le déclenchement est audité une seule fois par le scheduler
(`jobs.run.manual` ; les runs planifiés réussis répétés ne sont pas audités,
seuls les échecs et transitions de statut le sont). Le portail
expose le même état dans **Plateforme → Services MiniCloud → Jobs récurrents**
avec un bouton **Lancer**. Les comptes des services partagés sont projetés de
façon asynchrone par le job `directory-sync-shared` avec isolation des échecs
par tenant/service (voir [Services partagés](operations/shared-services.md)).
Le handler `job-history-cleanup` purge périodiquement les runs terminés anciens.

`minicloudctl platform dbstudio` pilote le service **MiniCloud Database Studio**
déployé par MiniCloud (`dbstudio/studio` + `sql/postgresql` de gouvernance dans
le HCL homelab) : `status` (gouvernance, heartbeat, canari), `connections`
(bases visibles par l'utilisateur courant, sans secret), `config get|set`
(URL/schéma/clé publique de scellement, jamais de secret), `client-secret`
(rotation du secret OIDC affiché une fois) et `resync` (publication immédiate
des connexions/grants). Seuls PostgreSQL et MariaDB sont des bases client ;
TiDB reste réservé à la base de travail externe du control plane
(`--database tidb-external`). Voir
[MiniCloud Database Studio](operations/libredb-studio.md).

## 4. API REST

Toutes les opérations passent par `/api/v1` (identité OIDC sous
`/identity/{tenantUid}/v1`).

- Découverte API : `GET /api/v1/openapi.json` (ou `GET /api/v1/openapi.yaml`)
- Documentation interactive Swagger UI auto-hébergée : `GET /api/docs` (sélecteur de version `v1` unique, sans CDN externe, CSP stricte)
- Santé : `GET /healthz`
- Authentification service principal :
  `POST /api/v1/auth/token` avec `clientId`/`clientSecret`
- Setup initial unique : `POST /api/v1/setup` (token, tenant, adminSubject,
  adminEmail)
- Identité OIDC : découverte
  `/identity/{tenantUid}/v1/.well-known/openid-configuration`, autorisation,
  token (code + PKCE, refresh rotatif, client credentials), userinfo, revoke,
  introspect, jwks.

Exemple :

```bash
TOKEN=$(curl -sS -X POST http://127.0.0.1:8443/api/v1/auth/token \
  -H 'Content-Type: application/json' \
  -d '{"clientId":"<clientId>","clientSecret":"<clientSecret>"}' | jq -r .access_token)
curl -sS -H "Authorization: Bearer $TOKEN" \
  http://127.0.0.1:8443/api/v1/tenants/acme/resources
```

Une ressource publique (`spec.exposure: "public"`, `spec.host`) expose dans
`GET /api/v1/tenants/{tenantUid}/architecture` un endpoint `https://<spec.host>/...`
utilisé par le portail et l'ingress.

## 5. Provider OpenTofu

Le provider `minicloud/minicloud` est installé via
`minicloudctl system provider install` puis déclaré avec un endpoint API explicite
ou un bloc `host` qui découvre automatiquement les credentials écrits par
`minicloud_host_setup` :

```hcl
terraform {
  required_version = ">= 1.6.0"
  required_providers {
    minicloudctl = {
      source  = "minicloud/minicloud"
      version = ">= 0.1.0"
    }
  }
}

provider "minicloud" {
  tenant = "homelab"
  host {
    transport        = "local" # ou "ssh"
    address          = var.host_address
    user             = var.host_user
    private_key_file = var.host_private_key_file
    known_hosts_file = var.host_known_hosts_file
    prefix           = "/opt/minicloud"
    state_dir        = "/var/lib/minicloud"
    systemd_dir      = "/etc/systemd/system"
  }
  # Alternative explicite : endpoint/token ou endpoint/client_id/client_secret
}
```

- `host.transport = "local"` ou `"ssh"` exige un accès root-capable ; aucun
  `sudo` implicite n'est ajouté par le provider. En SSH, `known_hosts_file`
  impose la vérification stricte de l'empreinte.
- `minicloud_host_setup` écrit `provider-credentials.json` (`0600`) dans
  `state_dir` ; le provider le lit automatiquement et n'exige aucune copie
  manuelle de secret. `endpoint`/`token`/`client_id`/`client_secret`
  restent disponibles pour un usage API explicite.
- Options hôte mutables : `listen`, `public_url`, `systemd`, `dns_listen`,
  `ingress_http`, `ingress_https`, `acme_email`, `public_ip`,
  `internal_domain`, `public_ip_resolvers`, `ddns_interval_seconds`,
  `ovh_dynhost_*`, `ovh_api_*`, `dns_providers_file`, `tls_cert_file`/`tls_key_file`, `service_state` (réconciliation
  transactionnelle avec rollback). `prefix`, `state_dir`, `database_mode`,
  `database_dsn_file` sont `ForceNew`. Avec
  `systemd = false`, `service_state = "running"` est refusé.
- Destruction des sauvegardes hôte : les artefacts restent conservés par
  défaut ; `remove_on_destroy` (`minicloud_host_backup_repo`) et
  `delete_on_destroy` (`minicloud_host_backup_snapshot`) sont des opt-in
  explicites.

### Catalogue des ressources et sources de données

| Objet | Usage | Import |
| --- | --- | --- |
| `data.minicloud_tenant` | Résout le tenant courant par nom ou UID | — |
| `data.minicloud_resource` | Lit une ressource par coordonnées ou UID | — |
| `data.minicloud_resource_secret` | Révèle un secret nommé (`value` sensible) | — |
| `data.minicloud_catalog` | Liste les types du catalogue | — |
| `minicloud_subscription` | Souscription du tenant | nom ou UID |
| `minicloud_project` | Projet et souscription optionnelle | nom ou UID |
| `minicloud_resource_group` | Groupe de ressources d'un projet | projet/groupe ou UID |
| `minicloud_resource` | Ressource générique (`spec` JSON validée) | coordonnées ou UID |
| `minicloud_resource_lock` | Verrou `CanNotDelete`/`ReadOnly` groupe ou ressource | `project/group/name[/provider/type/resourceName]` |
| `minicloud_resource_identity` | Identité managée système + plusieurs identités user-assigned (`user_assigned_identities`), sidecar MSI par pod sans secret utilisateur (`principal_id`, `client_id`, `token_endpoint`) | `project/group/provider/type/name` |
| `minicloud_user_assigned_identity` | Identité managée user-assigned (`principal_id`, `client_id`, `token_endpoint`) | nom ou UID |
| `minicloud_federated_identity_credential` | Credential fédéré OIDC (`issuer`, `subject`, `audiences`) pour une identité user-assigned | `identity/name` |
| `minicloud_group` | Groupe de principals | nom ou UID |
| `minicloud_user` | Utilisateur local (`password` sensible, jamais relu) | UID |
| `minicloud_group_member` | Appartenance groupe/principal idempotente | `group/principal` |
| `minicloud_role` | Rôle RBAC personnalisé | nom |
| `minicloud_role_assignment` | Attribution RBAC | UID |
| `minicloud_service_principal` | Service principal (`client_secret` sensible) | client ID |
| `minicloud_application` | Application OIDC (Update en place, `rotation_token`, `client_secret` sensible, `client_certificate` pour `private_key_jwt`) | `client_id` |
| `minicloud_application_role` | Rôle applicatif | `client_id/role` |
| `minicloud_application_role_mapping` | Mapping groupe → rôle applicatif | `client_id/group/role` |
| `minicloud_vault_secret` | Secret KeyVault (`value` sensible, rotation) | coordonnées de la ressource |
| `minicloud_vault_set` | Coffre plateforme unifié versionné (`entries` sensible, `rotation_token` ; alias compatible) | UID |
| `minicloud_transit_key` | Clé transit versionnée (`rotation_token`, `min_encryption_version`) | nom |
| `minicloud_setting` | Réglage plateforme JSON versionné (`If-Match`, reset au destroy) | section |
| `minicloud_dns_record` | Enregistrement d'une zone DNS | `project/group/zone/name/type` |
| `minicloud_notify_channel` | Canal Notify | `project/group/resource/channel` |
| `minicloud_resource_backup` | Sauvegarde durable d'une ressource (`backup_uid`, `path`, `retain_on_destroy`) | `project/group/provider/type/name/backup_uid` |
| `minicloud_resource_restore` | Restauration one-shot (`backup_uid` ou snapshot latest) | `project/group/provider/type/name[/backup_uid]` |
| `minicloud_host_installation` | Installation/mise à jour/rollback MiniCloud sur l'hôte | non importable |
| `minicloud_host_setup` | Amorce tenant/admin/service principal et credentials `0600` | configuration `prefix`/`state_dir`/`tenant` (ID ignoré) |
| `minicloud_host_backup_repo` | Dépôt de sauvegardes hôte | non importable |
| `minicloud_host_backup_snapshot` | Snapshot à la demande | non importable |
| `minicloud_host_restore` | Restauration de snapshot hôte | non importable |

### État sensible, validation et imports

- Attributs sensibles : `password` utilisateur, `client_secret` des
  applications/service principals, `entries` des coffres,
  `value` des secrets/réglages, `private_key`/`passphrase` hôte et `client_secret`
  de `minicloud_host_setup`. Ils ne sont jamais recopiés dans les erreurs ou
  sorties non sensibles ; protégez le state OpenTofu (backend chiffré ou fichier
  `0600`) et ne le commitez jamais.
- Validation stricte : chaque `spec` de ressource est validée côté serveur
  contre le JSON Schema du catalogue (`additionalProperties: false`) à la
  création et à la mise à jour. Les ressources héritées créées avant la
  complétion des schémas restent lisibles et supprimables ; seule leur mise à
  jour avec un champ inconnu est refusée.
- Imports : `tofu import` accepte les formats indiqués dans le tableau
  ci-dessus (par exemple
  `minicloud_resource.<x> <tenant>/<project>/<group>/<provider>/<type>/<name>`
  ou un UID de ressource ; pour `minicloud_host_setup.x`, l’ID d’import est
  ignoré : renseignez `prefix`/`state_dir`/`tenant` dans la configuration.
  Les valeurs secrètes ne sont jamais importables en clair.

### Configuration déclarative des services managés

| Service | Champs `spec` typés réconciliés |
| --- | --- |
| `sql/postgresql`, `sql/mariadb` | `image`, `version`, `exposure`, `host`, `storageGb`, `tls`, `vault`, `secrets`, `databases`, `users` (dont `passwordSecret`, privilèges) |
| `storage/s3` | `image`, `version`, `exposure`, `host`, `storageGb`, `tls`, `vault`, `secrets`, `buckets` (`name`, `versioning`) |
| `dev/git` | `image`, `version`, `exposure`, `host`, `storageGb`, `tls`, `vault`, `admin` (compte Forgejo), `oidc` (source OIDC MiniCloud) |
| `storage/drive` | `image`, `version`, `exposure`, `host`, `storageGb`, `tls`, `vault`, `drive`, `admin`, `oidc`, `editors` (`eurooffice` : `externalServer`, `secretSecret`, `verifySSL` ; `drawio` : `externalServer`) |
| `office/eurooffice` | `image`, `version`, `exposure`, `host`, `storageGb`, `tls`, `vault`, `secrets` (secret JWT injecté via `env = "JWT_SECRET"` ; Euro-Office Document Server 9.3.1) |
| `messaging/broker`, `messaging/eventbroker` | `image`, `version`, `exposure`, `host`, `storageGb`, `tls`, `vault`, `users`, `clients`, `addresses`, `queues`, `topics` |
| `network/vpn` | `image`, `version`, `exposure`, `host`, `storageGb`, `tls`, `server`, `peers` (clés générées exposées via secrets) |
| `web/static`, `compute/container-app` | `image` épinglée ou `release` (`forge`, `repository`, `asset`, `track`), `port`, `command`, `args`, `env`, `workingDir`, `user`, `probes` (readiness/liveness/startup), `serviceConnectors`, `imagePullSecret`, `version`, `exposure`, `host`, `storageGb`, `tls`, `files` (chemins relatifs → contenu), `vault`, `secrets` |
| `pipelines/agent` | `git` (référence `dev/git` du projet), `labels`, `capacity`, `description`, `image` optionnelle épinglée ; actions `restart` |
| plateforme | services `registry` / `pipelines` (`platform service list\|status`), réglages `settings get\|set registry\|pipelines` |

Les références KeyVault (`vault` + `*Secret`) ne contiennent jamais de valeur en
clair dans les specs ; les valeurs sont résolues côté serveur/provider et la
rotation d'un secret KeyVault réconcilie les services dépendants. Les opérations
d'administration internes utilisent un `Exec` runtime à argv typé (sans shell
utilisateur), et les suppressions d'entrées retirées du HCL nettoient uniquement
les objets gérés par la ressource. Les sauvegardes de ressources sont
supprimées avec l'artefact par défaut (`retain_on_destroy = false`) ; mettez
`retain_on_destroy = true` pour les conserver.

MFA utilisateur :

```bash
minicloudctl identity mfa status
minicloudctl identity mfa setup
minicloudctl identity mfa confirm <code>
minicloudctl identity mfa recovery regenerate --code <code>
minicloudctl identity mfa disable --password-stdin
```

Le secret TOTP et les codes de récupération n'expirent pas ; les codes de
récupération sont à usage unique. Le portail affiche un QR code `otpauth://`
lors de la configuration TOTP et affiche les codes de secours à usage unique
juste après l'activation ou leur régénération. Un administrateur peut
réinitialiser la MFA d'un utilisateur avec
`minicloudctl identity mfa reset <uid> --yes`, ce qui invalide ses sessions
web.

Sauvegardes locales : en plus des archives age ponctuelles
(`minicloudctl system backup|restore`), le dépôt content-addressed
`minicloudctl system backup-repo init|snapshot|list|restore|check|prune` stocke
les chunks dédupliqués, vérifiables et chiffrés (détails dans
[Administration](administration.md#dépôt-de-sauvegardes-content-addressed-natif)).

Stockage virtuel et configuration chiffrée :

```bash
minicloudctl storage init --volume /tmp/virtual-volume --passphrase-file /run/secrets/storage-pass
minicloudctl storage sync --volume /tmp/virtual-volume --source ./config --path /etc --passphrase-file /run/secrets/storage-pass
minicloudctl storage list --volume /tmp/virtual-volume --passphrase-file /run/secrets/storage-pass --json
minicloudctl storage export --volume /tmp/virtual-volume --path /etc --output /tmp/export --passphrase-file /run/secrets/storage-pass

minicloudctl config encrypt --file config.json --output config.enc.json --passphrase-file /run/secrets/config-pass
minicloudctl config decrypt --file config.enc.json --output config.dec.json --passphrase-file /run/secrets/config-pass
minicloudctl config rotate --file config.enc.json --output config.rot.json --passphrase-file /run/secrets/config-pass --new-passphrase-file /run/secrets/config-pass-new
```

Le chiffrement de configuration conserve les clés JSON/dotenv/YAML et remplace
les valeurs par des marqueurs `ENC[MC1,...]` liés à leur chemin (version 2 :
chemins YAML hiérarchiques/indexés et clés dotenv avec occurrence ; primitive
Tink AEAD, format wire inchangé) ; le stockage virtuel chiffre chunks et index
et permet sync/export/check/gc/rotation de mot de passe (détails dans
[Administration](administration.md#stockage-virtuel-chiffré)).

Migration progressive des lignes de secrets legacy vers Tink :

```bash
minicloudctl security migrate-crypto --state-dir /var/lib/minicloud --dry-run --json
minicloudctl security migrate-crypto --state-dir /var/lib/minicloud --apply [--resume]
```

Le secret KeyVault n'est jamais relu en clair par le provider : seule la valeur
portée par le state Terraform est sensible. Protégez le state (backend
chiffré ou fichier `0600`), ne l'exposez pas dans les logs et faites tourner les
secrets via le CLI/API. Les sorties sensibles doivent rester marquées
`sensitive = true`.

Le projet complet d'exemple est dans [`examples/homelab/`](../examples/homelab/README.md) et
son guide pas-à-pas dans [Exemple homelab](examples/homelab.md).
