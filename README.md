# arp-homelab

Plateforme homelab déclarative sur Fedora (N100, Podman rootless + Quadlet),
construite from scratch dans une approche platform/infra.

- Architecture et schémas Mermaid : [`docs/architecture.md`](docs/architecture.md)
- Design : [`docs/superpowers/specs/2026-12-17-arp-homelab-platform-design.md`](docs/superpowers/specs/2026-12-17-arp-homelab-platform-design.md)
- Plan : [`docs/superpowers/plans/2026-12-17-arp-homelab-platform.md`](docs/superpowers/plans/2026-12-17-arp-homelab-platform.md)
- Exploitation : [`docs/operations.md`](docs/operations.md) et [`docs/runbook-cutover.md`](docs/runbook-cutover.md)
- Applications externes : [`docs/external-apps.md`](docs/external-apps.md)

## Installation / mise à jour en une commande

### Depuis un dépôt local (développement)

```bash
cp .env.example .env   # optionnel
./install.sh           # installer ou mettre à jour (idempotent)
./install.sh --dry-run # prévisualiser sans rien modifier
make check-updates     # podman auto-update --dry-run (mises à jour disponibles)
make status            # état services/timers/certificats/disque
make doctor            # diagnostic JSON
make logs              # journal utilisateur en direct
make check             # validation complète (secrets, tests, Quadlets)
```

### Depuis une release GitHub (installateur auto-mis à jour)

L'archive de release est préparée par `python3 scripts/package_release.py`
(ou automatiquement par GitHub Actions sur un tag `v*`) :
`arp-homelab-<version>.tar.gz`, `SHA256SUMS`, `install-release.sh`.

```bash
# Configure le dépôt GitHub (ou passe --github-repo owner/repo)
./install-release.sh --github-repo <owner>/arp-homelab
```

L'installateur :
1. interroge la dernière GitHub Release (ou `--version vX.Y.Z`) ;
2. télécharge l'archive + `SHA256SUMS`, vérifie le SHA-256 ;
3. installe la release dans `/opt/arp-homelab/releases/<tag>` et bascule le
   lien `current` (nécessite `sudo`, `arp` l'a) ;
4. exécute `install.sh` de la release (config persistante dans
   `~/.config/arp-homelab/install.env`).

**Auto-update de l'installateur** : relancer `install-release.sh` (ou
`/opt/arp-homelab/current/install-release.sh`) vérifie et installe la dernière
release avant de déployer. Rollback installateur : `--rollback` ou
`--version vX.Y.Z`. Mode dépôt local sans GitHub : `--no-self-update`.

Pas de gestionnaire de releases maison : **Git** porte l'historique et le
rollback de configuration (`git checkout <tag> && ./install.sh`), **Podman
auto-update** (timer systemd natif) gère les mises à jour d'images avec
rollback automatique en cas d'échec de redémarrage. Voir
[`docs/operations.md`](docs/operations.md).

## Contenu

- `quadlet/` : unités Quadlet organisées en blocs ordonnés par ordre de démarrage
  et utilité fonctionnelle (`00-dns`, `01-security-pki`, `02-ingress`, `03-security-detection`,
  `04-data`, `05-identity`, `06-messaging`, `07-applications` — dont Silo S3)
  sur le réseau `homelab-net`.
- `config/` : templates de configuration sans secret + exemples (dont
  `config/silo/` : Silo S3 local et `config/portal/` : portail mini-cloud,
  API REST Go, OIDC Authelia, catalogue de services et opérations systemd).
- `portal/` : backend Go + Huma (API REST/OpenAPI, OIDC, proxys SSO, agent),
  Swagger UI locale `/api/docs` + frontend SvelteKit/TypeScript/Tailwind
  compilé et embarqué (`portal/web/build`).
- `scripts/` : bootstrap hôte, secrets, rendu, installation, validation,
  renouvellement automatique des certificats, bundle de confiance.
- `host/` : sysctl, firewalld, Cockpit, SSH hybride PQ, unités systemd,
  installation quadletman.
- `apps/` : contrat pour les futures applications externes (aucun code métier).
- `tests/` : tests unitaires + tests d'intégration (installation dans un HOME
  temporaire, mise à jour de configuration, auto-update/rollback de
  l'installateur via un serveur GitHub Releases simulé).
- `.github/workflows/ci.yml` : CI économe (1 job `ubuntu-latest`, pas de
  matrice, run annulé si obsolète, timeout 10 min) qui installe prek, exécute
  les hooks `prek` puis lance le même script `scripts/ci_local.sh` : syntaxe,
  shellcheck si disponible, compile Python, scan anti-secrets, tests unitaires
  + intégration, validation, packaging release et dry-run.
- **CI locale de test sur Fedora** (l'hôte cible) : `make ci` (ou
  `./scripts/ci_local.sh`), hooks git `pre-commit`/`pre-push` gérés par prek
  via `make hooks`. La CI construit et teste le frontend SvelteKit
  (`npm run check`, `npm test`, `npm run build`) avant les tests Go ; Node 22
  et npm sont requis pour développer/construire le portail, mais absents de
  l'image d'exécution.
- **Graphify** : graphe de connaissance du code dans `graphify-out/`
  (`graph.json`, `graph.html`, `GRAPH_REPORT.md`) + skill OpenCode projet
  `.opencode/skills/graphify/`, plugin `.opencode/plugins/graphify.js` et
  consignes `AGENTS.md` ; sources filtrées par `.graphifyignore`.

## Graphe de code (Graphify)

Le projet utilise [Graphify CLI](https://github.com/Graphify-Labs/graphify)
(paquet `graphifyy`, commande `graphify`) pour interroger le code par graphe
plutôt que par recherche brute.

```bash
uv tool install --python 3.13 graphifyy   # Python 3.11.5–3.14 requis
make graphify        # extraction AST locale sans LLM + rapport + graph.html
make graphify-update # mise à jour incrémentale après modification du code
graphify query "comment fonctionne le proxy SSO Artemis ?"
graphify path "<symbole A>" "<symbole B>"
```

- `graphify-out/graph.json` : nœuds, arêtes et communautés interrogeables ;
- `graphify-out/graph.html` : vue interactive ;
- `graphify-out/GRAPH_REPORT.md` : hubs, connexions et synthèse ;
- sorties régénérables localement, `cache/` et fichiers internes ignorés par Git.
- Pour garder le graphe à jour automatiquement sur les événements Git :
  `graphify hook install` (optionnel).

## Hooks Git (prek)

Le projet utilise [prek](https://github.com/j178/prek), configuré dans
`.pre-commit-config.yaml`, pour gérer les hooks Git et les vérifier en CI.

```bash
uv tool install prek
make hooks           # installe les hooks pre-commit + pre-push
make prek-run        # hooks rapides sur tous les fichiers
prek run --all-files --stage pre-push  # CI locale complète avant push
```

- `pre-commit` : scan anti-secrets, syntaxe shell, compilation Python et
  validation du dépôt.
- `pre-push` : `./scripts/ci_local.sh` (CI locale complète).
- La CI GitHub installe prek et exécute `prek run --all-files --stage pre-commit`
  avant `scripts/ci_local.sh`.

## Garanties opérationnelles

- Secrets locaux 512 bits (`secrets.token_urlsafe(64)`, ~86 caractères),
  générés une fois, jamais dans Git.
- Configs rendues depuis les templates à chaque install ; `.env` locaux
  générés avec les secrets locaux en mode `0600`.
- Zone de données contrôlée `app:app` (`0700`), mappings `UserNS=keep-id` pour
  les images non-root, refus d'install en root/sudo.
- firewalld restreint DNS/Cockpit au `LAN_CIDR`, logs en `journald`.
- SSO : une seule connexion Authelia au portail ouvre les applications OIDC
  et `forward_auth` publiques via le cookie partagé `.ar-philipot.fr`
  (consentement implicite) ; Forgejo et LLDAP UI consomment les en-têtes
  d'identité Authelia via `forward_auth` (proxys SSO pour LLDAP et la console
  Artemis/Hawtio, sans désactiver la sécurité du broker).
- Passkeys : Authelia active WebAuthn/passkey login (vérification
  utilisateur = deux facteurs) et la gestion des passkeys/TOTP depuis
  l'espace utilisateur (« Passkeys & MFA » dans le portail).
- Limites connues et checklist de bascule : `docs/operations.md`.
