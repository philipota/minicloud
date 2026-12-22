# MiniCloud Repository Restructure Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Transformer `arp-homelab` en dépôt `minicloud` centré sur MiniCloud, avec l'exemple OpenTofu dans `examples/homelab/`, le legacy archivé hors `main`, et des modules Go/CI/docs propres.

**Architecture:** Le produit MiniCloud (`cloud/*`) remonte à la racine du dépôt (`go.mod`, `cmd/`, `internal/`, `portal/`, `provider-opentofu/`, `sdk/`). L'exemple `homelab/` devient `examples/homelab/`. Les docs produit `docs/minicloud/*` remontent dans `docs/`. Tout le legacy est archivé sur une branche/tag puis supprimé de l'arbre courant, ainsi que ses scripts, tests Python, docs/captures et workflow de release.

**Tech Stack:** Go 1.27.5, SvelteKit/Node 22, OpenTofu HCL, systemd/Podman, prek/Gitleaks/Semgrep/Trivy.

**Spec:** `docs/superpowers/specs/2026-12-22-minicloud-repository-restructure-design.md`

## Global Constraints

- Aucun changement fonctionnel du control plane, du CLI, du portail ou du provider : déplacement/renommage/nettoyage uniquement.
- Legacy archivé avant suppression : branche `legacy/arp-homelab-platform` + tag `legacy-archive-2026-12` sur le `HEAD` courant avant le premier déplacement ; historique et anciens tags `v*` conservés.
- Produit à la racine, module `github.com/philipota/minicloud`, provider `github.com/philipota/minicloud/provider-opentofu`, exemple `examples/homelab/`.
- Pas de runner de test frontend : ne pas ajouter `npm test`/`portal-test` (`portal/package.json` n'a pas de script `test`).
- Garder `docs/superpowers/` (specs/plans) ; ne pas réécrire l'historique de Git.
- Aucun nom de fournisseur cloud commercial ; `cloudctl` reste le shim de compatibilité ; secrets jamais en clair.
- Ne pas toucher aux données runtime (`/var/lib/minicloud`, volumes, Podman secrets) pendant la restructuration.

## Review Focus

1. **Imports/chemins Go résiduels** : tout `github.com/philipota/arp-homelab/cloud` restant casse la compilation ou le provider ; vérifier `rg` + `go test ./...` racine/provider.
2. **Packaging release après déplacement** : `minicloud release build --source-dir .` doit trouver `go.mod`, `cmd/`, `provider-opentofu/` et `README.md`, et produire une archive valide (test Task 3).
3. **Artefacts legacy encore suivis dans `main`** : `git ls-files` ne doit plus contenir `quadlet/`, `config/`, `host/`, `apps/`, `tests/`, `install.sh`, `install-release.sh`, `containers/`, docs/captures legacy ; le tag d'archive doit contenir l'ancien arbre (test Task 1/4).
4. **Sécurité/CI pointent encore vers les anciens chemins** : `ci.yml`, `security.yml`, `.gitleaks.toml`, scripts, caches/cibles `cloud/` ou `tests/` feraient échouer GitHub Actions ; vérifier scans locaux et workflows (test Task 2/3).
5. **Liens docs/exemple cassés** : après déplacement, `docs/README.md`, `administration.md`, `usage.md`, `docs/examples/homelab.md`, `examples/homelab/README.md` doivent pointer vers les bons screenshots/exemples et `--github-repo philipota/minicloud` (test Task 3).
6. **Portail embarqué** : le déplacement `cloud/portal` → `portal` doit conserver `embed.go`, `build/.gitkeep`, `package-lock.json` et permettre `npm ci && npm run check && npm run build` puis `go test ./...`.

---

## File Structure

- Racine : `go.mod`, `go.sum`, `cmd/`, `internal/`, `portal/`, `provider-opentofu/`, `sdk/`, `README.md`, `Makefile`, `scripts/`.
- `docs/README.md`, `docs/administration.md`, `docs/usage.md`, `docs/architecture.md`, `docs/examples/homelab.md`, `docs/screenshots/minicloud-*.png`, `docs/superpowers/`.
- `examples/homelab/*`.
- `.github/workflows/{ci,security,minicloud-release}.yml`, `.gitleaks.toml`, `.pre-commit-config.yaml`, `.gitignore`, `.graphifyignore`, `AGENTS.md`.
- Supprimés : legacy racine (`quadlet/`, `config/`, `host/`, `apps/`, `portal/`, `containers/`, `scripts/` legacy, `tests/`, `install*.sh`, `.env.example`, `VERSION`, docs/captures legacy, `.github/workflows/release.yml`).

---

### Task 1: Archive legacy + déplacer le produit, l'exemple et les docs

**Files:**
- Ref git: create branch `legacy/arp-homelab-platform`, tag `legacy-archive-2026-12` at current `HEAD`
- Move: `cloud/{go.mod,go.sum,cmd,internal,portal,provider-opentofu,sdk}` → racine ; `cloud/README.md` → `docs/architecture.md`
- Move: `homelab/*` → `examples/homelab/*`
- Move: `docs/minicloud/{README.md,administration.md,usage.md}` → `docs/` ; `docs/minicloud/homelab.md` → `docs/examples/homelab.md`
- Delete: legacy list from spec
- Modify: all `go.mod`/Go imports/`--github-repo`/active docs references for `arp-homelab`

**Interfaces:**
- Consumes: aucun code nouveau.
- Produces: module racine `github.com/philipota/minicloud` ; module provider `github.com/philipota/minicloud/provider-opentofu` ; arborescence cible.

- [ ] **Step 1: Archiver le legacy**

Run:
```bash
git branch legacy/arp-homelab-platform HEAD
git tag legacy-archive-2026-12 HEAD
git rev-parse --verify legacy/arp-homelab-platform
git rev-parse --verify legacy-archive-2026-12
```
Expected: les deux réfs existent et pointent sur le `HEAD` de départ (`abccffb` ou successeur immédiat).

- [ ] **Step 2: Supprimer les fichiers legacy de l'arbre courant**

Run:
```bash
git rm -r quadlet config host apps portal containers tests scripts docs/archify docs/screenshots/portal-*.png \
  docs/architecture.md docs/external-apps.md docs/operations.md docs/runbook-cutover.md \
  install.sh install-release.sh .env.example VERSION .github/workflows/release.yml
```
Note : `scripts/` legacy est supprimé puis recréé en Task 2 ; `portal/` legacy est supprimé puis remplacé par `cloud/portal` ; vérifier qu'aucun fichier legacy listé dans la spec ne reste.

- [ ] **Step 3: Déplacer le produit, l'exemple et les docs**

Run:
```bash
git mv cloud/go.mod go.mod
git mv cloud/go.sum go.sum
git mv cloud/cmd cmd
git mv cloud/internal internal
git mv cloud/portal portal
git mv cloud/provider-opentofu provider-opentofu
git mv cloud/sdk sdk
git mv cloud/README.md docs/architecture.md
git mv cloud/.gitignore .gitignore.cloud
rmdir cloud 2>/dev/null || true
mkdir -p examples docs/examples
git mv homelab examples/homelab
git mv docs/minicloud/README.md docs/README.md
git mv docs/minicloud/administration.md docs/administration.md
git mv docs/minicloud/usage.md docs/usage.md
git mv docs/minicloud/homelab.md docs/examples/homelab.md
rmdir docs/minicloud 2>/dev/null || true
```
Fusionner les règles utiles de `.gitignore.cloud` dans `.gitignore` racine avec les nouveaux chemins (`portal/node_modules/`, `portal/.svelte-kit/`, `portal/build/*`, `!portal/build/.gitkeep`), supprimer les anciennes règles legacy, puis supprimer `.gitignore.cloud`.

- [ ] **Step 4: Renommer modules et imports**

Run (à adapter pour ne pas toucher `docs/superpowers` historique si souhaité) :
```bash
python3 - <<'PY'
from pathlib import Path
import subprocess
files = subprocess.check_output(["git", "ls-files", "-z"]).decode().split("\0")
for rel in files:
    if not rel or rel.startswith("docs/superpowers/") or rel.startswith("graphify-out/"):
        continue
    p = Path(rel)
    if not p.is_file() or p.suffix in {".png", ".sum"}:
        continue
    try:
        s = p.read_text(encoding="utf-8")
    except UnicodeDecodeError:
        continue
    n = (s.replace("github.com/philipota/arp-homelab/cloud/provider-opentofu", "github.com/philipota/minicloud/provider-opentofu")
          .replace("github.com/philipota/arp-homelab/cloud", "github.com/philipota/minicloud")
          .replace("philipota/arp-homelab", "philipota/minicloud"))
    if n != s:
        p.write_text(n, encoding="utf-8")
PY
sed -i 's#module github.com/philipota/arp-homelab/cloud/provider-opentofu#module github.com/philipota/minicloud/provider-opentofu#' provider-opentofu/go.mod
sed -i 's#github.com/philipota/arp-homelab/cloud v0.0.0#github.com/philipota/minicloud v0.0.0#; s#replace github.com/philipota/arp-homelab/cloud => \.\.#replace github.com/philipota/minicloud => ..#' provider-opentofu/go.mod
```
Vérifier les cas relatifs dans `provider-opentofu/go.mod` (`require`/`replace`) et mettre à jour `defaultGitHubRepo` (`internal/cli/system_lifecycle.go`) + `ldflags` (`internal/lifecycle/release.go`) vers `github.com/philipota/minicloud/internal/version`.

- [ ] **Step 5: Vérifier la compilation et les tests déplacés**

Run:
```bash
gofmt -w cmd internal portal sdk provider-opentofu
go test ./... && go vet ./...
(cd provider-opentofu && go test ./... && go vet ./...)
cd portal && PATH=/tmp/opencode/tools/node-v22.20.0-linux-x64/bin:$PATH npm ci --no-audit --no-fund >/dev/null && PATH=/tmp/opencode/tools/node-v22.20.0-linux-x64/bin:$PATH npm run check && PATH=/tmp/opencode/tools/node-v22.20.0-linux-x64/bin:$PATH npm run build && cd ..
```
Expected: tous les tests Go racine/provider et le build portail passent. Corriger les chemins/imports résiduels (`rg 'arp-homelab|github.com/philipota/arp-homelab|cloud/internal'` sur le périmètre actif).

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -m "refactor: move MiniCloud to repository root and archive legacy"
```

---

### Task 2: Nettoyer scripts, CI, sécurité et configuration racine

**Files:**
- Create/Modify: `Makefile`, `scripts/ci_local.sh`, `scripts/scan-secrets.sh`, `.pre-commit-config.yaml`, `.gitignore`, `.graphifyignore`, `.gitleaks.toml`, `AGENTS.md`
- Modify: `.github/workflows/ci.yml`, `.github/workflows/security.yml`, `.github/workflows/minicloud-release.yml`
- Delete: restes legacy éventuels (workflow release déjà supprimé en Task 1)

**Interfaces:**
- Consumes: arborescence Task 1 (`go.mod`, `portal/`, `provider-opentofu/`, `examples/homelab/`).
- Produces: CI locale/GitHub, sécurité et hooks alignés sur MiniCloud uniquement.

- [ ] **Step 1: Créer les scripts produit**

- `scripts/scan-secrets.sh` : reprendre le scanner anti-secrets existant, avec exclusions adaptées (`node_modules`, `.svelte-kit`, `build`, `graphify-out`, `docs/screenshots`, `docs/superpowers`) et sans chemins legacy.
- `scripts/ci_local.sh` : `bash -n`/shellcheck si disponible sur `scripts/*.sh`, `./scripts/scan-secrets.sh .`, `go test ./... && go vet ./...` racine, `go test ./... && go vet ./...` dans `provider-opentofu/`, `npm ci --no-audit --no-fund && npm run check && npm run build` dans `portal/` (échec clair si npm absent), `prek run --all-files --stage pre-commit` si prek disponible, puis `CI locale: OK`. Ne pas appeler `npm test` ni `portal-test`.
- `Makefile` : cibles `help`, `build` (`go build -o /tmp/minicloud ./cmd/minicloud`), `test`, `vet`, `portal-install`, `portal-check`, `portal-build`, `provider-test`, `ci`, `hooks`, `prek-run`, `graphify-update`, `example-format` (`tofu fmt -check` si tofu présent), `example-validate` (`tofu fmt -check && tofu validate` si tofu présent) ; supprimer toutes les cibles legacy (`render`, `secrets-init`, `deploy-dry-run`, `status`, `doctor`, `backup`, etc.).
- `.pre-commit-config.yaml` : hooks locaux `scan-secrets` (pre-commit), `shell-syntax` (`bash -n`, types shell), `local-ci` (`./scripts/ci_local.sh`, `stages: [pre-push]`, `always_run: true`) ; supprimer `python-compile`/`validate` legacy.
- `.gitignore` / `.graphifyignore` / `AGENTS.md` alignés sur les chemins produit et exemple, sans référence legacy.

- [ ] **Step 2: Mettre à jour les workflows**

- `ci.yml` : `setup-go` `go-version: "1.27.5"` + cache `go.sum` et `provider-opentofu/go.sum` ; `setup-node` cache `portal/package-lock.json` ; prek ; `bash scripts/ci_local.sh` ; timeout 25 min.
- `security.yml` : caches `go.sum`/`provider-opentofu/go.sum`/`portal/package-lock.json` ; `govulncheck` dans `.` et `provider-opentofu` ; `npm audit` dans `portal` ; Gitleaks config `.gitleaks.toml` ; Semgrep mêmes excludes ; ShellCheck `scripts/scan-secrets.sh scripts/ci_local.sh` ; Trivy racine.
- `minicloud-release.yml` : `working-directory` `portal`, `provider-opentofu`, racine ; caches `portal/package-lock.json`, `go.sum`, `provider-opentofu/go.sum` ; `minicloud release build --source-dir .` ; conserver actions épinglées v7/Node24 et go-version 1.27.5.
- `.gitleaks.toml` : allowlist `generic-api-key` pour `^internal/auth/totp_test\.go$` uniquement (supprimer les chemins `tests/test_runtime_*` legacy).

- [ ] **Step 3: Vérifier scripts, CI et scans**

Run:
```bash
bash -n scripts/scan-secrets.sh scripts/ci_local.sh
./scripts/scan-secrets.sh .
PATH=/tmp/opencode/tools/node-v22.20.0-linux-x64/bin:$PATH /home/app/.local/share/uv/tools/prek/bin/prek run --all-files --stage pre-commit
/tmp/opencode/gobin/actionlint -color
/var/tmp/semgrep-venv/bin/semgrep scan --config=p/owasp-top-ten --config=p/secrets --config=p/golang --config=p/python --config=p/javascript --config=p/typescript --exclude=graphify-out --exclude=node_modules --exclude=build --exclude=.svelte-kit --exclude=docs/screenshots --error --metrics=off .
/tmp/opencode/trivy/trivy fs --scanners vuln,misconfig --severity CRITICAL,HIGH --ignore-unfixed --exit-code 1 --no-progress .
```
Expected: toutes les commandes sans erreur ; Gitleaks local sur l'arbre propre (copie `git ls-files`) avec `.gitleaks.toml` sans finding (commande `gitleaks detect --source <copie> --config .gitleaks.toml --no-git --redact --exit-code 1`).

- [ ] **Step 4: Commit**

```bash
git add Makefile scripts .pre-commit-config.yaml .gitignore .graphifyignore .gitleaks.toml AGENTS.md .github/workflows
git commit -m "chore(ci): focus scripts and workflows on MiniCloud product"
```

---

### Task 3: Documentation, exemple, packaging et validation finale

**Files:**
- Modify: `README.md`, `docs/README.md`, `docs/administration.md`, `docs/usage.md`, `docs/architecture.md`, `docs/examples/homelab.md`, `examples/homelab/README.md`, `examples/homelab/main.tf` (si chemins), `examples/README.md` (optionnel)
- Generated: `graphify-out/*` via `graphify update .`

**Interfaces:**
- Consumes: arborescences Tasks 1–2 ; scripts/CI validés.
- Produces: documentation et exemple cohérents, graphe à jour, packaging release validé.

- [ ] **Step 1: Réécrire le README racine MiniCloud**

Remplacer `README.md` par une page d'accueil MiniCloud : présentation, quick start build/install/CLI/portail, provider OpenTofu, liens docs (`docs/README.md`, `docs/administration.md`, `docs/usage.md`), section `Examples` pointant vers `examples/homelab/` et `docs/examples/homelab.md`, section développement/CI (`go test`, `provider-opentofu`, `portal`, `scripts/ci_local.sh`, `prek`). Aucune section legacy.

- [ ] **Step 2: Corriger les liens et références docs/exemple**

Run:
```bash
python3 - <<'PY'
from pathlib import Path
# docs aplaties : ../screenshots -> screenshots ; ../homelab/README.md -> ../examples/homelab/README.md
# docs/examples : ../../homelab -> ../../examples/homelab ; ../screenshots -> ../screenshots
# examples/homelab/README.md : ../docs/minicloud/homelab.md -> ../../docs/examples/homelab.md
# docs/architecture.md : ../docs/minicloud/README.md -> README.md ; ../docs/minicloud/*.md -> *.md
# Remplacer les liens/références cassés et vérifier avec rg.
PY
rg -n "docs/minicloud|\.\./homelab|portal/web|cloud/README|cloud/portal|arp-homelab" README.md docs examples || true
```
Vérifier manuellement les liens relatifs des docs et `examples/homelab/README.md` ; ajouter `examples/README.md` listant l'exemple homelab si utile.

- [ ] **Step 3: Valider le packaging release à la nouvelle arborescence**

Run:
```bash
go run ./cmd/minicloud release build --version 0.1.0 --output /tmp/opencode/minicloud-dist --source-dir .
ls -l /tmp/opencode/minicloud-dist
tar -tzf /tmp/opencode/minicloud-dist/minicloud-0.1.0-linux-amd64.tar.gz | head -20
```
Expected: archive + checksums générés, contient `bin/minicloud`, `bin/cloudd`, `bin/terraform-provider-minicloud`, `README.md`, `VERSION`.

- [ ] **Step 4: Vérification complète**

Run:
```bash
TMPDIR=/var/tmp TMP=/var/tmp TEMP=/var/tmp PATH=/tmp/opencode/tools/node-v22.20.0-linux-x64/bin:$PATH ./scripts/ci_local.sh
PATH=/tmp/opencode/tools/node-v22.20.0-linux-x64/bin:$PATH /home/app/.local/share/uv/tools/prek/bin/prek run --all-files --stage pre-commit
/tmp/opencode/gobin/actionlint -color
git ls-files | rg -n '^(quadlet|config|host|apps|tests|containers)/|^(install\.sh|install-release\.sh|\.env\.example|VERSION)$|^docs/(architecture|external-apps|operations|runbook-cutover)\.md$|^docs/(archify|screenshots/portal-)' && exit 1 || true
rg -n "github.com/philipota/arp-homelab|philipota/arp-homelab" README.md Makefile go.mod internal cmd portal provider-opentofu sdk scripts examples .github .gitleaks.toml docs/README.md docs/administration.md docs/usage.md docs/architecture.md docs/examples || true
git show legacy-archive-2026-12:quadlet/00-dns/technitium.container >/dev/null
graphify update .
```
Expected: CI locale OK, prek OK, actionlint OK, aucun fichier legacy suivi, aucune référence active à l'ancien dépôt, tag d'archive valide, graphe régénéré.

- [ ] **Step 5: Commit final et note remote**

```bash
git add -A
git commit -m "docs: make MiniCloud the primary repository and clean homelab example"
```
Après renommage GitHub `philipota/arp-homelab` → `philipota/minicloud`, mettre à jour :
```bash
git remote set-url origin git@github.com:philipota/minicloud.git
```
et pousser branche/archive. Ne pas fusionner dans `main` sans demander.
