# Parcours développeur

Cette page accompagne un développeur qui découvre le code, contribue ou
intègre un service à MiniCloud. Pour la mise en route pas-à-pas, voir
[Développer et contribuer](../tutorials/developers.md).

## 1. Carte du code

```text
cmd/                       binaires : minicloudd, minicloudctl, minicloud-sidecar
internal/
  server/                  API REST, handlers, auth middleware, portail, OpenAPI
  auth/ identity/          OIDC, jetons, sessions, MFA, applications, gestion identité
  rbac/ audit/             autorisation hiérarchique et journal d'audit
  store/                   ORM Ent, schémas, migrations, requêtes
  catalog/ providers/      catalogue de ressources et backends de services
  controller/              boucle de réconciliation, opérations, auto-heal
  runtime/                 contrats et backend local-systemd-podman
  msi/ tlssidecar/ pki/    sidecars et PKI interne
  dnsserver/ ddns/ ingress/ réseau, DNS, ACME et reverse proxy
  secrets/ keyvault/ vault/ transit/ pq/ configcrypt/  chiffrement
  backup/ lifecycle/ host/ sauvegardes et cycle de vie de l'hôte
  dbstudio/ cloudcompat/   Database Studio et surfaces de compatibilité
portal/                    SPA SvelteKit + TypeScript + Tailwind embarquée
provider-opentofu/         provider Terraform/OpenTofu (module Go séparé)
sdk/go/minicloudauth/      client OIDC Go
examples/                  homelab OpenTofu, MSI Python/Node, clients API 5 langages
docs/                      documentation publiée sur GitHub Pages
```

Le graphe de code Graphify est maintenu dans `graphify-out/` ; voir
`AGENTS.md` pour les commandes de requête.

## 2. Boucle de développement

```bash
(cd portal && npm ci && npm run check && npm run build)
go build -o /tmp/minicloudctl ./cmd/minicloudctl
go test ./...
go vet ./...
(cd provider-opentofu && go test ./... && go vet ./...)
./scripts/ci_local.sh
```

Pour un serveur local sans root :

```bash
/tmp/minicloudctl system bootstrap \
  --state-dir /tmp/minicloud-dev --listen 127.0.0.1:8443
go run ./cmd/minicloudd --state-dir /tmp/minicloud-dev
```

Le bootstrap imprime un `setupToken` unique ; échangez-le via
`POST /api/v1/setup` (voir [tutoriel développeur](../tutorials/developers.md)).

## 3. Consommer l'API

Deux modes d'authentification :

| Mode | Usage | Endpoint |
| --- | --- | --- |
| Service principal | automatisation, scripts, SDK | `POST /api/v1/auth/token` avec `clientId`/`clientSecret` |
| OIDC / application | utilisateurs, applications enregistrées, `client_credentials`/PKCE | `/identity/{tenantUid}/v1/token` |
| Managed Identity | code dans un pod MiniCloud | sidecar local `IDENTITY_ENDPOINT`/`MSI_ENDPOINT` |

Le contrat d'API est consultable via `GET /api/v1/openapi.json`. Les exemples
complets et testables sont disponibles pour **Python, Java, C#, Go et
TypeScript** dans [les clients API](../examples/api-clients.md), avec les
sources dans `examples/clients/`.

Variables neutres communes aux exemples :

```bash
export MINICLOUD_URL="http://127.0.0.1:8443"
export MINICLOUD_TENANT="acme"
export MINICLOUD_CLIENT_ID="<clientId>"
export MINICLOUD_CLIENT_SECRET="<clientSecret>"
```

## 4. Ajouter ou modifier une capacité

1. Définir le contrat de service (type, plans, schéma `spec`, capacités,
   sorties, actions) et les tests de conformité attendus.
2. Ajouter le provider/backend derrière les interfaces existantes
   (`internal/providers`, `internal/runtime`, `internal/catalog`).
3. Câbler l'API, le CLI, le portail et le provider OpenTofu lorsque la surface
   est publique, avec RBAC et audit.
4. Mettre à jour les matrices et la documentation.
5. Valider avec `scripts/ci_local.sh` et le provider.

Les opérations d'administration utilisent des capacités runtime à `argv` typé
et ne doivent jamais exécuter un shell arbitraire fourni en HCL.

## 5. Tests et qualité

- `go test ./...` et `go vet ./...` à la racine.
- `(cd provider-opentofu && go test ./... && go vet ./...)`.
- Portail : `npm run check`, `npm run build` et tests disponibles.
- Exemples Python/Go/TypeScript : vérifier l'exécution ou la compilation.
- CI locale : `./scripts/ci_local.sh` ; hooks `prek` via `make hooks`.
- Sécurité : Gitleaks, Semgrep, `govulncheck`, `npm audit`, Trivy et
  `actionlint` en CI ; `./scripts/scan-secrets.sh .`.

## 6. Conventions

- Code Go idiomatique, erreurs explicites, timeouts et contextes respectés.
- Aucun secret en clair, aucune donnée sensible dans les logs/audit.
- Respecter la neutralité fournisseur et les contrats stables (`/api/v1`,
  alias legacy masqués).
- Mettre à jour la documentation et les exemples quand un contrat change.
- Suivre [CONTRIBUTING.md](https://github.com/philipota/minicloud/blob/main/CONTRIBUTING.md)
  et [SECURITY.md](https://github.com/philipota/minicloud/blob/main/SECURITY.md).

## 7. Documents liés

- [Développer et contribuer — tutoriel](../tutorials/developers.md)
- [Clients API multilingues](../examples/api-clients.md)
- [Utilisation CLI/API/OpenTofu](../usage.md)
- [Architecture — vue d'ensemble](../architecture-overview.md)
- [Référence technique](../architecture.md)
- [Patrons d'intégration et schémas ops/dev](../architecture-patterns.md)
- [Compatibilité SDK](../compatibility/cloud-sdk-matrix.md)
- [MSAL / identité](../compatibility/msal-cloud-identity.md)
