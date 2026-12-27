# MiniCloud

[![CI](https://github.com/philipota/minicloud/actions/workflows/ci.yml/badge.svg)](https://github.com/philipota/minicloud/actions/workflows/ci.yml)
[![Security](https://github.com/philipota/minicloud/actions/workflows/security.yml/badge.svg)](https://github.com/philipota/minicloud/actions/workflows/security.yml)
[![Docs](https://github.com/philipota/minicloud/actions/workflows/pages.yml/badge.svg)](https://philipota.github.io/minicloud/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

MiniCloud est un control plane homelab générique écrit en **Go** : tenants,
projets, resource groups, ressources génériques, opérations asynchrones, RBAC
hiérarchique, secrets chiffrés, réglages versionnés, audit, API REST/OpenAPI,
portail web embarqué, DNS/ingress TLS/ACME et cycle de vie
`install`/`update`/`rollback`.

La documentation complète est publiée sur
**[https://philipota.github.io/minicloud/](https://philipota.github.io/minicloud/)**.

> **Statut du projet — bêta**
>
> MiniCloud est en cours de durcissement (audit architecture/sécurité et
> corrections en cours). Ne l'exposez pas directement sur Internet sans revue
> de sécurité adaptée, sauvegardes testées et moindre privilège RBAC. Le
> déploiement de référence reste un homelab ou un environnement interne
> contrôlé.

Le dépôt contient :

- **MiniCloud** (`cmd/`, `internal/`, `portal/`, `provider-opentofu/`, `sdk/`) :
  le produit, son CLI `minicloudctl`, son serveur `minicloudd`, son portail SvelteKit
  embarqué et le provider OpenTofu `minicloud/minicloud` ;
- **`examples/homelab/`** : un exemple OpenTofu en deux couches
  (`bootstrap/` pour l'hôte et `platform/` pour tout le tenant), à adapter pour
  votre propre usage ;
- **`branding/`** : logo MiniCloud (SVG, PNG multi-tailles et ICO 7 tailles) ;
- **`docs/`** : documentation produit et guides.

## Documentation

- [Index de la documentation](docs/README.md) · [site publié](https://philipota.github.io/minicloud/)
- **Par rôle** : [Architectes](docs/roles/architects.md) ·
  [Ops & exploitation](docs/roles/ops.md) ·
  [Développeurs](docs/roles/developers.md)
- **Tutoriels pratiques** : [Installer MiniCloud](docs/tutorials/installation.md) ·
  [Administrer et exploiter](docs/tutorials/operations.md) ·
  [Développer et contribuer](docs/tutorials/developers.md)
- **Architecture** : [vue d'ensemble](docs/architecture-overview.md) ·
  [référence technique détaillée](docs/architecture.md) ·
  [intégration et jobs récurrents](docs/architecture-integration.md)
- [Administration](docs/administration.md) : installation, releases,
  update/rollback, systemd, DNS/ingress/ACME, identité/RBAC, secrets,
  sauvegardes, diagnostic
- [Utilisation](docs/usage.md) : CLI, portail, API, provider OpenTofu, secrets
- [Exemple homelab](docs/examples/homelab.md) : guide pas-à-pas d'utilisation du
  projet [`examples/homelab/`](examples/homelab/README.md)
- **Clients API** : [Python, Java, C#, Go et TypeScript](docs/examples/api-clients.md)
  avec sources dans [`examples/clients/`](examples/clients/README.md)
- **Projet** : [Licence MIT](LICENSE) · [Sécurité](SECURITY.md) ·
  [Contribuer](CONTRIBUTING.md)

## Démarrage rapide

Prérequis : Go 1.27+ pour compiler depuis les sources, Node 22 uniquement pour
construire les assets du portail (aucun runtime Node en production), Linux avec
systemd et Podman (sans dépendance Quadlet ; Podman secrets) pour le service
géré et les conteneurs (les flags `--no-systemd --no-start` permettent une
installation locale sans root).

```bash
# Portail embarqué + CLI
(cd portal && npm ci && npm run check && npm run build)
go build -o /tmp/minicloudctl ./cmd/minicloudctl

# Release versionnée (archive + checksums)
/tmp/minicloudctl release build --version 0.1.0 --output dist --source-dir .

# Installation système dans /opt/minicloud avec état /var/lib/minicloud
sudo /tmp/minicloudctl system install \
  --archive dist/minicloud-0.1.0-linux-amd64.tar.gz \
  --state-dir /var/lib/minicloud --listen 127.0.0.1:8443 \
  --public-url https://cloud.example.test
sudo /opt/minicloud/current/bin/minicloudctl system status

# Provider OpenTofu dans un miroir local
/opt/minicloud/current/bin/minicloudctl system provider install \
  --tfrc ~/.config/opentofu/minicloud.tfrc
export TF_CLI_CONFIG_FILE=~/.config/opentofu/minicloud.tfrc
```

Ajoutez `/opt/minicloud/current/bin` au `PATH` si vous préférez appeler
`minicloudctl` directement (`sudo` n'hérite généralement pas de votre `PATH`).

Le premier démarrage affiche un `setupToken` à échanger une seule fois via
`POST /api/v1/setup` pour créer le tenant, l'administrateur et le service
principal `owner` ; voir
[Administration](docs/administration.md#5-premier-démarrage-et-administration).

### Releases

- Tags **MiniCloud** : `minicloud-v<version>` (workflow
  `.github/workflows/minicloud-release.yml`).
- Assets : `minicloud-<version>-linux-<arch>.tar.gz` et
  `minicloud-SHA256SUMS`.
- Installation/mise à jour/rollback : `minicloudctl system install|update|rollback|status`.

### Portail et captures

Le portail SvelteKit est compilé au build et embarqué dans `minicloudd` (aucun
runtime Node en production). Captures réelles du portail et du CLI :
[`docs/screenshots/minicloud-*.png`](docs/screenshots/).

### Principes techniques

- **Go pur** : backend, CLI, installateur/metteur à jour, provider, packaging
  d'archive et client GitHub Releases ; exceptions : portail SvelteKit embarqué
  au build et HCL OpenTofu pour l'exemple.
- **Runtime conteneur Podman** : unités systemd générées par MiniCloud avec
  `podman run` en avant-plan et Podman secrets natifs ; backend d'exécution
  `local-systemd-podman` uniquement (le mode k3s est un brouillon non supporté,
  voir [docs/drafts/k3s-multinode.md](docs/drafts/k3s-multinode.md)).
- **Bases du control plane** : SQLite local multi-processus, MariaDB/PostgreSQL
  managés locaux ou bases externes MariaDB/PostgreSQL/TiDB, via l'ORM typé Ent.
- **Coffre natif** : secret sets utilisateur chiffrés AES-256-GCM avec clé
  HKDF-SHA3-256, AAD contextuelle, rotation de clé, historique, audit sans
  valeurs et RBAC dédié (`/vault`, API `minicloudctl vault`).

## Exemple homelab

Le projet [`examples/homelab/`](examples/homelab/README.md) est un **exemple
officiel** d'utilisation du provider `minicloud/minicloud`, organisé en deux
couches OpenTofu :

- **`bootstrap/`** : installe MiniCloud sur l'hôte (`minicloud_host_installation`)
  et amorce le tenant, l'administrateur et le service principal
  (`minicloud_host_setup`). Les credentials du provider sont écrits en `0600`
  dans `provider-credentials.json` ;
- **`platform/`** : découvre automatiquement ces credentials via le bloc `host`
  du provider et déclare tout le tenant : identité, groupes, rôles, applications
  OIDC, secrets KeyVault, SQL (bases/comptes), S3 (buckets), DNS et
  enregistrements, Git/Forgejo (admin + OIDC), Drive, Notify + canal, Messaging,
  VPN + peers, Web statique et Container App avec fichiers, sauvegardes et
  réglages plateforme. Aucune étape de configuration applicative manuelle
  n'est requise.

```bash
/opt/minicloud/current/bin/minicloudctl system provider install \
  --tfrc ~/.config/opentofu/minicloud.tfrc
export TF_CLI_CONFIG_FILE=~/.config/opentofu/minicloud.tfrc

cd examples/homelab/bootstrap
cp terraform.tfvars.example terraform.tfvars   # adapter l'hôte, ne pas commiter de secret
tofu init && tofu fmt -check && tofu validate && tofu plan && tofu apply

cd ../platform
cp terraform.tfvars.example terraform.tfvars   # secrets via TF_VAR_* ou localement
tofu init && tofu fmt -check && tofu validate && tofu plan && tofu apply
```

Guide complet : [docs/examples/homelab.md](docs/examples/homelab.md).

## Développement

```bash
cd portal && npm ci && npm run check && npm run build && cd ..
go build -o /tmp/minicloudctl ./cmd/minicloudctl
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

## Documentation publiée (GitHub Pages)

Le site est construit avec **MkDocs Material** à partir de `docs/` :

```bash
python3 -m pip install -r requirements-docs.txt
mkdocs build --strict
mkdocs serve
```

Le workflow GitHub Actions [`.github/workflows/pages.yml`](.github/workflows/pages.yml)
déploie automatiquement le site sur GitHub Pages à chaque push sur `main`.
Dans les réglages du dépôt, activez **Settings → Pages → Build and deployment →
Source: GitHub Actions** pour autoriser la publication.

## Licence

MiniCloud est distribué sous licence **MIT** — voir [LICENSE](LICENSE).
Les contributions sont bienvenues ; lisez [CONTRIBUTING.md](CONTRIBUTING.md) et
signalez toute vulnérabilité via [SECURITY.md](SECURITY.md).
