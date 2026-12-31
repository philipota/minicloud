import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { copyText, scheduleClipboardClear } from "./clipboard.ts";
import { qrAllowed, qrSvg } from "./qrCode.ts";
import { serviceGuide } from "./serviceGuides.ts";
import { brokerConnectionEndpoints } from "./serviceAccess.ts";

/** @param {string} path */
const read = (path) => readFileSync(new URL(path, import.meta.url), "utf8");

/** @param {boolean} [execResult] */
function fakeDocument(execResult = true) {
  /** @type {any[]} */
  const appended = [];
  let execCommand = "";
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
    /** @param {string} tag */
    createElement(tag) { assert.equal(tag, "textarea"); return textarea; },
    body: { appendChild },
    /** @param {string} command */
    execCommand(command) { execCommand = command; return execResult; },
  };
  return { document, textarea, appended, exec: () => execCommand };
}

test("CopyValue clipboard helper uses Clipboard API and falls back to execCommand", async () => {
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

  const rejected = fakeDocument(true);
  assert.equal(
    await copyText("after-denial", {
      navigator: { clipboard: { writeText: async () => { throw new Error("permission denied"); } } },
      document: rejected.document,
    }),
    true,
  );
  assert.equal(rejected.textarea.value, "after-denial");

  const failed = fakeDocument(false);
  assert.equal(await copyText("cannot-copy", { navigator: null, document: failed.document }), false);
  assert.equal(failed.textarea.removed, true);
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

test("CopyValue component exposes accessible copy feedback and fallback", () => {
  const source = read("./components/CopyValue.svelte");
  for (const marker of [
    "copyText(text)",
    "scheduleClipboardClear(45000)",
    "onDestroy",
    "onclick={copyValue}",
    'type="button"',
    "disabled={!text}",
    "Copié",
    'role="status"',
    'aria-live="polite"',
    "aria-label={copied",
    "selectValue()",
    "secret",
    "showValue",
  ]) {
    assert.ok(source.includes(marker), `CopyValue.svelte missing ${marker}`);
  }
  assert.ok(!source.includes("tabindex={text ? 0"), "CopyValue must not add a noninteractive tab stop");
});

test("QR helper generates scannable SVG and blocks secret QR until explicit confirmation", () => {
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
    'role="dialog"',
    'aria-modal="true"',
    "aria-labelledby={titleId}",
    'aria-haspopup="dialog"',
    'event.key === "Escape"',
    'event.key !== "Tab"',
    "previousFocus",
    "qrAllowed(text, { secret, confirmed: !secret || confirmed })",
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

test("Service guides cover each shared service and use real context without secrets", () => {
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
  assert.ok(chat.connections.some((item) => item.label === "JID XMPP" && item.value === "alice@chat.example.test" && item.qr === true));
  assert.ok(chat.connections.some((item) => item.label.includes("WebSocket") && item.value.includes("wss://")));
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
  assert.ok(broker.security.length > 0);

  const emptyBroker = serviceGuide("broker", {});
  assert.deepEqual(emptyBroker.connections, [], "Broker guide must not invent endpoints when none are provided");
  assert.ok(emptyBroker.commands.every((item) => item.command.includes("<hôte-mqtt>")));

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

test("Broker connection endpoints only use API-provided values and never synthesize hosts", () => {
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

  const placeholderOnly = brokerConnectionEndpoints({ endpoints: ["https://broker.{tenantUid}.{internalDomain}"] }, {});
  assert.equal(placeholderOnly.consoleUrl, "", "Placeholder endpoints must not be copied or shown as resolved");
});

test("Chat, Broker and other panels integrate CopyValue, QR and guides without secret QR", () => {
  const chat = read("./components/service-detail/ChatServicePanel.svelte");
  for (const marker of [
    "CopyValue",
    "QrButton",
    "ServiceGuide",
    "SecretReveal",
    '<ServiceGuide serviceId="chat"',
    'adminTarget.kind === "link"',
    "Administration Snikket",
    "chatDisplay.jid",
    "chatDisplay.websocketUrl",
    "chatDisplay.boshUrl",
  ]) {
    assert.ok(chat.includes(marker), `ChatServicePanel missing ${marker}`);
  }
  assert.ok(!/<QrButton[^>]*password/i.test(chat), "Chat panel must not render a QR button for the password");
  assert.ok(chat.indexOf('adminTarget.kind === "link"') < chat.indexOf("selectedAccess?.canUse}"), "Chat admin link must sit outside the canUse branch");

  const broker = read("./components/service-detail/MessageBrokerPanel.svelte");
  for (const marker of [
    "CopyValue",
    "QrButton",
    "ServiceGuide",
    "SecretReveal",
    '<ServiceGuide serviceId="broker"',
    "brokerConnectionEndpoints",
    "brokerAdmin && adminTarget.kind === \"link\"",
    "Administration Artemis",
    "MQTT TLS",
    "MQTT over WebSocket TLS",
    "AMQP 1.0",
    "Console Artemis",
    "SecretReveal",
    "Rotationner le mot de passe",
    "shared/broker/use",
    "messaging/broker",
    "brokerCredential.password",
    'target="_blank"',
    'rel="noopener noreferrer"',
  ]) {
    assert.ok(broker.includes(marker), `MessageBrokerPanel missing ${marker}`);
  }
  assert.ok(!/<QrButton[^>]*password/i.test(broker), "Broker panel must not render a QR button for the password");
  assert.ok(broker.indexOf('brokerAdmin && adminTarget.kind === "link"') < broker.indexOf("selectedAccess?.canUse}"), "Broker admin link must sit outside the canUse branch");

  const notify = read("./components/service-detail/NotifyServicePanel.svelte");
  for (const marker of ["CopyValue", "QrButton", "ServiceGuide", "<ServiceGuide serviceId={selectedId}", "SecretReveal"]) {
    assert.ok(notify.includes(marker), `NotifyServicePanel missing ${marker}`);
  }
  assert.ok(!/<QrButton[^>]*password/i.test(notify), "Notify panel must not render a QR button for passwords or tokens");

  const meet = read("./components/service-detail/MeetServicePanel.svelte");
  for (const marker of ["CopyValue", "QrButton", "ServiceGuide", '<ServiceGuide serviceId="meet"', 'actions.copy(app.createdMeeting.joinUrl, "Lien de réunion")', 'actions.copy(app.createdMeeting.moderatorUrl, "Lien modérateur", true)']) {
    assert.ok(meet.includes(marker), `MeetServicePanel missing ${marker}`);
  }
  assert.ok(!/<QrButton[^>]*moderatorUrl/i.test(meet), "Meet panel must not render a QR button for the secret moderator link");

  for (const [path, serviceId] of [
    ["./screens/VpnScreen.svelte", "vpn"],
    ["./components/service-detail/VpnServicePanel.svelte", "vpn"],
    ["./components/service-detail/DriveServicePanel.svelte", "drive"],
    ["./components/service-detail/GitServicePanel.svelte", "git"],
    ["./components/service-detail/DbStudioPanel.svelte", "dbstudio"],
  ]) {
    const source = read(path);
    for (const marker of ["CopyValue", "QrButton", "ServiceGuide", `serviceId="${serviceId}"`]) {
      assert.ok(source.includes(marker), `${path} missing ${marker}`);
    }
  }

  const guideComponent = read("./components/ServiceGuide.svelte");
  for (const marker of ["CopyValue", "QrButton", "serviceGuide(serviceId, context)", "aria-labelledby={headingId}", "Rappels de sécurité", "Applications clientes"]) {
    assert.ok(guideComponent.includes(marker), `ServiceGuide.svelte missing ${marker}`);
  }

  const portal = read("./Portal.svelte");
  assert.ok(portal.includes('import { copyText } from "./clipboard"') && portal.includes("const ok = await copyText(value)"), "Portal copy action must use the fallback helper");
  const css = read("../app.css");
  for (const selector of [".copy-value", ".qr-modal", ".service-guide", ".guide-connection"]) {
    assert.ok(css.includes(selector), `app.css missing ${selector}`);
  }
});
