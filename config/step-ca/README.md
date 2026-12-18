# step-ca

La configuration réelle (`config/ca.json`, racine, intermédiaire, clés) est
générée au premier déploiement par `scripts/step_ca_init.sh` via
`step ca init` dans le volume `~/.local/share/arp-homelab/step-ca`.
Le mot de passe CA est copié dans `step-ca/secrets/password` (0600) pour
l'image officielle `step-ca`.

Profil cryptographique réellement généré et validé (step-ca/step-cli 0.31.0,
sans option de courbe dans `step ca init`) : ECDSA **P-256** pour la racine,
l'intermédiaire et les feuilles ; validité par défaut 10 ans pour la
hiérarchie et 24 h pour les feuilles (renouvelées automatiquement par Caddy
ACME et `cert_renew.py`). Les feuilles ECDSA P-256 sont alignées sur le profil
Let's Encrypt actuel ; bascule PQ (ML-DSA-87) préparée quand Let's Encrypt la
proposera. Provisioners : `admin` (JWK) + `acme` (ACME).
