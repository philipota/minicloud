# MiniCloud — documentation

MiniCloud est un control plane homelab générique écrit en **Go**, livré avec :

- un serveur unique `cloudd` (API REST, portail web embarqué, contrôleur de
  réconciliation, DNS autoritaire et ingress TLS/ACME optionnels) ;
- un CLI unifié `minicloud` pour l'API, l'identité, les secrets, le coffre
  natif, les releases et le cycle de vie local ;
- un provider OpenTofu `minicloud/minicloud` en Go ;
- un exemple OpenTofu séparé en deux couches
  [`examples/homelab/`](../examples/homelab/README.md) (`bootstrap/` hôte +
  `platform/` tenant) servant de déploiement d'exemple officiel.

## Guides

| Guide | Contenu |
| --- | --- |
| [Guide complet en images](guide-produit-homelab.md) | Visite visuelle du produit et du homelab : catalogue complet des 15 types publics, services communs/partagés, MiniCloud Database Studio déployé, ressources du homelab, services non utilisés et captures réelles référencées |
| [Administration](administration.md) | Installation, releases, update/rollback, systemd, DNS/ingress/ACME, identité/RBAC, secrets, sauvegardes, diagnostic |
| [Utilisation](usage.md) | Connexion CLI, portail, API, provider OpenTofu, secrets et exemples de commandes |
| [Exemple homelab](examples/homelab.md) | Déploiement pas-à-pas en deux couches (`bootstrap/` hôte puis `platform/` tenant), credentials discovery, exploitation, sauvegardes, limites et suppression |
| [Inventaire services et homelab](reference/services-homelab-inventory.md) | Inventaire factuel : catalogue, alias legacy, services plateforme/partagés, ressources HCL utilisées et non utilisées, routes portail |
| [Migration vendor-neutral](operations/migration-vendor-neutral.md) | Correspondances ancien → nouveau pour CLI, OpenTofu, portail, chemins API, audit, clé DNS persistée et contrat MSI/MSAL |
| [MiniCloud Database Studio](operations/libredb-studio.md) | Service LibreDB Studio déployé par MiniCloud (`dbstudio/studio` + PostgreSQL de gouvernance) : RBAC, connexions SQL en lecture seule, scellement lsb1, révocation, audit et exploitation |

## Carte du dépôt

| Chemin | Rôle |
| --- | --- |
| `cmd/`, `internal/`, `sdk/` | Produit MiniCloud : `cloudd`, `minicloud`, `cloudctl`, logique control plane et SDK Go |
| `portal/` | Portail SvelteKit embarqué dans `cloudd` |
| `provider-opentofu/` | Provider OpenTofu `minicloud/minicloud` |
| `examples/homelab/` | Exemple OpenTofu : `bootstrap/` (hôte) et `platform/` (tenant complet) |
| `docs/` | Documentation produit et exemple homelab |
| `docs/screenshots/minicloud-*.png` | Captures réelles du portail et du CLI |

## Démarrage rapide

Prérequis : Go 1.27 pour compiler depuis les sources, Node 22 uniquement pour
construire les assets du portail (aucun runtime Node en production), Linux avec
systemd et Podman (sans dépendance Quadlet ; Podman secrets) pour le service
géré et les conteneurs (les flags `--no-systemd --no-start` permettent une
installation locale sans root).

```bash
# Depuis la racine du dépôt
# 1. Construire le portail (assets embarqués) puis le CLI
(cd portal && npm ci && npm run check && npm run build)
go build -o /tmp/minicloud ./cmd/minicloud

# 2. Construire une release versionnée et ses checksums
/tmp/minicloud release build --version 0.1.0 --output dist --source-dir .

# 3. Installer MiniCloud dans /opt/minicloud avec état /var/lib/minicloud
sudo /tmp/minicloud system install \
  --archive dist/minicloud-0.1.0-linux-amd64.tar.gz \
  --state-dir /var/lib/minicloud --listen 127.0.0.1:8443 \
  --public-url https://cloud.example.test
sudo /opt/minicloud/current/bin/minicloud system status

# 4. Installer le provider OpenTofu dans un miroir local
/opt/minicloud/current/bin/minicloud system provider install --tfrc ~/.config/opentofu/minicloud.tfrc
export TF_CLI_CONFIG_FILE=~/.config/opentofu/minicloud.tfrc
```

Le CLI installé est `/opt/minicloud/current/bin/minicloud` (ajoutez ce répertoire
au `PATH` pour utiliser `minicloud` ; sous `sudo`, utilisez le chemin complet).

La première installation initialise la base du control plane choisie via
`--database` (SQLite par défaut, MariaDB/PostgreSQL managés locaux ou bases
externes MariaDB/PostgreSQL/TiDB), la clé maîtresse et `setup.token`, puis
affiche le `setupToken` **une seule fois**. Échangez-le via
`POST /api/v1/setup` pour créer le tenant, l'administrateur et le service
principal `owner` (voir [Administration](administration.md#5-premier-démarrage-et-administration)).
Les installations suivantes ne réimpriment pas le jeton et ne détruisent jamais
l'état existant.

## Principes

- **Go pur** : backend, CLI, installateur/metteur à jour, provider, packaging
  d'archive et client GitHub sont en Go. Le portail SvelteKit est compilé au
  build et embarqué dans `cloudd` ; le homelab reste du HCL OpenTofu.
- **Sécurité par défaut** : état et sauvegardes `0700`, fichiers de secrets et
  configuration `0600`, sessions HttpOnly, CSRF, confirmation/`--yes` pour les
  suppressions destructrices, secrets KeyVault chiffrés AES-GCM et jamais
  réexposés dans les sorties.
- **Contrats stables** : l'API est versionnée sous `/api/v1`, `cloudctl` reste
  un shim de compatibilité pour `minicloud system bootstrap|backup|restore`, et
  les anciens types de ressources restent résolus comme alias.
- **Aucun fournisseur cloud commercial imposé** : le vocabulaire, l'API, le
  portail et cette documentation décrivent uniquement MiniCloud et ses
  contrats.

## Vérifications de développement

```bash
go test ./... && go vet ./...
(cd provider-opentofu && go test ./... && go vet ./...)
(cd portal && npm run check && npm run build)
for d in examples/homelab/bootstrap examples/homelab/platform; do
  (cd "$d" && tofu fmt -check -diff && tofu validate)
done
./scripts/ci_local.sh
graphify update .
```

La CI GitHub (`.github/workflows/ci.yml`) exécute `prek` puis
`scripts/ci_local.sh`. Le pipeline de sécurité
(`.github/workflows/security.yml`) lance Gitleaks, Semgrep (OWASP Top 10,
secrets, Go/Python/JS/TS), `govulncheck`, `npm audit`, `actionlint`,
ShellCheck et Trivy filesystem/misconfig.

Les captures du portail et du CLI sont regroupées dans
[`screenshots/`](screenshots/) et intégrées dans les guides.
