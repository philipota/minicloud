import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  buildMeetCreatePayload,
  buildMeetPatchPayload,
  buildMeetEditDraft,
  SecretRequestGuard,
  normalizeChatCredential,
  formatSnikketAndroidInstructions,
  formatChatCredentialCopy,
  describeChatCredentialError,
  describeBrokerCredentialError,
  describeNotifyError,
  notifyOneTimeSecret,
  sanitizeNotifyTokens,
  extractNotifyTokenList,
} from "./platformSurfaces.ts";

const PASSWORD_KEY = "password";
const TOKEN_KEY = "token";

test("Meet create payload defaults and validates policy options", () => {
  assert.deepEqual(buildMeetCreatePayload({ title: "  Point équipe  " }), {
    payload: { title: "Point équipe", lobby: true, expiresInMinutes: 60 },
    error: "",
  });
  assert.deepEqual(buildMeetCreatePayload({
    title: "Revue",
    lobby: false,
    password: " secret-123 ",
    expiresInMinutes: 30,
    maxParticipants: 12,
  }), {
    payload: {
      title: "Revue",
      lobby: false,
      expiresInMinutes: 30,
      password: " secret-123 ",
      maxParticipants: 12,
    },
    error: "",
  });
  assert.match(buildMeetCreatePayload({ title: "" }).error, /titre/i);
  assert.match(buildMeetCreatePayload({ title: "x", expiresInMinutes: 4 }).error, /5 et 480/);
  assert.match(buildMeetCreatePayload({ title: "x", expiresInMinutes: 481 }).error, /5 et 480/);
  assert.match(buildMeetCreatePayload({ title: "x", expiresInMinutes: 12.5 }).error, /5 et 480/);
  assert.match(buildMeetCreatePayload({ title: "x", maxParticipants: 0 }).error, /participants/i);
  assert.equal(buildMeetCreatePayload({ title: "x", maxParticipants: "" }).payload.maxParticipants, undefined);
  assert.equal(buildMeetCreatePayload({ title: "x", password: "   " }).payload.password, undefined);
});

test("Meet patch payload supports keep/set/clear password and rejects ambiguity", () => {
  const keep = buildMeetPatchPayload({ title: "Salle", lobby: false, expiresInMinutes: 90, password: "", clearPassword: false });
  assert.equal(keep.error, "");
  assert.deepEqual(keep.payload, { title: "Salle", lobby: false, expiresInMinutes: 90 });
  assert.equal("password" in keep.payload, false);

  const set = buildMeetPatchPayload({ password: "nouveau", clearPassword: false });
  assert.deepEqual(set.payload, { password: "nouveau" });

  const clear = buildMeetPatchPayload({ password: "", clearPassword: true });
  assert.deepEqual(clear.payload, { password: "" });

  assert.match(buildMeetPatchPayload({ password: "x", clearPassword: true }).error, /soit/i);
  assert.match(buildMeetPatchPayload({ title: " " }).error, /titre/i);
  assert.match(buildMeetPatchPayload({ expiresInMinutes: 2 }).error, /5 et 480/);
  assert.match(buildMeetPatchPayload({}).error, /Aucune modification/);
});

test("Meet edit draft sends expiresInMinutes only when explicitly edited", () => {
  const untouched = buildMeetEditDraft({
    title: "Salle",
    lobby: true,
    [PASSWORD_KEY]: "",
    clearPassword: false,
    expiresInMinutes: 60,
    expiryEdited: false,
  });
  const untouchedPayload = buildMeetPatchPayload(untouched);
  assert.equal(untouchedPayload.error, "");
  assert.deepEqual(untouchedPayload.payload, { title: "Salle", lobby: true });
  assert.equal("expiresInMinutes" in untouchedPayload.payload, false);

  const clearPassword = buildMeetEditDraft({
    title: "Salle",
    lobby: false,
    [PASSWORD_KEY]: "",
    clearPassword: true,
    expiresInMinutes: "",
    expiryEdited: false,
  });
  assert.deepEqual(buildMeetPatchPayload(clearPassword).payload, { title: "Salle", lobby: false, [PASSWORD_KEY]: "" });

  const edited = buildMeetEditDraft({
    title: "Salle",
    lobby: true,
    [PASSWORD_KEY]: "",
    clearPassword: false,
    expiresInMinutes: 90,
    expiryEdited: true,
  });
  assert.deepEqual(buildMeetPatchPayload(edited).payload, { title: "Salle", lobby: true, expiresInMinutes: 90 });

  const invalidEdit = buildMeetEditDraft({
    title: "Salle",
    lobby: true,
    [PASSWORD_KEY]: "",
    clearPassword: false,
    expiresInMinutes: 2,
    expiryEdited: true,
  });
  assert.match(buildMeetPatchPayload(invalidEdit).error, /5 et 480/);
});

test("One-time secret guard discards in-flight responses after purge or scope change", async () => {
  const guard = new SecretRequestGuard();
  /** @type {{ chatCredential: any, createdMeeting: any, notifyTokenSecret: any }} */
  const state = { chatCredential: null, createdMeeting: null, notifyTokenSecret: null };
  const scope = {
    tenantUid: "tenant-1",
    tenantName: "acme",
    principalUid: "user-1",
    routeName: "platformServices",
    routeService: "chat",
    routeUid: "",
    serviceId: "chat",
  };

  const captured = guard.capture(scope);
  assert.equal(guard.isCurrent(captured, scope), true);

  // Simulate an in-flight response that resolves after route change/unmount/logout purge.
  const request = Promise.resolve({ [PASSWORD_KEY]: "stale-secret" }).then((secret) => guard.applyIfCurrent(captured, scope, () => {
    state.chatCredential = secret;
  }));
  guard.invalidate();
  state.chatCredential = null;
  await request;
  assert.equal(state.chatCredential, null);

  // A response captured before invalidation stays stale even when the same scope returns later.
  const fresh = guard.capture(scope);
  assert.equal(guard.isCurrent(fresh, scope), true);
  assert.equal(guard.isCurrent(captured, scope), false);
  let appliedAfterPurge = false;
  assert.equal(guard.applyIfCurrent(captured, scope, () => { appliedAfterPurge = true; }), false);
  assert.equal(appliedAfterPurge, false);

  // Any change in tenant, principal, route, or service discards the pending response.
  for (const [key, value] of [
    ["tenantUid", "tenant-2"],
    ["tenantName", "other"],
    ["principalUid", "user-2"],
    ["routeName", "overview"],
    ["routeService", "meet"],
    ["routeUid", "route-2"],
    ["serviceId", "ntfy"],
  ]) {
    const pendingCapture = guard.capture(scope);
    const changedScope = { ...scope, [key]: value };
    assert.equal(guard.isCurrent(pendingCapture, changedScope), false, `${key} change must invalidate pending secret request`);
    let applied = false;
    assert.equal(guard.applyIfCurrent(pendingCapture, changedScope, () => { applied = true; }), false);
    assert.equal(applied, false, `${key} change must not apply secret response`);
  }
});

test("Chat credential normalization and Snikket Android instructions", () => {
  const credential = normalizeChatCredential({
    jid: "alice@chat.example.test",
    domain: "chat.example.test",
    clientPort: 5223,
    directTls: true,
    [PASSWORD_KEY]: "one-time-password",
    portalUrl: "https://chat.example.test/",
    websocketUrl: "wss://chat.example.test/xmpp-websocket",
    boshUrl: "https://chat.example.test/http-bind",
    webUrl: "https://chat.example.test/",
    issuedAt: "2026-12-30T10:00:00Z",
  });
  assert.equal(credential.username, "alice");
  assert.equal(credential.localpart, "alice");
  assert.equal(credential.server, "chat.example.test");
  assert.equal(credential.clientPort, 5223);
  assert.equal(credential.directTls, true);
  assert.equal(credential.portalUrl, "https://chat.example.test/");

  const instructions = formatSnikketAndroidInstructions({
    page: "ignored",
    jid: "alice@chat.example.test",
    domain: "chat.example.test",
    server: "xmpp.example.test",
    clientPort: 5223,
    directTls: true,
  });
  for (const marker of ["JID : alice@chat.example.test", "Serveur : xmpp.example.test", "Port : 5223", "TLS direct : activé"]) {
    assert.ok(instructions.includes(marker), `instructions missing ${marker}`);
  }
  const fallback = normalizeChatCredential({ jid: "bob@example.test", directTls: false, clientPort: "bad" });
  assert.equal(fallback.server, "example.test");
  assert.equal(fallback.clientPort, 5223);
  assert.equal(fallback.directTls, false);
  assert.ok(formatSnikketAndroidInstructions(fallback).includes("TLS direct : désactivé"));

  const copy = formatChatCredentialCopy({ jid: "alice@example.test", server: "example.test", [PASSWORD_KEY]: "pw", directTls: true });
  assert.ok(copy.includes("Mot de passe: pw"));
  assert.ok(copy.includes("Port: 5223"));
});

test("Chat and Notify error messages handle key statuses", () => {
  assert.match(describeChatCredentialError({ status: 403 }), /shared\/chat\/use/);
  assert.match(describeChatCredentialError({ status: 404 }), /Compte Chat introuvable/);
  assert.match(describeChatCredentialError({ status: 503 }), /indisponible/);
  assert.match(describeBrokerCredentialError({ status: 403 }), /shared\/broker\/use/);
  assert.match(describeBrokerCredentialError({ status: 503, code: "shared_service_unavailable" }), /messaging\/broker/);
  assert.match(describeBrokerCredentialError({ status: 502, code: "upstream_error" }), /Artemis/);
  assert.match(describeNotifyError({ status: 409, code: "token_limit" }), /Limite de 20 jetons/);
  assert.match(describeNotifyError({ status: 403 }), /shared\/notify\/use/);
  assert.match(describeNotifyError({ status: 429 }), /Quota/);
});

test("Notify one-time secret state and token list extraction never expose list secrets", () => {
  const oneTime = notifyOneTimeSecret("gotify", { id: "tok-1", label: "Laptop", [TOKEN_KEY]: "secret-once" }, "created");
  assert.deepEqual(oneTime, { serviceId: "gotify", tokenId: "tok-1", label: "Laptop", [TOKEN_KEY]: "secret-once", operation: "created" });
  assert.equal(notifyOneTimeSecret("gotify", { id: "tok-1", label: "Laptop" }, "rotated"), null);
  assert.equal(notifyOneTimeSecret("ntfy", { [TOKEN_KEY]: "secret-only" }, "rotated"), null);

  const list = extractNotifyTokenList({
    items: [{ id: "tok-1", label: "Laptop", [TOKEN_KEY]: "must-not-leak", createdAt: "c1", updatedAt: "u1" }],
  }, { tokens: [] });
  assert.deepEqual(list, [{ id: "tok-1", label: "Laptop", createdAt: "c1", updatedAt: "u1" }]);
  assert.equal(TOKEN_KEY in list[0], false);
  assert.deepEqual(sanitizeNotifyTokens(null), []);
  assert.deepEqual(extractNotifyTokenList({}, { tokens: [{ id: "tok-2", label: "Phone", [TOKEN_KEY]: "hidden" }] }), [
    { id: "tok-2", label: "Phone", createdAt: "", updatedAt: "" },
  ]);
});

test("Portal shared services and new surfaces are wired", () => {
  const portal = readFileSync(new URL("./Portal.svelte", import.meta.url), "utf8");
  const services = [
    "./screens/PlatformServicesScreen.svelte",
    "./screens/PlatformServiceDetailScreen.svelte",
    "./components/service-detail/SharedAccountsPanel.svelte",
    "./components/service-detail/SharedServiceConfigPanel.svelte",
    "./components/service-detail/NotifyServicePanel.svelte",
    "./components/service-detail/ChatServicePanel.svelte",
    "./components/service-detail/MeetServicePanel.svelte",
    "./components/service-detail/DriveServicePanel.svelte",
    "./components/service-detail/VpnServicePanel.svelte",
    "./components/service-detail/WireGuardConfigPanel.svelte",
    "./components/service-detail/DbStudioPanel.svelte",
    "./components/service-detail/GitServicePanel.svelte",
    "./components/service-detail/MessageBrokerPanel.svelte",
  ].map((path) => readFileSync(new URL(path, import.meta.url), "utf8")).join("\n");
  assert.ok(portal.includes('const sharedServiceIds = ["chat", "meet", "drive", "vpn", "git", "gotify", "ntfy", "dbstudio", "broker"];'));
  assert.ok(services.includes('const sharedServiceIds = ["chat", "meet", "drive", "vpn", "git", "gotify", "ntfy", "dbstudio", "broker"];'));
  for (const marker of [
    "/shared-services/chat/credential",
    "/notify/inbox",
    "/tokens/${encodeURIComponent(tokenId)}/rotate",
    "buildMeetCreatePayload",
    "buildMeetPatchPayload",
    "SecretRequestGuard",
    "secretRequestGuard.applyIfCurrent",
    "invalidateOneTimePlatformSecrets",
    "describeNotifyError",
    "describeChatCredentialError",
    "notifyOneTimeSecret",
    "extractNotifyTokenList",
    "api.patch(`/api/v1/tenants/${t}/shared-services/meet/meetings/${encodeURIComponent(uid)}`",
    "clearPlatformSecrets",
    "/shared-services/broker/me",
    "/shared-services/broker/credential",
    "/shared-services/broker/application-password",
    "revealBrokerCredential",
    "rotateBrokerPassword",
    "clearBrokerCredential",
    "describeBrokerCredentialError",
  ]) {
    assert.ok(portal.includes(marker), `Portal.svelte missing ${marker}`);
  }
  for (const marker of [
    "ssoSupported",
    "personalTopic",
    "notifyTokenSecret",
    "notifyInbox",
    "formatSnikketAndroidInstructions",
    "Snikket Android",
    "shared/chat/use",
    "moderatorJwt",
    "moderatorUrl",
    "meetingLobby",
    "meetingExpiresInMinutes",
    "meetingMaxParticipants",
    "meetingEditClearPassword",
    "meetingEditExpiryEdited",
    "buildMeetEditDraft",
    "updateSharedMeeting",
    "Ouvrir MiniCloud Message Broker",
    "Console Artemis",
    "shared/broker/use",
    "brokerCredential",
    "clearBrokerCredential",
  ]) {
    assert.ok(services.includes(marker), `PlatformServicesScreen.svelte missing ${marker}`);
  }
  assert.ok(services.includes('actions.clearPlatformSecrets') && services.includes('onMount'), "one-time secrets must be cleared on service change/unmount");
  assert.ok(services.includes("serviceAdminAllowed") && services.includes("serviceAdminTarget"), "service surfaces must gate admin links with server-provided admin metadata");
  assert.ok(services.includes("Administration Artemis") && services.includes("Administration Snikket"), "admin links must be modeled for Artemis and Snikket");
  const chatPanel = readFileSync(new URL("./components/service-detail/ChatServicePanel.svelte", import.meta.url), "utf8");
  assert.ok(chatPanel.includes("adminTarget.kind === \"link\"") && chatPanel.includes("Administration Snikket"), "Chat admin link must be conditional");
  const brokerPanel = readFileSync(new URL("./components/service-detail/MessageBrokerPanel.svelte", import.meta.url), "utf8");
  assert.ok(brokerPanel.includes("brokerAdmin") && brokerPanel.includes("adminTarget.kind === \"link\"") && brokerPanel.includes("Administration Artemis"), "Broker console link must be admin-only");
  assert.ok(!brokerPanel.includes("href={consoleSsoHref}"), "Broker console link must not be rendered unconditionally");
});


test("Message Broker panel exposes one-time Artemis credentials and rotation via SecretReveal", () => {
  const panel = readFileSync(new URL("./components/service-detail/MessageBrokerPanel.svelte", import.meta.url), "utf8");
  for (const marker of [
    'selectedId === "broker"',
    "loadBrokerMe",
    "revealBrokerCredential",
    "rotateBrokerPassword",
    "clearBrokerCredential",
    "SecretReveal",
    "Ouvrir MiniCloud Message Broker",
    "Rotationner le mot de passe",
    "shared/broker/use",
    "messaging/broker",
    "brokerCredential.password",
    'target="_blank"',
    'rel="noopener noreferrer"',
  ]) {
    assert.ok(panel.includes(marker), `MessageBrokerPanel missing ${marker}`);
  }
  const portal = readFileSync(new URL("./Portal.svelte", import.meta.url), "utf8");
  const secretBlock = portal.slice(portal.indexOf("function clearOneTimePlatformSecrets()"), portal.indexOf("function invalidateOneTimePlatformSecrets()"));
  assert.ok(secretBlock.includes("app.brokerCredential = null"), "broker credential must be cleared with one-time platform secrets");
  const clearBlock = portal.slice(portal.indexOf("clearBrokerCredential()"), portal.indexOf("async loadBrokerMe("));
  assert.ok(clearBlock.includes("app.brokerCredentialError = \"\"") && clearBlock.includes("app.brokerCredentialLoading = false") && clearBlock.includes("app.brokerMeLoading = false"), "clearing broker credential must reset error/loading state");
  const oneTimeBlock = portal.slice(portal.indexOf("function clearOneTimePlatformSecrets()"), portal.indexOf("function invalidateOneTimePlatformSecrets()"));
  assert.ok(oneTimeBlock.includes("app.brokerMeLoading = false"), "clearing one-time platform secrets must reset broker /me loading");
  const loadMeBlock = portal.slice(portal.indexOf("async loadBrokerMe("), portal.indexOf("async revealBrokerCredential()"));
  assert.ok(loadMeBlock.includes("captureSecretRequest(\"broker\")") && loadMeBlock.includes("secretRequestGuard.applyIfCurrent"), "broker /me must use the stale-response scope guard");
  const purgeBlock = portal.slice(portal.indexOf("function purgeSecrets()"), portal.indexOf("function resetSessionState("));
  assert.ok(purgeBlock.includes("app.brokerMe = null") && purgeBlock.includes("app.brokerMeLoading = false"), "tenant/route purge must clear broker /me metadata");
  const revealBlock = portal.slice(portal.indexOf("async revealBrokerCredential()"), portal.indexOf("async rotateBrokerPassword()"));
  assert.ok(revealBlock.includes("captureSecretRequest(\"broker\")") && revealBlock.includes("secretRequestGuard.applyIfCurrent"), "broker reveal must use the stale-response scope guard");
  assert.ok(revealBlock.includes("hasPassword: true"), "broker reveal must update hasPassword after generating the password");
  const rotateBlock = portal.slice(portal.indexOf("async rotateBrokerPassword()"), portal.indexOf("async loadSharedConfigs()"));
  assert.ok(rotateBlock.includes("captureSecretRequest(\"broker\")") && rotateBlock.includes("secretRequestGuard.applyIfCurrent"), "broker rotation must use the stale-response scope guard");
  assert.ok(!/sessionStorage\.(setItem|getItem)\([^)]*brokerCredential/.test(portal), "broker credential must never be persisted in sessionStorage");
});
