# Portail ARP Cloud

Portail mini-cloud en **Go** + **SvelteKit / TypeScript / Tailwind CSS** :

- **Backend Go + Huma** : API REST JSON `/api/v1` déclarée avec
  [Huma v2](https://huma.rocks/) sur `http.ServeMux` (`humago`), OpenAPI 3.1
  généré automatiquement (`/api/v1/openapi.json` et `.yaml`), validation,
  limites de corps et erreurs normalisées dans l'enveloppe historique du
  portail. Authentification **OIDC natif Authelia** (PKCE, MFA), sessions/CSRF,
  opérations `portal-agent`, proxys SSO LLDAP/Artemis et service des artefacts
  Archify.
- **Documentation Swagger UI** : page intégrée `/api/docs` (lien sidebar
  « API & Swagger », compte et pied de page), servie avec les assets
  `swagger-ui-dist 5.34.0` vendorisés localement (aucun CDN). Le jeton CSRF
  est injecté automatiquement dans `X-CSRF-Token` pour les essais « Try it
  out » d'administration.
- **API GraphQL unifiée** : endpoint `POST /api/v1/graphql` (schéma
  `graphql-go/graphql`) en complément de REST. Requêtes identité, annuaire,
  services, santé, système, unités, logs et architecture ; mutation
  `unitAction(unit, action, force)` avec les mêmes actions et contrôles
  admin/CSRF que `POST /api/v1/units/{unit}/action`.
- **Frontend SvelteKit** : SPA compilée statiquement (`adapter-static`,
  `ssr = false`), embarquée dans le binaire Go via `portal/web/build`.
  Aucun runtime Node en production ; Node 22/npm ne servent qu'au
  développement, au build et à la CI.

## Fonctionnalités

- **Vue d'ensemble `/`** : KPIs services (en ligne / hors ligne / non testés),
  services à surveiller, métriques hôte (CPU, RAM, swap, disques), raccourcis
  et rafraîchissement automatique (pause onglet caché).
- **Catalogue `/services`** : recherche instantanée, filtres catégorie/santé,
  vue grille ou liste, liens « Ouvrir » via la session SSO Authelia partagée.
- **Fiche service `/services/{id}`** : accès public/interne, healthcheck,
  santé HTTP, unité systemd, logs récents et opérations admin (démarrer /
  redémarrer / recharger / arrêter / actions forcées avec confirmation). Les
  logs et actions restent admin-only ; les lecteurs voient une fiche en lecture
  seule.
- **Architecture `/architecture`** : schéma SVG interactif (zoom/déplacement,
  sélection, inspecteur) et vue Archify multi-niveaux embarquée (Contexte,
  Blocs logiques, Déploiement détaillé, Flux SSO & passkeys).
- **Identité & groupes `/identity`** : expose le service d'identité central MiniCloud
  (Authelia : OIDC PKCE, passkeys, MFA, rôle, groupes) et l'équivalent AD
  group (annuaire LLDAP : groupes, membres, utilisateurs) en lecture seule.
  Les endpoints REST `/api/v1/identity`, `/api/v1/directory/users` et
  `/api/v1/directory/groups` (admin-only pour l'annuaire) sont aussi exposés
  dans GraphQL (`identity`, `directoryUsers`, `directoryGroups`).
- **Compte `/account`** : identité, groupes/rôles, lien Passkeys & MFA,
  thème clair/sombre local, déconnexion et documentation API.
- **API REST `/api/v1`** : `me`, `services` (lecture seule), `status`,
  `system`, `units`, actions/logs d'unités, `architecture`, OpenAPI généré
  par Huma. Aucun endpoint de création/modification du catalogue n'est exposé.
- **Sécurité** : OIDC Authorization Code + PKCE S256, state/nonce, cookies
  `HttpOnly`/`Secure`/`SameSite`, CSRF, contrôle d'origine, CSP stricte avec
  hash du script inline SvelteKit, validation JSON, limite de taille, logs
  d'audit sans secret. Proxys SSO internes LLDAP (17171) et Artemis/Hawtio
  (17172) avec en-têtes `Remote-User`/`Remote-Groups` requis, sans login local
  ni désactivation de la sécurité JAAS du broker.

## Opérations réelles et isolation

Le conteneur du portail **n'accède jamais** au socket Podman ni à D-Bus. Les
opérations passent par `arp-homelab-portal-agent.service` (service systemd
utilisateur, script `scripts/portal_agent.py`) qui expose un socket Unix local
`~/.local/share/arp-homelab/portal-agent/agent.sock` protégé par un jeton
Podman secret et une allowlist d'unités.

Le portail et l'agent sont rootless ; l'agent vérifie l'allowlist, interdit
l'arrêt et le redémarrage des unités critiques (`step-ca`, `caddy`,
`internal-tls`, `authelia`, `lldap`, `postgres`, `portal`, agent) sans
`force`, limite les logs et journalise les actions. Les proxys SSO internes
n'acceptent que les requêtes de `internal-tls` (`*_PROXY_ALLOWED_SOURCE`) ;
l'API GraphQL limite la profondeur des requêtes à 10.

## Développement

Prérequis : Node 22 + npm, Go 1.27.

```bash
cd portal/web
npm ci
npm run check   # svelte-check / TypeScript
npm test        # Vitest
npm run build   # génère portal/web/build embarqué par go:embed
```

Depuis la racine : `make web-install`, `make web-check`, `make web-test`,
`make web-build`, puis :

```bash
cd portal
go test ./...
go vet ./...
go build ./...
```

Le `Containerfile` construit le frontend dans un stage Node 22, le copie dans
`portal/web/build`, compile le binaire Go dans un stage golang puis livre une
image distroless non-root sans Node.

Variables d'environnement principales : voir `config/portal/portal.env.example`.
Le portail est déployé par `./install.sh` (image locale construite par
`scripts/build_portal.sh`), routé par Caddy sur `portal.ar-philipot.fr` et
`portal.home.lab`, avec Authelia comme fournisseur OIDC.

## Captures

Les captures des pages du portail sont dans `docs/screenshots/` :

- `portal-overview.png`, `portal-services.png`, `portal-service-detail.png` ;
- `portal-service-detail-logs.png`, `portal-service-detail-operations.png`,
  `portal-service-detail-viewer.png` ;
- `portal-architecture.png`, `portal-account.png`, `portal-error.png` ;
- `portal-identity.png` (page Identité & groupes : Authelia + LLDAP) ;
- `portal-api-docs.png` (Swagger UI intégrée `/api/docs`) ;
- `portal-mobile.png`, `portal-mobile-services.png`, `portal-light.png` ;
- `portal-architecture-archify-{context,logical,deployment,sso}.png` pour les
  niveaux Archify.
