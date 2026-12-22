# Restructuration du dépôt MiniCloud (`minicloud/*` + `examples/homelab/*`)

Date : 2026-12-22

## Intention

Le dépôt GitHub `philipota/arp-homelab` devient `philipota/minicloud` et doit
être **le dépôt du produit MiniCloud**, lisible et utilisable par un nouvel
utilisateur. L'exemple OpenTofu `homelab/` reste versionné mais devient un
exemple générique sous `examples/homelab/`. L'ancienne plateforme legacy
(`quadlet/`, `config/`, `host/`, `portal/`, `apps/`, `scripts/`, `tests/`,
`install*.sh`, docs et captures legacy) ne doit plus être dans `main`.

Le produit est placé **à la racine** (et non dans un sous-dossier
`minicloud/`) pour que le module Go soit propre :
`github.com/philipota/minicloud` et
`go install github.com/philipota/minicloud/cmd/minicloud@latest`.

## Décisions

- Nom du dépôt : `minicloud` ; chemins Go : `github.com/philipota/minicloud`,
  provider `github.com/philipota/minicloud/provider-opentofu`.
- Legacy : archivé avant suppression sur une branche `legacy/arp-homelab-platform`
  et un tag `legacy-archive-2026-12` créés sur le `HEAD` courant
  (`2026-12-21-portal-sveltekit-cloud`, snapshot complet avant restructuration),
  puis retiré de la branche principale à terme. La restructuration est faite
  sur la branche de travail existante `2026-12-21-portal-sveltekit-cloud` qui
  est poussée/mise à jour dans la PR vers `main` ; `origin/main` (legacy seul)
  reste dans l'historique. L'historique Git reste complet ; les anciens tags
  `v*` restent historiques.
- Produit à la racine, exemple dans `examples/homelab/`, documentation produit
  dans `docs/` (les specs/plans `docs/superpowers/*` sont conservés).
- Aucun changement fonctionnel MiniCloud dans cette restructuration : uniquement
  déplacement, renommage des modules/imports, nettoyage et adaptation des
  scripts/CI/docs.

## Structure cible

```text
README.md                    # accueil MiniCloud (produit d'abord, exemple ensuite)
Makefile                     # commandes MiniCloud + cible exemple
go.mod / go.sum              # module github.com/philipota/minicloud (ex cloud/)
cmd/{cloudd,minicloud,cloudctl}
internal/...
portal/                      # portail SvelteKit embarqué (ex cloud/portal)
provider-opentofu/           # module github.com/philipota/minicloud/provider-opentofu
sdk/go/minicloudauth/
docs/
  README.md                  # index docs (ex docs/minicloud/README.md)
  administration.md
  usage.md
  architecture.md            # ex cloud/README.md (présentation technique produit)
  examples/homelab.md        # ex docs/minicloud/homelab.md
  screenshots/minicloud-*.png
  superpowers/               # specs et plans conservés
examples/homelab/            # ex homelab/ (exemple OpenTofu)
scripts/                     # scripts MiniCloud uniquement (ci_local.sh, scan-secrets.sh)
.github/workflows/           # ci.yml, security.yml, minicloud-release.yml
.gitleaks.toml
.pre-commit-config.yaml
.gitignore
.graphifyignore / graphify-out/  # régénérés pour le nouveau périmètre
AGENTS.md
```

Fichiers legacy supprimés de `main` : `quadlet/`, `config/`, `host/`, `apps/`,
`portal/` legacy (remplacé par `cloud/portal`), `scripts/` legacy (remplacé),
`tests/` legacy, `docs/architecture.md` legacy, `docs/external-apps.md`,
`docs/operations.md`, `docs/runbook-cutover.md`, `docs/archify/`,
`docs/screenshots/portal-*.png`, `install.sh`, `install-release.sh`,
`.env.example`, `VERSION`, `.github/workflows/release.yml` legacy,
`containers/` legacy.

## Mapping des fichiers

| Avant | Après |
| --- | --- |
| `cloud/go.mod`, `cloud/go.sum` | `go.mod`, `go.sum` (module `github.com/philipota/minicloud`) |
| `cloud/cmd/*` | `cmd/*` |
| `cloud/internal/*` | `internal/*` |
| `cloud/portal/*` | `portal/*` (package Go `portal` + SvelteKit) |
| `cloud/provider-opentofu/*` | `provider-opentofu/*` (module `github.com/philipota/minicloud/provider-opentofu`, `replace github.com/philipota/minicloud => ..`) |
| `cloud/sdk/*` | `sdk/*` |
| `cloud/README.md` | `docs/architecture.md` |
| `docs/minicloud/README.md` | `docs/README.md` |
| `docs/minicloud/administration.md` | `docs/administration.md` |
| `docs/minicloud/usage.md` | `docs/usage.md` |
| `docs/minicloud/homelab.md` | `docs/examples/homelab.md` |
| `homelab/*` | `examples/homelab/*` |
| `docs/screenshots/minicloud-*.png` | conservés `docs/screenshots/` |
| `docs/superpowers/*` | conservés `docs/superpowers/` |
| `.github/workflows/{ci,security,minicloud-release}.yml` | mis à jour pour la nouvelle arborescence |
| `cloud/scripts` legacy / racine scripts | remplacés par scripts produit minimaux |

## Code et modules Go

- Remplacer tous les imports `github.com/philipota/arp-homelab/cloud/...` par
  `github.com/philipota/minicloud/...`, y compris `ldflags` de version dans
  `lifecycle/release.go`, tests provider, CLI et SDK.
- Provider : module `github.com/philipota/minicloud/provider-opentofu`,
  `require github.com/philipota/minicloud v0.0.0`,
  `replace github.com/philipota/minicloud => ..`.
- `lifecycle.BuildRelease` garde son hypothèse : `sourceDir` contient `go.mod`,
  `provider-opentofu/` et `README.md` ; avec la racine comme `sourceDir`,
  adapter le workflow release (`--source-dir .`) et vérifier les archives.
- Mettre à jour `defaultGitHubRepo` (`philipota/minicloud`), les docs
  `--github-repo philipota/minicloud`, les usages `minicloud/minicloud`
  (source/provider) inchangés.

## Scripts, CI et sécurité

- Remplacer `scripts/ci_local.sh` par une CI locale produit : tests/vet Go à
  la racine, `npm ci && npm run check && npm run build` pour le portail
  SvelteKit (pas de `npm test`, absent du portail), tests/vet provider, scan
  anti-secrets produit, `prek`/validation ; pas de tests Python legacy.
- `scripts/scan-secrets.sh` : scan produit générique (sans chemins legacy),
  cohérent avec `.gitleaks.toml`.
- `.pre-commit-config.yaml` : hooks rapides adaptés (scan secrets, syntaxe
  shell, gofmt/test rapide ou `go vet` selon coût) et pre-push `ci_local.sh`.
- `ci.yml` : cache Go `go.sum` + `provider-opentofu/go.sum`, Node
  `portal/package-lock.json`, go-version `1.27.5`, `bash scripts/ci_local.sh`.
- `security.yml` : caches et répertoires mis à jour (`govulncheck` sur `.` et
  `provider-opentofu`, `npm audit` dans `portal`, shellcheck sur les scripts
  produit, Gitleaks allowlist `^internal/auth/totp_test\.go$`, Trivy racine).
- `minicloud-release.yml` : working dirs `portal`, `provider-opentofu`,
  racine ; `--source-dir .`.
- Supprimer `.github/workflows/release.yml` legacy.
- `Makefile` : cibles `build`, `test`, `vet`, `portal-install`, `portal-check`,
  `portal-build`, `provider-test`, `ci`, `hooks`, `prek-run`,
  `graphify-update`, `example-validate` (si `tofu` disponible). Le portail
  `portal/` n'a pas de script `test` (pas de runner frontend actuellement) :
  ne pas ajouter `portal-test`/`npm test` dans cette restructuration.
- `AGENTS.md`, `.gitignore`, `.graphifyignore` et `graphify-out/` alignés.

## Documentation

- Réécrire `README.md` en accueil MiniCloud : description, quick start
  build/install, CLI, portail, provider, docs, exemple `examples/homelab/`,
  développement/CI ; retirer toute la section legacy.
- Adapter les liens relatifs des docs déplacées (screenshots `screenshots/...`,
  exemple `../../examples/homelab/`, `docs/examples/homelab.md`).
- `examples/homelab/README.md` : exemple pour tout utilisateur, liens vers
  `../../docs/examples/homelab.md`, `--github-repo philipota/minicloud`.
- Mettre à jour les références produit restantes à `arp-homelab` (hors
  historique `docs/superpowers` si non nécessaire) et vérifier
  `rg 'arp-homelab'` sur le périmètre actif.

## Renommage GitHub

1. Archiver le legacy (branche + tag) et pousser l'archive.
2. Renommer le dépôt GitHub `philipota/arp-homelab` → `philipota/minicloud`
   (Settings → General → Repository name ; redirections GitHub conservées).
3. Mettre à jour le remote local :
   `git remote set-url origin git@github.com:philipota/minicloud.git`.
4. Les modules/imports/docs sont déjà alignés par la restructuration.

## Vérification

- `go test ./... && go vet ./...` à la racine et dans `provider-opentofu/`.
- `cd portal && npm ci && npm run check && npm run build` (pas de script
  `npm test` dans le portail actuel).
- `scripts/ci_local.sh` local complet ; `prek run --all-files --stage pre-commit`.
- `go run ./cmd/minicloud release build --version test --output /tmp/dist --source-dir .`
  (ou via le binaire) vérifie le packaging à la nouvelle arborescence.
- `examples/homelab` : `tofu fmt -check`/`tofu validate` si `tofu` disponible.
- `actionlint`, Semgrep, Gitleaks et Trivy locaux sans finding.
- Vérifier absence de legacy dans `git ls-files` et absence de chemins
  `cloud/`, `docs/minicloud/`, `arp-homelab` actifs.
- `graphify update .` et inspection visuelle rapide de l'arborescence finale.

## Non-goals

- Changer les fonctionnalités/API/CLI du control plane ou le provider.
- Réécrire l'exemple homelab autrement que pour ses liens/chemins.
- Supprimer l'historique Git ou les anciens tags legacy.
- Renommer les tags `minicloud-v*` ou le provider `minicloud/minicloud`.
