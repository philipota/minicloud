import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { parseLocation, routeToPath, routeTitle } from "./portalRoutes.ts";
import {
  keyVaultInventoryPath,
  keyVaultPathToken,
  keyVaultCollectionPath,
  keyVaultItemPath,
  keyVaultPermissions,
  vaultTypeLabel,
  vaultCounts,
  vaultResourcePath,
  keyVaultItemName,
  keyVaultItemVersion,
  keyVaultNameValid,
  keyVaultSecretNameValid,
  parseDnsNames,
  filterVaultAssignments,
} from "./portalKeyVault.ts";

/** @param {string} path */
const read = (path) => readFileSync(new URL(path, import.meta.url), "utf8");

test("KeyVault URLs use the unified inventory and Azure-compatible data-plane endpoints", () => {
  assert.equal(keyVaultInventoryPath("acme"), "/api/v1/tenants/acme/keyvault/vaults");
  assert.equal(keyVaultInventoryPath("acme", "?limit=10"), "/api/v1/tenants/acme/keyvault/vaults?limit=10");

  const platform = { uid: "set-1", name: "platform-gh", kind: "platform" };
  assert.equal(keyVaultPathToken(platform), "platform-gh");
  assert.equal(keyVaultPathToken({ uid: "internal-1", name: "internal:scope/name" }), "internal-1");
  assert.equal(keyVaultCollectionPath(platform, "secrets"), "/api/v1/keyvault/platform-gh/secrets?api-version=7.4");
  assert.equal(keyVaultCollectionPath(platform, "keys"), "/api/v1/keyvault/platform-gh/keys?api-version=7.4");
  assert.equal(keyVaultCollectionPath(platform, "certificates"), "/api/v1/keyvault/platform-gh/certificates?api-version=7.4");
  assert.equal(keyVaultItemPath(platform, "secrets", "db-pass"), "/api/v1/keyvault/platform-gh/secrets/db-pass?api-version=7.4");
  assert.equal(keyVaultItemPath(platform, "secrets", "api_key"), "/api/v1/keyvault/platform-gh/secrets/api_key?api-version=7.4");
  assert.equal(keyVaultItemPath(platform, "secrets", "shared-services/meet/meetings/m1/metadata"), "/api/v1/keyvault/platform-gh/secrets/shared-services%2Fmeet%2Fmeetings%2Fm1%2Fmetadata?api-version=7.4");
  assert.equal(keyVaultItemPath(platform, "secrets", "db-pass", { versions: true }), "/api/v1/keyvault/platform-gh/secrets/db-pass/versions?api-version=7.4");
  assert.equal(keyVaultItemPath(platform, "keys", "enc-key"), "/api/v1/keyvault/platform-gh/keys/enc-key?api-version=7.4");
  assert.equal(keyVaultItemPath(platform, "certificates", "web"), "/api/v1/keyvault/platform-gh/certificates/web?api-version=7.4");
});

test("Vault inventory labels, counts, resource links and permissions come from real metadata", () => {
  assert.equal(vaultTypeLabel("platform"), "Plateforme");
  assert.equal(vaultTypeLabel("resource"), "Ressource");
  assert.equal(vaultTypeLabel("internal"), "Interne");
  const vault = {
    uid: "vault-res-1",
    name: "orders",
    kind: "resource",
    version: 3,
    keyVersion: 2,
    secretCount: 4,
    keyCount: 2,
    certificateCount: 1,
    permissions: { read: true, write: false, reveal: false },
    resource: { uid: "vault-res-1", name: "orders", project: "prod", resourceGroup: "data" },
  };
  assert.deepEqual(vaultCounts(vault), { secrets: 4, keys: 2, certificates: 1 });
  assert.equal(vaultResourcePath(vault), "/resources/vault-res-1");
  assert.equal(vaultResourcePath({ uid: "set-1", name: "platform-gh", kind: "platform" }), "");
  assert.deepEqual(keyVaultPermissions(vault, { vaultRead: true, vaultWrite: true, vaultReveal: true }), {
    read: true, write: false, reveal: false,
  }, "server-computed per-vault permissions must win over tenant-level /me flags");
  assert.deepEqual(keyVaultPermissions({ uid: "x", name: "x", kind: "platform" }, { vaultRead: true, vaultWrite: false, vaultReveal: false }), {
    read: true, write: false, reveal: false,
  });
  assert.deepEqual(keyVaultPermissions({}, {}), { read: false, write: false, reveal: false });
});

test("Azure list entries map to names/versions without exposing values and request names validate", () => {
  const secret = { id: "https://vault.example/api/v1/keyvault/platform-gh/secrets/db-pass/abc123", attributes: { enabled: true } };
  assert.equal(keyVaultItemName(secret, "secrets"), "db-pass");
  assert.equal(keyVaultItemVersion(secret), "abc123");
  const slashSecret = {
    id: "https://vault.example/api/v1/keyvault/platform-gh/secrets/shared-services%2Fmeet%2Fmeetings%2Fm1%2Fmetadata/abc123",
    name: "shared-services/meet/meetings/m1/metadata",
    attributes: { enabled: true },
  };
  assert.equal(keyVaultItemName(slashSecret, "secrets"), "shared-services/meet/meetings/m1/metadata");
  assert.equal(keyVaultItemVersion(slashSecret), "abc123");
  assert.equal(keyVaultItemName({ kid: "https://vault.example/api/v1/keyvault/v/keys/enc-key/v1", name: "enc-key" }, "keys"), "enc-key");
  assert.equal(keyVaultItemName({ kid: "https://vault.example/api/v1/keyvault/v/keys/enc-key/v1" }, "keys"), "enc-key");
  assert.equal(keyVaultItemName({ id: "https://vault.example/api/v1/keyvault/v/certificates/web/v1", name: "web" }, "certificates"), "web");
  assert.equal(keyVaultItemName({ id: "https://vault.example/api/v1/keyvault/v/certificates/web/v1" }, "certificates"), "web");
  assert.equal(keyVaultNameValid("db-pass-1"), true);
  assert.equal(keyVaultNameValid("bad_name"), false);
  assert.equal(keyVaultNameValid(""), false);
  assert.equal(keyVaultSecretNameValid("api_key", { kind: "platform" }), true);
  assert.equal(keyVaultSecretNameValid("client_secret", { kind: "platform" }), true);
  assert.equal(keyVaultSecretNameValid("db.password", { kind: "platform" }), true);
  assert.equal(keyVaultSecretNameValid(" client_secret ", { kind: "platform" }), false);
  assert.equal(keyVaultSecretNameValid("bad\nname", { kind: "platform" }), false);
  assert.equal(keyVaultSecretNameValid("shared-services/meet/meetings/m1/metadata", { kind: "platform" }), true);
  assert.equal(keyVaultSecretNameValid("shared-services/meet/meetings/m1/metadata", { kind: "internal" }), true);
  assert.equal(keyVaultSecretNameValid("a/../b", { kind: "internal" }), false);
  assert.equal(keyVaultSecretNameValid("/leading", { kind: "platform" }), false);
  assert.equal(keyVaultSecretNameValid("a//b", { kind: "platform" }), false);
  assert.equal(keyVaultSecretNameValid("shared-services/meet/metadata", { kind: "resource" }), false);
  assert.equal(keyVaultSecretNameValid("api_key", { kind: "resource" }), false);
  assert.equal(keyVaultSecretNameValid("api-key", { kind: "resource" }), true);
  assert.deepEqual(parseDnsNames("web.example.test, www.example.test web.example.test"), ["web.example.test", "www.example.test"]);
});

test("Vault access tab filters real role assignments to the vault scope", () => {
  const vault = {
    uid: "vault-res-1",
    name: "orders",
    kind: "resource",
    resource: { uid: "vault-res-1", name: "orders", projectUid: "proj-1", resourceGroupUid: "rg-1" },
  };
  const assignments = [
    { uid: "a1", role: "reader", scopeType: "tenant", scopeUid: "tenant-1" },
    { uid: "a2", role: "contributor", scopeType: "project", scopeUid: "proj-1" },
    { uid: "a3", role: "owner", scopeType: "project", scopeUid: "proj-other" },
    { uid: "a4", role: "reader", scopeType: "resource_group", scopeUid: "rg-1" },
    { uid: "a5", role: "custom", scopeType: "resource", scopeUid: "vault-res-1" },
    { uid: "a6", role: "custom", scopeType: "vault_secret", scopeUid: "vault-res-1/db-pass" },
    { uid: "a7", role: "custom", scopeType: "vault_secret", scopeUid: "vault-other/db-pass" },
  ];
  assert.deepEqual(filterVaultAssignments(vault, assignments).map((a) => a.uid), ["a1", "a2", "a4", "a5", "a6"]);
  const platform = { uid: "set-1", name: "platform", kind: "platform" };
  assert.deepEqual(filterVaultAssignments(platform, assignments).map((a) => a.uid), ["a1"]);
  const platformWithBinding = [...assignments, { uid: "a8", role: "custom", scopeType: "vault_secret", scopeUid: "set-1/password" }];
  assert.deepEqual(filterVaultAssignments(platform, platformWithBinding).map((a) => a.uid), ["a1", "a8"]);
});

test("Coffres & clés route keeps /vault and /vault/sets compatible and supports vault detail deep links", () => {
  assert.equal(routeTitle("vault"), "Coffres & clés");
  const list = parseLocation("/vault");
  assert.equal(list.name, "vault");
  assert.equal(list.vault, "");
  assert.equal(routeToPath(list), "/vault");
  const legacy = parseLocation("/vault/sets");
  assert.equal(legacy.name, "vault");
  assert.equal(legacy.vault, "");
  const detail = parseLocation("/vault/vault-res-1", "?tab=keys");
  assert.equal(detail.name, "vault");
  assert.equal(detail.vault, "vault-res-1");
  assert.equal(detail.tab, "keys");
  assert.equal(routeToPath(detail), "/vault/vault-res-1?tab=keys");
  const queryDetail = parseLocation("/vault", "?uid=set-1");
  assert.equal(queryDetail.vault, "set-1");
});

test("VaultScreen lists all vault kinds, tabs, states and permission-gated actions without values", () => {
  const vault = read("./screens/VaultScreen.svelte");
  for (const marker of [
    "Coffres & clés",
    "Coffre partagé",
    "PageHeader",
    "SectionTabs",
    "app.keyVaults",
    "vaultTypeLabel(v.kind)",
    "v.kind === \"resource\"",
    "vaultResourcePath(v)",
    "vaultCounts(v).secrets",
    "vaultCounts(v).keys",
    "vaultCounts(v).certificates",
    "formatVaultTime(v.updatedAt)",
    "{ id: \"secrets\", label: \"Secrets\" }",
    "{ id: \"keys\", label: \"Clés\" }",
    "{ id: \"certificates\", label: \"Certificats\" }",
    "{ id: \"history\", label: \"Historique\" }",
    "{ id: \"access\", label: \"Accès\" }",
    "SecretReveal",
    "CopyValue",
    "LoadingState",
    "EmptyState",
    "ErrorState",
    "Accès refusé (403)",
    "Pagination",
    "permissions.write",
    "permissions.reveal",
    "actions.revealVaultSecret",
    "actions.clearVaultReveal",
    "actions.saveVaultSecret",
    "actions.confirmDeleteVaultSecret",
    "actions.listVaultSecretVersions",
    "actions.createVaultKey",
    "actions.confirmRotateVaultKey",
    "actions.confirmDeleteVaultKey",
    "actions.createVaultCertificate",
    "actions.confirmDeleteVaultCertificate",
    "actions.loadVaultHistory",
    "actions.loadVaultAssignments",
    "filterVaultAssignments",
    "<SecretReveal value={app.vaultReveal.value}",
    "keyVaultSecretNameValid(name, vault)",
    "item.kid",
    "item.attributes?.recoveryLevel",
    "item.attributes?.exportable",
    "item.tags",
    "item.managed",
    "lastRouteTab",
    "if (lastRouteTab !== routeTab)",
    "void loadTab(nextTab, false);",
    "embedded",
    "vaultUid = \"\"",
  ]) {
    assert.ok(vault.includes(marker), `VaultScreen missing ${marker}`);
  }
  assert.ok(!vault.includes("item.key?.kty") && !vault.includes("item.attributes?.keySize"), "Keys tab must use real KeyItem fields (kid/attributes/tags/managed)");
  assert.ok(!/item\.value|secret\.value|\{value\}/.test(vault), "VaultScreen list rows must never render secret values");
  assert.ok(!/vault\.value|selected\.value/.test(vault), "VaultScreen must not read a value field off list metadata");
});

test("Portal client exposes unified inventory, Azure data-plane actions and /vault/sets compatibility", () => {
  const portal = read("./Portal.svelte");
  for (const marker of [
    "keyVaultInventoryPath",
    "keyVaultCollectionPath",
    "keyVaultItemPath",
    "async loadKeyVaultDetail",
    "async listVaultSecrets",
    "async listVaultSecretVersions",
    "async listVaultKeys",
    "async listVaultCertificates",
    "async loadVaultHistory",
    "async loadVaultAssignments",
    "async revealVaultSecret",
    "clearVaultReveal",
    "async saveVaultSecret",
    "confirmDeleteVaultSecret",
    "async createVaultKey",
    "confirmRotateVaultKey",
    "confirmDeleteVaultKey",
    "async createVaultCertificate",
    "confirmDeleteVaultCertificate",
    "captureSecretRequest",
    "secretRequestIsCurrent",
    "app.vaultReveal = null",
    "/vault/sets",
  ]) {
    assert.ok(portal.includes(marker), `Portal.svelte missing ${marker}`);
  }
  const revealStart = portal.indexOf("async revealVaultSecret(");
  const revealBlock = portal.slice(revealStart, portal.indexOf("clearVaultReveal()", revealStart));
  assert.ok(revealBlock.indexOf("if (!secretRequestIsCurrent(scope)) return false;") < revealBlock.indexOf("app.vaultReveal ="), "reveal must verify scope before storing value");
});

test("ResourceDetail reuses the unified KeyVault screen and Sidebar exposes the new label", () => {
  const detail = read("./screens/ResourceDetailScreen.svelte");
  for (const marker of [
    "import VaultScreen from \"./VaultScreen.svelte\"",
    "isKeyVault",
    "<VaultScreen {ctrl} vaultUid={r.uid} embedded />",
    "Coffres & clés",
    "Ouvrir dans Coffres & clés",
  ]) {
    assert.ok(detail.includes(marker), `ResourceDetailScreen missing ${marker}`);
  }
  const sidebar = read("./components/Sidebar.svelte");
  assert.ok(sidebar.includes('label: "Coffres & clés"') && sidebar.includes('path: "/vault"'), "Sidebar must label the unified vault screen Coffres & clés");
  const routes = read("./portalRoutes.ts");
  assert.ok(routes.includes('vault: "Coffres & clés"'), "route title must use Coffres & clés");
  const helper = read("./portalKeyVault.ts");
  for (const marker of ["vaultRead", "vaultWrite", "vaultReveal"]) {
    assert.ok(helper.includes(marker), `portalKeyVault must read ${marker}`);
  }
});
