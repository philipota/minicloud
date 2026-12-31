export const SHARED_SERVICE_ORDER = ["chat", "meet", "drive", "vpn", "git", "gotify", "ntfy", "dbstudio"];

// Meet moderator links are issued by the server in URL-fragment form (`#jwt=`)
// and never carry the JWT in the query string, so no service-access target may
// synthesize a query-string JWT URL.

export const SHARED_SERVICE_SHORT_LABELS: Record<string, string> = {
  chat: "MiniCloud Chat",
  meet: "MiniCloud Meet",
  drive: "MiniCloud Drive",
  vpn: "MiniCloud VPN",
  git: "MiniCloud Git",
  gotify: "Gotify",
  ntfy: "ntfy",
  dbstudio: "MiniCloud Database Studio",
};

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
  if ((provider === "storage" && type === "drive") || type === "drive" || name === "files" || name === "eurooffice" || tagService === "drive" || tagService === "eurooffice") return "drive";
  if (name === "ntfy" || tagService === "ntfy") return "ntfy";
  if (name === "gotify" || tagService === "gotify") return "gotify";
  if (type === "git" || name === "git" || name === "forgejo" || tagService === "git") return "git";
  if (name === "chat" || tagService === "chat") return "chat";
  if (name === "meet" || tagService === "meet") return "meet";
  if (name === "vpn" || tagService === "vpn") return "vpn";
  if (name === "dbstudio" || tagService === "dbstudio") return "dbstudio";
  return "";
}

export function serviceAccessAllowed(access: any): boolean {
  return !!(access && (access.canUse || access.canCreate || access.canConnect || access.canManageOwn));
}

export function serviceAccessTarget(service: any, app: any, resource?: any): { kind: "link" | "route" | "none"; href?: string; route?: string; label: string } {
  const id = String(service?.id || "");
  const short = SHARED_SERVICE_SHORT_LABELS[id] || service?.name || id;
  if (id === "vpn") return { kind: "route", route: "/vpn", label: "Ouvrir MiniCloud VPN" };
  if (id === "chat" && app?.tenant?.name) {
    return {
      kind: "link",
      href: `/api/v1/tenants/${encodeURIComponent(app.tenant.name)}/shared-services/chat/sso`,
      label: "Ouvrir MiniCloud Chat (SSO)",
    };
  }
  if (id === "gotify" || id === "ntfy") {
    const ssoUrl = app?.notifySelf?.[id]?.me?.ssoUrl;
    if (ssoUrl) return { kind: "link", href: String(ssoUrl), label: `SSO ${short}` };
    if (id === "ntfy" && app?.tenant?.name) {
      return { kind: "link", href: `/api/v1/tenants/${encodeURIComponent(app.tenant.name)}/shared-services/ntfy/sso`, label: "SSO ntfy" };
    }
    const endpoint = String(service?.endpoints?.[0] || "").replace(/\/$/, "");
    if (id === "gotify" && isResolvedEndpoint(endpoint)) {
      return { kind: "link", href: `${endpoint}/auth/oidc/login?name=${encodeURIComponent("MiniCloud")}`, label: "SSO Gotify" };
    }
    return { kind: "none", label: "SSO indisponible" };
  }
  if (id === "dbstudio") {
    const href = app?.dbstudio?.effectiveUrl || (isResolvedEndpoint(service?.endpoints?.[0]) ? service.endpoints[0] : "");
    if (href) return { kind: "link", href: String(href), label: "Ouvrir MiniCloud Database Studio" };
    return { kind: "none", label: "MiniCloud Database Studio indisponible" };
  }
  if (id === "drive") {
    const direct = resource && ["storage", "drive"].includes(String(resource.type || "").toLowerCase())
      ? resourceEndpoint(resource)
      : "";
    const endpoint = direct || (isResolvedEndpoint(service?.endpoints?.[0]) ? String(service.endpoints[0]).replace(/\/$/, "") : "");
    if (endpoint) return { kind: "link", href: endpoint, label: `Ouvrir ${short}` };
    return { kind: "none", label: "MiniCloud Drive indisponible" };
  }
  const endpoint = String(service?.endpoints?.[0] || "");
  if (isResolvedEndpoint(endpoint)) return { kind: "link", href: endpoint, label: `Ouvrir ${short}` };
  return { kind: "none", label: "Endpoint indisponible" };
}
