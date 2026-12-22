---
name: designing-cloud-console-ux
description: Use when designing or improving a cloud console, homelab portal, admin dashboard, or resource-management UI with health status, system metrics, inventories, logs, protected actions, or architecture views.
---

# Designing Cloud Console UX

## Overview

A cloud console is an instrument, not a marketing dashboard. Its job is
**situational awareness and safe action**: what is running, what is wrong,
what changed, and what can I do now.

**Core principle:** design from the real backend contract and operational
roles. Never invent resources, metrics, history, or destructive controls to
make a screen look fuller. Status and actions must be trustworthy.

## When to Use

Use when working on:
- homelab portals, mini-cloud consoles, admin dashboards, infrastructure
  panels, control planes;
- pages showing service health, systemd/process state, resource usage, logs,
  architecture/dependency graphs, or operational actions;
- UX reviews where operators need to scan status and act safely.

Do not use for purely presentational marketing pages or simple CRUD forms with
no operational state.

## Workflow

### 1. Ground the design in the actual contract

Before designing screens, inspect the API routes, response fields, auth roles,
and existing UI vocabulary. Make two lists: **available data/actions** and
**missing capabilities**.

- Use only fields the backend really returns and actions it really supports.
- Do not invent hosts, maintenance modes, histories, sessions, time-series
  charts, editable profiles, or create/delete buttons that do not exist.
- If a capability is missing, omit it, show an honest "unavailable" state, or
  explicitly ask for the backend change. Never render dead controls.
- Keep existing URLs, role rules, CSRF/auth flows, and audit boundaries.

### 2. Define the status vocabulary

Show each independent signal separately, especially **HTTP health** and
**systemd/process state**. One does not prove the other.

- Use plain labels plus icon/shape plus color: e.g. `En ligne`, `Hors ligne`,
  `Non testé`; `Actif`, `Arrêté`, `Échec`, transitional states.
- Do not collapse signals into a new "degraded/maintenance" status unless the
  backend provides it or the user explicitly approves the derivation rule.
- Missing data is `—` / "Non testé" / "Indisponible", never `0`.
- Show freshness: last checked time, refreshing/busy state, stale-data notice
  when data is old. Keep last good data visible when a refresh fails.
- Never color alone; pair every status with text and an icon or shape.

### 3. Shape the information architecture

Typical shell:
- persistent sidebar for multi-section consoles, active item marked with
  `aria-current` and more than just color;
- top bar with breadcrumb/page context, last-updated/freshness, refresh control,
  theme/user menu;
- mobile: top bar + labeled menu button + slide-over drawer, focus return and
  Escape close; content stacks, tables become cards or safe scroll regions;
- URL state for catalog filters, selected resource, architecture selection, and
  tabs where practical so back/refresh preserves context.

Recommended page roles:
- **Overview**: immediate situational awareness and triage.
- **Inventory / catalog**: find and compare resources.
- **Resource detail**: diagnose, inspect logs, and perform role-gated actions.
- **Architecture / topology**: understand relationships and jump to resources.
- **Account / security**: identity, role, security links, sign-out.

### 4. Overview page

Lead with operational truth, not vanity charts:
- summary counts computed from loaded data (total, healthy, down, unknown,
  attention needed) and the timestamp;
- **Needs attention / anomalies** first when there are problems, otherwise a
  calm all-clear state;
- real host/system metrics (CPU, RAM, swap, disks) with values, units, totals,
  and usage bars; show warning/danger only against real percentages or defined
  thresholds;
- services overview with distinct health/systemd badges and a clear link to
  catalog/detail;
- admin-only recent activity only if such an endpoint exists;
- one primary refresh action and auto-refresh that pauses when the tab is hidden.

### 5. Inventory / catalog page

- Instant search, category/status filters, optional sort, result count, and
  grid/list toggle; filters should be client-fast and URL-addressable.
- Each item shows identity, short description, category, separate health and
  unit status, tags, and a primary **Open/Manage** affordance.
- Distinguish no-items-at-all from no-filter-matches; offer clear-filters.
- Do not put destructive operations in dense catalog cards or tables. Actions
  belong on the resource detail page.
- Unknown/unavailable statuses sort last; never hide them as healthy.

### 6. Resource detail page

- Header: breadcrumb, resource name/ID, description/category, role/protected
  badge if relevant, separate status chips, primary **Open** button (public URL
  with internal URL fallback or clearly labeled secondary).
- Sections/tabs such as Access, Operations, Logs; keep real identifiers and
  URLs copyable and wrap long values without breaking layout.
- **Viewer / non-admin**: read-only metadata and access. Do not render or fetch
  admin logs/action panels. A 403 shows an access-denied state, never cached
  admin content.
- **Admin operations**: group normal lifecycle actions separately from forced
  actions. Use the real action set only. Disable/hide actions that do not apply
  (e.g. no unit, agent disabled).
- **Confirmation**: destructive/forced actions open an accessible modal naming
  the exact resource and unit, consequence, cancel and verb button. Forced
  actions live behind a clearly marked danger affordance and explicit warning.
  While submitting, disable duplicate actions and show pending text; on success
  show feedback and re-fetch status/logs; on error keep context and show a
  plain message. Never optimistically flip operational state.
- **Logs** (admin only): monospace panel with real lines, refresh/copy if
  supported, loading/empty/error states, bounded height and safe wrapping or
  horizontal scroll inside the panel. Do not add fake streaming/level filters
  unless the API supports them.

### 7. Architecture / topology page

- Interactive diagram with zoom/pan, selection, and a details inspector
  (name, role/subtitle, statuses, links, related service).
- Provide a keyboard/list alternative where practical; never rely on hover only.
- No mutating operations inside the graph; link to resource detail.
- Keep existing static/embedded diagram artifacts working; do not replace a
  working viewer with a fragile rewrite without need.

### 8. Account page

Use only real identity data and capabilities: name/username, groups/admin role,
Passkeys & MFA link, sign-out with CSRF, API/OpenAPI links, theme preference if
the app supports it. Do not invent password changes, active sessions, or
profile editing unless the backend actually provides them.

### 9. Failure isolation and feedback

- Each async panel owns its loading, empty, error, and partial states; one
  failing metrics/logs/architecture endpoint must not blank the whole page.
- Loading skeletons match final layout and avoid jank. Keep existing content
  during refresh; show busy/spinner and announce results with `aria-live`.
- Distinguish auth expiry (redirect/login), forbidden (403), disabled agent
  (503), not found (404), validation/conflict if present, and generic failures.
- Preserve last good data with a visible stale marker on refresh failure.
- Polling pauses when the document is hidden and resumes on visibility.

### 10. Safety, accessibility, and responsiveness

- Preserve role boundaries: admins only for logs/actions/forced actions; do not
  leak secrets, CSRF tokens, or admin data into viewer pages.
- Keep CSP/auth constraints intact; no external CDN assets or inline script
  hacks unless the project explicitly permits them.
- Semantic landmarks, one `h1`, heading order, labels, visible focus rings,
  keyboard-operable drawer/menus/dialogs, focus trap and restore, Escape close,
  `aria-live` for status/toasts, `prefers-reduced-motion`, AA contrast.
- Touch targets ~44px; test 390px mobile, tablet, desktop; avoid page overflow.
- Numbers/bytes/timestamps formatted consistently and in the user's locale;
  tabular numbers for metrics and tables.

## Quick Reference

| Page | Primary job | Must include | Do not invent |
|---|---|---|---|
| Overview | Scan and triage | Summary counts, attention list, real metrics, freshness, refresh | History, hosts, sparklines without data |
| Catalog | Find and compare | Search, filters, separate statuses, open/manage link, empty states | Bulk stop/delete, fake categories |
| Detail | Diagnose and act | Access, metadata, admin logs, role-gated actions, confirm modal | Logs for viewers, unsupported actions |
| Architecture | Understand relationships | Zoom/pan/select, inspector, links to services, list fallback | Dangerous mutations, fake dependencies |
| Account | Identity and security | Identity, groups/role, Passkeys link, logout, API docs | Session management, profile edit without API |

## Common Mistakes

| Mistake | Fix |
|---|---|
| Inventing hosts, history, sessions, or maintenance status to fill a mockup | Design from the real API; omit or show unavailable; ask for backend work |
| Merging HTTP health and systemd state into one vague badge | Show both signals separately; use text + icon + color |
| Hiding admin panels with CSS while still fetching them for viewers | Do not render or fetch admin-only data for non-admins; enforce on backend too |
| Putting Stop/Restart/Force buttons in catalog list/cards | Keep mutations on resource detail with explicit confirmation |
| Optimistically changing status after an action | Show pending, then re-fetch real state; surface server errors |
| Showing fake "live" updates or zero for missing values | Use real polling + timestamps, `—` for unavailable, stale banner on failure |
| A single global spinner/error for every panel | Isolate panel loading/errors; keep last good data |
| Only designing desktop admin happy path | Check viewer, empty, error, partial, busy, modal, mobile, and keyboard states |
| Making logs/actions look harmless to force speed | Use danger affordances, consequence copy, and explicit force warning |

## Good Example

A service detail page grounded in a real API:

```text
Services / Git & CI
Git & CI                         [HTTP: En ligne] [systemd: Actif]
Dépôts Git, revues et intégration continue.        [Ouvrir] [Rafraîchir]

Accès               | Exploitation
URL publique        | Unité systemd : forgejo.service
URL interne         | État : Actif (running)
Healthcheck         | Version / mis à jour
Tags                |

Logs récents (admin)             Opérations (admin)
[terminal panel] [Copier]        [Démarrer] [Redémarrer] [Recharger] [Arrêter]
                                 ▸ Actions forcées (danger)
```

Every label comes from the API or catalog; viewer mode shows Access and
Exploitation read-only with no log/action requests.
