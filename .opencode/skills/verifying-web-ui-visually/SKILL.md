---
name: verifying-web-ui-visually
description: Use when finishing, reviewing, or claiming completion of a web UI change, especially when screenshots, responsive layouts, themes, browser console/CSP errors, interactions, or visual regressions need checking.
---

# Verifying Web UI Visually

## Overview

UI quality is observed, not inferred. A green build, passing unit tests, or
clean diff does not prove that a page renders without overlap, that mobile
works, or that screenshots are current.

**Core principle:** run the real UI in a browser, capture every affected page
and key state, inspect the images yourself, and report evidence before saying
the interface is complete.

## When to Use

Use when:
- finishing or reviewing any change that affects rendered HTML/CSS/JS;
- the user asks for screenshots, a redesign, "make it beautiful", or a visual
  comparison;
- verifying responsive layouts, light/dark themes, modals, loading/error/
  empty states, or browser console/CSP behavior;
- before claiming a UI task is done or committing screenshots to docs.

Do not use as a substitute for unit/API/auth tests; use it alongside them.

## Workflow

### 1. List the verification surface first

Inspect routes/components/tests and write a short matrix:
- **Pages:** every route, including nested/dynamic routes with real seeded IDs,
  the error/404 page, and auth redirects;
- **Roles:** admin and viewer when UI differs;
- **States:** loading, empty, error, partial/degraded, modal/confirm,
  busy/pending, success/toast, stale data;
- **Themes:** dark and light if the product supports both;
- **Viewports:** desktop (e.g. 1440×900), tablet if relevant, mobile 390×844.

If the user says "all pages", cover all routes, not only the landing page.
Replace stale screenshots that show removed features; do not leave them in
`docs/screenshots/` as if current.

### 2. Run the production-like build

- Build the app (`npm run build`, Go binary, container, etc.) and serve the
  built output or the project's test server with realistic seeded data. Do not
  assume dev-server-only warnings or Tailwind purge issues match production.
- For authenticated apps, create/seed admin and viewer sessions through the
  real auth/session path or existing test harness.
- Ensure fonts, icons, and assets are served locally; external/CDN failures are
  failures for self-hosted consoles.

### 3. Check runtime health before screenshots

For each page/state, collect:
- console errors, uncaught `pageerror`, unhandled rejections, hydration warnings;
- failed network requests (`status >= 400`) and missing assets/fonts;
- CSP violations (especially inline script/style or blocked frames in strict
  CSP apps);
- page overflow: `documentElement.scrollWidth > innerWidth` on mobile;
- expected heading/content visible and no `undefined`/`NaN` text.

### 4. Capture and inspect every required screenshot

Use Playwright (or the project's existing browser harness) with deterministic
data and reduced motion. Wait for fonts and data before capture; take both
viewport and `fullPage` where content scrolls.

Suggested Playwright loop for a local preview:

```ts
import { chromium } from "playwright";

const shots = [
  { name: "overview", path: "/", width: 1440, height: 900 },
  { name: "overview-mobile", path: "/", width: 390, height: 844 },
];

const browser = await chromium.launch();
const page = await browser.newPage();
const errors: string[] = [];
page.on("console", (msg) => { if (msg.type() === "error") errors.push(msg.text()); });
page.on("pageerror", (err) => errors.push(err.message));
page.on("response", (res) => { if (res.status() >= 400) errors.push(`${res.status()} ${res.url()}`); });

for (const shot of shots) {
  await page.setViewportSize({ width: shot.width, height: shot.height });
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto(`http://127.0.0.1:4173${shot.path}`, { waitUntil: "networkidle" });
  await page.evaluate(() => document.fonts.ready);
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth);
  if (overflow) errors.push(`${shot.name}: horizontal overflow`);
  await page.screenshot({ path: `screenshots/${shot.name}.png`, fullPage: true });
}
await browser.close();
if (errors.length) { console.error(errors); process.exitCode = 1; }
```

Name screenshots clearly (`portal-overview.png`, `portal-overview-mobile.png`,
`portal-service-detail-logs.png`, etc.), save them in the requested docs
folder, and keep the same names referenced by docs.

**Open and inspect every screenshot yourself.** Look for:
- hierarchy, spacing rhythm, alignment, card/border/radius consistency;
- clipped/overlapping text, awkward wrapping, horizontal overflow, empty gaps;
- low contrast, missing focus indication, status color alone;
- long URLs/unit names/descriptions, zero/missing values, empty states;
- dark/light parity, mobile stacking, drawer/modal layering;
- stale screenshots, wrong locale, placeholder/`undefined` content.

Fix issues and recapture; do not report an unverified fix.

### 5. Exercise interactions and accessibility

Test at least the paths changed in the task:
- open/close mobile drawer, menus, tabs, command palette, modal focus trap and
  Escape, focus return to trigger;
- actions: confirmation modal, pending/disabled state, success toast, error
  state, refresh of real data;
- viewer vs admin visibility (admin logs/actions must not render or fetch for
  viewers);
- keyboard tab order, labels, `aria-live`, reduced motion, ~44px touch targets;
- auto-refresh/stale banner behavior if present.

### 6. Report the evidence

Before any completion claim, report:
- commands/builds run and their outcome;
- routes, roles, states, viewports, and themes covered;
- exact screenshot paths;
- issues found and fixed (with recapture confirmation);
- anything not verified and remaining risks (e.g. only Chromium tested, real
  Safari/Firefox or production auth not exercised).

If the browser step is blocked (no browser binary, server failure, etc.), state
the exact blocker and that visual completion is not confirmed. Never claim the
UI "looks good" from CSS/code review or unit tests alone.

## Quick Reference

| Check | Evidence required |
|---|---|
| All pages | Route list + screenshot per route/test server response |
| Mobile | 390×844 capture + no horizontal overflow |
| Themes | Light/dark captures if supported, inspected for contrast |
| States | Loading/empty/error/partial/modal/busy/success captures as relevant |
| Console/CSP | Zero console/page errors, zero failed asset/API requests, no CSP blocks |
| Admin/viewer | Separate captures or assertions showing role boundaries |
| Interactivity | Keyboard/drawer/modal/action check results |
| Report | Commands, paths, findings, fixed issues, remaining risks |

## Common Mistakes

| Mistake | Fix |
|---|---|
| "Build and unit tests pass, so the redesign is done" | Run browser verification and inspect screenshots |
| Capturing only the landing page | Enumerate and capture every route/state, including 404/error |
| Screenshot without waiting for data/fonts/network | Wait for `networkidle`/data/fonts, then capture |
| Checking desktop only | Add mobile 390×844 and check overflow/wrapping |
| Ignoring console/CSP/failed requests | Collect errors and fail on them before reporting |
| Leaving old screenshots that show removed features | Replace/delete stale captures and update doc references |
| Assuming dark/light both look good | Capture and inspect both if supported |
| Claiming visual success without opening images | Read the screenshots and record what you saw |
| Hiding uncertainty | State exact unverified risks or blocker |

## Red Flags

- "The CSS looks right in code."
- "Tests pass, screenshots are optional."
- "I checked the homepage; the others share the layout."
- "Mobile will probably be fine."
- "The screenshot script ran; I didn't look at the images."
- "I couldn't start the browser, but it should work."
