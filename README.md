# arp-homelab

Ce dépôt contient trois ensembles clairement séparés :

1. **MiniCloud** (`cloud/`, `docs/minicloud/`) : produit Go générique de
   control plane homelab (API, portail embarqué, CLI `minicloud`, provider
   OpenTofu, ingress/DNS/TLS/ACME, identité, secrets, releases et cycle de vie
   install/update/rollback).
2. **Homelab** (`homelab/`) : projet OpenTofu spécifique au homelab, séparé du
   produit et servant d'exemple officiel d'utilisation de MiniCloud.
3. **Legacy** (racine historique : `portal/`, `scripts/`, `config/`,
   `quadlet/`, `host/`, `apps/`, `install*.sh`, workflows `v*`) : ancienne
   plateforme Podman/Quadlet conservée pour l'historique, non utilisée par
   MiniCloud/homelab et documentée uniquement comme legacy.

## MiniCloud

Documentation complète :

- [Index MiniCloud](docs/minicloud/README.md)
- [Guide d'administration](docs/minicloud/administration.md) : installation,
  releases, update/rollback, DNS/ingress/ACME, identité/RBAC, KeyVault,
  sauvegardes, diagnostic
- [Guide d'utilisation](docs/minicloud/usage.md) : CLI, portail, API, provider
  OpenTofu
- [Implémentation du homelab](docs/minicloud/homelab.md)

Démarrage rapide :

```bash
# Depuis la racine du dépôt : portail embarqué + tests + release Go
(cd cloud/portal && npm ci && npm run check && npm run build)
(cd cloud && go test ./... && go vet ./...)
(cd cloud/provider-opentofu && go test ./... && go vet ./...)
go build -C cloud -o /tmp/minicloud ./cmd/minicloud
/tmp/minicloud release build --version 0.1.0 --output dist --source-dir cloud

# Installation système (root/systemd) ou locale
sudo /tmp/minicloud system install \
  --archive dist/minicloud-0.1.0-linux-amd64.tar.gz \
  --state-dir /var/lib/minicloud --listen 127.0.0.1:8443 \
  --public-url https://cloud.example.test

# Le CLI installé vit sous /opt/minicloud/current/bin/minicloud
sudo /opt/minicloud/current/bin/minicloud system status
/opt/minicloud/current/bin/minicloud system provider install --tfrc ~/.config/opentofu/minicloud.tfrc
```

Ajoutez `/opt/minicloud/current/bin` au `PATH` si vous préférez appeler
`minicloud` directement (`sudo` n'hérite généralement pas de votre `PATH`).

Le premier démarrage affiche un `setupToken` à échanger une seule fois via
`POST /api/v1/setup` ; voir [Administration](docs/minicloud/administration.md#premier-démarrage).

### Releases

- Tags **MiniCloud** : `minicloud-v<version>` (workflow
  `.github/workflows/minicloud-release.yml`).
- Assets : `minicloud-<version>-linux-<arch>.tar.gz` et
  `minicloud-SHA256SUMS`.
- Les tags `v*` restent réservés aux releases de l'ancienne plateforme legacy.

### Portail et captures

Le portail SvelteKit est compilé au build et embarqué dans `cloudd` (aucun
runtime Node en production). Captures réelles du portail et du CLI :
`docs/screenshots/minicloud-*.png`.

### Principes techniques

- Go pur pour le backend, le CLI, l'installateur/metteur à jour, le packaging,
  le provider OpenTofu et le client GitHub Releases.
- Exceptions actées : portail SvelteKit embarqué au build et HCL OpenTofu pour
  le homelab.
- `minicloud system install|update|rollback|status|provider install` :
  archives vérifiées SHA-256, `releases/<version>`, liens `current`/`previous`,
  `install.json` `0600`, unité systemd root, snapshot cohérent avant update,
  healthcheck `/healthz`, rollback automatique en cas d'échec.
- `cloudd` lit `bootstrap.json` (`listenAddr`, DNS, ingress, ACME/TLS,
  `publicIP`), démarre le DNS autoritaire et l'ingress dynamique, et résout les
  `spec.host` publics.
- **Coffre natif** : secret sets utilisateur chiffrés AES-256-GCM avec clé
  HKDF-SHA3-256, AAD contextuelle, rotation de clé, historique, audit sans
  valeurs et RBAC dédié (`vault/read|write|reveal`), accessible via `/vault`,
  l'API et `minicloud vault`.
- `cloudctl` reste un shim de compatibilité pour
  `bootstrap`/`backup`/`restore`.

## Homelab (projet OpenTofu séparé)

Le projet [`homelab/`](homelab/README.md) déploie dans MiniCloud :

- données : SQL PostgreSQL, S3, KeyVault, DNS interne ;
- applications/services : Git (Forgejo), Drive, Notify natif,
  EventBroker/MQTT, VPN, Web statique ;
- coffre natif MiniCloud pour les secret sets utilisateur (`/vault`,
  `minicloud vault`) avec chiffrement AEAD, rotation de clé et historique ;
- identité 100 % MiniCloud : groupes `admins`/`users`, rôle `homelab-reader`,
  attributions RBAC, application OIDC `forgejo`, rôle applicatif et mapping
  groupe → rôle ;
- secrets KeyVault déclarés par Terraform (`minicloud_vault_secret`).

Aucun Authelia, LLDAP ou portail legacy n'est déployé par le homelab.

```bash
/opt/minicloud/current/bin/minicloud system provider install --tfrc ~/.config/opentofu/minicloud.tfrc
export TF_CLI_CONFIG_FILE=~/.config/opentofu/minicloud.tfrc
cd homelab
cp terraform.tfvars.example terraform.tfvars   # renseigner localement, ne pas commiter
tofu init && tofu validate && tofu plan
tofu apply
```

Guide pas-à-pas, identité, exploitation, limites et suppression :
[docs/minicloud/homelab.md](docs/minicloud/homelab.md).

## Legacy — ancienne plateforme Python/Podman/Quadlet

> **Legacy uniquement.** Cette section décrit l'ancienne plateforme racine
> conservée pour l'historique. Elle n'est pas utilisée par MiniCloud ni par le
> projet `homelab/` et n'est pas requise pour les déployer. Ne pas confondre
> ses tags/releases `v*`, son portail `portal/` ou ses documentations avec
> MiniCloud.

- Dossiers historiques : `quadlet/`, `config/`, `portal/`, `scripts/`, `host/`,
  `apps/`, `tests/`, `install.sh`, `install-release.sh`.
- Documentation legacy : [`docs/architecture.md`](docs/architecture.md),
  [`docs/operations.md`](docs/operations.md),
  [`docs/runbook-cutover.md`](docs/runbook-cutover.md),
  [`docs/external-apps.md`](docs/external-apps.md),
  [`docs/archify/README.md`](docs/archify/README.md).
- Workflow legacy : `.github/workflows/ci.yml` et
  `.github/workflows/release.yml` (tags `v*`, archive
  `arp-homelab-<version>.tar.gz`).
- Captures legacy : `docs/screenshots/portal-*.png` (les captures MiniCloud
  sont `docs/screenshots/minicloud-*.png`).

Commandes historiques (non MiniCloud) : `./install.sh`, `./install-release.sh`,
`make status`, `make doctor`, `make check`. Les secrets locaux legacy restent
hors Git ; ne les mélangez pas avec l'état MiniCloud (`/var/lib/minicloud`).

## Développement et hooks prek

Le dépôt utilise **prek** pour les hooks Git (pre-commit rapides et CI locale complète en pre-push) :

```bash
make hooks                 # active les hooks pre-commit + pre-push
prek run --all-files       # hooks rapides sur tous les fichiers
./scripts/ci_local.sh      # CI locale complète (identique GitHub Actions)
```

## Graphe de code (Graphify)

Le dépôt utilise Graphify pour interroger le code par graphe
(`graphify-out/`). Voir les commandes `make graphify` / `graphify update .`
dans les sections historiques et `AGENTS.md` ; le graphe couvre MiniCloud, le
homelab et le legacy.
