<script lang="ts">
  import { onMount } from "svelte";
  import { pushState, replaceState } from "$app/navigation";
  import Architecture from "./Architecture.svelte";

  type View = "overview" | "architecture" | "resources" | "type" | "resource" | "shell" | "catalog" | "platform" | "settings" | "identity" | "activity";
  let bearer = $state("");
  let csrf = $state("");
  let loginNote = $state("");
  let clientId = $state("");
  let clientSecret = $state("");
  let loginError = $state("");
  let loading = $state(true);
  let busy = $state(false);
  let error = $state("");
  let notice = $state("");
  let view = $state<View>("overview");
  let me = $state<any>(null);
  let tenant = $state<any>(null);
  let subscriptions = $state<any[]>([]);
  let subscription = $state<any>(null);
  let platformServices = $state<any[]>([]);
  let newSubscription = $state("");
  let projects = $state<any[]>([]);
  let project = $state("");
  let groups = $state<any[]>([]);
  let group = $state("");
  let allGroups = $state<any[]>([]);
  let resources = $state<any[]>([]);
  let tenantResources = $state<any[]>([]);
  let resourceResults = $state<any[]>([]);
  let resourceQuery = $state("");
  let globalQuery = $state("");
  let resourcesLoading = $state(false);
  let architecture = $state<any>(null);
  let architectureLoading = $state(false);
  let architectureSelectedId = $state("");
  let architectureMode = $state<"logical" | "cloud">("logical");
  let typeResources = $state<any[]>([]);
  let typeQuery = $state("");
  let selectedTypeKey = $state("");
  let typeLoading = $state(false);
  let selectedResource = $state<any>(null);
  let selectedResourceUid = $state("");
  let resourceActivity = $state<any>({ operations: [], audit: [] });
  let resourceTab = $state("overview");
  let resourceLoading = $state(false);
  let activityLoading = $state(false);
  let catalog = $state<any[]>([]);
  let settings = $state<Record<string, any>>({});
  let section = $state("identity");
  let sectionDoc = $state<any>(null);
  let sectionText = $state("{}");
  let servicePrincipals = $state<any[]>([]);
  let localUsers = $state<any[]>([]);
  let applications = $state<any[]>([]);
  let newLocalUser = $state({ name: "", email: "", password: "" });
  let newApplication = $state({ name: "", public: true, redirectUris: "", scopes: "openid profile email groups offline_access api://minicloud/resources.read" });
  let createdApplication = $state<any>(null);
  let principalGroups = $state<any[]>([]);
  let newGroupName = $state("");
  let newRoleName = $state("");
  let newRolePerms = $state("resources/read");
  let assignments = $state<any[]>([]);
  let roles = $state<any[]>([]);
  let operations = $state<any[]>([]);
  let audit = $state<any[]>([]);
  let newProject = $state("");
  let newGroup = $state("");
  let newSP = $state("");
  let createdSecret = $state<any>(null);
  let identityNotice = $state<any>(null);
  let newAssign = $state({ principalUid: "", role: "reader", scopeType: "tenant", scopeUid: "" });
  let resForm = $state({ provider: "sql", type: "postgresql", name: "", plan: "small", spec: '{"storageGb":10}' });
  let reveal = $state<Record<string, string>>({});
  let rotateDrafts = $state<Record<string, string>>({});
  let secretDraft = $state({ name: "", value: "" });
  let dnsDraft = $state({ name: "", type: "A", value: "" });
  let notifyDraft = $state({ title: "", channel: "", message: "" });
  let searchTimer: ReturnType<typeof setTimeout> | undefined;
  let typeSearchTimer: ReturnType<typeof setTimeout> | undefined;
  let resourceSeq = 0;
  let typeSeq = 0;
  let detailSeq = 0;

  const selectedType = $derived(catalog.find((rt) => rt.provider === resForm.provider && rt.kind === resForm.type));
  const selectedPlans = $derived(selectedType?.plans ?? []);
  const selectedTypeMeta = $derived(catalog.find((rt) => `${rt.provider}/${rt.kind}` === selectedTypeKey));
  const selectedTypeParts = $derived.by(() => {
    const idx = selectedTypeKey.indexOf("/");
    return idx < 0
      ? { provider: selectedTypeKey, kind: "" }
      : { provider: selectedTypeKey.slice(0, idx), kind: selectedTypeKey.slice(idx + 1) };
  });
  const typeIndex = $derived.by(() => {
    const map = new Map<string, any>();
    for (const rt of catalog) {
      const key = `${rt.provider}/${rt.kind}`;
      map.set(key, { ...rt, key, total: 0, healthy: 0, degraded: 0 });
    }
    for (const r of tenantResources) {
      const key = `${r.provider}/${r.type}`;
      if (!map.has(key)) {
        map.set(key, { key, provider: r.provider, kind: r.type, service: r.provider, serviceVersion: "2026.1", name: `${r.provider} / ${r.type}`, description: "", capabilities: [], plans: [], versions: [], actions: [], total: 0, healthy: 0, degraded: 0 });
      }
      const entry = map.get(key);
      entry.total += 1;
      if (String(r.status?.health || "").toLowerCase() === "healthy") entry.healthy += 1;
      else entry.degraded += 1;
    }
    return [...map.values()].sort((a, b) => (b.total - a.total) || String(a.name).localeCompare(String(b.name), "fr"));
  });
  const selectedTypeEntry = $derived(typeIndex.find((t: any) => t.key === selectedTypeKey));
  const activeResource = $derived(selectedResource);
  const projectMatches = $derived.by(() => {
    const q = resourceQuery.trim().toLowerCase();
    if (!q) return [];
    return projects.filter((p) => [p.name, p.uid].some((v) => String(v || "").toLowerCase().includes(q)));
  });
  const groupMatches = $derived.by(() => {
    const q = resourceQuery.trim().toLowerCase();
    if (!q) return [];
    return allGroups.filter((g) => [g.name, g.uid, g.project].some((v) => String(v || "").toLowerCase().includes(q)));
  });

  function pageTitle() {
    switch (view) {
      case "overview": return "Vue d'ensemble";
      case "architecture": return "Architecture";
      case "resources": return "Explorateur de ressources";
      case "type": return "Ressources par type";
      case "resource": return "Détail du composant";
      case "shell": return "Projets & groupes";
      case "catalog": return "Marketplace";
      case "platform": return "Services MiniCloud";
      case "settings": return "Réglages de la plateforme";
      case "identity": return "Identité & accès";
      case "activity": return "Activité & opérations";
    }
  }

  function secretRevealKey(r: any, secret: string) {
    return `${r.uid}:${secret}`;
  }
  function typeCount(provider: string, kind: string) {
    return typeIndex.find((t: any) => t.key === `${provider}/${kind}`)?.total ?? 0;
  }
  function typeName(r: any) {
    const kind = r.type ?? r.kind;
    return catalog.find((rt) => rt.provider === r.provider && rt.kind === kind)?.name || `${r.provider}/${kind}`;
  }
  function serviceLabelFor(r: any) {
    const kind = r.type ?? r.kind;
    const rt = catalog.find((item) => item.provider === r.provider && item.kind === kind);
    if (!rt) return `${r.provider}/${kind}`;
    return `${rt.service || rt.provider} · v${rt.serviceVersion || "2026.1"}`;
  }
  function resourceActions(r: any) {
    return catalog.find((rt) => rt.provider === r.provider && rt.kind === r.type)?.actions || [];
  }
  function provClass(r: any) {
    const state = String(r?.status?.provisioningState || "").toLowerCase();
    return state === "succeeded" ? "ok" : state === "failed" ? "danger" : "warn";
  }
  function healthClass(r: any) {
    const health = String(r?.status?.health || "").toLowerCase();
    return health === "healthy" ? "ok" : health === "degraded" ? "warn" : "";
  }
  function fmtDate(value: any) {
    if (!value) return "—";
    const d = new Date(value);
    if (Number.isNaN(d.getTime())) return String(value);
    return new Intl.DateTimeFormat("fr-FR", { dateStyle: "medium", timeStyle: "short" }).format(d);
  }
  function isResourcesSection() {
    return view === "resources" || view === "type" || view === "resource";
  }

  async function api(path: string, init: RequestInit = {}) {
    const headers = new Headers(init.headers || {});
    if (bearer) headers.set("Authorization", `Bearer ${bearer}`);
    const method = (init.method || "GET").toUpperCase();
    if (csrf && method !== "GET" && method !== "HEAD") headers.set("X-CSRF-Token", csrf);
    if (init.body && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
    const response = await fetch(path, { ...init, headers });
    if (response.status === 401) { logout(); throw new Error("Session expirée"); }
    const text = await response.text();
    let data: any = null;
    if (text) { try { data = JSON.parse(text); } catch { data = text; } }
    if (!response.ok) throw new Error(data?.error?.message || `Erreur HTTP ${response.status}`);
    return data;
  }

  async function login() {
    loginError = ""; busy = true;
    try {
      const response = await fetch("/api/v1/auth/token", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ clientId, clientSecret }) });
      const data = await response.json();
      if (!response.ok) throw new Error(data?.error?.message || "Identifiants invalides");
      bearer = data.access_token || data.token;
      sessionStorage.setItem("minicloud_token", bearer);
      clientSecret = "";
      await refreshAll();
    } catch (e: any) { loginError = e.message || String(e); }
    finally { busy = false; }
  }

  async function logout() {
    if (!bearer && csrf) {
      try { await fetch("/auth/logout", { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ csrf }).toString() }); } catch { /* ignore */ }
    }
    bearer = ""; csrf = ""; me = null; sessionStorage.removeItem("minicloud_token"); view = "overview";
  }

  async function refreshAll() {
    loading = true; error = "";
    try {
      const meHeaders: Record<string, string> = {};
      if (bearer) meHeaders.Authorization = `Bearer ${bearer}`;
      const meResponse = await fetch("/api/v1/me", { headers: meHeaders });
      if (!meResponse.ok) { if (bearer) { bearer = ""; sessionStorage.removeItem("minicloud_token"); } throw new Error("authentification requise"); }
      me = await meResponse.json();
      csrf = me.csrfToken || "";
      const tenants = await api("/api/v1/tenants");
      tenant = (tenants.items || []).find((t: any) => t.uid === me.tenantUid) || tenants.items?.[0] || null;
      if (!tenant) throw new Error("Aucun tenant disponible");
      subscriptions = (await api(`/api/v1/tenants/${tenant.name}/subscriptions`)).items || [];
      if (!subscription || !subscriptions.some((sub: any) => sub.uid === subscription.uid)) {
        subscription = subscriptions.find((sub: any) => sub.name === "default") || subscriptions[0] || null;
      }
      platformServices = (await api("/api/v1/platform/services")).items || [];
      if (subscription) {
        projects = (await api(`/api/v1/tenants/${tenant.name}/subscriptions/${encodeURIComponent(subscription.uid)}/projects`)).items || [];
      } else {
        projects = [];
      }
      catalog = (await api("/api/v1/catalog")).items || [];
      if (catalog.length && !catalog.some((rt: any) => rt.provider === resForm.provider && rt.kind === resForm.type)) {
        resForm.provider = catalog[0].provider;
        resForm.type = catalog[0].kind;
        resForm.plan = catalog[0].plans?.[0]?.name || "small";
      }
      settings = (await api("/api/v1/settings")).sections || {};
      roles = (await api("/api/v1/roles")).items || [];
      servicePrincipals = (await api(`/api/v1/tenants/${tenant.name}/servicePrincipals`)).items || [];
      localUsers = (await api(`/api/v1/tenants/${tenant.name}/directory/users`)).items || [];
      applications = (await api(`/api/v1/tenants/${tenant.name}/applications`)).items || [];
      principalGroups = (await api(`/api/v1/tenants/${tenant.name}/groups`)).items || [];
      assignments = (await api(`/api/v1/tenants/${tenant.name}/roleAssignments`)).items || [];
      if (!project && projects.length) project = projects[0].name;
      await loadProject();
      await Promise.all([loadAllGroups(), loadTenantResources()]);
      newAssign.scopeUid = tenant.uid;
      await applyLocation();
    } catch (e: any) { error = e.message || String(e); }
    finally { loading = false; }
  }

  async function loadProject() {
    if (!tenant || !project) { groups = []; resources = []; return; }
    groups = (await api(`/api/v1/tenants/${tenant.name}/projects/${project}/resourceGroups`)).items || [];
    if (!group && groups.length) group = groups[0].name;
    if (group && !groups.some((g) => g.name === group)) group = groups[0]?.name || "";
    await loadGroup();
    operations = (await api(`/api/v1/tenants/${tenant.name}/projects/${project}/operations`)).items || [];
    audit = (await api(`/api/v1/tenants/${tenant.name}/projects/${project}/audit`)).items || [];
  }

  async function loadGroup() {
    if (!tenant || !project || !group) { resources = []; return; }
    resources = (await api(`/api/v1/tenants/${tenant.name}/projects/${project}/resourceGroups/${group}/resources`)).items || [];
  }

  async function loadAllGroups() {
    if (!tenant || !projects.length) { allGroups = []; return; }
    const lists = await Promise.all(projects.map(async (p: any) => {
      try {
        const out = await api(`/api/v1/tenants/${tenant.name}/projects/${p.name}/resourceGroups`);
        return (out.items || []).map((g: any) => ({ ...g, project: p.name, projectUid: p.uid }));
      } catch { return []; }
    }));
    allGroups = lists.flat();
  }

  async function loadTenantResources() {
    if (!tenant) { tenantResources = []; resourceResults = []; return; }
    try {
      const params = new URLSearchParams();
      if (subscription) params.set("subscription", subscription.uid);
      const qs = params.toString();
      const out = await api(`/api/v1/tenants/${tenant.name}/resources${qs ? "?" + qs : ""}`);
      tenantResources = out.items || [];
      if (!resourceQuery.trim()) resourceResults = tenantResources;
    } catch (e: any) { error = e.message || String(e); }
  }

  async function loadResourceSearch(q = resourceQuery) {
    if (!tenant) { resourceResults = []; return; }
    const trimmed = q.trim();
    if (!trimmed) {
      resourceSeq += 1;
      resourcesLoading = false;
      resourceResults = tenantResources;
      return;
    }
    const seq = ++resourceSeq;
    resourcesLoading = true;
    try {
      const params = new URLSearchParams({ q: trimmed });
      if (subscription) params.set("subscription", subscription.uid);
      const out = await api(`/api/v1/tenants/${tenant.name}/resources?${params.toString()}`);
      if (seq === resourceSeq) resourceResults = out.items || [];
    } catch (e: any) {
      if (seq === resourceSeq) error = e.message || String(e);
    } finally {
      if (seq === resourceSeq) resourcesLoading = false;
    }
  }

  async function loadTypeResources() {
    if (!tenant || !selectedTypeKey) { typeResources = []; return; }
    const seq = ++typeSeq;
    typeLoading = true;
    try {
      const params = new URLSearchParams({ type: selectedTypeKey });
      if (typeQuery.trim()) params.set("q", typeQuery.trim());
      if (subscription) params.set("subscription", subscription.uid);
      const out = await api(`/api/v1/tenants/${tenant.name}/resources?${params.toString()}`);
      if (seq === typeSeq) typeResources = out.items || [];
    } catch (e: any) {
      if (seq === typeSeq) error = e.message || String(e);
    } finally {
      if (seq === typeSeq) typeLoading = false;
    }
  }

  async function loadResourceDetail(uid = selectedResourceUid) {
    if (!tenant || !uid) { selectedResource = null; return; }
    const seq = ++detailSeq;
    resourceLoading = true; error = "";
    try {
      const res = await api(`/api/v1/tenants/${tenant.name}/resources/${encodeURIComponent(uid)}`);
      if (seq !== detailSeq) return;
      selectedResource = res;
      if (resourceTab === "activity") await loadResourceActivity(uid);
    } catch (e: any) {
      if (seq === detailSeq) { selectedResource = null; error = e.message || String(e); }
    } finally {
      if (seq === detailSeq) resourceLoading = false;
    }
  }

  async function loadResourceActivity(uid = selectedResourceUid) {
    if (!tenant || !uid) return;
    activityLoading = true;
    try {
      const out = await api(`/api/v1/tenants/${tenant.name}/resources/${encodeURIComponent(uid)}/activity`);
      resourceActivity = { operations: out.operations || [], audit: out.audit || [] };
    } catch (e: any) { error = e.message || String(e); }
    finally { activityLoading = false; }
  }

  async function loadArchitecture() {
    if (!tenant) { architecture = null; return; }
    architectureLoading = true;
    try {
      const params = new URLSearchParams();
      if (subscription) params.set("subscription", subscription.uid);
      const qs = params.toString();
      architecture = await api(`/api/v1/tenants/${tenant.name}/architecture${qs ? "?" + qs : ""}`);
    } catch (e: any) { error = e.message || String(e); architecture = null; }
    finally { architectureLoading = false; }
  }

  function architecturePath(select = architectureSelectedId, mode = architectureMode) {
    const params = new URLSearchParams();
    if (mode === "cloud") params.set("view", "cloud");
    if (select) params.set("select", select);
    const query = params.toString();
    return query ? `/architecture?${query}` : "/architecture";
  }

  function selectArchitectureNode(id: string) {
    architectureSelectedId = id;
    setURL(architecturePath(id, architectureMode), true);
  }

  function setArchitectureMode(mode: "logical" | "cloud") {
    architectureMode = mode;
    setURL(architecturePath(architectureSelectedId, mode), true);
  }

  function setURL(path: string, replace = false) {
    if (typeof window === "undefined") return;
    if (window.location.pathname + window.location.search === path) return;
    if (replace) replaceState(path, {});
    else pushState(path, {});
  }

  function openResourceList(q = "", replace = false) {
    resourceQuery = q;
    globalQuery = q;
    view = "resources";
    const path = q.trim() ? `/resources?q=${encodeURIComponent(q.trim())}` : "/resources";
    setURL(path, replace);
    void loadResourceSearch(q);
  }

  function openType(provider: string, kind: string) {
    selectedTypeKey = `${provider}/${kind}`;
    typeQuery = "";
    view = "type";
    setURL(`/types/${encodeURIComponent(provider)}/${encodeURIComponent(kind)}`);
    void loadTypeResources();
  }

  function openResource(uid: string) {
    selectedResourceUid = uid;
    selectedResource = null;
    resourceTab = "overview";
    resourceActivity = { operations: [], audit: [] };
    reveal = {};
    rotateDrafts = {};
    secretDraft = { name: "", value: "" };
    dnsDraft = { name: "", type: "A", value: "" };
    notifyDraft = { title: "", channel: "", message: "" };
    view = "resource";
    setURL(`/resources/${encodeURIComponent(uid)}`);
    void loadResourceDetail(uid);
  }

  function openShell(projectName?: string, groupName?: string) {
    view = "shell";
    setURL("/projects");
    if (projectName && projectName !== project) {
      project = projectName;
      group = groupName || "";
    } else if (groupName) {
      group = groupName;
      void loadGroup();
    }
  }

  function openViewResourcesForCurrentGroup() {
    openResourceList("");
  }

  function navigate(v: View) {
    if (v === "architecture") {
      architectureSelectedId = "";
      architectureMode = "logical";
      view = "architecture";
      setURL("/architecture");
      void loadArchitecture();
      return;
    }
    if (v === "resources") { openResourceList(resourceQuery); return; }
    if (v === "shell") { openShell(); return; }
    if (v === "resource") return;
    view = v;
    if (v === "platform") { void refreshPlatformServices(); }
    const paths: Record<string, string> = { overview: "/", shell: "/projects", catalog: "/catalog", platform: "/platform", settings: "/settings", identity: "/identity", activity: "/activity" };
    setURL(paths[v] || "/");
  }

  function submitGlobalSearch() {
    openResourceList(globalQuery);
  }

  function clearResourceSearch() {
    resourceQuery = "";
    globalQuery = "";
    setURL("/resources", true);
    void loadResourceSearch("");
  }

  function handleResourceSearchInput(e: Event) {
    resourceQuery = (e.currentTarget as HTMLInputElement).value;
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => {
      if (view !== "resources") return;
      const trimmed = resourceQuery.trim();
      setURL(trimmed ? `/resources?q=${encodeURIComponent(trimmed)}` : "/resources", true);
      void loadResourceSearch(resourceQuery);
    }, 220);
  }

  function handleTypeSearchInput(e: Event) {
    typeQuery = (e.currentTarget as HTMLInputElement).value;
    clearTimeout(typeSearchTimer);
    typeSearchTimer = setTimeout(() => { void loadTypeResources(); }, 220);
  }

  function prepareCreate(rt?: any) {
    const target = rt || selectedTypeMeta;
    if (target) {
      resForm.provider = target.provider;
      resForm.type = target.kind;
      resForm.plan = target.plans?.[0]?.name || "small";
    }
    view = "shell";
    setURL("/projects");
  }

  function parseLocation(): any {
    if (typeof window === "undefined") return { view: "overview" as View };
    const path = window.location.pathname;
    const params = new URLSearchParams(window.location.search);
    if (path === "/resources") return { view: "resources" as View, q: params.get("q") || "" };
    if (path.startsWith("/resources/")) {
      const uid = decodeURIComponent(path.slice("/resources/".length).split("/")[0] || "");
      return { view: "resource" as View, uid };
    }
    if (path.startsWith("/types/")) {
      const rest = path.slice("/types/".length).split("/").filter(Boolean).map((p) => decodeURIComponent(p));
      if (rest.length >= 2) return { view: "type" as View, provider: rest[0], kind: rest[1] };
    }
    if (path === "/architecture") return { view: "architecture" as View, select: params.get("select") || "", mode: params.get("view") === "cloud" ? "cloud" : "logical" };
    if (path === "/projects") return { view: "shell" as View };
    if (path === "/catalog") return { view: "catalog" as View };
    if (path === "/platform") return { view: "platform" as View };
    if (path === "/settings") return { view: "settings" as View };
    if (path === "/identity") return { view: "identity" as View };
    if (path === "/activity") return { view: "activity" as View };
    return { view: "overview" as View };
  }

  async function applyLocation() {
    const loc = parseLocation();
    if (loc.view === "architecture") {
      view = "architecture";
      architectureSelectedId = loc.select || "";
      architectureMode = loc.mode === "cloud" ? "cloud" : "logical";
      await loadArchitecture();
      return;
    }
    if (loc.view === "resource" && loc.uid) {
      selectedResourceUid = loc.uid;
      selectedResource = null;
      resourceTab = "overview";
      view = "resource";
      await loadResourceDetail(loc.uid);
      return;
    }
    if (loc.view === "type" && loc.provider && loc.kind) {
      selectedTypeKey = `${loc.provider}/${loc.kind}`;
      typeQuery = "";
      view = "type";
      await loadTypeResources();
      return;
    }
    if (loc.view === "resources") {
      resourceQuery = loc.q || "";
      globalQuery = resourceQuery;
      view = "resources";
      await loadResourceSearch(resourceQuery);
      return;
    }
    view = loc.view;
  }

  async function refreshResourceCollections() {
    const tasks: Promise<any>[] = [loadTenantResources()];
    if (project && group) tasks.push(loadGroup());
    if (view === "type" && selectedTypeKey) tasks.push(loadTypeResources());
    if (view === "architecture") tasks.push(loadArchitecture());
    await Promise.allSettled(tasks);
    if (!resourceQuery.trim()) resourceResults = tenantResources;
    else if (view === "resources") await loadResourceSearch(resourceQuery);
    if (view === "resource" && selectedResourceUid) await loadResourceDetail(selectedResourceUid);
  }

  async function refreshPlatformServices() {
    try { platformServices = (await api("/api/v1/platform/services")).items || []; }
    catch (e: any) { error = e.message || String(e); }
  }

  async function switchSubscription(uid: string) {
    const next = subscriptions.find((sub: any) => sub.uid === uid);
    if (!next || subscription?.uid === uid) return;
    subscription = next;
    project = ""; group = ""; resourceQuery = ""; globalQuery = "";
    view = "overview";
    setURL("/");
    await refreshAll();
  }

  async function createSubscription() {
    if (!newSubscription.trim()) return;
    busy = true; error = ""; notice = "";
    try {
      const created = await api(`/api/v1/tenants/${tenant.name}/subscriptions`, { method: "POST", body: JSON.stringify({ name: newSubscription.trim() }) });
      newSubscription = "";
      subscriptions = (await api(`/api/v1/tenants/${tenant.name}/subscriptions`)).items || [];
      await switchSubscription(created.uid);
      notice = `Souscription ${created.name} créée`;
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }

  async function deleteSubscription(sub: any) {
    if (!confirm(`Supprimer la souscription ${sub.name} ?`)) return;
    busy = true; error = ""; notice = "";
    try {
      await api(`/api/v1/tenants/${tenant.name}/subscriptions/${encodeURIComponent(sub.uid)}`, { method: "DELETE" });
      subscriptions = (await api(`/api/v1/tenants/${tenant.name}/subscriptions`)).items || [];
      if (subscription?.uid === sub.uid) subscription = subscriptions.find((s: any) => s.name === "default") || subscriptions[0] || null;
      notice = `Souscription ${sub.name} supprimée`;
      await refreshAll();
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }

  async function createProject() {
    if (!newProject.trim() || !subscription) return; busy = true; error = "";
    try {
      await api(`/api/v1/tenants/${tenant.name}/subscriptions/${encodeURIComponent(subscription.uid)}/projects`, { method: "POST", body: JSON.stringify({ name: newProject.trim() }) });
      newProject = "";
      projects = (await api(`/api/v1/tenants/${tenant.name}/subscriptions/${encodeURIComponent(subscription.uid)}/projects`)).items || [];
      project = projects[projects.length - 1]?.name || project;
      await Promise.all([loadProject(), loadAllGroups(), loadTenantResources()]);
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }

  async function deleteProject(name: string) {
    if (!confirm(`Supprimer le projet ${name} ?`)) return; busy = true; error = "";
    try {
      await api(`/api/v1/tenants/${tenant.name}/projects/${name}`, { method: "DELETE" });
      projects = subscription ? (await api(`/api/v1/tenants/${tenant.name}/subscriptions/${encodeURIComponent(subscription.uid)}/projects`)).items || [] : [];
      if (project === name) project = projects[0]?.name || "";
      await Promise.all([loadProject(), loadAllGroups(), loadTenantResources()]);
      if (!resourceQuery.trim()) resourceResults = tenantResources;
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }

  async function createGroup() {
    if (!newGroup.trim() || !project) return; busy = true; error = "";
    try {
      await api(`/api/v1/tenants/${tenant.name}/projects/${project}/resourceGroups`, { method: "POST", body: JSON.stringify({ name: newGroup.trim() }) });
      newGroup = "";
      groups = (await api(`/api/v1/tenants/${tenant.name}/projects/${project}/resourceGroups`)).items || [];
      group = groups[groups.length - 1]?.name || group;
      await Promise.all([loadGroup(), loadAllGroups()]);
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }

  async function deleteGroup(name: string) {
    if (!confirm(`Supprimer le resource group ${name} ?`)) return; busy = true; error = "";
    try {
      await api(`/api/v1/tenants/${tenant.name}/projects/${project}/resourceGroups/${name}`, { method: "DELETE" });
      groups = (await api(`/api/v1/tenants/${tenant.name}/projects/${project}/resourceGroups`)).items || [];
      if (group === name) group = groups[0]?.name || "";
      await Promise.all([loadGroup(), loadAllGroups(), loadTenantResources()]);
      if (!resourceQuery.trim()) resourceResults = tenantResources;
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }

  function resourcePath(r?: any) {
    if (r) {
      return `/api/v1/tenants/${tenant.name}/projects/${encodeURIComponent(r.project)}/resourceGroups/${encodeURIComponent(r.resourceGroup)}/providers/${r.provider}/${r.type}/${encodeURIComponent(r.name)}`;
    }
    const provider = resForm.provider, typ = resForm.type, name = resForm.name;
    return `/api/v1/tenants/${tenant.name}/projects/${encodeURIComponent(project)}/resourceGroups/${encodeURIComponent(group)}/providers/${provider}/${typ}/${encodeURIComponent(name)}`;
  }

  async function runOp(op: any) {
    if (op?.uid) await api(`/api/v1/operations/${op.uid}/run`, { method: "POST" });
  }

  async function createResource() {
    busy = true; error = ""; notice = "";
    try {
      const body = { plan: resForm.plan, spec: JSON.parse(resForm.spec) };
      const out = await api(resourcePath(), { method: "PUT", body: JSON.stringify(body) });
      await runOp(out.operation);
      notice = `Ressource ${resForm.name} réconciliée`;
      resForm.name = "";
      await Promise.all([loadGroup(), loadTenantResources(), loadAllGroups()]);
      if (!resourceQuery.trim()) resourceResults = tenantResources;
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }

  async function actionResource(r: any, action: string, params?: any): Promise<boolean> {
    busy = true; error = ""; notice = "";
    try {
      await api(resourcePath(r) + `/actions/${action}`, { method: "POST", body: params ? JSON.stringify(params) : undefined });
      notice = `${action} exécuté sur ${r.name}`;
      await refreshResourceCollections();
      return true;
    } catch (e: any) { error = e.message; return false; }
    finally { busy = false; }
  }

  async function submitVaultSecret(r: any) {
    if (!secretDraft.name.trim() || !secretDraft.value) return;
    const ok = await actionResource(r, "put-secret", { name: secretDraft.name.trim(), value: secretDraft.value });
    if (ok) secretDraft = { name: "", value: "" };
  }

  async function rotateVaultSecretValue(r: any, secret: string) {
    const value = rotateDrafts[secret] || "";
    if (!value) return;
    const ok = await actionResource(r, "rotate-secret", { name: secret, value });
    if (ok) rotateDrafts = { ...rotateDrafts, [secret]: "" };
  }

  async function addDNSRecord(r: any) {
    if (!dnsDraft.name.trim() || !dnsDraft.value.trim()) return;
    const ok = await actionResource(r, "put-record", { name: dnsDraft.name.trim(), type: dnsDraft.type, value: dnsDraft.value.trim() });
    if (ok) dnsDraft = { name: "", type: "A", value: "" };
  }

  async function publishNotify(r: any) {
    if (!notifyDraft.message.trim()) return;
    const payload: any = { message: notifyDraft.message.trim() };
    if (notifyDraft.title.trim()) payload.title = notifyDraft.title.trim();
    if (notifyDraft.channel.trim()) payload.channel = notifyDraft.channel.trim();
    const ok = await actionResource(r, "publish", payload);
    if (ok) notifyDraft = { title: "", channel: "", message: "" };
  }

  async function downloadTerraform(path: string, filename: string) {
    error = "";
    try {
      const headers: Record<string, string> = {};
      if (bearer) headers.Authorization = `Bearer ${bearer}`;
      const response = await fetch(path, { headers });
      if (!response.ok) throw new Error(`Export Terraform impossible (HTTP ${response.status})`);
      const blob = new Blob([await response.text()], { type: "text/plain" });
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a"); link.href = url; link.download = filename; link.click(); URL.revokeObjectURL(url);
      notice = `Export Terraform ${filename}`;
    } catch (e: any) { error = e.message; }
  }

  async function enableIdentity(r: any) {
    busy = true; error = ""; notice = ""; identityNotice = null;
    try {
      const out = await api(resourcePath(r) + "/identity", { method: "PUT" });
      identityNotice = out;
      notice = `Identité managée système active pour ${r.name}`;
      await refreshResourceCollections();
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }

  async function rotateSecret(r: any, secret: string) {
    busy = true; error = ""; notice = "";
    try {
      await api(resourcePath(r) + `/secrets/${encodeURIComponent(secret)}/rotate`, { method: "POST" });
      notice = `Secret ${secret} rotationné pour ${r.name}`;
      await refreshResourceCollections();
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }

  async function revealSecret(r: any, secret: string) {
    error = "";
    try {
      const out = await api(resourcePath(r) + `/secrets/${encodeURIComponent(secret)}/reveal`, { method: "POST" });
      reveal = { ...reveal, [r.uid + ":" + secret]: out.value };
    } catch (e: any) { error = e.message; }
  }

  function hideSecret(key: string) {
    const next = { ...reveal };
    delete next[key];
    reveal = next;
  }

  async function copyText(value: string, label: string) {
    try {
      await navigator.clipboard.writeText(value);
      notice = `${label} copié dans le presse-papiers`;
    } catch { error = "Copie impossible dans ce navigateur"; }
  }

  async function deleteResource(r: any) {
    if (!confirm(`Supprimer ${r.name} (${r.uid}) ? Cette action est irréversible.`)) return;
    busy = true; error = ""; notice = "";
    try {
      const op = await api(resourcePath(r), { method: "DELETE" });
      await runOp(op);
      notice = `Ressource ${r.name} supprimée`;
      if (view === "resource" && selectedResourceUid === r.uid) {
        selectedResource = null;
        selectedResourceUid = "";
        view = "resources";
        setURL("/resources");
      }
      await refreshResourceCollections();
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }

  async function loadSection(name: string) {
    section = name; sectionDoc = await api(`/api/v1/settings/${name}`); sectionText = JSON.stringify(sectionDoc.value, null, 2);
  }
  async function saveSection() {
    busy = true; error = ""; notice = "";
    try {
      const parsed = JSON.parse(sectionText);
      sectionDoc = await api(`/api/v1/settings/${section}`, { method: "PUT", headers: { "If-Match": `"${sectionDoc?.version ?? 0}"` }, body: JSON.stringify(parsed) });
      sectionText = JSON.stringify(sectionDoc.value, null, 2); notice = `Section ${section} enregistrée (v${sectionDoc.version})`;
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }
  async function createLocalUser() {
    if (!newLocalUser.name.trim() || !newLocalUser.email.trim() || !newLocalUser.password) return;
    busy = true; error = ""; notice = "";
    try {
      const { password } = newLocalUser;
      await api(`/api/v1/tenants/${tenant.name}/directory/users`, { method: "POST", body: JSON.stringify({
        name: newLocalUser.name.trim(), email: newLocalUser.email.trim(), password,
      }) });
      newLocalUser = { name: "", email: "", password: "" };
      localUsers = (await api(`/api/v1/tenants/${tenant.name}/directory/users`)).items || [];
      applications = (await api(`/api/v1/tenants/${tenant.name}/applications`)).items || [];
      notice = "Utilisateur local MiniCloud Identity créé";
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }

  async function resetLocalUserPassword(user: any) {
    const password = prompt(`Nouveau mot de passe pour ${user.email || user.name} (8 caractères minimum)`);
    if (!password) return;
    busy = true; error = ""; notice = "";
    try {
      await api(`/api/v1/tenants/${tenant.name}/directory/users/${user.uid}/password`, { method: "POST", body: JSON.stringify({ password }) });
      notice = `Mot de passe mis à jour pour ${user.email || user.name}`;
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }

  async function createApplication() {
    if (!newApplication.name.trim() || !newApplication.redirectUris.trim()) return;
    busy = true; error = ""; notice = ""; createdApplication = null;
    try {
      const created = await api(`/api/v1/tenants/${tenant.name}/applications`, { method: "POST", body: JSON.stringify({
        name: newApplication.name.trim(), public: newApplication.public,
        redirectUris: newApplication.redirectUris.split(/[,\n]/).map((v) => v.trim()).filter(Boolean),
        scopes: newApplication.scopes.split(/[,\s]+/).map((v) => v.trim()).filter(Boolean),
      }) });
      createdApplication = { ...created.application, clientSecret: created.clientSecret || "" };
      newApplication = { name: "", public: true, redirectUris: "", scopes: "openid profile email groups offline_access api://minicloud/resources.read" };
      applications = (await api(`/api/v1/tenants/${tenant.name}/applications`)).items || [];
      notice = `Application ${createdApplication.name} enregistrée`;
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }

  async function deleteApplication(client: any) {
    if (!confirm(`Supprimer l'application ${client.name} ?`)) return;
    busy = true; error = ""; notice = "";
    try {
      await api(`/api/v1/tenants/${tenant.name}/applications/${encodeURIComponent(client.clientId)}`, { method: "DELETE" });
      applications = (await api(`/api/v1/tenants/${tenant.name}/applications`)).items || [];
      notice = `Application ${client.name} supprimée`;
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }

  async function rotateApplicationSecret(client: any) {
    if (!confirm(`Générer un nouveau secret pour ${client.name} ? L'ancien secret ne fonctionnera plus.`)) return;
    busy = true; error = ""; notice = "";
    try {
      const out = await api(`/api/v1/tenants/${tenant.name}/applications/${encodeURIComponent(client.clientId)}/secret`, { method: "POST" });
      createdApplication = { ...client, clientSecret: out.clientSecret };
      notice = `Nouveau secret généré pour ${client.name}`;
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }

  async function createSP() {
    if (!newSP.trim()) return; busy = true; error = ""; createdSecret = null;
    try { createdSecret = await api(`/api/v1/tenants/${tenant.name}/servicePrincipals`, { method: "POST", body: JSON.stringify({ name: newSP.trim() }) }); newSP = ""; servicePrincipals = (await api(`/api/v1/tenants/${tenant.name}/servicePrincipals`)).items || []; }
    catch (e: any) { error = e.message; } finally { busy = false; }
  }
  async function deleteSP(uid: string) {
    if (!confirm("Supprimer ce service principal ?")) return;
    try { await api(`/api/v1/tenants/${tenant.name}/servicePrincipals/${uid}`, { method: "DELETE" }); servicePrincipals = (await api(`/api/v1/tenants/${tenant.name}/servicePrincipals`)).items || []; }
    catch (e: any) { error = e.message; }
  }
  async function createPrincipalGroup() {
    if (!newGroupName.trim()) return; busy = true; error = "";
    try { await api(`/api/v1/tenants/${tenant.name}/groups`, { method: "POST", body: JSON.stringify({ name: newGroupName.trim() }) }); newGroupName = ""; principalGroups = (await api(`/api/v1/tenants/${tenant.name}/groups`)).items || []; }
    catch (e: any) { error = e.message; } finally { busy = false; }
  }
  async function deletePrincipalGroup(uid: string) {
    if (!confirm("Supprimer ce groupe ?")) return;
    try { await api(`/api/v1/tenants/${tenant.name}/groups/${uid}`, { method: "DELETE" }); principalGroups = (await api(`/api/v1/tenants/${tenant.name}/groups`)).items || []; }
    catch (e: any) { error = e.message; }
  }
  async function addGroupMember(uid: string) {
    const principalUid = prompt("UID du principal (utilisateur, service principal, identité managée)"); if (!principalUid) return;
    try { await api(`/api/v1/tenants/${tenant.name}/groups/${uid}/members`, { method: "POST", body: JSON.stringify({ principalUid }) }); principalGroups = (await api(`/api/v1/tenants/${tenant.name}/groups`)).items || []; }
    catch (e: any) { error = e.message; }
  }
  async function createCustomRole() {
    if (!newRoleName.trim()) return; busy = true; error = "";
    try {
      const permissions = newRolePerms.split(",").map((v) => v.trim()).filter(Boolean);
      await api("/api/v1/roles", { method: "POST", body: JSON.stringify({ name: newRoleName.trim(), permissions }) });
      newRoleName = ""; roles = (await api("/api/v1/roles")).items || []; notice = "Rôle personnalisé créé";
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }
  async function deleteCustomRole(name: string) {
    if (!confirm(`Supprimer le rôle ${name} ?`)) return;
    try { await api(`/api/v1/roles/${name}`, { method: "DELETE" }); roles = (await api("/api/v1/roles")).items || []; }
    catch (e: any) { error = e.message; }
  }
  async function createAssignment() {
    busy = true; error = "";
    try {
      const out = await api(`/api/v1/tenants/${tenant.name}/roleAssignments`, { method: "POST", body: JSON.stringify({ principalUid: newAssign.principalUid, role: newAssign.role, scopeType: newAssign.scopeType, scopeUid: newAssign.scopeUid }) });
      notice = `Rôle ${out.role} attribué`; assignments = (await api(`/api/v1/tenants/${tenant.name}/roleAssignments`)).items || [];
    } catch (e: any) { error = e.message; } finally { busy = false; }
  }
  async function deleteAssignment(uid: string) {
    try { await api(`/api/v1/tenants/${tenant.name}/roleAssignments/${uid}`, { method: "DELETE" }); assignments = (await api(`/api/v1/tenants/${tenant.name}/roleAssignments`)).items || []; }
    catch (e: any) { error = e.message; }
  }

  onMount(() => {
    bearer = sessionStorage.getItem("minicloud_token") || "";
    if (new URLSearchParams(window.location.search).get("auth") === "unconfigured") loginNote = "Aucun tenant n'est encore initialisé. Utilisez le bootstrap ou configurez un fournisseur d'identité.";
    const onPop = () => {
      if (!me) return;
      void applyLocation().catch((e: any) => { error = e.message || String(e); });
    };
    window.addEventListener("popstate", onPop);
    if (bearer) { void refreshAll(); return () => window.removeEventListener("popstate", onPop); }
    fetch("/api/v1/me").then(async (res) => { if (res.ok) { await refreshAll(); } else { loading = false; } }).catch(() => { loading = false; });
    return () => window.removeEventListener("popstate", onPop);
  });
  $effect(() => {
    if (project) void loadProject().catch((e: any) => { error = e.message; });
  });
</script>

{#if !bearer && !me}
  <main class="login-shell">
    <section class="login-card grid">
      <div class="brand"><span class="brand-dot">MC</span><span>Mini Cloud</span></div>
      <div>
        <p class="eyebrow">Control plane</p>
        <h1>Connexion administrateur</h1>
        <p class="muted small">Connectez-vous avec votre compte local <strong>MiniCloud Identity</strong>, un fournisseur OIDC fédéré ou un service principal.</p>
      </div>
      {#if loginNote}<div class="alert">{loginNote}</div>{/if}
      {#if loginError}<div class="alert alert-error">{loginError}</div>{/if}
      <a class="btn btn-primary" href="/auth/login" data-sveltekit-reload>Se connecter avec MiniCloud Identity</a>
      <div class="muted small" style="text-align:center">— ou service principal —</div>
      <div class="field"><label for="cid">Client ID</label><input id="cid" class="input mono" bind:value={clientId} placeholder="0193f4c2-..." autocomplete="username" /></div>
      <div class="field"><label for="csec">Client secret</label><input id="csec" class="input mono" type="password" bind:value={clientSecret} autocomplete="current-password" /></div>
      <button class="btn btn-primary" onclick={login} disabled={busy || !clientId || !clientSecret}>{busy ? "Connexion…" : "Se connecter"}</button>
    </section>
  </main>
{:else}
  <div class="app">
    <aside class="sidebar">
      <div class="brand"><span class="brand-dot">MC</span><span>Mini Cloud</span></div>
      <nav class="nav" aria-label="Navigation principale">
        <button class={view === "overview" ? "active" : ""} aria-current={view === "overview" ? "page" : undefined} onclick={() => navigate("overview")}>Vue d'ensemble</button>
        <button class={isResourcesSection() ? "active" : ""} aria-current={isResourcesSection() ? "page" : undefined} onclick={() => navigate("resources")}>Ressources</button>
        <button class={view === "architecture" ? "active" : ""} aria-current={view === "architecture" ? "page" : undefined} onclick={() => navigate("architecture")}>Architecture</button>
        <button class={view === "shell" ? "active" : ""} aria-current={view === "shell" ? "page" : undefined} onclick={() => navigate("shell")}>Projets & groupes</button>
        <button class={view === "catalog" ? "active" : ""} aria-current={view === "catalog" ? "page" : undefined} onclick={() => navigate("catalog")}>Marketplace</button>
        <button class={view === "platform" ? "active" : ""} aria-current={view === "platform" ? "page" : undefined} onclick={() => navigate("platform")}>Services MiniCloud</button>
        <button class={view === "settings" ? "active" : ""} aria-current={view === "settings" ? "page" : undefined} onclick={() => navigate("settings")}>Réglages</button>
        <button class={view === "identity" ? "active" : ""} aria-current={view === "identity" ? "page" : undefined} onclick={() => navigate("identity")}>Identité & accès</button>
        <button class={view === "activity" ? "active" : ""} aria-current={view === "activity" ? "page" : undefined} onclick={() => navigate("activity")}>Activité</button>
      </nav>
      <div class="panel small" style="margin-top:auto">
        <div class="mono" style="overflow-wrap:anywhere">{me?.name || me?.email || me?.uid || "administrateur"}</div>
        <div class="muted small">Tenant · {tenant?.name || "…"}</div>
        <div class="muted small">Souscription · {subscription?.name || "…"}</div>
        <button class="btn btn-sm" style="margin-top:.6rem" onclick={() => logout()}>Déconnexion</button>
      </div>
    </aside>
    <main class="main">
      <div class="topline">
        <div>
          <p class="eyebrow">Console cloud</p>
          <h1>{pageTitle()}</h1>
        </div>
        <form class="global-search" onsubmit={(e) => { e.preventDefault(); submitGlobalSearch(); }} role="search">
          <label class="sr-only" for="global-search">Rechercher un objet par nom ou UUID</label>
          <input id="global-search" class="input" placeholder="Rechercher par nom ou UUID…" bind:value={globalQuery} autocomplete="off" />
          <button class="btn" type="submit">Rechercher</button>
        </form>
        <div class="row">
          <button class="btn" onclick={() => downloadTerraform(`/api/v1/tenants/${tenant.name}/terraform`, `minicloud-tenant-${tenant.name}.tf`)}>Terraform tenant</button>
          <button class="btn" onclick={() => refreshAll()} disabled={busy || loading}>Rafraîchir</button>
        </div>
      </div>
      <div class="scope-bar" aria-label="Périmètre courant">
        <div class="scope-crumb">
          <span class="eyebrow">Tenant</span>
          <strong>{tenant?.name || "—"}</strong>
        </div>
        <span class="scope-sep" aria-hidden="true">›</span>
        <div class="scope-crumb scope-sub">
          <label class="eyebrow" for="subscription-select">Souscription</label>
          <select id="subscription-select" class="scope-select" value={subscription?.uid || ""} onchange={(e) => switchSubscription((e.currentTarget as HTMLSelectElement).value)}>
            {#each subscriptions as sub}<option value={sub.uid}>{sub.name} · {sub.uid}</option>{/each}
          </select>
        </div>
        <span class="muted small scope-meta">{projects.length} projet{projects.length === 1 ? "" : "s"} · {tenantResources.length} ressource{tenantResources.length === 1 ? "" : "s"} dans cette souscription</span>
        <button class="btn btn-sm" onclick={() => navigate("platform")}>Services communs MiniCloud</button>
      </div>
      {#if error}<div class="alert alert-error" role="alert" style="margin-bottom:1rem">{error}</div>{/if}
      {#if notice}<div class="alert alert-ok" role="status" style="margin-bottom:1rem">{notice}</div>{/if}
      {#if identityNotice}
        <div class="alert alert-ok small" style="margin-bottom:1rem">
          <strong>Identité managée système</strong> · principalId <code class="mono">{identityNotice.principalId}</code> · clientId <code class="mono">{identityNotice.clientId}</code>
          {#if identityNotice.identityKey}<div>Clé de bootstrap locale (affichée une seule fois) : <code class="mono">{identityNotice.identityKey}</code> · endpoint <code class="mono">POST /api/v1/identity/token</code></div>{/if}
        </div>
      {/if}

      {#if view === "overview"}
        <div class="grid cols-3">
          <div class="panel">
            <div class="eyebrow">Tenant</div><div class="stat">{tenant?.name || "—"}</div>
            <div class="muted small">Annuaire et frontière d'identité · {subscriptions.length} souscription{subscriptions.length === 1 ? "" : "s"}</div>
          </div>
          <div class="panel">
            <div class="eyebrow">Souscription active</div><div class="stat">{subscription?.name || "—"}</div>
            <div class="muted small">{projects.length} projet{projects.length === 1 ? "" : "s"} · {allGroups.length} groupe{allGroups.length === 1 ? "" : "s"} · {tenantResources.length} ressource{tenantResources.length === 1 ? "" : "s"}</div>
          </div>
          <div class="panel">
            <div class="eyebrow">Plateforme commune</div><div class="stat">{platformServices.length}</div>
            <div class="muted small">Services MiniCloud partagés, hors souscription</div>
            <button class="btn btn-sm" style="margin-top:.55rem" onclick={() => navigate("platform")}>Voir les services communs</button>
          </div>
        </div>
        <div class="grid cols-2" style="margin-top:1rem">
          <section class="panel panel-pad">
            <div class="section-head"><h2>Ressources de la souscription</h2><button class="btn btn-sm" onclick={() => openResourceList("")}>Tout voir</button></div>
            {#if !tenantResources.length}<div class="empty">Aucune ressource dans cette souscription.</div>{:else}
              <div class="table-wrap"><table class="table"><thead><tr><th>Nom</th><th>Type</th><th>État</th></tr></thead><tbody>
                {#each tenantResources.slice(0, 6) as r}
                  <tr>
                    <td><button class="link-btn" onclick={() => openResource(r.uid)}>{r.name}</button><div class="mono small muted">{r.uid}</div></td>
                    <td><button class="link-btn small" onclick={() => openType(r.provider, r.type)}>{typeName(r)}</button></td>
                    <td><span class={`tag ${provClass(r)}`}>{r.status?.provisioningState || "Pending"}</span></td>
                  </tr>
                {/each}
              </tbody></table></div>
            {/if}
          </section>
          <section class="panel panel-pad">
            <h2>Dernières opérations</h2>
            {#if !operations.length}<div class="empty">Aucune opération.</div>{:else}
              <div class="table-wrap"><table class="table"><thead><tr><th>Type</th><th>Statut</th><th>Cible</th></tr></thead><tbody>
                {#each operations.slice(0, 6) as op}<tr><td class="mono small">{op.kind}</td><td><span class="tag">{op.status}</span></td><td class="mono small">{op.targetId || op.targetUid}</td></tr>{/each}
              </tbody></table></div>
            {/if}
          </section>
        </div>
      {/if}

      {#if view === "architecture"}
        <nav class="crumbs" aria-label="Fil d'Ariane">
          <button class="crumb" onclick={() => navigate("overview")}>Accueil</button><span aria-hidden="true">/</span><span>Architecture</span>
        </nav>
        <Architecture
          graph={architecture}
          loading={architectureLoading}
          selectedId={architectureSelectedId}
          mode={architectureMode}
          onModeChange={setArchitectureMode}
          onSelect={selectArchitectureNode}
          onOpenResource={openResource}
          onOpenType={openType}
          onOpenGroup={(project: string, group: string) => openShell(project, group)}
          onRefresh={() => void loadArchitecture()}
        />
      {/if}

      {#if view === "resources"}
        <nav class="crumbs" aria-label="Fil d'Ariane">
          <button class="crumb" onclick={() => navigate("overview")}>Accueil</button><span aria-hidden="true">/</span><span>Ressources</span>
        </nav>
        <section class="panel panel-pad search-panel">
          <div class="row" style="align-items:flex-end">
            <div class="field" style="flex:1;min-width:240px">
              <label for="res-search">Rechercher un objet par nom, UUID, type, projet, groupe ou tag</label>
              <input id="res-search" class="input" placeholder="Ex: orders, 01a2…, sql/postgresql, data" bind:value={resourceQuery} oninput={handleResourceSearchInput} autocomplete="off" />
            </div>
            {#if resourceQuery}<button class="btn" onclick={clearResourceSearch}>Effacer</button>{/if}
            <button class="btn btn-primary" onclick={() => prepareCreate()}>Créer une ressource</button>
          </div>
          <p class="muted small" style="margin:.65rem 0 0" aria-live="polite">
            {#if resourcesLoading}Chargement des ressources…{:else}{resourceResults.length} ressource{resourceResults.length === 1 ? "" : "s"}{resourceQuery.trim() ? ` pour « ${resourceQuery.trim()} »` : ` dans la souscription ${subscription?.name || ""}`} · {typeIndex.length} type{typeIndex.length === 1 ? "" : "s"} de composant{/if}
          </p>
        </section>

        {#if resourceQuery.trim()}
          {#if projectMatches.length || groupMatches.length}
            <section class="panel panel-pad" style="margin-top:1rem">
              <p class="eyebrow">Recherche transverse</p>
              <h2>Autres objets correspondants</h2>
              <div class="result-list">
                {#each projectMatches as p}
                  <button class="result-row" onclick={() => openShell(p.name)}>
                    <span><strong>Projet</strong> · {p.name}</span><span class="mono small muted">{p.uid}</span>
                  </button>
                {/each}
                {#each groupMatches as g}
                  <button class="result-row" onclick={() => openShell(g.project, g.name)}>
                    <span><strong>Resource group</strong> · {g.project} / {g.name}</span><span class="mono small muted">{g.uid}</span>
                  </button>
                {/each}
              </div>
            </section>
          {/if}
        {:else}
          <section style="margin-top:1rem">
            <div class="section-head">
              <div><p class="eyebrow">Catalogue déployé</p><h2>Types de composants</h2></div>
              <span class="muted small">Cliquez sur un type pour lister ses ressources</span>
            </div>
            <div class="type-grid">
              {#each typeIndex as t}
                <button class="type-card" onclick={() => openType(t.provider, t.kind)} aria-label={`Voir les ressources de type ${t.name}`}>
                  <div class="row" style="justify-content:space-between"><span class="eyebrow">{t.service || t.provider}</span><span class="type-count">{t.total}</span></div>
                  <strong class="type-name">{t.name}</strong>
                  <div class="small muted">v{t.serviceVersion || "2026.1"}</div>
                  <div class="row" style="margin-top:auto;padding-top:.5rem">
                    {#if t.total === 0}<span class="tag">Aucune ressource</span>
                    {:else}<span class="tag ok">{t.healthy} saine{t.healthy === 1 ? "" : "s"}</span>{#if t.degraded > 0}<span class="tag warn">{t.degraded} à vérifier</span>{/if}{/if}
                  </div>
                </button>
              {/each}
            </div>
          </section>
        {/if}

        <section class="panel panel-pad" style="margin-top:1rem">
          <div class="section-head">
            <h2>{resourceQuery.trim() ? "Résultats de recherche" : "Toutes les ressources"}</h2>
            {#if resourceQuery}<button class="btn btn-sm" onclick={clearResourceSearch}>Réinitialiser</button>{/if}
          </div>
          {#if resourcesLoading && !resourceResults.length}
            <div class="empty">Chargement des ressources…</div>
          {:else if !resourceResults.length}
            <div class="empty">
              Aucune ressource ne correspond{resourceQuery.trim() ? ` à « ${resourceQuery.trim()} »` : " à ce filtre"}.
              {#if resourceQuery}<button class="btn btn-sm" onclick={clearResourceSearch}>Effacer la recherche</button>{/if}
            </div>
          {:else}
            <div class="table-wrap">
              <table class="table resources-table">
                <thead><tr><th>Nom / UUID</th><th class="col-type">Type</th><th class="col-location">Emplacement</th><th class="col-plan">Plan</th><th>État</th><th></th></tr></thead>
                <tbody>
                  {#each resourceResults as r}
                    <tr>
                      <td><button class="link-btn" onclick={() => openResource(r.uid)}>{r.name}</button><div class="mono small muted">{r.uid}</div></td>
                      <td class="col-type"><button class="link-btn small" onclick={() => openType(r.provider, r.type)}>{typeName(r)}</button></td>
                      <td class="col-location">{r.project} / {r.resourceGroup}<div class="small muted mono">{r.id}</div></td>
                      <td class="col-plan nowrap">{r.plan}</td>
                      <td><span class={`tag ${provClass(r)}`}>{r.status?.provisioningState || "Pending"}</span> <span class={`tag ${healthClass(r)}`}>{r.status?.health || "n/a"}</span></td>
                      <td><button class="btn btn-sm" onclick={() => openResource(r.uid)}>Ouvrir</button></td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          {/if}
        </section>
      {/if}

      {#if view === "type"}
        <nav class="crumbs" aria-label="Fil d'Ariane">
          <button class="crumb" onclick={() => navigate("overview")}>Accueil</button><span aria-hidden="true">/</span>
          <button class="crumb" onclick={() => openResourceList("")}>Ressources</button><span aria-hidden="true">/</span>
          <button class="crumb" onclick={() => openType(selectedTypeParts.provider, selectedTypeParts.kind)}>{selectedTypeMeta?.name || selectedTypeKey}</button>
        </nav>
        <section class="panel panel-pad">
          <div class="row" style="justify-content:space-between;align-items:flex-start">
            <div style="min-width:0">
              <p class="eyebrow">{selectedTypeMeta?.service || selectedTypeParts.provider} · v{selectedTypeMeta?.serviceVersion || "2026.1"}</p>
              <h2 class="detail-title">{selectedTypeMeta?.name || selectedTypeKey}</h2>
              {#if selectedTypeMeta?.description}<p class="muted small" style="margin:.25rem 0">{selectedTypeMeta.description}</p>{/if}
              <p class="muted small">Ressources de ce service dans tous les projets du tenant.</p>
            </div>
            <button class="btn btn-primary btn-sm" onclick={() => prepareCreate(selectedTypeMeta)}>Créer ce type</button>
          </div>
          <div class="row" style="margin-top:.75rem">
            <span class="tag">{selectedTypeEntry?.total ?? typeResources.length} ressource{(selectedTypeEntry?.total ?? typeResources.length) === 1 ? "" : "s"}</span>
            {#if selectedTypeMeta?.versions?.length}<span class="tag">API {selectedTypeMeta.versions.join(", ")}</span>{/if}
            {#if selectedTypeMeta?.actions?.length}<span class="tag">Actions {selectedTypeMeta.actions.join(", ")}</span>{/if}
          </div>
          {#if selectedTypeMeta?.plans?.length}
            <div class="plan-list">
              {#each selectedTypeMeta.plans as p}
                <div class="plan-item"><strong>{p.name}</strong><span class="muted small">{p.cpuMillicores}m CPU · {p.memoryMB} Mo · {p.storageGB} Go</span></div>
              {/each}
            </div>
          {/if}
        </section>
        <section class="panel panel-pad" style="margin-top:1rem">
          <div class="field" style="max-width:520px;margin-bottom:.85rem">
            <label for="type-search">Rechercher dans ce type par nom, UUID, projet ou groupe</label>
            <input id="type-search" class="input" placeholder="Nom, UUID…" bind:value={typeQuery} oninput={handleTypeSearchInput} autocomplete="off" />
          </div>
          {#if typeLoading && !typeResources.length}
            <div class="empty">Chargement des ressources de ce type…</div>
          {:else if !typeResources.length}
            <div class="empty">Aucune ressource de ce type{typeQuery.trim() ? ` pour « ${typeQuery.trim()} »` : ""}. <button class="btn btn-sm" onclick={() => prepareCreate(selectedTypeMeta)}>Créer une ressource</button></div>
          {:else}
            <div class="table-wrap">
              <table class="table resources-table">
                <thead><tr><th>Nom / UUID</th><th class="col-location">Projet / groupe</th><th class="col-plan">Plan</th><th>État</th><th></th></tr></thead>
                <tbody>
                  {#each typeResources as r}
                    <tr>
                      <td><button class="link-btn" onclick={() => openResource(r.uid)}>{r.name}</button><div class="mono small muted">{r.uid}</div></td>
                      <td class="col-location">{r.project} / {r.resourceGroup}</td>
                      <td class="col-plan nowrap">{r.plan}</td>
                      <td><span class={`tag ${provClass(r)}`}>{r.status?.provisioningState || "Pending"}</span> <span class={`tag ${healthClass(r)}`}>{r.status?.health || "n/a"}</span></td>
                      <td><button class="btn btn-sm" onclick={() => openResource(r.uid)}>Ouvrir</button></td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          {/if}
        </section>
      {/if}

      {#if view === "resource"}
        <nav class="crumbs" aria-label="Fil d'Ariane">
          <button class="crumb" onclick={() => navigate("overview")}>Accueil</button><span aria-hidden="true">/</span>
          <button class="crumb" onclick={() => openResourceList("")}>Ressources</button><span aria-hidden="true">/</span>
          {#if selectedResource}
            <button class="crumb" onclick={() => openType(selectedResource.provider, selectedResource.type)}>{typeName(selectedResource)}</button><span aria-hidden="true">/</span>
            <span>{selectedResource.name}</span>
          {:else}<span>Chargement…</span>{/if}
        </nav>
        {#if resourceLoading && !selectedResource}
          <div class="panel panel-pad"><div class="empty">Chargement du composant…</div></div>
        {:else if !selectedResource}
          <div class="panel panel-pad"><div class="empty">Ressource introuvable. <button class="btn btn-sm" onclick={() => openResourceList("")}>Retour aux ressources</button></div></div>
        {:else}
          <section class="panel panel-pad resource-hero">
            <div class="row" style="justify-content:space-between;align-items:flex-start">
              <div style="min-width:0">
                <p class="eyebrow">{typeName(activeResource)} · {serviceLabelFor(activeResource)}</p>
                <h2 class="detail-title">{activeResource.name}</h2>
                <div class="row" style="margin-top:.5rem">
                  <span class={`tag ${provClass(activeResource)}`}>{activeResource.status?.provisioningState || "Pending"}</span>
                  <span class={`tag ${healthClass(activeResource)}`}>{activeResource.status?.health || "santé inconnue"}</span>
                  <span class="tag">{activeResource.plan}</span>
                </div>
                <div class="row mono small muted" style="margin-top:.55rem">
                  <span class="uid-pill">{activeResource.uid}</span>
                  <button class="btn btn-sm" onclick={() => copyText(activeResource.uid, "UUID")}>Copier l'UUID</button>
                </div>
              </div>
              <div class="row">
                <button class="btn btn-sm" onclick={() => loadResourceDetail()} disabled={resourceLoading}>Rafraîchir</button>
                <button class="btn btn-sm" onclick={() => downloadTerraform(resourcePath(activeResource) + "/terraform", `${activeResource.name}.tf`)}>Terraform</button>
                <button class="btn btn-danger btn-sm" onclick={() => deleteResource(activeResource)} disabled={busy}>Supprimer</button>
              </div>
            </div>
          </section>
          <div class="tabs" role="tablist" aria-label="Sections de la ressource" style="margin-top:1rem">
            <button role="tab" aria-selected={resourceTab === "overview"} class={resourceTab === "overview" ? "active" : ""} onclick={() => { resourceTab = "overview"; }}>Vue d'ensemble</button>
            <button role="tab" aria-selected={resourceTab === "secrets"} class={resourceTab === "secrets" ? "active" : ""} onclick={() => { resourceTab = "secrets"; }}>Sorties & secrets</button>
            <button role="tab" aria-selected={resourceTab === "spec"} class={resourceTab === "spec" ? "active" : ""} onclick={() => { resourceTab = "spec"; }}>Configuration</button>
            <button role="tab" aria-selected={resourceTab === "activity"} class={resourceTab === "activity" ? "active" : ""} onclick={() => { resourceTab = "activity"; void loadResourceActivity(activeResource.uid); }}>Activité</button>
          </div>

          {#if resourceTab === "overview"}
            <div class="grid cols-2">
              <section class="panel panel-pad">
                <h2>Vue d'ensemble</h2>
                <dl class="kv">
                  <dt>Type</dt><dd><button class="link-btn" onclick={() => openType(activeResource.provider, activeResource.type)}>{typeName(activeResource)}</button></dd>
                  <dt>Nom</dt><dd>{activeResource.name}</dd>
                  <dt>UUID</dt><dd class="mono">{activeResource.uid}</dd>
                  <dt>ID canonique</dt><dd class="mono">{activeResource.id}</dd>
                  <dt>Souscription</dt><dd>{activeResource.subscription || subscription?.name || "—"}</dd>
                  <dt>Projet</dt><dd><button class="link-btn" onclick={() => openShell(activeResource.project, activeResource.resourceGroup)}>{activeResource.project}</button></dd>
                  <dt>Resource group</dt><dd><button class="link-btn" onclick={() => openShell(activeResource.project, activeResource.resourceGroup)}>{activeResource.resourceGroup}</button></dd>
                  <dt>Localisation</dt><dd>{activeResource.location || "—"}</dd>
                  <dt>Plan</dt><dd>{activeResource.plan}</dd>
                  <dt>API / génération</dt><dd>{activeResource.apiVersion || "v1"} · gen {activeResource.generation}</dd>
                  <dt>Créé</dt><dd>{fmtDate(activeResource.createdAt)}</dd>
                  <dt>Mis à jour</dt><dd>{fmtDate(activeResource.updatedAt)}</dd>
                  <dt>ETag</dt><dd class="mono">{activeResource.etag || "—"}</dd>
                </dl>
                {#if activeResource.tags && Object.keys(activeResource.tags).length}
                  <h3 style="margin-top:1rem">Tags</h3>
                  <div class="row">{#each Object.entries(activeResource.tags) as [k, v]}<span class="tag">{k}={String(v)}</span>{/each}</div>
                {/if}
              </section>
              <div class="grid">
                <section class="panel panel-pad">
                  <h2>Actions</h2>
                  <div class="row">
                    {#if resourceActions(activeResource).includes("restart")}<button class="btn btn-sm" onclick={() => actionResource(activeResource, "restart")} disabled={busy}>Redémarrer</button>{/if}
                    {#if resourceActions(activeResource).includes("backup")}<button class="btn btn-sm" onclick={() => actionResource(activeResource, "backup")} disabled={busy}>Sauvegarder</button>{/if}
                    {#if resourceActions(activeResource).includes("restore")}<button class="btn btn-sm" onclick={() => actionResource(activeResource, "restore")} disabled={busy}>Restaurer</button>{/if}
                    {#if resourceActions(activeResource).includes("flush")}<button class="btn btn-sm" onclick={() => actionResource(activeResource, "flush")} disabled={busy}>Vider</button>{/if}
                    <button class="btn btn-sm" onclick={() => enableIdentity(activeResource)} disabled={busy}>Activer MSI</button>
                  </div>
                  {#if activeResource.provider === "security"}
                    <p class="muted small" style="margin:.7rem 0 0">Ajoutez, révèlez ou rotationnez les secrets dans l'onglet « Sorties & secrets ».</p>
                  {:else if activeResource.provider === "network" && activeResource.type === "dns-zone"}
                    <form class="inline-form" onsubmit={(e) => { e.preventDefault(); void addDNSRecord(activeResource); }}>
                      <h3>Ajouter un enregistrement DNS</h3>
                      <div class="grid cols-3">
                        <div class="field"><label for="dns-name">Nom</label><input id="dns-name" class="input" placeholder="www ou @" bind:value={dnsDraft.name} /></div>
                        <div class="field"><label for="dns-type">Type</label><select id="dns-type" class="input" bind:value={dnsDraft.type}><option>A</option><option>AAAA</option><option>CNAME</option><option>TXT</option><option>MX</option><option>NS</option><option>SRV</option></select></div>
                        <div class="field"><label for="dns-value">Valeur</label><input id="dns-value" class="input" placeholder="203.0.113.10" bind:value={dnsDraft.value} /></div>
                      </div>
                      <button class="btn btn-primary btn-sm" type="submit" disabled={busy || !dnsDraft.name.trim() || !dnsDraft.value.trim()}>Ajouter l'enregistrement</button>
                    </form>
                  {:else if activeResource.provider === "notify"}
                    <form class="inline-form" onsubmit={(e) => { e.preventDefault(); void publishNotify(activeResource); }}>
                      <h3>Publier une notification</h3>
                      <div class="grid cols-3">
                        <div class="field"><label for="notify-title">Titre</label><input id="notify-title" class="input" placeholder="Alerte" bind:value={notifyDraft.title} /></div>
                        <div class="field"><label for="notify-channel">Canal (optionnel)</label><input id="notify-channel" class="input" placeholder="ops" bind:value={notifyDraft.channel} /></div>
                        <div class="field"><label for="notify-message">Message</label><input id="notify-message" class="input" placeholder="Message de test" bind:value={notifyDraft.message} /></div>
                      </div>
                      <button class="btn btn-primary btn-sm" type="submit" disabled={busy || !notifyDraft.message.trim()}>Publier</button>
                    </form>
                  {/if}
                </section>
                <section class="panel panel-pad">
                  <h2>État & conditions</h2>
                  <dl class="kv">
                    <dt>Provisionnement</dt><dd>{activeResource.status?.provisioningState || "—"}</dd>
                    <dt>Santé</dt><dd>{activeResource.status?.health || "—"}</dd>
                    <dt>Génération observée</dt><dd>{activeResource.status?.observedGeneration ?? "—"}</dd>
                  </dl>
                  {#if activeResource.status?.conditions?.length}
                    <div style="margin-top:.75rem">
                      {#each activeResource.status.conditions as c}
                        <div class="condition"><strong>{c.type}</strong> <span class="tag">{c.status}</span><div class="small muted">{c.reason} {c.message}</div></div>
                      {/each}
                    </div>
                  {:else}<p class="muted small" style="margin-top:.75rem">Aucune condition détaillée.</p>{/if}
                  {#if activeResource.status?.usage && Object.keys(activeResource.status.usage).length}
                    <h3 style="margin-top:1rem">Usage</h3>
                    <dl class="kv">
                      {#each Object.entries(activeResource.status.usage) as [k, v]}<dt>{k}</dt><dd>{typeof v === "number" ? v.toLocaleString("fr-FR") : String(v)}</dd>{/each}
                    </dl>
                  {/if}
                </section>
              </div>
            </div>
          {:else if resourceTab === "secrets"}
            <div class="grid cols-2">
              <section class="panel panel-pad">
                <h2>Sorties</h2>
                {#if activeResource.outputs && Object.keys(activeResource.outputs).length}
                  <dl class="kv">
                    {#each Object.entries(activeResource.outputs) as [k, v]}<dt>{k}</dt><dd class="mono">{typeof v === "object" ? JSON.stringify(v) : String(v)}</dd>{/each}
                  </dl>
                {:else}<div class="empty">Aucune sortie publiée.</div>{/if}
              </section>
              <section class="panel panel-pad">
                <h2>Secrets & références</h2>
                {#if activeResource.provider === "security"}
                  <form class="inline-form" onsubmit={(e) => { e.preventDefault(); void submitVaultSecret(activeResource); }}>
                    <h3>Ajouter ou remplacer un secret</h3>
                    <div class="grid cols-2">
                      <div class="field"><label for="secret-name">Nom</label><input id="secret-name" class="input mono" placeholder="db-password" bind:value={secretDraft.name} autocomplete="off" /></div>
                      <div class="field"><label for="secret-value">Valeur</label><input id="secret-value" class="input mono" type="password" placeholder="Valeur secrète" bind:value={secretDraft.value} autocomplete="new-password" /></div>
                    </div>
                    <button class="btn btn-primary btn-sm" type="submit" disabled={busy || !secretDraft.name.trim() || !secretDraft.value}>Enregistrer le secret</button>
                  </form>
                {/if}
                {#if !activeResource.secretRefs || !Object.keys(activeResource.secretRefs).length}
                  <div class="empty" style="margin-top:.75rem">Aucun secret référencé.</div>
                {:else}
                  <div class="secret-list">
                    {#each Object.entries(activeResource.secretRefs) as [secret, ref]}
                      <div class="secret-row">
                        <div style="min-width:0">
                          <strong class="mono">{secret}</strong>
                          <div class="mono small muted">{ref}</div>
                        </div>
                        <div class="row">
                          {#if reveal[secretRevealKey(activeResource, secret)]}
                            <code class="secret-value">{reveal[secretRevealKey(activeResource, secret)]}</code>
                            <button class="btn btn-sm" onclick={() => hideSecret(secretRevealKey(activeResource, secret))}>Masquer</button>
                          {:else}
                            <button class="btn btn-sm" onclick={() => revealSecret(activeResource, secret)}>Révéler</button>
                          {/if}
                          {#if activeResource.provider === "security"}
                            <input class="input secret-input" type="password" placeholder="Nouvelle valeur" aria-label={`Nouvelle valeur pour ${secret}`} value={rotateDrafts[secret] || ""} oninput={(e) => { rotateDrafts = { ...rotateDrafts, [secret]: (e.currentTarget as HTMLInputElement).value }; }} autocomplete="new-password" />
                            <button class="btn btn-sm" onclick={() => rotateVaultSecretValue(activeResource, secret)} disabled={busy || !(rotateDrafts[secret] || "")}>Rotation</button>
                          {:else}
                            <button class="btn btn-sm" onclick={() => rotateSecret(activeResource, secret)} disabled={busy}>Rotation</button>
                          {/if}
                        </div>
                      </div>
                    {/each}
                  </div>
                {/if}
              </section>
            </div>
          {:else if resourceTab === "spec"}
            <section class="panel panel-pad">
              <h2>Configuration déclarée</h2>
              <p class="muted small">Spécification enregistrée par l'API MiniCloud pour cette ressource.</p>
              <pre class="log">{JSON.stringify(activeResource.spec ?? {}, null, 2)}</pre>
            </section>
          {:else if resourceTab === "activity"}
            <div class="grid cols-2">
              <section class="panel panel-pad">
                <h2>Opérations</h2>
                {#if activityLoading}<div class="empty">Chargement de l'activité…</div>
                {:else if !resourceActivity.operations?.length}<div class="empty">Aucune opération pour cette ressource.</div>
                {:else}
                  <div class="table-wrap"><table class="table"><thead><tr><th>Type</th><th>Statut</th><th>Créée</th></tr></thead><tbody>
                    {#each resourceActivity.operations as op}
                      <tr><td class="mono small">{op.kind}<div class="muted">{op.uid}</div></td><td><span class="tag">{op.status}</span>{#if op.error}<div class="small muted">{op.error}</div>{/if}</td><td class="small">{fmtDate(op.createdAt)}</td></tr>
                    {/each}
                  </tbody></table></div>
                {/if}
              </section>
              <section class="panel panel-pad">
                <h2>Journal d'audit</h2>
                {#if activityLoading}<div class="empty">Chargement de l'activité…</div>
                {:else if !resourceActivity.audit?.length}<div class="empty">Aucun événement d'audit pour cette ressource.</div>
                {:else}
                  <div class="table-wrap"><table class="table"><thead><tr><th>Action</th><th>Résultat</th><th>Date</th></tr></thead><tbody>
                    {#each resourceActivity.audit as ev}
                      <tr><td class="mono small">{ev.action}</td><td><span class="tag">{ev.result}</span></td><td class="small">{fmtDate(ev.createdAt)}</td></tr>
                    {/each}
                  </tbody></table></div>
                {/if}
              </section>
            </div>
          {/if}
        {/if}
      {/if}

      {#if view === "shell"}
        <section class="panel panel-pad" style="margin-bottom:1rem">
          <div class="section-head">
            <div>
              <p class="eyebrow">Tenant · {tenant?.name || "—"}</p>
              <h2>Souscriptions</h2>
              <p class="muted small" style="margin:0">Une souscription est la frontière de vos projets et ressources. Les services communs MiniCloud restent hors souscription.</p>
            </div>
            <div class="row">
              <input class="input" style="max-width:220px" placeholder="nouvelle-souscription" bind:value={newSubscription} />
              <button class="btn btn-primary btn-sm" onclick={createSubscription} disabled={busy || !newSubscription.trim()}>Créer</button>
            </div>
          </div>
          <div class="subscription-grid">
            {#each subscriptions as sub}
              <div class={`subscription-card ${subscription?.uid === sub.uid ? "active" : ""}`}>
                <button class="link-btn" onclick={() => switchSubscription(sub.uid)}><strong>{sub.name}</strong></button>
                <div class="mono small muted">{sub.uid}</div>
                <div class="row">
                  {#if subscription?.uid === sub.uid}<span class="tag ok">Souscription active</span>{/if}
                  <span class="tag">{sub.plan || "standard"}</span>
                  {#if sub.name !== "default"}<button class="btn btn-danger btn-sm" onclick={() => deleteSubscription(sub)}>Supprimer</button>{/if}
                </div>
              </div>
            {/each}
          </div>
        </section>
        <div class="grid cols-2">
          <section class="panel panel-pad">
            <h2>Projets · {subscription?.name || "—"}</h2>
            <div class="row" style="margin-bottom:.75rem">
              <input class="input" style="max-width:220px" placeholder="nouveau-projet" bind:value={newProject} />
              <button class="btn btn-primary btn-sm" onclick={createProject} disabled={busy || !newProject || !subscription}>Créer</button>
            </div>
            {#if !projects.length}<div class="empty">Aucun projet.</div>{:else}
              <div class="table-wrap"><table class="table"><tbody>
                {#each projects as p}
                  <tr><td><button class={`btn btn-sm ${project === p.name ? "btn-primary" : ""}`} onclick={() => { project = p.name; group = ""; }}>{p.name}</button></td><td class="mono small muted">{p.uid}</td><td style="text-align:right"><button class="btn btn-danger btn-sm" onclick={() => deleteProject(p.name)}>Supprimer</button></td></tr>
                {/each}
              </tbody></table></div>
            {/if}
          </section>
          <section class="panel panel-pad">
            <h2>Resource groups · {project || "—"}</h2>
            <div class="row" style="margin-bottom:.75rem">
              <input class="input" style="max-width:220px" placeholder="data" bind:value={newGroup} />
              <button class="btn btn-primary btn-sm" onclick={createGroup} disabled={busy || !newGroup || !project}>Créer</button>
            </div>
            {#if !groups.length}<div class="empty">Aucun resource group.</div>{:else}
              <div class="table-wrap"><table class="table"><tbody>
                {#each groups as g}
                  <tr><td><button class={`btn btn-sm ${group === g.name ? "btn-primary" : ""}`} onclick={() => { group = g.name; void loadGroup(); }}>{g.name}</button></td><td class="mono small muted">{g.uid}</td><td style="text-align:right"><button class="btn btn-danger btn-sm" onclick={() => deleteGroup(g.name)}>Supprimer</button></td></tr>
                {/each}
              </tbody></table></div>
            {/if}
          </section>
        </div>
        <section class="panel panel-pad" style="margin-top:1rem">
          <div class="row" style="justify-content:space-between;align-items:flex-start">
            <div>
              <h2>Créer une ressource</h2>
              <p class="muted small" style="margin:0">Cible : {project || "—"} / {group || "—"} · {resources.length} ressource{resources.length === 1 ? "" : "s"} dans ce groupe.</p>
            </div>
            <div class="row">
              <button class="btn btn-sm" onclick={() => openViewResourcesForCurrentGroup()}>Ouvrir l'explorateur</button>
              {#if project && group}<button class="btn btn-sm" onclick={() => downloadTerraform(`/api/v1/tenants/${tenant.name}/projects/${project}/resourceGroups/${group}/terraform`, `minicloud-rg-${project}-${group}.tf`)}>Terraform resource group</button>{/if}
            </div>
          </div>
          <div class="grid cols-3" style="margin-top:.85rem">
            <div class="field"><label for="rt">Type</label><select id="rt" class="input" bind:value={resForm.provider} onchange={() => { const first = catalog.find((rt) => rt.provider === resForm.provider); if (first) { resForm.type = first.kind; resForm.plan = first.plans?.[0]?.name || "small"; } }}>
              {#each [...new Set(catalog.map((rt) => rt.provider))] as provider}<option value={provider}>{provider}</option>{/each}
            </select></div>
            <div class="field"><label for="rkind">Service</label><select id="rkind" class="input" bind:value={resForm.type}>
              {#each catalog.filter((rt) => rt.provider === resForm.provider) as rt}<option value={rt.kind}>{rt.name}</option>{/each}
            </select></div>
            <div class="field"><label for="rplan">Plan</label><select id="rplan" class="input" bind:value={resForm.plan}>
              {#each selectedPlans as p}<option value={p.name}>{p.name} · {p.cpuMillicores}m CPU / {p.memoryMB} Mo / {p.storageGB} Go</option>{/each}
            </select></div>
            <div class="field"><label for="rname">Nom</label><input id="rname" class="input" bind:value={resForm.name} placeholder="orders" /></div>
            <div class="field" style="grid-column: span 2"><label for="spec">Spec JSON</label><input id="spec" class="input mono" bind:value={resForm.spec} /></div>
          </div>
          <button class="btn btn-primary" style="margin-top:.85rem" onclick={createResource} disabled={busy || !resForm.name || !group}>Provisionner via API</button>
        </section>
      {/if}

      {#if view === "catalog"}
        <section class="panel panel-pad" style="margin-bottom:1rem;background:var(--panel2)">
          <div class="row" style="justify-content:space-between;align-items:flex-start">
            <div>
              <p class="eyebrow">Souscription · {subscription?.name || "—"}</p>
              <h2>Services provisionnables dans votre souscription</h2>
              <p class="muted small" style="margin:0">Ces services créent des ressources dans les projets de cette souscription. Les services communs MiniCloud (identité, ingress TLS, KeyVault/DNS/Notify partagés, control plane) sont gérés par la plateforme et restent hors souscription.</p>
            </div>
            <button class="btn btn-sm" onclick={() => navigate("platform")}>Voir les services communs</button>
          </div>
        </section>
        <div class="grid cols-2">
          {#each catalog as rt}
            <article class="panel panel-pad">
              <div class="row" style="justify-content:space-between"><span class="eyebrow">{rt.service || rt.provider}</span><span class="tag">v{rt.serviceVersion || "2026.1"}</span></div>
              <h2>{rt.name}</h2>
              {#if rt.description}<p class="muted small" style="margin:.15rem 0 .45rem">{rt.description}</p>{/if}
              <div class="row" style="margin-bottom:.45rem">
                {#each rt.capabilities || [] as cap}<span class="tag">{cap}</span>{/each}
              </div>
              <p class="muted small">Actions: {(rt.actions || []).join(", ") || "—"}</p>
              <div class="row">
                {#each rt.plans || [] as p}<span class="tag">{p.name}: {p.cpuMillicores}m / {p.memoryMB} Mo / {p.storageGB} Go</span>{/each}
              </div>
              <div class="row" style="margin-top:.75rem">
                <button class="btn btn-primary btn-sm" onclick={() => prepareCreate(rt)}>Créer</button>
                <button class="btn btn-sm" onclick={() => openType(rt.provider, rt.kind)}>Voir le type ({typeCount(rt.provider, rt.kind)})</button>
              </div>
            </article>
          {/each}
        </div>
      {/if}

      {#if view === "platform"}
        <nav class="crumbs" aria-label="Fil d'Ariane">
          <button class="crumb" onclick={() => navigate("overview")}>Accueil</button><span aria-hidden="true">/</span><span>Services MiniCloud</span>
        </nav>
        <section class="panel panel-pad">
          <div class="section-head">
            <div>
              <p class="eyebrow">Hors souscription</p>
              <h2>Services communs MiniCloud</h2>
              <p class="muted small" style="margin:0">Ces services sont fournis et exploités par la plateforme MiniCloud, partagés entre les souscriptions et toujours actifs. Ils ne consomment pas de quota de souscription.</p>
            </div>
            <span class="tag ok">{platformServices.length} services partagés</span>
          </div>
          <div class="grid cols-2">
            {#each platformServices as svc}
              <article class="panel panel-pad platform-card">
                <div class="row" style="justify-content:space-between"><span class="eyebrow">{svc.category}</span><span class="tag ok">Commun · partagé</span></div>
                <h2>{svc.name}</h2>
                <p class="muted small" style="margin:.15rem 0 .5rem">{svc.description}</p>
                <div class="row" style="margin-bottom:.5rem">
                  {#each svc.capabilities || [] as cap}<span class="tag">{cap}</span>{/each}
                </div>
                {#if svc.endpoints?.length}
                  <div class="row">{#each svc.endpoints as ep}<code class="platform-endpoint">{ep}</code>{/each}</div>
                {/if}
              </article>
            {/each}
          </div>
        </section>
        <section class="panel panel-pad" style="margin-top:1rem">
          <div class="section-head">
            <div>
              <p class="eyebrow">Souscription · {subscription?.name || "—"}</p>
              <h2>Services de votre souscription</h2>
              <p class="muted small" style="margin:0">Ces services du catalogue MiniCloud créent des ressources dans vos projets et consomment les quotas de la souscription active.</p>
            </div>
            <button class="btn btn-primary btn-sm" onclick={() => navigate("catalog")}>Ouvrir le Marketplace</button>
          </div>
          <div class="row">
            {#each catalog as rt}<button class="btn btn-sm" onclick={() => openType(rt.provider, rt.kind)}>{rt.name} <span class="muted">· v{rt.serviceVersion || "2026.1"}</span></button>{/each}
          </div>
        </section>
      {/if}

      {#if view === "settings"}
        <div class="grid cols-2">
          <section class="panel panel-pad">
            <h2>Sections</h2>
            <div class="nav">
              {#each Object.entries(settings) as [name, meta]}
                <button class={section === name ? "active" : ""} onclick={() => loadSection(name)}><strong>{name}</strong><div class="small muted">{meta.title || ""}</div></button>
              {/each}
            </div>
          </section>
          <section class="panel panel-pad">
            <div class="row" style="justify-content:space-between"><h2>{section}</h2><span class="tag">v{sectionDoc?.version ?? 0}</span></div>
            <p class="muted small">Les champs secrets sont en écriture seule et ne sont jamais relus par l'API.</p>
            <textarea class="input mono" style="min-height:260px" bind:value={sectionText} spellcheck="false"></textarea>
            <button class="btn btn-primary" style="margin-top:.75rem" onclick={saveSection} disabled={busy}>Enregistrer</button>
          </section>
        </div>
      {/if}

      {#if view === "identity"}
        <section class="panel panel-pad" style="margin-bottom:1rem">
          <div class="section-head">
            <div>
              <p class="eyebrow">Service commun MiniCloud · hors souscription</p>
              <h2>MiniCloud Identity · utilisateurs locaux</h2>
              <p class="muted small" style="margin:0">Point d'entrée central de connexion pour le portail et les applications. Découverte OIDC : <code class="mono">/identity/{tenant?.name || "{tenant}"}/v1/.well-known/openid-configuration</code></p>
            </div>
            <span class="tag ok">Connexion centralisée</span>
          </div>
          <div class="row" style="margin-bottom:.75rem">
            <input class="input" style="max-width:200px" placeholder="Nom complet" bind:value={newLocalUser.name} />
            <input class="input" style="max-width:240px" placeholder="alice@exemple.test" type="email" bind:value={newLocalUser.email} />
            <input class="input" style="max-width:220px" placeholder="Mot de passe (8+ caractères)" type="password" bind:value={newLocalUser.password} autocomplete="new-password" />
            <button class="btn btn-primary btn-sm" onclick={createLocalUser} disabled={busy || !newLocalUser.name.trim() || !newLocalUser.email.trim() || newLocalUser.password.length < 8}>Créer un utilisateur local</button>
          </div>
          {#if !localUsers.length}<div class="empty">Aucun utilisateur local. Les utilisateurs OIDC fédérés apparaissent après leur première connexion.</div>{:else}
            <div class="table-wrap"><table class="table"><thead><tr><th>Utilisateur</th><th>Groupes</th><th>Mot de passe local</th><th></th></tr></thead><tbody>
              {#each localUsers as user}
                <tr>
                  <td><strong>{user.name}</strong><div class="small muted">{user.email}</div><div class="mono small muted">{user.uid}</div></td>
                  <td>{(user.groups || []).join(", ") || "—"}</td>
                  <td>{#if user.hasPassword}<span class="tag ok">Configuré</span>{:else}<span class="tag">Fédéré / sans mot de passe local</span>{/if}</td>
                  <td style="text-align:right"><button class="btn btn-sm" onclick={() => resetLocalUserPassword(user)}>Mot de passe</button></td>
                </tr>
              {/each}
            </tbody></table></div>
          {/if}
        </section>
        <section class="panel panel-pad" style="margin-bottom:1rem">
          <div class="section-head">
            <div>
              <p class="eyebrow">Applications clientes · OIDC / OAuth2</p>
              <h2>Applications enregistrées</h2>
              <p class="muted small" style="margin:0">Applications autorisées à utiliser MiniCloud Identity avec PKCE, consentement, refresh tokens, révocation et introspection.</p>
            </div>
            <span class="tag">{applications.length} application{applications.length === 1 ? "" : "s"}</span>
          </div>
          <div class="grid cols-2" style="margin-bottom:.85rem">
            <div class="field"><label for="app-name">Nom</label><input id="app-name" class="input" placeholder="mon-application" bind:value={newApplication.name} /></div>
            <div class="field"><label for="app-redirects">Redirect URIs (séparées par des virgules)</label><input id="app-redirects" class="input mono" placeholder="https://app.exemple.test/callback" bind:value={newApplication.redirectUris} /></div>
            <div class="field" style="grid-column: span 2"><label for="app-scopes">Scopes autorisés</label><input id="app-scopes" class="input mono" bind:value={newApplication.scopes} /></div>
            <label class="row small muted" style="gap:.45rem"><input type="checkbox" bind:checked={newApplication.public} /> Client public (PKCE obligatoire, sans secret)</label>
            <div class="row" style="justify-content:flex-end"><button class="btn btn-primary btn-sm" onclick={createApplication} disabled={busy || !newApplication.name.trim() || !newApplication.redirectUris.trim()}>Enregistrer l'application</button></div>
          </div>
          {#if createdApplication}
            <div class="alert alert-ok small" style="margin-bottom:.75rem">
              <strong>{createdApplication.name}</strong> · clientId <code class="mono">{createdApplication.clientId}</code>
              {#if createdApplication.clientSecret}<div>Secret client affiché une seule fois : <code class="mono">{createdApplication.clientSecret}</code></div>{/if}
            </div>
          {/if}
          {#if !applications.length}<div class="empty">Aucune application enregistrée.</div>{:else}
            <div class="table-wrap"><table class="table"><thead><tr><th>Application</th><th>Type</th><th>Redirect URIs</th><th>Scopes</th><th></th></tr></thead><tbody>
              {#each applications as app}
                <tr>
                  <td><strong>{app.name}</strong><div class="mono small muted">{app.clientId}</div></td>
                  <td><span class="tag">{app.public ? "Public · PKCE" : "Confidentiel"}</span>{#if app.trusted}<span class="tag ok">Interne</span>{/if}</td>
                  <td class="mono small">{(app.redirectUris || []).join(", ")}</td>
                  <td class="small">{(app.scopes || []).join(" ")}</td>
                  <td style="text-align:right">
                    <div class="row" style="justify-content:flex-end">
                      {#if !app.public}<button class="btn btn-sm" onclick={() => rotateApplicationSecret(app)}>Nouveau secret</button>{/if}
                      {#if app.clientId !== "minicloud-portal"}<button class="btn btn-danger btn-sm" onclick={() => deleteApplication(app)}>Supprimer</button>{/if}
                    </div>
                  </td>
                </tr>
              {/each}
            </tbody></table></div>
          {/if}
        </section>
        <div class="grid cols-2">
          <section class="panel panel-pad">
            <h2>Groupes</h2>
            <div class="row" style="margin-bottom:.75rem"><input class="input" style="max-width:220px" placeholder="devs" bind:value={newGroupName} /><button class="btn btn-primary btn-sm" onclick={createPrincipalGroup} disabled={busy || !newGroupName}>Créer</button></div>
            {#if !principalGroups.length}<div class="empty">Aucun groupe.</div>{:else}
              <table class="table"><tbody>
                {#each principalGroups as g}
                  <tr><td><strong>{g.name}</strong><div class="mono small muted">{g.uid}</div><div class="small muted">Membres : {(g.members || []).map((m: any) => m.name || m.uid).join(", ") || "—"}</div></td><td style="text-align:right"><div class="row"><button class="btn btn-sm" onclick={() => addGroupMember(g.uid)}>Ajouter membre</button><button class="btn btn-danger btn-sm" onclick={() => deletePrincipalGroup(g.uid)}>Supprimer</button></div></td></tr>
                {/each}
              </tbody></table>
            {/if}
          </section>
          <section class="panel panel-pad">
            <h2>Rôles</h2>
            <p class="muted small">Rôles intégrés + rôles personnalisés (permissions séparées par des virgules).</p>
            <div class="row" style="margin-bottom:.75rem">
              <input class="input" style="max-width:170px" placeholder="mon-role" bind:value={newRoleName} />
              <input class="input" style="flex:1;min-width:180px" placeholder="resources/read,quotas/read" bind:value={newRolePerms} />
              <button class="btn btn-primary btn-sm" onclick={createCustomRole} disabled={busy || !newRoleName}>Créer</button>
            </div>
            <table class="table"><tbody>
              {#each roles as r}<tr><td><strong>{r.name}</strong> <span class="tag">{r.builtIn ? "intégré" : "personnalisé"}</span><div class="mono small muted">{(r.permissions || []).join(", ")}</div></td><td style="text-align:right">{#if !r.builtIn}<button class="btn btn-danger btn-sm" onclick={() => deleteCustomRole(r.name)}>Supprimer</button>{/if}</td></tr>{/each}
            </tbody></table>
          </section>
        </div>
        <div class="grid cols-2" style="margin-top:1rem">
          <section class="panel panel-pad">
            <h2>Service principals</h2>
            <div class="row" style="margin-bottom:.75rem"><input class="input" style="max-width:220px" placeholder="ci-runner" bind:value={newSP} /><button class="btn btn-primary btn-sm" onclick={createSP} disabled={busy || !newSP}>Créer</button></div>
            {#if createdSecret}<div class="alert alert-ok small">Secret affiché une seule fois : <code class="mono">clientId={createdSecret.clientId}</code> · <code class="mono">clientSecret={createdSecret.clientSecret}</code></div>{/if}
            <table class="table"><tbody>
              {#each servicePrincipals as sp}<tr><td>{sp.name}<div class="mono small muted">{sp.uid}</div></td><td style="text-align:right"><button class="btn btn-danger btn-sm" onclick={() => deleteSP(sp.uid)}>Supprimer</button></td></tr>{/each}
            </tbody></table>
          </section>
          <section class="panel panel-pad">
            <h2>Attributions RBAC</h2>
            <div class="grid cols-2" style="margin-bottom:.75rem">
              <div class="field"><label for="ap">Principal UID / groupe</label><input id="ap" class="input mono" bind:value={newAssign.principalUid} /></div>
              <div class="field"><label for="ar">Rôle</label><select id="ar" class="input" bind:value={newAssign.role}>{#each roles as r}<option value={r.name}>{r.name}</option>{/each}</select></div>
              <div class="field"><label for="ast">Scope</label><select id="ast" class="input" bind:value={newAssign.scopeType}><option value="tenant">tenant</option><option value="project">project</option><option value="resource_group">resource_group</option><option value="resource">resource</option></select></div>
              <div class="field"><label for="asu">Scope UID</label><input id="asu" class="input mono" bind:value={newAssign.scopeUid} /></div>
            </div>
            <button class="btn btn-primary btn-sm" onclick={createAssignment} disabled={busy || !newAssign.principalUid || !newAssign.scopeUid}>Attribuer</button>
            <table class="table" style="margin-top:.75rem"><tbody>
              {#each assignments as a}<tr><td>{a.role}<div class="mono small muted">{a.scopeType}:{a.scopeUid}</div></td><td class="mono small">{a.principalUid}</td><td style="text-align:right"><button class="btn btn-danger btn-sm" onclick={() => deleteAssignment(a.uid)}>Retirer</button></td></tr>{/each}
            </tbody></table>
          </section>
        </div>
      {/if}

      {#if view === "activity"}
        <div class="grid cols-2">
          <section class="panel panel-pad">
            <h2>Opérations</h2>
            {#if !operations.length}<div class="empty">Aucune opération.</div>{:else}
              <div class="table-wrap"><table class="table"><thead><tr><th>Type</th><th>Statut</th><th>Cible</th></tr></thead><tbody>
                {#each operations as op}<tr><td class="mono small">{op.kind}</td><td><span class="tag">{op.status}</span></td><td class="mono small">{#if op.targetUid && op.targetKind === "resource"}<button class="link-btn mono small" onclick={() => openResource(op.targetUid)}>{op.targetId || op.targetUid}</button>{:else}{op.targetId || op.targetUid}{/if}<div class="muted">{op.uid}</div></td></tr>{/each}
              </tbody></table></div>
            {/if}
          </section>
          <section class="panel panel-pad">
            <h2>Journal d'audit</h2>
            {#if !audit.length}<div class="empty">Aucun événement.</div>{:else}
              <div class="table-wrap"><table class="table"><thead><tr><th>Action</th><th>Résultat</th><th>Cible</th></tr></thead><tbody>
                {#each audit as ev}<tr><td class="mono small">{ev.action}</td><td><span class="tag">{ev.result}</span></td><td class="mono small">{#if ev.targetUid && ev.targetKind === "resource"}<button class="link-btn mono small" onclick={() => openResource(ev.targetUid)}>{ev.targetUid}</button>{:else}{ev.targetUid || ev.targetKind}{/if}</td></tr>{/each}
              </tbody></table></div>
            {/if}
          </section>
        </div>
      {/if}
    </main>
  </div>
{/if}
