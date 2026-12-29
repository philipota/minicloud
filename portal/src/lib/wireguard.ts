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
  if (!peer.Endpoint || !HOST_PORT_RE.test(peer.Endpoint)) return "Endpoint invalide";
  const endpointPort = peer.Endpoint.slice(peer.Endpoint.lastIndexOf(":") + 1);
  if (!validPort(endpointPort)) return "port Endpoint invalide";
  if (!peer.AllowedIPs || !peer.AllowedIPs.split(",").every((item) => CIDR_RE.test(item.trim()))) return "AllowedIPs invalides";
  if (peer.PersistentKeepalive && (!/^\d+$/.test(peer.PersistentKeepalive) || Number(peer.PersistentKeepalive) > 65535)) return "PersistentKeepalive invalide";
  return "";
}

export function wireGuardConfigFilename(peer: any, tenantName = ""): string {
  const rawName = String(peer?.name || peer?.id || "peer");
  const rawTenant = String(tenantName || "minicloud");
  const clean = (value: string) => value
    .normalize("NFKD")
    .replace(/[\u0300-\u036f]/g, "")
    .replace(/[^A-Za-z0-9_-]+/g, "-")
    .replace(/-+/g, "-")
    .replace(/^[-_]+|[-_]+$/g, "")
    .slice(0, 48) || "peer";
  return `minicloud-${clean(rawTenant)}-${clean(rawName)}.conf`;
}

export function wireGuardQrSvg(raw: string): string {
  const config = normalizeWireGuardConfig(raw);
  if (validateWireGuardConfig(config)) return "";
  const qr = qrcode(0, "M");
  qr.addData(config, "Byte");
  qr.make();
  return qr.createSvgTag({ cellSize: 4, margin: 4, scalable: true });
}
