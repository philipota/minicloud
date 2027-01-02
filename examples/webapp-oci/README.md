# Exemple OpenTofu — application OCI + MSI + serviceConnectors + release

`main.tf` déclare une chaîne de livraison complète sans étape réservée au
portail ou à la CI :

- réglages plateforme `registry` et `pipelines` (`minicloud_setting`) ;
- ressource `dev/git` Forgejo et agent PaaS `pipelines/agent` apparié ;
- ressource `web/static` déployée en mode `spec.release` attesté, avec
  identité managée système, `serviceConnectors`, `probes` readiness/liveness ;
- possibilité de forcer une image épinglée (`-var image=registry...@sha256:...`)
  en déploiement manuel break-glass, sans passer par la CI.

```bash
tofu init
tofu plan -var api_endpoint=https://minicloud.example -var tenant=acme
tofu apply
```

Aucun `tfvars`, secret ou verrou n'est versionné. Les credentials du provider
proviennent de l'environnement ou du fichier `0600` hors dépôt.
