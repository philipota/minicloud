export const SHARED_SERVICE_ORDER = ["chat", "meet", "drive", "vpn", "git", "gotify", "ntfy", "dbstudio"];

export const SHARED_SERVICE_SHORT_LABELS: Record<string, string> = {
  chat: "Chat",
  meet: "Meet",
  drive: "Drive",
  vpn: "VPN",
  git: "Git",
  gotify: "Gotify",
  ntfy: "ntfy",
  dbstudio: "DB Studio",
};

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

export function serviceAccessTarget(service: any, app: any): { kind: "link" | "route" | "none"; href?: string; route?: string; label: string } {
  const id = String(service?.id || "");
  const short = SHARED_SERVICE_SHORT_LABELS[id] || service?.name || id;
  if (id === "vpn") return { kind: "route", route: "/vpn", label: "Ouvrir VPN" };
  if (id === "gotify" || id === "ntfy") {
    const ssoUrl = app?.notifySelf?.[id]?.me?.ssoUrl;
    if (ssoUrl) return { kind: "link", href: String(ssoUrl), label: `SSO ${short}` };
    if (id === "ntfy" && app?.tenant?.name) {
      return { kind: "link", href: `/api/v1/tenants/${encodeURIComponent(app.tenant.name)}/shared-services/ntfy/sso`, label: "SSO ntfy" };
    }
    const endpoint = String(service?.endpoints?.[0] || "").replace(/\/$/, "");
    if (id === "gotify" && endpoint) return { kind: "link", href: `${endpoint}/auth/oidc/login`, label: "SSO Gotify" };
    return { kind: "none", label: "SSO indisponible" };
  }
  if (id === "dbstudio") {
    const href = app?.dbstudio?.effectiveUrl || service?.endpoints?.[0];
    if (href) return { kind: "link", href: String(href), label: "Ouvrir DB Studio" };
    return { kind: "none", label: "DB Studio indisponible" };
  }
  const endpoint = String(service?.endpoints?.[0] || "");
  if (endpoint && !endpoint.startsWith("minicloud://")) return { kind: "link", href: endpoint, label: `Ouvrir ${short}` };
  return { kind: "none", label: "Endpoint indisponible" };
}
