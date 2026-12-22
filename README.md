# MiniCloud

MiniCloud est un control plane homelab générique écrit en **Go** : tenants,
projets, resource groups, ressources génériques, opérations asynchrones, RBAC
hiérarchique, secrets chiffrés, réglages versionnés, audit, API REST/OpenAPI,
portail web embarqué, DNS/ingress TLS/ACME et cycle de vie
`install`/`update`/`rollback`.

Le dépôt contient :

- **MiniCloud** (`cmd/`, `internal/`, `portal/`, `provider-opentofu/`, `sdk/`) :
  le produit, son CLI `minicloud`, son serveur `cloudd`, son portail SvelteKit
  embarqué et le provider OpenTofu `minicloud/minicloud` ;
- **`examples/homelab/`** : un exemple d'utilisation OpenTofu (déploiement d'un
  tenant homelab dans MiniCloud), à adapter pour votre propre usage ;
- **`docs/`** : documentation produit et guides.

## Documentation

- [Index de la documentation](docs/README.md)
- [Administration](docs/administration.md) : installation, releases,
  update/rollback, systemd, DNS/ingress/ACME, identité/RBAC, secrets,
  sauvegardes, diagnostic
- [Utilisation](docs/usage.md) : CLI, portail, API, provider OpenTofu, secrets
- [Exemple homelab](docs/examples/homelab.md) : guide pas-à-pas d'utilisation du
  projet [`examples/homelab/`](examples/homelab/README.md)
- [Architecture technique](docs/architecture.md)

## Démarrage rapide

Prérequis : Go 1.27+ pour compiler depuis les sources, Node 22 uniquement pour
construire les assets du portail (aucun runtime Node en production), Linux avec
systemd et Podman (sans dépendance Quadlet ; Podman secrets) pour le service
géré et les conteneurs (les flags `--no-systemd --no-start` permettent une
installation locale sans root).

```bash
# Portail embarqué + CLI
(cd portal && npm ci && npm run check && npm run build)
go build -o /tmp/minicloud ./cmd/minicloud

# Release versionnée (archive + checksums)
/tmp/minicloud release build --version 0.1.0 --output dist --source-dir .

# Installation système dans /opt/minicloud avec état /var/lib/minicloud
sudo /tmp/minicloud system install \
  --archive dist/minicloud-0.1.0-linux-amd64.tar.gz \
  --state-dir /var/lib/minicloud --listen 127.0.0.1:8443 \
  --public-url https://cloud.example.test
sudo /opt/minicloud/current/bin/minicloud system status

# Provider OpenTofu dans un miroir local
/opt/minicloud/current/bin/minicloud system provider install \
  --tfrc ~/.config/opentofu/minicloud.tfrc
export TF_CLI_CONFIG_FILE=~/.config/opentofu/minicloud.tfrc
```

Ajoutez `/opt/minicloud/current/bin` au `PATH` si vous préférez appeler
`minicloud` directement (`sudo` n'hérite généralement pas de votre `PATH`).

Le premier démarrage affiche un `setupToken` à échanger une seule fois via
`POST /api/v1/setup` pour créer le tenant, l'administrateur et le service
principal `owner` ; voir
[Administration](docs/administration.md#premier-démarrage).

### Releases

- Tags **MiniCloud** : `minicloud-v<version>` (workflow
  `.github/workflows/minicloud-release.yml`).
- Assets : `minicloud-<version>-linux-<arch>.tar.gz` et
  `minicloud-SHA256SUMS`.
- Installation/mise à jour/rollback : `minicloud system install|update|rollback|status`.

### Portail et captures

Le portail SvelteKit est compilé au build et embarqué dans `cloudd` (aucun
runtime Node en production). Captures réelles du portail et du CLI :
[`docs/screenshots/minicloud-*.png`](docs/screenshots/).

### Principes techniques

- **Go pur** : backend, CLI, installateur/metteur à jour, provider, packaging
  d'archive et client GitHub Releases ; exceptions : portail SvelteKit embarqué
  au build et HCL OpenTofu pour l'exemple.
- **Runtime conteneur Podman** : unités systemd générées par MiniCloud avec
  `podman run` en avant-plan et Podman secrets natifs ; plateformes d'exécution
  `local-systemd-podman` (implémentée) et `k3s` (prévue).
- **Bases du control plane** : SQLite local multi-processus, MariaDB/PostgreSQL
  managés locaux ou bases externes MariaDB/PostgreSQL/TiDB, via l'ORM typé Ent.
- **Coffre natif** : secret sets utilisateur chiffrés AES-256-GCM avec clé
  HKDF-SHA3-256, AAD contextuelle, rotation de clé, historique, audit sans
  valeurs et RBAC dédié (`/vault`, API `minicloud vault`).
- `cloudctl` reste un shim de compatibilité pour
  `bootstrap`/`backup`/`restore`.

## Exemple homelab

Le projet [`examples/homelab/`](examples/homelab/README.md) est un **exemple
officiel** d'utilisation du provider `minicloud/minicloud` : il déploie un
tenant homelab (identité, groupes, rôles, applications OIDC, secrets KeyVault,
PostgreSQL, S3, DNS, messagerie, VPN, site web) dans une instance MiniCloud.
Adaptez `main.tf`, `variables.tf` et `terraform.tfvars` à votre propre
déploiement.

```bash
/opt/minicloud/current/bin/minicloud system provider install \
  --tfrc ~/.config/opentofu/minicloud.tfrc
export TF_CLI_CONFIG_FILE=~/.config/opentofu/minicloud.tfrc
cd examples/homelab
cp terraform.tfvars.example terraform.tfvars   # renseigner localement, ne pas commiter
tofu init && tofu fmt -check && tofu validate && tofu plan && tofu apply
```

Guide complet : [docs/examples/homelab.md](docs/examples/homelab.md).

## Développement

```bash
cd portal && npm ci && npm run check && npm run build && cd ..
go build -o /tmp/minicloud ./cmd/minicloud
go test ./... && go vet ./...
(cd provider-opentofu && go test ./... && go vet ./...)
./scripts/ci_local.sh
```

La CI GitHub (`.github/workflows/ci.yml`) exécute `prek` et
`scripts/ci_local.sh`. Le pipeline de sécurité (`.github/workflows/security.yml`)
couvre Gitleaks, Semgrep OWASP/secrets/Go/Python/JS/TS, `govulncheck`,
`npm audit`, `actionlint`, ShellCheck et Trivy.

Le dépôt utilise **prek** pour les hooks Git (pre-commit rapides et CI locale
complète en pre-push) :

```bash
make hooks                 # active les hooks pre-commit + pre-push
prek run --all-files       # hooks rapides sur tous les fichiers
./scripts/ci_local.sh      # CI locale complète (identique GitHub Actions)
```

Le graphe de code Graphify est maintenu dans `graphify-out/` (`make graphify-update`
ou `graphify update .`). Voir `AGENTS.md` pour les règles d'utilisation.
