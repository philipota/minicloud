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

## Mise à jour, rollback et historique

Chaque application (`./install.sh` / `make install`) est **transactionnelle** :

1. Snapshot `pre-apply` de l'état courant (configs rendues + Quadlets + unités
   systemd `arp-homelab-*`, jamais les secrets/certificats/données).
2. Rendu et installation de la nouvelle version.
3. Validation du dépôt + healthcheck systemd des services.
4. En cas de succès : snapshot `applied`, mise à jour du pointeur `current`,
   événement dans l'historique.
5. En cas d'échec : **rollback automatique** vers le snapshot `pre-apply`.

Commandes :

```bash
./install.sh                 # installer ou mettre à jour (transactionnel)
./rollback.sh                # revenir à la release précédente
./rollback.sh --to <ID>      # revenir à une release précise
./rollback.sh --dry-run      # prévisualiser un rollback
make status                  # release courante + 5 dernières
make history                 # historique JSONL des apply/rollback
make cleanup-releases KEEP=5 # purger les vieux snapshots
```

Les snapshots sont dans `~/.local/state/arp-homelab/releases/<horodatage>-<git>-<label>/`.
Les images concrètes et les hashes des fichiers sont dans `manifest.json` ;
les secrets (`~/.config/arp-homelab/secrets`), certificats (`ca/`, `certs/`) et
données applicatives ne sont **pas** inclus dans les snapshots et ne sont donc
jamais écrasés par un rollback de configuration.

### Données et migrations

- Les migrations de base de données doivent suivre le modèle
  **expand/contract** (compatible N et N-1) pour qu'un rollback d'image
  fonctionne sans restauration de base.
- Les sauvegardes de données (volumes `~/.local/share/arp-homelab/`,
  `pg_dump`) sont une procédure séparée documentée ; le rollback de stack
  restaure la configuration et les versions d'unités/images, pas les données.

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
