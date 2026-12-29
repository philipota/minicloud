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

test("WireGuard filename is safe and deterministic", () => {
  assert.equal(wireGuardConfigFilename({ name: "Mon tél. / perso" }, "homelab"), "minicloud-homelab-Mon-tel-perso.conf");
  assert.equal(wireGuardConfigFilename({ id: "peer-1" }, ""), "minicloud-minicloud-peer-1.conf");
  assert.equal(wireGuardConfigFilename({ name: "../../etc/passwd" }, "homelab"), "minicloud-homelab-etc-passwd.conf");
});

test("WireGuard QR code is generated only for valid config", () => {
  const svg = wireGuardQrSvg(VALID_CONFIG);
  assert.ok(svg.startsWith("<svg"));
  assert.ok(svg.includes("<rect"));
  assert.equal(wireGuardQrSvg("not a wireguard config"), "");
});
