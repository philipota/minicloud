# Blueprint MiniCloud — homelab actuel

Ce blueprint déploie l'équivalent du homelab dans un tenant MiniCloud via le
provider OpenTofu `minicloud/minicloud`.

## Utilisation

```bash
cd cloud/blueprints/homelab
tofu init   # avec le provider minicloud installé dans votre registry/miroir
# Définir les variables d'environnement TF_VAR_minicloud_endpoint et TF_VAR_minicloud_token
tofu plan -var tenant=acme
tofu apply -var tenant=acme
```

Le token doit avoir le rôle `owner` sur le tenant (ou les permissions
`projects/manage`, `resources/write`, `rbac/manage`).

## Périmètre

- **identity** : Authelia, LLDAP en Container Apps.
- **data** : MiniCloud SQL PostgreSQL, MiniCloud S3, KeyVault, DNS interne.
- **apps** : Forgejo (Git), Sync-in (Drive), Gotify (Notify), ActiveMQ Artemis
  (MQTT/EventBroker), wg-easy (VPN), Nginx statique, Vaultwarden et portail.
- **RBAC** : groupes `admins`/`users`, rôle personnalisé `homelab-reader`.

## Limites actuelles du prototype

- Les images réelles nécessitent encore l'injection des fichiers de
  configuration (Authelia, Artemis, Vaultwarden, Sync-in/PostgreSQL/OIDC) et
  des secrets via KeyVault/volumes : le provider `minicloud_resource` générique
  porte le modèle, l'exécution complète de certaines images demande les
  prochaines briques de configuration montée.
- Les pattes publiques/privées, TLS obligatoire public, pools partagés et
  noms de hostnames seront activés par la couche ingress/exposure à venir.
- Les volumes/données existants du homelab sont à migrer via sauvegardes
  (`cloudctl backup` / dumps PostgreSQL / Sync-in / buckets S3).
