# Applications externes

Ce dossier ne contient **aucun code d'application métier**. Les applications
(kraken, market-checker, paymium, xtb, etc.) vivent dans des dépôts séparés et
produisent une image Podman locale (`localhost/...`) ou publiée dans un
registre OCI.

Contrat de déploiement : voir `docs/external-apps.md` et
`apps/_template/app.env.example`.

Le déploiement runtime des applications externes se fera via quadletman
(compartiments dédiés) ou des Quadlets générés à partir du contrat, sur
`homelab-net`, avec OIDC/forward_auth Authelia et secrets via
vaultwarden-secrets-api.
