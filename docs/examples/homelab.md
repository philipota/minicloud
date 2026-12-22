# Implémentation du homelab dans MiniCloud

L'exemple homelab est un projet **OpenTofu séparé** dans [`examples/homelab/`](../../examples/homelab/README.md).
Il est indépendant de l'ancienne plateforme legacy archivée : identité, groupes,
rôles, attributions, applications OIDC et secrets sont fournis par MiniCloud.
Aucun code Java/Node/Python n'est déployé par ce projet.

## 1. Ce que le projet déploie

| Domaine | Ressource OpenTofu | Détails |
| --- | --- | --- |
| Organisation | `minicloud_project.homelab`, `minicloud_resource_group.{data,apps}` | Projet homelab et groupes de ressources |
| Données | `minicloud_resource.{sql,s3,keyvault,dns}` | PostgreSQL, S3, KeyVault, zone DNS interne (`spec.domain`) |
| Applications/services | `minicloud_resource.{forgejo,drive,notify,broker,vpn,web}` | Git, Drive, Notify natif, EventBroker/MQTT, VPN, site Web statique |
| Identité | `minicloud_group.{admins,users}`, `minicloud_role.homelab_reader`, `minicloud_role_assignment.*` | Groupes, rôle personnalisé `homelab-reader`, attributions RBAC |
| Application OIDC exemple | `minicloud_application.forgejo`, `minicloud_application_role.forgejo_admin`, `minicloud_application_role_mapping.admins_forgejo_admin` | Forgejo comme client OIDC confidentiel et mapping groupe `admins` → rôle `admin` |
| Secrets | `minicloud_vault_secret.forgejo_client_secret` + coffre natif `/vault` | Secret client Forgejo injecté via variable/secret généré ; identifiants utilisateur dans le coffre natif MiniCloud |

Les hôtes publics (`git.<domain>`, `files.<domain>`, `vpn.<domain>`, domaine
racine) sont déclarés via `spec.host` et
`spec.exposure: "public"`. `cloudd` les publie automatiquement dans son DNS
autoritaire (si `--public-ip` et une zone gérée sont configurés) et dans son
ingress TLS/ACME.

## 2. Prérequis

- MiniCloud installé (voir [Administration](../administration.md)) avec au minimum
  l'API, un tenant et un service principal `owner`.
- Provider OpenTofu installé :

```bash
/opt/minicloud/current/bin/minicloud system provider install --tfrc ~/.config/opentofu/minicloud.tfrc
export TF_CLI_CONFIG_FILE=~/.config/opentofu/minicloud.tfrc
```

- OpenTofu (`tofu`) dans le `PATH` (ou Terraform compatible avec le provider).
- Node n'est pas nécessaire pour déployer le homelab ; seul `tofu` est requis.

## 3. Initialiser MiniCloud et le service principal

Lors du premier `minicloud system install`, notez le `setupToken` affiché puis
échangez-le :

```bash
curl -sS -X POST http://127.0.0.1:8443/api/v1/setup \
  -H 'Content-Type: application/json' \
  -d '{
    "token": "<setupToken>",
    "tenant": "acme",
    "adminSubject": "admin",
    "adminEmail": "admin@example.test"
  }' | tee /tmp/minicloud-setup.json
```

La réponse contient le tenant, l'utilisateur `owner` et un service principal
`bootstrap-admin` `owner` :

```json
{
  "tenant": {"uid": "...", "name": "acme"},
  "ownerPrincipalUid": "...",
  "servicePrincipal": {
    "clientId": "...",
    "clientSecret": "...",
    "role": "owner"
  }
}
```

Conservez `clientId`/`clientSecret` uniquement dans un fichier `0600` ou un
gestionnaire de secrets, puis supprimez `/tmp/minicloud-setup.json`. Pour
limiter les risques, préférez passer le secret par variable d'environnement :

```bash
export TF_VAR_minicloud_client_id="<clientId>"
export TF_VAR_minicloud_client_secret="<clientSecret>"
export TF_VAR_domain="home.lab"
```

## 4. Déployer

```bash
cd examples/homelab
cp terraform.tfvars.example terraform.tfvars
# Renseigner les valeurs non secrètes (ou utiliser TF_VAR_* pour tout).
chmod 600 terraform.tfvars

tofu init
tofu fmt -check
tofu validate
tofu plan
tofu apply
```

Vérifications post-déploiement :

```bash
tofu output public_hostnames
tofu output keyvault_name
curl -fsS http://127.0.0.1:8443/healthz
```

Dans le portail MiniCloud :

- `/organization/projects` : projet `homelab` et groupes `data`/`apps` ;
- `/resources` : ressources SQL/S3/KeyVault/DNS/Git/Drive/Notify/Broker/VPN/Web ;
- `/vault` : coffre de secrets natif MiniCloud (secret sets, révélation, rotation, historique) ;
- `/identity/users`, `/identity/groups`, `/identity/applications` : groupes
  `admins`/`users`, application `forgejo`, rôle `admin` et mapping groupe → rôle ;
- `/resources/architecture` : endpoints publics calculés depuis `spec.host` et
  dépendances Container App → KeyVault.

## 5. Exploitation

### Mettre à jour l'infrastructure

Modifier `examples/homelab/main.tf` ou les variables, puis :

```bash
cd examples/homelab
tofu plan
tofu apply
```

Le provider gère les cycles de vie :

- `minicloud_vault_secret` : création via `put-secret`, mise à jour de la
  valeur via `rotate-secret`, suppression via `delete-secret` (idempotente si le
  secret est déjà absent) ; la valeur n'est jamais relue en clair ;
- `minicloud_application` : création/suppression et lecture (import possible) ;
  la rotation du secret se fait via `minicloud identity application
  rotate-secret <clientId>` (puis mise à jour du secret KeyVault associé) ;
- rôles applicatifs et mappings : création/suppression idempotentes.

### Accéder aux applications

- **Git/Forgejo** : configurer l'authentification OAuth/OIDC avec l'issuer
  `https://<publicUrl>/identity/acme/v1`, le `client_id` et le secret stocké
  dans KeyVault ; le callback déclaré est
  `https://git.<domain>/user/oauth2/minicloud/callback`.
- **Coffre natif** : ouvrir `/vault` dans le portail ou utiliser
  `minicloud vault list|create|reveal|rotate|history` ; les valeurs sont
  chiffrées AES-256-GCM avec AAD liée au tenant, au coffre et à la version de
  clé. La rotation de clé (`minicloud vault rotate`) rechiffre le coffre tout en
  conservant l'historique.
- **Transit chiffré** : `minicloud transit keys create|list|get|rotate|delete`
  et `encrypt|decrypt|rewrap` pour des clés applicatives versionnées
  (AES-GCM/ChaCha20, clés dérivées par contexte, convergent, rotation et
  rewrap) avec RBAC et audit dédiés.
- **Enveloppe post-quantique** : `minicloud pq keygen|seal|open|inspect|sign|verify`
  pour chiffrer des fichiers vers plusieurs destinataires hybrides
  X25519 + ML-KEM-768 et signer/vérifier en ML-DSA-65, avec padding par blocs.
- **DNS/ingress** : les hôtes publics passent par l'ingress MiniCloud. En
  environnement local, configurez le DNS client ou `/etc/hosts` vers l'adresse
  de l'ingress, ou activez `--dns-listen`/`--public-ip` et pointez le
  résolveur vers MiniCloud.

### Sauvegardes et rollback

- `/opt/minicloud/current/bin/minicloud system backup` sauvegarde l'état complet (ressources, secrets
  chiffrés, identité, applications) en archive age ; `minicloud system
  backup-repo init|snapshot|check|restore|prune` fournit un dépôt natif
  content-addressed avec déduplication et rétention (voir
  [Administration](../administration.md#dépôt-de-sauvegardes-content-addressed-natif)).
- `/opt/minicloud/current/bin/minicloud system update` prend un snapshot cohérent (SQLite ou export logique selon la base) avant toute mise à jour et
  revient automatiquement en arrière si le healthcheck échoue.
- `sudo /opt/minicloud/current/bin/minicloud system rollback --restore-state --yes` restaure binaire et état.
- `minicloud storage` fournit un volume virtuel chiffré pour les fichiers de
  configuration/données sensibles ; `minicloud config encrypt|decrypt|rotate`
  chiffre les champs des configurations versionnées (voir
  [Administration](../administration.md#stockage-virtuel-chiffré)).

## 6. Mise à jour, adoption et migration

- Ce projet est **greenfield** : il ne migre pas automatiquement l'ancienne
  plateforme Podman/Quadlet, archivée hors `main` sur la branche
  `legacy/arp-homelab-platform` et le tag `legacy-archive-2026-12`.
- Pour adopter une ressource MiniCloud existante, utilisez `tofu import` avec
  l'adresse de la ressource (voir la documentation du provider et
  `tofu state list`), puis alignez la configuration HCL avant `tofu plan`.
- Les secrets KeyVault et secrets clients ne sont pas importables en clair :
  après import d'une application, renseignez le secret côté mini-cloud et
  stockez-le dans KeyVault plutôt que dans le state.

## 7. Suppression

```bash
cd examples/homelab
tofu plan -destroy
tofu destroy
```

`tofu destroy` supprime les ressources déclarées, l'application OIDC, les
rôles/mappings et les secrets KeyVault gérés par le provider. Les données hors
state, les sauvegardes age et les répertoires d'état MiniCloud ne sont pas
supprimés par `tofu destroy`. Pour retirer complètement une installation
MiniCloud, sauvegardez d'abord puis supprimez explicitement le préfixe et le
répertoire d'état selon votre procédure d'exploitation.

## 8. Limites

- Le homelab suppose un hôte Linux avec systemd et Podman (sans Quadlet) pour
  les Container Apps et les services réels ; certains backends (Forgejo, stockages) sont des contrats
  de service et nécessitent une configuration applicative initiale (comptes,
  images, sauvegardes) hors HCL.
- ACME nécessite une exposition publique réelle ; pour un homelab fermé,
  utilisez un certificat statique ou un terminateur TLS local.
- Les images et versions applicatives sont paramétrables via `variables.tf` ;
  adaptez-les à votre plateforme avant production.
- Le state OpenTofu contient les valeurs sensibles (`minicloud_vault_secret`,
  secrets clients). Protégez-le (`0600`) ou utilisez un backend de state
  chiffré ; ne le commitez jamais.
- L'ancienne plateforme racine n'est ni utilisée ni supprimée par ce projet.
