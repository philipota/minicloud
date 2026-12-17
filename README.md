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
./install.sh           # installer ou mettre à jour (idempotent)
./install.sh --dry-run # prévisualiser sans rien modifier
make check-updates     # podman auto-update --dry-run (mises à jour disponibles)
make check             # validation complète (secrets, tests, Quadlets)
```

Pas de gestionnaire de releases maison : **Git** porte l'historique et le
rollback de configuration (`git checkout <tag> && ./install.sh`), **Podman
auto-update** (timer systemd natif) gère les mises à jour d'images avec
rollback automatique en cas d'échec de redémarrage. Voir
[`docs/operations.md`](docs/operations.md).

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
