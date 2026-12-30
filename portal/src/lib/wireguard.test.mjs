import { test } from "node:test";
import assert from "node:assert/strict";
import { normalizeWireGuardConfig, validateWireGuardConfig, wireGuardConfigFilename, wireGuardQrSvg } from "./wireguard.ts";

const VALID_CONFIG = `[Interface]
PrivateKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=
Address = 10.66.0.2/32
DNS = 10.66.0.1

[Peer]
PublicKey = BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB=
Endpoint = vpn.homelab.ar-philipot.fr:51820
AllowedIPs = 0.0.0.0/0, ::/0
PersistentKeepalive = 25`;

test("WireGuard config normalization and validation", () => {
  const normalized = normalizeWireGuardConfig(VALID_CONFIG.replace(/\n/g, "\r\n"));
  assert.ok(normalized.endsWith("\n"));
  assert.ok(!normalized.includes("\r"));
  assert.equal(validateWireGuardConfig(normalized), "");
  assert.match(validateWireGuardConfig(VALID_CONFIG.replace(/PrivateKey = .*/, "PrivateKey = invalid")), /PrivateKey/);
  assert.match(validateWireGuardConfig(VALID_CONFIG.replace(/Endpoint = .*/, "Endpoint = vpn.example.fr")), /Endpoint/);
  assert.match(validateWireGuardConfig(VALID_CONFIG.replace("[Peer]", "")), /Peer/);
  assert.match(validateWireGuardConfig(VALID_CONFIG.replace(/AllowedIPs = .*/, "AllowedIPs = nope")), /AllowedIPs/);
});

test("WireGuard filename is a NetworkManager-compatible interface name", () => {
  const first = wireGuardConfigFilename({ id: "peer-1", name: "Mon tél. / perso" }, "homelab");
  const second = wireGuardConfigFilename({ id: "peer-1", name: "Mon tél. / perso" }, "homelab");
  assert.equal(first, second);
  assert.match(first, /^mc-[0-9a-f]{8}\.conf$/);
  assert.ok(first.length - ".conf".length <= 15);
  assert.notEqual(first, wireGuardConfigFilename({ id: "peer-2" }, "homelab"));
  assert.match(wireGuardConfigFilename({ id: "../../etc/passwd" }, "homelab"), /^mc-[0-9a-f]{8}\.conf$/);
});

test("WireGuard QR code is generated only for valid config", () => {
  const svg = wireGuardQrSvg(VALID_CONFIG);
  assert.ok(svg.startsWith("<svg"));
  assert.ok(svg.includes("<rect"));
  assert.ok(svg.includes('shape-rendering="crispEdges"'));
  assert.ok(svg.includes('width="'), "QR SVG must expose an intrinsic size");
  const viewBox = svg.match(/viewBox="0 0 (\d+) (\d+)"/);
  assert.ok(viewBox, "QR SVG viewBox missing");
  const firstModule = svg.match(/<path d="M(\d+),(\d+)/);
  assert.ok(firstModule, "QR SVG path missing");
  // cellSize=8 and margin=cellSize*4 -> at least 4 quiet-zone modules.
  assert.ok(Number(firstModule[1]) >= 32 && Number(firstModule[2]) >= 32, "QR quiet zone must be at least 4 modules");
  // Long profile with PSK, IPv6 and DNS stays within a bounded QR version.
  const longConfig = `${VALID_CONFIG.trimEnd()}\nPresharedKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n`;
  const longSvg = wireGuardQrSvg(longConfig);
  const longSize = Number(longSvg.match(/width="(\d+)"/)?.[1] || 0);
  assert.ok(longSize > 0 && longSize <= 800, `WireGuard QR is too dense (${longSize}px intrinsic)`);
  assert.equal(wireGuardQrSvg("not a wireguard config"), "");
});

test("WireGuard config accepts an optional valid PresharedKey and rejects an invalid one", () => {
  const withPsk = `${VALID_CONFIG.trimEnd()}\nPresharedKey = AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n`;
  assert.equal(validateWireGuardConfig(withPsk), "");
  const invalid = `${VALID_CONFIG.trimEnd()}\nPresharedKey = not-a-key\n`;
  assert.match(validateWireGuardConfig(invalid), /PresharedKey/);
});
