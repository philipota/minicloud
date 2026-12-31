const PLACEHOLDER_RE = /\{[^}]+\}/;
const ABSOLUTE_URL_RE = /^(?:https?|wss?|mqtts?|amqps?):\/\/[^\s/]+/i;
const ORIGIN_RE = /^https?:\/\/[^\s/]+$/i;

/** Detects unresolved endpoint templates such as `https://drive.{tenantUid}.{internalDomain}`. */
export function hasUnresolvedPlaceholder(raw: unknown): boolean {
  return PLACEHOLDER_RE.test(String(raw ?? "").trim());
}

/** True only for a concrete, absolute URL with a supported scheme and host. */
export function isAbsoluteResolvedUrl(raw: unknown): boolean {
  const value = String(raw ?? "").trim();
  if (!value || hasUnresolvedPlaceholder(value) || /\s/.test(value)) return false;
  if (!ABSOLUTE_URL_RE.test(value)) return false;
  try {
    const parsed = new URL(value);
    return !!parsed.hostname;
  } catch {
    return false;
  }
}

/**
 * Resolves a same-origin relay path (for example `/api/v1/.../sso`) against a
 * concrete origin. Absolute resolved URLs are preserved; placeholders,
 * protocol-relative values and relative paths without an origin are rejected.
 */
export function resolvePublicUrl(raw: unknown, origin = ""): string {
  const value = String(raw ?? "").trim();
  if (!value) return "";
  if (isAbsoluteResolvedUrl(value)) return value;
  if (hasUnresolvedPlaceholder(value)) return "";
  if (!value.startsWith("/") || value.startsWith("//") || value.includes("\\") || /[\r\n]/.test(value)) return "";
  const base = String(origin ?? "").trim().replace(/\/+$/, "");
  if (!ORIGIN_RE.test(base)) return "";
  if (!isAbsoluteResolvedUrl(base + value)) return "";
  return base + value;
}

/**
 * Guards CopyValue against relative paths and unresolved templates while
 * still allowing non-URL text (JIDs, usernames, commands, topics).
 */
export function isCopyableValue(raw: unknown): boolean {
  const value = String(raw ?? "").trim();
  if (!value || hasUnresolvedPlaceholder(value)) return false;
  if (value.startsWith("/") || value.startsWith("\\")) return false;
  return true;
}

/** Browser origin used to resolve relay paths for display/copy/QR. */
export function currentPublicOrigin(): string {
  try {
    if (typeof window !== "undefined" && window.location?.origin) return window.location.origin;
  } catch { /* ignore */ }
  return "";
}
