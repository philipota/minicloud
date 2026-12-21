# Portail ARP Cloud

Portail mini-cloud en **Go** : pages HTML rendues côté serveur (SSR) via
`html/template`, API REST JSON `/api/v1` pour les appels dynamiques,
authentification **OIDC natif Authelia**, CSS **Pico CSS vendorisé**.
Aucun build frontend, aucun runtime Node/Bun.

## Fonctionnalités

- Tableau de bord : catalogue en lecture seule (seed configuré et fusionné au
  démarrage), recherche/filtrage SSR, santé HTTP, état systemd et métriques
  système (CPU, RAM, swap, partitions clés). Les liens « Ouvrir » utilisent
  les URLs publiques et la session SSO Authelia partagée.
- Pages service : accès public/interne, healthcheck, unité systemd, logs récents
  et opérations **démarrer / redémarrer / recharger / arrêter / forcer**.
  Un arrêt forcé reste reservé aux administrateurs et tracé dans l'audit.
- API REST `/api/v1` : `services` (lecture seule), `status`, `system`, `units`,
  actions/logs d'unités, `me`, OpenAPI. Aucun endpoint de création/modification
  du catalogue n'est exposé.
- Page `/architecture` : schéma SVG global interactif (accès, edge, identité/PKI,
  applications, données/hôte), zoom/déplacement, sélection d'un composant avec
  détail de son rôle, de ses URLs et de son état, et vue Archify multi-niveaux
  embarquée (`/architecture/archify` : Contexte, Blocs logiques, Déploiement
  détaillé, Flux SSO & passkeys) couvrant SSO, passkeys et proxys SSO. Aucune
  dépendance JS externe à l'exécution ; les artefacts Archify sont des HTML
  autonomes générés hors ligne et versionnés.
- Sécurité : OIDC Authorization Code + PKCE S256, state/nonce, cookies de
  session `HttpOnly`/`Secure`/`SameSite`, CSRF, contrôle d'origine, CSP stricte,
  validation JSON, limite de taille, logs d'audit sans secret. Lien
  « Passkeys & MFA » vers l'espace Authelia et proxys SSO internes
  (listeners séparés, en-têtes `Remote-User`/`Remote-Groups` requis) pour
  ouvrir la console d'annuaire LLDAP et la console Artemis/Hawtio sans login
  local, tout en conservant l'authentification JAAS du broker.

## Opérations réelles et isolation

Le conteneur du portail **n'accède jamais** au socket Podman ni à D-Bus. Les
opérations passent par `arp-homelab-portal-agent.service` (service systemd
utilisateur, script `scripts/portal_agent.py`) qui expose un socket Unix local
`~/.local/share/arp-homelab/portal-agent/agent.sock` protégé par un jeton
Podman secret et une allowlist d'unités.

Le portail et l'agent sont rootless ; l'agent vérifie l'allowlist, interdit
l'arrêt des unités critiques (`step-ca`, `caddy`, `internal-tls`, `authelia`,
`lldap`, `postgres`, `portal`, agent), limite les logs et journalise les actions.

## Développement

```bash
cd portal
go test ./...
go vet ./...
go build ./...
```

Variables d'environnement principales : voir `config/portal/portal.env.example`.
Le portail est déployé par `./install.sh` (image locale construite par
`scripts/build_portal.sh`), routé par Caddy sur `portal.ar-philipot.fr` et
`portal.home.lab`, avec Authelia comme fournisseur OIDC.
