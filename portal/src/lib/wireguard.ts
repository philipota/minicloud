import { qrcode } from "./qrcode.mjs";

const BASE64_KEY_RE = /^[A-Za-z0-9+/]{43}=$/;
const CIDR_RE = /^(?:\d{1,3}\.){3}\d{1,3}\/\d{1,2}$|^[0-9a-fA-F:]+\/\d{1,3}$/;
const HOST_PORT_RE = /^\[[0-9a-fA-F:]+\]:\d{1,5}$|^[A-Za-z0-9.-]+:\d{1,5}$/;

export function normalizeWireGuardConfig(raw: string): string {
  const normalized = String(raw || "").replace(/\r\n?/g, "\n").trim();
  return normalized ? `${normalized}\n` : "";
}

function sectionValues(config: string, section: string): Record<string, string> {
  const values: Record<string, string> = {};
  let active = "";
  for (const rawLine of config.split("\n")) {
    const line = rawLine.trim();
    if (!line || line.startsWith("#") || line.startsWith(";")) continue;
    if (line.startsWith("[") && line.endsWith("]")) {
      active = line.slice(1, -1).trim().toLowerCase();
      continue;
    }
    if (active !== section) continue;
    const idx = line.indexOf("=");
    if (idx <= 0) continue;
    const key = line.slice(0, idx).trim();
    const value = line.slice(idx + 1).trim();
    if (key) values[key] = value;
  }
  return values;
}

function validPort(value: string): boolean {
  const port = Number(value);
  return Number.isInteger(port) && port >= 1 && port <= 65535;
}

/** Returns a French validation error, or an empty string when the profile is valid. */
export function validateWireGuardConfig(raw: string): string {
  const config = normalizeWireGuardConfig(raw);
  if (!config) return "configuration absente";
  if (!/^\[Interface\]$/m.test(config)) return "section [Interface] manquante";
  if (!/^\[Peer\]$/m.test(config)) return "section [Peer] manquante";
  const iface = sectionValues(config, "interface");
  const peer = sectionValues(config, "peer");
  if (!BASE64_KEY_RE.test(iface.PrivateKey || "")) return "PrivateKey invalide";
  if (!iface.Address || !iface.Address.split(",").every((item) => CIDR_RE.test(item.trim()))) return "Address invalide";
  if (!BASE64_KEY_RE.test(peer.PublicKey || "")) return "PublicKey invalide";
  if (peer.PresharedKey && !BASE64_KEY_RE.test(peer.PresharedKey)) return "PresharedKey invalide";
  if (!peer.Endpoint || !HOST_PORT_RE.test(peer.Endpoint)) return "Endpoint invalide";
  const endpointPort = peer.Endpoint.slice(peer.Endpoint.lastIndexOf(":") + 1);
  if (!validPort(endpointPort)) return "port Endpoint invalide";
  if (!peer.AllowedIPs || !peer.AllowedIPs.split(",").every((item) => CIDR_RE.test(item.trim()))) return "AllowedIPs invalides";
  if (peer.PersistentKeepalive && (!/^\d+$/.test(peer.PersistentKeepalive) || Number(peer.PersistentKeepalive) > 65535)) return "PersistentKeepalive invalide";
  return "";
}

function shortStableHash(value: string): string {
  let hash = 0x811c9dc5;
  for (const ch of value) {
    hash ^= ch.codePointAt(0) ?? 0;
    hash = Math.imul(hash, 0x01000193) >>> 0;
  }
  return hash.toString(16).padStart(8, "0");
}

export function wireGuardConfigFilename(peer: any, tenantName = ""): string {
  const rawTenant = String(tenantName || "minicloud");
  // NetworkManager imports WireGuard profiles only when the basename is a
  // valid Linux interface name (<= 15 chars) followed by ".conf". Hash the
  // tenant/peer identity to keep the name deterministic and importable.
  const rawPeer = String(peer?.id || peer?.name || "peer");
  return `mc-${shortStableHash(`${rawTenant}\0${rawPeer}`)}.conf`;
}

export function wireGuardQrSvg(raw: string): string {
  const config = normalizeWireGuardConfig(raw);
  if (validateWireGuardConfig(config)) return "";
  // A WireGuard profile is long: use low error correction to reduce module
  // density and keep a full 4-module quiet zone for reliable phone scans.
  const qr = qrcode(0, "L");
  qr.addData(config, "Byte");
  qr.make();
  const cellSize = 8;
  const margin = cellSize * 4;
  const size = qr.getModuleCount() * cellSize + margin * 2;
  return qr.createSvgTag({ cellSize, margin, scalable: true })
    .replace("<svg ", `<svg width="${size}" height="${size}" shape-rendering="crispEdges" `);
}
