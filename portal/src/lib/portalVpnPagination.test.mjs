import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { parseLocation, routeToPath, sectionForRoute, routeTitle } from "./portalRoutes.ts";

/** @param {string} path */
const read = (path) => readFileSync(new URL(path, import.meta.url), "utf8");

test("VPN route is first-class with legacy compatibility", () => {
  assert.equal(parseLocation("/vpn").name, "vpn");
  assert.equal(parseLocation("/platform/vpn").name, "vpn");
  assert.equal(routeToPath({ name: "vpn" }), "/vpn");
  assert.equal(sectionForRoute("vpn"), "vpn");
  assert.equal(routeTitle("vpn"), "VPN");
  const platform = parseLocation("/platform/services", "?service=vpn");
  assert.equal(platform.name, "platformServices");
  assert.equal(platform.service, "vpn");
  assert.equal(routeToPath({ name: "platformServices", service: "vpn" }), "/platform/services?service=vpn");
});

test("Sidebar, dedicated VPN screen and PlatformServices expose VPN safely", () => {
  const sidebar = read("./components/Sidebar.svelte");
  const portal = read("./Portal.svelte");
  const vpn = read("./screens/VpnScreen.svelte");
  const services = read("./screens/PlatformServicesScreen.svelte");
  assert.ok(sidebar.includes('path: "/vpn"'), "Sidebar missing VPN entry");
  assert.ok(portal.includes("VpnScreen"), "Portal must render the dedicated VPN screen");
  assert.ok(portal.includes('app.route.name === "vpn"'), "Portal missing vpn route branch");
  assert.ok(vpn.includes('app.me?.kind === "user"'), "VpnScreen must distinguish user accounts");
  assert.ok(vpn.includes("isUser && vpnAccess?.canConnect"), "create/manage UI must be hidden for non-user principals");
  assert.ok(vpn.includes("liés aux comptes utilisateur") || vpn.includes("comptes utilisateur"), "VpnScreen missing clear service principal message");
  assert.ok(vpn.includes("Mes pairs personnels") && vpn.includes("Télécharger .conf") && vpn.includes("QR code"), "VpnScreen missing peer/config/QR UI");
  assert.ok(vpn.includes("nmcli connection import type wireguard file") && vpn.includes("wireGuardFilename"), "VpnScreen missing Fedora WireGuard import help");
  assert.ok(services.includes("nmcli connection import type wireguard file"), "PlatformServices must show Fedora WireGuard import help");
  assert.ok(vpn.includes("actions.loadVpn"), "VpnScreen must lazy-load VPN data");
  assert.ok(services.includes("actions.selectPlatformService"), "PlatformServices must sync ?service= in URL");
  assert.ok(services.includes('actions.navigate("/vpn")'), "PlatformServices must link to /vpn");
  assert.ok(services.includes('app.me?.kind !== "user"'), "PlatformServices must not show create for service principals");
});

test("Portal implements parallel bootstrap, lazy routes, debounce/cancel and pagination", () => {
  const portal = read("./Portal.svelte");
  for (const marker of [
    "Promise.allSettled",
    "loadRouteData",
    "ensurePlatformData",
    "ensureVpnData",
    "invalidateCache",
    "AbortController",
    "setTimeout(() =>",
    "/resources?${params.toString()}",
    "operationsLimit=25",
    "auditLimit=25",
    "activityOpsPage",
    "activityAuditPage",
    "resourcePage",
    "sectionLoading",
  ]) {
    assert.ok(portal.includes(marker), `Portal.svelte missing ${marker}`);
  }
  assert.ok(!portal.includes("app.operations = operationLists.flat()"), "global refresh must not load every project's operations");
  for (const path of [
    "./components/Pagination.svelte",
    "./screens/ResourcesScreen.svelte",
    "./screens/PlatformActivityScreen.svelte",
    "./screens/IdentityUsersScreen.svelte",
    "./screens/IdentityGroupsScreen.svelte",
    "./screens/IdentityApplicationsScreen.svelte",
    "./screens/IdentityRolesScreen.svelte",
    "./screens/IdentityManagedIdentitiesScreen.svelte",
    "./screens/VaultScreen.svelte",
    "./screens/PlatformServicesScreen.svelte",
  ]) {
    const source = read(path);
    if (path.includes("Pagination.svelte")) assert.ok(source.includes("Charger plus"), "Pagination missing load-more");
    else assert.ok(source.includes('components/Pagination.svelte'), `${path} must use Pagination`);
  }
});
