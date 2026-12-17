# arp-homelab

Plateforme homelab déclarative sur Fedora (N100, Podman rootless + Quadlet),
construite from scratch dans une approche platform/infra.

- Architecture et schémas Mermaid : [`docs/architecture.md`](docs/architecture.md)
- Design : [`docs/superpowers/specs/2026-12-17-arp-homelab-platform-design.md`](docs/superpowers/specs/2026-12-17-arp-homelab-platform-design.md)
- Plan : [`docs/superpowers/plans/2026-12-17-arp-homelab-platform.md`](docs/superpowers/plans/2026-12-17-arp-homelab-platform.md)
- Exploitation : [`docs/operations.md`](docs/operations.md)
- Applications externes : [`docs/external-apps.md`](docs/external-apps.md)

## Installation / mise à jour en une commande

```bash
cp .env.example .env   # optionnel
./install.sh           # installer ou mettre à jour (transactionnel + auto-rollback)
./install.sh --dry-run # prévisualiser sans rien modifier
./rollback.sh          # revenir à la release précédente
make status            # release courante et historique court
make history           # historique complet des apply/rollback
make check             # validation complète (secrets, tests, Quadlets)
```

Chaque mise à jour crée un snapshot versionné (git, images, hashes des
configs/unités) dans `~/.local/state/arp-homelab/releases/`. En cas d'échec
de validation ou de healthcheck, l'ancienne release est restaurée
automatiquement. Voir [`docs/operations.md`](docs/operations.md).

## Contenu

- `quadlet/` : unités Quadlet par couche (0 fondation, 1 identité, 2 données,
  3 applicatif, 4 sécurité) sur le réseau `homelab-net`.
- `config/` : templates de configuration sans secret + exemples.
- `scripts/` : bootstrap hôte, secrets, rendu, installation, validation,
  renouvellement automatique des certificats, bundle de confiance.
- `host/` : sysctl, firewalld, Cockpit, SSH hybride PQ, unités systemd,
  installation quadletman.
- `apps/` : contrat pour les futures applications externes (aucun code métier).
- `tests/` : tests unitaires (stdlib Python).
