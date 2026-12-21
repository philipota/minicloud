# Mini Cloud — socle (Phase 1)

Control plane générique en Go pour un mini-cloud type Azure : tenants, projets,
resource groups, ressources génériques, opérations asynchrones, RBAC
hiérarchique, secrets AES-GCM, réglages versionnés/validés, audit, API REST/OpenAPI
et bootstrap local.

## État actuel (Phase 1)

- Module Go : `github.com/philipota/arp-homelab/cloud`
- État local Unix : `state.db` (SQLite WAL), `secrets.key`, `bootstrap.json`,
  `setup.token`, répertoires `resources/` (permissions `0700`/`0600`).
- API : `/healthz`, `/api/v1/openapi.json`, `/api/v1/setup`, `/api/v1/auth/token`,
  `/api/v1/me`, `/api/v1/settings`, `/api/v1/tenants/.../projects`,
  resource groups, ressources génériques, locks, secrets/reveal, opérations,
  RBAC, service principals, audit.
- Runtime Unix/OCI (`crun`/`runc`), unités systemd persistantes, bundles OCI et
  providers réels `db/postgresql`, `db/redis`, `messaging/mqtt`, `storage/s3`
  sont câblés dans le control plane.
- Portail SvelteKit, ingress/TLS, actions avancées, provider OpenTofu et
  sauvegardes sont les plans suivants.

## Développement

```bash
cd cloud
go test ./...
go run ./cmd/cloudctl bootstrap --state-dir /tmp/miniazure-dev --listen 127.0.0.1:8443
go run ./cmd/cloudd --state-dir /tmp/miniazure-dev
```

Le bootstrap affiche un `setupToken` à échanger une seule fois via
`POST /api/v1/setup` avec `tenant`, `adminSubject`, `adminEmail`. La réponse
contient un service principal `owner` (secret affiché une fois) utilisable
via `POST /api/v1/auth/token` comme bearer pour l'API.
