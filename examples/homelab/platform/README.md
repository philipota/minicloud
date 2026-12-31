# Homelab Platform (OpenTofu)

Cette seconde couche OpenTofu déclare toute l'infrastructure du tenant MiniCloud.
Le provider découvre automatiquement `provider-credentials.json` écrit par
`../bootstrap` via le même bloc `host` (transport `local` ou `ssh`) : aucune
copie manuelle de secret n'est nécessaire. Un endpoint/jeu de credentials
explicite reste possible via les variables `api_*`.

## Contenu déclaré

- souscription, projet, groupes de ressources ;
- KeyVault + secrets référencés (admin Forgejo/Drive, OIDC, SQL, Messaging) ;
- SQL PostgreSQL (bases, utilisateurs, mots de passe KeyVault) ;
- MiniCloud Database Studio : ressource `dbstudio/studio` (image LibreDB
  `2.5.0`) + base PostgreSQL de gouvernance `dbstudio-db` gérée par MiniCloud,
  rôles/schémas `bridge` et stockage, clé de scellement et client OIDC générés
  automatiquement, configuration tenant `dbstudio` publiée par le provider ;
- S3 (buckets, versioning) ;
- DNS (zone + enregistrements `git`, `drive`, `mqtt`, `broker`, `vpn`,
  `db.<tenant>`, `cloud`, `portal`, `@`) ;
- Git/Forgejo (image/version, admin, OIDC), Drive, Notify + canal, Messaging
  (comptes, files/queues, topics, console `broker.<domain>`), VPN (serveur,
  peers), Web statique et Container App
  avec fichiers déclarés ;
- utilisateur local, groupes, appartenance, rôle, attributions RBAC,
  application OIDC, rôle applicatif et mapping groupe → rôle ;
- sauvegarde durable de la base SQL et réglages plateforme (`autonomy`,
  `backup`, `quotas`).

## Utilisation

```bash
cd examples/homelab/platform
cp terraform.tfvars.example terraform.tfvars
# renseigner les secrets via TF_VAR_* ou localement sans commiter
tofu init
tofu fmt -check
tofu validate
tofu plan
tofu apply
```

Les images et versions sont paramétrables via variables. Les secrets restent
des références KeyVault dans les `spec` ; seuls les attributs `sensitive` et le
state OpenTofu les portent lorsqu'ils sont générés.

## Destruction

```bash
tofu destroy
```

Les sauvegardes hôte restent conservées par défaut ; `retain_backups = false`
supprime l'artefact de sauvegarde de ressource géré par
`minicloud_resource_backup` via l'API.
