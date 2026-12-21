export type HealthStatus = "up" | "down" | "unknown";

const healthLabels: Record<HealthStatus, string> = {
  up: "En ligne",
  down: "Hors ligne",
  unknown: "Non testé",
};

const unitLabels: Record<string, string> = {
  active: "Actif",
  inactive: "Arrêté",
  failed: "Échec",
  activating: "Activation",
  deactivating: "Arrêt",
  reloading: "Rechargement",
  dead: "Arrêté",
};

export function formatBytes(value: number | null | undefined, fractionDigits = 2): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return "—";
  if (value < 0) return "—";
  if (value < 1024) return `${Math.round(value)} B`;
  const units = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
  let n = value;
  let index = 0;
  while (n >= 1024 && index < units.length - 1) {
    n /= 1024;
    index++;
  }
  return `${n.toFixed(fractionDigits)} ${units[index]}`;
}

export function healthLabel(status: string | null | undefined): string {
  return healthLabels[(status as HealthStatus) || "unknown"] ?? healthLabels.unknown;
}

export function healthClass(status: string | null | undefined): "ok" | "danger" | "muted" {
  if (status === "up") return "ok";
  if (status === "down") return "danger";
  return "muted";
}

export function integerPercent(value: number | null | undefined): number {
  if (value === null || value === undefined || !Number.isFinite(value)) return 0;
  return Math.max(0, Math.min(100, Math.round(value)));
}

export function percentLabel(value: number | null | undefined, digits = 1): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return "—";
  return `${value.toFixed(digits)} %`;
}

export function unitClass(activeState: string | null | undefined): "ok" | "danger" | "warn" | "muted" {
  const state = activeState || "";
  if (state === "active") return "ok";
  if (state === "failed") return "danger";
  if (state && !["inactive", "dead"].includes(state)) return "warn";
  return "muted";
}

export function unitLabel(activeState: string | null | undefined, subState?: string | null): string {
  const state = activeState || "";
  if (!state) return "Inconnu";
  if (state === "active" && subState && subState !== "running") {
    return `Actif (${subState})`;
  }
  return unitLabels[state] || state;
}

export function formatDateTime(value: string | Date | null | undefined, locale = "fr-FR"): string {
  if (!value) return "—";
  const date = value instanceof Date ? value : new Date(value);
  if (Number.isNaN(date.getTime())) return "—";
  return new Intl.DateTimeFormat(locale, {
    day: "2-digit",
    month: "2-digit",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  }).format(date);
}

export function formatUptime(seconds: number | null | undefined): string {
  if (seconds === null || seconds === undefined || !Number.isFinite(seconds) || seconds < 0) return "—";
  const total = Math.floor(seconds);
  const days = Math.floor(total / 86400);
  const hours = Math.floor((total % 86400) / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  if (days > 0) return `${days} j ${hours} h`;
  if (hours > 0) return `${hours} h ${minutes} min`;
  return `${minutes} min`;
}

export function relativeTime(value: string | Date | null | undefined, now = Date.now()): string {
  if (!value) return "jamais";
  const date = value instanceof Date ? value : new Date(value);
  if (Number.isNaN(date.getTime())) return "—";
  const diff = Math.max(0, Math.round((now - date.getTime()) / 1000));
  if (diff < 10) return "à l'instant";
  if (diff < 60) return `il y a ${diff} s`;
  if (diff < 3600) return `il y a ${Math.floor(diff / 60)} min`;
  if (diff < 86400) return `il y a ${Math.floor(diff / 3600)} h`;
  return formatDateTime(date);
}

export function safeURL(value: string | null | undefined): string {
  if (!value) return "";
  try {
    const url = new URL(value);
    return url.protocol === "https:" || url.protocol === "http:" ? url.toString() : "";
  } catch {
    return "";
  }
}

export function shortURL(value: string | null | undefined): string {
  const valid = safeURL(value);
  if (!valid) return "";
  try {
    const url = new URL(valid);
    return url.host + (url.pathname === "/" ? "" : url.pathname);
  } catch {
    return valid;
  }
}
