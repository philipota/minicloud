import { test } from "node:test";
import assert from "node:assert/strict";
import { formatBytes, formatBitrate, formatHandshakeAge, vpnPeerStatus, formatPing } from "./vpnStatus.ts";

test("VPN status formatting and activity labels", () => {
  assert.equal(formatBytes(0), "0 o");
  assert.equal(formatBytes(1536), "1,50 Ko");
  assert.equal(formatBytes(2 * 1024 * 1024), "2,00 Mo");
  assert.equal(formatBitrate(0), "0 bit/s");
  assert.equal(formatBitrate(12000), "12,0 kbit/s");
  assert.equal(formatBitrate(1500000), "1,50 Mbit/s");
  assert.equal(formatHandshakeAge({ lastHandshakeAgeSeconds: 12 }), "il y a 12 s");
  assert.equal(formatHandshakeAge({ lastHandshakeAgeSeconds: 125 }), "il y a 2 min");
  assert.equal(formatHandshakeAge({}), "—");
  assert.equal(formatHandshakeAge({ lastHandshakeAgeSeconds: null }), "—");
  assert.deepEqual(vpnPeerStatus({ active: true, status: "active" }), { label: "Actif", cls: "ok" });
  assert.deepEqual(vpnPeerStatus({ active: false, status: "idle" }), { label: "Inactif", cls: "warn" });
  assert.deepEqual(vpnPeerStatus({ active: false, status: "never" }), { label: "Jamais connecté", cls: "" });
  assert.equal(formatPing(18.75), "18,8 ms");
  assert.equal(formatPing(null), "—");
});
