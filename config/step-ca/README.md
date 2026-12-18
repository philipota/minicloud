# step-ca

La configuration réelle (`config/ca.json`, racine, intermédiaire, clés) est
générée au premier déploiement par `scripts/step_ca_init.sh` via
`step ca init` dans le volume `~/.local/share/arp-homelab/step-ca`.

Profil cryptographique : ECDSA (CA racine/intermédiaire P-384, feuilles
P-256), aligné sur Let's Encrypt aujourd'hui ; bascule PQ (ML-DSA-87) quand
Let's Encrypt la proposera. Provisioner : `admin` (JWK) + `acme` (ACME).
