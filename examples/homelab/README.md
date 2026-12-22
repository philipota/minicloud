# Homelab MiniCloud (exemple OpenTofu)

Ce dossier est le projet **spécifique au homelab** à déployer dans MiniCloud.
Il est séparé du produit (racine du dépôt) et sert d'exemple officiel
d'utilisation du provider OpenTofu `minicloud/minicloud`.

## Ce que déploie ce projet

- MiniCloud Identity : groupes `admins`/`users`, rôle `homelab-reader`,
  attributions RBAC, application OIDC `forgejo` avec rôle applicatif et mapping
  groupe → rôle ;
- données : SQL PostgreSQL, S3, KeyVault, zone DNS interne ;
- applications/services : Git, Drive, Notify natif, EventBroker/MQTT, VPN, site
  Web statique ;
- secrets KeyVault déclarés par Terraform (sensibles dans le state) ;
- identité, portail et coffre de secrets 100 % natifs MiniCloud (groupes,
  rôles, applications OIDC, secret sets chiffrés avec rotation et historique).

## Prérequis

1. Installer MiniCloud et le provider OpenTofu (Go pur) :

```bash
# Depuis la racine du dépôt après construction (/tmp/minicloud)
sudo /tmp/minicloud system install --github-repo philipota/minicloud --version latest \
  --state-dir /var/lib/minicloud --listen 127.0.0.1:8443 \
  --public-url https://cloud.example.test \
  --dns-listen 0.0.0.0:53 \
  --ingress-http 0.0.0.0:80 --ingress-https 0.0.0.0:443 \
  --acme-email admin@example.test --public-ip 203.0.113.10
sudo /opt/minicloud/current/bin/minicloud system status
/opt/minicloud/current/bin/minicloud system provider install --tfrc ~/.config/opentofu/minicloud.tfrc
export TF_CLI_CONFIG_FILE=~/.config/opentofu/minicloud.tfrc
```

2. Échanger le `setupToken` affiché au premier `system install` via
   `POST /api/v1/setup` pour créer le tenant et le service principal `owner`
   (le `clientId` et le `clientSecret` ne sont affichés qu'une fois). Définir
   ensuite `TF_VAR_minicloud_client_id`, `TF_VAR_minicloud_client_secret`
   (ou `TF_VAR_minicloud_token` si un jeton court est utilisé),
   et éventuellement `TF_VAR_domain`. Les mots de passe et secrets
   utilisateur sont gérés dans le coffre natif du portail (`/vault`) ou via
   `minicloud vault`.

## Déployer

```bash
cd examples/homelab
cp terraform.tfvars.example terraform.tfvars   # renseigner les secrets localement, ne pas commiter
tofu init
tofu fmt -check
tofu validate
tofu plan
tofu apply
```

Vérifier ensuite le portail MiniCloud, le coffre natif (`/vault`) et les hostnames publics (DNS/ingress
gérés par `cloudd` à partir des `spec.host` et de `--public-ip`).

## Mettre à jour / supprimer

```bash
tofu plan
tofu apply
tofu destroy
```

Le guide complet (installation, update/rollback MiniCloud, exploitation,
sécurité, limites) est dans [`../../docs/examples/homelab.md`](../../docs/examples/homelab.md).
