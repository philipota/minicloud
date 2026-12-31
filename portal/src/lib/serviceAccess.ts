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
