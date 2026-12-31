import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  MEET_MEETINGS_SECTION_ID,
  navigateServiceTarget,
  normalizeRoutePath,
  revealServiceSection,
  serviceAccessTarget,
  serviceSectionIdForRoute,
} from "./serviceAccess.ts";
import { resolveLocation } from "./portalRoutes.ts";

/** @param {string} path */
const read = (path) => readFileSync(new URL(path, import.meta.url), "utf8");

function fakeMeetingsElement() {
  /** @type {any[]} */
  const scrolled = [];
  /** @type {any[]} */
  const focused = [];
  return {
    scrolled,
    focused,
    /** @param {any} options */
    scrollIntoView(options) { scrolled.push(options); },
    /** @param {any} [options] */
    focus(options) { focused.push(options); },
  };
}

/** @param {any} element @param {() => boolean} [mounted] */
function fakeDocument(element, mounted = () => true) {
  return {
    /** @param {string} id */
    getElementById(id) { return id === MEET_MEETINGS_SECTION_ID && mounted() ? element : null; },
  };
}

test("Meet route target stays stable and resolves to the platform services detail route", () => {
  const target = serviceAccessTarget({ id: "meet", endpoints: ["https://meet.example.test"] }, { tenant: { name: "acme" } });
  assert.deepEqual(target, { kind: "route", route: "/platform/services?service=meet", label: "Ouvrir MiniCloud Meet" });
  const resolved = resolveLocation("/platform/services", "?service=meet");
  assert.equal(resolved.route.name, "platformServices");
  assert.equal(resolved.route.service, "meet");
  assert.equal(serviceSectionIdForRoute(target.route), MEET_MEETINGS_SECTION_ID);
  assert.equal(normalizeRoutePath("/platform/services/?service=meet#meet-meetings"), "/platform/services?service=meet");
});

test("Meet route click from /platform/services navigates and reveals Réunions once mounted", () => {
  const target = serviceAccessTarget({ id: "meet" }, {});
  const element = fakeMeetingsElement();
  let mounted = false;
  /** @type {string[]} */
  const navigations = [];
  /** @type {Array<() => void>} */
  const scheduled = [];
  const actions = {
    /** @param {string} path */
    navigate(path) {
      navigations.push(path);
      mounted = true;
    },
  };
  const outcome = navigateServiceTarget(actions, target, "/platform/services", {
    document: fakeDocument(element, () => mounted),
    schedule: (fn) => scheduled.push(fn),
  });
  assert.equal(outcome, "navigated");
  assert.deepEqual(navigations, ["/platform/services?service=meet"]);
  assert.equal(element.scrolled.length, 0, "reveal waits until the detail screen is mounted");
  assert.equal(scheduled.length, 1);
  scheduled[0]();
  assert.deepEqual(element.scrolled, [{ behavior: "smooth", block: "start" }]);
  assert.equal(element.focused.length, 1, "Réunions section receives focus");
});

test("Meet route click from /platform/services?service=meet is not a silent no-op", () => {
  const target = serviceAccessTarget({ id: "meet" }, {});
  const element = fakeMeetingsElement();
  let navigations = 0;
  const actions = { navigate() { navigations += 1; } };
  const outcome = navigateServiceTarget(actions, target, "/platform/services?service=meet", {
    document: fakeDocument(element),
    schedule: () => assert.fail("already mounted section must be revealed immediately"),
  });
  assert.equal(outcome, "focused");
  assert.equal(navigations, 0, "same-route action must not reload or duplicate history");
  assert.deepEqual(element.scrolled, [{ behavior: "smooth", block: "start" }]);
  assert.equal(element.focused.length, 1);
});

test("revealServiceSection reports missing containers without throwing", () => {
  assert.equal(revealServiceSection("/platform/services?service=meet", null), false);
  assert.equal(revealServiceSection("/platform/services?service=meet", { getElementById: () => null }), false);
  assert.equal(revealServiceSection("/vpn", fakeDocument(fakeMeetingsElement())), false);
});

test("Meet access buttons, meetings anchor and route scroll reset are wired in the portal", () => {
  const panel = read("./components/ServiceAccessPanel.svelte");
  const services = read("./screens/PlatformServicesScreen.svelte");
  const meet = read("./components/service-detail/MeetServicePanel.svelte");
  const portal = read("./Portal.svelte");
  for (const source of [panel, services]) {
    assert.ok(source.includes("navigateServiceTarget(actions, item.target)"), "route buttons must use navigateServiceTarget");
    assert.ok(!source.includes("actions.navigate(item.target.route)"), "route buttons must not call navigate directly");
  }
  assert.ok(meet.includes("id={MEET_MEETINGS_SECTION_ID}"), "meetings panel must expose a stable anchor id");
  assert.ok(meet.includes('tabindex="-1"'), "meetings panel must be programmatically focusable");
  assert.ok(meet.includes('role="region"'), "meetings panel must be an accessible region");
  assert.ok(meet.includes(".meet-meetings-section:focus"), "meetings panel must show a visible focus ring");
  assert.ok(portal.includes("function resetRouteScroll()"), "Portal must reset scroll between routes");
  assert.ok(portal.includes("resetRouteScroll()"), "applyLocation must call resetRouteScroll on route changes");
});
