function numeric(value: any): number {
  if (value === null || value === undefined || value === "") return Number.NaN;
  return Number(value);
}

export function formatBytes(value: any): string {
  const bytes = numeric(value);
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 o";
  const units = ["o", "Ko", "Mo", "Go", "To"];
  let size = bytes;
  let index = 0;
  while (size >= 1024 && index < units.length - 1) {
    size /= 1024;
    index += 1;
  }
  const digits = index === 0 ? 0 : size >= 10 ? 1 : 2;
  return `${size.toFixed(digits).replace(".", ",")} ${units[index]}`;
}

export function formatBitrate(value: any): string {
  const bps = numeric(value);
  if (!Number.isFinite(bps) || bps <= 0) return "0 bit/s";
  const units = ["bit/s", "kbit/s", "Mbit/s", "Gbit/s"];
  let rate = bps;
  let index = 0;
  while (rate >= 1000 && index < units.length - 1) {
    rate /= 1000;
    index += 1;
  }
  const digits = index === 0 ? 0 : rate >= 10 ? 1 : 2;
  return `${rate.toFixed(digits).replace(".", ",")} ${units[index]}`;
}

export function formatHandshakeAge(peer: any): string {
  const age = numeric(peer?.lastHandshakeAgeSeconds);
  if (Number.isFinite(age) && age >= 0) {
    if (age < 60) return `il y a ${Math.round(age)} s`;
    if (age < 3600) return `il y a ${Math.floor(age / 60)} min`;
    if (age < 86400) return `il y a ${Math.floor(age / 3600)} h`;
    return `il y a ${Math.floor(age / 86400)} j`;
  }
  const timestamp = peer?.latestHandshakeAt ? new Date(peer.latestHandshakeAt) : null;
  if (timestamp && !Number.isNaN(timestamp.getTime())) return timestamp.toLocaleString("fr-FR");
  return "—";
}

export function vpnPeerStatus(peer: any): { label: string; cls: string } {
  if (peer?.active === true || peer?.status === "active") return { label: "Actif", cls: "ok" };
  if (peer?.status === "idle") return { label: "Inactif", cls: "warn" };
  if (peer?.status === "never") return { label: "Jamais connecté", cls: "" };
  return { label: "Inconnu", cls: "" };
}

export function formatPing(value: any): string {
  const ms = numeric(value);
  if (!Number.isFinite(ms) || ms < 0) return "—";
  return `${ms.toFixed(1).replace(".", ",")} ms`;
}
