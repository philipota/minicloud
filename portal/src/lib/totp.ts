import { qrcode } from "./qrcode.mjs";

/** Renders an otpauth:// TOTP URI as an inline SVG QR code. */
export function totpQrSvg(uri: string): string {
  const value = String(uri || "").trim();
  if (!/^otpauth:\/\/totp\//i.test(value)) return "";
  const qr = qrcode(0, "M");
  qr.addData(value, "Byte");
  qr.make();
  return qr.createSvgTag({ cellSize: 4, margin: 4, scalable: true });
}
