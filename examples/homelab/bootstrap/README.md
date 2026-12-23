# Homelab Bootstrap (OpenTofu)

Cette première couche OpenTofu installe MiniCloud sur l'hôte et amorce le
tenant, l'administrateur et le service principal du provider.

## Prérequis hôte

- Linux avec systemd et Podman (ou runtime compatible) ;
- accès root-capable via le transport `local` ou `ssh` (le provider n'ajoute
  jamais de `sudo` implicite) ;
- un hôte cible joignable et une clé SSH dont l'empreinte est vérifiée via
  `known_hosts_file` pour `transport = "ssh"`.

## Utilisation

```bash
cd examples/homelab/bootstrap
cp terraform.tfvars.example terraform.tfvars
# adapter transport, URL publique, domaine et options hôte sans commiter de secret
tofu init
tofu fmt -check
tofu validate
tofu plan
tofu apply
```

`minicloud_host_installation` installe/met à jour le binaire officiel et le
service. `minicloud_host_setup` échange le token d'amorçage, crée le tenant et
le service principal, puis écrit `provider-credentials.json` en mode `0600`
dans `state_dir`. La couche `../platform` lit automatiquement ce fichier via le
bloc `host` du provider : aucun secret n'est copié manuellement.

## Sorties

- `api_endpoint`, `tenant`, `tenant_uid`, `owner_principal_uid` ;
- `client_id`, `client_secret` (sensible) ;
- `credentials_file` ;
- `public_hostnames`.

## Destruction

`tofu destroy` retire le service et l'installation. Les artefacts de
sauvegardes hôte restent conservés par défaut ; `remove_state_on_destroy = true`
supprime explicitement l'état de l'hôte.
