import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { parseLocation, routeToPath, sectionForRoute } from "./portalRoutes.ts";
import { AsyncCache } from "./portalCache.ts";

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

test("Light theme defines a complete AA semantic palette", () => {
  const css = read("../app.css");
  assert.ok(css.includes(':root[data-theme="light"]'), "app.css must define a light theme palette");
  const lightStart = css.indexOf(':root[data-theme="light"]');
  const lightBlock = css.slice(lightStart, css.indexOf("}", lightStart));
  for (const token of [
    "--bg",
    "--surface",
    "--surface-2",
    "--border",
    "--text",
    "--muted",
    "--accent",
    "--accent-ink",
    "--danger",
    "--ok",
    "--warn",
    "--status-ok-bg",
    "--status-warn-bg",
    "--status-danger-bg",
    "--overlay-bg",
    "--log-bg",
  ]) {
    assert.ok(lightBlock.includes(`${token}:`), `light theme missing token ${token}`);
  }
  assert.ok(lightBlock.includes("color-scheme: light"), "light theme must set color-scheme: light");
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

test("Topbar exposes an accessible dark/light/auto theme selector", () => {
  const topbar = read("./components/Topbar.svelte");
  assert.ok(topbar.includes('aria-label="Thème"'), "Topbar must expose a Thème selector");
  for (const option of ["Sombre", "Clair", "Auto"]) {
    assert.ok(topbar.includes(option), `Topbar theme selector missing ${option}`);
  }
  assert.ok(topbar.includes('value="dark"') && topbar.includes('value="light"') && topbar.includes('value="auto"'), "Topbar theme selector must offer dark/light/auto values");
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

test("FilterSelect is a searchable fixed-position dropdown and modals are centered", () => {
  const filter = read("./components/FilterSelect.svelte");
  for (const marker of [
    "$bindable",
    'role="combobox"',
    'role="listbox"',
    'role="option"',
    "aria-expanded",
    "aria-controls",
    "aria-activedescendant",
    "ArrowDown",
    "ArrowUp",
    "Escape",
    "Home",
    "End",
    "Tab",
    "Aucun résultat",
    "getBoundingClientRect",
  ]) {
    assert.ok(filter.includes(marker), `FilterSelect missing ${marker}`);
  }
  const css = read("../app.css");
  assert.ok(css.includes(".filter-select-menu { position: fixed;"), "FilterSelect menu must use fixed positioning to escape overflow");
  assert.ok(css.includes(".filter-select-list { flex: 1 1 auto; max-height: 260px; min-height: 0; overflow-y: auto;"), "FilterSelect list must have fixed max height with internal scroll");
  assert.ok(css.includes("width: min(680px, 100%)") && css.includes("max-height: 88vh"), "Drawer must be a centered desktop modal");
  const overlayIndex = css.indexOf(".overlay {");
  const drawerHeadIndex = css.indexOf(".drawer-head {");
  assert.ok(overlayIndex >= 0 && drawerHeadIndex > overlayIndex, "overlay/drawer CSS not found");
  const overlayBlock = css.slice(overlayIndex, drawerHeadIndex);
  assert.ok(overlayBlock.includes("align-items: center") && overlayBlock.includes("justify-content: center"), "Overlay must center dialogs");
  assert.ok(!overlayBlock.includes("justify-content: flex-end"), "Desktop drawer must not be pinned to the right edge");
  assert.ok(css.includes("max-height: 92vh"), "Drawer must become a bottom sheet on narrow screens");
});

test("QR codes stay large and scannable with white quiet zone", () => {
  const css = read("../app.css");
  const qrBlock = css.slice(css.indexOf(".qr-image {"), css.indexOf(".endpoint-option {"));
  assert.ok(qrBlock.includes("width: min(320px, 100%)"), "TOTP QR image width missing");
  assert.ok(qrBlock.includes("width: min(380px, 100%)"), "VPN QR image width missing");
  assert.ok((qrBlock.match(/padding: 16px/g) || []).length >= 2, "QR containers need generous white padding");
  assert.ok((qrBlock.match(/shape-rendering: crispEdges/g) || []).length >= 2, "QR SVGs must render with crisp edges");
  assert.ok(css.includes("grid-template-columns: minmax(280px, 380px) minmax(0, 1fr)"), "VPN config grid must not squeeze the QR code");
});

test("Chat panel exposes MiniCloud Chat SSO and omits backend Snikket portal wording", () => {
  const chat = read("./components/service-detail/ChatServicePanel.svelte");
  for (const marker of [
    "serviceAccessLabel(\"chat\")",
    "/shared-services/chat/sso",
    "Connexion MiniCloud Identity (SSO) ou mot de passe applicatif pour les clients XMPP",
    "Portail MiniCloud Chat",
    "Connexion et applications",
    'target="_blank"',
    'rel="noopener noreferrer"',
  ]) {
    assert.ok(chat.includes(marker), `ChatServicePanel missing ${marker}`);
  }
  assert.ok(!chat.includes("Ouvrir MiniCloud Chat (SSO)"), "Chat primary button must use the uniform access label");
  assert.ok(!chat.includes("Portail Snikket"), "Chat panel must not expose backend Snikket portal wording");
  assert.ok(!chat.includes("Accès Snikket et Android"), "Chat panel must not expose backend Snikket heading");
  assert.ok(chat.includes("Snikket Android"), "Mobile instructions may still name the Snikket Android client");
  for (const marker of [
    "Générer un mot de passe applicatif",
    "Mot de passe applicatif affiché une seule fois",
    "Mot de passe applicatif Chat émis",
    "Copier les identifiants XMPP",
  ]) {
    assert.ok(chat.includes(marker), `ChatServicePanel missing application-password label ${marker}`);
  }
});

test("Notify application password is one-time in memory and cleared with session secrets", () => {
  const portal = read("./Portal.svelte");
  for (const marker of [
    "notifyAppPassword: null",
    "clearNotifyAppPassword()",
    "createNotifyApplicationPassword(serviceId: string)",
    "/shared-services/${serviceId}/application-password",
    "Mot de passe applicatif généré : affiché une seule fois",
    "Mot de passe applicatif Chat émis : affiché une seule fois",
  ]) {
    assert.ok(portal.includes(marker), `Portal.svelte missing ${marker}`);
  }
  const secretBlock = portal.slice(portal.indexOf("function clearOneTimePlatformSecrets()"), portal.indexOf("function invalidateOneTimePlatformSecrets()"));
  assert.ok(secretBlock.includes("app.notifyAppPassword = null"), "one-time notify application password must be cleared on route change and session purge");
  assert.ok(portal.includes("async createNotifyApplicationPassword") && portal.includes("captureSecretRequest(serviceId)") && portal.includes("secretRequestIsCurrent(scope, serviceId)"), "application password must use the stale-response scope guard");
  assert.ok(!portal.includes("localStorage"), "Portal must not persist secrets in localStorage");
  assert.ok(!/sessionStorage\.(setItem|getItem)\([^)]*notifyAppPassword/.test(portal), "notify application password must never be stored in sessionStorage");
  assert.ok(!/storage\.[a-z]+\([^)]*application-password/i.test(portal), "application password must never be cached in web storage");

  const panel = read("./components/service-detail/NotifyServicePanel.svelte");
  for (const marker of [
    'selectedId === "ntfy"',
    "Mot de passe applicatif (applications mobiles)",
    "Pour les applications mobiles sans OIDC (ntfy Android, clients HTTP Basic)",
    "Générer un mot de passe applicatif",
    'role="status"',
    "Affiché une seule fois — copiez-le maintenant ; il ne sera plus jamais relu.",
    "Copier les identifiants",
    "actions.clearNotifyAppPassword()",
    "formatNotifyAppPasswordCopy",
    "personalTopic",
  ]) {
    assert.ok(panel.includes(marker), `NotifyServicePanel missing ${marker}`);
  }
});

test("Portal bearer token stays memory-only and is revoked on logout", () => {
  const portal = read("./Portal.svelte");
  assert.ok(!portal.includes('sessionStorage.setItem("minicloud_token"'), "Portal must not persist the bearer token in sessionStorage");
  assert.ok(!portal.includes('sessionStorage.getItem("minicloud_token"'), "Portal must not restore the bearer token from sessionStorage");
  assert.ok(portal.includes("/api/v1/auth/token/revoke"), "Portal logout must revoke the bearer token server-side");
});

test("Secret scope includes subscription UID and scope changes purge secrets and cache", () => {
  const portal = read("./Portal.svelte");

  const scopeFn = portal.slice(portal.indexOf("function secretRequestScope"), portal.indexOf("function captureSecretRequest"));
  assert.ok(scopeFn.includes("subscriptionUid"), "secretRequestScope must include subscriptionUid");

  const refreshAll = portal.slice(portal.indexOf("async refreshAll()"), portal.indexOf("async refreshSharedServices()"));
  assert.ok(refreshAll.includes("purgeSecrets("), "refreshAll must purge secrets before re-fetching");
  assert.ok(refreshAll.includes("invalidateCache("), "refreshAll must invalidate the cache before re-fetching");

  const switchSub = portal.slice(portal.indexOf("async switchSubscription"), portal.indexOf("submitGlobalSearch"));
  assert.ok(switchSub.includes("purgeSecrets("), "switchSubscription must purge secrets before re-fetching");
  assert.ok(switchSub.includes("invalidateCache("), "switchSubscription must invalidate the cache before re-fetching");

  const reset = portal.slice(portal.indexOf("function resetSessionState"), portal.indexOf("const api = new PortalApi"));
  assert.ok(reset.includes("invalidateCache("), "resetSessionState must clear the cache");
});

test("Every secret handler captures and verifies the request scope before assigning", () => {
  const portal = read("./Portal.svelte");
  const handlers = [
    ["async loadVPNPeerConfig", "async revokeVPNPeer"],
    ["async revealSecret", "hideSecret"],
    ["async issueDatabaseCredential", "async revokeDatabaseCredential"],
    ["async createApplication", "confirmDeleteApplication"],
    ["async rotateApplicationSecret", "openApplication"],
    ["async loadSharedMeeting", "async updateSharedMeeting"],
  ];
  for (const [start, end] of handlers) {
    const block = portal.slice(portal.indexOf(start), portal.indexOf(end));
    assert.ok(block.includes("captureSecretRequest"), `${start} must capture the secret request scope`);
    assert.ok(block.includes("secretRequestIsCurrent"), `${start} must verify the request is current before assigning the secret`);
  }
});

test("Portal API responses are never cached and sensitive paths bypass AsyncCache", async () => {
  const api = read("./portalApi.ts");
  assert.ok(api.includes('cache: "no-store"'), "portalApi must set cache: no-store on API calls");

  const cacheSrc = read("./portalCache.ts");
  for (const seg of ["secret", "credential", "mfa", "vault", "config", "tokens", "me", "sso", "peers"]) {
    assert.ok(cacheSrc.includes(`"${seg}"`), `portalCache sensitive path denylist must include ${seg}`);
  }

  const cache = new AsyncCache();
  let calls = 0;
  const loader = async () => { calls += 1; return { value: "SECRET" }; };
  await cache.get("/api/v1/tenants/t/vault/sets", loader, 60000);
  await cache.get("/api/v1/tenants/t/vault/sets", loader, 60000);
  assert.equal(calls, 2, "sensitive path must never be cached or de-duplicated");
  assert.equal(cache.peek("/api/v1/tenants/t/vault/sets"), undefined, "sensitive path must not be peekable");
});

test("Navigation links stay real anchors and platformMessagingDNS belongs to platform section", () => {
  const sidebar = read("./components/Sidebar.svelte");
  assert.ok(sidebar.includes("href={section.path}") && sidebar.includes("href={item.path}"), "Sidebar must render real links");
  assert.ok(sidebar.includes("event.metaKey") && sidebar.includes("event.ctrlKey") && sidebar.includes("event.shiftKey") && sidebar.includes("event.altKey"), "Sidebar must preserve modified-click new-tab behavior");
  const tabs = read("./components/SectionTabs.svelte");
  assert.ok(tabs.includes('href={item.path}') && tabs.includes('role="tab"') && tabs.includes("aria-selected"), "SectionTabs must use links with tab semantics");
  assert.ok(tabs.includes("event.metaKey") && tabs.includes("event.ctrlKey") && tabs.includes("event.shiftKey") && tabs.includes("event.altKey"), "SectionTabs must preserve modified-click new-tab behavior");
  assert.equal(sectionForRoute("platformMessagingDNS"), "platform");
  assert.equal(sectionForRoute("platformActivity"), "platform");
});

test("SecretReveal auto-hides secrets and secret copies clear the clipboard", () => {
  const reveal = read("./components/SecretReveal.svelte");
  assert.ok(reveal.includes("setTimeout"), "SecretReveal must schedule auto-hide with setTimeout");
  assert.ok(reveal.includes("onDestroy"), "SecretReveal must clear pending timers on destroy");
  assert.ok(reveal.includes("Masquer"), "SecretReveal must expose a Masquer button");
  assert.ok(reveal.includes("autoHideMs"), "SecretReveal must accept autoHideMs");
  assert.ok(reveal.includes("writeText"), "SecretReveal must copy the secret and overwrite the clipboard");

  // Active clipboard overwrite on hide/destroy, not just a timer cancel.
  const overwriteFn = reveal.slice(reveal.indexOf("function clearCopiedClipboard"), reveal.indexOf("onMount("));
  assert.ok(overwriteFn.includes('writeText("")'), "clearCopiedClipboard must actively overwrite the clipboard");
  assert.ok(overwriteFn.includes("clipboardTimer"), "clipboard overwrite must only run when a secret copy is pending");
  const maskFn = reveal.slice(reveal.indexOf("function mask"), reveal.indexOf("</script>"));
  assert.ok(maskFn.includes("clearCopiedClipboard"), "mask() must actively overwrite a pending secret copy");
  const onDestroyFn = reveal.slice(reveal.indexOf("onDestroy(() =>"), reveal.indexOf("async function copySecret"));
  assert.ok(onDestroyFn.includes("clearCopiedClipboard"), "onDestroy must actively overwrite a pending secret copy");

  const portal = read("./Portal.svelte");
  assert.ok(portal.includes("async copy(value: string, label: string, secret = false)"), "actions.copy must accept a secret flag");
  assert.ok(portal.includes("scheduleClipboardOverwrite"), "Portal must schedule clipboard overwrite for secret copies");
  assert.ok(portal.includes("clearClipboardOverwrite"), "Portal must clear clipboard overwrite on logout/route change");
  assert.ok(portal.includes("navigator.clipboard") && portal.includes('writeText("")'), "Portal must overwrite the clipboard with an empty string");

  const clearClipboardFn = portal.slice(portal.indexOf("function clearClipboardOverwrite"), portal.indexOf("function scheduleClipboardOverwrite"));
  assert.ok(clearClipboardFn.includes('writeText("")'), "clearClipboardOverwrite must actively overwrite a pending secret copy");
  assert.ok(clearClipboardFn.includes("clipboardClearTimer"), "clearClipboardOverwrite must only run when a secret copy is pending");

  const panels = [
    "./components/service-detail/ChatServicePanel.svelte",
    "./components/service-detail/NotifyServicePanel.svelte",
    "./components/service-detail/MessageBrokerPanel.svelte",
    "./components/service-detail/MeetServicePanel.svelte",
    "./components/service-detail/WireGuardConfigPanel.svelte",
    "./screens/AccountScreen.svelte",
    "./screens/VpnScreen.svelte",
    "./screens/ResourceDetailScreen.svelte",
    "./screens/VaultScreen.svelte",
    "./screens/IdentityApplicationScreen.svelte",
  ];
  for (const path of panels) {
    const source = read(path);
    assert.ok(source.includes("SecretReveal"), `${path} must render secret values via SecretReveal`);
  }
});

test("Secret form state is cleared on close/cancel and KeyVault secret value is masked", () => {
  const identity = read("./screens/IdentityUsersScreen.svelte");
  const identityClose = identity.slice(identity.indexOf("function closeCreate()"), identity.indexOf("</script>"));
  assert.ok(identityClose.includes('newUser = { name: "", email: "", password: "", groups: "" }'), "closing the create drawer must clear newUser.password");
  assert.ok(identityClose.includes('resetPassword = ""'), "closing the edit drawer must clear resetPassword");
  assert.ok(identity.includes("onclose={closeCreate}") && identity.includes("onclick={closeCreate}"), "create drawer close/cancel must call closeCreate");
  assert.ok(identity.includes("onclose={closeEdit}"), "edit drawer close must call closeEdit");

  const detail = read("./screens/ResourceDetailScreen.svelte");
  const detailClose = detail.slice(detail.indexOf("function closeAction()"), detail.indexOf("</script>"));
  assert.ok(detailClose.includes('actionParams = "{}"'), "closeAction must clear actionParams");
  assert.ok(detailClose.includes('secretValue = ""'), "closeAction must clear the KeyVault secret value");
  assert.ok(detail.includes('type="password"'), "KeyVault put-secret value must be a masked password input");
  assert.ok(detail.includes("put-secret"), "ResourceDetail must special-case the KeyVault put-secret action");

  const vault = read("./screens/VaultScreen.svelte");
  const vaultClose = vault.slice(vault.indexOf("function closeEdit()"), vault.indexOf("</script>"));
  assert.ok(vaultClose.includes('editEntries = [{ key: "", value: "" }]'), "closing the edit drawer must clear editEntries");
  assert.ok(vaultClose.includes('editEntriesOriginal = ""'), "closing the edit drawer must clear editEntriesOriginal");
  assert.ok(vault.includes("onclose={closeEdit}") && vault.includes("onclick={closeEdit}"), "edit drawer close/cancel must call closeEdit");

  const meet = read("./components/service-detail/MeetServicePanel.svelte");
  assert.ok(meet.includes('meetingPassword = ""'), "Meet create success must clear meetingPassword");
  const meetSave = meet.slice(meet.indexOf("async function saveMeetingEdit()"), meet.indexOf("function formatDate"));
  assert.ok(meetSave.includes('meetingEditPassword = ""'), "Meet edit success must clear meetingEditPassword");
  const meetEffect = meet.slice(meet.indexOf("$effect(() => {"), meet.indexOf("async function createMeeting()"));
  assert.ok(!meetEffect.includes("if (!m) return;"), "Meet edit reset must also run when the selected meeting is cleared");

  const settings = read("./screens/PlatformSettingsScreen.svelte");
  const resetBlock = settings.slice(settings.indexOf("function resetDraft()"), settings.indexOf("function typeOf"));
  assert.ok(resetBlock.includes("delete value[name]"), "settings reset must drop secret fields from the draft");
  assert.ok(resetBlock.includes("advancedJson = JSON.stringify"), "settings reset must rebuild advancedJson without secret strings");
});

test("Meet moderator link uses the fragment form and is copied as a secret", () => {
  const meet = read("./components/service-detail/MeetServicePanel.svelte");
  assert.ok(meet.includes("moderatorUrl"), "Meet panel must render the server moderator fragment link");
  assert.ok(!meet.includes("?jwt="), "Meet panel must never build a ?jwt= query link");
  assert.ok(meet.includes('actions.copy(app.createdMeeting.moderatorUrl, "Lien modérateur", true)'), "moderator link, which embeds the JWT fragment, must be copied as a secret (clipboard overwrite)");
  assert.ok(!meet.includes('CopyValue value={createdJoinUrl} label="Lien invité" secret'), "the guest join link carries no secret and must not be treated as one");

  const access = read("./serviceAccess.ts");
  assert.ok(!access.includes("?jwt="), "serviceAccess must never synthesize a ?jwt= query link");
});

test("Meet access buttons navigate to the service detail screen while preserving invitation links", () => {
  const panel = read("./components/ServiceAccessPanel.svelte");
  const services = read("./screens/PlatformServicesScreen.svelte");
  for (const source of [panel, services]) {
    assert.ok(source.includes('item.target.kind === "route"'), "service card must handle route targets");
    assert.ok(source.includes("navigateServiceTarget(actions, item.target)"), "route targets must navigate or focus the current target in-app");
    assert.ok(!source.includes("actions.navigate(item.target.route)"), "route targets must not use a silent same-route no-op");
  }
  assert.ok(panel.includes('item.target.kind === "link"'), "link targets must remain anchors");
  const meet = read("./components/service-detail/MeetServicePanel.svelte");
  assert.ok(meet.includes("CopyValue value={createdJoinUrl}") && meet.includes("app.createdMeeting.joinUrl"), "Meet panel must keep the guest invitation link via CopyValue");
  assert.ok(meet.includes("href={app.createdMeeting.moderatorUrl}"), "Meet panel must keep the moderator link");
  const detail = read("./screens/PlatformServiceDetailScreen.svelte");
  assert.ok(detail.includes("<MeetServicePanel"), "PlatformServiceDetailScreen must render MeetServicePanel for the route target");
});

test("Account MFA disable sends code for TOTP/recovery and password otherwise", () => {
  const account = read("./screens/AccountScreen.svelte");
  assert.ok(account.includes("isMfaCode"), "AccountScreen must detect TOTP/recovery codes");
  assert.ok(account.includes("/^\\d{6}$/"), "AccountScreen must match 6-digit TOTP codes");
  assert.ok(account.includes("isMfaCode(secret) ? { code: secret } : { password: secret }"), "AccountScreen must send code for TOTP/recovery and password otherwise");
  assert.ok(!account.includes('{ ["password"]: mfaDisableSecret }'), "AccountScreen must not always send the disable secret as password");
});
