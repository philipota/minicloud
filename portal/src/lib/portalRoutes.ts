export type RouteName =
  | "overview"
  | "resources"
  | "resourceCreate"
  | "resource"
  | "architecture"
  | "subscriptions"
  | "projects"
  | "project"
  | "identityUsers"
  | "identityGroups"
  | "identityApplications"
  | "identityApplication"
  | "identityRoles"
  | "identityManagedIdentities"
  | "vault"
  | "vpn"
  | "platformServices"
  | "platformMessagingDNS"
  | "platformSettings"
  | "platformActivity"
  | "account";

export type Route = {
  name: RouteName;
  uid?: string;
  clientId?: string;
  project?: string;
  select?: string;
  mode?: "logical" | "cloud";
  q?: string;
  type?: string;
  service?: string;
  tab?: string;
  vault?: string;
};

function safeDecode(value: string): string {
  try { return decodeURIComponent(value); } catch { return value; }
}

export function parseLocation(pathname: string, search = ""): Route {
  const path = pathname.replace(/\/+$/, "") || "/";
  const params = new URLSearchParams(search);
  if (path === "/") return { name: "overview" };
  if (path === "/resources") return { name: "resources", q: params.get("q") || "", type: params.get("type") || "" };
  if (path === "/resources/new") return { name: "resourceCreate" };
  if (path === "/resources/architecture") return { name: "architecture", select: params.get("select") || "", mode: params.get("view") === "cloud" ? "cloud" : "logical" };
  if (path.startsWith("/resources/")) return { name: "resource", uid: safeDecode(path.slice("/resources/".length).split("/")[0] || ""), tab: params.get("tab") || "" };
  if (path === "/organization/subscriptions") return { name: "subscriptions" };
  if (path === "/organization/projects") return { name: "projects" };
  if (path.startsWith("/organization/projects/")) return { name: "project", project: safeDecode(path.slice("/organization/projects/".length).split("/")[0] || "") };
  if (path === "/identity/users") return { name: "identityUsers" };
  if (path === "/identity/groups") return { name: "identityGroups" };
  if (path === "/identity/applications") return { name: "identityApplications" };
  if (path.startsWith("/identity/applications/")) return { name: "identityApplication", clientId: safeDecode(path.slice("/identity/applications/".length).split("/")[0] || "") };
  if (path === "/identity/roles") return { name: "identityRoles" };
  if (path === "/identity/managed-identities") return { name: "identityManagedIdentities" };
  if (path === "/vault" || path === "/vault/sets") return { name: "vault", vault: params.get("vault") || params.get("uid") || "", tab: params.get("tab") || "" };
  if (path.startsWith("/vault/")) return { name: "vault", vault: safeDecode(path.slice("/vault/".length).split("/")[0] || ""), tab: params.get("tab") || "" };
  if (path === "/vpn" || path === "/platform/vpn") return { name: "vpn" };
  if (path === "/platform/services") return { name: "platformServices", service: params.get("service") || "" };
  if (path.startsWith("/platform/services/")) return { name: "platformServices", service: safeDecode(path.slice("/platform/services/".length).split("/")[0] || "") };
  if (path === "/platform/messaging-dns") return { name: "platformMessagingDNS", tab: params.get("tab") || "" };
  if (path === "/platform/settings") return { name: "platformSettings" };
  if (path === "/platform/activity") return { name: "platformActivity", tab: params.get("tab") || "" };
  if (path === "/account") return { name: "account" };
  return { name: "overview" };
}

export function routeToPath(route: Route): string {
  const params = new URLSearchParams();
  switch (route.name) {
    case "overview": return "/";
    case "resources":
      if (route.q) params.set("q", route.q);
      if (route.type) params.set("type", route.type);
      return params.toString() ? `/resources?${params.toString()}` : "/resources";
    case "resourceCreate": return "/resources/new";
    case "resource":
      if (route.tab) params.set("tab", route.tab);
      return `/resources/${encodeURIComponent(route.uid || "")}${params.toString() ? `?${params.toString()}` : ""}`;
    case "architecture":
      if (route.mode === "cloud") params.set("view", "cloud");
      if (route.select) params.set("select", route.select);
      return params.toString() ? `/resources/architecture?${params.toString()}` : "/resources/architecture";
    case "subscriptions": return "/organization/subscriptions";
    case "projects": return "/organization/projects";
    case "project": return `/organization/projects/${encodeURIComponent(route.project || "")}`;
    case "identityUsers": return "/identity/users";
    case "identityGroups": return "/identity/groups";
    case "identityApplications": return "/identity/applications";
    case "identityApplication": return `/identity/applications/${encodeURIComponent(route.clientId || "")}`;
    case "identityRoles": return "/identity/roles";
    case "identityManagedIdentities": return "/identity/managed-identities";
    case "vault":
      if (route.vault) {
        if (route.tab) params.set("tab", route.tab);
        const query = params.toString();
        return `/vault/${encodeURIComponent(route.vault)}${query ? `?${query}` : ""}`;
      }
      return "/vault";
    case "vpn": return "/vpn";
    case "platformServices":
      if (route.service) params.set("service", route.service);
      return params.toString() ? `/platform/services?${params.toString()}` : "/platform/services";
    case "platformMessagingDNS":
      if (route.tab) params.set("tab", route.tab);
      return params.toString() ? `/platform/messaging-dns?${params.toString()}` : "/platform/messaging-dns";
    case "platformSettings": return "/platform/settings";
    case "platformActivity":
      if (route.tab) params.set("tab", route.tab);
      return params.toString() ? `/platform/activity?${params.toString()}` : "/platform/activity";
    case "account": return "/account";
  }
}

export type ResolvedLocation = {
  route: Route;
  redirect: string | null;
  path: string;
  search: string;
};

// resolveLocation is the single entry point used both for the initial page
// bootstrap and for in-app/popstate navigation. It applies legacy redirects
// before parsing so direct navigation and reloads land on the real route.
export function resolveLocation(pathname: string, search = ""): ResolvedLocation {
  const rawSearch = search ? (search.startsWith("?") ? search : `?${search}`) : "";
  const redirect = legacyRedirect(pathname, rawSearch);
  const target = redirect || `${pathname}${rawSearch}`;
  const qIndex = target.indexOf("?");
  const path = qIndex >= 0 ? target.slice(0, qIndex) : target;
  const resolvedSearch = qIndex >= 0 ? target.slice(qIndex) : "";
  return {
    route: parseLocation(path, resolvedSearch),
    redirect,
    path: path.replace(/\/+$/, "") || "/",
    search: resolvedSearch,
  };
}

export function legacyRedirect(pathname: string, search = ""): string | null {
  const path = pathname.replace(/\/+$/, "") || "/";
  const query = search ? (search.startsWith("?") ? search : `?${search}`) : "";
  const map: Record<string, string> = {
    "/architecture": "/resources/architecture",
    "/projects": "/organization/projects",
    "/catalog": "/resources/new",
    "/platform": "/platform/services",
    "/platform/vpn": "/vpn",
    "/settings": "/platform/settings",
    "/identity": "/identity/users",
    "/activity": "/platform/activity",
  };
  if (map[path]) return map[path] + query;
  if (path.startsWith("/types/")) return "/resources" + query;
  return null;
}

export function sectionForRoute(name: RouteName): string {
  switch (name) {
    case "overview": return "overview";
    case "resources":
    case "resourceCreate":
    case "resource":
    case "architecture": return "resources";
    case "subscriptions":
    case "projects":
    case "project": return "organization";
    case "identityUsers":
    case "identityGroups":
    case "identityApplications":
    case "identityApplication":
    case "identityRoles":
    case "identityManagedIdentities": return "identity";
    case "vault": return "vault";
    case "vpn": return "vpn";
    case "platformMessagingDNS": return "platform";
    case "account": return "account";
    default: return "platform";
  }
}

export function routeTitle(name: RouteName): string {
  const titles: Record<RouteName, string> = {
    overview: "Accueil",
    resources: "Ressources",
    resourceCreate: "Créer une ressource",
    resource: "Ressource",
    architecture: "Architecture",
    subscriptions: "Souscriptions",
    projects: "Projets",
    project: "Projet",
    identityUsers: "Utilisateurs",
    identityGroups: "Groupes",
    identityApplications: "Applications",
    identityApplication: "Application",
    identityRoles: "Rôles & attributions",
    identityManagedIdentities: "Identités managées",
    vault: "Coffres & clés",
    vpn: "VPN",
    platformServices: "Services MiniCloud",
    platformMessagingDNS: "Messagerie & DNS",
    platformSettings: "Réglages",
    platformActivity: "Activité",
    account: "Mon compte",
  };
  return titles[name] || "MiniCloud";
}
