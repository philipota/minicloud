# Portail SvelteKit Cloud Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Remplacer l'UI SSR Go/Pico par une console mini-cloud SvelteKit + TypeScript + Tailwind embarquée dans le binaire Go, en conservant le backend Go (OIDC, API, agent, proxys SSO, Archify) et en livrant les captures de toutes les pages.

**Architecture:** SvelteKit (`adapter-static`, `ssr = false`, fallback `index.html`) produit un SPA dans `portal/web/build`, embarqué par `go:embed all:build` et servi par le serveur Go qui garde `/auth/*`, `/api/v1/*` et `/architecture/archify/*`. Tailwind CSS et Svelte 5 fournissent le shell cloud, les pages et les états ; le runtime final reste distroless sans Node.

**Tech Stack:** Go 1.27, SvelteKit 3.5, Svelte 5, TypeScript, Tailwind CSS 4, Vite 8, Vitest, Playwright pour les captures, Podman/Containerfile multi-stage Node 22 → Go.

**Spec:** `docs/superpowers/specs/2026-12-21-portal-sveltekit-cloud-design.md`

## Global Constraints

- Backend Go source de vérité : OIDC Authelia PKCE, sessions, CSRF, API `/api/v1`, `portal-agent`, proxys SSO LLDAP/Artemis, Archify.
- Logs et actions admin-only : les non-admins voient la fiche service en lecture seule sans logs ni actions ; l'API logs reste 403/403-like pour viewer.
- Aucun runtime Node en production ; Node 22/npm uniquement pour dev, CI et stage de build du Containerfile.
- CSP stricte conservée : `script-src 'self'` + hash SHA-256 du/des script(s) inline de `build/index.html` ; pas d'`unsafe-inline`/`unsafe-eval` pour l'app (dérogation Archify inchangée).
- Aucun secret dans le frontend/build/fixtures/logs ; pas de CDN externe, polices/icônes/assets locaux.
- Images distroless non-root et unités Quadlet inchangées en surface de sécurité.
- Textes UI en français ; données réelles uniquement, pas de contrôle/endpoint inventé.
- Captures finales dans `docs/screenshots/` : overview, services, service detail admin, architecture, account, erreur, mobile, optionnel light.

## Review Focus

- `go:embed all:build` : un clone neuf sans build frontend doit compiler (`.gitkeep`) et la CI doit construire le frontend avant les tests Go ; un index absent ne doit pas passer silencieusement en production.
- CSP : l'inline script du fallback SvelteKit doit être hashé exactement ; toute violation console/style inline doit être détectée par Playwright.
- Auth/CSRF : les routes UI sans session redirigent vers `/auth/login`, les assets restent publics, les actions JSON envoient `X-CSRF-Token` et les erreurs 401/403/503 sont distinguées.
- Rôles : le viewer ne doit ni recevoir ni déclencher `/api/v1/units/{unit}/logs` ni les actions ; aucun contenu admin ne doit rester en cache après logout/403.
- Anciens tests/docs/captures : aucune référence ne doit rester à `portal/web/templates`, `pico.min.css`, `app.js`/`app.css` ou aux captures obsolètes.

---

### Task 1: Scaffold SvelteKit + Tailwind + build/embed pipeline

**Files:**
- Create: `portal/web/package.json`, `package-lock.json`, `svelte.config.js`, `vite.config.ts`, `tsconfig.json`, `src/app.html`, `src/app.css`, `src/routes/+layout.ts`, `src/routes/+page.svelte` (placeholder)
- Create: `portal/web/build/.gitkeep`, `portal/web/vitest.config.ts`, `portal/web/src/lib/format.ts`, `portal/web/src/lib/format.test.ts`
- Modify: `.gitignore`, `.graphifyignore`, `portal/web/embed.go`, `portal/Containerfile`
- Modify: `Makefile`, `scripts/ci_local.sh`, `.github/workflows/ci.yml`

**Interfaces:**
- `npm run build` outputs `portal/web/build/index.html` + `_app/`.
- `portal/web/embed.go`: `//go:embed all:build` exposes `var FS embed.FS`.
- Make targets: `web-install`, `web-check`, `web-test`, `web-build`.

- [ ] **Step 1: Write failing Vitest test** `format.ts` test for `formatBytes(1536) === "1.50 KiB"`, `healthLabel("up")`, `unitClass("failed")`.
- [ ] **Step 2: Run `npm test`** (expected fail: module missing).
- [ ] **Step 3: Create SvelteKit/Tailwind scaffold** (`adapter-static` fallback `index.html`, `ssr=false`, `prerender=false`; Tailwind via `@tailwindcss/vite`; `format.ts`).
- [ ] **Step 4: Wire build pipeline** into Containerfile (node:22 stage → go builder), `.gitignore`/`.graphifyignore`, Makefile and CI (`actions/setup-node@v4` Node 22 cache npm; `ci_local.sh` runs npm ci/check/test/build before Go tests).
- [ ] **Step 5: Run `npm ci && npm run check && npm test && npm run build`; verify `go test ./...` compiles and `build/index.html` exists; commit.**

### Task 2: Go SPA serving, API additions, auth guard, CSP hash, error page

**Files:**
- Modify: `portal/internal/server/server.go` (routes, `handleSPA`, static asset serving, CSP hash helper, security headers)
- Modify: `portal/internal/server/api.go` (`/api/v1/architecture`, `passkeys_url`, optional `protected` on service detail)
- Modify: `portal/internal/server/architecture.go` (export architecture JSON builder; keep Archify handler reading embedded build)
- Create: `portal/web/error.html`, `portal/web/static/error.css` (Go minimal OIDC/session error page; SvelteKit copies static CSS to build root)
- Remove: `portal/internal/server/pages.go`, `portal/web/templates/*.html`, `portal/web/static/app.css`, `app.js`, `pico.min.css`, `PICO-LICENSE.md`
- Modify: `portal/internal/server/server_test.go`

**Interfaces:**
- `GET /api/v1/me` JSON adds `passkeys_url` (string) and keeps `user`, `csrf_token`.
- `GET /api/v1/architecture` returns `ArchitectureData` JSON (`width,height,layers,nodes,edges`) decorated with health/unit status.
- `GET /api/v1/services/{id}` remains compatible; optional UI metadata field if added documented in OpenAPI/tests.
- `GET /` and SPA app routes require session (redirect `/auth/login`); `/_app/*`, `/favicon*`, `/error.css` public; unknown route serves index with 404 or JSON 404 for `/api/*`.
- `handleArchifyArchitecture` reads `build/architecture-archify*.html` with existing special CSP; `GET /api/v1/openapi.yaml` unchanged.

- [ ] **Step 1: Update/add failing Go tests** for unauth redirect on `/`/`/services`/`/architecture`/`/account`, authenticated SPA shell, static asset serving, unknown API 404, `/api/v1/architecture`, `passkeys_url`, logs still admin-only, error page status/message, CSP contains `'sha256-` matching inline script from `build/index.html`.
- [ ] **Step 2: Run `go test ./...`** (expected fail until implementation).
- [ ] **Step 3: Implement server changes** and minimal Go error renderer; remove obsolete SSR handlers/templates/assets.
- [ ] **Step 4: Run Go tests + `go vet ./...`; commit.**

### Task 3: Svelte shell, design system, API client, stores, shared UI

**Files:**
- Create/modify: `portal/web/src/app.css`, `src/lib/api.ts`, `src/lib/api.test.ts`, `src/lib/format.ts`, `src/lib/stores/theme.svelte.ts`, `src/lib/stores/toasts.svelte.ts`, `src/lib/components/AppSidebar.svelte`, `AppTopbar.svelte`, `CommandPalette.svelte`, `ConfirmDialog.svelte`, `ToastHost.svelte`, `Icon.svelte`, `StatusBadge.svelte`, `MetricCard.svelte`, `EmptyState.svelte`, `ErrorPanel.svelte`, `Skeleton.svelte`
- Modify: `src/routes/+layout.svelte`, `src/routes/+error.svelte`, `src/routes/+layout.ts`

**Interfaces:**
- `api.ts`: `apiFetch<T>(path, init?)`, `apiJSON<T>(path, {method, body, csrf})`, `getMe()`, `ApiError { status, code, message, fields }`; 401 redirects `/auth/login`.
- Types: `User`, `MeResponse`, `Service`, `ServiceView`, `StatusResult`, `SystemInfo`, `UnitStatus`, `LogsResult`, `ArchitectureData`, `ArchitectureNode`, `ArchitectureLayer`, `ArchitectureEdge`.
- Layout loads `/api/v1/me`, provides user/CSRF context, sidebar/topbar, theme toggle, command palette (`Ctrl/Cmd+K`), toasts, mobile drawer, skip link.

- [ ] **Step 1: Write Vitest tests** for `apiFetch` error envelope, 401 redirect call, `fetch` credentials/ headers, CSRF action helper, `formatBytes`/date/status mapping.
- [ ] **Step 2: Run tests to fail; implement shell/tokens/components with Tailwind; run `npm run check && npm test` to pass; commit.**
- [ ] **Step 3: Use `designing-web-interfaces` and `designing-cloud-console-ux` directions**: paper-light/dark semantic tokens, system sans/mono, tabular nums, cobalt/teal accent, hairline borders, no gradients/glow/card soup, 44px targets, focus-visible, reduced motion.

### Task 4: Portal pages (overview, services, detail, architecture, account)

**Files:**
- Create/modify: `src/routes/+page.svelte` (overview)
- Create: `src/routes/services/+page.svelte`, `src/lib/components/ServiceCard.svelte`, `ServiceFilters.svelte`
- Create: `src/routes/services/[id]/+page.svelte`, `src/lib/components/LogPanel.svelte`, `OperationPanel.svelte`
- Create: `src/routes/architecture/+page.svelte`, `src/lib/components/ArchitectureCanvas.svelte`, `ArchitectureInspector.svelte`
- Create: `src/routes/account/+page.svelte`
- Tests: `src/lib/filter.test.ts`, `src/lib/architecture.test.ts` (or pure helpers)

**Interfaces:**
- Overview uses `/api/v1/services`, `/api/v1/status`, `/api/v1/system`, `/api/v1/units`, `/api/v1/me`; auto-refresh 30s paused hidden; independent panel errors; attention list.
- Services uses `/api/v1/services`; instant search/category/status filters, URL query sync, grid/list toggle, empty/no-match/reset states.
- Detail loads `/api/v1/services/{id}`, `/api/v1/status`, `/api/v1/units`; admin only loads `/api/v1/units/{unit}/logs`; actions POST `/api/v1/units/{unit}/action` with CSRF, confirm modal/danger forced section, refresh after, toasts; viewer no logs/actions/no admin fetches; 404/403/503 handling.
- Architecture loads `/api/v1/architecture`; port SVG zoom/pan/selection/inspector and Archify views (context/logical/deployment/sso) iframe + fullscreen.
- Account uses `/api/v1/me`; identity/groups/role, Passkeys & MFA (`passkeys_url`), logout POST `/auth/logout` with CSRF, OpenAPI link; theme preference.

- [ ] **Step 1: Write failing pure-logic tests** for service filtering/status priority, architecture node selection/neighbor helpers.
- [ ] **Step 2: Implement pages/components; run `npm run check && npm test && npm run build`; commit.**
- [ ] **Step 3: Verify French copy, accessibility, mobile layouts, no fake/unavailable controls.**

### Task 5: Tests, CI, docs, architecture labels, screenshots

**Files:**
- Modify: `tests/test_portal.py`, `tests/test_sso.py`, `tests/test_archify.py`, `tests/test_prek.py`/`tests/test_graphify.py` if paths change
- Modify: `portal/README.md`, `README.md`, `docs/architecture.md`, `portal/internal/server/architecture.go` labels, Archify source labels/artefacts if portal description changes
- Update: `docs/screenshots/` (new portal captures; remove stale portal-service-form/dashboard etc.; keep/regenerate Archify if needed)

**Interfaces:**
- Python tests assert Node→Go multi-stage Containerfile, package-lock, Make/CI web targets, Svelte sources/no old Pico/templates references, Passkeys link in Svelte account/api, Archify source paths unchanged.
- Screenshots via Go test server (`newTestPortal`) + built SvelteKit `build/` + Playwright Chromium existing in `/tmp/opencode/tools`; admin and viewer sessions; seeded catalog/health/system/units/logs.
- Required files: `portal-overview.png`, `portal-services.png`, `portal-service-detail.png`, `portal-architecture.png`, `portal-account.png`, `portal-error.png`, `portal-mobile.png`, optional `portal-light.png`; regenerate `portal-architecture-archify*.png` if wrapper/labels change.

- [ ] **Step 1: Update Python/Go tests and docs; run `python3 -m unittest discover -s tests`, `go test ./...`, `go vet ./...`.**
- [ ] **Step 2: Build frontend, start test portal, run Playwright across all pages/states/roles/mobile/theme; collect console/page errors, failed requests, CSP/overflow; inspect every screenshot and fix/capture again (use `verifying-web-ui-visually`).**
- [ ] **Step 3: Run `prek run --all-files --stage pre-push`, `scan-secrets`, `graphify update .`; verify clean status; commit all.**

### Task 6: Final verification and delivery report

**Files:** none (verification only)

- [ ] **Step 1: Fresh `prek run --all-files --stage pre-push`**, `npm run check`, `npm test`, `npm run build`, `go test ./...`, `python3 scripts/validate.py`.
- [ ] **Step 2: Verify screenshots exist/size > 0 and worktree clean; commit any remaining plan/graph updates.**
- [ ] **Step 3: Report commands, pages/screenshots, issues fixed, remaining risks (Chromium-only, etc.) in final response.**
