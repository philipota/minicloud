import { qrcode } from "./qrcode.mjs";

/** Renders an otpauth:// TOTP URI as an inline SVG QR code. */
export function totpQrSvg(uri: string): string {
  const value = String(uri || "").trim();
  if (!/^otpauth:\/\/totp\//i.test(value)) return "";
  const qr = qrcode(0, "M");
  qr.addData(value, "Byte");
  qr.make();
  const cellSize = 8;
  const margin = cellSize * 4;
  const size = qr.getModuleCount() * cellSize + margin * 2;
  return qr.createSvgTag({ cellSize, margin, scalable: true })
    .replace("<svg ", `<svg width="${size}" height="${size}" shape-rendering="crispEdges" `);
}
