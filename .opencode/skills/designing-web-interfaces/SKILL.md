---
name: designing-web-interfaces
description: Use when designing, redesigning, or polishing any web page, dashboard, app shell, form, or component where visual quality, hierarchy, typography, color, responsive layout, interaction states, or accessibility matter.
---

# Designing Web Interfaces

## Overview

Beautiful web interfaces feel inevitable: the layout matches the job, the
hierarchy tells the eye where to go, and every state looks designed. This is
not decoration applied after functionality.

**Core principle:** ground the design in the real product and its data, choose
a deliberate visual direction, design the whole surface and its states, then
verify it in a browser. Do not ship a template with the product name dropped in.

## When to Use

Use when:
- building a new page, app shell, dashboard, form, modal, or component;
- redesigning or polishing an existing interface;
- an interface works but looks generic, cluttered, inconsistent, or unfinished;
- the user asks to make a UI "beautiful", "professional", "modern", or "close to"
  a known product category.

Do not use for backend-only changes or when the visual surface does not change.

## Workflow

### 1. Read the real product before inventing

Inspect the routes, templates/components, design tokens, real data shapes,
screenshots, and existing constraints. List the pages and meaningful states in
scope. Keep the product's vocabulary, URLs, and actions.

- Separate what exists from what is missing. **Never invent endpoints, metrics,
  history, filters, or destructive controls just to fill a mockup.**
- If a needed capability is absent, omit the control, show an honest
  unavailable/empty state, or explicitly ask for the backend addition.
- Match the existing stack and constraints (framework, CSS strategy, CSP,
  self-hosted assets, localization, auth roles) unless the user asks to change
  them.

### 2. Write a short design direction first

Before touching code, state in a few lines:
- **Who/why:** primary user and the main job of this screen.
- **Visual idea:** a domain-specific concept, not "dark dashboard" or "clean
  modern UI". Example: "calm control plane for a machine you own: dense status
  rows, hairline borders, warm paper light theme."
- **Type + color rationale:** why these faces and semantic colors fit.
- **Density + motion:** compact vs airy, and where motion gives feedback.

Avoid the default palette and stock SaaS composition unless the brand already
requires it: indigo/violet gradients, glowing orbs, centered hero + three cards,
purple-on-black, emoji as icons, and endless rounded cards.

### 3. Build the information hierarchy

- Give each view **one primary job** and one primary action; secondary actions
  stay quieter.
- Use a shell that fits the app: sidebar + topbar for multi-section tools,
  simple header for content pages, tabs for sibling views of one resource.
- Group by meaning, not by visual decoration. Cards only when items are
  independent and comparable; otherwise use sections, dividers, tables, or
  lists. Avoid card soup.
- Use a spacing scale (4/8px base) consistently. Cap prose at ~65–75ch.
- Put live status near the thing it describes. Pair color with text/icon.
- Use tabular figures for metrics, timestamps, sizes, and IDs. Format numbers
  and dates consistently for the locale; never show raw `NaN`/`undefined`.

### 4. Choose type and color deliberately

- Use a small, coherent type scale (usually 5–7 sizes) with clear weight and
  color contrast between title, body, meta, and label.
- Prefer system/self-hosted fonts. Do not add external font/CDN/script requests
  unless the project already allows them.
- Define semantic tokens once: background, surface, elevated, border, text,
  muted, accent, success, warning, danger, focus. Map them into the project's
  CSS/Tailwind config.
- Check both light and dark themes if the product supports them; do not let one
  theme become an afterthought. Ensure WCAG AA contrast for normal text and UI
  boundaries.
- Color is never the only signal: include icon, label, shape, or text.

### 5. Design every state before polish

For every async or interactive surface, define:
- initial/loading (skeleton matching final layout, not a blank screen);
- empty (what it means and the next useful action);
- error (plain message + retry if possible);
- degraded/partial (one failing panel should not blank the page);
- disabled/busy/submitting (prevent double submit; show progress);
- hover, active, focus-visible, selected, and current navigation;
- success feedback (toast/inline confirmation) after mutations;
- destructive confirmation naming the exact target and consequence.

Use real-world content lengths in your head: long emails, URLs, unit names,
French labels, zero values, many tags, error text. Plan truncation/wrapping.

### 6. Make it work across sizes and input methods

- Design mobile (360–390px), tablet, and desktop. Collapse sidebars into a
  drawer, stack grids, and turn dense tables into scrollable regions or cards.
- Minimum ~44px touch targets; no accidental horizontal page scroll.
- Keyboard: logical tab order, visible `:focus-visible`, Escape closes
  overlays, focus is trapped in and restored from modals/menus.
- Accessibility: landmarks, heading order, real labels, `aria-current`,
  `aria-live` for status/toasts, alt text/aria-hidden for decorative icons,
  respect `prefers-reduced-motion`.

### 7. Refine and verify

Spend the polish pass on alignment, optical balance, icon sizing, border and
radius consistency, spacing rhythm, hover/focus states, and dark/light parity.
Review the rendered result with `verifying-web-ui-visually` on every affected
page and key state before claiming completion. Build/typecheck success proves
the code compiles, not that the interface looks good.

## Quick Reference

| Area | Good default | Avoid |
|---|---|---|
| Direction | One domain-specific concept | Stock "modern dark dashboard" |
| Layout | Clear primary job, quiet secondary actions | Hero + identical card grid |
| Cards | Group independent comparable items | Wrapping every section in a card |
| Color | Semantic tokens, AA contrast, text + icon | Neon gradients, color-only status |
| Type | Small scale, strong hierarchy, tabular numbers | 8 sizes, arbitrary fonts |
| States | Loading, empty, error, busy, selected, success | Only the happy path |
| Data | Real API shapes and labels | Invented metrics/actions |
| Responsive | 360–390px → tablet → desktop | Desktop-only fixed widths |
| Accessibility | Keyboard, focus-visible, labels, reduced motion | Div click handlers, unlabeled icons |
| Proof | Browser screenshots + inspection | "Build passes, so it's done" |

## Good Example

A brief for a homelab service console:

> **Job:** answer "what is up and what can I do?" in one scan.
> **Idea:** calm control plane — off-white paper surfaces, ink typography,
> hairline rules, one cobalt accent reserved for links/primary actions.
> **Type:** system sans for UI, monospace for unit names/URLs/logs, tabular
> numbers for metrics.
> **Density:** compact enough for 14 services on a laptop; mobile stacks cards
> and moves navigation into a drawer.
> **States:** skeleton cards, per-panel errors, stale-data timestamp, explicit
> confirm dialog for protected-unit actions.

The code then uses those decisions as tokens and components, not as a new
invention on every page.

## Common Mistakes

| Mistake | Fix |
|---|---|
| Starting with Tailwind/utility classes and deciding the look by accident | Write the short design direction and tokens first |
| Using indigo/violet gradients, glow, glass, or emoji to look "designed" | Use domain-specific hierarchy, type, spacing, and restraint |
| Only redesigning the landing screen | Apply the shell/tokens to every page in scope and check consistency |
| Adding fake "Create", "History", or "Sessions" controls | Use only real endpoints; show honest states or ask for backend work |
| Designing only the happy path | Inventory loading, empty, error, partial, busy, and success states |
| Treating accessibility as a final audit | Build semantics, contrast, focus, keyboard, and responsive rules in from the start |
| Hiding color-only status or tiny icon-only buttons | Add text/icon labels, tooltips/aria-label, and adequate hit areas |
| Calling it done after a green build | Capture and inspect real browser screenshots on all affected pages |
