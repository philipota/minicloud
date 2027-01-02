# MiniCloud — documentation

**Control plane homelab générique en Go**, avec API REST/OpenAPI, portail web
embarqué, CLI, provider OpenTofu, identité OIDC/RBAC, secrets chiffrés,
runtime conteneur Podman (`local-systemd-podman`), DNS/ingress TLS/ACME et sauvegardes vérifiables.

![Portail MiniCloud — vue d'ensemble](screenshots/minicloud-overview.png)

!!! info "Documentation en ligne"
    Ce site est publié automatiquement depuis la branche `main` sur
    <https://philipota.github.io/minicloud/>. Le code source, les releases et
    les issues sont sur <https://github.com/philipota/minicloud>.

## Choisir votre parcours

| Vous êtes… | Commencez ici | Ensuite |
| --- | --- | --- |
| **Architecte** | [Vue d'ensemble architecturale](architecture-overview.md) et [parcours architecte](roles/architects.md) | [Référence technique](architecture.md), [matrices de compatibilité](compatibility/cloud-sdk-matrix.md), [limites](architecture-overview.md#12-limites-et-evolutions) |
| **Ops / SRE** | [Installer MiniCloud](tutorials/installation.md) puis [administrer et exploiter](tutorials/operations.md) | [Parcours ops](roles/ops.md), [administration complète](administration.md), [santé](operations/health.md), [exemple homelab](examples/homelab.md) |
| **Développeur** | [Développer et contribuer](tutorials/developers.md) | [Parcours développeur](roles/developers.md), [clients API](examples/api-clients.md), [utilisation CLI/API/OpenTofu](usage.md), [CONTRIBUTING](https://github.com/philipota/minicloud/blob/main/CONTRIBUTING.md) |

## Ce que fournit MiniCloud

- **Hiérarchie cloud générique** : `Tenant → Souscription → Projet →
  Resource group → Ressource`, avec opérations asynchrones, quotas, verrous,
  audit et RBAC hiérarchique.
- **MiniCloud Identity** : fournisseur OIDC intégré par tenant (PKCE, refresh
  rotatif, `client_credentials`, `private_key_jwt`, MFA TOTP), groupes portant
  les rôles plateforme et applicatifs (admin global `admins`/`owner`, `users`
  sans accès partagé par défaut, `requiredPermission` appliquée à
  `/authorize`), identités managées système/user-assigned et credentials fédérés.
- **Ressources et services** : SQL PostgreSQL/MariaDB, cache, stockage objet,
  messagerie, DNS, **KeyVault unifié** (coffres plateforme, ressources et
  internes ; écran **Coffres & clés** `/vault`), Transit, enveloppe
  post-quantique, Git privé par défaut, Drive (`drive.<domain>`), Notify, VPN,
  Web statique, Container App et Database Studio. **MiniCloud Chat** et
  **MiniCloud Message Broker** exposent des interfaces simples (copie/QR,
  guides, SSO/credentials) avec liens d'administration réservés aux admins ;
  **MiniCloud Meet** propose la modération native du lobby et l'expiration
  automatique. Le portail propose les thèmes sombre, clair et auto, y compris
  pour le plan logique d'architecture.
- **Runtime** : pods Podman gérés par systemd (`local-systemd-podman`), avec
  sidecars MSI et TLS, secrets Podman et volumes persistants. Le mode k3s
  n'est pas supporté actuellement ; les pistes sont conservées dans les
  [brouillons](drafts/k3s-multinode.md).
- **Sécurité** : secrets chiffrés AES-GCM, clé maître et sauvegardes `0600`,
  PKI interne ECDSA, TLS/ACME, revocation/introspection des jetons, moindre
  privilège RBAC, audit sans valeurs sensibles.
- **Déclaratif** : provider OpenTofu `minicloud/minicloud` et exemple homelab
  en deux couches (`bootstrap/` hôte + `platform/` tenant).

## Démarrage local en quelques minutes

Prérequis : Podman (et `make`/bash) pour exécuter **toutes** les toolchains
depuis des images OCI épinglées (`scripts/oci-toolchains.env` : Go, Node,
Python, OpenTofu, MkDocs Material, ShellCheck, prek), Linux avec systemd/Podman
pour le runtime complet. Pour un essai sans root :

```bash
# 1. Construire le portail embarqué via l'image OCI Node épinglée
make portal-install portal-build

# 2. Construire le CLI via l'image OCI Go
make build   # binaires dans /tmp/minicloudctl, /tmp/minicloudd, /tmp/minicloud-sidecar

# 3. Démarrer un état local de développement (sans systemd)
/tmp/minicloudctl system bootstrap \
  --state-dir /tmp/minicloud-dev --listen 127.0.0.1:8443

# 4. Dans un autre terminal, lancer le serveur
go run ./cmd/minicloudd --state-dir /tmp/minicloud-dev
```

Le bootstrap affiche un `setupToken` unique. Échangez-le avec
`POST /api/v1/setup` (voir le [tutoriel d'installation](tutorials/installation.md)),
puis ouvrez <http://127.0.0.1:8443/> ou utilisez le CLI.

## Exemples de code

Clients API complets, sans secret en dur, avec les variables neutres
`MINICLOUD_URL`, `MINICLOUD_TENANT`, `MINICLOUD_CLIENT_ID` et
`MINICLOUD_CLIENT_SECRET` :

| Langage | Exemple | Documentation |
| --- | --- | --- |
| **Python** | [`examples/clients/python/client.py`](https://github.com/philipota/minicloud/blob/main/examples/clients/python/client.py) | [Client Python](examples/api-clients.md#python) |
| **Java 17+** | [`examples/clients/java/`](https://github.com/philipota/minicloud/blob/main/examples/clients/java/README.md) | [Client Java](examples/api-clients.md#java) |
| **C# / .NET 8** | [`examples/clients/csharp/`](https://github.com/philipota/minicloud/blob/main/examples/clients/csharp/README.md) | [Client C#](examples/api-clients.md#c-net) |
| **Go** | [`examples/clients/go/main.go`](https://github.com/philipota/minicloud/blob/main/examples/clients/go/main.go) | [Client Go](examples/api-clients.md#go) |
| **TypeScript** | [`examples/clients/typescript/client.ts`](https://github.com/philipota/minicloud/blob/main/examples/clients/typescript/client.ts) | [Client TypeScript](examples/api-clients.md#typescript) |

Exemples Managed Identity dans un pod (sidecar MSI + MSAL) :
[Python](https://github.com/philipota/minicloud/tree/main/examples/python/msi_mariadb)
et [Node](https://github.com/philipota/minicloud/tree/main/examples/node/msi-client).

Exemples réels prêts à livrer pour toutes les stacks (Python, Go, Java
Spring Boot/Quarkus, Kotlin Ktor/Spring Boot/Quarkus, Rust, .NET, Node, Bun,
Next.js, Hugo, OCI générique) : [`examples/pipelines-apps/`](https://github.com/philipota/minicloud/tree/main/examples/pipelines-apps/README.md).

## Documentation de référence

- [Architecture — vue d'ensemble](architecture-overview.md) : composants,
  flux, modèle de données, runtime, identité, réseau, sécurité et limites.
- [Architecture — référence détaillée](architecture.md) : inventaire exhaustif
  des capacités, contrats et choix d'implémentation.
- [Intégration des services et jobs récurrents](architecture-integration.md) :
  schémas du socle `ServiceController`/`IntegrationAdapter`, scheduler
  persistant, tombstones, auto-réparation, API/CLI/portail des jobs.
- [Architecture MSI](architecture-msi.md) : schéma et séquence du conteneur
  technique MSI dans le pod, des certificats et des jetons courts.
- [Administration](administration.md) : installation, mises à jour,
  sauvegardes, DNS/TLS/ACME, identité, coffre, diagnostic.
- [Utilisation](usage.md) : CLI, portail, API, provider OpenTofu.
- [Guide produit en images](guide-produit-homelab.md) : visite guidée du
  portail et des ressources avec captures réelles.
- [Exemple homelab](examples/homelab.md) : déploiement complet en deux couches
  OpenTofu.
- [Brouillon k3s multi-nœuds](drafts/k3s-multinode.md) : réflexions et pistes
  exploratoires, **non supportées** à ce stade.

## Projet et communauté

- [Licence MIT](https://github.com/philipota/minicloud/blob/main/LICENSE)
- [Politique de sécurité](https://github.com/philipota/minicloud/blob/main/SECURITY.md)
- [Contribuer](https://github.com/philipota/minicloud/blob/main/CONTRIBUTING.md)
- [Code source](https://github.com/philipota/minicloud)

---

# Index détaillé et démarrage rapide

MiniCloud est un control plane homelab générique écrit en **Go**, livré avec :

- un serveur unique `minicloudd` (API REST, portail web embarqué, contrôleur de
  réconciliation, DNS autoritaire et ingress TLS/ACME optionnels) ;
- un CLI unifié `minicloudctl` pour l'API, l'identité, les secrets, le coffre
  natif, les releases et le cycle de vie local ;
- un provider OpenTofu `minicloud/minicloud` en Go ;
- un exemple OpenTofu séparé en deux couches
  [`examples/homelab/`](../examples/homelab/README.md) (`bootstrap/` hôte +
  `platform/` tenant) servant de déploiement d'exemple officiel.

## Par rôle

| Parcours | Contenu |
| --- | --- |
| [Architecte](roles/architects.md) | Topologies, choix structurants, frontières de sécurité, check-list d'architecture |
| [Ops & exploitation](roles/ops.md) | Routine d'exploitation, cycle de vie, incidents, supervision, runbook sécurité |
| [Développeur](roles/developers.md) | Carte du code, boucle de dev, API, extension, tests, conventions |

## Tutoriels pratiques

| Tutoriel | Contenu |
| --- | --- |
| [Installer MiniCloud](tutorials/installation.md) | Prérequis, installation locale ou système, setup, CLI, première ressource, provider OpenTofu |
| [Administrer et exploiter](tutorials/operations.md) | Santé, update/rollback, backups/restauration, identité, secrets, PKI/DNS/TLS, incidents |
| [Développer et contribuer](tutorials/developers.md) | Build local, serveur de dev, tests, API, ajout de provider, docs, release |
| [Clients API — Python, Java, C#, Go, TypeScript](examples/api-clients.md) | Exemples exécutables et bonnes pratiques d'intégration REST |

## Guides

| Guide | Contenu |
| --- | --- |
| [Vue d'ensemble architecturale](architecture-overview.md) | Composants, flux, modèle multi-tenant, runtime, identité, réseau, sécurité et limites |
| [Référence technique](architecture.md) | Inventaire détaillé des capacités, contrats et choix d'implémentation |
| [Intégration des services et jobs](architecture-integration.md) | Socle générique SaaS/PaaS/natif, `ServiceController`, `IntegrationAdapter`, scheduler persistant, tombstones et jobs récurrents avec schémas |
| [Patrons d'intégration et schémas ops/dev](architecture-patterns.md) | Diagrammes Mermaid : architecture/flux requête, identité/groupes/rôles/OIDC, comptes partagés/`directory-sync`, KeyVault/projection/rotation/audit et patrons par service (Chat, Meet, Drive, Git, Notify, Broker, VPN, DBStudio) |
| [Guide complet en images](guide-produit-homelab.md) | Visite visuelle du produit et du homelab : catalogue complet des 16 types publics, services communs/partagés, MiniCloud Message Broker, MiniCloud Database Studio déployé, ressources du homelab, services non utilisés et captures réelles référencées |
| [Administration](administration.md) | Installation, releases, update/rollback, systemd, DNS/ingress/ACME, identité/RBAC, secrets, sauvegardes, diagnostic |
| [Utilisation](usage.md) | Connexion CLI, portail, API, provider OpenTofu, secrets et exemples de commandes |
| [Exemple homelab](examples/homelab.md) | Déploiement pas-à-pas en deux couches (`bootstrap/` hôte puis `platform/` tenant), credentials discovery, exploitation, sauvegardes, limites et suppression |
| [Inventaire services et homelab](reference/services-homelab-inventory.md) | Inventaire factuel : catalogue, alias legacy, services plateforme/partagés, ressources HCL utilisées et non utilisées, routes portail |
| [Migration vendor-neutral](operations/migration-vendor-neutral.md) | Correspondances ancien → nouveau pour CLI, OpenTofu, portail, chemins API, audit, clé DNS persistée et contrat MSI/MSAL |
| [MiniCloud Database Studio](operations/libredb-studio.md) | Service LibreDB Studio déployé par MiniCloud (`dbstudio/studio` + PostgreSQL de gouvernance) : RBAC, connexions SQL en lecture seule, scellement lsb1, révocation, audit et exploitation |
| [Sécurité du projet](../SECURITY.md) | Signalement privé des vulnérabilités et périmètre |
| [Contribuer](../CONTRIBUTING.md) | Prérequis, conventions, tests et processus de PR |

## Carte du dépôt

| Chemin | Rôle |
| --- | --- |
| `cmd/`, `internal/`, `sdk/` | Produit MiniCloud : `minicloudd`, `minicloudctl`, `minicloud-sidecar`, logique control plane et SDK Go |
| `portal/` | Portail SvelteKit embarqué dans `minicloudd` |
| `provider-opentofu/` | Provider OpenTofu `minicloud/minicloud` |
| `examples/homelab/` | Exemple OpenTofu : `bootstrap/` (hôte) et `platform/` (tenant complet) |
| `docs/` | Documentation produit et exemple homelab |
| `docs/screenshots/minicloud-*.png` | Captures réelles du portail et du CLI |

## Démarrage rapide

Prérequis : Podman pour exécuter toutes les toolchains depuis des images OCI
épinglées (`scripts/oci-toolchains.env` ; aucun Go/Node/npm/Python/MkDocs/
OpenTofu local requis, aucun runtime Node en production), Linux avec systemd et
Podman (sans dépendance Quadlet ; Podman secrets) pour le service géré et les
conteneurs (les flags `--no-systemd --no-start` permettent une installation
locale sans root).

```bash
# Depuis la racine du dépôt
# 1. Construire le portail (assets embarqués, image OCI Node) puis le CLI (image OCI Go)
make portal-install portal-check portal-build
make build

# 2. Construire une release versionnée et ses checksums
/tmp/minicloudctl release build --version 0.1.0 --output dist --source-dir .

# 3. Installer MiniCloud dans /opt/minicloud avec état /var/lib/minicloud
sudo /tmp/minicloudctl system install \
  --archive dist/minicloud-0.1.0-linux-amd64.tar.gz \
  --state-dir /var/lib/minicloud --listen 127.0.0.1:8443 \
  --public-url https://cloud.example.test
sudo /opt/minicloud/current/bin/minicloudctl system status

# 4. Installer le provider OpenTofu dans un miroir local
/opt/minicloud/current/bin/minicloudctl system provider install --tfrc ~/.config/opentofu/minicloud.tfrc
export TF_CLI_CONFIG_FILE=~/.config/opentofu/minicloud.tfrc
```

Le CLI installé est `/opt/minicloud/current/bin/minicloudctl` (ajoutez ce répertoire
au `PATH` pour utiliser `minicloudctl` ; sous `sudo`, utilisez le chemin complet).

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
  build et embarqué dans `minicloudd` ; le homelab reste du HCL OpenTofu.
- **Sécurité par défaut** : état et sauvegardes `0700`, fichiers de secrets et
  configuration `0600`, sessions HttpOnly, CSRF, confirmation/`--yes` pour les
  suppressions destructrices, secrets KeyVault chiffrés AES-GCM et jamais
  réexposés dans les sorties.
- **Contrats stables** : l'API est versionnée sous `/api/v1` et les anciens
  types de ressources restent résolus comme alias.
- **Aucun fournisseur cloud commercial imposé** : le vocabulaire, l'API, le
  portail et cette documentation décrivent uniquement MiniCloud et ses
  contrats.

## Vérifications de développement

```bash
make test
make vet
make provider-test
make portal-install portal-check portal-build portal-test
make example-format example-validate
make ci
graphify update .
```

Toutes ces toolchains (Go, Node, Bun, Python, OpenTofu, MkDocs, ShellCheck, prek)
sont exécutées via les images OCI épinglées de `scripts/oci-toolchains.env`.
La CI GitHub (`.github/workflows/ci.yml`) exécute les mêmes images OCI via
`scripts/ci_local.sh`. Le pipeline de sécurité
(`.github/workflows/security.yml`) lance Gitleaks, Semgrep (OWASP Top 10,
secrets, Go/Python/JS/TS), `govulncheck`, `npm audit`, `actionlint`,
ShellCheck et Trivy filesystem/misconfig.

Les captures du portail et du CLI sont regroupées dans
[captures du portail](screenshots/minicloud-overview.png) et intégrées dans les guides.
