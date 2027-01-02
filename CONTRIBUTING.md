# Contribuer à MiniCloud

Merci de contribuer ! Le projet est distribué sous licence MIT (voir
[LICENSE](LICENSE)).

## Prérequis de développement

- Podman et `make`/bash : **toutes** les toolchains de build, test, documentation
  et validation sont exécutées depuis des images OCI épinglées dans
  `scripts/oci-toolchains.env` (Go 1.27.5, Node 22, Bun 1.5, Python 3.12,
  OpenTofu 1.13.14, MkDocs Material 9, ShellCheck 0.10.0, prek 0.6.2) ;
  aucun Go/Node/npm/Python/MkDocs/OpenTofu/prek local n'est requis ;
- Linux avec `systemd` et `podman` pour le runtime local et les tests/essais ;
- le provider OpenTofu et `examples/homelab/` sont testés/validés dans les
  images OCI Go et OpenTofu.

## Mise en route

```bash
git clone https://github.com/philipota/minicloud.git
cd minicloud

# Portail embarqué (image OCI Node épinglée via Podman)
make portal-install portal-check portal-build

# CLI / serveur (image OCI Go)
make build
make test
make vet

# Provider OpenTofu (image OCI Go)
make provider-test

# CI locale complète (recommandée avant toute PR, toutes toolchains OCI)
make ci
```

Hooks locaux optionnels avec `prek` :

```bash
make hooks
make prek-run
```

Le pre-push et la CI exécutent `scripts/ci_local.sh` et le scan anti-secrets.
Le site de documentation se construit séparément :

```bash
make docs-build   # image OCI mkdocs-material épinglée via Podman
```

## Organisation du dépôt

| Chemin | Contenu |
| --- | --- |
| `cmd/` | binaires `minicloudd` (daemon), `minicloudctl` (CLI), `minicloud-sidecar` (MSI/TLS) |
| `internal/` | control plane, API, auth/OIDC, RBAC, secrets, PKI, runtime, DNS/ingress, sauvegardes, providers |
| `portal/` | portail SvelteKit compilé et embarqué dans `minicloudd` |
| `provider-opentofu/` | provider OpenTofu `minicloud/minicloud` (module Go séparé) |
| `sdk/go/minicloudauth/` | client d'authentification Go |
| `examples/` | exemple homelab OpenTofu, exemples MSI Python/Node, clients API multilingues |
| `docs/` | documentation produit publiée aussi sur GitHub Pages |
| `scripts/` | CI locale, scan secrets, sonde MSAL réelle |

## Conventions de contribution

- Une modification de comportement doit venir avec ses tests (Go et/ou
  provider) et, si nécessaire, une mise à jour de la documentation.
- Ne commitez **jamais** de secret, clé privée, `terraform.tfstate`, fichier
  `.env` réel ou capture contenant une donnée sensible.
- Respectez les contrats de service et le vocabulaire neutre de MiniCloud :
  les backends internes ne sont pas exposés dans le catalogue public.
- Pour une ressource ou une surface d'administration, gardez la parité
  API/CLI/portail/OpenTofu lorsque cela s'applique.
- Les messages de commit décrivent l'intention ; les PR doivent résumer le
  pourquoi, les changements et les validations exécutées.
- Les nouveaux exemples doivent être autonomes, sans secret réel, et
  exécutables avec des variables d'environnement neutres `MINICLOUD_*`.

## Signaler un problème

- Bug ou proposition : ouvrez une issue en décrivant le contexte, la version et
  les étapes de reproduction.
- Faille de sécurité : suivez [SECURITY.md](SECURITY.md), pas d'issue publique.

En contribuant, vous acceptez que votre contribution soit publiée sous la
licence MIT du projet.
