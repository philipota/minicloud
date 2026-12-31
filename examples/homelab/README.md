# Homelab MiniCloud (exemple OpenTofu en deux couches)

Cet exemple officiel du provider `minicloud/minicloud` déploie un homelab
complet de façon déclarative, sans étape manuelle d'installation ou de
configuration applicative.

## Couche 1 — `bootstrap/`

`examples/homelab/bootstrap` installe MiniCloud sur l'hôte cible via
`minicloud_host_installation` et amorce le tenant, l'administrateur et le
service principal via `minicloud_host_setup`. Les credentials du provider sont
écrits en mode `0600` dans `provider-credentials.json` sur l'hôte.

```bash
cd examples/homelab/bootstrap
cp terraform.tfvars.example terraform.tfvars
tofu init && tofu plan && tofu apply
```

## Couche 2 — `platform/`

`examples/homelab/platform` se configure avec le même bloc `host` : le provider
découvre automatiquement `provider-credentials.json` et pilote toute
l'infrastructure du tenant via l'API MiniCloud.

```bash
cd examples/homelab/platform
cp terraform.tfvars.example terraform.tfvars
tofu init && tofu plan && tofu apply
```

Déclarés entièrement en HCL : souscription, projet, groupes de ressources,
KeyVault et secrets, SQL (bases/comptes), S3 (buckets), DNS et enregistrements,
Git/Forgejo (admin + OIDC), Drive, Notify et ses canaux, Messaging (comptes,
files/queues, topics, console Artemis sur `broker.<domain>`), VPN (serveur +
peers), Web statique et fichiers, Container App
et fichiers, utilisateurs/groupes/rôles/applications OIDC, sauvegardes et
réglages plateforme.

## Prérequis réels

- hôte Linux root-capable avec systemd et Podman ;
- accès réseau/SSH et vérification d'empreinte (`known_hosts_file`) ;
- pour les certificats publics : domaine et IP publique joignables (ACME).

## Mise à jour / destruction

```bash
tofu -chdir=bootstrap plan && tofu -chdir=bootstrap apply
tofu -chdir=platform plan && tofu -chdir=platform apply
tofu -chdir=platform destroy
tofu -chdir=bootstrap destroy
```

Les sauvegardes hôte sont conservées par défaut lors de la destruction ; leur
suppression explicite se fait via `remove_on_destroy` / `delete_on_destroy`.
Le guide complet est dans [`../../docs/examples/homelab.md`](../../docs/examples/homelab.md).
