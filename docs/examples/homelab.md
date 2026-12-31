# Implémentation du homelab dans MiniCloud

L'exemple homelab est un projet **OpenTofu séparé en deux couches** dans
[`examples/homelab/`](../../examples/homelab/README.md) :

1. [`bootstrap/`](../../examples/homelab/bootstrap/README.md) installe MiniCloud
   sur l'hôte et amorce le tenant, l'administrateur et le service principal du
   provider ;
2. [`platform/`](../../examples/homelab/platform/README.md) déclare toute
   l'infrastructure du tenant via l'API MiniCloud, en découvrant automatiquement
   les credentials écrits par `bootstrap/`.

Le projet ne dépend pas de l'ancienne plateforme legacy, qui n'est plus
maintenue et ne dispose plus de branche ni de tag dédiés. Toute la
configuration initiale applicative est déclarée en HCL : aucune étape manuelle
n'est nécessaire après les `tofu apply`.

## 1. Ce que déploient les deux couches

### `bootstrap/`

| Objet | Usage |
| --- | --- |
| `minicloud_host_installation` | Installe la release officielle, gère le service systemd et le cycle de vie transactionnel (update/rollback, options d'écoute/ingress/ACME) |
| `minicloud_host_setup` | Échange le token d'amorçage, crée le tenant et le service principal owner, écrit `provider-credentials.json` (`0600`) |

Sorties : `api_endpoint`, `tenant`, `tenant_uid`, `owner_principal_uid`,
`client_id`, `client_secret` (sensible), `credentials_file`,
`public_hostnames`.

### `platform/`

| Domaine | Ressources OpenTofu |
| --- | --- |
| Organisation | `minicloud_subscription`, `minicloud_project`, `minicloud_resource_group.{data,apps}` |
| Identité | `minicloud_user.admin`, `minicloud_group.{admins,users,chat_users,meet_users,drive_users,git_users,notify_users,vpn_users,dbstudio_users,broker_users}`, `minicloud_group_member`, `minicloud_role`, `minicloud_role_assignment`, `minicloud_application.{forgejo,drive}` (`required_permission`), `minicloud_application_role`, `minicloud_application_role_mapping` |
| Secrets | `minicloud_resource.keyvault`, `minicloud_vault_secret` (admin Forgejo/Drive, OIDC, SQL, Messaging) |
| Données | `minicloud_resource.sql` (`databases`/`users`), `minicloud_resource.s3` (`buckets`), zone DNS + `minicloud_dns_record.{cloud,git,drive,mqtt,broker,portal,vpn,root}` |
| Applications | `minicloud_resource.forgejo` (admin + OIDC), `minicloud_resource.drive` (drive/admin/OIDC), `minicloud_resource.notify` + `minicloud_notify_channel`, `minicloud_resource.broker` (users/clients/addresses/queues/topics, MQTT sur `mqtt.<domain>`, console Artemis sur `broker.<domain>`), `minicloud_resource.vpn` (serveur + peers), `minicloud_resource.web` (fichiers statiques), `minicloud_resource.portal` (Container App + fichiers embarqués) |
| Exploitation | `minicloud_resource_backup.sql`, `minicloud_setting.{autonomy,backup,quotas}` |

Les images et versions sont paramétrées par variables (`sql_image`,
`git_version`, `vpn_image`, etc.). Les specs ne contiennent que des références
KeyVault (`vault` + `*Secret`), jamais de valeur secrète en clair.

## 2. Prérequis réels

- Hôte Linux root-capable avec systemd et Podman (le provider n'ajoute aucun
  `sudo` implicite) ;
- accès `local` ou `ssh` fiable, avec vérification d'empreinte via
  `known_hosts_file` en SSH ;
- MiniCloud et le provider OpenTofu installés (voir
  [Administration](../administration.md)) :

```bash
/opt/minicloud/current/bin/minicloudctl system provider install \
  --tfrc ~/.config/opentofu/minicloud.tfrc
export TF_CLI_CONFIG_FILE=~/.config/opentofu/minicloud.tfrc
```

- `tofu` dans le `PATH` ; Node n'est pas requis pour déployer le homelab ;
- pour l'ingress TLS public : domaine et IP publique joignables pour ACME
  (sinon certificat statique ou terminateur TLS local).

## 3. Configurer le provider vers l'hôte

Les deux couches utilisent le bloc `host` du provider :

```hcl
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
}
```

Les attributs `prefix`, `state_dir`, `database_mode`, `database_dsn_file` sont immuables (`ForceNew`). Les options d'écoute, TLS,
ingress, ACME, `public_ip`, `systemd` et `service_state` sont modifiables avec
redémarrage transactionnel et rollback ; `systemd = false` refuse
`service_state = "running"`.

## 4. Déployer la couche bootstrap

```bash
cd examples/homelab/bootstrap
cp terraform.tfvars.example terraform.tfvars
# adapter transport, URL publique, domaine, options hôte ; ne pas commiter de secret
tofu init
tofu fmt -check
tofu validate
tofu plan
tofu apply
```

`minicloud_host_setup` écrit `provider-credentials.json` en mode `0600` dans
`state_dir`. La couche platform lit ce fichier automatiquement via le bloc
`host` : aucune copie manuelle de secret n'est requise. Les sorties utiles :

```bash
tofu output api_endpoint
tofu output tenant_uid
tofu output credentials_file
tofu output public_hostnames
```

Pour un hôte SSH, renseignez `host_transport = "ssh"`, `host_address`,
`host_user`, `host_private_key_file` et `host_known_hosts_file`.

## 5. Déployer la couche platform

```bash
cd ../platform
cp terraform.tfvars.example terraform.tfvars
# renseigner les variables sensibles via TF_VAR_* (ou localement, sans commit)
tofu init
tofu fmt -check
tofu validate
tofu plan
tofu apply
```

Le provider découvre les credentials du tenant depuis `provider-credentials.json`
(via le même bloc `host`) ou utilise les variables explicites `api_endpoint`,
`api_token`, `api_client_id`, `api_client_secret`. Les valeurs secrètes doivent
rester marquées `sensitive = true` et le state OpenTofu doit être protégé
(fichier `0600` ou backend chiffré).

Vérifications post-déploiement :

```bash
tofu output public_hostnames
tofu output keyvault_name
tofu output backup_uid
curl -fsS http://127.0.0.1:8443/healthz
```

Dans le portail MiniCloud :

- `/organization/projects` : projet `homelab` et groupes `data`/`apps` ;
- `/resources` : SQL, S3, KeyVault, DNS, Git, Drive, Notify, Messaging, VPN,
  Web et Container App ;
- `/resources/architecture` : dépendances et endpoints publics ;
- `/identity/users`, `/identity/groups`, `/identity/applications` :
  utilisateur `admin`, groupes, rôles, application `forgejo` et mapping ;
- `/vault` : écran unifié **Coffres & clés** listant tous les KeyVaults
  (plateforme, ressources et internes) ; les 7 secrets déclarés dans la
  ressource `security/keyvault` `secrets` y figurent et sont aussi visibles dans
  la fiche ressource → onglet **Coffres & clés**, jamais réaffichés en clair ;
- `/platform/messaging-dns` : surfaces de management HTTP messagerie/DNS et
  leurs limites ;
- `/platform/settings` : sections `autonomy`, `backup`, `quotas` versionnées.

Tout le provisionnement initial (comptes Forgejo admin/OIDC, bases et comptes
SQL, buckets S3, enregistrements DNS, canal Notify, comptes, files (queues) et topics
Messaging, peers VPN, fichiers Web/Container App, sauvegarde SQL) est réconcilié
par le provider à partir du HCL ; aucune commande manuelle de configuration
applicative n'est nécessaire.

### 5.1 Services utilisés et non utilisés par le homelab

Le catalogue MiniCloud public expose **16 types de ressources** (14 contrats de
service) ; le homelab en déclare **13 blocs `minicloud_resource`** dans
`examples/homelab/platform/main.tf`, dont un via l'alias legacy masqué
`storage/s3`, et deux pour MiniCloud Database Studio (`dbstudio-db` en
`sql/postgresql` + `dbstudio` en `dbstudio/studio`). Inventaire exhaustif et
justifications :
[`docs/reference/services-homelab-inventory.md`](../reference/services-homelab-inventory.md).

| Catégorie | Identifiants |
| --- | --- |
| Utilisés par le homelab (12) | `security/keyvault`, `sql/postgresql`, `dbstudio/studio`, `storage/s3` *(alias legacy masqué, contrat `s3@2025.1`)*, `network/dns-zone`, `dev/git`, `storage/drive`, `notify/notify`, `messaging/broker`, `network/vpn`, `web/static`, `compute/container-app` |
| Types publics disponibles **non utilisés** (5) | `sql/mariadb`, `cache/valkey`, `cache/memcached`, `storage/object`, `office/eurooffice` |
| Alias masqués disponibles non utilisés (7) | `sql/mysql`, `db/postgresql`, `db/redis`, `messaging/artemis`, `messaging/eventbroker`, `messaging/mqtt`, `notify/gotify` |
| Services partagés plateforme (hors souscription) | `chat` (`shared/chat/use`), `meet` (`shared/meet/create`), `drive` (`shared/drive/use`), `vpn` (`shared/vpn/connect`) — **aucun n'est déclaré par le HCL** |
| Surfaces hors catalogue | coffres/clés unifiés (alias compatibilité `minicloud_vault_set`), transit keys (`minicloud_transit_key`), gateways, management HTTP messagerie/DNS — non déclarés par le HCL |

Précisions importantes :

- le homelab utilise `storage/s3` (alias legacy) et non le type public
  `storage/object` ; le portail affiche donc le type brut `storage/s3` ;
- `storage/drive` et `network/vpn` du projet `homelab` sont des ressources
  dédiées de souscription, à distinguer des services partagés `drive` et `vpn`
  de `/platform/services` ;
- `/vault` (**Coffres & clés**) affiche désormais tous les KeyVaults dans un
  dépôt unifié : les coffres plateforme (ex-vault sets), les ressources
  `security/keyvault` et les coffres internes ; les 7 secrets
  `minicloud_vault_secret` du KeyVault `secrets` sont portés par la ressource
  `security/keyvault` et visibles via `/vault` ou l'onglet **Coffres & clés**
  de la fiche ressource ; `/vault/sets` reste un alias compatible ;
- MiniCloud Database Studio est déployé comme service managé (`dbstudio/studio`
  + `dbstudio-db` de gouvernance) ; le provider crée rôles/schéma `bridge`,
  clé `lsb1` et client OIDC sans configuration manuelle ;
- la ressource `dev/git` (Forgejo) applique le mode privé par défaut et migre
  les dépôts/organisations/utilisateurs existants en privé à chaque `Apply`
  (`gitPrivacyReport` en compteurs) ;
- la zone DNS déclare exactement `git`, `drive`, `mqtt`, `broker`, `vpn`,
  `db.<tenantUid>`, `cloud`, `portal`, `@` (9 enregistrements, pas
  d'enregistrement `www` ni ancien hôte `files`) ; `mqtt.<domain>` porte le
  MQTT TLS/WSS et `broker.<domain>` la console Message Broker (`consoleHost`
  distinct du host MQTT).

### 5.2 Captures réelles du homelab

Captures réalisées depuis le portail réellement servi par `minicloudd` sur un tenant
de démonstration `homelab` (souscription `default`, projet `homelab`, groupes
`data`/`apps`) reproduisant les ressources du HCL, complété par des données de
démonstration pour les services partagés, les coffres & clés et une identité
managée. Les valeurs sensibles sont des valeurs factices. Guide visuel complet :
[`docs/guide-produit-homelab.md`](../guide-produit-homelab.md).

| Écran | Capture |
| --- | --- |
| Vue d'ensemble | [`screenshots/minicloud-overview.png`](../screenshots/minicloud-overview.png) |
| Explorateur des ressources (capture de démonstration antérieure aux deux ressources DB Studio ; 13 blocs déclarés par le HCL) | [`screenshots/minicloud-resources.png`](../screenshots/minicloud-resources.png) |
| Projet `homelab` | [`screenshots/minicloud-project-homelab.png`](../screenshots/minicloud-project-homelab.png) |
| Architecture plan logique | [`screenshots/minicloud-architecture.png`](../screenshots/minicloud-architecture.png) |
| Architecture vue cloud | [`screenshots/minicloud-architecture-cloud.png`](../screenshots/minicloud-architecture-cloud.png) |
| Fiche SQL PostgreSQL | [`screenshots/minicloud-resource-sql.png`](../screenshots/minicloud-resource-sql.png) |
| Fiche KeyVault | [`screenshots/minicloud-resource-keyvault.png`](../screenshots/minicloud-resource-keyvault.png) |
| Identité managée du Container App | [`screenshots/minicloud-resource-identity.png`](../screenshots/minicloud-resource-identity.png) |
| Organisation / identité | [`screenshots/minicloud-organization.png`](../screenshots/minicloud-organization.png), [`screenshots/minicloud-identity-users.png`](../screenshots/minicloud-identity-users.png) |
| Réglages `autonomy` et `quotas` | [`screenshots/minicloud-settings-autonomy.png`](../screenshots/minicloud-settings-autonomy.png), [`screenshots/minicloud-settings-quotas.png`](../screenshots/minicloud-settings-quotas.png) |
| Services communs | [`screenshots/minicloud-platform-services.png`](../screenshots/minicloud-platform-services.png) |
| Messagerie & DNS | [`screenshots/minicloud-platform-messaging-dns.png`](../screenshots/minicloud-platform-messaging-dns.png) |
| Catalogue des services non utilisés | [`screenshots/minicloud-catalog-sql-mariadb.png`](../screenshots/minicloud-catalog-sql-mariadb.png), [`screenshots/minicloud-catalog-cache-valkey.png`](../screenshots/minicloud-catalog-cache-valkey.png), [`screenshots/minicloud-catalog-cache-memcached.png`](../screenshots/minicloud-catalog-cache-memcached.png), [`screenshots/minicloud-catalog-storage-object.png`](../screenshots/minicloud-catalog-storage-object.png) |

## 6. Mise à jour, sauvegardes et rollback

```bash
# Mise à jour de l'infrastructure tenant
cd examples/homelab/platform
tofu plan
tofu apply

# Mise à jour/rollback de l'hôte via la couche bootstrap
cd ../bootstrap
tofu plan
tofu apply
sudo /opt/minicloud/current/bin/minicloudctl system rollback --restore-state --yes
```

- **Mutabilité** : modifier une option hôte mutable déclenche un
  redémarrage transactionnel avec rollback en cas d'échec ; changer un attribut
  `ForceNew` recrée la ressource concernée.
- **Validation stricte** : les `spec` sont validées par JSON Schema du catalogue
  en création/mise à jour ; les ressources héritées restent lisibles et
  supprimables.
- **Sauvegardes de ressources** : `minicloud_resource_backup` crée un objet
  durable (`backup_uid`, `path`, `size_bytes`, `created_at`) et le détruit avec
  son artefact par défaut ; `retain_on_destroy = true` le conserve.
  `minicloud_resource_restore` réapplique une sauvegarde par `backup_uid` (ou le
  snapshot latest) et sa destruction est sans effet.
- **Sauvegardes hôte** : `minicloudctl system backup` /
  `minicloudctl system backup-repo init|snapshot|check|restore|prune` restent
  disponibles ; les ressources `minicloud_host_backup_repo`,
  `minicloud_host_backup_snapshot` et `minicloud_host_restore` sont déclarés
  dans la couche bootstrap lorsque `enable_host_backups = true` avec
  `backup_passphrase`/`backup_passphrase_file` (restauration one-shot via
  `host_restore_snapshot_id`). Les artefacts sont conservés à la destruction sauf
  `remove_on_destroy`/`delete_on_destroy` explicites.
- **Réglages** : modifier les blocs `minicloud_setting` planifie une mise à jour
  optimiste (`If-Match`) ; la destruction réinitialise la section aux défauts.

## 7. Adoption et imports

- Pour adopter une ressource existante :
  `tofu import minicloud_resource.<x> <tenant>/<project>/<group>/<provider>/<type>/<name>`
  (ou un UID de ressource).
- Autres formats : `minicloud_application.x <client_id>`,
  `minicloud_application_role.x <client_id>/<role>`,
  `minicloud_application_role_mapping.x <client_id>/<group>/<role>`,
  `minicloud_dns_record.x <project>/<group>/<zone>/<name>/<type>`,
  `minicloud_notify_channel.x <project>/<group>/<resource>/<channel>`,
  `minicloud_resource_backup.x <project>/<group>/<provider>/<type>/<name>/<backup_uid>`,
  `minicloud_setting.x <section>`. Pour `minicloud_host_setup.x`, l’ID d’import est ignoré : configurez `prefix`, `state_dir` et `tenant` (ou les paramètres du provider) puis importez.
- Les valeurs secrètes ne sont jamais importables en clair : conservez-les dans
  KeyVault et référencez-les dans les specs.

## 8. Suppression

```bash
cd examples/homelab/platform
tofu plan -destroy
tofu destroy

cd ../bootstrap
tofu destroy
```

La destruction de `platform/` supprime les ressources déclarées, l'application
OIDC, les rôles/mappings, les secrets KeyVault, les sauvegardes de ressources
(sauf `retain_on_destroy = true`) et réinitialise les sections de réglages. La
destruction de `bootstrap/` retire le service et l'installation ; les artefacts
de sauvegardes hôte restent conservés par défaut, et
`remove_state_on_destroy = true` supprime explicitement le répertoire d'état.

## 9. Limites réelles

- ACME nécessite une exposition publique réelle (ports 80/443, domaine
  joignable) ; en homelab fermé, utilisez un certificat statique ou un
  terminateur TLS local.
- Le runtime `local-systemd-podman` est mono-nœud (pas de multi-réplicas ni de
  rolling update Kubernetes). Le mode k3s n'est pas supporté ; il fait l'objet
  d'un [brouillon exploratoire](../drafts/k3s-multinode.md).
- Le state OpenTofu contient les attributs sensibles (`password`,
  `client_secret`, `entries`, `value` des secrets) : protégez-le
  (`0600` ou backend chiffré) et ne le commitez jamais.
- Les images/versions par défaut sont paramétrables via `variables.tf` ;
  adaptez-les à votre plateforme avant production.
- L'ancienne plateforme racine n'est ni utilisée ni supprimée par ce projet.
