# Chaîne d'approvisionnement des images OCI

MiniCloud applique une politique **stricte digest-only** : chaque image de
conteneur utilisée par le produit, les bases managées, les providers et les
exemples est référencée sous la forme `nom:tag@sha256:<64 hex>`. Un tag seul,
`latest` ou un digest malformé est refusé au niveau runtime, admission provider
et schéma de spécification (`container-app`, overrides d'image, images par
défaut).

## Politique et validation

- `internal/images/images.go` centralise les références par défaut.
- `runtime.ValidateImageRef` et `runtime.ValidateServiceSpec` exigent un digest
  SHA-256 valide ; `providers` applique le même contrôle avant tout déploiement.
- Le schéma JSON `image` des ressources impose le motif
  `...@sha256:[0-9a-fA-F]{64}`.
- `DefaultCorvusImagePinned` exige également un digest pour l'edge.
- Les tests CI vérifient toutes les constantes par défaut et le fait que les
  providers refusent une image non épinglée.

## Images épinglées

| Usage | Référence épinglée |
|---|---|
| Edge public (Corvus) | `ghcr.io/corvus-gateway/gateway:1.12.2@sha256:84d97daad8759dbeca34e343d501f727b20b6ed4c04cbe830720389c8a347550` |
| `web/static` et portail d'exemple (Caddy) | `docker.io/library/caddy:2.10-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d` |
| PostgreSQL 17 / 17-alpine | `docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57` · `docker.io/library/postgres:17-alpine@sha256:84962f84a57fd2e6333de040999ad81cb6497e10bbf428579955fec06c5db325` |
| MariaDB 11.4 | `docker.io/library/mariadb:11.4@sha256:a106fece95d9c406df814614fb6c7922df0687a04b38810c794223e12758eca0` |
| Valkey 8 | `docker.io/valkey/valkey:8@sha256:77155c89fcd7fd7a2c129f308630ca0807dc152b913897c7b03e5cfc29197dc0` |
| Memcached 1.6 | `docker.io/library/memcached:1.6@sha256:7556bda7586467eb8af585e31bb15d105885ca3aab93e4f60c05178e3ca733ea` |
| ActiveMQ Artemis 2.57.0 | `docker.io/apache/artemis:2.57.0@sha256:e9e3b52cc887c571f5966dc4b9a5c179e2b686bedde90a687290e144ce4b02bc` |
| MinIO `RELEASE.2025-09-07T16-13-09Z` | `docker.io/dappros/minio:RELEASE.2025-09-07T16-13-09Z@sha256:624bad2fe79a8613aa3c5c9b765ebcab365080b8445cf1b05c357cc7753725f0` |
| Sync-in serveur 2.7.1 | `docker.io/syncin/server:2.7.1@sha256:86c2d435a64b5e3f45cd953417fce3b8c3a56e8a121eb805f47cf334afe7eb95` |
| Forgejo 13 | `codeberg.org/forgejo/forgejo:13@sha256:d05b9e587f02a746784d42c815c486b1d4f138646128f990a841833f513fe088` |
| Forgejo 15 (LTS) | `codeberg.org/forgejo/forgejo:15@sha256:f99c4f5a08c34f51b06f4c0ba4f31ecb684e3e723e45963c07211031dcaa99a5` |
| wg-easy 15 | `ghcr.io/wg-easy/wg-easy:15@sha256:071f79a639e9361123a5e57733107320207b844ddbbd92dfa6962f541fe8aac8` |
| LibreDB Studio 2.5.0 | `ghcr.io/libredb/libredb-studio:2.5.0@sha256:50ced4daf2d0f424b4a528a7f9033778fe28129ac4ff79dfe92a1f587fbd2984` |
| MiniCloud Chat — Snikket server | `docker.io/snikket/snikket-server:stable@sha256:2f09731406c18f9bedf4f147d997d0aaa6b01da6326f11e8cbd16442e916ef2d` |
| MiniCloud Chat — Snikket web portal | `docker.io/snikket/snikket-web-portal:stable@sha256:5c83951f435a21f8e74321c9f9be6c7791c91cb2b9dc7b589ff0b1d8ed1839b0` |
| MiniCloud Chat — Snikket web proxy | `docker.io/snikket/snikket-web-proxy:stable@sha256:71d29d0a9ba0e7aa391a39845f5fe285d10d5e8467485bb49239e6f1eacc908a` |

> **MinIO** : les dépôts Docker Hub officiels `minio/minio` ont été retirés et
> `quay.io/minio/minio` n'est plus accessible anonymement. MiniCloud utilise la
> copie publique déclarée non modifiée `docker.io/dappros/minio` du dernier
> release communautaire, épinglée par digest multi-arch.
>
> **Sync-in** : l'image officielle est publiée sous `syncin/server` ; la
> référence précédente `syncin/sync-in:latest` n'existait pas sur le registre.
> La référence corrigée est `syncin/server:2.7.1`, épinglée par digest.

Les constantes correspondantes sont `edge.DefaultCorvusImage`,
`providers.DefaultStaticCaddyImage` et `internal/images`. Des tests CI
vérifient que toutes les images par défaut contiennent un digest `sha256`
valide, que Caddy/Corvus restent épinglés par tag et digest, et que les
providers refusent une image non épinglée.

![Chaîne d’approvisionnement des images OCI : registres, digest SHA-256, attestations, SBOM, contrôles CI, test réel et déploiement](../assets/diagrams/supply-chain-images.svg)

## Composants embarqués

### Corvus 1.12.2 (edge public)

Analyse de l'image `linux/amd64` (index `sha256:84d97daad8759dbeca34e343d501f727b20b6ed4c04cbe830720389c8a347550`,
manifeste plateforme `sha256:f4101c295415525ee2a9701cf98904b332db90f4d92048b18869ff5969cced23`) :

- base Alpine Linux `3.25.1` ;
- OpenResty `1.31.9.1` (nginx `1.31.9`) ;
- OpenSSL `3.5.10`, PCRE2 `10.50`, zlib `1.4`, brotli `1.2.1` ;
- modules `ngx_brotli` et `zstd-nginx-module` (`zstd 1.6.0`), Valkey `9.2.2-r0` ;
- licence image déclarée : Apache-2.0 ; source :
  `https://github.com/corvus-gateway/corvus` ; créée le `2026-12-23`.

L'image officielle Corvus expose une attestation SPDX (`in-toto`, predicate
`https://spdx.dev/Document`, digest `sha256:e0749e8ec38ab76f5d660fc39ab16db7c70f81782cf8870e84164e85ff6d0a5c`)
et une provenance SLSA v1. OpenResty/nginx reste interne à Corvus : le choix de
Caddy pour les sites statiques ne modifie pas la couche de sécurité edge.

### Caddy 2.10.2 (sites statiques)

Analyse de l'image `linux/amd64` (`docker.io/library/caddy:2.10-alpine`,
index `sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d`,
manifeste plateforme `sha256:d8c17a862962def15cde69863a3a463f25a2664942eafd7bdbf050e9c3116b83`) :

- base Alpine Linux `3.22.3` ;
- Caddy `2.10.2` (Apache-2.0), gestion TLS `certmagic 0.24.0` ;
- OpenSSL `3.5.5-r0` (paquets Alpine), zstd `1.5.7-r0` ;
- racine statique par défaut `/usr/share/caddy`, écoute HTTP `:80` ;
- source : `https://github.com/caddyserver/caddy-docker` ; créée le
  `2026-02-11`.

L'attestation SPDX officielle (`sha256:7441b80a9e3047487c48861615f701777a276077b175961acedc637131ce77ee`)
est publiée par Docker Official Images.

## SBOM versionnées

- `docs/supply-chain/corvus-gateway-1.12.2-linux-amd64.cdx.json` — 96 composants.
- `docs/supply-chain/caddy-2.10.2-alpine-linux-amd64.cdx.json` — 169 composants.

Ces fichiers CycloneDX 1.5 sont dérivés des attestations SPDX officielles
publiées par les registres (le digest de l'attestation source est conservé dans
les propriétés du composant racine). Ils inventorient les paquets et versions à
des fins de suivi CVE ; ils ne remplacent pas un scan Trivy/OSV à chaque build.

## Procédure de mise à jour

1. Choisir un tag de release Corvus ou Caddy et résoudre son digest d'index
   multi-arch (`docker buildx imagetools inspect` ou API OCI du registre).
2. Vérifier l'attestation SPDX/provenance et contrôler les versions embarquées
   (pour Corvus, OpenResty/nginx via la couche `usr/local/openresty/BUILD-ENV`
   ou la SBOM).
3. Mettre à jour les constantes dans `internal/images/images.go` (ou
   `DefaultCorvusImageRepository`/`Tag`/`Digest` et
   `providers.DefaultStaticCaddyImage`), puis régénérer la SBOM correspondante
   dans `docs/supply-chain/`.
4. Vérifier que les montages `web/static` pointent toujours vers
   `/usr/share/caddy/`.
5. Exécuter `go test ./...`, `go vet ./...`, le scan anti-secrets, puis le test
   conteneur réel opt-in `TestCorvusLiveIntegration` (variables
   `MINICLOUD_EDGE_LIVE_*`) avec une instance Corvus fraîche : bootstrap, sync
   idempotente, WAF, bypass API, rate limit, headers de sécurité, `X-Request-ID`,
   health, rollback sur configuration invalide, export/validation backup et
   restore.
6. Mettre à jour `docs/administration.md` et ce document avec les versions et
   digests validés.

## Restauration opérateur

La restauration d'une sauvegarde Corvus chiffrée est exposée par l'opération
locale gardée :

```bash
minicloudctl system edge-restore --state-dir /var/lib/minicloud \
  --file corvus-20261228T100000.000000000Z.mcbackup --yes
```

`--file` accepte un chemin absolu ou un nom relatif à
`<state-dir>/edge/backups` ; tout chemin hors de ce répertoire est refusé.
`--yes` est obligatoire car l'opération remplace la configuration Corvus et
redémarre son unité systemd. L'action est auditée (`edge.restore`).
