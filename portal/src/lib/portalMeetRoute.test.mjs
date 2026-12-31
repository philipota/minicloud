import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  BROKER_SERVICE_SECTION_ID,
  CHAT_SERVICE_SECTION_ID,
  MEET_MEETINGS_SECTION_ID,
  navigateServiceTarget,
  normalizeRoutePath,
  prefersReducedMotion,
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

/** @param {Array<() => void>} queue */
function runNextScheduled(queue) {
  const next = queue.shift();
  assert.ok(next, "expected a scheduled reveal attempt");
  next();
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

test("Meet route click from /platform/services retries until Réunions is mounted after async services load", () => {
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
  runNextScheduled(scheduled);
  assert.equal(element.scrolled.length, 0, "missing panel schedules another bounded retry");
  assert.equal(scheduled.length, 1, "the retry loop stays active while the services load");
  mounted = true;
  runNextScheduled(scheduled);
  assert.deepEqual(element.scrolled, [{ behavior: "smooth", block: "start" }]);
  assert.equal(element.focused.length, 1, "Réunions section receives focus");
  assert.equal(scheduled.length, 0, "reveal stops retrying once the section is focused");
});

test("Reveal retries are bounded when the service panel never mounts", () => {
  const target = serviceAccessTarget({ id: "meet" }, {});
  /** @type {Array<() => void>} */
  const scheduled = [];
  let executed = 0;
  navigateServiceTarget({ navigate() {} }, target, "/platform/services", {
    document: fakeDocument(fakeMeetingsElement(), () => false),
    schedule: (fn) => scheduled.push(fn),
    maxRevealAttempts: 4,
  });
  while (scheduled.length) {
    executed += 1;
    runNextScheduled(scheduled);
  }
  assert.equal(executed, 4, "retry loop stops after the configured attempt bound");
});

test("Reduced motion disables smooth scrolling for the Réunions reveal", () => {
  const target = serviceAccessTarget({ id: "meet" }, {});
  const element = fakeMeetingsElement();
  /** @type {string[]} */
  const queries = [];
  /** @param {string} query */
  const matchMedia = (query) => {
    queries.push(query);
    return { matches: query === "(prefers-reduced-motion: reduce)" };
  };
  assert.equal(prefersReducedMotion(matchMedia), true);
  assert.deepEqual(queries, ["(prefers-reduced-motion: reduce)"]);
  queries.length = 0;
  assert.equal(renderWithMatchMedia(target, element, matchMedia), "focused");
  assert.deepEqual(queries, ["(prefers-reduced-motion: reduce)"]);
  assert.deepEqual(element.scrolled, [{ behavior: "auto", block: "start" }]);
  assert.equal(element.focused.length, 1);

  const normalElement = fakeMeetingsElement();
  assert.equal(renderWithMatchMedia(target, normalElement, () => ({ matches: false })), "focused");
  assert.deepEqual(normalElement.scrolled, [{ behavior: "smooth", block: "start" }]);
});

/**
 * @param {any} target
 * @param {any} element
 * @param {(query: string) => any} matchMedia
 */
function renderWithMatchMedia(target, element, matchMedia) {
  return navigateServiceTarget({ navigate() {} }, target, "/platform/services?service=meet", {
    document: fakeDocument(element),
    matchMedia,
    schedule: () => assert.fail("already mounted section must be revealed immediately"),
  });
}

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

test("Broker access route focuses the broker service panel instead of a same-route no-op", () => {
  assert.equal(serviceSectionIdForRoute("/platform/services?service=broker"), BROKER_SERVICE_SECTION_ID);
  const target = { kind: "route", route: "/platform/services?service=broker", label: "Gérer mon accès" };
  const element = fakeMeetingsElement();
  const doc = {
    /** @param {string} id */
    getElementById(id) { return id === BROKER_SERVICE_SECTION_ID ? element : null; },
  };
  let navigations = 0;
  const outcome = navigateServiceTarget({ navigate() { navigations += 1; } }, target, "/platform/services?service=broker", {
    document: doc,
    schedule: () => assert.fail("already mounted broker panel must be revealed immediately"),
  });
  assert.equal(outcome, "focused");
  assert.equal(navigations, 0, "same-route broker action must not reload or duplicate history");
  assert.deepEqual(element.scrolled, [{ behavior: "smooth", block: "start" }]);
  assert.equal(element.focused.length, 1, "broker service panel receives focus");

  const brokerPanel = read("./components/service-detail/MessageBrokerPanel.svelte");
  assert.ok(brokerPanel.includes("id={BROKER_SERVICE_SECTION_ID}"), "broker panel must expose a stable anchor id");
  assert.ok(brokerPanel.includes('tabindex="-1"'), "broker panel must be programmatically focusable");
  assert.ok(brokerPanel.includes('role="region"'), "broker panel must be an accessible region");
  assert.ok(brokerPanel.includes(".broker-service-section:focus"), "broker panel must show a visible focus ring");
});

test("Chat access route focuses the chat simple panel", () => {
  assert.equal(serviceSectionIdForRoute("/platform/services?service=chat"), CHAT_SERVICE_SECTION_ID);
  const target = serviceAccessTarget({ id: "chat", endpoints: ["https://chat.example.test"] }, { tenant: { name: "acme" } });
  assert.equal(target.kind, "route");
  assert.equal(target.route, "/platform/services?service=chat");
  assert.equal(target.label, "Ouvrir MiniCloud Chat");
  const element = fakeMeetingsElement();
  const doc = {
    /** @param {string} id */
    getElementById(id) { return id === CHAT_SERVICE_SECTION_ID ? element : null; },
  };
  const outcome = navigateServiceTarget({ navigate() { assert.fail("same-route chat action must not navigate"); } }, target, "/platform/services?service=chat", {
    document: doc,
    schedule: () => assert.fail("already mounted chat panel must be revealed immediately"),
  });
  assert.equal(outcome, "focused");
  assert.deepEqual(element.scrolled, [{ behavior: "smooth", block: "start" }]);
  assert.equal(element.focused.length, 1, "chat service panel receives focus");
  const chatPanel = read("./components/service-detail/ChatServicePanel.svelte");
  assert.ok(chatPanel.includes("id={CHAT_SERVICE_SECTION_ID}"));
  assert.ok(chatPanel.includes('tabindex="-1"'));
  assert.ok(chatPanel.includes('role="region"'));
  assert.ok(chatPanel.includes(".chat-service-section:focus"));
});
