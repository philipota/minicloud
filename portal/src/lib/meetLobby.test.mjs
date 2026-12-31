import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  MeetingExpiryWatcher,
  describeMeetLobbyError,
  filterActiveMeetings,
  isMeetingExpired,
  isMeetingOwner,
  lobbyRequestLabel,
  moderatorFallbackUrl,
  nextMeetingExpiryDelay,
  normalizeMeetLobbyResponse,
} from "./meetLobby.ts";

/** @param {string} path */
const read = (path) => readFileSync(new URL(path, import.meta.url), "utf8");

function fakeClock(start = 1_000_000) {
  let now = start;
  let nextId = 1;
  /** @type {Map<number, { at: number, fn: () => void }>} */
  const timers = new Map();
  return {
    now: () => now,
    /** @param {() => void} fn @param {number} ms */
    setTimeout(fn, ms) {
      const id = nextId++;
      timers.set(id, { at: now + ms, fn });
      return id;
    },
    /** @param {number} id */
    clearTimeout(id) { timers.delete(id); },
    /** @param {number} ms */
    advance(ms) {
      now += ms;
      let ran = true;
      while (ran) {
        ran = false;
        const due = [...timers.entries()]
          .filter(([, timer]) => timer.at <= now)
          .sort((a, b) => a[1].at - b[1].at);
        if (due.length) {
          const [id, timer] = due[0];
          timers.delete(id);
          timer.fn();
          ran = true;
        }
      }
    },
    pending: () => timers.size,
    at: () => now,
  };
}

test("Meet expiration filters cards and createsMeeting links at expiresAt", () => {
  const now = Date.parse("2026-12-31T12:00:00Z");
  const meetings = [
    { uid: "active", expiresAt: "2026-12-31T12:05:00Z" },
    { uid: "boundary", expiresAt: "2026-12-31T12:00:00Z" },
    { uid: "past", expiresAt: "2026-12-31T11:59:59Z" },
    { uid: "no-expiry" },
  ];
  assert.equal(isMeetingExpired(meetings[0], now), false);
  assert.equal(isMeetingExpired(meetings[1], now), true);
  assert.deepEqual(filterActiveMeetings(meetings, now).map((m) => m.uid), ["active", "no-expiry"]);
  assert.equal(nextMeetingExpiryDelay(meetings, now), 300_000);
  assert.equal(nextMeetingExpiryDelay(filterActiveMeetings(meetings, now), now), 300_000);
});

test("MeetExpiryWatcher fires with fake timers and hides expired links/cards", () => {
  const clock = fakeClock(Date.parse("2026-12-31T12:00:00Z"));
  const meetings = [
    { uid: "soon", expiresAt: new Date(clock.now() + 60_000).toISOString() },
    { uid: "later", expiresAt: new Date(clock.now() + 180_000).toISOString() },
  ];
  const created = { uid: "created", expiresAt: new Date(clock.now() + 120_000).toISOString(), joinUrl: "https://meet.example.test/created" };
  /** @type {Array<{ nowMs: number, visible: string[] }>} */
  const expirations = [];
  const watcher = new MeetingExpiryWatcher((nowMs) => {
    const visible = filterActiveMeetings([...meetings, created], nowMs).map((m) => m.uid);
    expirations.push({ nowMs, visible });
  }, {
    now: clock.now,
    setTimeout: clock.setTimeout,
    clearTimeout: clock.clearTimeout,
  });
  const delay = watcher.schedule([...meetings, created]);
  assert.equal(delay, 60_000);
  assert.equal(clock.pending(), 1);
  clock.advance(60_000);
  assert.deepEqual(expirations[0].visible, ["later", "created"]);
  assert.equal(clock.pending(), 0, "timer consumed at expiry");
  const secondDelay = watcher.schedule(filterActiveMeetings([...meetings, created], clock.now()));
  assert.equal(secondDelay, 60_000, "reschedules for the next expiry");
  clock.advance(60_000);
  assert.deepEqual(expirations[1].visible, ["later"]);
  const thirdDelay = watcher.schedule(filterActiveMeetings([...meetings, created], clock.now()));
  assert.equal(thirdDelay, 60_000);
  clock.advance(60_000);
  assert.deepEqual(expirations[2].visible, []);
  const none = watcher.schedule(filterActiveMeetings([...meetings, created], clock.now()));
  assert.equal(none, null);
  assert.equal(clock.pending(), 0, "no timer remains after everything expired");
  watcher.stop();
});

test("MeetExpiryWatcher stop cancels the pending timer", () => {
  const clock = fakeClock();
  let fired = false;
  const watcher = new MeetingExpiryWatcher(() => { fired = true; }, {
    now: clock.now,
    setTimeout: clock.setTimeout,
    clearTimeout: clock.clearTimeout,
  });
  watcher.schedule([{ expiresAt: new Date(clock.now() + 5000).toISOString() }]);
  assert.equal(clock.pending(), 1);
  watcher.stop();
  assert.equal(clock.pending(), 0);
  clock.advance(10_000);
  assert.equal(fired, false);
});

test("Meet lobby normalization and unavailable/error states", () => {
  const state = normalizeMeetLobbyResponse({
    available: true,
    capability: "lobbyModeration",
    room: "mc-room",
    requests: [
      { id: "guest-1", name: "Alice", nick: "guest-1", requestedAt: "2026-12-31T12:00:00Z" },
      { id: "guest-2", nick: "guest-2", requestedAt: "2026-12-31T12:00:01Z" },
      { id: "" },
    ],
  }, "meeting-1");
  assert.equal(state.available, true);
  assert.equal(state.uid, "meeting-1");
  assert.equal(state.requests.length, 2);
  assert.equal(lobbyRequestLabel(state.requests[0]), "Alice");
  assert.equal(lobbyRequestLabel(state.requests[1]), "guest-2");
  const unavailable = normalizeMeetLobbyResponse({ available: false, requests: [{ id: "should-hide" }] }, "meeting-1");
  assert.equal(unavailable.available, false);
  assert.deepEqual(unavailable.requests, []);
  assert.equal(unavailable.reason, "lobby_moderation_unavailable");
  assert.match(describeMeetLobbyError({ status: 403 }), /propriétaire/);
  assert.match(describeMeetLobbyError({ status: 503, code: "lobby_moderation_unavailable" }), /indisponible/);
  assert.match(describeMeetLobbyError({ status: 404 }), /introuvable/);
  assert.equal(isMeetingOwner({ ownerPrincipalUid: "user-1" }, "user-1"), true);
  assert.equal(isMeetingOwner({ ownerPrincipalUid: "user-1" }, "user-2"), false);
  assert.equal(moderatorFallbackUrl({ uid: "m1" }, { uid: "m1", moderatorUrl: "https://meet.example.test/room#jwt=x" }), "https://meet.example.test/room#jwt=x");
  assert.equal(moderatorFallbackUrl({ uid: "m1" }, { uid: "m2", moderatorUrl: "https://meet.example.test/room#jwt=x" }), "");
  assert.equal(moderatorFallbackUrl({ uid: "m1" }, { uid: "m1", moderatorUrl: "javascript:alert(1)" }), "");
});

test("Meet panel and Portal wire native lobby moderation, polling and expiry timer", () => {
  const portal = read("Portal.svelte");
  const panel = read("components/service-detail/MeetServicePanel.svelte");
  for (const marker of [
    "loadMeetLobby",
    "approveMeetLobby",
    "denyMeetLobby",
    "expireMeetArtifacts",
    "/shared-services/meet/meetings/${encodeURIComponent(uid)}/lobby",
    "/lobby/${encodeURIComponent(requestId)}/approve",
    "/lobby/${encodeURIComponent(requestId)}/deny",
    "normalizeMeetLobbyResponse",
    "filterActiveMeetings",
  ]) {
    assert.ok(portal.includes(marker), `Portal.svelte missing ${marker}`);
  }
  for (const marker of [
    "Modération du lobby",
    "Admettre",
    "Refuser",
    "Rafraîchir",
    "Modération native indisponible",
    "Lien modérateur Jitsi",
    "setInterval",
    "clearInterval",
    "MeetingExpiryWatcher",
    "filterActiveMeetings",
    "isMeetingExpired",
    "app.meetLobby",
  ]) {
    assert.ok(panel.includes(marker), `MeetServicePanel missing ${marker}`);
  }
});
