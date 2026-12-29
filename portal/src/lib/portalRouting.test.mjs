import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { resolveLocation, routeToPath } from "./portalRoutes.ts";

const portalSource = () => readFileSync(new URL("./Portal.svelte", import.meta.url), "utf8");

test("resolveLocation parses deep links used on initial bootstrap and reload", () => {
  /** @type {Array<[string, string, (route: any) => boolean, string]>} */
  const cases = [
    ["/vpn", "", (route) => route.name === "vpn", "/vpn"],
    ["/platform/services", "?service=vpn", (route) => route.name === "platformServices" && route.service === "vpn", "/platform/services?service=vpn"],
    ["/resources/res-123", "", (route) => route.name === "resource" && route.uid === "res-123", "/resources/res-123"],
    ["/identity/applications/app-456", "", (route) => route.name === "identityApplication" && route.clientId === "app-456", "/identity/applications/app-456"],
    ["/identity/users", "", (route) => route.name === "identityUsers", "/identity/users"],
    ["/resources", "?q=orders&type=db/postgresql", (route) => route.name === "resources" && route.q === "orders" && route.type === "db/postgresql", "/resources?q=orders&type=db%2Fpostgresql"],
  ];
  for (const [pathname, search, matches, expectedPath] of cases) {
    const resolved = resolveLocation(pathname, search);
    assert.equal(resolved.redirect, null, `${pathname}${search} should not redirect`);
    assert.ok(matches(resolved.route), `unexpected route for ${pathname}${search}: ${JSON.stringify(resolved.route)}`);
    assert.equal(routeToPath(resolved.route), expectedPath);
  }
});

test("resolveLocation applies legacy redirects before route parsing", () => {
  const legacyVpn = resolveLocation("/platform/vpn", "");
  assert.equal(legacyVpn.redirect, "/vpn");
  assert.equal(legacyVpn.route.name, "vpn");
  const platformVpn = resolveLocation("/platform/vpn", "?from=bookmark");
  assert.equal(platformVpn.redirect, "/vpn?from=bookmark");
  assert.equal(platformVpn.route.name, "vpn");
  const legacyActivity = resolveLocation("/activity", "?tab=audit");
  assert.equal(legacyActivity.redirect, "/platform/activity?tab=audit");
  assert.equal(legacyActivity.route.name, "platformActivity");
  const legacyArchitecture = resolveLocation("/architecture", "?view=cloud&select=node-1");
  assert.equal(legacyArchitecture.redirect, "/resources/architecture?view=cloud&select=node-1");
  assert.equal(legacyArchitecture.route.name, "architecture");
  assert.equal(legacyArchitecture.route.mode, "cloud");
  assert.equal(legacyArchitecture.route.select, "node-1");
});

test("Portal bootstrap resolves the current window location without double-loading route data", () => {
  const source = portalSource();
  const refreshStart = source.indexOf("async refreshAll()");
  const refreshEnd = source.indexOf("async refreshSharedServices()", refreshStart);
  assert.ok(refreshStart >= 0 && refreshEnd > refreshStart, "refreshAll not found");
  const refreshBody = source.slice(refreshStart, refreshEnd);
  assert.ok(refreshBody.includes("await actions.applyLocation()"), "refreshAll must apply the current location");
  assert.ok(!refreshBody.includes("await loadRouteData()"), "refreshAll must not separately load the default route");
  const applyStart = source.indexOf("async applyLocation(");
  const applyBody = source.slice(applyStart, applyStart + 1200);
  assert.ok(applyBody.includes("resolveLocation("), "applyLocation must use the shared location resolver");
  assert.ok(!applyBody.includes("parseLocation("), "applyLocation must not bypass legacy redirect resolution");
  const identityBranch = source.indexOf('name === "identityApplication"');
  assert.ok(identityBranch >= 0, "identityApplication route branch missing");
  const loadAppStart = source.indexOf("async loadApplication(");
  const loadAppBody = source.slice(loadAppStart, loadAppStart + 1800);
  assert.ok(loadAppBody.includes("Promise.allSettled"), "loadApplication must load dependencies with Promise.allSettled");
  assert.ok(loadAppBody.includes("/groups?limit=200") && loadAppBody.includes("/directory/users?limit=200"),
    "loadApplication must load groups/users for the group autocomplete");
});
