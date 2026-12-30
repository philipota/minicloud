import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { parseLocation, routeToPath } from "./portalRoutes.ts";

/** @param {string} path */
const read = (path) => readFileSync(new URL(path, import.meta.url), "utf8");

test("Design tokens cover status, spacing, radius and focus with reduced motion", () => {
  const css = read("../app.css");
  for (const token of [
    "--status-ok-fg",
    "--status-warn-fg",
    "--status-danger-fg",
    "--status-ok-border",
    "--status-danger-border",
    "--space-1",
    "--space-2",
    "--radius-sm",
    "--radius-md",
    "--focus-ring",
  ]) {
    assert.ok(css.includes(`${token}:`), `app.css missing token ${token}`);
  }
  assert.ok(css.includes(":focus-visible"), "app.css must define focus-visible");
  assert.ok(css.includes("prefers-reduced-motion"), "app.css must respect prefers-reduced-motion");
  assert.ok(css.includes(".table-cards"), "app.css must provide responsive table cards");
  assert.ok(css.includes("overflow-x: auto"), "table wrappers must scroll explicitly");
});

test("Shared UI components expose accessible headings, tabs, status and loading states", () => {
  const pageHeader = read("./components/PageHeader.svelte");
  assert.equal((pageHeader.match(/<h1>/g) || []).length, 1, "PageHeader must render exactly one h1");
  assert.ok(pageHeader.includes("page-header"), "PageHeader must use shared page-header class");

  const tabs = read("./components/SectionTabs.svelte");
  assert.ok(tabs.includes('role="tablist"'), "SectionTabs must expose role=tablist");
  assert.ok(tabs.includes('role="tab"') && tabs.includes("aria-selected"), "SectionTabs must expose selected state");

  const tag = read("./components/StatusTag.svelte");
  assert.ok(tag.includes("status-tag") && tag.includes("label || status"), "StatusTag must show a text label");
  assert.ok(tag.includes('"ok"') && tag.includes('"danger"') && tag.includes('"warn"'), "StatusTag must map status tones");

  const loading = read("./components/LoadingState.svelte");
  assert.ok(loading.includes('role="status"') && loading.includes("aria-live"), "LoadingState must announce loading");
});

test("Touched screens use PageHeader and never duplicate h1 titles", () => {
  const screens = [
    "./screens/OverviewScreen.svelte",
    "./screens/ResourcesScreen.svelte",
    "./screens/ResourceDetailScreen.svelte",
    "./screens/VpnScreen.svelte",
    "./screens/VaultScreen.svelte",
    "./screens/MessagingDNSScreen.svelte",
    "./screens/PlatformActivityScreen.svelte",
    "./screens/PlatformSettingsScreen.svelte",
    "./screens/AccountScreen.svelte",
    "./screens/PlatformServicesScreen.svelte",
    "./screens/PlatformServiceDetailScreen.svelte",
  ];
  const topbar = read("./components/Topbar.svelte");
  assert.ok(!topbar.includes("<h1"), "Topbar must not repeat the screen title");
  for (const screen of screens) {
    const source = read(screen);
    assert.ok(source.includes("PageHeader"), `${screen} must use PageHeader`);
    assert.ok(!source.includes("<h1"), `${screen} must not render another h1`);
  }
});

test("Mobile navigation drawer traps focus, restores focus and closes with Escape", () => {
  const sidebar = read("./components/Sidebar.svelte");
  for (const marker of ["keydown", "Escape", "previousFocus", "aria-modal", 'e.key !== "Tab"', "first.focus()", "last.focus()"]) {
    assert.ok(sidebar.includes(marker), `Sidebar missing ${marker}`);
  }
  const topbar = read("./components/Topbar.svelte");
  assert.ok(topbar.includes("aria-controls=\"primary-navigation\"") && topbar.includes("aria-expanded"), "mobile menu button must expose expanded state");
});

test("Resources and detail keep URL filters/tabs and responsive cards", () => {
  const resources = read("./screens/ResourcesScreen.svelte");
  assert.ok(!resources.includes('style="max-width'), "ResourcesScreen must not hardcode inline max-width");
  assert.ok(resources.includes("table-cards") && resources.includes("data-label="), "Resources table must become cards on mobile");
  assert.ok(resources.includes("ServiceAccessPanel"), "ResourcesScreen must retain ServiceAccessPanel");

  const detail = read("./screens/ResourceDetailScreen.svelte");
  assert.ok(detail.includes("PageHeader") && detail.includes("SectionTabs"), "ResourceDetail must use PageHeader and SectionTabs");
  assert.ok(!detail.includes("<h1"), "ResourceDetail must not duplicate h1");
  assert.ok(detail.includes("actions.setResourceTab"), "ResourceDetail tabs must be stored in state/URL");

  const parsed = parseLocation("/resources/res-1", "?tab=credentials");
  assert.equal(parsed.tab, "credentials");
  assert.equal(routeToPath(parsed), "/resources/res-1?tab=credentials");
  const activity = parseLocation("/platform/activity", "?tab=audit");
  assert.equal(activity.tab, "audit");
  assert.equal(routeToPath(activity), "/platform/activity?tab=audit");
  const messaging = parseLocation("/platform/messaging-dns", "?tab=dns");
  assert.equal(messaging.tab, "dns");
  assert.equal(routeToPath(messaging), "/platform/messaging-dns?tab=dns");
});

test("Platform screens are harmonised for VPN, Vault, Messaging/DNS, Activity, Settings and Account", () => {
  const messaging = read("./screens/MessagingDNSScreen.svelte");
  assert.ok(messaging.includes("Messagerie") && messaging.includes("DNS"), "messaging/DNS tabs missing");
  assert.ok(messaging.includes("role=\"tablist\"") || messaging.includes("<Tabs"), "messaging/DNS must use tabs");
  assert.ok(messaging.includes('<details class="info-disclosure'), "technical limits must be folded in a details note");
  assert.ok(messaging.includes("AMQP 1.0/CBS wire") && messaging.includes("backend injecté"), "technical warning markers must remain");

  const vault = read("./screens/VaultScreen.svelte");
  assert.ok(vault.includes("PageHeader") && vault.includes("Coffre partagé"), "Vault must clarify platform vault scope");
  assert.ok(vault.includes("table-cards"), "Vault table must become cards on mobile");

  const vpn = read("./screens/VpnScreen.svelte");
  assert.ok(vpn.includes("Importer depuis un fichier") && vpn.includes("mc-"), "VPN Fedora import help missing");
  assert.ok(vpn.includes("Télécharger .conf") && vpn.includes("QR code"), "VPN config actions missing");
  assert.ok(vpn.includes("PageHeader"), "VPN must use PageHeader");

  const account = read("./screens/AccountScreen.svelte");
  for (const marker of ["totpQrSvg", "recoveryCodes", "passkeys", "/api/v1/me/passkeys"]) {
    assert.ok(account.includes(marker), `AccountScreen missing ${marker}`);
  }
});

test("Documentation API link is available from account menu, sidebar and platform area", () => {
  const topbar = read("./components/Topbar.svelte");
  const sidebar = read("./components/Sidebar.svelte");
  const services = read("./screens/PlatformServicesScreen.svelte");
  for (const source of [topbar, sidebar, services]) {
    assert.ok(source.includes("/api/docs"), "missing /api/docs link");
    assert.ok(source.includes('target="_blank"') && source.includes("noopener") && source.includes("noreferrer"), "/api/docs link must open safely in a new tab");
  }
});
