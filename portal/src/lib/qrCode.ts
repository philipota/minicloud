import { qrcode } from "./qrcode.mjs";

/** Generates a scannable inline SVG QR code for a short text value. */
export function qrSvg(value: string): string {
  const text = String(value ?? "").trim();
  if (!text) return "";
  try {
    const qr = qrcode(0, "M");
    qr.addData(text, "Byte");
    qr.make();
    const cellSize = 8;
    const margin = cellSize * 4;
    const size = qr.getModuleCount() * cellSize + margin * 2;
    return qr.createSvgTag({ cellSize, margin, scalable: true })
      .replace("<svg ", `<svg width="${size}" height="${size}" shape-rendering="crispEdges" `);
  } catch {
    return "";
  }
}

/** Secret QR codes require an explicit confirmation step. */
export function qrRequiresConfirmation(secret: boolean, confirmed: boolean): boolean {
  return !!secret && !confirmed;
}

/** Decides whether the QR payload may be generated for the current UI state. */
export function qrAllowed(value: string, options: { secret?: boolean; confirmed?: boolean } = {}): boolean {
  const text = String(value ?? "").trim();
  if (!text) return false;
  if (qrRequiresConfirmation(!!options.secret, !!options.confirmed)) return false;
  return true;
}
