import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

/** @param {string} path */
const read = (path) => readFileSync(new URL(path, import.meta.url), "utf8");

test("Sidebar exposes the missing portal routes", () => {
  const sidebar = read("./components/Sidebar.svelte");
  const portal = read("./Portal.svelte");
  for (const path of [
    "/identity/groups",
    "/identity/roles",
    "/identity/managed-identities",
    "/organization/subscriptions",
    "/platform/settings",
    "/resources/architecture",
  ]) {
    assert.ok(sidebar.includes(`path: "${path}"`), `Sidebar missing route ${path}`);
  }
  assert.ok(portal.includes("route={app.route.name}"), "Portal must pass route name to Sidebar");
});

test("VaultScreen keeps secret values out of lists and clears reveal/form state", () => {
  const vault = read("./screens/VaultScreen.svelte");
  assert.ok(vault.includes("actions.revealVaultSecret"), "secret reveal must go through the guarded action");
  assert.ok(vault.includes("<SecretReveal value={app.vaultReveal.value}"), "revealed values must render only through SecretReveal");
  assert.ok(vault.includes("SecretReveal") && vault.includes("CopyValue"), "vault screen must use SecretReveal/CopyValue");
  assert.ok(!/item\.value|secret\.value|\{value\}/.test(vault), "secret list items must never render a value field");
  assert.ok(vault.includes("actions.clearVaultReveal()"), "revealed values must be clearable");
  const closeSecret = vault.slice(vault.indexOf("function closeSecret()"), vault.indexOf("async function submitSecret()"));
  assert.ok(closeSecret.includes('secretValue = ""'), "closing the secret drawer must clear the secret value");
  const closeCreate = vault.slice(vault.indexOf("function closeCreateVault()"), vault.indexOf("async function createPlatformVault()"));
  assert.ok(closeCreate.includes('createVaultEntries = [{ key: "", value: "" }]'), "closing the create drawer must clear entry values");
});

test("Portal purges session state, clears secrets on route change and reports logout failures", () => {
  const portal = read("./Portal.svelte");
  for (const marker of [
    "function resetSessionState(",
    "function purgeSecrets(",
    "onUnauthorized: () => {",
    "resetSessionState({ loginNote: \"Session expirée. Veuillez vous reconnecter.\" });",
    "if (routeChanged) { purgeSecrets(); clearError(); }",
    "Échec de la déconnexion",
    "resetSessionState({ loginNote: \"Déconnecté.\" });",
    "app.errorStatus === 403",
  ]) {
    assert.ok(portal.includes(marker), `Portal.svelte missing ${marker}`);
  }
  assert.ok(!portal.includes('onUnauthorized: () => { app.bearer = ""; app.me = null; }'), "onUnauthorized must reset all session state");
});

test("Sensitive rotations/removals ask for confirmation and DNS records delete from the loaded zone", () => {
  const detail = read("./screens/ResourceDetailScreen.svelte");
  const appScreen = read("./screens/IdentityApplicationScreen.svelte");
  const groups = read("./screens/IdentityGroupsScreen.svelte");
  const messaging = read("./screens/MessagingDNSScreen.svelte");
  assert.ok(detail.includes('actions.askConfirm("Rotationner le secret"'), "secret rotation must be confirmed");
  assert.ok(appScreen.includes('actions.askConfirm("Rotationner le secret client"'), "client secret rotation must be confirmed");
  assert.ok(groups.includes("confirmRemoveMember(") && groups.includes('actions.askConfirm("Retirer le membre"'), "group member removal must be confirmed");
  assert.ok(messaging.includes("deleteDNSRecord(app.dnsZone,"), "DNS record deletion must use the loaded zone");
  assert.ok(!messaging.includes("deleteDNSRecord(recordZone,"), "DNS record deletion must not use the input field zone");
});

test("Services hub and dedicated service screen keep access controls and secrets panels separated", () => {
  const hub = read("./screens/PlatformServicesScreen.svelte");
  const detail = read("./screens/PlatformServiceDetailScreen.svelte");
  assert.ok(hub.includes("serviceAccessTarget") && hub.includes("Configurer"), "services hub must expose access-aware card actions");
  assert.ok(detail.includes("ServiceAccessPanel"), "service detail must keep ServiceAccessPanel");
  assert.ok(detail.includes("actions.clearPlatformSecrets"), "service detail must clear one-time secrets on unmount");
  assert.ok(detail.includes("SharedServiceConfigPanel"), "service detail must keep persisted configuration panel");
});

test("Portal test script and local CI run the node tests", () => {
  const pkg = JSON.parse(read("../../package.json"));
  assert.equal(pkg.scripts.test, "node --test src/lib/*.test.mjs");
  const ci = read("../../../scripts/ci_local.sh");
  assert.ok(ci.includes("npm run check && npm run build && npm test"), "ci_local.sh must run npm test after check/build");
});
