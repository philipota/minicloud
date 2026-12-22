<script lang="ts">
  import { onMount } from "svelte";
  import { pushState, replaceState } from "$app/navigation";
  import { PortalApi } from "./portalApi";
  import { legacyRedirect, parseLocation, routeTitle, routeToPath, sectionForRoute, type Route } from "./portalRoutes";
  import Sidebar from "./components/Sidebar.svelte";
  import Topbar from "./components/Topbar.svelte";
  import ConfirmDialog from "./components/ConfirmDialog.svelte";
  import PlaceholderScreen from "./components/PlaceholderScreen.svelte";
  import OverviewScreen from "./screens/OverviewScreen.svelte";
  import ResourcesScreen from "./screens/ResourcesScreen.svelte";
  import ResourceCreateScreen from "./screens/ResourceCreateScreen.svelte";
  import ResourceDetailScreen from "./screens/ResourceDetailScreen.svelte";
  import ArchitectureScreen from "./screens/ArchitectureScreen.svelte";
  import OrganizationSubscriptionsScreen from "./screens/OrganizationSubscriptionsScreen.svelte";
  import OrganizationProjectsScreen from "./screens/OrganizationProjectsScreen.svelte";
  import OrganizationProjectScreen from "./screens/OrganizationProjectScreen.svelte";

  let app = $state<any>({
    bearer: "", csrf: "", me: null, tenant: null,
    subscriptions: [], subscription: null, projects: [],
    catalog: [], platformServices: [], settings: {}, roles: [],
    servicePrincipals: [], localUsers: [], applications: [], principalGroups: [],
    principals: [], managedIdentities: [], assignments: [],
    tenantResources: [], allGroups: [], operations: [],
    loading: true, busy: false, error: "", notice: "", loginError: "", loginNote: "",
    clientId: "", clientSecret: "",
    route: { name: "overview" } as Route,
    mobileNavOpen: false, globalQuery: "",
    resourceQuery: "", resourceResults: [], resourcesLoading: false,
    resourceTypeFilter: "", resourceStateFilter: "", resourceProjectFilter: "", resourceGroupFilter: "",
    selectedResource: null, selectedResourceUid: "", resourceLoading: false, resourceTab: "overview",
    resourceActivity: { operations: [], audit: [] }, activityLoading: false, reveal: {}, resourceIdentity: null, identityNotice: null,
    architecture: null, architectureLoading: false, architectureSelectedId: "", architectureMode: "logical",
  });
  let confirmState = $state<any>({ open: false, title: "", message: "", confirmLabel: "Supprimer" });
  let confirmCallback: (() => Promise<void> | void) | null = null;
  const api = new PortalApi({
    getToken: () => app.bearer,
    getCsrf: () => app.csrf,
    onUnauthorized: () => { app.bearer = ""; app.me = null; },
  });
  const base = () => `/api/v1/tenants/${encodeURIComponent(app.tenant.name)}`;

  function setURL(path: string, replace = false) {
    if (typeof window === "undefined") return;
    if (window.location.pathname + window.location.search === path) return;
    if (replace) replaceState(path, {});
    else pushState(path, {});
  }

  function navigatePath(path: string) {
    setURL(path);
    void actions.applyLocation();
  }

  function resourcePath(r: any) {
    return `${base()}/projects/${encodeURIComponent(r.project)}/resourceGroups/${encodeURIComponent(r.resourceGroup)}/providers/${r.provider}/${r.type}/${encodeURIComponent(r.name)}`;
  }

  function projectRef(p: any) { return p?.uid || p?.name || p; }

  const actions = {
    navigate(path: string) { navigatePath(path); },
    async login() {
      app.loginError = ""; app.busy = true;
      try {
        const response = await fetch("/api/v1/auth/token", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ clientId: app.clientId, clientSecret: app.clientSecret }) });
        const data = await response.json();
        if (!response.ok) throw new Error(data?.error?.message || "Identifiants invalides");
        app.bearer = data.access_token || data.token;
        sessionStorage.setItem("minicloud_token", app.bearer);
        app.clientSecret = "";
        await actions.refreshAll();
      } catch (e: any) { app.loginError = e.message || String(e); }
      finally { app.busy = false; }
    },
    async logout() {
      if (!app.bearer && app.csrf) {
        try { await fetch("/auth/logout", { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ csrf: app.csrf }).toString() }); } catch { /* ignore */ }
      }
      app.bearer = ""; app.csrf = ""; app.me = null; app.tenant = null;
      sessionStorage.removeItem("minicloud_token");
      app.route = { name: "overview" };
      setURL("/");
    },
    async refreshAll() {
      app.loading = true; app.error = "";
      try {
        const meResponse = await fetch("/api/v1/me", { headers: app.bearer ? { Authorization: `Bearer ${app.bearer}` } : {} });
        if (!meResponse.ok) {
          if (app.bearer) { app.bearer = ""; sessionStorage.removeItem("minicloud_token"); }
          throw new Error("authentification requise");
        }
        app.me = await meResponse.json();
        app.csrf = app.me.csrfToken || "";
        const tenants = await api.get("/api/v1/tenants");
        app.tenant = (tenants.items || []).find((t: any) => t.uid === app.me.tenantUid) || tenants.items?.[0] || null;
        if (!app.tenant) throw new Error("Aucun tenant disponible");
        const t = encodeURIComponent(app.tenant.name);
        app.subscriptions = (await api.get(`/api/v1/tenants/${t}/subscriptions`)).items || [];
        if (!app.subscription || !app.subscriptions.some((s: any) => s.uid === app.subscription.uid)) {
          app.subscription = app.subscriptions.find((s: any) => s.name === "default") || app.subscriptions[0] || null;
        }
        app.projects = app.subscription ? (await api.get(`/api/v1/tenants/${t}/subscriptions/${encodeURIComponent(app.subscription.uid)}/projects`)).items || [] : [];
        app.platformServices = (await api.get("/api/v1/platform/services")).items || [];
        app.catalog = (await api.get("/api/v1/catalog")).items || [];
        app.settings = (await api.get("/api/v1/settings")).sections || {};
        app.roles = (await api.get("/api/v1/roles")).items || [];
        app.servicePrincipals = (await api.get(`/api/v1/tenants/${t}/servicePrincipals`)).items || [];
        app.localUsers = (await api.get(`/api/v1/tenants/${t}/directory/users`)).items || [];
        app.applications = (await api.get(`/api/v1/tenants/${t}/applications`)).items || [];
        app.principalGroups = (await api.get(`/api/v1/tenants/${t}/groups`)).items || [];
        app.principals = (await api.get(`/api/v1/tenants/${t}/directory/principals`)).items || [];
        app.managedIdentities = (await api.get(`/api/v1/tenants/${t}/managedIdentities`)).items || [];
        app.assignments = (await api.get(`/api/v1/tenants/${t}/roleAssignments`)).items || [];
        await actions.refreshCollections();
        await actions.applyLocation();
      } catch (e: any) { app.error = e.message || String(e); }
      finally { app.loading = false; }
    },
    async refreshCollections() {
      if (!app.tenant) return;
      const t = encodeURIComponent(app.tenant.name);
      const params = new URLSearchParams();
      if (app.subscription) params.set("subscription", app.subscription.uid);
      app.tenantResources = (await api.get(`/api/v1/tenants/${t}/resources${params.toString() ? `?${params}` : ""}`)).items || [];
      app.allGroups = (await Promise.all((app.projects || []).map(async (p: any) => {
        try {
          const out = await api.get(`/api/v1/tenants/${t}/projects/${encodeURIComponent(projectRef(p))}/resourceGroups`);
          return (out.items || []).map((g: any) => ({ ...g, project: p.name, projectUid: p.uid }));
        } catch { return []; }
      }))).flat();
      const operationLists = await Promise.all((app.projects || []).map(async (p: any) => {
        try {
          const out = await api.get(`/api/v1/tenants/${t}/projects/${encodeURIComponent(projectRef(p))}/operations`);
          return out.items || [];
        } catch { return []; }
      }));
      app.operations = operationLists.flat().sort((a: any, b: any) => String(b.createdAt || "").localeCompare(String(a.createdAt || "")));
    },
    async applyLocation() {
      if (typeof window === "undefined") return;
      const redirect = legacyRedirect(window.location.pathname, window.location.search);
      if (redirect) {
        replaceState(redirect, {});
        const [pathname, query] = redirect.split("?");
        app.route = parseLocation(pathname, query ? `?${query}` : "");
      } else {
        app.route = parseLocation(window.location.pathname, window.location.search);
      }
      if (app.route.name === "resources") {
        app.resourceQuery = app.route.q || "";
        app.resourceTypeFilter = app.route.type || "";
        app.globalQuery = app.resourceQuery;
        await actions.searchResources(app.resourceQuery, app.resourceTypeFilter);
      } else if (app.route.name === "resource" && app.route.uid) {
        await actions.loadResourceDetail(app.route.uid);
      } else if (app.route.name === "architecture") {
        app.architectureSelectedId = app.route.select || "";
        app.architectureMode = app.route.mode || "logical";
        await actions.loadArchitecture();
      }
    },
    async switchSubscription(uid: string) {
      const next = app.subscriptions.find((s: any) => s.uid === uid);
      if (!next || app.subscription?.uid === uid) return;
      app.subscription = next;
      app.resourceProjectFilter = ""; app.resourceGroupFilter = "";
      await actions.refreshAll();
    },
    submitGlobalSearch(query: string) {
      app.globalQuery = query;
      navigatePath(query.trim() ? `/resources?q=${encodeURIComponent(query.trim())}` : "/resources");
    },
    async copy(value: string, label: string) {
      try { await navigator.clipboard.writeText(value); app.notice = `${label} copié`; } catch { app.error = "Copie impossible dans ce navigateur"; }
    },
    async searchResources(query = app.resourceQuery, type = app.resourceTypeFilter) {
      app.resourceQuery = query;
      app.resourceTypeFilter = type;
      app.resourcesLoading = true;
      try {
        const params = new URLSearchParams();
        if (app.subscription) params.set("subscription", app.subscription.uid);
        if (query.trim()) params.set("q", query.trim());
        if (type.trim()) params.set("type", type.trim());
        const out = await api.get(`${base()}/resources${params.toString() ? `?${params}` : ""}`);
        app.resourceResults = out.items || [];
      } catch (e: any) { app.error = e.message || String(e); }
      finally { app.resourcesLoading = false; }
    },
    async clearResourceFilters() {
      app.resourceStateFilter = ""; app.resourceProjectFilter = ""; app.resourceGroupFilter = "";
      setURL("/resources", true);
      await actions.searchResources("", "");
    },
    openResource(uid: string) {
      app.resourceDetailSeq = (app.resourceDetailSeq || 0) + 1;
      app.selectedResource = null;
      app.selectedResourceUid = uid;
      app.resourceTab = "overview";
      app.reveal = {};
      app.resourceActivity = { operations: [], audit: [] };
      app.resourceIdentity = null;
      app.identityNotice = null;
      navigatePath(`/resources/${encodeURIComponent(uid)}`);
    },
    async loadResourceDetail(uid = app.selectedResourceUid) {
      if (!uid) return;
      app.resourceLoading = true; app.selectedResourceUid = uid;
      try {
        const res = await api.get(`${base()}/resources/${encodeURIComponent(uid)}`);
        app.selectedResource = res;
        try { app.resourceIdentity = await api.get(resourcePath(res) + "/identity"); } catch { app.resourceIdentity = null; }
        if (app.resourceTab === "activity") await actions.loadResourceActivity(uid);
      } catch (e: any) { app.selectedResource = null; app.error = e.message || String(e); }
      finally { app.resourceLoading = false; }
    },
    async loadResourceActivity(uid = app.selectedResourceUid) {
      if (!uid) return;
      app.activityLoading = true;
      try {
        const out = await api.get(`${base()}/resources/${encodeURIComponent(uid)}/activity`);
        app.resourceActivity = { operations: out.operations || [], audit: out.audit || [] };
      } catch (e: any) { app.error = e.message || String(e); }
      finally { app.activityLoading = false; }
    },
    async setResourceTab(tab: string) {
      app.resourceTab = tab;
      if (tab === "activity" && app.selectedResourceUid) await actions.loadResourceActivity(app.selectedResourceUid);
    },
    resourcePath,
    async runOperation(op: any) {
      if (op?.uid) await api.post(`/api/v1/operations/${encodeURIComponent(op.uid)}/run`);
    },
    async createResource(draft: any) {
      app.busy = true; app.error = ""; app.notice = "";
      try {
        const spec = JSON.parse(draft.spec || "{}");
        const path = `${base()}/projects/${encodeURIComponent(draft.project)}/resourceGroups/${encodeURIComponent(draft.group)}/providers/${draft.provider}/${draft.type}/${encodeURIComponent(draft.name)}`;
        const out = await api.put(path, { plan: draft.plan, spec });
        await actions.runOperation(out.operation);
        app.notice = `Ressource ${draft.name} créée`;
        await actions.refreshCollections();
        return out.resource?.uid || "";
      } catch (e: any) { app.error = e.message || String(e); return ""; }
      finally { app.busy = false; }
    },
    async resourceAction(r: any, action: string, params: any) {
      app.busy = true; app.error = ""; app.notice = "";
      try {
        await api.post(resourcePath(r) + `/actions/${encodeURIComponent(action)}`, params ?? undefined);
        app.notice = `${action} exécuté sur ${r.name}`;
        await actions.refreshCollections();
        await actions.loadResourceDetail(r.uid);
        return true;
      } catch (e: any) { app.error = e.message || String(e); return false; }
      finally { app.busy = false; }
    },
    async revealSecret(r: any, secret: string) {
      app.error = "";
      try {
        const out = await api.post(resourcePath(r) + `/secrets/${encodeURIComponent(secret)}/reveal`);
        app.reveal = { ...app.reveal, [r.uid + ":" + secret]: out.value };
      } catch (e: any) { app.error = e.message || String(e); }
    },
    hideSecret(key: string) {
      const next = { ...app.reveal };
      delete next[key];
      app.reveal = next;
    },
    async rotateSecret(r: any, secret: string) {
      app.busy = true; app.error = ""; app.notice = "";
      try {
        await api.post(resourcePath(r) + `/secrets/${encodeURIComponent(secret)}/rotate`);
        app.notice = `Secret ${secret} rotationné pour ${r.name}`;
        await actions.refreshCollections();
        await actions.loadResourceDetail(r.uid);
      } catch (e: any) { app.error = e.message || String(e); }
      finally { app.busy = false; }
    },
    async enableResourceIdentity(r: any) {
      app.busy = true; app.error = ""; app.notice = ""; app.identityNotice = null;
      try {
        const out = await api.put(resourcePath(r) + "/identity");
        app.identityNotice = out;
        app.resourceIdentity = out;
        app.notice = `Identité managée active pour ${r.name}`;
        await actions.loadResourceDetail(r.uid);
      } catch (e: any) { app.error = e.message || String(e); }
      finally { app.busy = false; }
    },
    async disableResourceIdentity(r: any) {
      app.busy = true; app.error = ""; app.notice = "";
      try {
        await api.del(resourcePath(r) + "/identity");
        app.resourceIdentity = null; app.identityNotice = null;
        app.notice = `Identité managée supprimée pour ${r.name}`;
        await actions.loadResourceDetail(r.uid);
      } catch (e: any) { app.error = e.message || String(e); }
      finally { app.busy = false; }
    },
    async downloadTerraform(path: string, filename: string) {
      app.error = "";
      try {
        const text = await api.text(path);
        const url = URL.createObjectURL(new Blob([text], { type: "text/plain" }));
        const link = document.createElement("a"); link.href = url; link.download = filename; link.click(); URL.revokeObjectURL(url);
        app.notice = `Export Terraform ${filename}`;
      } catch (e: any) { app.error = e.message || String(e); }
    },
    askConfirm(title: string, message: string, onConfirm: () => Promise<void> | void, confirmLabel = "Supprimer") {
      confirmState = { open: true, title, message, confirmLabel };
      confirmCallback = onConfirm;
    },
    async confirmAccept() {
      const cb = confirmCallback;
      confirmCallback = null;
      confirmState = { ...confirmState, open: false };
      if (cb) await cb();
    },
    confirmCancel() {
      confirmCallback = null;
      confirmState = { ...confirmState, open: false };
    },
    confirmDeleteResource(r: any) {
      actions.askConfirm("Supprimer la ressource", `${r.name} (${r.uid}) sera supprimée définitivement.`, async () => {
        app.busy = true; app.error = ""; app.notice = "";
        try {
          const op = await api.del(resourcePath(r));
          await actions.runOperation(op);
          app.notice = `Ressource ${r.name} supprimée`;
          app.selectedResource = null;
          navigatePath("/resources");
          await actions.refreshAll();
        } catch (e: any) { app.error = e.message || String(e); }
        finally { app.busy = false; }
      });
    },
    async loadArchitecture() {
      if (!app.tenant) return;
      app.architectureLoading = true;
      try {
        const params = new URLSearchParams();
        if (app.subscription) params.set("subscription", app.subscription.uid);
        app.architecture = await api.get(`${base()}/architecture${params.toString() ? `?${params}` : ""}`);
      } catch (e: any) { app.architecture = null; app.error = e.message || String(e); }
      finally { app.architectureLoading = false; }
    },
    architecturePath(select = app.architectureSelectedId, mode = app.architectureMode) {
      return routeToPath({ name: "architecture", select, mode });
    },
    selectArchitectureNode(id: string) {
      app.architectureSelectedId = id;
      setURL(actions.architecturePath(id, app.architectureMode), true);
    },
    setArchitectureMode(mode: "logical" | "cloud") {
      app.architectureMode = mode;
      setURL(actions.architecturePath(app.architectureSelectedId, mode), true);
    },
    async createSubscription(name: string) {
      app.busy = true; app.error = ""; app.notice = "";
      try {
        const created = await api.post(`${base()}/subscriptions`, { name });
        app.notice = `Souscription ${created.name} créée`;
        app.subscription = created;
        await actions.refreshAll();
        return true;
      } catch (e: any) { app.error = e.message || String(e); return false; }
      finally { app.busy = false; }
    },
    confirmDeleteSubscription(sub: any) {
      actions.askConfirm("Supprimer la souscription", `Supprimer la souscription ${sub.name} ?`, async () => {
        try {
          await api.del(`${base()}/subscriptions/${encodeURIComponent(sub.uid)}`);
          app.notice = `Souscription ${sub.name} supprimée`;
          await actions.refreshAll();
        } catch (e: any) { app.error = e.message || String(e); }
      });
    },
    async createProject(name: string) {
      if (!app.subscription) return false;
      app.busy = true; app.error = ""; app.notice = "";
      try {
        await api.post(`${base()}/subscriptions/${encodeURIComponent(app.subscription.uid)}/projects`, { name });
        app.projects = (await api.get(`${base()}/subscriptions/${encodeURIComponent(app.subscription.uid)}/projects`)).items || [];
        app.notice = `Projet ${name} créé`;
        await actions.refreshCollections();
        return true;
      } catch (e: any) { app.error = e.message || String(e); return false; }
      finally { app.busy = false; }
    },
    confirmDeleteProject(p: any) {
      actions.askConfirm("Supprimer le projet", `Supprimer le projet ${p.name} ?`, async () => {
        try {
          await api.del(`${base()}/projects/${encodeURIComponent(projectRef(p))}`);
          app.notice = `Projet ${p.name} supprimé`;
          app.projects = app.subscription ? (await api.get(`${base()}/subscriptions/${encodeURIComponent(app.subscription.uid)}/projects`)).items || [] : [];
          await actions.refreshCollections();
          if (app.route.name === "project" && (app.route.project === p.uid || app.route.project === p.name)) navigatePath("/organization/projects");
        } catch (e: any) { app.error = e.message || String(e); }
      });
    },
    openProject(p: any) { navigatePath(`/organization/projects/${encodeURIComponent(projectRef(p))}`); },
    async createResourceGroup(project: any, name: string) {
      app.busy = true; app.error = ""; app.notice = "";
      try {
        await api.post(`${base()}/projects/${encodeURIComponent(projectRef(project))}/resourceGroups`, { name });
        app.notice = `Groupe ${name} créé`;
        await actions.refreshCollections();
        return true;
      } catch (e: any) { app.error = e.message || String(e); return false; }
      finally { app.busy = false; }
    },
    confirmDeleteResourceGroup(project: any, group: any) {
      actions.askConfirm("Supprimer le groupe de ressources", `Supprimer le groupe ${group.name} ?`, async () => {
        try {
          await api.del(`${base()}/projects/${encodeURIComponent(projectRef(project))}/resourceGroups/${encodeURIComponent(group.name)}`);
          app.notice = `Groupe ${group.name} supprimé`;
          await actions.refreshCollections();
        } catch (e: any) { app.error = e.message || String(e); }
      });
    },
    openResourcesFiltered(project: string, group: string) {
      app.resourceProjectFilter = project;
      app.resourceGroupFilter = group;
      navigatePath("/resources");
    },
  };
  const ctrl = { app, actions, api };

  onMount(() => {
    app.bearer = sessionStorage.getItem("minicloud_token") || "";
    if (new URLSearchParams(window.location.search).get("auth") === "unconfigured") app.loginNote = "Aucun tenant n'est encore initialisé.";
    const onPop = () => { if (app.me) void actions.applyLocation().catch((e: any) => { app.error = e.message; }); };
    window.addEventListener("popstate", onPop);
    if (app.bearer) {
      void actions.refreshAll();
    } else {
      fetch("/api/v1/me").then(async (res) => { if (res.ok) await actions.refreshAll(); else app.loading = false; }).catch(() => { app.loading = false; });
    }
    return () => window.removeEventListener("popstate", onPop);
  });
</script>

{#if !app.bearer && !app.me}
  <main class="login-shell">
    <section class="login-card">
      <div class="brand"><span class="brand-dot">MC</span><span>MiniCloud</span></div>
      <div>
        <p class="eyebrow">Control plane</p>
        <h1>Connexion</h1>
        <p class="muted small">Utilisez MiniCloud Identity, un fournisseur OIDC fédéré ou un service principal.</p>
      </div>
      {#if app.loginNote}<div class="alert">{app.loginNote}</div>{/if}
      {#if app.loginError}<div class="alert alert-error" role="alert">{app.loginError}</div>{/if}
      <a class="btn btn-primary" href="/auth/login" data-sveltekit-reload>Se connecter avec MiniCloud Identity</a>
      <details>
        <summary>Connexion service principal</summary>
        <div style="display:grid;gap:.75rem;margin-top:.75rem">
          <div class="field"><label for="cid">Client ID</label><input id="cid" class="input mono" bind:value={app.clientId} autocomplete="username" /></div>
          <div class="field"><label for="csec">Client secret</label><input id="csec" class="input mono" type="password" bind:value={app.clientSecret} autocomplete="current-password" /></div>
          <button class="btn btn-primary" onclick={actions.login} disabled={app.busy || !app.clientId || !app.clientSecret}>{app.busy ? "Connexion…" : "Se connecter"}</button>
        </div>
      </details>
    </section>
  </main>
{:else}
  <div class="app">
    <Sidebar active={sectionForRoute(app.route.name)} open={app.mobileNavOpen} onnavigate={(path) => actions.navigate(path)} onclose={() => (app.mobileNavOpen = false)} />
    <main class="main">
      <Topbar title={routeTitle(app.route.name)} query={app.globalQuery} tenantName={app.tenant?.name} subscriptions={app.subscriptions} subscriptionUid={app.subscription?.uid || ""} me={app.me}
        onsearch={(q) => actions.submitGlobalSearch(q)} onsubscription={(uid) => actions.switchSubscription(uid)} onlogout={actions.logout} onmenu={() => (app.mobileNavOpen = !app.mobileNavOpen)} />
      {#if app.error}<div class="alert alert-error" role="alert" style="margin-bottom:1rem">{app.error}</div>{/if}
      {#if app.notice}<div class="alert alert-ok" role="status" style="margin-bottom:1rem">{app.notice}</div>{/if}
      {#if app.loading}
        <div class="panel panel-pad">Chargement…</div>
      {:else if app.route.name === "overview"}
        <OverviewScreen {ctrl} />
      {:else if app.route.name === "resources"}
        <ResourcesScreen {ctrl} />
      {:else if app.route.name === "resourceCreate"}
        <ResourceCreateScreen {ctrl} />
      {:else if app.route.name === "resource"}
        <ResourceDetailScreen {ctrl} />
      {:else if app.route.name === "architecture"}
        <ArchitectureScreen {ctrl} />
      {:else if app.route.name === "subscriptions"}
        <OrganizationSubscriptionsScreen {ctrl} />
      {:else if app.route.name === "projects"}
        <OrganizationProjectsScreen {ctrl} />
      {:else if app.route.name === "project"}
        <OrganizationProjectScreen {ctrl} />
      {:else}
        <PlaceholderScreen title={routeTitle(app.route.name)} description={`Écran ${routeToPath(app.route)} en cours de migration.`} />
      {/if}
    </main>
  </div>
{/if}

<ConfirmDialog open={confirmState.open} title={confirmState.title} message={confirmState.message} confirmLabel={confirmState.confirmLabel} onconfirm={actions.confirmAccept} oncancel={actions.confirmCancel} />
