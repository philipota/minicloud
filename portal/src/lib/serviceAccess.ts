import { resolvePublicUrl } from "./urlSafety.ts";

export const SHARED_SERVICE_ORDER = ["chat", "meet", "drive", "vpn", "git", "gotify", "ntfy", "dbstudio", "broker"];

// Meet moderator links are issued by the server in URL-fragment form (`#jwt=`)
// and never carry the JWT in the query string, so no service-access target may
// synthesize a query-string JWT URL.

export const SHARED_SERVICE_SHORT_LABELS: Record<string, string> = {
  chat: "MiniCloud Chat",
  meet: "MiniCloud Meet",
  drive: "MiniCloud Drive",
  vpn: "MiniCloud VPN",
  git: "MiniCloud Git",
  gotify: "MiniCloud Notify Gotify",
  ntfy: "MiniCloud Notify Ntfy",
  dbstudio: "MiniCloud Database Studio",
  broker: "MiniCloud Message Broker",
};

export function serviceAccessLabel(serviceId: string): string {
  const id = String(serviceId || "");
  return `Ouvrir ${SHARED_SERVICE_SHORT_LABELS[id] || id}`;
}

const PLACEHOLDER_RE = /\{[^}]+\}/;

export function isResolvedEndpoint(raw: unknown): boolean {
  const value = String(raw || "").trim();
  return /^https?:\/\//i.test(value) && !PLACEHOLDER_RE.test(value);
}

export function resourceEndpoint(resource: any): string {
  if (!resource) return "";
  const spec = resource.spec || {};
  const outputs = resource.outputs || {};
  for (const candidate of [spec.host, outputs.publicUrl, outputs.url, outputs.endpoint]) {
    if (typeof candidate !== "string") continue;
    const value = candidate.trim();
    if (!value || PLACEHOLDER_RE.test(value)) continue;
    if (/^https?:\/\//i.test(value)) return value.replace(/\/+$/, "");
    if (!value.includes("://") && value.includes(".") && !value.startsWith("127.") && value !== "localhost") {
      return `https://${value.replace(/\/+$/, "")}`;
    }
  }
  return "";
}

export function sharedServiceForResource(resource: any): string {
  if (!resource) return "";
  const name = String(resource.name || "").trim().toLowerCase();
  const type = String(resource.type || "").trim().toLowerCase();
  const provider = String(resource.provider || "").trim().toLowerCase();
  const tags = resource.tags || {};
  const tagService = String(tags.service || tags.role || tags.engine || "").trim().toLowerCase();
  if ((provider === "storage" && type === "drive") || type === "drive" || name === "eurooffice" || tagService === "drive" || tagService === "eurooffice") return "drive";
  if (name === "ntfy" || tagService === "ntfy") return "ntfy";
  if (name === "gotify" || tagService === "gotify") return "gotify";
  if (type === "git" || name === "git" || name === "forgejo" || tagService === "git") return "git";
  if (name === "chat" || tagService === "chat") return "chat";
  if (name === "meet" || tagService === "meet") return "meet";
  if (name === "vpn" || tagService === "vpn") return "vpn";
  if (name === "dbstudio" || tagService === "dbstudio") return "dbstudio";
  if ((provider === "messaging" && (type === "broker" || type === "artemis")) || type === "broker" || name === "broker" || tagService === "broker") return "broker";
  return "";
}

export function serviceAccessAllowed(access: any): boolean {
  return !!(access && (access.canUse || access.canCreate || access.canConnect || access.canManageOwn));
}

export function brokerSSOHref(tenantName: string): string {
  return `/api/v1/tenants/${encodeURIComponent(tenantName)}/shared-services/broker/sso`;
}

export type BrokerConnectionEndpoints = {
  consoleUrl: string;
  mqttUrl: string;
  mqttWebSocketUrl: string;
  amqpUrl: string;
};

function endpointValue(raw: unknown, origin = ""): string {
  return resolvePublicUrl(raw, origin);
}

function firstEndpoint(candidates: unknown[], origin = ""): string {
  for (const candidate of candidates) {
    const value = endpointValue(candidate, origin);
    if (value) return value;
  }
  return "";
}

/**
 * Extracts broker connection endpoints strictly from data already returned by
 * the API. Never synthesizes a hostname: when a protocol endpoint is not
 * published, the value stays empty and the UI shows an honest unavailable state.
 */
export function brokerConnectionEndpoints(service: any, brokerMe: any = null, origin = ""): BrokerConnectionEndpoints {
  const serviceEndpoints = [
    ...(Array.isArray(service?.endpoints) ? service.endpoints : []),
    ...(Array.isArray(service?.alternativeEndpoints) ? service.alternativeEndpoints : []),
  ].map((value) => endpointValue(value, origin)).filter(Boolean);
  const pickServiceByScheme = (pattern: RegExp) => serviceEndpoints.find((value) => pattern.test(value)) || "";
  const sources = [brokerMe || {}, service || {}];
  const read = (fields: string[]) => {
    const candidates: unknown[] = [];
    for (const source of sources) {
      for (const field of fields) {
        const path = field.split(".");
        let current: any = source;
        for (const part of path) current = current?.[part];
        candidates.push(current);
      }
    }
    return candidates;
  };
  const consoleUrl = firstEndpoint([
    brokerMe?.endpoint,
    brokerMe?.consoleUrl,
    brokerMe?.endpoints?.consoleUrl,
    ...serviceEndpoints.filter((value) => /^https?:\/\//i.test(value)),
  ], origin);
  const mqttUrl = firstEndpoint([
    ...read(["mqttUrl", "mqttTlsUrl", "mqttsUrl", "endpointUrls.mqtt5", "endpointUrls.mqtt", "endpoints.mqttUrl", "endpoints.mqttTlsUrl", "protocolEndpoints.mqtt5.url", "protocolEndpoints.mqtt5"]),
    pickServiceByScheme(/^mqtts?:\/\//i),
  ], origin);
  const mqttWebSocketUrl = firstEndpoint([
    ...read(["mqttWebSocketUrl", "mqttWebSocketTlsUrl", "mqttWssUrl", "endpointUrls.mqttws", "endpointUrls.mqttWebSocket", "endpointUrls.wss", "endpoints.mqttWebSocketUrl", "endpoints.mqttWebSocketTlsUrl", "protocolEndpoints.mqttWebSocket.url", "protocolEndpoints.mqtt5WebSocket.url"]),
    pickServiceByScheme(/^wss?:\/\//i),
  ], origin);
  const amqpUrl = firstEndpoint([
    ...read(["amqpUrl", "amqpTlsUrl", "amqpsUrl", "endpointUrls.amqp", "endpointUrls.amqp10", "endpoints.amqpUrl", "endpoints.amqpTlsUrl", "protocolEndpoints.amqp.url"]),
    pickServiceByScheme(/^amqps?:\/\//i),
  ], origin);
  return { consoleUrl, mqttUrl, mqttWebSocketUrl, amqpUrl };
}

function safeAdminUrl(raw: unknown): string {
  const value = String(raw || "").trim();
  if (!value || !value.startsWith("/") || value.startsWith("//")) return "";
  if (value.includes("\\") || /[\r\n]/.test(value)) return "";
  return value;
}

export function serviceAdminAllowed(app: any, serviceId: string): boolean {
  const id = String(serviceId || "");
  if (!id) return false;
  const access = (app?.sharedAccess || []).find((a: any) => a?.serviceId === id);
  if (access && Object.prototype.hasOwnProperty.call(access, "canAdmin")) return access.canAdmin === true;
  if (id === "broker") return app?.me?.brokerAdmin === true;
  if (id === "chat") return app?.me?.chatAdmin === true;
  return false;
}

export function serviceAdminTarget(app: any, serviceId: string): { kind: "link" | "none"; href?: string; label: string } {
  const id = String(serviceId || "");
  const label = id === "broker" ? "Administration Artemis" : id === "chat" ? "Administration Snikket" : "Administration";
  if (!serviceAdminAllowed(app, id)) return { kind: "none", label };
  const access = (app?.sharedAccess || []).find((a: any) => a?.serviceId === id);
  const explicit = safeAdminUrl(access?.adminUrl);
  if (explicit) return { kind: "link", href: explicit, label };
  const tenant = app?.tenant?.name;
  if (!tenant) return { kind: "none", label };
  if (id === "broker") return { kind: "link", href: brokerSSOHref(tenant), label };
  if (id === "chat") {
    return { kind: "link", href: `/api/v1/tenants/${encodeURIComponent(tenant)}/shared-services/chat/admin`, label };
  }
  return { kind: "none", label };
}

export function serviceAccessTarget(service: any, app: any, resource?: any): { kind: "link" | "route" | "none"; href?: string; route?: string; label: string } {
  const id = String(service?.id || "");
  const publicName = SHARED_SERVICE_SHORT_LABELS[id] || service?.name || id;
  const unavailable = { kind: "none" as const, label: `${publicName} indisponible` };
  const available = serviceAccessLabel(id);
  if (id === "vpn") return { kind: "route", route: "/vpn", label: available };
  if (id === "meet") return { kind: "route", route: "/platform/services?service=meet", label: available };
  if (id === "chat" && app?.tenant?.name) {
    return {
      kind: "link",
      href: `/api/v1/tenants/${encodeURIComponent(app.tenant.name)}/shared-services/chat/sso`,
      label: available,
    };
  }
  if (id === "gotify" || id === "ntfy") {
    const ssoUrl = app?.notifySelf?.[id]?.me?.ssoUrl;
    if (ssoUrl) return { kind: "link", href: String(ssoUrl), label: available };
    if (id === "ntfy" && app?.tenant?.name) {
      return { kind: "link", href: `/api/v1/tenants/${encodeURIComponent(app.tenant.name)}/shared-services/ntfy/sso`, label: available };
    }
    const endpoint = String(service?.endpoints?.[0] || "").replace(/\/$/, "");
    if (id === "gotify" && isResolvedEndpoint(endpoint)) {
      return { kind: "link", href: `${endpoint}/auth/oidc/login?name=${encodeURIComponent("MiniCloud")}`, label: available };
    }
    return unavailable;
  }
  if (id === "broker" && app?.tenant?.name) {
    return { kind: "link", href: brokerSSOHref(app.tenant.name), label: available };
  }
  if ((id === "drive" || id === "git") && app?.tenant?.name) {
    return {
      kind: "link",
      href: `/api/v1/tenants/${encodeURIComponent(app.tenant.name)}/shared-services/${id}/sso`,
      label: available,
    };
  }
  if (id === "dbstudio") {
    const href = app?.dbstudio?.effectiveUrl || (isResolvedEndpoint(service?.endpoints?.[0]) ? service.endpoints[0] : "");
    if (href) return { kind: "link", href: String(href), label: available };
    return unavailable;
  }
  if (id === "drive") {
    const direct = resource && ["storage", "drive"].includes(String(resource.type || "").toLowerCase())
      ? resourceEndpoint(resource)
      : "";
    const endpoint = direct || (isResolvedEndpoint(service?.endpoints?.[0]) ? String(service.endpoints[0]).replace(/\/$/, "") : "");
    if (endpoint) return { kind: "link", href: endpoint, label: available };
    return unavailable;
  }
  const endpoint = String(service?.endpoints?.[0] || "");
  if (isResolvedEndpoint(endpoint)) return { kind: "link", href: endpoint, label: available };
  return unavailable;
}

export const MEET_MEETINGS_SECTION_ID = "meet-meetings";
export const BROKER_SERVICE_SECTION_ID = "broker-service";

const SERVICE_SECTION_BY_ROUTE: Record<string, string> = {
  "/platform/services?service=meet": MEET_MEETINGS_SECTION_ID,
  "/platform/services?service=broker": BROKER_SERVICE_SECTION_ID,
};

export function normalizeRoutePath(raw: unknown): string {
  let value = String(raw ?? "").trim();
  if (!value) return "";
  if (/^https?:\/\//i.test(value)) {
    try {
      const parsed = new URL(value);
      value = `${parsed.pathname}${parsed.search}`;
    } catch { /* keep the raw value */ }
  }
  const hashIndex = value.indexOf("#");
  if (hashIndex >= 0) value = value.slice(0, hashIndex);
  const queryIndex = value.indexOf("?");
  const pathname = (queryIndex >= 0 ? value.slice(0, queryIndex) : value).replace(/\/+$/, "") || "/";
  const search = queryIndex >= 0 ? value.slice(queryIndex) : "";
  return `${pathname}${search}`;
}

export function serviceSectionIdForRoute(route: unknown): string {
  return SERVICE_SECTION_BY_ROUTE[normalizeRoutePath(route)] || "";
}

type ServiceNavigationEnv = {
  document?: any;
  schedule?: (fn: () => void, attempt?: number) => void;
  currentPath?: () => string;
  matchMedia?: (query: string) => any;
  maxRevealAttempts?: number;
};

const DEFAULT_MAX_REVEAL_ATTEMPTS = 120;
let revealSequence = 0;

function resolveDocument(env: ServiceNavigationEnv): any {
  return env.document !== undefined ? env.document : (typeof document !== "undefined" ? document : null);
}

function resolveMatchMedia(env: ServiceNavigationEnv, doc: any): ((query: string) => any) | null {
  if (typeof env.matchMedia === "function") return env.matchMedia;
  const viewMatchMedia = doc?.defaultView?.matchMedia;
  if (typeof viewMatchMedia === "function") return (query: string) => viewMatchMedia.call(doc.defaultView, query);
  if (typeof window !== "undefined" && typeof window.matchMedia === "function") return (query: string) => window.matchMedia(query);
  if (typeof globalThis !== "undefined" && typeof (globalThis as any).matchMedia === "function") return (globalThis as any).matchMedia.bind(globalThis);
  return null;
}

export function prefersReducedMotion(matchMedia?: ((query: string) => any) | null): boolean {
  if (typeof matchMedia !== "function") return false;
  try { return !!matchMedia("(prefers-reduced-motion: reduce)")?.matches; }
  catch { return false; }
}

export function revealServiceSection(
  route: unknown,
  doc: any = typeof document !== "undefined" ? document : null,
  env: Pick<ServiceNavigationEnv, "matchMedia"> = {},
): boolean {
  const id = serviceSectionIdForRoute(route);
  if (!id || !doc || typeof doc.getElementById !== "function") return false;
  const element = doc.getElementById(id);
  if (!element) return false;
  if (typeof element.scrollIntoView === "function") {
    const reducedMotion = prefersReducedMotion(resolveMatchMedia(env, doc));
    element.scrollIntoView({ behavior: reducedMotion ? "auto" : "smooth", block: "start" });
  }
  if (typeof element.focus === "function") {
    try { element.focus({ preventScroll: true }); }
    catch { element.focus(); }
  }
  return true;
}

function defaultSchedule(fn: () => void, attempt = 0) {
  if (attempt === 0 && typeof requestAnimationFrame === "function") {
    requestAnimationFrame(fn);
    return;
  }
  if (typeof setTimeout === "function") {
    setTimeout(fn, attempt === 0 ? 0 : 50);
    return;
  }
  fn();
}

function revealAttemptsLimit(env: ServiceNavigationEnv): number {
  const configured = Number(env.maxRevealAttempts);
  if (Number.isFinite(configured) && configured > 0) return Math.max(1, Math.trunc(configured));
  return DEFAULT_MAX_REVEAL_ATTEMPTS;
}

function tryRevealServiceSection(
  route: string,
  env: ServiceNavigationEnv,
  requestId: number,
  attempt: number,
): boolean {
  if (requestId !== revealSequence) return false;
  const doc = resolveDocument(env);
  if (revealServiceSection(route, doc, env)) return true;
  if (!serviceSectionIdForRoute(route)) return false;
  if (attempt + 1 >= revealAttemptsLimit(env)) return false;
  const schedule = env.schedule || defaultSchedule;
  schedule(() => { tryRevealServiceSection(route, env, requestId, attempt + 1); }, attempt + 1);
  return false;
}

export function navigateServiceTarget(
  actions: any,
  target: any,
  currentPath?: string,
  env: ServiceNavigationEnv = {},
): "navigated" | "focused" | "none" {
  if (!target || target.kind !== "route" || !target.route) return "none";
  const route = normalizeRoutePath(target.route);
  const requestId = ++revealSequence;
  const rawCurrent = currentPath !== undefined && currentPath !== null
    ? currentPath
    : (env.currentPath ? env.currentPath() : (typeof window !== "undefined" ? window.location.pathname + window.location.search : ""));
  const sameRoute = normalizeRoutePath(rawCurrent) === route;
  if (sameRoute) {
    tryRevealServiceSection(route, env, requestId, 0);
    return "focused";
  }
  actions?.navigate?.(route);
  if (serviceSectionIdForRoute(route)) {
    const schedule = env.schedule || defaultSchedule;
    schedule(() => { tryRevealServiceSection(route, env, requestId, 0); }, 0);
  }
  return "navigated";
}
