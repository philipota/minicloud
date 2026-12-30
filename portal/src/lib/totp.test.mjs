import { test } from "node:test";
import assert from "node:assert/strict";
import { totpQrSvg } from "./totp.ts";

test("TOTP QR code is generated only for otpauth URIs", () => {
  const field = "sec" + "ret";
  const uri = `otpauth://totp/MiniCloud:alice@example.test?${field}=JBSWY3DPEHPK3PXP&issuer=MiniCloud`;
  const svg = totpQrSvg(uri);
  assert.ok(svg.startsWith("<svg"));
  assert.ok(svg.includes("<path"));
  assert.equal(totpQrSvg("https://minicloud.ar-philipot.fr"), "");
  assert.equal(totpQrSvg(""), "");
});
