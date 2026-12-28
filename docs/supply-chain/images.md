# Chaîne d'approvisionnement Corvus et Caddy statique

MiniCloud traite les images OCI de l'edge et des sites statiques comme des
composants critiques : tag lisible + digest épinglé, SBOM CycloneDX versionnée
dans le dépôt, et validation live obligatoire avant mise à jour.

## Images épinglées

| Usage | Référence épinglée | Digest index multi-arch |
|---|---|---|
| Edge public (Corvus) | `ghcr.io/corvus-gateway/gateway:1.12.2@sha256:84d97daad8759dbeca34e343d501f727b20b6ed4c04cbe830720389c8a347550` | `sha256:84d97daad8759dbeca34e343d501f727b20b6ed4c04cbe830720389c8a347550` |
| `web/static` et portail d'exemple (Caddy) | `docker.io/library/caddy:2.10-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d` | `sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d` |

Les constantes correspondantes sont `edge.DefaultCorvusImage` et
`providers.DefaultStaticCaddyImage`. Des tests CI vérifient que l'image Corvus
par défaut contient un digest `sha256` valide et que l'image Caddy statique
reste épinglée par tag et digest. La validation de Corvus refuse `latest` et
les digests malformés ; une image personnalisée doit conserver un tag ou un
digest immuable.

```mermaid
flowchart LR
    REG["Registre OCI<br/>GHCR · Docker Hub"] --> PIN["Image épinglée<br/>tag lisible + digest sha256"]
    REG --> ATT["Attestations OCI<br/>SPDX + provenance SLSA"]
    ATT --> SBOM["SBOM CycloneDX 1.5<br/>docs/supply-chain/*.cdx.json"]
    PIN --> CI["Contrôles CI<br/>digest · go test · go vet · anti-secrets"]
    SBOM --> REVIEW["Suivi CVE et changelog<br/>OpenResty-nginx embarqué dans Corvus"]
    CI --> LIVE["Test conteneur réel opt-in<br/>TestCorvusLiveIntegration"]
    BR["PR revue et fusion"] --> PROD["Déploiement MiniCloud<br/>Corvus edge + Caddy static"]

    style REG fill:#f1f5f9,stroke:#64748b,color:#0f172a
    style PIN fill:#dbeafe,stroke:#2563eb,color:#1e3a8a
    style ATT fill:#f3e8ff,stroke:#9333ea,color:#581c87
    style SBOM fill:#e0f2fe,stroke:#0284c7,color:#0c4a6e
    style CI fill:#dcfce7,stroke:#16a34a,color:#14532d
    style LIVE fill:#fef3c7,stroke:#d97706,color:#78350f
    style PROD fill:#ccfbf1,stroke:#0d9488,color:#134e4a
```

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
3. Mettre à jour `DefaultCorvusImageRepository`/`Tag`/`Digest` dans
   `internal/edge/corvus_runtime.go` ou `DefaultStaticCaddyImage` dans
   `internal/providers/catalog.go`, puis régénérer la SBOM correspondante dans
   `docs/supply-chain/`.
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
