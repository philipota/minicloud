# Exploitation

## Installation / mise à jour en une commande

```bash
cd /home/app/github/arp-homelab
cp .env.example .env   # optionnel : personnaliser domaines, ports, images
./install.sh           # installe ou met à jour (idempotent)
# ou
make install
```

Pour afficher uniquement le plan sans rien modifier :

```bash
./install.sh --dry-run
```

La commande est idempotente : relancer `./install.sh` après un `git pull`
met à jour les configs/Quadlets, ne régénère pas les secrets existants et ne
supprime rien de l'ancienne stack.

## Validation

```bash
make check      # scan anti-secrets + tests + validation du dépôt
```

## Secrets

- Générés localement dans `~/.config/arp-homelab/secrets/` (`chmod 600`),
  jamais dans Git, jamais affichés.
- Montés dans les conteneurs via Podman secrets / `/run/secrets/...`.
- Secrets applicatifs à terme dans Vaultwarden + vaultwarden-secrets-api avec
  clés API à scope par application.

## Certificats et rotation automatique

- **Let's Encrypt (public)** : renouvellement automatique Caddy.
- **Interne (Caddy côté client)** : ACME step-ca automatique.
- **Services internes + PostgreSQL** : `arp-homelab-cert-renew.timer`
  (2×/jour + jitter) → `scripts/cert_renew.py`, seuil < 1/3 ou < 30 jours,
  écriture atomique, reload ciblé ; PostgreSQL via `SELECT pg_reload_conf()`.
- **Racine/intermédiaires** : rotation avec chevauchement et mise à jour
  atomique du bundle de confiance `~/.config/arp-homelab/ca/step-ca-root.crt`.
- **Profil actuel** : ECDSA P-384 (CA) / P-256 (feuilles), aligné sur
  Let's Encrypt ; bascule automatique ML-DSA-87 / hybride quand Let's Encrypt
  activera le post-quantique.
- **SSH** : OpenSSH >= 10.6, KEX `mlkem768x25519-sha256`, signatures
  `ssh-mldsa44-ed25519`.

## Confiance CA interne (clients LAN)

Les composants de la plateforme montent déjà le bundle step-ca. Pour les
clients LAN qui accèdent à `*.home.lab` (navigateurs, CLI), importer
`~/.config/arp-homelab/ca/step-ca-root.crt` dans le magasin de confiance du
client. Les domaines publics `ar-philipot.fr` utilisent Let's Encrypt.

## PostgreSQL TLS

- `ssl=on`, `pg_hba.conf` uniquement `hostssl`.
- Tous les clients : `sslmode=verify-full` + bundle step-ca.
- Aucune connexion en clair tolérée.

## Bascule depuis l'ancienne stack

L'installation ne lit, ne copie et ne modifie aucun fichier de `~/src`, aucun
crontab ni conteneur existant. La bascule finale (arrêt de l'ancienne stack,
reprise des ports 53/80/443) reste une décision manuelle explicite.
