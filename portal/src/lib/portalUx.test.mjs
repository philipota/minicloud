import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { copyText, scheduleClipboardClear } from "./clipboard.ts";
import { qrAllowed, qrSvg } from "./qrCode.ts";
import { serviceGuide } from "./serviceGuides.ts";
import { brokerConnectionEndpoints } from "./serviceAccess.ts";
import { hasUnresolvedPlaceholder, isAbsoluteResolvedUrl, isCopyableValue, resolvePublicUrl } from "./urlSafety.ts";

/** @param {string} path */
const read = (path) => readFileSync(new URL(path, import.meta.url), "utf8");

/** @param {boolean} [execResult] */
function fakeDocument(execResult = true) {
  /** @type {any[]} */
  const appended = [];
  let execCommand = "";
  const focusTarget = { focusCount: 0, focus() { this.focusCount += 1; } };
  /** @type {any} */
  const textarea = {
    value: "",
    style: {},
    attrs: {},
    focused: false,
    selected: false,
    removed: false,
    selection: /** @type {number[] | undefined} */ (undefined),
    /** @param {string} key @param {string} value */
    setAttribute(key, value) { this.attrs[key] = value; },
    focus() { this.focused = true; },
    select() { this.selected = true; },
    /** @param {number} start @param {number} end */
    setSelectionRange(start, end) { this.selection = [start, end]; },
    remove() { this.removed = true; },
  };
  /** @param {any} node */
  function appendChild(node) { appended.push(node); }
  /** @type {any} */
  const document = {
    activeElement: focusTarget,
    /** @param {string} tag */
    createElement(tag) { assert.equal(tag, "textarea"); return textarea; },
    body: { appendChild },
    /** @param {string} command */
    execCommand(command) { execCommand = command; return execResult; },
  };
  return { document, textarea, appended, focusTarget, exec: () => execCommand };
}

test("copyText uses Clipboard API, falls back with focus restore, and refuses secret fallback", async () => {
  /** @type {string[]} */
  const writes = [];
  const env = {
    navigator: {
      clipboard: {
        /** @param {string} value */
        writeText: async (value) => { writes.push(value); },
      },
    },
  };
  assert.equal(await copyText("https://chat.example.test", env), true);
  assert.deepEqual(writes, ["https://chat.example.test"]);
  assert.equal(await copyText("secret-value", { ...env, secret: true }), true);
  assert.deepEqual(writes, ["https://chat.example.test", "secret-value"]);

  const fallback = fakeDocument(true);
  assert.equal(await copyText("fallback-value", { navigator: null, document: fallback.document }), true);
  assert.equal(fallback.textarea.value, "fallback-value");
  assert.equal(fallback.textarea.focused, true);
  assert.equal(fallback.textarea.selected, true);
  assert.deepEqual(fallback.textarea.selection, [0, "fallback-value".length]);
  assert.equal(fallback.exec(), "copy");
  assert.deepEqual(fallback.appended, [fallback.textarea]);
  assert.equal(fallback.textarea.removed, true);
  assert.equal(fallback.textarea.attrs.readonly, "");
  assert.equal(fallback.focusTarget.focusCount, 1, "focus must return to the trigger after fallback copy");

  // Secret copies never use the legacy fallback: without Clipboard API they
  // are refused instead of leaving the secret on the clipboard indefinitely.
  const secretFallback = fakeDocument(true);
  assert.equal(await copyText("secret-value", { secret: true, navigator: null, document: secretFallback.document }), false);
  assert.equal(secretFallback.appended.length, 0, "secret fallback must not touch the legacy clipboard");
  assert.equal(await copyText("secret-value", {
    secret: true,
    navigator: { clipboard: { writeText: async () => { throw new Error("permission denied"); } } },
    document: secretFallback.document,
  }), false);
  assert.equal(secretFallback.appended.length, 0, "denied Clipboard API must not fall back for secrets");

  const rejected = fakeDocument(true);
  assert.equal(
    await copyText("after-denial", {
      navigator: { clipboard: { writeText: async () => { throw new Error("permission denied"); } } },
      document: rejected.document,
    }),
    true,
  );
  assert.equal(rejected.textarea.value, "after-denial");
  assert.equal(rejected.focusTarget.focusCount, 1);

  const failed = fakeDocument(false);
  assert.equal(await copyText("cannot-copy", { navigator: null, document: failed.document }), false);
  assert.equal(failed.textarea.removed, true);
  assert.equal(failed.focusTarget.focusCount, 1);
  assert.equal(await copyText("", env), false);
  assert.equal(await copyText("no-browser", { navigator: null, document: null }), false);
});

test("Secret copies schedule and cancel clipboard clearing", () => {
  /** @type {string[]} */
  const writes = [];
  /** @type {{ fn: () => void, delay: number }[]} */
  const timers = [];
  /** @type {number[]} */
  const cleared = [];
  const env = {
    navigator: {
      clipboard: {
        /** @param {string} value */
        writeText: async (value) => { writes.push(value); },
      },
    },
    /** @param {() => void} fn @param {number} delay */
    setTimeout(fn, delay) { timers.push({ fn, delay }); return timers.length; },
    /** @param {number} id */
    clearTimeout(id) { cleared.push(id); },
  };
  const cancel = scheduleClipboardClear(45000, env);
  assert.equal(timers.length, 1);
  assert.equal(timers[0].delay, 45000);
  timers[0].fn();
  assert.deepEqual(writes, [""]);
  cancel();
  assert.deepEqual(cleared, [1]);
});

test("CopyValue component exposes accessible copy feedback, safe secret handling and URL guards", () => {
  const source = read("./components/CopyValue.svelte");
  for (const marker of [
    "copyText(text, { secret })",
    "scheduleClipboardClear(45000)",
    "onDestroy",
    "onclick={copyValue}",
    'type="button"',
    "disabled={!text || !copyable}",
    "Copié",
    'role="status"',
    'aria-live="polite"',
    "aria-label={copied",
    "selectValue()",
    "secret",
    "showValue",
    "isCopyableValue(text)",
    "Copie sécurisée impossible : presse-papiers indisponible",
    "Copie impossible — sélectionnez la valeur.",
  ]) {
    assert.ok(source.includes(marker), `CopyValue.svelte missing ${marker}`);
  }
  assert.ok(!source.includes("tabindex={text ? 0"), "CopyValue must not add a noninteractive tab stop");

  const reveal = read("./components/SecretReveal.svelte");
  assert.ok(reveal.includes("copyText(copyTarget, { secret: true })"), "SecretReveal must use the secret clipboard path");
  assert.ok(reveal.includes("Copie sécurisée impossible"), "SecretReveal must show clear feedback when secure copy is refused");
});

test("URL safety rejects relative paths/placeholders and resolves relay paths against origin", () => {
  assert.equal(hasUnresolvedPlaceholder("https://drive.{tenantUid}.{internalDomain}"), true);
  assert.equal(isAbsoluteResolvedUrl("https://chat.example.test/"), true);
  assert.equal(isAbsoluteResolvedUrl("wss://chat.example.test/xmpp-websocket"), true);
  assert.equal(isAbsoluteResolvedUrl("mqtts://mqtt.example.test:8883"), true);
  assert.equal(isAbsoluteResolvedUrl("amqps://mqtt.example.test:5671"), true);
  assert.equal(isAbsoluteResolvedUrl("/api/v1/tenants/acme/shared-services/chat/sso"), false);
  assert.equal(isAbsoluteResolvedUrl("//evil.example/path"), false);
  assert.equal(isAbsoluteResolvedUrl("javascript:alert(1)"), false);
  assert.equal(isAbsoluteResolvedUrl("https://drive.{tenantUid}.{internalDomain}"), false);
  assert.equal(isAbsoluteResolvedUrl(""), false);

  assert.equal(resolvePublicUrl("https://chat.example.test/", "https://portal.example"), "https://chat.example.test/");
  assert.equal(resolvePublicUrl("/api/v1/x", "https://portal.example"), "https://portal.example/api/v1/x");
  assert.equal(resolvePublicUrl("/api/v1/x", ""), "", "relative path without origin must be omitted");
  assert.equal(resolvePublicUrl("//evil.example/x", "https://portal.example"), "");
  assert.equal(resolvePublicUrl("https://drive.{tenantUid}.{internalDomain}", "https://portal.example"), "");

  assert.equal(isCopyableValue("alice@chat.example.test"), true);
  assert.equal(isCopyableValue("sudo nmcli connection import type wireguard file x.conf"), true);
  assert.equal(isCopyableValue("/api/v1/relative"), false);
  assert.equal(isCopyableValue("https://drive.{tenantUid}.{internalDomain}"), false);
  assert.equal(isCopyableValue(""), false);
});

test("QR helper generates scannable SVG and QrButton only operates on absolute URLs with secret confirmation", () => {
  assert.equal(qrSvg(""), "");
  const svg = qrSvg("https://chat.example.test/");
  assert.ok(svg.includes("<svg"));
  assert.ok(svg.includes('shape-rendering="crispEdges"'));
  assert.ok(svg.includes('width="'));
  assert.ok(svg.includes('fill="white"'));
  const match = svg.match(/<path d="M(\d+),(\d+)/);
  assert.ok(match, "QR SVG path missing");
  assert.ok(Number(match[1]) >= 32 && Number(match[2]) >= 32, "QR quiet zone must be at least 4 modules");

  assert.equal(qrAllowed("", {}), false);
  assert.equal(qrAllowed("https://chat.example.test", { secret: false }), true);
  assert.equal(qrAllowed("secret-value", { secret: true }), false);
  assert.equal(qrAllowed("secret-value", { secret: true, confirmed: false }), false);
  assert.equal(qrAllowed("secret-value", { secret: true, confirmed: true }), true);

  const source = read("./components/QrButton.svelte");
  for (const marker of [
    "secret = false",
    "warning = \"\"",
    "isAbsoluteResolvedUrl(text)",
    "const eligible = $derived(isAbsoluteResolvedUrl(text))",
    "{#if eligible}",
    "qrAllowed(text, { secret, confirmed: !secret || confirmed })",
    'role="dialog"',
    'aria-modal="true"',
    "aria-labelledby={titleId}",
    'aria-haspopup="dialog"',
    'event.key === "Escape"',
    'event.key !== "Tab"',
    "previousFocus",
    'mode = $state<"closed" | "warning" | "qr">("closed")',
    'mode === "warning"',
    "confirmSecret",
    "Avertissement — QR code secret",
    "Aucun QR code n'est généré avant votre confirmation explicite",
  ]) {
    assert.ok(source.includes(marker), `QrButton.svelte missing ${marker}`);
  }
  assert.ok(source.indexOf('mode === "warning"') < source.indexOf("{:else if svg}"), "Secret warning must precede QR rendering");
});

test("Service guides cover each shared service, dedupe rows and filter relative/template endpoints", () => {
  const chat = serviceGuide("chat", {
    jid: "alice@chat.example.test",
    server: "chat.example.test",
    domain: "chat.example.test",
    clientPort: 5223,
    directTls: true,
    portalUrl: "https://chat.example.test/",
    webUrl: "https://chat.example.test/",
    websocketUrl: "wss://chat.example.test/xmpp-websocket",
    boshUrl: "https://chat.example.test/http-bind",
    serviceEndpoint: "https://chat.example.test/",
  });
  assert.match(chat.title, /Comment l'utiliser/);
  assert.ok(chat.clients.some((client) => /Snikket/.test(client.name) && /Android/.test(client.platform)));
  assert.ok(chat.clients.some((client) => /Gajim/.test(client.name)));
  assert.ok(chat.clients.some((client) => /web/i.test(client.name)));
  assert.ok(chat.connections.some((item) => item.label === "JID XMPP" && item.value === "alice@chat.example.test"));
  assert.ok(chat.connections.some((item) => item.label.includes("WebSocket") && item.value.includes("wss://")));
  assert.equal(new Set(chat.connections.map((item) => item.value)).size, chat.connections.length, "guide rows must be deduplicated by value");
  assert.ok(chat.security.length > 0);
  assert.ok(!/password/i.test(JSON.stringify(chat)), "Chat guide must not mention raw password fields");

  const broker = serviceGuide("broker", {
    username: "mc-abc",
    consoleUrl: "https://broker.example.test",
    mqttUrl: "mqtts://mqtt.example.test:8883",
    mqttWebSocketUrl: "wss://mqtt.example.test/mqtt",
    amqpUrl: "amqps://mqtt.example.test:5671",
  });
  assert.ok(broker.clients.some((client) => /MQTTX|MQTT Explorer/.test(client.name)));
  assert.ok(broker.clients.some((client) => /MQTT.*Android|IoT MQTT/.test(client.name)));
  assert.ok(broker.commands.some((item) => item.command.includes("mosquitto_pub") && item.command.includes("mqtt.example.test") && item.command.includes("mc-abc")));
  assert.ok(broker.commands.some((item) => item.command.includes("mosquitto_sub")));
  assert.ok(broker.commands.every((item) => !/Mot de passe:/.test(item.command)), "Broker commands must not embed a cleartext password");
  assert.ok(broker.connections.some((item) => /MQTT TLS/.test(item.label) && item.value === "mqtts://mqtt.example.test:8883"));
  assert.ok(broker.connections.some((item) => /WebSocket/.test(item.label) && item.value === "wss://mqtt.example.test/mqtt"));
  assert.ok(broker.connections.some((item) => /AMQP/.test(item.label) && item.value === "amqps://mqtt.example.test:5671"));
  assert.ok(!broker.connections.some((item) => /Console Artemis/.test(item.label)), "Standard users must not get the admin console row in the guide");
  assert.match(broker.intro + broker.security.join(" "), /réservée aux administrateurs/);
  assert.ok(broker.security.length > 0);

  const adminBroker = serviceGuide("broker", { canAdmin: true, consoleUrl: "https://broker.example.test", mqttUrl: "mqtts://mqtt.example.test:8883" });
  assert.ok(adminBroker.connections.some((item) => /Console Artemis/.test(item.label)), "Admin guide may document the admin console row");

  const emptyBroker = serviceGuide("broker", {});
  assert.deepEqual(emptyBroker.connections, [], "Broker guide must not invent endpoints when none are provided");
  assert.ok(emptyBroker.commands.every((item) => item.command.includes("<hôte-mqtt>")));

  const relativeGuide = serviceGuide("drive", { endpoint: "/api/relay/drive", publicOrigin: "https://portal.example" });
  assert.ok(relativeGuide.connections.some((item) => item.value === "https://portal.example/api/relay/drive"));
  assert.deepEqual(serviceGuide("drive", { endpoint: "/api/relay/drive" }).connections, [], "Relative guide endpoints without origin must be omitted");
  assert.deepEqual(serviceGuide("drive", { endpoint: "https://drive.{tenantUid}.{internalDomain}" }).connections, [], "Template guide endpoints must be omitted");

  for (const id of ["meet", "vpn", "drive", "git", "gotify", "ntfy", "dbstudio"]) {
    const guide = serviceGuide(id, {});
    assert.ok(guide.title.includes("Comment l'utiliser"), `${id} guide title missing`);
    assert.ok(guide.intro.length > 10, `${id} guide intro missing`);
    assert.ok(guide.prerequisites.length > 0, `${id} guide prerequisites missing`);
    assert.ok(guide.security.length > 0, `${id} guide security reminders missing`);
    assert.ok(guide.rights.length > 10, `${id} guide rights reminder missing`);
  }
  assert.ok(serviceGuide("vpn", {}).clients.some((client) => /WireGuard/.test(client.name)));
  assert.ok(serviceGuide("meet", {}).security.join(" ").includes("modérateur"));
});

test("Broker connection endpoints use API data, resolve relay paths and never synthesize hosts", () => {
  assert.deepEqual(brokerConnectionEndpoints({}, null), { consoleUrl: "", mqttUrl: "", mqttWebSocketUrl: "", amqpUrl: "" });
  const fromService = brokerConnectionEndpoints({
    endpoints: ["https://broker.example.test", "wss://mqtt.example.test/mqtt", "mqtts://mqtt.example.test:8883", "amqps://mqtt.example.test:5671"],
  });
  assert.equal(fromService.consoleUrl, "https://broker.example.test");
  assert.equal(fromService.mqttUrl, "mqtts://mqtt.example.test:8883");
  assert.equal(fromService.mqttWebSocketUrl, "wss://mqtt.example.test/mqtt");
  assert.equal(fromService.amqpUrl, "amqps://mqtt.example.test:5671");

  const fromApi = brokerConnectionEndpoints({}, {
    endpoint: "https://broker.example.test",
    mqttWebSocketTlsUrl: "wss://mqtt.example.test/mqtt",
    endpointUrls: { mqtt5: "mqtts://mqtt.example.test:8883", amqp: "amqps://mqtt.example.test:5671" },
    protocolEndpoints: { mqtt5: { url: "mqtts://ignored-when-earlier-set:8883" } },
  });
  assert.equal(fromApi.consoleUrl, "https://broker.example.test");
  assert.equal(fromApi.mqttUrl, "mqtts://mqtt.example.test:8883");
  assert.equal(fromApi.mqttWebSocketUrl, "wss://mqtt.example.test/mqtt");
  assert.equal(fromApi.amqpUrl, "amqps://mqtt.example.test:5671");

  const relay = brokerConnectionEndpoints({}, { endpoint: "/api/v1/tenants/acme/shared-services/broker/sso" }, "https://portal.example");
  assert.equal(relay.consoleUrl, "https://portal.example/api/v1/tenants/acme/shared-services/broker/sso");
  assert.equal(brokerConnectionEndpoints({}, { endpoint: "/api/v1/relative" }).consoleUrl, "", "Relative paths without origin must be omitted");

  const placeholderOnly = brokerConnectionEndpoints({ endpoints: ["https://broker.{tenantUid}.{internalDomain}"] }, {});
  assert.equal(placeholderOnly.consoleUrl, "", "Placeholder endpoints must not be copied or shown as resolved");
});

test("Chat, Broker and other panels use persistent metadata, resolved URLs, CopyValue/QR and guides", () => {
  const portal = read("./Portal.svelte");
  for (const marker of [
    'import { copyText } from "./clipboard"',
    'import { currentPublicOrigin, isCopyableValue } from "./urlSafety"',
    "chatMe: null",
    "loadChatMe",
    "/shared-services/chat/me",
    "chatMeLoading",
    "chatMeError",
    "copyText(value, { secret })",
    "currentPublicOrigin()",
  ]) {
    assert.ok(portal.includes(marker), `Portal.svelte missing ${marker}`);
  }
  const chat = read("./components/service-detail/ChatServicePanel.svelte");
  for (const marker of [
    "CopyValue",
    "QrButton",
    "ServiceGuide",
    "SecretReveal",
    '<ServiceGuide serviceId="chat"',
    'adminTarget.kind === "link"',
    "Administration Snikket",
    "actions.loadChatMe()",
    "app.chatMe",
    "chatIdentity?.jid",
    "resolvePublicUrl",
    "publicOrigin: app.publicOrigin",
  ]) {
    assert.ok(chat.includes(marker), `ChatServicePanel missing ${marker}`);
  }
  assert.ok(!/<QrButton[^>]*password/i.test(chat), "Chat panel must not render a QR button for the password");
  assert.ok(!/<QrButton[^>]*jid/i.test(chat), "Chat JID is not an absolute URL and must not get a QR button");
  assert.ok(chat.indexOf('adminTarget.kind === "link"') < chat.indexOf("selectedAccess?.canUse}"), "Chat admin link must sit outside the canUse branch");

  const broker = read("./components/service-detail/MessageBrokerPanel.svelte");
  for (const marker of [
    "CopyValue",
    "QrButton",
    "ServiceGuide",
    "SecretReveal",
    '<ServiceGuide serviceId="broker"',
    "brokerConnectionEndpoints(service || {}, brokerMe, app.publicOrigin",
    "brokerMe?.summary",
    "brokerAddresses",
    "canAdmin: brokerAdmin",
    "brokerAdmin && adminTarget.kind === \"link\"",
    "Administration Artemis",
    "MQTT TLS",
    "MQTT over WebSocket TLS",
    "AMQP 1.0",
    "Console Artemis",
    "Rotationner le mot de passe",
    "shared/broker/use",
    "messaging/broker",
    "brokerCredential.password",
    'target="_blank"',
    'rel="noopener noreferrer"',
  ]) {
    assert.ok(broker.includes(marker), `MessageBrokerPanel missing ${marker}`);
  }
  assert.ok(!broker.includes("app.messagingBrokerQueues") && !broker.includes("app.messagingBrokerTopics"), "Broker panel must use broker /me summary instead of stale MessagingDNS state");
  assert.ok(!/<QrButton[^>]*password/i.test(broker), "Broker panel must not render a QR button for the password");
  assert.ok(broker.indexOf('brokerAdmin && adminTarget.kind === "link"') < broker.indexOf("selectedAccess?.canUse}"), "Broker admin link must sit outside the canUse branch");

  const notify = read("./components/service-detail/NotifyServicePanel.svelte");
  for (const marker of ["CopyValue", "QrButton", "ServiceGuide", "<ServiceGuide serviceId={selectedId}", "SecretReveal", "resolvePublicUrl", "notifyEndpoint", "notifySsoUrl"]) {
    assert.ok(notify.includes(marker), `NotifyServicePanel missing ${marker}`);
  }
  assert.ok(!/<QrButton[^>]*password/i.test(notify), "Notify panel must not render a QR button for passwords or tokens");

  const meet = read("./components/service-detail/MeetServicePanel.svelte");
  for (const marker of ["CopyValue", "QrButton", "ServiceGuide", '<ServiceGuide serviceId="meet"', "CopyValue value={createdJoinUrl}", "resolvePublicUrl"]) {
    assert.ok(meet.includes(marker), `MeetServicePanel missing ${marker}`);
  }
  assert.ok(!meet.includes("actions.copy(app.createdMeeting.joinUrl"), "Meet created-meeting guest link must use CopyValue");
  assert.ok(!/<QrButton[^>]*moderatorUrl/i.test(meet), "Meet panel must not render a QR button for the secret moderator link");

  for (const [path, serviceId, endpointName] of [
    ["./screens/VpnScreen.svelte", "vpn", "vpnEndpoint"],
    ["./components/service-detail/VpnServicePanel.svelte", "vpn", "vpnEndpoint"],
    ["./components/service-detail/DriveServicePanel.svelte", "drive", "driveUrl"],
    ["./components/service-detail/GitServicePanel.svelte", "git", "gitUrl"],
    ["./components/service-detail/DbStudioPanel.svelte", "dbstudio", "dbstudioUrl"],
  ]) {
    const source = read(path);
    for (const marker of ["CopyValue", "QrButton", "ServiceGuide", `serviceId="${serviceId}"`, "resolvePublicUrl", endpointName]) {
      assert.ok(source.includes(marker), `${path} missing ${marker}`);
    }
  }

  const guideComponent = read("./components/ServiceGuide.svelte");
  for (const marker of ["CopyValue", "QrButton", "serviceGuide(serviceId, context)", "aria-labelledby={headingId}", "Rappels de sécurité", "Applications clientes", "isAbsoluteResolvedUrl(item.value)"]) {
    assert.ok(guideComponent.includes(marker), `ServiceGuide.svelte missing ${marker}`);
  }

  const css = read("../app.css");
  for (const selector of [".copy-value", ".qr-modal", ".service-guide", ".guide-connection"]) {
    assert.ok(css.includes(selector), `app.css missing ${selector}`);
  }
});
