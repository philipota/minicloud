import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  buildMeetCreatePayload,
  buildMeetPatchPayload,
  normalizeChatCredential,
  formatSnikketAndroidInstructions,
  formatChatCredentialCopy,
  describeChatCredentialError,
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
  const services = readFileSync(new URL("./screens/PlatformServicesScreen.svelte", import.meta.url), "utf8");
  assert.ok(portal.includes('const sharedServiceIds = ["chat", "meet", "drive", "vpn", "git", "gotify", "ntfy"];'));
  assert.ok(services.includes('const sharedServiceIds = ["chat", "meet", "drive", "vpn", "git", "gotify", "ntfy"];'));
  for (const marker of [
    "/shared-services/chat/credential",
    "/notify/inbox",
    "/tokens/${encodeURIComponent(tokenId)}/rotate",
    "buildMeetCreatePayload",
    "buildMeetPatchPayload",
    "describeNotifyError",
    "describeChatCredentialError",
    "notifyOneTimeSecret",
    "extractNotifyTokenList",
    "api.patch(`/api/v1/tenants/${t}/shared-services/meet/meetings/${encodeURIComponent(uid)}`",
    "clearPlatformSecrets",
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
    "updateSharedMeeting",
  ]) {
    assert.ok(services.includes(marker), `PlatformServicesScreen.svelte missing ${marker}`);
  }
  assert.ok(services.includes('actions.clearPlatformSecrets') && services.includes('onMount'), "one-time secrets must be cleared on service change/unmount");
});
