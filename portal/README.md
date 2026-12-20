# Portail ARP Cloud

Portail mini-cloud en **Go** : pages HTML rendues côté serveur (SSR) via
`html/template`, API REST JSON `/api/v1` pour les appels dynamiques,
authentification **OIDC natif Authelia**, CSS **Pico CSS vendorisé**.
Aucun build frontend, aucun runtime Node/Bun.

## Fonctionnalités

- Tableau de bord : catalogue des services, recherche/filtrage SSR, santé HTTP
  et état systemd.
- Pages service : accès public/interne, healthcheck, unité systemd, logs récents
  et opérations **démarrer / redémarrer / recharger / arrêter** (unités
  autorisées, arrêt interdit sur les unités protégées).
- Administration du catalogue : créer, modifier, supprimer une entrée.
- API REST `/api/v1` : `services` (CRUD + `ETag`/`If-Match`), `status`, `units`,
  actions/logs d'unités, `me`, OpenAPI.
- Sécurité : OIDC Authorization Code + PKCE S256, state/nonce, cookies de
  session `HttpOnly`/`Secure`/`SameSite`, CSRF, contrôle d'origine, CSP stricte,
  validation JSON, limite de taille, logs d'audit sans secret.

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
